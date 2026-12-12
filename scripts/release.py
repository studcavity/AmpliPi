#!/usr/bin/env python3
"""Plan and prepare an automated release from the conventional commits since the last one.

  release.py plan            print `release=true|false`, `version=X.Y.Z`, `previous=TAG` (for $GITHUB_OUTPUT)
  release.py apply VERSION   fill VERSION into CHANGELOG.md and pyproject.toml
  release.py notes VERSION   print VERSION's section of CHANGELOG.md (the GitHub release notes)

Version bump: a breaking change -> major; feat -> minor; fix, perf or refactor -> patch.
Any other type (docs, test, ci, chore, style, ...) alone does not release.
"""
import re
import subprocess
import sys
from pathlib import Path
from typing import Dict, List, NamedTuple, Optional, Tuple

ROOT = Path(__file__).resolve().parent.parent
STABLE_TAG = re.compile(r'^(\d+)\.(\d+)\.(\d+)$')
CONVENTIONAL = re.compile(r'^(?P<type>\w+)(\((?P<scope>[^)]*)\))?(?P<bang>!)?: (?P<desc>.+)$')
RELEASED_HEADING = re.compile(r'^# (\d+\.\d+\.\d+\S*)\s*$')


class Commit(NamedTuple):
  """ A parsed commit message """
  type: str
  desc: str
  breaking: bool


def parse_commit(message: str) -> Optional[Commit]:
  """ Parse a conventional commit message, returns None for anything else (and for release commits) """
  subject, _, body = message.partition('\n')
  match = CONVENTIONAL.match(subject.strip())
  if not match or (match['type'] == 'chore' and match['scope'] == 'release'):
    return None
  breaking = bool(match['bang']) or re.search(r'^BREAKING[ -]CHANGE:', body, re.M) is not None
  return Commit(match['type'].lower(), match['desc'].strip(), breaking)


def parse_version(tag: str) -> Optional[Tuple[int, int, int]]:
  """ (major, minor, patch) of a stable x.y.z tag, None for anything else (pre-releases, other tags) """
  match = STABLE_TAG.match(tag)
  return (int(match[1]), int(match[2]), int(match[3])) if match else None


def next_version(previous: Tuple[int, int, int], commits: List[Commit]) -> Optional[str]:
  """ The version these commits release on top of previous, None if they don't release """
  major, minor, patch = previous
  if any(c.breaking for c in commits):
    return f'{major + 1}.0.0'
  if any(c.type == 'feat' for c in commits):
    return f'{major}.{minor + 1}.0'
  if any(c.type in ('fix', 'perf', 'refactor') for c in commits):
    return f'{major}.{minor}.{patch + 1}'
  return None


def merge_pending(changelog: str, fallback: List[str]) -> Tuple[List[str], str]:
  """ Merge everything above the newest released heading into one body, grouped like the entries around it

  Returns (lines for the new version's section, the rest of the changelog from the newest release on).
  The pending sections are the 'Future Release' heading and the commit-link heading the project was
  forked at, both of which sit above the newest version heading.
  """
  lines = changelog.splitlines()
  first_release = next((i for i, line in enumerate(lines) if RELEASED_HEADING.match(line)), len(lines))
  groups: Dict[str, List[str]] = {}
  group = None
  for line in lines[1:first_release]:
    if line.startswith('* '):
      group = groups.setdefault(line, [])
    elif line.startswith('  * ') and group is not None:
      group.append(line)
  if not any(groups.values()) and fallback:
    groups['* System'] = [f'  * {entry}' for entry in fallback]
  body = [line for name, items in groups.items() if items for line in [name] + items]
  return body, '\n'.join(lines[first_release:]) + '\n'


def apply_changelog(changelog: str, version: str, fallback: List[str]) -> str:
  """ Move the pending entries under the new version, leaving an empty Future Release heading on top """
  title = changelog.splitlines()[0]
  body, rest = merge_pending(changelog, fallback)
  return '\n'.join([title, '', '# Future Release', '', f'# {version}'] + body) + '\n\n' + rest


def apply_pyproject(pyproject: str, version: str) -> str:
  """ Set the package version, the same as `poetry version` """
  updated, count = re.subn(r'^version = ".*"$', f'version = "{version}"', pyproject, count=1, flags=re.M)
  if count != 1:
    raise ValueError('no version line in pyproject.toml')
  return updated


def release_notes(changelog: str, version: str) -> str:
  """ The body of the changelog section of a version """
  lines = changelog.splitlines()
  start = lines.index(f'# {version}') + 1
  end = next((i for i in range(start, len(lines)) if lines[i].startswith('# ')), len(lines))
  return '\n'.join(lines[start:end]).strip() + '\n'


def git(*args: str) -> str:
  """ Run git in the repo and return its output """
  return subprocess.run(['git', *args], cwd=ROOT, check=True, capture_output=True, text=True).stdout


def last_release() -> Tuple[str, Tuple[int, int, int]]:
  """ The newest stable release tag """
  tags = [(parse_version(t), t) for t in git('tag').split()]
  versions = sorted((v, t) for v, t in tags if v)
  if not versions:
    raise SystemExit('no stable release tag found, fetch tags (git fetch --tags)')
  return versions[-1][1], versions[-1][0]


def commits_since(tag: str) -> List[Commit]:
  """ Conventional commits reachable from HEAD but not from the release tag """
  raw = git('log', f'{tag}..HEAD', '--format=%B%x00').split('\x00')
  return [c for c in (parse_commit(m.strip()) for m in raw if m.strip()) if c]


def plan() -> int:
  """ Print the GITHUB_OUTPUT lines describing the next release """
  tag, previous = last_release()
  commits = commits_since(tag)
  version = next_version(previous, commits)
  print(f'release={"true" if version else "false"}')
  print(f'version={version or ""}')
  print(f'previous={tag}')
  return 0


def apply(version: str) -> int:
  """ Write the version into CHANGELOG.md and pyproject.toml """
  tag, _ = last_release()
  fallback = [c.desc[0].upper() + c.desc[1:] for c in commits_since(tag) if c.type in ('feat', 'fix', 'perf', 'refactor') or c.breaking]
  changelog = ROOT / 'CHANGELOG.md'
  changelog.write_text(apply_changelog(changelog.read_text(encoding='utf-8'), version, fallback), encoding='utf-8')
  pyproject = ROOT / 'pyproject.toml'
  pyproject.write_text(apply_pyproject(pyproject.read_text(encoding='utf-8'), version), encoding='utf-8')
  return 0


def main(argv: List[str]) -> int:
  """ Command line entry point """
  if argv[:1] == ['plan']:
    return plan()
  if len(argv) == 2 and argv[0] == 'apply':
    return apply(argv[1])
  if len(argv) == 2 and argv[0] == 'notes':
    print(release_notes((ROOT / 'CHANGELOG.md').read_text(encoding='utf-8'), argv[1]), end='')
    return 0
  print(__doc__)
  return 2


if __name__ == '__main__':
  sys.exit(main(sys.argv[1:]))
