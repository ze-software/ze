# OSPFv3 raw IPv6 transport

`internal/plugins/ospf/v3/transport` opens the per-interface raw IPv6 protocol-89
sockets, joins `ff02::5` and `ff02::6`, and carries OSPFv3 datagrams to and from
the engine. It adds the one responsibility the OSPFv2 transport does not have:
it finalizes the address-bound checksum on transmit.

## Decisions

- **Mirror the OSPFv2 orchestrator shape and swap only the socket internals.**
  The per-interface registry, the iface event subscription, the rescan backstop
  and the link lifecycle are the same, so the engine wiring matches OSPFv2. The
  IPv6 divergences are confined to the backend and three orchestrator points:
  the raw packet gains a destination and a hop limit, send takes an explicit
  source, and the receive loop demultiplexes the Instance ID.
  <!-- source: internal/plugins/ospf/v3/transport/transport.go -- Transport, SendPacket -->
- **`golang.org/x/net/ipv6.PacketConn`, not raw syscalls.** The in-tree IPv6
  multicast pattern already uses it with `JoinGroup` and a per-packet control
  message. An IPv6 raw socket delivers the upper-layer payload with NO IP header
  to strip, unlike the OSPFv2 IPv4 raw socket. The source comes from `ReadFrom`,
  and destination, ifindex and hop limit come from the control message.
  <!-- source: internal/plugins/ospf/v3/transport/backend_linux.go -- open, readLoop -->
- **The transport finalizes the checksum and binds the send source.** RFC 5340
  Appendix A.3.1 binds the checksum to the IPv6 source and destination, the
  codec leaves the field zero, and only the transport knows the on-wire source.
  Send computes the checksum and sets the same link-local address in the control
  message, so the kernel emits from exactly the address the checksum covers.
- **Kernel checksum offload was rejected.** `SetChecksum(true, 12)` is the
  canonical Go idiom and would remove the source-match risk, and the always-on
  socket option cannot leave the checksum zero for RFC 7166 signed packets.
  User-space finalization also reuses the golden-tested codec.
- **The transport owns the Instance ID demultiplex (RFC 5340 Section 4.2.1).**
  Instance ID is a per-interface receive filter. The engine supplies it when it
  enables an interface, and the receive loop reads header byte 14 and drops a
  mismatch. It is the only header field the transport reads. Version, area and
  checksum stay in the engine.
  <!-- source: internal/plugins/ospf/v3/packet/header.go -- PeekInstanceID -->
- **OSPFv3 is "our OSPF" for the operator: it reuses the `ze_ospf_*` metric
  series and does not fork a `ze_ospfv3_*` namespace.** The registry is
  get-or-create by name, so the two transports share one series and the
  `interface` and `network_instance` labels (`default` for the default instance,
  VRF name for named instances) distinguish the traffic. Named-instance OSPFv3
  transports also subscribe to table-filtered
  `instance-addr-added`/`instance-addr-removed` events (rather than default
  `addr-added`/`addr-removed`), reopen via `vrffollow` when their kernel VRF
  device is recreated, and delete their gauge label cells via
  `DeleteInstanceGauges` when the VRF retires.
  <!-- source: internal/plugins/ospf/v3/transport/metrics.go -- metrics -->
  <!-- source: internal/plugins/ospf/v3/transport/transport.go -- SetNetworkInstance, DeleteInstanceGauges -->
  <!-- source: internal/plugins/ospf/vrf_runtime.go -- vrfOSPF.onVRFDevice -->
- **A panic in an interface's receive path ends that interface, never the
  process.** As in OSPFv2, each interface has two receive tasks: the backend's
  socket reader (`linuxInterface.readLoop`, task `interface-read`) and the
  transport's fan-in (`Transport.rxLoop`, task `interface-fan-in`). Each defers
  the shared `taskguard` boundary at its top, so the panic is logged at ERROR,
  counted in `ze_task_panics_total{component="ospfv3",task}` and written as a
  crash record that `ze show crashes` lists. The component label is `ospfv3`,
  not `ospf`, because one interface can run both transports and the operator
  needs to know which reader failed. The interface then leaves OSPFv3 through
  its ordinary link-down path (its neighbors go Down), and the 30-second rescan
  reopens it; the other interfaces keep receiving. A reader that ends for any
  other reason takes the same path (`receiveEnded`).
  <!-- source: internal/plugins/ospf/v3/transport/panic_guard.go -- receivePanics, receiveEnded -->
  <!-- source: internal/plugins/ospf/v3/transport/backend_linux.go -- readLoop -->
  <!-- source: internal/plugins/ospf/v3/transport/transport.go -- rxLoop, linkDown -->
- **A socket is secured before it is read.** `HandleLinkUp` opens the socket, runs the
  callback `SetSecurer` registered, drops what the socket received so far, joins
  `ff02::5`, and then starts the reader. An error keeps the interface closed for the
  rescan. `InterfaceSource` and `InterfaceSocket` answer for the interface while the
  callback runs. A close takes the socket away before the down callback runs, and one
  lock orders a close and the open after it. RFC 4552 IPsec is the user
  ([ospf-ext-16-ipsec-auth.md](ospf-ext-16-ipsec-auth.md)).
  <!-- source: internal/plugins/ospf/v3/transport/transport.go -- SetSecurer, publish, InterfaceSocket, linkDown -->
  <!-- source: internal/plugins/ospf/v3/transport/backend_linux.go -- Recv, DiscardQueued -->
