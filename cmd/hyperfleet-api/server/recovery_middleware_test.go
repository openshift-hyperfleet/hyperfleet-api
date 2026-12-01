package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	. "github.com/onsi/gomega"
	hfl "github.com/openshift-hyperfleet/hyperfleet-logger"

	"github.com/openshift-hyperfleet/hyperfleet-api/pkg/api/openapi"
	"github.com/openshift-hyperfleet/hyperfleet-api/pkg/db"
	"github.com/openshift-hyperfleet/hyperfleet-api/pkg/db/mocks"
	"github.com/openshift-hyperfleet/hyperfleet-api/pkg/errors"
	"github.com/openshift-hyperfleet/hyperfleet-api/pkg/logger"
)

const (
	recoveryTestPath     = "/api/hyperfleet/v1/clusters"
	recoveryTestPanicMsg = "nil pointer dereference in status aggregation"
)

// captureRecoveryLogs installs a JSON logger over a buffer so tests can assert
// on the records the middleware emits and keep panic stacks out of test output.
func captureRecoveryLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var output bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(logger.NewLogger("test", logger.HandlerConfig{
		Level: slog.LevelError, Format: hfl.FormatJSON, Output: &output,
	}))
	t.Cleanup(func() { slog.SetDefault(previous) })
	return &output
}

// withRequestID returns a request carrying the same request ID the
// RequestIDMiddleware installs in production.
func withRequestID(t *testing.T, method, path string) *http.Request {
	t.Helper()
	ctx, err := logger.WithRequestID(t.Context())
	ExpectWithOffset(1, err).NotTo(HaveOccurred())
	return httptest.NewRequest(method, path, nil).WithContext(ctx)
}

// serveCapturingPanic serves the request and returns the recorder along with the
// value that escaped the handler chain, if any, so behavior that must abort the
// connection can be asserted without repeating the recover dance.
func serveCapturingPanic(t *testing.T, handler http.Handler, method string) (*httptest.ResponseRecorder, any) {
	t.Helper()
	rr := httptest.NewRecorder()
	var recovered any
	func() {
		defer func() { recovered = recover() }()
		handler.ServeHTTP(rr, withRequestID(t, method, recoveryTestPath))
	}()
	return rr, recovered
}

func decodeProblemDetails(t *testing.T, body []byte) openapi.ProblemDetails {
	t.Helper()
	var details openapi.ProblemDetails
	ExpectWithOffset(1, json.Unmarshal(body, &details)).
		To(Succeed(), "response body must be Problem Details JSON: %s", body)
	return details
}

// TestRecoveryMiddlewareAnswersPanicWithProblemDetails covers the client-facing
// half of the ticket: a panicking request must get a well-formed 500
// HYPERFLEET-INT-001 body carrying the trace ID, never a connection reset.
func TestRecoveryMiddlewareAnswersPanicWithProblemDetails(t *testing.T) {
	RegisterTestingT(t)
	logs := captureRecoveryLogs(t)

	handler := RecoveryMiddleware(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic(recoveryTestPanicMsg)
	}))

	request := withRequestID(t, http.MethodPost, recoveryTestPath)
	requestID, ok := logger.GetRequestID(request.Context())
	Expect(ok).To(BeTrue())

	rr := httptest.NewRecorder()
	Expect(func() { handler.ServeHTTP(rr, request) }).NotTo(Panic(), "the panic must be recovered, not rethrown")

	Expect(rr.Code).To(Equal(http.StatusInternalServerError))
	Expect(rr.Header().Get("Content-Type")).To(Equal("application/problem+json"))

	details := decodeProblemDetails(t, rr.Body.Bytes())
	Expect(details.Status).To(Equal(http.StatusInternalServerError))
	Expect(details.Title).To(Equal("Internal Server Error"))
	Expect(details.Code).NotTo(BeNil())
	Expect(*details.Code).To(Equal(errors.CodeInternalGeneral))
	Expect(details.Instance).NotTo(BeNil())
	Expect(*details.Instance).To(Equal(recoveryTestPath), "instance must identify the failing request")
	Expect(details.TraceId).NotTo(BeNil())
	Expect(*details.TraceId).To(Equal(requestID), "trace ID must come from the request context")
	Expect(details.Detail).NotTo(BeNil())
	Expect(*details.Detail).NotTo(ContainSubstring(recoveryTestPanicMsg), "the panic must not leak to the client")

	// The panic is reported through the structured logger, correlated with the
	// request, and carries both stacks.
	var record map[string]any
	Expect(json.Unmarshal(bytes.TrimSpace(logs.Bytes()), &record)).To(Succeed(), "log output: %s", logs.String())
	Expect(record["level"]).To(Equal("error"), "ERROR-level record")
	Expect(record["message"]).To(Equal("recovered panic while serving request"))
	Expect(record["panic"]).To(Equal(recoveryTestPanicMsg))
	Expect(record["panic_stack"]).
		To(ContainSubstring("recovery_middleware_test.go"), "panic_stack must point at the panic site")
	Expect(record).To(HaveKey("stack_trace"), "ERROR records carry the log-site stack trace")
	Expect(record["request_id"]).To(Equal(requestID))
	Expect(record["path"]).To(Equal(recoveryTestPath))
	Expect(record["method"]).To(Equal(http.MethodPost))
	Expect(record["status_code"]).To(BeNumerically("==", http.StatusInternalServerError))
}

