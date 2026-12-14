""" Tests for the host OS build: os/build argument checks, the pinned inputs and scripts, and (opt in, needs root, LXC, network and
QEMU) a real build of this machine's architecture with os/tests/check-image and os/tests/qemu-boot on the result """
import os
import pathlib
import platform
import re
import shutil
import subprocess
import sys

import pytest

OS = pathlib.Path(__file__).resolve().parent.parent / 'os'
ARCH = {'x86_64': 'x86_64', 'aarch64': 'arm64'}.get(platform.machine(), 'unsupported')


def run(*args, **kw):
  return subprocess.run([str(a) for a in args], capture_output=True, text=True, check=False, **kw)


# os/build argument checks that need no root and no LXC


def test_build_help():
  p = run(OS / 'build', '--help')
  assert p.returncode == 0 and '--arch' in p.stdout and '--extra-keys' in p.stdout


def test_build_rejects_unknown_option_arch_and_alpine():
  assert run(OS / 'build', '--bogus').returncode == 2
  other = 'arm64' if ARCH == 'x86_64' else 'x86_64'
  p = run(OS / 'build', '--arch', other)
  assert p.returncode == 1 and 'does not match this machine' in p.stderr
  assert run(OS / 'build', '--arch', 'riscv').returncode == 1
  p = run(OS / 'build', '--alpine', 'edge')
  assert p.returncode == 1 and 'bad --alpine' in p.stderr


def test_build_needs_root():
  if os.geteuid() == 0:
    pytest.skip('already root')
  p = run(OS / 'build')
  assert p.returncode == 1 and 'must run as root' in p.stderr


@pytest.mark.parametrize('aid', ['OS_BUILD_TEST_BAD_UPDATER', 'OS_BUILD_TEST_TRIAL_HANG', 'OS_BUILD_TEST_PRIVILEGED_LXC'])
def test_build_refuses_test_aids_for_a_release_build(aid):
  # a release-style version without the throwaway --extra-keys key must never get a test aid (before the root check, so no root is needed)
  p = subprocess.run([str(OS / 'build'), '--version', '1.2.3'], capture_output=True, text=True, check=False, env={**os.environ, aid: '1'})
  assert p.returncode == 1 and 'OS_BUILD_TEST_* aids' in p.stderr and 'must run as root' not in p.stderr


def test_build_refuses_foreign_out_directory(tmp_path):
  # the root-run cleanup must never touch a directory os/build did not create
  sudo = [] if os.geteuid() == 0 else ['sudo', '-n']
  if (sudo and subprocess.run([*sudo, 'true'], check=False).returncode != 0) or shutil.which('lxc-start') is None:
    pytest.skip('needs root or passwordless sudo, and lxc')
  (tmp_path / 'precious').write_text('x', encoding='utf-8')
  for out in (tmp_path, pathlib.Path('/')):
    p = run(*sudo, 'env', 'OS_BUILD_PRIVILEGED=1', OS / 'build', '--out', out)
    assert p.returncode == 1 and ('not empty' in p.stderr or 'refusing --out /' in p.stderr), p.stderr
  assert (tmp_path / 'precious').exists() and not (tmp_path / '.amplipi-os-build').exists()


# pinned inputs


def test_pins_and_package_lists():
  assert re.fullmatch(r'3\.\d+', (OS / 'ALPINE_VERSION').read_text(encoding='utf-8').strip())
  for name in ('common', 'arm64', 'x86_64', 'build', 'build-x86_64'):
    pk = [ln for ln in (OS / 'packages' / name).read_text(encoding='utf-8').splitlines() if ln and not ln.startswith('#')]
    assert pk and all(re.fullmatch(r'[a-z0-9][a-z0-9._+-]*', p) for p in pk), name
  common = (OS / 'packages/common').read_text(encoding='utf-8').split()
  assert 'eudev' in common and 'lxc' in common and 'lxcfs' in common and 'python3' not in common and 'dropbear' in common
  # nothing may be installed in the image that the spec keeps out of it
  assert not {'python3', 'gcc', 'incus', 'podman', 'docker'} & set(common)


def test_alpine_keys_are_present():
  keys = OS / 'keys/alpine'
  assert len(list(keys.glob('*.rsa.pub'))) >= 5 and (keys / 'alpine-release-ncopa.asc').exists()
  assert 'BEGIN PGP PUBLIC KEY BLOCK' in (keys / 'alpine-release-ncopa.asc').read_text(encoding='utf-8')


