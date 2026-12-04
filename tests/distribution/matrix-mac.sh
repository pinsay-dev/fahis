#!/bin/sh
# macOS cells of the distribution matrix. Started by matrix.sh, which exports MATRIX_OUT, MATRIX_VERSION,
# MATRIX_PORT, MATRIX_DIST and MATRIX_PY. Each cell appends one line to $MATRIX_OUT/matrix.jsonl.
set -u

OUT=$MATRIX_OUT
V=$MATRIX_VERSION
PORT=$MATRIX_PORT
DIST=$MATRIX_DIST
PY=$MATRIX_PY
ROOT=$MATRIX_ROOT
HOST=macos
case "$(uname -m)" in
arm64) ARCH=arm64; NPM_KEY=darwin-arm64 ;;
*) ARCH=amd64; NPM_KEY=darwin-x64 ;;
esac
BASE_PATH=/usr/bin:/bin:/usr/sbin:/sbin
WORK=$(mktemp -d "${TMPDIR:-/tmp}/fahis-matrix-mac.XXXXXX")
OWN_TAP=0
OWN_CASK=0
CLEANUP_FAILED=0
cleanup_brew() { :; } # redefined before the Homebrew cell
trap 'cleanup_brew; rm -rf "$WORK"' EXIT
trap 'exit 130' INT TERM

emit() { # channel result version reason doctor
	"$PY" -I -c 'import json,sys; print(json.dumps(dict(zip(("host","arch","channel","result","version","reason","doctor"),sys.argv[1:])), ensure_ascii=False))' \
		"$HOST" "$ARCH" "$@" >>"$OUT/matrix.jsonl"
}

# judge <fahis binary> <PATH for the cell>: sets J_RESULT, J_REASON, J_DOCTOR from `fahis version` and
# `fahis doctor --json`, both run in the cell's clean environment (HOME, FAHIS_HOME and PATH of the cell).
judge() {
	bin=$1
	J_RESULT=fail
	J_REASON=""
	J_DOCTOR=bad
	if [ ! -x "$bin" ]; then
		J_REASON="fahis binary not found at $bin"
		return
	fi
	if /usr/bin/xattr -p com.apple.quarantine "$bin" >/dev/null 2>&1; then
		J_REASON="com.apple.quarantine set on the installed binary (Gatekeeper would block it)"
		return
	fi
	(cd "$CELL_HOME" && env -i HOME="$CELL_HOME" FAHIS_HOME="$CELL_HOME/.fahis" PATH="$2" TMPDIR="$WORK" "$bin" version) \
		>"$WORK/version.txt" 2>&1
	vrc=$?
	(cd "$CELL_HOME" && env -i HOME="$CELL_HOME" FAHIS_HOME="$CELL_HOME/.fahis" PATH="$2" TMPDIR="$WORK" "$bin" doctor --json) \
		>"$WORK/doctor.json" 2>"$WORK/doctor.err" || true
	if jr=$("$PY" -I "$ROOT/tests/distribution/judge_doctor.py" "$WORK/doctor.json" --require-pass host.gatekeeper); then
		J_DOCTOR=ok
	else
		J_REASON=$jr
	fi
	if [ "$vrc" -ne 0 ]; then
		J_REASON="fahis version exited $vrc"
		return
	fi
	if ! grep -qF "$V" "$WORK/version.txt"; then
		J_REASON="fahis version (exit $vrc) does not contain $V: $(head -c 200 "$WORK/version.txt")"
		return
	fi
	if [ "$J_DOCTOR" = ok ]; then
		J_RESULT=pass
	fi
}

fresh_home() {
	CELL_HOME=$(mktemp -d "$WORK/home.XXXXXX")
}

# install.sh
fresh_home
if env -i HOME="$CELL_HOME" PATH="$BASE_PATH" TMPDIR="$WORK" FAHIS_INSTALL_BASE_URL="http://127.0.0.1:$PORT" \
	sh "$MATRIX_INSTALLERS/install.sh" --version "$V" --dir "$CELL_HOME/bin" >"$OUT/logs/mac-install.sh.log" 2>&1; then
	judge "$CELL_HOME/bin/fahis" "$BASE_PATH"
	emit install.sh "$J_RESULT" "$V" "$J_REASON" "$J_DOCTOR"
