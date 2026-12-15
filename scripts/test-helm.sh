#!/usr/bin/env bash
set -euo pipefail

CHART_DIR="charts"
RELEASE_NAME="test-release"

KUBECONFORM="${KUBECONFORM:-kubeconform}"
YQ="${YQ:-yq}"
KUBECONFORM_FLAGS=(
  -strict
  -kubernetes-version 1.30.0
  -schema-location default
  -schema-location 'https://raw.githubusercontent.com/datreeio/CRDs-catalog/main/{{.Group}}/{{.ResourceKind}}_{{.ResourceAPIVersion}}.json'
)

PASSED=0
FAILED=0
SCENARIO_FAILED=0

DEFAULT_SETS=(
  --set image.registry=quay.io
  --set image.repository=openshift-hyperfleet/hyperfleet-api
  --set image.tag=test
)

render() {
  helm template "$RELEASE_NAME" "$CHART_DIR" "${DEFAULT_SETS[@]}" "$@"
}

kubeconform_validate() {
  $KUBECONFORM "${KUBECONFORM_FLAGS[@]}" "$@"
}

extract_config_yaml() {
  sed -n '/config.yaml: |/,/^[^ ]/{ /config.yaml: |/d; /^[^ ]/d; s/^    //; p; }'
}

validate_yaml() {
  $YQ eval '.' - > /dev/null
}

pass() {
  if [ "$SCENARIO_FAILED" -eq 0 ]; then
    echo "  ✓ $1"
    PASSED=$((PASSED + 1))
  fi
}

fail() {
  echo "  ✗ FAIL: $1"
  FAILED=$((FAILED + 1))
  SCENARIO_FAILED=1
}

run_test() {
  SCENARIO_FAILED=0
  echo ""
  echo "Testing $1..."
}

assert_contains() {
  local input="$1" pattern="$2" msg="$3"
  if ! echo "$input" | grep -Fq "$pattern"; then
    fail "$msg"
  fi
}

assert_not_contains() {
  local input="$1" pattern="$2" msg="$3"
  if echo "$input" | grep -q "$pattern"; then
    fail "$msg"
  fi
}

# ─── Pre-flight checks ───────────────────────────────────────────────

echo "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"
echo "Testing Helm charts..."
echo "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"

if ! command -v helm > /dev/null; then
  echo "Error: helm not found. Please install Helm:"
  echo "  brew install helm  # macOS"
  echo "  curl https://raw.githubusercontent.com/helm/helm/main/scripts/get-helm-3 | bash  # Linux"
  exit 1
fi

# ─── Lint ─────────────────────────────────────────────────────────────

echo ""
echo "Linting Helm chart..."
helm lint "$CHART_DIR" "${DEFAULT_SETS[@]}"

# ─── Template rendering tests ────────────────────────────────────────

run_test "template rendering with default values"
render | kubeconform_validate
pass "Default values template"

run_test "template with API TLS disabled (default): http port naming unchanged"
OUTPUT=$(render)
assert_contains "$OUTPUT" 'name: http' "expected http container/Service port name by default"
assert_contains "$OUTPUT" 'targetPort: http' "expected Service targetPort: http by default"
assert_not_contains "$OUTPUT" 'name: https' "unexpected https port name with TLS disabled"
assert_not_contains "$OUTPUT" 'appProtocol' "unexpected appProtocol with TLS disabled"
echo "$OUTPUT" | kubeconform_validate
pass "API TLS disabled port naming config template"

run_test "template with API TLS enabled: https port naming and appProtocol"
OUTPUT=$(render --set config.server.tls.enabled=true)
assert_contains "$OUTPUT" 'name: https' "expected https container/Service port name with TLS enabled"
assert_contains "$OUTPUT" 'targetPort: https' "expected Service targetPort: https with TLS enabled"
assert_contains "$OUTPUT" 'appProtocol: https' "expected Service appProtocol: https with TLS enabled"
if echo "$OUTPUT" | grep -qE 'name: http$'; then
  fail "unexpected plain http port name with TLS enabled"
fi
echo "$OUTPUT" | kubeconform_validate
pass "API TLS enabled port naming config template"

