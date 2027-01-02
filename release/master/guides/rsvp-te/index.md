# RSVP-TE

RSVP-TE (RFC 3209, on top of RFC 2205 RSVP) signals explicitly-routed MPLS LSP
tunnels with bandwidth reservation. It runs directly over IP as protocol 46 and
requires `CAP_NET_RAW`.

> **Status: experimental.** Table-0 ingress LSPs go through `locrib`/`sysrib`,
> and transit swaps/pops go through the `(mpls-fib, entry)` bus. Under
> `interface { backend kernel; }`, `fib-kernel` installs IP routes with labels
> for push, `AF_MPLS` routes for swap/pop, and private mark-selected bypass
> contexts. Under `interface { backend vpp; }`, `fib-vpp` installs table-0
> pushes and VPP MPLS table 0 swaps/pops, while `rsvp-te bypass` requires
> `interface { backend kernel; }` (refused at validate, commit, reload, and
> `ze doctor`, and excluded alone at `ze start` under
> `doctor-dataplane-mismatch`, with `fib-vpp` also refusing nonzero-`TableID`
> `OpPush` at runtime); head-end `tunnel fast-reroute` requests remain accepted
> on VPP. The native Linux carrier exercises these paths
> with three Ze daemons, and `rsvpte-transit-swap` in
> [interop.md](../../architecture/testing/interop/index.md) registers a standalone VPP
> v26.06 transit-swap scenario (`PATH`/`RESV`/`PathTear` over LCP TAPs and
> `0x8847` swap forwarding). Independent-peer coverage is freeRouter only, in the
> Docker suite `./le test integration interop-rsvpte`, where a Ze transit
> expands a loose hop, forwards a strict hop and refuses an outside strict hop
> with PathErr 24/2, and freeRouter parses and relays the PATH, PathErr,
> ResvErr and ResvTear Ze originates to another Ze node. The Linux carrier
> below (freeRouter ingress, Ze egress) is a manual check with no recorded
> pass. freeRouter names its configured hops loose and prepends one strict hop
> for its own next hop, but it routes each hop without reading the strict bit,
> so it does not enforce strict hops itself. The strict-hop scenarios prove it
> accepts and relays what Ze sends, not that it agrees on strict-hop
> validation. Two scenarios turn on a knob of a test-only freeRouter patch
> (`test/interop-rsvpte/freertr/ze-interop-resv.patch`). These checks do not
> establish complete RFC conformance. Use for evaluation, not production
> forwarding.

<!-- source: internal/plugins/rsvpte/yang/ze-rsvp-te-conf.yang -- list bypass, container fast-reroute -->
<!-- source: internal/le/test/deployment/vppifacersvpte.go -- standaloneLab.proveRSVPTESwap -->

<!-- source: internal/plugins/rsvpte/producer_integration_linux_test.go -- TestRSVPNativeProducer -->
<!-- source: internal/le/interoplab/rsvpte/checkers.go -- the interop-rsvpte scenarios and what each peer observes -->
<!-- source: test/interop-rsvpte/freertr/ze-interop-resv.patch -- the test-only freeRouter RESV knobs -->

## Configuration

```ze
rsvp-te {
    router-id          10.0.0.1
    refresh-period     30
    refresh-multiplier 3

    interface eth0 {
        max-bandwidth            10e9
        max-reservable-bandwidth 8e9
        address                  10.0.0.4/30
    }

    tunnel to-egress {
        destination 10.0.0.9
        tunnel-id   1
        bandwidth   1e9
        explicit-route 1 {
            address 10.0.0.5/32
        }
        explicit-route 2 {
            address 10.0.0.9/32
        }
        fast-reroute {
            backup          facility
            node-protection false
        }
    }

    bypass around-eth0 {
        merge-point 10.0.0.5
        explicit-route 1 {
            address 10.1.0.5/32
        }
    }
}
```

RSVP-TE runs in the default instance only. Ze refuses an `interface` that a named
[network instance](../network-instances/index.md) lists, and a `router-id` that is an address only
such an interface has.
<!-- source: internal/plugins/rsvpte/register_interface_use.go -- init -->

