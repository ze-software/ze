# ExaBGP Migration Guide

## TL;DR

Ze aims for **easy migration from ExaBGP**, not 100% compatibility.

| Principle | Description |
|-----------|-------------|
| **Config migration** | `ze exabgp migrate` converts ExaBGP configs |
| **API differences OK** | Document differences, provide migration path |
| **No silent breakage** | Breaking changes must have migration or clear error |
| **Plural communities** | Ze uses `communities` (plural), ExaBGP uses `community` |

## Migration Rules

### 1. Config Files
- ExaBGP configs MUST work with `ze exabgp migrate`
- New Ze-only features MAY use different syntax
- Deprecated ExaBGP syntax MUST be migrated automatically

### 2. API Output
- Native Ze plugins use Ze's JSON structure for UPDATE events (differences documented below)
- Existing ExaBGP scripts run through the `ze exabgp plugin` wrapper keep ExaBGP's JSON or text wire format without rewriting their parser (see [Running ExaBGP Plugins](#running-exabgp-plugins) and [exabgp-differences.md](exabgp-differences.md))

### 3. API Commands
- Ze MAY extend command syntax
- Core commands SHOULD match ExaBGP
- New commands MAY use different patterns

## Key Differences

| Area | ExaBGP | Ze | Notes |
|------|--------|-------|-------|
| Keyword | `neighbor` | `peer` | Migration converts |
| API output | `community` | `communities` | Plural for consistency |
| Config syntax | `api [<name>] { processes [...] }` | `bus { endpoint <name> { send { to [...]; } receive { from [...]; allow [...]; } } }` | The name is optional and groups the settings for a reader. A peer can carry several api blocks, and ExaBGP unions them; migration compiles them into each script endpoint's `bus` filter |
| Process selection | `processes-match [ <regex>... ]` | `bus { endpoint <name> { ... } }` | The pattern is anchored at the start of the process name, as `re.match` anchors it. A pattern set that selects no process is refused, and the two lists are mutually exclusive |
| NLRI format | `announce`/`withdraw` with next-hop grouping | `<family>` array with `action: add/del` | See below |
| RD format | `65000:1` | `0:65000:1` (with type prefix) | Disambiguates Type 0 vs Type 2 |

The differences that remain between the ExaBGP bridge and ExaBGP itself are
listed in [exabgp-differences.md](exabgp-differences.md).

## NLRI Format Change

### ExaBGP Style (OLD)
```json
{
  "announce": {
    "ipv4/unicast": {
      "192.0.2.1": [{"nlri": "10.0.0.0/24"}]
    }
  },
  "withdraw": {
    "ipv4/unicast": [{"nlri": "172.16.0.0/16"}]
  }
}
```

### Ze Style (NEW)
```json
{
  "ipv4/unicast": [
    {
      "action": "add",
      "next-hop": "192.0.2.1",
      "nlri": ["10.0.0.0/24"]
    },
    {
      "action": "del",
      "nlri": ["172.16.0.0/16"]
    }
  ]
}
```

### Why Changed
1. **Correct semantics:** One UPDATE can have multiple next-hops for same family (IPv4 traditional + MP_REACH)
2. **Matches the text event syntax:** `nlri ipv4/unicast add ... del ...`
3. **Simpler parsing:** Family value is always an array
4. **Explicit action:** `add`/`del` instead of `announce`/`withdraw` keys

### Plugin Migration

Update JSON parsing to handle new structure:

```python
# OLD
for family, nhop_groups in event.get("announce", {}).items():
    for nhop, nlris in nhop_groups.items():
        for nlri in nlris:
            process(family, nhop, nlri["nlri"], "add")

# NEW
for key, ops in event.items():
    if "/" in key:  # Family key like "ipv4/unicast"
        for op in ops:
            action = op["action"]
            nhop = op.get("next-hop")
            for nlri in op["nlri"]:
                process(key, nhop, nlri, action)
```

## Adding New Differences

When introducing a breaking change:

1. **Check if migration is possible**
   - If yes: Add to `internal/exabgp/migration/`
   - If no: Require user action with clear error

2. **Document the difference**
   - Add to this file
   - Update `docs/architecture/api/architecture.md` if API-related
   - Add to release notes

3. **Provide compatibility option (if practical)**
   - A config leaf
   - An environment variable

## Migration Tools

### Config Migration

```bash
# Preview what would be done
ze exabgp migrate --dry-run exabgp.conf

# Write the migrated config (to stdout)
ze exabgp migrate exabgp.conf > ze-bgp.conf

# Migrate an ExaBGP INI environment file
ze exabgp migrate --env exabgp.env
```
<!-- source: internal/plugins/exabgp/main.go -- the migrate command's flags and examples -->

