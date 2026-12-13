# Architecture

* [Audio signal path (stream to speaker)](audio-signal-path.md) - How audio travels from a stream process or RCA input through ALSA, the USB DAC/ADC and the preamp firmware to amplified zones, and why there are only 4 real and 12 virtual sources.
* [Runtime architecture on the appliance](runtime-architecture.md) - The long-running processes, ports, storage locations and scheduled jobs that make up a running AmpliPi unit, with pointers to the code that defines each.
* [Ground rule: securing control endpoints on a LAN without TLS](network-security.md) - The rule every new network-facing endpoint or feature follows. Assess whether it has serious security impact; if it does, require RFC 9421 HTTP Message Signatures with CNSA algorithms and send nothing private. Covers key enrollment, the libraries to use and the existing endpoints that break the rule.
* [Controller state, REST API and authentication](state-and-api.md) - How the in-memory Status document, the ctrl.Api controller, the FastAPI routes, change notification and API authentication fit together, and the behaviours that are easy to get wrong.