- `router-id` identifies this LSR and sets the SESSION extended-tunnel-id.
  RESV replies use an IPv4 address assigned to the outgoing interface.
  <!-- source: internal/plugins/rsvpte/register.go -- tunnelKey -->
  <!-- source: internal/plugins/rsvpte/transport_linux.go -- rawTransport.Send, rawTransport.outgoingSource -->
- `refresh-period` -- how often ze re-sends PATH and RESV, 1 to 65535 seconds,
  default 30. Ze advertises this value in TIME_VALUES, and a neighbor derives the
  lifetime of the state ze created from it (RFC 2205 Section 3.7).
- `refresh-multiplier` -- how many missed refreshes expire state, 1 to 255,
  default 3. State expires when its last refresh is older than the period
  multiplied by this number, which is 90 seconds at the defaults. Expiry releases
  the reserved bandwidth, the MPLS forwarding entry and the label, then sends an
  `lsp-down` event. A reservation that no RESV refreshed expires the same way,
  while its PATH state stays: a transit then sends a ResvTear upstream.
- `interface` -- per-link `max-bandwidth` / `max-reservable-bandwidth` used by
  admission control. `address` (the local link prefix, e.g. `10.0.0.4/30`) lets
  admission map an LSP to this interface when more than one is configured: the
  neighbor's address is matched against each interface's prefix. With a single
  interface `address` is optional. An interface without it is not
  admission-enforced in a multi-interface config (a startup warning lists how
  many).
- `tunnel` -- an ingress (head-end) LSP. Each `explicit-route <index>` names a
  hop `address` (IPv4 prefix) from this node toward the `destination` (the egress
  tunnel endpoint); `type strict|loose` defaults to strict.
- `fast-reroute` (on a tunnel) -- request RFC 4090 local protection. `backup`
  is `facility` (one bypass protects many LSPs, the default) or `one-to-one`.
  With `one-to-one`, Ze signals the request but never builds the detour, so the
  setting gives no protection by itself: use `facility` with a configured
  `bypass`. `node-protection true` asks for a backup around the next node, so the backup
  avoids the next link and the next router; `bandwidth-protection` and `hop-limit` (default 16) tune the
  backup. Presence of the container is what enables protection. Tunnel
  `fast-reroute` requests remain accepted under `interface { backend vpp; }`.
- `bypass` -- a facility-backup bypass LSP from this node (a Point of Local
  Repair) to a `merge-point` along an `explicit-route` that avoids the protected
  resource. Configure the bypass path explicitly. `node-protection true` marks
  a bypass that merges at a next-next hop (for node protection). `bypass`
  requires `interface { backend kernel; }` (`ze:backend "kernel"`): under
  `interface { backend vpp; }`, Ze refuses `rsvp-te bypass` at `ze config validate`,
  commit, and reload (`doctor-dataplane-mismatch`), hides `rsvp-te bypass` in VPP
  CLI completion, and excludes only `rsvp-te bypass` at `ze start` while
  raising `doctor-dataplane-mismatch`.
  <!-- source: internal/plugins/rsvpte/register.go -- setupBypass -->
  <!-- source: internal/plugins/rsvpte/yang/ze-rsvp-te-conf.yang -- list bypass, container fast-reroute -->

### Reservation policy

`reservation-policy` controls local RSVP reservation admission by sender and
endpoint IPv4 address. Rules are evaluated in ascending numeric `index` order,
and the first matching rule decides `permit` or `deny`. When no rule matches,
`default-action` applies (`permit` by default).

```ze
policy {
    address-group pe {
        cidr [ 10.0.0.0/30 2001:db8::/64 ];
    }
    address-group egress-hosts {
        cidr [ 10.0.0.9 ];
    }
}
rsvp-te {
    reservation-policy {
        default-action permit;
        rule 10 {
            sender-prefix @pe;
            endpoint-prefix @egress-hosts;
            action deny;
        }
    }
}
```