ExaBGP logging compatibility (`[exabgp.log]` keys and log-topic mapping) is not
migrated: `ze exabgp migrate --env` writes
`# log.<key> = <value> -- no longer supported` comments for every `[exabgp.log]`
entry while continuing to migrate `api.ack`, `api.version`, `daemon.*`, and
`bgp.openwait`. Configure Ze logging natively under `system { log { ... } }`
(see [Logging Guide](../guide/logging.md)).
<!-- source: internal/exabgp/migration/env.go -- MapEnvToZe -->

The same conversions accept supplied bytes through the daemon on every command
surface, including the browser's file/paste inspection form:

```
show exabgp migration config content <base64> [name <filename>] [dry-run]
show exabgp migration environment content <base64> [name <filename>] [dry-run]
```

Both use the local command's byte producers and return configuration text as a
blob, with warnings, RIB information and process information beside the answer.
Config `dry-run` retains those diagnostics and returns no converted text.
Environment `dry-run` preserves `--env` behavior: it warns that the option is
unsupported, names `ze exabgp migrate --env <file>` as the remedy, and still
returns the conversion. The local warning precedes reading the file, including
when that file cannot be read. The input is bounded to 195,840
decoded bytes in padded base64. An optional filename is a diagnostic label,
never a path on the daemon. The remote converted answer has the shared 8 MiB
blob limit; a larger result is refused with a local-command hint.

The browser discovers these operations from their registered supplied-input
metadata and YANG arguments. Conversion opens no candidate, rewrites no input
file, installs no environment values and starts no migrated process. The local
file/stdin forms remain available without a running daemon.
<!-- source: internal/plugins/exabgp/register_migration.go -- init -->
<!-- source: internal/plugins/exabgp/migration_supplied.go -- migrationSupplied -->
<!-- source: internal/plugins/exabgp/migration_bytes.go -- migrationConfigBytes, migrationEnvironmentBytes -->
<!-- source: internal/plugins/exabgp/yang/ze-exabgp-migration-cmd.yang -- migration-source, show exabgp migration -->

Documented-difference features (`capability { multi-session; }`,
`capability { operational; }`, and a neighbor-level `operational { ... }`
block) emit one warning per peer naming the feature and
`docs/exabgp/exabgp-differences.md`, and the rest of the config is converted.
Ze supports neither BGP multi-session nor the OPERATIONAL message
(`ai/META-DECISIONS.md`). ExaBGP's `capability { aigp; }` knob also warns and
is dropped (RFC 7311 defines no BGP OPEN capability code for AIGP).

`ParseExaBGPConfigWithWarnings` parses ExaBGP input against `exabgp.yang` and
refuses any undeclared field at parse time with `KeywordHint`. That includes
fields inside named flex blocks (`vpls <name> { ... }`) and attributes on
one-line `route ...` inline-list entries. Both the local `ze exabgp migrate`
command and the daemon `show exabgp migration config` route print parser
warnings, such as nested blocks inside `freeform` sections, before conversion
diagnostics.
<!-- source: internal/exabgp/migration/schema.go -- ParseExaBGPConfigWithWarnings -->
<!-- source: internal/plugins/exabgp/migration_bytes.go -- migrationConfigBytes -->
<!-- source: internal/component/config/parser_freeform.go -- (*Parser).parseFlexValue, (*Parser).parseInlineList, (*Parser).parseFreeform -->

Any other ExaBGP configuration node that `ze exabgp migrate` has no translator
for is **refused** rather than dropped silently. A runtime consumption ledger
records every leaf, multi-value, container, and list entry consumed during
translation (including accepted no-ops such as `auto-flush` and documented
differences such as `operational` and `multi-session`), then walks the input
tree and fails with the unconsumed ExaBGP path, why it was not translated, and
how to fix it (remove or replace the setting in the ExaBGP config, or configure
the equivalent Ze setting after migration).
<!-- source: internal/exabgp/migration/migrate_unimplemented.go -- untranslatedCapabilities, untranslatedCapabilityWarning, operationalBlockWarning -->
<!-- source: internal/exabgp/migration/migrate_ledger.go -- consumptionLedger, untranslatedNodeError -->

