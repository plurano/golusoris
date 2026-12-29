// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

// Package mailgun sends transactional email via Mailgun's HTTP API.
//
// Raw HTTP — we don't pull in mailgun-go/v4 because its transitive deps
// are heavy and the wire format we need is small.
//
// Usage:
//
//	s, err := mailgun.NewSender(mailgun.Options{
//	    Domain: "mg.example.com",
//	    APIKey: os.Getenv("MAILGUN_API_KEY"),
//	    From:   "noreply@example.com",
//	})
//	notify.New(logger, notify.WithSender(s))
package mailgun

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	gerr "github.com/plurano/golusoris/core/errors"
	httpclient "github.com/plurano/golusoris/httpx/client"
	"github.com/plurano/golusoris/notify"
)

// DefaultEndpoint is Mailgun's US region REST API base.
const DefaultEndpoint = "https://api.mailgun.net/v3"

// EURegionEndpoint is the Mailgun EU region base.
const EURegionEndpoint = "https://api.eu.mailgun.net/v3"

// Options configures the Mailgun sender.
type Options struct {
	// Domain is the Mailgun sending domain (e.g. "mg.example.com"). Required.
	Domain string `koanf:"domain"`
	// APIKey is a Mailgun private API key. Required.
	APIKey string `koanf:"api_key"`
	// From is the default sender (RFC 5322 mailbox). Required.
	From string `koanf:"from"`
	// ReplyTo overrides the default reply-to header.
	ReplyTo string `koanf:"reply_to"`
	// Endpoint overrides the API base — default is [DefaultEndpoint]
	// (US); set [EURegionEndpoint] for EU-hosted accounts or an
	// httptest URL for tests.
	Endpoint string `koanf:"endpoint"`
	// HTTPClient is optional and cloned; a non-positive timeout becomes [notify.DefaultRequestTimeout].
	HTTPClient *http.Client
}

// Sender posts notify.Messages to Mailgun's /messages endpoint.
type Sender struct {
	opts     Options
	endpoint string
	hc       *http.Client
}

// NewSender returns a Mailgun sender. Returns an error if Domain, APIKey
// or From is empty.
func NewSender(opts Options) (*Sender, error) {
	if opts.Domain == "" {
		return nil, errors.New("notify/mailgun: domain is required")
	}
	if opts.APIKey == "" {
		return nil, errors.New("notify/mailgun: api_key is required")
	}
	if opts.From == "" {
		return nil, errors.New("notify/mailgun: from is required")
	}
	endpoint := opts.Endpoint
	if endpoint == "" {
		endpoint = DefaultEndpoint
	}
	hc := httpclient.CloneBounded(opts.HTTPClient, notify.DefaultRequestTimeout)
	return &Sender{opts: opts, endpoint: endpoint, hc: hc}, nil
}

// Name implements [notify.Sender].
func (s *Sender) Name() string { return "mailgun" }

// Send implements [notify.Sender]. Maps notify.Message to a Mailgun
// form-encoded POST. Requires HTML or Text.
func (s *Sender) Send(ctx context.Context, msg notify.Message) (err error) {
	if len(msg.To) == 0 {
		return errors.New("notify/mailgun: at least one recipient required")
	}
	if msg.HTML == "" && msg.Text == "" {
		return errors.New("notify/mailgun: html or text body required")
	}
	from := msg.From
	if from == "" {
		from = s.opts.From
	}
	form := buildForm(msg, from, s.opts.ReplyTo)

	target := strings.TrimRight(s.endpoint, "/") + "/" + s.opts.Domain + "/messages"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewBufferString(form.Encode()))
	if err != nil {
		return fmt.Errorf("notify/mailgun: new request: %w", err)
	}
	req.SetBasicAuth("api", s.opts.APIKey)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := s.hc.Do(req) //nolint:bodyclose // closed via gerr.CloseInto on the deferred line below
	if err != nil {
		return fmt.Errorf("notify/mailgun: post: %w", err)
	}
	defer gerr.CloseInto(resp.Body, &err, "notify/mailgun: close response body")
	if resp.StatusCode/100 != 2 {
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<10))
		return fmt.Errorf("notify/mailgun: status %d: %s", resp.StatusCode, respBody)
	}
	return nil
}

// buildForm maps a notify.Message to Mailgun's form-encoded /messages
// fields, including the h:Reply-To header field and the v:<key>
// user-variables Mailgun stores Metadata under (queryable in their
// event logs).
func buildForm(msg notify.Message, from, replyTo string) url.Values {
	form := url.Values{}
	form.Set("from", from)
	for _, to := range msg.To {
		form.Add("to", to)
	}
	for _, cc := range msg.CC {
		form.Add("cc", cc)
	}
	for _, bcc := range msg.BCC {
		form.Add("bcc", bcc)
	}
	form.Set("subject", msg.Subject)
	if msg.HTML != "" {
		form.Set("html", msg.HTML)
	}
	if msg.Text != "" {
		form.Set("text", msg.Text)
	}
	if replyTo != "" {
		form.Set("h:Reply-To", replyTo)
	}
	for k, v := range msg.Metadata {
		form.Set("v:"+k, v)
	}
	return form
}
