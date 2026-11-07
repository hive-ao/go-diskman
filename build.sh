#!/bin/bash
set -e

APP_NAME="diskman"
BUILD_DIR="./dist"
INSTALL_DIR="$HOME/.local/bin"

mkdir -p "$BUILD_DIR" "$INSTALL_DIR"

GOOS=darwin GOARCH=arm64 go build -ldflags="-s -w" -o "$BUILD_DIR/${APP_NAME}-darwin-arm64" ./cmd/
GOOS=darwin GOARCH=amd64 go build -ldflags="-s -w" -o "$BUILD_DIR/${APP_NAME}-darwin-amd64" ./cmd/
GOOS=linux GOARCH=amd64 go build -ldflags="-s -w" -o "$BUILD_DIR/${APP_NAME}-linux-amd64" ./cmd/
GOOS=linux GOARCH=arm64 go build -ldflags="-s -w" -o "$BUILD_DIR/${APP_NAME}-linux-arm64" ./cmd/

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

# Skill 활성화: 저장소의 skills/<앱>을 ~/.claude/skills/<앱>에 심볼릭 링크로 연결한다.
# 이미 같은 링크면 건너뛰고, 다른 것이 있으면 덮어쓰지 않고 경고만 한다.
SKILL_SRC="$(cd "$(dirname "$0")" && pwd -P)/skills/${APP_NAME}"
SKILL_LINK="$HOME/.claude/skills/${APP_NAME}"
if [ -d "$SKILL_SRC" ] && [ -d "$HOME/.claude" ]; then
  mkdir -p "$HOME/.claude/skills"
  if [ -L "$SKILL_LINK" ] && [ "$(cd "$SKILL_LINK" 2>/dev/null && pwd -P)" = "$SKILL_SRC" ]; then
    echo "Skill: already linked ($SKILL_LINK)"
  elif [ -e "$SKILL_LINK" ] || [ -L "$SKILL_LINK" ]; then
    echo "Skill: $SKILL_LINK already exists and is not this repo's skill — not overwritten" >&2
  else
    ln -s "$SKILL_SRC" "$SKILL_LINK"
    echo "Skill: linked $SKILL_LINK -> $SKILL_SRC"
  fi
fi