run_test "existingConfigMap without existingConfigMapTLSEnabled fails"
OUTPUT=$(render --set config.existingConfigMap=my-external-config 2>&1 || true)
assert_contains "$OUTPUT" 'existingConfigMapTLSEnabled' "expected error to mention existingConfigMapTLSEnabled"
pass "existingConfigMap requires explicit TLS declaration"

run_test "existingConfigMap with existingConfigMapTLSEnabled=true: https port naming and appProtocol"
OUTPUT=$(render \
  --set config.existingConfigMap=my-external-config \
  --set config.existingConfigMapTLSEnabled=true)
assert_contains "$OUTPUT" 'name: https' "expected https container/Service port name"
assert_contains "$OUTPUT" 'targetPort: https' "expected Service targetPort: https"
assert_contains "$OUTPUT" 'appProtocol: https' "expected Service appProtocol: https"
echo "$OUTPUT" | kubeconform_validate
pass "existingConfigMap with TLS enabled port naming config template"

run_test "existingConfigMap with existingConfigMapTLSEnabled=false: http port naming unchanged"
OUTPUT=$(render \
  --set config.existingConfigMap=my-external-config \
  --set config.existingConfigMapTLSEnabled=false)
assert_contains "$OUTPUT" 'name: http' "expected http container/Service port name"
assert_contains "$OUTPUT" 'targetPort: http' "expected Service targetPort: http"
assert_not_contains "$OUTPUT" 'appProtocol' "unexpected appProtocol with TLS disabled"
echo "$OUTPUT" | kubeconform_validate
pass "existingConfigMap with TLS disabled port naming config template"

run_test "existingConfigMapTLSEnabled as a quoted string fails schema validation"
OUTPUT=$(render \
  --set config.existingConfigMap=my-external-config \
  --set-string config.existingConfigMapTLSEnabled=false 2>&1 || true)
assert_contains "$OUTPUT" 'existingConfigMapTLSEnabled' "expected schema validation error to reference existingConfigMapTLSEnabled"
assert_contains "$OUTPUT" 'boolean' "expected schema validation error to reject a non-boolean value"
pass "existingConfigMapTLSEnabled rejects a quoted string (Go template if would otherwise treat \"false\" as truthy)"

run_test "extraEnv setting HYPERFLEET_SERVER_TLS_ENABLED fails"
if OUTPUT=$(render --set-json 'extraEnv=[{"name":"HYPERFLEET_SERVER_TLS_ENABLED","value":"true"}]' 2>&1); then
  fail "expected render to fail when extraEnv sets HYPERFLEET_SERVER_TLS_ENABLED, but render succeeded"
else
  assert_contains "$OUTPUT" 'HYPERFLEET_SERVER_TLS_ENABLED' "expected error to mention HYPERFLEET_SERVER_TLS_ENABLED"
fi
pass "extraEnv TLS override is rejected"

run_test "extraEnv with an unrelated variable still renders"
OUTPUT=$(render --set-json 'extraEnv=[{"name":"SOME_OTHER_VAR","value":"x"}]')
assert_contains "$OUTPUT" 'SOME_OTHER_VAR' "expected extraEnv variable to be rendered"
assert_contains "$OUTPUT" 'name: http' "expected http port naming unaffected by unrelated extraEnv"
echo "$OUTPUT" | kubeconform_validate
pass "extraEnv with unrelated variable config template"

run_test "template with external database"
OUTPUT=$(render \
  --set database.postgresql.enabled=false \
  --set database.external.enabled=true \
  --set database.external.secretName=my-db-secret)
# shellcheck disable=SC2016 # $c is a yq variable, not a shell expansion
DB_NAME_REFS=$(echo "$OUTPUT" | $YQ eval 'select(.kind == "Deployment") | .spec.template.spec | ((.initContainers // []) + (.containers // [])) | .[] | .name as $c | .env[]? | select(.name == "HYPERFLEET_DATABASE_NAME") | $c + "=" + .valueFrom.secretKeyRef.name + ":" + .valueFrom.secretKeyRef.key' - | sort)
EXPECTED_DB_NAME_REFS=$'db-migrate=my-db-secret:db.name\nhyperfleet-api=my-db-secret:db.name'
[ "$DB_NAME_REFS" = "$EXPECTED_DB_NAME_REFS" ] || fail "expected db-migrate and hyperfleet-api to reference my-db-secret:db.name for HYPERFLEET_DATABASE_NAME, got: ${DB_NAME_REFS:-<missing>}"
echo "$OUTPUT" | kubeconform_validate
pass "External database config template"