else
	emit install.sh fail "" "install.sh failed: $(tail -n 1 "$OUT/logs/mac-install.sh.log")" bad
fi

# npm
fresh_home
NPM_PATH="/opt/homebrew/bin:$BASE_PATH"
npm_install() {
	env -i HOME="$CELL_HOME" PATH="$NPM_PATH" TMPDIR="$WORK" npm install --no-audit --no-fund --prefix "$CELL_HOME/p" "$@" \
		>"$OUT/logs/mac-npm.log" 2>&1 ||
		env -i HOME="$CELL_HOME" PATH="$NPM_PATH" TMPDIR="$WORK" npm install --no-audit --no-fund --offline --prefix "$CELL_HOME/p" "$@" \
			>>"$OUT/logs/mac-npm.log" 2>&1
}
if npm_install "$DIST/npm/pinsay-fahis-$V.tgz" "$DIST/npm/pinsay-fahis-$NPM_KEY-$V.tgz"; then
	judge "$CELL_HOME/p/node_modules/.bin/fahis" "$NPM_PATH"
	emit npm "$J_RESULT" "$V" "$J_REASON" "$J_DOCTOR"
else
	emit npm fail "" "npm install failed: $(tail -n 1 "$OUT/logs/mac-npm.log")" bad
fi

# homebrew (a local tap; uninstalled and untapped always)
fresh_home
BREW_PATH="/opt/homebrew/bin:$BASE_PATH"
brew_env() {
	env -i HOME="$CELL_HOME" PATH="$BREW_PATH" TMPDIR="$WORK" HOMEBREW_NO_AUTO_UPDATE=1 HOMEBREW_NO_ANALYTICS=1 \
		HOMEBREW_NO_ENV_HINTS=1 HOMEBREW_NO_INSTALL_CLEANUP=1 "$@"
}
BLOG="$OUT/logs/mac-homebrew.log"
: >"$BLOG"
cleanup_brew() {
	if [ "$OWN_CASK" = 1 ]; then
		if brew_env brew uninstall --cask fahis >>"$BLOG" 2>&1; then
			OWN_CASK=0
		else
			CLEANUP_FAILED=1
		fi
	fi
	if [ "$OWN_TAP" = 1 ]; then
		if brew_env brew untap pinsay-dev/fahis-local >>"$BLOG" 2>&1; then
			OWN_TAP=0
		else
			CLEANUP_FAILED=1
		fi
	fi
}
if brew_env brew tap 2>>"$BLOG" | grep -qx 'pinsay-dev/fahis-local' || brew_env brew list --cask fahis >>"$BLOG" 2>&1; then
	emit homebrew fail "" "pre-existing Homebrew tap pinsay-dev/fahis-local or cask fahis; refusing to touch it" bad
else
	brew_ok=0
	if brew_env brew tap-new pinsay-dev/fahis-local --no-git >>"$BLOG" 2>&1; then
		OWN_TAP=1
		tap_dir=$(brew_env brew --repository pinsay-dev/fahis-local 2>>"$BLOG")
		mkdir -p "$tap_dir/Casks"
		cp "$OUT/pkg/cask/fahis.rb" "$tap_dir/Casks/fahis.rb"
		if brew_env brew install --cask pinsay-dev/fahis-local/fahis >>"$BLOG" 2>&1; then
			OWN_CASK=1
			brew_ok=1
			prefix=$(brew_env brew --prefix 2>>"$BLOG")
			judge "$prefix/bin/fahis" "$BREW_PATH"
			emit homebrew "$J_RESULT" "$V" "$J_REASON" "$J_DOCTOR"
		fi
	fi
	[ "$brew_ok" -eq 1 ] || emit homebrew fail "" "brew install --cask failed: $(tail -n 1 "$BLOG")" bad
	cleanup_brew
fi
[ "${CLEANUP_FAILED:-0}" = 1 ] && { echo "matrix-mac: Homebrew cleanup failed, see $BLOG" >&2; exit 1; }
exit 0
