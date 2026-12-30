// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

// Package out provides outbound webhook delivery with HMAC-SHA256 signing,
// exponential-backoff retry, dead-letter queue, and replay.
//
// Usage:
//
//	dispatcher := out.New(store, out.Options{}, logger, clk)
//
//	// Deliver to all active endpoints subscribed to "order.created":
//	err := dispatcher.Dispatch(ctx, "order.created", payload)
//
//	// Re-deliver a dead-lettered delivery:
//	err = dispatcher.Replay(ctx, deliveryID)
//
// The signing format is "sha256=<hex>" in [SignHeader] (default
// "X-Webhook-Signature"), matching [webhooks/in.HMAC].
package out

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"time"

	"github.com/jonboulle/clockwork"

	"github.com/golusoris/golusoris/core/clock"
	"github.com/golusoris/golusoris/core/retry"
	"github.com/golusoris/golusoris/core/validate"
	"github.com/golusoris/golusoris/internal/requesterr"
)

// Status is the delivery outcome.
type Status string

// Delivery status values.
const (
	StatusPending   Status = "pending"
	StatusDelivered Status = "delivered"
	StatusFailed    Status = "failed" // dead-lettered after all retries exhausted
)

// Endpoint is a registered webhook subscription.
type Endpoint struct {
	ID     string
	URL    string
	Secret string   // HMAC-SHA256 signing key
	Events []string // nil/empty = subscribe to all events
	Active bool
}

