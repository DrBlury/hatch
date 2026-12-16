{{- define "hatch.image" -}}
{{- $image := .Values.image -}}
{{- $repo := required "Set image.repository to the registry path of your built service" $image.repository -}}
{{- if $image.digest -}}
{{- if $image.tag -}}{{ fail "Use image.tag or image.digest, not both" }}{{- end -}}
{{- printf "%s@%s" $repo $image.digest -}}
{{- else -}}
{{- if eq (lower $image.tag) "latest" -}}{{ fail "Use a release tag or sha256 digest" }}{{- end -}}
{{- printf "%s:%s" $repo (required "Set image.tag to a release tag or supply image.digest" $image.tag) -}}
{{- end -}}
{{- end -}}

{{- define "hatch.labels" -}}
app.kubernetes.io/instance: {{ .root.Release.Name | quote }}
app.kubernetes.io/component: {{ .role }}
app.kubernetes.io/name: hatch-service
{{- end -}}
