#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
CLANG="${CLANG:-/usr/bin/clang}"
BUILD_DIR="$(mktemp -d /tmp/owift-spikes.XXXXXX)"
trap 'rm -rf "$BUILD_DIR"' EXIT

COMMON_FLAGS=(-fobjc-arc -mmacosx-version-min=10.9 -Wall -Wextra -Werror)

echo "==> Compiler: $CLANG"
"$CLANG" --version | head -n 2

echo ""
echo "==> [T-spike 1] ARC __strong tuple C struct return + dealloc + ASan + leaks"
"$CLANG" "${COMMON_FLAGS[@]}" -framework Foundation \
    "$SCRIPT_DIR/tuple_arc.m" -o "$BUILD_DIR/tuple_arc"
"$BUILD_DIR/tuple_arc"

"$CLANG" "${COMMON_FLAGS[@]}" -fsanitize=address -g -framework Foundation \
    "$SCRIPT_DIR/tuple_arc.m" -o "$BUILD_DIR/tuple_arc_asan"
"$BUILD_DIR/tuple_arc_asan"

if command -v leaks >/dev/null 2>&1; then
    leaks --atExit -- "$BUILD_DIR/tuple_arc" >/dev/null
    echo "    leaks check: 0 leaks confirmed"
fi

echo ""
echo "==> [T-spike 2] 100% pure POD object struct + external C methods + value-copy closure + memcpy"
"$CLANG" "${COMMON_FLAGS[@]}" -framework Foundation \
    "$SCRIPT_DIR/object_pod.m" -o "$BUILD_DIR/object_pod"
"$BUILD_DIR/object_pod"

echo ""
echo "==> [T-spike 3] @noarc pure C DSP + extern C / @cFn + nm ARC/ObjC symbol check"
"$CLANG" "${COMMON_FLAGS[@]}" -O2 -c \
    "$SCRIPT_DIR/noarc_dsp.m" -o "$BUILD_DIR/noarc_dsp.o"

FORBIDDEN_SYMBOLS="$(nm "$BUILD_DIR/noarc_dsp.o" | grep -E 'objc_retain|objc_release|objc_msgSend|objc_autoreleasePool' || true)"
if [[ -n "$FORBIDDEN_SYMBOLS" ]]; then
    echo "ERROR: Forbidden Objective-C / ARC symbols found in noarc_dsp.o:"
    echo "$FORBIDDEN_SYMBOLS"
    exit 1
fi
echo "    nm check: 0 ARC/Obj-C runtime symbols confirmed"
nm "$BUILD_DIR/noarc_dsp.o"

"$CLANG" "${COMMON_FLAGS[@]}" -O2 -DOWIFT_SPIKE3_MAIN -framework Foundation \
    "$SCRIPT_DIR/noarc_dsp.m" -o "$BUILD_DIR/noarc_dsp"
"$BUILD_DIR/noarc_dsp"

echo ""
echo "All Stage 0 spikes (T-spike 1~3) PASSED."
