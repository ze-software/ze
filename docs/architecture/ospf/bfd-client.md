# BFD client integration for OSPF

How OSPF subscribes to the in-process BFD engine so that a Down event tears the
adjacency down inside the BFD detection window instead of the
`RouterDeadInterval` window. The BFD engine itself is in
`docs/architecture/bfd.md`.

## Decisions

- **A protocol reaches the BFD engine through an in-process registry, not a text
  protocol.** The BFD API package holds an atomic pointer to the live service,
  published when the plugin starts and cleared on shutdown. A client imports
  only that leaf package and reaches the engine in one atomic load. A dispatch
  round trip would add marshalling to every subscribe, unsubscribe and release.
  <!-- source: internal/component/bfd/api/registry.go -- SetService, GetService -->
- **The client is nil-safe by design.** A configuration that opts in while the
  BFD plugin is absent logs a warning and opens no session. BFD is additive: a
  missing BFD plugin never blocks the protocol.
  <!-- source: internal/plugins/ospf/bfd_client.go -- startBFDSession, bfdNeighborFull -->
- **An interface `bfd` block does not start the BFD plugin; the top-level `bfd`
  container does.** The BFD-owned module `internal/component/bfd/client/ospf/yang/ze-bfd-ospf-conf.yang`
  augments `container bfd` (presence container with `enabled` defaulting to `true`
  and optional `profile` referencing `bfd-profile`) onto all twelve OSPF interface
  paths across default and named instances, matching BGP and static routes.
  The plugin owns the `bfd` config root, and config-path
  auto-load matches top-level roots only, so `ospf { interfaces { interface uplink
  { bfd { } } } }` alone would leave the service unpublished. Such a
  configuration is refused instead: at commit, at reload and at startup, an OSPF
  interface that opts into BFD while the `bfd` section is absent or sets
  `enabled false` fails `api.CheckOptIns`, and an interface whose `bfd { profile }`
  names an undefined or passive profile fails `api.CheckProfile` (single-hop
  RFC 5881 Section 3). The
  registration reads the `bfd` root so the check sees it. A configuration that
  wants OSPF BFD also carries `bfd { enabled true; }` (and any named profile under
  `bfd { profile <name> { ... } }`), as the `ospf-bfd-frr`
  interop scenario does. OSPFv3
  also needs `bind-v6 true` in that container: it defaults to false, and without
  it the loop holds only an IPv4 socket, so the BFD service refuses every
  session for an IPv6 neighbour with an error naming `bfd { bind-v6 true; }`
  (`ospfv3-bfd-frr` sets both).
  <!-- source: internal/component/bfd/client/ospf/yang/ze-bfd-ospf-conf.yang -- OSPF interface BFD augment -->
  <!-- source: internal/component/plugin/server/startup_autoload.go -- getConfigPathPlugins -->
  <!-- source: internal/component/bfd/register.go -- init -->
  <!-- source: internal/component/bfd/bfd.go -- newTransport -->
  <!-- source: internal/component/bfd/bfd.go -- pluginService.EnsureSession, errBfdIPv6NotBound -->
  <!-- source: internal/plugins/ospf/bfd_client.go -- checkBFDOptIns, checkBFDOptInsWithPath -->
  <!-- source: internal/plugins/ospf/register.go -- registerOSPF, runOSPFEngine -->
  <!-- source: test/ospf/ospf-bfd-config.ci -- OSPFv2/OSPFv3 interface BFD config validation -->
  <!-- source: test/ospfv3/ospfv3-bfd-config.ci -- OSPFv3 interface BFD config validation -->
- **One long-lived subscriber goroutine per session, never one per event.** It
  drains the state-change channel until the client stops it or the engine closes
  the subscription. This follows `ai/rules/goroutine-lifecycle.md`.
- **Only a path failure tears the adjacency; AdminDown does not.** RFC 5882
  Section 4.2: "If a BFD session transitions from Up state to AdminDown, or the
  session transitions from Up to Down because the remote system is indicating
  that the session is in state AdminDown, clients SHOULD NOT take any control
  protocol action." A local `AdminDown`, and a `Down` whose
  `api.StateChange.RemoteAdminDown` is set, are logged at debug and change no
  OSPF state: one end switched BFD off, and the path may be fine. A `Down` of a
  BFD session that was not Up before changes none either
  (`api.StateChange.PathFailed`, RFC 5882 Section 3.3). A move from Up to `Down`
  (detection time expired, neighbor signaled Down) declares the neighbor down
  (Section 4.2.1), and so does a `Down` whose previous state is unknown. So does a
  change in any state that carries `MissedPathFailure`: the engine discarded an
  earlier failure because this client was behind. The client therefore asks
  `PathFailed` before it looks at the state. A path that really fails while BFD is off still drops the adjacency on
  the RouterDeadInterval, the independent liveness detection Section 3.2
  assumes. The check names each state explicitly, because a future state value
  is not readable as "link down" by a range comparison.
- **A BFD engine that stops detaches the client and leaves the adjacency up.**
  The engine closes every subscriber channel when it stops, and the session
  goes with it. The subscriber detaches its client, releasing nothing, so the
  neighbor's next transition to Full asks the service again. OSPF takes no
  action, as for BFD switched off (RFC 5882 Section 4.2), and the
  RouterDeadInterval still guards the adjacency. The client logs a warning that the neighbor now runs on its
  Hello and Dead timers, at debug level instead when the daemon is stopping.
  <!-- source: internal/plugins/ospf/bfd_client.go -- runBFDSubscriber -->
- **The Down handler drives the existing neighbor-down seam**, not a private
  state transition. Reusing it makes a BFD-driven teardown behave exactly like
  an operator-driven one: same logging, same events, same metrics.
- **The IPv6 divergence is the request builder alone, and both builders scope
  sessions to the engine's network instance.** The BFD engine already
  carries an IPv6 single-hop session end to end, with
  `IPV6_UNICAST_HOPS=255` on transmit and the `IPV6_RECVHOPLIMIT` control
  message for the receive-side GTSM check. OSPF adds NO transport code: only the
  link-local address pair differs from the IPv4 on-subnet pair. Both
  `bfdRequestForNeighborInVRF` and `bfdRequestForNeighborV6InVRF` populate
  `api.SessionRequest.VRF` from `engine.bfdVRF()` (empty for the default
  instance, instance name for a named network instance) so OSPF BFD sessions in
  a named VRF open on that VRF's BFD loop with no extra leaf on the OSPF
  interface.
  <!-- source: internal/plugins/ospf/bfd_client.go -- engine.bfdVRF, bfdRequestForNeighborInVRF -->
  <!-- source: internal/plugins/ospf/bfd_client_v6.go -- bfdRequestForNeighborV6, bfdRequestForNeighborV6InVRF -->
  <!-- source: internal/component/bfd/transport/dual.go -- Dual -->

## Traps

- **The BFD single-hop session uses GTSM with hop limit 255. Base OSPFv3
  multicast uses hop limit 1.** The two are independent. Do not unify them. See
  `ospfv3-3-ipv6-transport.md` for why OSPFv3 multicast must stay at 1.
- **The BFD state enum has `AdminDown = 0` and `Down = 1`.** These are RFC 5880
  wire values and cannot be renumbered, so a zero value is a meaningful state
  and not an absent one.
- A dual-family transport shares one device value, and `SO_BINDTODEVICE` applies
  identically to both families.
