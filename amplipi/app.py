#!/usr/bin/python3

# AmpliPi Home Audio
# Copyright (C) 2021-2024 MicroNova LLC
#
# This program is free software: you can redistribute it and/or modify
# it under the terms of the GNU General Public License as published by
# the Free Software Foundation, either version 3 of the License, or
# (at your option) any later version.
#
# This program is distributed in the hope that it will be useful,
# but WITHOUT ANY WARRANTY; without even the implied warranty of
# MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
# GNU General Public License for more details.
#
# You should have received a copy of the GNU General Public License
# along with this program.  If not, see <https://www.gnu.org/licenses/>.

"""AmpliPi Webapp

This serves the amplipi webpp and underlying rest api, that it uses.
The FastAPI/Starlette web framework is used to simplify the web plumbing.
"""

import argparse

import logging
import sys

import os

# type handling, fastapi leverages type checking for performance and easy docs
from typing import List, Dict, Set, Any, Optional, Callable, Union, TYPE_CHECKING, get_type_hints, get_args
from enum import Enum
from types import SimpleNamespace

from multiprocessing import Queue

import urllib.request  # For custom album art size
from functools import lru_cache
import asyncio
import json
import time
import shutil
import re
import configparser
import subprocess
import threading
from concurrent.futures import ThreadPoolExecutor, Future, TimeoutError as FutureTimeout
import yaml
import pathlib
from subprocess import Popen

from PIL import Image  # For custom album art size

# web framework
from fastapi import FastAPI, Request, Response, HTTPException, Depends, Path
from fastapi.openapi.utils import get_openapi  # docs
from fastapi.staticfiles import StaticFiles
from fastapi.routing import APIRoute, APIRouter
from starlette.responses import FileResponse
from sse_starlette.sse import EventSourceResponse

# amplipi
from amplipi import utils, models, defaults, host_updater
from amplipi.ctrl import Api, ApiResponse, ApiCode  # we don't import ctrl here to avoid naming ambiguity with a ctrl variable
from amplipi.auth import CookieOrParamAPIKey, router as auth_router, NotAuthenticatedException, not_authenticated_exception_handler, \
  set_password_hash, unset_password_hash, create_access_key

# start in the web directory
TEMPLATE_DIR = os.path.abspath('web/templates')
STATIC_DIR = os.path.abspath('web/static')
GENERATED_DIR = os.path.join(utils.get_folder("web"), "generated")
WEB_DIR = os.path.abspath('web/dist')

# we host docs using rapidoc instead via a custom endpoint, so the default endpoints need to be disabled
app = FastAPI(openapi_url=None, redoc_url=None,)

app.mount("/static", StaticFiles(directory=STATIC_DIR), name="static")

# This will get generated as a tmpfs on AmpliPi,
# but won't exist if testing on another machine.
os.makedirs(GENERATED_DIR, exist_ok=True)
# TODO: make this register as a dynamic folder???
app.mount("/generated", StaticFiles(directory=GENERATED_DIR), name="generated")

app.add_exception_handler(NotAuthenticatedException, not_authenticated_exception_handler)

logger = logging.getLogger(__name__)
logger.setLevel(logging.DEBUG)
sh = logging.StreamHandler(sys.stdout)
logger.addHandler(sh)


class SimplifyingRouter(APIRouter):
  """
  Overrides the route decorator logic to:
  - to use the annotated return type as the `response_model` if unspecified.
  - always exclude unset fields (this makes so much more sense!)
  """
  if not TYPE_CHECKING:  # pragma: no branch
    def add_api_route(self, path: str, endpoint: Callable[..., Any], **kwargs: Any) -> None:
      if kwargs.get("response_model") is None:
        kwargs["response_model"] = get_type_hints(endpoint).get("return")
      kwargs["response_model_exclude_none"] = True
      return super().add_api_route(path, endpoint, **kwargs)

# Helper functions


def unused_groups(ctrl: Api, src: int) -> Dict[int, str]:
  """ Get groups that are not connected to src """
  groups = ctrl.status.groups
  return {g.id: g.name for g in groups if g.source_id != src and g.id is not None}


def unused_zones(ctrl: Api, src: int) -> Dict[int, str]:
  """ Get zones that are not connected to src """
  zones = ctrl.status.zones
  return {z.id: z.name for z in zones if z.source_id != src and z.id is not None and not z.disabled}


def ungrouped_zones(ctrl: Api, src: int) -> List[models.Zone]:
  """ Get zones that are connected to src, but don't belong to a full group """
  zones = ctrl.status.zones
  groups = ctrl.status.groups
  # get all of the zones that belong to this sources groups
  grouped_zones: Set[int] = set()
  for group in groups:
    if group.source_id == src:
      grouped_zones = grouped_zones.union(group.zones)
  # get all of the zones connected to this soource
  source_zones = {z.id for z in zones if z.source_id == src}
  # return all of the zones connected to this source that aren't in a group
  ungrouped_zones_ = source_zones.difference(grouped_zones)
  return [zones[z] for z in ungrouped_zones_ if z is not None and not zones[z].disabled]

# add a default controller (this is overridden below in create_app)
# TODO: this get_ctrl Singleton needs to be removed and the API converted to be instantiated by a class with ctrl state


@lru_cache(1)  # Api controller should only be instantiated once (we clear the cache with get_ctr.cache_clear() after settings object is configured)
def get_ctrl() -> Api:
  """ Get the controller
  Makes a single instance of the controller to avoid duplicates (Singleton pattern)
  """
  return Api(models.AppSettings())


class params(SimpleNamespace):
  """ Describe standard path ID's for each api type """
  SourceID = Path(..., ge=0, le=models.MAX_SOURCES - 1, description="Source ID")
  ZoneID = Path(..., ge=0, le=35, description="Zone ID")
  GroupID = Path(..., ge=0, description="Stream ID")
  StreamID = Path(..., ge=0, description="Stream ID")
  StreamCommand = Path(..., description="Stream Command")
  PresetID = Path(..., ge=0, description="Preset ID")
  StationID = Path(..., ge=0, title="Pandora Station ID",
                   description="Number found on the end of a pandora url while playing the station, ie 4610303469018478727 in https://www.pandora.com/station/play/4610303469018478727")
  ParentID = Path(..., ge=0, description="ID of the browsable item to browse")
  ChildID = Path(..., ge=0, description="ID of the child item to play")
  ImageHeight = Path(..., ge=1, le=500, description="Image Height in pixels")


api = SimplifyingRouter(dependencies=[Depends(CookieOrParamAPIKey)])


@api.get('/api', tags=['status'])
@api.get('/api/', tags=['status'])
def get_status(ctrl: Api = Depends(get_ctrl)) -> models.Status:
  """ Get the system status and configuration """
  return ctrl.get_state()


