# Service Source Access Lists

Every client-facing service Ze runs accepts two optional leaf-lists in its
configuration container: `allow-from` and `deny-from`. Both lists take bare
host addresses, canonical CIDR prefixes, `@group` references to named
`policy address-group` entries, or the lone keyword `none`.

For the 17 services whose sockets Ze binds directly, enforcement runs in
process on each accepted TCP connection or received UDP datagram, with no
firewall rules programmed in the kernel. For WireGuard, whose UDP socket is
held by the kernel or VPP, the `firewall-wireguard` plugin adds the same two
leaves to `interface wireguard <name>` and lowers them into one reserved
firewall table (`ze_wireguard_source_access`).
<!-- source: internal/component/policy/yang/ze-policy-conf.yang -- source-access, address-member -->
<!-- source: internal/core/sourceaccess/policy.go -- Build, Members -->
<!-- source: internal/component/firewall/plugins/wireguard/table.go -- tableName, buildTables -->

## Quick Examples

### Restrict SSH and Prometheus to a Shared NOC Group

Define the range once under `policy address-group`, then reference it from
multiple services and exclude a single host:

```ze
policy {
    address-group noc {
        cidr [ 198.51.100.0/24 2001:db8:100::/48 ];
    }
}
environment {
    ssh {
        enabled true;
        allow-from [ @noc 192.0.2.0/24 ];
        deny-from [ 192.0.2.66 ];
        server main { ip 0.0.0.0; port 22; }
    }
}
telemetry {
    prometheus {
        enabled true;
        allow-from [ @noc ];
        server main { ip 192.0.2.1; port 9273; }
    }
}
```
<!-- source: internal/component/ssh/yang/ze-ssh-conf.yang -- uses policy:source-access -->
<!-- source: internal/component/telemetry/exporter/yang/ze-telemetry-conf.yang -- uses policy:source-access -->

Connections to SSH from `198.51.100.7` or `192.0.2.10` receive the SSH banner
and proceed to authentication. Connections from `192.0.2.66` (denied) or
`203.0.113.5` (not allowed) are closed at `Accept` before any banner byte is
sent.

### Restrict the LAN DNS Resolver Except for One Host

```ze
policy {
    address-group lan {
        cidr [ 192.0.2.0/24 2001:db8:1::/64 ];
    }
}
service {
    dns-resolver {
        enabled true;
        listener lan { ip 192.0.2.1; }
        allow-from [ @lan ];
        deny-from [ 192.0.2.9 ];
        forward {
            server 198.51.100.53 { source-address auto; }
        }
    }
}
```
<!-- source: internal/plugins/dnsresolver/yang/ze-dns-resolver-conf.yang -- uses policy:source-access -->

A query from `192.0.2.8` resolves normally. A query from `192.0.2.9` or
`198.51.100.9` receives `RCODE REFUSED` before cache lookup or upstream
forwarding. The required `source-address` of the upstream server is the address
Ze sends its own queries from, and `auto` lets the operating system choose it.

### Restrict WireGuard Handshakes Without Writing a Firewall Table

```ze-security-wireguard
policy {
    address-group noc {
        cidr [ 198.51.100.0/24 2001:db8:100::/48 ];
    }
}
interface {
    backend kernel;
    wireguard wg0 {
        listen-port 51820;
        private-key "<base64-key>";
        allow-from [ @noc 192.0.2.0/24 ];
        deny-from [ 192.0.2.66 ];
    }
}
```
<!-- source: internal/component/firewall/plugins/wireguard/yang/ze-firewall-wireguard-conf.yang -- uses policy:source-access -->

## Covered Services

All 18 client-facing services share the same `policy:source-access` grouping,
validation rules, and matching semantics. Routing protocols (BGP, OSPF, IS-IS,
LDP, BFD, RSVP-TE), DHCP server, and the NTP client are outside this mechanism.

