// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

// Package webpush sends browser push notifications via the Web Push
// Protocol (RFC 8030 / draft-ietf-webpush-encryption-08). It signs
// requests with VAPID (RFC 8292) so no Google/Mozilla API key is
// required.
//
// Usage:
//
//	// 1. Generate VAPID keys once (offline):
//	//      priv, pub, _ := webpush.NewVAPIDKeys()
//	//      → store priv securely; publish pub to browser subscribers.
//	// 2. Collect Subscription objects from client PushManager.subscribe().
//	// 3. Send:
//	s, _ := webpush.NewSender(webpush.Options{
//	    VAPIDPublicKey:  pub,
//	    VAPIDPrivateKey: priv,
//	    Subject:         "mailto:ops@example.com",
//	})
//	_ = s.Send(ctx, notify.Message{
//	    Body:     `{"title":"New message","body":"Hello"}`,
//	    Metadata: map[string]string{"subscription": encodedJSONSubscription},
//	})
//
// Message routing: [notify.Message.Metadata]["subscription"] carries
// the JSON-encoded subscription object produced by
// PushManager.subscribe(). This keeps the standard [notify.Message]
// shape while routing the payload to the right endpoint.
package webpush

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	wp "github.com/SherClockHolmes/webpush-go"

	gerr "github.com/golusoris/golusoris/core/errors"
	httpclient "github.com/golusoris/golusoris/httpx/client"
	"github.com/golusoris/golusoris/internal/requesterr"
	"github.com/golusoris/golusoris/notify"
)

// Options configures the Web Push sender.
type Options struct {
	// VAPIDPublicKey is a URL-safe-base64-encoded P-256 public key.
	// Required. Share with browser code that calls PushManager.subscribe.
	VAPIDPublicKey string `koanf:"vapid_public_key"`
	// VAPIDPrivateKey is a URL-safe-base64-encoded P-256 private key.
	// Required. Treat as a secret.
	VAPIDPrivateKey string `koanf:"vapid_private_key"`
	// Subject is the VAPID subject — an RFC 2368 mailto: URI or a URL
	// identifying the application server (e.g. "mailto:ops@example.com").
	// Required by some push services.
	Subject string `koanf:"subject"`
	// TTL is the max age (seconds) the push service may store the
	// message before delivery. Default 86400 (24h).
	TTL int `koanf:"ttl"`
	// Urgency signals delivery priority. Valid: "very-low", "low",
	// "normal" (default), "high".
	Urgency string `koanf:"urgency"`
	// Topic collapses older messages with the same topic. Optional.
	Topic string `koanf:"topic"`
	// HTTPClient is optional and cloned; a non-positive timeout becomes [notify.DefaultRequestTimeout].
	HTTPClient *http.Client
}

// Sender sends notify.Messages to browser push subscriptions.
type Sender struct {
	opts Options
	hc   *http.Client
}

// NewSender returns a Web Push sender.
func NewSender(opts Options) (*Sender, error) {
	if opts.VAPIDPublicKey == "" {
		return nil, errors.New("notify/webpush: vapid_public_key is required")
	}
	if opts.VAPIDPrivateKey == "" {
		return nil, errors.New("notify/webpush: vapid_private_key is required")
	}
	hc := httpclient.CloneBounded(opts.HTTPClient, notify.DefaultRequestTimeout)
	return &Sender{opts: opts, hc: hc}, nil
}

// Name implements [notify.Sender].
func (s *Sender) Name() string { return "webpush" }

// Send implements [notify.Sender]. The browser Subscription object must
// be JSON-encoded and placed in msg.Metadata["subscription"]. The push
// payload is msg.Body (use your own JSON / plain-text convention — the
// browser service worker sees it verbatim).
func (s *Sender) Send(ctx context.Context, msg notify.Message) (err error) {
	subJSON := msg.Metadata["subscription"]
	if subJSON == "" {
		return errors.New("notify/webpush: Metadata[\"subscription\"] is required (JSON-encoded PushSubscription)")
	}
	var sub wp.Subscription
	if uerr := json.Unmarshal([]byte(subJSON), &sub); uerr != nil {
		return fmt.Errorf("notify/webpush: subscription: %w", uerr)
	}
	if uerr := validateEndpoint(sub.Endpoint); uerr != nil {
		return uerr
	}
	if msg.Body == "" {
		return errors.New("notify/webpush: msg.Body required (payload sent verbatim to the service worker)")
	}

	ttl := s.opts.TTL
	if ttl == 0 {
		ttl = 86400
	}
	resp, err := wp.SendNotificationWithContext(ctx, []byte(msg.Body), &sub, &wp.Options{ //nolint:bodyclose // closed via gerr.CloseInto on the deferred line below
		HTTPClient:      s.hc,
		Subscriber:      s.opts.Subject,
		VAPIDPublicKey:  s.opts.VAPIDPublicKey,
		VAPIDPrivateKey: s.opts.VAPIDPrivateKey,
		TTL:             ttl,
		Urgency:         wp.Urgency(s.opts.Urgency),
		Topic:           s.opts.Topic,
	})
	if err != nil {
		return fmt.Errorf("notify/webpush: send: %w", requesterr.Redact(err))
	}
	defer gerr.CloseInto(resp.Body, &err, "notify/webpush: close response body")
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("notify/webpush: status %d", resp.StatusCode)
	}
	return nil
}

// NewVAPIDKeys generates a fresh VAPID keypair (URL-safe-base64 encoded
// P-256 keys). Store the private key as a secret; publish the public
// key to clients that call PushManager.subscribe(). Keys are stable
// per-origin — generate once and keep.
func NewVAPIDKeys() (privateKey, publicKey string, err error) {
	priv, pub, err := wp.GenerateVAPIDKeys()
	if err != nil {
		return "", "", fmt.Errorf("notify/webpush: generate: %w", err)
	}
	return priv, pub, nil
}

// EncodeSubscription validates an absolute HTTPS endpoint and returns a
// JSON-encoded Subscription for [notify.Message.Metadata].
func EncodeSubscription(endpoint, p256dh, auth string) (string, error) {
	if err := validateEndpoint(endpoint); err != nil {
		return "", err
	}
	sub := wp.Subscription{
		Endpoint: endpoint,
		Keys: wp.Keys{
			P256dh: p256dh,
			Auth:   auth,
		},
	}
	b, err := json.Marshal(sub)
	if err != nil {
		return "", fmt.Errorf("notify/webpush: encode: %w", err)
	}
	return string(b), nil
}

// validateEndpoint accepts only absolute HTTPS URLs; its errors never repeat the endpoint.
func validateEndpoint(raw string) error {
	endpoint, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("notify/webpush: endpoint: %w", requesterr.Redact(err))
	}
	if !strings.EqualFold(endpoint.Scheme, "https") || endpoint.Host == "" {
		return errors.New("notify/webpush: endpoint must be an absolute HTTPS URL")
	}
	return nil
}