run_test "built-in PostgreSQL with TLS: server certificate, verify-full and CA mount"
OUTPUT=$(render \
  --set database.postgresql.tls.enabled=true \
  --set database.postgresql.tls.secretName=pg-tls)
DB_SSL=$(echo "$OUTPUT" | $YQ eval 'select(.kind == "ConfigMap" and .metadata.name == "test-release-hyperfleet-api-config") | .data."config.yaml"' - | $YQ eval '.database.ssl | [.mode, .root_cert_file, .dev_opt_down, .proxy_exception] | join(" ")' -)
[ "$DB_SSL" = "verify-full /etc/hyperfleet/db-ca/ca.crt false false" ] || fail "expected verify-full with the mounted CA, got: ${DB_SSL:-<missing>}"
API_SPEC='select(.kind == "Deployment" and .metadata.name == "test-release-hyperfleet-api") | .spec.template.spec'
# shellcheck disable=SC2016 # $c is a yq variable, not a shell expansion
CA_MOUNTS=$(echo "$OUTPUT" | $YQ eval "$API_SPEC"' | ((.initContainers // []) + (.containers // [])) | .[] | .name as $c | .volumeMounts[]? | select(.name == "db-ca") | $c + "=" + .mountPath' - | sort)
EXPECTED_CA_MOUNTS=$'db-migrate=/etc/hyperfleet/db-ca\nhyperfleet-api=/etc/hyperfleet/db-ca'
[ "$CA_MOUNTS" = "$EXPECTED_CA_MOUNTS" ] || fail "expected db-migrate and hyperfleet-api to mount db-ca, got: ${CA_MOUNTS:-<missing>}"
CA_VOLUME=$(echo "$OUTPUT" | $YQ eval "$API_SPEC"' | .volumes[] | select(.name == "db-ca") | .secret.secretName + ":" + ([.secret.items[].key] | join(","))' -)
[ "$CA_VOLUME" = "pg-tls:ca.crt" ] || fail "expected db-ca to project only ca.crt from pg-tls, got: ${CA_VOLUME:-<missing>}"
PG_SPEC='select(.kind == "Deployment" and .metadata.name == "test-release-hyperfleet-api-postgresql") | .spec.template.spec'
PG_FSGROUP=$(echo "$OUTPUT" | $YQ eval "$PG_SPEC | .securityContext.fsGroup" -)
[ "$PG_FSGROUP" = "999" ] || fail "expected the PostgreSQL pod fsGroup 999, got: ${PG_FSGROUP:-<missing>}"
PG_ARGS=$(echo "$OUTPUT" | $YQ eval "$PG_SPEC"' | .containers[] | select(.name == "postgresql") | .args | join(" ")' -)
[ "$PG_ARGS" = "-c ssl=on -c ssl_cert_file=/etc/postgresql/tls/tls.crt -c ssl_key_file=/etc/postgresql/tls/tls.key" ] || fail "expected PostgreSQL to start with TLS on, got: ${PG_ARGS:-<missing>}"
TLS_VOLUME=$(echo "$OUTPUT" | $YQ eval "$PG_SPEC"' | .volumes[] | select(.name == "tls") | .secret | .secretName + ":" + ([.items[].key] | join(",")) + ":" + (.defaultMode | tostring)' -)
# yq keeps the template's octal literal (0640)
[ "$TLS_VOLUME" = "pg-tls:tls.crt,tls.key:0640" ] || fail "expected a group-readable tls volume from pg-tls, got: ${TLS_VOLUME:-<missing>}"
SOCKET_VOLUME=$(echo "$OUTPUT" | $YQ eval "$PG_SPEC"' | .volumes[] | select(.name == "socket") | has("emptyDir")' -)
[ "$SOCKET_VOLUME" = "true" ] || fail "expected an emptyDir socket volume, got: ${SOCKET_VOLUME:-<missing>}"
# shellcheck disable=SC2016 # $c is a yq variable, not a shell expansion
PG_MOUNTS=$(echo "$OUTPUT" | $YQ eval "$PG_SPEC"' | .containers[] | .name as $c | .volumeMounts[] | $c + ":" + .name + "=" + .mountPath' - | sort)
EXPECTED_PG_MOUNTS=$'postgresql:socket=/var/run/postgresql\npostgresql:tls=/etc/postgresql/tls\ntls-reload:socket=/var/run/postgresql\ntls-reload:tls=/etc/postgresql/tls'
[ "$PG_MOUNTS" = "$EXPECTED_PG_MOUNTS" ] || fail "expected both PostgreSQL containers to share the tls and socket volumes, got: ${PG_MOUNTS:-<missing>}"
RELOAD_COMMAND=$(echo "$OUTPUT" | $YQ eval "$PG_SPEC"' | .containers[] | select(.name == "tls-reload") | .command[2]' -)
assert_contains "$RELOAD_COMMAND" 'pg_reload_conf()' "expected the tls-reload container to reload PostgreSQL"
RELOAD_SECURITY=$(echo "$OUTPUT" | $YQ eval "$PG_SPEC"' | .containers[] | select(.name == "tls-reload") | .securityContext | (.runAsUser | tostring) + " " + (.runAsNonRoot | tostring) + " " + (.allowPrivilegeEscalation | tostring) + " " + (.readOnlyRootFilesystem | tostring) + " " + .capabilities.drop[0] + " " + .seccompProfile.type' -)
[ "$RELOAD_SECURITY" = "999 true false true ALL RuntimeDefault" ] || fail "expected tls-reload to run as uid 999 with the chart's restricted security context, got: ${RELOAD_SECURITY:-<missing>}"
echo "$OUTPUT" | kubeconform_validate
pass "Built-in PostgreSQL TLS config template"