@api.post('/api/load', tags=['config'])
def load_config(config: models.Status, ctrl: Api = Depends(get_ctrl)) -> models.Status:
  """ Load a new configuration (and return the configuration loaded). This will overwrite the current configuration so it is advised to save the previous config from. """
  ctrl.reinit(settings=ctrl._settings, change_notifier=notify_on_change, config=config)
  return ctrl.get_state()


@api.post('/api/factory_reset', tags=['config'])
def load_factory_config(ctrl: Api = Depends(get_ctrl)) -> models.Status:
  """ Load the "factory" configuration (and return the configuration loaded).
  This will reset all zone names and streams back to their original configuration.
  We recommend downloading the current configuration beforehand.
  """
  utils.clear_custom_configs()
  default_config = defaults.default_config(is_streamer=ctrl.is_streamer, lms_mode=ctrl.lms_mode)
  return load_config(models.Status(**default_config), ctrl)


@api.post('/api/reset', tags=['config'])
def reset(ctrl: Api = Depends(get_ctrl)) -> models.Status:
  """ Reload the current configuration, resetting the firmware in the process. """
  ctrl.reinit(settings=ctrl._settings, change_notifier=notify_on_change)
  return ctrl.get_state()


@api.post(
  '/api/reboot', tags=['config'],
  response_class=Response,
  responses={
    200: {}
  }
)
def reboot():
  """ Restart the OS and all of the AmpliPi services.

  """
  # preemptively save the state (just in case the shutdown procedure doesn't invoke a save)
  get_ctrl().save()
  if host_updater.available():  # the container runs on a host OS: reboot that, not just this container
    _call_updater('/api/host/reboot')
    return
  # start the restart, and return immediately (hopefully before the restart process begins)
  Popen('sleep 1 && sudo systemctl reboot', shell=True)


def _call_updater(path: str):
  """ Signed request to the host updater; a refusal or an unreachable updater is a 502, never a silent container-only action """
  try:
    host_updater.post(path)
  except host_updater.UpdaterError as e:
    raise HTTPException(status_code=502, detail=str(e)) from e


@api.post(
  '/api/restart', tags=['config'],
  response_class=Response,
  responses={
    200: {}
  }
)
def restart():
  """ Restart only AmpliPi: the container through the host updater, or the whole system when there is no host updater. """
  get_ctrl().save()
  if host_updater.available():
    _call_updater('/api/container/restart')
    return
  Popen('sleep 1 && sudo systemctl reboot', shell=True)


@api.post(
  '/api/shutdown', tags=['config'],
  response_class=Response,
  responses={
    200: {}
  }
)
def shutdown():
  """ Shutdown AmpliPi and its OS.

  This allows for a clean shutdown before pulling the power plug.
  """
  # preemptively save the state (just in case the shutdown procedure doesn't invoke a save)
  get_ctrl().save()
  if host_updater.available():  # power off the host, not just this container
    _call_updater('/api/host/poweroff')
    return
  # start the shutdown process and returning immediately (hopefully before the shutdown process begins)
  Popen('sleep 1 && sudo systemctl poweroff', shell=True)


def lms_installed() -> bool:
  """ Is the Lyrion Music Server systemd unit installed? """
  return any(os.path.exists(f'{d}/lyrionmusicserver.service') for d in ('/lib/systemd/system', '/usr/lib/systemd/system', '/etc/systemd/system'))


@api.post(
  '/api/lms_mode', tags=['config'],
  response_class=Response,
  responses={
    200: {},
    409: {}
  }
)
def lms_mode(ctrl: Api = Depends(get_ctrl)):
  """ Toggles Lyrion Music Server mode on or off. """
  new_config: models.Status
  if ctrl.lms_mode:
    logging.info("turning LMS mode off...")
    try:
      os.remove(pathlib.Path(defaults.USER_CONFIG_DIR, "lms_mode"))
    except FileNotFoundError:
      pass
    Popen('sudo systemctl stop lyrionmusicserver', shell=True)
    Popen('sudo systemctl disable lyrionmusicserver', shell=True)
    new_config = models.Status(**defaults.default_config(is_streamer=ctrl.is_streamer, lms_mode=False))
  else:
    if not lms_installed():
      raise HTTPException(409, 'Lyrion Music Server is not installed (container images leave it out unless built with --with-lms)')
    logging.info("turning LMS mode on...")
    pathlib.Path(defaults.USER_CONFIG_DIR, "lms_mode").touch()
    Popen('sudo systemctl start lyrionmusicserver', shell=True)
    Popen('sudo systemctl enable lyrionmusicserver', shell=True)
    new_config = models.Status(**defaults.default_config(is_streamer=ctrl.is_streamer, lms_mode=True))
  load_config(new_config, ctrl)


subscribers: Dict[int, 'Queue[models.Status]'] = {}


def notify_on_change(status: models.Status) -> None:
  """ Notify subscribers that something has changed """
  for msg_que in subscribers.values():
    msg_que.put(status)

# @api.get('/api/subscribe') # TODO: uncomment this to add SSE Support and properly document it


async def subscribe(req: Request):
  """ Subscribe to SSE events """
  msg_que: Queue = Queue(3)
  next_sub = max(subscribers.keys(), default=0) + 1
  subscribers[next_sub] = msg_que

  async def stream():
    try:
      while True:
        if await req.is_disconnected():
          logging.info('disconnected')
          break
        if not msg_que.empty():
          msg = msg_que.get()
          yield msg
        await asyncio.sleep(0.2)
      logging.info(f"Disconnected from client {req.client}")
    except asyncio.CancelledError as exc:
      logging.info(f"Disconnected from client (via refresh/close) {req.client}")
      # Do any other cleanup, if any
      raise exc
  return EventSourceResponse(stream())


def code_response(ctrl: Api, resp: Union[ApiResponse, models.BaseModel]):
  """ Convert amplipi.ctrl.Api responses to json/http responses """
  if isinstance(resp, ApiResponse):
    if resp.code == ApiCode.OK:
      # general commands return None to indicate success
      return ctrl.get_state()
    # TODO: refine error codes based on error message
    if resp.code == ApiCode.ERROR:
      if 'create stream failed:' in resp.msg or 'Unable to reconfigure stream' in resp.msg:
        logging.error(f"Error: {resp.msg}")
        raise HTTPException(400, resp.msg)
      if 'field' in resp.msg:
        # TODO: refactor this error system to not be dependent on the error message and always return a json response, not just plain text
        logging.error(f"Error: {resp.msg}")
        resp.data['msg'] = resp.msg
        raise HTTPException(400, resp.data)
      logging.error(f"Error: {resp.msg}")
      raise HTTPException(404, resp.msg)
  return resp

# sources


@api.get('/api/sources', tags=['source'])
def get_sources(ctrl: Api = Depends(get_ctrl)) -> Dict[str, List[models.Source]]:
  """ Get all sources """
  return {'sources': ctrl.get_state().sources}


