# Filter BGP Imports with IRR

Ze can build a BGP import prefix-list from an IRR AS-SET. The `irr` plugin resolves the AS-SET through an IRR whois server and stores the resulting IPv4 and IPv6 prefixes. The `bgp-filter-irr` plugin then rejects received routes that are not in the stored list of their session.

Use this for a customer or peer that should only announce prefixes registered to its network. It replaces a separate `bgpq4` job and static prefix-list deployment.

<!-- source: internal/component/bgp/plugins/filter_irr/filter_irr.go -- evaluate, handleFilterUpdate -->
<!-- source: internal/component/bgp/plugins/filter_irr/state.go -- handleConfigure, apply -->

## Complete example

This example accepts registered routes from customer AS 65001. Replace the addresses, ASN, and `AS-CUSTOMER` with values for your network. Neither `system irr` nor `system peeringdb` has a built-in server default: write `server`/`url` and `source-address` explicitly (`system peeringdb` is only required when a filter resolves bare AS numbers without an explicit `as-set`).

```ze
system {
    irr {
        server whois.radb.net
        source-address auto
        refresh-interval 3600
    }
    peeringdb {
        url https://www.peeringdb.com
        source-address auto
    }
}

bgp {
    router-id 192.0.2.1
    session {
        asn {
            local 65000
        }
    }

    peer customer-a {
        connection {
            remote {
                ip 198.51.100.2
            }
            local {
                ip 198.51.100.1
            }
        }
        session {
            asn {
                local 65000
                remote 65001
            }
            family {
                ipv4/unicast {
                    prefix {
                        maximum 1000
                    }
                }
                ipv6/unicast {
                    prefix {
                        maximum 1000
                    }
                }
            }
            irr {
                as-set AS-CUSTOMER
            }
        }
        filter {
            import {
                filters [ bgp-filter-irr ];
                final accept;
            }
        }
    }
}
```
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- filter-policy -->

Set `network-instance <name>` under `system { irr { ... } }` (default `"default"`)
when the IRR whois server is reached through a named VRF. Ze checks
`system irr source-address` against that instance (`SupportsNetworkInstance`)
and binds outbound whois TCP connections to that instance's VRF device via
`SO_BINDTODEVICE` without falling back to `default` if the device is absent.
The stored prefix datasets are shared across every consumer, including BGP
peers in named network instances (`bgp-filter-irr`); `system peeringdb` stays
in the default instance.
<!-- source: internal/plugins/irr/yang/ze-irr-conf.yang -- system irr network-instance -->
<!-- source: internal/plugins/irr/register.go -- init -->
<!-- source: internal/component/resolve/irr/client.go -- IRR.SetNetworkInstance -->

The two bus endpoint blocks load the filter and Adj-RIB-In. The Adj-RIB-In plugin is not required to make the filter decision, but it provides `show rib bgp | adj-rib-in` so you can verify which routes passed. By default, Adj-RIB-In sees peer state changes and incoming UPDATEs, including the separate `bgp:update-filtered` events for filtered routes from route server clients. No per-peer bus settings are required.
<!-- source: internal/component/bgp/plugins/adj_rib_in/register.go -- adjRIBInBusReceives -->

`filters [ bgp-filter-irr ]` gives each session the prefix list of its own AS-SET. Write it once, in a peer, a group or the `bgp` block, and every session below that point runs it. A prefix that the session's list does not hold is rejected.

No per-peer `bus` block is needed for `bgp-filter-irr`. A filter reference invokes the plugin directly through the BGP import filter chain, and `bgp-filter-irr` registers `bgp:refresh` on the bus automatically.

<!-- source: internal/component/bgp/reactor/filter_chain.go -- named import filter execution -->
<!-- source: internal/component/bgp/plugins/filter_irr/yang/ze-filter-irr.yang -- peer AS-SET configuration -->

## Add it to an existing stored configuration

If the stored `ze.conf` already contains the BGP peer but no IRR filter, stop Ze and add these settings to the stored configuration. Run in the store's folder, an offline `ze config set ze.conf ...` edits the stored configuration directly, but each command records its own version. So the stored configuration travels through stdin instead: `ze config cat` reads it, one `ze config set -` stage applies each setting, and `ze config import` stores the result as one new version.

```console
$ sudo systemctl stop ze.service
$ ze config cat ze.conf |
> ze config set - bus endpoint bgp-filter-irr internal bgp-filter-irr |
> ze config set - system irr server whois.radb.net |
> ze config set - system irr source-address auto |
> ze config set - system irr refresh-interval 3600 |
> ze config set - bgp peer customer-a session irr as-set AS-CUSTOMER |
> ze config set - bgp peer customer-a filter import filters bgp-filter-irr |
> ze config set - bgp peer customer-a filter import final accept |
> ze config import --yes --name ze.conf -
$ sudo systemctl start ze.service
```