Both `sender-prefix` and `endpoint-prefix` use `policy:address-member` and
accept canonical IPv4 CIDR prefixes, bare IPv4 host addresses (normalized to
`/32`), `@<name>` references to static CIDR `policy address-group` definitions,
and literal `none`. Literal prefixes with host bits set are refused with the
network address as the fix. Live `dns`, `url`, `country`, and `dynamic` groups
are refused at commit.

RSVP-TE signals IPv4 sessions only, so each side obeys these rules:

- **Mixed-family groups contribute their IPv4 members.** An IPv6 member inside
  a mixed group such as `@pe` above is ignored on the IPv4 match.
- **IPv6-only values are refused.** A nonempty IPv6-only literal or group is
  refused because it has no IPv4 member. Ze checks `Contribution.HasIPv4` before
  checking `EmptyComplements`, so `cidr [ ::/0 ]; invert yes;` is refused as an
  IPv6-only value rather than treated as nobody.
- **Omitted versus `none`.** Omitting `sender-prefix` or `endpoint-prefix`
  matches any address on that side. Writing literal `none`, a group holding
  `cidr [ none ]`, or an IPv4 empty complement (`cidr [ 0.0.0.0/0 ]; invert yes;`)
  matches nobody on that side, even on a `deny` rule, so evaluation falls
  through to the next rule.
- **Sole empty placeholder refused.** Because each leaf holds one value, a sole
  reference to an empty placeholder group (`address-group standby { }`) is
  refused.

`rsvp-te` reads `policy` through `ConfigReads` and registers the `"rsvp-te"`
scoped startup block. Editing a referenced `policy address-group` alone updates
the live reservation policy on reload. At daemon start, a bad group reference
or invalid reservation policy leaves only `rsvp-te` off with
`doctor-service-not-started` while unrelated services start. Commit, reload,
and `ze config validate` refuse the same configuration strictly.

<!-- source: internal/plugins/rsvpte/policy.go -- parseReservationPolicy, parseReservationPolicyRule, parseReservationPolicySide, validateRSVPTEReservationPolicy, reservationPolicy.allows -->
<!-- source: internal/plugins/rsvpte/register.go -- registerRSVPTE, parseConfigSections -->
<!-- source: internal/plugins/rsvpte/yang/ze-rsvp-te-conf.yang -- reservation-policy -->

### What a commit changes

A `commit` applies the rsvp-te block to the running daemon. `refresh-period` and
`refresh-multiplier` take effect on the next refresh tick, so the new cadence and
the new expiry deadline start within one old period. An interface you remove stops
being serviced at the commit: it leaves `show rsvp-te interface` and its
reservation records are dropped. The LSPs that reserved bandwidth on that link
stay up, because a withdrawn bandwidth declaration is not a teardown request
(RFC 2205 Section 2.4). An interface removed and added back accounts from zero
until those LSPs drain.

An added tunnel or bypass signals, and removing one tears down its LSPs.
A tunnel removal includes every make-before-break generation, even a replacement
whose reservation is still pending. Other tunnels and retained bypasses stay up.
Changing a tunnel's explicit route reroutes its current generation
make-before-break. A second route change supersedes a pending replacement while
the established LSP continues forwarding until the latest replacement is up.

`router-id` is the one leaf a commit does not change. The engine keeps the
running value and logs a warning, because the LSP keys and the message encoders
are built from it. Restart ze to change it.

<!-- source: internal/plugins/rsvpte/register.go -- reconcileInterfaces, refreshTick, the OnConfigApply hook -->

## How signaling works

1. **Ingress** sends a PATH along the ERO toward the egress.
2. **Transit** nodes consume their own ERO hop, relay the PATH downstream, and on
   the returning RESV allocate a local label, program a swap, and relay the RESV
   upstream.
3. **Egress** allocates a label and returns a RESV.
4. **Ingress** records the downstream label and the LSP comes up.
5. Soft-state is maintained by periodic PATH refresh; `PathTear` removes it.

A PATH, `PathTear` or `ResvConf` addressed to another node whose IP TTL is zero or
one goes no further: Ze drops it and logs `rsvp-te: IP TTL exhausted in transit,
dropping` with the source, the destination and the TTL. The path is then longer than
the sender's TTL allows, or it loops.