@api.get('/api/sources/{sid}', tags=['source'])
def get_source(ctrl: Api = Depends(get_ctrl), sid: int = params.SourceID) -> models.Source:
  """ Get Source with id=**sid** """
  # TODO: add get_X capabilities to underlying API?
  sources = ctrl.get_state().sources
  return sources[sid]


@api.patch('/api/sources/{sid}', tags=['source'])
def set_source(update: models.SourceUpdate, ctrl: Api = Depends(get_ctrl), sid: int = params.SourceID) -> models.Status:
  """ Update a source's configuration (source=**sid**) """
  if update.input == 'local':
    # correct older api requests to use RCA inputs as a stream
    valid_update = update.model_copy()
    valid_update.input = f'stream={defaults.RCAs[sid]}'
    logging.warning(f'correcting deprecated use of RCA inputs from {update} to {valid_update}')
  return code_response(ctrl, ctrl.set_source(sid, update))


@api.get(
  '/api/sources/{sid}/image/{height}', tags=['source'],
  # Manually specify a possible response
  # see https://github.com/tiangolo/fastapi/issues/3258
  response_class=Response,
  responses={
    200: {
      "content": {"image/jpg": {}}
    }
  },
)
async def get_image(ctrl: Api = Depends(get_ctrl), sid: int = params.SourceID, height: int = params.ImageHeight):
  """ Get a square jpeg image representing the current media playing on source @sid

  This was added to support low power touch panels """
  width = height  # square image
  source_info = ctrl.status.sources[sid].info
  if source_info is None or source_info.img_url is None:
    uri = 'static/imgs/disconnected.png'
  else:
    uri = source_info.img_url
  if uri.startswith('static/'):
    # for files we need to convert from webserver url to internal file url
    uri = uri.replace('static/', STATIC_DIR + '/')
    uri = uri.replace('rca_inputs.svg', 'rca_inputs.jpg')  # pillow can't handle svg files for our use case

  # TODO: writing images to /tmp adds file system pressure
  # we should write only a couple to RAM disk instead and manage a small amount of garbage collection
  img_tmp = f'/tmp/{os.path.basename(uri)}'
  img_tmp_jpg = f'{img_tmp}-{height}x{width}.jpg'

  if not os.path.exists(img_tmp_jpg):
    is_file = os.path.exists(uri)
    if is_file:
      img_tmp = uri
    else:
      img_tmp, _ = urllib.request.urlretrieve(uri, img_tmp)
    size = height, width
    img = Image.open(img_tmp)
    img.thumbnail(size)
    img = img.convert(mode="RGB")
    img.save(img_tmp_jpg)
    if not is_file:
      # remove temporary downloads
      os.remove(img_tmp)

  # encode the filename of the image for client side caching/verification
  name = os.path.basename(uri) + '.jpg'
  return FileResponse(img_tmp_jpg, media_type='image/jpg', filename=name)

# zones


@api.get('/api/zones', tags=['zone'])
def get_zones(ctrl: Api = Depends(get_ctrl)) -> Dict[str, List[models.Zone]]:
  """ Get all zones """
  return {'zones': ctrl.get_state().zones}


@api.get('/api/zones/{zid}', tags=['zone'])
def get_zone(ctrl: Api = Depends(get_ctrl), zid: int = params.ZoneID) -> models.Zone:
  """ Get Zone with id=**zid** """
  zones = ctrl.get_state().zones
  if 0 <= zid < len(zones):
    return zones[zid]
  raise HTTPException(404, f'zone {zid} not found')


@api.patch('/api/zones/{zid}', tags=['zone'])
def set_zone(zone: models.ZoneUpdate, ctrl: Api = Depends(get_ctrl), zid: int = params.ZoneID) -> models.Status:
  """ Update a zone's configuration (zone=**zid**) """
  return code_response(ctrl, ctrl.set_zone(zid, zone))


@api.patch('/api/zones', tags=['zone'])
def set_zones(multi_update: models.MultiZoneUpdate, ctrl: Api = Depends(get_ctrl)) -> models.Status:
  """ Update a bunch of zones (and groups) with the same configuration changes """
  return code_response(ctrl, ctrl.set_zones(multi_update))

# groups


@api.post('/api/group', tags=['group'])
def create_group(group: models.Group, ctrl: Api = Depends(get_ctrl)) -> models.Group:
  """ Create a new grouping of zones """
  # TODO: add named example group
  return code_response(ctrl, ctrl.create_group(group))


@api.get('/api/groups', tags=['group'])
def get_groups(ctrl: Api = Depends(get_ctrl)) -> Dict[str, List[models.Group]]:
  """ Get all groups """
  return {'groups': ctrl.get_state().groups}


@api.get('/api/groups/{gid}', tags=['group'])
def get_group(ctrl: Api = Depends(get_ctrl), gid: int = params.GroupID) -> models.Group:
  """ Get Group with id=**gid** """
  _, grp = utils.find(ctrl.get_state().groups, gid)
  if grp is not None:
    return grp
  raise HTTPException(404, f'group {gid} not found')


@api.patch('/api/groups/{gid}', tags=['group'])
def set_group(group: models.GroupUpdate, ctrl: Api = Depends(get_ctrl), gid: int = params.GroupID) -> models.Status:
  """ Update a groups's configuration (group=**gid**) """
  return code_response(ctrl, ctrl.set_group(gid, group))


@api.delete('/api/groups/{gid}', tags=['group'])
def delete_group(ctrl: Api = Depends(get_ctrl), gid: int = params.GroupID) -> models.Status:
  """ Delete a group (group=**gid**) """
  return code_response(ctrl, ctrl.delete_group(gid))

# streams


@api.post('/api/stream', tags=['stream'])
def create_stream(stream: models.Stream, ctrl: Api = Depends(get_ctrl)) -> models.Stream:
  """ Create a new audio stream
  - For Pandora the station is the number at the end of the Pandora URL for a 'station', e.g. 4610303469018478727 from https://www.pandora.com/station/play/4610303469018478727. 'user' and 'password' are the account username and password
  """
  return code_response(ctrl, ctrl.create_stream(stream))


@api.get('/api/streams', tags=['stream'])
def get_streams(ctrl: Api = Depends(get_ctrl)) -> Dict[str, List[models.Stream]]:
  """ Get all streams """
  return {'streams': ctrl.get_state().streams}


@api.get('/api/streams/{sid}', tags=['stream'])
def get_stream(ctrl: Api = Depends(get_ctrl), sid: int = params.StreamID) -> models.Stream:
  """ Get Stream with id=**sid** """
  _, stream = utils.find(ctrl.get_state().streams, sid)
  if stream is not None:
    return stream
  raise HTTPException(404, f'stream {sid} not found')


@api.patch('/api/streams/{sid}', tags=['stream'])
def set_stream(update: models.StreamUpdate, ctrl: Api = Depends(get_ctrl), sid: int = params.StreamID) -> models.Status:
  """ Update a stream's configuration (stream=**sid**) """
  return code_response(ctrl, ctrl.set_stream(sid, update))


