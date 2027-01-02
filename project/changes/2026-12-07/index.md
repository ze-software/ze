# 2026-12-07 – 2026-12-31 (25 days)

This update covers more than three weeks, up to the last day of 2026, and it is the largest so far. One Ze router can now keep several networks apart, Ze manages its own VPP data plane, and it runs containers without Docker. The CLI is drawn on your own machine, and an AI assistant can help on a router which has no Internet access. All of these are experimental, and people running `main` should read "Changes to check" before upgrading, starting with the one about SSH.

## 🧭 Several networks on one router

Until now, a provider with two customers using `10.0.0.0/8` needed two Ze routers. A network instance, which most engineers know as a VRF, is a set of interfaces with a routing table of its own, so both customers can now share one router and keep their addresses.

BGP for IPv4 and IPv6 unicast, OSPF, IS-IS, BFD and static routes run inside an instance. Ze can also be a provider edge router for MPLS L3VPN (RFC 4364, and RFC 4659 for IPv6). This example keeps two customers apart, and names the routes each one will share. To exchange them with your other edge routers, also configure a BGP peer with `ipv4/mpls-vpn` or `ipv6/mpls-vpn`, and LDP towards your backbone:
```ze
interface {
    backend kernel;
    ethernet red-lan { unit 0 { ipv4 { address [ 10.0.0.1/24 ]; } } }
    ethernet blue-lan { unit 0 { ipv4 { address [ 10.0.0.1/24 ]; } } }
}
network {
    instance red {
        table 1001;
        interface [ red-lan ];
        route-distinguisher 65000:10;
        route-target { both [ 65000:10 ]; }
    }
    instance blue {
        table 1002;
        interface [ blue-lan ];
        route-distinguisher 65000:20;
        route-target { both [ 65000:20 ]; }
    }
}
```

- Routes can be shared between two instances with `import { from <instance> { ... } }`, and a static route can point to another instance with `next-table`. On Linux, `next-table` needs Ze's own kernel.
- The firewall matches `input-network-instance` and `output-network-instance`, and a policy route can send traffic to an instance.
- SSH, the web interface, the looking glass, gRPC, gNMI, MCP and Prometheus can listen in an instance.
- Instances are added, changed and removed by a commit, without a restart.

On the Linux kernel, BGP, OSPF, IS-IS, BFD and L3VPN were tested against FRR 10.7.1, and BFD against BIRD 3.4.1 as well. In the L3VPN test, FRR needed extra configuration for the IPv6 routes, and no customer router took part.

When an instance runs BGP, only the routes BGP selected go to the other sites. Its connected, static, OSPF and IS-IS routes stay local. LDP, RSVP-TE, VRRP, IPsec and DHCP still run in the default instance only, and inter-AS L3VPN is not built. Ze does not yet check that a labelled packet arriving from a customer uses a label given to that customer, so leave `mpls enabled` off customer interfaces.

## 🚀 VPP becomes a full data plane

VPP forwards packets outside the Linux kernel. Ze could already program it, but you had to install VPP yourself and many features stopped at the kernel. Ze now runs its own patched build of VPP 26.06, starts it, watches it, and puts the interfaces, firewall and routes back when it restarts. VPP and the Linux kernel are the two data planes planned for the first release.
```ze
vpp { enabled true; }
interface { backend vpp; }
```

What now works on VPP:

- **Routing:** network instances, MPLS L3VPN, backup paths for OSPF fast reroute, RSVP-TE transit, and several SRv6 locators.
- **Routing protocols on VPP ports:** most VPP ports, VLANs and tunnels get a matching Linux device, so the routing protocols run over them. OSPF, IS-IS, LDP and BFD were tested this way against FRR 10.7.1. A BGP neighbour which is not directly connected also needs `fib { kernel { } vpp { } }`.
- **Interfaces:** bonds with LACP, bridges, VLAN cross-connects, DHCPv6 and VRRPv3 (IPv4 groups need `checksum rfc5798-compatible`).
- **IPsec:** `vpn ipsec backend vpp`, tested between two Ze routers. Traffic may leave in clear for a short time at start, and for longer if VPP refuses the final rule: then commit an IPsec change or restart Ze. Tunnels bound to an interface are not supported.
- **NAT:** IPv4 source and destination NAT, for each network instance. The 4 May update announced NAT44 on VPP, but it could not translate traffic usefully until now.
- **PPPoE:** each subscriber can have a speed limit, using the `policer` mode. The 9 November update said this was missing.
- **Fixes in VPP itself:** Ze's build corrects faults found in VPP 26.06, including a wrong checksum which made the far end drop some tunnelled packets.
- **Operations:** `show vpp`, selectable statistics, a time limit on every request, and `ze doctor` checks for CPU placement, memory, network cards, failed routes, and address translations or speed limits left behind in VPP.

