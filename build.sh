#!/usr/bin/env bash
set -euo pipefail

APP_NAME="UniversalPrinterServer"
ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
DIST_DIR="${ROOT_DIR}/dist"

DEFAULT_VER="v$(python3 -c 'import json; print(json.load(open("version.json"))["version"])' 2>/dev/null || echo '1.0.1')"
VERSION="${1:-$DEFAULT_VER}"

export PATH="${HOME}/.local/go/bin:/usr/local/go/bin:${PATH}"

if ! command -v go >/dev/null 2>&1; then
  echo "Error: Go (golang) tidak ditemukan di PATH." >&2
  exit 1
fi

echo "==> Building ${APP_NAME} ${VERSION} (Windows amd64, pure Go, GUI/Tray mode)..."
rm -rf "${DIST_DIR}/win-stage"
mkdir -p "${DIST_DIR}/win-stage/logs"

CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build \
  -trimpath \
  -ldflags="-s -w -H=windowsgui" \
  -o "${DIST_DIR}/win-stage/${APP_NAME}.exe" \
  ./cmd/universalprinterserver

cp "${ROOT_DIR}/config.json" "${DIST_DIR}/win-stage/"
cp "${ROOT_DIR}/config.local.example.json" "${DIST_DIR}/win-stage/"
cp "${ROOT_DIR}/version.json" "${DIST_DIR}/win-stage/"
cp "${ROOT_DIR}/CHANGELOG.md" "${DIST_DIR}/win-stage/"
cp "${ROOT_DIR}/README.md" "${DIST_DIR}/win-stage/"
touch "${DIST_DIR}/win-stage/logs/.gitkeep"

ZIP_PATH="${DIST_DIR}/${APP_NAME}-${VERSION}-windows-amd64.zip"
rm -f "${ZIP_PATH}"
(
  cd "${DIST_DIR}/win-stage"
  zip -r -q "${ZIP_PATH}" .
)
cp "${DIST_DIR}/win-stage/${APP_NAME}.exe" "${DIST_DIR}/${APP_NAME}.exe"
rm -rf "${DIST_DIR}/win-stage"

echo "==> Selesai!"
echo "    Binary : ${DIST_DIR}/${APP_NAME}.exe"
echo "    Paket  : ${ZIP_PATH}"
ls -lh "${DIST_DIR}/${APP_NAME}.exe" "${ZIP_PATH}"
