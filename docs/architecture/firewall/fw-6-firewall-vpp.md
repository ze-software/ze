# VPP Firewall Backend

A second firewall backend beside kernel, registered as
`firewall.RegisterBackend("vpp", ...)`, translating ze `Match` and `Action` types
to VPP ACL rules.

## What VPP programs, everything else rejected at commit

<!-- source: internal/plugins/firewall/vpp/verify.go -- Verify, verifyNATChain, verifyNATSourceMatches, verifyTerm, verifyAction -->
<!-- source: internal/component/firewall/backend.go -- Verifier, RegisterVerifier, RunVerifier -->

A filter chain lowers to VPP's ACL plugin, which covers source and destination
prefix, port range, protocol, ICMP type and code, TCP flags, and the permit and
deny verdicts. [Exact ACL rules](#exact-acl-rules) says which terms, tables and
chains that covers.

Two things beyond the ACL plugin are accepted and programmed:

- **NAT, in a chain of type `nat`, through VPP's NAT44-ED plugin.** `snat`,
  `dnat` and `masquerade` are accepted there, IPv4 only. `snat` adds its
  address range to the NAT44 pool and marks every VPP interface as inside;
  `masquerade` marks every VPP interface as a NAT44 output interface. Both
  apply to the whole inside interface, so a term carrying either with a
  source-address match is refused naming table, chain and term, with the fix to
  delete the match or use `firewall backend kernel`. `dnat` becomes one
  static mapping and needs a protocol match and a destination port match to
  name it; destination and source address matches are accepted with it. A
  `masquerade` with a port mapping or flags, an IPv6 NAT address, a NAT chain
  term with no NAT action, and `destination-local` with `dnat` are refused. A
  NAT action in a filter chain is refused with a message naming the NAT chain
  it belongs in.
- **`limit-rate`, in a filter chain, through a VPP policer.** A classify table
  sends the packets of the term to the policer ([Rate limits](#rate-limits)).

`mark-set` is refused: VPP has no packet mark that a later rule could read. The
verifier and the apply ask the same function, `planTerm`, so a term that one of
them refuses never passes the other.

A filter term with neither `accept` nor `drop` is refused too, because an ACL rule
must do one of them.

<!-- source: internal/plugins/firewall/vpp/nat_linux.go -- applyNATChain, applyMasquerade, applySNAT, buildDNATMapping -->
<!-- source: internal/plugins/firewall/vpp/classify.go -- planTerm, soleLimit -->
<!-- test: internal/plugins/firewall/vpp/verify_test.go TestVerifyRejectsSetMarkInFilterChain -->
<!-- test: internal/plugins/firewall/vpp/limit_linux_test.go TestApplyRefusesMarkSet -->
<!-- test: internal/plugins/firewall/vpp/limit_neighbors_test.go TestVerifyRefusesATermWithoutAVerdict -->

Everything else rejects at commit with a message naming the unsupported
expression: mark, connection-mark and DSCP matching, the other packet
modifications (`set-dscp`, connection-mark set, TCP MSS), reject, redirect,
notrack, counters, log, named sets, flowtables, and chain traversal (non-base
chains, jump, goto, return). This is exact-or-reject
(`ai/rules/protocol.md`). A conntrack helper (`system conntrack module`, which
lowers to `ct helper` objects and `ct helper set` assignments in the
`ze_conntrack_helpers` tables) is refused too: VPP has no conntrack helper or
ALG, so the helper would never see a connection. `flow-offload` carries no
`ze:backend` annotation of its own, yet stays refused on VPP because the action
must name a flowtable its table declares and the `flowtable` list carries
`ze:backend "kernel"`, which the commit-time walk refuses before the verifier
runs.

The `destination-local` match (`MatchDestinationLocal`, a destination address
this router holds) is refused as well: a VPP ACL rule matches a fixed prefix
and has no lookup of the router's own addresses. The refusal names the kernel
backend, or `destination-address` with the router's addresses written out.
The match on the kind of the input device (`MatchInputInterfaceKind`) is refused
in filter and NAT chains, because VPP has no Linux device kinds.

`connection-state` is refused for every state. It carries no `ze:backend`
annotation, so the verifier decides (`verifyConnState`). A VPP ACL rule compares
header fields and has no test of the state. Its permit+reflect action is not one:
the rule permits every packet its other fields match, new connections included,
and opens a session for the replies.

The matches that only Ze's own tables use are refused one by one, each with its
reason: a TTL or hop limit floor, the packet quoted in an ICMP error, the
operation and the sender address of ARP, and the target address of neighbor
discovery. `applyMatch` returns an error for a match it has no case for, so a new
match type never becomes a rule that leaves it out.
<!-- source: internal/plugins/firewall/vpp/verify.go -- verifyMatch, refuseMatch, verifyConnState -->
<!-- source: internal/plugins/firewall/vpp/translate.go -- applyMatch -->
<!-- test: internal/plugins/firewall/vpp/exact_rules_test.go TestVerifyRefusesConnectionState, TestVerifyNamesTheMatchVPPHasNoFieldFor, TestTranslateRefusesAnUnknownMatch -->

## Exact ACL rules

VPP accepts rules that match other packets than the term they come from. The
verifier refuses each such term, and `translateTerm` returns an error for it too.

| Refused | What VPP would do |
|---------|-------------------|
| A port match with no protocol | It compares ports only for a rule with a protocol, so the rule takes every port |
| A port match beside a protocol other than `tcp` or `udp`, SCTP included | It reads the ports of TCP and UDP only, and compares zeros for any other protocol |
| Matches of two protocols, such as `protocol udp` with `tcp-flags` | A rule holds one protocol, so the last match would win |
| Matches of two address families in one term, or of a family its table never sees | A rule holds one family, and refuses two prefixes of different families |
| A table of family `arp`, `bridge` or `netdev` | It would apply the rules to IPv4 and IPv6 packets |

<!-- source: internal/plugins/firewall/vpp/families.go -- refuseMatchesTogether, refusePorts, refuseTermOutsideTable, tableFamilies -->
<!-- test: internal/plugins/firewall/vpp/exact_rules_test.go TestVerifyPortNeedsAProtocolVPPReadsPortsOf, TestVerifyRefusesTwoProtocolsInOneTerm, TestVerifyTableFamilies, TestVerifyRefusesAddressFamiliesThatNoPacketHas -->

### Later fragments

Only the first fragment of an IPv4 packet holds ports. VPP takes a later fragment for
a rule on its protocol and addresses alone, whatever port, ICMP type or TCP flags the
rule names (`l4_match_nonfirst_fragment`, which `acl_init` sets, in
`single_acl_match_5tuple`). So `accept` for TCP port 22 accepts every later TCP
fragment, and `drop` for that port drops every one. The first rule that takes the
fragment decides it, as for any packet. This is true of every rule with a port, with
or without a limit, and Ze does not refuse such a rule.

### Address families

A VPP rule matches one address family, and a rule with no address is an IPv4 rule.
So a term becomes one rule for each family it can match in its table:

| Table | A term with no address, and the chain policy | The other family |
|-------|----------------------------------------------|------------------|
| `inet` | An IPv4 rule and an IPv6 rule | None |
| `ip` | An IPv4 rule | A last rule permits every IPv6 packet |
| `ip6` | An IPv6 rule | A last rule permits every IPv4 packet |

The last rule is needed because VPP drops a packet that no rule of a bound ACL
matches. The kernel never shows an IPv6 packet to an `ip` table, so that table
does not drop it.

An address limits a term to its family, `0.0.0.0/0` included. `icmp-type` limits it
to IPv4 and `icmpv6-type` to IPv6. `protocol icmp` and `protocol icmpv6` limit
nothing, because the kernel backend compares the protocol number alone.
<!-- source: internal/plugins/firewall/vpp/translate.go -- tableACLRules -->
<!-- source: internal/plugins/firewall/vpp/families.go -- aclRule, inFamilies, termFamilies -->
<!-- test: internal/plugins/firewall/vpp/exact_rules_test.go TestTableACLRulesByFamily -->
<!-- test: internal/plugins/firewall/vpp/exact_rules_linux_test.go TestApplySendsRulesOfBothFamilies -->

### One filter chain in each direction

VPP filters a packet where it arrives (hooks `input`, `forward`, `prerouting` and
`ingress`) or where it leaves (`output` and `postrouting`). It reads the ACLs of
all the chains there in one pass, and the policy at the end of the first chain
matches every packet, so a later chain would never decide one. The verifier
therefore accepts one filter chain in each direction, counted over the tables of
every owner. Chains with the same terms and the same policy, in tables of the same
family, count as one. FlowSpec writes such a pair, on `forward` and on `input`.

The refusal names every chain. For a table that a plugin writes, it also names the
plugin, what decides the rules, and the command that shows them. A commit checks
the tables of the operator and those of each producer apart, so a clash between
the two is refused when the tables are applied.
<!-- source: internal/plugins/firewall/vpp/verify.go -- refuseHiddenChains -->
<!-- source: internal/component/firewall/producer_verify.go -- verifyProducerTables -->
<!-- test: internal/plugins/firewall/vpp/exact_rules_test.go TestVerifyRefusesAHiddenChain, TestVerifyNamesTheWriterOfAHiddenChain -->

## The verifier

The firewall component gained the per-backend verifier for this, matching the
traffic component: `firewall.RegisterVerifier` and `RunVerifier` wired into
`parseAndVerifyFirewallSections`. The YANG `ze:backend` gate handles the
leaf-level annotation, and the verifier handles per-expression rejection.

## Startup ordering

The firewall declares `vpp` as an optional dependency, with a config need on
`firewall backend vpp`. Like the `StartAfter` edge it replaced, the edge orders
the firewall after VPP whenever both components are selected, so VPP completes
its startup tier before firewall configuration applies ACLs.
The VPP manager starts from `OnStarted`; putting both components in one tier
would make firewall configuration wait for a connection whose manager cannot
start until that configuration returns.

This ordering does not load VPP for a kernel-only configuration: the need holds
only when the backend leaf is `vpp`, and then dependency resolution pulls the
VPP component even with no `vpp {}` block. A build without `ze_vpp` refuses
`firewall backend vpp` at validate, commit and boot, naming the tag. Connection
failure still refuses the VPP firewall apply; no timeout or readiness check is
relaxed.
<!-- source: internal/component/firewall/register.go -- init -->
<!-- source: internal/component/vpp/register.go -- runVPPEngine -->

## The VPP plugins the firewall loads

Ze writes `plugin default { disable }` in the startup.conf of a VPP it starts,
so this backend registers what it needs with the VPP component:

| Startup feature | Plugin | Loaded when | Doctor code |
|-----------------|--------|-------------|-------------|
| `firewall-acl` | `acl_plugin.so` | `firewall backend vpp` is active | `doctor-vpp-acl-plugin` |
| `firewall-nat` | `nat_plugin.so` | an active chain of type `nat` is under it as well | `doctor-vpp-nat-plugin` |
| `firewall-limit` | `policer_plugin.so` | an active term with `limit-rate` is under it as well | `doctor-vpp-firewall-policer-plugin` |

The backend choice alone loads the ACL plugin. Every apply lists VPP's ACLs
first, a NAT-only one included, and other components add tables that the
`firewall` block does not show. No plugin here needs a startup.conf section.
<!-- source: internal/plugins/firewall/vpp/register_startup.go -- init, aclPluginRequired, natPluginRequired -->
<!-- test: internal/plugins/firewall/vpp/startup_test.go TestFirewallConfigEnablesACLPlugin, TestNATConfigEnablesNATPlugin -->

VPP loads plugins only when it starts, so the commit that first needs one
restarts a VPP that Ze started, and forwarding stops until it is ready
([VPP guide](../../guide/vpp.md#plugins-loaded-for-the-firewall-and-tunnels)).

A commit that removes the firewall restarts VPP without the ACL plugin. The
flush that follows then finds no ACL messages, which means no ACL is left to
remove, and it succeeds. With any table to program, the same answer fails the
apply.
<!-- source: internal/plugins/firewall/vpp/backend_linux.go -- flushesAbsentACLPlugin -->

The `limit` action uses VPP's policer, which v26.06 moved from its core into
`policer_plugin.so`. Only the operator's own terms select that plugin. A term
with a limit the verifier refuses selects it as well, which has no effect: such a
config is never committed. Tables that other components build do not count: this
backend refuses the form of each of their limits, so none reaches VPP. Traffic
control and PPPoE select the same plugin, and startup.conf names it once.
<!-- source: internal/plugins/firewall/vpp/register_startup.go -- policerPluginRequired -->
<!-- test: internal/plugins/firewall/vpp/startup_test.go TestLimitConfigEnablesPolicerPlugin, TestInactiveLimitNeedsNoPolicerPlugin -->

## Read-merge-write ACL bindings

<!-- source: internal/plugins/firewall/vpp/backend_linux.go -- ACL binding merge, orphan cleanup -->

The configuration parser prefixes table names with `ze_` before handing them
to a backend. VPP then builds its ACL tag as `ze/<table>/<chain>`: configuration
table `wan`, chain `input`, produces `ze/ze_wan/input`. Native readback checks
use that normalized identity for installation, restart and orphan removal.
<!-- source: internal/component/firewall/config.go -- parseTableWithDatasets -->
<!-- source: internal/plugins/firewall/vpp/verify.go -- aclTag -->
<!-- source: internal/le/test/deployment/vppevidencescenarios.go -- VPPFirewallACLTag -->

`ACLInterfaceSetACLList` REPLACES the entire ACL vector on an interface. The
backend therefore reads the existing bindings with `ACLInterfaceListDump`, strips
the ze-owned indexes, merges in the new ze ACLs, and writes back. That preserves
an ACL some other system bound to the same interface.

Input and output ACLs go in ONE vector with `nInput` marking the boundary.
Separate per-direction calls overwrite each other. The first implementation made
that mistake and review caught it.

VPP counts the vector in one octet, input and output together, so an interface
holds at most 255 ACLs. An apply that needs more fails with the interface, both
counts and the limit. It reads and counts the vector of every interface before it
writes the first, so no binding changes.
<!-- source: internal/plugins/firewall/vpp/backend_linux.go -- readACLBindings, refuseTooManyACLs, bindACLs -->
<!-- test: internal/plugins/firewall/vpp/exact_rules_linux_test.go TestApplyRefusesMoreACLsThanVPPCounts -->

## The order of an apply

An ACL that accepts the packets of a term with `limit-rate` is never live without
the limit. An apply therefore goes in this order:

1. Plan every limit and every ACL, and read what VPP holds: the interfaces, the
   ACLs and their rules, the ACL list of each interface, and the limits. Nothing is
   written, except that the first apply of a Ze deletes the `ze-fw/` policers no
   table uses.
2. With a limit in the config, read which interfaces VPP bridges, cross-connects or
   translates. Add the new limits in front of the previous ones, and claim the policer
   slots.
3. Write the ACLs, then bind them to the interfaces.
4. Program NAT.
5. Delete the ACLs that are no longer bound, then the previous limits.

A failure in steps 2 to 4 is taken back from the last write to the first. So the
previous ACLs are back before the new limits go. An undo that fails stops there,
which leaves limits in VPP that nothing needs, and never the opposite.
<!-- source: internal/plugins/firewall/vpp/backend_linux.go -- reconcileWithOps -->
<!-- source: internal/plugins/firewall/vpp/reconcile_linux.go -- planACLs, programACLs, undoApply, removeReplaced -->
<!-- test: internal/plugins/firewall/vpp/limit_order_linux_test.go TestNoAcceptWithoutItsLimit -->
<!-- test: internal/plugins/firewall/vpp/limit_linux_test.go TestLimitFailedApplyKeepsThePrevious, TestLimitAfterAFailedRollback -->

The error says which config VPP holds
([transaction protocol](../config/transaction-protocol.md)):

| Failure | VPP holds | The error wraps `sdk.ErrRunningConfigLost` |
|---------|-----------|--------------------------------------------|
| In step 1 | The previous config | No |
| In step 2 or 3, and the undo succeeds | The previous config | No |
| In step 2 or 3, and the undo fails | Parts of both | Yes |
| In step 4 | The previous ACLs and limits. A NAT apply deletes mappings and keeps no record of them | Yes |
| In step 5 | The new rules, and some of the previous objects | Yes |

One window is left. The slot claim adds a table, deletes it and adds it again. When
a new Ze takes over an interface that already has limits, that interface has no
limit between the second and the third call. An apply in the same Ze process makes
no slot call for an interface that is already bound.

## Startup adoption and orphan cleanup

Every reconciliation discovers the live ACL tags and their actual VPP indexes.
For each desired owned tag, the backend adopts the lowest existing index and
updates that ACL in place. A same-configuration daemon restart therefore preserves
the ACL identity instead of creating another ACL with the same tag.

The complete discovered owned-index set includes stale tags and legacy duplicate
indexes. The backend reads every live interface's ACL vector, removes those
owned indexes, and merges the desired input and output ACLs in one write.
Foreign ACL order and the input/output boundary are preserved. Only after all
interface writes succeed does it delete detached stale and duplicate ACLs.
This also runs for an empty desired configuration after a daemon restart.

Discovery, binding and deletion failures fail the apply rather than reporting
successful cleanup, except for the flush of a VPP that has no ACL plugin
(above). A failed or timed-out write does not prove that VPP left the interface
unchanged, so its undo runs as well. A created ACL is deleted only after the
previous lists are back on every interface. When that fails, the ACL stays owned.
The next reconciliation rediscovers live state rather than trusting a
successful-apply cache. Desired ACLs are never deleted and recreated merely to
recover their identity.

Native readback requires exactly one occurrence of the owned tag after install
and after the restarted daemon reports its configuration applied. Cleanup still
requires the tag to be absent.

## After a VPP restart

A VPP that restarts while Ze runs holds no ACL, so its traffic is not filtered.
The backend waits until the interface component has put the interfaces back
(`iface.FollowDataplaneRestored`), then calls `firewall.ReapplyBackend("vpp")`,
which reconciles the tables of every owner. The wait matters: an ACL binds to the
interfaces VPP holds at that moment. Because each reconciliation reads the live
ACLs, no index of the old process is used in the new one.
<!-- source: internal/plugins/firewall/vpp/restored_linux.go -- followRestoredInterfaces -->
<!-- source: internal/component/firewall/reapply.go -- ReapplyBackend -->
<!-- test: internal/plugins/firewall/vpp/restored_linux_test.go TestApplyAfterAVPPRestartCreatesAndBindsAgain -->

A VPP that refuses the tables is reported as `doctor-firewall-reapply`, and the
next reconciliation that succeeds clears the finding.

The same reapply runs when an external VPP lost only its API connection. The ACLs
are then replaced in place, and so are the rate limits. Before each apply the
backend compares the connected VPP process with the one it programmed, and only a
different process makes it forget the policer and table indexes.
<!-- source: internal/plugins/firewall/vpp/restored_linux.go -- forgetRestartedProcess -->
<!-- test: internal/plugins/firewall/vpp/limit_linux_test.go TestLimitAppliedTwice, TestLimitAfterVPPRestartedEmpty -->

## Rate limits

Each term with `limit-rate` becomes one policer, and sessions in a
[chain of classify tables](#one-chain-of-tables-per-interface). VPP runs the policers
on arriving IPv4 packets, after the input ACLs: on the `ip4-unicast` arc,
`acl-plugin-in-ip4-fa` runs before `ip4-policer-classify`. So the policer counts only
the packets that the ACLs accept.

### Packets that pass without their limit

A packet that the ACLs accepted always passes the tables unless a limit drops it. So a
packet whose IP header is not where Ze looks for it passes at any rate. Two are known:

| Packet | Why the limit misses it |
|--------|-------------------------|
| IPv4 behind an LLC and SNAP header | Its IP header starts 8 octets later. VPP takes the frame (`llc-input`, then `snap-input`). Only a host on the same link can send it |
| A packet that IPsec decrypted in policy mode | `esp4-decrypt` and `esp6-decrypt` hand it to `ip4-input-no-checksum` and keep its receive interface, so it goes through the ACLs and the policers of that interface a second time (`esp_decrypt_post_crypto`, `ip4_input_set_next`). The ACLs read the packet itself. The policer reads from the first octet of the buffer (`b0->data` in `policer_classify_inline`), which is still the outer frame |

The second row is also why the tables end without a drop. Behind an outer IPv6 packet, no
table matches the frame, so a drop there would lose every packet the tunnel brings.
Behind an outer IPv4 packet the tables see that packet both times, so a limit counts it
twice when the limit takes the outer packet, and not at all when it takes the inner one.

Ze refuses the limits where it can see that VPP would pass packets by them: beside NAT, and
on a bridged or cross-connected interface ([What is refused](#what-is-refused)). It looks
only during an apply. When another program turns on NAT44, or bridges an interface, after
the apply, packets pass without their limit until the next apply, which then fails. Ze asks
about the NAT44-ED plugin alone. It does not ask about the other NAT plugins of VPP, such as
`nat44-ei` and `det44`, which only another program can turn on.
<!-- source: internal/plugins/firewall/vpp/limit_layout_linux.go -- frameLayouts -->
<!-- test: internal/plugins/firewall/vpp/limit_order_linux_test.go TestPacketsThatMissTheirLimitPass -->

### Packets that neither the rules nor the limits see

| Packet | What VPP does |
|--------|---------------|
| Fewer than 8 octets after its IP header | It skips every ACL rule that names a protocol (`single_acl_match_5tuple`). A later rule without a protocol, or the policy, decides |
| IPv4 options | It goes to `ip4-options`, which hands it to the router itself. It is not forwarded, and it reaches neither the ACLs nor the policers |
| IPv4 multicast destination | It takes the multicast arc, which has neither feature |

### What is refused

The verifier and the apply both ask the plan of a term, a pure function. The plan
finds most of the faults below. The verifier alone finds two of them, a term that
also takes IPv6 packets and a name that is too long. Each refusal names the table,
the chain, the term and the fix:

| Refused | Why |
|---------|-----|
| A match other than protocol, one IPv4 prefix, one port, ICMP type or TCP flags | A session compares fixed octets of an IPv4 header without options |
| A port match that an ACL rule would misread | See [Exact ACL rules](#exact-acl-rules) |
| Hook `output`, `postrouting` or `egress` | VPP polices classified packets only when they arrive |
| A table of a family other than `inet` or `ip` | The session is laid out for IPv4 |
| A term of an `inet` table that also takes IPv6 packets | The policer would not see those packets. The fix is an IPv4 address in the term. Family `ip` is the other fix, and the table then lets every IPv6 packet through |
| A chain of type `nat` in any table | See [Limits and NAT](#limits-and-nat) |
| `drop` or no verdict in the same term, or a second `limit-rate` | The ACL drops every packet or has no rule, or one packet would need two policers |
| A rate in packets | VPP turns it into octets at 256 per packet, so 1000 packets a second of 1500 octets are held to about 170 |
| A rate that is not a whole number of kilobits a second | The policer holds whole kilobits, and rounding 126 bytes a second up would make it 250 |
| A burst too small for the rate | VPP would give less than the rate, or let a large packet pass, see below |
| A burst too large for the rate | VPP would hold another rate, see below |
| A chain whose policy is not `drop` | See below |
| A term that shares a packet with another term | See below |
| A policer name of more than 63 octets | VPP cuts it when it lists the policer, so Ze would not find it again |

A term with both `accept` and `drop` is refused with or without a limit. The kernel
stops at the first of the two, and an ACL rule holds one. An ACL tag or a NAT tag
of more than 63 octets is refused as well.
<!-- source: internal/plugins/firewall/vpp/translate.go -- refuseTwoVerdicts -->
<!-- source: internal/plugins/firewall/vpp/verify.go -- aclTagMaxLen -->
<!-- test: internal/plugins/firewall/vpp/limit_exact_test.go TestVerifyRefusesTwoVerdicts, TestVerifyNameLengths, TestTermOfOneFamily -->

VPP adds tokens to the bucket once each period of 2^17 clock ticks, and keeps no
more than the burst. A burst below one period of the rate loses the rest at every
period. VPP also turns the length of a packet into tokens in 32 bits, scaled so
that the burst fits. The tokens of a packet larger than the burst can wrap to a
small number, and the packet then passes at any rate. So the smallest burst is one
period of the rate and 65535 octets, the largest IPv4 packet. The 2^17 ticks are VPP's
constant (`POLICER_TICKS_PER_PERIOD_SHIFT`). How long they last depends on the clock, and
on 64-bit ARM VPP counts the generic timer, which runs far below the CPU clock. Ze
computes the period for 19.2 MHz, which makes it 6.8 milliseconds. That clock is Ze's
assumption about the slowest common board: on a slower one, a limit with a burst near the
smallest gets less than its rate. At 125 megabytes a second the smallest burst is 918868.

An absent burst becomes one second of the rate, or the smallest burst when that is
larger, up to the 32 bits VPP keeps.
<!-- source: internal/plugins/firewall/vpp/classify.go -- policerBurstMin, limitPolicer -->
<!-- test: internal/plugins/firewall/vpp/limit_exact_test.go TestPolicerBurstMinimum -->

VPP adds a whole number of tokens a period, and drops the fraction. It picks the
size of a token so that the burst fits in 32 bits, so a large burst leaves few
tokens a period. Ze refuses a burst that would leave fewer than 100 on an 8 GHz
clock, the fastest VPP expects, because the rate could then be more than one
percent off. At 125 bytes a second the largest burst is 65535, which is also the
smallest. The one Ze chooses is always within both bounds.
<!-- source: internal/plugins/firewall/vpp/classify.go -- policerBurstMax -->
<!-- test: internal/plugins/firewall/vpp/exact_rules_test.go TestPolicerBurstBound, TestVerifyLimitOnBothFamilies -->

An apply plans every limit before its first write to VPP, so a limit it refuses
leaves no ACL that accepts the packets of the term.
<!-- source: internal/plugins/firewall/vpp/backend_linux.go -- reconcileWithOps -->
<!-- test: internal/plugins/firewall/vpp/exact_rules_linux_test.go TestApplyPlansLimitsBeforeTheFirstWrite -->

An apply also refuses a limit when its policer slot holds a table that is not the
firewall's, or when VPP has an interface of a type where Ze does not know the place
of the IP header. The policer reads from the first octet of the packet buffer. That
is the received frame on DPDK, AF_PACKET, TAP and bond interfaces and on their
VLANs, and a limit is placed on those alone. After a VXLAN or GRE tunnel the buffer
still starts with the outer packet, and after a loopback it starts with whatever
the first interface received. A limit binds to every interface, so one tunnel or
loopback in VPP refuses every limit.

`ze config validate` and the check of a commit do not see this. The verifier gets the
tables and no interface, and an external VPP can have interfaces the config does not name.

An apply refuses a limit as well when an interface is a member of a bridge domain or
receives for a cross-connect. VPP runs the ACLs on the layer 2 path of such an interface
(`acl-plugin-in-ip4-l2`), and that path has no `ip4-policer-classify`. So the ACLs would
accept its packets and nothing would limit them. Two dumps answer this for all interfaces.

A sub-interface must also get frames with one number of VLAN tags. So a limit is refused
when VPP holds one that is the default sub-interface, that is not an exact match, that has
no tag, or whose outer VLAN id is 0 or any. Those that Ze makes are exact, with one tag of
id 1 to 4095.
<!-- source: internal/plugins/firewall/vpp/limit_place_linux.go -- limitInterfaces, ipHeaderOffset, holdsOneTagCount -->
<!-- test: internal/plugins/firewall/vpp/limit_order_linux_test.go TestIPHeaderOffset -->
<!-- source: internal/plugins/firewall/vpp/classify.go -- planTerm, refusePlace, planPolicer, classifyMaskMatch, limitPolicer, limitToKbps -->
<!-- test: internal/plugins/firewall/vpp/classify_limit_test.go TestPlanTermRefusals, TestLimitPolicerRefusesARateVPPCannotHold, TestLimitPolicerUnits -->

### Limits and NAT

The nodes of NAT44-ED and `ip4-policer-classify` all run after the ACLs on the
`ip4-unicast` arc, and VPP names no order between them. NAT can therefore change the
addresses and ports of a packet after an ACL accepted it and before the policer reads it.
A limited term would then miss packets, and packets of another term could meet its limit.

So the verifier and the apply refuse every limit while any table has a chain of type
`nat`. The fix is to delete the `nat` chains or the limits, or to use the `kernel` backend.

VPP can also translate with no `nat` chain in the config. An external VPP keeps the NAT
that an earlier config turned on, and another program can turn it on. So an apply with a
limit asks VPP which interfaces have NAT44, and refuses the limit when one does. The fix
in that message is `vppctl nat44 plugin disable`, which ends every NAT44 translation of
that VPP. A VPP that Ze started has no such rest: it restarts without the NAT plugin when
the last `nat` chain goes.
<!-- source: internal/plugins/firewall/vpp/limit_neighbors.go -- refuseLimitsBesideNAT -->
<!-- source: internal/plugins/firewall/vpp/limit_place_linux.go -- limitInterfaces -->
<!-- source: internal/plugins/firewall/vpp/ops_limit_linux.go -- natInterfaces, natOutputInterfaces, switchedInterfaces -->
<!-- test: internal/plugins/firewall/vpp/limit_neighbors_test.go TestLimitBesideNAT -->
<!-- test: internal/plugins/firewall/vpp/limit_linux_test.go TestLimitRefusedOnAnInterfaceVPPSwitchesOrTranslates, TestNATOutputInterfaces -->

### What may stand beside a limit

In the config language, a packet over the rate stops matching the term and goes on
to what follows. VPP polices a packet after the ACLs accepted it, without knowing
which term did, and drops it when it is over the rate. The two agree when no other
term accepts the packet, so the plan compares the limited term with every other
term of the chain. When the two can match the same packet:

| The other term | Result | Why |
|----------------|--------|-----|
| Comes later and accepts, with or without a limit | Refused | The kernel would accept the packet over the rate |
| Comes earlier and accepts | Refused | The kernel would never count the packet, and VPP would |
| Comes earlier and drops | Accepted | The ACL drops the packet before the policer counts it |
| Comes later and drops | Accepted | The packet over the rate is dropped either way |

Two terms that share no packet can still share [later fragments](#later-fragments): TCP
port 80 and TCP port 22 do. The first of the two terms takes them all. When that is an
earlier term that accepts without a limit, the limited term is refused, because the
tables would apply the rate to fragments that the earlier term lets through. The fix in
the message is to move the limited term first. Its limit then also counts every later
fragment of the same protocol and addresses, those of the other term's packets included.
An earlier term with a limit of its own is accepted: its limit counts them.

Moving the limited term can also carry it past a term that drops some of its packets, and
the firewall would then accept them. The message names such a term, and offers other
protocols or addresses instead of the move.

A term that drops can take every later fragment of the limited term before the accepting
term does. `drop` for TCP port 25 does so for TCP port 443 after `accept` for TCP port 80.
VPP drops all those fragments, so the limited term is accepted. The plan sees this only when
each protocol and address match of the drop covers one of the limited term.

The chain policy follows the last term, so it must be `drop`. A chain with
`policy accept` is refused even when a last term drops everything.

Two terms are apart only when two of their matches exclude each other: another
protocol (an ICMP type and TCP flags name one), another ICMP type, or prefixes or
port ranges that do not overlap. Any other match sets nothing apart.

All the chains share one policer slot on an interface, so two limits in different
chains that can match one packet are refused as well. The fix is one chain with the terms
of both, because VPP reads [one filter chain](#one-filter-chain-in-each-direction) in each
direction anyway.
<!-- source: internal/plugins/firewall/vpp/limit_neighbors.go -- neighborsOf, termsShareAPacket, termsShareAFragment, takesFragmentsOf, matchesExclude, refuseLimitsSharedByChains -->
<!-- test: internal/plugins/firewall/vpp/limit_neighbors_test.go TestVerifyLimitNeighbors, TestVerifyLimitAfterADropAndAnAccept, TestLimitsOfTwoChains -->

### One chain of tables per interface

An interface holds one policer table for IPv4. VPP answers success to a second
binding and ignores it. So all the terms go in one chain of tables: a packet that
misses in a table goes on to the next, and the first session it hits decides.

| Step | Hits | What it does |
|------|------|--------------|
| root | Nothing | It is what the interface is bound to |
| first | A packet with a TCP, UDP or ICMP header that a term limits | Sends it to the policer of the term |
| gate | Every other packet with fragment offset 0 | Lets it pass |
| later | A later fragment with the protocol and addresses of a limited term | Sends it to the policer of the term |

A packet that hits nothing passes. The gate is needed because the tables of `later`
compare no port: without it, they would limit a whole packet to another port.

VPP has no "stop here, no limit": a hit always goes to a policer. So the gate sends its
packets to one more policer, `ze-fw/pass`, whose three actions all transmit. Every packet
that reaches the gate updates that policer, and all workers share its one cache line.
Ze accepts that cost, and nobody has measured it.

In `first` and `later`, terms share a table only when they follow each other and compare
the same octets, which keeps the order of the terms.

VPP reads from the start of the frame. The IP header sits behind 14 octets of
Ethernet header and 4 for each VLAN tag, so interfaces with a different number of
tags get a different chain. A main interface also gets frames with one tag of VLAN id 0,
which carries a priority alone, and VPP leaves the tag in the buffer. So each step of its
chain has tables for both forms. Interfaces with the same offset share one chain. When all
the terms compare the same octets, that is 7 tables for main interfaces and 4 for VLANs.
<!-- source: internal/plugins/firewall/vpp/limit_layout_linux.go -- frameLayouts, layoutTables, firstFragments, laterFragments, passPolicer -->
<!-- source: internal/plugins/firewall/vpp/classify_linux.go -- limitChain, addLimits, addLimitChain -->
<!-- test: internal/plugins/firewall/vpp/limit_layout_linux_test.go TestTablesOfOneLimit, TestTablesOfTwoLimits, TestLaterFragmentsTakeTheFirstTerm, TestInFrame -->
<!-- test: internal/plugins/firewall/vpp/limit_linux_test.go TestLimitSeveralTermsOnOneInterface, TestLimitDisjointTermsApplied, TestLimitOnAVLANSubInterface -->

To learn whether a slot is free, the backend adds its table, deletes it and adds
it again. The delete is the one call for which VPP compares the tables.
<!-- source: internal/plugins/firewall/vpp/ops_limit_linux.go -- claimPolicerSlot -->
<!-- test: internal/plugins/firewall/vpp/limit_linux_test.go TestClaimPolicerSlot, TestLimitRefusesASlotOfAnotherOwner -->

### Which objects are the firewall's

| Object | How Ze knows it after a restart of Ze |
|--------|----------------------------------------|
| Policer | Its name starts with `ze-fw/`. Traffic control names its own `ze/<interface>/<class>` and deletes every other policer named `ze/...` when it starts |
| Classify table | It holds a session whose opaque index is `0x5a654657` |
| Root table | It has no session, and its mask holds the offset of the IP header and the mark `0x5a654657` |
| Table with no session yet | A miss goes on to a table of one of the rows above |

An interface is bound to a root table, one for each offset of the IP header. VPP changes
where a table sends its misses in one call, so a reload replaces the tables with no slot
call and no moment without a limit: the new tables of `first` and `later` go in front of
the previous ones, and the previous ones go after the ACLs changed. The root and the gate
stay.

A create that VPP carries out and does not answer leaves a table whose index Ze does not
know. The last row finds it, because Ze creates each table in front of another of its
own. The last table of a new chain has none behind it, so it goes on to the root until
the chain is whole, and only then is the root linked to the chain. The undo of a failed
create deletes the lost table before the one behind it, so no table is left that goes on
to a deleted one. A lost root goes on to no table, and the next apply uses it as its own.
When the undo gets no answer either, the next apply finds all that is left. It deletes
first what no other table goes on to.
<!-- source: internal/plugins/firewall/vpp/ops_limit_linux.go -- recognizeLimitTables -->
<!-- source: internal/plugins/firewall/vpp/classify_linux.go -- addNewChain, deleteUnansweredTable, adoptChain, frontToBack -->
<!-- test: internal/plugins/firewall/vpp/limit_layout_linux_test.go TestRecognizeLimitTables -->
<!-- test: internal/plugins/firewall/vpp/limit_order_linux_test.go TestApplyAfterAFailedOne -->

Within one Ze process the backend remembers the indexes. A policer that is
already right is left alone, because an update fills its bucket and clears its
counters. A changed one is updated in place, and an undo writes its previous rate
back.

The first apply of a new Ze, and the first after a failed undo, reads the limits
from VPP. They hold until the ACLs that need them are replaced, as in any reload.

VPP keeps the policer slot of an interface it deletes, and gives the index to a later
interface. It clears a slot only for a caller that names the table in it, refuses that call
while no interface has the index, and lists no slots. Two things follow:

- A slot can still hold a root of the deleted interface, for another offset of the IP
  header. When a claim fails, Ze therefore releases each root it knows from that slot, and
  claims it again. Only a slot that holds none of them belongs to another owner.
- Ze never deletes a root it bound. With the root gone, nothing could clear the slot, and
  the later interface could have no limit. When the last limit goes, the root loses the
  tables behind it and stays.

So up to three empty tables, one for each offset of the IP header, stay in VPP after the
last limit until VPP restarts. Each keeps its 1 MB heap. A later limit uses them again.
<!-- source: internal/plugins/firewall/vpp/classify_linux.go -- limitChain, adoptLimits, addLimitChain, bindRoot, removeLimits -->
<!-- test: internal/plugins/firewall/vpp/limit_order_linux_test.go TestRefusedFirstApplyKeepsTheLimitsOfAnEarlierZe -->
<!-- test: internal/plugins/firewall/vpp/limit_linux_test.go TestLimitAfterZeRestarted, TestLimitRemoved, TestLimitOnAReusedInterfaceIndex, TestLimitOnAReusedInterfaceIndexAfterZeRestarted, TestLimitsRemovedAfterZeRestartedKeepTheRoot -->

## Traps

<!-- source: internal/plugins/firewall/vpp/binapi_imports.go -- blank-import anchor -->

- **The GoVPP ACL binapi is not vendored by default.** Same trap as the traffic
  backend's policer binapi. The fix is a blank-import anchor file and then
  `go mod vendor`.
- **`resetBackends()` in tests must clear the verifiers map too.** Adding
  `verifiers` to the same mutex-protected state as `backends` means the test
  reset has to cover both.
- **`./le repo update` rewrites `all.go`.** The codegen script discovers the plugin
  package. A manual edit is overwritten.
- The plugin path is `internal/plugins/firewall/vpp/`, not `firewallvpp/`,
  matching `traffic/vpp/`, `firewall/nft/` and `fib/vpp/`.

## Facts

| Fact | Source | Status | Date |
|------|--------|--------|------|
| VPP v26.06 `acl_plugin` evaluates every ACL bound to an interface in `acl_vector` order and stops at the first matching rule across all bound ACLs, so a catch-all default-policy rule in an earlier ACL hides every later ACL on that interface. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/acl/public_inlines.h, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/acl/hash_lookup.c | verified: `linear_multi_acl_match_5tuple` and `multi_acl_match_get_applied_ace_index` read from pinned VPP v26.06 commit `c3200b88dc46bd380f00a49ca3392a102cc1980b` | 2026-12-18 |
| VPP v26.06 `acl_plugin` provides per-interface per-rule combined packet and byte counters via `acl_stats_intf_counters_enable` in `acl.api` and `am->combined_acl_counters` in the VPP stats segment. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/acl/acl.api, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/acl/public_inlines.h | verified: `acl_stats_intf_counters_enable` (lines 493-499) and `acl_plugin_match_5tuple_inline_and_count` (lines 675-714) read from pinned VPP v26.06 commit `c3200b88dc46bd380f00a49ca3392a102cc1980b` | 2026-12-18 |
| VPP v26.06 `flow.api` exposes `flow_add_v2`, `flow_enable`, `flow_disable`, and `flow_del`; there is no `flow_disable_v2` RPC and no binary API RPC to dump installed flows or read per-flow hit counters. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/flow/flow.api, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/flow/flow_api.c | verified: `flow.api` and `flow_api.c` read in full from pinned VPP v26.06 commit `c3200b88dc46bd380f00a49ca3392a102cc1980b` | 2026-12-18 |
| VPP v26.06 `src/drivers/octeon/flow.c` unconditionally attaches `ROC_NPC_ACTION_TYPE_COUNT` to every installed hardware flow, hardcodes `attr.priority = 1` with no accept/pass action in `flow.api`, supports N-tuple IPv4/IPv6 with TCP/UDP/SCTP/ESP plus masked ports, supports `FLOW_TYPE_GENERIC_V2` with hex-ASCII `spec`/`mask` parsing Ethernet, dot1q/dot1ad VLAN tags (`ROC_NPC_ITEM_TYPE_VLAN`), IPv4/IPv6/MPLS, and L4 headers (ESP, UDP, TCP including TCP flags, SCTP, ICMP, ICMPv6, IGMP, GRE), reads hit counts in `oct_flow_query()` for CLI display only, and rejects `VNET_DEV_PORT_CFG_GET_RX_FLOW_COUNTER` in `oct_flow_validate_params` and `oct_flow_ops_fn`. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/drivers/octeon/flow.c, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/drivers/octeon/format.c | verified: `flow.c` (lines 139-144, 185, 240-444, 575-615, 685-762, 824-826, 867-918) and `format.c` (lines 167-183) read from pinned VPP v26.06 commit `c3200b88dc46bd380f00a49ca3392a102cc1980b` | 2026-12-18 |
| On a Marvell OCTEON 10 CN103 (Asterfusion ET2700-2P2S), the NPC hardware MCAM drop-rule capacity and sustainable 64-byte hardware drop rate (target ~74 Mpps / 50 Gbps alongside 50 Gbps IMIX forwarding) are unknown until measured on a loan unit. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/drivers/octeon/flow.c | unverified: manual VPP CLI hardware-flow capacity and 64-byte packet-generator drop-rate test on a real CN103 unit settles capacity and confirms ~74 Mpps before implementing hardware drop offload | 2026-12-18 |
| On a Marvell OCTEON 10 CN103, whether packets dropped by an NPC hardware flow rule still increment the port RX packet and byte counters returned by `roc_nix_stats_get` (`rx_ucast`/`rx_octs` vs `rx_drop`) is unknown until measured on a loan unit. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/drivers/octeon/counter.c | unverified: sending matched traffic through an active CN103 `flow add ... drop` rule while reading `show hardware-interfaces` and VPP stats-segment RX counters settles whether hardware drops leave the RX counter | 2026-12-18 |
