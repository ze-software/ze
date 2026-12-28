# OSPFv3 IPsec authentication

RFC 4552 manual-keyed IPsec AH and ESP for OSPFv3, as a separate path from the
in-packet RFC 7166 authentication trailer. Kernel XFRM state and policy are
wired onto the OSPFv3 IPv6 transport, with per-interface SPI and key config.
This path is Linux-only.

## Decisions

- **One transport-mode security association per OSPF destination, all on the
  interface's one SPI and key.** The kernel resolves a transport-mode state by
  the destination of the flow and nothing widens that: `xfrm_state_find` demands
  the state's own `id.daddr` equal it, and `__xfrm6_state_addr_check` wildcards
  the SOURCE alone. So every state carries source `::`, one destination, the
  reqid that binds it to the policies, and the `{::/0, ::/0, proto 89}` selector
  that keeps non-OSPF flows off it. RFC 4552 Section 7 gives them all the same
  SPI and key, because IKE cannot key a multicast group and every router on the
  link has to read what any other sent.
  <!-- source: internal/plugins/ospf/ipsec_install.go -- ipsecInstaller, buildIPsecSA -->
- **Three states when the interface opens, one more for each neighbor.**
  `ff02::5` and `ff02::6` carry what this router multicasts and what arrives
  addressed to the groups, so each serves both directions and is installed with
  no direction. The interface's own link-local is the destination of every
  unicast Database Description, Link State Request, Link State Update and
  acknowledgement a neighbor sends this router, and is inbound. A neighbor's
  link-local is where this router unicasts the same exchange back, so it is
  outbound, and it is known from the neighbor's first Hello and not before.
  <!-- source: internal/plugins/ospf/ipsec_install.go -- buildIPsecInterfaceSAs, installLocked -->
