// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package middleware_test

import (
	"bytes"
	"context"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"go.opentelemetry.io/otel/attribute"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"

	"github.com/golusoris/golusoris/httpx/middleware"
)

// recordingStartObserver snapshots span attributes at both Sampler.ShouldSample and SpanProcessor.OnStart.
type recordingStartObserver struct {
	mu          sync.Mutex
	sampledSets [][]attribute.KeyValue
	startedSets [][]attribute.KeyValue
}

// ShouldSample records a copy of the sampling attributes before span creation finishes.
func (o *recordingStartObserver) ShouldSample(p sdktrace.SamplingParameters) sdktrace.SamplingResult {
	o.mu.Lock()
	o.sampledSets = append(o.sampledSets, slices.Clone(p.Attributes))
	o.mu.Unlock()
	return sdktrace.SamplingResult{
		Decision:   sdktrace.RecordAndSample,
		Tracestate: trace.SpanContextFromContext(p.ParentContext).TraceState(),
	}
}

// Description returns the test sampler name.
func (*recordingStartObserver) Description() string {
	return "recordingStartObserver"
}

// OnStart records a copy of the span attributes immediately upon span start.
func (o *recordingStartObserver) OnStart(_ context.Context, s sdktrace.ReadWriteSpan) {
	o.mu.Lock()
	o.startedSets = append(o.startedSets, slices.Clone(s.Attributes()))
	o.mu.Unlock()
}

// OnEnd is a no-op because tracetest.SpanRecorder records ended spans.
func (*recordingStartObserver) OnEnd(sdktrace.ReadOnlySpan) {}

// Shutdown satisfies sdktrace.SpanProcessor.
func (*recordingStartObserver) Shutdown(context.Context) error { return nil }

// ForceFlush satisfies sdktrace.SpanProcessor.
func (*recordingStartObserver) ForceFlush(context.Context) error { return nil }

// newRecordedTracerProvider constructs an isolated SDK TracerProvider with a real SpanRecorder and start observer.
func newRecordedTracerProvider(
	t *testing.T,
) (*sdktrace.TracerProvider, *tracetest.SpanRecorder, *recordingStartObserver) {
	t.Helper()
	recorder := tracetest.NewSpanRecorder()
	observer := &recordingStartObserver{}
	provider := sdktrace.NewTracerProvider(
		sdktrace.WithSampler(observer),
		sdktrace.WithSpanProcessor(observer),
		sdktrace.WithSpanProcessor(recorder),
	)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), 5*time.Second)
		defer cancel()
		if err := provider.Shutdown(ctx); err != nil {
			t.Errorf("shutdown tracer provider: %v", err)
		}
	})
	return provider, recorder, observer
}

// assertNoQueryAttributes checks that url.path matches while url.query and all forbidden values are absent.
func assertNoQueryAttributes(
	t *testing.T,
	phase string,
	attrs []attribute.KeyValue,
	wantPath string,
	forbidden ...string,
) {
	t.Helper()
	sawPath, hasQueryKey := false, false
	var queryVal string
	var leaked []string
	for _, attr := range attrs {
		rendered := attr.Value.String()
		if attr.Key == "url.path" && rendered == wantPath {
			sawPath = true
		}
		if attr.Key == "url.query" {
			hasQueryKey = true
			queryVal = rendered
		}
		for _, value := range forbidden {
			if strings.Contains(rendered, value) {
				leaked = append(leaked, string(attr.Key)+"~"+value)
			}
		}
	}
	if hasQueryKey || len(leaked) > 0 {
		t.Errorf("%s: url.query=%t(%q) leaked=%v", phase, hasQueryKey, queryVal, leaked)
	}
	if !sawPath {
		t.Fatalf("%s missing url.path=%q in %v", phase, wantPath, attrs)
	}
}

// spanAttribute returns the string value of key on span when present.
func spanAttribute(span sdktrace.ReadOnlySpan, key attribute.Key) (string, bool) {
	for _, attr := range span.Attributes() {
		if attr.Key == key {
			return attr.Value.AsString(), true
		}
	}
	return "", false
}

// TestOTelOmitsQueryFromEndedServerSpan verifies ended server spans carry neither url.query nor query values.
func TestOTelOmitsQueryFromEndedServerSpan(t *testing.T) {
	t.Parallel()
	provider, recorder, _ := newRecordedTracerProvider(t)
	handler := middleware.OTel("auth.callback", provider)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))

	const query = "code=c9x&token=t7k&page=ord1"
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/auth/callback?"+query, nil)
	handler.ServeHTTP(httptest.NewRecorder(), req)

	ended := recorder.Ended()
	if len(ended) != 1 {
		t.Fatalf("ended spans = %d, want 1", len(ended))
	}
	assertNoQueryAttributes(t, "ended", ended[0].Attributes(), "/auth/callback", "c9x", "t7k", "ord1")
}

