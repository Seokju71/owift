#!/bin/sh
set -eu

VERSION="${OWIFT_VERSION:-0.3.0}"
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
OUT_PKG="$ROOT/dist/owift-${VERSION}.pkg"

if ! command -v pkgbuild >/dev/null 2>&1; then
    echo "error: pkgbuild not found (macOS built-in tool required)" >&2
    exit 1
fi

echo "=== Building Owift v${VERSION} macOS Installer Package ==="
echo "1) Building bin/owift (Stage 0)..."
(cd "$ROOT" && make build)

echo "2) Building compiler/owiftc/owiftc (Stage 1 native, macOS 10.9+)..."
(cd "$ROOT/compiler/owiftc" && OWIFT_HOME="$ROOT" "$ROOT/bin/owift" build)

STAGE="$(mktemp -d)"
trap 'rm -rf "$STAGE"' EXIT

PKGROOT="$STAGE/root"
mkdir -p "$PKGROOT/usr/local/owift/bin"
mkdir -p "$PKGROOT/usr/local/owift/libs/core"
mkdir -p "$PKGROOT/usr/local/owift/libs/vendor"
mkdir -p "$PKGROOT/usr/local/owift/libs/user"
mkdir -p "$PKGROOT/usr/local/owift/editors"
mkdir -p "$PKGROOT/usr/local/owift/doc"
mkdir -p "$PKGROOT/etc/paths.d"

# Binaries
cp "$ROOT/bin/owift" "$PKGROOT/usr/local/owift/bin/owift"
cp "$ROOT/compiler/owiftc/dist/owiftc" "$PKGROOT/usr/local/owift/bin/owiftc"
chmod 755 "$PKGROOT/usr/local/owift/bin/owift" "$PKGROOT/usr/local/owift/bin/owiftc"

# Libraries (exclude build caches)
rsync -a --exclude '.owift-build' --exclude '.DS_Store' "$ROOT/libs/core/" "$PKGROOT/usr/local/owift/libs/core/"
rsync -a --exclude '.owift-build' --exclude '.DS_Store' "$ROOT/libs/vendor/" "$PKGROOT/usr/local/owift/libs/vendor/"
rsync -a --exclude '.owift-build' --exclude '.DS_Store' "$ROOT/libs/user/" "$PKGROOT/usr/local/owift/libs/user/"

# Editor extensions (VS Code .vsix & TextMate bundle)
if [ -f "$ROOT/editors/owift-${VERSION}.vsix" ]; then
    cp "$ROOT/editors/owift-${VERSION}.vsix" "$PKGROOT/usr/local/owift/editors/"
fi
if [ -d "$ROOT/editors/Owift.tmbundle" ]; then
    rsync -a --exclude '.DS_Store' "$ROOT/editors/Owift.tmbundle" "$PKGROOT/usr/local/owift/editors/"
fi

# Documentation (manual, AI spec, roadmap, improvements, archive)
if [ -d "$ROOT/doc" ]; then
    rsync -a --exclude '.DS_Store' "$ROOT/doc/" "$PKGROOT/usr/local/owift/doc/"
fi

# Automatic PATH registration for all shells (macOS 10.9+)
echo "/usr/local/owift/bin" > "$PKGROOT/etc/paths.d/owift"

mkdir -p "$ROOT/dist"
echo "3) Packaging into $OUT_PKG..."
pkgbuild \
    --root "$PKGROOT" \
    --identifier com.owift.cli \
    --version "$VERSION" \
    --install-location / \
    "$OUT_PKG"

echo "=== Built: $OUT_PKG ==="
ls -lh "$OUT_PKG"
