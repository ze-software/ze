# Container networks

A container that Ze starts has a network namespace with a loopback device. The
container plugin's `network` package gives it more: a bridge per container
network, one link per attachment, and outbound translation. The package runs
in the container plugin's process and reaches the interface and firewall
components only through the engine client, so it behaves the same whether the
plugin runs internal or forked. The container package never imports it: it
fills the plugin's seams from its own `init()`.

This page describes the complete implementation of
`spec-container-3-network`, verified by the
promoted `test/container/` functional tests (63 `.ci` tests total, including
the 22 network functional tests promoted in `5664588467`). It covers V-1, V-9
(listener conflict contribution against Ze's own listeners), name resolution,
the two network listings, the forwarding defaults, the `enabled` rule of the
tables, the `container-fib-ipv4` and `container-fib-ipv6` kernel enrolments,
and all eight network sibling runtime doctor checks and diagnostic codes.

## Config

| Node | Under | What the package does with it |
|------|-------|-------------------------------|
| `network NAME` | `container` | A bridge named `zcn-` plus the name. The name holds 1 to 11 lowercase letters, digits and interior hyphens, and a longer one is refused, never shortened. The list carries `ze:backend "kernel"` |
| `prefix` | `container network` | One per family, masked. IPv4 1 to 30, IPv6 1 to 126. Two networks must not overlap |
| `gateway` | `container network` | One per prefix, a host address of it. Absent: the network address plus one. It is on the bridge and is each container's default route |
| `mtu` | `container network` | 68 to 16000, default 1500, at least 1280 with an IPv6 prefix. Set on the bridge and on both ends of every link |
| `masquerade` | `container network` | Default true: outbound traffic is source-translated |
| `network NAME`, `address`, `mac-address` | `container instance` | An attachment, `ordered-by user`: the first entry has the Linux name `eth0` inside the container |
| `host-namespace network` | `container instance` | Shares the host network namespace. Refused beside `network`, `port`, or a `net.*` `sysctl` (V-1), with or without configured networks; `name-server` remains allowed |
| `name-server` | `container instance` | Resolver addresses written into the container's `/etc/resolv.conf`; when absent, inherits the router's selected DNS servers (configured `system name-server` or learned via DHCP/PPPoE/RA through `dnssource.Follower`), deduplicated with loopback addresses stripped; never reads the host's `/etc/resolv.conf` |
| `enabled` | `container instance` | Default true, read as the runtime reads it. A disabled instance keeps its attachments and its addresses, and its ports are judged at verify but not translated |
| `port NAME`: `protocol`, `public-address`, `public-port`, `container-port` | `container instance` | A published port: `protocol` tcp (the default) or udp; `public-address`, at most 16, the router addresses it is published on, none meaning every address in each family the instance's first network has a prefix of; `public-port` and `container-port`, one port or a first-last range from 1 to 65535, mandatory. At most 256 ports in one config |

The attachment's key is a string with the network name's constraints. The
package's rules refuse a name the network list does not hold. It is neither a
`leafref` nor a `ze:reference`: no list key in the tree is either today.

## The rules

`parseSections` is the network sibling's parse (`RegisterConfigSibling`), so
the same rules run at `ze config validate`, at a reload's verify and at the
boot configure. Every refusal is an operator error with the line that fixes it.
The rules are V-1, V-4, V-5, V-13 to V-17 and V-19 of the operator surface spec's
table V-1, and one more: a config with a container network and no `interface`
section, or no `firewall` section, is refused naming the section to add,
because the bridge, link and table requests are refused while the component
is not loaded, and its section is what loads it. V-1 and `name-server` run on
every instance even when no container network is configured.

For V-19, the config component's engine-owned `ze:backend` walk judges the
container network list's `ze:backend "kernel"` annotation against the primary
data-plane selector (`interface backend`), so the annotation is the one
statement of what the bridge needs and a network under `interface backend vpp`
is refused naming the network path and `set interface backend kernel`. The
container plugin keeps only its semantic firewall rules in `checkBackends`,
reading the firewall backend through the config component's selector resolution:
a translating network needs the `kernel` firewall backend because each network's
outbound chain is a regular chain, which the VPP firewall verifier refuses, and
a published port needs it too because its terms match `destination-local`, which
the VPP verifier refuses.

The port rules are V-6 and V-18. A port on an instance with no `network` entry
is refused (V-18). Two ranges of different lengths, a range that runs
backward, and two entries that publish one protocol and an overlapping port
range on the same router address, or where either has no public address, are
refused (V-6), across instances and within one. A public address of a family
the instance's first network has no prefix of is refused, because the port is
translated to the instance's address on that network in the public address's
family. A range is accepted only onto the same range: a destination
translation to a port range keeps a connection's port when it lies inside the
range and has no form that shifts it, so `8000-8010` onto `5000-5010` would
not be exact and is refused.

Published ports also join Ze's listener conflict check through
`config.RegisterListenerContributor` (rule V-9). Enabled instances contribute
one endpoint per `public-address`, or `0.0.0.0` for an IPv4 prefix and `::`
with `V6Only: true` for an IPv6 prefix on the instance's first configured
network when `public-address` is empty. Disabled instances are skipped, ranges
set `EndPort`, and `Service` is `container INSTANCE port PORT`, so a clash
against any `ze:listener` service fails validation naming both.

## Addresses and names

| Fact | Rule |
|------|------|
| Assigned address | The lowest host address of the prefix that is not the gateway, not set by an operator, not stored for another attached instance, and not carried by the link of a container that left the network and has not ended |
| Record | One state key per network, `meta/container/address/{network}`: each attached instance's addresses and slot, written whole, read tolerantly. An instance whose attachment left is dropped from it, which releases its address. A network that left the config keeps its record |
| Slot | The lowest number no other attachment of the network holds, stored with the address. The interface component names the host end `zc-INDEX-SLOT` from the bridge's interface index |
| Hardware address | The `mac-address` value, else six bytes of the SHA-256 of the network and instance names with the locally administered bit set and the multicast bit clear |
| Grant | The package grants the plugin the device name prefix `zc`, which covers the bridges and the host ends, and reserves the kernel tables `ze_container` and `ze_container6` |

## The apply

The sibling's apply runs before the supervisor's, so a bridge exists before a
container of the new config starts. It reads and writes each network's record,
sends the complete set of bridges (`OwnedBridgesReplace`, with each gateway
address) and the complete set of tables (`FirewallTablesReplace`), then keeps
the links each instance's start makes. A config with no network sends nothing
unless an earlier set must be withdrawn, so a container config without a
network never needs the two components. The plugin starts after the interface
and firewall plugins when they are loaded (`StartAfter`), and loads neither.

The tables, one of family ip and one of family ip6, follow the config: per
translating network, a postrouting term sends traffic from its prefix to the
network's own chain, which returns when the output interface is the bridge, so
traffic between two containers of the network keeps its source, and
masquerades otherwise. Per published port, in each family it is published
in, one destination translation term sits in a nat chain at prerouting, for a
client beyond the router, and the same term in a nat chain at output, for a
connection the router itself opens, both at priority -100. A term matches the
protocol, the public port, `destination-local` and the public address when one
is set, and translates to the instance's assigned address on its first
network and the container port (the address alone for a range, which keeps
the port). Its name is `port_INSTANCE_PORT`, with `_N` for the Nth public
address; no instance or port name holds an underscore, so two names never
collide. Only the first packet of a connection crosses a nat chain, so the
replies of a translated connection are never masqueraded. A family nothing
uses has no table, and a config with none sends an explicit empty table map.

The tables follow the config, not the run state: an enabled container's
terms exist while it is stopped, and a disabled container has none, so a
connection to its port is never translated to an address nothing holds. A
disabled container keeps its address record, so enabling it again gives it
the same address, and its ports still take part in the V-6 rules, so the
config stays valid when it is enabled again.

### The firewall policy and the port-blocked check

Publishing a port never opens the operator's firewall policy. The translation
tables are the plugin's own, and the plugin writes nothing into a table the
operator owns. A connection from beyond the router to a published port is
translated at prerouting and then forwarded to the container, so it crosses
every base chain at the forward hook, and a drop in any of them is final. The
policy must accept, at the forward hook, the protocol to the container port
(the destination after translation) leaving by the network's bridge `zcn-NAME`
or going to the instance's address, and the replies, by connection state
`established,related` or by input interface the bridge. A connection the
router itself opens is translated at the output hook and does not cross the
forward hook.

The doctor check `container-port-blocked` reports a published port the policy
blocks, as a warning under `doctor-container-port-blocked`, and reports
`doctor-container-port-policy-indeterminate` when a sourced destination group
cannot be evaluated against the firewall's applied state. It runs in the
plugin's process, internal and forked alike. For static-only firewall configs
it makes no engine call: the parse reads the `firewall` and `policy` roots
beside the container root (`container.RegisterSiblingConfigRead`), resolves
static `@group` references on each accepting term through `policygroup`, and
keeps, in the network config, each base chain at the forward hook whose policy
is drop, with the resolved output interfaces, destination prefixes, and any
sourced `policy address-group` names of each usable accepting term. When an
accepting term names a sourced (`url` or `dns`) address group on
`destination-address`, the check queries the firewall's read-only
`show firewall applied-destinations` command over the engine client (declared
via `cli:show firewall applied-destinations`), evaluates the concrete applied
destination intervals for that generation, and re-evaluates on each check run
so generation advances take effect immediately. If the table is held back or
the applied-destination view is unavailable, the check emits
`doctor-container-port-policy-indeterminate` naming the group and fix rather
than treating an unknown destination as a wildcard or proof of a blocked port.

| Fact | Behaviour |
|------|-----------|
| What it reads | The committed `firewall` and `policy` config sections delivered together in the same transaction (`acceptOf` resolves static `destination-address` via `policygroup.ResolveStatic`, records sourced `destination-address` group names on `ForwardAccept.SourcedGroups`, and resolves `output-interface` via `policygroup.ResolveInterface`), plus the read-only `show firewall applied-destinations` snapshot when any forward accepting term names a sourced address group. Missing or invalid policy-group definitions propagate an error. It does not read arbitrary non-Ze nftables rules written with another tool |
| When a port is reported | A dropping forward chain whose table carries the family of the port's target (`inet` both, `ip` IPv4, `ip6` IPv6) holds no usable accepting term that names the bridge as `output-interface` (exact name, trailing-asterisk prefix, or resolved `@interface-group` member) or a resolved `destination-address` prefix/interval (literal, static `@address-group` member, or applied sourced `@address-group` interval) that holds the target. Because nftables ANDs every match in a `when` block, a term whose present `destination-address` resolves to zero effective prefixes — explicit `none`, a group holding `none`, or an empty complement (`EmptyComplements`) — matches no packets and `acceptOf` excludes it from `ForwardChain.Accepts` even when `output-interface` matches the container bridge |
| When a port is indeterminate | A dropping forward chain holds an accepting term naming a sourced `policy address-group` on `destination-address`, no other static term already accepts the target, and either that firewall table is held back (unpopulated sourced group) or the `show firewall applied-destinations` query is unavailable. Emits `doctor-container-port-policy-indeterminate` naming the group and fix (`update policy address-group <name>`), never assuming wildcard allow or confirmed block |
| What it does not judge | The rest of a term (protocol, port, or source address). It reports a port a term accepts by another match; it does not see a drop term ahead of the accepting one, or a chain at the input or output hook |
| The finding | One per port entry and blocking chain: the container, the port entry, the chain and the table, the bridge and the address |
| The fix | The accepting term as `set firewall table T chain C term container_INSTANCE_PORT ...` lines (protocol, destination port the container port, output interface the bridge, `then accept`) followed by `commit now`, to paste into `ze config edit` |
| A policy commit | A commit that changes only the `firewall` or `policy` section is delivered to the plugin with the container root, gives a network config that differs when resolved chains change, and is applied, so the finding follows both firewall rules and policy-group edits; sourced group generation changes are observed on the next `show firewall applied-destinations` query without a commit |
| A disabled container | Has no translation and no finding |

<!-- source: internal/plugins/container/network/policy.go -- parseForwardChains, acceptOf, ForwardChain, ForwardAccept, portPolicy, publishedPorts, acceptingTerm, answerPortBlocked, codePortPolicyIndeterminate -->
<!-- source: internal/plugins/container/network/apply.go -- applied destination view plumbing -->
<!-- source: internal/plugins/container/network/register.go -- init -->
<!-- source: internal/plugins/container/register.go -- cli:show firewall applied-destinations send declaration -->
<!-- source: internal/plugins/container/sibling_engine.go -- DispatchCommand -->
<!-- source: internal/component/firewall/applied_destinations.go -- appliedDestinations, handleFirewallPluginCommand -->
<!-- source: internal/core/policygroup/resolve.go -- ResolveStatic -->
<!-- source: internal/core/policygroup/typed.go -- ResolveInterface -->
<!-- source: internal/test/containerprobe/policy.go -- blocked, adopt -->
<!-- source: test/container/port-blocked-address-group.ci -- container port-blocked check with policy address-group, interface-group, none, and empty complement -->

### Kernel enrolments and network doctor checks

Local-address matching for published ports is enrolled on Linux in
`internal/plugins/container/register_network_kernelcap_linux.go` through
`kernelcap.MustRegisterModule` (which automatically registers each
enrolment's `-unavailable` and `-unknown` diagnostic codes):

- `container-fib-ipv4` (`CONFIG_NFT_FIB_IPV4`, module `nft_fib_ipv4`, leaf
  `container instance port`, in use when any enabled instance publishes a port
  on an IPv4 family via `containerPortFamilyInUse(true)`).
- `container-fib-ipv6` (`CONFIG_NFT_FIB_IPV6`, module `nft_fib_ipv6`, leaf
  `container instance port`, in use when any enabled instance publishes a port
  on an IPv6 family via `containerPortFamilyInUse(false)`).

All network diagnostic codes are registered from `network/register.go` via
`diagnosticCodes` in `network/doctor.go`:

- Config/verify codes: `doctor-container-network-backend`,
  `doctor-container-address-conflict`, `doctor-container-port-conflict`,
  `doctor-container-host-network-settings`.
- Runtime codes: `doctor-container-network-device-conflict`,
  `doctor-container-network-device-state`,
  `doctor-container-link-attach-failed`,
  `doctor-container-address-overlap-learned`,
  `doctor-container-translation-not-applied`,
  `doctor-container-forwarding-disabled`,
  `doctor-container-port-blocked`,
  `doctor-container-port-policy-indeterminate`,
  `doctor-container-resolver-empty`.

Alongside `container-port-blocked` (order 798), `manager.doctorChecks()`
registers seven additional runtime sibling doctor checks through
`container.RegisterSiblingDoctorCheck`:

| Check | Order | Code | Severity | What it checks |
|-------|-------|------|----------|----------------|
| `container-network-device-conflict` | 799 | `doctor-container-network-device-conflict` | error | Foreign or unmarked device conflicts returned by `OwnedBridgesReplace`; cleared on success or when no networks are configured |
| `container-network-device-state` | 800 | `doctor-container-network-device-state` | error | Non-conflict bridge apply failures plus live host interface inspection verifying each `zcn-<name>` bridge exists, is up (`FlagUp`), and holds its gateway addresses |
| `container-link-attach-failed` | 801 | `doctor-container-link-attach-failed` | error | Per-instance link attach failures recorded in `manager.created`; cleared on successful attach, `ended()`, or instance removal from config |
| `container-address-overlap-learned` | 802 | `doctor-container-address-overlap-learned` | warning | Non-`zcn-`, non-`zc-` host interfaces of the default network instance holding an address inside a configured container network prefix. The members of a named instance are left out: their addresses are in another routing table |
| `container-translation-not-applied` | 803 | `doctor-container-translation-not-applied` | error | Translation table build or `FirewallTablesReplace` failures; cleared on success or when no tables are needed |
| `container-forwarding-disabled` | 804 | `doctor-container-forwarding-disabled` | warning | On Linux, `/proc/sys/net/ipv4/conf/all/forwarding` and `/proc/sys/net/ipv6/conf/all/forwarding` for active configured network families (`"0"` reports a warning; non-Linux returns nil) |
| `container-resolver-empty` | 805 | `doctor-container-resolver-empty` | warning | Instances tracked in `emptyResolvers` whose resolved nameserver list was empty at start; cleared on non-empty resolve or `ended()` |

<!-- source: internal/plugins/container/register_network_kernelcap_linux.go -- init, containerTableInUse, containerPortFamilyInUse -->
<!-- source: internal/plugins/container/network/doctor.go -- diagnosticCodes, manager.doctorChecks, answerNetworkDeviceConflict, answerNetworkDeviceState, answerLinkAttachFailed, answerAddressOverlapLearned, answerTranslationNotApplied, answerForwardingDisabled, answerResolverEmpty -->
<!-- source: internal/plugins/container/network/doctor_linux.go -- probeForwardingDisabled -->
<!-- source: internal/plugins/container/network/doctor_other.go -- probeForwardingDisabled -->
<!-- test: internal/plugins/container/network/doctor_test.go -- TestNetworkDiagnosticCodesAndChecksRegistered, TestDoctorNetworkDeviceConflictAndRecovery, TestDoctorNetworkDeviceState, TestDoctorLinkAttachFailedAndRecovery, TestDoctorAddressOverlapLearned, TestDoctorTranslationNotAppliedAndRecovery, TestDoctorForwardingDisabled, TestDoctorResolverEmptyAndRecovery -->

### The forwarding defaults

A connection from beyond the router to a published port, and a container's
connection to a host beyond the router, are forwarded, and the operator's
policy at the forward hook must accept them. The kernel forwards a family
only while its forwarding setting is on, so the apply claims, through the
engine client's `EmitEvent`, the sysctl plugin's default
`net.ipv4.conf.all.forwarding=1` while a network has an IPv4 prefix and
`net.ipv6.conf.all.forwarding=1` while one has an IPv6 prefix. The keys are
the ones `fib-kernel` claims, so the sysctl plugin sees one key claimed by two
sources and keeps it on until both withdrew.

| Fact | Behaviour |
|------|-----------|
| Source | One per family, `container-network-ipv4` and `container-network-ipv6`. The sysctl plugin withdraws every key of a source at once (`clear-source-defaults`), so a family is withdrawn without touching the other, or the runtime's own claim under the source `container` |
| Override | The operator's `sysctl setting` for the key outranks the default. The sysctl plugin writes the operator's value and logs that the default is overridden |
| Shared claim | A default another source holds stays claimed under that source, and clearing one source hands the key to the next (`internal/component/sysctl/sysctl.go`, `dropDefaults`) |
| Withdrawal | When no network uses a family any more, the apply clears its source, and the sysctl plugin restores the kernel's value once no source claims the key. The daemon's stop restores every original value |
| Idempotence | A claim is emitted once when a family becomes used, and withdrawn once when it stops being used. A second apply of the same config emits nothing, and a config that never had a network emits nothing |

## Listings and detail summary

The package registers two commands in the container plugin's command module:

- `show container network list` (`ze-container:show-network-list`): rows under `networks` with columns `name`, `prefix`, `gateway`, `interface`, `mtu`, `masquerade`, `attached`.
- `show container interface list` (`ze-container:show-interface-list`): rows under `interfaces` with columns `instance`, `network`, `interface`, `address`, `mac-address`, `state` (`address` declared as an address field). Stopped attachments show their assigned address, empty `interface`, and state `stopped`; running attachments show the host-end name returned by `OwnedLinkCreate` and state `up`.

`InstanceNetworkSummary(instance)` exposes one instance's attachment rows and published port summaries from the last applied configuration and live link state for `show container list | extensive`.

## The participant

| Call | What it does |
|------|--------------|
| Contribute | Validates the instance name, resolves its nameservers (configured `name-server`, else the router's selected DNS servers from `dnssource.Follower` with loopback stripped and deduplicated; empty writes `# no resolvers configured` and records `emptyResolvers` for `doctor-container-resolver-empty`), atomically writes `/run/ze-container/resolv/<instance>.conf`, and returns it as a read-only `/etc/resolv.conf` mount |
| Created | For an attached instance: removes any link still recorded under the instance's name, reads the inode of `/proc/PID/ns/net`, then asks for one link per attachment in order (bridge, slot, process id, inode, `ethN`, hardware address, mtu, addresses with the prefix length, gateways), keeping each returned host-end name in `live`. A refusal removes what it made, on a context of its own, and fails the start. An instance with no attachment returns at once |
| Ended | Always removes `/run/ze-container/resolv/<instance>.conf` and clears its `emptyResolvers` entry (host-network and unattached instances included). Removes the links of an instance whose created call made them. A refused removal is logged at info: the kernel removes a pair with its namespace and the next start removes the record first. No address is released |

The production manager sweeps stale `.conf` and `.tmp` files from `/run/ze-container/resolv` once on its first `apply`.

## Facts

| Fact | Source | Status | Date |
|------|--------|--------|------|
| On Linux `7.3.0-ze`, both `/proc/sys/net/bridge/bridge-nf-call-iptables` and `/proc/sys/net/bridge/bridge-nf-call-ip6tables` are `1`, so bridged same-network container-to-container traffic crosses the forward hook on the runtime kernel (A-8). | test/container/container-network-same-network-filter.ci, 5664588467 | verified: `container-network-same-network-filter.ci` passed in QEMU on Linux `7.3.0-ze` and matched a non-zero forward-chain counter for `iifname "zcn-lan" oifname "zcn-lan"` against `bridge-nf-call-iptables=1` (with `bridge-nf-call-ip6tables=1` confirmed on the same kernel) | 2026-12-20 |

<!-- source: internal/plugins/container/network/register.go -- init, registered -->
<!-- source: internal/plugins/container/network/register_tables.go -- init -->
<!-- source: internal/plugins/container/network/verify.go -- parseSections, parseInstancesWithoutNetwork, checkHostNetworkConflict, parseSystemNameServers, parseNameServers, Config, Network, Instance, Attachment, checkComponents, checkInterfaceConfig, checkNetworkAttachments -->
<!-- source: internal/plugins/container/network/resolver.go -- manager.contribute, resolveNameservers, writeResolverFile, removeResolverFile, sweepResolversOnce, checkInstanceName -->
<!-- source: internal/plugins/container/network/command.go -- networkListDecl, interfaceListDecl, InstanceNetworkSummary, manager.handleShowNetworkList, manager.handleShowInterfaceList -->
<!-- source: internal/plugins/container/network/backend.go -- checkBackends, resolveFirewallBackend -->
<!-- source: internal/plugins/container/network/address.go -- assign, lowestFree, addressRecord, decodeRecord -->
<!-- source: internal/plugins/container/network/name.go -- bridgeName, derivedHardwareAddress, containerLinkName -->
<!-- source: internal/plugins/container/network/apply.go -- manager, apply, assignAll, bridgeSet, planLinks -->
<!-- source: internal/plugins/container/network/tables.go -- buildTables, familyTable, publishedTerms, portTerms, translationTarget, publishes -->
<!-- source: internal/plugins/container/network/forwarding.go -- forwardingWanted, forward, claimForwarding, withdrawForwarding -->
<!-- source: internal/plugins/container/network/port.go -- parsePorts, checkRanges, checkPorts, portEndpoints -->
<!-- source: internal/plugins/container/network/listeners.go -- containerPortEndpoints, portEntryEndpoints, portBindAddresses -->
<!-- source: internal/test/containerprobe/serve.go -- serve, published, refused -->
<!-- source: internal/plugins/container/network/attach.go -- participant, created, ended -->
<!-- source: internal/plugins/container/network/namespace_linux.go -- namespaceInode -->