@api.delete('/api/streams/{sid}', tags=['stream'])
def delete_stream(ctrl: Api = Depends(get_ctrl), sid: int = params.StreamID) -> models.Status:
  """ Delete a stream """
  return code_response(ctrl, ctrl.delete_stream(sid))


@api.post('/api/streams/{sid}/{cmd}', tags=['stream'])
def exec_command(cmd: models.StreamCommand, ctrl: Api = Depends(get_ctrl), sid: int = params.StreamID) -> models.Status:
  """ Executes a comamnd on a stream (stream=**sid**).

    Command options:
    * Play Stream: **play**
    * Pause Stream: **pause**
    * Skip to next song: **next**
    * Stop Stream: **stop**
    * Like/Love Current Song: **love**
    * Ban Current Song (pandora only): **ban**
    * Shelve Current Song (pandora only): **shelve**
    * Restart Stream **restart**

  Supported commands are reported in an attached stream's info.stream_cmds"""
  return code_response(ctrl, ctrl.exec_stream_command(sid, cmd=cmd))


@api.get('/api/streams/{sid}/{pid}/browse', tags=['stream'])
def browse_stream_child(ctrl: Api = Depends(get_ctrl), sid: int = params.StreamID, pid: int = params.ParentID) -> models.BrowsableItemResponse:
  """ Browse the children of a media item in the current stream """
  stream = ctrl.streams[sid]
  if stream is None:
    raise HTTPException(404, f'source {sid} not found')
  if not stream.browsable:
    raise HTTPException(404, f'source {sid} is not browsable')

  return models.BrowsableItemResponse(items=stream.browse(parent=pid))


@api.post('/api/streams/browser/{sid}/browse', tags=['stream'])
def browse_stream(selection: Optional[models.BrowserSelection] = None, ctrl: Api = Depends(get_ctrl), sid: int = params.StreamID) -> models.BrowsableItemResponse:
  """ Browse the top level children of the current stream's media """
  stream = ctrl.streams[sid]
  if stream is None:
    raise HTTPException(404, f'source {sid} not found')

  if not stream.browsable:
    raise HTTPException(404, f'source {sid} is not browsable')

  if selection is not None:
    return models.BrowsableItemResponse(items=stream.browse(path=selection.item))
  return models.BrowsableItemResponse(items=stream.browse())


@api.post('/api/streams/browser/{sid}/play', tags=['stream'])
def play_stream_browser(selection: models.BrowserSelection, ctrl: Api = Depends(get_ctrl), sid: int = params.StreamID) -> models.PlayItemResponse:
  """ Play an item from the current stream's browser """
  stream = ctrl.streams[sid]
  if stream is None:
    raise HTTPException(404, f'source {sid} not found')
  if not stream.browsable:
    raise HTTPException(404, f'source {sid} is not browsable')

  directory = stream.play(selection.item)
  ctrl.sync_stream_info()
  state = code_response(ctrl, ctrl.get_state())

  return models.PlayItemResponse(directory=directory, status=state)


# presets


@api.post('/api/preset', tags=['preset'])
def create_preset(preset: models.Preset, ctrl: Api = Depends(get_ctrl)) -> models.Preset:
  """ Create a new preset configuration """
  return code_response(ctrl, ctrl.create_preset(preset))


@api.get('/api/presets', tags=['preset'])
def get_presets(ctrl: Api = Depends(get_ctrl)) -> Dict[str, List[models.Preset]]:
  """ Get all presets """
  return {'presets': ctrl.get_state().presets}


@api.get('/api/presets/{pid}', tags=['preset'])
def get_preset(ctrl: Api = Depends(get_ctrl), pid: int = params.PresetID) -> models.Preset:
  """ Get Preset with id=**pid** """
  _, preset = utils.find(ctrl.get_state().presets, pid)
  if preset is not None:
    return preset
  raise HTTPException(404, f'preset {pid} not found')


@api.patch('/api/presets/{pid}', tags=['preset'])
def set_preset(update: models.PresetUpdate, ctrl: Api = Depends(get_ctrl), pid: int = params.PresetID) -> models.Status:
  """ Update a preset's configuration (preset=**pid**) """
  return code_response(ctrl, ctrl.set_preset(pid, update))


@api.delete('/api/presets/{pid}', tags=['preset'])
def delete_preset(ctrl: Api = Depends(get_ctrl), pid: int = params.PresetID) -> models.Status:
  """ Delete a preset """
  return code_response(ctrl, ctrl.delete_preset(pid))


@api.post('/api/presets/{pid}/load', tags=['preset'])
def load_preset(ctrl: Api = Depends(get_ctrl), pid: int = params.PresetID) -> models.Status:
  """ Load a preset configuration """
  return code_response(ctrl, ctrl.load_preset(pid))

# PA


@api.post('/api/announce', tags=['announce'])
def announce(announcement: models.Announcement, ctrl: Api = Depends(get_ctrl)) -> models.Status:
  """ Make an announcement.

      Make a PA announcement on one or more zones (default: all enabled Zones) with a `media` URL
      pointing to local or remote audio. The request returns success when the audio is done playing.

      Each zone that is announced to has its current audio playback paused, the announcement
      audio plays at the volume specified, then when the announcement finishes the audio continues
      playing with a small delay.

      The volume of the announcement can be specified in relatively with `vol_f` [0.0, 1.0]
      which uses the [zone.vol_min, zone.vol_min] decibel range configured per zone.
      The volume can alternatively be controlled in absolute decibels with `vol`.
      By default the volume is `vol_f=0.5` specifying a 50% relative volume for each zone.

      The zones to playback on can be specified through `zones`, `groups`, or a combination of the 2.
      if no zone is specified the announcement is played to all zones.

      Behind the scenes this uses VLC and passes the URL from 'media' verbatim and waits
      for VLC to exit when it is done playing.

  """
  return code_response(ctrl, ctrl.announce(announcement))


@api.post('/api/play', tags=['play'])
def play_media(media: models.PlayMedia, ctrl: Api = Depends(get_ctrl)) -> models.Status:
  """ Play media.
  """
  if media.source_id is None:
    raise HTTPException(404, 'source id not found')
  return code_response(ctrl, ctrl.play_media(media))

# Info


@api.get('/api/info', tags=['status'])
def get_info(ctrl: Api = Depends(get_ctrl)) -> models.Info:
  """ Get additional information """
  return code_response(ctrl, ctrl.get_info())


# Admin settings, moved here from the old updater (amplipi/updater/asgi.py, deleted in step 10)

LOGGING_INI = '/var/log/logging.ini'
JOURNALD_CONF = '/etc/systemd/journald.conf'