Every appliance image includes VPP, and so do the nightly Linux downloads from 1 January 2027, and those of the first release will. To build an image without it, set `"vpp": false` under `image` in its build file. Ze no longer uses a VPP you installed yourself. L3VPN with Ze on VPP passed its test against FRR on 29 December. The DHCPv4 client, IPv6 router advertisements, the L2TP server, policy routing, connection tracking and GTSM still need the kernel, and the full comparison is at https://ze-software.net/release/master/guides/dataplane-features/

## ⌨️ A CLI which stays quick on a slow link

`ze cli` used to draw its screen on the router and send it over SSH, so on a distant or congested link every key press waited for a round trip. The screen is now drawn on your own machine. The router sends the command definitions once, then only what changed, and typing, completion and scrolling happen locally. `ze config edit` works the same way on the configuration of a running router.

Commits, validation, permissions and the masking of secrets stay on the router. `ze ssh` opens the terminal drawn by the router, and it is also what to use with a router running an older build:
```
ze cli --remote router.example.net:2222
ze ssh --remote router.example.net:2222
```

## 🤖 An AI assistant for routers without Internet access

Management networks rarely have Internet access, and an API key does not belong on a router. The assistant runs on the router and sends its requests to the model through your SSH session, so your laptop holds the key and contacts the model. Anthropic, OpenAI and servers compatible with the OpenAI API are supported, including one running on your laptop:
```
ze cli --remote router.example.net:2222 --ai-endpoint http://127.0.0.1:11434/v1 --ai-model qwen2.5:32b
request ai prompt explain why BGP peer 198.51.100.1 is not established
```
It works with your own permissions. It reads the state of the router, asks before running an operational command, and prepares configuration changes for you to review. It can not commit. Nothing is sent until you configure a model on your laptop, and `--no-ai` turns it off for a session. Your question and the output of the commands go to the model you chose. Ze masks the secrets it recognises, but review what you send to an outside provider.

## 📦 Containers on the router

A DNS filter or a monitoring agent often ends up on a second machine beside the router. Ze can now run it from a standard OCI image, with no Docker or containerd to install:
```ze-container-root
set interface backend kernel
set firewall backend kernel
set container registry docker.io source-address auto
set container network lan prefix 10.200.0.0/24
set container instance cache image redis:7
set container instance cache network lan
set container instance cache port redis public-port 6379
set container instance cache port redis container-port 6379
```
`ze create container image reference redis:7` downloads the image. Each container has limits by default (512 MiB of memory, one CPU core and 256 processes), and can have volumes, published ports and a health check, which reports a failure without restarting the container. `request container shell name cache` opens a shell. Containers need root and cgroup v2. The storage limit works only when Ze's data is on ext4 with project quotas: elsewhere the container starts without it and `ze doctor` reports an error. Publishing a port does not open your firewall.

## 🛰️ Routing and BGP

New:

- **Planned restarts keep BGP traffic flowing.** With `graceful-restart { short-lived { restart-time 120; } }` on Ze, and neighbours which support it, `ze request restart` keeps IPv4 and IPv6 unicast traffic flowing on the Linux kernel while Ze learns the routes again. A restarted Ze now waits up to 120 seconds for its neighbours before it advertises. One configured neighbour which stays down causes the full wait, so remove it, shut it down, or lower `bgp update-delay max-delay`. Tested against FRR and BIRD. On VPP, neighbours still drop Ze's routes when the session returns.
- **`show rib` answers for every protocol.** It lists each candidate route and why it was not chosen. Narrow it with `show rib bgp`, `ospf`, `isis`, `static`, `connected` or `bmp`, or ask for the winners with `show rib | best`.
- **IRR filters for each session.** `filters [ bgp-filter-irr ]` uses the AS-SET of the peer, then its group, then PeeringDB, and otherwise the prefixes registered to the AS itself. The session starts once the list is available, so a customer is never accepted unfiltered. If the IRR server can not be reached and no list is stored, the peer stays down with the reason `filter-data-wait`.
- `session { enforce-first-as false; }` accepts routes from a route server which does not add its own AS (RFC 7947), tested with FRR as the route server.
- A peer whose local address is missing waits for it and connects when it appears. A commit which would remove an address BGP uses is refused.
- Two sessions, one IPv4 and one IPv6, to the same router are now both accepted when they share a router ID.
- `request commit announce` holds a group of announcements and sends them when you end it.

