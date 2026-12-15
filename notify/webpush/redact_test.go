// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package webpush_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/golusoris/golusoris/notify"
	"github.com/golusoris/golusoris/notify/webpush"
)

const fakeToken = "fake-token-value"

var errTransport = errors.New("test: transport broke")

// requireAbsent fails when any formatting verb prints the credential.
func requireAbsent(t *testing.T, err error) {
	t.Helper()
	require.Error(t, err)
	for _, text := range []string{err.Error(), fmt.Sprintf("%+v", err), fmt.Sprintf("%#v", err)} {
		require.NotContains(t, text, fakeToken)
	}
}

// A push endpoint is a capability URL: whoever holds it can push to the browser.
func TestSender_endpointKeptOutOfErrors(t *testing.T) {
	t.Parallel()
	priv, pub, err := webpush.NewVAPIDKeys()
	require.NoError(t, err)
	s, err := webpush.NewSender(webpush.Options{
		VAPIDPublicKey: pub, VAPIDPrivateKey: priv,
		HTTPClient: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			return nil, fmt.Errorf("dial %s: %w", r.URL.String(), errTransport)
		})},
	})
	require.NoError(t, err)

	send := func(subscription string) error {
		return s.Send(context.Background(), notify.Message{
			Body: "payload", Metadata: map[string]string{"subscription": subscription},
		})
	}

	sendErr := send(stubSubscription(t, "https://push.example.invalid/send/"+fakeToken))
	requireAbsent(t, sendErr)
	require.ErrorIs(t, sendErr, errTransport)
	require.Contains(t, sendErr.Error(), "notify/webpush: send:")

	_, clientKey, err := webpush.NewVAPIDKeys()
	require.NoError(t, err)
	invalid, err := json.Marshal(map[string]any{
		"endpoint": "https://push.example.invalid/\x7f" + fakeToken,
		"keys": map[string]string{
			"p256dh": clientKey,
			"auth":   base64.RawURLEncoding.EncodeToString(make([]byte, 16)),
		},
	})
	require.NoError(t, err)
	parseErr := send(string(invalid))
	requireAbsent(t, parseErr)
	require.Contains(t, parseErr.Error(), "notify/webpush: endpoint:")

	_, encodeErr := webpush.EncodeSubscription("https://push.example.invalid/\x7f"+fakeToken, clientKey, "auth")
	requireAbsent(t, encodeErr)
}
