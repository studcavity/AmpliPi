# AmpliPi Software Releases

# Future Release
* System
  * The host OS initramfs now partitions a fresh disk on the first boot (partition 3, an unformatted slot B, and partition 4, ext4 `amplipi-data` with project quotas, in the space after the image) and refuses, touching nothing, any layout it does not recognise (`PARTITION_REFUSED`)
* Web App
  * New Settings > Restart AmpliPi button (`POST /api/restart`); Reboot and Shutdown act on the host when the host updater is present
* Updates
  * New host updater (`os/updater`, `amplipi-updater`), built up over several commits: release discovery and ML-DSA-87 signature checks with key rotation by endorsement, held unverified downloads, the system password, container lifecycle with rollback and config restore, and a signed HTTP API on port 5001
  * A/B OS updates with automatic rollback: the host updater installs a verified OS slot archive (`os/<version>` releases, `POST /api/os/apply`, `auto_update.os`) into the inactive slot, reboots into it once as a trial (`BootNext` on UEFI, `[tryboot]` `os_prefix` on the Pi), and commits only if its own checks and the last known-good container are healthy within 10 minutes; a failed, hung or interrupted trial boots the old slot again and blacklists the version. The trial arms the hardware watchdog from the initramfs. The Compute Module 3+ tryboot path has not been run on hardware
  * Each release now carries `amplipi-<version>-amd64.oci.tar` and `-arm64.oci.tar` production container images (OCI archives; the host updater unpacks them), an `amplipi-<version>-container.json` manifest and a `SHA256SUMS` signed with ML-DSA-87 (`SHA256SUMS.sig`); a release without the signing key fails instead of publishing unsigned
* Security
  * `/api/reboot`, `/api/shutdown` and `/api/restart` reach the host updater with RFC 9421 signatures (ML-DSA-87, SHA-512 content digest, nonce); the updater's other endpoints need signatures from enrolled keys; new pins `cryptography` and `http-message-signatures`
* Testing
  * New opt-in `os/tests/ab-qemu` (`AMPLIPI_OS_AB_TEST=1 pytest tests/test_os_build.py`) boots the x86_64 host OS in QEMU and runs a good A/B OS update, a bad updater, a reset mid-trial and an initramfs hang against a stub container (not the AmpliPi app); `os/build` has test-only `OS_BUILD_TEST_*` aids for it and refuses them without `--extra-keys` or at an `os/*` release tag
  * New opt-in `os/tests/updater-lxc` (`AMPLIPI_UPDATER_LXC_IMAGE=<container image> pytest tests/test_os_build.py`) runs the real `amplipi-updater` against real LXC and a local signed release server: first install, refusal of a tampered or untrusted-key image, install-time rollback and monitor rollback. It stands in for the unwritten QEMU test; the container is privileged and gets a static address
* Developing
  * Added the Go module `os/updater` with `amplipi-sign` (ML-DSA-87 key generation, signing, verification and key endorsement) and the trusted keys directory `os/keys`; a pull request that touches the app builds, smoke-tests and starts (under LXC) the x86_64 container image

# 2.5.0
* System
  * Added `os/build`, which builds the new read-only Alpine host OS (a slot archive and flashable arm64 and x86_64 images with the root as a squashfs under a tmpfs overlay, bridge networking, LXC and `lxcfs`) as root in a throwaway LXC container; nothing installs or boots it on a unit yet, and the Compute Module 3+ `os_prefix`/tryboot check (`os/HARDWARE_TEST.md`) has not been run
  * The old updater's password, support tunnel and persist-logs settings moved into the app (`/api/admin/password`, `/api/support`, `/api/settings/persist_logs`); the old updater keeps working until it is removed with the first OS image release
  * Requesting a support tunnel now needs a support service URL (`support_api_endpoint`, an `https://` URL set on the Admin page); with none set `POST /api/support` returns 409
  * `/api/info` has a new optional `updater_url`, read from `/etc/amplipi/host.json`, that the Settings "Update" item links to; turning on LMS mode returns 409 when Lyrion Music Server is not installed