run_test "built-in PostgreSQL with TLS and persistence mounts both volumes"
OUTPUT=$(render \
  --set database.postgresql.tls.enabled=true \
  --set database.postgresql.tls.secretName=pg-tls \
  --set database.postgresql.persistence.enabled=true)
PG_VOLUMES=$(echo "$OUTPUT" | $YQ eval 'select(.kind == "Deployment" and .metadata.name == "test-release-hyperfleet-api-postgresql") | .spec.template.spec.volumes[].name' - | sort)
[ "$PG_VOLUMES" = $'data\nsocket\ntls' ] || fail "expected data, socket and tls volumes, got: ${PG_VOLUMES:-<missing>}"
echo "$OUTPUT" | kubeconform_validate
pass "Built-in PostgreSQL TLS with persistence config template"

run_test "built-in PostgreSQL TLS without secretName fails schema validation"
if OUTPUT=$(render --set database.postgresql.tls.enabled=true 2>&1); then
  fail "expected render to fail when TLS is enabled without secretName"
else
  assert_contains "$OUTPUT" 'secretName' "expected schema validation error to name secretName"
fi
pass "Built-in PostgreSQL TLS requires secretName"

run_test "built-in PostgreSQL without TLS (default) keeps the dev opt-down"
OUTPUT=$(render)
assert_contains "$OUTPUT" 'dev_opt_down: true' "expected the dev opt-down by default"
assert_not_contains "$OUTPUT" 'name: db-ca' "unexpected db-ca mount without TLS"
assert_not_contains "$OUTPUT" 'ssl=on' "unexpected TLS server argument without TLS"
assert_not_contains "$OUTPUT" 'name: tls-reload' "unexpected tls-reload container without TLS"
pass "Built-in PostgreSQL default keeps the dev opt-down"

run_test "dev opt-down is refused on the external database path"
OUTPUT=$(render \
  --set database.postgresql.enabled=false \
  --set database.external.enabled=true \
  --set database.external.secretName=my-db-secret \
  --set config.database.ssl.mode=disable \
  --set config.database.ssl.dev_opt_down=true 2>&1 || true)
