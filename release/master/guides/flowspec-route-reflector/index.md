# FlowSpec route reflector

Use this when you want one Ze node to receive FlowSpec routes from mitigation systems or edge routers and reflect them to iBGP clients.

The example is a single AS with one Ze route reflector, one upstream FlowSpec receiver, and two edge clients. It enables the `bgp-rr` runtime plugin, negotiates `ipv4/flow`, marks the edge peers as route-reflector clients, and binds the peers to the reflector plugin.

<!-- source: internal/component/bgp/plugins/rr/register.go -- bgp-rr plugin name and dependency -->
<!-- source: internal/component/bgp/plugins/rr/rr.go -- subscriptions and forwarding behavior -->
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- route-reflector-client, cluster-id, next-hop, family -->
<!-- source: internal/component/config/loader.go -- plugin internal use syntax -->
<!-- source: internal/component/bgp/config/plugins.go -- peer process binding validation -->

## 1. Start from an installed Ze node

Follow [Build and install Ze on Ubuntu](../ubuntu-build-install/index.md) through the systemd step. Keep the same active file name, `edge-01.conf`, or replace it in the commands below.

This page uses these addresses:

| Node | Role | IP | AS |
| --- | --- | --- | --- |
| `fs-rr` | Ze FlowSpec route reflector | `10.0.0.1` | `65000` |
| `mitigation-upstream` | upstream or mitigation controller | `10.0.0.2` | `65000` |
| `edge-a` | Ze or router client | `10.0.0.11` | `65000` |
| `edge-b` | Ze or router client | `10.0.0.12` | `65000` |

## 2. Update the active stored config

Keep the active configuration in the `database/` store. The commands below read the current active config, normalize it to set format, append the route-reflector settings, render the import file, validate the result, import it back into the store, and reload the daemon. They do not create `/etc/ze/edge-01.conf`.

```ze-shell
set -euo pipefail

umask 077
CONFIG_SET="$(mktemp)"
CONFIG_IMPORT="$(mktemp)"
trap 'rm -f "$CONFIG_SET" "$CONFIG_IMPORT"' EXIT

sudo /usr/local/bin/ze config cat edge-01.conf | /usr/local/bin/ze config migrate -o "$CONFIG_SET" -

cat >>"$CONFIG_SET" <<'EOF'
set bus endpoint bgp-rr internal bgp-rr

set bgp router-id 10.0.0.1
set bgp session asn local 65000

set bgp peer mitigation-upstream description "Upstream mitigation controller"
set bgp peer mitigation-upstream connection remote ip 10.0.0.2
set bgp peer mitigation-upstream connection local ip 10.0.0.1
set bgp peer mitigation-upstream connection ttl min 255
set bgp peer mitigation-upstream session asn local 65000
set bgp peer mitigation-upstream session asn remote 65000
set bgp peer mitigation-upstream session route-reflector-client disable
set bgp peer mitigation-upstream session cluster-id 10.0.0.1
set bgp peer mitigation-upstream filter export filters [ next-hop:unchanged ]
set bgp peer mitigation-upstream filter export final accept
set bgp peer mitigation-upstream session family ipv4/unicast mode enable
set bgp peer mitigation-upstream session family ipv4/unicast prefix maximum 1000
set bgp peer mitigation-upstream session family ipv4/flow mode enable
set bgp peer mitigation-upstream session family ipv4/flow prefix maximum 1000

set bgp peer edge-a description "FlowSpec client edge-a"
set bgp peer edge-a connection remote ip 10.0.0.11
set bgp peer edge-a connection local ip 10.0.0.1
set bgp peer edge-a session asn local 65000
set bgp peer edge-a session asn remote 65000
set bgp peer edge-a session route-reflector-client enable
set bgp peer edge-a session cluster-id 10.0.0.1
set bgp peer edge-a filter export filters [ next-hop:unchanged ]
set bgp peer edge-a filter export final accept
set bgp peer edge-a session family ipv4/unicast mode enable
set bgp peer edge-a session family ipv4/unicast prefix maximum 1000
set bgp peer edge-a session family ipv4/flow mode enable
set bgp peer edge-a session family ipv4/flow prefix maximum 1000

set bgp peer edge-b description "FlowSpec client edge-b"
set bgp peer edge-b connection remote ip 10.0.0.12
set bgp peer edge-b connection local ip 10.0.0.1
set bgp peer edge-b session asn local 65000
set bgp peer edge-b session asn remote 65000
set bgp peer edge-b session route-reflector-client enable
set bgp peer edge-b session cluster-id 10.0.0.1
set bgp peer edge-b filter export filters [ next-hop:unchanged ]
set bgp peer edge-b filter export final accept
set bgp peer edge-b session family ipv4/unicast mode enable
set bgp peer edge-b session family ipv4/unicast prefix maximum 1000
set bgp peer edge-b session family ipv4/flow mode enable
set bgp peer edge-b session family ipv4/flow prefix maximum 1000
EOF

/usr/local/bin/ze config migrate -o "$CONFIG_IMPORT" format hierarchical "$CONFIG_SET"
/usr/local/bin/ze config validate "$CONFIG_IMPORT"
sudo /usr/local/bin/ze config import --yes --name edge-01.conf "$CONFIG_IMPORT"
sudo systemctl reload ze.service
```

Expected validation output:

```text
configuration valid: /tmp/tmp.XXXXXXXXXX
```

What matters:

