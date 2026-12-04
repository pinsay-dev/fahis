import { test } from 'node:test';
import assert from 'node:assert/strict';
import { spawn, spawnSync } from 'node:child_process';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const here = path.dirname(fileURLToPath(import.meta.url));
const wrapperSrc = path.resolve(here, '..');
const skip = process.platform === 'win32';
const key = process.platform + '-' + process.arch;
const pkgName = '@pinsay/fahis-' + key;

// Builds <tmp>/node_modules/@pinsay/fahis (wrapper copy) and, when script is given, the fake platform package.
function setup(script, mode = 0o755) {
  const tmp = fs.mkdtempSync(path.join(os.tmpdir(), 'fahis-launcher-'));
  const wrap = path.join(tmp, 'node_modules/@pinsay/fahis');
  fs.mkdirSync(path.join(wrap, 'bin'), { recursive: true });
  fs.copyFileSync(path.join(wrapperSrc, 'bin/fahis.js'), path.join(wrap, 'bin/fahis.js'));
  fs.copyFileSync(path.join(wrapperSrc, 'package.json'), path.join(wrap, 'package.json'));
  if (script !== undefined) {
    const pkg = path.join(tmp, 'node_modules', pkgName);
    fs.mkdirSync(path.join(pkg, 'bin'), { recursive: true });
    fs.writeFileSync(path.join(pkg, 'package.json'), JSON.stringify({ name: pkgName, version: '0.0.0' }));
    fs.writeFileSync(path.join(pkg, 'bin/fahis'), script, { mode });
    fs.chmodSync(path.join(pkg, 'bin/fahis'), mode);
  }
  return { tmp, launcher: path.join(wrap, 'bin/fahis.js') };
}

test('arguments arrive verbatim', { skip }, () => {
  const { tmp, launcher } = setup('#!/bin/sh\nfor a in "$@"; do printf "%s\\0" "$a"; done > "$OUT"\n');
  const outFile = path.join(tmp, 'args.out');
  const args = ['a b', `it's "q"`, 'x;y', '$(x)', '`id`', ''];
  const r = spawnSync(process.execPath, [launcher, ...args], { env: { ...process.env, OUT: outFile } });
  assert.equal(r.status, 0, r.stderr.toString());
  const got = fs.readFileSync(outFile, 'utf8').split('\0');
  got.pop();
  assert.deepEqual(got, args);
});

test('exit code is forwarded', { skip }, () => {
  const { launcher } = setup('#!/bin/sh\nexit 7\n');
  const r = spawnSync(process.execPath, [launcher]);
  assert.equal(r.status, 7);
});

test('SIGTERM reaches the child and the launcher ends', { skip }, async () => {
  const { tmp, launcher } = setup(
    '#!/bin/sh\ntrap \'echo term > "$MARK"; exit 143\' TERM\necho ready > "$READY"\nwhile :; do sleep 0.1; done\n');
  const mark = path.join(tmp, 'mark');
  const ready = path.join(tmp, 'ready');
  const p = spawn(process.execPath, [launcher], { env: { ...process.env, MARK: mark, READY: ready }, stdio: 'ignore' });
  const done = new Promise((resolve) => p.on('exit', (code, signal) => resolve({ code, signal })));
  for (let i = 0; i < 100 && !fs.existsSync(ready); i++) await new Promise((r) => setTimeout(r, 50));
  assert.ok(fs.existsSync(ready), 'fake child did not start');
  p.kill('SIGTERM');
  const res = await Promise.race([done, new Promise((r) => setTimeout(() => r('timeout'), 10000))]);
  assert.notEqual(res, 'timeout', 'launcher did not end');
  assert.ok(fs.existsSync(mark), 'child did not receive SIGTERM');
  assert.equal(res.code, 143);
});

test('a child killed by SIGTERM makes the launcher end by SIGTERM', { skip }, async () => {
  const { tmp, launcher } = setup('#!/bin/sh\necho ready > "$READY"\nexec sleep 30\n');
  const ready = path.join(tmp, 'ready');
  const p = spawn(process.execPath, [launcher], { env: { ...process.env, READY: ready }, stdio: 'ignore' });
  const done = new Promise((resolve) => p.on('exit', (code, signal) => resolve({ code, signal })));
  try {
    for (let i = 0; i < 100 && !fs.existsSync(ready); i++) await new Promise((r) => setTimeout(r, 50));
    assert.ok(fs.existsSync(ready), 'fake child did not start');
    await new Promise((r) => setTimeout(r, 200));
    p.kill('SIGTERM');
    const res = await Promise.race([done, new Promise((r) => setTimeout(() => r('timeout'), 10000))]);
    assert.notEqual(res, 'timeout', 'launcher did not end');
    assert.equal(res.signal, 'SIGTERM');
    assert.equal(p.signalCode, 'SIGTERM');
    assert.equal(res.code, null);
  } finally {
    p.kill('SIGKILL');
    fs.rmSync(tmp, { recursive: true, force: true });
  }
});

test('missing platform package fails with the exact first line', { skip }, () => {
  const { launcher } = setup(undefined);
  const r = spawnSync(process.execPath, [launcher]);
  assert.equal(r.status, 1);
  assert.equal(r.stderr.toString().split('\n')[0], `fahis: the platform package ${pkgName} is not installed.`);
});

test('a binary without the x bit is chmod-ed and runs', { skip }, () => {
  const { launcher } = setup('#!/bin/sh\nexit 5\n', 0o644);
  const r = spawnSync(process.execPath, [launcher]);
  assert.equal(r.status, 5, r.stderr.toString());
});
