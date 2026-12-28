{{/*
Expand the name of the chart.
*/}}
{{- define "shelly-prometheus-exporter.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/*
Create a default fully qualified app name.
We truncate at 63 chars because some Kubernetes name fields are limited to this (by the DNS naming spec).
If release name contains chart name it will be used as a full name.
*/}}
{{- define "shelly-prometheus-exporter.fullname" -}}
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
{{- define "shelly-prometheus-exporter.chart" -}}
{{- printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/*
Common labels
*/}}
{{- define "shelly-prometheus-exporter.labels" -}}
helm.sh/chart: {{ include "shelly-prometheus-exporter.chart" . }}
{{ include "shelly-prometheus-exporter.selectorLabels" . }}
{{- if .Chart.AppVersion }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
{{- end }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end }}

{{/*
Selector labels
*/}}
{{- define "shelly-prometheus-exporter.selectorLabels" -}}
app.kubernetes.io/name: {{ include "shelly-prometheus-exporter.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end }}

{{/*
Create the name of the service account to use
*/}}
{{- define "shelly-prometheus-exporter.serviceAccountName" -}}
{{- if .Values.serviceAccount.create }}
{{- default (include "shelly-prometheus-exporter.fullname" .) .Values.serviceAccount.name }}
{{- else }}
{{- default "default" .Values.serviceAccount.name }}
{{- end }}
{{- end }}

{{/* Only the fields used by the exporter belong in the mounted file.
     The public projection omits both credential fields on every device. */}}
{{- define "shelly-prometheus-exporter.config" -}}
{{- $devices := .values.shellyexporter.devices -}}
{{- if .values.existingSecret -}}
  {{- $devices = .values.shellyexporter.secretDevices -}}
  {{- if or (not (kindIs "slice" $devices)) (empty $devices) -}}
    {{- fail "existingSecret requires a nonempty shellyexporter.secretDevices list" -}}
  {{- end -}}
{{- else if .values.shellyexporter.secretDevices -}}
  {{- fail "shellyexporter.secretDevices requires existingSecret" -}}
{{- end -}}
{{- range $device := $devices -}}
  {{- if or (not (kindIs "map" $device)) (not (kindIs "string" $device.host)) (empty (trim $device.host)) -}}
    {{- fail "each selected device requires a nonblank host" -}}
  {{- end -}}
{{- end -}}
listenAddress: {{ printf ":%v" .values.service.port | mustToJson }}
debug: {{ .values.shellyexporter.debug | mustToJson }}
deviceUpdateInterval: {{ .values.shellyexporter.updateInterval | mustToJson }}
devices:{{ if not $devices }} []{{ end }}
{{- range $device := $devices }}
  - host: {{ $device.host | toString | mustToJson }}
    {{- if $.credentials }}
    {{- range $key := list "username" "password" }}
    {{- $value := get $device $key }}
    {{- if and (ne $value nil) (ne (toString $value) "") }}
    {{ $key }}: {{ $value | toString | mustToJson }}
    {{- end }}
    {{- end }}
    {{- end }}
{{- end }}
{{- end }}

{{/* Container resources. The default memory is added only when the values set
     neither a memory request nor a memory limit, so the two never conflict. */}}
{{- define "shelly-prometheus-exporter.resources" -}}
{{- $resources := deepCopy (.Values.resources | default dict) -}}
{{- $requests := $resources.requests | default dict -}}
{{- $limits := $resources.limits | default dict -}}
{{- $memory := .Values.defaultMemory | default dict -}}
{{- if not (or (hasKey $requests "memory") (hasKey $limits "memory")) -}}
  {{- if $memory.request -}}
    {{- $_ := set $requests "memory" $memory.request -}}
    {{- $_ := set $resources "requests" $requests -}}
  {{- end -}}
  {{- if $memory.limit -}}
    {{- $_ := set $limits "memory" $memory.limit -}}
    {{- $_ := set $resources "limits" $limits -}}
  {{- end -}}
{{- end -}}
{{- toYaml $resources -}}
{{- end }}