* Web App
  * New Settings > Admin page to set or clear the web password, enter the support service URL, request a support tunnel and toggle persistent logs; the "Admin Panel" item is now called "Update"
* Developing
  * Added `container/build`, which builds production and `--debug` AmpliPi container images (an OCI image built from `debian:bookworm-slim` with buildah, set up by `container/setup` in an LXC build container, smoke-tested through `/healthcheck`); nothing installs them yet; `tests/test_container_image.py` starts a built image under LXC

# 2.4.0
* API
  * Added an unauthenticated `GET /healthcheck` that returns 200, or 503 when a critical check (controller, expected hardware, writable config) fails, with the checks' details as JSON

# 2.3.0
* Developing
  * Added a `pip-audit` CI job that fails on known-vulnerable installed Python packages, and a failing Python CI job now cancels the other parallel jobs (not for PRs from forks, whose token cannot cancel runs)
  * Bumped Python dependencies with known vulnerabilities found by `pip-audit` (h11, Jinja2, Pillow, python-multipart, requests, zeroconf, pytest, httpx)
  * Migrated to pydantic 2 (with `pydantic-settings`), FastAPI 0.168 and Starlette 1.10 (also in the Cypress backend workflow), which also clears the remaining Starlette advisories; `PlayMedia.source_id` is now required
* API
  * The OpenAPI spec is now 3.1 and the model examples in `docs/amplipi_api.yaml` use the `x_examples` key in component schemas (FastAPI requires a list in `examples` there); request and response examples are unchanged