Ze also drops a message when it cannot read this router's own addresses, and logs
`rsvp-te: local address lookup failed, message dropped` with the cause.

Run `ze show doctor` to see both kinds of loss for one hour after the last dropped
message, with the count, the last source and destination, and the command to run next.
`ze show errors` keeps an event for each kind, at most one in ten minutes.
`ze show diagnostic <code>` explains each code:

| Code | What to do |
|------|------------|
| `doctor-rsvpte-ttl-exhausted` | Run `ze show traceroute` to the destination. If a router appears twice, correct the routes that loop. Otherwise raise the TTL on the sender or shorten the path |
| `doctor-rsvpte-address-lookup-failed` | Run `ze show interface`. If it fails too, run `ze request restart` |
| `doctor-rsvpte-lsp-table-full` | Ze holds 10,000 LSPs that other routers set up, and refuses new ones. Run `ze show rsvp-te lsp` and check that the senders are your routers. Then permit only those with `reservation-policy` and `default-action deny` |

<!-- source: internal/plugins/rsvpte/engine.go -- handlePacket -->
<!-- source: internal/plugins/rsvpte/dropped_messages.go -- droppedMessages -->

Admission control reserves the requested bandwidth per interface. If a RESV
exceeds the available bandwidth, Ze sends a `ResvErr` (admission-control failure).

<!-- source: internal/plugins/rsvpte/reservation.go -- acceptReservation -->
<!-- source: internal/plugins/rsvpte/reservation_build.go -- rejectReservation, sendResvError -->

Make-before-break reroute signals a replacement LSP (new LSP-ID, SHARED-EXPLICIT
style) and tears the old one down only once the new one is up.

<!-- source: internal/plugins/rsvpte/reservation.go -- acceptReservation -->

## Fast Reroute (RFC 4090)

Fast Reroute pre-signals a backup so an LSP survives a link or node failure with
local repair instead of waiting for the head-end to re-signal from scratch. ze
implements **facility backup** (one bypass LSP protects every LSP crossing a
resource):

1. A tunnel with `fast-reroute` sends a PATH carrying a `FAST_REROUTE` object and
   a `SESSION_ATTRIBUTE` with "local protection desired" set.
2. A transit node that can protect the next resource (a **Point of Local Repair**)
   selects a configured `bypass` whose `merge-point` is the next hop (link
   protection) or the next-next hop (node protection), arms it, and records
   "local protection available" in its RESV `RECORD_ROUTE`.
3. On a link failure the PLR redirects the protected LSP onto the bypass by
   pushing the bypass label over the protected label (a 2-label stack) and
   forwarding via the bypass next hop -- within the link-down event handling, no
   re-signaling round trip. It records "local protection in use".
4. Where an upstream hop exists, the PLR sends a `PathErr` "Notify" (code 25, value 3 "Tunnel locally
   repaired") toward the head-end and **keeps the LSP up** (it does not tear it
   down). For node protection it pushes the next-next hop's recorded label (label
   recording is requested automatically).
5. The head-end re-optimizes onto a fresh path (make-before-break) and tears the
   locally-repaired LSP once the replacement is up.

Without a usable bypass, Ze withdraws the affected LSP. Transit and egress nodes
send `PathErr` to a known upstream hop; the ingress publishes a local path-error
event. Ze never builds a one-to-one (detour) backup.

## Inspecting LSPs

The RSVP-TE component exposes four introspection commands that report LSP,
interface, and tunnel state as JSON, available both under the top-level `show`
grammar and as direct plugin commands:

- `show rsvp-te lsp` -- all LSPs: state, role,
  bandwidth, in/out labels.
- `show rsvp-te interface` -- per-interface
  reserved / available / max bandwidth.
- `show rsvp-te tunnel` -- configured tunnels and
  their state.
- `show rsvp-te fast-reroute` -- RFC 4090 protection state: each configured
  bypass LSP and each protected LSP with its armed bypass and whether protection
  is available / in use.

The `show` forms proxy to the plugin commands through the dispatcher.

## Metrics

