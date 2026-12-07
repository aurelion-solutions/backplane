// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package wire

import (
	"encoding/json"
	"fmt"
	"time"
)

// Heartbeat is a heartbeat's body: what the connector is and the public
// keys it holds. The keys prove nothing by themselves — the receiver
// compares them with the ones it derived at registration.
//
// Instance is which of the connector's running instances sent it; a
// connector that does not say leaves it empty. EveryInstance is set by
// a connector whose every instance takes each task.
//
// A connector does not say its tags: they are given at registration,
// and tags in a heartbeat are not read.
type Heartbeat struct {
	Kind          string   `json:"kind"`
	Software      string   `json:"software"`
	Operations    []string `json:"operations"`
	SigningKey    string   `json:"signingKey"`
	SealingKey    string   `json:"sealingKey"`
	Instance      string   `json:"instance"`
	EveryInstance bool     `json:"everyInstance"`
	// Target is what a target of the connector holds: the fields a
	// person gives a system it is sent to.
	Target []TargetField `json:"target"`
}

// The types a target's field may have; FieldList is a list of strings.
const (
	FieldString  = "string"
	FieldInteger = "integer"
	FieldBoolean = "boolean"
	FieldList    = "list"
)

// TargetField is one field of a connector's target. Secret says it is
// kept in the secret manager and never shown; Required that a target
// without it is refused.
type TargetField struct {
	Name     string `json:"name"`
	Type     string `json:"type"`
	Secret   bool   `json:"secret,omitempty"`
	Required bool   `json:"required,omitempty"`
}

// Task is a task's body: what to run and until when. Target is the
// operation's input, sealed for the one connector the task goes to.
type Task struct {
	Operation string    `json:"operation"`
	ExpiresAt time.Time `json:"expiresAt"`
	Target    []byte    `json:"target"`
	// ResultStorage asks the connector to put a large result in its
	// storage and answer with a reference to it.
	ResultStorage bool `json:"resultStorage,omitempty"`
}

// Taken is the body of the message a connector sends when it takes a
// task: which of its instances has it.
type Taken struct {
	Instance string `json:"instance"`
}

// How a task ended, as its result says. Anything but StatusOK comes
// with an Error. StatusTimeout means the connector stopped waiting, not
// that nothing happened: the operation may still have done its work.
const (
	StatusOK          = "ok"
	StatusRefused     = "refused"
	StatusAuth        = "auth"
	StatusUnreachable = "unreachable"
	StatusTimeout     = "timeout"
	StatusFailed      = "failed"
)

// Result is a result's body. A report cut in parts comes as several
// results, Part of Parts; a task that did not end ok has one, with Error.
// Instance is which of the connector's instances answers.
type Result struct {
	Status     string          `json:"status"`
	Instance   string          `json:"instance"`
	StartedAt  time.Time       `json:"startedAt"`
	FinishedAt time.Time       `json:"finishedAt"`
	Part       int             `json:"part"`
	Parts      int             `json:"parts"`
	Report     json.RawMessage `json:"report"`
	Error      *Error          `json:"error"`
}

// Error is why a task did not end ok.
type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Fetch is a fetch's body: the package a connector asks for, by the
// SHA-256 of its content in hex, and which of its instances waits for it.
type Fetch struct {
	SHA256   string `json:"sha256"`
	Instance string `json:"instance"`
}

// PackagePart is a package's body: one part of the content, Part of
// Parts. No parts at all is a package the backplane does not keep.
type PackagePart struct {
	SHA256 string `json:"sha256"`
	Part   int    `json:"part"`
	Parts  int    `json:"parts"`
	Data   []byte `json:"data"`
}

// Sender is who a message claims to be from, read before anything is
// checked — only to find the key to check it with. Never act on it
// without Read.
func Sender(raw []byte) (string, error) {
	var head struct {
		From string `json:"from"`
	}
	if err := json.Unmarshal(raw, &head); err != nil {
		return "", fmt.Errorf("%w: not an envelope", ErrUntrusted)
	}
	return head.From, nil
}

// TypeOf is the type a message claims, read before anything is checked
// — only to tell which reader it is for. Empty for what is no envelope.
// Never act on it without Read.
func TypeOf(raw []byte) string {
	var head struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(raw, &head); err != nil {
		return ""
	}
	return head.Type
}
