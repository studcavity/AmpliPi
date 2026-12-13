""" Tests for the container image build helpers: container/setup, container/firstboot, container/shift-ids and the argument checks of container/build """
import importlib.machinery
import importlib.util
import os
import pathlib
import shutil
import stat
import subprocess
import sys

import pytest

CONTAINER = pathlib.Path(__file__).resolve().parent.parent / 'container'
sys.path.insert(0, str(CONTAINER.parent / 'scripts'))
import configure  # noqa: E402


def load(name):
  loader = importlib.machinery.SourceFileLoader(name.replace('-', '_'), str(CONTAINER / name))
  spec = importlib.util.spec_from_loader(loader.name, loader)
  module = importlib.util.module_from_spec(spec)
  loader.exec_module(module)
  return module


setup = load('setup')
firstboot = load('firstboot')
shift_ids = load('shift-ids')


# container/setup


def test_production_purges_every_build_package():
  pk = setup.packages('production', False)
  assert {'gcc', 'make', 'git', 'automake', 'libtool', 'm4', 'autotools-dev'} <= set(pk['purge'])
  assert all(p in pk['install'] for p in pk['purge'])
  for group in setup.INVENTORY.values():
    assert not [p for p in group.get('run', []) if p.endswith('-dev') or p in ('gcc', 'make', 'git')], 'build tools must be in "build"'
  assert [p for p in pk['install'] if p.endswith('-dev')] == [p for p in pk['purge'] if p.endswith('-dev')]


def test_debug_purges_nothing():
  assert setup.packages('debug', False)['purge'] == []


def test_lms_only_with_flag():
  assert 'squeezelite' not in setup.packages('production', False)['install']
  assert 'squeezelite' in setup.packages('production', True)['install']
  assert 'find_lms_server' not in setup.stream_binaries(False)
  assert 'find_lms_server' in setup.stream_binaries(True)
  assert 'restart_lms_streams' not in setup.cron_file(False) and 'restart_lms_streams' in setup.cron_file(True)


def test_inventory_covers_configure_groups():
  not_in_container = {'usb'}  # USB storage mounting is a host follow-up
  assert set(configure._os_deps) - not_in_container - {'plexamp', 'logging'} <= set(setup.INVENTORY) | {'base'}


def test_units_pass_environment_and_use_tmp_bytecode():
  u = setup.units()
  assert set(u) >= {'amplipi.service', 'amplipi-tasks.service', 'amplipi-display.service', 'amplipi-audiodetector.service',
                    'amplipi-firstboot.service', 'amplipi.target', 'tmp.mount'}
  for name, text in u.items():
    if name.endswith('.service'):
      assert 'PYTHONPYCACHEPREFIX=/tmp/pycache' in text and 'EnvironmentFile=-/etc/amplipi/amplipi.env' in text, name
      assert 'PassEnvironment=AMPLIPI_EXPECT_HW AMPLIPI_HOST_KEY AMPLIPI_RESTORE_BACKUP' in text, name
  assert 'authbind --deep' in u['amplipi.service'] and 'User=pi' in u['amplipi.service']
  assert 'Before=ssh.service' in u['amplipi-firstboot.service'] and 'Type=oneshot' in u['amplipi-firstboot.service']
  assert 'size=64M,mode=1777' in u['tmp.mount']


def test_cron_has_no_release_check():
  assert 'check-release' not in setup.cron_file(False)


def test_tmpfs_unit_options():
  assert 'Options=size=100M,uid=pi,gid=pi' in setup.tmpfs_unit('/x', setup.TMPFS_OPTS, 'amplipi')


def test_setup_refuses_outside_build_container(monkeypatch):
  monkeypatch.delenv('AMPLIPI_BUILD_CONTAINER', raising=False)
  with pytest.raises(SystemExit, match='refusing'):
    setup.main(['--variant', 'debug', '--arch', 'amd64'])


# container/firstboot


def test_installed_version(tmp_path):
  (tmp_path / 'pyproject.toml').write_text('[project]\nname = "x"\nversion = "1.2.3"\n', encoding='utf-8')
  assert firstboot.installed_version(tmp_path) == '1.2.3'


def test_rotate_backups_keeps_newest_three(tmp_path):
  for i in range(5):
    d = tmp_path / f'1.{i}-to-1.{i + 1}'
    d.mkdir()
    os.utime(d, (1000 + i, 1000 + i))
  removed = firstboot.rotate_backups(tmp_path)
  assert sorted(removed) == ['1.0-to-1.1', '1.1-to-1.2']
  assert sorted(p.name for p in tmp_path.iterdir()) == ['1.2-to-1.3', '1.3-to-1.4', '1.4-to-1.5']


