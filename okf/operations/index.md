# Operations, process and UI

* [Alerts and error surfacing](alerts-and-error-surfacing.md) - How backend problems become persistent, dismissible alerts in the web app, including the weekly de-duplication rule and the web-app version warning.
* [Developing and testing AmpliPi](development-and-testing.md) - How to run the stack without hardware (mock modes), deploy to a real unit, which checks CI runs, and the code conventions contributors are expected to follow.
* [Documentation outside the OKF bundle](documentation-map.md) - Where the manual, imaging guides, preamp development notes, PR template and legal files live; they remain the source of truth for their topics.
* [Home automation and third-party integrations](integrations.md) - How Home Assistant, openHAB, the wall panel, automations and the announce/play APIs use AmpliPi, which parts live outside this repo, and recurring integration questions from the forum.
* [Known issues and field lore](known-issues-and-field-lore.md) - Long-running open issues, recurring support questions and their usual causes, drawn from upstream GitHub issues and the community forum, to consult before debugging from scratch.
* [Logging, disk usage and SD-card wear](logging-and-storage.md) - Why logs live in RAM, the disk-full incident that shaped it, the opt-in log persistence setting, and open filesystem-related issues.
* [Updates and releases (end-user updater and maintainer release process)](updates-and-releases.md) - How a release is cut, tested and tagged, how shipped units discover and install it, and the upgrade pitfalls and in-flight redesign (A/B image updates) that code alone does not explain.
* [Web app (React) and mobile apps](web-app.md) - Structure and conventions of the React single-page app served by the unit, its polling model, build/versioning constraints, and relation to the iOS/Android apps and legacy pages.