def validate_logging_ini():
  """Fallback in case the ini file or any individual header doesn't exist, set to default settings. Only really comes up during tests."""
  tmp = '/tmp/logging.ini.tmp'
  ini = LOGGING_INI
  conf = configparser.ConfigParser(strict=False, allow_no_value=True)

  with open(tmp, "+w", encoding="utf-8") as file:
    if os.path.exists(ini):
      conf.read(ini)
    else:
      conf.read(file)

    if not conf.has_section("logging"):
      conf.add_section("logging")

    if not conf.has_option("logging", "auto_off_delay"):
      conf.set("logging", "auto_off_delay", "14")
    auto_off_delay = conf.get("logging", "auto_off_delay", fallback="14")
    if not auto_off_delay.isdigit() and bool(re.fullmatch(r'\d*\.\d+', auto_off_delay)):
      # regex to check decimal state, this would lead to "123.45" and ".45" being true but not "123."
      # Exclude anything that isdigit() as to not overwrite valid user settings
      rounded = round(float(auto_off_delay)) if round(float(auto_off_delay)) > 0 else 1  # Avoid instances where it could be zero as to not set the "do not deactivate" setting
      conf.set("logging", "auto_off_delay", str(rounded))
    elif not auto_off_delay.isdigit():  # Cannot be merged with the first check in an OR case as valid regex catches would be intercepted by that
      conf.set("logging", "auto_off_delay", "14")
    conf.write(file)

  subprocess.run(['sudo', 'mv', tmp, ini], check=True)


def validate_journald_conf():
  """Fallback in case the config file or any individual header doesn't exist, set to default settings"""
  tmp = '/tmp/journald.conf.tmp'
  conf = JOURNALD_CONF
  confparse = configparser.ConfigParser(strict=False, allow_no_value=True)

  with open(tmp, "+w", encoding="utf-8") as file:
    if os.path.exists(conf):
      confparse.read(conf)
    else:
      confparse.read(file)

    if not confparse.has_section("Journal"):
      confparse.add_section("Journal")

    if not confparse.has_option("Journal", "Storage") or confparse.get("Journal", "Storage") not in ("volatile", "persistent"):
      # While volatile is the system's default, having that value either not exist or be invalid points to there being a system error that caused it to get that way
      # Set to persistent just in case
      confparse.set("Journal", "Storage", "persistent")

    # Set everything else to default while preserving user settings
    if not confparse.has_option("Journal", "SyncIntervalSec"):
      confparse.set('Journal', 'SyncIntervalSec', '30s')
    if not confparse.has_option("Journal", "SystemMaxUse"):
      confparse.set('Journal', 'SystemMaxUse', '64M')
    if not confparse.has_option("Journal", "RuntimeMaxUse"):
      confparse.set('Journal', 'RuntimeMaxUse', '64M')
    if not confparse.has_option("Journal", "ForwardToConsole"):
      confparse.set('Journal', 'ForwardToConsole', 'no')
    if not confparse.has_option("Journal", "ForwardToWall"):
      confparse.set('Journal', 'ForwardToWall', 'no')

    confparse.write(file)
  subprocess.run(['sudo', 'mv', tmp, conf], check=True)


@api.get("/api/settings/persist_logs", tags=['config'])
def get_log_persist_state() -> models.PersistLogs:
  """
  Checks /etc/systemd/journald.conf to find if the current storage setting is persistent and returns a bool
  Note that returning false doesn't necessarily mean that logs are set to volatile, and could just mean that the config file is missing the line being read
  """
  validate_journald_conf()
  journalconf = configparser.ConfigParser(strict=False, allow_no_value=True)
  journalconf.read(JOURNALD_CONF)

  validate_logging_ini()
  logconf = configparser.ConfigParser(strict=False, allow_no_value=True)
  logconf.read(LOGGING_INI)

  # Fallback set is the default value of the Storage variable under the Journal header of the conf file
  # Used when the variable cannot be read but the file itself can (implying that the variable is missing, and should be set to a default)
  return models.PersistLogs(persist_logs=journalconf.get("Journal", "Storage", fallback="volatile") == "persistent",
                            auto_off_delay=logconf.get("logging", "auto_off_delay", fallback="14"))


@api.post("/api/settings/persist_logs", tags=['config'], response_class=Response, responses={200: {}})
def toggle_persist_logs(data: models.PersistLogs):
  """Toggles the option within journald to save logs to memory or storage, and sets the length of time before that setting is reset to volatile"""
  try:
    # Just in case
    validate_logging_ini()
    validate_journald_conf()

    state = get_log_persist_state()

    if state.persist_logs != data.persist_logs:
      journaltmp = '/tmp/journald.conf.tmp'
      journal = configparser.ConfigParser(strict=False, allow_no_value=True)
      journal.read(JOURNALD_CONF)

      if not journal.has_section("Journal"):
        journal.add_section('Journal')

      # goal_value is true if you wish to turn persistent logging on and false if you wish to turn it off
      journal.set('Journal', 'Storage', 'persistent' if data.persist_logs else 'volatile')

      with open(journaltmp, 'w', encoding="utf-8") as conf_file:
        journal.write(conf_file)

      subprocess.run(['sudo', 'mv', journaltmp, JOURNALD_CONF], check=True)
      subprocess.run(['sudo', 'systemctl', 'restart', 'systemd-journald'], check=True)
      logger.info(f"persist_logs set to {data.persist_logs}")
    else:
      logger.info("persist_logs unchanged")

    if state.auto_off_delay != data.auto_off_delay:
      logtmp = '/tmp/logging.ini.tmp'
      log = configparser.ConfigParser(strict=False, allow_no_value=True)
      log.read(LOGGING_INI)
      log.set('logging', 'auto_off_delay', f"{data.auto_off_delay}")  # Accept auto_off_delay as an int for type checking, parse to str for configParser validity
      with open(logtmp, 'w', encoding='utf-8') as file:
        log.write(file)
      subprocess.run(['sudo', 'mv', logtmp, LOGGING_INI], check=True)
      logger.info(f"auto_off_delay set to {data.auto_off_delay}")
    else:
      logger.info("auto_off_delay unchanged")
  except Exception as exc:
    logger.exception(str(exc))
    return Response(status_code=500)


@api.post('/api/admin/password', tags=['config'], response_class=Response, responses={200: {}})
def set_admin_password(input: models.PasswordInput):
  """ Sets the admin password and (re)sets its access key. An empty password removes the password. """
  # At present, we don't support multiple human users, just an "admin".
  # This field is potentially still used with API keys though, so it's worthwhile to distinguish
  # (and also permits us forward-looking flexibility.)
  username = "admin"
  if len(input.password) == 0:
    unset_password_hash(username)
  else:
    set_password_hash(username, input.password)
    create_access_key(username)


def _settings_file() -> pathlib.Path:
  return pathlib.Path(defaults.USER_CONFIG_DIR, 'settings.json')


def get_support_endpoint() -> str:
  """ The configured support tunnel API endpoint, '' when unset """
  try:
    return models.SupportEndpoint(**json.loads(_settings_file().read_text(encoding='utf-8'))).support_api_endpoint
  except (OSError, ValueError):
    return ''


