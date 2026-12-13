# Developing for the AmpliPi Project

Thanks for considering developing for AmpliPi. We appreciate your support!

## Developing the webapp
  To develop for the webapp, you will need to install nodejs, [pnpm](https://pnpm.io/installation) (`corepack enable` or `npm i -g pnpm`) and any dependencies for [ReactJS](https://react.dev/)

## Commit messages

We prefer [Conventional Commits](https://www.conventionalcommits.org/): start the subject with a
type, then a short summary, for example `fix: send zone volume limits as numbers` or
`feat: add Cypress regression tests`. Common types are `feat`, `fix`, `docs`, `test`, `ci`,
`refactor`, `style` and `chore`; add a scope when it helps (`fix(web): ...`). This is a preference,
not a requirement, and older history does not follow it. It now also drives releases: after every
push to `main` the release workflow picks the next version from the types since the last release
(a breaking change `!` is major, `feat` minor, `fix`, `perf` and `refactor` patch; `docs`, `test`, `ci`, `chore` and `style` alone do not release),
see [`NEW_RELEASE.md`](../NEW_RELEASE.md).

## CI path filters

To save runner time, each PR workflow in `.github/workflows/` only runs when a file it depends on changes
(`on.pull_request.paths`): ESLint, Cypress and the web app's other checks on `web/**`; the backend Cypress specs on `web/**`, `amplipi/**` and `streams/**`;
the Python lint and tests on the Python sources, tests, docs, requirements and `CHANGELOG.md`; the firmware build on `fw/**`; the binaries on `bin/**`.
Each also runs when its own workflow file changes. The release workflow calls the binaries and firmware workflows directly, so it always builds them.
The cost is less coverage per PR: a change can break something the filter does not know about
(for example `docs/` JSON that a web test reads), and a skipped workflow is not a passing one.
When you add a file, dependency or test that a workflow reads, add its path to that workflow's filter.
If a check is made required in the repo's branch protection, a skipped workflow stays pending and blocks the merge, so do not require path-filtered checks.

## Developing on a separate computer

This allows remote development with the ability to test changes on your AmpliPi

1. Checkout [this repo](https://github.com/micro-nova) using git on a linux based system.
  You will need git-lfs installed as well to handle large files.
  The binaries in `bin/` are not committed: build the ones you need with `bin/build.bash x64|arm` (see [`bin/README.md`](../bin/README.md)).
  A git bash shell on windows works fine as well, we suggest Windows Subsystem for Linux (WSL).
2. Make changes with your favorite editor, we suggest vscode
3. Use `scripts/deploy` to deploy the latest software.
   The pi must have access to the internet to successfully run this script.

### Installing Node.js

`scripts/deploy` attempts to install any dependencies automatically, except for Node.js.
AmpliPi is currently built with Node.js version 18.

TODO: Can Ubuntu 22.04 or Debian Bookworm use what's in their default apt repos?

For Ubuntu <=20.04, the version of Node.js from apt is outdated.
We use [Node Version Manager](https://github.com/nvm-sh/nvm) to install a newer version.
A simple install that has been tested on Ubuntu 20.04 is below,
if you run into issues see NVM's readme for more info.
Before proceeding, verify no node is already installed.

```sh
NVM_DIR="${HOME}/.nvm"

git clone --branch v0.39.7 https://github.com/nvm-sh/nvm.git "$NVM_DIR"
cat >> "${HOME}/.bashrc" << EOF

[ -s "$NVM_DIR/nvm.sh" ] && source "$NVM_DIR/nvm.sh"  # This loads nvm
[ -s "$NVM_DIR/bash_completion" ] && source "$NVM_DIR/bash_completion"  # This loads nvm bash_completion
EOF
source "$NVM_DIR/nvm.sh"
nvm install 22
```

If building directly on an AmpliPi, the `pnpm run build` step must be set to limit its memory usage with
`NODE_OPTIONS=--max_old_space_size=768 pnpm run build`.

### Congratulations! The Amplipi is now running the software you deployed! You can stop now or continue in order to debug over SSH!

1. ssh into the AmpliPi with `ssh pi@amplipi.local`, the default password is raspberry (you can change it to whatever)
1. Change directory to the development root `~/amplipi-dev` (this is where `deploy` put the software)
1. To run the amplipi server in debug mode over an ssh connection, run `./scripts/run_debug_webserver` it will run a debug webserver on [amplipi.local:5000](http://amplipi.local:5000).
1. Restart amplipi service (it was stopped by `./scripts/run_debug_webserver`) with `systemctl --user restart amplipi`.

## Developing on an AmpliPi Controller over SSH
1. Make a git checkout at `~/amplipi-dev` using `git checkout https://github.com/micro-nova/AmpliPi ~/amplipi-dev` (you may need to delete `amplipi-dev` if it already exists)
1. Change directory to amplipi-dev `cd ~/amplipi-dev`
1. Make changes using your favorite editor
1. To run the amplipi server in debug mode, run `./scripts/run_debug_webserver` it will run a debug webserver on [amplipi.local:5000](http://amplipi.local:5000).
1. Once you are comfortable with your changes, run `./scripts/configure.py --python-deps --os-deps --display --web`. This will install any required dependencies and reconfigure the amplipi web and display services.

## Developing on an AmpliPi Controller remotely using vscode

See our [remote vscode guide](docs/vscode_remote_dev.md) for more information.

## Additional setup and notes for testing on Windows

__You will need to install the following:__
- git (you will need git bash)
- vscode (only recommended)
- python 3 and setup the python path (step 6 in the following guide) https://phoenixnap.com/kb/how-to-install-python-3-windows

__Notes:__
- The latest Windows 10 supports mDNS which we use to easily ssh into amplipi, however we had some problems using WiFi so we suggest a ethernet connection on windows.

## Different development setups
Below are a couple of different ways you can start developing for the AmpliPi without an actual system:
* Mocked out audio and mocked out controller (needs: debian based system such as Pi or Ubuntu)

  Supports:
  * Web interface development
  * API testing
  * Basic Streams testing

* Mocked out controller (with 4 stereo audio channels), needs: something running Raspberry Pi OS (previously called raspbian)

  Supports:
  * Web interface development
  * API testing
  * Streams integration and testing

  Requires:
  * Raspberry Pi OS Bookworm, 64-bit (we recommend: https://downloads.raspberrypi.com/raspios_lite_arm64/images/raspios_lite_arm64-2024-11-19/). 32-bit Raspberry Pi OS is supported opportunistically: it is not what the authors test against
  * A cmedia based, usb, 7.1 channel audio device (we have tested with this connected: https://www.amazon.com/Vantec-NBA-200U-External-Channel-Adapter/dp/B004HXGJ3S)

* Actual system

  Supports:
  * Web interface development
  * API testing
  * Streams integration and testing
  * Group and zone configuration
  * Analog Audio input

## Developing with a mocked out controller on a debian based os
This is the simplest way to develop new features for AmpliPi without an AmpliPi controller.
Optionally you can install some streaming sources for partial streaming testing.
1. Checkout this repo
1. (Optional) Install streaming os dependencies with `./scripts/configure.py --os-deps`.
The dependencies will be installed globally with apt.
This is optional since it installs many packages needed by the various streaming sources.
It could potentially cause package conflicts on your system.
1. Install python dependencies to AmpliPi's virtual environment with `./scripts/configure.py --python-deps`
1. Use ```./scripts/run_debug_webserver``` to start the mock server, if the streaming deps were not installed add the **--mock-streams** flag like ```./scripts/run_debug_webserver --mock-streams```.

## Developing with a mocked out controller (with 4 stereo channel audio) on something running Raspberry Pi OS
1. Start with a 64-bit version of Rasberry Pi OS (32-bit is untested and its binaries are not built in CI; see bin/README.md). This needs to be older than december 2020 since our system only supports the ALSA audio backend currently.
1. Connect a cmedia based, usb, 7.1 channel audio device to the pi. We have tested using this one: https://www.amazon.com/Vantec-NBA-200U-External-Channel-Adapter/dp/B004HXGJ3S
1. Checkout this repo on a linux based system (a git bash shell on windows works fine as well)
1. Edit config/asound.conf. Uncomment the "Old Prototype" section at the bottom, and comment out the similar configuration above. This should be the configuration needed for the 7.1 channel USB audio card. Depending on the setup the card will either show up as #2 or #3. That needs to be changed on lines 27 and 32. Find the card # using ```aplay -l | grep "USB Sound Device"``` and edit those lines to include the correct #.
1. Execute ```scripts/deploy USER@HOSTNAME --mock-ctrl``` or ```scripts/deploy USER@IP_ADDRESS``` replacing USER and HOSTNAME/IP_ADDRESS with the appropriate values for the pi device
1. Over ssh connection, run ```scripts/run_debug_webserver --mock-ctrl``` from the ```~/amplipi-dev``` directory.

## Installing AmpliPi from scratch on a Pi Compute Module
1. For a fresh pi compute module, run `scripts/bootstrap-pi`.
   All pi compute modules shipped with AmpliPi's have already been configured using this script,
   so this step should not be necessary.
   Running the script without any arguments will print the instructions.
   After this step is done SSH is enabled from a fresh Raspberry Pi OS at [amplipi.local].
1. [amplipi.local] should now be hosted on your network.

## Support tunnel
Requesting a support tunnel (Settings > Admin) needs the URL of a support tunnel service, which AmpliPi no longer assumes: enter an `https://` URL in the Admin page's "Support service URL" field (it is stored in `~/.config/amplipi/settings.json` and passed to the tunnel tool as `SUPPORT_TUNNEL_API`); with it empty, `POST /api/support` returns 409 and the page hides the request button.
The upstream service is [micro-nova/support_tunnel](https://github.com/micro-nova/support_tunnel): `device/` is the part installed on the unit, `api/` and `admin/` are the server, and `opentofu/` deploys it, so you can host your own.

## Building a container image
`sudo container/build` builds an AmpliPi container image (see `container/README.md`).
