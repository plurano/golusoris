// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package middleware

import (
	"context"
	"net/http"
	"net/url"

	"github.com/go-chi/chi/v5"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel"
	semconv "go.opentelemetry.io/otel/semconv/v1.26.0"
	"go.opentelemetry.io/otel/trace"

	"github.com/golusoris/golusoris/core/validate"
)

type (
	originalURLKey struct{}
	strippedURL    struct {
		stripped *url.URL
		original *url.URL
	}
)

// OTel wraps next with the upstream otelhttp middleware using the named
// operation for span naming. Pass an explicit TracerProvider; nil falls back
// to the OTel global (which is a no-op unless an app registers a real one).
// The query string is not recorded on server spans.
//
// Installed with chi's Use, it also records the matched route pattern as
// http.route on the request span and metrics. chi sets Request.Pattern only
// on the request it routes, so otelhttp loses the route as soon as an inner
// middleware passes on r.WithContext(…) (auth, tenancy); the shared chi route
// context survives that.
func OTel(operation string, tp trace.TracerProvider) Middleware {
	if validate.IsNil(tp) {
		tp = otel.GetTracerProvider()
	}
	return func(next http.Handler) http.Handler {
		inner := restoreQuery(routeLabel(next))
		return stripQuery(otelhttp.NewHandler(inner, operation, otelhttp.WithTracerProvider(tp)))
	}
}

// stripQuery hands otelhttp a shallow request copy with an empty query when a query is present.
func stripQuery(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL == nil || r.URL.RawQuery == "" {
			next.ServeHTTP(w, r)
			return
		}
		cleanURL := *r.URL
		cleanURL.RawQuery = ""
		// WHY: samplers and span processors read start attributes before inner handlers run.
		ctx := context.WithValue(r.Context(), originalURLKey{}, strippedURL{
			stripped: &cleanURL,
			original: r.URL,
		})
		stripped := r.WithContext(ctx)
		stripped.URL = &cleanURL
		defer func() {
			// WHY: net/http removes multipart temp files only from its own Request after ServeHTTP.
			if stripped.MultipartForm != nil {
				r.MultipartForm = stripped.MultipartForm
			}
		}()
		next.ServeHTTP(w, stripped)
	})
}

// restoreQuery puts the caller's URL back onto otelhttp's request before routing or handlers run.
func restoreQuery(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if pair, ok := r.Context().Value(originalURLKey{}).(strippedURL); ok && r.URL == pair.stripped {
			// WHY: set URL in place so ServeMux Pattern writes on r stay visible to otelhttp.
			r.URL = pair.original
		}
		next.ServeHTTP(w, r)
	})
}

// routeLabel adds chi's route pattern once routing finished; outside a chi
// router (no route context) or for unmatched paths it adds nothing.
func routeLabel(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r)
		rctx := chi.RouteContext(r.Context())
		if rctx == nil {
			return
		}
		pattern := rctx.RoutePattern()
		if pattern == "" {
			return
		}
		route := semconv.HTTPRoute(pattern)
		trace.SpanFromContext(r.Context()).SetAttributes(route)
		if labeler, ok := otelhttp.LabelerFromContext(r.Context()); ok {
			labeler.Add(route)
		}
	})
}
