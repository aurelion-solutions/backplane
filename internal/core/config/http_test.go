// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package config

import "testing"

func TestPortsAreTheManifestsWhenTheSettingsSayNothing(t *testing.T) {
	h, err := loadHTTP(fakeManager{})
	if err != nil {
		t.Fatalf("loadHTTP: %v", err)
	}
	if h.BackplaneAddr != ":8000" || h.PDPAddr != ":8100" {
		t.Errorf("listens on %q and %q, want :8000 and :8100", h.BackplaneAddr, h.PDPAddr)
	}
}

func TestPDPKeysAreLookedForWhereItsSettingsPutIt(t *testing.T) {
	sm := fakeManager{"http": `{"pdp_addr":":4020"}`}
	h, err := loadHTTP(sm)
	if err != nil {
		t.Fatalf("loadHTTP: %v", err)
	}
	o, err := loadOAuth(sm, h)
	if err != nil {
		t.Fatalf("loadOAuth: %v", err)
	}
	if o.JWKSURL != "http://localhost:4020/jwks.json" {
		t.Errorf("jwks url = %q, want pdp's own port", o.JWKSURL)
	}
	if h.BackplaneAddr != ":8000" {
		t.Errorf("backplane listens on %q: the address not named was not left alone", h.BackplaneAddr)
	}
}

func TestAnAddressWithoutAPortIsRefused(t *testing.T) {
	if _, err := loadHTTP(fakeManager{"http": `{"backplane_addr":"4010"}`}); err == nil {
		t.Error("4010 taken as an address, want an error naming the setting")
	}
}
