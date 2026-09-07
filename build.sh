#!/bin/bash
set -e

APP_NAME="diskman"
BUILD_DIR="./dist"
INSTALL_DIR="$HOME/.local/bin"

mkdir -p "$BUILD_DIR" "$INSTALL_DIR"

GOOS=darwin GOARCH=arm64 go build -ldflags="-s -w" -o "$BUILD_DIR/${APP_NAME}-darwin-arm64" ./cmd/
GOOS=darwin GOARCH=amd64 go build -ldflags="-s -w" -o "$BUILD_DIR/${APP_NAME}-darwin-amd64" ./cmd/

echo "Build complete:"
ls -lh "$BUILD_DIR"/

LOCAL_OS="$(go env GOOS)"
LOCAL_ARCH="$(go env GOARCH)"
TMP_BIN=""

if [ "$LOCAL_OS" = "darwin" ]; then
  SRC="$BUILD_DIR/${APP_NAME}-darwin-${LOCAL_ARCH}"
else
  TMP_BIN="$(mktemp)"
  GOOS="$LOCAL_OS" GOARCH="$LOCAL_ARCH" go build -ldflags="-s -w" -o "$TMP_BIN" ./cmd/
  SRC="$TMP_BIN"
fi

rm -f "$INSTALL_DIR/${APP_NAME}"
cp "$SRC" "$INSTALL_DIR/${APP_NAME}"
[ -n "$TMP_BIN" ] && rm -f "$TMP_BIN"
echo ""
echo "Installed: $INSTALL_DIR/${APP_NAME} (from $SRC)"
