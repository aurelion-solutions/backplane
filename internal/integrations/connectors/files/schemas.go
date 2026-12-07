// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package files

import "encoding/json"

// MessageWire is a kept message as GET /connector-files answers it.
// Body is what the agent sent, untouched.
type MessageWire struct {
	Seq           int64           `json:"seq"`
	ID            string          `json:"id"`
	Connector     string          `json:"connector"`
	CorrelationID string          `json:"correlation_id"`
	SentAt        string          `json:"sent_at"`
	ReceivedAt    string          `json:"received_at"`
	Body          json.RawMessage `json:"body"`
}

const wireTime = "2006-01-02T15:04:05.999999Z07:00"

// NewMessageWire converts a kept message into the JSON shape.
func NewMessageWire(m *Message) MessageWire {
	return MessageWire{
		Seq:           m.Seq,
		ID:            m.ID.String(),
		Connector:     m.Connector,
		CorrelationID: m.CorrelationID,
		SentAt:        m.SentAt.UTC().Format(wireTime),
		ReceivedAt:    m.ReceivedAt.UTC().Format(wireTime),
		Body:          m.Body,
	}
}