The import replaces the stored `ze.conf` only because `--yes` confirms it; the previous version stays available to `ze config rollback`. Nothing here contacts the daemon, which is stopped anyway. Starting Ze loads the plugin; the `irr` plugin fetches the AS-SET in the background the first time and stores it. The peer starts once the list is stored, as [After a restart](#after-a-restart) describes. Replace `ze.conf`, `customer-a` and `AS-CUSTOMER` with the stored configuration key, peer name and AS-SET for your deployment.
<!-- source: internal/component/config/cli/editor_stdin.go -- openOfflineConfig, openStdinConfig -->
<!-- source: internal/component/config/cli/cmd_import.go -- cmdImportWithStorage -->

Run `ze config cat ze.conf` before and after these commands to review the stored changes. This offline workflow is separate from the live SSH workflow in the demonstration below.
<!-- source: internal/component/config/cli/cmd_import.go -- cmdImportWithStorage -->

## How Ze finds the AS-SET

Ze takes the first of these that exists:

| Order | AS-SET | `selected-by` in `show bgp irr` |
|-------|--------|---------------------------------|
| 1 | The peer's `session irr as-set` | `peer` |
| 2 | Its group's `session irr as-set` | `group` |
| 3 | The one PeeringDB registers for the remote ASN | `peeringdb` |
| 4 | None is registered: the prefixes registered to the AS itself, such as `AS65001` | `as-number` |

<!-- source: internal/component/bgp/plugins/filter_irr/policy.go -- irrSettings, irrPolicy -->
<!-- source: internal/component/bgp/plugins/filter_irr/rows.go -- selectedBy -->

Set `as-set` when you know the correct AS-SET. This is the most predictable production configuration.

PeeringDB can fail to answer. If Ze already found a set for that AS, the set and its last list stay in force. If it found none yet, Ze uses the prefixes registered to the AS itself, and `show bgp irr` says `selected-by: unconfirmed`. `ze show doctor` reports the failed question, and `ze_irr_refresh_outcomes_total` counts it as `discovery-failed`. Ze asks again every minute while the choice is unconfirmed, and the answer then replaces it. For a set PeeringDB named before, Ze asks again when the list is next due.
<!-- source: internal/plugins/irr/owner.go -- discoverASN, rediscoverBoundTo -->
<!-- source: internal/component/resolve/irr/store/pointer.go -- Binding -->

Tab completes the name. On the peer's `session irr as-set`, on the firewall's AS-SET leaves, and after `update irr as-set` and `clear irr as-set`, Ze offers every AS-SET the `irr` plugin knows: each name a consumer references and each name it has stored, in upper case, marked "AS-SET with a stored IRR dataset" or "AS-SET a consumer references, nothing stored yet". The suggestion refuses nothing, so an AS-SET nothing references yet stays valid: writing it is how you ask for it.
<!-- source: internal/plugins/irr/completion.go -- knownASSets -->
<!-- source: internal/plugins/irr/register_completion.go -- asSetHelp -->
<!-- source: internal/plugins/irr/register_commands.go -- completeASSetArgument -->

### Two sessions of one AS with two AS-SETs

A customer can have two sessions with you and register different prefixes for each. Name one AS-SET per peer. One group chain filters both:

```ze
system {
    irr {
        server whois.radb.net
        source-address auto
    }
}

bgp {
    router-id 192.0.2.1
    group customers {
        session {
            asn {
                local 65000
                remote 65001
            }
        }
        filter {
            import {
                filters [ bgp-filter-irr ];
                final accept;
            }
        }
        peer london {
            connection {
                remote { ip 198.51.100.2; }
                local { ip 198.51.100.1; }
            }
            session { irr { as-set AS-LON; } }
        }
        peer paris {
            connection {
                remote { ip 203.0.113.2; }
                local { ip 203.0.113.1; }
            }
            session { irr { as-set AS-PAR; } }
        }
    }
}
```

Peer `london` accepts the prefixes of AS-LON, and peer `paris` those of AS-PAR. Sessions of different AS numbers can also use one AS-SET: Ze fetches and stores it once.
<!-- source: internal/component/bgp/plugins/filter_irr/snapshot.go -- irrSnapshot, snapshotOf -->

### Name the AS-SET in the filter

A filter can name its AS-SET. The peer then needs no `session irr` block:

```ze
system {
    irr {
        server whois.radb.net
        source-address auto
    }
}

bgp {
    router-id 192.0.2.1
    peer customer-b {
        connection {
            remote { ip 198.51.100.6; }
            local { ip 198.51.100.1; }
        }
        session { asn { local 65000; remote 65002; } }
        filter {
            import {
                filters [ bgp-filter-irr:AS-CUSTOMER ];
                final accept;
            }
        }
    }
}
```

The name in the filter wins over the peer's `as-set`, its group's and PeeringDB. `show bgp irr` reports it as `selected-by: filter`.

| Name after `bgp-filter-irr:` | Meaning |
|------------------------------|---------|
| `AS-CUSTOMER` or `as-customer` | That AS-SET. Upper and lower case are the same name |
| `AS64500:AS-CUSTOMERS` | A hierarchical AS-SET. At least one part must start with `AS-` |
| `RIPE::AS-CUSTOMER` | The AS-SET as one registry holds it |
| `AS65001` | The prefixes registered to that AS itself |
| `default` | The same filter as `bgp-filter-irr` alone |

A commit and `ze config validate` refuse any other name, such as a bare AS number (`65001`), a variable (`$remote_as`) or `CUSTOMERS`. A router that starts with such a name leaves out the peer or group that holds it, and runs the others. If the chain of `bgp` itself holds it, Ze does not start. The filter runs on import only: in an export chain, every name is refused, and the fix is to delete the entry.
<!-- source: internal/component/resolve/irr/store/pointer.go -- ReferenceASSet, ReferenceASSetPattern -->
<!-- source: internal/component/bgp/plugins/filter_irr/reference.go -- refuseBadReferences -->
<!-- source: internal/component/bgp/config/external_filters.go -- wrongDirectionError -->

Filters add up from `bgp` to group to peer. If a session runs `bgp-filter-irr` from its group and `bgp-filter-irr:AS-CUSTOMER` of its own, a prefix passes only when both lists hold it.

Do not give a policy statement the name `bgp-filter-irr`. The chain would run the statement in place of the filter, while `show bgp irr` still lists the peer. If a statement already has that name, write `bgp-filter-irr:default` to run the session's IRR filter.

### Listen ranges

A dynamic group takes the same filter. Each member is filtered by its group's `as-set`, or by the set of the AS it connected with. This group names no `as-set`, so Ze asks PeeringDB for the set of each AS and needs `system peeringdb`:

```ze
system {
    irr {
        server whois.radb.net
        source-address auto
    }
    peeringdb {
        url https://www.peeringdb.com
        source-address auto
    }
}

bgp {
    router-id 192.0.2.1
    group members {
        connection {
            remote {
                ip dynamic
                connect false
                range 198.51.100.0/24
            }
            local {
                ip 198.51.100.1
                accept true
            }
        }
        session {
            asn { local 65000; }
            capability { route-refresh enable; }
        }
        filter {
            import {
                filters [ bgp-filter-irr ];
                final accept;
            }
        }
    }
}
```

Ze learns the AS of a member when it connects, so the list of that AS can be missing at first. The session of the member then comes up once the list is stored, and its first routes are judged by it. If the list takes longer than the member waits, the connection closes, and Ze keeps fetching the list for the member's next attempt.

Ze remembers at most 4096 members. Past that number, a new member whose AS has no list yet waits until a place is free. Ze logs a warning, and `ze show doctor` reports `doctor-bgp-irr-members-full`. A new member whose list Ze already has is filtered by it, and is only missing from `show bgp irr`. The place of a member with no session is free 10 minutes after the member last tried to connect. The routes Ze kept for it go with it. A peer you configure by its address takes no place.

Ze learns that a member left from the peers it shows to the filter. Do not narrow the `send > to` of `bus endpoint bgp-filter-irr`, or a group's `bus receive`, so that it hides the members: the filter then takes a hidden member for one that left, and its kept routes are not asked for again.

`show bgp irr` lists a member once the filter remembers it, under its name `dyn-<address>` and with the AS number it connected with. `| limit peer` and `show bgp irr check` take that name or the address:

```console
$ ze cli -c 'show bgp irr | limit peer 198.51.100.9 | no-more'
$ ze cli -c 'show bgp irr check dyn-198.51.100.9 203.0.113.0/24 | no-more'
```

When an address connects again with another AS number, its row changes to the new one once the member has sent a route.

A listen range with no member listed has no row. If its group or its filter names an AS-SET, `ze show doctor` reports a list that is missing or cannot be read, and names the range. `show irr` shows whether each AS-SET is stored.
<!-- source: internal/component/bgp/plugins/filter_irr/snapshot.go -- newSession, irrSnapshot -->
<!-- source: internal/component/bgp/plugins/filter_irr/rows.go -- sessionsLocked, sessionSelected -->
<!-- source: internal/component/bgp/plugins/filter_irr/doctor.go -- judgedListsLocked, membersFullFindings -->

### Take a peer out of IRR filtering

```ze-routing-session
session {
    irr {
        enabled false
    }
}
```

`bgp-filter-irr` then passes every route of that peer, and the rest of the chain decides. `show bgp irr` reports the peer as `opted-out`. The setting has no effect on a filter that names its AS-SET: `bgp-filter-irr:AS-CUSTOMER` still applies.
<!-- source: internal/component/bgp/plugins/filter_irr/policy.go -- irrSettings, irrPolicy -->

## Changing IRR settings on a running router

A commit that changes an AS-SET or a filter reference takes effect on the running sessions, with no session reset. It touches the sessions you changed and no other, also when another session has the same AS number.

The changed session never uses its old list for the new AS-SET. If the new set is stored, the filter enforces it at once. If not, the `irr` plugin fetches it right after the commit. Until it arrives, the filter rejects and keeps the routes the peer sends, then asks the peer for them again.

A route the session accepted before the commit stays until the peer sends it again, as after every change of an import policy. To have all of them judged now, ask the peer:

```console
$ ze cli -c 'request peer customer-a refresh ipv4/unicast'
```

If you delete the `as-set`, Ze finds the set as for a peer that never named one. It stores the answer of PeeringDB, so a restart uses the same set without asking. It asks PeeringDB again when the set is due for a refresh. `system irr` and `system peeringdb url` say where and when the `irr` plugin fetches ([command reference](../command-reference/index.md), "show, update and clear irr").
<!-- source: internal/component/bgp/plugins/filter_irr/config_tx.go -- newIRRConfigTx -->
<!-- source: pkg/plugin/sdk/config_tx.go -- ConfigTx.Apply -->
<!-- source: internal/component/bgp/plugins/filter_irr/state.go -- handleConfigure -->
<!-- source: internal/plugins/irr/irr.go -- clearResolverCache -->

### While a commit applies

The IRR filter and BGP apply one commit at slightly different moments. Until both have, and until both are back after a refused commit, `bgp-filter-irr` accepts a route only when the old and the new IRR settings both accept it. A commit that opts a peer out of IRR filtering and adds a stricter filter therefore opens no gap between the two.

There is one limit. An UPDATE can be waiting on a filter that runs in a separate process while the whole commit completes. The new IRR settings alone then judge it, so it can pass although neither configuration accepts it. At most one UPDATE for each session can do this, and only when one commit loosens the IRR settings and tightens the rest of the chain. To avoid it, commit the stricter chain first, then the IRR change.

## Verify before carrying traffic

After committing the configuration and establishing the BGP session, check the generated list:

```console
$ ze cli -c 'show bgp irr | no-more'
$ ze cli -c 'show bgp irr | prefixes | limit peer customer-a | no-more'
```

The output is in the CLI's default `text` format. Select another one with `| yaml`, `| json` or `| table`.

Use the peer's exact name or address with `| limit peer` and `show bgp irr check`.
If two peers are named `edge` and `EDGE`, each spelling selects its own peer.
Ze refuses `Edge` because it could mean either one. When only one name matches,
Ze accepts a change of case.

`show bgp irr` has one row for each AS number, filter, AS-SET and way that set was chosen. Peers that share all four share a row. For the `london` and `paris` peers above it has two rows:

| `peers` | `filter` | `as-set` | `selected-by` | `status` |
|---------|----------|----------|---------------|----------|
| `london` | `bgp-filter-irr` | `AS-LON` | `peer` | `ok` |
| `paris` | `bgp-filter-irr` | `AS-PAR` | `peer` | `ok` |

| Field | Value |
|-------|-------|
| `filter` | The filter as you write it in the chain. `none` when the peer sets an `as-set` and no chain names the filter |
| `selected-by` | `peer`, `group`, `peeringdb`, `as-number`, `unconfirmed` or `filter` ([How Ze finds the AS-SET](#how-ze-finds-the-as-set)). Absent for an opted-out peer |
| `status` | `ok`: the list is loaded. `pending`: no list yet, so the filter rejects every route. `error`: the stored list cannot be used, and the list read before it, if any, stays in force. `opted-out`: `session irr enabled false` |
| `reason` | Why the filter refuses nothing. Present on an `opted-out` row and on a `filter: none` row |
| `ipv4-count`, `ipv6-count` | The prefixes in the list |
| `server`, `generation`, `checked-at`, `refreshed-at` | Which stored copy is enforced, and how old it is |

<!-- source: internal/component/bgp/plugins/filter_irr/rows.go -- policyRow, policyRowsLocked, selectedBy, appendIRREntries -->

Confirm that the status is `ok`, the AS-SET is the one you expect, and the prefix counts are plausible. `| limit peer` takes the name or the address of a configured peer, or of a [listen-range member](#listen-ranges).

`show bgp irr | status` and `| summary` count what the `| limit` selects. `total-asns` counts the AS numbers and `total-policies` the rows. `ok`, `pending`, `error` and `opted-out` count the rows in each state, beside their prefix totals. The operations apply in the order you type them. A `| get` typed before the view selects what it describes, so `show bgp irr | get prefixes | status` answers the status of the prefix rows (their `count`). The view replaces the command's answer, so what follows it works on that answer: `show bgp irr | status | get ok` answers the number of rows whose list is `ok`, and a `| limit` typed after the view is refused with the line that types it first (`show bgp irr | limit peer <peer> | status`).
<!-- source: internal/component/bgp/plugins/filter_irr/command.go -- showIRRWithPipes, renderIRRViewInInstance, genericIRRView -->
<!-- source: internal/component/bgp/plugins/filter_irr/rows.go -- renderIRRStatusInInstance -->
<!-- source: internal/component/command/pipe_partition.go -- partitionPipeChainWith, lateOperationRefusal -->

Test both a registered and an unregistered route without changing policy:

```console
$ ze cli -c 'show bgp irr check customer-a 203.0.113.0/24 | no-more'
$ ze cli -c 'show bgp irr check customer-a 192.0.2.0/24 | no-more'
```

Each result is the answer of that peer's own filters: `accepted: true` with the `matched-entry`, or `accepted: false` with a `reason`. Both name the `filter`, the `as-set` and how it was `selected-by`.

| `reason` | Meaning |
|----------|---------|
| `not-in-list` | The list does not hold the prefix |
| `no-list-yet` | No list is stored for the AS-SET |
| `list-unreadable` | The stored list cannot be used, and no earlier one is loaded |
| `opted-out` | The prefix is accepted, because the peer is out of IRR filtering |

When several IRR filters apply to the peer, the prefix is accepted only if all of them accept it. The answer then describes the first one that refuses, or the first one when none does.
<!-- source: internal/component/bgp/plugins/filter_irr/rows.go -- showIRRCheck, checkPolicy -->

You can test a list before you enforce it. Set the peer's `as-set` and name no IRR filter. Ze fetches the list, the check answers from it, and no route is refused.

Use `show rib bgp | adj-rib-in` to confirm that only accepted routes entered the inbound RIB.

## Refresh and failure behavior

The `irr` plugin refreshes each stored list when `system irr refresh-interval` says it is due, counted from the last time the server answered. You can also fetch every set a consumer names, the set of one ASN, or one AS-SET at once; the filter enforces each stored list when the `irr` plugin announces it:

```console
$ ze cli -c 'update irr all'
$ ze cli -c 'update irr asn 65001'
$ ze cli -c 'update irr as-set AS-CUSTOMER'
```

A refresh that returns prefixes is stored by the `irr` plugin, and the filter replaces the list it enforces atomically when it reads the stored copy (see "After a restart" below). Three other outcomes keep the last known good list instead:

- The refresh failed: the server was unreachable, refused the query, or sent a truncated reply.
- The refresh returned more than 500000 prefixes in one family. The list is refused whole rather than cut, because a cut would keep the IPv4 half and lose IPv6; the error gives the IPv4 and IPv6 counts. Narrow the AS-SET.
<!-- source: internal/component/bgp/plugins/filter_irr/filter_irr.go -- prefixListFromIRR -->

- The refresh succeeded and returned no prefixes at all. Ze treats "I have nothing" the same as a failure, because an empty allow-list rejects every route the peer sends. A server that answers `D` (key not found), answers with no records, or reports an error can therefore not empty a live list.

The prefixes an empty answer left in place are still enforced. `show irr` and `show firewall irr` mark the set `stale` and say since when, so you can see that Ze enforces data nobody has confirmed. `ze show doctor` reports `doctor-irr-list-stale` with the AS-SET and that time, whether BGP, the firewall or both use the list. The finding goes once the server answers with prefixes again.
<!-- source: internal/plugins/irr/doctor.go -- staleFindings -->

The two address families are kept separately. Ze queries IPv4 and IPv6 with two commands, and a server that returns prefixes for one and nothing for the other keeps the last known good list of the family that returned nothing. The entry is marked `stale` and reports the age of the older list. This matters most for an interface binding, where the rules accept the registered prefixes of each family and drop the rest: a family whose list was emptied would have every packet dropped.

Removing prefixes is always deliberate. When an AS-SET is deregistered upstream for good, clear its cached data:

```console
$ ze cli -c 'clear irr as-set AS-CUSTOMER'
$ ze cli -c 'clear irr asn 65001'
```

The `irr` plugin removes the stored copy, and BGP and the firewall stop enforcing it on its notice; the answer names every consumer that still references it. A cleared set is not fetched again until `update irr` or a reference that newly names it. Firewall configuration that still references the name fails to verify until it is fetched again with `update irr as-set <name>` or `update irr asn <asn>`.

### After a restart

The prefix lists survive a restart. The `irr` plugin stores each list in Ze's state store. At startup the BGP filter reads those lists before it judges the first UPDATE. Ze sends no IRR or PeeringDB query at startup for a stored set. `show bgp irr` reports the same AS-SETs, counts, `generation` and `refreshed-at` as before the restart.

The filter waits up to half of `ze.plugin.stage.timeout` (2.5 seconds by default or when the stage timeout is disabled). If the store takes longer, Ze logs `doctor-bgp-irr-list-missing` and continues starting. Until the read finishes, the filter rejects announcements for sessions without a list and still accepts withdrawals. Run `ze show bgp irr` to check which lists have loaded.

A refresh happens only when `system irr refresh-interval` says it is due, counted from the last time the server answered (`show irr` gives the next refresh), or when you run `update irr all`, `update irr as-set <name>` or `update irr asn <asn>`. When the IRR server cannot be reached, the stored list stays enforced.

A configuration reload keeps the lists already enforced. Only a session whose AS-SET changed starts from no list, until the new set's stored list is read. A set that is not stored yet, on the first start or after a commit that names a new one, is fetched by the `irr` plugin at once. Until it arrives, `show bgp irr` reports `pending`, and a peer that has no session yet does not start: `show bgp peer` gives it the `state-reason` `filter-data-wait`, and `reason-detail` names the AS-SET, says what the IRR server did and gives the command that asks again. The peer starts by itself once the list is stored.

A session that is already up stays up. Its announced routes are rejected at once, with no wait, and they are kept for another evaluation; its withdrawals still apply. When the list arrives, the filter asks the peer for them again by ROUTE-REFRESH, as described in the next section, so the peer needs Route Refresh negotiated and the `refresh` permission. A peer without them keeps those routes rejected until it sends them again.

`clear irr as-set <name>` removes the stored list: the filter then rejects and holds that set's announcements, as for a set not stored yet, until `update irr as-set <name>` stores it again. A stored list the filter cannot read, for example one that failed its integrity check, is reported by `ze show doctor` under `doctor-bgp-irr-stored-copy-unreadable`, and the filter keeps the list it read before.

<!-- source: internal/component/bgp/plugins/filter_irr/state.go -- handleConfigure, apply -->
<!-- source: internal/component/bgp/plugins/filter_irr/stored.go -- storeReader -->

At first enrollment, do not place the session into service until `show bgp irr` reports `status: ok`. A peer without loaded prefix data has no list from which to make a useful allow decision.

### A rejected route is evaluated again when the list changes

A route rejected because its session had no list yet, or because the list did not hold it, is kept for another evaluation. The filter checks what it kept when a list arrives, when a refresh changes it, and when a commit gives the session another AS-SET. For each peer with a route that every IRR filter of its session now accepts, it sends a ROUTE-REFRESH for that family. The peer sends its routes again and the filter decides them against the new list. The filter itself never fetches: a fetch that failed is retried every minute by the `irr` plugin, and the list it then stores reaches the filter.

The ROUTE-REFRESH needs two things. Route Refresh must be negotiated with the peer: Ze advertises it only when the peer's `capability` block, or its group's, says `route-refresh enable`, and the peer must advertise it too. `bgp-filter-irr` registers `bgp:refresh` on the message bus by default, so no per-peer attachment is required unless a peer or endpoint `bus` block narrows delivery:

```ze-routing-capability
capability {
    route-refresh enable
}
```

If you write a custom `bus { receive { ... } }` override on a peer or group, ensure it still admits `bgp:refresh` from `/bus/endpoint/bgp-filter-irr` (a peer's `receive > from` or `receive > allow` replaces its group's). Without Route Refresh negotiated or bus permission, the route stays rejected until the peer sends it again, and the filter logs one warning for the peer that names the missing piece. The warning ends with the command that sets it, for the peer or, for a listen-range member, for its group. If your configuration has the setting already, the command shows the peer instead: check that the other router advertises Route Refresh, and the other `bus` blocks. When a configuration is applied, the filter also logs one warning for each IRR-filtered peer that lacks the permission, and one for each to which Ze does not advertise Route Refresh. If the ROUTE-REFRESH fails for another reason, for example a timeout, the filter asks again on its next pass. At most 100 000 rejected prefixes are kept; past that a rejected prefix is evaluated again only when its peer sends it again, and the filter logs one warning. A withdrawal, an accepted announcement and a session that goes down each drop what was kept for that route or peer.

An UPDATE that announces some routes the list authorizes and some it does not keeps the authorized ones and drops the rest, in the IPv4 NLRI field and in a multiprotocol block of IPv4 or IPv6 unicast, multicast or labeled unicast alike. An UPDATE that withdraws routes keeps its withdrawals even when the filter rejects every route it announces, and even before the session has a list. The exception is a rejected route in a multiprotocol block of another family, a FlowSpec rule for example, which Ze cannot remove from the UPDATE: that UPDATE is rejected whole, its authorized routes and its withdrawals included. The filter then asks the peer for the authorized routes again every minute, and the peer answers with the same UPDATE, so those routes stay rejected until the peer stops announcing the refused one.

<!-- source: internal/component/bgp/plugins/filter_irr/readmit.go -- readmitter, heldPrefixMax, readmitInterval -->

<!-- source: internal/component/resolve/irr/store/store.go -- atomic refresh, last-known-good, and the firewall plugin's persistence -->
<!-- source: internal/component/resolve/irr/client.go -- RPSL reply classification (parseReply) -->
<!-- source: internal/component/firewall/plugins/irr/command.go -- firewall show and clear commands -->

## Local demonstration

The demonstration starts Ze with a customer peer but no IRR policy. It loads the server, AS-SET and import filter sections into one SSH candidate, compares them, then commits. The IRR service is a deterministic local test server, not a public registry. Its `AS-TEST` object contains `10.0.0.0/24` but not `192.168.0.0/24`.
<!-- source: demos/terminal/topics/irr/configure.tape -- sectioned live configuration -->
<!-- source: internal/test/mock/irr/irr.go -- irrResponses -->

The customer announces both routes and two control prefixes. The check commands explain decisions; they do not prove an UPDATE arrived. Before each reannouncement, the lab waits for the previous customer session to depart and its Adj-RIB-In to clear. It puts the current policy's accepted control last in the fixture's actual send order: `10.0.1.0/24` for `AS-TEST`, or `192.0.2.0/24` for `AS-V4ONLY`. Seeing that control in Adj-RIB-In proves the earlier announcements were processed. The outside prefix and the other policy's control must be absent.

The failure changes the peer to `AS-V4ONLY`, which lacks the customer prefix. After the new session's final control arrives, `10.0.0.0/24` must be absent. The repair restores `AS-TEST` through SSH, refreshes it with `update irr as-set AS-TEST`, then announces again and checks the customer route and its final control. Customer establishment has a separate deadline covering Ze's existing maximum 60-second reconnect backoff plus handshake time; policy convergence still uses its shorter bound.

Last, the other session of AS 65001, `transit`, gets `filters [ bgp-filter-irr:AS-TEST ]` and no `as-set`. `show bgp irr` reports its set as `selected-by: filter`, and the customer's own policy does not change. Ze stays running throughout.
<!-- source: demos/terminal/topics/irr/show.tape -- failure, diagnosis, live repair and the named set -->
<!-- source: internal/le/site/terminaldemo/scenarios_routing.go -- checkTopicIRR, requireIRRState, requireIRRNamedSet -->
<!-- source: internal/le/site/terminaldemo/validate_policy_evidence.go -- orderIRRAnnouncements, requireIRRCustomerCleared, awaitIRRCustomer, requireIRRRoutes -->
### Demo: Choose which customer routes to accept

An Internet Routing Registry (IRR) lists the address blocks a network announces. We’ll use those records to build a filter, then find out why a customer route disappears when we choose the wrong group.

[Download the asciicast recording](../../../../assets/demos/irr-filter.cast?v=529ebfec6b) · [Plain-text transcript](../../../../assets/demos/irr-filter.txt?v=c619ce642f)

Recorded with Ze dev-26.51.60 in a Linux namespace lab using Ze recorder. Duration: 6 minutes 55 seconds.

```console
Live IRR filtering

01  The network topology
Ze (AS 65000) receives routes from the customer (AS 65001).
Its Internet Routing Registry (IRR) server is a local test fixture.

02  The starting configuration
Lab setup imports demos/terminal/showcase-lab/ze.conf before Ze starts.
The customer is configured and will announce routes after the commit.
$ grep -A 15 'peer customer' demos/terminal/showcase-lab/ze.conf
$ ze cli -c 'show bgp irr | yaml | no-more'

03  Connect to the registry
Review each pending change in the same SSH session.
$ sshpass -e ssh ze-demo
ze> configure
ze# load file absolute merge topics/irr/1-server.conf
ze# show | compare

04  Choose the customer’s AS-SET
This session names AS-TEST. Without a name, Ze takes the AS-SET of the peer's
group, else the one PeeringDB registers for the customer's AS number.
ze# load file absolute merge topics/irr/2-as-set.conf
ze# show | compare

05  Apply the import filter
bgp-filter-irr gives each session the prefix list of its own AS-SET.
ze# load file absolute merge topics/irr/3-import.conf
ze# show | compare
ze# commit now
ze# exit
ze> exit

06  Check which routes passed
The customer announces both disputed routes and two controls. Inspect show bgp
irr, show bgp irr | prefixes | limit peer customer and show bgp irr check customer for each prefix.
Adj-RIB-In must contain 10.0.0.0/24 and the final accepted 10.0.1.0/24 control,
but omit both 192.168.0.0/24 and the wrong-set 192.0.2.0/24 control.

$ ze cli -c 'show bgp irr | yaml | no-more'
$ ze cli -c 'show bgp irr | prefixes | limit peer customer | yaml | no-more'
$ ze cli -c 'show bgp irr check customer 10.0.0.0/24 | yaml | no-more'
$ ze cli -c 'show bgp irr check customer 192.168.0.0/24 | yaml | no-more'
$ ze cli -c 'show rib bgp | adj-rib-in | limit peer customer | no-more'

07  Introduce a mistake
Load 4-wrong-as-set.conf in the SSH editor and commit. The local AS-V4ONLY
object is valid, but its 192.0.2.0/24 prefix does not authorize this customer.
Before reannouncing, wait for the old session and its routes to clear. The new
fixture sends AS-V4ONLY's accepted 192.0.2.0/24 control last. Only after that
control arrives can the absence of both 10.0 routes prove refusal, not delay.

$ sshpass -e ssh ze-demo
ze> configure
ze# load file absolute merge topics/irr/4-wrong-as-set.conf
ze# show | compare
ze# commit now
ze# exit
ze> exit

08  Trace the missing route
$ ze cli -c 'show bgp irr check customer 10.0.0.0/24 | yaml | no-more'
$ ze cli -c 'show bgp irr | prefixes | limit peer customer | yaml | no-more'
$ ze cli -c 'show rib bgp | adj-rib-in | limit peer customer | no-more'

09  Restore service
Load 2-as-set.conf again and commit the repair. Run update irr as-set
AS-TEST, then ze-demo run showcase-lab control customer reannounce. Inspect
the accepted decision, 10.0.0.0/24 and its final 10.0.1.0/24 control again.
The wrong-set control and outside route must be absent. Ze stays running.

$ sshpass -e ssh ze-demo
ze> configure
ze# load file absolute merge topics/irr/2-as-set.conf
ze# show | compare
ze# commit now
ze# exit
ze> exit
$ ze cli -c 'update irr as-set AS-TEST | yaml | no-more'
$ ze-demo run showcase-lab control customer reannounce
$ ze cli -c 'show bgp irr check customer 10.0.0.0/24 | yaml | no-more'
$ ze cli -c 'show rib bgp | adj-rib-in | limit peer customer | no-more'

10  Name an AS-SET in the filter
The transit peer, also in AS 65001, sets no session AS-SET. Attach
bgp-filter-irr:AS-TEST directly to its import filters, compare and commit,
then confirm selected-by: filter on transit while the customer stays untouched.

$ sshpass -e ssh ze-demo
ze> configure
ze# load file absolute merge topics/irr/5-named-set.conf
ze# show | compare
ze# commit now
ze# exit
ze> exit
$ ze cli -c 'show bgp irr | limit peer transit | yaml | no-more'

Review
Ze accepted 10.0.0.0/24 and kept 192.168.0.0/24 out after repairing the
customer's session AS-SET without restarting Ze, and transit enforced
bgp-filter-irr:AS-TEST directly from its import filter.
```


## Troubleshooting

| Symptom | Check | Resolution |
|---------|-------|------------|
| `show bgp irr` has no row for the peer | The import filters of the peer, its group and `bgp` | Add `filter { import { filters [ bgp-filter-irr ]; final accept; } }` at one of them. |
| A row says `filter: none` | `reason` in the row | The list is fetched and refuses nothing. Add `bgp-filter-irr` to the peer's import filters. |
| A commit refuses the name after `bgp-filter-irr:` | [The names a filter takes](#name-the-as-set-in-the-filter) | Write `bgp-filter-irr` alone for the session's own AS-SET, or `bgp-filter-irr:AS-CUSTOMER` for one you name. |
| A peer stays down with `state-reason` `filter-data-wait` | `reason-detail` in `show bgp peer` | No list is stored for the AS-SET it names. Permit outbound TCP to the `system irr server`, then run the command it gives, such as `update irr as-set <name>`. To start the peer with no IRR filtering, set `session irr enabled false`. |
| Status stays `pending` | IRR connectivity | Permit outbound TCP to the `system irr server` and run `update irr as-set <name>`. |
| Status is `error` | `error` field in `show bgp irr` | Correct the AS-SET or server, then refresh. The last known good list remains active. |
| `selected-by` is `unconfirmed` | `ze show doctor` | PeeringDB did not answer. Permit outbound HTTPS to the `system peeringdb url`, or set the peer's `as-set`. |
| Status is `stale`, or `ze show doctor` reports `doctor-irr-list-stale` | `stale-since` in `show irr`, and `data-age-seconds` in `show firewall irr` | The last refresh returned no prefixes. Confirm the AS-SET still exists and the server is reachable, then refresh. The previous prefixes stay enforced meanwhile. |
| Status is `oversized`, and the rules naming the entry filter nothing | `ipv4-count` and `ipv6-count` in `show firewall irr` | One family holds more than the 500000 prefixes a firewall set takes. Ze programs none of the list, because a set holding part of it drops traffic an `accept` rule was written to pass. Narrow the AS-SET to the members you filter on, or run `clear irr as-set <name>`. |
| An AS-SET no longer exists and its prefixes are still enforced | `show irr`, `show firewall irr` | Run `clear irr as-set <name>`. An empty answer never removes prefixes, so removal is an operator action. |
| The wrong AS-SET is selected | `as-set` and `selected-by` in `show bgp irr` | Set the expected `as-set` under the peer's `session irr`. |
| A valid customer route is rejected | `reason` in `show bgp irr check <peer-name> <prefix>` | `not-in-list`: confirm the exact prefix is registered in the AS-SET shown, then refresh the list. `no-list-yet`: see `pending` above. |
| A route stays after its AS-SET changed | `show bgp irr check <peer-name> <prefix>` | The peer has not sent it again. Run `request peer <peer-name> refresh <family>`. |
| An unregistered route appears in Adj-RIB-In | The peer's row in `show bgp irr` | `filter` must not be `none` and `status` must not be `opted-out`. |


## Related tasks

- [BGP policy](https://ze-software.net/release/master/guides/bgp-policy/) — Control which routes a peer sends and accepts.
- [Check policy results](https://ze-software.net/release/master/guides/bgp-policy/#verify-policy) — Inspect accepted and advertised routes.
- [Validate origins](https://ze-software.net/release/master/guides/rpki/) — Choose how to handle an invalid route.


## Feature overview

- [IRR Route Filtering](https://ze-software.net/release/master/features/#feature-irr-filtering) — Build BGP import filters from the networks a peer registers.


## Implementation evidence

- [IRR BGP Import Filtering](https://ze-software.net/release/master/reference/feature-status/#feature-irr-bgp-import-filtering) — Check support, known limits and tests.


## Browse

- [All guides](https://ze-software.net/release/master/guides/)
