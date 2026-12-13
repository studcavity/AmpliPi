"""
Config schema migrations.

A saved config (or one uploaded through the API) is raw JSON of any past release. `migrate` upgrades it,
as a plain dict, to the current schema (`models.CONFIG_VERSION`) before pydantic parses it, so no old
config is ever rejected or replaced by the defaults just because the models moved on.

Version 1 is every config written before this module existed (0.1.x - 0.4.x all say `"version": 1`, or
nothing), so the 1 -> 2 step has to detect what is missing instead of trusting the version.

To change the config format: bump `models.CONFIG_VERSION`, add a `_vN_to_vN+1` function, register it in
`MIGRATIONS`, and add the previous release's example config to tests/configs (see its README).
Steps must only depend on the config, never on the hardware, so they can be tested anywhere. Fixups that depend
on the hardware (RCA/aux streams, zones, bluetooth, ...) stay in `ctrl.Api.__init__`.
"""

import copy
import logging
from typing import Any, Callable, Dict

from amplipi import models

logger = logging.getLogger(__name__)

Config = Dict[str, Any]


def _fix_sources(cfg: Config) -> None:
  """ Keep exactly models.MAX_SOURCES sources, numbered sequentially.
  This transitions weird and experimental configs, and configs from before there were 4 sources. """
  sources = cfg.get('sources')
  if not isinstance(sources, list):
    return  # the models supply defaults
  del sources[models.MAX_SOURCES:]
  for sid in range(len(sources), models.MAX_SOURCES):
    logger.warning(f'missing source {sid}, inserting default source')
    sources.append({'id': sid, 'name': f'Input {sid + 1}'})
  for sid, src in enumerate(sources):
    if src.get('id') != sid:
      logger.info(f'source at index {sid} is not sequentially numbered, fixing')
      src['id'] = sid


def _v1_to_v2(cfg: Config) -> None:
  """ Every pre-versioned config: keep exactly models.MAX_SOURCES sequentially numbered sources """
  _fix_sources(cfg)


# MIGRATIONS[n] upgrades a version n config, in place, to version n + 1
MIGRATIONS: Dict[int, Callable[[Config], None]] = {
  1: _v1_to_v2,
}


def migrate(raw: Config) -> Config:
  """ Upgrade a raw config of any older version to models.CONFIG_VERSION, returning a new dict.
  A missing version means 1. A config from a newer release is returned as is (a downgrade never
  rewrites it), anything else that fails raises, and the caller sets the file aside before using the defaults. """
  cfg = copy.deepcopy(raw)
  version = cfg.get('version', 1)
  if not isinstance(version, int) or version < 1:
    raise ValueError(f'invalid config version: {version!r}')
  if version > models.CONFIG_VERSION:
    logger.warning(f'config version {version} is newer than the supported {models.CONFIG_VERSION}, loading as is')
    return cfg
  while version < models.CONFIG_VERSION:
    logger.info(f'migrating config from version {version} to {version + 1}')
    MIGRATIONS[version](cfg)
    version += 1
    cfg['version'] = version
  return cfg