- **The neighbor state follows the adjacency, through the interface state
  machine's neighbor sink.** `nsmAdapter` is that sink. Its `NeighborHello`
  installs the neighbor's outbound state BEFORE it runs the neighbor state
  machine, because the machine sends the first Database Description inline and
  the kernel drops a packet whose policy resolves no state (RFC 4552 Section 9:
  "the routing module must install the corresponding SPD/SAD entries before
  starting these exchanges"). Every Hello repeats the call and a neighbor already
  keyed at the same address costs one map lookup; a neighbor that moved to a
  different link-local has its stale state removed first. `NeighborDown` removes
  the state on every drop the machine performs, the dead-interval expiry
  included, and `InterfaceDown` removes every neighbor's when the machine
  restarts on a config change. On a link-down the engine removes the whole
  interface first, neighbor states included. The IPv4 family and a virtual link
  carry no installer in their sink.
  <!-- source: internal/plugins/ospf/instance.go -- nsmAdapter, startInterfaceLocked -->
  <!-- source: internal/plugins/ospf/ipsec_install.go -- onNeighborSeen, onNeighborLost, clearNeighbors -->
- **Interface scoping uses the POLICY SELECTOR ifindex, not the XFRM interface
  id.** An interface id needs an xfrm-interface device, and a regular packet
  carries id 0, so setting it to an ifindex would match NO packet and disable
  IPsec silently.
- **Three interface-scoped protocol-89 `PROTECT` policies over three matching
  `PolicyRoleOSPFCatchAll` `DISCARD` entries**: out, in and forward, each with
  source and destination `::/0`. `buildIPsecCatchAll` installs the final
  `DISCARD` entries (`PriorityUnmatched`, protocol 89, interface `ifindex`, no
  `if_id`) first after the socket requirement, before SAs and `PROTECT`
  policies; `buildIPsecPolicies` then installs the `PROTECT` policies, whose
  template carries the reqid and no address so the destination of the flow picks
  which of the interface states resolves it. Because XFRM holds one policy per
  selector, `policyOwners` retains the displaced `DISCARD` entry and
  `reinstateFinal` restores it atomically if `PROTECT` is removed first, while
  `uninstallLocked` removes `PROTECT` first, SAs second, and
  `PolicyRoleOSPFCatchAll` last. Non-OSPF cleartext and non-IPsec OSPF
  interfaces stay unaffected, and the OSPF entries survive IKE `releaseSPD`. The
  outbound policy serves every destination. The inbound one matches multicast
  only: the kernel compares its ifindex with the device of the route the packet
  took, and the route to a local unicast address is on `lo`
  (`__xfrm_decode_session` and `ip6_rt_get_dev_rcu`, Linux 7.3).
  <!-- source: internal/plugins/ospf/ipsec_install.go -- buildIPsecCatchAll, buildIPsecPolicies, installLocked, uninstallLocked -->
  <!-- source: internal/component/ike/dataplane/policy_final.go -- finalEntry, yieldFinal, reinstateFinal -->
  <!-- test: internal/plugins/ospf/rfc4301_ospf_final_entry_test.go -- TestRFC4301OSPFv3FinalSPDEntryInstalledFirstRemovedLast, TestRFC4301OSPFv3FinalSPDEntryRefusesFailedCatchAll -->
  <!-- test: internal/plugins/ospf/rfc4301_ospf_final_entry_integration_linux_test.go -- TestRFC4301OSPFv3ManualKeyFinalEntrySurvivesIKERelease -->
- **The OSPF socket itself requires IPsec, and that is what guards unicast.** Each
  OSPFv3 socket is bound to one interface, so Ze sets a per-socket policy on it
  (`IPV6_XFRM_POLICY`) with an empty selector and one template: the protocol and
  the reqid of the interface. The kernel reads it before the SPD for every packet
  the socket gets, whatever address of the router the packet names
  (`rawv6_rcv`, `__xfrm_policy_check`), and drops a clear one under
  `XfrmInTmplMismatch`. Without it Ze accepted clear unicast OSPF, against RFC 4552
  Section 3: "OSPFv3 packets that are not protected with AH or ESP MUST be silently
  discarded." The policy goes with the socket, so nothing removes it.
  <!-- source: internal/component/ike/dataplane/socket_require_linux.go -- RequireSocketIPsec -->
  <!-- source: internal/plugins/ospf/ipsec_install.go -- transportSocketProtector -->
  <!-- test: internal/plugins/ospf/rfc5838_ipsec_socket_integration_linux_test.go -- TestOSPFv3TransportSocketRequiresIPsec -->
- **One installer per default-instance v6 engine; named instances omit IPsec
  altogether.** OSPFv3 IPsec runs in the default network instance only and is
  refused in named instances during config verification. In the default
  instance, each address-family engine spawn hooks an `ipsecInstaller` backed by
  `sharedIPsecDataplane`, and metric registration is name-idempotent so
  per-engine registration is safe. A named-instance `v6EngineSet` omits the
  IPsec installer and never constructs a `sharedIPsecDataplane`, so
  `removeLeftovers()` never runs against default-instance kernel XFRM entries.
  <!-- source: internal/plugins/ospf/register_multiaf.go -- newV6EngineSetForInstance, v6EngineSet.spawn -->
  <!-- source: internal/plugins/ospf/ipsec_metrics.go -- ipsecMetrics -->
  <!-- source: internal/plugins/ospf/config_ipsec.go -- parseIPsec -->
- **An interface is protected before OSPF can read its socket, and does not open
  when it cannot be.** The transport creates the socket, calls the installer
  (`SetSecurer`), drops what the socket received so far, joins `ff02::5`, and only
  then starts to read. The installer sets the socket requirement first, then the
  `PolicyRoleOSPFCatchAll` `DISCARD` policies, then the SAs, then the `PROTECT`
  policies. When any step fails it takes its entries out again and the
  transport closes the socket. OSPFv3 stays down there, the other interfaces run,
  and the rescan tries again every 30 seconds.
  <!-- source: internal/plugins/ospf/v3/transport/transport.go -- SetSecurer, publish, joinSecured -->
  <!-- source: internal/plugins/ospf/ipsec_install.go -- secure, installLocked -->
  <!-- test: internal/plugins/ospf/rfc5838_ipsec_order_test.go -- TestIPsecFailedInstallKeepsTheInterfaceDown -->
- **A changed `ipsec` block closes the interface and opens it again.** The adjacency
  restarts on a new SPI or key anyway. The old socket is gone before the old SAs and
  policies are, and the new socket has its requirement before OSPF reads it, so no
  clear packet gets in. All changed interfaces close before the first one opens, so
  two interfaces can swap SPIs. An added or removed block takes the same path. The order
  is proven over the engine's `reconcile` with a fake socket, and the kernel test runs the
  transport and the installer, without the engine, under a flood of clear packets.
  <!-- source: internal/plugins/ospf/instance.go -- reconcile, ipsecChanged -->
  <!-- test: internal/plugins/ospf/rfc5838_ipsec_order_test.go -- TestIPsecChangeClosesTheSocketFirst -->
  <!-- test: internal/plugins/ospf/rfc5838_ipsec_socket_integration_linux_test.go -- TestOSPFv3KeyChangeAcceptsNoClearPacket -->
- **The operator is told once that an interface stays down for want of IPsec.** One
  ERROR line and one warning under `doctor-ospfv3-ipsec-interface-down` name the
  interface, the cause and the fix. A retry that fails the same way adds nothing,
  and the warning goes away when the interface opens or its block is removed.
  <!-- source: internal/plugins/ospf/ipsec_failure.go -- interfaceDown, clearFailure -->
- **Every OSPFv3 instance on an interface uses the one SA** (RFC 5838 Section 4). The
  `ipsec` block is written under IPv6 unicast, and every other address family on
  the same interface gets it. Each family has its own socket, which carries the
  requirement, and `sharedIPsecDataplane` counts the instances that need a kernel
  entry, so the last one to stop deletes it. The count goes down also when the kernel
  cannot be reached. A family that is disabled or passive on the interface still gives
  its block to the others. A block under another family is refused, with the command that
  removes it, or that opens the block under `ipv6` when there is none.
  <!-- source: internal/plugins/ospf/config_ipsec.go -- shareInterfaceIPsec, refuseFamilyIPsec -->
  <!-- source: internal/plugins/ospf/ipsec_shared.go -- sharedIPsecDataplane, sharedPolicyKey -->
- **Ze removes the OSPF SAs and policies that nothing uses before the first OSPFv3 interface
  opens.** A Ze that is killed leaves both in the kernel. A socket requires a reqid and not an
  SPI, and the next Ze takes its reqids from the same interface indexes, so a packet under a
  key the operator replaced would pass. An old policy drops all OSPF on an interface that has
  no `ipsec` block any more. An interface without a block therefore starts the removal too:
  `removeLeftovers` runs at the first open, and again at the next one after a delete that
  failed.
  <!-- source: internal/plugins/ospf/ipsec_shared.go -- open, removeLeftovers -->
  <!-- source: internal/plugins/ospf/ipsec_install.go -- secure, freeOfLeftovers -->
- **A leftover is known by marks that no other part of Ze sets, and by the
  template-free OSPF catch-all selector.** Protected entries (`PolicyRoleOSPF`)
  and SAs carry a reqid in the range `0x054F0000` to `0x054FFFFF` and transport
  mode; an SA of OSPF also has no source address, and a `PROTECT` policy sits in
  no socket with the whole selector of `buildIPsecPolicies` (one interface,
  protocol 89, `::/0` to `::/0`, and no `if_id`). Template-free
  `PolicyRoleOSPFCatchAll` `DISCARD` policies carry `ReqID == 0`, `Mode == 0`,
  and `Role == PolicyRoleUnspecified` across restarts, so `ospfIPsecPolicy`
  matches them directly by selector (`Action == SPActionDiscard`,
  `Priority == PriorityUnmatched`, protocol 89, `IfIndex > 0`, `IfID == 0`, and
  `::/0` to `::/0`). IKE uses reqid 1 and gives its policies no interface index.
  `sharedIPsecDataplane` keys `policies` by `(dir, ifindex, role)` so `PROTECT`
  and `PolicyRoleOSPFCatchAll` `DISCARD` refcount independently across instances
  sharing an interface, and `removeLeftoverPoliciesLocked` keeps any entry held
  there while sweeping displaced catch-alls reinstated when removing a leftover
  `PROTECT` entry in-process.
  <!-- source: internal/plugins/ospf/ipsec_shared.go -- isOSPFIPsecSA, ospfIPsecPolicy, removeLeftoverPoliciesLocked, sharedPolicyKey -->
  <!-- test: internal/plugins/ospf/ipsec_leftover_test.go -- TestIPsecRemovesTheSAsOfAKilledZe, TestIPsecRemovesThePoliciesOfAKilledZe, TestIPsecKeepsThePoliciesInUse -->
  <!-- test: internal/plugins/ospf/rfc4301_ospf_final_entry_test.go -- TestOSPFv3SharedDataplaneRefcountsCatchAllAndSweepsLeftovers -->
- **The removal lets no clear packet in.** The killed Ze's sockets are gone. An interface that
  is about to require IPsec has no socket that OSPF reads yet, and its new socket has the
  requirement before OSPF reads it. When the kernel does not delete a leftover, an interface
  with a block stays down. One without a block opens, with a WARN line that names the cause,
  because what stays can only drop its packets. A Ze that runs no OSPFv3 at all removes
  nothing.
  <!-- source: internal/plugins/ospf/ipsec_install.go -- installLocked, freeOfLeftovers -->
  <!-- test: internal/plugins/ospf/ipsec_leftover_test.go -- TestIPsecLeftoverPolicyThatStaysIsReported -->
- **Interfaces with one SPI and protocol share one SA; an interface with its own SPI has
  its own.** RFC 4552 Section 8: "The user SHOULD be given the choice of sharing the same
  SA among multiple interfaces or using a unique SA per interface." The reqid is what the
  kernel compares between a packet's SA and a requirement, so it belongs to the SPI and
  protocol (`claimReqID`), and no two of them have one reqid while either is in use. A
  packet under the SA of one interface therefore meets the requirement of another only
  when the operator gave both the same block. An address can be this router's own on one
  such link and a neighbor's on the other; its state then has no direction. Two interfaces
  cannot share an SA with a `replay-window`: one SA has one window, and the neighbor whose
  sequence number is lower would be dropped as replayed. RFC 4302 Section 2.5: "Thus, for a
  multi-sender SA, the anti-reply features of AH are not available (see Sections 3.3.2 and
  3.4.3)." Ze cannot see how many neighbors one link has, so it does not refuse a window on a
  link with several.
  <!-- source: internal/plugins/ospf/config_ipsec.go -- sharedSAFault -->
  <!-- source: internal/plugins/ospf/ipsec_shared.go -- claimReqID, InstallSA -->
  <!-- test: internal/plugins/ospf/ipsec_reload_test.go -- TestIPsecInterfacesShareOneSA, TestIPsecInterfacesSwapSPIs -->
- **A reload compares each interface with what it was secured with, not with what the
  engine thinks runs.** The transport opens interfaces from its own tasks, so one can read
  the old configuration while the reload stores the new one. `reopenOutdated` finds it. A
  packet that waits in the receive queue when its socket closes is dropped (`Stale`).
  <!-- source: internal/plugins/ospf/instance.go -- reopenOutdated, disableUnused -->
  <!-- source: internal/plugins/ospf/wire/rawpacket.go -- Stale -->
- **An XFRM interface refuses the block.** What arrives there came out of the tunnel's SA,
  and the kernel gives it the device's if_id (`xfrmi_decode_session`). The kernel applies a
  policy, the socket's included, only under the policy's own if_id (`xfrm_policy_match`,
  `xfrm_sk_policy_lookup`, Linux 7.3.4), and OSPF's have none.
  <!-- source: internal/plugins/ospf/ipsec_install.go -- refuseXFRMDevice -->
- **A new link-local opens the interface again.** The inbound unicast SA has the old one as
  its destination. The transport looks at each address event and at each rescan
  ([ospfv3-3-ipv6-transport.md](ospfv3-3-ipv6-transport.md)).
  <!-- source: internal/plugins/ospf/v3/transport/transport.go -- closeMoved -->
- **Anti-replay is a per-interface leaf that defaults to OFF.** RFC 4302 §3.4.3 and
  RFC 4303 §3.4.3 make the service mandatory to implement and leave its use to the
  receiver, per SA, so `replay-window` is that switch and it serves AH and ESP alike.
  Zero is the default because RFC 4302 §5 says a compliant implementation SHOULD NOT
  provide anti-replay with a manually keyed SA, and every SA on this path is manually
  keyed. A non-zero window is 32 to 255: 32 is the RFC minimum, and 255 is the width of
  `dataplane.SAParams.ReplayWin`. The window rides on the states that receive: the
  two multicast states and the local-unicast one. The per-neighbor outbound state
  carries none (`ipsecReplayWindowFor`), because the XFRM backend and Linux refuse a
  window on a state flagged outbound.
  <!-- source: internal/plugins/ospf/config_ipsec.go -- validateIPsecReplayWindow -->
  <!-- source: internal/plugins/ospf/ipsec_install.go -- buildIPsecSA, ipsecReplayWindowFor -->
  `TestIPsecInstallerXFRMReplayWindow` parses and validates the operator's leaf,
  installs the AH states, and reads every multicast and local-unicast state's
  replay window from Linux XFRM: 64 when enabled, zero when explicitly disabled
  or omitted. This tests the kernel boundary, not only the SA builder.
- **ESP confidentiality accepts only AES-CBC and the null cipher.** This block is
  Ze's only manually keyed SA, and a counter-mode cipher (AES-GCM, AES-CCM,
  AES-CTR, ChaCha20-Poly1305) keyed by hand reuses its counter after a reboot,
  because nothing rekeys the SA. Config validation refuses any other
  `encryption-algorithm`, so no counter-mode SA reaches the installer.
  <!-- source: internal/plugins/ospf/config_ipsec.go -- validateESPConfidentiality -->
  `TestManualKeyingRefusesCounterModeCiphers` pins the refusal.
