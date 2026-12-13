#!/usr/bin/python3

"""
Test the platform detection of scripts/configure.py, which picks the bin/<arch> directory to install from.
Run with pytest, ie. pytest tests/test_configure.py
"""

import importlib.util
import os

import pytest

SPEC = importlib.util.spec_from_file_location(
  'configure', os.path.join(os.path.dirname(__file__), '..', 'scripts', 'configure.py'))
configure = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(configure)


@pytest.mark.parametrize('plat, arch, supported', [
  ('Linux-6.1.0-x86_64-with-glibc2.36', 'x64', True),
  ('Linux-6.1.21-v7l+-armv7l-with-debian-12.8', 'arm', True),
  ('Linux-6.1.21-v8+-aarch64-with-debian-12.8', 'arm64', True),
  ('Linux-6.1.21-v8+-aarch64-with-glibc2.36', 'arm64', False),  # not debian
  ('Linux-6.1.0-riscv64-with-debian-12', 'unknown', False),
])
def test_platform_arch(monkeypatch, plat, arch, supported):
  monkeypatch.setattr(configure.platform, 'platform', lambda: plat)
  monkeypatch.setattr(configure.subprocess, 'run', lambda *a, **k: True)  # `which apt-get`
  env = configure._check_and_setup_platform(development=False, ci_mode=False)
  assert env['arch'] == arch
  # x64 additionally needs apt, which the mocked `which apt-get` provides
  assert env['platform_supported'] == supported