def test_backup_on_version_change(tmp_path):
  state, config = tmp_path / 'state', tmp_path / 'config'
  config.mkdir()
  (config / 'house.json').write_text('{}', encoding='utf-8')
  firstboot.backup_on_version_change(state, config, '1.0.0')  # first boot: no old version, nothing to back up
  assert (state / 'last-version').read_text(encoding='utf-8').strip() == '1.0.0' and not (state / 'backups').exists()
  firstboot.backup_on_version_change(state, config, '1.0.0')  # unchanged
  assert not (state / 'backups').exists()
  firstboot.backup_on_version_change(state, config, '1.1.0')
  assert (state / 'backups' / '1.0.0-to-1.1.0' / 'house.json').exists()
  assert (state / 'last-version').read_text(encoding='utf-8').strip() == '1.1.0'


def test_restore_backup_once(tmp_path):
  state, config = tmp_path / 'state', tmp_path / 'config'
  (state / 'backups' / '1.0.0-to-1.1.0').mkdir(parents=True)
  (state / 'backups' / '1.0.0-to-1.1.0' / 'house.json').write_text('old', encoding='utf-8')
  config.mkdir()
  (config / 'house.json').write_text('new', encoding='utf-8')
  (config / 'extra.json').write_text('x', encoding='utf-8')
  assert firstboot.restore_backup(state, config, '1.0.0-to-1.1.0')
  assert (config / 'house.json').read_text(encoding='utf-8') == 'old' and not (config / 'extra.json').exists()
  (config / 'house.json').write_text('edited after restore', encoding='utf-8')
  assert not firstboot.restore_backup(state, config, '1.0.0-to-1.1.0')  # a restart does not restore again
  assert (config / 'house.json').read_text(encoding='utf-8') == 'edited after restore'


def test_restore_keeps_mount_points(tmp_path, monkeypatch):
  """ The tmpfs directories under the config dir cannot be removed while mounted; restore must only empty them """
  state, config = tmp_path / 'state', tmp_path / 'config'
  (state / 'backups' / 'b' / 'srcs').mkdir(parents=True)
  (state / 'backups' / 'b' / 'srcs' / 'a').write_text('old', encoding='utf-8')
  (config / 'srcs').mkdir(parents=True)
  (config / 'srcs' / 'b').write_text('new', encoding='utf-8')
  (config / 'web' / 'generated').mkdir(parents=True)
  mounts = {str(config / 'srcs'), str(config / 'web' / 'generated')}
  real_rmdir = pathlib.Path.rmdir

  def rmdir(self):
    if str(self) in mounts:
      raise OSError(16, 'Device or resource busy')
    real_rmdir(self)
  monkeypatch.setattr(pathlib.Path, 'rmdir', rmdir)
  monkeypatch.setattr(os.path, 'ismount', lambda p: str(p) in mounts)
  assert firstboot.restore_backup(state, config, 'b')
  assert [p.name for p in (config / 'srcs').iterdir()] == ['a']
  assert (config / 'web' / 'generated').is_dir()


@pytest.mark.parametrize('name', [None, '', 'none', '../escape', 'missing-to-x', '.hidden'])
def test_restore_ignores_bad_names(tmp_path, name):
  config = tmp_path / 'config'
  config.mkdir()
  (config / 'house.json').write_text('keep', encoding='utf-8')
  assert not firstboot.restore_backup(tmp_path / 'state', config, name)
  assert (config / 'house.json').read_text(encoding='utf-8') == 'keep'


def test_ssh_host_keys_survive(tmp_path):
  state, ssh = tmp_path / 'state', tmp_path / 'ssh'
  ssh.mkdir()

  def keygen():
    (ssh / 'ssh_host_ed25519_key').write_text('private', encoding='utf-8')
    (ssh / 'ssh_host_ed25519_key.pub').write_text('public', encoding='utf-8')
  firstboot.ssh_host_keys(state, ssh, keygen)
  assert (state / 'ssh' / 'ssh_host_ed25519_key').read_text(encoding='utf-8') == 'private'
  shutil.rmtree(ssh)  # a new container image: fresh /etc/ssh without keys
  ssh.mkdir()
  firstboot.ssh_host_keys(state, ssh, lambda: pytest.fail('keys must be reused, not regenerated'))
  assert (ssh / 'ssh_host_ed25519_key').read_text(encoding='utf-8') == 'private'
  assert stat.S_IMODE((ssh / 'ssh_host_ed25519_key').stat().st_mode) == 0o600


