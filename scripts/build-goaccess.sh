#!/usr/bin/env bash
# build-goaccess.sh — a static linux/arm64 GoAccess for photon, built on the Mac.
#
#   scripts/build-goaccess.sh [OUT]     (default OUT: bin/goaccess-linux-arm64)
#
# photon runs Amazon Linux 2023, which doesn't package GoAccess, and holds
# deployments only, with no toolchains. So this cross-compiles GoAccess and a
# static ncursesw against musl with `zig cc`. The result has no dynamic
# dependencies. It leaves out GeoIP and OpenSSL; Visitors only writes HTML.
#
# Needs zig, curl, shasum, make. Sources are checked against pinned SHA-256s.
set -euo pipefail

GOACCESS_VERSION=1.12
GOACCESS_SHA256=3aef5f6d5061decc6fc4946339b3a61b170bd256f80b4e861194b095df83ec86
NCURSES_VERSION=6.6
NCURSES_SHA256=355b4cbbed880b0381a04c46617b7656e362585d52e9cf84a67e2009b749ff11
TARGET=aarch64-linux-musl
HOST=aarch64-linux-musl

ROOT=$(cd "$(dirname "$0")/.." && pwd)
OUT=${1:-$ROOT/bin/goaccess-linux-arm64}
WORK=${WORK:-$ROOT/tmp/goaccess-build}
PREFIX=$WORK/sysroot
JOBS=$(sysctl -n hw.ncpu 2>/dev/null || nproc)

command -v zig >/dev/null || { echo "zig not found (brew install zig)" >&2; exit 1; }
mkdir -p "$WORK/src" "$PREFIX" "$(dirname "$OUT")"

# zig cc as a cross compiler. Wrapper scripts, because autoconf wants CC to be
# one word it can also find in PATH.
mkdir -p "$WORK/cc"
for tool in cc:cc c++:c++ ar:ar ranlib:ranlib; do
  name=${tool%%:*} sub=${tool##*:}
  case $sub in
    cc|c++) printf '#!/bin/sh\nexec zig %s -target %s "$@"\n' "$sub" "$TARGET" ;;
    *)      printf '#!/bin/sh\nexec zig %s "$@"\n' "$sub" ;;
  esac > "$WORK/cc/$HOST-$name"
  chmod +x "$WORK/cc/$HOST-$name"
done
export PATH="$WORK/cc:$PATH"
export CC=$HOST-cc CXX=$HOST-c++ AR=$HOST-ar RANLIB=$HOST-ranlib

fetch() { # url sha256 file
  local url=$1 sum=$2 file=$WORK/src/$3
  if [[ ! -f $file ]]; then curl -fsSL -o "$file.part" "$url" && mv "$file.part" "$file"; fi
  echo "$sum  $file" | shasum -a 256 -c - >/dev/null || { echo "checksum mismatch: $file" >&2; rm -f "$file"; exit 1; }
}

fetch "https://invisible-mirror.net/archives/ncurses/ncurses-$NCURSES_VERSION.tar.gz" "$NCURSES_SHA256" "ncurses-$NCURSES_VERSION.tar.gz"
fetch "https://tar.goaccess.io/goaccess-$GOACCESS_VERSION.tar.gz" "$GOACCESS_SHA256" "goaccess-$GOACCESS_VERSION.tar.gz"

# ncursesw, static. The compiled-in terminfo path matches AL2023's.
if [[ ! -f $PREFIX/lib/libncursesw.a ]]; then
  rm -rf "$WORK/ncurses-$NCURSES_VERSION"
  tar -xzf "$WORK/src/ncurses-$NCURSES_VERSION.tar.gz" -C "$WORK"
  (cd "$WORK/ncurses-$NCURSES_VERSION" &&
    ./configure --host="$HOST" --build="$(./config.guess)" --prefix="$PREFIX" \
      --enable-widec --without-shared --without-debug --without-ada --without-cxx \
      --without-cxx-binding --without-manpages --without-progs --without-tests \
      --disable-stripping --with-default-terminfo-dir=/usr/share/terminfo \
      --with-terminfo-dirs=/etc/terminfo:/usr/share/terminfo:/lib/terminfo \
      BUILD_CC=cc >/dev/null &&
    make -j"$JOBS" >/dev/null && make install.libs install.includes >/dev/null)
fi

rm -rf "$WORK/goaccess-$GOACCESS_VERSION"
tar -xzf "$WORK/src/goaccess-$GOACCESS_VERSION.tar.gz" -C "$WORK"
(cd "$WORK/goaccess-$GOACCESS_VERSION" &&
  ./configure --host="$HOST" --build="$(./config.guess 2>/dev/null || echo aarch64-apple-darwin)" \
    --enable-utf8 --disable-geoip --without-openssl \
    CPPFLAGS="-I$PREFIX/include -I$PREFIX/include/ncursesw" \
    CFLAGS="-O2 -Wno-date-time" \
    LDFLAGS="-L$PREFIX/lib -static -s" LIBS="-lncursesw" >/dev/null &&
  # bin2c embeds the HTML report's assets at build time, so it must run here:
  # build it for the Mac, and make keeps it because it's newer than its source.
  /usr/bin/cc -O2 -o bin2c src/bin2c.c &&
  make -j"$JOBS" >/dev/null)

cp "$WORK/goaccess-$GOACCESS_VERSION/goaccess" "$OUT"
echo "$OUT (GoAccess $GOACCESS_VERSION, $TARGET, static)"
file "$OUT" 2>/dev/null || true
