package server

import (
	"log/slog"
	"net/http"
	"runtime/debug"

	"github.com/openshift-hyperfleet/hyperfleet-api/pkg/api/response"
	"github.com/openshift-hyperfleet/hyperfleet-api/pkg/errors"
	"github.com/openshift-hyperfleet/hyperfleet-api/pkg/logger"
)

// RecoveryMiddleware converts a panic raised by any downstream handler or
// middleware into a logged event and a clean 500 HYPERFLEET-INT-001 Problem
// Details response.
//
// Without it, net/http's per-connection recovery logs the panic to stderr,
// strips every correlation field, and closes the socket: the client sees a
// reset connection with no response body, which is indistinguishable from a
// total failure and invites a retry of a request that may already have taken
// effect.
//
// Placement matters. This middleware must wrap the handlers, so it runs after
// (inner to) the middleware that has to observe the response it writes:
//
//   - RequestIDMiddleware, so the 500 carries the request's trace ID.
//   - RequestLoggingMiddleware and MetricsMiddleware, so the request still gets
//     a completion record and a 500 count.
//   - CompressMiddleware, so the 500 body is written through the still-open
//     gzip writer. Anywhere outside it, gzipResponseWriter's deferred Close
//     fires first during panic unwinding and puts invalid gzip bytes on the
//     wire before this middleware could write a status line.
//
// Database transactions do not need this middleware to roll back: mutation
// services own their transaction boundary (db.TransactionRunner.Do), whose
// deferred rollback runs while the panic unwinds.
func RecoveryMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tracked := &recoveryResponseWriter{ResponseWriter: w}
		defer func() {
			recovered := recover()
			if recovered == nil {
				return
			}

			// net/http uses this sentinel to abort a response without logging a
			// stack. It is deliberate, so it keeps unwinding untouched.
			if recovered == http.ErrAbortHandler {
				panic(recovered)
			}

			slog.ErrorContext(r.Context(),
				"Recovered panic while serving request",
				logger.HTTPMethod(r.Method),
				logger.HTTPPath(r.URL.Path),
				logger.HTTPStatusCode(http.StatusInternalServerError),
				"panic", recovered,
				// Distinct from the automatic stack_trace: that one starts at the
				// log call, this one starts where the panic was raised.
				"panic_stack", string(debug.Stack()),
			)

			// Once the status line is on the wire the response cannot be
			// rewritten. Abort the connection instead of appending a 500 body to
			// a partially written success, so the client observes a failed
			// transfer rather than a truncated 2xx. The panic is already logged
			// above, hence the sentinel (no second, unstructured stack dump).
			if tracked.committed {
				panic(http.ErrAbortHandler)
			}

			// A handler that set Content-Length and panicked before writing its
			// body would leave net/http rejecting the longer Problem Details
			// body with ErrContentLength, costing the client its 500 entirely.
			tracked.Header().Del("Content-Length")

			// Empty reason keeps the canonical "Unspecified error" detail, so
			// nothing about the panic leaks to the caller.
			response.WriteServiceErrorResponse(r.Context(), tracked, r, errors.GeneralError(""))
		}()

		next.ServeHTTP(tracked, r)
	})
}

// recoveryResponseWriter records whether the response has started, which decides
// whether a recovered panic can still be answered with a 500.
type recoveryResponseWriter struct {
	http.ResponseWriter
	committed bool
}

// WriteHeader records whether the response has started and delegates.
//
// Informational (1xx) responses do not start the final response - net/http
// still accepts a final status after them - so they leave the response
// recoverable.
func (w *recoveryResponseWriter) WriteHeader(code int) {
	if code >= http.StatusOK {
		w.committed = true
	}
	w.ResponseWriter.WriteHeader(code)
}

// Write records that the response has started and delegates.
func (w *recoveryResponseWriter) Write(b []byte) (int, error) {
	w.committed = true
	return w.ResponseWriter.Write(b)
}
