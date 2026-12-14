# hyperfleet-api

![Version: 2.1.0](https://img.shields.io/badge/Version-2.1.0-informational?style=flat-square) ![Type: application](https://img.shields.io/badge/Type-application-informational?style=flat-square) ![AppVersion: 0.0.0-dev](https://img.shields.io/badge/AppVersion-0.0.0--dev-informational?style=flat-square)

HyperFleet API - Cluster Lifecycle Management Service

**Homepage:** <https://github.com/openshift-hyperfleet/hyperfleet-api>

## Installation

```bash
helm install hyperfleet-api oci://REGISTRY/hyperfleet-api \
  --set image.registry=REGISTRY \
  --set image.repository=ORG/hyperfleet-api \
  --set image.tag=<version>
```

## Database Modes

| Mode | When to use | Configuration |
|------|-------------|---------------|
| **Built-in PostgreSQL** | Development / testing | `database.postgresql.enabled=true` (default) |
| **External database** | Production | `database.external.enabled=true`, `database.external.secretName=<secret>` |

## Transport Security (ADR-0033)

Every direct PostgreSQL connection must verify the server: `sslmode=verify-full`
against the CA bundle carried in the connection Secret's `ca.crt` key (for the
built-in PostgreSQL with TLS, its server Secret's `ca.crt`; see below). The API
validates its effective settings at startup and refuses to start otherwise
(`require` and `verify-ca` are weaker than the floor and never accepted).

- **External database**: the Secret must include `ca.crt` alongside the
  connection keys; the chart mounts it at `config.database.ssl.root_cert_file`
  and defaults to `verify-full`. The mount applies only at the floor mode —
  deployments not using `verify-full` (proxy exception, dev) mount nothing
  and need no `ca.crt`. With `verify-full` and a Secret missing the key, the
  pod never reaches the API's own check: the kubelet cannot set up the
  volume, and the pod stays in `ContainerCreating` with an event naming the
  missing key. `root_cert_file` must stay at the chart's mounted path
  (`/etc/hyperfleet/db-ca/ca.crt`) — the chart mounts the Secret's key there
  and nowhere else, and the render fails on any other value with
  `verify-full`.
- **No database mode** (`database.postgresql.enabled=false` and
  `database.external.enabled=false`): the chart wires nothing — no
  `HYPERFLEET_DATABASE_*` env (no Secret to inject from) and no
  username/password in the generated ConfigMap (credentials never live
  there), so `database.username` must arrive via `extraEnv`
  (`secretKeyRef`) or an `existingConfigMap`, or the API fails startup
  validation before any connection. The chart also mounts no CA and
  creates no `db-migrate` init container, so migrations must run
  separately. For a same-pod proxy, prefer the external path with
  `db.host: 127.0.0.1` — see the proxy-terminated TLS bullet below and
  `docs/cloudsql-proxy-setup.md`: it wires credentials and `db-migrate`
  while keeping the proxy exception. Staying in this mode: for a same-pod
  proxy, set `proxy_exception=true`, `mode: disable` and a loopback IP
  host (`localhost` is rejected); for `verify-full`, supply the CA via
  `extraVolumes`/`extraVolumeMounts` at exactly
  `/etc/hyperfleet/db-ca/ca.crt` — the render rejects any other
  `root_cert_file` with `verify-full`.
- **Proxy-terminated TLS** (ADR-0033's production departure): a deployment
  may connect in plaintext to a same-pod proxy (e.g. the Cloud SQL Auth
  Proxy on `127.0.0.1`) that verifies PostgreSQL. Acknowledge it with
  `config.database.ssl.proxy_exception=true` — valid only with
  `sslmode=disable` and a loopback or Unix-socket `db.host`; the API fails
  closed on anything else, since the unverified hop must not leave the pod.
  The proxy must run under `nativeSidecars`, not `sidecars`: the
  `db-migrate` init container starts before regular sidecars, so a proxy
  placed in `sidecars` leaves it unable to connect and the pod stuck in
  init — that pattern has no valid TLS setting.
  The proxy verifying its own connection to PostgreSQL, and documenting the
  boundary, remain the deployment's responsibility (see
  `docs/cloudsql-proxy-setup.md`).
- **Built-in PostgreSQL**: with `database.postgresql.tls.enabled=true` it
  serves TLS from the Secret in `database.postgresql.tls.secretName`. The API
  connects at `verify-full` with that Secret's `ca.crt`, not the connection
  Secret's: the chart renders the connection Secret and cannot copy a CA
  issued at deploy time into it.
  The Secret must exist in the release namespace with `tls.crt`, `tls.key` and
  `ca.crt` (cert-manager's output for a CA issuer). Without it, pods that mount
  it do not start. The certificate's SANs must include the
  `<fullname>-postgresql` Service name, or the API fails verification.
  Without TLS (the default) the chart renders ADR-0033's dev opt-down
  (`sslmode=disable` with `database.ssl.dev_opt_down=true`), for ephemeral
  local development only.

**CA rotation and trust reload**: the API reads the CA bundle from the mounted
Secret at connection setup and does not live-reload it — a pod restart picks up
an updated `ca.crt`. Rotation is the instance owner's action, ordered so no
coordination window is needed: add the new CA to the Secret's `ca.crt` (the
bundle may hold more than one CA), restart the API pods, and only then switch
the server certificate. A certificate switched before the bundle is updated
fails closed.

**Certificate renewal on the built-in PostgreSQL**: the `tls-reload` container
in the PostgreSQL pod checks the certificate files every minute. When they
change, and once at startup, it asks PostgreSQL to reload its configuration.
The message `requested PostgreSQL TLS reload` confirms that PostgreSQL received
the signal. Check the PostgreSQL logs for certificate errors. If PostgreSQL
rejects the files, correct the certificate or key in the Secret to trigger
another request. Do not delete the PostgreSQL pod to apply a
certificate: without persistence its data is lost, and running API pods do not
migrate the new empty database until they restart.

A renewal under the same CA needs nothing else. A new CA is different: it
arrives in the same Secret as the server certificate it signs, so the rotation
order above cannot apply. Restart the API pods right after that certificate is
issued. Until then, new connections fail `verify-full`.

## Maintainers

| Name | Email | Url |
| ---- | ------ | --- |
| HyperFleet Team | <hyperfleet-team@redhat.com> |  |

## Values

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| replicaCount | int | `1` | Number of API server replicas |
| image.registry | string | `"CHANGE_ME"` | Container image registry (no default — must be set) |
| image.repository | string | `"CHANGE_ME"` | Container image repository (no default — must be set) |
| image.pullPolicy | string | `"Always"` | Image pull policy |
| image.tag | string | `""` | Image tag (no default — must be set via `--set image.tag=<version>`) |
| imagePullSecrets | list | `[]` | Secrets for pulling images from private registries |
| nameOverride | string | `""` | Override the chart name used in resource names |
| fullnameOverride | string | `""` | Override the full release name used in resource names |
| ports | object | `{"api":8000,"health":8080,"metrics":9090}` | Container ports exposed by the API server. These must match the corresponding application config values (`config.server.port`, `config.health.port`, `config.metrics.port`). |
| ports.api | int | `8000` | API server port |
| ports.health | int | `8080` | Health check endpoint port |
| ports.metrics | int | `9090` | Prometheus metrics endpoint port |
| config | object | `{"database":{"debug":false,"dialect":"postgres","host":"","name":"hyperfleet","pool":{"conn_max_idle_time":"1m","conn_max_lifetime":"5m","conn_retry_attempts":10,"conn_retry_interval":"3s","max_connections":50,"max_idle_connections":10,"request_timeout":"30s"},"port":5432,"ssl":{"dev_opt_down":false,"mode":"verify-full","proxy_exception":false,"root_cert_file":"/etc/hyperfleet/db-ca/ca.crt"}},"entities":[{"kind":"Cluster","name_max_len":53,"name_min_len":3,"plural":"clusters","require_spec_schema":true,"required_adapters":["validation","dns","pullsecret","hypershift"],"spec_schema_name":"ClusterSpec"},{"kind":"NodePool","name_max_len":15,"name_min_len":3,"on_parent_delete":"cascade","parent_kind":"Cluster","plural":"nodepools","require_spec_schema":true,"required_adapters":["validation","hypershift"],"spec_schema_name":"NodePoolSpec"},{"kind":"Channel","plural":"channels","spec_schema_name":"ChannelSpec"},{"kind":"Version","on_parent_delete":"restrict","parent_kind":"Channel","plural":"versions","spec_schema_name":"VersionSpec"},{"kind":"WifConfig","plural":"wifconfigs","spec_schema_name":"WifConfigSpec"}],"existingConfigMap":"","health":{"db_ping_timeout":"2s","host":"0.0.0.0","port":8080,"shutdown_timeout":"20s","tls":{"enabled":false}},"logging":{"format":"json","level":"info","masking":{"enabled":true,"fields":["password","secret","token","api_key","access_token","refresh_token","client_secret"],"headers":["Authorization","X-API-Key","Cookie","X-Auth-Token","X-Forwarded-Authorization","X-HyperFleet-Identity"]},"output":"stdout"},"metrics":{"host":"0.0.0.0","label_metrics_inclusion_duration":"168h","port":9090,"reconciliation_stuck_threshold":"10m","tls":{"enabled":false}},"server":{"host":"0.0.0.0","hostname":"","jwt":{"configs":[],"enabled":false},"port":8000,"tenant":{"claims_enabled":false,"dimensions":[],"enabled":false,"system_header":""},"timeouts":{"read":"5s","write":"30s"},"tls":{"cert_file":"","enabled":false,"key_file":""}}}` | Application configuration. All settings in this section generate the ConfigMap consumed by the API server. Set `config.existingConfigMap` to use a pre-existing ConfigMap instead. |
| config.existingConfigMap | string | `""` | Use an existing ConfigMap instead of generating one. When set, all other `config.*` values are ignored. |
| config.server | object | `{"host":"0.0.0.0","hostname":"","jwt":{"configs":[],"enabled":false},"port":8000,"tenant":{"claims_enabled":false,"dimensions":[],"enabled":false,"system_header":""},"timeouts":{"read":"5s","write":"30s"},"tls":{"cert_file":"","enabled":false,"key_file":""}}` | HTTP server settings |
| config.server.hostname | string | `""` | Public hostname advertised by the API (leave empty for auto-detect) |
| config.server.host | string | `"0.0.0.0"` | Listen address |
| config.server.port | int | `8000` | Listen port (must match `ports.api`) |
| config.server.timeouts | object | `{"read":"5s","write":"30s"}` | Request timeout settings |
| config.server.timeouts.read | string | `"5s"` | HTTP read timeout |
| config.server.timeouts.write | string | `"30s"` | HTTP write timeout |
| config.server.tls | object | `{"cert_file":"","enabled":false,"key_file":""}` | TLS configuration for the API server |
| config.server.tls.enabled | bool | `false` | Enable TLS on the API listener |
| config.server.tls.cert_file | string | `""` | Path to TLS certificate file |
| config.server.tls.key_file | string | `""` | Path to TLS key file |
| config.server.jwt | object | `{"configs":[],"enabled":false}` | JWT authentication settings |
| config.server.jwt.enabled | bool | `false` | Enable JWT authentication |
| config.server.jwt.configs | list | `[]` | List of JWT issuer configurations (multi-issuer support) |
| config.server.tenant | object | `{"claims_enabled":false,"dimensions":[],"enabled":false,"system_header":""}` | Tenant enforcement middleware settings. Identity arrives as trusted headers injected by the gateway (Envoy + Authorino), or from the signed wristband's claims in claims mode (edge+api). Different deployments declare different dimensions via values only — the chart and config loader stay the same. |
| config.server.tenant.enabled | bool | `false` | Enable tenant enforcement middleware |
| config.server.tenant.claims_enabled | bool | `false` | Read tenant dimensions and system identity from the validated wristband's claims instead of headers (edge+api mode; requires jwt.enabled) |
| config.server.tenant.system_header | string | `""` | Trusted header identifying system callers that bypass tenant scoping (required when tenant.enabled is true) |
| config.server.tenant.dimensions | list | `[]` | Tenant dimensions. Each maps a trusted gateway-injected header, and the matching wristband claim, to a tenancy key. When `tenant.enabled: true`, at least one dimension must be present, and at least one dimension must have `required: true`. |
| config.database | object | `{"debug":false,"dialect":"postgres","host":"","name":"hyperfleet","pool":{"conn_max_idle_time":"1m","conn_max_lifetime":"5m","conn_retry_attempts":10,"conn_retry_interval":"3s","max_connections":50,"max_idle_connections":10,"request_timeout":"30s"},"port":5432,"ssl":{"dev_opt_down":false,"mode":"verify-full","proxy_exception":false,"root_cert_file":"/etc/hyperfleet/db-ca/ca.crt"}}` | Database connection settings. Credentials must be provided via a Secret — see `database.external.secretName` or use the built-in PostgreSQL (`database.postgresql.enabled`). |
| config.database.dialect | string | `"postgres"` | SQL dialect |
| config.database.host | string | `""` | Database host (auto-set when using the built-in PostgreSQL) |
| config.database.port | int | `5432` | Database port |
| config.database.name | string | `"hyperfleet"` | Database name |
| config.database.debug | bool | `false` | Enable SQL debug logging |
| config.database.ssl | object | `{"dev_opt_down":false,"mode":"verify-full","proxy_exception":false,"root_cert_file":"/etc/hyperfleet/db-ca/ca.crt"}` | SSL / TLS settings for the database connection (ADR-0033) |
| config.database.ssl.mode | string | `"verify-full"` | SSL mode. ADR-0033's transport floor is `verify-full` with a CA bundle; `disable` is allowed only with one of the two departures: `proxy_exception` (same-pod proxy) or the dev opt-down (kind's embedded PostgreSQL, testcontainers). Ignored when the API uses the built-in PostgreSQL (`database.external.enabled=false`): the chart renders `verify-full` if `database.postgresql.tls.enabled`, and the dev opt-down otherwise. |
| config.database.ssl.root_cert_file | string | `"/etc/hyperfleet/db-ca/ca.crt"` | Path to the CA bundle, mounted from the connection Secret's `ca.crt` key. Required with `verify-full`. |
| config.database.ssl.dev_opt_down | bool | `false` | Dev-only departure from ADR-0033's floor, acknowledging `sslmode=disable` for kind's embedded PostgreSQL or testcontainers. Never set in production — the chart fails the render if it is set outside the built-in PostgreSQL; the production departure is `proxy_exception` below. With the built-in PostgreSQL leave it `false`: the chart sets the opt-down itself when TLS is off. |
| config.database.ssl.proxy_exception | bool | `false` | ADR-0033's proxy-terminated TLS departure: the app connects in plaintext to a same-pod proxy (e.g. the Cloud SQL Auth Proxy on 127.0.0.1) that verifies PostgreSQL. Valid only with `mode: disable` and a loopback or Unix-socket host — the API fails closed otherwise. The proxy verifying its own connection, and the deployment documenting the boundary, remain the deployment's responsibility. |
| config.database.pool | object | `{"conn_max_idle_time":"1m","conn_max_lifetime":"5m","conn_retry_attempts":10,"conn_retry_interval":"3s","max_connections":50,"max_idle_connections":10,"request_timeout":"30s"}` | Connection pool tuning |
| config.database.pool.max_connections | int | `50` | Maximum number of open connections |
| config.database.pool.max_idle_connections | int | `10` | Maximum number of idle connections |
| config.database.pool.conn_max_lifetime | string | `"5m"` | Maximum lifetime of a connection |
| config.database.pool.conn_max_idle_time | string | `"1m"` | Maximum idle time before a connection is closed |
| config.database.pool.request_timeout | string | `"30s"` | Timeout for acquiring a connection from the pool |
| config.database.pool.conn_retry_attempts | int | `10` | Number of connection retry attempts on startup |
| config.database.pool.conn_retry_interval | string | `"3s"` | Interval between connection retry attempts |
| config.logging | object | `{"format":"json","level":"info","masking":{"enabled":true,"fields":["password","secret","token","api_key","access_token","refresh_token","client_secret"],"headers":["Authorization","X-API-Key","Cookie","X-Auth-Token","X-Forwarded-Authorization","X-HyperFleet-Identity"]},"output":"stdout"}` | Logging configuration |
| config.logging.level | string | `"info"` | Log level (`debug`, `info`, `warn`, `error`) |
| config.logging.format | string | `"json"` | Log format (`json` or `text`) |
| config.logging.output | string | `"stdout"` | Log output destination |
| config.logging.masking | object | `{"enabled":true,"fields":["password","secret","token","api_key","access_token","refresh_token","client_secret"],"headers":["Authorization","X-API-Key","Cookie","X-Auth-Token","X-Forwarded-Authorization","X-HyperFleet-Identity"]}` | Sensitive-data masking for logs |
| config.logging.masking.enabled | bool | `true` | Enable log masking |
| config.logging.masking.headers | list | `["Authorization","X-API-Key","Cookie","X-Auth-Token","X-Forwarded-Authorization","X-HyperFleet-Identity"]` | HTTP headers whose values are redacted in logs |
| config.logging.masking.fields | list | `["password","secret","token","api_key","access_token","refresh_token","client_secret"]` | Field names whose values are redacted in logs |
| config.metrics | object | `{"host":"0.0.0.0","label_metrics_inclusion_duration":"168h","port":9090,"reconciliation_stuck_threshold":"10m","tls":{"enabled":false}}` | Prometheus metrics endpoint settings |
| config.metrics.host | string | `"0.0.0.0"` | Listen address (must be `0.0.0.0` for in-cluster access) |
| config.metrics.port | int | `9090` | Listen port (must match `ports.metrics`) |
| config.metrics.tls | object | `{"enabled":false}` | TLS configuration for the metrics endpoint |
| config.metrics.tls.enabled | bool | `false` | Enable TLS on the metrics endpoint |
| config.metrics.label_metrics_inclusion_duration | string | `"168h"` | Duration window for label-based metric inclusion |
| config.metrics.reconciliation_stuck_threshold | string | `"10m"` | Threshold after which a pending reconciliation is considered stuck |
| config.health | object | `{"db_ping_timeout":"2s","host":"0.0.0.0","port":8080,"shutdown_timeout":"20s","tls":{"enabled":false}}` | Health check endpoint settings |
| config.health.host | string | `"0.0.0.0"` | Listen address (must be `0.0.0.0` for probe access) |
| config.health.port | int | `8080` | Listen port (must match `ports.health`) |
| config.health.tls | object | `{"enabled":false}` | TLS configuration for the health endpoint |
| config.health.tls.enabled | bool | `false` | Enable TLS on the health endpoint |
| config.health.shutdown_timeout | string | `"20s"` | How long the API server waits for in-flight requests to complete during graceful shutdown. Lives under `health` for historical reasons - it governs the API server's drain budget, not the health server's (see terminationGracePeriodSeconds). |
| config.health.db_ping_timeout | string | `"2s"` | Timeout for the database liveness ping |
| config.entities | list | `[{"kind":"Cluster","name_max_len":53,"name_min_len":3,"plural":"clusters","require_spec_schema":true,"required_adapters":["validation","dns","pullsecret","hypershift"],"spec_schema_name":"ClusterSpec"},{"kind":"NodePool","name_max_len":15,"name_min_len":3,"on_parent_delete":"cascade","parent_kind":"Cluster","plural":"nodepools","require_spec_schema":true,"required_adapters":["validation","hypershift"],"spec_schema_name":"NodePoolSpec"},{"kind":"Channel","plural":"channels","spec_schema_name":"ChannelSpec"},{"kind":"Version","on_parent_delete":"restrict","parent_kind":"Channel","plural":"versions","spec_schema_name":"VersionSpec"},{"kind":"WifConfig","plural":"wifconfigs","spec_schema_name":"WifConfigSpec"}]` | Entity descriptors registered at startup. Each entry auto-generates REST endpoints, spec validation, and delete policies. |
| serviceAccount | object | `{"annotations":{},"create":true,"name":""}` | ServiceAccount configuration |
| serviceAccount.create | bool | `true` | Create a ServiceAccount for the API server |
| serviceAccount.annotations | object | `{}` | Annotations added to the ServiceAccount (e.g. for Workload Identity) |
| serviceAccount.name | string | `""` | Override the ServiceAccount name (defaults to the release fullname) |
| podAnnotations | object | `{}` | Additional annotations applied to all pods |
| podLabels | object | `{}` | Additional labels applied to all pods |
| podSecurityContext | object | `{"fsGroup":65532,"runAsNonRoot":true,"runAsUser":65532}` | Pod-level security context |
| podSecurityContext.fsGroup | int | `65532` | Filesystem group for volume mounts |
| podSecurityContext.runAsNonRoot | bool | `true` | Run all containers as non-root |
| podSecurityContext.runAsUser | int | `65532` | UID for all containers |
| securityContext | object | `{"allowPrivilegeEscalation":false,"capabilities":{"drop":["ALL"]},"readOnlyRootFilesystem":true,"seccompProfile":{"type":"RuntimeDefault"}}` | Container-level security context |
| securityContext.allowPrivilegeEscalation | bool | `false` | Disallow privilege escalation |
| securityContext.readOnlyRootFilesystem | bool | `true` | Mount root filesystem as read-only |
| service | object | `{"type":"ClusterIP"}` | Kubernetes Service configuration |
| service.type | string | `"ClusterIP"` | Service type (`ClusterIP`, `LoadBalancer`, `NodePort`) |
| resources | object | `{"limits":{"cpu":"500m","memory":"512Mi"},"requests":{"cpu":"100m","memory":"128Mi"}}` | CPU and memory resource requests and limits |
| lifecycle | object | `{"preStop":{"exec":{"command":["/bin/sh","-c","sleep 5"]}}}` | Container lifecycle hooks. Use `preStop` to delay SIGTERM during rolling updates, giving the LoadBalancer time to drain the old pod. See HYPERFLEET-1306. |
| strategy | object | `{"rollingUpdate":{"maxSurge":1,"maxUnavailable":0},"type":"RollingUpdate"}` | Deployment rollout strategy. `maxUnavailable: 0` ensures zero-downtime during rolling updates — the old pod stays until the new one is Ready. |
| terminationGracePeriodSeconds | int | `45` | Must be > preStop (5s) + shutdown_timeout (20s, API drain) + 14s overhead (2s metrics + 2s health + 5s OTel + 5s DB close) + buffer for JWT close and scheduling |
| nodeSelector | object | `{}` | Node selector constraints for pod scheduling |
| tolerations | list | `[]` | Tolerations for pod scheduling |
| affinity | object | `{}` | Affinity rules for pod scheduling |
| autoscaling | object | `{"enabled":false,"maxReplicas":10,"minReplicas":1,"targetCPUUtilizationPercentage":80,"targetMemoryUtilizationPercentage":80}` | Horizontal Pod Autoscaler configuration |
| autoscaling.enabled | bool | `false` | Enable the HPA |
| autoscaling.minReplicas | int | `1` | Minimum number of replicas |
| autoscaling.maxReplicas | int | `10` | Maximum number of replicas |
| autoscaling.targetCPUUtilizationPercentage | int | `80` | Target CPU utilization percentage |
| autoscaling.targetMemoryUtilizationPercentage | int | `80` | Target memory utilization percentage |
| podDisruptionBudget | object | `{"enabled":false,"minAvailable":1}` | PodDisruptionBudget configuration |
| podDisruptionBudget.enabled | bool | `false` | Enable the PDB |
| podDisruptionBudget.minAvailable | int | `1` | Minimum number of available pods during disruption |
| database | object | `{"external":{"enabled":false,"secretName":""},"postgresql":{"database":"hyperfleet","enabled":true,"image":"docker.io/library/postgres:14.25","password":"hyperfleet-dev-password","persistence":{"enabled":false,"size":"1Gi","storageClass":""},"port":5432,"resources":{"limits":{"cpu":"500m","memory":"512Mi"},"requests":{"cpu":"100m","memory":"128Mi"}},"tls":{"enabled":false,"secretName":""},"user":"hyperfleet"}}` | Database infrastructure settings. For **production**, set `database.external.enabled=true` and supply a secret with connection details. For **development**, the built-in PostgreSQL pod is enabled by default. |
| database.external | object | `{"enabled":false,"secretName":""}` | External database configuration (production) |
| database.external.enabled | bool | `false` | Use an external database instead of the built-in PostgreSQL |
| database.external.secretName | string | `""` | Name of an existing Secret with keys: `db.host`, `db.port`, `db.name`, `db.user`, `db.password`, and `ca.crt` (the CA bundle ADR-0033 requires; mounted at the ssl.root_cert_file path) |
| database.postgresql | object | `{"database":"hyperfleet","enabled":true,"image":"docker.io/library/postgres:14.25","password":"hyperfleet-dev-password","persistence":{"enabled":false,"size":"1Gi","storageClass":""},"port":5432,"resources":{"limits":{"cpu":"500m","memory":"512Mi"},"requests":{"cpu":"100m","memory":"128Mi"}},"tls":{"enabled":false,"secretName":""},"user":"hyperfleet"}` | Built-in PostgreSQL for development and testing |
| database.postgresql.enabled | bool | `true` | Deploy a single-pod PostgreSQL instance |
| database.postgresql.image | string | `"docker.io/library/postgres:14.25"` | PostgreSQL container image |
| database.postgresql.database | string | `"hyperfleet"` | Database name |
| database.postgresql.user | string | `"hyperfleet"` | Database user |
| database.postgresql.password | string | `"hyperfleet-dev-password"` | Database password (**development only** — use a Secret in production) |
| database.postgresql.port | int | `5432` | PostgreSQL listen port |
| database.postgresql.resources | object | `{"limits":{"cpu":"500m","memory":"512Mi"},"requests":{"cpu":"100m","memory":"128Mi"}}` | Resource requests and limits for the PostgreSQL pod |
| database.postgresql.persistence | object | `{"enabled":false,"size":"1Gi","storageClass":""}` | Persistent volume configuration for PostgreSQL data |
| database.postgresql.persistence.enabled | bool | `false` | Enable persistent storage (uses emptyDir when disabled) |
| database.postgresql.persistence.size | string | `"1Gi"` | Volume size |
| database.postgresql.persistence.storageClass | string | `""` | StorageClass name (empty for cluster default) |
| database.postgresql.tls | object | `{"enabled":false,"secretName":""}` | TLS for the built-in PostgreSQL |
| database.postgresql.tls.enabled | bool | `false` | Serve TLS from `secretName`. An API that uses this instance then connects at `verify-full` with the Secret's `ca.crt`. When `false`, it gets ADR-0033's dev opt-down, for local development only. |
| database.postgresql.tls.secretName | string | `""` | Existing `kubernetes.io/tls` Secret with `tls.crt`, `tls.key` and `ca.crt` (cert-manager's output). Its SANs must include the `<fullname>-postgresql` Service name. Required when `enabled`. The pod runs with `fsGroup: 999`, the default image's postgres group. A custom `image` needs that group, and `sh`, `sha256sum` and `psql` for `tls-reload`. |
| monitoring | object | `{"dashboard":{"enabled":false},"podMonitoring":{"additionalLabels":{},"enabled":false,"interval":"30s","metricRelabeling":[],"tlsConfig":{"insecureSkipVerify":false}},"prometheusRule":{"additionalLabels":{},"enabled":false,"namespace":"","rules":{"reconciliationStuck":{"for":"5m","runbookUrl":""},"reconciliationTimeout":{"durationSeconds":1800,"for":"5m","runbookUrl":""}}},"serviceMonitor":{"enabled":false,"honorLabels":true,"interval":"30s","labels":{},"metricRelabeling":[],"namespace":"","namespaceSelector":{},"scrapeTimeout":"10s"},"tracing":{"enabled":false,"otlpEndpoint":"","otlpProtocol":"grpc","propagators":"tracecontext,baggage","sampler":"parentbased_traceidratio","samplerArg":"1.0","serviceName":"hyperfleet-api"}}` | Monitoring and alerting configuration |
| monitoring.podMonitoring | object | `{"additionalLabels":{},"enabled":false,"interval":"30s","metricRelabeling":[],"tlsConfig":{"insecureSkipVerify":false}}` | PodMonitoring for Google Managed Prometheus (GMP) scraping |
| monitoring.podMonitoring.enabled | bool | `false` | Create a PodMonitoring resource |
| monitoring.podMonitoring.interval | string | `"30s"` | Scrape interval |
| monitoring.podMonitoring.additionalLabels | object | `{}` | Additional labels for the PodMonitoring resource |
| monitoring.podMonitoring.metricRelabeling | list | `[]` | Metric relabel configs to apply to samples before ingestion |
| monitoring.podMonitoring.tlsConfig | object | `{"insecureSkipVerify":false}` | TLS configuration when config.metrics.tls.enabled=true |
| monitoring.podMonitoring.tlsConfig.insecureSkipVerify | bool | `false` | Disable target certificate validation (e.g. for self-signed certs) |
| monitoring.prometheusRule | object | `{"additionalLabels":{},"enabled":false,"namespace":"","rules":{"reconciliationStuck":{"for":"5m","runbookUrl":""},"reconciliationTimeout":{"durationSeconds":1800,"for":"5m","runbookUrl":""}}}` | PrometheusRule for alerting |
| monitoring.prometheusRule.enabled | bool | `false` | Create PrometheusRule resources |
| monitoring.prometheusRule.additionalLabels | object | `{}` | Additional labels for PrometheusRule discovery |
| monitoring.prometheusRule.namespace | string | `""` | Namespace to create the PrometheusRule in (defaults to release namespace) |
| monitoring.prometheusRule.rules | object | `{"reconciliationStuck":{"for":"5m","runbookUrl":""},"reconciliationTimeout":{"durationSeconds":1800,"for":"5m","runbookUrl":""}}` | Alert rule configuration |
| monitoring.prometheusRule.rules.reconciliationStuck | object | `{"for":"5m","runbookUrl":""}` | Alert when reconciliation is stuck |
| monitoring.prometheusRule.rules.reconciliationStuck.for | string | `"5m"` | Duration before the alert fires |
| monitoring.prometheusRule.rules.reconciliationStuck.runbookUrl | string | `""` | Runbook URL included in the alert |
| monitoring.prometheusRule.rules.reconciliationTimeout | object | `{"durationSeconds":1800,"for":"5m","runbookUrl":""}` | Alert when reconciliation exceeds timeout (based on actual stuck duration, survives Prometheus restarts) |
| monitoring.prometheusRule.rules.reconciliationTimeout.durationSeconds | int | `1800` | Stuck duration in seconds that triggers the critical alert |
| monitoring.prometheusRule.rules.reconciliationTimeout.for | string | `"5m"` | Stabilization window before firing (short — the duration check is the real gate) |
| monitoring.prometheusRule.rules.reconciliationTimeout.runbookUrl | string | `""` | Runbook URL included in the alert |
| monitoring.serviceMonitor | object | `{"enabled":false,"honorLabels":true,"interval":"30s","labels":{},"metricRelabeling":[],"namespace":"","namespaceSelector":{},"scrapeTimeout":"10s"}` | ServiceMonitor for Prometheus Operator scrape configuration |
| monitoring.serviceMonitor.enabled | bool | `false` | Create a ServiceMonitor resource |
| monitoring.serviceMonitor.interval | string | `"30s"` | Scrape interval |
| monitoring.serviceMonitor.scrapeTimeout | string | `"10s"` | Scrape timeout (must be less than interval) |
| monitoring.serviceMonitor.labels | object | `{}` | Additional labels for ServiceMonitor discovery |
| monitoring.serviceMonitor.honorLabels | bool | `true` | Honor labels from the target to avoid overwriting |
| monitoring.serviceMonitor.metricRelabeling | list | `[]` | Metric relabel configs applied before ingestion |
| monitoring.serviceMonitor.namespaceSelector | object | `{}` | Namespace selector for cross-namespace monitoring |
| monitoring.serviceMonitor.namespace | string | `""` | Namespace to create the ServiceMonitor in (defaults to release namespace) |
| monitoring.dashboard | object | `{"enabled":false}` | Grafana dashboard provisioning via sidecar ConfigMap |
| monitoring.dashboard.enabled | bool | `false` | Create a ConfigMap with the Grafana dashboard JSON |
| monitoring.tracing | object | `{"enabled":false,"otlpEndpoint":"","otlpProtocol":"grpc","propagators":"tracecontext,baggage","sampler":"parentbased_traceidratio","samplerArg":"1.0","serviceName":"hyperfleet-api"}` | Distributed tracing configuration (OpenTelemetry). This is the single source of truth for tracing - it's templated into HYPERFLEET_TRACING_ENABLED and OTEL_* environment variables in deployment.yaml, which the app's own config system reads (env vars take precedence over the ConfigMap). |
| monitoring.tracing.enabled | bool | `false` | Enable trace export |
| monitoring.tracing.serviceName | string | `"hyperfleet-api"` | Service name reported in traces |
| monitoring.tracing.otlpEndpoint | string | `""` | OTLP exporter endpoint (traces go to stdout when empty) |
| monitoring.tracing.otlpProtocol | string | `"grpc"` | OTLP protocol (`grpc` or `http/protobuf`) |
| monitoring.tracing.sampler | string | `"parentbased_traceidratio"` | Sampler type |
| monitoring.tracing.samplerArg | string | `"1.0"` | Sampling rate (`1.0` for dev, `0.01` for production) |
| monitoring.tracing.propagators | string | `"tracecontext,baggage"` | Context propagation formats |
| nativeSidecars | list | `[]` | Native sidecar containers (Kubernetes 1.28+). Native sidecars are init containers with `restartPolicy: Always` — they start before other init containers and keep running throughout the pod lifecycle. Use this for database proxies that must be available during `db-migrate`. Each entry is a full Kubernetes container spec. |
| sidecars | list | `[]` | Regular sidecar containers. These start after init containers complete. Use `nativeSidecars` above for containers that must be available during init (e.g. database proxies). Each entry is a full Kubernetes container spec. |
| validationSchema | object | `{"content":"","enabled":false,"existingConfigMap":""}` | Validation schema configuration. Supply a custom OpenAPI schema for resource spec validation. When enabled, the schema is mounted into the container and every create/update request is validated against it. The API will fail to start if the schema is invalid. |
| validationSchema.enabled | bool | `false` | Enable spec validation |
| validationSchema.existingConfigMap | string | `""` | Use an existing ConfigMap (must contain an `openapi.yaml` key). When set, `validationSchema.content` is ignored. |
| validationSchema.content | string | `""` | Inline OpenAPI 3.0 schema content. Must define spec schemas matching `spec_schema_name` for each entity (e.g. `ClusterSpec`, `NodePoolSpec`) under `components.schemas`. |
| extraEnv | list | `[]` | Additional environment variables injected into the API container. Use sparingly — prefer `config.*` values above. Must not set HYPERFLEET_SERVER_TLS_ENABLED, HYPERFLEET_DATABASE_SSL_MODE, or HYPERFLEET_DATABASE_SSL_DEV_OPT_DOWN: rendering fails if it does, since those env vars would override the chart-rendered config at runtime without the chart knowing, bypassing ADR-0033's transport floor and the dev opt-down's scoping (or, for TLS, leaving the Service advertising the wrong protocol). |
| extraVolumeMounts | list | `[]` | Extra volume mounts added to the API container |
| extraVolumes | list | `[]` | Extra volumes added to the pod |

----------------------------------------------
Autogenerated from chart metadata using [helm-docs](https://github.com/norwoodj/helm-docs)
