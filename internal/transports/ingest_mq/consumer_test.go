// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package ingest_mq

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"

	amqp "github.com/rabbitmq/amqp091-go"
)

// opener takes a signed message only from "agent.web-1".
type opener struct{}

func (opener) Open(_ context.Context, raw []byte) (string, map[string]any, error) {
	if string(raw) != "signed by agent.web-1" {
		return "", nil, errors.New("not signed")
	}
	return "agent.web-1", map[string]any{"external_id": "m1"}, nil
}

func TestASignedDatasetTypeIsTakenOnlyFromItsOpener(t *testing.T) {
	s := newState(nil, slog.New(slog.NewTextHandler(io.Discard, nil)), map[string]Opener{"connector_files": opener{}})
	claims := amqp.Table{HeaderSource: "agent.db-1", HeaderCorrelationID: "c1"}

	key, rec, err := s.read(t.Context(), amqp.Delivery{RoutingKey: "connector_files", Headers: claims, Body: []byte("signed by agent.web-1")})
	if err != nil {
		t.Fatal(err)
	}
	if key.source != "agent.web-1" || rec["external_id"] != "m1" {
		t.Fatalf("the header was believed: %+v %v", key, rec)
	}

	_, _, err = s.read(t.Context(), amqp.Delivery{RoutingKey: "connector_files", Headers: claims, Body: []byte(`{"external_id":"m2"}`)})
	if err == nil {
		t.Fatal("an unsigned record of a signed dataset type was taken")
	}

	key, rec, err = s.read(t.Context(), amqp.Delivery{RoutingKey: "account", Headers: claims, Body: []byte(`{"external_id":"a1"}`)})
	if err != nil || key.source != "agent.db-1" || key.correlationID != "c1" || rec["external_id"] != "a1" {
		t.Fatalf("an unsigned dataset type: %+v %v %v", key, rec, err)
	}
}
