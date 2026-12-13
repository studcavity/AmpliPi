"""Integration test of the Celery tasks against a real redis-server (skipped when redis-server is not installed)."""
import json
import shutil
import socket
import subprocess
import threading
import time
from http.server import BaseHTTPRequestHandler, HTTPServer

import pytest
from celery.contrib.testing.worker import start_worker

import context  # noqa: F401  # makes amplipi importable
from amplipi import tasks

pytestmark = pytest.mark.skipif(shutil.which('redis-server') is None, reason='redis-server is not installed')


def _free_port() -> int:
  with socket.socket() as s:
    s.bind(('127.0.0.1', 0))
    return s.getsockname()[1]


@pytest.fixture(scope='module')
def worker():
  """A real redis-server plus an in-process celery worker consuming from it."""
  port = _free_port()
  redis = subprocess.Popen(['redis-server', '--port', str(port), '--bind', '127.0.0.1', '--save', '', '--appendonly', 'no'],
                           stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
  old_broker = tasks.app.conf.broker_url
  try:
    deadline = time.time() + 10
    while True:
      try:
        socket.create_connection(('127.0.0.1', port), timeout=0.2).close()
        break
      except OSError:
        assert time.time() < deadline, 'redis-server did not start'
        time.sleep(0.1)
    tasks.app.conf.broker_url = f'redis://127.0.0.1:{port}'
    with start_worker(tasks.app, perform_ping_check=False, pool='solo', shutdown_timeout=10):
      yield
  finally:
    tasks.app.conf.broker_url = old_broker
    redis.terminate()
    redis.wait(timeout=10)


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