assert_contains "$OUTPUT" 'dev_opt_down is dev-only' "expected the dev opt-down to fail the render on the external path"
pass "Dev opt-down refused on external database path"

run_test "external proxy-exception deployment mounts no CA volume"
OUTPUT=$(render \
  --set database.postgresql.enabled=false \
  --set database.external.enabled=true \
  --set database.external.secretName=my-db-secret \
  --set config.database.ssl.mode=disable \
  --set config.database.ssl.proxy_exception=true)
echo "$OUTPUT" | grep -q "name: db-ca" && fail "expected no db-ca volume for a non-verify-full external deployment"
echo "$OUTPUT" | kubeconform_validate
pass "External proxy-exception deployment mounts no CA volume"

run_test "custom root_cert_file is refused with verify-full"
OUTPUT=$(render \
  --set database.postgresql.enabled=false \
  --set database.external.enabled=true \
  --set database.external.secretName=my-db-secret \
  --set config.database.ssl.root_cert_file=/custom/ca.crt 2>&1 || true)
assert_contains "$OUTPUT" 'must be /etc/hyperfleet/db-ca/ca.crt' "expected the custom root_cert_file to fail the render"
pass "Custom root_cert_file refused with verify-full"

run_test "extraEnv cannot override the database SSL settings"
OUTPUT=$(render \
  --set database.postgresql.enabled=false \
  --set database.external.enabled=true \
  --set database.external.secretName=my-db-secret \
  --set-json 'extraEnv=[{"name":"HYPERFLEET_DATABASE_SSL_DEV_OPT_DOWN","value":"true"}]' 2>&1 || true)
assert_contains "$OUTPUT" 'must not set HYPERFLEET_DATABASE_SSL_DEV_OPT_DOWN' "expected the extraEnv override to fail the render"
pass "ExtraEnv database SSL override refused"

run_test "extraEnv cannot override the database SSL settings with existingConfigMap"
OUTPUT=$(render \
  --set config.existingConfigMap=my-external-config \
  --set config.existingConfigMapTLSEnabled=false \
  --set-json 'extraEnv=[{"name":"HYPERFLEET_DATABASE_SSL_MODE","value":"disable"}]' 2>&1 || true)
assert_contains "$OUTPUT" 'must not set HYPERFLEET_DATABASE_SSL_MODE' "expected the extraEnv override to fail the render with existingConfigMap"
pass "ExtraEnv database SSL override refused with existingConfigMap"




run_test "template with autoscaling"
render \
  --set autoscaling.enabled=true \
  --set autoscaling.minReplicas=2 \
  --set autoscaling.maxReplicas=5 | kubeconform_validate
pass "Autoscaling config template"

run_test "template with PDB enabled"
render \
  --set podDisruptionBudget.enabled=true \
  --set podDisruptionBudget.minAvailable=1 | kubeconform_validate
pass "PDB config template"

run_test "template with ServiceMonitor enabled"
render \
  --set monitoring.serviceMonitor.enabled=true \
  --set monitoring.serviceMonitor.interval=15s | kubeconform_validate
pass "ServiceMonitor config template"

run_test "template with PodMonitoring enabled"
render \
  --set monitoring.podMonitoring.enabled=true \
  --set monitoring.podMonitoring.interval=15s | kubeconform_validate -ignore-missing-schemas
pass "PodMonitoring config template"

run_test "template with PodMonitoring and TLS enabled"
render \
  --set monitoring.podMonitoring.enabled=true \
  --set config.metrics.tls.enabled=true \
  --set monitoring.podMonitoring.tlsConfig.insecureSkipVerify=true | kubeconform_validate -ignore-missing-schemas
pass "PodMonitoring with TLS config template"

run_test "template with auth disabled"
render --set config.server.jwt.enabled=false | kubeconform_validate
pass "Auth disabled config template"

run_test "template with JWT and jwk_cert_ca_file"
OUTPUT=$(render \
  --set config.server.jwt.enabled=true \
  --set-json 'config.server.jwt.configs=[{"issuer_url":"https://k8s.example.com","jwk_cert_url":"https://k8s.example.com/jwks","jwk_cert_ca_file":"/var/run/secrets/kubernetes.io/serviceaccount/ca.crt"}]')
