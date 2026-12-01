package servecmd

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"testing"
	"time"

	. "github.com/onsi/gomega"
	hfl "github.com/openshift-hyperfleet/hyperfleet-logger"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/openshift-hyperfleet/hyperfleet-api/cmd/hyperfleet-api/server"
	"github.com/openshift-hyperfleet/hyperfleet-api/pkg/api/openapi"
	"github.com/openshift-hyperfleet/hyperfleet-api/pkg/config"
	"github.com/openshift-hyperfleet/hyperfleet-api/pkg/errors"
	"github.com/openshift-hyperfleet/hyperfleet-api/pkg/logger"
	"github.com/openshift-hyperfleet/hyperfleet-api/pkg/registry"
)

// TestBuildAPIServer_TenantMiddlewareWiredWhenEnabled guards the tenant
// middleware's wiring into the composition root, since pkg/tenant's own tests
// never exercise it there and wouldn't catch a dropped/reordered append.
//
// resourceService, adapterStatusService, schemaValidator, and sessionFactory
// are nil: tenant middleware runs ahead of the handlers that would need them,
// so a rejected request never reaches code that dereferences them.
func TestBuildAPIServer_TenantMiddlewareWiredWhenEnabled(t *testing.T) {
	RegisterTestingT(t)
	registry.Reset()
	t.Cleanup(registry.Reset)
	registry.Register(registry.EntityDescriptor{Kind: "Channel", Plural: "channels"})

	cfg := config.NewApplicationConfig()
	cfg.Server.Host = "127.0.0.1"
	cfg.Server.Port = 0 // ephemeral port
	cfg.Server.JWT.Enabled = false
	cfg.Server.Tenant = config.TenantConfig{
		Enabled:      true,
		SystemHeader: "X-HyperFleet-System",
		Dimensions: []config.TenantDimension{
			{Header: "X-HyperFleet-Org", Key: "org", Required: true},
		},
	}

	apiServer, err := BuildAPIServer(cfg, nil, nil, nil, nil)
	Expect(err).NotTo(HaveOccurred())

	listener, err := apiServer.Listen()
	Expect(err).NotTo(HaveOccurred())

	// served closes once Serve returns, so cleanup can block until the
	// goroutine has actually exited instead of racing the next test.
	served := make(chan struct{})
	go func() {
		defer close(served)
		apiServer.Serve(listener)
	}()
	t.Cleanup(func() {
		// t.Context() is already canceled when cleanup runs, so the timeout
		// needs the values without the cancellation to be a real budget.
		shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), time.Second)
		defer cancel()
		Expect(apiServer.Shutdown(shutdownCtx)).To(Succeed())
		<-served
	})

	baseURL := "http://" + listener.Addr().String()

	// Missing the required tenant dimension header: tenant middleware must
	// reject with 403 before the request reaches any entity handler.
	var resp *http.Response
	Eventually(func() error {
		var getErr error
		resp, getErr = http.Get(baseURL + "/api/hyperfleet/v1/channels")
		return getErr
	}, "2s", "25ms").Should(Succeed())
	defer resp.Body.Close()

	Expect(resp.StatusCode).To(Equal(http.StatusForbidden),
		"request missing a required tenant header must be rejected by the tenant middleware")
}

