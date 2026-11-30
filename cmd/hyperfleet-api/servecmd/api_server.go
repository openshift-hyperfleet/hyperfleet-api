package servecmd

import (
	"fmt"

	"github.com/openshift-hyperfleet/hyperfleet-api/cmd/hyperfleet-api/server"
	requestlogging "github.com/openshift-hyperfleet/hyperfleet-api/cmd/hyperfleet-api/server/logging"
	"github.com/openshift-hyperfleet/hyperfleet-api/pkg/auth"
	"github.com/openshift-hyperfleet/hyperfleet-api/pkg/config"
	"github.com/openshift-hyperfleet/hyperfleet-api/pkg/logger"
	"github.com/openshift-hyperfleet/hyperfleet-api/pkg/middleware"
	"github.com/openshift-hyperfleet/hyperfleet-api/pkg/services"
	"github.com/openshift-hyperfleet/hyperfleet-api/pkg/tenant"
	"github.com/openshift-hyperfleet/hyperfleet-api/pkg/validators"
)

// BuildAPIServer assembles the middleware chains and route registrars, then
// wires them into a router and HTTP server.
//
// Middleware slices that depend on runtime decisions (tracing on/off, auth
// on/off) are built here rather than inside the server package, so that package
// stays free of both pkg/config and those decisions.
func BuildAPIServer(
	cfg *config.ApplicationConfig,
	resourceService services.ResourceService,
	adapterStatusService services.AdapterStatusService,
	schemaValidator *validators.SchemaValidator,
	jwtHandler *auth.JWTHandler,
) (*server.APIServer, error) {
	mainMiddleware := []server.Middleware{logger.RequestIDMiddleware}
	if cfg.Tracing.Enabled {
		mainMiddleware = append(mainMiddleware, middleware.OTelMiddleware)
	}
	masker := middleware.NewMaskingMiddleware(cfg.Logging)
	mainMiddleware = append(mainMiddleware, requestlogging.RequestLoggingMiddleware(masker))

	// Middlewares are applied in slice order, outermost first, so
	// RecoveryMiddleware deliberately comes last: the 500 it writes for a
	// recovered panic has to travel back through the compression and metrics
	// wrappers (see its doc comment for the full ordering rationale).
	apiMiddleware := []server.Middleware{
		server.MetricsMiddleware,
		server.CompressMiddleware,
		server.RecoveryMiddleware,
	}

	protectedAPIMiddleware := []server.Middleware{
		middleware.SchemaValidationMiddleware(schemaValidator),
		middleware.RequestTimeoutMiddleware(cfg.Database.Pool.RequestTimeout),
	}

	var authMiddleware []server.Middleware
	if cfg.Server.JWT.Enabled {
		if jwtHandler == nil {
			return nil, fmt.Errorf("JWT authentication is enabled but no JWT handler was provided")
		}
		callerIdentityMiddleware := auth.NewCallerIdentityMiddleware()
		authMiddleware = append(
			authMiddleware,
			jwtHandler.Middleware,
			callerIdentityMiddleware.ResolveCallerIdentity,
		)
	}
	if cfg.Server.Tenant.Enabled {
		tenantResolver := tenant.NewResolver(cfg.Server.Tenant)
		authMiddleware = append(authMiddleware, tenantResolver.ResolveTenant)
	}

	registrars := []server.RouteRegistrar{
		server.NewEntityRouteRegistrar(resourceService, adapterStatusService, schemaValidator),
	}

	router, err := server.NewRouterFromConfig(
		mainMiddleware, apiMiddleware, protectedAPIMiddleware, authMiddleware, registrars,
	)
	if err != nil {
		return nil, err
	}

	return server.NewAPIServer(cfg.Server, router), nil
}