def test_initramfs_module_lists():
  for name in ('common', 'x86_64', 'arm64'):
    assert (OS / 'initramfs' / f'modules.{name}').exists()
  common = (OS / 'initramfs/modules.common').read_text(encoding='utf-8').split()
  assert {'squashfs', 'overlay'} <= set(common)
  x86 = (OS / 'initramfs/modules.x86_64').read_text(encoding='utf-8').split()
  assert {'virtio_blk', 'nvme', 'ahci', 'sd_mod', 'usb_storage', 'xhci_pci', 'ext4', 'vfat'} <= set(x86)


def test_rootfs_services_are_executable_and_openrc():
  for f in (OS / 'rootfs/etc/init.d').iterdir():
    assert os.access(f, os.X_OK) and f.read_text(encoding='utf-8').startswith('#!/sbin/openrc-run'), f
  updater = (OS / 'rootfs/etc/init.d/amplipi-updater').read_text(encoding='utf-8')
  assert 'supervisor=supervise-daemon' in updater and 'respawn_max=0' in updater and 'RC_RUNLEVEL' in updater
  assert 'amplipi-updater' in (OS / 'assemble').read_text(encoding='utf-8').split('enable default')[1].splitlines()[0]
  rules = (OS / 'rootfs/etc/udev/rules.d/90-amplipi-container.rules').read_text(encoding='utf-8')
  assert all(f'"{g}"' in rules for g in ('100999', '100998', '100997', '100020', '100029', '100046'))
  assert (OS / 'rootfs/etc/doas.d/amplipi.conf').read_text(encoding='utf-8').strip() == 'permit persist :wheel'
  assert '-p 2222 -w' in (OS / 'rootfs/etc/conf.d/dropbear').read_text(encoding='utf-8')
  assert (OS / 'rootfs/etc/subuid').read_text(encoding='utf-8').strip() == 'root:100000:65536'


def test_init_is_valid_shell_and_logs_every_step():
  init = OS / 'initramfs/init'
  assert subprocess.run(['sh', '-n', str(init)], check=False).returncode == 0
  text = init.read_text(encoding='utf-8')
  assert 'amplipi-init:' in text and '/dev/kmsg' in text and 'exec switch_root /newroot /sbin/init' in text
  assert 'size=64m' in text and 'mkfs' not in text, 'the overlay upper is capped at 64 MiB and init never formats'


def test_partition_script_never_formats_a_signature():
  script = OS / 'initramfs/partition.sh'
  assert subprocess.run(['sh', '-n', str(script)], check=False).returncode == 0
  text = script.read_text(encoding='utf-8')
  code = '\n'.join(ln for ln in text.splitlines() if not ln.lstrip().startswith('#'))
  # one place formats, and it probes again right before; nothing wipes, deletes or resizes
  assert code.count('pt_run mke2fs') == 2 and code.count('pt_format_data') == 2 and 'mkfs' not in code
  assert code.index('sig=$(pt_probe') < code.index('pt_run mke2fs') and '!= none' in code
  for word in ('wipefs', 'sfdisk --delete', '--delete', 'resizepart', 'sfdisk -N', ' dd '):
    assert word not in code, word
  assert 'AMPLIPI_PARTITION_STOP_AFTER' in code and code.count('pt_standalone" = 1') >= 2
  init = (OS / 'initramfs/init').read_text(encoding='utf-8')
  assert 'amplipi_partition' in init and 'PARTITION_REFUSED' in init
  build = (OS / 'initramfs/build-initramfs').read_text(encoding='utf-8')
  assert 'partition.sh' in build and 'wipefs' not in build


def test_trial_hook_arms_the_watchdog_and_never_stops_init():
  hook = OS / 'initramfs/trial.sh'
  assert subprocess.run(['sh', '-n', str(hook)], check=False).returncode == 0
  code = '\n'.join(ln for ln in hook.read_text(encoding='utf-8').splitlines() if not ln.lstrip().startswith('#'))
  # init runs with set -e: every command that may fail is guarded, the watchdog is armed with 300 s and never stopped (no V)
  assert '/bin/amplipi-wdarm 300' in code and "'V'" not in code and 'exit' not in code and 'fail ' not in code
  assert code.count('insmod') == 1 and '|| true' in code
  init = (OS / 'initramfs/init').read_text(encoding='utf-8')
  assert init.index('. /lib/amplipi/trial.sh') < init.index('amplipi_partition "/dev/$disk"'), 'the watchdog is armed before partitioning can hang'
  assert 'if [ "$trial" = 1 ] && [ -f /lib/amplipi/trial.sh ]' in init and 'echo "$disk" > /run/amplipi/disk' in init
  build = (OS / 'initramfs/build-initramfs').read_text(encoding='utf-8')
  assert 'amplipi-wdarm' in build and 'modules.wdt' in build and 'modules.load' in build
  assert 'iTCO_wdt' in (OS / 'initramfs/modules.wdt.x86_64').read_text(encoding='utf-8')
  # the watchdog drivers are not in the list every boot loads
  assert 'wdt' not in (OS / 'initramfs/modules.x86_64').read_text(encoding='utf-8') and 'softdog' not in (OS / 'initramfs/modules.x86_64').read_text(encoding='utf-8')
  # the test aids exist only as opt-in environment variables, never defaults
  assert 'OS_BUILD_TEST_BAD_UPDATER:-0' in (OS / 'build').read_text(encoding='utf-8')


