// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

// Package requesterr strips the request URL out of HTTP client errors.
//
// http.Client.Do, http.NewRequestWithContext and url.Parse return a
// *url.Error whose text repeats the full URL. Where the URL holds a credential
// (a bot token in the path, a webhook URL, a signed query) that text must not
// reach an error chain, a log line or a persisted record.
package requesterr

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/url"
	"syscall"
)

// Redact returns err without the request URL: an error whose chain holds a *url.Error becomes one with fixed text.
func Redact(err error, known ...error) error {
	if err == nil {
		return nil
	}
	var ue *url.Error
	if !errors.As(err, &ue) {
		return err
	}
	return &redacted{
		text:      classify(err, ue, known),
		timeout:   ue.Timeout(),
		temporary: ue.Temporary(),
		is:        func(target error) bool { return errors.Is(err, target) },
	}
}

// redacted carries fixed text only. The original error lives inside the
// closure so no formatting verb, reflective logger or errors.As can reach it.
type redacted struct {
	text      string
	timeout   bool
	temporary bool
	is        func(target error) bool
}

// Error returns the allow-listed text.
func (e *redacted) Error() string { return e.text }

// Is answers from the original chain, so sentinel checks keep working.
func (e *redacted) Is(target error) bool { return e.is(target) }

// Timeout reports whether the original url.Error was a timeout.
func (e *redacted) Timeout() bool { return e.timeout }

// Temporary reports whether the original url.Error was temporary.
func (e *redacted) Temporary() bool { return e.temporary }

// rule maps one class of failure to its fixed text.
type rule struct {
	text  string
	match func(err error, ue *url.Error) bool
}

// rules is ordered: the first match wins.
var rules = []rule{
	{"request canceled", func(err error, _ *url.Error) bool { return errors.Is(err, context.Canceled) }},
	{"request timed out", func(err error, ue *url.Error) bool {
		return errors.Is(err, context.DeadlineExceeded) || ue.Timeout()
	}},
	{"invalid request URL", func(_ error, ue *url.Error) bool { return ue.Op == "parse" }},
	{"host lookup failed", func(err error, _ *url.Error) bool { return hasType[*net.DNSError](err) }},
	{"TLS certificate verification failed", func(err error, _ *url.Error) bool {
		return hasType[*tls.CertificateVerificationError](err)
	}},
	{"connection refused", func(err error, _ *url.Error) bool { return errors.Is(err, syscall.ECONNREFUSED) }},
	{"connection reset", func(err error, _ *url.Error) bool { return errors.Is(err, syscall.ECONNRESET) }},
	{"connection closed", func(err error, _ *url.Error) bool {
		return errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF)
	}},
	{"network error", func(err error, _ *url.Error) bool { return hasType[*net.OpError](err) }},
}

// fallbackText names a transport failure no row recognises.
const fallbackText = "transport failed"

// classify picks the fixed text: a known sentinel first, then the first rule.
func classify(err error, ue *url.Error, known []error) string {
	for _, sentinel := range known {
		if sentinel != nil && errors.Is(err, sentinel) {
			return sentinel.Error()
		}
	}
	for _, r := range rules {
		if r.match(err, ue) {
			return r.text
		}
	}
	return fallbackText
}

// hasType reports whether the chain of err holds a T.
func hasType[T error](err error) bool {
	var target T
	return errors.As(err, &target)
}