// TestOTelOmitsQueryAtSpanStart verifies neither Sampler.ShouldSample nor SpanProcessor.OnStart sees query data.
func TestOTelOmitsQueryAtSpanStart(t *testing.T) {
	t.Parallel()
	provider, _, observer := newRecordedTracerProvider(t)
	handler := middleware.OTel("auth.callback", provider)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))

	const query = "code=c9x&token=t7k&page=ord1"
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/auth/callback?"+query, nil)
	handler.ServeHTTP(httptest.NewRecorder(), req)

	if len(observer.sampledSets) != 1 {
		t.Fatalf("sampler calls = %d, want 1", len(observer.sampledSets))
	}
	if len(observer.startedSets) != 1 {
		t.Fatalf("processor OnStart calls = %d, want 1", len(observer.startedSets))
	}
	forbidden := []string{"c9x", "t7k", "ord1"}
	assertNoQueryAttributes(t, "sampler", observer.sampledSets[0], "/auth/callback", forbidden...)
	assertNoQueryAttributes(t, "onStart", observer.startedSets[0], "/auth/callback", forbidden...)
}

// observedRequest snapshots the request properties seen by a handler or caller.
type observedRequest struct {
	url    *url.URL
	path   string
	query  string
	uri    string
	header string
	body   string
}

// snapshotRequest captures observedRequest fields without reading Body.
func snapshotRequest(r *http.Request, headerName, body string) observedRequest {
	return observedRequest{
		url: r.URL, path: r.URL.Path, query: r.URL.RawQuery,
		uri: r.RequestURI, header: r.Header.Get(headerName), body: body,
	}
}

// TestOTelRestoresOriginalURLAndPreservesCallerRequest verifies handlers receive the full URL and caller state holds.
func TestOTelRestoresOriginalURLAndPreservesCallerRequest(t *testing.T) {
	t.Parallel()
	provider, recorder, _ := newRecordedTracerProvider(t)

	const query = "code=c-val&token=t-val&sort=asc"
	const target = "/items/search?" + query
	var got observedRequest
	handler := middleware.OTel("items.search", provider)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		payload, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read body: %v", err)
		}
		got = snapshotRequest(r, "X-Client-Check", string(payload))
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, target, strings.NewReader("payload"))
	req.Header.Set("X-Client-Check", "keep")
	callerBody := req.Body
	want := snapshotRequest(req, "X-Client-Check", "payload")

	handler.ServeHTTP(httptest.NewRecorder(), req)

	if got != want {
		t.Fatalf("handler observed %+v, want %+v", got, want)
	}
	if after := snapshotRequest(req, "X-Client-Check", "payload"); after != want || req.Body != callerBody {
		t.Fatalf("caller request mutated: got=%+v body=%p, want=%+v body=%p", after, req.Body, want, callerBody)
	}
	if len(recorder.Ended()) != 1 {
		t.Fatalf("ended spans = %d, want 1", len(recorder.Ended()))
	}
}

// TestOTelPreservesForceQueryForHandler verifies a trailing '?' with empty RawQuery still reaches the handler.
func TestOTelPreservesForceQueryForHandler(t *testing.T) {
	t.Parallel()
	provider, recorder, _ := newRecordedTracerProvider(t)

	var gotForce bool
	var gotString string
	handler := middleware.OTel("items.force", provider)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotForce = r.URL.ForceQuery
		gotString = r.URL.String()
		w.WriteHeader(http.StatusNoContent)
	}))

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/items?", nil)
	handler.ServeHTTP(httptest.NewRecorder(), req)

	if !gotForce || gotString != "/items?" || !req.URL.ForceQuery {
		t.Fatalf("ForceQuery handler=%t (%q) caller=%t, want true (/items?) true", gotForce, gotString, req.URL.ForceQuery)
	}
	assertNoQueryAttributes(t, "ended span", recorder.Ended()[0].Attributes(), "/items")
}

