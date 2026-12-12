#!/usr/bin/python3

"""
Test scripts/release.py, which decides and prepares automated releases.
Run with pytest, ie. pytest tests/test_release.py
"""

import importlib.util
import os
import subprocess

import pytest

SPEC = importlib.util.spec_from_file_location(
  'release', os.path.join(os.path.dirname(__file__), '..', 'scripts', 'release.py'))
release = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(release)


def bump(version, *messages):
  """ The next version for commit messages on top of a version """
  commits = [c for c in map(release.parse_commit, messages) if c]
  return release.next_version(release.parse_version(version), commits)


def test_parse_commit():
  assert release.parse_commit('feat(web): add x') == release.Commit('feat', 'add x', False)
  assert release.parse_commit('fix!: drop y').breaking
  assert release.parse_commit('feat: z\n\nBREAKING CHANGE: gone').breaking
  assert not release.parse_commit('feat: z\n\nmentions BREAKING CHANGE: inline').breaking
  assert release.parse_commit('Update the thing') is None
  assert release.parse_commit('chore(release): 1.2.3') is None


@pytest.mark.parametrize('previous, messages, expected', [
  ('0.4.11', ['fix: a'], '0.4.12'),
  ('0.4.11', ['perf: a'], '0.4.12'),
  ('0.4.11', ['refactor: a'], '0.4.12'),
  ('0.4.11', ['feat: a'], '0.5.0'),
  ('0.4.11', ['feat: a', 'fix: b', 'docs: c'], '0.5.0'),
  ('0.4.11', ['fix!: a'], '1.0.0'),
  ('1.2.3', ['fix: a'], '1.2.4'),
  ('1.2.3', ['feat: a', 'fix: b'], '1.3.0'),
  ('1.2.3', ['feat: a\n\nBREAKING CHANGE: b'], '2.0.0'),
  ('0.4.11', ['docs: a', 'test: b', 'ci: c', 'chore: d', 'style: f'], None),
  ('0.4.11', ['Merge branch main', 'chore(release): 0.4.12'], None),
  ('0.4.11', [], None),
])
def test_next_version(previous, messages, expected):
  assert bump(previous, *messages) == expected


def test_parse_version_ignores_prereleases_and_other_tags():
  assert release.parse_version('0.4.12') == (0, 4, 12)
  assert release.parse_version('0.4.12-beta.0') is None
  assert release.parse_version('old_preout_mute') is None


CHANGELOG = """# AmpliPi Software Releases

# Future Release
* Web App
  * Fixed a
* Developing
  * Added b

# [micro-nova/AmpliPi#abc1234](https://example.com/abc1234)
* System
  * Upgraded c
* Web App
  * Fixed d

# 0.4.11
* System
  * Older e
"""


def test_apply_changelog_merges_pending_sections():
  out = release.apply_changelog(CHANGELOG, '0.4.12', [])
  assert out == """# AmpliPi Software Releases

# Future Release

# 0.4.12
* Web App
  * Fixed a
  * Fixed d
* Developing
  * Added b
* System
  * Upgraded c

# 0.4.11
* System
  * Older e
"""
  # the next release starts from the empty heading and the previous release is left alone
  assert release.release_notes(out, '0.4.12').splitlines()[0] == '* Web App'
  assert release.release_notes(out, '0.4.11') == '* System\n  * Older e\n'


def test_apply_changelog_without_entries_uses_commit_subjects():
  empty = '# AmpliPi Software Releases\n\n# Future Release\n\n# 0.4.11\n* System\n  * Older e\n'
  out = release.apply_changelog(empty, '0.4.12', ['Fixed x'])
  assert '# 0.4.12\n* System\n  * Fixed x\n\n# 0.4.11' in out


def test_apply_pyproject():
  assert release.apply_pyproject('[tool.poetry]\nname = "a"\nversion = "0.4.11"\n', '0.4.12') == \
      '[tool.poetry]\nname = "a"\nversion = "0.4.12"\n'
  with pytest.raises(ValueError):
    release.apply_pyproject('[tool.poetry]\nname = "a"\n', '0.4.12')


def released_part(changelog):
  """ The changelog from the newest version heading on, which a PR must not touch """
  lines = changelog.splitlines()
  return lines[next(i for i, line in enumerate(lines) if release.RELEASED_HEADING.match(line)):]


def test_released_part_excludes_future_release():
  text = '# T\n\n# Future Release\n* System\n  * New\n\n# 0.4.1\n* System\n  * Old\n'
  assert released_part(text) == ['# 0.4.1', '* System', '  * Old']


def git(*args):
  root = os.path.join(os.path.dirname(__file__), '..')
  return subprocess.run(['git', *args], cwd=root, capture_output=True, text=True, check=True).stdout


def test_changelog_entries_are_under_future_release():
  """ A PR must add its entries under Future Release, not under an already released version """
  try:
    base = git('merge-base', 'HEAD', 'origin/main').strip()
    head = git('rev-parse', 'HEAD').strip()
    old = git('show', f'{base}:CHANGELOG.md')
  except (subprocess.CalledProcessError, FileNotFoundError):
    pytest.skip('no origin/main to compare CHANGELOG.md with')
  if base == head:
    pytest.skip('on origin/main, so the release workflow may edit released sections')
  with open(os.path.join(os.path.dirname(__file__), '..', 'CHANGELOG.md'), encoding='utf-8') as f:
    new = f.read()
  assert released_part(new) == released_part(old), \
      'CHANGELOG.md changed below a version heading: add entries under "# Future Release" instead'