Fixed:

- OSPF gives each of two parallel links its own next hop, so both carry traffic and each can protect the other. OSPFv3 no longer misses the routes behind a LAN neighbour when neither router is the designated one, and helping a neighbour restart no longer withdraws its routes.
- IS-IS recovers after a link goes down and comes back, and works on links with jumbo frames.
- LDP advertises its interface addresses, which FRR needs before it uses the labels, and refuses a label above 20 bits.
- The BMP receiver reads routes from peers with two-octet AS numbers correctly, and keeps the pre-policy, post-policy and outgoing views of a peer apart.
- A neighbour which asks for its routes again (enhanced route refresh, RFC 7313) no longer loses a route Ze sent just before.

## 📡 Firewall

- **Address groups which fill themselves.** One named list under `policy` can take its content from a URL, DNS names, a country, or the packets themselves, and firewall rules use it as `@name`. This example stops an IPv4 host from reaching the router for a minute after it tries Telnet. A sender can forge its address, so accept your management addresses in a term before `blocked`:
```ze
policy {
    address-group scanners {
        dynamic { family ipv4; timeout 60; size 4096; }
    }
}
firewall {
    backend kernel;
    table wan {
        family inet;
        chain detect {
            type filter;
            hook input;
            priority -10;
            policy accept;
            term blocked {
                when { source-address [ @scanners ]; }
                then { drop; }
            }
            term learn {
                when { protocol tcp; destination-port 23; }
                then { add-to-group { group @scanners; field source; } drop; }
            }
        }
    }
}
```
A country list follows where the addresses are registered, which can differ from where they are used. URL, DNS and country groups work in firewall rules on the kernel only.

- **Transparent proxy.** `tproxy { to-port <port>; }` hands TCP or UDP traffic to a local proxy without changing the packets, on the kernel firewall.

## 📡 Interfaces, VPN and broadband

New:

- **Link aggregation.** Interfaces can be grouped in a bond, with LACP (`802.3ad`) by default. It was tested with Linux and VPP, and reports from people using it with a hardware switch are welcome:
```ze
interface {
    backend kernel;
    ethernet uplink-a { }
    ethernet uplink-b { }
    bond uplink {
        member [ uplink-a uplink-b ];
        mode 802.3ad;
        unit 0 { ipv4 { address [ 192.0.2.1/24 ]; } }
    }
}
```

- **Named speed limits.** `policy shaper <name>` is shared by L2TP and PPPoE, and RADIUS can select one for a subscriber.
- IPsec supports 64-bit sequence numbers with `esn optional` or `esn required`.
- `show aaa servers` lists the RADIUS and TACACS+ servers. One which is down is skipped and checked again every 30 seconds.

Fixed:

- L2TP copes with many subscribers connecting at once. The service could freeze for good if a tunnel closed while its subscribers were still connecting, and calls were lost without an answer during a mass reconnection. Subscribers also connect sooner when the provider starts PPP straight away, because Ze no longer discards that first message.
- On the Linux kernel, a router with close to 5,000 L2TP or PPPoE subscribers would have reached the limit of 10,000 threads and stopped. A waiting subscriber no longer uses a thread. Each service was tested with 6,000 simulated subscribers from BNG Blaster, connecting, disconnecting and losing power together, without subscriber traffic. An L2TP tunnel now accepts 8,192 sessions by default instead of 1,024, and `max-sessions` still changes the limit. On Ze's own kernel, the interfaces of subscribers who leave together are removed in groups, which is quicker. With `cqm-enabled`, the memory for the quality history is taken as subscribers connect, and no longer all at start.
- An L2TP or PPPoE service which can not start no longer stops Ze.
- DHCP on a VLAN runs on that VLAN instead of its parent. DHCPv4 asks for NTP servers, and DHCPv6 follows the preference the servers send.
- NTP queries silent servers less often, and ignores the ones giving a wrong time.
- Removing `mtu` or `mac address` from an interface restores its original value.
- sFlow packet sampling, announced on 25 May, exported nothing on real Linux systems. It does now.
- An IPsec tunnel no longer expires when a link comes back just as its keys are due for renewal.
- A silent RADIUS accounting server no longer prevents the next one from being tried.
- With TACACS+ authorization, Ze no longer asks the server about commands its own plugins send to each other. A server which refused them could leave the neighbours of a route server without some routes.

## 🛟 Safer changes

