// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package itsm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	// wait is how long a system is waited for before it has failed to
	// answer.
	wait = 30 * time.Second
	// maxAnswer bounds what is read of one answer.
	maxAnswer = 16 << 20
)

// api is one system's HTTP API.
type api struct {
	name string
	base string
	http *http.Client
	// said reads the system's own words out of a refusal's body.
	said func(body []byte) string
}

func newAPI(name, base string, said func([]byte) string) (api, error) {
	u, err := url.Parse(base)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return api{}, fmt.Errorf("itsm: %s: its address is not an http(s) one", name)
	}
	return api{name: name, base: strings.TrimRight(base, "/"), http: &http.Client{Timeout: wait}, said: said}, nil
}

func (a api) refused(status int, format string, args ...any) error {
	return &RefusedError{Said: fmt.Sprintf(format, args...), Status: status}
}

// call asks path and reads the JSON answered into out, which an empty
// answer, and a 404 to a GET, leave as it is. It answers the response's
// headers.
func (a api) call(ctx context.Context, method, path string, authorize func(*http.Request), body, out any) (http.Header, error) {
	var sent io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("itsm: %s: %w", a.name, err)
		}
		sent = bytes.NewReader(raw)
	}
	if at, query, ok := strings.Cut(path, "?"); ok {
		// A space is %20 to all of them; not each reads a plus as one.
		path = at + "?" + strings.ReplaceAll(query, "+", "%20")
	}
	req, err := http.NewRequestWithContext(ctx, method, a.base+path, sent)
	if err != nil {
		return nil, fmt.Errorf("itsm: %s: %w", a.name, err)
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	authorize(req)
	status, header, raw, err := a.do(req)
	if err != nil {
		return nil, err
	}
	if status == http.StatusNotFound && method == http.MethodGet {
		return header, nil
	}
	if status < 200 || status > 299 {
		if words := a.said(raw); words != "" {
			return nil, a.refused(status, "%s answered %d: %s", a.name, status, words)
		}
		return nil, a.refused(status, "%s answered %d", a.name, status)
	}
	if len(raw) > 0 && out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			return nil, a.refused(status, "%s answered with something other than JSON", a.name)
		}
	}
	return header, nil
}

func (a api) do(req *http.Request) (int, http.Header, []byte, error) {
	res, err := a.http.Do(req)
	if err != nil {
		why := "could not be reached"
		var timeout net.Error
		if errors.As(err, &timeout) && timeout.Timeout() {
			why = "did not answer in time"
		}
		return 0, nil, nil, a.refused(0, "%s %s (%s://%s)", a.name, why, req.URL.Scheme, req.URL.Host)
	}
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxAnswer))
	if err != nil {
		return 0, nil, nil, a.refused(0, "%s broke off its answer", a.name)
	}
	return res.StatusCode, res.Header, raw, nil
}

// minutesSince is how many whole minutes ago t was, rounded up: how the
// systems are asked for what changed, so that no clock's zone comes in.
func minutesSince(t time.Time) int {
	return int((time.Since(t) + time.Minute - 1) / time.Minute)
}

// answersTo picks what a way's asks were given, the empty left out.
func answersTo(w Way, told map[string]string) map[string]string {
	given := map[string]string{}
	for _, a := range w.Asks {
		if v := strings.TrimSpace(told[a.Key]); v != "" {
			given[a.Key] = v
		}
	}
	return given
}

func firstOf(words ...string) string {
	for _, w := range words {
		if w != "" {
			return w
		}
	}
	return ""
}
