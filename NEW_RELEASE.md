# How to make a new release of the AmpliPi software

So you think you are ready to make a release, eh? Follow the steps below :)

## Releases are automatic
Every push to `main` runs [`release.yml`](.github/workflows/release.yml). It reads the
[conventional commits](docs/DEVELOPING.md#commit-messages) since the last release tag
(`scripts/release.py`) and, if there is something to release, publishes a full GitHub release:

| Commits since the last release | New version |
|---|---|
| a breaking change (`!` or `BREAKING CHANGE:`) | major (`0.4.12` -> `1.0.0`) |
| `feat` | minor (`0.4.12` -> `0.5.0`) |
| `fix`, `perf` or `refactor` | patch (`0.4.12` -> `0.4.13`) |
| only `docs`, `test`, `ci`, `chore`, `style` or non-conventional | no release |

The workflow then:
1. moves the "Future Release" entries of `CHANGELOG.md` under the new version and sets it in `pyproject.toml`,
2. builds the web app into a release commit and tags it (the same as the manual steps below),
3. rehearses updating older releases to it ([`upgrade-rehearsal.yml`](.github/workflows/upgrade-rehearsal.yml)),
4. only if that passes: commits the changelog directly to `main`, pushes the tag and creates the release,
   using the changelog section as the notes.

Use *Actions > Release > Run workflow* with `dry_run` to see the next version and rehearse it without publishing.
So the version is right, PR titles (squash merges) and commits should follow conventional commits, and
a PR's changelog entries belong under "Future Release", never under a version heading.

The rehearsal runs in a Debian bookworm container, but units currently run Raspberry Pi OS based on Debian Buster (10)
(Python 3.7), so it cannot catch problems specific to Buster's Python or system libraries.

What CI cannot check is what the checklist below is for: hardware, audio, apps and the touchscreen.
Do it **after** the automatic release on a real unit, and fix forward with a new PR (a `fix` commit releases the next patch).

## Testing
- [ ] Web App (use chrome, firefox, and safari)
  - [ ] Test group and zone volume control
  - [ ] Check that each stream type can play music
  - [ ] Test added app functionality
- [ ] Android App
  - [ ] Test added App functionality
  - [ ] Verify group and zone volumes
  - [ ] Check that each stream type can play music
- [ ] Touchscreen display
  - [ ] Verify touch turns display on
  - [ ] Verify sources and volume sliders work with app
- [ ] Expanders
  - [ ] Verify expanders are detected
  - [ ] Test expander zone volume control
- [ ] Tester
  - [ ] Update end-of-line tester with new release
  - [ ] Verify all tests function

## Versioning
This project follows [Semantic Versioning](https://semver.org/). Here are some examples of versions we've used before:
* `0.2.1`: this is a public general-availability bugfix release of the `0.2` feature release.
* `0.3.0-alpha.0` is the first alpha release of the `0.3` feature release.

## Making a release by hand
Only needed if the workflow is broken or you must release something unusual (this is what it automates).
- [ ] Ensure the PR(s) with your features & fixes are merged into `main`.
- [ ] Update the API by running `scripts/create_spec` script.
- [ ] Create & merge a branch/PR off `main` to bump the version in the CHANGELOG and also using `poetry version ${VERSION}`
- [ ] Checkout main & create a detached HEAD: `git checkout main; git pull; git checkout --detach`
- [ ] CD into `web`, Run `echo "VITE_BACKEND_VERSION=$(poetry version -s)" > .env; npm run build; git add -f web/dist; git commit -m "Build web app for release"`. This will encode the version number into the frontend, build it, and add the build to git for release.
- [ ] Tag the changes so we can make a release on GitHub: `git tag -as ${VERSION} -m '' && git push origin ${VERSION}`
- [ ] Make a release using the GitHub interface
- [ ] Use the AmpliPi updater to update to the release
- [ ] Test it again! If it needs changes, pull request your bugfixes against `main` and stamp a new release 😎
- [ ] Inform Production of the new software so they keep backstock units updated prior to shipment
