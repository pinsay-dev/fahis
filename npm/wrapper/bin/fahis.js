#!/usr/bin/env node
'use strict';

const fs = require('fs');
const os = require('os');
const { spawn } = require('child_process');

const PACKAGES = {
  'darwin-arm64': '@pinsay/fahis-darwin-arm64',
  'darwin-x64': '@pinsay/fahis-darwin-x64',
  'linux-arm64': '@pinsay/fahis-linux-arm64',
  'linux-x64': '@pinsay/fahis-linux-x64',
  'win32-arm64': '@pinsay/fahis-win32-arm64',
  'win32-x64': '@pinsay/fahis-win32-x64',
};

const key = process.platform + '-' + process.arch;
const pkg = PACKAGES[key];
if (!pkg) {
  process.stderr.write('fahis: unsupported platform ' + key + '. Supported: ' + Object.keys(PACKAGES).join(', ') + '\n');
  process.exit(1);
}

const exe = process.platform === 'win32' ? 'fahis.exe' : 'fahis';
let bin;
try {
  bin = require.resolve(pkg + '/bin/' + exe);
} catch (e) {
  process.stderr.write(
    'fahis: the platform package ' + pkg + ' is not installed.\n' +
    'It is an optionalDependency of @pinsay/fahis and must match this version.\n' +
    'Reinstall without --omit=optional or --no-optional (for example: npm install --include=optional).\n' +
    'Fahis never downloads binaries at run time.\n');
  process.exit(1);
}

if (process.platform !== 'win32') {
  try {
    fs.accessSync(bin, fs.constants.X_OK);
  } catch (e) {
    try {
      fs.chmodSync(bin, 0o755);
    } catch (e2) {
      process.stderr.write('fahis: ' + bin + ' is not executable and could not be made executable: ' + e2.message + '\n' +
        'Fix its permissions (chmod +x) or reinstall @pinsay/fahis.\n');
      process.exit(1);
    }
  }
}

const child = spawn(bin, process.argv.slice(2), { stdio: 'inherit', shell: false, windowsHide: true });

const handlers = {};
for (const sig of ['SIGINT', 'SIGTERM', 'SIGHUP', 'SIGQUIT', 'SIGBREAK']) {
  if (!(sig in os.constants.signals)) continue;
  handlers[sig] = () => {
    try { child.kill(sig); } catch (e) { /* child already gone */ }
  };
  process.on(sig, handlers[sig]);
}

child.on('error', (e) => {
  process.stderr.write('fahis: failed to start ' + bin + ': ' + e.message + '\n');
  process.exit(1);
});

child.on('exit', (code, signal) => {
  if (signal) {
    if (handlers[signal]) process.removeListener(signal, handlers[signal]);
    process.kill(process.pid, signal);
  } else {
    process.exit(code === null ? 1 : code);
  }
});
