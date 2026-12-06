#!/bin/sh
set -e

cd "$(dirname "$0")"

VERSION="$1"
POSTHOG_KEY="$2"

LDFLAGS=""
if [ -n "$VERSION" ]; then
  LDFLAGS="$LDFLAGS -X main.Version=$VERSION"
fi
if [ -n "$POSTHOG_KEY" ]; then
  LDFLAGS="$LDFLAGS -X main.PostHogAPIKey=$POSTHOG_KEY"
fi

# The asset update rewrites tracked files in build/ and creates build/ios.
# Put them back after the build so running this script leaves the tree clean.
restore_build_assets() {
  for file in $(git diff --name-only -- build); do
    git checkout -- "$file"
  done
  rm -rf build/ios
}

if [ -n "$VERSION" ]; then
  if [ -n "$(git status --porcelain --untracked-files=no -- build)" ]; then
    echo "error: build/ has uncommitted changes; commit or stash them first" >&2
    exit 1
  fi
  trap restore_build_assets EXIT
  (cd build && wails3 update build-assets -name contrails -binaryname contrails -config config.yml -dir . -productversion "$VERSION")
fi

# Ubuntu 24.04+ needs the gtk3 tag for libwebkit2gtk-4.1.
. build/linux/ci-deps.sh
wails3 task linux:build EXTRA_TAGS="$LINUX_APP_TAGS" EXTRA_LDFLAGS="$LDFLAGS"

echo "Build complete: bin/contrails"
