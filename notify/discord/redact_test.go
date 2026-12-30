// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package discord_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/golusoris/golusoris/notify"
	"github.com/golusoris/golusoris/notify/discord"
)

const fakeToken = "fake-token-value"

var errTransport = errors.New("test: transport broke")

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// requireAbsent fails when any formatting verb prints the credential.
func requireAbsent(t *testing.T, err error) {
	t.Helper()
	require.Error(t, err)
	for _, text := range []string{err.Error(), fmt.Sprintf("%+v", err), fmt.Sprintf("%#v", err)} {
		require.NotContains(t, text, fakeToken)
	}
}

// The webhook URL is itself the credential.
func TestSend_webhookURLKeptOutOfErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		hook   string
		prefix string
	}{
		{"transport error", "https://hooks.example.invalid/services/" + fakeToken, "notify/discord: post:"},
		{"invalid URL", "https://hooks.example.invalid/\x7f" + fakeToken, "notify/discord: new request:"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			rt := roundTripFunc(func(r *http.Request) (*http.Response, error) {
				return nil, fmt.Errorf("dial %s: %w", r.URL.String(), errTransport)
			})
			s, err := discord.NewSender(discord.Options{WebhookURL: tt.hook, HTTPClient: &http.Client{Transport: rt}})
			require.NoError(t, err)
			err = s.Send(context.Background(), notify.Message{Body: "hi"})
			requireAbsent(t, err)
			require.Contains(t, err.Error(), tt.prefix)
			if tt.prefix == "notify/discord: post:" {
				require.ErrorIs(t, err, errTransport)
			}
		})
	}
}