`ze_rsvpte_lsps_active`, `ze_rsvpte_lsps_total`, `ze_rsvpte_path_sent_total`,
`ze_rsvpte_path_recv_total`, `ze_rsvpte_resv_sent_total`,
`ze_rsvpte_resv_recv_total`, `ze_rsvpte_patherr_recv_total`,
`ze_rsvpte_admission_denied_total`, `ze_rsvpte_local_repairs_total`,
`ze_rsvpte_protected_lsps`, `ze_rsvpte_bypass_lsps`.

<!-- source: internal/plugins/rsvpte/engine.go -- signaling engine -->
<!-- source: internal/plugins/rsvpte/admission.go -- bandwidth admission -->
<!-- source: internal/plugins/rsvpte/reroute.go -- make-before-break -->
<!-- source: internal/plugins/rsvpte/frr.go -- RFC 4090 fast reroute -->
<!-- source: internal/plugins/rsvpte/yang/ze-rsvp-te-conf.yang -- config schema -->

## Native Linux carrier

`TestRSVPNativeProducer` runs three Ze daemons in private network namespaces.
It checks installed forwarding state when an LSP reports Up, then sends UDP
through the negotiated push, swap and pop paths. The same UDP tuple and payload
must reach the receiver and both captured links, with the expected labels.

The carrier also checks rejected forwarding installation, strict and loose
paths, two bypass contexts, link-down repair, RESV_CONFIRM and make-before-break.
A temporary policy rule holds the replacement's unmarked merge-point lookup
while the labelled repair path is observed. Bypass refreshes remain unblocked.
Removing the rule lets the daemons complete the replacement. Withdrawal must
remove its transit and egress labels before soft-state expiry. Removing one
bypass must preserve the other.

Use the integration test binary built below with a matching Linux daemon that
includes RSVP-TE, OSPF, SSH, the interface component and `fib-kernel`:

```sh
/root/rsvpte-interop.test \
  -test.run '^TestRSVPNativeProducer$' -test.v -test.timeout 4m \
  -rsvp-producer-daemon /root/ze
```

The Linux host or guest needs iproute2, network namespaces and an MPLS-capable
kernel. The test re-executes in private user, mount and network namespaces;
`userns.Enter` supplies namespace-local privileges and forwards the explicit
`-rsvp-producer-daemon` flag. Both executables must remain accessible there.
The test retains the `integration` build tag because the matching Ze daemon is
an explicit external prerequisite. No independent RSVP implementation
participates in this carrier; the next section covers that separate boundary.

## Independent-peer Linux carrier

`TestRSVPFreeRouterInterop` runs a supplied Ze daemon against freeRouter in one
private Linux network namespace. The upstream TAP helper connects Linux Ethernet
to freeRouter's Java forwarding stack over namespace-local UDP. Both programs
run in the existing Linux guest; a second router VM is unnecessary.

The carrier covers freeRouter as ingress and Ze as egress for an IPv4
point-to-point LSP. It requires a captured PATH and matching RESV, then uses
freeRouter's tunnel as the return path for ICMP echo replies. Every reply must
carry the negotiated label and match the request's identifier, sequence and
payload. With Linux MPLS input disabled, labelled replies must still reach the
capture but none may reach `ping`. With input enabled, all three replies must be
delivered. Removing the peer tunnel must produce a matching PathTear, remove
Ze's pop route before soft-state expiry, clear the peer's RSVP state and stop
delivery. Echo requests use ordinary IP in the opposite direction.

This carrier is an executable acceptance check, not a recorded pass. It does
not establish transit, Ze-originated interoperability, fast reroute,
make-before-break, admission/preemption or complete RFC conformance.

### Building the peer artifacts

