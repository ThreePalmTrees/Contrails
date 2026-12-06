#!/usr/bin/env bash
# Builds macOS, Windows and Linux the way the release job does, into a
# temporary folder, so code that does not build is stopped before a push.
# Linux is built without cgo (purego), so it also checks that the release job
# installs every native library the Linux app and the wails3 CLI link against.
set -euo pipefail
cd "$(dirname "$0")/.."
. build/linux/ci-deps.sh

OUT="$(mktemp -d)"
trap 'rm -rf "$OUT"' EXIT

# Prints the pkg-config modules that the cgo files of a package and its
# dependencies require on Linux. $1: build tags, $2: package.
linux_pkgconfig_modules() {
  GOOS=linux GOARCH=amd64 CGO_ENABLED=1 go list -tags "$1" -deps \
    -f '{{$d := .Dir}}{{range .CgoFiles}}{{$d}}/{{.}}{{"\n"}}{{end}}' "$2" |
    xargs grep -h '^#cgo .*pkg-config:' |
    awk '{
      split($0, parts, "pkg-config:")
      n = split(parts[1], cond, " ")
      c = (n >= 2) ? cond[2] : ""
      if (c != "" && (c !~ /linux/ || c ~ /!linux/)) next
      m = split(parts[2], mods, " ")
      for (i = 1; i <= m; i++) if (mods[i] !~ /^-/) print mods[i]
    }' | sort -u
}

check_modules() { # $1: what, rest: modules
  local what="$1" missing=""
  shift
  for mod in "$@"; do
    case " $CI_PKGCONFIG_MODULES " in
      *" $mod "*) ;;
      *) missing="$missing $mod" ;;
    esac
  done
  if [ -n "$missing" ]; then
    echo "error: $what needs pkg-config modules the release job does not install:$missing" >&2
    echo "Add their packages to build/linux/ci-deps.sh." >&2
    exit 1
  fi
}

echo "==> Linux libraries"
check_modules "the Linux app" $(linux_pkgconfig_modules "production,$LINUX_APP_TAGS" .)
WAILS_DIR="$(go mod download -json "github.com/wailsapp/wails/v3@$CI_WAILS3_VERSION" |
  sed -n 's/^[[:space:]]*"Dir": "\(.*\)",$/\1/p')"
check_modules "the wails3 CLI" $(cd "$WAILS_DIR" && GOFLAGS=-mod=mod linux_pkgconfig_modules "$CI_WAILS3_TAGS" ./cmd/wails3)

echo "==> macOS"
wails3 task darwin:package:universal BIN_DIR="$OUT/macos"
echo "==> Windows"
wails3 task windows:build BIN_DIR="$OUT/windows"
echo "==> Linux"
wails3 task linux:build EXTRA_TAGS="$LINUX_APP_TAGS,purego" BIN_DIR="$OUT/linux"

for f in macos/contrails.app/Contents/MacOS/contrails windows/contrails.exe linux/contrails; do
  test -s "$OUT/$f" || { echo "error: $f was not built" >&2; exit 1; }
done
echo "All three builds passed."
