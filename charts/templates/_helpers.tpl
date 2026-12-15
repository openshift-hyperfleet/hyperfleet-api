{{/*
Expand the name of the chart.
*/}}
{{- define "hyperfleet-api.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/*
Create a default fully qualified app name.
We truncate at 63 chars because some Kubernetes name fields are limited to this (by the DNS naming spec).
If release name contains chart name it will be used as a full name.
*/}}
{{- define "hyperfleet-api.fullname" -}}
{{- if .Values.fullnameOverride }}
{{- .Values.fullnameOverride | trunc 63 | trimSuffix "-" }}
{{- else }}
{{- $name := default .Chart.Name .Values.nameOverride }}
{{- if contains $name .Release.Name }}
{{- .Release.Name | trunc 63 | trimSuffix "-" }}
{{- else }}
{{- printf "%s-%s" .Release.Name $name | trunc 63 | trimSuffix "-" }}
{{- end }}
{{- end }}
{{- end }}

{{/*
Create chart name and version as used by the chart label.
*/}}
{{- define "hyperfleet-api.chart" -}}
{{- printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/*
Common labels without component — base labels shared by all helpers.
Use for sub-resources (e.g. postgresql) that set their own
app.kubernetes.io/component value.
*/}}
{{- define "hyperfleet-api.labelsWithoutComponent" -}}
helm.sh/chart: {{ include "hyperfleet-api.chart" . }}
app.kubernetes.io/name: {{ include "hyperfleet-api.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/version: {{ .Values.image.tag | default .Chart.AppVersion | quote }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- with .Values.labels }}
{{ toYaml . }}
{{- end }}
{{- end }}

{{/*
Common labels (includes component: api)
*/}}
{{- define "hyperfleet-api.labels" -}}
{{ include "hyperfleet-api.labelsWithoutComponent" . }}
app.kubernetes.io/component: api
{{- end }}

{{/*
Selector labels without component — use for sub-resources that set their own component.
*/}}
{{- define "hyperfleet-api.selectorLabelsWithoutComponent" -}}
app.kubernetes.io/name: {{ include "hyperfleet-api.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end }}

{{/*
Selector labels (includes component: api)
*/}}
{{- define "hyperfleet-api.selectorLabels" -}}
{{ include "hyperfleet-api.selectorLabelsWithoutComponent" . }}
app.kubernetes.io/component: api
{{- end }}

{{/*
Whether the API listener effectively has TLS enabled. config.server.tls.enabled
is ignored when config.existingConfigMap is set (its config.yaml is opaque to
Helm), so that case requires the operator to declare
config.existingConfigMapTLSEnabled explicitly instead of silently guessing and
risking the exact protocol mismatch this chart is meant to avoid. extraEnv is
rejected if it sets HYPERFLEET_SERVER_TLS_ENABLED, since env vars take
precedence over the ConfigMap at runtime and could silently diverge from what
this helper computes. Returns "true" or "".
*/}}
{{- define "hyperfleet-api.tlsEnabled" -}}
{{- range .Values.extraEnv -}}
{{- if eq .name "HYPERFLEET_SERVER_TLS_ENABLED" -}}
{{- fail "extraEnv must not set HYPERFLEET_SERVER_TLS_ENABLED -- use config.server.tls.enabled instead, so the chart advertises the matching Service/container port protocol" -}}
{{- end -}}
{{- end -}}
{{- if .Values.config.existingConfigMap -}}
{{- if not (hasKey .Values.config "existingConfigMapTLSEnabled") -}}
{{- fail "config.existingConfigMapTLSEnabled (true/false) must be set when config.existingConfigMap is set, so the chart knows whether to advertise the API port as http or https" -}}
{{- end -}}
{{- if .Values.config.existingConfigMapTLSEnabled }}true{{ end -}}
{{- else -}}
{{- if .Values.config.server.tls.enabled }}true{{ end -}}
{{- end -}}
{{- end }}

{{/*
API container/Service port name: must match the API listener's actual
protocol so Kubernetes-aware proxies and service meshes route correctly.
*/}}
{{- define "hyperfleet-api.apiPortName" -}}
{{- if (include "hyperfleet-api.tlsEnabled" .) }}https{{ else }}http{{ end -}}
{{- end }}

{{/*
Create the name of the service account to use
*/}}
{{- define "hyperfleet-api.serviceAccountName" -}}
{{- if .Values.serviceAccount.create }}
{{- default (include "hyperfleet-api.fullname" .) .Values.serviceAccount.name }}
{{- else }}
{{- default "default" .Values.serviceAccount.name }}
{{- end }}
{{- end }}

{{/*
Validate required values that must not remain as placeholders.
*/}}
{{- define "hyperfleet-api.validateValues" -}}
{{- $registry := trim (toString .Values.image.registry) -}}
{{- if or (not $registry) (eq $registry "CHANGE_ME") -}}
{{- fail "image.registry must be set to actual container registry via --set image.registry=XXX. See docs/deployment.md for examples" -}}
{{- end -}}
{{- $repository := trim (toString .Values.image.repository) -}}
{{- if or (not $repository) (eq $repository "CHANGE_ME") -}}
{{- fail "image.repository must be set (e.g. --set image.repository=openshift-hyperfleet/hyperfleet-api). See docs/deployment.md for examples" -}}
{{- end -}}
{{- if not (trim (toString .Values.image.tag)) -}}
{{- fail "image.tag must be set (e.g. --set image.tag=abc1234)" -}}
{{- end -}}
{{- end }}

{{/*
Database environment variables (using secretKeyRef - Kubernetes best practice)
*/}}
{{- define "hyperfleet-api.databaseEnvVars" -}}
{{- $secretName := "" }}
{{- if .Values.database.external.enabled }}
{{- $secretName = .Values.database.external.secretName }}
{{- else if .Values.database.postgresql.enabled }}
{{- $secretName = printf "%s-db-secrets" (include "hyperfleet-api.fullname" .) }}
{{- end }}
{{- if $secretName }}
- name: HYPERFLEET_DATABASE_HOST
  valueFrom:
    secretKeyRef:
      name: {{ $secretName }}
      key: db.host
- name: HYPERFLEET_DATABASE_PORT
  valueFrom:
    secretKeyRef:
      name: {{ $secretName }}
      key: db.port
- name: HYPERFLEET_DATABASE_NAME
  valueFrom:
    secretKeyRef:
      name: {{ $secretName }}
      key: db.name
- name: HYPERFLEET_DATABASE_USERNAME
  valueFrom:
    secretKeyRef:
      name: {{ $secretName }}
      key: db.user
- name: HYPERFLEET_DATABASE_PASSWORD
  valueFrom:
    secretKeyRef:
      name: {{ $secretName }}
      key: db.password
{{- end }}
{{- end }}

{{/*
Non-empty when the API connects to the built-in PostgreSQL over TLS.
*/}}
{{- define "hyperfleet-api.builtinPostgresTLS" -}}
{{- if and (not .Values.database.external.enabled) .Values.database.postgresql.enabled .Values.database.postgresql.tls.enabled -}}
true
{{- end -}}
{{- end }}

{{/*
Database CA bundle volume mount (ADR-0033): ca.crt of the external connection
Secret at verify-full, or of the built-in PostgreSQL's server Secret with TLS.
Other modes use no CA, and the mount would block pods whose Secret has no ca.crt.
*/}}
{{- define "hyperfleet-api.databaseCAMount" -}}
{{- if or (and .Values.database.external.enabled (eq .Values.config.database.ssl.mode "verify-full")) (include "hyperfleet-api.builtinPostgresTLS" .) }}
- name: db-ca
  mountPath: /etc/hyperfleet/db-ca
  readOnly: true
{{- end }}
{{- end }}

{{/*
Reject extraEnv overrides of the database SSL settings (ADR-0033). Included
unconditionally from the Deployment template, so the rejection also applies
when config.existingConfigMap is set — the ConfigMap template does not render
for those users. Same rationale as the HYPERFLEET_SERVER_TLS_ENABLED check in
hyperfleet-api.tlsEnabled: env vars override chart-rendered config at runtime,
which would bypass the transport floor or the dev opt-down's scoping.
*/}}
{{- define "hyperfleet-api.validateDatabaseSSLExtraEnv" -}}
{{- range .Values.extraEnv }}
{{- if eq .name "HYPERFLEET_DATABASE_SSL_MODE" }}
{{- fail "extraEnv must not set HYPERFLEET_DATABASE_SSL_MODE -- use config.database.ssl.mode, so the chart can enforce ADR-0033's transport floor and mount the matching CA" }}
{{- end }}
{{- if eq .name "HYPERFLEET_DATABASE_SSL_DEV_OPT_DOWN" }}
{{- fail "extraEnv must not set HYPERFLEET_DATABASE_SSL_DEV_OPT_DOWN -- use config.database.ssl.dev_opt_down, so the chart can enforce its dev-only scoping (ADR-0033)" }}
{{- end }}
{{- end }}
{{- end }}
