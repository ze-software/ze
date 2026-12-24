# Path MTU Diagnostic

`show mtu` measures the path MTU for the router's IPsec, GRE, GRETap, IP6GRE,
IP6GRETap, VXLAN, WireGuard, IPIP, SIT, IP6Tnl, and IPIP6 tunnels. It derives
each tunnel ceiling from live dataplane encapsulation state and reports whether
each tunnel interface is oversized, tight, under-utilized, or correct. It also
lists the configuration commands that fix each interface. The run changes
nothing on the router, because no handler path writes configuration.

This page is the owner of the `mtu` component (`internal/component/mtu/cmd`) and
of its command schema (`internal/component/mtu/yang`). It states the
command grammar, the payload shape, the reference-address leaf, the run, the
search, the arithmetic, the verdicts and the local state.

The probes are the in-daemon ICMP sockets of `internal/core/probe`, in the
Don't Fragment mode `docs/architecture/diagnostics/active-probes.md` describes.

## The module is removable

The feature is one component plus one YANG plugin, each reached by a blank
import in the generated composition root `internal/component/plugin/all/all.go`.
Dropping the two imports removes `show mtu`, its grammar and its configuration
leaf, and nothing else changes. The component imports neither the IKE engine nor
the interface backend: IPsec state reaches it through a registered inventory
snapshot, and interface state through the `iface` dispatch calls.

<!-- source: internal/component/mtu/cmd/register.go -- init, the RPC registration and the answer shape -->
<!-- source: internal/component/mtu/cmd/doc.go -- the blank imports of the two YANG modules -->

## The grammar

```
show mtu [host <address>] [exhaustive] [| recursive]
show network instance <name> mtu host <address> [exhaustive] [| recursive]
```

| Word | Form | Meaning |
|------|------|---------|
| `host` | keyword before one IPv4 or IPv6 address | measure that address alone, and skip the peers and the reference address |
| `exhaustive` | bare word | a slower run whose figure comes from probing every size on the wire: the kernel's cached path MTU and the router's reported value are both discarded |
| `\| recursive` | pipe operator | add, per target, the size of every probe sent and the answer each one received |

The grammar is `internal/component/mtu/yang/ze-mtu-cmd.yang`, which
container-merges its `show mtu` node onto the show verb root. `host` is a
`zt:ip-address` leaf, so the dispatcher refuses a value outside the two address
patterns before the handler runs, and `parseMTUArgs` parses it a second time
into a `netip.Addr`. `exhaustive` is the enumeration value of the `search`
leaf, which is how the loaded model offers it. Per-probe detail is requested
through the `| recursive` pipe operator rather than a path argument.
A token that is neither keyword is refused by name, and so is a dash-leading
value, which is an option and never data.

<!-- source: internal/component/mtu/yang/ze-mtu-cmd.yang -- the show mtu node -->
<!-- source: internal/component/mtu/cmd/mtu.go -- parseMTUArgs, mtuRequest -->

## The run

`runMTU` (`run.go`) owns the control flow, in this order:

1. **Targets.** A `host` run has one target and never consults the inventory or
   tunnel interfaces. A default run takes one `iface.ListInterfaces()` snapshot
   (`listTunnelSnapshot`) to collect XFRM, non-IPsec tunnel (`iface.GetTunnelInfo`),
   and WireGuard (`iface.GetWireguardDevice`) interfaces. It skips dormant Linux
   kernel fallback links (`tunl0`, `sit0`, `gre0`, `gretap0`, `ip6tnl0`, `ip6gre0`)
   that are admin-down with unspecified endpoints. It also asks
   `ipsecinventory.Tunnels()`. `ErrNotRegistered` produces `inventory:
   not-registered` with a caution note, distinct from a registered inventory
   holding no tunnel (`verdict: no-tunnels`). When non-IPsec tunnels exist on a
   build without `ze_ike`, Ze still probes and sizes them. Each IPsec tunnel
   contributes its installed remote while up (AC-17), or its configured address
   otherwise. Each non-IPsec tunnel with a unicast remote and each WireGuard peer
   with a unicast endpoint adds a peer target. Multipoint (`0.0.0.0`, `::`),
   multicast, `FlowBased`, and endpoint-less tunnels are never probed. Ze
   deduplicates shared target addresses across all tunnels. The first live IPsec
   peer at a shared address supplies the IKE probe. A measurement confirmed
   by IKE names that peer; other tunnels using its figure set `assumed: true`.
2. **Underlay.** The interface the route to the first target leaves by
   (`iface.RouteLookup`, then `iface.GetInterface` for its MTU), or the route
   to the reference address when there is no target. The row names its
   `source` as `route to <address>`. A route or an interface that cannot be
   read is a fault note and no `underlay` row.
3. **Measurements.** Each target in order, one prober each
   (`openWireProber` in `DFHonorCache`, or `DFBypassCache` under `exhaustive`),
   the kernel's cached PMTU (`probe.KernelPathMTU`) read BEFORE the probe.
   A prober that cannot be opened, or a search that errors, leaves that target
   with `outcome: error` and a fault note while the others are still measured
   (AC-7). A target that answers the 10000-octet gate ends the run as
   `df-gate-failed`: the later targets are not probed.
   A measured peer target whose tunnel is up is then offered to the IKE
   prober (`measureByIKE`), which confirms the ICMP figure first and descends
   below it only when the figure is too big: "The IKE prober" below. The IKE
   figure replaces the ICMP one only when IKE refuted it; a fit at the ask
   confirms the ICMP figure and the row's `ike-confirmed` names the size
   proven. It
   reaches the engine through the `internal/core/ikeprobe` leaf (`ikeProber`,
   `search.go`) and never builds an IKE message. A prober that declines, by a
   refusal the engine names, by an SA the exchange failed, by the exchange
   budget, or by no engine being registered, leaves the ICMP figure and
   `prober: icmp` in place, and the row's `ike-declined` and a caution note
   say why the figure is unconfirmed.
