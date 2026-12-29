// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package secretparam_test

import (
	"testing"

	"github.com/golusoris/golusoris/httpx/internal/secretparam"
)

func TestSharedSet(t *testing.T) {
	t.Parallel()
	set := secretparam.Set(secretparam.Defaults(), []string{"Extra-Secret"})
	for _, name := range []string{"API_KEY", "access-token", "To_ken", "PIN", "password", "client_secret", "SECRET", "X-Plex-Token", "refresh_token", "id_token", "extra_secret"} {
		if _, ok := set[secretparam.CanonicalName(name)]; !ok {
			t.Errorf("secret %q absent", name)
		}
	}
	for _, name := range []string{"", "q", "tokenizer", "extra.secret"} {
		if _, ok := set[secretparam.CanonicalName(name)]; ok {
			t.Errorf("nonsecret %q present", name)
		}
	}
}

func TestDefaultsCallerOwned(t *testing.T) {
	t.Parallel()
	first := secretparam.Defaults()
	want := first[0]
	first[0] = "changed"
	if got := secretparam.Defaults()[0]; got != want {
		t.Fatalf("defaults = %q, want %q", got, want)
	}
}

// TestSignatureNames checks signed-URL parameter membership and separation from shared defaults.
func TestSignatureNames(t *testing.T) {
	t.Parallel()
	want := []string{"X-Amz-Signature", "X-Amz-Credential", "X-Amz-Security-Token", "sig", "X-Goog-Signature", "X-Goog-Credential"}
	got := secretparam.SignatureNames()
	if len(got) != len(want) {
		t.Fatalf("len(SignatureNames()) = %d, want %d", len(got), len(want))
	}
	signatures := secretparam.Set(got, nil)
	defaults := secretparam.Set(secretparam.Defaults(), nil)
	for _, name := range want {
		key := secretparam.CanonicalName(name)
		if _, ok := signatures[key]; !ok {
			t.Errorf("signature %q absent", name)
		}
		if _, ok := defaults[key]; ok {
			t.Errorf("signature %q present in Defaults()", name)
		}
	}
}

// TestSignatureNamesCallerOwned verifies mutating SignatureNames output leaves subsequent calls intact.
func TestSignatureNamesCallerOwned(t *testing.T) {
	t.Parallel()
	first := secretparam.SignatureNames()
	want := first[0]
	first[0] = "changed"
	if got := secretparam.SignatureNames()[0]; got != want {
		t.Fatalf("SignatureNames()[0] = %q, want %q", got, want)
	}
}
