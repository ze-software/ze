---
spec: config-archive-location-credentials
topic: Security
found-by: review
---

## Before

Config archive destinations accepted authentication only as URL userinfo inside `system archive <name> location` (such as `https://user:pass@host/path`), which stored the password in clear in the configuration file, printed it in `ze config show`, `show config running`, and the web UI, and copied it in clear into every archived backup. `system archive <name> location` also accepted plain `http://` URLs to remote hosts, sending the entire configuration — including reversible `$9$` secrets and Basic authentication headers — unencrypted over the network. On scheduled `on-change` archives, a failed delivery recorded the configuration hash before the write succeeded, suppressing retries until the next configuration change.

## After

Archive HTTP Basic credentials now live in dedicated optional `username` and `password` leaves under `system archive <name>`, with `password` marked `ze:sensitive` so it is stored `$9$`-encoded on disk, in `ze config fmt`, gNMI Get, and archived copies (including file writes, HTTP POST bodies, and `config:archive` events), and masked as `/* SECRET-DATA */` in `ze config show`, `show config running`, and the web UI. `ze config validate`, commit, reload, and the uploader refuse any `location` containing URL userinfo (redacting the secret and naming the `username` and `password` fix), refuse remote plain `http://` uploads (allowing `http://` only for loopback hosts `127.0.0.1`, `::1`, and `localhost`), and enforce RFC 7617 Section 2 rules refusing colons in `username` and control characters in either credential leaf. Uploads send Basic auth only through the non-redirecting archive client, and `system/archive[*]` registers as a start-time service block so routers upgraded with a legacy invalid archive entry still boot, isolate only the invalid entry under `doctor-service-not-started`, back up the accepted running configuration to healthy siblings (omitting the excluded block and reporting its name), and preserve the original file on disk for repair. Scheduled `on-change` archives now record the configuration digest only after delivery succeeds, so failed deliveries retry on the next tick.

## Corrects

none

## Exposure

Routers configured with HTTP Basic credentials embedded in `system archive <name> location`, or with a remote `http://` archive destination, were exposed to cleartext credential storage/display and cleartext remote upload of the full configuration and its `$9$` secrets. Routers using `file://` destinations, unauthenticated `https://` destinations, or loopback `http://` destinations were not exposed.

## Upstream

none

## Asked by

none
