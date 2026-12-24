// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package fcm

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"net/http"
	"testing"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/jwt"

	"github.com/golusoris/golusoris/notify"
)

func TestNewSenderClonesAndBoundsInjectedClient(t *testing.T) {
	t.Parallel()
	injected := &http.Client{}
	sender, err := NewSender(Options{
		ServiceAccount: &ServiceAccount{
			ProjectID: "project", ClientEmail: "sender@example.test", PrivateKey: "test",
		},
		HTTPClient: injected,
	})
	if err != nil {
		t.Fatal(err)
	}
	if sender.hc == injected {
		t.Fatal("NewSender retained caller-owned client")
	}
	if injected.Timeout != 0 || sender.hc.Timeout != notify.DefaultRequestTimeout {
		t.Fatalf("injected/sender timeout = %v/%v", injected.Timeout, sender.hc.Timeout)
	}
	if sender.maxResponseBytes != defaultMaxResponseBytes {
		t.Fatalf("max response bytes = %d, want %d", sender.maxResponseBytes, defaultMaxResponseBytes)
	}
	if sender.hc.Timeout != notify.DefaultRequestTimeout {
		t.Fatalf("timeout = %v, want %v", sender.hc.Timeout, notify.DefaultRequestTimeout)
	}
}

var errStopRequest = errors.New("stop request")

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

// TestJWTTokenRequestDropsContext shows why fetchToken attaches the context to the token request itself.
func TestJWTTokenRequestDropsContext(t *testing.T) {
	t.Parallel()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	type markerKey struct{}
	requests := 0
	hc := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		requests++
		if req.Context().Value(markerKey{}) != nil {
			t.Error("token request carries the caller's context; fetchToken no longer needs withContext")
		}
		return nil, errStopRequest
	})}
	conf := &jwt.Config{
		Email: "sender@example.test", TokenURL: "https://token.example.test",
		PrivateKey: pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}),
	}
	ctx := context.WithValue(context.WithValue(t.Context(), markerKey{}, true), oauth2.HTTPClient, hc)
	if _, err := conf.TokenSource(ctx).Token(); err == nil || requests != 1 {
		t.Fatalf("Token() = %v after %d requests, want one stopped request", err, requests)
	}
}
