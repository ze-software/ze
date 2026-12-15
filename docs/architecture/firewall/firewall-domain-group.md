# Firewall Domain Groups (Superseded)

The `firewall domain-group` plugin, syntax, and commands were removed and
replaced by sourced `policy address-group` definitions (`dns` and `url` sources)
owned by `internal/plugins/addressgroup`.

See [Address Group Owner](../address-group-owner.md) for the active architecture,
storage layout, commands, and firewall consumer design. This page is retained
solely to preserve the design decision and verified facts recorded below.

## Design decisions

| Decision | It forbids | Source | Date |
|----------|------------|--------|------|
| Replace `firewall domain-group` with an address group: a list fed by DNS names becomes a member source of `policy address-group` (`policy { address-group cdn { domain-names [ example.net ]; } }`), and `firewall domain-group`, its commands and its plugin are removed, with every config, test and doc that uses it converted in the same work. Asked whether to remove `firewall domain-group`, Thomas chose "Yes, replace it". | Keeping `firewall domain-group`, its commands or its plugin beside `policy address-group`; a DNS-fed named address list of any kind other than a member source of an address group; a config, test or doc left naming `domain-group` | plan/records/ruling-policy-address-group-everywhere.md | 2026-12-11 |

## Facts

| Fact | Source | Status | Date |
|------|--------|--------|------|
| All five delegated-extended feeds at the RIPE mirror fit below 64 MiB and matched companion MD5 files. Headers used versions 2 and 2.3. Data rows had seven or eight fields and statuses allocated, assigned, available or reserved. | https://ftp.ripe.net/pub/stats/ 2026-12-12 delegated-extended-latest and .md5 per registry | verified: read each <rir>/delegated-<rir>-extended-latest and .md5 via HTTPS. AFRINIC 1012229 bytes, APNIC 9338783, ARIN 12958847, LACNIC 4598703, RIPE NCC 18161960. Counted records against headers. ARIN used digest then a dated filename. Others used MD5 (name) = digest. LACNIC and RIPE NCC omitted the opaque identifier on some rows. | 2026-12-12 |
| Two published address blocklists each answer a request with one HTTP validator and not the other: the Spamhaus DROP list (`drop/drop_v4.json`) sends `Last-Modified` and no `ETag`, and the FireHOL level 1 list on GitHub (`firehol_level1.netset`) sends `ETag` and no `Last-Modified` | https://www.spamhaus.org 2026-12-11 drop/drop_v4.json, https://raw.githubusercontent.com 2026-12-11 firehol/blocklist-ipsets/master/firehol_level1.netset | verified: a HEAD request to each answered 200 with the validator named and without the other | 2026-12-11 |

## Related

- [Address Group Owner](../address-group-owner.md) -- active architecture for URL and DNS sourced `policy address-group` definitions
- `docs/guide/firewall.md` -- operator guide