- **Ze starts from the last good configuration.** Should `ze start` refuse your configuration, Ze runs the last version which ran on that router, leaves the refused text alone, and refuses new commits until it is corrected. The first start of a new router still stops. While Ze runs an earlier configuration, `show health` says so and `ze show doctor` gives the fix. This includes a router where an older release replaced a configuration written by a newer one, which was only logged before.
- **An upgrade is checked first.** Self-update asks the new release to validate your configuration, and keeps the old release if it does not accept it.
- **Commits warn before cutting you off.** `commit now` over a remote session stops when the change puts your access at risk. `commit confirmed <seconds>` applies it and returns to the previous configuration unless you confirm.
- **Two people can edit at once.** Ze asks before you overwrite a colleague's change, and the REST, gRPC and gNMI interfaces refuse a change which conflicts with a newer one.
- **A configuration file copied to an appliance gets one try.** Copy it to `/perm/ze/config-pushed.conf` and restart Ze. If Ze starts with it, it becomes the active configuration. If not, Ze runs the previous one, keeps your file as `config-pushed.conf.refused`, and gives the reason in the log.
- `insert` places a firewall term before or after another one.

## 💿 Platform

- The appliance moves to Linux 7.4. Update Ze and its kernel together.
- Nightly builds now include Debian packages for amd64 and arm64. They are unsigned: https://nightly.ze-software.net/ze/
- Reinstalling an appliance keeps its data when the partition is healthy, and the data partition grows to fill the disk.
- An appliance refuses a second update until it has rebooted into the first one. Before, the second could overwrite the system about to start. It also refuses updates during a test boot (`--testboot`), when one could overwrite the running system.
- Logs can go to several syslog servers, the console and the kernel log at the same time.
- `ze doctor` warns when the interfaces or routes in use no longer match what Ze installed, and names missing kernel features. `show health` no longer reports a problem with IPsec or L2TP on a router which does not use them, and still lists a service which is configured but not running.
- `show system kernel` reports the running kernel and its protections.

## 🔒 Security: logins and permissions

- **Command permissions could be bypassed.** A user denied `request plugin restart` could still run it by typing the plugin name between the words, and a deny rule written as a pattern could be avoided with capital letters. Routers which rely on deny rules were exposed.
- **RADIUS logins received full access** when no `system authorization` profile was configured. They now follow the profiles RADIUS names, and an unknown name grants nothing. Ze provides `admin` and `read-only` profiles.
- **The plugin debug session ignored command permissions.** Any user who could log in over SSH, even with a read-only profile, could open it and run commands their profile denies. Opening it now needs the right to run `plugin protocol`, and each command is judged and recorded under the user's own name.
- **TACACS+:** a refusal containing accented text was treated as no answer, so a local password could be accepted instead.
- **MCP, REST, gRPC and gNMI always need a login,** including from the router itself. The 9 November update said gNMI without a token was read-only.
- **Refused logins are limited** to 10 a minute for each client on SSH, the web interface, the looking glass, gRPC, gNMI, MCP and Prometheus. Logins from the router itself are limited only on gNMI and the looking glass.

## 🔒 Security: networks

- **Source access lists:** `allow-from` and `deny-from` now work on 18 services, including SSH, the web interface, L2TP, DNS and WireGuard.
- **Routing protocols:** OSPFv3 with IPsec accepted packets which were not protected. IS-IS sent unsigned packets when no key was valid. The BGP route leak check of RFC 9234 missed an IPv4 route sent in the same message as a VPN route.
- **IPv6 default route:** with `route-priority`, any host on the link could become the default router. Ze now also asks for `ipv6 accept-ra 2`.
- **IPsec on Linux:** when the kernel refused the final rule at start, unmatched traffic left in clear until the next commit. Ze now tries again every 10 seconds, and the traffic still passes until it succeeds.
- The image server answered on every address when no interface was named, and `ze install remote --ssh-password` showed the password in the process list. Both are now refused.

## ⚠️ Changes to check before you upgrade (for `main` testers)

- **SSH starts only with `enabled true`.** An `ssh` block without it used to start the service. Add this before you upgrade, or you may lose access:
```ze
set environment ssh enabled true
```

