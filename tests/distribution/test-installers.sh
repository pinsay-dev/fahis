#!/bin/sh
# Writes <out-dir>/install.sh and <out-dir>/install.ps1: copies of scripts/install.sh and scripts/install.ps1 whose
# embedded release public key is replaced by the public key of <private-key-path> (a test key). Test-only: the real
# installers are never modified. Also fails when the release key ID differs between internal/trust/keys.go,
# scripts/install.sh and scripts/install.ps1.
set -eu

ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/../.." && pwd)
cd "$ROOT"

if [ "$#" -ne 2 ]; then
	echo "usage: test-installers.sh <private-key-path> <out-dir>" >&2
	exit 2
fi
if [ ! -f "$1" ]; then
	echo "test-installers: error: key not found at $1" >&2
	exit 1
fi
mkdir -p "$2"

SIGNER=$(go run ./release/signmanifest --print-allowed-signer --key "$1")

FAHIS_TEST_SIGNER="$SIGNER" python3 -I - "$ROOT" "$2" <<'PY'
import base64, os, re, sys

root, out = sys.argv[1], sys.argv[2]


def die(msg):
    sys.stderr.write("test-installers: error: " + msg + "\n")
    sys.exit(1)


test_line = test_id = None
for line in os.environ["FAHIS_TEST_SIGNER"].splitlines():
    if line.startswith("fahis-release "):
        test_line = line
    elif line.startswith("key_id: "):
        test_id = line[len("key_id: "):].strip()
if not test_line or not test_id:
    die("unexpected --print-allowed-signer output")
raw = base64.b64decode(test_line.split()[-1])[-32:]
test_pem = base64.b64encode(bytes.fromhex("302a300506032b6570032100") + raw).decode()


def read(rel):
    with open(os.path.join(root, rel), "r", newline="", encoding="utf-8") as f:
        return f.read()


def write(name, text):
    with open(os.path.join(out, name), "w", newline="", encoding="utf-8") as f:
        f.write(text)


def one(text, old, new, what):
    if text.count(old) != 1:
        die("%s must occur exactly once in the installer (found %d)" % (what, text.count(old)))
    return text.replace(old, new)


keys = re.findall(r'mustPublicKey\("([0-9a-f]{16})"', read("internal/trust/keys.go"))
if len(keys) != 1:
    die("expected exactly one mustPublicKey id in internal/trust/keys.go, found %d" % len(keys))
go_id = keys[0]

sh = read("scripts/install.sh")
m = re.search(r'^EXPECTED_KEY_ID="([0-9a-f]{16})"$', sh, re.M)
if not m:
    die("EXPECTED_KEY_ID not found in scripts/install.sh")
sh_id = m.group(1)
m = re.search(r'PUBLIC_KEY_PEM="-----BEGIN PUBLIC KEY-----\r?\n([^\r\n]*)', sh)
if not m:
    die("PUBLIC_KEY_PEM body not found in scripts/install.sh")
sh_pem = m.group(1)

ps = read("scripts/install.ps1")
m = re.search(r"^\$ExpectedKeyId = '([0-9a-f]{16})'\r?$", ps, re.M)
if not m:
    die("$ExpectedKeyId not found in scripts/install.ps1")
ps_id = m.group(1)
m = re.search(r"^\$AllowedSigner = '(.*)'\r?$", ps, re.M)
if not m:
    die("$AllowedSigner not found in scripts/install.ps1")
ps_signer = m.group(1)

if not (go_id == sh_id == ps_id):
    die("release key ID differs: keys.go=%s install.sh=%s install.ps1=%s" % (go_id, sh_id, ps_id))
if test_id == sh_id:
    die("the test key is the release key")

new_sh = one(sh, 'EXPECTED_KEY_ID="%s"' % sh_id, 'EXPECTED_KEY_ID="%s"' % test_id, "EXPECTED_KEY_ID")
new_sh = one(new_sh, "-----BEGIN PUBLIC KEY-----\n" + sh_pem, "-----BEGIN PUBLIC KEY-----\n" + test_pem, "PEM body line") \
    if "-----BEGIN PUBLIC KEY-----\n" + sh_pem in new_sh else one(new_sh, sh_pem, test_pem, "PEM body line")
new_ps = one(ps, "$ExpectedKeyId = '%s'" % ps_id, "$ExpectedKeyId = '%s'" % test_id, "$ExpectedKeyId")
new_ps = one(new_ps, "$AllowedSigner = '%s'" % ps_signer, "$AllowedSigner = '%s'" % test_line, "$AllowedSigner")

for name, text in (("install.sh", new_sh), ("install.ps1", new_ps)):
    if sh_id in text:
        die("%s still contains the release key ID" % name)
    if test_id not in text:
        die("%s does not contain the test key ID" % name)

write("install.sh", new_sh)
write("install.ps1", new_ps)
print("test-installers: wrote %s/install.sh and %s/install.ps1 (test key %s, release key %s)" % (out, out, test_id, sh_id))
PY
chmod 0755 "$2/install.sh"