@api.get('/api/settings/support_endpoint', tags=['config'])
def get_support_endpoint_setting() -> models.SupportEndpoint:
  """ Get the support tunnel API endpoint ('' when support requests are disabled) """
  return models.SupportEndpoint(support_api_endpoint=get_support_endpoint())


@api.post('/api/settings/support_endpoint', tags=['config'])
def set_support_endpoint_setting(data: models.SupportEndpoint) -> models.SupportEndpoint:
  """ Set the support tunnel API endpoint (https:// URL, or empty to disable support requests) """
  path = _settings_file()
  path.parent.mkdir(mode=0o700, parents=True, exist_ok=True)
  path.write_text(data.model_dump_json(), encoding='utf-8')
  return data


@api.post('/api/support', tags=['config'], response_class=Response, responses={200: {}, 409: {}})
def request_support():
  """ Creates a support tunnel request. Needs a support endpoint (POST /api/settings/support_endpoint). """
  endpoint = get_support_endpoint()
  if not endpoint:
    raise HTTPException(409, 'no support endpoint is configured; enter one in Settings > Admin')
  try:
    out = subprocess.run(
      '/opt/support_tunnel/venv/bin/python3 -m invoke request'.split(),
      capture_output=True,
      cwd='/opt/support_tunnel',
      timeout=120,
      check=True,
      env={**os.environ, 'SUPPORT_TUNNEL_API': endpoint},  # the tunnel tool reads its API URL from this variable
    )
    return Response(content=f"{out.stdout.decode('utf')}", media_type="text/html")
  except Exception as e:
    return Response(content=f"failed to request tunnel: {e}", media_type="text/html")


@app.get('/debug', tags=['status'])
def debug() -> models.DebugResponse:
  """ Returns debug status and configuration. """
  debug_file = pathlib.Path.home().joinpath(".config/amplipi/debug.json")
  if not debug_file.exists():
    return models.DebugResponse()
  try:
    with open(debug_file, encoding='utf-8') as f:
      return models.DebugResponse(**json.load(f))
  except Exception as e:
    logging.exception(f"couldn't load debug file: {e}")
    return models.DebugResponse()


# /healthcheck: every check runs on its own single worker so a hung check holds one thread, never one per request
_HC_TIMEOUT_S = 2.0
_HC_MIN_FREE_BYTES = 1024 * 1024
_HC_PREAMP_STALE_S = 120.0
_HC_LOG_INTERVAL_S = 60.0
_hc_workers: Dict[str, ThreadPoolExecutor] = {}
_hc_pending: Dict[str, Future] = {}
_hc_last_log: Dict[str, float] = {}
_hc_lock = threading.Lock()


def _hc_controller() -> models.HealthCheckItem:
  get_ctrl().get_state()
  return models.HealthCheckItem(ok=True, critical=True)


def _hc_hardware() -> models.HealthCheckItem:
  if os.environ.get('AMPLIPI_EXPECT_HW', '').lower() != 'true':
    return models.HealthCheckItem(ok=True, critical=True, detail='not expected')
  ctrl = get_ctrl()
  bus = getattr(getattr(ctrl._rt, '_bus', None), 'bus', None)  # pylint: disable=protected-access
  if ctrl._mock_hw or bus is None:  # pylint: disable=protected-access
    return models.HealthCheckItem(ok=False, critical=True, detail='hardware expected but running in mock mode')
  return models.HealthCheckItem(ok=True, critical=True)


def _hc_preamps() -> models.HealthCheckItem:
  # reads a timestamp only, no I2C traffic
  preamps = getattr(get_ctrl()._rt, '_bus', None)  # pylint: disable=protected-access
  if getattr(preamps, 'bus', None) is None:
    return models.HealthCheckItem(ok=True, critical=False, detail='mock')
  last_ok = getattr(preamps, 'last_ok', None)
  if last_ok is None:
    return models.HealthCheckItem(ok=False, critical=False, detail='no successful I2C transaction yet')
  age = time.monotonic() - last_ok
  return models.HealthCheckItem(ok=age <= _HC_PREAMP_STALE_S, critical=False, detail=f'last I2C success {age:.0f}s ago')


def _hc_config() -> models.HealthCheckItem:
  ctrl = get_ctrl()
  cfg_dir = os.path.dirname(os.path.abspath(ctrl.config_file))
  problems = []
  if not os.path.isdir(cfg_dir) or not os.access(cfg_dir, os.W_OK):
    problems.append('config directory not writable')
  elif shutil.disk_usage(cfg_dir).free < _HC_MIN_FREE_BYTES:
    problems.append('less than 1 MiB free')
  if ctrl._last_save_error is not None:  # pylint: disable=protected-access
    problems.append(f'last save failed: {ctrl._last_save_error}')  # pylint: disable=protected-access
  return models.HealthCheckItem(ok=not problems, critical=True, detail='; '.join(problems))


def _hc_streams() -> models.HealthCheckItem:
  # shortcut: no stream sets an error state today ('error'/'failed' are the expected names), update when one does
  bad = [f'{sid}:{state}' for sid, stream in list(get_ctrl().streams.items())
         if (state := getattr(stream, 'state', None)) in ('error', 'failed')]
  return models.HealthCheckItem(ok=not bad, critical=False, detail=','.join(bad))


_HC_CHECKS: Dict[str, Callable[[], models.HealthCheckItem]] = {
  'controller': _hc_controller,
  'hardware': _hc_hardware,
  'preamps': _hc_preamps,
  'config': _hc_config,
  'streams': _hc_streams,
}
_HC_CRITICAL = {'controller': True, 'hardware': True, 'preamps': False, 'config': True, 'streams': False}


def _hc_failed(name: str, detail: str) -> models.HealthCheckItem:
  now = time.monotonic()
  if now - _hc_last_log.get(name, -_HC_LOG_INTERVAL_S) >= _HC_LOG_INTERVAL_S:
    _hc_last_log[name] = now
    logging.warning(f'healthcheck {name} failed: {detail}')
  return models.HealthCheckItem(ok=False, critical=_HC_CRITICAL[name], detail=detail)


def _run_health_checks() -> Dict[str, models.HealthCheckItem]:
  """ Run all checks in parallel, each limited to _HC_TIMEOUT_S """
  futures: Dict[str, Future] = {}
  results: Dict[str, models.HealthCheckItem] = {}
  with _hc_lock:
    for name, fn in _HC_CHECKS.items():
      pending = _hc_pending.get(name)
      if pending is not None and not pending.done():
        results[name] = _hc_failed(name, 'timeout (still running)')
        continue
      worker = _hc_workers.setdefault(name, ThreadPoolExecutor(max_workers=1, thread_name_prefix=f'hc-{name}'))
      futures[name] = _hc_pending[name] = worker.submit(fn)
  deadline = time.monotonic() + _HC_TIMEOUT_S
  for name, fut in futures.items():
    try:
      item = fut.result(timeout=max(0.0, deadline - time.monotonic()))
      results[name] = item if item.ok else _hc_failed(name, item.detail)
    except FutureTimeout:
      results[name] = _hc_failed(name, 'timeout')
    except Exception as exc:
      results[name] = _hc_failed(name, f'{type(exc).__name__}: {exc}')
  return {name: results[name] for name in _HC_CHECKS}