def test_partition_script_usage():
  script = OS / 'initramfs/partition.sh'
  assert run('sh', script).returncode == 2
  assert run('sh', script, '--disk', '/nonexistent', '--arch', 'x86_64').returncode == 1
  assert run('sh', script, '--disk', '/dev/null', '--arch', 'riscv').returncode == 1


@pytest.mark.parametrize('arch', ['x86_64', 'arm64'])
def test_partition_script_on_image_files(arch):
  # os/tests/test-partition.sh: FRESH, DONE, HALF, power cuts, UNKNOWN layouts and failing tools, on 4 GiB sparse image files
  p = run(OS / 'tests/test-partition.sh', '--arch', arch)
  if p.returncode == 77:
    pytest.skip(p.stdout.strip())
  assert p.returncode == 0 and p.stdout.rstrip().splitlines()[-1].startswith('PASS'), p.stdout[-3000:] + p.stderr[-2000:]


@pytest.mark.skipif(shutil.which('shellcheck') is None, reason='shellcheck not installed')
@pytest.mark.parametrize('script', ['build', 'assemble', 'initramfs/build-initramfs', 'initramfs/partition.sh', 'initramfs/trial.sh', 'tests/qemu-boot', 'tests/check-image',
                                    'tests/test-partition.sh'])
def test_shellcheck(script):
  assert subprocess.run(['shellcheck', '-S', 'warning', str(OS / script)], check=False).returncode == 0


# a real build: opt in with AMPLIPI_OS_BUILD_TEST=1 (root or passwordless sudo, lxc, network, about 5 minutes); on hosts that cannot
# start unprivileged LXC containers also set OS_BUILD_PRIVILEGED=1 (see os/README.md)


@pytest.fixture(scope='module')
def built(tmp_path_factory):
  if os.environ.get('AMPLIPI_OS_BUILD_TEST') != '1':
    pytest.skip('set AMPLIPI_OS_BUILD_TEST=1 to build an image (needs root, LXC and network)')
  if ARCH == 'unsupported' or shutil.which('lxc-start') is None:
    pytest.skip('needs an x86_64 or arm64 machine with lxc installed')
  sudo = [] if os.geteuid() == 0 else ['sudo', '-n']
  if sudo and subprocess.run([*sudo, 'true'], check=False).returncode != 0:
    pytest.skip('needs root or passwordless sudo')
  out = tmp_path_factory.mktemp('os-build')
  env = ['env', *(f'{k}={os.environ[k]}' for k in ('OS_BUILD_PRIVILEGED',) if k in os.environ)]
  (out / 'keys').mkdir()
  (out / 'keys/test-key.pub').write_text('dGhyb3dhd2F5\n', encoding='utf-8')  # stands in for a release public key
  p = run(*sudo, *env, OS / 'build', '--version', '0.0.0-test', '--out', out / 'out', '--extra-keys', out / 'keys')
  assert p.returncode == 0, p.stdout[-3000:] + p.stderr[-3000:]
  return out / 'out'


def test_built_image_passes_check_image(built):
  base = f'amplipi-os-0.0.0-test-{ARCH}'
  p = run(OS / 'tests/check-image', built / f'{base}.img', built / f'{base}-slot.tar')
  assert p.returncode == 0 and p.stdout.rstrip().endswith('PASS'), p.stdout
  assert 'test-key.pub' in p.stdout, '--extra-keys did not reach /etc/amplipi-updater/keys'
  sums = (built / 'SHA256SUMS').read_text(encoding='utf-8')
  assert f'{base}.img' in sums and f'{base}.img.zst' in sums and f'{base}-slot.tar' in sums
  p = run('sha256sum', '-c', 'SHA256SUMS', cwd=built)
  assert p.returncode == 0, p.stdout + p.stderr


