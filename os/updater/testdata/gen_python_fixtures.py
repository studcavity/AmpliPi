#!/usr/bin/env python3
"""Make python-fixtures.json: requests signed by the Python libraries the web app uses (http-message-signatures 3.1.0, cryptography),
which auth/verify_test.go verifies with the Go Verifier. Run with the repository's venv:  venv/bin/python os/updater/testdata/gen_python_fixtures.py
The fixtures are static, so the Go test sets the verifier's clock to each fixture's `created` time."""
import hashlib
import json
import pathlib
import secrets

from cryptography.hazmat.primitives import serialization
from cryptography.hazmat.primitives.asymmetric import ec, mldsa
import requests
from http_message_signatures import ContentDigest, HTTPMessageSigner, MappingKeyResolver, algorithms


class Sha512(ContentDigest):
  algorithm = 'sha-512'


class Signer(HTTPMessageSigner):
  content_digest_class = Sha512


def pem(pub):
  return pub.public_bytes(serialization.Encoding.PEM, serialization.PublicFormat.SubjectPublicKeyInfo).decode()


def key_id_of(pub):
  """The enrolled key id: the first 16 hex digits of the SHA-256 of the SubjectPublicKeyInfo DER"""
  der = pub.public_bytes(serialization.Encoding.DER, serialization.PublicFormat.SubjectPublicKeyInfo)
  return hashlib.sha256(der).digest()[:8].hex()


def fixture(name, alg_cls, alg_name, key, pub, method, url, body):
  key_id = key_id_of(pub)
  req = requests.Request(method, url, data=body).prepare()
  Signer(signature_algorithm=alg_cls, key_resolver=MappingKeyResolver(public_keys={}, private_keys={key_id: key})).sign(
    req, key_id=key_id, tag='amplipi', nonce=secrets.token_urlsafe(18), include_alg=True,
    covered_component_ids=('@method', '@target-uri', 'content-digest'), body=body)
  created = int(req.headers['Signature-Input'].split('created=')[1].split(';')[0])
  return {'name': name, 'alg': alg_name, 'key_id': key_id, 'public_key': pem(pub), 'method': method, 'url': url,
          'body': body.decode(), 'created': created,
          'headers': {k: req.headers[k] for k in ('Content-Digest', 'Signature-Input', 'Signature')}}


def main():
  ml = mldsa.MLDSA87PrivateKey.from_seed_bytes(bytes(range(32)))
  p384 = ec.generate_private_key(ec.SECP384R1())
  out = [
    fixture('ml-dsa-87 post with body', algorithms.ML_DSA_87, 'ml-dsa-87', ml, ml.public_key(),
            'POST', 'http://amplipi.local:5001/api/container/apply', b'{"version": "1.2.3"}'),
    fixture('ml-dsa-87 empty body', algorithms.ML_DSA_87, 'ml-dsa-87', ml, ml.public_key(),
            'POST', 'http://10.0.0.2:5001/api/host/reboot', b''),
    fixture('p-384 get', algorithms.ECDSA_P384_SHA384, 'ecdsa-p384-sha384', p384, p384.public_key(),
            'GET', 'http://amplipi.local:5001/api/status?verbose=1', b''),
  ]
  path = pathlib.Path(__file__).with_name('python-fixtures.json')
  path.write_text(json.dumps(out, indent=1) + '\n')
  print('wrote', path)


if __name__ == '__main__':
  main()