Each ExaBGP `process` block becomes one ordinary external bus endpoint under
`bus { endpoint <name> { external { run "ze exabgp plugin --family <afi>/<safi> [options] <cmd> [args...]"; } } }`.
There is no `exabgp` config root and no per-peer process attachment block: the endpoint's
own `bus` filter (`send { to [...]; }`, `receive { from [...]; allow [...]; }`,
and per-message `receive { message <name> { from [...]; tag direction [...]; } }`
entries) carries the neighbor scope, and the wrapper's `run` line always carries
explicit `--family` flags for every effective family of the neighbors naming the
process (expanding omitted `family` blocks and `family { all; }` to all
registered families, and `family { minimal; }` to the peer's transport unicast
family), alongside `--route-refresh`, `--add-path`, `--encoder`, `--form`, and
`--api-endpoint <exabgp-name>=<ze-endpoint>` flags (mapping every migrated
ExaBGP process name to its bus endpoint name so `create neighbor ... api
<process>` grants the created peer to named scripts) where applicable
(`docs/architecture/exabgp-bridge.md`). A quoted argument on the ExaBGP `run`
line stays one argument: `run python3 /opt/inject.py "two words";` preserves the
argument boundary inside the wrapper command line.

To preserve ExaBGP's direct per-neighbor route behavior without RIB election or
re-advertisement between converted neighbors, `ze exabgp migrate` writes
`rib { to disable; from enable; }` explicitly on every migrated script endpoint
and on a central `bus { participant /bgp/group/<group>/peer/<name> { rib { to
disable; from enable; } } }` entry for every converted BGP peer (never inside
the `bgp` block), and emits a migration warning naming those lines. Migrated
script routes therefore go directly to peers and converted peers do not feed the
RIB until you change those lines or add a peer that feeds the RIB.
<!-- source: internal/exabgp/migration/migrate.go -- migrateProcesses -->
<!-- source: internal/exabgp/migration/migrate_bus.go -- buildWrapperRunCommand, extractNeighborCaps, populateEndpointBusFilters, populateRIBOptOut, writeConvertedPeerParticipants -->
<!-- source: internal/exabgp/migration/migrate_family.go -- effectiveNeighborFamilies -->

