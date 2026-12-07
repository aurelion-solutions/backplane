// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package wire

import (
	"bytes"
	"crypto/ed25519"
	"crypto/hkdf"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/nacl/box"
)

// sharedVector is one envelope signed with the seed 0x01…0x20. The
// connectors and the Atlas dashboard check the very same bytes: if the
// backplane ever canonicalises differently from them, this fails.
const sharedVector = `{"protocol":2,"type":"result","id":"0193b0c4-6a1e-7c3e-9a51-5f0e2b7c1d42","correlationId":"0193b0c4-5f02-7a11-8e0c-2d4b9f3a6e10","causationId":"0193b0c4-5f02-7a11-8e0c-2d4b9f3a6e10","from":"vcenter.msk-1","to":"dashboard","at":"2026-10-21T12:00:00Z","body":{"status":"ok","note":"é <ü> ☃","n":1.5e3},"signature":"E6yMMTfU7vWsg96ZU8la4R9LOqpQagysQ023ci4u08gk71wRW944WKenoEhI/OQsa5B2wfv5Rhs+cf334GBSDw=="}`

const sharedVectorKey = "ebVWLo/mVPlAeLES6KmLp5AfhTrmlb7X4OORC60ElmQ="

var sharedVectorAt = time.Date(2026, 10, 21, 12, 1, 0, 0, time.UTC)

