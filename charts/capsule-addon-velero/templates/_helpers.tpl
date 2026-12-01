{{/*
Expand the name of the chart.
*/}}
{{- define "capsule-addon-velero.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/*
Create a default fully qualified app name.
*/}}
{{- define "capsule-addon-velero.fullname" -}}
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

{{- define "capsule-addon-velero.chart" -}}
{{- printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" }}
{{- end }}

{{- define "capsule-addon-velero.labels" -}}
helm.sh/chart: {{ include "capsule-addon-velero.chart" . }}
{{ include "capsule-addon-velero.selectorLabels" . }}
{{- if .Chart.AppVersion }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
{{- end }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end }}

{{- define "capsule-addon-velero.selectorLabels" -}}
app.kubernetes.io/name: {{ include "capsule-addon-velero.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/component: controller-manager
{{- end }}

{{- define "capsule-addon-velero.serviceAccountName" -}}
{{- if .Values.serviceAccount.create }}
{{- default (include "capsule-addon-velero.fullname" .) .Values.serviceAccount.name }}
{{- else }}
{{- default "default" .Values.serviceAccount.name }}
{{- end }}
{{- end }}

{{- define "capsule-addon-velero.webhookService" -}}
{{- printf "%s-webhook" (include "capsule-addon-velero.fullname" .) | trunc 63 | trimSuffix "-" }}
{{- end }}

{{- define "capsule-addon-velero.certificate" -}}
{{- printf "%s-serving-cert" (include "capsule-addon-velero.fullname" .) | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/*
Client configuration of a webhook path.
*/}}
{{- define "capsule-addon-velero.clientConfig" -}}
clientConfig:
  service:
    name: {{ include "capsule-addon-velero.webhookService" .root }}
    namespace: {{ .root.Release.Namespace }}
    path: {{ .path }}
    port: 443
{{- end }}
