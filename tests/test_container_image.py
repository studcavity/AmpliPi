""" Starts a built container image (container/build's .oci.tar) under LXC and checks /healthcheck.

Opt-in: set AMPLIPI_TEST_IMAGE to the archive. Needs root, buildah and lxc, and skips when this machine cannot start an LXC container at all.
"""
import os
import pathlib
import shutil
import subprocess
import time

import pytest

IMAGE = os.environ.get('AMPLIPI_TEST_IMAGE')
pytestmark = pytest.mark.skipif(
  not IMAGE or os.geteuid() != 0 or not all(shutil.which(t) for t in ('buildah', 'lxc-start', 'lxc-attach', 'lxc-stop', 'lxc-wait')),
  reason='set AMPLIPI_TEST_IMAGE to an image archive and run as root with buildah and lxc installed')


def run(*args, check=True, **kw):
  return subprocess.run(args, capture_output=True, text=True, check=check, **kw)


@pytest.fixture
def lxc(tmp_path):
  """ Yields a function that starts the image as LXC container 'img' and runs commands in it """
  ctr = run('buildah', 'from', f'oci-archive:{IMAGE}').stdout.strip()
  try:
    rootfs = run('buildah', 'mount', ctr).stdout.strip()
    env = pathlib.Path(rootfs, 'etc/amplipi/amplipi.env')
    env.parent.mkdir(parents=True, exist_ok=True)
    env.write_text('MOCK_CTRL=true\nMOCK_STREAMS=true\n', encoding='utf-8')
    (tmp_path / 'img').mkdir()
    # privileged on purpose: unprivileged LXC does not start in nested sandboxes, and this checks the image, not the host setup
    (tmp_path / 'img/config').write_text(
      f'lxc.include = /usr/share/lxc/config/common.conf\nlxc.rootfs.path = dir:{rootfs}\nlxc.uts.name = amplipi\n'
      f'lxc.net.0.type = empty\nlxc.log.file = {tmp_path}/lxc.log\nlxc.log.level = INFO\n', encoding='utf-8')
    started = run('lxc-start', '-P', str(tmp_path), '-n', 'img', '-d', check=False)
    if started.returncode != 0 or run('lxc-wait', '-P', str(tmp_path), '-n', 'img', '-s', 'RUNNING', '-t', '60', check=False).returncode != 0:
      pytest.skip(f'this machine cannot start an LXC container: {started.stderr.strip()}')

    def attach(*cmd):
      return run('lxc-attach', '-P', str(tmp_path), '-n', 'img', '--clear-env', '-v', 'PATH=/usr/sbin:/usr/bin:/sbin:/bin', '--', *cmd, check=False)
    yield attach
  finally:
    run('lxc-stop', '-P', str(tmp_path), '-n', 'img', '-k', check=False)
    run('buildah', 'rm', ctr, check=False)


def test_image_starts_and_is_healthy(lxc):
  for _ in range(90):
    p = lxc('curl', '-fsS', 'http://127.0.0.1/healthcheck')
    if p.returncode == 0:
      return
    time.sleep(2)
  failed = lxc('systemctl', '--failed', '--no-pager').stdout
  pytest.fail(f'/healthcheck did not answer within 180 s; failed units:\n{failed}')
