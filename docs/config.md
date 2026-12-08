# HyperFleet API Configuration Guide

Complete reference for configuring HyperFleet API following the [HyperFleet Configuration Standard](https://github.com/openshift-hyperfleet/architecture/blob/main/hyperfleet/standards/configuration.md).

---

## Quick Start

**Development:**

```bash
# Create config.yaml with database settings, then:
hyperfleet-api serve --config=config.yaml
```

**Production (Kubernetes):**

```bash
helm install hyperfleet-api oci://quay.io/redhat-services-prod/hyperfleet-tenant/hyperfleet/hyperfleet-api-chart:<tag>
```

> **Note:** You may also choose to install from the ./charts folder, if you've cloned this repository locally.

See [Configuration Examples](#configuration-examples) for complete setup.

---

## Configuration Methods

HyperFleet API supports multiple configuration sources:

| Method | Use Case | Example |
|--------|----------|---------|
| **Configuration File** | Local development, complex configs | `config.yaml` with all settings |
| **Environment Variables** | Kubernetes (secretKeyRef), CI/CD | `HYPERFLEET_DATABASE_HOST=localhost` |
| **CLI Flags** | Quick overrides, testing | `--server-port=9000` |

All configuration follows these conventions:

- **Environment variables**: `HYPERFLEET_*` prefix, uppercase, underscores (e.g., `HYPERFLEET_SERVER_PORT`)
- **CLI flags**: `--kebab-case`, lowercase, hyphens (e.g., `--server-port`)
- **YAML properties**: `snake_case`, lowercase, underscores (e.g., `server.port`)

---

## Configuration Priority

Configuration sources are applied in the following order (highest to lowest priority):

```text
1. Command-line flags (highest)
   ↓
2. Environment variables (e.g., HYPERFLEET_DATABASE_PASSWORD)
   ↓
3. Configuration file (config.yaml or ConfigMap)
   ↓
4. Default values (lowest)
```

**Examples**:

*Flag overrides environment variable:*

```bash
export HYPERFLEET_SERVER_PORT=8000
hyperfleet-api serve --server-port=9000
# Result: Uses 9000 (flag wins)
```

*Environment variable overrides config file:*

```bash
# config.yaml has: database.password: "config-password"
export HYPERFLEET_DATABASE_PASSWORD=secret-password
# Result: Uses "secret-password" (env var wins)
```

**Special Case - OpenTelemetry Tracing:**

`HYPERFLEET_TRACING_ENABLED` (Tracing standard) has special precedence for cross-component consistency:

```text
HYPERFLEET_TRACING_ENABLED > config (env/flags) > default
```

See [OpenTelemetry Configuration](#opentelemetry-configuration) for details.

---

## Configuration File Locations

The configuration file is resolved in the following order:

1. **`--config` flag** - Explicit path provided via CLI

   ```bash
   hyperfleet-api serve --config=/path/to/config.yaml
   ```

2. **`HYPERFLEET_CONFIG` environment variable** - Path in environment

   ```bash
   export HYPERFLEET_CONFIG=/path/to/config.yaml
   ```

3. **Default paths** - Automatic discovery
   - Production: `/etc/hyperfleet/config.yaml`
   - Development: `./configs/config.yaml`

If none are found, the application continues normally using environment variables and CLI flags.

---

## Core Configuration

These settings are required or commonly used by most deployments.

### Database Configuration

PostgreSQL database connection settings.

| Property | Type | Default | Description |
|----------|------|---------|-------------|
| `database.dialect` | string | `postgres` | Database dialect |
| `database.host` | string | `localhost` | Database server hostname |
| `database.host_file` | string | `""` | Path to a file containing the database host (overrides `database.host` when set) |
| `database.port` | int | `5432` | Database server port |
| `database.port_file` | string | `""` | Path to a file containing the database port (overrides `database.port` when set) |
| `database.name` | string | `hyperfleet` | Database name |
| `database.name_file` | string | `""` | Path to a file containing the database name (overrides `database.name` when set) |
| `database.username` | string | `""` (required) | Database username |
| `database.username_file` | string | `""` | Path to a file containing the database username (overrides `database.username` when set) |
| `database.password` | string | `""` | Database password (**use env var with secretKeyRef for Kubernetes**) |
| `database.password_file` | string | `""` | Path to a file containing the database password (overrides `database.password` when set) |
| `database.ssl.mode` | string | *(none — required)* | SSL mode (ADR-0033): `verify-full` (the floor, requires `root_cert_file` and a TCP hostname or IP `database.host`) or `disable` (only with `dev_opt_down` or `proxy_exception`); `require` and `verify-ca` are always rejected |
| `database.ssl.root_cert_file` | string | `""` | Root CA certificate for SSL verification (required with `verify-full`) |
| `database.ssl.dev_opt_down` | bool | `false` | Dev-only departure from ADR-0033's floor: acknowledges `sslmode=disable` for ephemeral local development (kind's embedded PostgreSQL, testcontainers); never in production |
| `database.ssl.proxy_exception` | bool | `false` | ADR-0033's proxy-terminated TLS departure: plaintext to a same-pod proxy on a loopback IP or Unix-socket host; the proxy verifies PostgreSQL |
| `database.pool.max_connections` | int | `50` | Maximum open database connections |
| `database.pool.max_idle_connections` | int | `10` | Maximum idle database connections |
| `database.pool.conn_max_lifetime` | duration | `5m` | Maximum connection lifetime |
| `database.pool.conn_max_idle_time` | duration | `1m` | Maximum connection idle time |
| `database.pool.request_timeout` | duration | `30s` | Database request timeout |
| `database.pool.conn_retry_attempts` | int | `10` | Connection retry attempts on startup (for sidecar startup races) |
| `database.pool.conn_retry_interval` | duration | `3s` | Interval between connection retry attempts |
| `database.debug` | bool | `false` | Enable SQL query logging |

**Example:**

```yaml
database:
  host: postgres.example.com
  port: 5432
  name: hyperfleet
  username: hyperfleet
  # Password via environment variable (recommended for Kubernetes: secretKeyRef)
  ssl:
    mode: verify-full
    root_cert_file: /etc/certs/ca.crt
  pool:
    max_connections: 100
    max_idle_connections: 20
    conn_max_lifetime: 10m
    conn_max_idle_time: 2m
    request_timeout: 60s
    conn_retry_attempts: 15
    conn_retry_interval: 5s
```


### Logging Configuration

Logging behavior and output settings.

| Property | Type | Default | Description |
|----------|------|---------|-------------|
| `logging.level` | string | `info` | Log level: `debug`, `info`, `warn`, `error` |
| `logging.format` | string | `json` | Log format: `json`, `text` |
| `logging.output` | string | `stdout` | Log output: `stdout`, `stderr` |
| `logging.otel.enabled` (deprecated) | bool | `true` | Legacy OpenTelemetry setting; `tracing.enabled` is active and takes precedence when both are configured. If `tracing.enabled` is unset, this setting is used as a fallback. |
| `logging.masking.enabled` | bool | `true` | Enable sensitive request-header masking in logs |

**Example:**

```yaml
logging:
  level: info
  format: json
  output: stdout
  masking:
    enabled: true
    headers:
      - Authorization
      - Cookie
    fields:
      - password
      - token
```

### OpenTelemetry Configuration

OpenTelemetry tracing is configured via standard environment variables following the [HyperFleet Tracing Standard](https://github.com/openshift-hyperfleet/architecture/blob/main/hyperfleet/standards/tracing.md).

**Enabling Tracing:**

| Property | Environment Variable | Type | Default | Description |
|----------|---------------------|------|---------|-------------|
| `tracing.enabled` | `HYPERFLEET_TRACING_ENABLED` | bool | `true` | Enable OpenTelemetry tracing (active setting; takes precedence over deprecated `logging.otel.enabled`) |

**Standard OpenTelemetry Environment Variables:**

Once enabled, tracing is configured using standard OpenTelemetry variables:

| Variable | Description | Default |
|----------|-------------|---------|
| `OTEL_SERVICE_NAME` | Service name in traces | `hyperfleet-api` |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | OTLP collector endpoint | stdout exporter |
| `OTEL_EXPORTER_OTLP_PROTOCOL` | Export protocol (`grpc` or `http/protobuf`) | `grpc` |
| `OTEL_TRACES_SAMPLER` | Sampler type | `parentbased_always_on` |
| `OTEL_TRACES_SAMPLER_ARG` | Sampling rate (only used with ratio-based samplers) | `""` |
| `OTEL_RESOURCE_ATTRIBUTES` | Additional resource attributes (k=v,k2=v2) | - |

**See:** [Logging Documentation](logging.md#opentelemetry-integration) for tracing configuration details and [Tracing Standard](https://github.com/openshift-hyperfleet/architecture/blob/main/hyperfleet/standards/tracing.md#configuration) for complete reference.

---

## Advanced Configuration

<details>
<summary><b>Server Configuration</b> (click to expand)</summary>

HTTP server settings for the API endpoint.

| Property | Type | Default | Description |
|----------|------|---------|-------------|
| `server.hostname` | string | `""` | Public hostname for logging (optional) |
| `server.host` | string | `localhost` | Server bind host (`0.0.0.0` for Kubernetes) |
| `server.port` | int | `8000` | Server bind port |
| `server.openapi_schema_path` | string | `openapi/openapi.yaml` | Path to OpenAPI schema for spec validation. API fails to start if missing or invalid. |
| `server.timeouts.read` | duration | `5s` | HTTP read timeout |
| `server.timeouts.write` | duration | `30s` | HTTP write timeout |
| `server.tls.enabled` | bool | `false` | Enable HTTPS/TLS |
| `server.tls.cert_file` | string | `""` | Path to TLS certificate file |
| `server.tls.key_file` | string | `""` | Path to TLS key file |
| `server.jwt.enabled` | bool | `true` | Enable JWT authentication |
| `server.jwt.configs` | list | `[]` | YAML only. List of JWT issuer configurations (required when JWT is enabled). See [Issuer configuration reference](authentication.md#issuer-configuration-reference) for all fields and defaults. |

**Example:**

```yaml
server:
  hostname: api.example.com
  host: 0.0.0.0
  port: 8000
  tls:
    enabled: true
    cert_file: /etc/certs/tls.crt
    key_file: /etc/certs/tls.key
  jwt:
    enabled: true
    configs:
      - issuer_url: ...   # see field reference below
```

See [Issuer configuration reference](authentication.md#issuer-configuration-reference) for the complete field table, defaults, and examples.

### Caller Identity

See [Caller identity for audit](authentication.md#caller-identity-for-audit) for full details on identity resolution, precedence rules, and per-issuer configuration.

### Tenant Enforcement

Optional per-request tenant scoping. Tenant identity arrives as trusted HTTP headers injected by a gateway (Envoy + Authorino), or — with `claims_enabled` — from the validated wristband's claims (edge+api deployments). See [Tenant isolation](authentication.md#tenant-isolation) for the conceptual model and trust boundary.

| Property | Type | Default | Description |
|----------|------|---------|-------------|
| `server.tenant.enabled` | bool | `false` | Enable the tenant enforcement middleware |
| `server.tenant.claims_enabled` | bool | `false` | Read tenant dimensions and system identity from the validated wristband's claims instead of headers (edge+api mode; requires `server.jwt.enabled`). Without a validated token, resolution falls back to headers. |
| `server.tenant.system_header` | string | `""` | Trusted header marking system callers (e.g. Sentinel, adapters) that bypass scoping. A caller is treated as system when this header's value equals `true` (case-insensitive); in claims mode the `hf_system` claim plays that role instead. Required when `enabled` is `true`. |
| `server.tenant.dimensions` | list | `[]` | YAML only. Tenant dimension mappings. Required (non-empty) when `enabled` is `true`, and at least one entry must have `required: true`. |

Each entry in `server.tenant.dimensions` has the following fields:

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `header` | string | Yes | Trusted gateway-injected HTTP header carrying this dimension's value |
| `claim` | string | No (defaults to `key`) | Wristband claim carrying this dimension's value in claims mode. Set explicitly when the claim name differs from the key (e.g. key `org`, claim `org_id`). |
| `key` | string | Yes | Tenancy map key the dimension value is stored under (drives the `tenancy @> ?` DB match) |
| `required` | bool | No (default `false`) | Whether a non-system caller must present this dimension |

**Example:**

```yaml
server:
  tenant:
    enabled: true
    system_header: X-HyperFleet-System
    dimensions:
      - header: X-HyperFleet-Org
        claim: org_id
        key: org
        required: true
      - header: X-HyperFleet-Project
        claim: project_id
        key: project
        required: false
```

Dimension values must match `^[A-Za-z0-9._-]+$` and be at most 63 characters from headers, or 255 from wristband claims (the claims bound accommodates Oracle OCIDs, which exceed the DNS label limit). A non-system caller missing a required dimension, presenting an invalid dimension value, or resolving zero dimensions is rejected with `403 Forbidden` before any database access.

</details>

<details>
<summary><b>Metrics Configuration</b> (click to expand)</summary>

Prometheus metrics endpoint settings.

| Property | Type | Default | Description |
|----------|------|---------|-------------|
| `metrics.host` | string | `localhost` | Metrics bind host (`0.0.0.0` for Kubernetes) |
| `metrics.port` | int | `9090` | Metrics port |
| `metrics.tls.enabled` | bool | `false` | Enable TLS for metrics endpoint |
| `metrics.label_metrics_inclusion_duration` | duration | `168h` | Duration to include label metrics (7 days) |

**Example:**

```yaml
metrics:
  host: 0.0.0.0  # Required for Kubernetes Service access
  port: 9090
  tls:
    enabled: false
```

</details>

<details>
<summary><b>Health Configuration</b> (click to expand)</summary>

Health check endpoint settings.

| Property | Type | Default | Description |
|----------|------|---------|-------------|
| `health.host` | string | `localhost` | Health bind host (`0.0.0.0` for Kubernetes) |
| `health.port` | int | `8080` | Health port |
| `health.tls.enabled` | bool | `false` | Enable TLS for health endpoint |
| `health.shutdown_timeout` | duration | `20s` | Graceful shutdown timeout |
| `health.db_ping_timeout` | duration | `2s` | Database ping timeout for readiness check |

**Example:**

```yaml
health:
  host: 0.0.0.0  # Required for Kubernetes probes
  port: 8080
  shutdown_timeout: 30s
  db_ping_timeout: 2s
```

</details>

<details>
<summary><b>Condition Mapping (CEL)</b> (click to expand)</summary>

Each entity can define CEL-based condition mapping rules that expose
provider-specific adapter conditions in the public `status.conditions` array.

**Lifecycle:**

- Rules are compiled at startup (fail-fast). Invalid CEL expressions prevent API startup.
- Evaluation happens during status aggregation. Adapter entries with any `Unknown` condition are excluded entirely.

**Reserved condition types** (cannot be overridden by mapping):

- `Reconciled`
- `LastKnownReconciled`
- Per-adapter synthesized types (auto-generated from `required_adapters`).
  Example: `validation` adapter produces `ValidationSuccessful` condition type.

**CEL Context Variables:**

| Variable | Type | Description |
|----------|------|-------------|
| `statuses` | `list(dyn)` | Array of adapter statuses. Each entry: `adapter` (string), `observed_generation` (number), `conditions` (array), `data` (map) |
| `resource` | `dyn` | Full cluster/nodepool object as map (sensitive fields masked) |

**Custom CEL Functions:**

| Function | Description |
|----------|-------------|
| `toJson(value)` | Marshal any value to a JSON string |
| `dig(target, "dot.path")` | Safe nested navigation returning `null` on missing keys |

**Security:** Adapter data fields matching sensitive patterns (`password`, `secret`, `token`,
`auth`, `private`, `connection`, `cert`, `credential`, etc.) are automatically masked with
`***REDACTED***` before CEL evaluation. This prevents credential leakage in public
condition messages/reasons. See `pkg/util/mask_sensitive.go` for the full pattern list.

**Field Length Constraints:**

| Field | Limit | Behavior |
|-------|-------|----------|
| `type` | 100 chars | Validation error (prevents startup) |
| `reason` | 256 chars | Condition skipped if exceeded |
| `message` | 2048 chars | Truncated if exceeded |

**Example:**

```yaml
entities:
  - kind: Cluster
    conditions:
      - type: LandingZoneReady
        when:
          expression: |
            statuses.exists(s, s.adapter == "landing-zone-adapter"
              && s.conditions.exists(c, c.type == "NamespaceReady"))
        output:
          status:
            expression: |
              statuses.filter(s, s.adapter == "landing-zone-adapter")[0]
                .conditions.filter(c, c.type == "NamespaceReady")[0].status
          reason:
            expression: |
              statuses.filter(s, s.adapter == "landing-zone-adapter")[0]
                .conditions.filter(c, c.type == "NamespaceReady")[0].reason
          message:
            expression: |
              "Landing zone: " + statuses.filter(s, s.adapter == "landing-zone-adapter")[0]
                .conditions.filter(c, c.type == "NamespaceReady")[0].message
```

</details>

---

## Complete Reference

### All Configuration Properties

Complete table of all configuration properties, their environment variables, and types.

| Config Path | Environment Variable | Type | Default |
|-------------|---------------------|------|---------|
| **Server** | | | |
| `server.hostname` | `HYPERFLEET_SERVER_HOSTNAME` | string | `""` |
| `server.host` | `HYPERFLEET_SERVER_HOST` | string | `localhost` |
| `server.port` | `HYPERFLEET_SERVER_PORT` | int | `8000` |
| `server.openapi_schema_path` | `HYPERFLEET_SERVER_OPENAPI_SCHEMA_PATH` | string | `openapi/openapi.yaml` |
| `server.timeouts.read` | `HYPERFLEET_SERVER_TIMEOUTS_READ` | duration | `5s` |
| `server.timeouts.write` | `HYPERFLEET_SERVER_TIMEOUTS_WRITE` | duration | `30s` |
| `server.tls.enabled` | `HYPERFLEET_SERVER_TLS_ENABLED` | bool | `false` |
| `server.tls.cert_file` | `HYPERFLEET_SERVER_TLS_CERT_FILE` | string | `""` |
| `server.tls.key_file` | `HYPERFLEET_SERVER_TLS_KEY_FILE` | string | `""` |
| `server.jwt.enabled` | `HYPERFLEET_SERVER_JWT_ENABLED` | bool | `true` |
| `server.jwt.configs` | (YAML only) | list | `[]` |
| `server.tenant.enabled` | `HYPERFLEET_SERVER_TENANT_ENABLED` | bool | `false` |
| `server.tenant.system_header` | `HYPERFLEET_SERVER_TENANT_SYSTEM_HEADER` | string | `""` |
| `server.tenant.dimensions` | (YAML only) | list | `[]` |
| **Database** | | | |
| `database.dialect` | `HYPERFLEET_DATABASE_DIALECT` | string | `postgres` |
| `database.host` | `HYPERFLEET_DATABASE_HOST` | string | `localhost` |
| `database.host_file` | `HYPERFLEET_DATABASE_HOST_FILE` | string | `""` |
| `database.port` | `HYPERFLEET_DATABASE_PORT` | int | `5432` |
| `database.port_file` | `HYPERFLEET_DATABASE_PORT_FILE` | string | `""` |
| `database.name` | `HYPERFLEET_DATABASE_NAME` | string | `hyperfleet` |
| `database.name_file` | `HYPERFLEET_DATABASE_NAME_FILE` | string | `""` |
| `database.username` | `HYPERFLEET_DATABASE_USERNAME` | string | `""` (required) |
| `database.username_file` | `HYPERFLEET_DATABASE_USERNAME_FILE` | string | `""` |
| `database.password` | `HYPERFLEET_DATABASE_PASSWORD` | string | `""` |
| `database.password_file` | `HYPERFLEET_DATABASE_PASSWORD_FILE` | string | `""` |
| `database.debug` | `HYPERFLEET_DATABASE_DEBUG` | bool | `false` |
| `database.ssl.mode` | `HYPERFLEET_DATABASE_SSL_MODE` | string | *(none — required)* |
| `database.ssl.root_cert_file` | `HYPERFLEET_DATABASE_SSL_ROOT_CERT_FILE` | string | `""` |
| `database.ssl.dev_opt_down` | `HYPERFLEET_DATABASE_SSL_DEV_OPT_DOWN` | bool | `false` |
| `database.ssl.proxy_exception` | `HYPERFLEET_DATABASE_SSL_PROXY_EXCEPTION` | bool | `false` |
| `database.pool.max_connections` | `HYPERFLEET_DATABASE_POOL_MAX_CONNECTIONS` | int | `50` |
| `database.pool.max_idle_connections` | `HYPERFLEET_DATABASE_POOL_MAX_IDLE_CONNECTIONS` | int | `10` |
| `database.pool.conn_max_lifetime` | `HYPERFLEET_DATABASE_POOL_CONN_MAX_LIFETIME` | duration | `5m` |
| `database.pool.conn_max_idle_time` | `HYPERFLEET_DATABASE_POOL_CONN_MAX_IDLE_TIME` | duration | `1m` |
| `database.pool.request_timeout` | `HYPERFLEET_DATABASE_POOL_REQUEST_TIMEOUT` | duration | `30s` |
| `database.pool.conn_retry_attempts` | `HYPERFLEET_DATABASE_POOL_CONN_RETRY_ATTEMPTS` | int | `10` |
| `database.pool.conn_retry_interval` | `HYPERFLEET_DATABASE_POOL_CONN_RETRY_INTERVAL` | duration | `3s` |
| **Logging** | | | |
| `logging.level` | `HYPERFLEET_LOGGING_LEVEL` | string | `info` |
| `logging.format` | `HYPERFLEET_LOGGING_FORMAT` | string | `json` |
| `logging.output` | `HYPERFLEET_LOGGING_OUTPUT` | string | `stdout` |
| `logging.otel.enabled` (deprecated) | `HYPERFLEET_TRACING_ENABLED` | bool | `true` |
| `tracing.enabled` | `HYPERFLEET_TRACING_ENABLED` | bool | `true` |
| `logging.masking.enabled` | `HYPERFLEET_LOGGING_MASKING_ENABLED` | bool | `true` |
| `logging.masking.headers` | `HYPERFLEET_LOGGING_MASKING_HEADERS` | csv | `Authorization,Cookie` |
| `logging.masking.fields` | `HYPERFLEET_LOGGING_MASKING_FIELDS` | csv | `password,token` |
| **Metrics** | | | |
| `metrics.host` | `HYPERFLEET_METRICS_HOST` | string | `localhost` |
| `metrics.port` | `HYPERFLEET_METRICS_PORT` | int | `9090` |
| `metrics.tls.enabled` | `HYPERFLEET_METRICS_TLS_ENABLED` | bool | `false` |
| `metrics.label_metrics_inclusion_duration` | `HYPERFLEET_METRICS_LABEL_METRICS_INCLUSION_DURATION` | duration | `168h` |
| **Health** | | | |
| `health.host` | `HYPERFLEET_HEALTH_HOST` | string | `localhost` |
| `health.port` | `HYPERFLEET_HEALTH_PORT` | int | `8080` |
| `health.tls.enabled` | `HYPERFLEET_HEALTH_TLS_ENABLED` | bool | `false` |
| `health.shutdown_timeout` | `HYPERFLEET_HEALTH_SHUTDOWN_TIMEOUT` | duration | `20s` |
| `health.db_ping_timeout` | `HYPERFLEET_HEALTH_DB_PING_TIMEOUT` | duration | `2s` |

### CLI Flags Reference

All CLI flags and their corresponding configuration paths.

| CLI Flag | Config Path | Type |
|----------|-------------|------|
| `--config` | N/A (config file path) | string |
| **Server** | | |
| `--server-hostname` | `server.hostname` | string |
| `--server-host` | `server.host` | string |
| `--server-port` | `server.port` | int |
| `--server-openapi-schema-path` | `server.openapi_schema_path` | string |
| `--server-read-timeout` | `server.timeouts.read` | duration |
| `--server-write-timeout` | `server.timeouts.write` | duration |
| `--server-https-enabled` | `server.tls.enabled` | bool |
| `--server-https-cert-file` | `server.tls.cert_file` | string |
| `--server-https-key-file` | `server.tls.key_file` | string |
| `--server-jwt-enabled` | `server.jwt.enabled` | bool |
| `--server-tenant-enabled` | `server.tenant.enabled` | bool |
| `--server-tenant-system-header` | `server.tenant.system_header` | string |
| **Database** | | |
| `--db-dialect` | `database.dialect` | string |
| `--db-host` | `database.host` | string |
| `--db-port` | `database.port` | int |
| `--db-name` | `database.name` | string |
| `--db-username` | `database.username` | string |
| `--db-password` | `database.password` | string |
| `--db-debug` | `database.debug` | bool |
| `--db-max-open-connections` | `database.pool.max_connections` | int |
| `--db-root-cert-file` | `database.ssl.root_cert_file` | string |
| **Logging** | | |
| `--log-level`, `-l` | `logging.level` | string |
| `--log-format` | `logging.format` | string |
| `--log-output` | `logging.output` | string |
| **Metrics** | | |
| `--metrics-host` | `metrics.host` | string |
| `--metrics-port` | `metrics.port` | int |
| **Health** | | |
| `--health-host` | `health.host` | string |
| `--health-port` | `health.port` | int |

---

## Configuration Examples

**Complete configuration file**: See [configs/config.yaml.example](../configs/config.yaml.example) for all options with inline comments.

**Deployment**: See [Deployment Guide](deployment.md) for Kubernetes/Helm setup.

---

### Development

Minimal config for local development (no authentication):

```yaml
server:
  jwt:
    enabled: false

database:
  password: devpassword
  ssl:
    mode: disable          # local plaintext database
    dev_opt_down: true     # ADR-0033 dev opt-down — see the ssl table above
```

### Enable TLS

```yaml
server:
  tls:
    enabled: true
    cert_file: /etc/certs/tls.crt
    key_file: /etc/certs/tls.key
```

### Testing without Authentication

```yaml
server:
  jwt:
    enabled: false
```

---

## Configuration Validation

The application performs comprehensive validation at startup.

### Validation Rules

**Server**:

- `server.port`: 1-65535
- `server.timeouts.read`: ≥ 1s
- `server.timeouts.write`: ≥ 1s
- `server.jwt.configs`: required non-empty when `server.jwt.enabled=true`; see [Issuer configuration reference](authentication.md#issuer-configuration-reference) for per-field validation rules
- `server.jwt.configs[].issuer_url` / `jwk_cert_url`: must use `https` (`http` allowed only for loopback: `localhost`, `127.0.0.1`, `::1`)
- `server.tenant` (validated only when `server.tenant.enabled=true`):
  - `system_header`: required; must be a valid HTTP header name and must not be an authentication header (`Authorization`, `Cookie`, `Set-Cookie`, `X-Api-Key`, `X-Auth-Token`, `X-Forwarded-Authorization`, `Proxy-Authorization`)
  - `dimensions`: at least one entry required, and at least one entry must have `required: true`
  - `dimensions[].header` / `dimensions[].key`: both required; `header` must be a valid HTTP header name, must not be an authentication header (same denylist as `system_header`), must differ from `system_header`, and must be unique (case-insensitive) across dimensions; `key` must be unique across dimensions

**Database**:

- `database.host`: required
- `database.port`: 1-65535
- `database.name`: required
- `database.username`: required
- `database.password`: required
- `database.ssl.mode`: required (no default — an unset mode is a startup error, per ADR-0033). `verify-full` is the floor and requires `database.ssl.root_cert_file` and a TCP hostname or IP `database.host` (Unix-socket paths are rejected — PostgreSQL offers no TLS on a socket); `disable` is accepted only with `database.ssl.dev_opt_down` (dev-only) or `database.ssl.proxy_exception` (confined to a loopback IP or Unix-socket host); `require` and `verify-ca` are always rejected

**Logging**:

- `logging.level`: must be `debug`, `info`, `warn`, or `error`
- `logging.format`: must be `json` or `text`

**Entities**:

- `entities[].required_adapters`: must be array of strings
- `entities[].name_min_len`: integer, minimum resource name length (0 = no constraint)
- `entities[].name_max_len`: integer, maximum resource name length (0 = no constraint)
- `entities[].require_spec_schema`: boolean, fail startup if spec schema is missing

### Validation Errors

If validation fails, the application will exit with a detailed error message:

```text
Error: Configuration validation failed:
- Server.Port must be between 1 and 65535 (got: 0)
- Database.Host is required
- Logging.Level must be one of: debug, info, warn, error (got: invalid)
```

---

## Troubleshooting

### Configuration not loading

**Check configuration file path:**

```bash
# Verify file exists
ls -l /etc/hyperfleet/config.yaml

# Check environment variable
echo $HYPERFLEET_CONFIG

# Use explicit path
hyperfleet-api serve --config=/path/to/config.yaml
```

### Environment variables not working

**Verify variable names:**

```bash
# Check all HYPERFLEET_* variables
env | grep HYPERFLEET_

# Correct format
export HYPERFLEET_SERVER_PORT=8000  # ✅

# Wrong format
export SERVER_PORT=8000  # ❌ Missing HYPERFLEET_ prefix
```

### Validation errors

**Common issues:**

1. **Invalid log level:**

   ```text
   Error: Logging.Level must be one of: debug, info, warn, error
   ```

   Solution: Use lowercase: `info`, not `INFO`

2. **Invalid port:**

   ```text
   Error: Server.Port must be between 1 and 65535
   ```

   Solution: Check port value in config file or environment variable

3. **Missing required field:**

   ```text
   Error: Database.Host is required
   ```

   Solution: Set via config file, environment variable, or CLI flag

### Debugging configuration

**Enable debug logging to see configuration loading:**

```bash
export HYPERFLEET_LOGGING_LEVEL=debug
hyperfleet-api serve
```

**Check effective configuration:**

```bash
# The application logs loaded configuration at startup (with secrets masked)
# Look for log messages like:
# {"level":"info","msg":"Configuration loaded successfully"}
```

---

## Additional Resources

- [HyperFleet Configuration Standard](https://github.com/openshift-hyperfleet/architecture/blob/main/hyperfleet/standards/configuration.md)
- [Deployment Guide](deployment.md) - Kubernetes deployment with Helm
- [Development Guide](development.md) - Local development setup

---

## Configuration Checklist

Before deploying to production, verify:

- ✅ Environment variables (HYPERFLEET_*) with secretKeyRef for Kubernetes
- ✅ CLI flags (--kebab-case)
- ✅ Configuration files (YAML snake_case)
- ✅ Default values
- ✅ OpenTelemetry tracing variables (HYPERFLEET_TRACING_ENABLED, OTEL_*) if tracing is enabled
