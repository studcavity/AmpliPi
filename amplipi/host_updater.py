""" Calls from the web app to the host's updater (amplipi-updater, port 5001): reboot and power off the host, restart the container.

The updater starts the container with AMPLIPI_HOST_KEY, the base64 32-byte seed of a fresh ML-DSA-87 key that it makes at every
start, and writes {"updater_url": ...} to /etc/amplipi/host.json. Requests are signed with RFC 9421 (key id "container", tag
"amplipi", method, target URI and a SHA-512 Content-Digest); see okf/architecture/network-security.md. The seed is never logged
and never part of a response.
"""
import base64
import binascii
import logging
import os
import secrets
from typing import Optional

import requests
from cryptography.hazmat.primitives.asymmetric import mldsa
from http_message_signatures import HTTPMessageSigner, MappingKeyResolver, algorithms, ContentDigest

from amplipi import utils

KEY_ID = 'container'
TAG = 'amplipi'
HOST_KEY_ENV = 'AMPLIPI_HOST_KEY'


class UpdaterError(Exception):
  """ The updater could not be reached or refused the request """


class Sha512ContentDigest(ContentDigest):
  """ The profile requires sha-512 (CNSA excludes sha-256) """
  algorithm = 'sha-512'


class _Signer(HTTPMessageSigner):
  content_digest_class = Sha512ContentDigest


def host_key() -> Optional[mldsa.MLDSA87PrivateKey]:
  """ The per-start key from the environment, or None when this container has no host updater """
  seed_b64 = os.environ.get(HOST_KEY_ENV, '')
  if not seed_b64:
    return None
  try:
    return mldsa.MLDSA87PrivateKey.from_seed_bytes(base64.b64decode(seed_b64, validate=True))
  except (binascii.Error, ValueError):
    logging.error(f'{HOST_KEY_ENV} is set but is not a base64 ML-DSA-87 seed')  # the value itself is never logged
    return None


def available() -> bool:
  """ Is there a host updater to call (a key and a URL)? Otherwise the app acts on its own container as before. """
  return host_key() is not None and bool(utils.host_updater_url())


def post(path: str, timeout: float = 10.0) -> None:
  """ POST path to the updater, signed. Raises UpdaterError when it cannot be reached or does not answer 2xx. """
  key = host_key()
  base = utils.host_updater_url()
  if key is None or not base:
    raise UpdaterError('no host updater')
  req = requests.Request('POST', base.rstrip('/') + path, data=b'').prepare()
  signer = _Signer(signature_algorithm=algorithms.ML_DSA_87,
                   key_resolver=MappingKeyResolver(public_keys={}, private_keys={KEY_ID: key}))
  signer.sign(req, key_id=KEY_ID, tag=TAG, nonce=secrets.token_urlsafe(18), include_alg=True,
              covered_component_ids=('@method', '@target-uri', 'content-digest'), body=b'')
  try:
    resp = requests.Session().send(req, timeout=timeout)
  except requests.RequestException as e:
    raise UpdaterError(f'the host updater is not reachable: {type(e).__name__}') from e
  if not resp.ok:
    raise UpdaterError(f'the host updater answered {resp.status_code}')