- **Around 80 commands were moved or removed,** and most old spellings are refused. Most follow one pattern, a subject and then a filter: `show bgp rib` is now `show rib bgp`, `show ospf route` is `show rib ospf`, `show interface brief` is `show interface | summary`, `show system kernel-log` is `show system kernel log`, and `| display` is `| select`. The upgrade section of the install guide lists the common ones: https://ze-software.net/release/master/guides/ze-install/
- **VPP:** Ze now runs only its own VPP. Nightly downloads carry it from 1 January 2027, so do not upgrade to an earlier one if you use VPP. SSH, the web interface and other services can now be reached through the VPP ports, so set `allow-from` first.
- **IPv6 default route:** if you use `route-priority` and learn the route from a router, add `ipv6 accept-ra 2`, or Ze no longer installs it.
- **Permission rules:** a rule which leaves out a value inside a command now matches nothing. `ze doctor` lists the ones to correct.
- **Plugin debug session:** a user of `ze bgp plugin cli` who is not an administrator now needs an `edit` entry with `action allow` and `match "plugin protocol"`, or a rule on the TACACS+ server.
- **No server is built in.** Ze contacts only what you configured, so set `system irr server`, `system peeringdb url` and `container registry` if you use them. Names are resolved by `system name-server`, and no longer through `/etc/resolv.conf`.
- **Outgoing connections name their address.** `source-address`, with an address or `auto`, is required for name servers, NTP, syslog, RADIUS, TACACS+, RPKI, BMP and flow export. An IPsec peer Ze connects to needs `local-address`.

## ⚠️ Changes to check: renamed and removed settings

- **Firewall and policy routes:** `from { }` is now `when { }`, `tcp-mss-set` is `tcp-mss`, and `domain-group` and `set` are replaced by the groups under `policy`. Each policy route rule ends with `accept`, `drop` or `continue`.
- **L2TP and tables:** `l2tp { shaper { ... } }` is now a named `policy shaper`, and `routing-table` is `routing { table ... }`.
- **BFD:** the timers of OSPF and of static routes move to a `bfd profile`. An empty `bfd { }` under OSPF now enables it, and without a profile detection takes 3 seconds instead of 150 milliseconds.
- **Long-lived graceful restart:** internal neighbours without support for it no longer receive stale routes. The July updates described the earlier behaviour, which `session { advertise-llgr-stale enable; }` brings back. Ze now keeps stale routes for one day at most, unless you raise `max-stale-time` for the family.
- **Graceful restart:** a router which forwards no traffic, such as a dedicated route reflector, should name its address families under `graceful-restart forwarding-state-always`, or its neighbours drop its routes after a restart until it sends them again.
- **Renamed:** `environment log` to `system log`, `--mcp-token` to `--mcp-secret`, IS-IS `auth-key-chain` to `key-chain`, `session irr enable` to `enabled`, the PKI `private { key }` to `private-key`, and the L2TP RADIUS `shared-key` to `key`. The OSPF timers lose their `-ms` ending and the BFD ones their `-us` ending, with the same units.
- **Removed:** `connection md5 ip`, `vpp external`, `ntp persist-path`, and `auth-mode none` for MCP and gNMI.
- REST and gRPC listen on `127.0.0.1` unless you name another address. TFTP, DHCP and image servers must name their interface.
- After an appliance update sent with `--no-reboot`, reboot before you send another one.
- Commit or note your saved drafts before you upgrade, because the new build can not read them.

Run `ze config validate` with the new build before you install it. It names each refused setting and how to correct it.

## 📚 Closing the RFC gap

Each MUST in the RFCs Ze implements gets a test. When the test is written, the code behind it is broken on purpose to see the test fail, and that check is repeated only when the test itself changes. When the Linux kernel or a library does the work, no fault in Ze's code can make the test fail, so there the test has to see the right behaviour.

- 71.1% of all the MUSTs are tested this way (3,339 of 4,693). This counts every MUST of every RFC Ze implements, including the 1,310 for parts of an RFC Ze does not build, which need no test until they are built.
- 98.7% of the MUSTs for what Ze builds are tested this way.

The last update gave 66.6% and 92.4%. The rule for the kernel and libraries changed on 21 December. It moved 12 requirements on its own, and new tests account for almost all of the rest of the rise. Beyond the kernel and libraries, the period added tests for DNS extensions (RFC 6891), certificates (RFC 5280) and L3VPN (RFC 4364 and RFC 4659). The details are at https://ze-software.net/release/master/quality/rfc-compliance/

There are 162 release work items left before the first release, up from 152 on 7 December. 19 were completed, 26 were added, and 3 moved in from the work planned for later because VPP is now part of the first release. 497 more are planned for after the release, down from 515. These numbers compare both ends of the period, so work added and finished in between does not appear, and they count items rather than release readiness. The full list is on the roadmap: https://ze-software.net/project/roadmap/

Thank you to everyone who tried Ze, reported a problem or asked a question in 2026. Happy new year.
