#!/usr/bin/env bash
set -euo pipefail

APP_NAME="UniversalPrinterServer"
ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
DIST_DIR="${ROOT_DIR}/dist"
PAYLOAD_DIR="${ROOT_DIR}/cmd/setup/payload"

DEFAULT_VER="v$(python3 -c 'import json; print(json.load(open("version.json"))["version"])' 2>/dev/null || echo '1.0.5')"
VERSION="${1:-$DEFAULT_VER}"

export PATH="${HOME}/.local/go/bin:/usr/local/go/bin:${PATH}"

if ! command -v go >/dev/null 2>&1; then
  echo "Error: Go (golang) tidak ditemukan di PATH." >&2
  exit 1
fi

echo "==> [1/4] Building ${APP_NAME}.exe ${VERSION} (Windows amd64, pure Go, GUI/Tray mode)..."
rm -rf "${DIST_DIR}/win-stage"
mkdir -p "${DIST_DIR}/win-stage/logs" "${PAYLOAD_DIR}"

CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build \
  -trimpath \
  -ldflags="-s -w -H=windowsgui" \
  -o "${DIST_DIR}/${APP_NAME}.exe" \
  ./cmd/universalprinterserver

echo "==> [2/4] Updating exe_sha256 in version.json & packaging ZIP..."
EXE_SHA256="$(sha256sum "${DIST_DIR}/${APP_NAME}.exe" | awk '{print $1}')"
python3 - "${ROOT_DIR}/version.json" "${EXE_SHA256}" <<'PY'
import json, sys
path, sha = sys.argv[1], sys.argv[2]
with open(path, "r", encoding="utf-8") as f:
    data = json.load(f)
data["exe_sha256"] = sha
with open(path, "w", encoding="utf-8") as f:
    json.dump(data, f, indent=2, ensure_ascii=False)
    f.write("\n")
PY
echo "    SHA-256 : ${EXE_SHA256}"

cp "${DIST_DIR}/${APP_NAME}.exe" "${DIST_DIR}/win-stage/${APP_NAME}.exe"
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

echo "==> [3/4] Compressing payload & building ${APP_NAME}-Setup.exe (Hybrid Online/Offline GUI Installer)..."
gzip -9 -c "${DIST_DIR}/${APP_NAME}.exe" > "${PAYLOAD_DIR}/${APP_NAME}.exe.gz"
cp "${ROOT_DIR}/config.json" "${PAYLOAD_DIR}/config.json"

CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build \
  -tags setupinstaller \
  -trimpath \
  -ldflags="-s -w -H=windowsgui" \
  -o "${DIST_DIR}/${APP_NAME}-Setup.exe" \
  ./cmd/setup

echo "==> [4/4] Cleaning temporary staging files..."
rm -rf "${DIST_DIR}/win-stage" "${PAYLOAD_DIR}/${APP_NAME}.exe.gz" "${PAYLOAD_DIR}/config.json"

echo "==> Selesai!"
echo "    Installer : ${DIST_DIR}/${APP_NAME}-Setup.exe"
echo "    Portable  : ${DIST_DIR}/${APP_NAME}.exe"
echo "    Paket ZIP : ${ZIP_PATH}"
ls -lh "${DIST_DIR}/${APP_NAME}-Setup.exe" "${DIST_DIR}/${APP_NAME}.exe" "${ZIP_PATH}"