@app.get('/healthcheck', tags=['status'])
def healthcheck(response: Response) -> models.HealthCheck:
  """ Unauthenticated health report used by the host's updater: 200 when all critical checks pass, 503 otherwise. Writes nothing. """
  checks = _run_health_checks()
  failing = any(not c.ok and c.critical for c in checks.values())
  degraded = any(not c.ok for c in checks.values())
  if failing:
    response.status_code = 503
  return models.HealthCheck(
    status='failing' if failing else 'degraded' if degraded else 'ok',
    version=utils.detect_version(),
    uptime_s=time.monotonic() - get_ctrl()._init_time,  # pylint: disable=protected-access
    checks=checks)


@api.patch("/api/info/alerts/hide", response_model=List[models.Alert])
def hide_alert(alert: models.Alert):
  """Hide an Alert based on the Alert's message"""
  return utils.hide_alert(message=alert.message)

# include all routes above


app.include_router(api)
app.include_router(auth_router)

# API Documentation


def _model_json_schema(field) -> Optional[Dict[str, Any]]:
  """ Get the json schema of the pydantic model behind a route's body or response field (looking inside List/Optional) """
  try:
    if field:
      tp = field.field_info.annotation
      while not (isinstance(tp, type) and issubclass(tp, models.BaseModel)):
        tp = get_args(tp)[0]
      return tp.model_json_schema()
    return None
  except Exception:
    return None


def get_body_model(route: APIRoute) -> Optional[Dict[str, Any]]:
  """ Get json model for the body of an api request """
  return _model_json_schema(route.body_field)


def get_response_model(route: APIRoute) -> Optional[Dict[str, Any]]:
  """ Get json model for the response of an api request """
  return _model_json_schema(route.response_field)


def add_creation_examples(openapi_schema, route: APIRoute) -> None:
  """ Add creation examples for a given route (for modifying request types) """
  req_model = get_body_model(route)
  if req_model and ('x_examples' in req_model or 'creation_examples' in req_model):
    if 'creation_examples' in req_model:  # prefer creation examples for POST request, this allows us to have different examples for get response and creation requests
      examples = req_model['creation_examples']
    else:
      examples = req_model['x_examples']
    for method in route.methods or []:
      # Only POST, PATCH, and PUT methods have a request body
      if method in {"POST", "PATCH", "PUT"}:
        openapi_schema['paths'][route.path][method.lower()]['requestBody'][
          'content']['application/json']['examples'] = examples


def add_response_examples(openapi_schema, route: APIRoute) -> None:
  """ Add response examples for a given route """
  resp_model = get_response_model(route)
  if resp_model and 'x_examples' in resp_model:
    examples = resp_model['x_examples']
    for method in route.methods or []:
      openapi_schema['paths'][route.path][method.lower()]['responses']['200'][
        'content']['application/json']['examples'] = examples
  if route.path in ['/api/zones', '/api/groups', '/api/sources', '/api/streams', '/api/presets']:
    if 'get' in openapi_schema['paths'][route.path]:
      piece = route.path.replace('/api/', '')
      example_status = list(models.Status.model_json_schema()['x_examples'].values())[0]['value']
      openapi_schema['paths'][route.path]['get']['responses']['200'][
        'content']['application/json']['example'] = {piece: example_status[piece]}


def get_live_examples(tags: List[Union[str, Enum]]) -> Dict[str, Dict[str, Any]]:
  """ Create a list of examples using the live configuration """
  live_examples = {}
  for tag in tags:
    for i in get_ctrl().get_items(str(tag)) or []:
      if isinstance(i.name, str):
        if isinstance(i, models.Stream):
          live_examples[i.name] = {'value': i.id, 'summary': f'{i.name} - {i.type}'}
        else:
          live_examples[i.name] = {'value': i.id, 'summary': i.name}
  return live_examples


def get_xid_param(route):
  """ Check if path has an Xid parameter """
  id_param = None
  for param_name in route.param_convertors:
    if 'id' in param_name and len(param_name) == 3:
      id_param = param_name
      break
  return id_param


def add_example_params(openapi_schema, route: APIRoute) -> None:
  """ Manually add relevant example parameters based on the current configuration (for paths that require parameters) """
  for method in route.methods or []:
    xid_param = get_xid_param(route)
    if xid_param:
      # generate examples for that id parameter
      live_examples = get_live_examples(route.tags)
      # find the matching parameter and add the examples to it
      path_method = openapi_schema['paths'][route.path][method.lower()]
      if 'parameters' in path_method:
        for param in path_method['parameters']:
          if param['name'] == xid_param:
            param['examples'] = live_examples


def api_routes(routes=None) -> List[APIRoute]:
  """ All APIRoutes of the app, including those of included routers (which newer FastAPI wraps in an _IncludedRouter; no prefixes are used) """
  found: List[APIRoute] = []
  for route in app.routes if routes is None else routes:
    if isinstance(route, APIRoute):
      found.append(route)
    elif hasattr(route, 'original_router'):
      found.extend(api_routes(route.original_router.routes))
  return found


def generate_openapi_spec(add_test_docs=True):
  """ Generate the openapi spec using documentation embedded in the models and routes """
  if app.openapi_schema:
    return app.openapi_schema
  openapi_schema = get_openapi(
    title='AmpliPi',
    version='1.0',
    description="This is the AmpliPi home audio system's control server.",
    routes=app.routes,
    tags=[
      {
        'name': 'status',
        'description': 'The status and configuration of the entire system, including sources, zones, groups, and streams.',
      },
      {
        'name': 'source',
        'description': 'Audio source. Can accept audio input from a local (RCA) connection or any stream. Sources can be connected to one or multiple zones, or connected to nothing at all.',
      },
      {
        'name': 'zone',
        'description': 'Stereo output to a set of speakers, typically a room. Individually controllable with its own volume control. Can be connected to one of the 4 audio sources.',
      },
      {
        'name': 'group',
        'description': '''Group of zones. Grouping allows a set of zones to be controlled together. A zone can belong to multiple groups, allowing for different levels of abstraction, e.g. Guest Bedroom can belong to both the 'Upstairs' and 'Whole House' groups.'''
      },
      {
        'name': 'stream',
        'description': 'Digital stream that can be connected to a source, e.g. Pandora, AirPlay, Spotify, Internet Radio, DLNA.',
      },
      {
        'name': 'preset',
        'description': '''A partial system configuration. Used to load specific configurations, such as "Home Theater" mode where the living room speakers are connected to the TV's audio output.''',
      }
    ],
    servers=[{
      'url': '',
      'description': 'AmpliPi Controller'
    }],
  )

  openapi_schema['info']['contact'] = {
    'email': 'info@micro-nova.com',
    'name': 'Micronova',
    'url': 'http://micro-nova.com',
  }
  openapi_schema['info']['license'] = {
    'name': 'GPL',
    'url': 'https://github.com/micro-nova/AmpliPi/blob/main/COPYING',
  }

  # Manually add examples present in pydantic Model json_schema_extra into openAPI schema
  for route in api_routes():
    add_creation_examples(openapi_schema, route)
    add_response_examples(openapi_schema, route)

  if not add_test_docs:
    return openapi_schema

  for route in api_routes():
    add_example_params(openapi_schema, route)

  return openapi_schema


