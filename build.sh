#!/usr/bin/env bash
# LN-ARC cross-platform release builder.
#
# The default mode builds one target and embeds the already-exported frontend.
# `./build.sh --release` builds and packages all supported desktop/server targets.
#
# Environment variables:
#   LNARC_TARGET_OS=linux             One target OS in single-target mode.
#   LNARC_TARGET_ARCH=amd64           One target arch in single-target mode.
#   LNARC_TARGETS=linux/amd64,...     Comma-separated targets for multi-target mode.
#   LNARC_BUILD_VERSION=v0.3.3        Version embedded in the binary and archive name.
#   LNARC_OUTPUT=/path/to/ln-arc       Explicit binary path in single-target mode.
#   LNARC_OUTPUT_DIR=dist             Directory for default binary paths.
#   LNARC_PACKAGE=1                   Create a zip archive for each target.
#   LNARC_PACKAGE_DIR=dist            Directory for release archives.
#   LNARC_COMPRESS=off                UPX mode: off, auto, or required.
#   LNARC_UPX_ARGS="--best --lzma"    Arguments passed to UPX.
#   LNARC_SKIP_FRONTEND=1             Reuse server/webui/dist (for CI artifact builds).
#   LNARC_SKIP_NPM_CI=1               Skip npm ci while rebuilding the frontend.
#   LNARC_GOSUMDB=sum.golang.org      Go checksum database.
set -euo pipefail

cd "$(cd "$(dirname "$0")" && pwd)"

info() { printf '\033[36m[*]\033[0m %s\n' "$*"; }
ok() { printf '\033[32m[+]\033[0m %s\n' "$*"; }
warn() { printf '\033[33m[!]\033[0m %s\n' "$*" >&2; }
die() { printf '\033[31m[x]\033[0m %s\n' "$*" >&2; exit 1; }

usage() {
  cat <<'EOF'
Usage:
  ./build.sh                         Build for the current OS and architecture
  ./build.sh --target linux/amd64   Build for a specific target
  ./build.sh --release               Build and package all supported targets

Options:
  --release              Build supported Linux, macOS, and Windows amd64/arm64 targets and create zip archives
  --target OS/ARCH       Set a single target, such as windows/amd64
  --upx                  Require UPX binary compression (may affect compatibility with some Linux environments)
  --no-compress          Use Go linker stripping and zip compression without UPX
  --help                 Show help

Override the target list with LNARC_TARGETS, for example:
  LNARC_TARGETS=linux/amd64,windows/amd64 ./build.sh --release
EOF
}

RELEASE_TARGETS_DEFAULT="linux/amd64,linux/arm64,darwin/amd64,darwin/arm64,windows/amd64"
LNARC_RELEASE="${LNARC_RELEASE:-0}"
LNARC_COMPRESS="${LNARC_COMPRESS:-off}"
LNARC_PACKAGE="${LNARC_PACKAGE:-0}"

while [ "$#" -gt 0 ]; do
  case "$1" in
    --release)
      LNARC_RELEASE=1
      LNARC_PACKAGE=1
      shift
      ;;
    --target)
      [ "$#" -ge 2 ] || die "--target requires an OS/ARCH argument"
      target_arg="$2"
      case "$target_arg" in
        */*)
          LNARC_TARGET_OS="${target_arg%%/*}"
          LNARC_TARGET_ARCH="${target_arg##*/}"
          LNARC_TARGETS="$target_arg"
          ;;
        *) die "Target must be OS/ARCH, such as linux/amd64" ;;
      esac
      shift 2
      ;;
    --no-compress)
      LNARC_COMPRESS=0
      shift
      ;;
    --upx)
      LNARC_COMPRESS=required
      shift
      ;;
    --help|-h)
      usage
      exit 0
      ;;
    *) die "Unknown argument: $1 (use --help for usage)" ;;
  esac
done

command -v go >/dev/null 2>&1 || die "Go not found (this project requires Go 1.26 or later)"