# 2.2.1
* Developing
  * Removed unused `aiofiles`, `deepdiff`, `fastapi-utils` and `importlib-metadata` from `requirements.txt`, moved `httpx` (only needed by the test client) to `requirements-dev.txt`, and read the app version with `importlib.metadata` instead of `pkg_resources` so `setuptools` is no longer needed
  * `redis` is now installed through `celery[redis]` and only has a `>=6.1` floor (newer kombu rejects older clients) instead of an exact pin
  * Added `tests/test_tasks.py`, an integration test that runs a Celery worker against a real `redis-server` (uses `TEST_REDIS_URL` or a local `redis-server` >= 6.2, else it is skipped; CI runs a `redis:7` service container because Ubuntu 22.04's apt redis is 6.0)

# 2.2.0
* Developing
  * PR workflows only run when files they depend on change (for example Cypress no longer runs for `requirements.txt` or firmware edits, and the firmware and binary builds only run for `fw/` and `bin/`); the backend Cypress specs are now their own workflow, `cypress-backend.yml`; see `docs/DEVELOPING.md`
* System
  * Configs saved by any older release are now upgraded by versioned migrations (`amplipi/migrations.py`, config version 2) before they are loaded; the source fixup moved there from `ctrl.py`, and the original file is kept as `house.json.v1` when a config is upgraded
  * A config file that cannot be loaded is now kept as `house.json.invalid` instead of being silently overwritten by the backup or the defaults

# 2.1.0
* Developing
  * The web app now uses pnpm instead of npm (`web/pnpm-lock.yaml`, pinned by `packageManager`; build scripts of dependencies are allowlisted in `web/pnpm-workspace.yaml`); install it with `corepack enable`; removed `web/package-lock.json` and the stale `web/yarn.lock`
  * The release caches the pnpm store and skips the Cypress binary download, and `scripts/deploy` installs from the lockfile with `pnpm install --frozen-lockfile`
  * The ESLint workflow runs `pnpm audit --prod --audit-level high` so PRs fail on high-severity vulnerabilities in shipped web dependencies; upgraded `react-router-dom` 6 to `react-router` 7 to clear its advisories (the web app now needs Node 22 or newer)

# 2.0.0
* Developing
  * Removed the committed (git-lfs) binaries in `bin/` and `streams/` and the preamp firmware in `fw/bin/`: they are built from source by `bin/Dockerfile` (`bin/build.bash`) and the preamp CMake project, CI builds them on every PR, and releases contain them
  * `scripts/deploy` builds the binaries (and with `--fw` the preamp firmware) it deploys; the preamp firmware build is reproducible (toolchain pinned by sha256)
  * Releases attach the binaries and preamp firmware as attested (`gh attestation verify`) assets, created as a draft first so they are immutable once published (needs the repo's "Immutable releases" setting)
  * Split the test and lint tools (pytest, mypy, ruff, type stubs) out of `requirements.txt` into `requirements-dev.txt`; CI installs it and units no longer install them
  * CI and releases no longer build the 32-bit arm binaries; `bin/build.bash arm` likely still works but users of 32-bit Raspberry Pi OS must generate them themselves
  * Added a test that fails when a PR edits `CHANGELOG.md` below a version heading, and clarified in `AGENTS.md` where entries go
* System
  * The installer detects 64-bit Raspberry Pi OS (`aarch64`) and installs the `bin/arm64` binaries built in CI
  * 64-bit Raspberry Pi OS is now the target base OS (`scripts/bootstrap_pi`, `scripts/deploy`, docs); 32-bit binaries are no longer built in CI (see above)
* Streams
  * Fixed LMS metadata discovery always using the arm64 `find_lms_server` regardless of the machine architecture
  * Updated pianobar to 2024.12.21, shairport-sync to 4.3.7 and go-librespot to v0.10.8, and added their Debian 12 runtime libraries to the installer
  * Removed the unused `spotifyd` and `squeezelite` binaries

# 1.0.0
* System
  * Changed the base OS from Raspberry Pi OS Buster to Bookworm (`bootstrap_pi` image, `/boot/firmware` boot partition path, new `pi` user via `userconf.txt`, udisks polkit rule in `rules.d`, PipeWire masked instead of PulseAudio); the updater is not yet adapted
* Developing
  * Moved CI, the ruff target and the project metadata from Python 3.7 to 3.11, the Python shipped in Bookworm

# 0.4.13
* Web App
  * Converted the web app from JavaScript to TypeScript with strict type checking
  * Fixed moving a digital source's contents to another source sending the zone update at the same time as the source update instead of after it
  * Fixed digital sources (stream ids of 1000 and up) being misclassified because the stream id was compared as a string
  * Fixed zone minimum and maximum volume limits being sent to the API as strings
  * Fixed successful zone updates always showing a failure message
  * Fixed API errors from creating a preset never being shown
  * Fixed source and stream id comparisons in the menu bar and browse page that compared numbers to strings
  * Fixed a crash when applying zones returned no result
  * Fixed the zone list being compared to `0` instead of checking its length in the player volume slider
  * Fixed the volume icon size not being applied
  * Fixed the scrolling song title not reassessing its width when the window is resized
  * Fixed the Accept header missing when loading a preset
  * Removed dead code: ignored props and fetch options, unused volume handlers, an unused output setter, a no-op default loop in the stream modal and the unused `VolumesDrawer` component
  * Add warning for older versions of the webapp running on newer backends
  * Solve bug relating to single-zone groups
* System
  * Cleaned up all pylint warnings (explicit file encodings, a request timeout on stream and updater downloads, and a fix for removing items from a list while iterating it when deleting unused temporary streams)
  * Upgraded volume calculations to preserve relative positions when hitting the min or max setting via source volume bar
  * Update our spotify provider `go-librespot` to `0.7.3`
  * Upgrade from Logitech Media Server 8.5.2 to Lyrion Music Server 9.0.3
  * Added in-place preamp recovery when I2C writes fail persistently
  * Fixed all loopback dmix devices sharing one ipc_key in asound.conf, which made loopback playback devices intermittently fail to open with EINVAL (#957)
  * Disabled USB autosuspend for the CM6206 USB audio device
* Developing
  * Added a `tsgo` type check (`npm run typecheck`) and typescript-eslint to the ESLint CI job
  * Added self-hosted Cypress visual and integration regression tests against a stubbed API (`npm run cy:run`) and end to end tests against the mock-controller backend (`npm run cy:backend`), run in CI on Ubuntu 26.04
  * Changed `AGENTS.md` to require a `CHANGELOG.md` line per material change in every PR and to log changes there instead of `okf/log.md`
  * Documented a preference for conventional commits in `docs/DEVELOPING.md`, added the documentation that lived outside the OKF bundle to it, and told agents to keep that documentation as the source of truth
  * Split `CHANGELOG.md` at the commit this work branched from, with a new Future Release section above it
  * Added automated releases: after every push to `main`, `release.yml` picks the version from the conventional commits since the last release, fills it into `CHANGELOG.md` and `pyproject.toml` (committed directly to `main`), builds and tags the release commit and publishes a full GitHub release
  * Added a test that configs saved by older releases still load (`tests/test_config_migration.py`) and an API spec check (`scripts/check_api_spec`) to the Python CI job, and regenerated `docs/amplipi_api.yaml`, which had fallen behind the code
  * Added Chrome, Firefox and WebKit runs of the Cypress integration specs to CI
  * Split the Python CI workflow into parallel jobs (pycodestyle, ruff, mypy, REST tests, other tests) with a shared pip cache, and ran the REST tests in parallel with pytest-xdist
  * Replaced pylint with ruff for Python linting (unused arguments and `subprocess.run` without `check` are linted); the type-inference based `pylint -E` checks (no-member, import-error, ...) are no longer run
  * The web lint CI job installs with `npm ci` and caches npm downloads
  * The firmware CI build caches the ARM toolchain download
  * Sped up the Cypress CI workflow: the visual and integration specs run as parallel jobs, and the npm and pip downloads are cached in all jobs

# 0.4.11
* System
  * Update our spotify provider `go-librespot` to `0.7.1`
* Web App
  * Changed caching rules to ensure that users don't get stuck with old versions of the webapp post update

## 0.4.10
* Web App
  * Fixed internet radio search functionality
* System
  * Changed apt source from `http://raspbian.raspberrypi.org/raspbian/` to `http://archive.raspberrypi.org/raspbian/`

# 0.4.9
* System
  * Update our spotify provider `go-librespot` to `0.5.2` to accomodate spotify's API update

## 0.4.8
* System
  * Update our spotify provider `go-librespot` to `0.3.2` to accomodate spotify's API update

## 0.4.7
* System
  * Added backend support for the OFF status for home assistant and other third party interfaces

## 0.4.6
* System
  * Automatically persist logs during (and for a short time after) updates
* Webapp
  * Update Airplay icon to modern variant
  * Add gradient to background to break up the solid color
  * Reformat Admin Settings portion of Admin Panel (previously known as the Updater)
  * Move home screen, player page controls to bottom of screen on mobile
  * Update CSS breakpoints to scale the player page better on the smallest of screens
  * Reformat Player page volume controls to look more modern
  * Add safeguards in an attempt to reduce volume slider misinputs
  * Add ability to create streams, presets from the home screen
  * Change Modal buttons to be textual instead of icon based

## 0.4.5
* Web App
  * Ensure that abnormally-shaped album art is still horizontally centered
  * Add error handling on browser page for instances where the selected stream isn't browsable
  * Add scrollbars to tall modals
  * Change how events are handled with Modals to reduce accidental closures
  * Rename Updater to Admin Panel
  * Add "Admin Settings" tab to the Updater/Admin Panel
    * Add toggleable option to persist system logs to Admin Settings
    * Move "Set password" page to be accessible via Admin Settings tab
  * Add success/fail messages to zones settings changes
  * Add state polling to some user workflows (stream starting, stopping; using presets) to remove the illusion of lag
* System
  * Make update process properly report errors
* Streams
  * Replace Spotify Connect backend `spotifyd` with `go-librespot`

## 0.4.4
* Web App
  * Ensure that media device audio streams stop outputting audio when disconnected
  * Limit max height of group creation dropdown
  * Improve how marquee components look when not scrolling

## 0.4.3
* Web App
  * Fix internet radio search on IOS app
  * Update styling on Settings pages, ensure they fit all mobile screens properly
  * Change "<- Back to App" button on the updater page to redirect to the settings page rather than the homepage
  * Update links on "About" settings tab to open in a new tab
  * Add scroll functionality to more modals, hide the scrollbars
  * Handle errors better in the stream editing dialog
  * Migrate more components to mui, a Material UI implementation
  * Add marquee functionality the header of all modals, if the header text doesn't fit it will now scroll instead of pushing all the content down
  * Only allow one FM or Bluetooth stream to run at once
  * Change how errors are displayed on Stream create/edit modal to be more obvious
  * Fix a bug where UI content was cropped on certain mobile platforms
  * Ensure that media device audio streams stop outputting audio when disconnected
  * Limit max height of group creation dropdown
  * Improve how marquee components look when not scrolling
* System
  * Fixed a bug where support tunnel addresses would be served when querying for amplipi.local
  * Stream validation for URLs has been made more robust
  * Minor bugfixes with Airplay 1 stream handling
  * Reset API password, support tunnels during factory reset
  * Actually move system state to .config/amplipi
  * Take a local config backup during every firmware upgrade
Streams
  * Fixed a bug where streams would disappear during upgrades by disabling validation when loading from disk

## 0.4.2
* Streams
  * Internet radio can now play playlists from the `pls`, `m3u8`, and `m3u` formats.
  * Fixed bug where internet radio process would not completely stop when the stream was stopped.
  * Fixed bug where internet radio process would permenantly fail during transient network errors
  * Fixed a bug where a missing logo prevents saving & showing streams
* Web App
  * Fix a bug that caused re-renders on settings modals
* Display
  * Status now displays number of playing, paused, stopped, and muted zones.
* Developing
  * Delete generated tarball after finishing deploying using scripts/deploy
* Streams
  * Add USB Player stream type
* System
  * Fixed bug where the logs would be filled with errors when startign Spotify.
  * Take regular configuration backups to the backend
  * Fix bug where ch0 would not convert mono streams to stereo.

## 0.4.1
* Web App
  * Migrate more inputs to MUI
  * Fix internet radio searching during stream creation
  * Download appliance config when toggling LMS mode off
  * Add hoverover effects on unselected player cards
  * Handle missing source selection
  * Autoselect newly created sources
  * Add marquee support to stream names in player view
* System
  * Reduce noisy logging from lms_metadata.py
  * Fix install of FM radio software `redsea`
  * Fix latest version checking after an update
  * Move system state out of running software directory
  * Fix updates on systems with an API password set
  * Fix the display service on systems with an API password set
* Streams
  * File Players can be temporary. A temporary File Player will remove itself from the list of available streams once disconnected from all sources.
  * File Players run their own Python container process similar to Internet Radio Stations, rather than running a cvlc command.
  * File Players can now be paused, and restarted by pressing the play button when the track ends.
* API
  * Add a play endpoint which supports playing music to a File Player remotely.

## 0.4.0
* System
  * Fix broken API generation
  * Permit continuous integration runs in the installer for automated disk image builds
  * Make udisks2-listener.service stop spamming logs on startup
* Web App
  * Enforce breakpoint styling to ensure that the UI looks the same between mobile, desktop, tablet viewports
  * Groups containing disabled zones now behave as though those zones don't exist
  * Groups containing only disabled zones no longer selectable
  * Only show not-playing streams in the new stream modal
  * Ensure that Pandora credentials are valid when adding a Pandora stream
  * Increase responsiveness of Config page
* Streams
  * Remove stop command (only accessable through API) from Pandora
  * Disconnect zones from sources when they are disabled
  * Updated Pianobar to fork of 2022.04.01
  * Reset buggy LMS clients on a regular basis
  * Improved Spotify metadata and status handling
  * Updated Spotifyd to 357e1476fd4e987b82d00ac7b70891d1730509e8
  * Rewrote MPRIS interface to no longer poll (used by spotify and airplay)
  * Fixed bug in spotify with metadata file location
  * Fixed Spotify stream field validation to permit spaces

## 0.3.6
* Web App
  * Add initial support for song browser (only Pandora stations for now)
  * Add streams to the stream list on the homepage in the order they were added
  * Add firmware version for main and expansion units on About page
  * Limit length of displayed stream names with ellipsis
  * Minor security increase to Pandora passwords
  * Add restart stream button to stream modal
  * Add dynamic scaling to controls on Player page
  * Make update available badge show up on both Settings page and the menu bar
  * Fix stream icons
  * Make it clearer when a stream needs a zone added on the home screen
* System
  * Add serial number to eink display
  * Add ability to display status on eink display
  * Better logging around failed upgrades
  * Make upgrades more stable
  * Implement opt-in remote support capabilities from the updater
  * Upgrade LMS (Lyrion Media Server, formerly Logitech Media Server)
* Display
  * Add serial number
  * Add status code field
  * Display number of expanders connected
  * Reorganize layout to accomodate more text
  * Add start-up screen to E-Ink Display
* Streams
  * Add DLNA metadata and control support
  * Add support for browsing Pandora stations
  * Make Pandora like work and pass tests without metadata race condition
  * Validate stream fields when creating or reconfiguring stream
  * Handle LMS client cleanup better
  * Upgrade LMS client, squeezelite
* API
  * Fix: Zones playing audio on source used for announcement are not muted while announcement is playing
  * Log firmware version for main and expansion units
  * Add serial number to API
  * Add list of Expanders' serial numbers to API
* Manufacturing
  * Display a QR code to the quickstart guide for initial unboxing

## 0.3.5
* Web App
  * Reverse order available sources are used in
* System
  * Add version number to config
  * Load arbitrary extra fields into /info from file
  * Fix a firmware programming bug for extenders
* LMS
  * Add metadata support
  * Add support for non-9000 ports
  * Upgrade LMS to 8.5.1
  * Automatically mount usb storage devices as media drives in LMS
* Streams
  * Revert recent Pandora changes for stability reasons

## 0.3.4
* Web App
  * Improve static asset deployment
  * Add support for mobile app only functionality
  * Fix bug where fields in stream configuration had empty descriptions
  * Better form validation on the stream addition and editing modal
  * Generate sourcemaps with every deployment
  * Replace Pandora controls (like, dislike songs)
  * Add "liked state" metadata to Pandora controls
* System
  * Add ability to display a special message for shipping on the eink display
  * Make eink display clear when the display process is stopped
  * Add support for python's logging module for better debugging
* Streams
  * Hide FM Radio if hardware is not available
  * Make pandora stream album art use HTTPS urls to make sure it is rendered in the ios app
  * Make Pandora streams a bit more robust against failure
  * Fix internet radio startup bug that caused echo
  * Fix AirPlay album art
  * Ensure Pandora streams stop when deactivated

## 0.3.3
* Web App
  * Improve functionality of configuration page
* Streams
  * Fix Spotify stream creation

## 0.3.2
* Web App
  * Fixed bug that allows disabled streams to be shown & selected
  * Close the preset modal when the preset has been executed
  * Remove Elastic APM RUM client
  * Make zeroconf advertisement more robust to ip address changes
  * Remove deprecated old zeroconf advertisement
* System
  * Manage the /boot/config.txt Raspberry Pi firmware configuration file for bugfixes
* Streams
  * Added aux input stream, a special stream that is always available and is used to select the 3.5mm input.
* Developing
  * Make `image_pi` script bail when the imaging is unsuccessful

## 0.3.1
* System
  * Fix bug between various hardware versions
* Developing
  * Fix software and hardware tests

## 0.3.0
* Streams
  * Add Bluetooth stream
  * Updates to spotifyd
* API
  * Add support for units without zones
* Testing
  * Shorten audio clips used in preamp tests
* Hardware
  * Add support for EEPROMS on boards to identify board type and revision
  * Add support for E-Ink display
* Web App
  * Completely rewritten web app using React
* System
  * Add Logitech Media Server as an optional backend

## 0.2.1
* System
  * Fix python dependencies to specific versions
* Streams
  * Fix LMS Server parameter
* Docs
  * Update 9/12V supply register descriptions

## 0.2.0
* Web App
  * Reject scroll events to volume sliders
  * Improve version display
* Streams
  * Switch to Spotifyd Spotify client
  * Add MPRIS metadata/command interface
  * Add LMS Client (no metadata yet)
  * Make Airplay use MPRIS
  * Add single Airplay2 to Airplay stream
  * Add default icon for internet radio
  * Simplify stream serialization
* API
  * Robustify config loading
  * Make RCA inputs look like streams
  * Make zones removable

## 0.1.9
* Web App
  * Add link for text log
  * Add shutdown and reboot buttons in Settings->Configuration and Reset
  * Add factory reset button in Settings->Configuration and Reset
* API
  * Add `api/shutdown` and `api/reboot` endpoints
  * Add `api/info` endpoint for version, release, and other system information
* Storage
  * Only log to RAM, drastically reducing disk writes
  * Use ram disks for temporary stream configration and metadata storage
* Streams
  * Fix stream creation issue, when no streams exist
* Docs
  * Use latest rapidoc viewer, fixes several api rendering issues
* Updates
  * Upgrade system packages on update
* System Status
  * Detect if internet access is available (check 1.1.1.1 every 5 mins)
  * Check in the background for available updates (once per day)
* Developing
  * Show git hash and branch info for tests deployed by scripts/deploy
* Hardware
  * Updated to Preamp Board firmware 1.6: support high-power AmpliPi units.
* Front-Panel Display
  * Fix bug that caused volumes to not display

## 0.1.8
* Web App
  * Add consistent play/pause/prev/next controls
  * Per zone min and max volume configuration, make it easy to restrict volume levels in a room or not blast the music accidentally
  * Add internet radio search (thanks @kjk2010)
  * Fix misc settings bugs
  * Cache on version to force js/css update on refresh
* API
  * 0.0 to 1.0 volume controls (using vol_f)
  * Sources report the commands currently supported (play/pause/...)
* Streams
  * Add Play/Stop functionality to internet radio
  * Make internet radio retry on failure
  * Fix internet radio lockup condition
* Audio
  * Reduce the chance of audio pops during volume changes
  * Make the preouts mute when a zone is muted
* Security
  * If the password for the `pi` user is still `raspberry`, a new random password will be set
    and stored in ~/.config/amplipi/default_password.txt.
  * Newly shipped AmpliPi units will have a random password set already.
  * If this default password is still in use, it will be shown on the front-panel display.
    Otherwise the display will show "User Set".
  * It is still recommended to change this password using the `passwd` utility since the default
    password is saved in plain-text.

## 0.1.7

* Audio
  * All 4 DACs connected to the Raspberry Pi now output the same volume.
* Web App
  * Improved mDNS/zeroconf service advertisement (will help with mobile apps currently under development).
  * Simplified initial configuration.
  * Renamed the Shairport stream to AirPlay.
  * Added link to community forums.
* Documentation
  * Added better web app documentation and updated examples.
  * Improved high-level hardware diagrams and updated them to match the shipped hardware.
  * Added new hardware schematics and changelogs.
* Updater
  * Show up-to-date status.
  * Update directly from releases on Github.
  * Programs latest firmware.
* Hardware
  * Updated to Preamp Board firmware 1.4: support linear voltage fan control on new hardware.
  * Auto-add new zones if a new Expansion Unit is detected.

## 0.1.6

* Web App
  * Added stream/input, zone, and group configuration interface.
  * Added load/save configuration (and hw reset).
  * Automated Plex account connection/authorization.
  * Added mDNS/zeroconf advertisement for amplipi-api service.
* Streams
  * Added Spotify Metadata using Vollibrespot.
  * Added FMRadio stream (requires USB Receiver).
* API
  * Added album art endpoint for rendering custom album art sizes (/api/sources/{sid}/image/{height}).
  * Moved stream.info to source.info so analog inputs have info as well.
  * Added endpoint for PA Style Announcements (api/announce).
* Hardware
  * Updated schematics and hardware info for developer units.
  * Added production and built in tests.
  * Updated to Preamp Board firmware 1.3: added PWM fan control for new hardware.
