// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

// Package actions ships the action mail.send: one letter in plain text.
package actions

import (
	"errors"

	"github.com/aurelion-solutions/backplane/internal/core/workflows/registry"
	"github.com/aurelion-solutions/backplane/internal/platform/mail"
)

// Args is the letter.
type Args struct {
	To      []string `json:"to" jsonschema:"minItems=1"`
	Subject string   `json:"subject" jsonschema:"minLength=1"`
	Text    string   `json:"text" jsonschema:"minLength=1"`
}

// Result counts the addresses it went to.
type Result struct {
	Sent int `json:"sent"`
}

// Register hooks the action up. It is not repeatable: a letter sent twice
// is two letters.
func Register(r *registry.Registry, sender mail.Sender, from mail.Address) {
	registry.MustRegister(r, "mail", "send", false, func(a Args, ctx registry.ActionContext) (Result, error) {
		m := mail.Message{From: from, Subject: a.Subject, Text: a.Text}
		for _, to := range a.To {
			m.To = append(m.To, mail.Address{Email: to})
		}
		err := sender.Send(ctx.Ctx, m)
		if errors.Is(err, mail.ErrNotImplemented) {
			err = errors.New("the mail service the settings name is not implemented")
		}
		return Result{Sent: len(m.To)}, err
	}, registry.Outside)
}