assert_contains "$OUTPUT" 'jwk_cert_ca_file' "jwk_cert_ca_file not found in rendered configmap"
assert_contains "$OUTPUT" '/var/run/secrets/kubernetes.io/serviceaccount/ca.crt' \
  "Configured jwk_cert_ca_file value not found in rendered configmap"
pass "JWT with jwk_cert_ca_file config template"

run_test "template with tenant disabled (default)"
OUTPUT=$(render)
CONFIG_YAML=$(echo "$OUTPUT" | extract_config_yaml)
echo "$CONFIG_YAML" | validate_yaml || fail "rendered config.yaml is not valid YAML with tenant disabled"
TENANT_ENABLED=$(echo "$CONFIG_YAML" | $YQ eval '.server.tenant.enabled' -)
[ "$TENANT_ENABLED" = "false" ] || fail "expected server.tenant.enabled: false by default, got: $TENANT_ENABLED"
TENANT_DIMENSIONS_LEN=$(echo "$CONFIG_YAML" | $YQ eval '.server.tenant.dimensions | length' -)
[ "$TENANT_DIMENSIONS_LEN" = "0" ] || fail "expected server.tenant.dimensions: [] by default, got length: $TENANT_DIMENSIONS_LEN"
echo "$OUTPUT" | kubeconform_validate
pass "Tenant disabled by default config template"

run_test "template with tenant enabled (org/project dimensions)"
OUTPUT=$(render \
  --set config.server.tenant.enabled=true \
  --set config.server.tenant.system_header=X-HyperFleet-System \
  --set-json 'config.server.tenant.dimensions=[{"header":"X-HyperFleet-Org","key":"org","required":true},{"header":"X-HyperFleet-Project","key":"project","required":false}]')
CONFIG_YAML=$(echo "$OUTPUT" | extract_config_yaml)
echo "$CONFIG_YAML" | validate_yaml || fail "rendered config.yaml is not valid YAML with tenant enabled"
TENANT_ENABLED=$(echo "$CONFIG_YAML" | $YQ eval '.server.tenant.enabled' -)
[ "$TENANT_ENABLED" = "true" ] || fail "expected server.tenant.enabled: true, got: $TENANT_ENABLED"
assert_contains "$CONFIG_YAML" 'system_header: "X-HyperFleet-System"' "system_header not found in config.yaml"
assert_contains "$CONFIG_YAML" 'header: "X-HyperFleet-Org"' "org dimension header not found in config.yaml"
assert_contains "$CONFIG_YAML" 'key: "org"' "org dimension key not found in config.yaml"
assert_contains "$CONFIG_YAML" 'header: "X-HyperFleet-Project"' "project dimension header not found in config.yaml"
echo "$OUTPUT" | kubeconform_validate
pass "Tenant enabled with org/project dimensions config template"

run_test "template with tenant dimensions swapped via values only (different dimension model)"
OUTPUT=$(render \
  --set config.server.tenant.enabled=true \
  --set config.server.tenant.system_header=X-HyperFleet-System \
  --set-json 'config.server.tenant.dimensions=[{"header":"X-HyperFleet-Account","key":"account","required":true},{"header":"X-HyperFleet-Segment","key":"segment","required":true}]')
CONFIG_YAML=$(echo "$OUTPUT" | extract_config_yaml)
echo "$CONFIG_YAML" | validate_yaml || fail "rendered config.yaml is not valid YAML with swapped tenant dimensions"
assert_contains "$CONFIG_YAML" 'key: "account"' "account dimension not found in config.yaml"
assert_contains "$CONFIG_YAML" 'key: "segment"' "segment dimension not found in config.yaml"
assert_not_contains "$CONFIG_YAML" 'key: "org"' "unexpected leftover org dimension after values-only swap"
echo "$OUTPUT" | kubeconform_validate
pass "Tenant dimensions swapped via values only, no template edits"