// Delivery records one outbound dispatch attempt.
type Delivery struct {
	ID         string
	EndpointID string
	Event      string
	Payload    []byte
	Attempts   int
	Status     Status
	StatusCode int // last HTTP response status code
	Error      string
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// Store persists endpoints and delivery records. Callers supply their own
// implementation (e.g. Postgres, in-memory for tests).
type Store interface {
	SaveEndpoint(ctx context.Context, e Endpoint) error
	FindEndpoint(ctx context.Context, id string) (Endpoint, error)
	// ListEndpoints returns endpoints whose Events list contains event,
	// or all active endpoints when event is empty.
	ListEndpoints(ctx context.Context, event string) ([]Endpoint, error)
	DeleteEndpoint(ctx context.Context, id string) error

	SaveDelivery(ctx context.Context, d Delivery) error
	FindDelivery(ctx context.Context, id string) (Delivery, error)
	ListDeadLetters(ctx context.Context) ([]Delivery, error)
}

// Options tunes delivery behaviour.
type Options struct {
	// MaxAttempts is the total number of attempts before dead-lettering.
	// Default: 5.
	MaxAttempts int
	// Timeout is the per-request HTTP timeout. Default: 10s.
	Timeout time.Duration
	// Backoff returns how long to wait before attempt n (0-indexed).
	// Default: exponential 1s, 2s, 4s, 8s, …, capped at 5m.
	Backoff func(attempt int) time.Duration
	// SignHeader is the request header carrying "sha256=<hex>".
	// Default: "X-Webhook-Signature".
	SignHeader string
	// AllowInsecureHTTP permits cleartext endpoint URLs. Default: false.
	AllowInsecureHTTP bool
	// AllowPrivateNetwork permits loopback, private, link-local, and other
	// non-public endpoint addresses. Default: false.
	AllowPrivateNetwork bool
}

func (o *Options) defaults() {
	if o.MaxAttempts <= 0 {
		o.MaxAttempts = 5
	}
	const maxAttempts = 100
	if o.MaxAttempts > maxAttempts {
		o.MaxAttempts = maxAttempts
	}
	if o.Timeout <= 0 {
		o.Timeout = 10 * time.Second
	}
	if o.Backoff == nil {
		o.Backoff = exponentialBackoff
	}
	if o.SignHeader == "" {
		o.SignHeader = "X-Webhook-Signature"
	}
}

func exponentialBackoff(attempt int) time.Duration {
	const maxBackoff = 5 * time.Minute
	if attempt >= 9 {
		return maxBackoff
	}
	d := time.Second << attempt // 1s, 2s, 4s, 8s, …
	if d > maxBackoff {
		return maxBackoff
	}
	return d
}

// Dispatcher signs and delivers outbound webhook payloads.
type Dispatcher struct {
	store  Store
	opts   Options
	client *http.Client
	clk    clock.Clock
	logger *slog.Logger
}

// New returns a Dispatcher. clk should be clock.NewFake() in tests.
func New(store Store, opts Options, logger *slog.Logger, clk clock.Clock) *Dispatcher {
	opts.defaults()
	if validate.IsNil(store) {
		store = nil
	}
	if validate.IsNil(clk) {
		clk = clockwork.NewRealClock()
	}
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	return &Dispatcher{
		store:  store,
		opts:   opts,
		client: newHTTPClient(opts),
		clk:    clk,
		logger: logger,
	}
}

// Dispatch marshals payload as JSON and delivers it to every active endpoint
// subscribed to event. Each delivery runs synchronously; wrap in a goroutine
// or a job queue for background delivery.
func (d *Dispatcher) Dispatch(ctx context.Context, event string, payload any) error {
	if d.store == nil {
		return errors.New("webhooks/out: store is required")
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("webhooks/out: marshal payload: %w", err)
	}

	endpoints, err := d.store.ListEndpoints(ctx, event)
	if err != nil {
		return fmt.Errorf("webhooks/out: list endpoints: %w", err)
	}

	var dispatchErr error
	for _, ep := range endpoints {
		if !ep.Active {
			continue
		}
		if err = d.dispatchEndpoint(ctx, ep, event, body); err != nil {
			d.logger.WarnContext(ctx, "webhooks/out: dispatch endpoint", "endpoint", ep.ID, "err", err)
			dispatchErr = errors.Join(dispatchErr, err)
		}
	}
	return dispatchErr
}

func (d *Dispatcher) dispatchEndpoint(ctx context.Context, ep Endpoint, event string, body []byte) error {
	id, err := newID()
	if err != nil {
		return err
	}
	now := d.clk.Now()
	delivery := Delivery{
		ID: id, EndpointID: ep.ID, Event: event, Payload: body,
		Status: StatusPending, CreatedAt: now, UpdatedAt: now,
	}
	if err = d.store.SaveDelivery(ctx, delivery); err != nil {
		return fmt.Errorf("webhooks/out: save initial delivery for endpoint %s: %w", ep.ID, err)
	}
	if err = d.deliver(ctx, ep, &delivery); err != nil {
		return fmt.Errorf("webhooks/out: deliver endpoint %s: %w", ep.ID, err)
	}
	return nil
}

// Replay re-delivers a dead-lettered delivery from scratch.
func (d *Dispatcher) Replay(ctx context.Context, deliveryID string) error {
	if d.store == nil {
		return errors.New("webhooks/out: store is required")
	}
	del, err := d.store.FindDelivery(ctx, deliveryID)
	if err != nil {
		return fmt.Errorf("webhooks/out: find delivery: %w", err)
	}
	ep, err := d.store.FindEndpoint(ctx, del.EndpointID)
	if err != nil {
		return fmt.Errorf("webhooks/out: find endpoint: %w", err)
	}
	del.Attempts = 0
	del.Status = StatusPending
	del.Error = ""
	return d.deliver(ctx, ep, &del)
}

// errAttemptFailed marks an attempt the endpoint did not acknowledge; the detail is del.Error.
var errAttemptFailed = errors.New("webhooks/out: attempt not acknowledged")

// deliver attempts delivery up to MaxAttempts times with exponential backoff.
func (d *Dispatcher) deliver(ctx context.Context, ep Endpoint, del *Delivery) error {
	sig := sign([]byte(ep.Secret), del.Payload)

	var storeErr error // a store failure ends the run and is returned as is
	attempt := func(attemptCtx context.Context) error {
		code, err := d.post(attemptCtx, ep.URL, del.ID, del.Event, sig, del.Payload)
		delivered, recordErr := d.recordAttempt(attemptCtx, del, code, err)
		switch {
		case recordErr != nil:
			storeErr = recordErr
			return recordErr
		case !delivered:
			return fmt.Errorf("%w: %s", errAttemptFailed, del.Error)
		}
		return nil
	}
	policy := retry.Policy{
		MaxAttempts: d.opts.MaxAttempts,
		Delay:       func(failed int) time.Duration { return d.opts.Backoff(failed - 1) },
		Retryable:   func(error) bool { return storeErr == nil },
	}

	err := retry.Do(ctx, attempt, policy, d.clk)
	switch {
	case err == nil:
		return nil
	case storeErr != nil:
		return storeErr
	case errors.Is(err, retry.ErrExhausted):
		return d.deadLetter(ctx, del)
	}
	return fmt.Errorf("webhooks/out: delivery %s: %w", del.ID, err)
}

// recordAttempt updates del with the outcome of one delivery attempt,
// persists it, and reports whether the delivery succeeded.
func (d *Dispatcher) recordAttempt(ctx context.Context, del *Delivery, code int, err error) (bool, error) {
	del.Attempts++
	del.UpdatedAt = d.clk.Now()
	del.StatusCode = code

	delivered := err == nil && code >= http.StatusOK && code < http.StatusMultipleChoices
	switch {
	case delivered:
		del.Status = StatusDelivered
		del.Error = ""
	case err != nil:
		del.Error = err.Error()
	default:
		del.Error = fmt.Sprintf("HTTP %d", code)
	}
	if saveErr := d.saveDelivery(ctx, del); saveErr != nil {
		return false, saveErr
	}
	return delivered, nil
}

// deadLetter marks del as permanently failed after all retries are
// exhausted and persists the final state.
func (d *Dispatcher) deadLetter(ctx context.Context, del *Delivery) error {
	del.Status = StatusFailed
	del.UpdatedAt = d.clk.Now()
	deadLetterErr := fmt.Errorf(
		"webhooks/out: delivery %s dead-lettered after %d attempts: %s",
		del.ID,
		del.Attempts,
		del.Error,
	)
	return errors.Join(deadLetterErr, d.saveDelivery(ctx, del))
}

func (d *Dispatcher) saveDelivery(ctx context.Context, del *Delivery) error {
	if err := d.store.SaveDelivery(ctx, *del); err != nil {
		return fmt.Errorf("webhooks/out: save delivery %s: %w", del.ID, err)
	}
	return nil
}

// post sends one signed delivery attempt and returns the status code; its errors never repeat the URL.
func (d *Dispatcher) post(ctx context.Context, endpointURL, deliveryID, event, sig string, body []byte) (int, error) {
	if err := validateEndpointURL(endpointURL, d.opts); err != nil {
		return 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpointURL, bytes.NewReader(body))
	if err != nil {
		return 0, fmt.Errorf("build request: %w", requesterr.Redact(err))
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(d.opts.SignHeader, "sha256="+sig)
	req.Header.Set("X-Webhook-Event", event)
	req.Header.Set("X-Webhook-Delivery", deliveryID)

	resp, err := d.client.Do(req)
	if err != nil {
		return 0, fmt.Errorf("send request: %w", requesterr.Redact(err, errNonPublicAddress))
	}
	// The endpoint has already answered with resp.StatusCode. Failing to
	// close the (unread) body is not a delivery failure and must not turn an
	// acknowledged delivery into a duplicate retry, so it is logged instead.
	if cerr := resp.Body.Close(); cerr != nil {
		d.logger.DebugContext(ctx, "webhooks/out: close response body", "delivery", deliveryID, "err", cerr)
	}
	return resp.StatusCode, nil
}

func newHTTPClient(opts Options) *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	if !opts.AllowPrivateNetwork {
		transport.Proxy = nil
		dialer := &publicDialer{resolver: net.DefaultResolver, dialer: &net.Dialer{}}
		transport.DialContext = dialer.dialContext
	}
	return &http.Client{
		Timeout:   opts.Timeout,
		Transport: transport,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

// validateEndpointURL accepts HTTPS URLs, and HTTP ones when opts allow them, without user information.
func validateEndpointURL(rawURL string, opts Options) error {
	parsed, err := url.ParseRequestURI(rawURL)
	if err != nil {
		return fmt.Errorf("webhooks/out: invalid endpoint URL: %w", requesterr.Redact(err))
	}
	if parsed.User != nil || parsed.Hostname() == "" {
		return errors.New("webhooks/out: endpoint URL must have a host and no user information")
	}
	if parsed.Scheme == "https" {
		return nil
	}
	if parsed.Scheme == "http" && opts.AllowInsecureHTTP {
		return nil
	}
	return fmt.Errorf("webhooks/out: endpoint URL scheme %q is not allowed", parsed.Scheme)
}

// errNonPublicAddress marks a dial refused because the host resolved to a non-public address.
var errNonPublicAddress = errors.New("webhooks/out: endpoint resolved to non-public address")

type publicDialer struct {
	resolver *net.Resolver
	dialer   *net.Dialer
}

// dialContext resolves the host and dials it only when every address is public.
func (d *publicDialer) dialContext(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, fmt.Errorf("webhooks/out: split endpoint address: %w", err)
	}
	addresses, err := d.resolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return nil, fmt.Errorf("webhooks/out: resolve endpoint host: %w", err)
	}
	const maxAddresses = 32
	if len(addresses) == 0 || len(addresses) > maxAddresses {
		return nil, fmt.Errorf("webhooks/out: endpoint resolved to %d addresses", len(addresses))
	}
	for _, addressIP := range addresses {
		if !addressIP.IsGlobalUnicast() || addressIP.IsPrivate() {
			return nil, fmt.Errorf("%w %s", errNonPublicAddress, addressIP)
		}
	}
	var dialErr error
	for _, addressIP := range addresses {
		var connection net.Conn
		connection, err = d.dialer.DialContext(ctx, network, net.JoinHostPort(addressIP.String(), port))
		if err == nil {
			return connection, nil
		}
		dialErr = errors.Join(dialErr, err)
	}
	return nil, fmt.Errorf("webhooks/out: dial endpoint: %w", dialErr)
}

// sign returns the hex-encoded HMAC-SHA256 of payload using secret.
func sign(secret, payload []byte) string {
	h := hmac.New(sha256.New, secret)
	h.Write(payload)
	return hex.EncodeToString(h.Sum(nil))
}

// newID returns a 16-byte random hex string suitable for delivery IDs.
func newID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("webhooks/out: rand.Read: %w", err)
	}
	return hex.EncodeToString(b), nil
}
