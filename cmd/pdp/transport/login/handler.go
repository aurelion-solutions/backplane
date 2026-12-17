// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package login

import (
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"

	"github.com/aurelion-solutions/backplane/internal/engines/auth_mfa"
	"github.com/aurelion-solutions/backplane/internal/engines/auth_password"
	"github.com/aurelion-solutions/backplane/internal/engines/auth_session"
)

// RegisterRoutes mounts the login surface on g.
func RegisterRoutes(g *echo.Group, deps Deps) {
	g.POST("/login", loginHandler(deps))
	g.POST("/login/mfa", mfaLoginHandler(deps))
	g.POST("/login/magic-link/start", magicStartHandler(deps))
	g.POST("/login/magic-link/verify", magicVerifyHandler(deps))
	g.POST("/login/passkey/begin", passkeyBeginHandler(deps))
	g.POST("/login/passkey/finish", passkeyFinishHandler(deps))
	g.POST("/logout", logoutHandler(deps))
	g.GET("/session", sessionHandler(deps))
	g.GET("/account/security", accountSecurityHandler(deps))
	g.POST("/account/password", setPasswordHandler(deps))
}

// resolveSession reads and resolves the session cookie. ok is false on any
// miss (no cookie, empty, or unresolvable) — the caller returns 401.
func resolveSession(c echo.Context, deps Deps) (*auth_session.Session, bool) {
	cookie, err := c.Cookie(deps.cookieName())
	if err != nil || cookie.Value == "" {
		return nil, false
	}
	sess, err := deps.Sessions.Resolve(c.Request().Context(), deps.DefaultTenant, cookie.Value)
	if err != nil {
		return nil, false
	}
	return sess, true
}

// accountSecurityHandler reports whether the signed-in user has a password,
// so the UI shows "set a password" (passwordless / invited) vs "change
// password" (which then requires the current one).
func accountSecurityHandler(deps Deps) echo.HandlerFunc {
	return func(c echo.Context) error {
		sess, ok := resolveSession(c, deps)
		if !ok {
			return c.JSON(http.StatusUnauthorized, errorBody{Error: "no_session"})
		}
		has, err := deps.Password.HasPassword(c.Request().Context(), deps.DefaultTenant, sess.Username)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, errorBody{Error: "server_error"})
		}
		return c.JSON(http.StatusOK, securityStatusBody{HasPassword: has})
	}
}

// setPasswordHandler sets or changes the signed-in user's password. A
// passwordless / invited user sets one with no current password (and is
// activated); a user who already has one must prove it. The session
// identifies the account — the request body never names a user.
func setPasswordHandler(deps Deps) echo.HandlerFunc {
	return func(c echo.Context) error {
		sess, ok := resolveSession(c, deps)
		if !ok {
			return c.JSON(http.StatusUnauthorized, errorBody{Error: "no_session"})
		}
		var req setPasswordRequest
		if err := c.Bind(&req); err != nil {
			return c.JSON(http.StatusBadRequest, errorBody{Error: "invalid_request"})
		}
		err := deps.Password.SetPassword(c.Request().Context(), auth_password.SetPasswordRequest{
			TenantID:        deps.DefaultTenant,
			Username:        sess.Username,
			CurrentPassword: req.CurrentPassword,
			NewPassword:     req.NewPassword,
		})
		switch {
		case errors.Is(err, auth_password.ErrWeakPassword):
			return c.JSON(http.StatusBadRequest, errorBody{Error: "weak_password"})
		case errors.Is(err, auth_password.ErrInvalidCredentials):
			return c.JSON(http.StatusUnauthorized, errorBody{Error: "invalid_credentials"})
		case errors.Is(err, auth_password.ErrPasswordUnavailable):
			return c.JSON(http.StatusNotImplemented, errorBody{Error: "unsupported"})
		case err != nil:
			return c.JSON(http.StatusInternalServerError, errorBody{Error: "server_error"})
		}
		return c.NoContent(http.StatusNoContent)
	}
}

// magicStartHandler requests a passwordless sign-in link. It always returns
// 200 — no enumeration of which emails have accounts; a link is sent only
// when the address maps to a user. Works for `invited` users (their way in).
func magicStartHandler(deps Deps) echo.HandlerFunc {
	return func(c echo.Context) error {
		if deps.MagicLink == nil {
			return c.JSON(http.StatusNotImplemented, errorBody{Error: "magic_link_unsupported"})
		}
		var req magicStartRequest
		if err := c.Bind(&req); err != nil {
			return c.JSON(http.StatusBadRequest, errorBody{Error: "invalid_request"})
		}
		if err := deps.MagicLink.Start(c.Request().Context(), deps.DefaultTenant, req.Email, req.ReturnTo); err != nil {
			return c.JSON(http.StatusInternalServerError, errorBody{Error: "server_error"})
		}
		// Same response whether or not the email exists.
		return c.JSON(http.StatusOK, map[string]bool{"sent": true})
	}
}