| Service | Config path | Enforcement point | Answer to a refused source | Special rules |
|---------|-------------|-------------------|----------------------------|---------------|
| SSH | `environment ssh` | TCP `Accept` | Connection closed before banner | Commit lockout guard applies |
| Web UI | `environment web` | TCP `Accept`, before TLS | Connection closed | Commit lockout guard applies |
| REST API | `environment api-server rest` | TCP `Accept` | Connection closed | Commit lockout guard applies |
| gRPC API | `environment api-server grpc` | TCP `Accept` | Connection closed | Commit lockout guard applies |
| gNMI | `environment gnmi` | TCP `Accept` | Connection closed | Commit lockout guard applies |
| MCP | `environment mcp` | TCP `Accept` | Connection closed | Commit lockout guard applies |
| Looking glass | `environment looking-glass` | TCP `Accept`, before TLS | Connection closed | — |
| Prometheus exporter | `telemetry prometheus` | TCP `Accept` | Connection closed | — |
| Plugin hub | `bus hub` | TCP `Accept`, before TLS | Connection closed | Ze's own forked plugins on `127.0.0.1/32`, `::1/128`, and the bound host address are always admitted |
| BMP collector | `environment bmp` | TCP `Accept` | Connection closed | — |
| Image server | `service image-server` | TCP `Accept` | Connection closed | — |
| DNS resolver | `service dns-resolver` | Per query (UDP/TCP), before cache | `RCODE REFUSED` | Enabled resolver requires at least one allowed address before `deny-from` applies |
| AS112 | `service as112` | Per query (UDP/TCP/DoT/DoH) | Silent drop (HTTP `403` on DoH) | Loopback and the node's own four anycast addresses are always admitted for `request as112 healthcheck` |
| GeoDNS | `service geodns` | Per query (UDP/TCP) | `RCODE REFUSED` | — |
| L2TP | `environment l2tp` | Per datagram on listening UDP socket | Silent drop | Applies to tunnel-opening packets; established tunnels use connected kernel sockets |
| TFTP server | `service tftp-server` | Per request (UDP port 69) | TFTP `ERROR 2` (Access violation) | — |
| RADIUS CoA / DM | `l2tp auth radius` | Per datagram on `coa-port` | Silent discard (RFC 5176 Section 6.1) | Narrows configured RADIUS servers only; never widens trust to an unconfigured source |
| WireGuard | `interface wireguard <name>` | Reserved firewall table `ze_wireguard_source_access` | Packet dropped and counted in firewall | Requires explicit nonzero `listen-port` and a matching firewall data plane |
<!-- source: internal/core/sourceaccess/listener.go -- Listener.Accept -->
<!-- source: internal/component/plugin/ipc/source_access.go -- forkedPluginSources -->
<!-- source: internal/plugins/as112/source_access.go -- as112AlwaysAdmitted -->
<!-- source: internal/plugins/as112/server.go -- answerQuery -->
<!-- source: internal/plugins/dnsresolver/source_access.go -- requireAddress -->
<!-- source: internal/component/l2tp/plugins/authradius/coa.go -- newCoAListener -->
<!-- source: internal/component/firewall/plugins/wireguard/table.go -- buildTables -->

## Matching Semantics

Ze compiles `allow-from` and `deny-from` into a per-family prefix trie when a
configuration is verified and swaps the immutable policy atomically on apply:

1. **Dual-stack unmapping and network instances:** IPv4-mapped IPv6 peer addresses (`::ffff:a.b.c.d`)
   on a dual-stack `::` listener are unmapped to IPv4 before lookup. Address
   families never cross: an IPv6 prefix never matches an IPv4 source and vice
   versa. The service's `allow-from` and `deny-from` lists apply to every
   listener of that service across all network instances (the default instance
   and any named VRF).
