import { test, expect } from 'bun:test';
import { readFileSync, mkdtempSync, mkdirSync, copyFileSync, writeFileSync, rmSync, symlinkSync } from 'node:fs';
import { join } from 'node:path';
import { spawnSync } from 'node:child_process';

const release = readFileSync('.github/workflows/release.yml', 'utf8');
const linux = readFileSync('.github/workflows/linux-appimage.yml', 'utf8');
const script = readFileSync('scripts/linux-release.sh', 'utf8');
const requiredHooks = [
  'scripts/linux-appimage-build.sh', 'scripts/appimage-apprun.sh',
  'tests/linux/browser-parity.mjs', 'tests/linux/fedora-appimage.sh',
  'tests/linux/appimage-layout.sh', 'tests/linux/fedora-native-run.sh',
  'tests/linux/session-restart.mjs', 'tests/linux/release-smoke.mjs',
  'tests/linux/close-window.c',
];

test('Linux release preflight finds checked-in hooks but does not perform acceptance', () => {
  const result = spawnSync('bash', ['scripts/linux-release.sh', '--check'], { encoding: 'utf8' });
  expect(result.status).toBe(0);
  expect(result.stdout).toBe('');
});

test('hook symlinks and missing hooks cannot enable preflight', () => {
  const root = mkdtempSync(join(process.env.WOMPRAT_RUN_DIR, 'linux-gate-'));
  try {
    mkdirSync(join(root, 'scripts')); mkdirSync(join(root, 'tests/linux'), { recursive: true });
    copyFileSync('scripts/linux-release.sh', join(root, 'scripts/linux-release.sh'));
    writeFileSync(join(root, 'scripts/paths.sh'), 'WOMPRAT_REPO="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"\n');
    for (const hook of requiredHooks) writeFileSync(join(root, hook), '# fixture\n');
    const invoke = () => spawnSync('bash', [join(root, 'scripts/linux-release.sh'), '--check'], { encoding: 'utf8' });
    expect(invoke().status).toBe(0); // Presence only; acceptance is separate.
    for (const hook of requiredHooks) {
      rmSync(join(root, hook));
      symlinkSync(join(root, 'scripts/paths.sh'), join(root, hook));
      expect(invoke().status).toBe(1);
      rmSync(join(root, hook));
      expect(invoke().status).toBe(1);
      writeFileSync(join(root, hook), '# fixture\n');
    }
  } finally { rmSync(root, { recursive: true, force: true }); }
});

test('a failed browser or Fedora acceptance cannot stage release assets', () => {
  const root = mkdtempSync(join(process.env.WOMPRAT_RUN_DIR, 'linux-acceptance-'));
  try {
    mkdirSync(join(root, 'scripts')); mkdirSync(join(root, 'tests/linux'), { recursive: true });
    mkdirSync(join(root, 'bin')); mkdirSync(join(root, 'dist')); mkdirSync(join(root, 'run'));
    copyFileSync('scripts/linux-release.sh', join(root, 'scripts/linux-release.sh'));
    writeFileSync(join(root, 'scripts/paths.sh'), `WOMPRAT_REPO='${root}'\nWOMPRAT_RUN_DIR='${root}/run'\nWOMPRAT_BUILD_DIR='${root}'\n`);
    for (const hook of requiredHooks) writeFileSync(join(root, hook), '# fixture\n');
    writeFileSync(join(root, 'scripts/linux-appimage-build.sh'), 'printf image > "$2"; chmod +x "$2"\n');
    writeFileSync(join(root, 'tests/linux/browser-parity.mjs'), '// invoked through fake Bun to test orchestration only\n');
    writeFileSync(join(root, 'tests/linux/fedora-appimage.sh'), 'exit "${FEDORA_EXIT:-0}"\n');
    writeFileSync(join(root, 'bin/bun'), '#!/usr/bin/env bash\nexit "${PARITY_EXIT:-0}"\n', { mode: 0o755 });
    const invoke = (env) => spawnSync('bash', [join(root, 'scripts/linux-release.sh')], { encoding: 'utf8', env: { ...process.env, PATH: `${root}/bin:${process.env.PATH}`, VERSION: '0.4.5', COMMIT: '534cd67', ...env } });
    for (const vars of [{ PARITY_EXIT: '7' }, { FEDORA_EXIT: '8' }]) {
      expect(invoke(vars).status).not.toBe(0);
      expect(spawnSync('find', [join(root, 'dist'), '-type', 'f'], { encoding: 'utf8' }).stdout).toBe('');
    }
    expect(invoke({}).status).toBe(0);
    expect(readFileSync(join(root, 'dist/LINUX-SHA256SUMS.txt'), 'utf8')).toContain('Womprat-0.4.5-x86_64.AppImage');
    expect(invoke({ VERSION: '../../bad' }).status).toBe(2);
  } finally { rmSync(root, { recursive: true, force: true }); }
});