// magicVerifyHandler completes passwordless login: it consumes the token and
// mints a session. Recorded in the sign-in log as the `magic_link` method.
func magicVerifyHandler(deps Deps) echo.HandlerFunc {
	return func(c echo.Context) error {
		if deps.MagicLink == nil {
			return c.JSON(http.StatusNotImplemented, errorBody{Error: "magic_link_unsupported"})
		}
		var req magicVerifyRequest
		if err := c.Bind(&req); err != nil {
			return c.JSON(http.StatusBadRequest, errorBody{Error: "invalid_request"})
		}
		subject, err := deps.MagicLink.Verify(c.Request().Context(), deps.DefaultTenant, req.Token)
		if err != nil {
			return c.JSON(http.StatusUnauthorized, errorBody{Error: "invalid_token"})
		}
		return issueSession(c, deps, sessionSubject{
			TenantID:  subject.TenantID,
			SubjectID: subject.ID,
			Username:  subject.Username,
			Email:     subject.Email,
		}, false, methodMagicLink)
	}
}

func loginHandler(deps Deps) echo.HandlerFunc {
	return func(c echo.Context) error {
		var req loginRequest
		if err := c.Bind(&req); err != nil {
			return c.JSON(http.StatusBadRequest, errorBody{Error: "invalid_request"})
		}

		subject, err := deps.Password.Authenticate(c.Request().Context(), auth_password.Request{
			TenantID: deps.DefaultTenant,
			Username: req.Username,
			Password: req.Password,
		})
		if err != nil {
			// Every first-factor failure collapses to one response — no
			// oracle for which part was wrong. The attempt (including the
			// submitted username, real or not) is still recorded.
			recordAttempt(c, deps, uuid.Nil, req.Username, OutcomeFailed, methodPassword)
			return c.JSON(http.StatusUnauthorized, errorBody{Error: "invalid_credentials"})
		}

		// Second factor: if the subject has an active factor, defer the
		// session until /login/mfa verifies a code. The password step is
		// not logged yet — the completed (or failed-second-factor) attempt
		// is recorded at step two.
		if deps.MFA != nil {
			has, herr := deps.MFA.HasActive(c.Request().Context(), subject.TenantID, subject.UserID)
			if herr != nil {
				return c.JSON(http.StatusInternalServerError, errorBody{Error: "server_error"})
			}
			if has {
				token := deps.MFA.IssuePendingToken(auth_mfa.PendingClaims{
					TenantID:  subject.TenantID,
					SubjectID: subject.UserID,
					Username:  subject.Username,
				})
				setPendingCookie(c, deps, token)
				return c.JSON(http.StatusOK, mfaRequiredBody{MFARequired: true})
			}
		}

		return issueSession(c, deps, sessionSubject{
			TenantID:    subject.TenantID,
			SubjectID:   subject.UserID,
			Username:    subject.Username,
			Email:       subject.Email,
			DisplayName: subject.DisplayName,
		}, req.RememberMe, methodPassword)
	}
}

// mfaLoginHandler is the second login step: verify the TOTP code against the
// pending token from step one, then mint the session.
func mfaLoginHandler(deps Deps) echo.HandlerFunc {
	return func(c echo.Context) error {
		if deps.MFA == nil {
			return c.JSON(http.StatusBadRequest, errorBody{Error: "mfa_not_supported"})
		}
		var req mfaRequest
		if err := c.Bind(&req); err != nil {
			return c.JSON(http.StatusBadRequest, errorBody{Error: "invalid_request"})
		}
		cookie, err := c.Cookie(DefaultPendingCookie)
		if err != nil || cookie.Value == "" {
			return c.JSON(http.StatusUnauthorized, errorBody{Error: "mfa_required"})
		}
		claims, err := deps.MFA.VerifyPendingToken(cookie.Value)
		if err != nil {
			clearPendingCookie(c, deps)
			return c.JSON(http.StatusUnauthorized, errorBody{Error: "mfa_required"})
		}
		if verr := deps.MFA.Verify(c.Request().Context(), claims.TenantID, claims.SubjectID, req.Code); verr != nil {
			// A wrong code after a correct password is the signal a sign-in
			// log exists to catch — record it (the password was right).
			recordAttempt(c, deps, uuid.Nil, claims.Username, OutcomeFailed, methodTOTP)
			return c.JSON(http.StatusUnauthorized, errorBody{Error: "invalid_code"})
		}
		clearPendingCookie(c, deps)
		return issueSession(c, deps, sessionSubject{
			TenantID:  claims.TenantID,
			SubjectID: claims.SubjectID,
			Username:  claims.Username,
		}, req.RememberMe, methodTOTP)
	}
}

// sessionSubject is the minimal identity issueSession needs. Email /
// DisplayName are present only on the password path (step two has just the
// pending claims).
type sessionSubject struct {
	TenantID    uuid.UUID
	SubjectID   uuid.UUID
	Username    string
	Email       string
	DisplayName string
}