- **An interface that moves to a new control device rebinds in place without
  dropping adjacencies.** On `HandleLinkUp` and `RescanInterfaces`, when an
  already-open interface's `ControlIndex` changes (for example a recreated VPP
  linux-cp TAP), `rebindIfMoved` leaves the old socket open while it: (1) fires
  `OnInterfaceRebinding` so the engine preserves the active Interface ID in
  `grInterfaceID`; (2) opens the new socket on the new ifindex and runs
  `SetSecurer` (`stateLocked` resolves `opening` first so `InterfaceSocket` and
  `InterfaceSource` protect the new socket), `DiscardQueued`,
  `JoinAllSPFRouters` (`ff02::5`), and `JoinAllDRouters` (`ff02::6`) if active
  before starting the new reader; (3) registers the new state under `mu`, closes
  the old `stop` channel, and closes the old socket (so `receiveEnded` never
  calls `OnInterfaceDown`); and (4) invokes `OnInterfaceMoved` after retirement
  so old-ifindex IPsec policies are removed only after the old socket is closed.
  If `ControlIndex` or open/securer fails, the old handle stays open and no
  down callback runs.
  <!-- source: internal/plugins/ospf/v3/transport/backend_linux.go -- linuxBackend.ControlIndex, resolveOSPFv3Interface -->
  <!-- source: internal/plugins/ospf/v3/transport/transport.go -- Transport.HandleLinkUp, Transport.rebindIfMoved, Transport.publishRebind, Transport.OnInterfaceRebinding, Transport.OnInterfaceMoved, Transport.OnRebindFailed, Transport.stateLocked -->
  <!-- source: internal/plugins/ospf/v3/transport/panic_guard.go -- receiveEnded -->
- **An interface that has a new link-local on the same control device closes
  and opens again.** What secured the
  interface named the address it had then, and a neighbor sends to the address that OSPFv3
  sends from. At each address event and each rescan, `closeMoved` skips interfaces
  whose control device moved or is temporarily missing (leaving those to `rebindIfMoved`),
  and otherwise compares the address the interface was secured with to the source it uses
  now, and then to the addresses of the interface. The source can change while the old address is still there, when two
  link-locals were in Duplicate Address Detection at the open. An interface that has no
  usable link-local, or whose addresses cannot be read, keeps its socket. Every lookup uses
  the interface's name in the configuration and not the kernel's name, because the
  `os-name` selector can cross the two.
  <!-- source: internal/plugins/ospf/v3/transport/transport.go -- closeMoved, controlIndexChangedOrMissing, moved, InterfaceSource -->
  <!-- source: internal/plugins/ospf/v3/transport/backend_linux.go -- SourceGone, LinkLocalSource -->
  <!-- test: internal/plugins/ospf/v3/transport/source_gone_linux_test.go -- TestOSPFv3SourceGone, TestOSPFv3SourceFollowsTheConfiguredName -->
- **A received packet says when its socket closed.** The receive queue is one for all
  interfaces and outlives each socket, so a packet can wait in it while its interface closes
  and opens again with IPsec. `RawPacket.Closed` closes with the socket, and the engine drops
  a packet for which `Stale` answers true.
  <!-- source: internal/plugins/ospf/wire/rawpacket.go -- RawPacket, Stale -->
  <!-- source: internal/plugins/ospf/panic_guard.go -- receivePackets -->
- **A rescan logs a lasting failure once.** The first caller of an open gets its error. The
  rescan tries again every 30 seconds and logs an error only when it is not the one of the
  attempt before.
  <!-- source: internal/plugins/ospf/v3/transport/transport.go -- RescanInterfaces, noteOpen -->
- **No interface opens after `Close`.** An open that is in progress ends with the socket
  closed and its protection taken off, so `Close` waits only for tasks that end.
  <!-- source: internal/plugins/ospf/v3/transport/transport.go -- Close, wantedLocked -->
  <!-- test: internal/plugins/ospf/v3/transport/secure_lifecycle_test.go -- TestOSPFv3TransportCloseDuringASecurer -->

## Traps

- **FRR `ospf6d` drops a received multicast OSPFv3 packet whose IPv6 hop limit
  is not exactly 1**, citing RFC 5340 Appendix A.1. Sending a GTSM hop limit of
  255 makes FRR discard every Hello and no adjacency forms. Hop limit 1 is
  mandatory for interop. Base OSPFv3 does not use GTSM, which is BFD behaviour.
  The link-local source provides the on-link confinement.
- **The address-bound checksum reproduces the "self-consistent but wrong at a
  real peer" failure class unless the on-wire source is bound.** If the
  pseudo-header source differs from the source the kernel selects, every packet
  fails verification at the peer while a same-host veth round-trip can still
  pass. The test asserts the PEER verification.
- **The IPv6 link-local source can lag link-up by about one second, because of
  Duplicate Address Detection.** An open that finds no `fe80::` source returns a
  no-link-local error and is retried by the periodic rescan and by the
  address-added event. The IPv4 sibling never had this wrinkle.