test('release assets cannot be staged before both acceptance hooks pass', () => {
  const parity = script.indexOf('bun tests/linux/browser-parity.mjs');
  const fedora = script.indexOf('bash tests/linux/fedora-appimage.sh');
  const copy = script.indexOf('cp "$image"');
  expect(parity).toBeGreaterThan(script.indexOf('bash scripts/linux-appimage-build.sh --output'));
  expect(fedora).toBeGreaterThan(parity);
  expect(copy).toBeGreaterThan(fedora);
  expect(script).toContain('--require-release');
  expect(script).toContain('--fedora-version 44');
  expect(script).toContain('set -euo pipefail');
});

test('AppImage helper relocation preserves offsets and fails on unknown WebKit layout', () => {
  const root=mkdtempSync(join(process.env.WOMPRAT_RUN_DIR,'webkit-relocate-'));
  try {
    const old='/usr/lib/x86_64-linux-gnu/webkit2gtk-4.1';
    const file=join(root,'libwebkit.so');
    const original=Buffer.concat([Buffer.from('fixture-prefix'),Buffer.from(old+'\0'),Buffer.from(old+'/injected-bundle/\0'),Buffer.from('fixture-tail')]);
    writeFileSync(file,original);
    const result=spawnSync(process.execPath,['scripts/relocate-webkit.mjs',file],{encoding:'utf8'});
    expect(result.status).toBe(0);
    const relocated=readFileSync(file);
    expect(relocated.length).toBe(original.length);
    expect(relocated.subarray(0,14).toString()).toBe('fixture-prefix');
    expect(relocated.subarray(-12).toString()).toBe('fixture-tail');
    expect(relocated.includes(Buffer.from('/opt/womprat/usr/lib/webkit2gtk-4.1\0'))).toBe(true);
    expect(relocated.includes(Buffer.from('/opt/womprat/usr/lib/webkit2gtk-4.1/injected-bundle/\0'))).toBe(true);
    expect(spawnSync(process.execPath,['scripts/relocate-webkit.mjs',file]).status).not.toBe(0);
    writeFileSync(file,Buffer.concat([original,original]));
    expect(spawnSync(process.execPath,['scripts/relocate-webkit.mjs',file]).status).not.toBe(0);
  } finally {rmSync(root,{recursive:true,force:true})}
  const launcher=readFileSync('scripts/appimage-apprun.sh','utf8');
  expect(launcher).toContain('opt_root=$(readlink -f -- /opt)');
  expect(launcher).toContain('--tmpfs "$opt_root" --ro-bind "$APPDIR" "$opt_root/womprat"');
  expect(launcher).toContain('$APPDIR != "$opt_root/womprat"');
  expect(launcher).toContain('--chdir /opt/womprat /opt/womprat/AppRun');
  expect(launcher).not.toContain('WEBKIT_DISABLE_SANDBOX');
});

