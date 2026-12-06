#!/bin/sh
set -e

# Get bump type from argument (default: minor)
BUMP="${1:-minor}"

case "$BUMP" in
  patch|minor|major|rc) ;;
  *)
    echo "Usage: $0 [patch|minor|major|rc]" >&2
    exit 1
    ;;
esac

# Get latest semver tag, default to v0.0.0
# (rc tags are skipped: "1-rc" is not a number for the patch increment)
LATEST=$(git describe --tags --abbrev=0 --match 'v[0-9]*.[0-9]*.[0-9]*' --exclude '*-*' 2>/dev/null || echo "v0.0.0")

# Parse version components
VERSION="${LATEST#v}"
MAJOR=$(echo "$VERSION" | cut -d. -f1)
MINOR=$(echo "$VERSION" | cut -d. -f2)
PATCH=$(echo "$VERSION" | cut -d. -f3)

# Increment
case "$BUMP" in
  major) MAJOR=$((MAJOR + 1)); MINOR=0; PATCH=0 ;;
  minor) MINOR=$((MINOR + 1)); PATCH=0 ;;
  patch) PATCH=$((PATCH + 1)) ;;
  rc)    PATCH=$((PATCH + 1)) ;;
esac

if [ "$BUMP" = "rc" ]; then
  NEW_TAG="v${MAJOR}.${MINOR}.${PATCH}-rc"
else
  NEW_TAG="v${MAJOR}.${MINOR}.${PATCH}"
fi

git tag "$NEW_TAG"
git push origin "$NEW_TAG"

echo "$NEW_TAG"
