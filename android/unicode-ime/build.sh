#!/bin/sh
# Builds the Fahis Unicode IME (SPEC 13.3, decision D52): JDK 17 javac --release 11, build-tools 36.0.0 aapt2,
# d8, zipalign and apksigner against platforms/android-37.0. No Gradle, no Kotlin.
#
#   sh android/unicode-ime/build.sh          -> android/unicode-ime/build/fahis-ime.apk (runs the host tests first)
#   sh android/unicode-ime/build.sh probe    -> android/unicode-ime/build/fahis-ime-probe.apk (live-test helper only;
#                                               never shipped: an ordinary app UID that tries the IME's boundary)
#
# Signing: a debug keystore generated into build/ when missing and never committed. Release signing: sign-release.sh.
# --version-code stays 1 for good: with a higher one, an older Fahis could not put its own keyboard back (Android
# refuses a downgrade). Fahis tells keyboards apart by their SHA-256.
set -eu

here=$(cd "$(dirname "$0")" && pwd)
target=${1:-ime}

sdk=${ANDROID_HOME:-${ANDROID_SDK_ROOT:-}}
if [ -z "$sdk" ]; then
	if [ -d "$HOME/Library/Android/sdk" ]; then sdk=$HOME/Library/Android/sdk; else sdk=$HOME/Android/Sdk; fi
fi
bt=$sdk/build-tools/36.0.0
jar=$sdk/platforms/android-37.0/android.jar
javac_bin=javac
java_bin=java
keytool_bin=keytool
if [ -n "${JAVA_HOME:-}" ]; then
	javac_bin=$JAVA_HOME/bin/javac
	java_bin=$JAVA_HOME/bin/java
	keytool_bin=$JAVA_HOME/bin/keytool
fi

die() { echo "build.sh: $*" >&2; exit 1; }
for f in "$bt/aapt2" "$bt/d8" "$bt/zipalign" "$bt/apksigner" "$jar"; do
	[ -e "$f" ] || die "missing $f (install build-tools 36.0.0 and platforms;android-37.0, or set ANDROID_HOME)"
done
jv=$("$javac_bin" -version 2>&1)
case "$jv" in
	"javac 17"*) ;;
	*) die "JDK 17 required (javac -version printed: $jv); set JAVA_HOME" ;;
esac
command -v zip >/dev/null 2>&1 || die "zip is required"

out=$here/build
mkdir -p "$out"

case "$target" in
	ime)
		src=$here/src
		manifest=$here/AndroidManifest.xml
		res=$here/res
		name=fahis-ime
		;;
	probe)
		src=$here/probe/src
		manifest=$here/probe/AndroidManifest.xml
		res=
		name=fahis-ime-probe
		;;
	*) die "unknown target $target (ime or probe)" ;;
esac

work=$out/$name.work
rm -rf "$work"
mkdir -p "$work/classes" "$work/dex"

if [ "$target" = ime ]; then
	# Host tests of the platform-free classes (peer-credential policy, token handling, framing, replacement).
	mkdir -p "$work/hosttest"
	"$javac_bin" --release 11 -Xlint:all -Werror -d "$work/hosttest" \
		"$src"/dev/pinsay/fahis/ime/Wire.java "$src"/dev/pinsay/fahis/ime/Json.java \
		"$src"/dev/pinsay/fahis/ime/Messages.java "$src"/dev/pinsay/fahis/ime/Policy.java \
		"$src"/dev/pinsay/fahis/ime/TokenStore.java "$src"/dev/pinsay/fahis/ime/TokenReader.java \
		"$src"/dev/pinsay/fahis/ime/Channel.java "$src"/dev/pinsay/fahis/ime/Replacer.java \
		"$here"/test/dev/pinsay/fahis/ime/HostTests.java
	"$java_bin" -ea -cp "$work/hosttest" dev.pinsay.fahis.ime.HostTests
fi

# Resources and manifest.
link_res=
if [ -n "$res" ]; then
	"$bt/aapt2" compile --dir "$res" -o "$work/res.zip"
	link_res=$work/res.zip
fi
# shellcheck disable=SC2086
"$bt/aapt2" link -o "$work/unsigned.apk" -I "$jar" --manifest "$manifest" \
	--min-sdk-version 26 --target-sdk-version 35 --version-code 1 --version-name 1 $link_res

# Code.
# Not dot files: the source hash (internal/imeapk) leaves them out.
find "$src" -name '*.java' ! -name '.*' > "$work/sources.txt"
"$javac_bin" --release 11 -Xlint:all,-options -Werror -classpath "$jar" -d "$work/classes" @"$work/sources.txt"
find "$work/classes" -name '*.class' > "$work/classes.txt"
"$bt/d8" --release --min-api 26 --lib "$jar" --output "$work/dex" @"$work/classes.txt"
(cd "$work/dex" && zip -q -X "$work/unsigned.apk" classes.dex)

"$bt/zipalign" -f 4 "$work/unsigned.apk" "$work/aligned.apk"

ks=$out/debug.keystore
if [ ! -f "$ks" ]; then
	"$keytool_bin" -genkeypair -keystore "$ks" -storetype PKCS12 -storepass android -keypass android \
		-alias fahisdebug -keyalg RSA -keysize 3072 -validity 10000 -dname "CN=Fahis Debug" >/dev/null 2>&1 ||
		die "keytool failed"
	chmod 600 "$ks"
fi
# The debug keystore password is the well-known "android"; it protects nothing secret.
"$bt/apksigner" sign --ks "$ks" --ks-pass pass:android --ks-key-alias fahisdebug \
	--out "$out/$name.apk" "$work/aligned.apk"
"$bt/apksigner" verify "$out/$name.apk"
rm -f "$out/$name.apk.idsig"
echo "build.sh: $out/$name.apk"
