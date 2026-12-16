#!/bin/sh
# Types a secret on an Android emulator with an installed `fahis` (npm), on a machine that never had Fahis.
# Usage: sh packaged-android.sh <dir with fahis-native-demo.apk, fahis.config.json, the trace and its params>
# Runs only on GitHub Actions: it drives the runner's own emulator-5554.
set -eu
fail() { echo "packaged-android: FAIL: $*" >&2; exit 1; }
[ "${GITHUB_ACTIONS:-}" = "true" ] || fail "runs only on GitHub Actions"
[ "$#" -eq 1 ] || fail "usage: packaged-android.sh <dir>"
cd "$1"
[ -z "${FAHIS_HOME:-}" ] || fail "FAHIS_HOME is set"
[ ! -e "$HOME/.fahis" ] || fail "$HOME/.fahis exists: this machine is not clean"
echo "packaged-android: no $HOME/.fahis before the first run"
fahis version
adb -s emulator-5554 install -r fahis-native-demo.apk
if adb -s emulator-5554 shell pm list packages | grep -q dev.pinsay.fahis.ime; then fail "the keyboard is already on the device"; fi
# A fresh emulator's launcher can be too slow for its first key press; Android then keeps a "not responding" window over
# every app. Wait until the launcher has been in front for 16 s, and stop it when that window shows.
steady=0
n=0
while [ "$steady" -lt 8 ]; do
	n=$((n + 1))
	[ "$n" -le 60 ] || fail "the emulator's launcher did not settle within 2 minutes; in front: $focus"
	focus=$(adb -s emulator-5554 shell dumpsys window | grep mCurrentFocus || true)
	case "$focus" in
		*"Not Responding: com.google.android.apps.nexuslauncher"*)
			echo "packaged-android: the launcher is not responding; stopping it"
			adb -s emulator-5554 shell am force-stop com.google.android.apps.nexuslauncher
			steady=0
			;;
		*"Not Responding"*) steady=0 ;;
		*NexusLauncherActivity*) steady=$((steady + 1)) ;;
		*) steady=0 ;;
	esac
	sleep 2
done
echo "packaged-android: the launcher is settled"
sed 's/emulator-5580/emulator-5554/' fahis.config.json >config.tmp && mv config.tmp fahis.config.json
# Replays the demo login and checks that the password is in its field.
types_password() {
	if ! fahis ecr replay native-login-ar.trace.json --params native-login-ar.params.json --target android --report replay.json >replay.log 2>&1; then
		cat replay.log
		[ ! -f replay.json ] || cat replay.json
		# The replay prints only the error code; the step's message is in run.json.
		echo "packaged-android: failed steps:"
		grep -rhE '"(message|errorCode)"|not available' .fahis/runs --include=run.json | sort | uniq -c || true
		echo "packaged-android: on the device:"
		adb -s emulator-5554 shell dumpsys window | grep -E 'mCurrentFocus|mFocusedApp' || true
		adb -s emulator-5554 logcat -d | grep -E 'ANR in|FATAL EXCEPTION|am_crash|am_anr|Displayed' | tail -n 30 || true
		adb -s emulator-5554 exec-out screencap -p >.fahis/failed-screen.png || true
		adb -s emulator-5554 logcat -b all -d >.fahis/logcat.txt || true
		if grep -rqE 'Fahis IME is not reachable|IME is not connected|connecting to the IME' .fahis/runs --include=run.json || grep -q UNSUPPORTED_CAPABILITY replay.log; then
			adb -s emulator-5554 shell pm list packages | grep -q dev.pinsay.fahis.ime ||
				fail "no keyboard in this package: a step failed with UNSUPPORTED_CAPABILITY"
			fail "the keyboard is installed but Fahis could not use it: see the messages above"
		fi
		fail "the replay failed for another reason: this run proves nothing about the keyboard"
	fi
	cat replay.log
	adb -s emulator-5554 shell pm list packages | grep -q dev.pinsay.fahis.ime || fail "the keyboard was not installed"
	# The demo app accepts any password, so read the field back: one dot for each character of "demo-only", the password in
	# native-login-ar.params.json.
	field='text="•••••••••" resource-id="dev.pinsay.fahis.demo.nativeapp:id/password"'
	n=0
	: >window.xml
	until adb -s emulator-5554 shell uiautomator dump /sdcard/fahis-window.xml >/dev/null 2>&1 &&
		adb -s emulator-5554 exec-out cat /sdcard/fahis-window.xml >window.xml && grep -qF "$field" window.xml; do
		n=$((n + 1))
		if [ "$n" -ge 5 ]; then
			[ -s window.xml ] || fail "the replay passed but the screen could not be read"
			grep -oE '<node [^>]*id/password"[^>]*>' window.xml || echo "no password field on the screen"
			fail "the replay passed but the password is not in its field"
		fi
		sleep 2
	done
}
types_password
echo "packaged-android: ok: the keyboard was installed and typed the password"

# Again as a first install, while the launcher does not respond: Android then starts no keyboard until another app is in
# front, so Fahis must not give it up. The launcher is restarted after the 15 s Fahis waits when a session opens.
# It is stopped with a signal, not with `am freeze`: Android kills a frozen app as soon as another app calls it (the search
# index of a device that just booted does), and the new launcher starts the keyboard at once.
launcher=com.google.android.apps.nexuslauncher
adb -s emulator-5554 shell am force-stop dev.pinsay.fahis.demo.nativeapp
adb -s emulator-5554 uninstall dev.pinsay.fahis.ime
rm -rf .fahis
adb -s emulator-5554 shell input keyevent HOME
sleep 6
pid=$(adb -s emulator-5554 shell pidof "$launcher" | tr -d '\r')
[ -n "$pid" ] || fail "the launcher is not running"
launcher_stopped() { adb -s emulator-5554 shell su 0 cat "/proc/$pid/status" 2>/dev/null | grep -q '^State:[[:space:]]*T'; }
adb -s emulator-5554 shell su 0 kill -STOP "$pid" || fail "the launcher could not be stopped"
launcher_stopped || fail "the launcher could not be stopped"
(
	n=0
	until adb -s emulator-5554 shell settings get secure default_input_method | grep -q dev.pinsay.fahis.ime; do
		n=$((n + 1))
		[ "$n" -le 200 ] || break
		sleep 0.3
	done
	sleep 19
	stayed=0
	launcher_stopped || stayed=1
	adb -s emulator-5554 shell am force-stop "$launcher"
	exit "$stayed"
) &
restart=$!
types_password
wait "$restart" || fail "the launcher did not stay stopped, or was not restarted: this run did not test a late start"
grep -rq 'the Fahis keyboard has not started yet' .fahis/runs --include=run.json ||
	fail "the keyboard started at once: this run did not test a late start"
echo "packaged-android: ok: the same with a launcher that did not respond while the session opened"