// TestRecoveryMiddlewarePreservesNormalResponses guards the "no behavior change"
// acceptance criterion: without a panic the middleware must be transparent.
func TestRecoveryMiddlewarePreservesNormalResponses(t *testing.T) {
	RegisterTestingT(t)
	logs := captureRecoveryLogs(t)

	handler := RecoveryMiddleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":"abc"}`))
	}))

	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, withRequestID(t, http.MethodPost, recoveryTestPath))

	Expect(rr.Code).To(Equal(http.StatusCreated))
	Expect(rr.Header().Get("Content-Type")).To(Equal("application/json"))
	Expect(rr.Body.String()).To(Equal(`{"id":"abc"}`))
	Expect(logs.Bytes()).To(BeEmpty(), "a normal request must not log a recovered panic")
}

// TestRecoveryMiddlewareAbortsWhenResponseCommitted covers the case the
// middleware cannot repair: the status line is already on the wire, so the only
// honest signal left is a failed transfer.
func TestRecoveryMiddlewareAbortsWhenResponseCommitted(t *testing.T) {
	RegisterTestingT(t)
	logs := captureRecoveryLogs(t)

	handler := RecoveryMiddleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"id":"abc"}`))
		panic(recoveryTestPanicMsg)
	}))

	rr, recovered := serveCapturingPanic(t, handler, http.MethodPost)

	Expect(recovered).To(Equal(http.ErrAbortHandler), "a started response must abort the connection, not append a 500")
	Expect(rr.Code).To(Equal(http.StatusOK))
	Expect(rr.Body.String()).To(Equal(`{"id":"abc"}`), "no partially written 500 body may be appended")

	// The record has to describe what the client got, not a 500 that never went
	// out; nothing else logs or counts this request once the connection aborts.
	var record map[string]any
	Expect(json.Unmarshal(bytes.TrimSpace(logs.Bytes()), &record)).To(Succeed(), "log output: %s", logs.String())
	Expect(record["status_code"]).To(BeNumerically("==", http.StatusOK))
	Expect(record["response_aborted"]).To(BeTrue())
}

// TestRecoveryMiddlewareAbortsAfterSwitchingProtocols covers 101, which net/http
// treats as a final status: an upgraded connection cannot carry a 500 afterwards.
func TestRecoveryMiddlewareAbortsAfterSwitchingProtocols(t *testing.T) {
	RegisterTestingT(t)
	logs := captureRecoveryLogs(t)

	handler := RecoveryMiddleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusSwitchingProtocols)
		panic(recoveryTestPanicMsg)
	}))

	rr, recovered := serveCapturingPanic(t, handler, http.MethodGet)

	Expect(recovered).To(Equal(http.ErrAbortHandler), "101 ends the response, so a panic cannot be answered")
	Expect(rr.Body.String()).To(BeEmpty(), "no Problem Details body may follow an upgrade")

	var record map[string]any
	Expect(json.Unmarshal(bytes.TrimSpace(logs.Bytes()), &record)).To(Succeed(), "log output: %s", logs.String())
	Expect(record["status_code"]).To(BeNumerically("==", http.StatusSwitchingProtocols))
}

// TestRecoveryMiddlewarePropagatesAbortSentinel keeps net/http's abort contract
// intact: the sentinel is a deliberate signal, not a bug to recover from.
func TestRecoveryMiddlewarePropagatesAbortSentinel(t *testing.T) {
	RegisterTestingT(t)
	logs := captureRecoveryLogs(t)

	handler := RecoveryMiddleware(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic(http.ErrAbortHandler)
	}))

	rr, recovered := serveCapturingPanic(t, handler, http.MethodGet)

	Expect(recovered).To(Equal(http.ErrAbortHandler))
	Expect(rr.Body.String()).To(BeEmpty(), "a deliberate abort must not write a body")
	Expect(logs.Bytes()).To(BeEmpty(), "an aborted response is not a recovered panic")
}

// TestRecoveryMiddlewareClearsHandlerContentLength covers a handler that sets
// Content-Length and panics before writing its body: net/http rejects a longer
// body once Content-Length is on the response, so the header has to be cleared
// or the client loses the 500 body. Needs a real server - the recorder does not
// enforce Content-Length.
func TestRecoveryMiddlewareClearsHandlerContentLength(t *testing.T) {
	RegisterTestingT(t)
	captureRecoveryLogs(t)

	srv := httptest.NewServer(RecoveryMiddleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "5")
		panic(recoveryTestPanicMsg)
	})))
	t.Cleanup(srv.Close)

	resp, err := srv.Client().Get(srv.URL)
	Expect(err).NotTo(HaveOccurred())
	defer func() { Expect(resp.Body.Close()).To(Succeed()) }()

	body, err := io.ReadAll(resp.Body)
	Expect(err).NotTo(HaveOccurred(), "the 500 body must be readable in full")

	Expect(resp.StatusCode).To(Equal(http.StatusInternalServerError))
	details := decodeProblemDetails(t, body)
	Expect(details.Code).NotTo(BeNil())
	Expect(*details.Code).To(Equal(errors.CodeInternalGeneral))
}

// TestRecoveryMiddlewareAnswersAfterInformationalResponse keeps 1xx responses
// recoverable: net/http still accepts a final status after them, so a panic at
// that point must be answered, not aborted. Needs a real server - the recorder
// ignores the second WriteHeader.
func TestRecoveryMiddlewareAnswersAfterInformationalResponse(t *testing.T) {
	RegisterTestingT(t)
	captureRecoveryLogs(t)

	srv := httptest.NewServer(RecoveryMiddleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusEarlyHints)
		panic(recoveryTestPanicMsg)
	})))
	t.Cleanup(srv.Close)

	resp, err := srv.Client().Get(srv.URL)
	Expect(err).NotTo(HaveOccurred(), "a 1xx response leaves the request answerable")
	defer func() { Expect(resp.Body.Close()).To(Succeed()) }()

	body, err := io.ReadAll(resp.Body)
	Expect(err).NotTo(HaveOccurred())

	Expect(resp.StatusCode).To(Equal(http.StatusInternalServerError))
	details := decodeProblemDetails(t, body)
	Expect(details.Code).NotTo(BeNil())
	Expect(*details.Code).To(Equal(errors.CodeInternalGeneral))
}

// TestRecoveryMiddlewareRollsBackWritePathPanic covers the transactional half of
// the ticket end to end: a write that already went through the request's
// transaction is rolled back when a later step panics, and the client is told
// the request failed so a retry is safe.
func TestRecoveryMiddlewareRollsBackWritePathPanic(t *testing.T) {
	RegisterTestingT(t)
	captureRecoveryLogs(t)

	factory := mocks.NewMockSessionFactory()
	sqlMock := factory.Sqlmock()
	t.Cleanup(func() {
		sqlMock.ExpectClose()
		Expect(factory.Close()).To(Succeed())
	})

	sqlMock.ExpectBegin()
	sqlMock.ExpectExec("INSERT INTO clusters").WillReturnResult(sqlmock.NewResult(1, 1))
	sqlMock.ExpectRollback()

	runner := db.NewTxRunner(factory)

	handler := RecoveryMiddleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		_ = runner.Do(r.Context(), func(txCtx context.Context) error {
			// The write this request would otherwise lose: it runs inside the
			// transaction the runner opened for the callback.
			if err := factory.New(txCtx).
				Exec("INSERT INTO clusters (id, name) VALUES (?, ?)", "0190f0f0-0000-7000-8000-000000000000", "prod").
				Error; err != nil {
				return err
			}
			panic(recoveryTestPanicMsg)
		})
	}))

	rr := httptest.NewRecorder()
	Expect(func() {
		handler.ServeHTTP(rr, withRequestID(t, http.MethodPost, recoveryTestPath))
	}).NotTo(Panic())

	Expect(rr.Code).To(Equal(http.StatusInternalServerError))
	details := decodeProblemDetails(t, rr.Body.Bytes())
	Expect(details.Code).NotTo(BeNil())
	Expect(*details.Code).To(Equal(errors.CodeInternalGeneral))

	// BEGIN + INSERT + ROLLBACK with no COMMIT expectation: sqlmock fails on an
	// unexpected COMMIT, so this asserts the transaction was never committed.
	Expect(sqlMock.ExpectationsWereMet()).To(Succeed())
}
