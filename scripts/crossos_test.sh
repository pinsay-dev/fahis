#!/bin/sh
# Checks that `test-crossos.sh e2e` refuses with exit 2 and the documented message before any adb, docker or ssh
# command. Fake binaries record every call; PATH holds nothing else the script could reach.
set -eu
cd "$(dirname "$0")/.."
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
mkdir "$tmp/bin"
for tool in adb docker ssh scp go; do
	printf '#!/bin/sh\necho "%s $*" >> "%s/calls"\nexit 0\n' "$tool" "$tmp" > "$tmp/bin/$tool"
	chmod +x "$tmp/bin/$tool"
done
rc=0
PATH="$tmp/bin:/usr/bin:/bin" sh scripts/test-crossos.sh e2e >"$tmp/out" 2>"$tmp/err" || rc=$?
[ "$rc" -eq 2 ] || { echo "crossos_test: exit $rc, want 2"; exit 1; }
grep -qF "cross-OS e2e needs a local adb per environment; the emulator runs on the Mac (tracked for the Phase 6 matrix, T69); unit mode covers Linux and Windows" "$tmp/err" || { echo "crossos_test: refusal message missing"; cat "$tmp/err"; exit 1; }
[ ! -e "$tmp/calls" ] || { echo "crossos_test: commands ran before the refusal:"; cat "$tmp/calls"; exit 1; }
echo "crossos_test: ok"