LNARC_GOSUMDB="${LNARC_GOSUMDB:-sum.golang.org}"
if [ -z "${LNARC_BUILD_VERSION:-}" ]; then
  if command -v git >/dev/null 2>&1 && git rev-parse --is-inside-work-tree >/dev/null 2>&1; then
    LNARC_BUILD_VERSION="$(git describe --tags --always --dirty)"
  else
    LNARC_BUILD_VERSION="dev"
  fi
fi
# Release tags are commonly passed as v0.3.3; keep the binary version consistent.
LNARC_BUILD_VERSION="${LNARC_BUILD_VERSION#v}"
LNARC_OUTPUT_DIR="${LNARC_OUTPUT_DIR:-dist}"
LNARC_PACKAGE_DIR="${LNARC_PACKAGE_DIR:-$LNARC_OUTPUT_DIR}"
LNARC_UPX_ARGS="${LNARC_UPX_ARGS:---best --lzma}"

if [ "${LNARC_RELEASE}" = "1" ]; then
  LNARC_TARGETS="${LNARC_TARGETS:-$RELEASE_TARGETS_DEFAULT}"
else
  LNARC_TARGET_OS="${LNARC_TARGET_OS:-$(GOSUMDB="$LNARC_GOSUMDB" go env GOOS)}"
  LNARC_TARGET_ARCH="${LNARC_TARGET_ARCH:-$(GOSUMDB="$LNARC_GOSUMDB" go env GOARCH)}"
  LNARC_TARGETS="${LNARC_TARGETS:-${LNARC_TARGET_OS}/${LNARC_TARGET_ARCH}}"
fi

if [ "${LNARC_SKIP_FRONTEND:-0}" = "1" ]; then
  [ -d server/webui/dist ] || die "LNARC_SKIP_FRONTEND=1 but server/webui/dist does not exist"
else
  command -v npm >/dev/null 2>&1 || die "npm not found (the static frontend build requires Node.js/npm)"
  command -v rsync >/dev/null 2>&1 || die "rsync not found"
  info "Building static frontend assets"
  if [ "${LNARC_SKIP_NPM_CI:-0}" != "1" ]; then
    (cd web && npm ci)
  fi
  (cd web && npm run build:static)
  info "Syncing frontend assets to server/webui/dist"
  mkdir -p server/webui/dist
  rsync -a --delete web/out/ server/webui/dist/
fi

compress_binary() {
  binary="$1"
  goos="$2"
  case "$LNARC_COMPRESS" in
    0|off|false|none)
      info "Skipping UPX: $binary"
      return 0
      ;;
    auto|required|true|1) ;;
    *) die "LNARC_COMPRESS must be off, auto, or required" ;;
  esac

  if ! command -v upx >/dev/null 2>&1; then
    if [ "$LNARC_COMPRESS" = "required" ]; then
      die "LNARC_COMPRESS=required but upx was not found"
    fi
    warn "upx not found; keeping the linker-stripped binary: $binary"
    return 0
  fi

  before=$(wc -c < "$binary" | tr -d ' ')
  upx_args="$LNARC_UPX_ARGS"
  [ "$goos" = "darwin" ] && upx_args="$upx_args --force-macos"
  # shellcheck disable=SC2086
  if ! upx $upx_args -- "$binary"; then
    if [ "$LNARC_COMPRESS" = "required" ]; then
      die "UPX compression failed: $binary"
    fi
    warn "UPX does not support this target format; keeping the uncompressed binary: $binary"
    return 0
  fi
  after=$(wc -c < "$binary" | tr -d ' ')
  ok "UPX compression complete: $binary (${before} -> ${after} bytes)"
}