The source pin is the freeRouter commit that `ZE_SOURCE_COMMIT` names in
`test/interop-rsvpte/Dockerfile.freertr`. freeRouter tags a dated
version nearly every day, with no separate stable series in its repository, so the pin follows upstream master and is moved at least monthly with
`./le lab pin update dockerfile test/interop-rsvpte/Dockerfile.freertr`: the image
build refuses a pin more than one month old (see
`docs/architecture/testing/interop.md`, "Source-built peers").
`test/interop-rsvpte/Dockerfile.freertr` compiles the upstream Java sources for
Java 21 and builds `misc/iface/tapInt.c` and `misc/iface/rawInt.c` with static
musl linkage. Its `export` stage is the directory this carrier copies into a
guest. Its default stage is the peer image of the Docker transit suite,
`./le test integration interop-rsvpte`, which needs no root and is described in
`docs/architecture/testing/interop.md`, "The freeRouter RSVP-TE suite". The exported
directory includes the source archive and upstream CC BY-SA 4.0 notice; these
must remain with redistributed artifacts.

From the repository root:

```sh
scratch=$(./le session scratch ensure)
CGO_ENABLED=0 ./le --name rsvp-peer job run label rsvp-peer-build command \
  docker build -f test/interop-rsvpte/Dockerfile.freertr --target export \
  --output "type=local,dest=$scratch/rsvp-freertr" test/interop-rsvpte

CGO_ENABLED=0 ./le --name rsvp-peer job run label rsvp-carrier-build command \
  env CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go test -c -tags integration \
  -o "$scratch/rsvpte-interop.test" ./internal/plugins/rsvpte
```

Copy `$scratch/rsvpte-interop.test`, `$scratch/rsvp-freertr/peer/`, and the
current Linux Ze daemon into the guest. Ze must include RSVP-TE, `fib-kernel`, the interface
component and their dependencies. The guest requires root with network
namespace, network administration and raw-packet privileges, `/dev/net/tun`,
iproute2, `ping`, `sysctl`, and a Java 21 or newer runtime. Its kernel must
provide TAP and MPLS routing. For the Alpine 3.21 guest:

```sh
apk add --no-cache openjdk21-jre-headless iproute2 iputils-ping
modprobe tun
modprobe mpls_router
modprobe mpls_iptunnel

/root/rsvpte-interop.test \
  -test.run '^TestRSVPFreeRouterInterop$' -test.v -test.timeout 4m \
  -rsvp-freertr-peer-dir /root/rsvp-freertr-peer \
  -rsvp-freertr-ze /root/ze \
  -rsvp-freertr-java /usr/bin/java
```

A built-in kernel feature does not require `modprobe`. The test checks the
supplied revision and artifact checksums, creates unique namespace and temporary
directory names, and bounds and reaps its child processes. Without artifact
flags ordinary integration-test discovery skips it. Once any carrier flag is
supplied, absent files, unsupported kernel features and missing privileges fail
the test.

### Ze-ingress limitation of this peer

freeRouter's
[`packRsvp.parseDatPatReq`](https://github.com/mc36/freeRtr/blob/96368b02da1030148d44fc1821e844deeba0a2f0/src/org/freertr/pack/packRsvp.java),
read at commit 96368b0 (2026-10-22), requires SESSION_ATTRIBUTE on PATH. Ze's ordinary local tunnel emits that object
only when protection is configured. The peer also requires ADSPEC on PathTear,
which Ze's tear builder omits. Those parser requirements prevent this peer from
serving as an ordinary Ze-ingress setup-and-teardown oracle. The carrier does
not enable protection or alter either implementation to bypass them.

The selected direction uses freeRouter's own `clntMplsTeP2p` and
`ipFwdTab.refreshTrfngDel` to originate PATH and PathTear. Ze's existing egress
path handles these messages and programs the kernel label through `fib-kernel`.

<!-- source: internal/plugins/rsvpte/freertr_interop_integration_linux_test.go -- TestRSVPFreeRouterInterop -->
<!-- source: test/interop-rsvpte/Dockerfile.freertr -- pinned Java and static TAP artifacts -->


## Feature overview

- [MPLS / LDP / RSVP-TE](https://ze-software.net/release/master/features/#feature-mpls) — Forward labelled traffic and signal paths through an MPLS network.


## Main guide

- [MPLS / LDP / RSVP-TE guide](https://ze-software.net/release/master/guides/mpls/)


## Browse

- [All guides](https://ze-software.net/release/master/guides/)