- **The shared IKE dataplane gained additive, zero-valued fields** for the
  selector, the upper protocol, the ifindex, policy removal and the algorithm
  plan. IKE is byte-identical with them at their zero values. OSPFv3 RFC 4552
  manual IPsec remains Linux kernel XFRM and gets the backend through
  `dataplane.GetOrLoad("kernel")` (`defaultDataplaneSource`). Its netlink
  `link.Type == "xfrm"` check in `refuseXFRMDevice` is unchanged.
  <!-- source: internal/plugins/ospf/ipsec_install.go -- defaultDataplaneSource, refuseXFRMDevice -->
- **An entry the installer could not delete is reported once, as an event of
  its own.** The installer forgets an interface's or a neighbor's entries
  whatever the dataplane answered. Ze tries again only before it next opens an OSPFv3
  interface, so a leftover can stay.
  Each failed delete is a WARN and an error event raised through the SDK under
  `doctor-ospfv3-ipsec-entry-left`, which `recent-events` in `ze doctor`
  lists; the `ospfv3-ipsec` check's `doctor-ospfv3-ipsec` answers whether XFRM
  is available, which is another question. The subject is the entry: `dst <addr>
  proto <esp|ah> spi <spi>` for a state, the policy's selector for a policy. The
  fix is the `ip -6 xfrm` delete of that entry, and never names the key. A
  policy's selector holds the interface's ifindex, and its name no longer
  resolves once the interface is deleted, so the fix names the index as
  `dev if<N>`, which iproute2 reads as index N. The fix is written for the
  kernel's XFRM backend; with another IPsec backend the message names
  `ze show vpn ipsec dataplane sa` and `... policy`. A delete the kernel answers
  with "no such entry" (ESRCH, ENOENT) is what it asked for, and reports
  nothing.
  <!-- source: internal/plugins/ospf/ipsec_install.go -- reportSARemoval, reportPolicyRemoval, warnRemoval, ipsecEntryAbsent -->
  <!-- source: internal/plugins/ospf/register.go -- registerOSPFDiagnosticCodes -->