test('GnuTLS CA relocation preserves offsets and fails closed on unknown layouts', () => {
  const root=mkdtempSync(join(process.env.WOMPRAT_RUN_DIR,'gnutls-relocate-'));
  try {
    const old='/etc/ssl/certs/ca-certificates.crt';
    const replacement='/opt/womprat/etc/ca-bundle.crt';
    const file=join(root,'libgnutls.so.30');
    const original=Buffer.concat([Buffer.from('gnutls-prefix'),Buffer.from(old+'\0'),Buffer.from('gnutls-tail')]);
    writeFileSync(file,original);
    const result=spawnSync(process.execPath,['scripts/relocate-webkit.mjs','--gnutls',file],{encoding:'utf8'});
    expect(result.status).toBe(0);
    const relocated=readFileSync(file);
    expect(relocated.length).toBe(original.length);
    const offset=Buffer.from('gnutls-prefix').length;
    const expected=Buffer.concat([Buffer.from(replacement),Buffer.alloc(Buffer.from(old+'\0').length-replacement.length)]);
    expect(relocated.subarray(offset,offset+expected.length)).toEqual(expected);
    expect(relocated.subarray(0,offset)).toEqual(Buffer.from('gnutls-prefix'));
    expect(relocated.subarray(offset+expected.length)).toEqual(Buffer.from('gnutls-tail'));

    for(const invalid of [
      Buffer.from('no compiled CA path\0'),
      Buffer.concat([Buffer.from(old+'\0first'),Buffer.from(old+'\0second')]),
    ]){
      writeFileSync(file,invalid);
      expect(spawnSync(process.execPath,['scripts/relocate-webkit.mjs','--gnutls',file],{encoding:'utf8'}).status).not.toBe(0);
      expect(readFileSync(file)).toEqual(invalid);
    }

    const webkit=join(root,'libwebkit.so');
    const webkitOld='/usr/lib/x86_64-linux-gnu/webkit2gtk-4.1';
    writeFileSync(webkit,Buffer.concat([Buffer.from(webkitOld+'\0'),Buffer.from(webkitOld+'/injected-bundle/\0')]));
    writeFileSync(file,original);
    expect(spawnSync(process.execPath,['scripts/relocate-webkit.mjs',webkit,file],{encoding:'utf8'}).status).toBe(0);
    expect(readFileSync(file).length).toBe(original.length);
  } finally {rmSync(root,{recursive:true,force:true})}
});

