---
spec: firewall-remote-group
topic: Firewall
feature: policy-address-group
---

## Before

Operators who wanted to enforce published IP blocklists, bogon feeds, or threat
lists in firewall rules had to regenerate and commit configuration out of band.
DNS-fed address lists lived under a separate firewall-only `firewall
domain-group` block (`source-domain-group` / `destination-domain-group` leaves
and the `firewall-domain` plugin), writing their change log to a raw disk file
(`<config-dir>/firewall-domain-group.dns.jsonl`) and programming the firewall
table registry through an in-process Go call that could not cross a plugin
process boundary.

## After

`policy address-group` now supports live `url` and `dns` member sources owned
by the `address-group` edge plugin, and `firewall domain-group` and the
`firewall-domain` plugin are removed:

- **URL-sourced address groups (`url`):** `policy { address-group <name> { url https://...; refresh-interval <s>; retry-interval <s>; } }` downloads plain-text IPv4/IPv6 host and CIDR lists over `http://` or `https://` (with system-wide defaults under `system address-group`), resolves non-IP hostnames through the hub DNS resolver (`resolve:dns`, never `/etc/resolv.conf`), disables redirects and environment proxies, sends conditional `If-None-Match` (`ETag`) and `If-Modified-Since` (`Last-Modified`) headers so unchanged feeds return `304 Not Modified`, bounds decompressed bodies at 64 MiB and lists at 500,000 raw prefixes per family (refusing oversized or empty responses whole rather than truncating), retries failed downloads with jittered exponential backoff while keeping the last good dataset enforced, and survives restarts without upstream reachability.
- **DNS-sourced address groups (`dns`):** `policy { address-group <name> { dns [ ... ]; ttl-floor <s>; } }` replaces `firewall domain-group` under `policy address-group` with per-(name, family) TTL schedules, 64 addresses per name and family, authoritative `NXDOMAIN` emptying only that name while `SERVFAIL`/`REFUSED`/transport errors keep the last good answer, restart expiry preservation, and bounded change history stored in `statestore` (`meta/address-group/history/{group}`).
- **Live firewall following and interval-level inversion:** Firewall term `source-address` and `destination-address` leaves declare `ze:sourced-address-group-reader` and reference sourced groups as `@<name>` (alone or beside literals and other groups). The firewall reads raw stored datasets under a read-only `statestore` grant, applies `invert yes` at the half-open interval level without IPv6 CIDR blowup (never matching everyone on an empty or unavailable feed), and updates kernel sets on each `address-group:dataset-stored` notice with no config commit in both internal and forked plugin modes. Commits naming an unpopulated sourced group are refused (`update policy address-group <name>`); on cold start or clear, affected tables are held back loudly (`doctor-firewall-sourced-group-pending`) while unrelated tables apply normally.
- **Container port check and consumer refusals:** The `container-port-blocked` doctor check queries `show firewall applied-destinations` for sourced destination groups and reports `doctor-container-port-policy-indeterminate` when a table is held back or the view is unavailable. Commit-only consumers without `ze:sourced-address-group-reader` (policy routes, service source access lists, WireGuard `allowed-ips`, BGP prefix lists, and route policy) refuse sourced groups at commit and in `ze config validate` with exact fixes.
- **Commands, completion, enrichment, metrics, and doctor:** `show`, `update`, and `clear policy address-group` replace `show`/`update`/`clear firewall domain-group` with tab completion of configured sourced groups, `show firewall ruleset` enriches DNS-sourced set elements with their supplying hostnames, and Prometheus metrics (`ze_address_group_refresh_outcomes_total`, `ze_address_group_members`, `ze_address_group_data_age_seconds`) and doctor codes (`doctor-address-group-*`, `doctor-firewall-sourced-group-*`) surface every failure mode.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
