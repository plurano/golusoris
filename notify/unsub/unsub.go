// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

// Package unsub implements RFC 8058 one-click unsubscribe and a
// per-email suppression list.
//
// Apps generate a signed unsubscribe URL, include it in the
// List-Unsubscribe header, and mount the handler at the same path.
// On click the email is added to the suppression list; the Notifier
// checks suppression before sending.
//
// Usage:
//
//	svc, err := unsub.New(store, []byte(secret))
//
//	// When building an email:
//	url := svc.URL("https://app.example.com/unsubscribe", "user@example.com")
//	// Set header: List-Unsubscribe: <url>, <mailto:unsubscribe@app.example.com>
//	// Set header: List-Unsubscribe-Post: List-Unsubscribe=One-Click
//
//	// Mount the handler:
//	mux.Handle("/unsubscribe", svc.Handler())
package unsub

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"strings"

	"github.com/plurano/golusoris/core/validate"
	tokenhash "github.com/plurano/golusoris/hash"
)

// maxUnsubBytes caps form-encoded request bodies on the unsubscribe
// endpoint. Real requests are well under 1 KiB; 4 KiB is generous.
const maxUnsubBytes = 4 << 10

// Store persists the suppression list.
type Store interface {
	// Add adds email to the suppression list.
	Add(ctx context.Context, email string) error
	// IsSuppressed returns true if email is suppressed.
	IsSuppressed(ctx context.Context, email string) (bool, error)
	// Remove removes email from the suppression list (re-subscribe).
	Remove(ctx context.Context, email string) error
}

// Service generates unsubscribe URLs and handles click-through.
type Service struct {
	store  Store
	secret []byte
}

// ErrStoreRequired reports a nil suppression store.
var ErrStoreRequired = errors.New("unsub: store is required")

// New returns a Service. The store must be non-nil and secret must contain at
// least 32 bytes. The service clones secret so caller mutation cannot invalidate
// existing unsubscribe URLs.
func New(store Store, secret []byte) (*Service, error) {
	if validate.IsNil(store) {
		return nil, ErrStoreRequired
	}
	if err := tokenhash.ValidateHMACSHA256Key(secret); err != nil {
		return nil, fmt.Errorf("unsub: secret: %w", err)
	}
	return &Service{store: store, secret: append([]byte(nil), secret...)}, nil
}

// URL returns a signed one-click unsubscribe URL for email.
// baseURL is the mounted path of [Handler] (e.g.
// "https://app.example.com/unsubscribe").
func (s *Service) URL(baseURL, email string) string {
	sig := s.sign(email)
	return baseURL + "?email=" + url.QueryEscape(email) + "&sig=" + url.QueryEscape(sig)
}

// Handler handles GET (browser click) and POST (RFC 8058 one-click
// from MUA). On valid request the email is suppressed and a 200
// response is returned.
func (s *Service) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.store == nil {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxUnsubBytes)
		email := r.FormValue("email")
		sig := r.FormValue("sig")
		if email == "" || sig == "" {
			http.Error(w, "invalid request", http.StatusBadRequest)
			return
		}
		if !hmac.Equal([]byte(s.sign(email)), []byte(sig)) {
			http.Error(w, "invalid signature", http.StatusForbidden)
			return
		}
		if err := s.store.Add(r.Context(), strings.ToLower(email)); err != nil {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if _, err := fmt.Fprintf(w, "You have been unsubscribed from %s.", html.EscapeString(email)); err != nil {
			return // headers already sent; the client went away
		}
	})
}

// IsSuppressed returns true if email is on the suppression list.
// Use before sending to avoid re-emailing unsubscribed users.
func (s *Service) IsSuppressed(ctx context.Context, email string) (bool, error) {
	if s.store == nil {
		return false, ErrStoreRequired
	}
	ok, err := s.store.IsSuppressed(ctx, strings.ToLower(email))
	if err != nil {
		return false, fmt.Errorf("unsub: check: %w", err)
	}
	return ok, nil
}

func (s *Service) sign(email string) string {
	h := hmac.New(sha256.New, s.secret)
	h.Write([]byte(strings.ToLower(email)))
	return base64.RawURLEncoding.EncodeToString(h.Sum(nil))
}
