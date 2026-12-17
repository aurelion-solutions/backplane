// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package http

import (
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/aurelion-solutions/backplane/internal/core/workflows/registry"
)

func call(t *testing.T, args map[string]any) (map[string]any, error) {
	t.Helper()
	r := registry.New()
	Register(r)
	return r.Dispatch("http", "request", args, registry.ActionContext{Ctx: t.Context()})
}

func TestACallBringsTheAnswerBack(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if r.Method != http.MethodPost || r.Header.Get("X-Key") != "k" || r.Header.Get("Content-Type") != "application/json" || string(body) != `{"a":1}` {
			t.Errorf("asked %s %v with %s", r.Method, r.Header, body)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id": 7}`))
	}))
	defer srv.Close()
	got, err := call(t, map[string]any{"url": srv.URL, "method": "POST", "headers": map[string]any{"X-Key": "k"}, "body": map[string]any{"a": 1}})
	if err != nil || !reflect.DeepEqual(got, map[string]any{"status": 200.0, "body": map[string]any{"id": 7.0}}) {
		t.Fatalf("got %v (%v)", got, err)
	}
}

func TestACallThatFailsSaysWhyButNotTheAddress(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/long/hush" {
			_, _ = w.Write(make([]byte, answerMax+1))
			return
		}
		http.Error(w, "no such room", http.StatusNotFound)
	}))
	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	defer srv.Close()
	for at, why := range map[string]string{
		srv.URL + "/hush":      "answered 404: no such room",
		srv.URL + "/long/hush": "more than 256 KB",
		gone.URL + "/hush":     "did not answer",
		"ftp://host/hush":      "no http or https address",
	} {
		_, err := call(t, map[string]any{"url": at})
		if err == nil || !strings.Contains(err.Error(), why) || strings.Contains(err.Error(), "hush") {
			t.Errorf("want %q, got: %v", why, err)
		}
	}
}
