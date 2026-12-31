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

// TestDispatch_deadLetterErrorKeepsTokenOut checks that persisted delivery errors omit endpoint tokens.
func TestDispatch_deadLetterErrorKeepsTokenOut(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name         string
		allowPrivate bool
		wantText     string
	}{
		{"blocked address", false, "endpoint resolved to non-public address"},
		{"dropped connection", true, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
				panic(http.ErrAbortHandler)
			}))
			t.Cleanup(srv.Close)
			endpointURL := srv.URL + "/hook/" + fakeToken + "?key=" + fakeToken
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
