"""Integration test of the Celery tasks against a real redis (skipped when there is neither redis-server nor TEST_REDIS_URL)."""
import json
import os
import re
import shutil
import signal
import socket
import subprocess
import tempfile
import threading
import time
from http.server import BaseHTTPRequestHandler, HTTPServer

import pytest
from celery.contrib.testing.worker import start_worker

import context  # noqa: F401  # makes amplipi importable
from amplipi import tasks

# CI points TEST_REDIS_URL at a redis service container; otherwise a throwaway local redis-server is started.
REDIS_URL = os.environ.get('TEST_REDIS_URL')
pytestmark = pytest.mark.skipif(REDIS_URL is None and shutil.which('redis-server') is None,
                                reason='redis-server is not installed and TEST_REDIS_URL is not set')


def _free_port() -> int:
  with socket.socket() as s:
    s.bind(('127.0.0.1', 0))
    return s.getsockname()[1]


def _redis_version() -> tuple:
  out = subprocess.run(['redis-server', '--version'], capture_output=True, text=True, check=True).stdout
  return tuple(int(x) for x in re.search(r'v=(\d+)\.(\d+)', out).groups())  # type: ignore[union-attr]


@pytest.fixture(scope='module')
def broker_url():
  """The url of TEST_REDIS_URL, or of a throwaway redis-server started here."""
  if REDIS_URL:
    yield REDIS_URL
    return
  # kombu's redis transport uses ZRANGE BYSCORE; on older servers the worker thread dies and start_worker blocks forever
  if _redis_version() < (6, 2):
    pytest.skip('redis-server >= 6.2 is required by kombu')
  port = _free_port()
  log = tempfile.TemporaryFile()
  redis = subprocess.Popen(['redis-server', '--port', str(port), '--bind', '127.0.0.1', '--save', '', '--appendonly', 'no'],
                           stdout=log, stderr=subprocess.STDOUT)
  try:
    deadline = time.time() + 10
    while True:
      try:
        socket.create_connection(('127.0.0.1', port), timeout=0.2).close()
        break
      except OSError:
        assert time.time() < deadline, 'redis-server did not start'
        time.sleep(0.1)
    yield f'redis://127.0.0.1:{port}'
  finally:
    redis.terminate()
    redis.wait(timeout=10)
    log.seek(0)
    print('redis-server output:\n' + log.read().decode(errors='replace'))
    log.close()


@pytest.fixture(scope='module')
def worker(broker_url):
  """An in-process celery worker consuming from the broker."""
  old_broker = tasks.app.conf.broker_url
  tasks.app.conf.broker_url = broker_url

  def on_alarm(*_):
    raise TimeoutError('celery worker did not start in 30s')

  old_handler = signal.signal(signal.SIGALRM, on_alarm)
  signal.alarm(30)  # start_worker waits forever if the worker thread dies, so bound it
  try:
    cm = start_worker(tasks.app, perform_ping_check=False, pool='solo', shutdown_timeout=10)
    cm.__enter__()
  except BaseException:
    tasks.app.conf.broker_url = old_broker
    raise
  finally:
    signal.alarm(0)
    signal.signal(signal.SIGALRM, old_handler)
  try:
    yield
  finally:
    cm.__exit__(None, None, None)
    tasks.app.conf.broker_url = old_broker


@pytest.fixture
def receiver():
  """A local HTTP server recording the POSTs it gets and replying with status 200 (or `status`)."""
  got: list = []
  arrived = threading.Event()

  class Handler(BaseHTTPRequestHandler):
    status = 200

    def do_POST(self):
      body = self.rfile.read(int(self.headers.get('Content-Length', 0)))
      got.append((self.path, json.loads(body) if body else None))
      self.send_response(self.status)
      self.send_header('Content-Type', 'application/json')
      self.end_headers()
      self.wfile.write(b'{}')
      arrived.set()

    def log_message(self, *args):
      pass

  server = HTTPServer(('127.0.0.1', 0), Handler)
  threading.Thread(target=server.serve_forever, daemon=True).start()
  yield f'http://127.0.0.1:{server.server_port}', got, arrived
  server.shutdown()
  server.server_close()


@pytest.mark.usefixtures('worker')
def test_post_task_round_trips_through_redis(receiver):
  """tasks.post.delay() is queued in redis, run by the worker and results in a JSON POST."""
  base, got, arrived = receiver
  result = tasks.post.delay(f'{base}/volume', data={'volume': 42})
  assert arrived.wait(timeout=15), 'the worker never sent the POST'
  assert got == [('/volume', {'volume': 42})]
  assert result.id  # the broker accepted the task
