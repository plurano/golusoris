// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

// Command hello serves "hello from golusoris" on :8080 (or APP_HTTP_ADDR) with Core and HTTP.
package main

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"go.uber.org/fx"

	"github.com/golusoris/golusoris/bootstrap"
)

// main starts the HTTP service and blocks until an interrupt signal arrives.
func main() {
	fx.New(options()).Run()
}

// options returns the module composition shared by main and tests.
func options() fx.Option {
	return fx.Options(
		bootstrap.Core,
		bootstrap.HTTP,
		fx.Invoke(func(r chi.Router) { r.Get("/", hello) }),
		fx.Invoke(func(*http.Server) {}), // make fx build the server so its listen hook registers
	)
}

// hello responds with a plain-text greeting.
func hello(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	if _, err := w.Write([]byte("hello from golusoris\n")); err != nil {
		return // headers already sent; the client disconnected
	}
}