package_binary() {
  binary="$1"
  goos="$2"
  goarch="$3"
  package_name="ln-arc-${LNARC_BUILD_VERSION}-${goos}-${goarch}"
  package_root="${LNARC_PACKAGE_DIR}/${package_name}"
  archive="${LNARC_PACKAGE_DIR}/${package_name}.zip"

  command -v zip >/dev/null 2>&1 || die "Packaging requires zip"
  rm -rf "$package_root" "$archive"
  mkdir -p "$package_root"
  cp "$binary" "$package_root/"
  # The supervisor is the release entry point: one-click updates require it to restart the process.
  # Running ln-arc directly leaves it stopped after an update. Include only the target OS's script.
  if [ "$goos" = "windows" ]; then
    cp start.bat "$package_root/"
  else
    cp start.sh "$package_root/"
    chmod +x "$package_root/start.sh"
  fi
  cp -R skills "$package_root/"
  cp config.example.json "$package_root/"
  if [ -f README.md ]; then cp README.md "$package_root/"; fi
  (cd "$LNARC_PACKAGE_DIR" && zip -q -r -9 "$(basename "$archive")" "$(basename "$package_root")")
  rm -rf "$package_root"
  ok "Release archive: $archive"
}

build_target() {
  target="$1"
  case "$target" in
    */*) ;;
    *) die "Invalid target: $target (must be OS/ARCH)" ;;
  esac
  goos="${target%%/*}"
  goarch="${target##*/}"
  case "$goos" in
    linux|darwin|windows) ;;
    *) die "Unsupported OS: $goos (supported: linux, darwin, windows)" ;;
  esac

  binary_name="ln-arc"
  [ "$goos" = "windows" ] && binary_name="ln-arc.exe"
  if [ -n "${LNARC_OUTPUT:-}" ] && [ "$LNARC_RELEASE" != "1" ]; then
    output="$LNARC_OUTPUT"
  else
    output="${LNARC_OUTPUT_DIR}/ln-arc-${goos}-${goarch}/${binary_name}"
  fi
  mkdir -p "$(dirname "$output")"

  info "Building ${goos}/${goarch}, version ${LNARC_BUILD_VERSION}"
  GOSUMDB="$LNARC_GOSUMDB" \
  CGO_ENABLED=0 \
  GOOS="$goos" \
  GOARCH="$goarch" \
  go build \
    -tags embedui \
    -trimpath \
    -ldflags "-s -w -buildid= -X main.version=${LNARC_BUILD_VERSION}" \
    -o "$output" \
    ./cmd/ln-arc

  compress_binary "$output" "$goos"
  if command -v file >/dev/null 2>&1; then file "$output"; fi
  if [ "$LNARC_PACKAGE" = "1" ]; then package_binary "$output" "$goos" "$goarch"; fi
  ok "Build complete: $output"
}

write_checksums() {
  [ "$LNARC_PACKAGE" = "1" ] || return 0
  checksum_file="$LNARC_PACKAGE_DIR/SHA256SUMS"
  if command -v sha256sum >/dev/null 2>&1; then
    (cd "$LNARC_PACKAGE_DIR" && for archive in *.zip; do sha256sum "$archive"; done > "$(basename "$checksum_file")")
  elif command -v shasum >/dev/null 2>&1; then
    (cd "$LNARC_PACKAGE_DIR" && for archive in *.zip; do shasum -a 256 "$archive"; done > "$(basename "$checksum_file")")
  else
    warn "Neither sha256sum nor shasum found; skipping SHA256SUMS"
    return 0
  fi
  ok "Checksum file: $checksum_file"
}

mkdir -p "$LNARC_OUTPUT_DIR"
if [ "$LNARC_PACKAGE" = "1" ]; then mkdir -p "$LNARC_PACKAGE_DIR"; fi

old_ifs="$IFS"
IFS=','
read -r -a targets <<< "$LNARC_TARGETS"
IFS="$old_ifs"
[ "${#targets[@]}" -gt 0 ] || die "LNARC_TARGETS must not be empty"
for target in "${targets[@]}"; do
  target="${target//[[:space:]]/}"
  [ -n "$target" ] || continue
  build_target "$target"
done

if [ "$LNARC_PACKAGE" = "1" ]; then
  write_checksums
  info "Release packages created in: $LNARC_PACKAGE_DIR"
fi
