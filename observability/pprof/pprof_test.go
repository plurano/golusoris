// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package pprof_test

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/plurano/golusoris/observability/pprof"
)

func TestNoAuthAllowsIndex(t *testing.T) {
	t.Parallel()
	h := pprof.Handler(pprof.Options{})
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/", nil))
	if rr.Code != http.StatusOK {
		t.Errorf("status = %d", rr.Code)
	}
}

func TestAuthRequiredWhenSet(t *testing.T) {
	t.Parallel()
	h := pprof.Handler(pprof.Options{User: "admin", Password: "s3cret"})

	// No auth header -> 401.
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/", nil))
	if rr.Code != http.StatusUnauthorized {
		t.Errorf("no-auth status = %d", rr.Code)
	}

	// Correct creds -> 200.
	rr = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	auth := base64.StdEncoding.EncodeToString([]byte("admin:s3cret"))
	req.Header.Set("Authorization", "Basic "+auth)
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Errorf("authed status = %d", rr.Code)
	}

	// Wrong password -> 401.
	rr = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/", nil)
	auth = base64.StdEncoding.EncodeToString([]byte("admin:wrong"))
	req.Header.Set("Authorization", "Basic "+auth)
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusUnauthorized {
		t.Errorf("wrong-pass status = %d", rr.Code)
	}
}

func TestPartialCredentialsFailClosed(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		opts pprof.Options
	}{
		{name: "missing password", opts: pprof.Options{User: "admin"}},
		{name: "missing user", opts: pprof.Options{Password: "s3cret"}},
	}
	for _, test := range tests {
		h := pprof.Handler(test.opts)
		rr := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.SetBasicAuth(test.opts.User, test.opts.Password)
		h.ServeHTTP(rr, req)
		if rr.Code != http.StatusUnauthorized {
			t.Errorf("%s returned %d, want 401", test.name, rr.Code)
		}
	}
}