func sharedKey(t *testing.T) ed25519.PublicKey {
	t.Helper()
	raw, err := base64.StdEncoding.DecodeString(sharedVectorKey)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func centerKey() ed25519.PrivateKey {
	return ed25519.NewKeyFromSeed(bytes.Repeat([]byte{0x42}, ed25519.SeedSize))
}

func TestReadAcceptsTheVectorConnectorsSign(t *testing.T) {
	e, err := Read([]byte(sharedVector), "vcenter.msk-1", Center, sharedKey(t), sharedVectorAt)
	if err != nil {
		t.Fatal(err)
	}
	if e.Type != TypeResult || e.CorrelationID != "0193b0c4-5f02-7a11-8e0c-2d4b9f3a6e10" {
		t.Fatalf("read %+v", e)
	}
}

func TestReadRefusesAChangedMessage(t *testing.T) {
	tampered := strings.Replace(sharedVector, `"status":"ok"`, `"status":"auth"`, 1)
	_, err := Read([]byte(tampered), "vcenter.msk-1", Center, sharedKey(t), sharedVectorAt)
	if !errors.Is(err, ErrUntrusted) {
		t.Fatalf("got %v", err)
	}
}

func TestReadRefusesAMessageFromAnotherSender(t *testing.T) {
	_, err := Read([]byte(sharedVector), "vcenter.ber-1", Center, sharedKey(t), sharedVectorAt)
	if !errors.Is(err, ErrUntrusted) {
		t.Fatalf("got %v", err)
	}
}

func TestReadRefusesAMessageReplayedAnHourLater(t *testing.T) {
	_, err := Read([]byte(sharedVector), "vcenter.msk-1", Center, sharedKey(t), sharedVectorAt.Add(time.Hour))
	if !errors.Is(err, ErrUntrusted) {
		t.Fatalf("got %v", err)
	}
}

func TestReadRefusesAnotherProtocolVersion(t *testing.T) {
	old := strings.Replace(sharedVector, `"protocol":2`, `"protocol":1`, 1)
	_, err := Read([]byte(old), "vcenter.msk-1", Center, sharedKey(t), sharedVectorAt)
	if !errors.Is(err, ErrUntrusted) {
		t.Fatalf("got %v", err)
	}
}

func TestASignedTaskIsReadByItsConnectorAndNoOther(t *testing.T) {
	key := centerKey()
	at := time.Date(2026, 12, 6, 10, 0, 0, 123456789, time.UTC)
	raw, err := Sign(Envelope{
		Type:          TypeTask,
		ID:            NewID(),
		CorrelationID: NewID(),
		From:          Center,
		To:            "linux.msk-1",
		At:            at,
		Body:          json.RawMessage(`{"operation":"collect"}`),
	}, key)
	if err != nil {
		t.Fatal(err)
	}
	public := key.Public().(ed25519.PublicKey)

	e, err := Read(raw, Center, "linux.msk-1", public, at)
	if err != nil {
		t.Fatal(err)
	}
	if e.Protocol != Version || !e.At.Equal(at.Truncate(time.Millisecond)) {
		t.Fatalf("read %+v", e)
	}
	if _, err := Read(raw, Center, "linux.ber-1", public, at); !errors.Is(err, ErrUntrusted) {
		t.Fatalf("another connector read it: %v", err)
	}
	if _, err := Read(raw, Center, "linux.msk-1", sharedKey(t), at); !errors.Is(err, ErrUntrusted) {
		t.Fatalf("checked against a foreign key: %v", err)
	}
}

func TestDerivedKeysMatchTheProtocolVector(t *testing.T) {
	// PROTOCOL.md, Keys: the secret of 32 bytes 0x07.
	keys, err := DeriveConnectorKeys(bytes.Repeat([]byte{0x07}, SecretSize))
	if err != nil {
		t.Fatal(err)
	}
	if got := keys.SigningBase64(); got != "J5xIVxWprgrDbrVzzKWYffpLaoBA3ut0B0x9oZY+jS8=" {
		t.Errorf("signing key %s", got)
	}
	if got := keys.SealingBase64(); got != "/BdevME0p4EgTYhAbvwKfTbsf7OYYttI97XKeAOD+kQ=" {
		t.Errorf("sealing key %s", got)
	}
}

func TestDeriveRefusesASecretOfTheWrongSize(t *testing.T) {
	if _, err := DeriveConnectorKeys([]byte("short")); !errors.Is(err, ErrBadSecret) {
		t.Fatalf("got %v", err)
	}
}

// connectorSealing is the private sealing key a connector derives from
// its secret — what only the connector holds.
func connectorSealing(t *testing.T, secret []byte) [32]byte {
	t.Helper()
	raw, err := hkdf.Key(sha256.New, secret, nil, "aurelion connector sealing", 32)
	if err != nil {
		t.Fatal(err)
	}
	var private [32]byte
	copy(private[:], raw)
	return private
}

func TestASealedTargetOpensOnlyForItsConnector(t *testing.T) {
	ours := bytes.Repeat([]byte{0x07}, SecretSize)
	theirs := bytes.Repeat([]byte{0x08}, SecretSize)
	oursKeys, _ := DeriveConnectorKeys(ours)
	theirsKeys, _ := DeriveConnectorKeys(theirs)

	sealed, err := SealTarget([]byte(`{"password":"s3cret"}`), oursKeys.Sealing)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(sealed, []byte("s3cret")) {
		t.Fatal("the sealed target shows its content")
	}

	oursPrivate := connectorSealing(t, ours)
	opened, ok := box.OpenAnonymous(nil, sealed, &oursKeys.Sealing, &oursPrivate)
	if !ok || string(opened) != `{"password":"s3cret"}` {
		t.Fatalf("its own connector opened %q, %v", opened, ok)
	}
	theirsPrivate := connectorSealing(t, theirs)
	if _, ok := box.OpenAnonymous(nil, sealed, &theirsKeys.Sealing, &theirsPrivate); ok {
		t.Fatal("another connector opened it")
	}
}

func TestARegistrationStringCarriesWhatItsKeysWereDerivedFrom(t *testing.T) {
	center := centerKey().Public().(ed25519.PublicKey)
	reg, err := NewRegistration("vcenter.msk-1", center)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := ParseRegistration(reg.Text)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Name != "vcenter.msk-1" || !parsed.Center.Equal(center) {
		t.Fatalf("parsed %+v", parsed)
	}
	derived, err := DeriveConnectorKeys(parsed.Secret)
	if err != nil {
		t.Fatal(err)
	}
	if !derived.Signing.Equal(reg.Keys.Signing) || derived.Sealing != reg.Keys.Sealing {
		t.Fatal("the connector would derive other keys than the backplane stored")
	}
}

func TestRegisteringANameAgainGivesOtherKeys(t *testing.T) {
	center := centerKey().Public().(ed25519.PublicKey)
	first, _ := NewRegistration("vcenter.msk-1", center)
	second, _ := NewRegistration("vcenter.msk-1", center)
	if first.Text == second.Text || first.Keys.Signing.Equal(second.Keys.Signing) {
		t.Fatal("the old registration string would still work")
	}
}

func TestNewRegistrationRefusesABadName(t *testing.T) {
	center := centerKey().Public().(ed25519.PublicKey)
	for _, name := range []string{"", "VCenter", "a:b", "a..b", "-a", "a b"} {
		if _, err := NewRegistration(name, center); !errors.Is(err, ErrBadName) {
			t.Errorf("%q: got %v", name, err)
		}
	}
}

func TestParseRegistrationNeverShowsTheSecret(t *testing.T) {
	secret := base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{0x07}, SecretSize))
	for _, text := range []string{
		"au_v2:a:" + secret + ":x",
		"au_v1:a:" + secret,
		"au_v1:A:" + secret + ":x",
		"au_v1:a:" + secret + ":not-a-key",
		"au_v1:a:c2hvcnQ:" + secret,
	} {
		_, err := ParseRegistration(text)
		if !errors.Is(err, ErrBadRegistration) {
			t.Errorf("%q: got %v", text, err)
			continue
		}
		if strings.Contains(err.Error(), secret) {
			t.Errorf("the error shows the secret: %v", err)
		}
	}
}
