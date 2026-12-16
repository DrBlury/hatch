#!/usr/bin/env bash
# This file is for the disposable Linux CI runners. Local Docker credentials,
# contexts and cache paths belong to the developer and must never be touched.
set -euo pipefail

if [[ ${GITHUB_ACTIONS:-} != true || ${RUNNER_ENVIRONMENT:-} != github-hosted || ${RUNNER_OS:-} != Linux ]]; then
  echo 'Only use this check on a GitHub-hosted Linux runner.' >&2
  exit 2
fi
: "${RUNNER_TEMP:?}" "${GITHUB_ENV:?}"
export DOCKER_CONFIG
DOCKER_CONFIG=$(mktemp -d "$RUNNER_TEMP/hatch-public.XXXXXX")
printf '{"auths":{}}\n' > "$DOCKER_CONFIG/config.json"
printf 'DOCKER_CONFIG=%s\n' "$DOCKER_CONFIG" >> "$GITHUB_ENV"
docker compose version

# All three jobs build the generated Dockerfile. Pull its public builder
# first, before a batch of independent stack tests would hit the same outage.
# Retry only this pull. Never retry a failed build or failed application test.
base=$(awk '$1 == "FROM" { print $2; exit }' internal/scaffold/templates/project/Dockerfile.tmpl)
[[ $base =~ ^golang:[0-9]+\.[0-9]+-alpine$ ]] || { echo 'Review the public builder image' >&2; exit 1; }

for pause in 0 45 120; do
  if (( pause )); then
    echo "The public image registry is busy. Waiting ${pause}s before retrying one pull."
    sleep "$pause"
  fi
  if result=$(docker pull --quiet "$base" 2>&1); then
    echo "Ready to build with $base"
    exit 0
  fi
  case "$(printf '%s' "$result" | tr '[:upper:]' '[:lower:]')" in
    *"pull rate limit"*|*"denied:"*|*"manifest unknown"*|*"x509:"*) break ;;
    *"429 too many requests"*|*"502 bad gateway"*|*"503 service unavailable"*|*"504 gateway timeout"*|*"tls handshake timeout"*|*"connection reset by peer"*|*"i/o timeout"*) ;;
    *) break ;;
  esac
done
printf 'Failed to pull public builder %s\n%s\n' "$base" "$result" >&2
exit 1
