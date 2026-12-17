// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package requesterr_test

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"syscall"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/golusoris/golusoris/internal/requesterr"
)

const (
	fakeToken = "fake-token-value"
	fakeURL   = "https://api.example.invalid/bot" + fakeToken + "/send?key=" + fakeToken
)

var errKnown = errors.New("test: known sentinel")

type timeoutErr struct{}

func (timeoutErr) Error() string { return "i/o timeout " + fakeToken }
func (timeoutErr) Timeout() bool { return true }

// doErr mimics the *url.Error http.Client.Do returns for cause.
func doErr(cause error) error {
	return &url.Error{Op: "Post", URL: fakeURL, Err: cause}
}

// requireNoToken fails when any formatting verb prints the fake token.
func requireNoToken(t *testing.T, err error) {
	t.Helper()
	for _, text := range []string{err.Error(), fmt.Sprintf("%+v", err), fmt.Sprintf("%#v", err), fmt.Sprintf("%v", err)} {
		require.NotContains(t, text, fakeToken)
	}
}

// Each failure class gets its fixed text, and errors.Is still answers.
func TestRedact_allowList(t *testing.T) {
	t.Parallel()
	invalidURL := fmt.Sprintf("https://%s%c.invalid/", fakeToken, 0x7f)
	_, parseErr := url.Parse(invalidURL)
	require.Error(t, parseErr)
	require.Contains(t, parseErr.Error(), fakeToken, "the unredacted parse error repeats the URL")

	tests := []struct {
		name  string
		err   error
		known []error
		text  string
		is    error // sentinel errors.Is must keep answering
	}{
		{"known sentinel", doErr(fmt.Errorf("%w %s", errKnown, fakeURL)), []error{errKnown}, errKnown.Error(), errKnown},
		{"known sentinel beats canceled", doErr(errors.Join(errKnown, context.Canceled)), []error{errKnown}, errKnown.Error(), context.Canceled},
		{"canceled", doErr(context.Canceled), nil, "request canceled", context.Canceled},
		{"deadline", doErr(context.DeadlineExceeded), nil, "request timed out", context.DeadlineExceeded},
		{"timeout method", doErr(timeoutErr{}), nil, "request timed out", nil},
		{"parse", parseErr, nil, "invalid request URL", nil},
		{"dns", doErr(&net.OpError{Op: "dial", Err: &net.DNSError{Err: "no such host", Name: fakeToken + ".invalid"}}), nil, "host lookup failed", nil},
		{"tls", doErr(&tls.CertificateVerificationError{Err: errors.New("x509: " + fakeToken)}), nil, "TLS certificate verification failed", nil},
		{"refused", doErr(&net.OpError{Op: "dial", Err: os.NewSyscallError("connect", syscall.ECONNREFUSED)}), nil, "connection refused", syscall.ECONNREFUSED},
		{"reset", doErr(&net.OpError{Op: "read", Err: os.NewSyscallError("read", syscall.ECONNRESET)}), nil, "connection reset", syscall.ECONNRESET},
		{"eof", doErr(io.EOF), nil, "connection closed", io.EOF},
		{"unexpected eof", doErr(io.ErrUnexpectedEOF), nil, "connection closed", io.ErrUnexpectedEOF},
		{"op error", doErr(&net.OpError{Op: "dial", Net: "tcp", Err: errors.New("odd " + fakeToken)}), nil, "network error", nil},
		{"fallback", doErr(errors.New("boom " + fakeURL)), nil, "transport failed", nil},
		{"wrapped chain", fmt.Errorf("outer %s: %w", fakeToken, doErr(context.Canceled)), nil, "request canceled", context.Canceled},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := requesterr.Redact(tt.err, tt.known...)
			require.EqualError(t, got, tt.text)
			requireNoToken(t, got)
			if tt.is != nil {
				require.ErrorIs(t, got, tt.is)
			}
			var ue *url.Error
			require.False(t, errors.As(got, &ue), "url.Error must stay unreachable")
		})
	}
}

func TestRedact_nilAndUnrelated(t *testing.T) {
	t.Parallel()
	require.NoError(t, requesterr.Redact(nil))
	require.NoError(t, requesterr.Redact(nil, errKnown))

	plain := fmt.Errorf("wrapped: %w", io.EOF)
	require.Same(t, plain, requesterr.Redact(plain, io.EOF))
}

func TestRedact_innerErrorRepeatsURL(t *testing.T) {
	t.Parallel()
	inner := &url.Error{Op: "Post", URL: fakeURL, Err: errors.New("giving up after 3 attempts")}
	outer := doErr(fmt.Errorf("POST %s giving up after 3 attempts: %w", fakeURL, inner))
	got := requesterr.Redact(outer)
	require.EqualError(t, got, "transport failed")
	requireNoToken(t, got)
}

func TestRedact_joinedChain(t *testing.T) {
	t.Parallel()
	joined := errors.Join(errors.New("first "+fakeToken), doErr(context.Canceled), errKnown)
	got := requesterr.Redact(joined)
	require.EqualError(t, got, "request canceled")
	require.ErrorIs(t, got, errKnown)
	require.ErrorIs(t, got, context.Canceled)
	requireNoToken(t, got)
}

// The redacted error is a net.Error with the original timeout and temporary answers.
func TestRedact_netError(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		err       error
		timeout   bool
		temporary bool
	}{
		{"timeout", doErr(timeoutErr{}), true, false},
		{"temporary lookup failure", doErr(&net.DNSError{Err: "server misbehaving", IsTemporary: true}), false, true},
		{"deadline", doErr(context.DeadlineExceeded), true, true},
		{"refused", doErr(syscall.ECONNREFUSED), false, false},
		{"canceled", doErr(context.Canceled), false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var ne net.Error
			require.ErrorAs(t, requesterr.Redact(tt.err), &ne)
			require.Equal(t, tt.timeout, ne.Timeout())
			require.Equal(t, tt.temporary, ne.(interface{ Temporary() bool }).Temporary())
		})
	}
}

func TestRedact_originalNotPrintable(t *testing.T) {
	t.Parallel()
	got := requesterr.Redact(doErr(errors.New("cause " + fakeToken)))
	requireNoToken(t, got)
	require.NotErrorAs(t, got, new(*url.Error))
	require.NoError(t, errors.Unwrap(got))
}
