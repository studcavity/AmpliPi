#!/usr/bin/python3

"""
Check that configs saved by older releases still load in the current one.
The fixtures in tests/configs are docs/example_house.json as shipped by each release
(see tests/configs/README.md), so a model change that rejects an old config fails here
before an upgrade can leave a unit with a defaulted (lost) configuration.
Run with pytest, ie. pytest tests/test_config_migration.py
"""

import copy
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


@pytest.mark.parametrize('config', CONFIGS, ids=lambda c: c.stem)
def test_old_config_is_stamped_and_backed_up(config: Path):
  """ Loading an old config rewrites it at the current version and keeps the original beside it """
  old = json.loads(config.read_text(encoding='utf-8'))
  api = load(config)
  saved = json.loads(Path(api.config_file).read_text(encoding='utf-8'))
  assert saved['version'] == amplipi.models.CONFIG_VERSION
  assert json.loads(Path(f'{api.config_file}.v{old.get("version", 1)}').read_text(encoding='utf-8')) == old


def old_config(**changes) -> dict:
  """ A minimal pre-versioning config, with `changes` merged over it (None removes a key) """
  cfg = {
    'sources': [{'id': i, 'name': str(i)} for i in range(4)],
    'zones': [{'id': 0, 'name': 'Zone 1'}],
    'groups': [],
    'streams': [{'id': 1000, 'name': 'Radio', 'type': 'internetradio', 'url': 'http://radio'}],
    'presets': [],
  }
  cfg.update(changes)
  return {k: v for k, v in cfg.items() if v is not None}


def test_migrate_does_not_change_its_input():
  raw = old_config()
  before = copy.deepcopy(raw)
  migrated = amplipi.migrations.migrate(raw)
  assert raw == before
  assert migrated['version'] == amplipi.models.CONFIG_VERSION


def test_migrate_current_config_is_untouched():
  cfg = old_config(version=amplipi.models.CONFIG_VERSION, sources=[])
  assert amplipi.migrations.migrate(cfg) == cfg


def test_migrate_newer_config_is_kept():
  cfg = old_config(version=amplipi.models.CONFIG_VERSION + 1, sources=[])
  assert amplipi.migrations.migrate(cfg) == cfg


@pytest.mark.parametrize('version', [0, -1, '1', None, 1.5])
def test_migrate_rejects_invalid_version(version):
  cfg = old_config()
  cfg['version'] = version
  with pytest.raises(ValueError):
    amplipi.migrations.migrate(cfg)


def test_migrate_adds_rca_and_aux_streams_keeping_source_names():
  cfg = old_config(sources=[{'id': 0, 'name': 'TV'}, {'id': 1, 'name': '1'}, {'id': 2, 'name': 'Vinyl'}, {'id': 3, 'name': '3'}])
  streams = amplipi.migrations.migrate(cfg)['streams']
  assert [s['id'] for s in streams] == [995, 996, 997, 998, 999, 1000]
  assert [s['name'] for s in streams[1:5]] == ['TV', 'Input 2', 'Vinyl', 'Input 4']
  assert [s['index'] for s in streams[1:5]] == [0, 1, 2, 3]
  assert {s['type'] for s in streams[1:5]} == {'rca'}


def test_migrate_streamer_gets_no_rca_streams():
  streams = amplipi.migrations.migrate(old_config(), is_streamer=True)['streams']
  assert [s['id'] for s in streams] == [995, 1000]


def test_migrate_keeps_existing_builtin_streams():
  cfg = old_config(streams=[{'id': 12, 'name': 'My Aux', 'type': 'aux'}, {'id': 996, 'name': 'Mine', 'type': 'rca', 'index': 0}])
  streams = amplipi.migrations.migrate(cfg)['streams']
  assert sorted(s['id'] for s in streams) == [12, 996, 997, 998, 999]
  assert {s['id']: s['name'] for s in streams}[996] == 'Mine'


def test_migrate_fixes_sources():
  cfg = old_config(sources=[{'id': 7, 'name': 'A'}, {'id': 7, 'name': 'B'}] + [{'id': i, 'name': 'x'} for i in range(5)])
  assert [s['id'] for s in amplipi.migrations.migrate(cfg)['sources']] == [0, 1, 2, 3]
  missing = amplipi.migrations.migrate(old_config(sources=[{'id': 0, 'name': 'TV'}]))['sources']
  assert [(s['id'], s['name']) for s in missing] == [(0, 'TV'), (1, 'Input 2'), (2, 'Input 3'), (3, 'Input 4')]


def test_migrate_without_sources_or_streams_leaves_them_to_the_model_defaults():
  migrated = amplipi.migrations.migrate(old_config(sources=None, streams=None))
  assert 'sources' not in migrated and 'streams' not in migrated
  amplipi.models.Status.parse_obj(migrated)


def test_api_load_upload_without_version_is_migrated():
  """ An old config posted to /api/load has no version, which the model defaults to the unstamped 1 """
  tmp = tempfile.mkdtemp()
  settings = amplipi.models.AppSettings(config_file=os.path.join(tmp, 'house.json'), mock_ctrl=True, mock_streams=True)
  api = amplipi.ctrl.Api(settings)
  old = amplipi.models.Status.parse_obj(old_config(streams=[]))
  api.reinit(settings, config=old)
  state = api.get_state()
  assert state.version == amplipi.models.CONFIG_VERSION
  assert [s.id for s in state.streams][:5] == [995, 996, 997, 998, 999]