- **The drop metric names the fault, and the kernel counts it for the whole node.**
  The kernel drops these packets below the socket, so
  `ze_ospfv3_ipsec_kernel_drops_total` samples `/proc/net/xfrm_stat` every 15
  seconds. Those counters have no interface and no protocol: the `interface` label
  is always empty, and drops of IKE tunnels on the same node are in the same
  numbers. Each reason is one fault:

  | `reason` | Kernel counter | What the kernel found |
  |----------|----------------|-----------------------|
  | `unprotected` | `XfrmInTmplMismatch` | A policy matched, and the packet came in clear or under another SA |
  | `no-sa` | `XfrmInNoStates`, `XfrmInStateInvalid` | No usable SA for the destination, SPI and protocol |
  | `auth-failed` | `XfrmInStateProtoError` | AH or ESP refused the packet, a wrong ICV included |
  | `replayed` | `XfrmInStateSeqError` | The anti-replay window refused the sequence number |
  | `sa-mismatch` | `XfrmInStateMismatch` | The packet is outside the SA's selector, or has the wrong encapsulation |
  | `no-policy` | `XfrmInNoPols` | No policy matched, and the node's default is to block |

  An unprotected OSPF packet raises `XfrmInTmplMismatch` and not `XfrmInNoPols`,
  because a policy matches it: the inbound one for multicast, and the one on the
  OSPF socket for unicast. The map leaves out the
  counters of other faults, such as a malformed header or the block policy of
  another subsystem.
  <!-- source: internal/plugins/ospf/ipsec_drops_linux.go -- xfrmDropReasons -->
  <!-- source: internal/plugins/ospf/ipsec_install.go -- sampleKernelDrops -->
  <!-- test: internal/plugins/ospf/ipsec_drops_linux_test.go -- TestReadXfrmDrops -->

