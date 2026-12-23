# An unset setting widens what a service exposes

Leaving a setting out is read as "everywhere" or "everyone". The operator who
forgot it exposes more than the one who wrote it, and nothing says so.

| Date | Spec | Surface | Symptom | Fix |
|------|------|---------|---------|-----|
| 2026-12-22 | - | `listenTargets` (`internal/plugins/imageserver/register.go`) and the TFTP and DHCP servers | An enabled image server with no `listen-interface` listened on every address of the router, with no login. TFTP and DHCP served nobody and only logged it. A mistake in one of these blocks stopped the daemon at boot | fixed: a scoped tree validator refuses each of the three without an interface, and at boot leaves out only that server |
