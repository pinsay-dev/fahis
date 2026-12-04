#!/bin/sh
# Download, verify and install the benchmark apps on one Android device (tests/bench/PROVENANCE.md).
# Usage: fetch-apps.sh <serial>
set -eu

[ $# -eq 1 ] || { echo "usage: fetch-apps.sh <serial>" >&2; exit 2; }
SERIAL=$1
HERE=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
ROOT=$(CDPATH= cd -- "$HERE/../.." && pwd)
LOCK="$HERE/apps.lock.json"
CACHE="${FAHIS_HOME:-$HOME/.fahis}/cache/bench"
REPO=$(python3 -I -c 'import json,sys;print(json.load(open(sys.argv[1]))["source"].rstrip("/"))' "$LOCK")
mkdir -p "$CACHE"

# One tab-separated line per app: package, file, sha256.
python3 -I -c '
import json,sys
for a in json.load(open(sys.argv[1]))["apps"]:
    print("\t".join([a["package"], a["file"], a["sha256"]]))
' "$LOCK" | while IFS="$(printf '\t')" read -r pkg file sha; do
	dest="$CACHE/$file"
	if [ ! -f "$dest" ]; then
		curl -fsSL -o "$dest.part" "$REPO/$file"
		mv "$dest.part" "$dest"
	fi
	got=$(shasum -a 256 "$dest" | cut -d' ' -f1)
	if [ "$got" != "$sha" ]; then
		echo "fetch-apps: SHA-256 mismatch for $file (want $sha, got $got)" >&2
		rm -f "$dest"
		exit 1
	fi
	adb -s "$SERIAL" install -r "$dest" </dev/null
	adb -s "$SERIAL" shell cmd locale set-app-locales "$pkg" --locales ar </dev/null
	echo "fetch-apps: $pkg installed, locale ar"
done

# Device prep the flows need (synthetic benchmark data only; none of it changes the device locale):
# - Markor: the full-screen intro triggers Android's one-time immersive-mode notice (a SystemUI overlay that the
#   foreground-app policy refuses), and Markor wants all-files access (a Settings screen, also refused).
# - Catima: the add-card scanner asks for CAMERA through the system permission dialog.
adb -s "$SERIAL" shell settings put secure immersive_mode_confirmations confirmed
adb -s "$SERIAL" shell appops set --uid net.gsantner.markor MANAGE_EXTERNAL_STORAGE allow
adb -s "$SERIAL" shell pm grant me.hackerchick.catima android.permission.CAMERA

# The demos are built elsewhere (examples/demo-native-android/build.sh, examples/demo-app: flutter build apk).
NATIVE="$ROOT/examples/demo-native-android/build/fahis-native-demo.apk"
FLUTTER="$ROOT/examples/demo-app/build/app/outputs/flutter-apk/app-debug.apk"
for spec in "dev.pinsay.fahis.demo.nativeapp:$NATIVE" "dev.pinsay.fahis.demo:$FLUTTER"; do
	pkg=${spec%%:*}
	apk=${spec#*:}
	if [ -f "$apk" ]; then
		adb -s "$SERIAL" install -r "$apk"
	elif adb -s "$SERIAL" shell pm list packages "$pkg" | grep -q "package:$pkg\$"; then
		echo "fetch-apps: $apk not built, keeping the $pkg already on $SERIAL" >&2
	else
		echo "fetch-apps: $pkg is not installed on $SERIAL and $apk does not exist" >&2
		exit 1
	fi
	adb -s "$SERIAL" shell cmd locale set-app-locales "$pkg" --locales ar </dev/null
	echo "fetch-apps: $pkg ready, locale ar"
done