## Constraints on callers

- Two IPsec interfaces with one SPI and protocol need equal `ipsec` blocks, because
  a state's identity is the destination, the SPI and the protocol, and the two
  multicast groups have the same destination on every link. `validateSharedIPsec`
  refuses blocks that differ, over every address family that is active. Two spellings of
  one value are equal: `parseIPsec` puts the keys in lower case and reads
  `encryption-algorithm null` as no cipher.
- The installer MUST be attached before the first interface starts
  (`installIPsecHooks` refuses otherwise): the interface's neighbor sink copies
  the installer when the interface starts, and a sink built without one would
  key no neighbor and say nothing.
- The doctor check reads the ONE kernel XFRM probe in the tree, so its row and
  the daemon's startup refusal cannot disagree about the same kernel. Only an
  ABSENT verdict warns: the shared probe opens the XFRM netlink socket rather
  than dumping the Security Policy Database, so it separates a kernel without
  XFRM from a process without CAP_NET_ADMIN, and the second is not evidence of an
  unprotected adjacency. The drop counters keep their own per-platform split.
  <!-- source: internal/plugins/ospf/doctor_ipsec.go -- checkOSPFv3IPsec, xfrmProbe -->
  <!-- source: internal/component/kernelcap/probe_linux.go -- XFRM, classifyXFRM -->
  <!-- source: internal/plugins/ospf/ipsec_drops_linux.go -- readXfrmDropsPlatform -->
  <!-- source: internal/plugins/ospf/ipsec_drops_other.go -- readXfrmDropsPlatform -->

