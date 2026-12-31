// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package cdc_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/golusoris/golusoris/outbox"
	outboxcdc "github.com/golusoris/golusoris/outbox/cdc"
)

const fakeToken = "fake-token-value"

type redactRoundTrip func(*http.Request) (*http.Response, error)

func (f redactRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// A webhook sink URL often embeds a credential; neither the Do error nor the
// new-request error may repeat it.
func TestWebhookSink_sendErrorKeepsTokenOut(t *testing.T) {
	t.Parallel()
	errTransport := errors.New("test: transport broke")
	rt := redactRoundTrip(func(r *http.Request) (*http.Response, error) {
		return nil, fmt.Errorf("dial %s: %w", r.URL.String(), errTransport)
	})
	tests := []struct {
		name   string
		target string
		prefix string
	}{
		{"do error", "https://hooks.example.invalid/in/" + fakeToken + "?key=" + fakeToken, "webhook sink: do:"},
		{"new request error", "https://hooks.example.invalid/\x7f" + fakeToken, "webhook sink: new request:"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			sink := outboxcdc.NewWebhookSink(tt.target, outboxcdc.WithWebhookHTTPClient(&http.Client{Transport: rt}))
			err := sink.Send(context.Background(), outbox.Event{})
			require.Error(t, err)
			for _, text := range []string{err.Error(), fmt.Sprintf("%+v", err), fmt.Sprintf("%#v", err)} {
				require.NotContains(t, text, fakeToken)
			}
			require.Contains(t, err.Error(), tt.prefix)
			if tt.prefix == "webhook sink: do:" {
				require.ErrorIs(t, err, errTransport)
			}
		})
	}
}
