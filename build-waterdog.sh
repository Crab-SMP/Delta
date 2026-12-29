#!/bin/sh
# Builds the WaterdogPE plugin jar (Linux and Windows x86-64 cores in one jar). Run on Linux, or
# from Git Bash on Windows. Needs Go, Python 3 and a JDK 17 or newer.
#   ./build-waterdog.sh        -> dist/delta-waterdog-<version>.jar
# Environment: VERSION (as for the wheel, default 0.1.0.dev0), WATERDOG_JAR (the proxy's jar to
# compile against; default: the latest one from WaterdogPE's releases, kept in build/waterdog),
# JSONUI_HELPER_LINUX and JSONUI_HELPER_WINDOWS (built delta-jsonui helpers; default: the ones
# build.sh or build-windows.sh left in build/jsonui), GOFLAGS_EXTRA, BUILD_WRAP.
set -e
cd "$(dirname "$0")"
VERSION=${VERSION:-0.1.0.dev0}
OUT=build/waterdog
PYTHON=$(command -v python3 || true)
"$PYTHON" -c '' >/dev/null 2>&1 || PYTHON=python
mkdir -p "$OUT" dist

WATERDOG_JAR=${WATERDOG_JAR:-$OUT/Waterdog.jar}
if [ ! -f "$WATERDOG_JAR" ]; then
	echo "downloading WaterdogPE's latest jar to compile against"
	curl -fL --retry 3 -o "$WATERDOG_JAR.part" https://github.com/WaterdogPE/WaterdogPE/releases/download/latest/Waterdog.jar
	mv "$WATERDOG_JAR.part" "$WATERDOG_JAR"
fi

rm -rf "$OUT/classes" "$OUT/test"
mkdir -p "$OUT/classes" "$OUT/test"
# Java 17 is what WaterdogPE runs on. -proc:none: the proxy's jar carries annotation processors.
javac --release 17 -proc:none -encoding utf-8 -classpath "$WATERDOG_JAR" -d "$OUT/classes" $(find waterdog/src -name '*.java')
SEP=:
case "$(uname -s)" in MINGW* | MSYS* | CYGWIN*) SEP=';' ;; esac
javac --release 17 -proc:none -encoding utf-8 -classpath "$WATERDOG_JAR$SEP$OUT/classes" -d "$OUT/test" $(find waterdog/test -name '*.java')
java -classpath "$WATERDOG_JAR$SEP$OUT/classes$SEP$OUT/test" io.github.ezchr.delta.waterdog.ClaimTest

# The core is pure Go: both systems' are built from either.
for os in linux windows; do
	exe=
	[ $os = windows ] && exe=.exe
	(cd core && CGO_ENABLED=0 GOOS=$os GOARCH=amd64 $BUILD_WRAP go build $GOFLAGS_EXTRA -buildvcs=false -trimpath \
		-ldflags "-s -w -X main.version=$VERSION" -o ../$OUT/delta-core-$os$exe ./cmd/waterdog-plugin)
done

HELPERS=
L=${JSONUI_HELPER_LINUX:-build/jsonui/delta-jsonui}
W=${JSONUI_HELPER_WINDOWS:-$(ls build/jsonui/delta-jsonui.exe build/jsonui/Release/delta-jsonui.exe 2>/dev/null | head -1)}
# (In Git Bash "delta-jsonui" also names delta-jsonui.exe: only a Linux program counts.)
if [ -f "$L" ] && [ "$(head -c 4 "$L" | tail -c 3)" = ELF ]; then HELPERS="$HELPERS --helper linux-x86_64=$L"; else
	echo "note: no Linux delta-jsonui helper; on Linux the jar lays drawn screens out with the Go engine" >&2; fi
if [ -n "$W" ] && [ -f "$W" ]; then HELPERS="$HELPERS --helper windows-x86_64=$W"; else
	echo "note: no Windows delta-jsonui helper; on Windows the jar lays drawn screens out with the Go engine" >&2; fi

"$PYTHON" tools/mkjar.py --version "$VERSION" --classes "$OUT/classes" --out dist \
	--native linux-x86_64=$OUT/delta-core-linux --native windows-x86_64=$OUT/delta-core-windows.exe $HELPERS