run_test "tenant enabled with no required dimension fails schema validation"
if OUTPUT=$(render \
  --set config.server.tenant.enabled=true \
  --set config.server.tenant.system_header=X-HyperFleet-System \
  --set-json 'config.server.tenant.dimensions=[{"header":"X-HyperFleet-Org","key":"org","required":false}]' 2>&1); then
  fail "expected schema validation error when no dimension is required, but render succeeded"
else
  assert_contains "$OUTPUT" 'dimensions' "expected schema validation error to reference tenant dimensions"
fi
pass "Tenant enabled with no required dimension (validation failure)"

run_test "tenant enabled with invalid system_header fails schema validation"
if OUTPUT=$(render \
  --set config.server.tenant.enabled=true \
  --set config.server.tenant.system_header="X Bad Header" \
  --set-json 'config.server.tenant.dimensions=[{"header":"X-HyperFleet-Org","key":"org","required":true}]' 2>&1); then
  fail "expected schema validation error for malformed system_header, but render succeeded"
else
  assert_contains "$OUTPUT" 'system_header' "expected schema validation error to reference system_header"
fi
pass "Tenant enabled with invalid system_header (validation failure)"

run_test "tenant enabled with invalid dimension header fails schema validation"
if OUTPUT=$(render \
  --set config.server.tenant.enabled=true \
  --set config.server.tenant.system_header=X-HyperFleet-System \
  --set-json 'config.server.tenant.dimensions=[{"header":"Invalid Header","key":"org","required":true}]' 2>&1); then
  fail "expected schema validation error for malformed dimension header, but render succeeded"
else
  assert_contains "$OUTPUT" 'dimensions' "expected schema validation error to reference tenant dimensions"
fi
pass "Tenant enabled with invalid dimension header (validation failure)"

run_test "template with custom image"
helm template "$RELEASE_NAME" "$CHART_DIR" \
  --set image.registry=quay.io \
  --set image.repository=myorg/hyperfleet-api \
  --set image.tag=v1.0.0 | kubeconform_validate
pass "Custom image config template"

run_test "template with sidecar injection"
render \
  --set-json 'sidecars=[{"name":"test-sidecar","image":"busybox:1.36","command":["sleep","infinity"]}]' | kubeconform_validate
pass "Sidecar injection config template"

run_test "template with native sidecar injection"
OUTPUT=$(render \
  --set-json 'nativeSidecars=[{"name":"cloud-sql-proxy","restartPolicy":"Always","image":"gcr.io/cloud-sql-connectors/cloud-sql-proxy:2.14.3","args":["--structured-logs","--port=5432","project:region:instance"]}]')
assert_contains "$OUTPUT" 'name: cloud-sql-proxy' "cloud-sql-proxy not found in rendered output"
PROXY_LINE=$(echo "$OUTPUT" | grep -n 'name: cloud-sql-proxy' | head -1 | cut -d: -f1)
MIGRATE_LINE=$(echo "$OUTPUT" | grep -n 'name: db-migrate' | head -1 | cut -d: -f1)
if [ "$PROXY_LINE" -ge "$MIGRATE_LINE" ]; then
  fail "cloud-sql-proxy must appear before db-migrate"
else
  echo "$OUTPUT" | kubeconform_validate
  pass "Native sidecar injection config template"
fi

run_test "template with native sidecars and no database"
OUTPUT=$(render \
  --set database.postgresql.enabled=false \
  --set-json 'nativeSidecars=[{"name":"test-proxy","restartPolicy":"Always","image":"busybox:1.36","command":["sleep","infinity"]}]')
assert_contains "$OUTPUT" 'name: test-proxy' "test-proxy not found in rendered output"
assert_not_contains "$OUTPUT" 'name: wait-for-db' "wait-for-db should not appear when no database is configured"
assert_not_contains "$OUTPUT" 'name: db-migrate' "db-migrate should not appear when no database is configured"
echo "$OUTPUT" | kubeconform_validate
pass "Native sidecar without database config template"


# ─── Validation schema tests ─────────────────────────────────────────

run_test "template with validation schema enabled"
OUTPUT=$(render \
  --set validationSchema.enabled=true \
  --set-string 'validationSchema.content=openapi: 3.0.0')
