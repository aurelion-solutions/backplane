// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package config

import (
	"slices"
	"testing"
)

func TestAWorkerIsWhatItsEntrySays(t *testing.T) {
	workers, err := loadWorkers(fakeManager{"workers": `{"mail":{"slots":2,"tags":["mail","site=fra-1"]},"plain":{}}`})
	if err != nil {
		t.Fatalf("loadWorkers: %v", err)
	}
	mail, err := workers.Named("mail")
	if err != nil {
		t.Fatalf("mail: %v", err)
	}
	if mail.Slots != 2 || !slices.Equal(mail.Tags, []string{"mail", "site=fra-1"}) {
		t.Errorf("mail = %+v, want 2 slots and both labels", mail)
	}
	if plain, err := workers.Named("plain"); err != nil || plain.Slots != 4 {
		t.Errorf("plain = %+v, %v, want 4 slots when none are said", plain, err)
	}
}

func TestTheDefaultWorkerNeedsNoEntryAndAMistypedOneIsRefused(t *testing.T) {
	workers, err := loadWorkers(fakeManager{})
	if err != nil {
		t.Fatalf("loadWorkers: %v", err)
	}
	if w, err := workers.Named(DefaultWorker); err != nil || w.Slots != 4 || len(w.Tags) != 0 {
		t.Errorf("default = %+v, %v, want 4 slots and no labels", w, err)
	}
	if _, err := workers.Named("mial"); err == nil {
		t.Error("a worker nobody described was started, want an error naming it")
	}
}
