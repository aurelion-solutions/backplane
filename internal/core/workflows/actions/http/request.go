// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

// Package http ships the action http.request: one call to an outside
// service.
package http

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/aurelion-solutions/backplane/internal/core/workflows/registry"
)

const (
	// callTimeout is how long the service is waited for.
	callTimeout = 5 * time.Minute
	// answerMax is the most of an answer a step keeps: more would swell
	// every run that holds it.
	answerMax = 256 * 1024
	// whyMax is how much of a refusal is said.
	whyMax = 200
)

// Args is the call. A body that is text goes as it is, anything else as
// JSON.
type Args struct {
	URL     string            `json:"url"`
	Method  string            `json:"method,omitempty" jsonschema:"enum=GET,enum=POST,enum=PUT,enum=PATCH,enum=DELETE"`
	Headers map[string]string `json:"headers,omitempty"`
	Body    any               `json:"body,omitempty"`
}

// Result is the answer: its body read as JSON when the service says it is.
type Result struct {
	Status int `json:"status"`
	Body   any `json:"body"`
}

// Register hooks the action up. It is not repeatable: a call made twice is
// two calls.
func Register(r *registry.Registry) {
	client := &http.Client{Timeout: callTimeout}
	registry.MustRegister(r, "http", "request", false, func(a Args, ctx registry.ActionContext) (Result, error) {
		return request(client, a, ctx)
	}, registry.Outside, registry.WithSecrets)
}

// request fails on a status of 400 or over, and when no answer comes. Only
// the address's origin is said in a failure: its path may hold a secret.
func request(client *http.Client, a Args, ctx registry.ActionContext) (Result, error) {
	to, err := url.Parse(a.URL)
	if err != nil || to.Host == "" || to.Scheme != "http" && to.Scheme != "https" {
		return Result{}, errors.New("its url is no http or https address")
	}
	method := a.Method
	if method == "" {
		method = http.MethodGet
	}
	var body io.Reader
	asJSON := false
	if a.Body != nil {
		if method == http.MethodGet {
			return Result{}, errors.New("a GET carries no body")
		}
		text, isText := a.Body.(string)
		if !isText {
			raw, err := json.Marshal(a.Body)
			if err != nil {
				return Result{}, err
			}
			text, asJSON = string(raw), true
		}
		body = strings.NewReader(text)
	}
	said := method + " " + to.Scheme + "://" + to.Host
	req, err := http.NewRequestWithContext(ctx.Ctx, method, a.URL, body)
	if err != nil {
		return Result{}, fmt.Errorf("%s cannot be made", said)
	}
	for name, value := range a.Headers {
		req.Header.Set(name, value)
	}
	if asJSON && req.Header.Get("Content-Type") == "" {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := client.Do(req)
	if err != nil {
		var wrapped *url.Error
		if errors.As(err, &wrapped) {
			err = wrapped.Err
		}
		return Result{}, fmt.Errorf("%s did not answer: %w", said, err)
	}
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(res.Body, answerMax+1))
	if err != nil {
		return Result{}, fmt.Errorf("%s stopped answering: %w", said, err)
	}
	if len(raw) > answerMax {
		return Result{}, fmt.Errorf("%s answered more than %d KB", said, answerMax/1024)
	}
	if res.StatusCode >= http.StatusBadRequest {
		why := []rune(strings.TrimSpace(strings.ToValidUTF8(string(raw), "")))
		if len(why) > whyMax {
			why = why[:whyMax]
		}
		return Result{}, errors.New(strings.TrimSuffix(fmt.Sprintf("%s answered %d: %s", said, res.StatusCode, string(why)), ": "))
	}
	return Result{Status: res.StatusCode, Body: read(raw, res.Header.Get("Content-Type"))}, nil
}

func read(raw []byte, kind string) any {
	if len(raw) == 0 {
		return nil
	}
	var v any
	if strings.Contains(kind, "json") && json.Unmarshal(raw, &v) == nil {
		return v
	}
	// Postgres keeps no NUL.
	return string(bytes.ReplaceAll(bytes.ToValidUTF8(raw, []byte("�")), []byte{0}, nil))
}
