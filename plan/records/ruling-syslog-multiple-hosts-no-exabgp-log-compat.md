# Ruling: Multiple Syslog Hosts and No ExaBGP Compatibility on Logging

- **Date:** 2026-12-24
- **Owner:** Thomas Mangin
- **Subject:** Supporting multiple syslog hosts under `system { log { syslog { ... } } }` and dropping ExaBGP compatibility for logging/log-subsystem naming.

## Ruling

Stated on 2026-12-24 (voice-transcribed), while finalizing the `system { log { ... } }` design:

> And drop EXABGP compatibility on that If we have it, we do not need it.
> We need to allow multiple sysloghosts.

## Consequences

1. `system { log { syslog { ... } } }` supports multiple syslog host entries
   (each with its own destination and `source-address`), rather than a single
   syslog destination.
2. ExaBGP backward compatibility for logging/log-subsystem naming (such as
   legacy ExaBGP log-topic compatibility) is dropped rather than maintained.