A process block's `respawn` leaf becomes `external { respawn false; }` when
explicitly disabled (`true` is both ExaBGP's default and what the wrapper's
`FailurePolicy` restart requests, so it writes nothing). Its `on-exit` leaf is
copied as written: `on-exit keep` becomes `external { on-exit keep; }`,
`on-exit withdraw` becomes `external { on-exit withdraw; }` (so the operator's
word overrides the wrapper's runtime API 4 keep statement), and an omitted
`on-exit` stays omitted even when API version 4 is pinned because the wrapper
states `keep` or `withdraw` at run time from the script's adopted API version
(`docs/architecture/exabgp-bridge.md`).
<!-- source: internal/exabgp/migration/migrate.go -- exabgpOnExit -->
<!-- source: internal/exabgp/migration/migrate_bus.go -- resolveEndpointOnExit -->

Every migrated process becomes a `bus { endpoint <name> }` key, which must
satisfy `ipc.CheckPluginName` (`^[a-zA-Z0-9][a-zA-Z0-9-]{0,63}$`). Names that
already satisfy `ipc.ValidPluginName` are reserved unchanged first. Any other
name is sanitized deterministically: every character outside `[a-zA-Z0-9-]`
(including `_` and `.`) becomes `-`, leading hyphens are stripped (falling back
to `p` when nothing remains), and the result is truncated to 64 characters. A
collision with an already-taken name appends `-2`, `-3`, ... while truncating
the base to fit within 64 characters. The migration prints one warning for each
name it changed, naming both the ExaBGP process name and the new endpoint name.
<!-- source: internal/exabgp/migration/migrate_process_name.go -- endpointProcessNames, sanitizeEndpointBase, renamedProcessWarning -->
<!-- source: internal/component/plugin/ipc/plugin_name.go -- CheckPluginName, ValidPluginName -->

A neighbor with `shutdown true` migrates to the peer `shutdown {}` container,
so the migrated peer stays held down as it was under ExaBGP, and `request peer
<selector> enable` releases it (`docs/guide/configuration.md`, "Holding a peer
administratively down").
<!-- source: internal/exabgp/migration/migrate.go -- copySimpleFields; internal/exabgp/migration/migrate_serialize.go -->

#### md5-ip and local-address

ExaBGP's `md5-ip` is a local address. ExaBGP connects from it, and it defaults
to `local-address`. It is not part of the TCP MD5 key, which every ExaBGP
version installs for the address of the neighbor. The migration therefore
writes it as `connection { local { ip ...; } }`. Ze also sets the key for the
address of the neighbor, so the migration writes nothing about `md5-ip` under
`connection md5`.

| ExaBGP neighbor | Migrated `connection local ip` | Warning |
|-----------------|--------------------------------|---------|
| `md5-ip` is the same address as `local-address` | that address | none |
| `md5-ip` is another address | `md5-ip` | yes |
| `md5-ip` is another address, `passive true` | `local-address` | yes |
| `md5-ip`, with `local-address auto` or no `local-address` | `auto` | yes |
| `md5-ip` is IPv4 and `local-address` IPv6, or the reverse | refused, unless the neighbor is passive | |

When the two addresses differ, ExaBGP connects from `md5-ip` and accepts a
connection to `local-address` alone. A Ze peer has one local address, so the
migrated peer takes the one ExaBGP opens the session from. The migration keeps
`local-address` where ExaBGP sent it to the neighbor:

- as the router-id, when the neighbor states none and `local-address` is IPv4
  (see "Router ID" below)
- as the next hop of a configured route with `next-hop self`, when the route is
  of the address family of `local-address` (for an IPv4 route on an IPv6
  neighbor, see "next-hop self for an IPv4 route on an IPv6 neighbor" below)

Two things change, and the warning names them. The migrated peer no longer
accepts a connection to `local-address`. An API script reads `md5-ip` as the
local address, and its `next-hop self` is that address: write
`next-hop <local-address>` in the script to keep the other one. If the remote
router is configured with `local-address`, remove `md5-ip` and migrate again.

A passive neighbor never connects, so ExaBGP does not use its `md5-ip` for a
session. With `local-address auto`, or with no `local-address`, ExaBGP 5.0 and
6.0 ignore `md5-ip` (4.2 refuses the config). To connect from that address, set
`local-address` to it, remove `md5-ip` and migrate again.
<!-- source: internal/exabgp/migration/migrate_md5_ip.go -- applyMD5IP -->
<!-- source: internal/exabgp/migration/migrate_next_hop_self.go -- writeOutNextHopSelf -->
<!-- source: internal/exabgp/migration/yang/exabgp.yang -- md5-ip -->
<!-- test: internal/exabgp/migration/migrate_md5_ip_test.go TestMigrateMD5IPIsTheLocalAddress, TestMigrateMD5IPKeepsLocalAddressInMessages -->
<!-- test: test/parse/cli-exabgp-migrate-md5-ip.ci -->

#### Templates

A neighbor with `inherit <template>` migrates to one peer that holds the
template's settings and its own. `inherit [ a b ];` and the statement written
twice both name several templates, as in ExaBGP.

| What both sides hold | What the migrated peer gets |
|----------------------|-----------------------------|
| Routes: `static`, `announce`, `flow` and `l2vpn` blocks | The routes of every template and the neighbor's own. Two flow routes with one name, and two `vpls { }` blocks with no name, stay two routes |
| `api` and `process` blocks | Every block of every template and of the neighbor |
| A `capability`, `family` or `nexthop` block | Both blocks merged keyword by keyword: keywords present only in the template or only in the neighbor both survive, and on conflict the neighbor's statement wins (matching ExaBGP 6.0 `resolve.py`) |
| A leaf, such as `hold-time` | The value set first: the neighbor's, then the value of the template listed first |

ExaBGP 6.0 reads a leaf and merged capability/nexthop conflict the same way.
ExaBGP 4.2 and 5.0 kept the value of the last template that set it, over the
neighbor's own. When the values differ, `ze exabgp migrate` prints one warning
that names the neighbor, the templates and the leaf or keyword, and never the
values. To choose the value yourself, set the leaf once, on the neighbor or in
one template, and migrate again.
<!-- source: internal/exabgp/migration/migrate.go -- expandInheritance, overlayNeighbor, overlayCapability, overlayNexthop, inheritedLeafWarning -->
<!-- source: internal/exabgp/migration/yang/exabgp.yang -- inherit -->

#### Explicit route-exchange policy

Ze rejects EBGP route import and export when the effective direction has no
explicit policy (RFC 8212). `ze exabgp migrate` preserves ExaBGP's route-exchange
intent by writing both policies on **every migrated peer**, including IBGP
neighbors and neighbors expanded from templates:

```text
filter {
    import { final accept; }
    export { final accept; }
}
```

Each peer's migration warning names RFC 8212 and explains that preservation.
The policies are never placed on the BGP root or a group, so a peer added later
does not inherit acceptance merely because its group contains a migrated peer.
This does not change ExaBGP 4.2, 5.0 or 6.0 command semantics or exempt the
bridge from policy: hand-written Ze bridge configurations must state their own
policies wherever route exchange is intended. Review the emitted per-peer
accepts and replace them with narrower policies where appropriate.

Validate the actual output with `ze config validate ze-bgp.conf`, then exercise
the migrated configuration with its scripts against a peer. Successful
serialization or validation alone does not prove that scripts exchange routes.
The ExaBGP compatibility suites (`le test exabgp old-4.2`, `old-5.0`, `api`
and `encoding`) are that proof for the cases they hold: each migrates the
ExaBGP config, runs ze on the result with the case's scripts, and checks every
UPDATE the peer receives, so a migrated EBGP neighbor that lost its policies
goes red there.
<!-- source: internal/exabgp/migration/migrate.go -- migrateSingleNeighbor -->
<!-- source: internal/exabgp/migration/migrate_serialize.go -- serializeTreeIndent -->
<!-- test: internal/exabgp/migration/rfc8212_policy_test.go TestMigrateWritesExplicitRFC8212Policies -->
<!-- test: test/parse/cli-exabgp-migrate-rfc8212-policy.ci -->

#### Hold time and Graceful Restart time

ExaBGP offers a hold time of 180 seconds when a neighbor states none, in 4.2,
5.0 and 6.0 alike. Ze's own `timer { receive-hold-time }` defaults to 90. So the
migration writes `timer { receive-hold-time 180 }` for every neighbor that
states no `hold-time`, and the migrated peer offers what the ExaBGP one did. A
stated `hold-time` is carried as it is.

ExaBGP enables Graceful Restart without a time (a bare `graceful-restart;`, or
`graceful-restart 0;`) by advertising the neighbor's hold time as the Restart
Time, capped at 4095, the most the twelve-bit field holds. Ze's `restart-time`
defaults to 120, so the migration writes that time explicitly inside Ze's
`short-lived` container: `graceful-restart { short-lived { restart-time 180; } }`
for a neighbor with no `hold-time`. A stated time is carried the same way, and
`graceful-restart disable;` omits the container so Graceful Restart is not
advertised.
<!-- source: internal/exabgp/migration/migrate_defaults.go -- exabgpHoldTimeDefault, exabgpGracefulRestartTime, migratedGracefulRestartValue -->
<!-- source: internal/exabgp/migration/migrate.go -- copySimpleFields, migrateCapability -->

#### Router ID

When a neighbor states no `router-id`, ExaBGP 4.2, 5.0 and 6.0 send an IPv4
`local-address` as the BGP Identifier. Every Ze peer needs a router-id, so the
migration writes that address as `session { router-id ...; }`. A stated
`router-id` is carried as it is. With an IPv6, `auto` or absent `local-address`
the migration writes none: set `router-id` on the neighbor before you migrate,
or `session { router-id ...; }` on the migrated peer.
<!-- source: internal/exabgp/migration/migrate_defaults.go -- exabgpRouterID -->
<!-- test: internal/exabgp/migration/migrate_defaults_test.go TestMigrateRouterIDStatesExaBGPDefault -->

#### auto-flush

ExaBGP still parses a neighbor's `auto-flush`, and has ignored it since 4.0.4:
commit d337e1519 removed the only line that read it, so ExaBGP 4.2, 5.0 and 6.0
send every route at once whatever it says. The migration accepts the keyword and
writes nothing for it, so the migrated peer also sends routes at once. Ze has no
`auto-flush` leaf, and a Ze config that names one is refused as an unknown field.
<!-- source: internal/exabgp/migration/migrate.go -- copySimpleFields -->

#### ExaBGP 4.2, 5.0, and 6.0 neighbor options

The migration schema (`exabgp.yang`) declares all neighbor options accepted by
ExaBGP 4.2, 5.0, and 6.0. Because none of those releases declares a
`ttl-security` neighbor option, `exabgp.yang` removes `ttl-security` so Ze
refuses it as an unknown field. Neighbor boolean fields accept `true`, `enable`,
`enabled`, `yes`, `1`, or a bare flag for true, and `false`, `disable`,
`disabled`, `no`, `0` for false (case-insensitive). Any other boolean value is
refused by name. When neither `local-address` nor a valid `md5-ip` sets the
local IP, the migration writes `connection { local { ip auto; } }`.

| ExaBGP option | Migration mapping or named refusal |
|---------------|------------------------------------|
| `connect` | Port `1..65535` writes `connection { remote { port <n>; } }`. Values outside `1..65535` fail by name |
| `listen` | Port `1..65535` writes `connection { local { port <n>; } }`. Warns when non-passive and `md5-ip` differs from `local-address` |
| `outgoing-ttl` | `0..255` writes `connection { ttl { set <n>; } }`. `false`, `disable`, and `disabled` are no-ops. Other values fail by name |
| `incoming-ttl` | `1..255` writes `connection { ttl { min <n>; } }`, plus `set 255` when `outgoing-ttl` is unset, `0`, or disabled (GTSM). `0`, `false`, `disable`, and `disabled` are no-ops |
| `md5-base64` | `false`/`disable`/`disabled`/`no`/`0` are no-ops. `auto` fails by name (`MD5_BASE64_AUTO_REMOVED`). `true` base64-decodes `md5-password`, enforces `<= 80` octets (RFC 2385) and printable UTF-8, and writes `connection { md5 { password ...; } }` |
| `peer-address` | Overrides the `neighbor` block address for `connection { remote { ip <ip>; } }`, `router-id` next-hop resolution, and endpoint recording. Prefix ranges fail by name |
| `role` | `local` (`provider`, `rs`, `rs-client`, `customer`, `peer`) and optional `strict` (`enable`/`disable`) write `role { import <role>; strict <true\|false>; }`. `add-meta disable` is a no-op. `add-meta enable` and `otc` (RFC 9234 Section 5, `ROLE_OTC_REMOVED`) fail by name |
| `rate-limit` | `0`, `disable`, and `disabled` are no-ops. Positive values fail by name because Ze has no per-peer UPDATE send rate limit |
| `adj-rib-in` | `false`/`disable`/`disabled`/`no`/`0` are no-ops. `true` (or bare flag) fails by name because migrated peers write `rib { to disable; }` |
| `adj-rib-out` | `false`/`disable`/`disabled`/`no`/`0` are no-ops. `true` (or bare flag) loads `bgp-rib` |
| `source-interface` | Fails by name because Ze has no per-peer `SO_BINDTODEVICE` binding |
| `confederation` | Fails by name because Ze does not support RFC 5065 confederations |
| `flow-validation` | `disable` is a no-op. `enable` and `relaxed` fail by name |
| `route-target-filter` | `false`/`disable`/`disabled`/`no`/`0` are no-ops. `true` (or bare flag) fails by name |
| `tcp-ao` | Fails by name because TCP-AO is not yet supported |
<!-- source: internal/exabgp/migration/yang/exabgp.yang -- grouping neighbor-fields -->
<!-- source: internal/exabgp/migration/migrate.go -- migrateSingleNeighbor, copySimpleFields, needsRIBPlugin -->
<!-- source: internal/exabgp/migration/migrate_neighbor_options.go -- parseExaBGPBool, resolvePeerAddress, applyNeighborOptions, applyConnectAndListen, applyTTLOptions, applyMD5Base64, applyRoleOption, checkRateLimitOption, checkAdjRIBOptions, checkUnsupportedNeighborOptions -->

#### Extended next hop for an IPv4 route

ExaBGP 4.2 and 5.0 sent an IPv4 route with an IPv6 next hop without asking the
peer. RFC 8950 Section 4 forbids that: "A BGP speaker MUST only advertise the
IPv4 or VPN-IPv4 NLRI with an IPv6 next hop to a BGP peer if the BGP speaker
has first ascertained via the BGP Capability Advertisement that the BGP peer
supports the Extended Next Hop Encoding capability for the relevant AFI/SAFI
pair." ExaBGP 6.0 adds the capability at load, and the migration does the
same: for each IPv4 unicast, multicast, labelled (`nlri-mpls`) or `mpls-vpn`
route whose next hop is an IPv6 address, it adds `<family> ipv6` to the peer's
`session { capability { nexthop { ... } } }` when the config does not already
declare it, and prints one warning per family naming the first route that
needed it. The route is then sent only if the peer agrees to the capability.

A config with `capability { nexthop disable; }` turns the capability off, so
the migration refuses it and names the neighbor, the next hop and the family,
as ExaBGP 6.0 does at load.
<!-- source: internal/exabgp/migration/migrate_extended_nexthop.go -- addExtendedNextHopEntries, requireExtendedNextHop -->

#### next-hop self for an IPv4 route on an IPv6 neighbor

ExaBGP 4.2, 5.0 and 6.0 send the neighbor's `router-id` as the next hop of an
IPv4 route with `next-hop self` on an IPv6 neighbor. In Ze, `self` is the
address of the session. That address is IPv6 here, and Ze does not send an IPv4
route with an IPv6 next hop unless the peer agreed to it (see "Extended next hop
for an IPv4 route"). Both `ze exabgp migrate` (for configured static routes) and
the ExaBGP API bridge (`ze exabgp plugin`, for dynamic API announces) therefore
resolve IPv4 `next-hop self` to the peer's IPv4 `router-id` on IPv6 neighbors.
An IPv6 route with `next-hop self` stays unchanged on both paths. Ze refuses it
on an IPv4 session as ExaBGP does (`docs/architecture/exabgp-bridge.md`).
<!-- source: internal/exabgp/migration/migrate_next_hop_self.go -- writeOutRouterIDNextHop -->
<!-- source: internal/exabgp/bridge/bridge_command.go -- Translator.partitionIPv4NextHopSelf, Translator.routeCommands -->
<!-- source: internal/plugins/exabgp/bridgerun/script.go -- script.ensurePeerRouterIDs -->
<!-- test: internal/exabgp/migration/migrate_next_hop_self_test.go TestMigrateNextHopSelfOnIPv6Neighbor -->

#### IPv4 next hop for an IPv6 route

An IPv6 route whose next hop is an IPv4 address migrates with the next hop
written IPv4-mapped, `::ffff:<ipv4>`, as ExaBGP 6.0 sends it. A VPN route is
mapped too, and the engine writes the zero RD before it. ExaBGP 4.2 and 5.0
sent the four octets, which RFC 2545 Section 3 gives no form: the Length of
Next Hop Network Address field "shall be set to 16, when only a global address
is present, or 32 if a link-local address is also included in the Next Hop
field".
<!-- source: internal/exabgp/migration/migrate_routes.go -- mapIPv6RouteIPv4NextHop -->

#### A watchdog route that starts withdrawn

A static route with both `watchdog <name>` and `withdraw` migrates to
`watchdog { name <name>; withdraw true; }`, so it starts withdrawn and the
script's first `announce watchdog <name>` sends it, as ExaBGP holds it out of
its RIB until then. `withdraw` on a route with no watchdog changes nothing in
ExaBGP and is not carried.
<!-- source: internal/exabgp/migration/migrate_routes.go -- convertRouteToUpdate -->

#### ExaBGP 6.0 receive policy: as-set, enforce-first-as and tunnel-encapsulation

ExaBGP 6.0 added three neighbor leaves that decide what happens to a received
route; ExaBGP 4.2 and 5.0 know none of them. Each may be set on a neighbor or in
a template it inherits. The migration writes nothing for a value whose effect is
Ze's default, writes Ze's own leaf where one gives the same effect, and refuses
the config, naming the leaf, for a value it cannot reproduce.

| ExaBGP line | Migration | Why |
|-------------|-----------|-----|
| `as-set withdraw` (ExaBGP's default) | accepted, nothing written | Ze treats every received route whose AS_PATH or AS4_PATH holds an AS_SET or AS_CONFED_SET as withdrawn (RFC 9774 Section 3) |
| `as-set accept` | written as `session { as-set accept; }` on the peer | The peer keeps such a route, as the ExaBGP neighbor did. RFC 9774 Section 3 allows it when "explicitly configured by a network operator", and the leaf is that configuration: an operator may also set it on any ze peer, and a peer without it keeps the RFC's behavior. Structure and AS 0 checks still apply |
| `enforce-first-as true` (ExaBGP's default) | accepted, nothing written | On an EBGP session Ze, like ExaBGP 6.0, treats a received route whose AS_PATH does not start with the peer's AS as withdrawn (RFC 4271 Section 6.3, RFC 7606 Section 7.2) |
| `enforce-first-as false` | written as `session { enforce-first-as false; }` on the peer | The peer keeps such a route, as the ExaBGP neighbor did, which a session toward a route server that does not prepend its own AS needs (RFC 7947 Section 2.2.2.2) |
| `tunnel-encapsulation accept` | accepted, nothing written | Ze keeps a received Tunnel Encapsulation attribute on every session |
| `tunnel-encapsulation auto` (ExaBGP's default) | accepted, nothing written | Same as an ExaBGP config without the line. On an external neighbor ExaBGP drops the attribute and Ze does not yet: that is Ze's RFC 9012 Section 11 gap (`standards/rfc/short/rfc9012.md`, RFC9012-11-5), with or without the line |
| `tunnel-encapsulation filter` | refused | Ze cannot yet drop the attribute from one peer |

Removing a refused line migrates the peer with Ze's behavior, which the refusal
names.

ExaBGP 4.2 and 5.0 never check the first AS of a received AS_PATH, and the
migration cannot tell their configs from a 6.0 config that leaves
`enforce-first-as` at its default. A neighbor without the line therefore
migrates to a peer that runs the check. To keep the routes a 4.2 or 5.0
neighbor kept from a route server that does not prepend its own AS, write
`enforce-first-as false;` on that neighbor before migrating, or set
`session { enforce-first-as false; }` on the migrated peer.
<!-- source: internal/exabgp/migration/migrate_receive_policy.go -- applyASSetPolicy, applyFirstASPolicy, checkTunnelEncapsulationPolicy -->

#### FlowSpec 0x0800 redirect next hop

RFC 8955 Section 4 sets the `MP_REACH_NLRI` next-hop length of every FlowSpec
route to `0`, which is Ze's default (`session { flowspec-redirect-next-hop false; }`).
When a migrated ExaBGP neighbor defines a static Simpson redirect/copy route
(`redirect-simpson`, `copy-simpson`, bare `redirect-to-nexthop`, or
`redirect-to-nexthop-simpson`), or attaches an API process on a FlowSpec family,
`ze exabgp migrate` writes `session { flowspec-redirect-next-hop true; }` on the
peer so Ze carries the 4- or 16-octet redirect target in `MP_REACH_NLRI` per
`draft-simpson-idr-flowspec-redirect-02` Section 3.
<!-- source: internal/exabgp/migration/migrate_flow_redirect.go -- peerNeedsFlowSpecRedirectNextHop -->

### Running ExaBGP Plugins

Use `ze exabgp plugin` to run existing ExaBGP scripts with Ze. Each script runs
as its own external bus endpoint over TLS connect-back, or standalone on stdin
and stdout when invoked by hand for testing:

```bash
# Standalone (hand testing on stdin/stdout, no connection to Ze)
ze exabgp plugin --family ipv4/unicast /path/to/exabgp-plugin.py

# In Ze config (one endpoint per script; at least one --family flag is required)
bus {
    endpoint exabgp-compat {
        external {
            run "ze exabgp plugin --family ipv4/unicast /path/to/plugin.py";
        }
    }
}
```

At least one `--family <afi>/<safi>` flag is required: `ze exabgp plugin`
refuses to start when `--family` is omitted rather than silently narrowing to
`ipv4/unicast` alone. `ze exabgp migrate` writes the explicit `--family` flags
automatically from the migrated neighbor definitions.

The wrapper translates bidirectionally:
- Ze bus events -> ExaBGP JSON or text (to script stdin, selected by `--encoder`)
- ExaBGP commands -> Ze commands (from script stdout)

#### Neighbor Inspection (`show neighbor` and `peer show`)

Under a `bus { endpoint }` wrapper, scripts can inspect their permitted BGP
peers using API 4 `show neighbor [<ip>] [summary|extensive|configuration] [json]`
or API 6 `peer [<selector>] show [summary|extensive|configuration]`:

- **API 4 uses the ExaBGP 5.0.15 profile.** Summary lists all live peers
  including down peers (where ExaBGP 4.2 listed only established peers),
  extensive lists live peers with both sides' OPEN facts and message counts,
  `json` anywhere returns the 5.0.15 bare JSON array, and bare `show neighbor`
  returns the usage line. API 4 always renders the FSM name (`IDLE`), never
  `DISABLED`.
- **API 6 always returns the ExaBGP 6.0 bare JSON array** (even with `text`),
  including `prefixes` (`received`, `withdrawn`), `DISABLED` for
  operator-shutdown Idle peers (ordinary Idle remains `IDLE`), and the 4-field
  flat object (`peer-address`, `local-address`, `peer-as`, `local-as`) for
  authorized configured-only static peers.
- **Exact remote-address filter across every view.** An API 4 address filters
  `summary`, `extensive`, `configuration`, and `json` by exact remote IP (never
  a prefix or local address).
- **Allowlisted `configuration` output.** The `configuration` view emits only
  non-secret peer settings (addresses with `auto` when absent, ASNs, router ID,
  hold time, passive, TTL/GTSM, configured capabilities, and families). TCP
  authentication keys/passwords and other endpoints' API settings are omitted.
- **Actual Ze down duration.** A runtime peer that has never established
  reports `0`; a peer that went down reports elapsed time since its last
  established session ended.
- **Per-script bus scoping.** Every neighbor inspection query (bare or
  addressed) and `status` returns only the peers admitted by the endpoint's
  compiled `cli:show bgp` bus grant (`send { to [ ... ]; }`).
- **Standalone refusal.** Invoking `show neighbor` or `peer show` under
  standalone stdin/stdout mode (`ze exabgp plugin <script>` with no hub token)
  refuses by name and answers `error`; run the script as a `bus { endpoint }`
  wrapper instead.
<!-- source: internal/exabgp/bridge/bridge_show_neighbor.go -- parseShowNeighbor, errShowNeighborStandalone -->
<!-- source: internal/exabgp/bridge/bridge_show_neighbor_render.go -- ShowNeighborReply, renderShowNeighborConfiguration -->
<!-- source: internal/component/bgp/plugins/cmd/peer/session_facts.go -- selectPeerEntries, buildSessionFactsResponse -->

When the script exits, the wrapper exits with the script's outcome, and Ze's
process manager restarts the endpoint according to `external { respawn }`. See
`internal/exabgp/` and `internal/plugins/exabgp/` for the Go implementation.

---

**Updated:** 2026-12-18
