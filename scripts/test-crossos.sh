#!/bin/sh
# Cross-OS test runner for Fahis: Linux (Docker amd64/arm64) and Windows VM (arm64/amd64).
# Usage: scripts/test-crossos.sh <unit|e2e|all>   (e2e is refused with exit 2, see below)
set -eu

cd "$(dirname "$0")/.."

export PATH="/opt/homebrew/bin:$HOME/go/bin:$HOME/Library/Android/sdk/platform-tools:$PATH"

GO_IMAGE="${FAHIS_GO_IMAGE:-golang:1.27.4}"
WIN_HOST="${FAHIS_WIN_HOST:-moamen@192.168.64.2}"
WIN_KEY="${FAHIS_WIN_KEY:-$HOME/.ssh/winvm_ed25519}"
WIN_BASE="C:\\Users\\moamen\\fahis-test"
# Repo files and folders the unit tests read by relative path (../../SPEC.md, ../../skills, ...), copied next to
# testdata under fahis-test/src/. Find new ones with:
#   grep -rhoE '"(\.\./)+[A-Za-z][^"]*"' --include='*_test.go' internal tests release
WIN_SRC_FILES="SPEC.md README.md README.en.md THIRD_PARTY_NOTICES.md drivers.lock.json go.mod go.sum LICENSE CONTRIBUTING.md CONTRIBUTING.en.md"
WIN_SRC_DIRS="testdata schemas skills docs qualification"

usage() {
	echo "usage: $0 <unit|e2e|all>" >&2
	exit 2
}

if [ "$#" -ne 1 ]; then
	usage
fi

mode="$1"
case "$mode" in
	unit|e2e|all) ;;
	*) usage ;;
esac

# Cross-OS e2e is refused before any adb (or docker, or ssh) command: the Linux container and the Windows VM
# cannot reach the UIA2 and IME forwards that adb opens on the Mac's loopback.
E2E_REFUSAL="cross-OS e2e needs a local adb per environment; the emulator runs on the Mac (tracked for the Phase 6 matrix, T69); unit mode covers Linux and Windows"
if [ "$mode" = "e2e" ]; then
	echo "$E2E_REFUSAL" >&2
	exit 2
fi

win_ssh() {
	ssh -i "$WIN_KEY" -o BatchMode=yes "$WIN_HOST" "$@"
}

win_scp_r() {
	scp -i "$WIN_KEY" -o BatchMode=yes -r "$@"
}

