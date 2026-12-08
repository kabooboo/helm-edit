#!/bin/sh
set -eu

bin="$HELM_PLUGIN_DIR/bin/helm-edit"
[ -x "$bin" ] && exit 0

version=$(sed -n 's/^version: *"\{0,1\}\([^"]*\)"\{0,1\}$/\1/p' "$HELM_PLUGIN_DIR/plugin.yaml")
os=$(uname -s | tr '[:upper:]' '[:lower:]')
arch=$(uname -m)
case "$arch" in
  x86_64) arch=amd64 ;;
  aarch64) arch=arm64 ;;
esac

mkdir -p "$HELM_PLUGIN_DIR/bin"
asset="helm-edit_${os}_${arch}"
curl -fsSL -o "$bin" "https://github.com/kabooboo/helm-edit/releases/download/v${version}/${asset}" \
  || gh release download "v${version}" -R kabooboo/helm-edit -p "$asset" -O "$bin" --clobber
chmod +x "$bin"
