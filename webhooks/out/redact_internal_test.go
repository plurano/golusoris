// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package out

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

const fakeToken = "fake-token-value"

// requireNoToken fails when any formatting verb prints the fake token.
func requireNoToken(t *testing.T, err error) {
	t.Helper()
	require.Error(t, err)
	for _, text := range []string{err.Error(), fmt.Sprintf("%+v", err), fmt.Sprintf("%#v", err)} {
		require.NotContains(t, text, fakeToken)
	}
}

func TestPost_transportErrorKeepsTokenOut(t *testing.T) {
	t.Parallel()
	errTransport := errors.New("test: transport broke")
	d := newPostDispatcher(rtFunc(func(r *http.Request) (*http.Response, error) {
		return nil, fmt.Errorf("dial %s: %w", r.URL.String(), errTransport)
	}))
	code, err := d.post(context.Background(), "http://endpoint.test/hook/"+fakeToken, "del-1", "evt", "sig", nil)
	requireNoToken(t, err)
	require.ErrorIs(t, err, errTransport)
	require.Equal(t, 0, code)
}

func TestValidateEndpointURL_parseErrorKeepsTokenOut(t *testing.T) {
	t.Parallel()
	err := validateEndpointURL("https://endpoint.test/\x7f"+fakeToken, Options{})
	requireNoToken(t, err)
	require.ErrorContains(t, err, "webhooks/out: invalid endpoint URL:")
}

func TestPost_blockedAddressKeepsDiagnosisAndTokenOut(t *testing.T) {
	t.Parallel()
	d := newPostDispatcher(rtFunc(func(r *http.Request) (*http.Response, error) {
		return nil, fmt.Errorf("dial %s: %w", r.URL.String(), errNonPublicAddress)
	}))
	_, err := d.post(context.Background(), "http://endpoint.test/hook/"+fakeToken, "del-1", "evt", "sig", nil)
	requireNoToken(t, err)
	require.ErrorIs(t, err, errNonPublicAddress)
	require.ErrorContains(t, err, errNonPublicAddress.Error())
}
