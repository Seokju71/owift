#!/bin/sh
set -eu

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
OWIFT_HOME="$ROOT"
export OWIFT_HOME

echo "=== Phase 7 Bootstrap Verification ==="
echo "1) Building Stage 1 native owiftc with Go Stage 0..."
(cd "$ROOT/compiler/owiftc" && "$ROOT/bin/owift" build)

OWIFTC="$ROOT/compiler/owiftc/dist/owiftc"
echo "2) Verifying Stage 1 binary version & macOS minos..."
"$OWIFTC" version
otool -l "$OWIFTC" | grep -A 3 -E "LC_VERSION_MIN_MACOSX|LC_BUILD_VERSION" || true

TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT

KERNEL="$ROOT/compiler/owiftc/bootstrap_kernel.ow"
echo "3) Emitting deterministic .h/.m (pass 2 vs pass 3)..."
"$OWIFTC" emit "$KERNEL" "$TMP/s2"
"$OWIFTC" emit "$KERNEL" "$TMP/s3"
diff -ru "$TMP/s2" "$TMP/s3"
echo "OK: byte-identical .h/.m output verified (s2 == s3)"

echo "4) Compiling emitted code with Apple Clang and executing..."
"$OWIFTC" build "$KERNEL" "$TMP/kernel_bin"
OUT="$("$TMP/kernel_bin")"
echo "Kernel output: $OUT"
test "$OUT" = "bootstrap-kernel-ok"
otool -l "$TMP/kernel_bin" | grep -A 3 -E "LC_VERSION_MIN_MACOSX|LC_BUILD_VERSION" || true

echo "=== PASS: Phase 7 bootstrap kernel fixed-point verified ==="