test('Linux AppImage wires GIO TLS and host CA bundles into the sandbox', () => {
  const build=readFileSync('scripts/linux-appimage-build.sh','utf8');
  const container=readFileSync('scripts/linux-appimage-container.sh','utf8');
  const launcher=readFileSync('scripts/appimage-apprun.sh','utf8');
  const fedora=readFileSync('tests/linux/fedora-appimage.sh','utf8');

  expect(build).toContain('libwebkit2gtk-4.1-dev glib-networking ca-certificates');
  expect(container).toContain('cp -a /usr/lib/x86_64-linux-gnu/gio/modules "$appdir/usr/lib/gio/"');
  expect(container).toContain('[[ -f "$appdir/usr/lib/gio/modules/libgiognutls.so" ]]');
  expect(container.indexOf('cp -a /usr/lib/x86_64-linux-gnu/gio/modules')).toBeLessThan(container.indexOf("while IFS= read -r -d '' elf"));
  expect(container).toContain('cp -L /etc/ssl/certs/ca-certificates.crt "$appdir/etc/ca-bundle.crt"');
  expect(container).toContain('bun scripts/relocate-webkit.mjs --gnutls "$appdir/usr/lib/libgnutls.so.30"');

  const packagedCaGuard=launcher.indexOf('if [[ -f "$APPDIR/etc/ca-bundle.crt" ]]');
  const appMount=launcher.indexOf('--ro-bind "$APPDIR" "$opt_root/womprat"');
  const caMount=launcher.indexOf('--ro-bind "$host_ca" "$opt_root/womprat/etc/ca-bundle.crt"');
  expect(packagedCaGuard).toBeGreaterThan(appMount);
  expect(caMount).toBeGreaterThan(packagedCaGuard);
  expect(launcher).toContain('SSL_CERT_FILE:-');
  expect(launcher).toContain('[[ -f "$SSL_CERT_FILE" && -r "$SSL_CERT_FILE" ]]');
  expect(launcher).toContain('[[ -f "$candidate" && -r "$candidate" ]]');
  for(const path of ['/etc/ssl/certs/ca-certificates.crt','/etc/pki/tls/certs/ca-bundle.crt','/etc/ssl/ca-bundle.pem','/etc/pki/ca-trust/extracted/pem/tls-ca-bundle.crt']) expect(launcher).toContain(path);
  const bwrap=launcher.indexOf('exec /usr/bin/bwrap');
  const gio=launcher.indexOf('export GIO_MODULE_DIR="$APPDIR/usr/lib/gio/modules"');
  expect(gio).toBeGreaterThan(bwrap);

  expect(fedora).toContain('[[ -f squashfs-root/usr/lib/gio/modules/libgiognutls.so && -f squashfs-root/etc/ca-bundle.crt ]]');
  expect(fedora).toContain('grep -aFq "/opt/womprat/etc/ca-bundle.crt" squashfs-root/usr/lib/libgnutls.so.30');
  expect(fedora).toContain('if grep -aFq "/etc/ssl/certs/ca-certificates.crt" squashfs-root/usr/lib/libgnutls.so.30;then');
  expect(fedora).toContain('if grep -qE "guittest|main.debugBuild=1" "$WOMPRAT_RUN_DIR/release-build-settings.txt";then');
  expect(fedora).not.toContain('\n ! grep ');

  const caGuard=fedora.match(/if grep -aFq "\/etc\/ssl\/certs\/ca-certificates\.crt" squashfs-root\/usr\/lib\/libgnutls\.so\.30;then\n[\s\S]*?\n fi/);
  expect(caGuard).not.toBeNull();
  const root=mkdtempSync(join(process.env.WOMPRAT_RUN_DIR,'fedora-ca-preflight-'));
  try {
    mkdirSync(join(root,'squashfs-root/usr/lib'),{recursive:true});
    const gnutls=join(root,'squashfs-root/usr/lib/libgnutls.so.30');
    writeFileSync(gnutls,Buffer.from('/etc/ssl/certs/ca-certificates.crt\0'));
    const failed=spawnSync('bash',['-c',`set -euo pipefail\ncd "$1"\n${caGuard[0]}`,'bash',root],{encoding:'utf8'});
    expect(failed.status).not.toBe(0);
    expect(failed.stderr).toContain('Unrelocated GnuTLS CA bundle path in AppImage');
    writeFileSync(gnutls,Buffer.from('/opt/womprat/etc/ca-bundle.crt\0'));
    expect(spawnSync('bash',['-c',`set -euo pipefail\ncd "$1"\n${caGuard[0]}`,'bash',root],{encoding:'utf8'}).status).toBe(0);
  } finally {rmSync(root,{recursive:true,force:true})}

  const layout=readFileSync('tests/linux/appimage-layout.sh','utf8');
  expect(layout).toContain('EXPECTED_CA_FILE="$fixture/host-ca.crt"');
  expect(layout).toContain('SSL_CERT_FILE="$fixture/ca-directory"');
  expect(layout).toContain('cmp -s /opt/womprat/etc/ca-bundle.crt "$EXPECTED_CA_FILE"');

  const native=readFileSync('tests/linux/fedora-native-run.sh','utf8');
  const capture=native.indexOf("printf 'Capturing packaged native backtrace");
  const kill=native.indexOf('kill "$pid"',capture);
  const wait=native.indexOf('wait "$pid"',kill);
  const gdb=native.indexOf('timeout 45 dbus-run-session -- /usr/bin/bwrap',capture);
  expect(kill).toBeGreaterThan(capture);
  expect(wait).toBeGreaterThan(kill);
  expect(gdb).toBeGreaterThan(wait);
  expect(native).toContain('--ro-bind "$host_ca" "$opt_root/womprat/etc/ca-bundle.crt"');
  expect(native).toContain("-ex 'set environment GIO_MODULE_DIR /opt/womprat/usr/lib/gio/modules'");
});