4. **Reference.** On a default run only, the reference address ("The
   reference address" below: the leaf, else the first name server) is
   measured unless it is already a target, in which case that measurement is
   the reference. A silent reference makes the underlay advice undecidable
   (AC-14).
5. **Tunnels.** Ze sizes IPsec tunnels first, then non-IPsec tunnels, then
   WireGuard interfaces through one shared helper (`applyTunnelSizing`). A down
   interface earns `verdict: down` and `sized: false`. Unbound or unreadable
   tunnels, multipoint/multicast/flow-based remotes, endpoint-less WireGuard
   devices, and refused overheads report `sized: false` with an explicit
   `reason`. A multi-peer WireGuard interface emits one row and at most one
   command, sized from the peer with the lowest ceiling. Each sized row writes
   `kind`, `overhead`, `path-mtu`, `assumed`, `ceiling`, `recommended` (absent
   when none), optional `mss`, `verdict`, `octets`, and appends
   `tunnelCommand(kind, name, recommended)` for actionable verdicts.
6. **Underlay advice.** `adviseUnderlay` runs once a peer path was measured,
   writes `underlay.advice`, a note with the matrix's sentence, and the
   `underlayCommand` when the matrix produced one.
7. **Local state.** The fragmentation counters' findings and `tcp_mtu_probing`.
8. **Status.** `df-gate-failed` beats everything; `ok` when any target or the
   reference answered; `nothing-measured` otherwise.

The run answers ONE payload when every target has been measured. The RPC
contract is one Response per command; the streaming path the ping component
uses (`NewPingSession`, reached through the `monitor` verb's session
factories) is a different verb, so per-peer progress would be `monitor mtu`,
which this spec does not add. The probe budget per target is bounded
(`runProbeBudget`), so the worst case is computable.

Every read outside the package goes through `mtuDeps` (`liveDeps` in
production). That includes the IPsec inventory, probers, cached PMTU, route
lookup, underlay link, single-pass tunnel snapshot (`tunnelSnapshot`),
counters, and sysctls. A test replaces the struct and drives the whole run
through `handleShowMTU`.

<!-- source: internal/component/mtu/cmd/run.go -- runMTU, mtuDeps, liveDeps, listTunnelSnapshot -->

### The run in a network instance

`show network instance <name> mtu host <address>` measures the address in that
instance. The command declares the form with `RegisterInstanceCommand`, and
`handleShowMTU` resolves the name. `mtuDeps.inInstance` (`liveDepsIn` in
production) then replaces the three reads that belong to a path, all with the same
instance: the prober, the kernel's cached PMTU, and the route that gives the
underlay. The other reads are about the router and do not change. The payload
names the instance under `network-instance`.

An instance whose Linux device is missing measures nothing: the row has `outcome:
error`, a fault note names the device, and no figure comes from the main table.

When the table of the instance has no route to the address, the command is refused before
any probe, and also when the route is lost during the run. The device of the instance does
not hold a packet in its table, so such a probe could leave through the main one. When the
route cannot be read, no probe is sent and a note gives the reason.

Without `host` the form is refused before any probe. The tunnels send their outer
packets from the default instance, and the reference address is measured there
too, so nothing would be measured in the named one. The refusal has the `host`
form as its fix. `show network instance default mtu` is the bare command.

<!-- source: internal/component/mtu/cmd/instance.go -- requestedInstance, refuseTunnelsInInstance, runMTUInInstance -->
<!-- source: internal/component/mtu/cmd/run.go -- liveDepsIn -->

## The payload

The answer is ONE document, declared `ShapeDoc`, so `| json`, `| yaml` and
`| table` render the same payload and every row operator is refused by name
before the command runs. Every key is kebab-case. A verdict is a field and
never a marker glued to another field's text.

| Key | Holds | Present |
|-----|-------|---------|
| `status` | one of `ok`, `nothing-measured`, `df-gate-failed` | always |
| `inventory` | `registered` or `not-registered` | on a default run |
| `network-instance` | the name of the instance the run measured in | on a run in a named network instance |
| `verdict` | the run-level ladder, first match wins: `action-needed`, `check`, `no-tunnels`, `ok` | on a default run with a registered IPsec inventory or any non-IPsec tunnel |
| `measurements` | one row per target: `target`, `label` (`host`, `peer`), `outcome` (`measured`, `unmeasurable`, `df-gate-failed`, `error`), `probes` (the ICMP probes sent, on every prober), `lossy`, `prober` (`icmp`, or `ike` when the peer's live SA confirmed or measured the figure), `peer` naming the confirming SA and `ike-confirmed` under `prober: ike` (the largest wire size the padded exchange proved the path carries whole, the size the engine sent; equal to `path-mtu` when IKE refuted the ICMP figure, below it when a cipher grid sent a smaller datagram than the ask), `ike-declined` when the IKE prober was asked and produced no figure (the refusal by name, `sa-failed at <size> octets`, the budget, or `not in this build`), `cached-path-mtu` when the kernel held one, `path-mtu`, `method` (how the ICMP search found its figure) and `caveats` (the row's own, by its prober: the ICMP caveat, the different-path caveat, or none) under `measured`, `exchanges` (the IKE exchanges spent, 0 when it declined before sending) under `measured` for a target with a live SA, `reason` under `error`, and `probes-sent` (`payload`, `wire`, `outcome`, `reported-mtu`) under `detail` | always |
| `reference` | `host`, then `path-mtu`, `method` and `prober` when measured, plus `peer` if an IKE measurement supplied the reference, else `outcome` when unmeasured | on a default run |
| `underlay` | `interface`, `mtu`, `source`, `kind` when the link type has an interface list in the iface YANG (`iface.CanonicalInterfaceType`), and `advice` once the matrix ran | once the underlay was read |
| `tunnels` | one row per tunnel: `kind` (`ipsec`, `gre`, `gretap`, `ip6gre`, `ip6gretap`, `vxlan`, `wireguard`, `ipip`, `sit`, `ip6tnl`, `ipip6`), `peer` (IPsec or controlling WireGuard peer), `remote`, `interface`, `overhead` (fixed encapsulation octets), `mode`, `encapsulation` (receive), `outbound-encapsulation` (send), `transform` (IPsec), `path-mtu`, `assumed`, `current-mtu`, `ceiling`, `recommended`, `mss` (L3 addressed tunnels), `verdict`, `octets`, `sized`, `reason` when not sized | on a default run |
| `commands` | the remediation commands, one string each, in Ze's own config syntax | always |
| `notes` | rows of `severity` (`info`, `caution`, `fault`) and `text` | always |
| `caveats` | the run's summary of what its figures cannot see: the ICMP caveat (noting ESP, GRE, or UDP paths are not measured) while any figure is ICMP-measured, or empty when every figure is IKE-measured | always |
| `tcp-mtu-probing` | `disabled`, `on-blackhole`, `always` | once the sysctl was read |

A key listed as present under a condition is ABSENT otherwise, never zero: an
absent key is a value nobody computed, and a zero would read as an answer. The
Go side of each closed set is a typed enum whose zero value is `Unspecified`,
written to the payload through `String()` and never compared.

<!-- source: internal/component/mtu/cmd/mtu.go -- runStatus, runVerdict, noteSeverity -->
<!-- source: internal/component/mtu/cmd/run.go -- inventoryState, measurementRow, tunnelRow, sizeTunnel, sizeNonIPsecTunnel, sizeWireguardTunnel, applyTunnelSizing -->

## The reference address

`show mtu` measures the reference address beside the peers. A reference outside
the tunnels is what makes the underlay advice decidable: a clamped access
circuit is worth matching, a clamped peer path is not. The address is the
`environment { mtu { reference-address } }` leaf of
`internal/component/mtu/yang/ze-mtu-conf.yang`, one IPv4 or IPv6 address. The
leaf has no YANG default, because a fixed public address is unreachable from a
host with no internet access, and a run would wait out every probe to it.

`referenceAddress` answers in this order:

| Order | Source | Read through |
|-------|--------|--------------|
| 1 | The `reference-address` leaf, or the OS environment key `ze.mtu.reference-address`, which wins over it | the env layer: the config package plumbs `environment/mtu/reference-address` into the key (`envPlumbingTable`) |
| 2 | The first `system { name-server }` of the running config with a usable `source-address` (`auto`, or a non-unspecified IP matching the server's family) | `system.NameServers` (`mtuDeps.nameServers`), which the hub's `publishNameServers` fills: at start from the loaded tree, before any plugin starts, and on a reload only after the candidate is promoted |
| 3 | None, or entries exist but none has a usable `source-address`: the run is refused before any probe, naming both fixes | |

Entries without a usable `source-address` are skipped in order; when a usable
entry is chosen, `show mtu` binds its ICMP probe socket to that entry's
`source-address` (`auto` binds nothing). `environment mtu reference-address`,
`ze.mtu.reference-address`, and `show mtu host <address>` keep system source
selection (no local address bound).

A name server is the default because it is an address the operator configured
and the host must already reach. A reload publishes the list it accepted, so a
commit that is rolled back, including one whose candidate fails to promote,
leaves the running config's servers in place, and an accepted config that drops
the list publishes an empty list rather than keeping the old one. A process
in which nothing was ever published is a different answer from a config that
names no server: the run is refused as an internal fault, because the daemon
start publishes before anything can dispatch `show mtu`.
Only a default run needs the reference: `show mtu host <address>` routes the
underlay through the one host and is never refused for want of one.
`referenceAddress` refuses a value that is not an address by name rather than
reading it as no reference, because no reference is a different outcome: the
underlay advice becomes undecidable.

<!-- source: internal/component/mtu/cmd/mtu.go -- referenceAddress, envKeyReferenceAddress -->
<!-- source: internal/component/config/system/nameservers.go -- PublishNameServers, NameServers -->
<!-- source: cmd/ze/hub/main_system.go -- publishNameServers, called by runYANGConfig (main.go) before the API server starts and by runReloadContext (main_reload.go) after promoteReloadCandidate -->
<!-- source: internal/component/config/apply_env.go -- envPlumbingTable, the mtu row -->
<!-- source: internal/component/mtu/yang/ze-mtu-conf.yang -- the reference-address leaf -->

## The search

`searchPathMTU` (`internal/component/mtu/cmd/search.go`) measures the path
MTU to ONE target. It is a pure algorithm over a `prober`, one operation that
sends a DF echo of a payload size and answers one of: replied, refused with
a reported next-hop MTU, refused with none reported (the three outcomes of
`probe.QueuedError`, each tagged `local` when this host's kernel refused the
send), or silent. The unit tests drive it over a model of a path; the wire
prober at the end of the file binds it to the probe layer. Sizes in the
result are wire octets; the search works in payload octets and converts
with the family's ICMP overhead, 28 on IPv4 and 48 on IPv6.

The search runs in this order, and every step is bounded by a named
constant.

| Step | What it does | Bound |
|------|--------------|-------|
| The DF sanity gate | a 10000-octet payload MUST be refused before any figure is believed. A reply means DF is not honored and the run reports `df-gate-failed`. The gate's own refusal is the first reported figure, from a router (`via ICMP`) or from this host's kernel at send (`via local iface MTU`) | one attempt |
| The follow | a reported wire MTU is CONFIRMED before it is the answer: the size passes and one octet more fails (AC-8). A confirm that fails and hands back a new figure is followed | `reportedFollowsMax` = 6 |
| The ladder | the 31 candidate sizes inside the bracket, bisected by index, largest first | `ladderAttemptsMax` = 5 attempts |
| The floor | when nothing has passed, a 68-octet payload; no answer means `unmeasurable` (AC-7) | one attempt |
| The re-test | a size that passed sitting at or above one that failed is a contradiction only a lossy or lying path produces; the passed size is re-tested and the result is marked lossy | one attempt |
| The number line | the bracket bisected numerically | `bisectionAttemptsMax` = 16 attempts |

Two RFC rules govern every attempt. RFC 8899 Section 5.1.2 sets
`MAX_PROBES` to 3, so one size is sent up to `probesPerSizeMax` = 3 times
before a silence is believed (the Boundary row: 1..3 probes per size), and
an explicit refusal is definitive on the first answer because it is not a
dropped echo. RFC 4821 Section 7.6.4 says a probe lost near other losses
SHOULD NOT update the bounds, so a single silence moves nothing and the
same size is sent again (AC-10). `TestSearchDoesNotMoveBoundsOnSingleSilence`
pins both: two silences at 1400 still answer 1400, a third answers 1399,
and on a filtered path a bound moved on the first silence would contradict
the retry and mark the run lossy. A refusal that reports no value is the
unmodified router of RFC 1191 Section 5: it is a definitive failure that
starts the search, never an MTU and never discarded.

The whole run is bounded by `runProbeBudget`, the sum of every step at its
worst: 3 × (1 + 2 × 6 + 5 + 1 + 1 + 16) = 108 probes, 216 seconds at the
2-second `probeWait` with no answer at all (R-2). `TestSearchUnmeasurable`
counts 21 probes for a dead path, and
`TestSearchBudgetIsTheComputedWorstCase` re-derives the two bisection
bounds from the ladder length and the payload range.

`exhaustive` (AC-11) discards the reported figure and the bracket and searches
the full range; the caller opens the prober in `probe.DFBypassCache` for
it, so the kernel's cached path MTU is never consulted.

The result names how the answer was found, as a typed `searchMethod` with
the seven meanings of the ported tool: `via ICMP`, `via local iface MTU`,
`ICMP under-reported`, `ICMP over-reported`, `ICMP filtered`, `ICMP kept
changing`, `forced full search`. One attribution departs from the tool: a
figure this host's kernel reported at send is not an ICMP report, so a
search that follows it and hears nothing from the wire is `ICMP filtered`,
where the tool printed `ICMP over-reported` for a router that never spoke.
An unmeasurable path and a failed gate are outcomes by name, never a zero.

### The wire prober

`wireProber` opens one DF socket through `probe.OpenICMP` in the mode the
run chose and sends one probe at a time: `probe.BuildICMPEcho` with the
socket's identifier and a sequence per probe, a deadline of `probeWait` set
before the send (it binds the send too, so one left over from a silent
probe cannot fail the next), and a reply matched on identifier, sequence and
source through `probe.ParseEchoReply`. A read that fails is the error-queue
wake: the prober drains the queue and takes the entry whose quoted echo is
this probe (`QueuedError.SizeRefusalOf`), leaving an entry about another
flow alone. A send the kernel refuses with `EMSGSIZE` is answered from the
local entry the kernel queued, or from `probe.KernelPathMTU` when the drain
finds none. Both matchers are the ones the ping session uses.

`search_integration_linux_test.go` (`linux`; each test runs unprivileged in
a user, network and mount namespace of its own through `userns.Enter`, so an
ordinary `go test` on Linux runs it) proves the prober against the clamped
three-namespace path of `active-probes.md`: the router's 1400 confirmed
`via ICMP`; with the router's ICMP errors dropped on the sender (strict
reverse-path filtering plus a blackhole route for the router's address,
the simplest filter that needs no firewall binary) the ladder and the
number line find 1400 as `ICMP filtered`; and after honor-cache poisoned
the cache with 1400 and the clamp was lifted, `exhaustive` answers 1500 while
`probe.KernelPathMTU` still says 1400.

### The IKE prober

A peer target whose tunnel has a live IKE SA is measured a second time, over
the SA itself: `ikeProber` (`search.go`) is the `prober` whose one operation is
a padded INFORMATIONAL exchange asked of the engine through the
`internal/core/ikeprobe` leaf, so the reply comes back over the port, the
encapsulation and the path the tunnel's control channel rides. The search
speaks in ICMP payload octets and the engine in datagram octets, so the adapter
adds the family's ICMP overhead back: the size on the wire is what a path MTU
is a property of. `measureByIKE` (`run.go`) drives it, in this order.

| Step | What it does | Bound |
|------|--------------|-------|
| The ceiling | an ICMP figure above `ikeWireMax` = 3000, the largest IKE message (RFC 7296 Section 2), is not offered at all and the row says so; the engine refuses a size above its interface MTU by name, so between the two no probe exceeds min(interface MTU, 3000) (AC-6) | none sent |
| Confirm-first | the ICMP figure itself is asked. A fit CONFIRMS it: the path carried it whole for an authenticated request and its reply, the ICMP figure stands as `path-mtu`, the row says `prober: ike`, and `ike-confirmed` carries the size sent. No exchange is ever asked above the ICMP figure (A-6): that figure is what the path carried whole for ICMP, so a larger size is exactly the DF-clear copy a fragment-dropping path loses | `probesPerSizeMax` = 3 exchanges |
| The size sent | the engine sends the largest datagram the SA's cipher suite produces at or below the size asked, never above (a CBC suite sends on a 16-octet grid, an AEAD suite reaches every size), and names it in the answer. `ike-confirmed` is the largest size that FIT as sent (`ikeProber.fitOctets`): asked 1400 on a CBC SA, the exchange leaves at 1392, and a fit keeps `path-mtu` 1400 (the exchange tested nothing above 1392, so it refuted nothing) with `ike-confirmed` 1392 and a caution note saying IKE confirmed the path down to 1392 | none: the rounding costs no exchange |
| A rekey in flight | a probe the peer's IKE rekey retires is answered `rekeyed` with the size it sent (`retirePendingProbe`, `engine/probe.go`): the exchange counts, and the size is asked again on the new SA, up to `probesPerSizeMax` like a silence (AC-10, R-5) | one exchange per rekey |
| The descent | a figure that is too big is REFUTED: `pathSearch.refine`, the same ladder-then-bisect search the ICMP path runs, descends from a bracket whose top is the ICMP figure, and the size it finds replaces the ICMP figure as `path-mtu` (equal to `ike-confirmed`), with an info note naming both figures | `ikeExchangesPerRunMax` = 16 exchanges per run, confirm included (the Boundary row: 1..16) |

Each exchange holds the SA's request window (RFC 7296 Section 2.3), so no DPD,
Delete or rekey leaves while one is out: exchanges are what a run spends on a
live tunnel, and the budget of 16 is what bounds how long DPD is held off. The
engine keeps its own budget, the ordinary retransmit schedule, which bounds how
long ONE exchange stays outstanding. The two are not one number because they
bound different things.

An IKE `too-big` is the DF copy drawing no answer and the DF-clear copy being
answered. Unlike an ICMP refusal, it can be a lost DF copy (a drop, or a
strongSwan peer in IKE_REKEYED dropping the request), so `attempt` retries it
the way it retries a silence: RFC 4821 Section 7.6.4 and RFC 8899 Section 5.1.3
apply to both probers, the same size is asked again, and only the third
`too-big` is believed (AC-3; `TestIKEProbeRetriesTooBigBeforeBelievingIt`).

A budget spent after a size fitted is a coarser figure, not a missing one: the
largest size the peer answered whole is a floor the path is proven to carry,
which is what a tunnel is sized to. The row reports it as the IKE figure and a
caution note carries the bracket the search stopped inside. A budget spent
before any size fitted leaves the ICMP figure, unconfirmed, with the budget
named in `ike-declined`.

**Stop at the first silence.** An `sa-failed` outcome ends the IKE attempt for
that tunnel at once (`ikeProbeStopAtFirstSilence`, true, read by `ikeProber`
and never by the ICMP path): no smaller size is asked, the row keeps the ICMP
figure with `prober: icmp` and `ike-declined: sa-failed at <size> octets`, and
a caution note says the figure is unconfirmed (AC-13). The reason is stated
plainly: on a path that drops IP fragments, a probe can take the tunnel down
the way any IKE request larger than the path would. The DF copy is too big,
the DF-clear copies are fragmented and lost, and after the full retransmit
budget the SA is deemed failed (RFC 7296 Section 2.1) and re-established by the
owner loop. The engine gains no probe-aware exit, because a request forgotten
while its SA runs is the third exit Section 2.1 does not offer. The mitigation
is this module's: confirm-first means a size the path carries whole is answered
on the DF copy and never reaches a DF-clear copy, and stop-at-first-silence
means one run fails a tunnel at most once. Owner ruling (a), 2026-09-16.

**The caveat rules.** Each measured row carries its own `caveats`. An ICMP
figure carries the ICMP optimism caveat. An authenticated IKE reply confirms
the send path of the padded exchange. When outbound ESP uses IP protocol 50,
the caveat names the IKE socket that sent the request. This is UDP/500 for a
plain exchange and UDP/4500 for one carrying the four-octet Non-ESP Marker.
A MOBIKE initiator can use the marked socket on an untranslated path and keep
sending bare ESP. A middlebox can treat either IKE path differently from ESP.

The IKE row carries no caveat when the confirmed exchange and outbound
ESP-in-UDP used the same local and remote addresses and ports. If IKE moved
before the child, the row reports their different UDP paths. If the engine
could not compare the paths, the caveat says so. Each comparison belongs to
the exchange that supplied `ike-confirmed`. The run's own `caveats` holds the
ICMP caveat while any figure in the payload is ICMP-measured, the reference
included.

Each IKE request carries the address ICMP measured. The owner compares it with
the SA's current destination before sending. A change returns `target-moved`
and the row keeps its original ICMP measurement. If an exchange already in
flight is retransmitted to the new address, it counts as spent and cannot
confirm the old address.

`probes` keeps its meaning on every row: the ICMP probes sent. The IKE
exchanges are the row's `exchanges`, present for a target with a live SA once
the ICMP search measured, and 0 when the IKE prober declined before sending
(a refusal by name builds nothing, and so does an empty leaf).

`TestIKEProbeConfirmsThenDescends`, `TestIKEProbeSAFailedEndsTheRun`,
`TestIKEProbeNeverExceedsTheCeiling`, `TestIKEProbeUnregisteredIsNotSilence`,
`TestMeasurementRowNamesTheProber` and `TestIKEExchangeBudgetBoundary`
(`run_test.go`) drive the module over a scripted `ikeprobe.Prober` in the leaf;
the engine's exchange is proven on its own page.

<!-- source: internal/component/mtu/cmd/search.go -- searchPathMTU, pathSearch, wireProber, runProbeBudget -->
<!-- source: internal/component/mtu/cmd/search.go -- ikeProber, ikeExchangesPerRunMax, ikeProbeStopAtFirstSilence, ikeWireMax -->
<!-- source: internal/component/mtu/cmd/run.go -- measureByIKE, declineIKE, caveats, icmpCaveat, ikePlainPathCaveat, ikeMarkedPathCaveat -->
<!-- source: internal/component/mtu/cmd/search_test.go -- fakePath, the search tests -->
<!-- source: internal/component/mtu/cmd/search_integration_linux_test.go -- the clamped path, dropRouterICMPErrors -->

## The ESP overhead

Every octet ESP adds to a packet is derived from the Child SA as the inventory
reports it INSTALLED: the negotiated transform, the mode, the encapsulation
and the endpoint family. Nothing is assumed from the configuration, which is
what lets Ze compute what the ported tool had to hardcode.

| Part | Octets | Comes from |
|------|--------|-----------|
| outer IP header | 20 for an IPv4 endpoint, 40 for IPv6 | the family of the installed remote address |
| UDP header | 8 when outbound ESP uses UDP, else 0 | `Tunnel.OutboundUDPEncap` |
| ESP header | 8 (SPI and Sequence Number) | RFC 4303 Section 2 |
| IV | 8 for AES-GCM (RFC 4106 Section 3.1), ChaCha20-Poly1305 (RFC 7634 Section 2) and 3DES (RFC 2451 Section 2.1); 16 for AES-CBC (RFC 3602 Section 3); none for NULL | `crypto.EncryptionID.ESPWireSizes`, from the cipher metadata |
| ICV | 16 for AES-GCM and ChaCha20-Poly1305; otherwise the integrity transform's truncated MAC: 12, 16, 24 or 32 for HMAC-SHA-1, -256, -384, -512 | `crypto.AEADICVOctets` for an AEAD cipher, `crypto.LookupESPIntegrity` and its `TruncatedLength` otherwise |
| alignment block | 4 for AES-GCM, ChaCha20-Poly1305 and NULL (RFC 4303 Section 2.4); 8 for 3DES (RFC 2451 Section 2.4); 16 for AES-CBC | `crypto.EncryptionID.ESPWireSizes` |
| trailer | 2 (Pad Length and Next Header) | RFC 4303 Section 2 |

The diagnostic keeps no private cipher table. `ESPWireSizes` reads the existing
AEAD and ESP-only registries; AES-CBC uses the cipher implementation's block
size for both its IV and alignment. The same metadata gates
`ipsec.EncryptionImplementedESP`, so config admission and MTU advice cannot
gain different transform populations. AES-CCM has no installable ESP framing
and is refused, while its IKE software support is unchanged. The ICV stays
in the crypto AEAD/integrity registries. SHA-1 is resolved through the ESP
integrity lookup, without admitting a SHA-1 IKE PRF.

ChaCha20's four-byte salt belongs to the SA's key material, not to each
packet, and is excluded from the overhead. `TestESPOverheadPerTransform`
checks every ESP cipher/integrity combination against hand-computed sizes
over IPv4/IPv6 with and without UDP encapsulation.
`TestESPFixedCipherMTUAdvice` carries ChaCha20 and 3DES/SHA-1 through ceiling,
recommendation and MSS arithmetic in both tunnel and transport modes.

AES-GCM-128 over IPv4 without encapsulation is 20 + 8 + 8 + 16 = 52 octets,
and 60 encapsulated. A transform with no installable ESP framing, a child that is not
installed, or a mode nobody set answers `errOverheadRefused`: the tunnel is
reported as not advisable and nothing is computed from a default.

In transport mode the packet keeps its own IP header and ESP is inserted
behind it (RFC 4303 Section 3.1.1), so the outer header is the packet's own
rather than an addition. The overhead carries the mode, and the ceiling
arithmetic branches on it, so tunnel-mode arithmetic is never applied to a
transport-mode SA.

### Non-IPsec tunnel overhead

`encapOverhead` unifies ESP (`trailer: 2`, `block: 4|8|16`) with all non-IPsec
encapsulations (`trailer: 0`, `block: 1`). `deriveTunnelOverhead` reads live
dataplane state from `iface.GetTunnelInfo`, and `deriveWireguardOverhead` reads
each WireGuard peer endpoint IP from `iface.GetWireguardDevice`.

| Kind | Outer IP | Fixed headers | Total octets |
|------|----------|---------------|--------------|
| `gre` | 20 (IPv4) | 4 GRE + 4 per option (checksum, key, sequence) | 24 (base), 28 (+key), 36 (all) |
| `gretap` | 20 (IPv4) | GRE + 14 Ethernet | 38 (base), 42 (+key) |
| `ip6gre` | 40 (IPv6) | GRE + 8 RFC 2473 encap-limit (when active) | 52 (default), 44 (no limit), 56 (+key) |
| `ip6gretap` | 40 (IPv6) | GRE + 14 Ethernet + 8 encap-limit (when active) | 66 (default), 58 (no limit) |
| `vxlan` | 20 (IPv4) or 40 (IPv6) | 8 UDP + 8 VXLAN + 14 Ethernet | 50 (IPv4), 70 (IPv6) |
| `wireguard` | 20 (IPv4) or 40 (IPv6) | 8 UDP + 16 WG header + 16 Poly1305 tag | 60 (IPv4), 80 (IPv6) |
| `ipip`, `sit` | 20 (IPv4) | 0 | 20 |
| `ip6tnl`, `ipip6` | 40 (IPv6) | 8 RFC 2473 encap-limit (when active) | 48 (default), 40 (ign-encap-limit) |

Linux WireGuard caps 16-octet plaintext padding at the device MTU, so a
full-MTU packet adds zero padding octets. `deriveTunnelOverhead` refuses any
unknown kind or non-zero `OuterEncapType` (FOU/GUE) with `errOverheadRefused`.
`mtu/cmd` never retains or logs WireGuard `PrivateKey` or `PresharedKey` fields.

<!-- source: internal/component/mtu/cmd/overhead.go -- encapOverhead, deriveESPOverhead, deriveTunnelOverhead, deriveWireguardOverhead, espICVOctets -->
<!-- source: internal/component/ike/crypto/transform.go -- EncryptionID.ESPWireSizes, espOnlyEncryptionRegistry -->
<!-- source: internal/component/ike/crypto/aead.go -- aeadTransforms -->

## The arithmetic

The arithmetic runs over one unified `encapOverhead` struct for both ESP
(`trailer = 2`, `block = 4|8|16`) and non-IPsec tunnels (`trailer = 0`,
`block = 1`).

| Figure | Formula | Absent when |
|--------|---------|-------------|
| ceiling | tunnel mode: `alignDown(underlay - outer - fixed, block) - trailer`. ESP transport mode: the same over the part after the packet's own header, plus that header | never (0 when nothing is left) |
| recommended | `alignDown(ceiling + trailer - 32, block) - trailer` | the ceiling is 0, or the value lands below the inner family minimum: 1280 for IPv6 or L2 tunnels (RFC 8200 Section 5), 576 for IPv4 |
| MSS | `mtu - inner IP header - 20` | L2 tunnels (`vxlan`, `gretap`, `ip6gretap`), unaddressed L3 tunnels, or when headers leave nothing |

For dual-stack L3 tunnels (`gre`, `ip6gre`, `wireguard`), Ze inspects live
non-link-local interface addresses and WireGuard `AllowedIPs`. Any IPv6 address
or prefix selects the IPv6 floor (1280) and IPv6 MSS. Otherwise, any IPv4
address or prefix selects the IPv4 floor (576) and IPv4 MSS. Unaddressed L3
tunnels enforce the 1280-octet floor and omit `mss`.

<!-- source: internal/component/mtu/cmd/arith.go -- ceiling, recommended, mss, ipv6MinimumLinkMTU, recommendedMarginOctets -->

## The verdicts

A tunnel is classified against its interface's current MTU, in this order,
first match wins. The octets column is the figure the payload names beside
the verdict.

| Verdict | Condition | Octets | Command |
|---------|-----------|--------|---------|
| `down` | the interface is down | none | none |
| `no-usable-mtu` | no recommended value exists | none | none |
| `oversized` | `current > ceiling` | the excess, `current - ceiling` | `set interface <kind> <name> mtu <recommended>` (`xfrm`, `tunnel`, or `wireguard`) |
| `tight` | `current > ceiling - 32` | the spare, `ceiling - current` | the same |
| `under-utilized` | `current != recommended` | the gain, `recommended - current` | the same |
| `ok` | otherwise | none | none |

`no-usable-mtu` is tested before `oversized` on purpose: with no safe value
the current size is beside the point, and falling through would put the
absent value into the remediation list.

The run verdict folds the tunnel verdicts and the notes, first match wins:
any `oversized` or `no-usable-mtu` is `action-needed`; any `tight` or `down`
is `check`; a fault note found outside the tunnel table is `action-needed`,
because a PMTU blackhole in the counters must not sit under an ok; no tunnels
is `no-tunnels`; the rest, `under-utilized` included, is `ok`. The ported
tool's first rung, DO NOT APPLY for a non-standard ESP proposal, has no
counterpart: a transform the arithmetic refuses is a fault note for that one
tunnel, and every other tunnel's figures stay valid.

<!-- source: internal/component/mtu/cmd/verdict.go -- tunnelVerdict, classifyTunnel, runVerdictOf -->

## The underlay advice

The reference measurement is what makes the advice decidable. The matrix is a
pure function of the underlay interface's current MTU, the tightest path
measured to any peer, and the reference measurement when one answered. There
is no `current < tightest` row: a probe larger than the interface MTU is
refused by the local kernel and never leaves the box.

| Outcome | Condition | Severity | Command |
|---------|-----------|----------|---------|
| `unreadable` | no underlay interface, or its MTU could not be read | caution | none |
| `capped-by-interface` | `current == tightest` and `current != 1500` | caution | none |
| `at-standard` | `current == tightest == 1500` | information | none |
| `undecidable` | `current > tightest` and no reference answered | caution | none |
| `not-clamped` | `reference >= current` | information | none: lowering the interface would cost octets on every other destination |
| `circuit-clamped` | `reference == tightest` | caution | `set interface <kind> <name> mtu <reference>` |
| `two-clamps` | otherwise | caution | `set interface <kind> <name> mtu min(reference, tightest)`, to confirm with a third address |

The command is spelled with the underlay's own interface list, `kind`: a physical port is `ethernet`, the functional tests' veth is `veth`, a bridge is `bridge`. A link type the schema holds no list for (`kind` absent, or the loopback) earns the value in the note and no command, and the note says so, because `set interface ethernet br0 mtu 1400` would create an ethernet block rather than size the bridge.

<!-- source: internal/component/mtu/cmd/verdict.go -- underlayOutcome, adviseUnderlay, underlayCommand -->

## The local state

Three facts about the box are reported beside the measurements, each read
through a producer that says so when it cannot answer.

| Fact | Read through | Finding |
|------|--------------|---------|
| the fragmentation counters, as ABSOLUTE values since boot | the vendored `procfs` parse of `/proc/self/net/snmp` and `snmp6`, the same parse the telemetry collector reads as rates | `IpFragOKs` or `Ip6FragOKs` non-zero: caution; `IpFragFails` non-zero: fault, a PMTU blackhole in progress; `IpReasmFails` or `Ip6ReasmFails` non-zero: caution; all zero: one information note |
| `net.ipv4.tcp_mtu_probing` | `sysctl.Read`, the sysctl component's one exported read | 0, the Linux default: information; 1 and 2: nothing |
| the kernel's cached path MTU for a destination | `probe.KernelPathMTU`, before the run probes it | a cached value that differs from the measurement: caution, naming `net.ipv4.route.mtu_expires` when it could be read; one that agrees: information, unless the run was exhaustive |

A counter the kernel does not report is `errCounterAbsent`, a sysctl value
outside `0..2` is an error, and a cache the kernel does not hold is no note:
none of the three is a zero.

<!-- source: internal/component/mtu/cmd/state.go -- readFragmentationCounters, tcpMTUProbing, pathMTUCacheFinding -->
<!-- source: internal/component/sysctl/backend.go -- Read -->

### The local-state dependency check

`ze doctor` runs the check `mtu-local-state` before an operator's first run. It
calls the two readers above, `readFragmentationCounters` over `/proc` and
`readTCPMTUProbing` over the sysctl component, through the same functions the
run takes, so it answers for the code path `show mtu` uses. Each reader that
fails is one warning with the code `doctor-mtu-local-state`, naming the source,
its error and the finding the run then reports as unreadable. Both readers
passing is silence. The check does not stop a measurement: a run on a box that
fails it still probes and still sizes, and only the local-state findings are
missing. The ICMP socket the probes need is the probe layer's own check,
`checkICMPProbeSocket` (`internal/core/probe/doctor.go`), and is not repeated
here. The check is registered by `register.go` beside the RPC, in the
`PreConfig` phase, so it runs on a build with no configuration loaded.

<!-- source: internal/component/mtu/cmd/doctor.go -- checkMTULocalState, localStateMessage -->
<!-- source: internal/component/mtu/cmd/register.go -- diagnostic.RegisterDoctorCheck -->

## Tests

| Test | Proves |
|------|--------|
| `TestESPOverheadPerTransform` | every transform pair the registries can negotiate has a hand-computed overhead, over both families with and without UDP (A-2, AC-2, AC-3) |
| `TestESPOverheadUnknownTransformRefuses` | an unknown transform, an uninstallable one, and an uninstalled child are refused, never defaulted |
| `TestCeilingAlignsAndSubtractsTrailer` | the ceiling at hand-computed values in both modes |
| `TestRecommendedAbsentBelowMinimumLinkMTU` | 1280 and 576 are the last valid values; 1279 and 575 are absent |
| `TestVerdictThresholds` | each verdict at its exact boundary (A-5) |
| `TestVerdictOrderNoUsableMTUBeforeOversized` | a tunnel with no safe value is never merely oversized and earns no command (AC-6) |
| `TestUnderlayAdviceMatrix` | every row of the advice matrix (AC-12, AC-13, AC-14) |
| `TestFragmentationCountersAreAbsoluteWithSeverities` | the counters are the file's values, with the severities above (AC-20) |
| `TestReadAnswersTheKernelValueOrSaysWhy` | `sysctl.Read` answers through the one key-to-path mapping and errors on an absent key |
| `TestDoctorMTULocalStateReportsEachUnreadableSource`, `TestDoctorMTULocalStateSilentWhenBothRead` | the `mtu-local-state` check, run through `diagnostic.DoctorChecksForPhase`: one warning with the code `doctor-mtu-local-state` per reader that fails, and none when both read |
| `TestShowMTUReachesTheHandler` | `show mtu` reaches `handleShowMTU` through the registered RPC and answers a document with a status |
| `TestShowMTUHostMeasuresOneAddress` | `show mtu host <address>` measures that address and answers its path MTU (AC-1) |
| `TestShowMTUPayloadRendersAsJSON` | the payload goes through `\| json` unrefused with kebab-case keys |
| `TestShowMTUHostRunHasNoTunnelSection`, `TestShowMTUOversizedTunnelGetsACommand`, `TestShowMTUTightAndOKTunnels`, `TestShowMTUNoUsableMTUHasNoCommand`, `TestShowMTUUnmeasurablePeerIsAssumed`, `TestShowMTUExhaustiveBypassesTheCache`, `TestShowMTUUnderlayAdvice`, `TestShowMTUTransportModeUsesTransportArithmetic`, `TestShowMTUProbesTheInstalledEndpoint`, `TestShowMTUNoInventoryIsNotZeroTunnels`, `TestShowMTUEveryPipeRendersOnePayload`, `TestShowMTUFragmentationCountersAreAbsolute`, `TestShowMTUDownAndUnboundTunnelsAreListed`, `TestShowMTUDFGateFailureStopsTheRun`, `TestShowMTUDetailListsEveryProbe` | the run through the handler over fakes (`run_test.go`): AC-1, AC-2, AC-4 to AC-7, AC-11 to AC-14, AC-16 to AC-20, the assumed path, the not-sized shapes, the DF gate and the detail view |
| `TestResolveIfIDReadsTheBoundInterface` (`ike/engine`) | a peer's `vti bind` installs its Child SA with the bound xfrm interface's `if_id`; a binding to no interface is refused |
| `show-mtu-host.ci`, `show-mtu-exhaustive.ci`, `show-mtu-json.ci`, `show-mtu-no-ipsec-component.ci`, `show-mtu-oversized-tunnels.ci` (`test/plugin/`) | the run over real namespaces: a clamped path measured (AC-1), a poisoned route MTU bypassed under `exhaustive` (AC-11), the document shape (AC-19), a registered inventory with no tunnel (AC-18, registered half), and two bound aes128gcm tunnels sized oversized with the circuit-clamped underlay advice (AC-2, AC-4, AC-13, AC-15, AC-17) |
| `TestShowMTUHostAnswersForTheInstance`, `TestShowMTUInInstanceNeedsAHost`, `TestLiveEstimateIsAskedInTheInstance` | the instance form: the three reads of a path come from the instance, a run without `host` is refused before any probe, and the bare command does not change |
| `TestShowMTUInInstanceUsesItsTable` (`instance_integration_linux_test.go`) | on a real VRF device, one address with another path MTU in each table: 1300 in `red` and 1400 in the main table, and nothing measured in an instance with no device |
| `TestShowMTUHostRefusedByTheGrammar` | the host leaf's definition refuses `300.1.1.1` and accepts both families |
| `TestMTUCmdSchemaOwnsShowMTU` | the dedicated module declares the whole surface |
| `TestReportedMTUConfirmedOnTheWire`, `TestSearchLadderThenBisect`, `TestSearchDoesNotMoveBoundsOnSingleSilence`, `TestSearchUnmeasurable`, `TestSearchExhaustiveDiscardsTheReport` | the search, over a model of a path (AC-7 to AC-11) |
| `TestSearchClampedPathViaICMP`, `TestSearchFilteredPathLadderThenBisect`, `TestSearchExhaustiveBypassesPoisonedCache` | the wire prober against a Linux router (AC-1, AC-8, AC-9, AC-11) |
| `TestNonIPsecTunnelOverheadExact`, `TestNonIPsecTunnelOverheadRefusesUnknownOrFOU` | exact non-IPsec tunnel and WireGuard overheads plus exact-or-reject refusals for unknown kinds and FOU/GUE |
| `TestShowMTUSizesNonIPsecTunnelsAndWireguard`, `TestShowMTUWireguardMultiPeerUsesTightestCeiling`, `TestShowMTUNonIPsecEdgeCasesNotProbedOrDown`, `TestShowMTUNonIPsecWorksWithoutIPsecInventory` | non-IPsec tunnel and multi-peer WireGuard sizing, shared-remote dedup, edge-case isolation, and `!ze_ike` runs |
| `TestShowMTUNonIPsecClampedPathIntegration` (`non_ipsec_integration_linux_test.go`) | real Linux kernel keyed GRE and VXLAN links sized over a 1400-octet clamped path inside `userns.Enter` |
| `show-mtu-non-ipsec-tunnels.ci` (`test/plugin/`) | live daemon configuring keyed GRE and VXLAN over the clamped path and answering oversized verdicts with `set interface tunnel` commands |

<!-- source: internal/component/mtu/cmd/mtu_test.go -- the wiring tests -->
