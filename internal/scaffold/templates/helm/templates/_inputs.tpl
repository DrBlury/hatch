{{/* Generated from the registered consumers. Keep in sync with hatch.yaml. */}}
{{- define "hatch.delivery" -}}[[if .SendsHTTP]]hatch-recipient[[end]]{{- end -}}
{{- define "hatch.inputs" -}}[[.QueueQuery]]{{- end -}}
{{- define "hatch.consumes" -}}[[if .ConsumerTopics]]yes[[end]]{{- end -}}
