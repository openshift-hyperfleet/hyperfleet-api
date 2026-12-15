# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added

- TLS for the Helm chart's built-in PostgreSQL (chart 2.1.0): with `database.postgresql.tls.enabled` and `tls.secretName`, it serves the certificate from an existing `kubernetes.io/tls` Secret (for example, issued by cert-manager). The API and `db-migrate` then connect at `verify-full` with that Secret's `ca.crt`, and a `tls-reload` container applies a renewed certificate without a restart. TLS is off by default, so the built-in PostgreSQL keeps the dev opt-down ([#460](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/460))
- Tenant-scoped resource access: all read, list, and delete operations now filter by JSONB containment (`tenancy @> ?`) against the caller's resolved tenant dimensions; a resource outside the caller's tenancy returns 404 (not 403, avoiding an existence leak); system callers remain unscoped
- Write-path restriction limiting system identities (Sentinel, adapters) to status and conditions writes only; `Create`, `Patch`, `Delete`, and `ForceDelete` reject system-identity callers with `HYPERFLEET-AUZ-001`
- Tenant enforcement middleware that resolves caller tenant identity from trusted gateway-injected headers; configurable via `server.tenant` (`enabled`, `system_header`, `dimensions` with header, key, and required flag); system callers receive unscoped context, non-system callers missing required dimensions or resolving zero dimensions receive 403 problem+json
- `HYPERFLEET-AUZ-001` Permission Denied error code for tenant identity rejection responses
- Grafana dashboard for API and database metrics (`charts/dashboards/hyperfleet-api.json`) — covers HTTP request rate/latency, reconciliation pending/stuck gauges, DB query duration/errors, connection pool, and build info ([#311](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/311))
- JWT authentication handler using `golang-jwt/jwt/v5` and `MicahParks/keyfunc/v3` with RS256 validation, configurable issuer and audience, and JWKS key rotation support ([#120](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/120))
- Hard deletion for Clusters and NodePools: resources and their adapter statuses are permanently removed from the database once all required adapters report `Finalized=True` and no child resources remain ([#119](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/119))
- `Finalized` condition aggregation with `WaitingForChildResources` intermediate state when all adapters are finalized but child node pools still exist ([#119](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/119))
- Soft deletion for Clusters and NodePools with `deleted_time` and `deleted_by` fields for tracking deletion requests ([#106](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/106))
- Aggregation logic for resource data ([#91](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/91))
- Version subcommand to CLI ([#84](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/84))
- Condition subfield queries for selective Sentinel polling ([#71](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/71))
- Slice field validation in SliceFilter ([#78](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/78), [#69](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/69))
- Connection retry logic for database sidecar startup coordination ([#69](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/69))
- pgbouncer sidecar to Helm chart for connection pooling ([#69](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/69))
- Health check ping timeout configuration ([#69](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/69))
- Request-level context timeout to transaction middleware ([#69](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/69))
- Connection pool timeout configuration ([#69](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/69))
- PostgreSQL advisory locks for migration coordination in multi-replica deployments ([#72](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/72))
- Search and filtering documentation ([#63](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/63))
- Connection pool and pgbouncer documentation ([#69](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/69))
- HyperFleet API operator guide ([#76](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/76))

### Changed

- **Breaking:** `database.ssl.mode` no longer defaults to `disable`; it is required, so a configuration that relied on the implicit default now fails validation at startup with `Field 'ApplicationConfig.Database.SSL.Mode' failed validation: required`. ADR-0033's transport floor is enforced: `verify-full` requires `database.ssl.root_cert_file` (the connection Secret's `ca.crt` key) and a TCP hostname or IP; `sslmode=disable` is accepted only with `database.ssl.dev_opt_down` (dev-only: kind's embedded PostgreSQL, testcontainers) or `database.ssl.proxy_exception` (a same-pod proxy on a loopback IP or Unix-socket host); `require` and `verify-ca` are always rejected. The Helm chart (2.0.0) defaults the external database path to `verify-full` and mounts the Secret's `ca.crt`; the built-in PostgreSQL renders the dev opt-down until HYPERFLEET-1886 issues its certificate ([#453](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/453))
- **Breaking for operator-managed deployments:** `hyperfleet-operator` renders no `database` block in the API config (it relies on the API's own defaults) and its database Secret contract carries only the five connection keys (`db.host`, `db.port`, `db.name`, `db.user`, `db.password`), so an operator-managed API and its `db-migrate` init container fail at startup on this version. The operator must render the `database.ssl` block and mount the CA before bumping the API image — tracked in [HYPERFLEET-1710](https://redhat.atlassian.net/browse/HYPERFLEET-1710) ([#453](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/453))
- `database.username` no longer defaults to `hyperfleet`; it is required, so a configuration that relied on the implicit default now fails validation at startup with `Field 'ApplicationConfig.Database.Username' failed validation: required`. Set `database.username`, `HYPERFLEET_DATABASE_USERNAME`, `HYPERFLEET_DATABASE_USERNAME_FILE`, or `--db-username` ([#433](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/433))
- JWT JWKS refresh interval reduced from 1 hour to 5 minutes; a token with an unknown `kid` now triggers a rate-limited JWKS refresh (burst 3, one per 30 seconds per issuer; concurrent requests with the same `kid` share one refresh) so signing key rotations take effect without a restart, and tokens still unknown after refresh are rejected with 401; a token is only checked against the keys of the issuer named in its `iss` claim, so it never triggers a JWKS fetch or refresh on another configured issuer; a token naming an unconfigured issuer is rejected as invalid credentials, whatever its expiry ([#422](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/422))
- The JWKS refresh-failure log line is now `failed to refresh JWKS from URL` (it no longer says `with custom CA`) and also covers file + URL issuers without a CA file. A JWKS URL can carry credentials, so the log lines about fetching it no longer include it: this line and `JWKS client configured with custom CA` carry the `issuer` instead of the `url` (the issuer URL is logged without user info, query or fragment), and the error of a failed fetch is not logged, as it can contain the request URL ([#422](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/422))
- Replaced magic strings for resource types and condition types with constants from `pkg/api/status_types.go` across service, handler, presenter, and factory files; separated condition type constants into `AdapterConditionType*` (for `adapter.conditions`) and `ResourceConditionType*` (for `resource.status.conditions`) to clarify usage context ([#172](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/172))
- OpenAPI schema is now consumed from the `hyperfleet-api-spec` Go module (`v1.0.12`) for code generation; `openapi/openapi.yaml` is extracted during `make generate` and is no longer tracked in git ([#155](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/155))
- Replaced OCM SDK authentication handler with standalone JWT middleware, removing `ocm-sdk-go` dependency and its transitive dependencies (`glog`, `bluemonday`, `json-iterator`) ([#120](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/120))
- Upgraded JWT library from `golang-jwt/jwt/v4` to `golang-jwt/jwt/v5` ([#120](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/120))
- Refactored `AdapterStatusDao.Upsert()` to accept a pre-fetched existing record, moving lookup and `LastTransitionTime` preservation logic to the service layer ([#119](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/119))
- Refactored DAO methods to remove Unscoped calls for fetching Clusters and NodePools ([#106](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/106))
- Bumped oapi-codegen version to fix missing `omitempty` on generated response objects ([#106](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/106))
- Updated OpenAPI spec with examples for Cluster and NodePool schemas ([#106](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/106))
- Standardized appVersion and image.tag handling in Helm chart ([#90](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/90))
- Aligned Helm chart with conventions standard ([#87](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/87))
- Streamlined configuration system with Viper, removed getters and _FILE suffix pattern ([#75](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/75))
- Used CHANGE_ME placeholder for image registry ([#83](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/83))

### Removed

- OCM SDK dependency (`ocm-sdk-go`), OCM client (`pkg/client/ocm/`), OCM configuration (`pkg/config/ocm.go`), OCM logger bridge (`pkg/logger/ocm_bridge.go`), and OCM authorization mocks ([#120](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/120))
- Accidentally committed OCM sample binary `serve` at the repository root and the unreferenced `img.png`; `/serve` is now gitignored alongside `/bin/` ([#426](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/426))

### Fixed

- A panic in a handler now returns a `500` `HYPERFLEET-INT-001` Problem Details response with a trace ID instead of resetting the connection; the panic is logged with its stack and the request ID, and a response that had already started is aborted rather than extended with an error body ([#437](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/437))
- JWT issuers configured with both `jwk_cert_file` and `jwk_cert_url` but no `jwk_cert_ca_file` now fetch and refresh the JWKS URL; previously the URL was silently ignored and only the file keys were used ([#422](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/422))
- Restricted `order` query parameter to only allow specific whitelisted fields ([#244](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/244))
- Validated adapter status conditions in handler layer ([#88](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/88))
- Removed org prefix from image.repository default ([#86](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/86))
- Addressed revive linter violations from enabled linting standard ([#85](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/85))
- Truncated migrations table in CleanDB to ensure migrations re-run ([#72](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/72))
- Added fallback default for AdvisoryLockTimeout ([#72](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/72))
- Rejected not operator for condition queries ([#80](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/80))
- SliceFilter star propagation in query processing ([#79](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/79))
- Used 0.0.0-dev version for dev image builds ([#77](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/77))
- Aligned health ping timeout with K8s probe timeout ([#69](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/69))
- Hardened pgbouncer config and health check responses ([#69](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/69))
- pgbouncer secret handling, connection leak, and lint ([#69](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/69))

## [0.1.1](https://github.com/openshift-hyperfleet/hyperfleet-api/compare/v0.1.0...v0.1.1) - 2026-03-09

### Added

- Test suite for presenter package ([#64](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/64))
- DatabaseConfig test coverage and improved advisory lock tests ([#72](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/72))
- Prometheus metrics with `hyperfleet_db_` prefix to database layer ([#58](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/58))

### Changed

- Updated copyright year to 2026 ([#58](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/58))
- Renamed metrics to use `hyperfleet_api_` prefix for consistency ([#57](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/57))
- Standardized Dockerfiles and Makefile for building images ([#59](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/59))

### Fixed

- CA certificates missing in ubi9-micro runtime image ([#74](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/74))
- VERSION collision with go-toolset base image ([#70](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/70))
- Config file resolution broken by -trimpath build flag ([#66](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/66))
- Enforced mandatory conditions in adapter status ([#60](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/60))
- SliceFilter usage in handlers and time field handling ([#64](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/64))
- Helm chart testing and default image registry ([#62](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/62))
- Reset and re-seed buildInfoMetric in ResetMetricCollectors ([#57](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/57))
- Rejected creation requests with missing spec field ([#56](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/56))

## [0.1.0](https://github.com/openshift-hyperfleet/hyperfleet-api/compare/c33867f...v0.1.0) - 2026-02-16

### Added

- PodDisruptionBudget to Helm chart ([#44](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/44))
- ServiceMonitor to Helm chart for Prometheus Operator integration ([#43](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/43))
- YAML table format for adapter requirements ([#41](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/41))
- Configurable adapter requirements ([#40](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/40))
- Condition-based search with GIN index for improved query performance ([#39](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/39))
- Health endpoints (`/healthz`, `/readyz`) and graceful shutdown ([#34](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/34))
- User-friendly search syntax with lowercase Base32 ID encoding ([#16](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/16))
- Schema validation for cluster and nodepool specifications ([#12](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/12))
- Generation field for NodePool management ([#22](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/22))
- OpenAPI schema embedded in Docker image for runtime validation ([#14](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/14))
- Helm chart for Kubernetes deployment ([#16](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/16))
- gomock/mockgen infrastructure for service mocks ([#10](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/10))
- Bingo for Go tool dependency management ([#9](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/9))
- Linux/amd64 platform support for container builds ([#17](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/17))
- Integration tests for conditions ([#39](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/39))
- Dynamic table discovery for test cleanup ([#32](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/32))
- Operational runbook and metrics documentation ([#45](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/45))
- ServiceMonitor configuration documentation ([#43](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/43))
- Params constraints documentation ([#55](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/55))

### Changed

- BREAKING CHANGE: Updated OpenAPI spec for conditions-based status model ([#39](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/39))
- Aligned cluster and nodepool name validation with CS rules ([#48](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/48))
- Implemented RFC 9457 Problem Details error model for standardized error responses ([#37](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/37))
- Migrated to oapi-codegen for OpenAPI code generation ([#33](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/33))
- Aligned logging with HyperFleet structured logging specification ([#31](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/31))
- Integrated database logging with LOG_LEVEL ([#35](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/35))
- Renamed Makefile binary target to build with output to bin/ ([#30](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/30))
- Consolidated and streamlined documentation structure ([#21](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/21))
- Configured rh-hooks-ai for AI-readiness and security compliance ([#18](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/18))
- Migrated to HyperFleet v2 architecture ([#3](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/3))

### Removed

- Phase validation from status types in favor of conditions-based model ([#39](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/39))
- Generated mock files from git tracking ([#10](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/10))
- Generated OpenAPI code from git tracking ([#3](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/3))
- .claude directory from git tracking ([#45](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/45))

### Fixed

- Prevented duplicate nodepool names within a cluster ([#53](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/53))
- Returned 404 for non-existent cluster statuses ([#54](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/54))
- First adapter status report now correctly initializes with Available=Unknown ([#52](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/52))
- Integration tests updated to match new first-report behavior ([#52](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/52))
- Added timeout to testcontainer teardown to prevent Prow hang ([#52](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/52))
- Centralized adapter config to avoid duplicate logs ([#46](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/46))
- Avoided exposing secret values in runbook ([#45](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/45))
- Made adapter configuration mandatory ([#46](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/46))
- Used explicit nil checks for PDB values ([#44](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/44))
- Fixed goconst, gocritic, gosec, unparam and lll lint issues ([#42](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/42))
- Prevented fmt.Sprintf panic when reason contains % without values ([#37](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/37))
- Avoided leaking database error details to API clients ([#37](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/37))
- Omitted empty Instance and TraceId from Problem Details JSON ([#37](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/37))
- Added missing error codes to errorDefinitions map ([#37](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/37))
- MVP phase logic to only return Ready or NotReady ([#9](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/9))
- Cluster and nodepool name validation ([#16](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/16))
- Silent error suppression ([#26](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/26))
- Propagated JSON unmarshal errors ([#26](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/26))
- Lint failures in presubmit jobs ([#12](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/12), [#6](https://github.com/openshift-hyperfleet/hyperfleet-api/pull/6))

### Security

[Unreleased]: https://github.com/openshift-hyperfleet/hyperfleet-api/compare/v0.1.1...HEAD