assert_contains "$OUTPUT" 'app.kubernetes.io/component: validation-schema' "validation-schema ConfigMap not found"
assert_contains "$OUTPUT" '/etc/hyperfleet/validation-schema' "validation schema volume mount not found"
echo "$OUTPUT" | kubeconform_validate
pass "Validation schema enabled config template"

run_test "template with validation schema disabled (default)"
OUTPUT=$(render)
assert_not_contains "$OUTPUT" 'validation-schema' "validation-schema should not appear when disabled"
echo "$OUTPUT" | kubeconform_validate
pass "Validation schema disabled config template"

run_test "template with validation schema existingConfigMap"
OUTPUT=$(render \
  --set validationSchema.enabled=true \
  --set validationSchema.existingConfigMap=my-validation-schema)
assert_contains "$OUTPUT" 'my-validation-schema' "existingConfigMap name not found"
assert_not_contains "$OUTPUT" 'app.kubernetes.io/component: validation-schema' "generated ConfigMap should not appear with existingConfigMap"
echo "$OUTPUT" | kubeconform_validate
pass "Validation schema existingConfigMap config template"

run_test "validation schema fails without content or existingConfigMap"
OUTPUT=$(render --set validationSchema.enabled=true 2>&1 || true)
assert_contains "$OUTPUT" 'validationSchema.content is required' "expected validationSchema validation error message"
pass "Validation schema validation (no content)"

run_test "validation schema fails with whitespace-only content"
OUTPUT=$(render --set validationSchema.enabled=true --set-string 'validationSchema.content=   ' 2>&1 || true)
assert_contains "$OUTPUT" 'validationSchema.content is required' "expected validationSchema validation error message"
pass "Validation schema validation (whitespace-only content)"

# ─── Entity rendering tests ──────────────────────────────────────────

run_test "template with default entities (Channel, Version, WifConfig)"
OUTPUT=$(render)
CONFIG_YAML=$(echo "$OUTPUT" | extract_config_yaml)
echo "$CONFIG_YAML" | validate_yaml || fail "rendered config.yaml is not valid YAML"
assert_contains "$CONFIG_YAML" 'kind: Channel' "Channel entity not found in config.yaml"
assert_contains "$CONFIG_YAML" 'kind: Version' "Version entity not found in config.yaml"
assert_contains "$CONFIG_YAML" 'kind: WifConfig' "WifConfig entity not found in config.yaml"
echo "$OUTPUT" | kubeconform_validate
pass "Default entities config template"

run_test "template with entities using all optional fields"
OUTPUT=$(helm template "$RELEASE_NAME" "$CHART_DIR" -f charts/ci/entities-all-fields-values.yaml)
CONFIG_YAML=$(echo "$OUTPUT" | extract_config_yaml)
echo "$CONFIG_YAML" | validate_yaml || fail "rendered config.yaml is not valid YAML with all entity fields"
assert_contains "$CONFIG_YAML" 'parent_kind: Channel' "parent_kind not found in config.yaml"
assert_contains "$CONFIG_YAML" 'on_parent_delete: restrict' "on_parent_delete not found in config.yaml"
assert_contains "$CONFIG_YAML" 'ref_type: channel' "references not found in config.yaml"
assert_contains "$CONFIG_YAML" 'required_adapters:' "required_adapters not found in config.yaml"
echo "$OUTPUT" | kubeconform_validate
pass "Entities with all optional fields config template"

run_test "template with empty entities list"
OUTPUT=$(render --set-json 'config.entities=[]')
CONFIG_YAML=$(echo "$OUTPUT" | extract_config_yaml)
echo "$CONFIG_YAML" | validate_yaml || fail "rendered config.yaml is not valid YAML with empty entities"
assert_contains "$CONFIG_YAML" 'entities: []' "expected entities: [] in config.yaml"
echo "$OUTPUT" | kubeconform_validate
pass "Empty entities list config template"

# ─── Summary ─────────────────────────────────────────────────────────

echo ""
if [ "$FAILED" -gt 0 ]; then
  echo "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"
  echo "FAILED: $FAILED test(s) failed, $PASSED passed"
  echo "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"
  exit 1
fi

echo "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"
echo "All Helm chart tests passed! ($PASSED tests)"
echo "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"