YAML_DESCRIPTION = """| # The links in the description below are tested to work with redoc and may not be portable
    This is the AmpliPi home audio system's control server.

    # Configuration

    This web interface allows you to control and configure your AmpliPi device.
    At the moment the API is the only way to configure the AmpliPi.

    If you set a password on the update page, you will need to provide a session token to any API requests. This token is available for viewing on the `Settings` -> `About` page. You can provide the token either as a query parameter called "?api-key=" or as a cookie named "amplipi-session". If there are no user passwords set, you can disregard this authentication scheme.

    ## Try it out!

    __Using this web interface to test API commands:__

      1. Go to an API request
      1. Pick one of the examples
      1. Edit it
      1. Press the try button, it will send an API command/request to the AmpliPi

    __Try getting the status:__

      1. Go to [Status -> Get Status](#get-/api)
      1. Click the Try button, you will see a response below with the full status/config of the AmpliPi controller

    __Try changing a zone's name:__

      1. Go to [Zone -> Update Zone](#patch-/api/zones/-zid-)
      1. Next to **PATH PARAMETERS** click Zone 2 to fill in Zone 2's id
      1. Under **REQUEST BODY** click Example and select "Change Name"
      1. Edit the name to what you want to call the zone
      1. Click the Try button, you will see a response below with the full status/config of the AmpliPi controller

    __Try changing a group's name and zones:__

      1. Go to [Group -> Update Group](#patch-/api/groups/-gid-)
      1. Next to **PATH PARAMETERS** click Group 1 to fill in Group 1's id
      1. Under **REQUEST BODY** click Example and select "Rezone Group"
      1. Edit the name to what you want to call the group
      1. Edit the zones that belong to the group
      1. Click the Try button, you will see a response below with the full status/config of the AmpliPi controller

    __Try creating a new group:__

      1. Go to [Group -> Create Group](#post-/api/group)
      1. Under **REQUEST BODY** click Example and select "Upstairs Group"
      1. Edit the group name or zones array
      1. Click the Try button, you will see a response below with the new group

    __Here are some other things that you might want to change:__

      - [Stream -> Create new stream](#post-/api/stream)
      - [Preset -> Create preset](#post-/api/preset) (Have a look at the model to see what can be added here)
      - [Source -> Set source](#patch-/api/sources/-sid-) (Try updating Source 1's name to "TV")

    # More Info

    Check out all of the different things you can do with this API:

      - [Status](#tag--status)
      - [Source](#tag--source)
      - [Zone](#tag--zone)
      - [Group](#tag--group)
      - [Stream](#tag--stream)
      - [Preset](#tag--preset)

    # OpenAPI

    This API is documented using the OpenAPI specification
"""


@lru_cache(2)
def create_yaml_doc() -> str:
  """ Create the openapi yaml schema intended for display by rapidaoc

  We use yaml here for its human readability.
  """
  openapi = app.openapi()
  # use a placeholder for the description, multiline strings weren't using block formatting
  openapi['info']['description'] = '$REPLACE_ME$'
  yaml_s = yaml.safe_dump(openapi, sort_keys=False, allow_unicode=True)
  # fix the long description
  return str(yaml_s).replace('$REPLACE_ME$', YAML_DESCRIPTION)

# additional yaml version of openapi.json
# this is much more human readable


@app.get('/openapi.yaml', include_in_schema=False)
def read_openapi_yaml() -> Response:
  """ Read the openapi yaml file

  This much more human readable than the json version """
  return Response(create_yaml_doc(), media_type='text/yaml')


@app.get('/openapi.json', include_in_schema=False)
def read_openapi_json():
  """ Read the openapi json file

  This is slightly easier to process by our test framework """
  return app.openapi()


app.openapi = generate_openapi_spec  # type: ignore

# Documentation


@app.get('/doc', include_in_schema=False)
def doc():
  """ Get the API documentation """
  # TODO: add hosted python docs as well
  return FileResponse(f'{TEMPLATE_DIR}/rest-api-doc.html')


class CachelessFiles(StaticFiles):
  """Filters what files should or shouldn't be cached by a user's browser"""

  async def get_response(self, path, scope):
    response = await super().get_response(path, scope)

    content_type = response.headers.get("content-type", "")

    # Vite wraps all javascript and CSS files into bundles called index_[hash].js index_[hash].css
    # That causes this check to only let images into the cache

    # The fact that those files are hashed _should_ make it so that old files are replaced with new files with new hashes post-update
    # but the endpoint that provides the files has a cached response that contains the old files
    if content_type.startswith("text/html") or "index" in path:
      # index.html (root + SPA fallback)
      response.headers["Cache-Control"] = "no-cache, no-store, must-revalidate"
      response.headers["Pragma"] = "no-cache"
      response.headers["Expires"] = "0"
    else:
      # all versioned/static assets
      response.headers["Cache-Control"] = "public, max-age=31536000, immutable"

    return response


# Website
app.mount('/', StaticFiles(directory=WEB_DIR, html=True), name='web')


def create_app(mock_ctrl=None, mock_streams=None, config_file=None, delay_saves=None, settings: models.AppSettings = models.AppSettings()) -> FastAPI:
  """ Create the AmpliPi web app with a specific configuration """
  # specify old parameters
  if mock_ctrl is not None:
    settings.mock_ctrl = mock_ctrl
  if mock_streams is not None:
    settings.mock_streams = mock_streams
  if config_file is not None:
    settings.config_file = config_file
  if delay_saves is not None:
    settings.delay_saves = delay_saves
  get_ctrl().reinit(settings, change_notifier=notify_on_change)
  return app

# Shutdown


@app.on_event('shutdown')
def on_shutdown():
  logging.info('Shutting down AmpliPi')
  # gracefully shutdown the underlying controller
  _ctrl = get_ctrl()
  get_ctrl.cache_clear()
  del _ctrl
  logging.info('webserver shutdown complete')


if __name__ == '__main__':
  # Create the openapi yaml file describing the AmpliPi API
  parser = argparse.ArgumentParser(description="Create AmpliPi's openapi spec in YAML")
  parser.add_argument('file', type=argparse.FileType('w'))
  args = parser.parse_args()
  with args.file as file:
    file.write(create_yaml_doc())
