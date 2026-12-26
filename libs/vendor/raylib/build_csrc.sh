#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "$0")" && pwd)"
CSRC="$ROOT/csrc"
OUT_OBJ="$ROOT/.csrc-build"
OUT_LIB="$ROOT/lib"
MIN_MACOS="${OWIFT_MACOS_MIN:-10.9}"
ARCH="${OWIFT_ARCH:-x86_64}"

mkdir -p "$OUT_OBJ" "$OUT_LIB"

CFLAGS=(
  -O2
  -arch "$ARCH"
  -mmacosx-version-min="$MIN_MACOS"
  -DPLATFORM_DESKTOP
  -DGRAPHICS_API_OPENGL_33
  -D_GLFW_COCOA
  -Wno-deprecated-declarations
  -I"$CSRC"
  -I"$CSRC/external/glfw/include"
)

SRCS=(rcore.c rshapes.c rtextures.c rtext.c rmodels.c utils.c raudio.c)
OBJS=()

for f in "${SRCS[@]}"; do
  obj="$OUT_OBJ/${f%.c}.o"
  echo "Compiling $f..."
  clang "${CFLAGS[@]}" -c "$CSRC/$f" -o "$obj"
  OBJS+=("$obj")
done

echo "Compiling rglfw.c (Objective-C / Cocoa)..."
clang "${CFLAGS[@]}" -x objective-c -c "$CSRC/rglfw.c" -o "$OUT_OBJ/rglfw.o"
OBJS+=("$OUT_OBJ/rglfw.o")

echo "Archiving $OUT_LIB/libraylib.a..."
rm -f "$OUT_LIB/libraylib.a"
ar rcs "$OUT_LIB/libraylib.a" "${OBJS[@]}"
echo "Built: $OUT_LIB/libraylib.a"