// TestBuildAPIServer_RecoversHandlerPanic guards the panic-recovery wiring in
// the composition root, end to end over a real socket.
//
// A handler panic must reach the client as a gzip-encoded 500
// HYPERFLEET-INT-001 Problem Details response carrying the request ID, not as a
// reset connection. The gzip encoding is the ordering assertion: the body only
// decodes if RecoveryMiddleware sits inside CompressMiddleware, which is why it
// is the last entry in apiMiddleware.
//
// resourceService is nil, so the entity handler panics as soon as it dereferences
// it - a stand-in for any runtime panic on a live request.
func TestBuildAPIServer_RecoversHandlerPanic(t *testing.T) {
	RegisterTestingT(t)
	registry.Reset()
	t.Cleanup(registry.Reset)
	registry.Register(registry.EntityDescriptor{Kind: "Channel", Plural: "channels"})

	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(logger.NewLogger("test", logger.HandlerConfig{
		Level: slog.LevelInfo, Format: hfl.FormatJSON, Output: &logs,
	}))
	t.Cleanup(func() { slog.SetDefault(previous) })

	cfg := config.NewApplicationConfig()
	cfg.Server.Host = "127.0.0.1"
	cfg.Server.Port = 0 // ephemeral port
	cfg.Server.JWT.Enabled = false

	apiServer, err := BuildAPIServer(cfg, nil, nil, nil, nil)
	Expect(err).NotTo(HaveOccurred())

	// Start from an empty request counter so the assertion below can only match
	// the request this test makes.
	server.ResetMetricCollectors()

	listener, err := apiServer.Listen()
	Expect(err).NotTo(HaveOccurred())

	served := make(chan struct{})
	go func() {
		defer close(served)
		_ = apiServer.Serve(listener)
	}()
	t.Cleanup(func() {
		// t.Context() is already canceled when cleanup runs, so the timeout
		// needs the values without the cancellation to be a real budget.
		shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), time.Second)
		defer cancel()
		Expect(apiServer.Shutdown(shutdownCtx)).To(Succeed())
		<-served
	})

	req, err := http.NewRequestWithContext(
		t.Context(), http.MethodGet, "http://"+listener.Addr().String()+"/api/hyperfleet/v1/channels", nil,
	)
	Expect(err).NotTo(HaveOccurred())
	// Set explicitly so net/http leaves the body compressed for us to decode.
	req.Header.Set("Accept-Encoding", "gzip")

	var resp *http.Response
	Eventually(func() error {
		var getErr error
		resp, getErr = http.DefaultClient.Do(req)
		return getErr
	}, "2s", "25ms").Should(Succeed(), "a recovered panic must not reset the connection")
	defer func() {
		// resp stays nil when Eventually gives up, and closing it would panic
		// while the test unwinds, hiding the real failure.
		if resp != nil {
			Expect(resp.Body.Close()).To(Succeed())
		}
	}()

	Expect(resp.StatusCode).To(Equal(http.StatusInternalServerError))
	Expect(resp.Header.Get("Content-Type")).To(Equal("application/problem+json"))
	Expect(resp.Header.Get("Content-Encoding")).To(Equal("gzip"))

	gzipReader, err := gzip.NewReader(resp.Body)
	Expect(err).NotTo(HaveOccurred(), "the 500 body must be a complete gzip stream")
	body, err := io.ReadAll(gzipReader)
	Expect(err).NotTo(HaveOccurred())

	var details openapi.ProblemDetails
	Expect(json.Unmarshal(body, &details)).To(Succeed(), "body: %s", body)
	Expect(details.Status).To(Equal(http.StatusInternalServerError))
	Expect(details.Code).NotTo(BeNil())
	Expect(*details.Code).To(Equal(errors.CodeInternalGeneral))
	Expect(details.TraceId).NotTo(BeNil())
	Expect(resp.Header.Get("X-Request-ID")).To(Equal(*details.TraceId),
		"the trace ID in the body must match the request ID header")

	records := decodeLogRecords(t, &logs)
	panicRecord := findLogRecord(records, "recovered panic while serving request")
	Expect(panicRecord).NotTo(BeNil(), "log output: %s", logs.String())
	Expect(panicRecord["request_id"]).To(Equal(*details.TraceId))

	// Guard the middleware order: recovery has to stay inside the request logger
	// and the metrics wrapper, or a panicking request would lose both its
	// completion record and its 500 count without any test noticing.
	completed := findLogRecord(records, "HTTP request completed")
	Expect(completed).NotTo(BeNil(), "log output: %s", logs.String())
	Expect(completed["status_code"]).To(BeNumerically("==", http.StatusInternalServerError))
	Expect(completed["request_id"]).To(Equal(*details.TraceId))

	Expect(requestCountFor(t, map[string]string{
		"code":   "500",
		"method": http.MethodGet,
		"path":   "/api/hyperfleet/v1/channels",
	})).To(Equal(1.0), "a recovered panic must still be counted as a 500")
}

// decodeLogRecords parses buffered JSON log output into one map per record.
func decodeLogRecords(t *testing.T, logs *bytes.Buffer) []map[string]any {
	t.Helper()
	var records []map[string]any
	decoder := json.NewDecoder(bytes.NewReader(logs.Bytes()))
	for decoder.More() {
		var record map[string]any
		ExpectWithOffset(1, decoder.Decode(&record)).To(Succeed(), "log output: %s", logs.String())
		records = append(records, record)
	}
	return records
}

// findLogRecord returns the first record carrying the given message.
func findLogRecord(records []map[string]any, message string) map[string]any {
	for _, record := range records {
		if record["message"] == message {
			return record
		}
	}
	return nil
}

// requestCountFor returns the requests_total value of the series that matches
// every label in want, or -1 when no series matches.
func requestCountFor(t *testing.T, want map[string]string) float64 {
	t.Helper()
	families, err := prometheus.DefaultGatherer.Gather()
	ExpectWithOffset(1, err).NotTo(HaveOccurred())
	for _, family := range families {
		if family.GetName() != "hyperfleet_api_requests_total" {
			continue
		}
		for _, metric := range family.GetMetric() {
			labels := make(map[string]string, len(metric.GetLabel()))
			for _, pair := range metric.GetLabel() {
				labels[pair.GetName()] = pair.GetValue()
			}
			if matchesLabels(labels, want) {
				return metric.GetCounter().GetValue()
			}
		}
	}
	return -1
}

// matchesLabels reports whether labels carries every entry of want.
func matchesLabels(labels map[string]string, want map[string]string) bool {
	for name, value := range want {
		if labels[name] != value {
			return false
		}
	}
	return true
}
