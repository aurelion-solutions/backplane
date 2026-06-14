// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package mail

import (
	"context"
	"net"
	"net/smtp"
	"strconv"
	"time"

	"github.com/google/uuid"
)

// SMTPConfig is the connection detail for the plain-SMTP backend. This is
// the universal, vendor-neutral transport — any mail server (Postfix, a
// corporate relay, or a hosted provider's SMTP endpoint) speaks it.
type SMTPConfig struct {
	Host string
	Port int
	// Username / Password enable PLAIN auth over the negotiated STARTTLS
	// connection. Leave both empty for an unauthenticated relay.
	Username string
	Password string
}

// SMTPSender delivers messages over SMTP via the standard library. The
// transport call and boundary generator are fields so a test can drive
// Send without a live server and assert on the exact wire bytes.
type SMTPSender struct {
	cfg         SMTPConfig
	from        Address // default sender when a Message leaves From unset
	send        func(addr string, a smtp.Auth, from string, to []string, msg []byte) error
	now         func() time.Time
	newBoundary func() string
}

// NewSMTPSender returns a sender bound to cfg, using net/smtp for delivery.
// from is the default sender applied to a Message that leaves From unset.
func NewSMTPSender(cfg SMTPConfig, from Address) *SMTPSender {
	return &SMTPSender{
		cfg:         cfg,
		from:        from,
		send:        smtp.SendMail,
		now:         time.Now,
		newBoundary: func() string { return "aurelion-" + uuid.NewString() },
	}
}

// Send implements Sender.
func (s *SMTPSender) Send(ctx context.Context, msg Message) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if msg.From.Email == "" {
		msg.From = s.from
	}
	if err := msg.Validate(); err != nil {
		return err
	}

	raw := buildMIME(msg, s.now(), s.newBoundary(), true)

	var auth smtp.Auth
	if s.cfg.Username != "" {
		auth = smtp.PlainAuth("", s.cfg.Username, s.cfg.Password, s.cfg.Host)
	}
	addr := net.JoinHostPort(s.cfg.Host, strconv.Itoa(s.cfg.Port))

	to := make([]string, len(msg.To))
	for i, a := range msg.To {
		to[i] = a.Email
	}
	return s.send(addr, auth, msg.From.Email, to, raw)
}

// RegisterSMTP wires the "smtp" backend into f. Connection detail and the
// default sender come from the active profile's Config at construction.
func RegisterSMTP(f *Factory) {
	f.Register("smtp", func(cfg Config) (Sender, error) {
		return NewSMTPSender(cfg.SMTP, cfg.From), nil
	})
}
