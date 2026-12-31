#!/bin/sh
# Build LibreDWG dwg2dxf (GPL-3.0) for DWG upload conversion.
# Failure is non-fatal: the app then asks users to upload DXF instead.
set -u
ROOT=$(pwd)
if [ -x ./dwg2dxf ]; then exit 0; fi
cd /tmp || exit 0
curl -sL -o libredwg.tar.gz https://ftp.gnu.org/gnu/libredwg/libredwg-0.13.3.tar.gz || exit 0
tar xzf libredwg.tar.gz || exit 0
cd libredwg-0.13.3 || exit 0
CFLAGS="-O0" ./configure --disable-bindings --disable-shared >/dev/null 2>&1 || exit 0
make -j4 >/dev/null 2>&1 || true
if [ -x programs/dwg2dxf ]; then
  cp programs/dwg2dxf "$ROOT/dwg2dxf" && chmod +x "$ROOT/dwg2dxf"
fi
exit 0