// TestOTelRecordsChiRouteWithQuery verifies chi route labelling still works on spans and metrics when stripping query.
func TestOTelRecordsChiRouteWithQuery(t *testing.T) { //nolint:paralleltest // Swaps the global meter provider.
	reader := withMeterReader(t)
	provider, recorder, _ := newRecordedTracerProvider(t)

	var gotID, gotQuery string
	router := chi.NewRouter()
	router.Use(middleware.OTel("routes", provider), replacesRequest)
	router.Get("/users/{id}", func(_ http.ResponseWriter, r *http.Request) {
		gotID = chi.URLParam(r, "id")
		gotQuery = r.URL.RawQuery
	})

	route, ok := routeOf(t, reader, router, "/users/42?code=secret-42&tab=profile")
	if !ok || route != "/users/{id}" {
		t.Fatalf("metric http.route = %q (present %t), want /users/{id}", route, ok)
	}
	if gotID != "42" || gotQuery != "code=secret-42&tab=profile" {
		t.Fatalf("chi handler id=%q query=%q", gotID, gotQuery)
	}
	ended := recorder.Ended()
	if len(ended) != 1 {
		t.Fatalf("ended spans = %d, want 1", len(ended))
	}
	if spanRoute, present := spanAttribute(ended[0], "http.route"); !present || spanRoute != "/users/{id}" {
		t.Fatalf("span http.route = %q (present %t), want /users/{id}", spanRoute, present)
	}
	assertNoQueryAttributes(t, "chi span", ended[0].Attributes(), "/users/42", "secret-42", "profile")
}

// TestOTelRecordsServeMuxPatternWithQuery verifies http.ServeMux pattern propagation works both wrapping and inside.
func TestOTelRecordsServeMuxPatternWithQuery(t *testing.T) { //nolint:paralleltest // Swaps the global meter provider.
	reader := withMeterReader(t)
	provider, recorder, _ := newRecordedTracerProvider(t)

	var outerID, outerQuery string
	mux := http.NewServeMux()
	mux.HandleFunc("GET /users/{id}", func(_ http.ResponseWriter, r *http.Request) {
		outerID = r.PathValue("id")
		outerQuery = r.URL.RawQuery
	})
	wrapped := middleware.OTel("mux.outer", provider)(mux)

	route, ok := routeOf(t, reader, wrapped, "/users/42?code=secret-42&tab=profile")
	if !ok || route != "/users/{id}" {
		t.Fatalf("ServeMux metric http.route = %q (present %t), want /users/{id}", route, ok)
	}
	if outerID != "42" || outerQuery != "code=secret-42&tab=profile" {
		t.Fatalf("ServeMux handler id=%q query=%q", outerID, outerQuery)
	}
	if gotName := recorder.Ended()[0].Name(); gotName != "GET /users/{id}" {
		t.Fatalf("ServeMux span name = %q, want GET /users/{id}", gotName)
	}
	assertNoQueryAttributes(t, "ServeMux outer span", recorder.Ended()[0].Attributes(), "/users/42", "secret-42")

	innerMux := http.NewServeMux()
	innerMux.Handle("GET /orders/{id}", middleware.OTel("mux.inner", provider)(http.HandlerFunc(
		func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) },
	)))
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/orders/99?token=tok-99", nil)
	innerMux.ServeHTTP(httptest.NewRecorder(), req)

	innerSpan := recorder.Ended()[1]
	if spanRoute, present := spanAttribute(innerSpan, "http.route"); !present || spanRoute != "/orders/{id}" {
		t.Fatalf("ServeMux inner span http.route = %q (present %t), want /orders/{id}", spanRoute, present)
	}
	assertNoQueryAttributes(t, "ServeMux inner span", innerSpan.Attributes(), "/orders/99", "tok-99")
}

// TestOTelNoQueryPassesSameValues verifies queryless requests pass through with identical URL pointer and fields.
func TestOTelNoQueryPassesSameValues(t *testing.T) {
	t.Parallel()
	provider, recorder, _ := newRecordedTracerProvider(t)

	var gotURL *url.URL
	var gotURI, gotHeader, gotBody string
	handler := middleware.OTel("plain.op", provider)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotURL = r.URL
		gotURI = r.RequestURI
		gotHeader = r.Header.Get("X-Plain")
		payload, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read body: %v", err)
		}
		gotBody = string(payload)
		w.WriteHeader(http.StatusNoContent)
	}))

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/plain/resource", strings.NewReader("ok"))
	req.Header.Set("X-Plain", "same")
	callerURL := req.URL
	handler.ServeHTTP(httptest.NewRecorder(), req)

	if gotURL != callerURL || gotURL.Path != "/plain/resource" || gotURL.RawQuery != "" || gotURL.ForceQuery {
		t.Fatalf("handler URL = %p (%+v), want caller URL %p", gotURL, gotURL, callerURL)
	}
	if gotURI != "/plain/resource" || gotHeader != "same" || gotBody != "ok" {
		t.Fatalf("handler uri=%q header=%q body=%q", gotURI, gotHeader, gotBody)
	}
	assertNoQueryAttributes(t, "plain span", recorder.Ended()[0].Attributes(), "/plain/resource")
}

