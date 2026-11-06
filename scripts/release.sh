#!/bin/sh
# Релиз VidGen Web: фронт + бинарники Win/Mac/Linux + архивы.
# Использование: ./scripts/release.sh 1.0.0
# Требуется: node 20+, go 1.23+, zip.
set -eu

VERSION="${1:?укажите версию: ./scripts/release.sh 1.0.0}"
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
DIST="$ROOT/dist/vidgen-web-$VERSION"
BIN="vidgen-web"

echo "== фронт =="
cd "$ROOT/web"
npm ci --no-audit --no-fund
npm run build:embed

echo "== бинарники =="
LDFLAGS="-s -w -X vidgen-web/internal/config.Version=$VERSION"
build() {
  os="$1"; arch="$2"; ext="$3"
  out="$DIST/$BIN-$os-$arch/$BIN$ext"
  mkdir -p "$(dirname "$out")"
  echo "-- $os/$arch"
  (cd "$ROOT" && CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" \
    go build -ldflags "$LDFLAGS" -o "$out" ./cmd/vidgen-web)
  cp "$ROOT/README-INSTALL.md" "$DIST/$BIN-$os-$arch/"
  cp "$ROOT/CHANGELOG.md" "$DIST/$BIN-$os-$arch/"
  (cd "$DIST" && zip -qr "$BIN-$VERSION-$os-$arch.zip" "$BIN-$os-$arch")
}

rm -rf "$DIST"
mkdir -p "$DIST"
build darwin arm64 ""
build darwin amd64 ""
build linux amd64 ""
build linux arm64 ""
build windows amd64 ".exe"

echo "== проверка версий =="
(cd "$ROOT" && go run -ldflags "-X vidgen-web/internal/config.Version=$VERSION" ./cmd/vidgen-web --help 2>&1 | head -3 || true)
ls -la "$DIST"/*.zip
echo "Готово: $DIST"
