// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package out_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/jonboulle/clockwork"
	"github.com/stretchr/testify/require"

	"github.com/golusoris/golusoris/webhooks/out"
)

const fakeToken = "fake-token-value"

// Delivery.Error is persisted, so a credential in the endpoint URL must not
// reach it; the blocked-address diagnosis survives as a known sentinel.
func TestDispatch_deadLetterErrorKeepsTokenOut(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name         string
		allowPrivate bool
		closeServer  bool
		wantText     string
	}{
		{"blocked address", false, false, "endpoint resolved to non-public address"},
		{"connection failure", true, true, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusNoContent)
			}))
			t.Cleanup(srv.Close)
			endpointURL := srv.URL + "/hook/" + fakeToken + "?key=" + fakeToken
			if tt.closeServer {
				srv.Close()
			}
			store := newMemStore()
			require.NoError(t, store.SaveEndpoint(t.Context(), out.Endpoint{
				ID: "ep1", URL: endpointURL, Secret: "secret", Active: true,
			}))
			dispatcher := out.New(store, out.Options{
				MaxAttempts:         1,
				Backoff:             func(int) time.Duration { return 0 },
				AllowInsecureHTTP:   true,
				AllowPrivateNetwork: tt.allowPrivate,
			}, nopLogger(t), clockwork.NewFakeClock())

			dispatchErr := dispatcher.Dispatch(t.Context(), "event", nil)
			require.Error(t, dispatchErr)
			dead, err := store.ListDeadLetters(t.Context())
			require.NoError(t, err)
			require.Len(t, dead, 1)
			require.NotEmpty(t, dead[0].Error)
			for _, text := range []string{
				dead[0].Error, dispatchErr.Error(),
				fmt.Sprintf("%+v", dispatchErr), fmt.Sprintf("%#v", dispatchErr),
			} {
				require.NotContains(t, text, fakeToken)
			}
			require.Contains(t, dead[0].Error, tt.wantText)
		})
	}
}
