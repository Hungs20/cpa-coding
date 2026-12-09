#!/usr/bin/env bash
set -euo pipefail

PLUGIN_NAME="cpa-coding"
VERSION="${VERSION:-0.1.0}"
OS_NAME="$(uname -s)"

case "${OS_NAME}" in
    Darwin*) EXT="dylib" ;;
    MINGW*|MSYS*|CYGWIN*) EXT="dll" ;;
    *) EXT="so" ;;
esac

echo "==> Step 1: Building Web Frontend (single-file HTML)..."
cd web
if [ ! -d node_modules ]; then
    npm install
fi
npx tsc --noEmit
npm run build
cd ..

echo "==> Step 2: Compiling CGO Shared Library (${PLUGIN_NAME}.${EXT})..."
CGO_ENABLED=1 go build -buildmode=c-shared \
    -ldflags="-s -w -X cpadashboard/internal/v8plugin.Version=${VERSION}" \
    -o "${PLUGIN_NAME}.${EXT}" .
rm -f "${PLUGIN_NAME}.h"

echo "==> Build successful: ${PLUGIN_NAME}.${EXT} ($(du -h "${PLUGIN_NAME}.${EXT}" | cut -f1))"