// TestOTelNestedHandlers verifies nested OTel middlewares omit query on both spans and restore URL for the handler.
func TestOTelNestedHandlers(t *testing.T) {
	t.Parallel()
	provider, recorder, observer := newRecordedTracerProvider(t)

	const query = "code=outer-code&token=inner-token&view=detail"
	var gotPath, gotQuery, gotURI string
	nested := middleware.OTel("outer", provider)(
		middleware.OTel("inner", provider)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotPath = r.URL.Path
			gotQuery = r.URL.RawQuery
			gotURI = r.RequestURI
			w.WriteHeader(http.StatusNoContent)
		})),
	)

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/nested/resource?"+query, nil)
	nested.ServeHTTP(httptest.NewRecorder(), req)

	if gotPath != "/nested/resource" || gotQuery != query || gotURI != "/nested/resource?"+query {
		t.Fatalf("nested handler saw path=%q query=%q uri=%q", gotPath, gotQuery, gotURI)
	}
	if req.URL.RawQuery != query {
		t.Fatalf("caller RawQuery = %q, want %q", req.URL.RawQuery, query)
	}
	ended := recorder.Ended()
	if len(ended) != 2 || len(observer.sampledSets) != 2 || len(observer.startedSets) != 2 {
		t.Fatalf("counts ended=%d sampled=%d started=%d, want 2 each",
			len(ended), len(observer.sampledSets), len(observer.startedSets))
	}
	forbidden := []string{"outer-code", "inner-token", "detail"}
	for i := range 2 {
		assertNoQueryAttributes(t, "nested sampled", observer.sampledSets[i], "/nested/resource", forbidden...)
		assertNoQueryAttributes(t, "nested OnStart", observer.startedSets[i], "/nested/resource", forbidden...)
		assertNoQueryAttributes(t, "nested ended", ended[i].Attributes(), "/nested/resource", forbidden...)
	}
	if ended[0].Parent().SpanID() != ended[1].SpanContext().SpanID() {
		t.Fatalf("inner parent %s != outer span %s", ended[0].Parent().SpanID(), ended[1].SpanContext().SpanID())
	}
}

// TestOTelNestedHandlerRespectsIntermediateQuerylessRewrite verifies an inner queryless rewrite is not overwritten.
func TestOTelNestedHandlerRespectsIntermediateQuerylessRewrite(t *testing.T) {
	t.Parallel()
	provider, recorder, _ := newRecordedTracerProvider(t)

	var gotPath, gotQuery string
	rewriteToQueryless := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			clone := r.WithContext(r.Context())
			clone.URL = &url.URL{Path: "/internal/target"}
			next.ServeHTTP(w, clone)
		})
	}
	stack := middleware.OTel("outer", provider)(
		rewriteToQueryless(
			middleware.OTel("inner", provider)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				gotPath = r.URL.Path
				gotQuery = r.URL.RawQuery
				w.WriteHeader(http.StatusNoContent)
			})),
		),
	)

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/public/entry?token=secret-entry", nil)
	stack.ServeHTTP(httptest.NewRecorder(), req)

	if gotPath != "/internal/target" || gotQuery != "" {
		t.Fatalf("inner handler saw path=%q query=%q, want /internal/target empty", gotPath, gotQuery)
	}
	ended := recorder.Ended()
	if len(ended) != 2 {
		t.Fatalf("ended spans = %d, want 2", len(ended))
	}
	assertNoQueryAttributes(t, "inner rewritten span", ended[0].Attributes(), "/internal/target", "secret-entry")
	assertNoQueryAttributes(t, "outer rewritten span", ended[1].Attributes(), "/public/entry", "secret-entry")
}

// TestOTelAllowsNilRequestURL verifies stripQuery passes a nil-URL request through to the handler without panicking.
func TestOTelAllowsNilRequestURL(t *testing.T) {
	t.Parallel()
	provider, recorder, _ := newRecordedTracerProvider(t)

	called := false
	sawNilURL := false
	handler := middleware.OTel("nil.url", provider)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		sawNilURL = r.URL == nil
		w.WriteHeader(http.StatusNoContent)
	}))

	req := (&http.Request{Method: http.MethodGet}).WithContext(t.Context())
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if !called || !sawNilURL || rec.Code != http.StatusNoContent {
		t.Fatalf("called=%t sawNilURL=%t status=%d, want both true and status %d",
			called, sawNilURL, rec.Code, http.StatusNoContent)
	}
	if len(recorder.Ended()) != 1 {
		t.Fatalf("ended spans = %d, want 1", len(recorder.Ended()))
	}
}