run_unit() {
	unit_rc=0

	echo "=== Linux unit tests (linux/amd64) ==="
	if docker run --rm --platform linux/amd64 -v "$PWD":/src -w /src "$GO_IMAGE" sh -c 'go vet ./... && go test ./...'; then
		res_linux_amd64="ok"
	else
		res_linux_amd64="FAIL"
		unit_rc=1
	fi

	echo "=== Linux unit tests (linux/arm64) ==="
	if docker run --rm --platform linux/arm64 -v "$PWD":/src -w /src "$GO_IMAGE" sh -c 'go vet ./... && go test ./...'; then
		res_linux_arm64="ok"
	else
		res_linux_arm64="FAIL"
		unit_rc=1
	fi

	echo "=== Windows unit tests (build arm64 and amd64) ==="
	mod=$(go list -m)
	pkgs=$(go list -f '{{if or .TestGoFiles .XTestGoFiles}}{{.ImportPath}}{{end}}' ./...)

	rm -rf dist/wintest
	mkdir -p dist/wintest/arm64 dist/wintest/amd64

	win_build_ok=1
	for arch in arm64 amd64; do
		for pkg in $pkgs; do
			if [ "$pkg" = "$mod" ]; then
				rel="."
				bin_name="root.test.exe"
			else
				rel="${pkg#"$mod"/}"
				bin_name="$(printf '%s' "$rel" | tr '/' '_').test.exe"
			fi
			if ! GOOS=windows GOARCH="$arch" go test -c -o "dist/wintest/$arch/$bin_name" "$pkg"; then
				echo "windows/$arch: failed to build $pkg" >&2
				win_build_ok=0
				unit_rc=1
			fi
		done
		# tests/qa/parity runs the fahis CLI; the VM has no Go toolchain to build it, so it gets this one
		# (FAHIS_QA_FAHIS_BIN below).
		if ! GOOS=windows GOARCH="$arch" go build -o "dist/wintest/$arch/fahis.exe" ./cmd/fahis; then
			echo "windows/$arch: failed to build ./cmd/fahis" >&2
			win_build_ok=0
			unit_rc=1
		fi
	done

	if [ "$win_build_ok" -eq 1 ]; then
		printf '=== Windows unit tests (copy to VM under %s) ===\n' "$WIN_BASE"
		# Clean only our test subdirectories under C:\Users\moamen\fahis-test\.
		win_ssh "if exist \"$WIN_BASE\\wintest\" rmdir /s /q \"$WIN_BASE\\wintest\" & if exist \"$WIN_BASE\\src\" rmdir /s /q \"$WIN_BASE\\src\" & mkdir \"$WIN_BASE\\src\""

		# Mirror package directory layout under C:\Users\moamen\fahis-test\src\ so relative testdata paths resolve.
		mkdir_cmds=""
		for pkg in $pkgs; do
			if [ "$pkg" = "$mod" ]; then
				continue
			fi
			rel="${pkg#"$mod"/}"
			win_rel=$(printf '%s' "$rel" | tr '/' '\\')
			if [ -z "$mkdir_cmds" ]; then
				mkdir_cmds="mkdir \"$WIN_BASE\\src\\$win_rel\""
			else
				mkdir_cmds="$mkdir_cmds & mkdir \"$WIN_BASE\\src\\$win_rel\""
			fi
		done
		if [ -n "$mkdir_cmds" ]; then
			win_ssh "$mkdir_cmds"
		fi

		win_scp_r dist/wintest "$WIN_HOST:fahis-test/"
		for src_dir in $WIN_SRC_DIRS; do
			win_scp_r "$src_dir" "$WIN_HOST:fahis-test/src/"
		done
		for src_file in $WIN_SRC_FILES; do
			scp -i "$WIN_KEY" -o BatchMode=yes "$src_file" "$WIN_HOST:fahis-test/src/"
		done

		# Package-local fixtures and the demo packaging inputs, at their relative paths under src\.
		fixture_dirs="$(find internal release tests -type d -name testdata | sort) examples/demo-web/packaging"
		fixture_mkdirs=""
		for d in $fixture_dirs; do
			win_parent=$(printf '%s' "$(dirname "$d")" | tr '/' '\\')
			cmd="mkdir \"$WIN_BASE\\src\\$win_parent\""
			if [ -z "$fixture_mkdirs" ]; then
				fixture_mkdirs="$cmd"
			else
				fixture_mkdirs="$fixture_mkdirs & $cmd"
			fi
		done
		win_ssh "$fixture_mkdirs"
		for d in $fixture_dirs; do
			win_scp_r "$d" "$WIN_HOST:fahis-test/src/$(dirname "$d")/"
		done
		# Nested docs that tests/docs links to, at their relative paths under src\ (parents exist from the fixtures).
		for f in tests/bench/README.md tests/bench/PROVENANCE.md examples/demo-web/README.md; do
			scp -i "$WIN_KEY" -o BatchMode=yes "$f" "$WIN_HOST:fahis-test/src/$f"
		done
		# The install scripts, at scripts\ under src\ (release/signmanifest reads ../../scripts/install.ps1).
		win_ssh "mkdir \"$WIN_BASE\\src\\scripts\""
		scp -i "$WIN_KEY" -o BatchMode=yes scripts/install.ps1 scripts/install.sh "$WIN_HOST:fahis-test/src/scripts/"
		# Generated TypeScript types (internal/mcp/schema/tsgen reads ../../../../sdk/typescript/src/generated.ts).
		win_ssh "mkdir \"$WIN_BASE\\src\\sdk\\typescript\\src\""
		scp -i "$WIN_KEY" -o BatchMode=yes sdk/typescript/src/generated.ts "$WIN_HOST:fahis-test/src/sdk/typescript/src/"

		for arch in arm64 amd64; do
			echo "=== Windows unit tests (windows/$arch) ==="
			arch_pass=0
			arch_fail=0
			arch_total=0
			for pkg in $pkgs; do
				arch_total=$((arch_total + 1))
				if [ "$pkg" = "$mod" ]; then
					win_dir="$WIN_BASE\\src"
					bin_name="root.test.exe"
				else
					rel="${pkg#"$mod"/}"
					win_rel=$(printf '%s' "$rel" | tr '/' '\\')
					win_dir="$WIN_BASE\\src\\$win_rel"
					bin_name="$(printf '%s' "$rel" | tr '/' '_').test.exe"
				fi
				echo "--- windows/$arch: $pkg ---"
				if win_ssh "set \"FAHIS_QA_FAHIS_BIN=$WIN_BASE\\wintest\\$arch\\fahis.exe\" && cd /d \"$win_dir\" && \"$WIN_BASE\\wintest\\$arch\\$bin_name\" -test.v"; then
					arch_pass=$((arch_pass + 1))
				else
					arch_fail=$((arch_fail + 1))
					unit_rc=1
				fi
			done
			if [ "$arch_fail" -eq 0 ]; then
				arch_status="ok ($arch_pass/$arch_total)"
			else
				arch_status="FAIL ($arch_pass/$arch_total passed, $arch_fail failed)"
			fi
			if [ "$arch" = "arm64" ]; then
				res_win_arm64="$arch_status"
			else
				res_win_amd64="$arch_status"
			fi
		done
	else
		res_win_arm64="FAIL (build)"
		res_win_amd64="FAIL (build)"
	fi

	echo ""
	echo "Cross-OS Unit Test Summary"
	echo "--------------------------"
	printf '%-16s %s\n' "TARGET" "RESULT"
	printf '%-16s %s\n' "linux/amd64" "$res_linux_amd64"
	printf '%-16s %s\n' "linux/arm64" "$res_linux_arm64"
	printf '%-16s %s\n' "windows/arm64" "$res_win_arm64"
	printf '%-16s %s\n' "windows/amd64" "$res_win_amd64"

	return "$unit_rc"
}

case "$mode" in
	unit)
		run_unit
		;;
	all)
		# e2e is refused (see above): "all" runs the unit part and says so.
		rc=0
		if ! run_unit; then
			rc=1
		fi
		echo "e2e skipped: $E2E_REFUSAL" >&2
		exit "$rc"
		;;
esac
