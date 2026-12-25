---
spec: firewall-geoip-set
topic: Firewall
feature: policy-address-group
---

## Before

Operators who filtered firewall traffic by IP registration country had to
download Regional Internet Registry (RIR) delegated statistics out of band. They
had to convert non-power-of-two IPv4 address counts into CIDR prefixes and
commit large static `policy address-group` lists by hand.

## After

`policy address-group` now supports a live `country` member source owned by the
`address-group` plugin. It reads the five free RIR delegated-extended statistics
files (AFRINIC, APNIC, ARIN, LACNIC, and RIPE NCC):

- **Registration-country address groups (`country`):** Define
  `policy { address-group home { country [ NL BE ]; } }` and reference `@home`
  on firewall `source-address` and `destination-address` leaves. A single term
  can match distinct source and destination country groups, and tables share one
  set per family. `invert yes` lowers directly at the nftables half-open
  interval level so large IPv6 countries stay compact. Configuration accepts the
  249 assigned uppercase ISO 3166-1 alpha-2 codes and refuses lowercase,
  duplicates, unknown codes, and non-ISO markers (`EU`, `AP`, `UK`, suggesting
  `GB`). RIR records reflect the registration holder's legal country, not
  physical device geolocation.
- **Shared RIR sources, mirrors, air-gapped files, and checksums:** The
  `address-group` plugin reuses `system rir delegation-source` and contacts no
  unconfigured registry: all five registries (`ripencc`, `arin`, `apnic`,
  `afrinic`, and `lacnic`) must be configured explicitly with either `url` +
  `source-address` or a local `file` (a clean filename under
  `<config-dir>/rir-import/`, opened through `os.Root` with `O_NOFOLLOW`,
  mutually exclusive with `url`; tab completion on `url` suggests the five
  published registry HTTPS URLs) and `verify-md5` (default `true`, verifying
  `<url>.md5` or `<file>.md5`). Automatic refresh uses
  `system address-group country-refresh-interval` (default `86400` seconds).
- **Strict RIR parsing and fault-tolerant persistence:** Each registry file caps
  at 64 MiB decompressed and validates version `2` or `2.3` headers and
  `asn`/`ipv4`/`ipv6` summary totals across all rows. The parser tolerates and
  skips `EU`, `AP`, `UK`, and blank country rows, and it converts IPv4 counts to
  exact minimal CIDR covers. Valid files persist in owner-only 256 KiB chunks
  (`meta/address-group/rir/{registry}/{digest}/{index}`) and active manifests
  (`meta/address-group/rir-current/{registry}`) with readback recovery and
  per-registry GC bounded to 2 generations. A failed, truncated, or corrupt
  fetch keeps that registry's last good copy in force while other registries
  refresh as usual. Restarts rebuild country groups offline from stored chunks.
- **Status, clear semantics, and diagnostics:** `show policy address-group`
  includes nested per-RIR `registries` rows (`registry`, `source`,
  `fetched-at`, `file-date`, `records`, and `last-error`). Running
  `clear policy address-group <name>` withdraws only that group's derived
  dataset and firewall tables, and it keeps shared raw RIR chunks for other
  `country` groups. `ze doctor` and `show warnings` report per-RIR fetch,
  checksum, parse, corruption, and blocked-GC findings.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
