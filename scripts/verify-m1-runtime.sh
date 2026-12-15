#!/bin/bash
# M1 gate: verify one installed Intel macOS runtime or a system Java.
# Run on the target Intel Mac (macOS 12.4). This script does not download.
set -euo pipefail

SUPPORT="${HOME}/Library/Application Support/MC-Launcher"
if [ ! -d "$SUPPORT" ] && [ -d "${HOME}/Library/Application Support/mcl-wails" ]; then
  SUPPORT="${HOME}/Library/Application Support/mcl-wails"
fi
ROOT="${SUPPORT}/runtimes"
COMPONENT="jre-legacy"
ARCH="x86_64"
PLATFORM=""
MAJOR="8"
JAVA=""
SYMLINKS=""
ENTRIES=""

usage() {
  cat <<'EOF'
Usage:
  scripts/verify-m1-runtime.sh [options]

Managed runtime (default):
  --root DIR          runtimes root (default: ~/Library/Application Support/MC-Launcher/runtimes; legacy mcl-wails fallback)
  --component NAME    e.g. jre-legacy, java-runtime-gamma, java-runtime-delta
  --arch ARCH         x86_64 (default) or arm64
  --platform NAME     override macos-x86_64 / macos-arm64
  --major N           expected Java major (8, 17, 21, 25)
  --symlinks N        expected symlink count (default: read index.json when possible)
  --entries N         expected entry count (default: read index.json when possible)

System Java fallback:
  --java PATH         verify a system Java instead of a managed runtime
  --major N           expected Java major

Examples:
  scripts/verify-m1-runtime.sh --component jre-legacy --major 8
  scripts/verify-m1-runtime.sh --arch arm64 --component java-runtime-gamma --major 17
  scripts/verify-m1-runtime.sh --java "$HOME/mcjava/jdk-8u514-b01-jre/Contents/Home/bin/java" --major 8
EOF
}

while [ "$#" -gt 0 ]; do
  case "$1" in
    --root) ROOT="$2"; shift 2 ;;
    --component) COMPONENT="$2"; shift 2 ;;
    --arch) ARCH="$2"; shift 2 ;;
    --platform) PLATFORM="$2"; shift 2 ;;
    --major) MAJOR="$2"; shift 2 ;;
    --symlinks) SYMLINKS="$2"; shift 2 ;;
    --entries) ENTRIES="$2"; shift 2 ;;
    --java) JAVA="$2"; shift 2 ;;
    -h|--help) usage; exit 0 ;;
    *) echo "unknown option: $1" >&2; usage >&2; exit 2 ;;
  esac
done

fail() {
  echo "FAIL: $*" >&2
  exit 1
}

if [ -z "$PLATFORM" ]; then
  case "$ARCH" in
    arm64) PLATFORM="macos-arm64" ;;
    x86_64|amd64) ARCH="x86_64"; PLATFORM="macos-x86_64" ;;
    *) fail "unsupported arch: $ARCH" ;;
  esac
fi

if [ -z "$JAVA" ]; then
  RT_DIR="$ROOT/$COMPONENT/$PLATFORM"
  JAVA="$RT_DIR/jre.bundle/Contents/Home/bin/java"
  [ -d "$RT_DIR" ] || fail "runtime directory not found: $RT_DIR"
  [ -x "$JAVA" ] || fail "java is missing or not executable: $JAVA"
  [ -d "$RT_DIR/jre.bundle/Contents/Home/legal" ] || fail "legal/ directory missing: $RT_DIR/jre.bundle/Contents/Home/legal"
else
  RT_DIR=""
  [ -x "$JAVA" ] || fail "java is missing or not executable: $JAVA"
fi

FILE_OUT="$(file "$JAVA")"
echo "java: $JAVA"
echo "file: $FILE_OUT"
case "$FILE_OUT" in
  *"$ARCH"*) ;;
  *) fail "java is not $ARCH" ;;
esac

VERSION_OUT="$("$JAVA" -version 2>&1)"
echo "version:"
printf '%s\n' "$VERSION_OUT"
VERSION_LINE="$(printf '%s\n' "$VERSION_OUT" | sed -n 's/.*version "\([^"]*\)".*/\1/p' | head -n 1)"
[ -n "$VERSION_LINE" ] || fail "cannot parse java version"
case "$VERSION_LINE" in
  1.*) ACTUAL_MAJOR="$(printf '%s' "$VERSION_LINE" | cut -d. -f2)" ;;
  *) ACTUAL_MAJOR="${VERSION_LINE%%.*}" ;;
esac
[ "$ACTUAL_MAJOR" = "$MAJOR" ] || fail "Java major is $ACTUAL_MAJOR, want $MAJOR"

if [ -n "$RT_DIR" ]; then
  ACTUAL_SYMLINKS="$(find "$RT_DIR" -type l | wc -l | tr -d ' ')"
  ACTUAL_ENTRIES="$(find "$RT_DIR" -mindepth 1 | wc -l | tr -d ' ')"
  echo "symlinks: $ACTUAL_SYMLINKS"
  echo "entries:  $ACTUAL_ENTRIES"

  IDX_SYMLINKS=""
  IDX_ENTRIES=""
  if [ -f "$ROOT/index.json" ] && [ -x /usr/bin/python3 ]; then
    IDX_OUT="$(/usr/bin/python3 - "$ROOT/index.json" "$COMPONENT" "$PLATFORM" <<'PY' 2>/dev/null || true
import json
import sys
with open(sys.argv[1], "r", encoding="utf-8") as fh:
    index = json.load(fh)
for item in index.get("runtimes", []):
    if item.get("component") == sys.argv[2] and item.get("platform") == sys.argv[3]:
        print(item.get("symlinkCount", 0), item.get("entries", 0))
        break
PY
)"
    if [ -n "$IDX_OUT" ]; then
      set -- $IDX_OUT
      IDX_SYMLINKS="$1"
      IDX_ENTRIES="$2"
    fi
  fi

  EXPECTED_SYMLINKS="${SYMLINKS:-${IDX_SYMLINKS:-}}"
  EXPECTED_ENTRIES="${ENTRIES:-${IDX_ENTRIES:-}}"
  if [ -n "$EXPECTED_SYMLINKS" ]; then
    [ "$ACTUAL_SYMLINKS" = "$EXPECTED_SYMLINKS" ] || fail "symlink count $ACTUAL_SYMLINKS != $EXPECTED_SYMLINKS"
  else
    echo "WARN: symlink expectation unavailable; pass --symlinks N"
  fi
  if [ -n "$EXPECTED_ENTRIES" ]; then
    [ "$ACTUAL_ENTRIES" = "$EXPECTED_ENTRIES" ] || fail "entry count $ACTUAL_ENTRIES != $EXPECTED_ENTRIES"
  else
    echo "WARN: entry expectation unavailable; pass --entries N"
  fi
else
  echo "system Java mode: symlink/entry checks skipped"
fi

echo "PASS: Java $MAJOR $ARCH verified"