def test_firmware_versions():
  assert firstboot.fw_version_from_name('/x/fw/bin/preamp_1.6.bin') == 256 + 6
  assert firstboot.fw_version_from_name('junk.bin') == 0
  assert firstboot.newest_firmware(['a/preamp_1.6.bin', 'a/preamp_1.10.bin', 'a/preamp_0.9.bin']) == ('a/preamp_1.10.bin', 256 + 10)
  assert firstboot.newest_firmware([]) == (None, 0)
  assert firstboot.reported_fw_version("Main Unit's old firmware version: 1.6-0A1B2C3\nExpander's new firmware version: 1.4-0000000") == 256 + 4
  assert firstboot.reported_fw_version('No preamps found') == 0


def test_firmware_skipped_without_i2c(monkeypatch, tmp_path):
  monkeypatch.setattr(os.path, 'exists', lambda p: False if p == '/dev/i2c-1' else os.path.lexists(p))

  def no_run(*_args, **_kwargs):
    pytest.fail('nothing may run without /dev/i2c-1')
  monkeypatch.setattr(subprocess, 'run', no_run)
  firstboot.flash_firmware(tmp_path)


# container/shift-ids


def test_shift_ids_round_trip_keeps_modes(tmp_path):
  offset = 100000 if os.geteuid() == 0 else 0  # only root may chown to another owner
  (tmp_path / 'su').write_text('x', encoding='utf-8')
  (tmp_path / 'su').chmod(0o4755)
  (tmp_path / 'link').symlink_to('su')
  uid = (tmp_path / 'su').stat().st_uid
  shift_ids.shift_tree(str(tmp_path), offset)
  assert (tmp_path / 'su').stat().st_uid == uid + offset and (tmp_path / 'su').stat().st_mode & stat.S_ISUID
  shift_ids.shift_tree(str(tmp_path), -offset)
  assert (tmp_path / 'su').stat().st_uid == uid and stat.S_IMODE((tmp_path / 'su').stat().st_mode) == 0o4755


# container/build (argument checks that need no root and no LXC)


def build(*args, **kw):
  return subprocess.run([str(CONTAINER / 'build'), *args], capture_output=True, text=True, check=False, **kw)


def test_build_help():
  p = build('--help')
  assert p.returncode == 0 and '--arch' in p.stdout and '--with-lms' in p.stdout


def test_build_rejects_unknown_option_and_arch_mismatch():
  assert build('--bogus').returncode == 2
  other = 'arm64' if subprocess.run(['uname', '-m'], capture_output=True, text=True, check=True).stdout.strip() == 'x86_64' else 'amd64'
  p = build('--arch', other)
  assert p.returncode == 1 and 'does not match this machine' in p.stderr
  assert build('--arch', 'riscv').returncode == 1


def test_build_requires_web_dist_and_valid_snapshot(tmp_path):
  (tmp_path / 'pyproject.toml').write_text('version = "1.0.0"\n', encoding='utf-8')
  p = build('--source', str(tmp_path))
  assert p.returncode == 1 and 'web/dist/index.html is missing' in p.stderr
  (tmp_path / 'web/dist').mkdir(parents=True)
  (tmp_path / 'web/dist/index.html').write_text('', encoding='utf-8')
  p = build('--source', str(tmp_path), '--snapshot', 'yesterday')
  assert p.returncode == 1 and 'bad snapshot' in p.stderr


def test_build_refuses_foreign_out_dir(tmp_path):
  if os.geteuid() != 0:
    pytest.skip('the out-dir check runs after the root check')
  src, out = tmp_path / 'src', tmp_path / 'out'
  (src / 'web/dist').mkdir(parents=True)
  (src / 'web/dist/index.html').write_text('', encoding='utf-8')
  (src / 'pyproject.toml').write_text('version = "1.0.0"\n', encoding='utf-8')
  out.mkdir()
  (out / 'precious').write_text('x', encoding='utf-8')
  p = build('--source', str(src), '--out', str(out))
  assert p.returncode == 1 and (out / 'precious').exists()


def test_build_pins_exist():
  assert len((CONTAINER / 'BASE_SNAPSHOT').read_text(encoding='utf-8').strip()) == 16
  assert len((CONTAINER / 'MIN_OS_VERSION').read_text(encoding='utf-8').strip().split('.')) == 3


@pytest.mark.skipif(shutil.which('shellcheck') is None, reason='shellcheck not installed')
def test_build_shellcheck():
  assert subprocess.run(['shellcheck', '-S', 'warning', str(CONTAINER / 'build')], check=False).returncode == 0
