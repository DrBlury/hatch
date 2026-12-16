#!/usr/bin/env bash
# Install the pinned Linux/amd64 clients in an empty job-local directory.
set -euo pipefail

test "$(uname -s)-$(uname -m)" = Linux-x86_64
clients=$(mktemp -d "${RUNNER_TEMP:?}/recovery-clients.XXXXXX")
cd "$clients"
fetch_verified() {
  local asset="$1" digest="$2" url="$3"
  curl --proto '=https' --proto-redir '=https' --fail --silent --show-error --location \
    --retry 4 --max-time 180 --output "$asset" "$url"
  printf '%s  %s\n' "$digest" "$asset" | sha256sum --check -
}
fetch_verified kind aee6151561422756b764a4ae28e7f44cda5af5a9eead3cc9985112b1de8d8e0d \
  https://github.com/kubernetes-sigs/kind/releases/download/v0.33.0/kind-linux-amd64
fetch_verified kubectl 9a1b55af2795b25dd288dbef62387db9b5530087ab918d28c6ad067f2e3cb07c \
  https://dl.k8s.io/release/v1.37.3/bin/linux/amd64/kubectl
fetch_verified helm.tar.gz ee88b3c851ae6466a3de507f7be73fe94d54cbf2987cbaa3d1a3832ea331f2cd \
  https://get.helm.sh/helm-v3.17.3-linux-amd64.tar.gz
tar -xzf helm.tar.gz --strip-components=1 linux-amd64/helm
chmod u+x kind kubectl helm
printf '%s\n' "$clients" >> "${GITHUB_PATH:?}"
