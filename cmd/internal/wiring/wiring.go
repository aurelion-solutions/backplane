// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

// Package wiring builds from the settings what more than one binary needs.
package wiring

import (
	"fmt"

	"github.com/aurelion-solutions/backplane/internal/core/config"
	"github.com/aurelion-solutions/backplane/internal/platform/itsm"
	"github.com/aurelion-solutions/backplane/internal/platform/mail"
)

// Mail is the mail service the settings name, and whom its letters come
// from.
func Mail(cfg config.Mail) (mail.Sender, mail.Address, error) {
	p, err := cfg.Active()
	if err != nil {
		return nil, mail.Address{}, fmt.Errorf("mail: %w", err)
	}
	from := mail.Address{Name: p.FromName, Email: p.FromEmail}
	f := mail.NewFactory()
	mail.RegisterFile(f)
	mail.RegisterSMTP(f)
	mail.RegisterResend(f)
	mail.RegisterPostmark(f)
	mail.RegisterSES(f)
	mail.RegisterSendGrid(f)
	mail.RegisterMailgun(f)
	sender, err := f.Get(p.Backend, mail.Config{
		From:      from,
		OutboxDir: p.OutboxDir,
		SMTP:      mail.SMTPConfig{Host: p.SMTP.Host, Port: p.SMTP.Port, Username: p.SMTP.Username, Password: p.SMTP.Password},
		APIKey:    p.APIKey,
	})
	if err != nil {
		return nil, from, fmt.Errorf("mail backend: %w", err)
	}
	return sender, from, nil
}

// ITSM is the outside system that keeps the incidents; nil when the
// backplane keeps them itself.
func ITSM(cfg config.ITSM) (itsm.System, error) {
	p, err := cfg.Active()
	if err != nil || p.Backend == config.ITSMLocal {
		return nil, err
	}
	return itsm.NewFactory().Get(p.Backend, itsm.Config{Jira: p.Jira, ServiceNow: p.ServiceNow, BMC: p.BMC})
}
