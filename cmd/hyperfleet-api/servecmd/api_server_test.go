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
		Level: slog.LevelError, Format: hfl.FormatJSON, Output: &logs,
	}))
	t.Cleanup(func() { slog.SetDefault(previous) })

	cfg := config.NewApplicationConfig()
	cfg.Server.Host = "127.0.0.1"
	cfg.Server.Port = 0 // ephemeral port
	cfg.Server.JWT.Enabled = false

	apiServer, err := BuildAPIServer(cfg, nil, nil, nil, nil)
	Expect(err).NotTo(HaveOccurred())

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
	defer func() { Expect(resp.Body.Close()).To(Succeed()) }()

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

	var record map[string]any
	Expect(json.Unmarshal(bytes.TrimSpace(logs.Bytes()), &record)).To(Succeed(), "log output: %s", logs.String())
	Expect(record["message"]).To(Equal("recovered panic while serving request"))
	Expect(record["request_id"]).To(Equal(*details.TraceId))
}
