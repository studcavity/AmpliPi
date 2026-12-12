#!/usr/bin/python3

"""
Check that configs saved by older releases still load in the current one.
The fixtures in tests/configs are docs/example_house.json as shipped by each release
(see tests/configs/README.md), so a model change that rejects an old config fails here
before an upgrade can leave a unit with a defaulted (lost) configuration.
Run with pytest, ie. pytest tests/test_config_migration.py
"""

import json
import os
import shutil
import tempfile
from pathlib import Path

import pytest

# use the internal amplipi library
from context import amplipi

CONFIGS = sorted(Path(__file__).parent.joinpath('configs').glob('*.json'))


def load(config: Path) -> amplipi.ctrl.Api:
  """ Start a mock controller on a copy of an old config file """
  tmp = tempfile.mkdtemp()
  cfg = os.path.join(tmp, 'house.json')
  shutil.copy(config, cfg)
  settings = amplipi.models.AppSettings()
  settings.config_file = cfg
  settings.mock_ctrl = True
  settings.mock_streams = True
  return amplipi.ctrl.Api(settings)


def test_fixtures_exist():
  """ A glob that matches nothing would make the parametrized test below pass vacuously """
  assert len(CONFIGS) >= 3


@pytest.mark.parametrize('config', CONFIGS, ids=lambda c: c.stem)
def test_old_config_loads(config: Path):
  """ An old config is loaded as is, not replaced by the default config """
  old = json.loads(config.read_text(encoding='utf-8'))
  api = load(config)
  assert api.config_file_valid, 'config file rejected'
  status = api.get_state()
  assert [z['id'] for z in old['zones']] == [z.id for z in status.zones]
  assert [z['name'] for z in old['zones']] == [z.name for z in status.zones]
  assert [g['name'] for g in old['groups']] == [g.name for g in status.groups]
  assert [p['name'] for p in old['presets']] == [p.name for p in status.presets]
  # the controller adds, reorders and drops streams by availability (e.g. bluetooth), so only
  # check the user's internet radio stations are kept
  radio = {s['name'] for s in old['streams'] if s['type'] == 'internetradio'}
  assert radio and radio <= {s.name for s in status.streams}
  # the config is saved back in the current format, so a second load must also work
  api.save()
  amplipi.models.Status.parse_file(api.config_file)
