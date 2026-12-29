// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package hash_test

import (
	"encoding/hex"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/plurano/golusoris/hash"
)

func TestSHA256(t *testing.T) {
	t.Parallel()
	got := hash.SHA256([]byte("hello"))
	// known SHA-256 of "hello"
	want := "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824"
	if got != want {
		t.Fatalf("SHA256: got %q want %q", got, want)
	}
}

func TestSHA256Reader(t *testing.T) {
	t.Parallel()
	got, err := hash.SHA256Reader(strings.NewReader("hello"))
	if err != nil {
		t.Fatal(err)
	}
	want := "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824"
	if got != want {
		t.Fatalf("SHA256Reader: got %q want %q", got, want)
	}
}

func TestBLAKE3(t *testing.T) {
	t.Parallel()
	got := hash.BLAKE3([]byte("hello"))
	if len(got) != 64 { // 32 bytes = 64 hex chars
		t.Fatalf("BLAKE3: unexpected length %d", len(got))
	}
	// Verify consistency.
	if hash.BLAKE3([]byte("hello")) != got {
		t.Fatal("BLAKE3 not deterministic")
	}
}

func TestXX64(t *testing.T) {
	t.Parallel()
	got := hash.XX64([]byte("hello"))
	if len(got) != 16 {
		t.Fatalf("XX64: unexpected length %d", len(got))
	}
	if hash.XX64([]byte("hello")) != got {
		t.Fatal("XX64 not deterministic")
	}
}

func TestETag(t *testing.T) {
	t.Parallel()
	etag := hash.ETag([]byte("hello"))
	if len(etag) < 3 || etag[0] != '"' || etag[len(etag)-1] != '"' {
		t.Fatalf("ETag not quoted: %q", etag)
	}
}

func TestDifferentInputsDifferentHashes(t *testing.T) {
	t.Parallel()
	if hash.SHA256([]byte("a")) == hash.SHA256([]byte("b")) {
		t.Fatal("SHA256 collision")
	}
	if hash.XX64([]byte("a")) == hash.XX64([]byte("b")) {
		t.Fatal("XX64 collision")
	}
	if hash.BLAKE3([]byte("a")) == hash.BLAKE3([]byte("b")) {
		t.Fatal("BLAKE3 collision")
	}
}

func TestValidateHMACSHA256KeyBoundaries(t *testing.T) {
	t.Parallel()
	if err := hash.ValidateHMACSHA256Key(make([]byte, hash.HMACSHA256MinKeyBytes-1)); !errors.Is(err, hash.ErrWeakHMACSHA256Key) {
		t.Fatalf("short key error = %v", err)
	}
	if err := hash.ValidateHMACSHA256Key(make([]byte, hash.HMACSHA256MinKeyBytes)); err != nil {
		t.Fatalf("exact-size key rejected: %v", err)
	}
}

func TestSHA256File(t *testing.T) {
	t.Parallel()
	f, err := os.CreateTemp(t.TempDir(), "hash-*.txt")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString("hello")
	_ = f.Close()

	got, err := hash.SHA256File(f.Name())
	if err != nil {
		t.Fatalf("SHA256File: %v", err)
	}
	want := hash.SHA256([]byte("hello"))
	if got != want {
		t.Fatalf("SHA256File = %q, want %q", got, want)
	}
}

func TestBLAKE3Reader(t *testing.T) {
	t.Parallel()
	got, err := hash.BLAKE3Reader(strings.NewReader("hello"))
	if err != nil {
		t.Fatal(err)
	}
	if got != hash.BLAKE3([]byte("hello")) {
		t.Fatalf("BLAKE3Reader mismatch: %q", got)
	}
}

// TestHMACSHA256 checks against RFC 4231 test case 1 (known key/data →
// known digest), so any accidental change to the hash construction is
// caught immediately.
func TestHMACSHA256(t *testing.T) {
	t.Parallel()
	key, err := hex.DecodeString("0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b")
	if err != nil {
		t.Fatal(err)
	}
	got := hash.HMACSHA256(key, []byte("Hi There"))
	want := "b0344c61d8db38535ca8afceaf0bf12b881dc200c9833da726e9376c2e32cff7"
	if hex.EncodeToString(got) != want {
		t.Fatalf("HMACSHA256: got %x want %s", got, want)
	}
}

func TestHMACSHA256DifferentSecretsDifferentDigests(t *testing.T) {
	t.Parallel()
	data := []byte("token")
	a := hash.HMACSHA256([]byte("secret-a"), data)
	b := hash.HMACSHA256([]byte("secret-b"), data)
	if hex.EncodeToString(a) == hex.EncodeToString(b) {
		t.Fatal("HMACSHA256: different secrets produced the same digest")
	}
}

func TestXX64Reader(t *testing.T) {
	t.Parallel()
	got, err := hash.XX64Reader(strings.NewReader("hello"))
	if err != nil {
		t.Fatal(err)
	}
	if got != hash.XX64([]byte("hello")) {
		t.Fatalf("XX64Reader mismatch: %q", got)
	}
}