@pytest.mark.parametrize('mode', [None, '--with-data', '--refused'])
def test_built_image_boots_in_qemu(built, mode):
  if ARCH != 'x86_64':
    pytest.skip('only the x86_64 image boots in QEMU; arm64 needs a Compute Module 3+ (os/HARDWARE_TEST.md)')
  args = [mode] if mode else []
  p = run(OS / 'tests/qemu-boot', built / 'amplipi-os-0.0.0-test-x86_64.img', '--timeout', '600', *args)
  if p.returncode == 77:
    pytest.skip(p.stdout.strip())
  assert p.returncode == 0 and p.stdout.rstrip().endswith('PASS'), p.stdout


# the updater against real LXC: opt in with AMPLIPI_UPDATER_LXC_IMAGE=<container image tarball> (root, lxc, go, about 25 minutes; the
# script refuses to run outside a claude_sandbox container). It stands in for os/tests/updater-qemu on machines without /dev/kvm.


def test_updater_against_real_lxc():
  image = os.environ.get('AMPLIPI_UPDATER_LXC_IMAGE')
  if not image:
    pytest.skip('set AMPLIPI_UPDATER_LXC_IMAGE to a container image tarball (container/build) to run the updater against real LXC')
  sudo = [] if os.geteuid() == 0 else ['sudo', '-n', 'env', f'PATH={os.environ["PATH"]}']
  p = run(*sudo, sys.executable, OS / 'tests/updater-lxc', image, timeout=3600)
  if p.returncode == 77:
    pytest.skip(p.stdout.strip())
  assert p.returncode == 0 and p.stdout.rstrip().endswith('PASS'), p.stdout[-3000:]


# A/B updates in QEMU: opt in with AMPLIPI_OS_AB_TEST=1 (root or passwordless sudo, LXC, network, QEMU+OVMF, go, the repo venv; about 40
# minutes under TCG: five OS builds and about 30 minutes of VM time). Not part of AMPLIPI_OS_BUILD_TEST.


def test_ab_updates_in_qemu(tmp_path):
  if os.environ.get('AMPLIPI_OS_AB_TEST') != '1':
    pytest.skip('set AMPLIPI_OS_AB_TEST=1 to build five OS versions and run the A/B scenarios in QEMU (os/tests/ab-qemu)')
  if ARCH != 'x86_64' or shutil.which('lxc-start') is None or shutil.which('qemu-system-x86_64') is None:
    pytest.skip('needs an x86_64 machine with lxc and qemu-system-x86_64')
  sudo = [] if os.geteuid() == 0 else ['sudo', '-n']
  if sudo and subprocess.run([*sudo, 'true'], check=False).returncode != 0:
    pytest.skip('needs root or passwordless sudo')
  go = shutil.which('go')
  if go is None:
    pytest.skip('go is needed')
  keys = tmp_path / 'keys'
  p = run('go', 'run', './cmd/amplipi-sign', 'keygen', '--out-dir', keys, cwd=OS / 'updater')
  assert p.returncode == 0, p.stderr
  env = ['env', f'PATH={os.environ["PATH"]}', *(f'{k}={os.environ[k]}' for k in ('OS_BUILD_PRIVILEGED', 'GOPATH', 'GOCACHE') if k in os.environ)]
  built = {}
  # versions only have to increase; --bad has an updater that exits, --hang a trial hook that sleeps forever after arming the watchdog
  for name, version, flag in (('image', '1.0.0', None), ('good', '2.0.0', None), ('bad', '3.0.0', 'OS_BUILD_TEST_BAD_UPDATER=1'), ('cut', '4.0.0', None),
                              ('hang', '5.0.0', 'OS_BUILD_TEST_TRIAL_HANG=1')):
    out = tmp_path / f'build-{name}'
    p = run(*sudo, *env, 'OS_BUILD_TEST_PRIVILEGED_LXC=1', *([flag] if flag else []), OS / 'build', '--version', version, '--out', out, '--extra-keys', keys)
    assert p.returncode == 0, p.stdout[-2000:] + p.stderr[-2000:]
    built[name] = out / (f'amplipi-os-{version}-x86_64.img' if name == 'image' else f'amplipi-os-{version}-x86_64-slot.tar')
  p = run(sys.executable, OS / 'tests/ab-qemu', '--key-dir', keys, '--image', built['image'], *(arg for n in ('good', 'bad', 'cut', 'hang') for arg in (f'--{n}', built[n])),
          '--work', tmp_path / 'ab', timeout=7200)
  if p.returncode == 77:
    pytest.skip(p.stdout.strip())
  assert p.returncode == 0 and p.stdout.rstrip().endswith('PASS'), p.stdout[-4000:] + p.stderr[-2000:]