// issueSession mints the SSO session, sets the cookie, records the success,
// and returns the session body. Shared by the no-MFA path and step two.
func issueSession(c echo.Context, deps Deps, sub sessionSubject, rememberMe bool, method string) error {
	iss, err := deps.Sessions.Create(c.Request().Context(), auth_session.CreateInput{
		TenantID:   sub.TenantID,
		SubjectID:  sub.SubjectID,
		Username:   sub.Username,
		RememberMe: rememberMe,
	})
	if errors.Is(err, auth_session.ErrSubjectRefused) {
		// Whatever the factor proved, a suspended person does not get in.
		recordAttempt(c, deps, uuid.Nil, sub.Username, OutcomeFailed, method)
		return c.JSON(http.StatusUnauthorized, errorBody{Error: "invalid_credentials"})
	}
	if err != nil {
		return c.JSON(http.StatusInternalServerError, errorBody{Error: "server_error"})
	}
	recordAttempt(c, deps, sub.SubjectID, sub.Username, OutcomeSuccess, method)
	setSessionCookie(c, deps, iss.Token, iss.Session)
	return c.JSON(http.StatusOK, sessionBody{
		User: userBody{
			Username:    sub.Username,
			Email:       sub.Email,
			DisplayName: sub.DisplayName,
		},
		ExpiresAt: iss.Session.ExpiresAt.Format(time.RFC3339),
	})
}

// recordAttempt writes a sign-in-log row. Best-effort: a recording
// failure never affects the login response, and a nil recorder is a
// no-op.
func recordAttempt(c echo.Context, deps Deps, subjectID uuid.UUID, username, outcome, method string) {
	if deps.Recorder == nil {
		return
	}
	_ = deps.Recorder.Record(c.Request().Context(), SignInRecord{
		TenantID:  deps.DefaultTenant,
		SubjectID: subjectID,
		Username:  username,
		Method:    method,
		Outcome:   outcome,
		IP:        c.RealIP(),
		UserAgent: c.Request().UserAgent(),
	})
}

func logoutHandler(deps Deps) echo.HandlerFunc {
	return func(c echo.Context) error {
		// Idempotent: clear the cookie regardless, revoke if it resolves.
		if cookie, err := c.Cookie(deps.cookieName()); err == nil && cookie.Value != "" {
			if sess, rerr := deps.Sessions.Resolve(c.Request().Context(), deps.DefaultTenant, cookie.Value); rerr == nil {
				_ = deps.Sessions.Revoke(c.Request().Context(), sess)
			}
		}
		clearSessionCookie(c, deps)
		return c.NoContent(http.StatusNoContent)
	}
}

func sessionHandler(deps Deps) echo.HandlerFunc {
	return func(c echo.Context) error {
		cookie, err := c.Cookie(deps.cookieName())
		if err != nil || cookie.Value == "" {
			return c.JSON(http.StatusUnauthorized, errorBody{Error: "no_session"})
		}
		sess, err := deps.Sessions.Resolve(c.Request().Context(), deps.DefaultTenant, cookie.Value)
		if err != nil {
			// Expired sessions are dead: clear the stale cookie so the
			// browser stops sending it.
			clearSessionCookie(c, deps)
			code := "no_session"
			if errors.Is(err, auth_session.ErrSessionExpired) {
				code = "session_expired"
			}
			return c.JSON(http.StatusUnauthorized, errorBody{Error: code})
		}
		return c.JSON(http.StatusOK, sessionBody{
			SID:        sess.ID.String(),
			User:       userBody{Username: sess.Username},
			ExpiresAt:  sess.ExpiresAt.Format(time.RFC3339),
			LastSeenAt: sess.LastSeenAt.Format(time.RFC3339),
		})
	}
}

// setSessionCookie writes the session cookie. A remember-me session gets
// a persistent cookie (Expires = absolute ceiling); a normal session gets
// a session cookie (cleared when the browser closes).
func setSessionCookie(c echo.Context, deps Deps, token string, sess auth_session.Session) {
	cookie := &http.Cookie{
		Name:     deps.cookieName(),
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   deps.Secure,
		SameSite: http.SameSiteLaxMode,
	}
	if sess.RememberMe {
		cookie.Expires = sess.ExpiresAt
	}
	c.SetCookie(cookie)
}

func clearSessionCookie(c echo.Context, deps Deps) {
	c.SetCookie(&http.Cookie{
		Name:     deps.cookieName(),
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   deps.Secure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
}

// setPendingCookie holds the short-lived between-steps MFA token. It is a
// session cookie (no Expires) — the token carries its own 5-minute expiry,
// and it should not outlive the browser session.
func setPendingCookie(c echo.Context, deps Deps, token string) {
	c.SetCookie(&http.Cookie{
		Name:     DefaultPendingCookie,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   deps.Secure,
		SameSite: http.SameSiteLaxMode,
	})
}

func clearPendingCookie(c echo.Context, deps Deps) {
	c.SetCookie(&http.Cookie{
		Name:     DefaultPendingCookie,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   deps.Secure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
}
