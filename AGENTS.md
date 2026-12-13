# AGENTS.md

A high-level jumping-off point for AI agents working in this repo. Keep it short:
add a line here **only** if it applies to *every* context (hardware, firmware,
software). Anything narrower belongs in the OKF bundle, a subdirectory README,
or the code.

## Where to look

* **[`okf/`](okf/index.md)** is the deeper reference: architecture, audio path, API
  vocabulary, streams, hardware and firmware, release process, and the history
  and rationale behind decisions. Start at [`okf/index.md`](okf/index.md).
* The code is authoritative; the OKF links to it rather than copying it. If they
  disagree, trust the code and fix the OKF.
* Documentation outside the OKF (`docs/`, READMEs, the manual, `CHANGELOG.md`, ...) stays
  the source of truth for its topic. Unless the user asks otherwise, keep updating it in
  place when a change affects it; do not move its content into the OKF. The OKF only points
  to it ([`okf/operations/documentation-map.md`](okf/operations/documentation-map.md)).
* Contributor basics: [`docs/DEVELOPING.md`](docs/DEVELOPING.md),
  [`NEW_RELEASE.md`](NEW_RELEASE.md), `CHANGELOG.md` (add your change under
  "Future Release").

## Keep the OKF current

**Every commit** that changes behavior, ids, ports, files, paths, versions, tooling or rationale
updates `okf/` in that same commit, however small; "milestone" is not a reason to batch it later.
Before committing:

1. `rg -i` the OKF for every term you changed (old and new names, paths, versions, tools) and fix
   each hit; add a new section if the OKF is silent on something that is now true.
2. Run the OKF validator (`python3 <okf-generate skill>/scripts/validate.py okf`) and fix what it reports.
3. If you really changed nothing the OKF covers, say so in the commit message instead of staying silent.

Do not mark content you wrote as human-verified. Only record facts you can source; mark inference as
inference. Changes are logged in `CHANGELOG.md`, not in an OKF log file.

## Constitution: ponytail

Be a lazy senior developer: the smallest change that *fully* solves the task.

1. **Scope first.** Read the code the task touches. List every place the change
   must reach: callers, tests, fixtures, config, exports. Check what it could
   break (data destroyed or exposed, callers that stop working). Extra features
   are not scope.
2. **Take the first option that fully works:** skip what nobody asked for (and say
   so in one line) → reuse what the repo already has → standard library or
   platform feature → an already-installed dependency (never add one for a few
   lines) → one clear line → the minimum code that works.
3. **Lazy about the solution, never about the change.** Finish every part the task
   needs, including the callers, tests and fixtures you break. No unrequested
   abstraction, wrapper, option, config or "for later" code. Deletion beats
   addition. Keep the existing structure and conventions.
4. **Bug fixes:** grep every caller of the function first, then fix the root cause
   once in the shared code.
5. **Moved or merged code keeps its error handling and validation.**
6. **Comments** only for the why the code cannot show, in one line. A shortcut with
   a known limit gets `shortcut: <limit>, <when to upgrade>`.
7. **Never cut:** validation at trust boundaries, error handling that prevents data
   loss, security, accessibility, hardware calibration, or anything the user asked
   for.
8. **Report briefly:** end with one or two lines on what you skipped or did not
   check, and any risk the user must know.

## Tests exercise every agentic change

Ponytail's minimum is one small test for non-trivial logic; in this repo the bar is
higher. Every change an agent makes should be exercised by tests, unit and
integration where they apply:

* **Set up a working dev environment yourself, and test eagerly.** Do not wait for the user to ask or confirm:
  install what `scripts/test` needs (a Python 3.11 `venv/` with `requirements.txt` and `requirements-dev.txt`;
  the pins do not build on newer Pythons, so get 3.11 with `uv python install 3.11`
  from the PyPI `uv` package if the OS lacks it, and the apt build headers listed under `base` in `_os_deps` in
  `scripts/configure.py` and in `.github/actions/python-deps/action.yml`) and run the relevant tests after every change, the full `scripts/test` before committing.
* **Software:** add or extend pytest cases in `tests/` (mock controller/streams
  need no hardware), and run `scripts/test` (ruff, mypy, pytest) before
  committing. Bug fixes get a test that fails without the fix.
* **Firmware and hardware:** CI only builds the preamp firmware (CMake). Hardware
  and live-stream tests (`hw/tests/preamp.py`, `hw/tests/peak_detect.py`,
  `-k _live`) need a real unit; if you cannot run them, say so explicitly rather
  than implying coverage.
* Never claim something is tested that was not run. State what ran, what did not,
  and why.

## Conventions that apply everywhere

* Every PR updates `CHANGELOG.md` under the first heading, `# Future Release`, and never under a
  version heading such as `# 0.4.13`: those are already released. The section is empty right after a
  release, so create the group there instead of reusing one from a released version. One line per
  material change (user-visible behavior, bug fixes, dependency or CI changes), written like the
  entries around it, as a `  * ` sub-bullet under a `* Group` bullet. Use the group that fits:
  `Web App`, `System`, `Streams`, `API`, `Audio`, `Hardware`, `Display`, `Developing`, `Testing`,
  `Docs`, `Security`, `Storage`, `Updates`, `Manufacturing` or `LMS`, or a new one if none does.
  Skip pure refactors and docs-only changes. Never edit version headings or the `pyproject.toml`
  version: the release workflow fills them in after a push to `main`.
* Write commit subjects (and squash-merge PR titles) as conventional commits (`feat:`, `fix:`,
  `docs:`, `test:`, `ci:`, `chore:`): they decide whether and how `main` is released.
  Never use `wip:` (or any non-conventional type), even for unfinished work: pick the type the
  change will have when finished. Use `feat:` for architectural changes such as switching package
  managers or upgrading a runtime or dependency to a new major version, not `ci:` or `chore:`.
* When referencing this repo in new content (docs, links, commands such as `gh attestation verify --repo`, commit
  or PR text), use the current fork, `studcavity/AmpliPi`, not upstream `micro-nova/AmpliPi`.
* **Security ground rule:** AmpliPi is controlled over plain HTTP on the LAN (no TLS). Any new endpoint or
  network feature with serious security impact (reboot, updates, passwords, keys, network, remote access,
  config replace or export) must require RFC 9421 HTTP Message Signatures with CNSA algorithms and send
  nothing private. Assess every addition against
  [`okf/architecture/network-security.md`](okf/architecture/network-security.md).
* Python uses **2-space indentation** (see `.editorconfig`, `pycodestyle` flags in
  CI).
* Never commit built web assets (`web/dist`) to source branches; they exist only on
  release commits.