| Config | Why |
| --- | --- |
| `bus { endpoint bgp-rr { internal bgp-rr; } }` | Starts the reflector in the daemon. Its registered defaults let it see incoming UPDATEs and OPENs, track peer state and send UPDATEs. Keep those defaults so the reflector also receives FlowSpec validation and GR retention events. |
| `family ipv4/flow` | Negotiates FlowSpec NLRI with the peer. |
| `family ipv4/unicast` | Carries the unicast route that must cover each FlowSpec destination. Ze reflects a rule only while it holds a received unicast route that covers the rule's destination prefix. A Ze client applies the same check, so the reflector must send it the unicast route too. Raise the maximum to fit your routes. |
| `route-reflector-client enable` on edge clients | Routes from clients are reflected to all clients and non-clients. |
| `filter { export { filters [ next-hop:unchanged ]; final accept; } }` | Keeps the mitigation next-hop unchanged in the export filter chain. Change this only when your design requires a next-hop rewrite (for example `next-hop:self`). |
| `cluster-id 10.0.0.1` | Uses a stable route reflector cluster ID. |
<!-- source: internal/component/bgp/plugins/rr/register.go -- rrBusReceives, rrBusSends -->

The plugin dependency `bgp-adj-rib-in` is added by the plugin dependency resolver. There is no separate route-reflector config root.

## 3. Verify sessions and reflector state

```bash
export XDG_RUNTIME_DIR=/run/ze
/usr/local/bin/ze cli -c "show bgp peer"
/usr/local/bin/ze cli -c "show rr | status"
/usr/local/bin/ze cli -c "show rr peers"
```

Each row of an established peer carries `families`: the address families the reflector recorded from that peer's OPEN, sorted (`ipv4/unicast` alone when the OPEN carried no Multiprotocol capability). A row whose peer is down, or whose OPEN the reflector could not read, has no `families` key. `show bgp rs` carries the same key for the route server.

If a peer does not show the FlowSpec family, check the remote router address-family configuration first. Ze cannot reflect a family that was not negotiated.

## 4. Inject a test FlowSpec rule

The reflector only reflects FlowSpec it *receives*, so originate the test rule from a peer that announces toward the reflector, not from the reflector itself. The rule below discards TCP traffic to `203.0.113.0/24` with destination port 80. Replace the prefix with a test prefix of your own.

If the source peer (`mitigation-upstream`, `10.0.0.2`) is itself a Ze node, run these commands on it. They announce toward the reflector (`10.0.0.1`). Send the unicast route that covers the destination first, then the rule:

```bash
export XDG_RUNTIME_DIR=/run/ze
/usr/local/bin/ze cli -c "send bgp 10.0.0.1 update text origin igp next-hop 10.0.0.2 nlri add 203.0.113.0/24"
/usr/local/bin/ze cli -c "send bgp 10.0.0.1 update text extended-community discard mp ipv4/flow add destination-ipv4 203.0.113.0/24 protocol tcp destination-port =80"
```

Without the unicast route, the reflector holds the rule but does not reflect it. In production the covering route is normally the route that the destination already has. The unicast route here also draws traffic for the prefix to `10.0.0.2`, so do not announce one for a prefix in use.
<!-- source: internal/component/bgp/plugins/rib/rib_flowspec_validation.go -- flowSpecAuthorized -->

The peer selector after `send bgp` is required. On a non-Ze source, use that router's own syntax to originate both routes.

Before you withdraw them, confirm in the FlowSpec table of `edge-a` and `edge-b` that each client received the reflected rule. `show rr peers` on the reflector shows only the sessions and their negotiated families.

Withdraw the rule with the same match components, then the unicast route:

```bash
/usr/local/bin/ze cli -c "send bgp 10.0.0.1 update text mp ipv4/flow del destination-ipv4 203.0.113.0/24 protocol tcp destination-port =80"
/usr/local/bin/ze cli -c "send bgp 10.0.0.1 update text nlri del 203.0.113.0/24"
```

The `bgp-rr` plugin forwards cached UPDATEs and the reactor applies the route-reflection rules, including source exclusion, client to all, non-client to clients only, `ORIGINATOR_ID`, `CLUSTER_LIST`, and next-hop policy.

## 5. Router-side shape

On a conventional router, configure the Ze node as an iBGP route reflector and enable the FlowSpec address family. Vendor syntax differs, but the intent is always the same:

```text
neighbor 10.0.0.1 remote-as 65000
neighbor 10.0.0.1 update-source LOOPBACK0
address-family ipv4 flowspec
  neighbor 10.0.0.1 activate
```

If the router expects TTL security, match the Ze `ttl min 255` policy on the router. If the router uses TCP MD5, add the same `connection md5 password` block to each Ze peer.

## 6. Operations

```bash
export XDG_RUNTIME_DIR=/run/ze
/usr/local/bin/ze cli -c "show rr | status"
/usr/local/bin/ze cli -c "show rr peers"
/usr/local/bin/ze cli -c "monitor event"
/usr/local/bin/ze cli -c "show warnings | limit source bgp"
```

Common mistakes:

| Symptom | Check |
| --- | --- |
| The reflector receives a rule but does not reflect it | Confirm the reflector received a unicast route that covers the rule's destination prefix. |
| Peer up but no FlowSpec routes | Confirm `ipv4/flow` was negotiated on both sides. |
| Updates are reflected back to the origin | Confirm the source peer is visible in `show rr peers` and not excluded by a `bus` filter override. |
| Clients do not receive non-client routes | Confirm client peers have `route-reflector-client true`. |
| Config validates but plugin is absent at runtime | Confirm the binary was built with the default plugin set and the `bus endpoint bgp-rr` block was imported into the active config. |


## Feature overview

- [DDoS and Anomaly Detection](https://ze-software.net/release/master/features/#feature-anomaly-detection) — Identify unusual traffic and decide how to respond to an incident.


## Main guide

- [DDoS and Anomaly Detection guide](https://ze-software.net/release/master/guides/anomaly/)


## Browse

- [All guides](https://ze-software.net/release/master/guides/)