// multipartUploadOutcome captures the handler-side parse result and temp directory file count.
type multipartUploadOutcome struct {
	files    int
	parseErr error
	dirErr   error
}

// newMultipartUploadRequest builds a POST request carrying a file part larger than a 1-byte memory limit.
func newMultipartUploadRequest(t *testing.T, ctx context.Context, target string) *http.Request {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("file", "upload.bin")
	if err != nil {
		t.Fatalf("create form file: %v", err)
	}
	if _, writeErr := part.Write(bytes.Repeat([]byte("x"), 2048)); writeErr != nil {
		t.Fatalf("write form file: %v", writeErr)
	}
	if closeErr := writer.Close(); closeErr != nil {
		t.Fatalf("close multipart writer: %v", closeErr)
	}
	req, reqErr := http.NewRequestWithContext(ctx, http.MethodPost, target, &body)
	if reqErr != nil {
		t.Fatalf("new request: %v", reqErr)
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())
	return req
}

// doMultipartUpload sends the disk-spilling upload to target, verifies wantStatus, and closes srv.
func doMultipartUpload(t *testing.T, srv *httptest.Server, target string, wantStatus int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	httpClient := srv.Client()
	httpClient.Timeout = 5 * time.Second
	resp, err := httpClient.Do(newMultipartUploadRequest(t, ctx, target))
	if err != nil {
		t.Fatalf("upload request: %v", err)
	}
	if _, copyErr := io.Copy(io.Discard, resp.Body); copyErr != nil {
		t.Fatalf("drain response: %v", copyErr)
	}
	if closeErr := resp.Body.Close(); closeErr != nil {
		t.Fatalf("close response: %v", closeErr)
	}
	if resp.StatusCode != wantStatus {
		t.Fatalf("status = %d, want %d", resp.StatusCode, wantStatus)
	}
	srv.Close()
}

// assertMultipartUploadCleanedUp verifies a disk-spilled upload to a query URL leaves zero temp files after Close.
func assertMultipartUploadCleanedUp(
	t *testing.T,
	wrap middleware.Middleware,
	panicAfterParse bool,
	wantStatus int,
) {
	t.Helper()
	tmpDir := t.TempDir()
	t.Setenv("TMPDIR", tmpDir)
	t.Setenv("TMP", tmpDir)
	t.Setenv("TEMP", tmpDir)

	outcomes := make(chan multipartUploadOutcome, 1)
	srv := httptest.NewServer(wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		parseErr := r.ParseMultipartForm(1)
		entries, dirErr := os.ReadDir(tmpDir)
		outcomes <- multipartUploadOutcome{files: len(entries), parseErr: parseErr, dirErr: dirErr}
		if panicAfterParse {
			panic("multipart handler boom")
		}
		w.WriteHeader(http.StatusNoContent)
	})))
	t.Cleanup(srv.Close)

	doMultipartUpload(t, srv, srv.URL+"/upload?a=1", wantStatus)

	outcome := <-outcomes
	if outcome.parseErr != nil || outcome.dirErr != nil || outcome.files < 1 {
		t.Fatalf("during handler files=%d parseErr=%v dirErr=%v, want >=1 file and no errors",
			outcome.files, outcome.parseErr, outcome.dirErr)
	}
	after, afterErr := os.ReadDir(tmpDir)
	if afterErr != nil || len(after) != 0 {
		t.Fatalf("after server close files=%d err=%v, want 0 nil", len(after), afterErr)
	}
}

// TestOTelCleansUpMultipartTempFilesWithQuery verifies net/http removes temp files when OTel strips a query.
func TestOTelCleansUpMultipartTempFilesWithQuery(t *testing.T) { //nolint:paralleltest // WHY: t.Setenv forbids parallel execution.
	assertMultipartUploadCleanedUp(t, middleware.OTel("x", nil), false, http.StatusNoContent)
}

// TestOTelCleansUpMultipartTempFilesOnRecoveredPanic verifies deferred MultipartForm copy-back runs on panic.
func TestOTelCleansUpMultipartTempFilesOnRecoveredPanic(t *testing.T) { //nolint:paralleltest // WHY: t.Setenv forbids parallel execution.
	stack := middleware.Chain(middleware.Recover(nil), middleware.OTel("x", nil))
	assertMultipartUploadCleanedUp(t, stack, true, http.StatusInternalServerError)
}