test('CI wires main/PR/release parity gates and separate accepted checksums', () => {
  expect(linux).toContain('branches: [main]');
  expect(linux).toContain('pull_request:');
  expect(linux).toContain('workflow_call:');
  expect(linux.indexOf('run: make linux-release-check')).toBeLessThan(linux.indexOf('actions/setup-go'));
  expect(linux).toContain('name: linux-appimage-release');
  expect(release).toContain('uses: ./.github/workflows/linux-appimage.yml');
  expect(release).toContain('needs: [linux-appimage, build-release]');
  expect(release).toContain('sha256sum --check LINUX-SHA256SUMS.txt');
  expect(release).toContain('fail_on_unmatched_files: true');
  expect(linux).not.toContain('continue-on-error');
  expect(readFileSync('Makefile', 'utf8').split('linux-gui:')[1].split('darwin:')[0]).not.toContain('main.debugBuild=1');
});

// Record-only profiling must not start a GUI after the app exits.
test("native profiler is noninteractive and accepts Fedora compression", () => {
 const runner=readFileSync("tests/linux/fedora-native-run.sh","utf8");
 expect(runner).toContain("heaptrack --record-only -o");
 expect(runner).toContain("-name '*.zst'");
 expect(runner).toContain("heaptrack_print -f");
 expect(runner).toContain("--call-graph dwarf,8192");
});

test('CPU collector privilege is not inherited by the GUI', () => {
 const container=readFileSync('tests/linux/fedora-appimage.sh','utf8');
 const native=readFileSync('tests/linux/fedora-native-run.sh','utf8');
 expect(container).toContain('setcap cap_perfmon=ep /usr/bin/perf');
 expect(native).toContain('^CapEff:[[:space:]]+0+$');
 expect(native).toContain('[[ $(id -u) != 0 ]]');
 expect(container).not.toContain('sysctl -w');
});

test('native app links use the existing shell panel routing', () => {
 expect(readFileSync('cmd/womprat/gui_linux.go','utf8')).toContain('window.wompratOpenSpecialURL(%s)');
 expect(readFileSync('cmd/womprat/frontend/index.html','utf8')).toContain('window.wompratOpenSpecialURL = openSpecialURL');
});

test('Fedora Atomic layout regression gates main/PR CI and release publication', () => {
 const fedora=readFileSync('tests/linux/fedora-appimage.sh','utf8');
 const native=readFileSync('tests/linux/fedora-native-run.sh','utf8');
 const layout=readFileSync('tests/linux/appimage-layout.sh','utf8');
 for (const hook of requiredHooks) expect(script).toContain(`  ${hook}\n`);
 const regression=fedora.indexOf('bash "$stage/source/tests/linux/appimage-layout.sh"');
 const atomic=fedora.indexOf("step='Fedora Atomic /opt layout'");
 const acceptance=fedora.indexOf('bash "$stage/source/tests/linux/fedora-native-run.sh"');
 expect(regression).toBeGreaterThan(0);
 expect(atomic).toBeGreaterThan(regression);
 expect(acceptance).toBeGreaterThan(atomic);
 expect(fedora).toContain('ln -s var/opt /opt');
 expect(fedora).toContain('dst=/usr/local/go,readonly');
 expect(layout).toContain('for layout in directory absolute-symlink relative-symlink;do');
 expect(layout).toContain('runuser -u "$user"');
 expect(native).toContain('bun tests/linux/session-restart.mjs "$image"');
 expect(linux).toContain('make linux-appimage VERSION="$version"');
 expect(linux.indexOf('name: Upload accepted Linux release assets')).toBeGreaterThan(linux.indexOf('make linux-appimage VERSION='));
 expect(release).toContain('uses: ./.github/workflows/linux-appimage.yml');
 expect(release).toContain('needs: [linux-appimage, build-release]');
 expect(release.indexOf('sha256sum --check LINUX-SHA256SUMS.txt')).toBeLessThan(release.indexOf('name: Publish accepted Linux assets'));
});
