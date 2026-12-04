#!/bin/sh
set -eu

SCRIPT_DIR=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
cd "$SCRIPT_DIR"

ANDROID_HOME="${ANDROID_HOME:-$HOME/Library/Android/sdk}"
BT="$ANDROID_HOME/build-tools/36.0.0"
JAR="$ANDROID_HOME/platforms/android-37.0/android.jar"

if [ ! -d "$BT" ]; then
  printf 'missing build-tools 36.0.0 at %s\n' "$BT" >&2
  exit 1
fi

if [ ! -f "$JAR" ]; then
  printf 'missing android-37.0 platform at %s\n' "$JAR" >&2
  exit 1
fi

rm -rf build/gen build/classes build/dex build/res.zip build/unsigned.apk build/aligned.apk build/fahis-native-demo.apk build/fahis-native-demo.apk.idsig
mkdir -p build/gen build/classes build/dex

"$BT/aapt2" compile --dir res -o build/res.zip

"$BT/aapt2" link \
  -I "$JAR" \
  --manifest AndroidManifest.xml \
  -A assets \
  -o build/unsigned.apk \
  --java build/gen \
  build/res.zip

JAVA_FILES=$(find build/gen -name 'R.java'; find src -name '*.java')
# shellcheck disable=SC2086
javac --release 11 -encoding UTF-8 -classpath "$JAR" -d build/classes $JAVA_FILES

CLASS_FILES=$(find build/classes -name '*.class')
# shellcheck disable=SC2086
"$BT/d8" --release --min-api 26 --lib "$JAR" --output build/dex $CLASS_FILES

(cd build/dex && zip -q ../unsigned.apk classes.dex)

"$BT/zipalign" -f 4 build/unsigned.apk build/aligned.apk

if [ ! -f build/debug.keystore ]; then
  keytool -genkeypair \
    -keystore build/debug.keystore \
    -storepass android \
    -keypass android \
    -alias fahisdebug \
    -keyalg RSA \
    -keysize 2048 \
    -validity 10000 \
    -dname "CN=Fahis Debug" >/dev/null 2>&1
fi

"$BT/apksigner" sign \
  --ks build/debug.keystore \
  --ks-key-alias fahisdebug \
  --ks-pass pass:android \
  --key-pass pass:android \
  --out build/fahis-native-demo.apk \
  build/aligned.apk

printf '%s\n' "$SCRIPT_DIR/build/fahis-native-demo.apk"