2. **Always-admitted sets and mandatory base filters:** Service-specific
   always-admitted prefixes (AS112 on-box healthcheck addresses and the plugin
   hub's forked-plugin loopback addresses) are admitted first. For RADIUS CoA,
   the operator lists are intersected with the configured RADIUS server
   addresses so an operator list can narrow CoA sources but never widen them.
3. **Longest prefix wins:** Across both `allow-from` and `deny-from`, the most
   specific prefix covering the source IP decides the outcome. A host in
   `allow-from` inside a denied `/24` is admitted; a host in `deny-from` inside
   an allowed `/24` is refused.
4. **Deny wins ties:** When the exact same prefix appears in both `allow-from`
   and `deny-from`, `deny-from` wins regardless of list order.
5. **No match:** If no prefix in either list matches the source, the source is
   admitted only when `allow-from` was not written. When `allow-from` is
   written (including `allow-from [ none ]` or an inverted group that covers
   nothing), any unmatched source is refused with reason `not-allowed`.
6. **Inverted groups and `/0`:** An inverted `policy address-group` expands
   into the complementary prefixes of each address family present in the group.
   If an inverted group covers `/0`, it yields an empty complement; a written
   `allow-from` resolving to no prefixes remains a written list and admits
   nobody rather than reverting to open access.
7. **Unreadable source:** When lists are active, an invalid or unreadable peer
   address fails closed (`not-allowed`).
<!-- source: internal/core/sourceaccess/policy.go -- Build, Compose, checkLists.lookup -->
<!-- source: internal/core/policygroup/complement.go -- complement -->

## Member Syntax, Groups, and `none`

- **Hosts and prefixes:** Write a bare host (`192.0.2.7`, `2001:db8::1`) or a
  canonical network prefix (`192.0.2.0/24`). Prefixes with host bits set (such
  as `192.0.2.9/24`) are refused at validation with the exact replacement
  command.
- **Static groups only:** A member starting with `@` names a
  `policy address-group` whose entries come from `cidr`. Service source access
  lists read committed configuration only; referencing a group fed by a live
  `dns` or `url` source is refused at validation.
- **Defined empty groups:** An empty group (`policy { address-group standby { } }`)
  may stand beside real members (`deny-from [ @standby 203.0.113.0/24 ]`) as a
  placeholder that takes effect as soon as members are added to `standby`. A
  list whose only members are empty groups is refused.
- **Explicit `none`:** Write `none` alone to mean nobody: `allow-from [ none ]`
  admits nobody (except a service's always-admitted set), and
  `deny-from [ none ]` denies nobody. `none` cannot appear beside other
  members. A group holding `cidr [ none ]` (such as `@quarantine`) may appear
  alone or beside real members, where it contributes no addresses.
- **Deletion protection:** Ze refuses deleting a `policy address-group` while
  any service's `allow-from` or `deny-from` still references it.
<!-- source: internal/core/policygroup/member.go -- Classify, HostBitsError -->
<!-- source: internal/core/policygroup/refusal.go -- OnlyEmptyError, NoneBesideMembersError, UnknownGroupError -->
<!-- source: internal/component/policy/address_group.go -- addressGroupReference -->

## Live Reload and Environment-Started Listeners

- **No rebind on list or group edits:** Committing a change to `allow-from`,
  `deny-from`, or a referenced `policy address-group` swaps the policy
  atomically on every affected running listener. Sockets are not rebound and
  already-established TCP connections or L2TP tunnels remain up.
- **Forked plugins:** The DNS, TFTP, image-server, BMP, and RADIUS plugins
  declare `ConfigReads` on `policy`, so `policy` commits are delivered over the
  plugin protocol identically whether a plugin runs internal or forked.
- **Environment-started listeners:** When a management listener (such as web,
  REST, gRPC, or MCP) is started via an environment variable or flag even with
  `enabled` unset in its config block, Ze still loads and enforces `allow-from`
  and `deny-from` from that block.
<!-- source: internal/core/sourceaccess/listener.go -- Listener.SetPolicy -->
<!-- source: cmd/ze/hub/listener_migrate.go -- stageSourceAccessForMigration, applySourceAccess, installSourceAccessPoliciesMode -->

## Commit Lockout Guard

Before publishing or persisting a candidate configuration, Ze checks the
committing session's trusted transport surface and peer address against the
resolved candidate policy for that surface (including edits made only under
`policy address-group`):

- **Plain commit refused on source-list lockout:** If a plain `commit` over
  SSH, web, REST, gRPC, gNMI, or MCP would refuse the committing session's own
  address on that surface, Ze refuses the commit with the exact command to keep
  the address admitted or to use a confirmed commit.
- **Plain commit refused on own-listener removal or move:** If a plain `commit`
  over SSH, web, REST, gRPC, or MCP deletes the `server` entry that accepted
  the session, moves it to another address or network instance, or sets
  `enabled false` so no remaining listener accepts the session's address in its
  network instance, Ze refuses the commit, names where the service would answer
  after the change, and requires `commit confirmed` (or, for non-confirmable
  surfaces when neither SSH nor web remains listening, adding a keeping
  listener first or using the local console). Port-only changes are allowed.
- **Confirmed commit allowed:** Running `commit confirmed <seconds>` on a
  confirm-capable surface (SSH or web) applies the change with automatic
  rollback so you can test reachability safely before confirming. Because
  established sessions stay up across the swap, you can still confirm or run
  `commit abort` on the active session.
- **Missing identity fails closed:** Only a positively verified local console
  is exempt. If a remote commit path lacks a valid peer address or surface
  identity and changes management source access, Ze refuses a plain commit and
  requires a confirmed commit from SSH or web.
- **Reload is not judged:** The guard judges a commit. A reload by signal and
  `request reload` apply the config file with no check of your session.
<!-- source: internal/core/sourceaccess/commit_guard.go -- CheckCommitLockout, RemoteCommitOrigin, LocalCommitOrigin -->
<!-- source: internal/core/sourceaccess/commit_instance.go -- WithNetworkInstance, AddrNetworkInstance, HTTPNetworkInstance -->
<!-- source: cmd/ze/hub/listener_lockout.go -- judgeSessionListenerCommit -->

## Startup Behavior When a List Cannot Be Built

Commit and `ze config validate` refuse invalid lists before saving. If a
configuration file edited outside a commit contains an unresolvable list at
startup (an unknown `@group`, host bits set, malformed text, only empty groups,
or a DNS resolver whose `allow-from` resolves to nobody):

- **Socket services stay down individually:** `LoadConfigForStart` removes the
  registered service block (or named children block for `bus hub` and
  `l2tp auth radius`) from the in-memory tree so the daemon and all other
  services start normally. The dropped service never comes up on an
  approximation of its config, even if an environment variable or flag asks for
  it. Ze logs an error and reports a runtime `ze doctor` finding under
  `doctor-service-not-started` naming the exact cause and fix. The file on disk
  is left untouched.
- **Children blocks preserve sibling services:** A failed list under
  `l2tp auth radius` drops only `coa-port`, `coa-require-message-authenticator`,
  and the two lists while keeping L2TP and RADIUS authentication running. A
  failed list under `bus hub` drops only the configured `server` listeners and
  the two lists while keeping `client` config sync and the auto-generated local
  transport for Ze's own forked plugins running.
- **WireGuard refuses startup:** Because WireGuard source access lists are
  firewall configuration on an essential interface, an invalid WireGuard list
  or a data-plane mismatch refuses `ze start` outright rather than bringing the
  WireGuard port up unfiltered.
<!-- source: internal/component/config/service_blocks.go -- RegisterServiceBlock, RegisterServiceChildren, excludeInvalidServiceBlocks -->
<!-- source: cmd/ze/hub/service_not_started.go -- reportServiceNotStarted, checkServicesNotStarted -->
<!-- source: internal/component/firewall/plugins/wireguard/register.go -- init -->

## WireGuard Source Access Through the Firewall

When the `firewall-wireguard` plugin is linked, every `interface wireguard <name>`
entry gains `allow-from` and `deny-from`:

- **Explicit port required:** Setting either list requires an explicit nonzero
  `listen-port` (`1..65535`) so the firewall terms can match the exact UDP port.
- **Reserved table `ze_wireguard_source_access`:** Ze resolves overlapping
  prefixes into disjoint winning allow and deny regions per address family and
  lowers them into one reserved `inet` input-hook table (`policy accept`) with
  three term roles per interface on UDP `listen-port`: counted drop for denied
  sets (`wg_<name>_deny_v4`/`_v6`), accept for allowed sets
  (`wg_<name>_allow_v4`/`_v6`), and counted default drop (`wg_<name>_default_drop`)
  whenever `allow-from` is written. Terms carry no connection-state match, so a
  newly denied peer is dropped even with an existing tracked flow.
- **Inspect and withdraw:** Run
  `show firewall ruleset | limit name wireguard_source_access` to inspect the
  generated sets, terms, and drop counters. Removing the last list from all
  WireGuard interfaces withdraws the table cleanly.
- **Data-plane compatibility:** Mixing `interface backend vpp` with
  `firewall backend kernel` (explicit or default) when any WireGuard interface
  carries a list is refused at commit, reload, `ze config validate`, and
  `ze start`.
- **Inside the daemon only:** The lists are enforced by the daemon's own
  firewall tables, so `firewall-wireguard` runs as an `internal` endpoint only.
  `ze plugin firewall-wireguard`, typed or run by an `external` block, exits 1
  and prints the `internal` endpoint to write.
- **Health check:** `ze doctor` runs `wireguard-source-access-table` and
  reports `doctor-wireguard-access-missing` if a configured WireGuard list is
  missing its table, chain, term, or set in the kernel.
<!-- source: internal/component/firewall/plugins/wireguard/table.go -- buildTables, parseListenPort, checkRegionLimits -->
<!-- source: internal/component/firewall/plugins/wireguard/register_tables.go -- init -->
<!-- source: internal/component/firewall/plugins/wireguard/register.go -- init, RunsInProcessOnly with no CLIHandler -->
<!-- source: internal/component/firewall/plugins/wireguard/doctor.go -- checkWireguardAccessTable, doctorWireguardAccessMissingCode -->

## Caveats and Security Boundaries

- **Not a replacement for authentication or TLS:** Source access lists are an
  additional transport gate. They never relax the management exposure guard: a
  non-loopback management listener still requires authentication and TLS where
  mandated. See [Authentication](../authentication/index.md#remote-management-listener-guard).
- **UDP source addresses can be forged:** For UDP services (DNS, L2TP, TFTP,
  RADIUS CoA, WireGuard), a source IP check narrows which sources receive
  answers but does not authenticate the sender.
- **Reverse proxies and NAT:** The check reads the TCP or UDP socket peer
  address only and never inspects `X-Forwarded-For` or `Forwarded` headers.
  Behind a reverse proxy or NAT gateway, every client appears with the proxy's
  or gateway's address.
- **Roaming WireGuard peers:** Adding `allow-from` to a WireGuard interface
  pins peers to those source prefixes; roaming peers whose external address
  changes will be dropped unless their new address is admitted.
- **Monitoring:** Socket service refusals are exported per service as
  `ze_<service>_source_refused_total{reason="denied"|"not-allowed"}` and never
  logged above debug level per packet. See [Monitoring](../monitoring/index.md#service-source-access-refusal-metrics).
- **Connection limits:** Each listener of the web interface, REST, gRPC, gNMI, MCP,
  SSH, the looking glass, the metrics exporter, the image server and the BMP
  receiver holds at most 4096 connections, and at most 256 from one source. A source
  is one IPv4 address or one IPv6 /64. Loopback has no limit of its own, so a
  reverse proxy on the router can carry every client. A connection past a limit is
  closed at once and counted with `reason="full"` or `reason="per-source"`.
  <!-- source: internal/core/sourceaccess/limit.go -- connectionsMax, connectionsPerSourceMax -->
<!-- source: internal/core/network/exposure.go -- Exposure.Plan -->
<!-- source: internal/core/sourceaccess/policy.go -- Counters.Admit -->


## Related tasks

- [Group addresses](https://ze-software.net/release/master/guides/configuration-model/#address-groups) — Reuse named sets of addresses in policy.
- [Bind a listener](https://ze-software.net/release/master/guides/configuration-model/#named-listeners) — Choose the addresses and ports Ze listens on.
- [Check listener exposure](https://ze-software.net/release/master/guides/authentication/#remote-management-listener-guard) — Find out why Ze refused to start a listener.


## Feature overview

- [Service Access Lists](https://ze-software.net/release/master/features/#feature-source-access) — Restrict which clients can connect to router services.


## Implementation evidence

- [Service Source Access Lists](https://ze-software.net/release/master/reference/feature-status/#feature-service-source-access-lists) — Check support, known limits and tests.


## Browse

- [All guides](https://ze-software.net/release/master/guides/)
