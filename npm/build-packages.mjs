// Builds the @pinsay/fahis wrapper and six platform packages from GoReleaser archives.
// Usage: node npm/build-packages.mjs --dist <dir> --version <v> --out <dir>
import { execFileSync } from 'node:child_process';
import { createHash } from 'node:crypto';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');

const TARGETS = [
  { goos: 'darwin', goarch: 'arm64', os: 'darwin', cpu: 'arm64' },
  { goos: 'darwin', goarch: 'amd64', os: 'darwin', cpu: 'x64' },
  { goos: 'linux', goarch: 'arm64', os: 'linux', cpu: 'arm64' },
  { goos: 'linux', goarch: 'amd64', os: 'linux', cpu: 'x64' },
  { goos: 'windows', goarch: 'amd64', os: 'win32', cpu: 'x64' },
  { goos: 'windows', goarch: 'arm64', os: 'win32', cpu: 'arm64' },
];
const REPOSITORY = { type: 'git', url: 'git+https://github.com/pinsay-dev/fahis.git' };

function fail(msg) {
  process.stderr.write('build-packages: ' + msg + '\n');
  process.exit(1);
}

function parseArgs(argv) {
  const out = {};
  for (let i = 0; i < argv.length; i += 2) {
    const k = argv[i];
    if (!['--dist', '--version', '--out'].includes(k) || argv[i + 1] === undefined) {
      fail('usage: node npm/build-packages.mjs --dist <dir> --version <v> --out <dir>');
    }
    out[k.slice(2)] = argv[i + 1];
  }
  for (const k of ['dist', 'version', 'out']) if (!out[k]) fail('missing --' + k);
  if (!/^\d+\.\d+\.\d+(-[0-9A-Za-z.-]+)?$/.test(out.version)) fail('invalid version ' + out.version);
  return out;
}

function sha256(file) {
  return createHash('sha256').update(fs.readFileSync(file)).digest('hex');
}

function writeJSON(file, obj) {
  fs.writeFileSync(file, JSON.stringify(obj, null, 2) + '\n');
}

const args = parseArgs(process.argv.slice(2));
const dist = path.resolve(args.dist);
const out = path.resolve(args.out);
const version = args.version;

const sumsFile = path.join(dist, 'checksums.txt');
if (!fs.existsSync(sumsFile)) fail('missing ' + sumsFile);
const sums = new Map();
for (const line of fs.readFileSync(sumsFile, 'utf8').split('\n')) {
  const m = /^([0-9a-fA-F]{64})\s+(\S+)$/.exec(line.trim());
  if (m) sums.set(m[2], m[1].toLowerCase());
}

fs.rmSync(path.join(out, 'staging'), { recursive: true, force: true });
fs.mkdirSync(out, { recursive: true });
const tarballs = [];
const npmCmd = process.platform === 'win32' ? 'npm.cmd' : 'npm';

function copyLegal(dir) {
  for (const f of ['LICENSE', 'NOTICE']) fs.copyFileSync(path.join(root, f), path.join(dir, f));
}

function pack(dir) {
  const stdout = execFileSync(npmCmd, ['pack', '--pack-destination', out], { cwd: dir, encoding: 'utf8' });
  const name = stdout.trim().split('\n').pop().trim();
  tarballs.push(path.join(out, name));
}

for (const t of TARGETS) {
  const win = t.goos === 'windows';
  const archive = path.join(dist, `fahis_${version}_${t.goos}_${t.goarch}.${win ? 'zip' : 'tar.gz'}`);
  const name = path.basename(archive);
  if (!fs.existsSync(archive)) fail('missing archive ' + archive);
  const want = sums.get(name);
  if (!want) fail('no checksum line for ' + name);
  const got = sha256(archive);
  if (got !== want) fail(`checksum mismatch for ${name}: expected ${want}, got ${got}`);

  const pkgDir = path.join(out, 'staging', `fahis-${t.os}-${t.cpu}`);
  const binDir = path.join(pkgDir, 'bin');
  fs.mkdirSync(binDir, { recursive: true });
  const exe = win ? 'fahis.exe' : 'fahis';
  if (win) execFileSync('unzip', ['-o', '-j', archive, exe, '-d', binDir], { stdio: 'pipe' });
  else execFileSync('tar', ['-xzf', archive, '-C', binDir, exe], { stdio: 'pipe' });
  if (!fs.existsSync(path.join(binDir, exe))) fail('binary not extracted from ' + name);
  fs.chmodSync(path.join(binDir, exe), 0o755);

  writeJSON(path.join(pkgDir, 'package.json'), {
    name: `@pinsay/fahis-${t.os}-${t.cpu}`,
    version,
    description: `Fahis CLI binary for ${t.os} ${t.cpu}`,
    license: 'Apache-2.0',
    repository: REPOSITORY,
    os: [t.os],
    cpu: [t.cpu],
    files: ['bin/', 'LICENSE', 'NOTICE', 'README.md'],
    preferUnplugged: true,
    publishConfig: { access: 'public' },
  });
  fs.writeFileSync(path.join(pkgDir, 'README.md'), 'Platform binary for @pinsay/fahis.\nInstall @pinsay/fahis instead.\n');
  copyLegal(pkgDir);
  pack(pkgDir);
}

const wrapDir = path.join(out, 'staging', 'fahis');
fs.mkdirSync(path.join(wrapDir, 'bin'), { recursive: true });
fs.copyFileSync(path.join(root, 'npm/wrapper/bin/fahis.js'), path.join(wrapDir, 'bin/fahis.js'));
fs.chmodSync(path.join(wrapDir, 'bin/fahis.js'), 0o755);
fs.copyFileSync(path.join(root, 'npm/wrapper/README.md'), path.join(wrapDir, 'README.md'));
copyLegal(wrapDir);
const wrapper = JSON.parse(fs.readFileSync(path.join(root, 'npm/wrapper/package.json'), 'utf8'));
wrapper.version = version;
for (const k of Object.keys(wrapper.optionalDependencies)) wrapper.optionalDependencies[k] = version;
writeJSON(path.join(wrapDir, 'package.json'), wrapper);
pack(wrapDir);

for (const t of tarballs) process.stdout.write(t + '\n');
