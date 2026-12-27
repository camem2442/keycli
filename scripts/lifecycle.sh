#!/usr/bin/env bash
# keycli lifecycle — build, install to ~/.local/bin, release artifacts (no sudo).
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd -P)"
cd "$ROOT"

PREFIX="${PREFIX:-${HOME}/.local/bin}"
DIST="${ROOT}/dist"
VERSION="${KC_VERSION:-$(git -C "$ROOT" describe --tags --always --dirty 2>/dev/null || echo dev)}"
COMMIT="${KC_COMMIT:-$(git -C "$ROOT" rev-parse --short HEAD 2>/dev/null || echo none)}"
CLI_ASSETS=(kc-darwin-arm64 kc-darwin-amd64 kc-linux-arm64 kc-linux-amd64)

build_ldflags() {
  printf '%s' "-s -w -X github.com/camem2442/keycli/internal/version.Version=${VERSION} -X github.com/camem2442/keycli/internal/version.Commit=${COMMIT}"
}
LDFLAGS="$(build_ldflags)"

usage() {
  echo "usage: $0 {build-dev [--install]|install|uninstall|release [--host-provision /absolute/path --candidate-dir /absolute/new-directory]}" >&2
  exit 64
}

build_dev() {
  local do_install=false
  if [[ "${1:-}" == "--install" ]]; then
    do_install=true
    shift
  fi
  mkdir -p "$DIST"
  export CGO_ENABLED=0
  go build -ldflags "$LDFLAGS" -o "$DIST/kc" ./cmd/kc
  go build -ldflags "$LDFLAGS" -o "$DIST/keycli" ./cmd/keycli
  echo "built $DIST/kc ($VERSION $COMMIT)"
  if $do_install; then
    install_bins
  fi
}

install_bins() {
  if [[ ! -x "$DIST/kc" ]]; then
    echo "missing $DIST/kc — run: $0 build-dev" >&2
    exit 1
  fi
  mkdir -p "$PREFIX"
  install -m 755 "$DIST/kc" "$PREFIX/kc"
  ln -sf kc "$PREFIX/keycli"
  echo "installed kc + keycli -> $PREFIX"
}

uninstall_bins() {
  rm -f "$PREFIX/kc" "$PREFIX/keycli"
  echo "removed kc, keycli from $PREFIX"
}

release_artifacts() {
  mkdir -p "$DIST"
  export CGO_ENABLED=0
  local channel="${KC_BUILD_CHANNEL:-dev}"
  case "$channel" in
    dev|rc|operational) ;;
    *) echo "release: unknown build channel" >&2; exit 1 ;;
  esac
  local gateway_ldflags="$LDFLAGS -X github.com/camem2442/keycli/internal/effectgateway.channel=$channel"
  local assets=("${CLI_ASSETS[@]}"
                kc-gateway-linux-amd64 kc-gateway-linux-arm64
                kc-effectclient-linux-amd64 kc-effectclient-linux-arm64 keycli-linux-amd64)
  local out goos goarch
  for out in "${CLI_ASSETS[@]}"; do
    IFS=- read -r _ goos goarch <<<"$out"
    GOOS=$goos GOARCH=$goarch go build -trimpath -ldflags "$LDFLAGS" -o "$DIST/$out" ./cmd/kc
  done
  GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "$LDFLAGS" -o "$DIST/keycli-linux-amd64" ./cmd/keycli
  for arch in amd64 arm64; do
    GOOS=linux GOARCH=$arch go build -trimpath -ldflags "$gateway_ldflags" \
      -o "$DIST/kc-gateway-linux-$arch" ./cmd/kc-gateway
    GOOS=linux GOARCH=$arch go build -trimpath -ldflags "$LDFLAGS" \
      -o "$DIST/kc-effectclient-linux-$arch" ./cmd/kc-effectclient
  done
  command -v python3 >/dev/null 2>&1 || {
    echo "release: need python3 to emit the SBOM and third-party notices" >&2
    exit 1
  }
  local sc_bins=()
  for a in "${assets[@]}"; do sc_bins+=(--binary "$a=$DIST/$a"); done
  python3 -B "$ROOT/scripts/release-supply-chain.py" sbom \
    --output "$DIST/bom.cdx.json" \
    --version "$VERSION" \
    --source-sha "$(git -C "$ROOT" rev-parse HEAD)" \
    "${sc_bins[@]}"
  python3 -B "$ROOT/scripts/release-supply-chain.py" notices \
    --output "$DIST/THIRD-PARTY-NOTICES.txt" \
    "${sc_bins[@]}"
  assets+=(bom.cdx.json THIRD-PARTY-NOTICES.txt)
  (
    cd "$DIST"
    if command -v sha256sum >/dev/null 2>&1; then
      sha256sum "${assets[@]}" >SHA256SUMS
    elif command -v shasum >/dev/null 2>&1; then
      shasum -a 256 "${assets[@]}" >SHA256SUMS
    else
      echo "release: need sha256sum or shasum for SHA256SUMS" >&2
      exit 1
    fi
    cat SHA256SUMS
  )
  echo "release artifacts in $DIST (+ SHA256SUMS)"
}

release_manifest() {
  local host_provision="$1" candidate="$2" revision status asset
  [[ "$host_provision" == /* && -f "$host_provision/host_provision/__main__.py" ]] || {
    echo "release: --host-provision requires an absolute Host Provision checkout path" >&2
    exit 64
  }
  [[ "$candidate" == /* ]] || usage
  local parent
  parent="$(cd -P -- "$(dirname "$candidate")" && pwd)"
  candidate="$parent/$(basename "$candidate")"
  if [[ "$candidate" == "$ROOT"/* ]]; then
    echo "release: candidate directory must be outside the KeyCLI checkout" >&2
    exit 64
  fi
  RELEASE_VERSION="${KC_VERSION:-}" bash "$ROOT/scripts/release-contract.sh" validate-version
  revision="$(git rev-parse HEAD)"
  status="$(git status --porcelain)"
  if [[ -n "$status" || "${KC_COMMIT:-$revision}" != "$revision" ]]; then
    echo "release: manifest requires a clean checkout and KC_COMMIT matching HEAD" >&2
    exit 1
  fi

  # Reserve a new directory so concurrent builds cannot supply each other's bytes.
  mkdir -m 700 -- "$candidate"
  local DIST="$candidate" COMMIT="$revision" LDFLAGS
  LDFLAGS="$(build_ldflags)"
  release_artifacts >&2
  local assets=()
  for asset in "${CLI_ASSETS[@]}"; do assets+=(--asset "$asset=$DIST/$asset"); done
  cd -- "$host_provision"
  python3 -B -m host_provision emit --product keycli --version "${VERSION#v}" \
    --source-revision "$revision" "${assets[@]}"
}

cmd="${1:-}"
shift || true
case "$cmd" in
  build-dev) build_dev "$@" ;;
  install) install_bins ;;
  uninstall) uninstall_bins ;;
  release)
    if [[ $# -eq 0 ]]; then
      release_artifacts
    elif [[ $# -eq 4 && "$1" == --host-provision && "$3" == --candidate-dir ]]; then
      release_manifest "$2" "$4"
    else
      usage
    fi
    ;;
  "" | -h | --help) usage ;;
  *) echo "unknown subcommand: $cmd" >&2; usage ;;
esac
