// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package gotify_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/golusoris/golusoris/notify"
	"github.com/golusoris/golusoris/notify/gotify"
)

const fakeToken = "fake-token-value"

var errTransport = errors.New("test: transport broke")

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// requireAbsent fails when any formatting verb prints the credential.
func requireAbsent(t *testing.T, err error, secrets ...string) {
	t.Helper()
	require.Error(t, err)
	for _, text := range []string{err.Error(), fmt.Sprintf("%+v", err), fmt.Sprintf("%#v", err)} {
		for _, secret := range secrets {
			require.NotContains(t, text, secret)
		}
	}
}

func send(t *testing.T, opts gotify.Options) error {
	t.Helper()
	s, err := gotify.NewSender(opts)
	require.NoError(t, err)
	return s.Send(context.Background(), notify.Message{Body: "hi"})
}

func TestSend_transportErrorKeepsTokenOut(t *testing.T) {
	t.Parallel()
	rt := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return nil, fmt.Errorf("dial %s: %w", r.URL.String(), errTransport)
	})
	err := send(t, gotify.Options{
		ServerURL: "https://gotify.example.invalid", AppToken: fakeToken,
		HTTPClient: &http.Client{Transport: rt},
	})
	requireAbsent(t, err, fakeToken)
	require.ErrorIs(t, err, errTransport)
	require.Contains(t, err.Error(), "notify/gotify: post:")
}

func TestSend_successAndCancel(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)
	opts := gotify.Options{ServerURL: srv.URL, AppToken: fakeToken}
	require.NoError(t, send(t, opts))

	s, err := gotify.NewSender(opts)
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err = s.Send(ctx, notify.Message{Body: "hi"})
	requireAbsent(t, err, fakeToken)
	require.ErrorIs(t, err, context.Canceled)
}

// Invalid URLs, redirects and escaped tokens keep the token out as well.
func TestSend_boundaryKeepsTokenOut(t *testing.T) {
	t.Parallel()
	const awkward = "fake token&value=1"
	loop := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, r.URL.RequestURI(), http.StatusTemporaryRedirect)
	})
	malformed := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", "http://[::1/?token="+fakeToken)
		w.WriteHeader(http.StatusFound)
	})
	tests := []struct {
		name    string
		handler http.Handler
		server  string // overrides the test server URL when set
		token   string
		secrets []string
		prefix  string
	}{
		{
			"control character in server URL", nil, "https://fake-host\x7fvalue.invalid", fakeToken,
			[]string{"fake-host", "value.invalid", fakeToken},
			"notify/gotify: new request:",
		},
		{"redirect loop", loop, "", fakeToken, []string{fakeToken}, "notify/gotify: post:"},
		{"malformed location", malformed, "", fakeToken, []string{fakeToken}, "notify/gotify: post:"},
		{
			"needs escaping", loop, "", awkward,
			[]string{awkward, url.QueryEscape(awkward), url.PathEscape(awkward), "fake%20token"},
			"notify/gotify: post:",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			server := tt.server
			if tt.handler != nil {
				srv := httptest.NewServer(tt.handler)
				t.Cleanup(srv.Close)
				server = srv.URL
			}
			err := send(t, gotify.Options{ServerURL: server, AppToken: tt.token})
			requireAbsent(t, err, tt.secrets...)
			require.True(t, strings.HasPrefix(err.Error(), tt.prefix), err.Error())
		})
	}
}
