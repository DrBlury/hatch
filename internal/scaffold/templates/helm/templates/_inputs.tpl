{{/* Generated from the registered consumers. Keep in sync with hatch.yaml. */}}
{{- define "hatch.delivery" -}}[[if .LegacyDelivery]]hatch-recipient[[end]]{{- end -}}
{{- define "hatch.recipients" -}}[[range $i,$name:=.RecipientNames]][[if $i]],[[end]][[$name]][[end]]{{- end -}}
{{- define "hatch.inputs" -}}[[.QueueQuery]]{{- end -}}
{{- define "hatch.consumes" -}}[[if .ConsumerTopics]]yes[[end]]{{- end -}}
