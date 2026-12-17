// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package safety_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/golusoris/golusoris/storage/safety"
)

const fakeSignature = "fake-token-value"

// A presigned URL carries its signature in the query; no fetch error may repeat it.
func TestFetch_errorKeepsQuerySignatureOut(t *testing.T) {
	t.Parallel()
	closed := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	closed.Close()
	allowPrivate := defaultFetchOpts()
	allowPrivate.AllowPrivate = true

	tests := []struct {
		name    string
		opts    safety.FetchOptions
		target  string
		blocked bool
		contain string
	}{
		{"blocked address", defaultFetchOpts(), "http://127.0.0.1/obj?X-Signature=" + fakeSignature, true, "127.0.0.1"},
		{"failed dial", allowPrivate, closed.URL + "/obj?X-Signature=" + fakeSignature, false, "storage/safety: fetch:"},
		{"parse error", defaultFetchOpts(), "http://example.invalid/\x7f?X-Signature=" + fakeSignature, false, "storage/safety: parse url:"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, _, err := newGuardedFetcher(t, tt.opts).Fetch(context.Background(), tt.target)
			require.Error(t, err)
			for _, text := range []string{err.Error(), fmt.Sprintf("%+v", err), fmt.Sprintf("%#v", err)} {
				require.NotContains(t, text, fakeSignature)
				require.NotContains(t, text, "X-Signature")
			}
			require.Contains(t, err.Error(), tt.contain)
			require.Equal(t, tt.blocked, errors.Is(err, safety.ErrBlockedAddress))
		})
	}
}