## Traps

- **Two models shipped broken and the unit tests could not see either.** The
  first installed a multicast destination out and a link-local destination in
  with no traffic selector, so it could carry neither the unicast Database
  Description nor the ff02::6 group. The second installed ONE state under `::`
  for both directions, and a state under `::` is reachable by no flow at all:
  measured in QEMU, one datagram to ff02::5 advanced `XfrmOutNoStates` by
  exactly one. Every unit test asserted the parameters ze BUILDS, which are
  true of a state no packet can reach. Only a test that reads the kernel's own
  answer, or an adjacency that reaches Full through the kernel, can tell.
- **Half a model is no model.** The per-destination installer landed with the
  neighbor methods written and uncalled, so the multicast Hello exchange was
  protected and every unicast packet this router sent was dropped: FRR sat in
  `ExStart/PointToPoint` for the whole 90-second wait. The interop scenarios
  `ospf-ipsec-frr` and `ospf-ipsec-ah-frr` are the goal validators for this
  page: the checker keys FRR's kernel with `ip xfrm` first (FRR ospf6d cannot
  from its own config), waits for Full on FRR's side, then reads the installed
  state and policy back out of both kernels. Before them the two scenarios named
  interfaces the lab does not create and installed nothing on FRR, so they never
  reached IPsec at all.
  <!-- source: internal/le/interoplab/bgp/checkers.go -- ospfIPsecPeerSetup -->
- **With `vpn ipsec application-override deny`, OSPF MUST run inside the daemon to
  use IPsec.** The guard lets only the Ze process set a socket policy, so an OSPF
  that runs as a separate process gets EPERM, and the interface stays down.
  <!-- source: internal/component/ike/dataplane/override_guard_linux.go -- overrideGuardInstructions -->
- **An enabled replay window breaks the adjacency when the PEER restarts.** The peer's
  sequence counter returns to 1 while the receiver's window does not, so every packet
  looks replayed until the receiving SA is reinstalled. Nothing rekeys a manual SA, which
  is the reason RFC 4302 §5 advises against anti-replay here and the reason the leaf
  defaults to zero.
- **An added IPv6 address does not receive at once, even with IFA_F_NODAD.** Linux
  7.3 answers the request first and inserts the address's local /128 route later,
  from a work item (`net/ipv6/addrconf.c`: `addrconf_dad_start`,
  `addrconf_dad_work`, `addrconf_dad_completed`, `__ipv6_ifa_notify`). A packet
  sent to that address before then leaves by the link's fe80::/64 route. It never
  reaches XFRM, so no XFRM counter moves. The kernel probes wait for the route
  before they send.
  <!-- test: internal/plugins/ospf/rfc4302_ah_unknown_spi_linux_test.go -- ahProbeAwaitLocalRoute -->
- A null encryption name maps to `ecb(cipher_null)`, and some kernels expect
  `cipher_null`. Verify against the target kernel.
