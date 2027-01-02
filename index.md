Celebrating one year of Ze

# A single binary.
 Turn any Linux server
 *into a powerful router.*

Ze is a pre-release network OS. Use one CLI to configure BGP, OSPF, IS-IS, firewall rules and network services. [Check feature limits and test coverage](https://ze-software.net/release/master/reference/feature-status/)

Self-contained YANG-defined configuration Built-in SSH Extend with plugins Appliance option ExaBGP compatible AI-friendly [And more](https://ze-software.net/release/master/features/)

 Try Ze in your browser Get the nightly build Watch the film

## Meet Ze in less than five minutes.

Zeledon, Ze’s mascot, shows you what Ze does, from your home to the edge of your network.

 The film is on YouTube. This page loads nothing from there until you press play. [![Meet Ze: an operating system for routers, built by an operator, for operators](https://ze-software.net/assets/meet-ze.webp)](https://www.youtube.com/watch?v=fHR7_jaz3ew) **Routing**BGP · BMP · OSPF · IS-IS

## Run BGP at the edge and OSPF or IS-IS in the core.

Exchange routes with neighbors over eBGP and share them inside your network over iBGP.

Try IS-IS for IPv4 and IPv6, or OSPFv2 for IPv4 and OSPFv3 for IPv6. Both IS-IS and OSPF are experimental. [Compare coverage](https://ze-software.net/release/master/compare/igp/).

Send route updates and peer events to a BMP collector, or use Ze to collect them from other routers.

 [BGP peering](https://ze-software.net/release/master/guides/bgp-peering/)[BMP](https://ze-software.net/release/master/guides/bmp/)[OSPF](https://ze-software.net/release/master/guides/ospf/)[IS-IS](https://ze-software.net/release/master/guides/isis/) **Route policy**IRR · Custom filters

## One IRR prefix list keeps eBGP and firewall filters in sync.

Give Ze a customer’s ASN. Ze can look up the AS-SET in PeeringDB and refresh its prefixes from the Internet Routing Registry.

Use the same list to [reject unlisted routes](https://ze-software.net/release/master/guides/irr-filtering/) and [drop packets with unlisted source addresses](https://ze-software.net/release/master/guides/firewall/#per-interface-source-validation) on the customer’s interface.

[Write a filter](https://ze-software.net/release/master/developers/plugins/handlers/#route-filters) in any language to accept, reject or modify routes.

 [BGP policy](https://ze-software.net/release/master/guides/bgp-policy/)[Plugin protocol](https://ze-software.net/release/master/developers/plugins/protocol/) Customer’s IRR list `10.0.0.0/24` Listed prefix Unlisted prefix **eBGP route** `10.0.0.0/24`**Accepted** `192.168.0.0/24`**Rejected** **Packet source** `10.0.0.42`**Passes source check** `192.168.0.42`**Dropped** [Watch the BGP filter demo →](https://ze-software.net/release/master/demos/terminal/#live-irr-filtering-and-as-set-diagnosis) **Interfaces**VLANs · FIB · Firewall

## Ze manages Linux interfaces and the forwarding table.

Split a physical port into VLANs. Give each VLAN its own IP addresses and firewall rules.

Ze installs selected routes in the Linux forwarding table so the kernel can send packets through the right interface.

 [Interfaces](https://ze-software.net/release/master/features/interfaces/)[Kernel FIB](https://ze-software.net/release/master/reference/plugins/fib-kernel/)[Firewall](https://ze-software.net/release/master/guides/firewall/) **Failover**BFD · VRRP

## A backup router takes over the gateway address.

With [VRRP](https://ze-software.net/release/master/guides/vrrp/), two routers share a virtual IP address. If the primary fails, clients keep using the same gateway.

Use [BFD](https://ze-software.net/release/master/guides/bfd/) to detect a lost forwarding path, even when the physical link stays up.

 [Configure VRRP](https://ze-software.net/release/master/guides/vrrp/)[Set BFD timers](https://ze-software.net/release/master/guides/bfd/) **Transport**MPLS · LDP · RSVP-TE

## You choose the path through your MPLS network.

Ze exchanges labels with LDP. For traffic that needs a specific path, use RSVP-TE to specify the hops through your network.

Inspect the labels installed in the Linux forwarding table directly from Ze with `show mpls forwarding`.

 [Set up MPLS](https://ze-software.net/release/master/guides/mpls/) **VPNs**WireGuard · IPsec · IKEv2

## Run WireGuard and IPsec on the same router.

Connect sites with **WireGuard**. Set each peer’s public key, endpoint, allowed IP ranges and keepalive interval.

Ze’s native **IKEv2** engine negotiates IPsec tunnels, handles NAT traversal and renews keys before they expire.

Authenticate IPsec peers with shared keys, X.509 certificates or EAP. Assign virtual IP addresses to configured remote peers.

 [WireGuard setup](https://ze-software.net/release/master/features/interfaces/#wireguard-configuration)[IPsec guide](https://ze-software.net/release/master/guides/ipsec/)[Site-to-site examples](https://ze-software.net/release/master/use-cases/site-to-site-vpn/) **Access**PPPoE · L2TP · RADIUS

## Ze authenticates broadband subscribers with RADIUS.

Terminate PPPoE sessions on the access network or receive subscriber sessions over L2TP.

Ze checks subscriber credentials against your RADIUS server and sends accounting records as sessions start and stop.

 [PPPoE access](https://ze-software.net/release/master/guides/pppoe/)[L2TP sessions](https://ze-software.net/release/master/guides/l2tp/) **Services**DHCP · DNS · NTP

## Address assignment, DNS and timekeeping run inside Ze.

Allocate addresses from named DHCP pools. Ze can use separate ranges for different groups on the same subnet.

Ze caches DNS answers for its components and synchronizes the router’s clock with your NTP servers.

 [DHCP](https://ze-software.net/release/master/reference/plugins/dhcpserver/)[DNS](https://ze-software.net/release/master/features/dns-resolver/)[NTP](https://ze-software.net/release/master/reference/plugins/ntp/)

Pre-release · [Check feature status and limits →](https://ze-software.net/release/master/reference/feature-status/)

**Capabilities and current limitations. Show detailsHide details**

Browse features by category or check the [maturity record](https://ze-software.net/release/master/reference/feature-status/) for known gaps and the evidence behind each feature.

**Configuration**

**The YANG tree** Settings for the documented build, including plugins →

[Open page](https://ze-software.net/release/master/reference/configuration/)
**Commands**

**566 CLI commands** Syntax, arguments and pipe operators →

[Open page](https://ze-software.net/release/master/reference/cli/)
**Plugins**

**99 registered plugins** Purpose, dependencies, configuration roots and source →

[Open page](https://ze-software.net/release/master/reference/plugins/)

The configuration and command references come from the definitions used by Ze itself. When those definitions change, the next website build updates the reference, including settings supplied by plugins.

### Explore features by category

 [Operate (13)](https://ze-software.net/release/master/features/#operate) [Routing (16)](https://ze-software.net/release/master/features/#routing) [Services (13)](https://ze-software.net/release/master/features/#services) [Automate (9)](https://ze-software.net/release/master/features/#automate) [Observe (15)](https://ze-software.net/release/master/features/#observe) [Secure (15)](https://ze-software.net/release/master/features/#secure) [Setup (8)](https://ze-software.net/release/master/features/#platform)

### Operate

 [Output Formatting](https://ze-software.net/release/master/guides/cli/#choose-an-output-format) [Web Workbench](https://ze-software.net/release/master/guides/web-interface/) [Looking Glass](https://ze-software.net/release/master/guides/looking-glass/) [SSH CLI](https://ze-software.net/release/master/guides/cli/) [YANG Configuration](https://ze-software.net/release/master/guides/configuration-model/) [System Readiness](https://ze-software.net/release/master/guides/system-readiness/) [Configuration Reload](https://ze-software.net/release/master/guides/config-reload/) [Configuration Archives](https://ze-software.net/release/master/guides/config-archive/) [Backup and Restore](https://ze-software.net/release/master/guides/operations/#offline-data-access) [Inactive Configuration](https://ze-software.net/release/master/guides/config-deactivate/) [Shutdown Drain](https://ze-software.net/release/master/guides/operations/#draining-before-stop) [AS Number Lookup](https://ze-software.net/release/master/guides/command-reference/#show-resolve-rir) [Configuration Rescue](https://ze-software.net/release/master/guides/operations/#daemon-wont-start) [View operate features →](https://ze-software.net/release/master/features/#operate)

### Routing

 [MPLS / LDP / RSVP-TE](https://ze-software.net/release/master/guides/mpls/) [OSPFv2 / OSPFv3](https://ze-software.net/release/master/guides/ospf/) [IS-IS](https://ze-software.net/release/master/guides/isis/) [VRRP](https://ze-software.net/release/master/guides/vrrp/) [Segment Routing over IPv6](https://ze-software.net/release/master/guides/bgp-peering/#exchange-srv6-routes) [Native BGP Engine](https://ze-software.net/release/master/guides/bgp-peering/) [Static Routes](https://ze-software.net/release/master/guides/static-routes/) [BFD](https://ze-software.net/release/master/guides/bfd/) [MRT Recording](https://ze-software.net/release/master/guides/mrt-analysis/#daemon-mrt-recording) [BGP Policy and Communities](https://ze-software.net/release/master/guides/bgp-policy/) [Dynamic BGP Peers](https://ze-software.net/release/master/guides/bgp-peering/#dynamic-peer-groups) [BGP ADD-PATH](https://ze-software.net/release/master/guides/add-path/) [Route Policy](https://ze-software.net/release/master/guides/route-policy/) [Route Redistribution](https://ze-software.net/release/master/guides/redistribution/) [Route Installation](https://ze-software.net/release/master/guides/configuration-model/#fib-programming) [Reverse Path Lookup](https://ze-software.net/release/master/guides/cli/#system-rib-commands) [View routing features →](https://ze-software.net/release/master/features/#routing)

### Services

 [L2TPv2 BNG](https://ze-software.net/release/master/guides/l2tp/) [PPPoE Access](https://ze-software.net/release/master/guides/pppoe/) [Interface Management](https://ze-software.net/release/master/guides/configuration-model/#interface-configuration) [Policy Routing](https://ze-software.net/release/master/guides/policy-routing/) [VPP Data Plane](https://ze-software.net/release/master/guides/vpp/) [AS112 Anycast DNS](https://ze-software.net/release/master/guides/as112/) [Router DNS Resolver](https://ze-software.net/release/master/guides/configuration-model/#dns-name-servers) [LAN DNS Resolver](https://ze-software.net/release/master/guides/dns-resolver/) [GeoDNS](https://ze-software.net/release/master/guides/configuration-model/#serve-different-dns-answers-by-client-address) [DHCP Server](https://ze-software.net/release/master/guides/configuration-model/#dhcp-server) [Traffic Control](https://ze-software.net/release/master/guides/traffic-control/) [Containers on the Router](https://ze-software.net/release/master/guides/containers/) [Network Instances (VRF)](https://ze-software.net/release/master/guides/network-instances/) [View services features →](https://ze-software.net/release/master/features/#services)

### Automate

 [Fleet Management](https://ze-software.net/release/master/guides/fleet-config/) [SSH AI Assistant](https://ze-software.net/release/master/guides/ssh-ai-assistant/) [Plugin System](https://ze-software.net/release/master/guides/plugins/) [Management APIs](https://ze-software.net/release/master/guides/api/) [gNMI](https://ze-software.net/release/master/guides/gnmi/) [AI Agent Skills](https://ze-software.net/release/master/guides/ai-agent/) [MCP Integration](https://ze-software.net/release/master/guides/mcp/overview/) [ExaBGP Compatibility](https://ze-software.net/release/master/guides/configuration-model/#exabgp-migration) [Modular Deployment](https://ze-software.net/release/master/guides/plugins/#config-driven-loading) [View automate features →](https://ze-software.net/release/master/features/#automate)

### Observe

 [Development Activity](https://ze-software.net/project/activity/) [Tech-Support Bundle](https://ze-software.net/release/master/guides/production-diagnostics/#support-archive) [Flow Export](https://ze-software.net/release/master/guides/flow-export/) [Evidence Over Claims](https://ze-software.net/release/master/features/interoperability-testing/) [Prometheus Telemetry](https://ze-software.net/release/master/guides/monitoring/#prometheus-metrics) [Health Registry](https://ze-software.net/release/master/guides/system-readiness/#runtime-show-health) [Host Inventory](https://ze-software.net/release/master/guides/command-reference/#show-host) [Crash Capture](https://ze-software.net/release/master/guides/operations/#crash-capture) [Production Diagnostics](https://ze-software.net/release/master/guides/production-diagnostics/) [BGP Monitoring Protocol](https://ze-software.net/release/master/guides/bmp/) [Traffic Usage](https://ze-software.net/release/master/guides/traffic-usage/) [Traffic Monitor](https://ze-software.net/release/master/guides/command-reference/#show-traffic-stat) [Operational Reports](https://ze-software.net/release/master/guides/operational-reports/) [Debug Tracing](https://ze-software.net/release/master/guides/debugging-tools/) [BGP Event Capture](https://ze-software.net/release/master/guides/configuration-model/#protocol-event-capture) [View observe features →](https://ze-software.net/release/master/features/#observe)

### Secure

 [Audit Trail](https://ze-software.net/release/master/guides/audit/) [PKI Store](https://ze-software.net/release/master/guides/configuration-model/#pki-certificate-store) [IPsec VPN](https://ze-software.net/release/master/guides/ipsec/) [Firewall](https://ze-software.net/release/master/guides/firewall/) [DDoS and Anomaly Detection](https://ze-software.net/release/master/guides/anomaly/) [IRR Route Filtering](https://ze-software.net/release/master/guides/irr-filtering/) [Operator Access](https://ze-software.net/release/master/guides/operator-access-rbac/) [TACACS+ AAA](https://ze-software.net/release/master/guides/tacacs/) [Service Access Lists](https://ze-software.net/release/master/guides/source-access-lists/) [Service Listeners](https://ze-software.net/release/master/guides/configuration-model/#named-listeners) [Operator Authentication](https://ze-software.net/release/master/guides/authentication/) [RADIUS Login](https://ze-software.net/release/master/guides/radius/) [Control Plane Policing](https://ze-software.net/release/master/guides/firewall/#control-plane-protection-copp) [RPKI and ASPA](https://ze-software.net/release/master/guides/rpki/) [Address Groups](https://ze-software.net/release/master/guides/configuration-model/#address-groups) [View secure features →](https://ze-software.net/release/master/features/#secure)

### Setup

 [ISO and PXE Install](https://ze-software.net/release/master/guides/ze-install/#appliance-iso-install) [Kernel Tunables](https://ze-software.net/release/master/guides/configuration-model/#sysctl-configuration) [Ze Appliance](https://ze-software.net/release/master/guides/appliance/) [Self-Update](https://ze-software.net/release/master/guides/self-update/) [Docker Support](https://ze-software.net/release/master/guides/docker/) [Choose Features at Build Time](https://ze-software.net/release/master/guides/ubuntu-build-install/#2-build-ze) [Network Labs](https://ze-software.net/release/master/guides/netlab/) [Environment Variables](https://ze-software.net/release/master/guides/environment-variables/) [View setup features →](https://ze-software.net/release/master/features/#platform)

**Find the right page**

### Keep the reference close.

The documentation index groups guides by the job you want to do. The feature catalog includes maturity filters.

 [Open documentation →](https://ze-software.net/release/master/docs/) [Browse the feature catalog →](https://ze-software.net/release/master/features/)

A next-generation NOS

## Fully scriptable and extensible.

BGP, DNS and DHCP are plugins in Ze. You can write your own in any language.

### [Integrate](https://ze-software.net/release/master/guides/api/)

Your business support system (BSS) can use Ze’s API to add BGP peers, announce routes and set up VPNs.

### [Automate](https://ze-software.net/release/master/guides/mcp/overview/)

Connect your AI client to Ze over MCP. On an air-gapped router, use the [SSH AI assistant](https://ze-software.net/release/master/guides/ssh-ai-assistant/) through your laptop.

### [Extend](https://ze-software.net/release/master/developers/plugins/)

Add a protocol or service Ze doesn’t ship. Your plugin can define its own configuration and CLI commands.

 [One YANG-defined configuration](https://ze-software.net/release/master/reference/configuration/)

SSH · CLI · Web UI · REST · gRPC · gNMI · MCP

 [Explore the architecture](https://ze-software.net/release/master/architecture/) [Write your first plugin](https://ze-software.net/release/master/developers/plugins/)

## Try Ze without installing it.

Start two routers in your browser. Inspect their BGP session and see which routes each one learns.

 [Watch the BGP dashboard ↗](https://ze-software.net/release/master/demos/terminal/#live-bgp-dashboard) [Linux quickstart ↗](https://ze-software.net/release/master/guides/quickstart/) [All demos ↗](https://ze-software.net/release/master/demos/terminal/)

No stable release yet. [Download it for Linux →](https://nightly.ze-software.net/)

### Browser lab

The lab runs Ze1 and Ze2 as separate processes in one VM and opens Ze1’s CLI.

The download size is being read

1 vCPU · 384 MiB guest RAM

**Size breakdown**

 Before boot, by your browserThe size is being read VM image subtotalThe size is being read Kernel + Wasm wrapperThe size is being read Guest filesystem (gzip)The size is being read Browser SDK + terminalThe size is being read After boot, by the guestThe size is being read Ze arm64 archiveThe size is being read Lab configurations archiveThe size is being read TotalThe size is being read

### Inside the guest, unpacked

 Ze binaryThe size is being read Base tools (BusyBox, strace, free, top)The size is being read Ze configurationsThe size is being read

Thanks to [unkernel.dev](https://unkernel.dev/) for the browser VM that powers this lab.

**Ze router lab** **Lab status**

Ze1 and Ze2 share a Linux kernel and loopback interface. Each has its own configuration and routing table. Both belong to AS 65001. Ze2 connects from `127.0.0.2` to `127.0.0.1:1179`.

| In the VM | Ze1 | Ze2 |
| --- | --- | --- |
| BGP IP | 127.0.0.1 | 127.0.0.2 |
| Router ID | 192.0.2.1 | 192.0.2.2 |
| SSH | 127.0.0.1:2200 | 127.0.0.1:2222 |
| HTTPS | 127.0.0.1:8443 | Off |

1. **Check the session on Ze1** At the `ze>` prompt, run `show bgp`. Once connected, `Ze2` shows `established`.
2. **Inspect Ze2 by name** Run `show bgp peer | limit name Ze2` or use the shortcut `show bgp peer Ze2`.
3. **Find Ze2 by IP address** Run `show bgp peer | limit ip 127.0.0.2` to see the same session’s timers and messages.

1. **Received by Ze1**Run `show rib bgp | received`. Look for `198.51.100.0/24` from Ze2.
2. **Advertised by Ze1**Run `show rib bgp | advertised`. Ze1 announces `192.0.2.0/24`.
3. **Received by Ze2**Switch to Ze2 CLI and run `show rib bgp | received` to confirm the route arrived.

1. **Switch routers**Choose Ze1 CLI or Ze2 CLI above the terminal. Each keeps its own session and scrollback.
2. **Connect from Linux shell**To open Ze2, run `ZE_SSH_PASSWORD=lab ze cli --remote 127.0.0.1:2222 --user lab`.
3. **End a session**Type `exit` in SSH to return to the Linux shell. If you close a CLI tab’s session, select it again to reconnect.

1. **Connect your computer**The browser terminal works on its own. For local SSH, start the lab and pair the Python helper below.
2. **Sign in to Ze1**Run `ssh -p 2200 lab@127.0.0.1` on your computer. The browser calls `vm.connect(2200)` inside the guest.
3. **Local ports**SSH defaults to 2200 for Ze1 and 2222 for Ze2. Ze1 uses 8443 for HTTPS. The helper listens on 8921. All four ports stay on loopback.

**Pair the local ports**

On the computer running this browser, [download the Python 3 helper](https://ze-software.net/assets/ze-lab-ports.py) and run this command in its download directory.

`python3 ze-lab-ports.py` Host SSH port for Ze1 Host SSH port for Ze2

Enter the token the helper prints. Keep this tab and the Python helper running while using the ports.

 Pairing token

From a terminal on this computer, connect with either command.

 Ze1`` Ze2``

[Open Ze1’s web UI](https://127.0.0.1:8443/). The lab username and password are both `lab`.

Each fresh lab generates its own HTTPS certificate and SSH host key. Your browser and SSH client may ask you to confirm them.

### How Ze works

Ze is a self-contained, scriptable OpenNOS and a platform for immutable services.

Ze is built on a [configuration and plugin engine](https://ze-software.net/release/master/architecture/), with [pre-installed plugins](https://ze-software.net/release/master/reference/plugins/) for [BGP](https://ze-software.net/release/master/guides/bgp-peering/), [OSPF](https://ze-software.net/release/master/guides/ospf/), [IS-IS](https://ze-software.net/release/master/guides/isis/), [VPNs](https://ze-software.net/release/master/guides/ipsec/), [interfaces](https://ze-software.net/release/master/features/interfaces/), [DNS](https://ze-software.net/release/master/features/dns-resolver/), [DHCP](https://ze-software.net/release/master/reference/plugins/dhcpserver/) and [other network functions](https://ze-software.net/release/master/features/). Its single [YANG-defined configuration](https://ze-software.net/release/master/reference/configuration/) can be managed through Ze’s own [SSH server, CLI](https://ze-software.net/release/master/features/cli-commands/), [web interface](https://ze-software.net/release/master/features/web-interface/), [MCP](https://ze-software.net/release/master/guides/mcp/overview/) and [APIs](https://ze-software.net/release/master/features/api-commands/). You can [develop your own plugins in any programming language](https://ze-software.net/release/master/developers/plugins/) and run Ze as a [Linux daemon](https://ze-software.net/release/master/guides/ubuntu-build-install/) or an [immutable OS](https://ze-software.net/release/master/guides/appliance/).

[Why Ze exists →](https://ze-software.net/project/why-ze/) · Ask questions and follow development on [Discord](https://discord.gg/T8s7CjPDne).

## Run the nightly build on Linux.

Try the latest changes in your own lab without compiling Ze. We build both Linux binaries from `main` every night.

 [Linux x86-64](https://nightly.ze-software.net/#download-amd64) [Linux ARM64](https://nightly.ze-software.net/#download-arm64) Unsigned development builds. [Verify and install Ze →](https://nightly.ze-software.net/ze/#verify-and-install)

## One year in development.

Ze began on 19 December 2025 as a reimplementation of ExaBGP in Go and YANG. A year later, it is a programmable network OS.

We previously listed Q4 2026, and then December, as our release target on this site. We are sorry for setting dates we could not keep. As we fix known bugs, code review keeps turning up more bugs that we want to fix and test before anyone runs Ze in production. Ze’s creator, Thomas Mangin, explains [why the first release is late](https://ze-software.net/project/first-release/), and the countdown below shows the remaining release tasks.

 [What Ze can do after one year](https://ze-software.net/blog/ze-is-one-year-old/) [What we fixed and added in Linux and VPP](https://ze-software.net/blog/the-work-beneath-ze/) [Explore the activity charts](https://ze-software.net/project/activity/) [Commit history](https://github.com/ze-software/ze/commits/main/) [A year of building Ze with AI](https://ze-software.net/blog/a-year-of-building-ze-with-ai/)

**24,954 commits** in the last 365 days, with at least one every day. One line is one day. The arrow marks the latest, 2 January 2027.

 [![](https://ze-software.net/assets/zeledon.svg)](https://ze-software.net/zeledon/)

### Ze by the numbers.

 [**3.08 million** lines of Go source code](https://ze-software.net/project/activity/) [**3.69 million** lines of Go test code](https://ze-software.net/project/activity/) [**2.74 million** lines of third-party Go code](https://ze-software.net/project/activity/) [Core shared by all protocols](https://ze-software.net/release/master/architecture/) [Configuration models in YANG](https://ze-software.net/release/master/reference/configuration/) [BGP, interfaces, FIB](https://ze-software.net/release/master/features/#routing) [CLI, SSH, web, API, MCP](https://ze-software.net/release/master/features/cli-commands/) [Compiled or external plugins](https://ze-software.net/release/master/reference/plugins/) [AGPLv3 source](https://ze-software.net/license/)

**ExaBGP**

### [ExaBGP on steroids](https://ze-software.net/release/master/features/exabgp-compatibility/)

Used as a controller, Ze behaves like ExaBGP and leaves the host's routing table alone. The [ExaBGP compatibility bridge](https://ze-software.net/release/master/use-cases/exabgp-migration/#plugin-compatibility-bridge) lets you keep your existing scripts. Its native API offers much more: a program written in any language can filter each route (accept, reject or rewrite it), add its own commands and YANG configuration, and report problems through `ze doctor`.

**Peering**

### [Made for operators](https://ze-software.net/release/master/guides/irr-filtering/)

Give Ze a peer's ASN and it finds the AS-SET in PeeringDB, builds the IRR prefix filter and keeps it up to date, so no bgpq4 job is needed. RPKI validation and a looking glass with a Birdwatcher-compatible API are built in, and the CLI completes every command and explains what is wrong.

**Deployment**

### [Run it the way you want](https://ze-software.net/release/master/guides/ze-install/)

One binary, four ways to run it: a daemon on the Linux host you already have, a dedicated appliance image for a VM or mini PC, a Docker container, or a node in a containerlab topology. The configuration and the commands stay the same.

**AI**

### [Made for AI assistants](https://ze-software.net/release/master/guides/ai-agent/)

Connect an assistant to Ze's MCP server and describe the symptom. It runs `ze doctor`, reads peer, route and interface state from the live daemon, and explains the cause, using a reference built from that binary.

## Getting started with Ze.

Run the [two-peer BGP quickstart](https://ze-software.net/release/master/guides/quickstart/) by hand, or ask Claude Code or Codex to run it with Ze’s bundled skill. Both paths start on a Linux lab host with Go and Git.

```
# Terminal 1 · Build Ze and start the first peer
$ git clone https://github.com/ze-software/ze.git &&
  cd ze && ./ze version &&
  mkdir -p lab/r1 lab/r2 &&
  cp examples/quickstart/r1.conf lab/r1/ze.conf &&
  cp examples/quickstart/r2.conf lab/r2/ze.conf &&
  ./ze start lab/r1/ze.conf
```

```
# Terminal 2 · Open the directory where you ran git clone
$ cd ze && ./ze start lab/r2/ze.conf
```

```
# Terminal 3 · Start in the same parent directory
$ cd ze
$ ZE_SSH_PASSWORD=lab ./ze cli --remote 127.0.0.1:2221 --user lab -c "show rib bgp | received"
# Look for 198.51.100.0/24 from the second peer.
$ ZE_SSH_PASSWORD=lab ./ze cli --remote 127.0.0.1:2222 --user lab -c "show rib bgp | received"
# Look for 192.0.2.0/24 from the first peer.
# Press Ctrl+C in terminals 1 and 2 to stop both peers.
```

```
# build from source
$ git clone https://github.com/ze-software/ze.git
$ cd ze && ./ze version

# make ze available to your agent
$ export PATH="$PWD:$PATH"
$ ze create agent skill
$ ze show agent skill

# start Claude Code or Codex from this shell
# in Codex, trust Ze's hook with /hooks
```

```
Use the ze skill and docs/guide/quickstart.md
to run the local two-peer lab.

Validate both configurations, start both peers,
and verify that the session is established.
Check that r1 receives 198.51.100.0/24 and
r2 receives 192.0.2.0/24. Show me the results.

Stop only the lab processes you started.
Keep the logs if a check fails.
```

## Choose how to try Ze.

Run Ze on Linux, in Docker or as an appliance, and use containerlab to explore a test network. Linux and Docker are also options for replacing an existing ExaBGP setup.

**Build Ze to fit your needs.** Choose the services you need at compile time. The rest stay out of the binary.

 Linux

### Run Ze on your Linux host.

Run Ze as a Linux service to use your host as a router or replace an existing ExaBGP setup. For migration, convert your configuration and use the compatibility bridge for process scripts, checking the documented differences before switching.

**Success check**Check your sessions and routes. If migrating from ExaBGP, verify your process scripts before switching.

 [Install on Linux →](https://ze-software.net/release/master/guides/ubuntu-build-install/)[Replace ExaBGP →](https://ze-software.net/release/master/use-cases/exabgp-migration/) Docker

### Run Ze in Docker.

Run Ze's routing daemon in a container, with persistent configuration and the host managing its network interfaces. Docker is also an option for replacing ExaBGP, using the same migration tools and compatibility bridge.

**Success check**Check your sessions and routes, then verify that your configuration survives container recreation.

 [Run with Docker →](https://ze-software.net/release/master/guides/docker/)[Replace ExaBGP →](https://ze-software.net/release/master/use-cases/exabgp-migration/) Appliance

### Make a Linux A/B appliance.

Build a dedicated router on hardware or a VM with Ze's immutable operating system. Ze manages the network configuration, while the guide covers installation, authenticated SSH, updates and previous-slot recovery.

**Availability**Source builds produce disk images and installer ISOs. No public image release is available yet.

 [Build an appliance](https://ze-software.net/release/master/guides/appliance/) Containerlab

### Test Ze in Containerlab.

Use netlab with containerlab to run Ze in a test network. Start with the supplied topology to explore routing and check how Ze behaves before using it in your own network.

**Success check**Check BGP sessions, kernel routes and traffic between the lab nodes.

 [Start a test network →](https://ze-software.net/release/master/guides/netlab/)[Explore the topology →](https://ze-software.net/release/master/labs/netlab/) **Other ways to evaluate** [Download nightly builds](https://nightly.ze-software.net/) [Two-peer quickstart](https://ze-software.net/release/master/guides/quickstart/) [netlab and containerlab](https://ze-software.net/release/master/guides/netlab/) [BGP interoperability labs](https://ze-software.net/release/master/labs/bgp-interop/) [Test with an AI agent](https://ze-software.net/release/master/guides/ai-agent/) [Explore the CLI](https://ze-software.net/release/master/reference/cli/) [Publish a looking glass](https://ze-software.net/release/master/guides/public-looking-glass/) [Compare all deployment paths →](https://ze-software.net/release/master/guides/ze-install/#choose-a-deployment-path)

The two-peer quickstart checks BGP sessions and routes. The netlab example also checks packet forwarding.

## Inside Ze

Ze is one program. This map shows the compiled code of a full build by area, down to a single source file (excluding static data and Go’s symbol tables). Optional subsystems such as the AI provider SDKs or VPP can be compiled out.

66 MB of compiled code.

### Our workshop: a separate program, le

`le` is not part of Ze, and you never install it. We use it to check, test and build Ze. The area named Ze code is the part of Ze that these tools reuse.

32 MB of compiled code.

## One configuration across the CLI, web UI and APIs.

On Linux, routing, filtering and management usually come from separate tools. Ze brings them together in one program with one configuration.

Ze runs its own SSH server, with its own CLI and configuration editor, so you connect to Ze itself and never to a Linux shell. Off the local machine, every API is served only over TLS, so the router can be managed across the network safely. The web interface, REST, gRPC, gNMI and MCP all work on that same YANG-modeled configuration, so a change made in one is seen in all the others.

 Ze SSH + CLIWebAPIs + MCP **YANG-modeled configuration** Routing · Interfaces · Network services

**Management guides, demos and transcripts**

 [See the browser workflow →](https://ze-software.net/release/master/features/web-interface/) [Explore CLI interaction →](https://ze-software.net/release/master/features/cli-commands/) [Try the looking glass replay →](https://ze-software.net/release/master/labs/looking-glass-graph/) [Explore the looking glass →](https://ze-software.net/release/master/features/looking-glass/) [Watch the web configuration demo →](https://ze-software.net/release/master/features/web-interface/#browser-configuration-workflow) [Web configuration transcript →](https://ze-software.net/assets/demos/web-config.txt?v=a614767cf2) [Explore BGP configuration →](https://ze-software.net/release/master/features/bgp-configuration/) [Ze at work transcript →](https://ze-software.net/release/master/demos/terminal/#continuous-live-configuration-showcase) [SSH walkthrough transcript →](https://ze-software.net/assets/demos/zefs-config.txt?v=f3fd9f09d3) [SSH recording and quickstart →](https://ze-software.net/release/master/guides/quickstart/#initialize) [Watch the other demos →](https://ze-software.net/release/master/demos/terminal/)

### From connection to configuration

**Ze / showcase.terminal**[Read transcript](https://ze-software.net/release/master/demos/terminal/#continuous-live-configuration-showcase) **One running router, eight live configuration topics**

Watch ExaBGP migration, inspect BGP peers, then configure, diagnose and repair services without restarting Ze. The transcript includes the commands and their output.

Enlarged preview from the recording. Play shows the full terminal. Use full screen for a closer look.

**Ze / SSH editor**

Change a setting through Ze’s SSH editor, review the diff, commit it and check the result.

1. Connect
2. Edit
3. Review
4. Commit

Playback starts at the SSH introduction’s first command. The preview shows the session at 0:36. Use full screen for a closer look.

 [Full recording and quickstart →](https://ze-software.net/release/master/guides/quickstart/#initialize) **Ze / Looking glass
LINX talk, June 2026**[Open full size ↗](https://ze-software.net/assets/product-routes.webp) [![Ze looking glass with prefix, AS path and community filters, a route graph and route table](https://ze-software.net/assets/product-routes.webp)](https://ze-software.net/assets/product-routes.webp) **Ze / Web configuration
Local Ze lab, after the hostname commit**[Open full size ↗](https://ze-software.net/assets/demos/web-config.webp?v=cc1c81754e) [![Ze web configuration showing the system identity form with the committed hostname edge-demo](https://ze-software.net/assets/demos/web-config.webp?v=cc1c81754e)](https://ze-software.net/assets/demos/web-config.webp?v=cc1c81754e) **Ze / CLI configuration editor
SSH walkthrough · Pending configuration change**[Open full size ↗](https://ze-software.net/assets/product-editor.webp) [![Ze editor with a pending change to table output and show | compare at the prompt](https://ze-software.net/assets/product-editor.webp)](https://ze-software.net/assets/product-editor.webp) **Ze / CLI dashboard
BGP monitor · Peer details for edge-b**[Open full size ↗](https://ze-software.net/assets/product-dashboard.webp) [![Three BGP sessions are up. The established session with edge-b shows AS 65002, update counters and hold timers.](https://ze-software.net/assets/product-dashboard.webp)](https://ze-software.net/assets/product-dashboard.webp) Evidence for your decision

## Tests that catch bugs

Go tests, complete operator scenarios, generated inputs and exchanges with other implementations cover different kinds of failure. These figures show the inventory and the evidence behind it.

### Testing Ze against network standards

Protocol standards called RFCs use **MUST** to say what an implementation is required to do. These figures show how many mandatory RFC requirements our tests verify.

#### Requirements for features Ze ships

**98.7%** 3,336 of 3,380 verified by tests

- Ze verified 3,108
- OS verified 228
- Tests awaiting verification 23
- Exclusion unchecked 21

#### All RFC requirements that apply to Ze

**71.1%** 3,336 of 4,694 verified by tests

- Not built 1,314

The larger total includes 1,314 requirements for features Ze has yet to build. We will test those requirements when Ze implements the features.

 [See requirements and test results](https://ze-software.net/release/master/quality/rfc-compliance/?rfc=rfc1071,rfc1195,rfc1332,rfc1334,rfc1350,rfc1661,rfc1877,rfc1994,rfc1997,rfc2003,rfc2131,rfc2132,rfc2181,rfc2205,rfc2308,rfc2328,rfc2347,rfc2349,rfc2385,rfc2473,rfc2516,rfc2545,rfc2661,rfc2759,rfc2782,rfc2784,rfc2865,rfc2866,rfc2869,rfc2890,rfc2918,rfc2966,rfc3031,rfc3032,rfc3101,rfc3162,rfc3209,rfc3579,rfc3623,rfc3630,rfc3748,rfc3765,rfc3768,rfc3787,rfc3948,rfc3954,rfc4035,rfc4090,rfc4106,rfc4213,rfc4271,rfc4301,rfc4302,rfc4303,rfc4360,rfc4364,rfc4456,rfc4486,rfc4552,rfc4555,rfc4576,rfc4577,rfc4578,rfc4632,rfc4638,rfc4659,rfc4684,rfc4724,rfc4739,rfc4754,rfc4760,rfc4761,rfc4787,rfc4861,rfc4862,rfc5036,rfc5072,rfc5082,rfc5176,rfc5187,rfc5216,rfc5250,rfc5280,rfc5282,rfc5286,rfc5301,rfc5303,rfc5304,rfc5305,rfc5308,rfc5310,rfc5340,rfc5382,rfc5392,rfc5443,rfc5492,rfc5549,rfc5561,rfc5575,rfc5625,rfc5635,rfc5701,rfc5709,rfc5798,rfc5838,rfc5880,rfc5881,rfc5882,rfc5883,rfc5905,rfc5998,rfc6286,rfc6396,rfc6397,rfc6549,rfc6585,rfc6608,rfc6793,rfc6810,rfc6811,rfc6891,rfc7011,rfc7012,rfc7084,rfc7166,rfc7235,rfc7296,rfc7311,rfc7313,rfc7432,rfc7440,rfc7474,rfc7534,rfc7535,rfc7606,rfc7607,rfc7611,rfc7617,rfc7634,rfc7684,rfc7705,rfc7752,rfc7770,rfc7854,rfc7858,rfc7871,rfc7911,rfc7947,rfc7950,rfc7999,rfc8050,rfc8092,rfc8097,rfc8106,rfc8203,rfc8210,rfc8212,rfc8221,rfc8247,rfc8277,rfc8326,rfc8414,rfc8484,rfc8522,rfc8654,rfc8665,rfc8666,rfc8669,rfc8671,rfc8707,rfc8893,rfc8907,rfc8950,rfc8955,rfc8956,rfc9003,rfc9012,rfc905,rfc9069,rfc9072,rfc9085,rfc9086,rfc9117,rfc9136,rfc9234,rfc9252,rfc9256,rfc9494,rfc9514,rfc9552,rfc9568,rfc9582,rfc9687,rfc9728,rfc9774,rfc9830,rfc9915#rfc-list) [Explore the RFC coverage map](https://ze-software.net/release/master/quality/rfc-map/)

The report lists the evidence and gaps for each of the 197 RFCs covered here.

**Our testing goal**

We aim to test every applicable mandatory requirement wherever testing is possible. Each test names the requirement it checks. When we write or change a test of Ze's own code, we deliberately break the behavior it checks and confirm that the test fails. When the Linux kernel or a library Ze uses performs the behavior, a test shows that it happens with the settings Ze installs.

We follow the requirements as later RFCs update or replace them. The 71.1% figure tracks progress towards that goal across all applicable requirements. The test results show the evidence for each requirement and where coverage is missing.

**How the percentages have changed**

A percentage can change even when the software stays the same. For example, removing requirements from the total changes the percentage that our tests cover.

**Until 31 October 2026,** a requirement counted as proven if it had a passing test. The total covered all mandatory requirements, including annotated ones, and excluded summary rows. We now also check that the test fails when the behavior breaks.

**On 13 November,** we began counting requirements met by Linux or a linked library when a test verifies that behavior for Ze. We also introduced the percentage for features Ze ships.

**On 23 November, we changed which rules count.**

- **Updated rules.** Sometimes a newer RFC replaces an older rule. If Ze implements the newer RFC and our test verifies the replacement, we count the old rule as covered too.
- **Rules for people.** Some rules tell network operators how to set up their networks. A test of Ze cannot tell us whether an operator followed those instructions, so we removed them from the total.
- **Draft proposals.** The total used to include 91 requirements from seven proposals called Internet-Drafts. We now count those separately because the proposals have yet to become published RFCs.

**On 21 December,** we changed when a requirement met by Linux or a library counts. A test that sees the required behavior happen is now enough. Before, that test also had to detect a deliberate fault. This new rule added 12 verified requirements by itself. Tests written the same day added the rest of that day's increase in requirements met by Linux or a library.

[Read the full counting rules and history](https://ze-software.net/release/master/quality/rfc-compliance/#how-compliance-is-calculated)

 The scenarios behind the figure

### Where the scenarios are defined.

 [Explore the BGP lab →](https://ze-software.net/release/master/labs/bgp-interop/)

515

 8lab suites 21protocols and test areas +310scenarios added since 1 October

**15** test images in `test/interop/`

 Interoperability targets[Docker scenarios and peer checks →](https://ze-software.net/release/master/quality/qemu-interop-release/#docker-interop)

**Daily scenario counts · 1 October to 2 January**

- Routing
- Access
- Security
- Services
- Multi-node

Protocol or test areaScenariosWhat the cases cover

1. BGP205

 Route exchange, path attributes, graceful restart, route reflection, route-server and session cases.
2. IPsec104

 Tunnel negotiation, authentication and recovery scenarios.
3. OSPFv238

 Adjacencies, authentication, areas, LSAs, route policy and recovery.
4. OSPFv323

 IPv6 adjacencies, address families, IPv4 over OSPFv3, IPsec protection and recovery.
5. L2TP21

 Access tunnels, sessions and PPP cases.
6. PPPoE19

 Client and access-session scenarios.
7. Multi-node topologies18

 Links, routes and service interactions between nodes.
8. IS-IS17

 Adjacencies, authentication, levels, metrics, route policy and convergence.
9. RADIUS17

 Operator login, authorization, subscriber accounting, CoA and disconnect cases.
10. RSVP-TE10

 Transit, label and signaling scenarios.
11. BFD8

 Sessions, link-local peers and simple-password authentication.
12. Other protocols8

 Scenarios whose primary protocol is outside the named rows.
13. AS1126

 Anycast route announcements, communities, origin attributes and redistribution.
14. BMP4

 Route monitoring, local-RIB export, receivers and statistics.
15. DHCPv44

 Renewal, rebinding, NAK handling and shared-segment server cases.
16. LDP3

 Session backoff, unknown TLVs and keepalive expiry.
17. RPKI / RTR3

 Route-origin validation and validator-cache sessions and preference.
18. DHCPv62

 Client confirmation and renewal against Kea.
19. DNS2

 Resolver forwarding and DNS service for DHCP clients.
20. VRRP2

 Mastership and VRRPv2 address-owner cases.
21. GTSM1

 TTL protection for ICMP errors related to a protected BGP session.

**All scenarios** 515 Each scenario counts toward one category only. If it tests several protocols, we group it only under the main one it tests.

 Package behavior

### Go tests

70,700+

+37,091 since 1 October

Check encoded bytes and parsed values. Verify configuration, state transitions and plugins. Mutation checks with gomu examine whether tests catch code changes.

[Go tests and mutation checks →](https://ze-software.net/release/master/quality/unit-fuzz-mutation/) Visible behavior

### End-to-end tests

4,500+

+2,397 since 1 October

Start sessions and exchange route updates. Run editor commands, commits and reloads. Check output, errors and saved state.

[Scenarios and expected results →](https://ze-software.net/release/master/quality/functional-ci/) Generated inputs

### Fuzz targets

140+

+57 since 1 October

Generate inputs for parsers and decoders. Probe packets and configuration text for crashes. Replay saved failures as regression cases.

[Fuzz inputs and regression cases →](https://ze-software.net/release/master/quality/unit-fuzz-mutation/#fuzz-targets-are-still-tests)

Each graph shows its count at the last commit of each day, from 1 October to 2 January, drawn from its lowest day to its highest. The figure above each graph counts the tree this site was built from.

Ze is written with AI agents working under a quality process based on ISO management systems. [How Ze is developed with AI](https://ze-software.net/project/ai-development/) explains the process.

### Tested with software you may already run

Our tests connect Ze to these programs and check what each side does.

 [How Ze is tested](https://ze-software.net/release/master/quality/) [What is tested for each network role](https://ze-software.net/release/master/quality/rfc-compliance/profiles/)[Compare with BIRD, FRR and VyOS](https://ze-software.net/release/master/compare/)Watch the configuration demo Tested against **BGP** [FRR](https://ze-software.net/release/master/labs/bgp-interop/) [BIRD](https://ze-software.net/release/master/labs/bgp-interop/) [GoBGP](https://ze-software.net/release/master/labs/bgp-interop/) [Teraplane](https://ze-software.net/release/master/labs/bgp-interop/) **Process API** [ExaBGP](https://ze-software.net/release/master/features/exabgp-compatibility/) **RTR / BMP** [StayRTR](https://ze-software.net/release/master/architecture/testing/interop/#tested-daemons) [pmacct](https://ze-software.net/release/master/architecture/testing/interop/#tested-daemons) **RSVP-TE** [freeRtr](https://ze-software.net/release/master/architecture/testing/interop/#the-freerouter-rsvp-te-suite) **VPN** [strongSwan](https://ze-software.net/release/master/labs/ipsec-interop/) [Linux WireGuard](https://ze-software.net/release/master/use-cases/site-to-site-vpn/#lab-evidence) **PPPoE / PPP** [accel-ppp](https://ze-software.net/release/master/labs/pppoe-interop/) [pppd](https://ze-software.net/release/master/labs/pppoe-interop/) **L2TP** [xl2tpd](https://ze-software.net/release/master/labs/l2tp-interop/) [kl2tpd](https://ze-software.net/release/master/labs/l2tp-interop/) **RADIUS / TACACS+** [FreeRADIUS](https://ze-software.net/release/master/architecture/testing/interop/#the-freeradius-admin-login-suite) [tac_plus-ng](https://ze-software.net/release/master/guides/tacacs/#authentication-flow) **VRRP** [keepalived](https://ze-software.net/release/master/use-cases/igp-edge/) **DNS / DHCP** [dnsmasq](https://ze-software.net/release/master/architecture/testing/interop/#live-interop-tests-testinterop) [Kea](https://ze-software.net/release/master/architecture/testing/interop/#live-interop-tests-testinterop) [Knot DNS](https://ze-software.net/release/master/architecture/testing/interop/#tested-daemons) [Unbound](https://ze-software.net/release/master/architecture/testing/interop/#tested-daemons) [dhcpcd](https://ze-software.net/release/master/architecture/testing/interop/#tested-daemons) **TFTP** [tftp-hpa](https://ze-software.net/release/master/architecture/testing/interop/#zes-tftp-server-against-tftp-hpa-and-curl-options) [curl](https://ze-software.net/release/master/architecture/testing/interop/#zes-tftp-server-against-tftp-hpa-and-curl-options) **Flow export** [nfdump (nfcapd)](https://ze-software.net/release/master/architecture/testing/interop/#a-package-tests-own-server-container-labtest) [sflowtool](https://ze-software.net/release/master/architecture/testing/interop/#a-package-tests-own-server-container-labtest) **NTP** [chrony](https://ze-software.net/release/master/architecture/testing/interop/#a-package-tests-own-server-container-labtest) **gNMI** [gnmic](https://ze-software.net/release/master/architecture/testing/interop/#a-package-tests-own-server-container-labtest) BGP benchmarks **Other routers compared** [BIRD](https://ze-software.net/release/master/performance/) [FRR](https://ze-software.net/release/master/performance/) [GoBGP](https://ze-software.net/release/master/performance/) [freeRtr](https://ze-software.net/release/master/performance/) [OpenBGPD](https://ze-software.net/release/master/performance/) [RustyBGP](https://ze-software.net/release/master/performance/) [rustbgpd](https://ze-software.net/release/master/performance/)

## Road to the first release.

Specs to the first release · counting down

191

Last closed on 2 January:

 199open on 1 October +470added since −346closed since −132moved after the release

Work closed since 1 October, by component · Hover or select a component for what works today

1. Subscribers100%0 left · 13 closed31 post-release
2. MPLS100%0 left · 4 closed36 post-release
3. IS-IS100%0 left · 1 closed3 post-release
4. Containers100%0 left · 0 closed
5. System services91%1 left · 11 closed30 post-release
6. OSPF83%1 left · 5 closed9 post-release
7. BFD &amp; VRRP50%1 left · 1 closed6 post-release
8. Access &amp; security91%2 left · 22 closed16 post-release
9. APIs &amp; web75%2 left · 6 closed7 post-release
10. BMP71%2 left · 5 closed
11. VPP data plane44%5 left · 4 closed
12. Appliance55%8 left · 10 closed14 post-release
13. IPsec &amp; IKE54%16 left · 19 closed45 post-release
14. Kernel forwarding52%24 left · 26 closed60 post-release
15. Daemon &amp; plugins67%25 left · 53 closed38 post-release
16. Config &amp; CLI59%26 left · 38 closed29 post-release
17. BGP63%36 left · 63 closed50 post-release
18. Release evidence60%42 left · 65 closed100 post-release

### 346 specs closed since 1 October

#### 2 January 5 closed

- Kernel forwardingfirewall-follows-the-interface-name
- IPsec &amp; IKEipsec-forward-entry-hides-another-tunnel
- IPsec &amp; IKEipsec-hold-before-delivery
- Release evidencerfc-weak-verdict-proof-gaps
- VPP data planevpp-link-follows-the-cable

#### 1 January 5 closed

- Daemon &amp; pluginsdataplane-drift-coverage-and-monitoring
- VPP data planepppoe-vpp-dataplane
- Appliancepushed-config-boots-and-reverts
- Release evidencerfc-evidence-strength-2-revert-upgrade-burndown
- VPP data planevpp-failure-lifecycle

#### 31 December 5 closed

- BGPbgp-graceful-restart-rfc-defects
- BGPbgp-graceful-restart-rfc-defects-1-deferral-forwarding
- BGPbgp-graceful-restart-rfc-defects-2-restart-marker
- VPP data planedoctor-coverage-10-forwarding-vpp
- Daemon &amp; pluginsplugin-startup-stall-covers-stage-work

#### 30 December 2 closed

- Config &amp; CLIcommit-asks-about-implied-creation
- Config &amp; CLIconfig-draft-replay-marker

#### 29 December 4 closed

- Release evidencea-gate-reports-the-population-it-judged
- BGPbgp-graceful-restart-rfc-defects-2-llgr-egress
- Daemon &amp; pluginsdaemon-runtime-one-off-defects-6-provision-ipxe
- Access &amp; securityradius-failed-send-uses-no-retry

#### 28 December 5 closed

- Kernel forwardingbridge-member-removal-never-detaches-port
- Config &amp; CLIconfig-restore-filter-inputs
- Kernel forwardingiface-delete-parent-before-vlan-rolls-back
- Kernel forwardinginterface-monitor-container-names-no-behavior
- Daemon &amp; pluginssingle-owner-reload-reconcile-1-tx-conformance

#### 27 December 6 closed

- APIs &amp; webapi-config-session-commit-conflicts
- BGPbgp-otc-internet-facing-edge
- Config &amp; CLIconfig-verify-rejects-unknown-keys
- Daemon &amp; pluginsdaemon-runtime-one-off-defects-5-api-surfaces
- Access &amp; securitytacacs-refusal-survives-invalid-text
- Config &amp; CLIyang-feature-opt-in-missing-build-refusal

#### 26 December 2 closed

- Config &amp; CLInames-never-through-resolv-conf
- Release evidencerfc-evidence-strength-1-targeted-mutant-ratchet

#### 25 December 4 closed

- Config &amp; CLIenv-cli-layering-and-system-log
- IPsec &amp; IKEipsec-local-address-explicit
- Config &amp; CLIno-built-in-servers
- Daemon &amp; pluginsshow-system-kernel

#### 24 December 4 closed

- Config &amp; CLIcommit-verify-risk-protocol
- Config &amp; CLIoutbound-source-address-explicit
- Appliancepre-upgrade-config-validation
- Config &amp; CLIstart-from-an-accepted-configuration

#### 23 December 1 closed

- BGPbgp-peer-waits-for-filter-data

#### 21 December 1 closed

- Kernel forwardingiface-restore-permanent-mac

#### 19 December 1 closed

- BGPirr-policy-per-session

#### 18 December 12 closed

- Config &amp; CLIshow-rib-0-umbrella
- Config &amp; CLIshow-rib-10-kernel-route-keys
- Config &amp; CLIshow-rib-11-bgp-received
- APIs &amp; webshow-rib-12-bgp-product-senders
- Release evidenceshow-rib-13-bgp-tooling-senders
- Config &amp; CLIshow-rib-14-bgp-example-rename
- Config &amp; CLIshow-rib-3-sysrib
- Config &amp; CLIshow-rib-4-bgp-commands
- BGPshow-rib-5-bgp-rib
- BMPshow-rib-6-bmp
- OSPFshow-rib-7-ospf
- Kernel forwardingshow-rib-9-static-connected

#### 17 December 2 closed

- Config &amp; CLIshow-rib-2-plugin-declaration
- IS-ISshow-rib-8-isis

#### 16 December 1 closed

- Config &amp; CLIshow-rib-1-command-providers

#### 15 December 2 closed

- Config &amp; CLIcli-command-rationalization-families
- Config &amp; CLIcli-command-rationalization-show-bgp-peer

#### 8 December 2 closed

- Daemon &amp; pluginsplugin-smoke-run
- Appliancerepo-layout-consolidation

#### 7 December 4 closed

- Config &amp; CLIfixit-selector-narrows-through-a-pipe
- BGPperf-rs-fast-path-regression-and-pass-labels
- Appliancerelease-package-lifecycle
- Daemon &amp; pluginsze-user-store-ownership-and-drop-order

#### 6 December 10 closed

- BGPbgp-one-off-defects
- BGPbgp-one-off-defects-1-bgp-engine
- BGPbgp-one-off-defects-2-bgp-plugins
- BGPbgp-one-off-defects-3-tests-and-interop
- BGPexabgp-bridge-refuses-untranslated
- BGPexabgp-bridge-show-neighbor
- BGPexabgp-origin-intake-compatibility
- Kernel forwardingfib-kernel-label-ownership
- Daemon &amp; pluginsprivilege-drop-keeps-capabilities
- Applianceze-loads-kernel-modules-on-vendor-kernels

#### 4 December 3 closed

- Config &amp; CLIcommand-failure-declarations
- BGPpolicy-composable-statement-rules
- BGPrfc2545-readvertise-on-condition-flip

#### 3 December 17 closed

- BGPbgp-export-policy-reload-readvertise
- BGPbgp-peer-state-fsm-and-reason
- BGPbgp-refresh-reapplies-export-policy
- BGPbgp-requested-eor-behind-retained-route
- BGPbgp-unowned-stale-withdrawal-origin-fence
- Access &amp; securityconfig-archive-location-credentials
- Daemon &amp; pluginsdaemon-drain-before-stop
- Access &amp; securityfixit-ca-root-location
- Access &amp; securitylogin-identity-for-looking-glass-and-gnmi
- BGPorigin-admission-multicast-family
- Daemon &amp; pluginsplugin-runner-inertness
- Appliancerelease-build
- Applianceselfupdate-manifest-authenticity
- Daemon &amp; pluginssingle-owner-lifecycle
- Daemon &amp; pluginssingle-owner-lifecycle-1-plugin-process
- Daemon &amp; pluginssingle-owner-lifecycle-3-bgp-plugins
- Config &amp; CLIyang-enum-vocabulary-agreement-gate

#### 2 December 1 closed

- BMPbmp-locrib-dump-end-of-rib-before-routes

#### 1 December 2 closed

- Release evidencebgp-profile-followups
- Daemon &amp; pluginsdoctor-coverage-6-bgp-engine

#### 30 November 4 closed

- Daemon &amp; pluginsdaemon-runtime-one-off-defects-7-mock-help-flush
- BGPexabgp-compat-allowance-checks-every-frame
- Subscriberslifecycle-invariants
- Daemon &amp; pluginsrequires-selector-needs-a-selector-leaf

#### 28 November 8 closed

- BGPbgp-import-prepend-guards
- BGPbgp-mup-segment-discovery-originator-checks
- BGPbgp-prefix-count-mode-metric
- BGPbgp-rpki-ov-community-ebgp-boundary
- Config &amp; CLIconfig-yang-loader-structural-checks
- IPsec &amp; IKEipsec-lifetime-volume
- Release evidencesflow-export-rfc-defects
- Kernel forwardingsrv6-bestpath-resolvability

#### 27 November 20 closed

- System servicesanomaly-shape-limit-drops-nothing
- BGPbgp-ls-receiver-fault-management
- Daemon &amp; pluginsdoctor-daemon-route
- Release evidencedropped-error-0-umbrella
- BGPdropped-error-1-bgp-engine
- BGPdropped-error-2-bgp-plugins
- Access &amp; securitydropped-error-3-access-security
- System servicesdropped-error-4-system-plugins
- Kernel forwardingdropped-error-5-forwarding
- Daemon &amp; pluginsdropped-error-7-plugin-infra
- Daemon &amp; pluginsdropped-error-8-core-hub-appliance
- APIs &amp; webdropped-error-9-api-cli-config
- IPsec &amp; IKEeap-tls-identity-authorization
- Kernel forwardingfirewall-dynamic-set-config-fidelity
- Daemon &amp; pluginsfleet-10-drift-hash-chain
- Daemon &amp; pluginsfleet-8-metric-history
- Daemon &amp; pluginsfleet-ui-5-alarm-list
- Daemon &amp; pluginsfleet-ui-8-alarm-causes
- Access &amp; securitylogin-service-authorisation
- Access &amp; securitypki-show-private-key

#### 26 November 15 closed

- BGPapi-sr-policy-attributes
- BGPbgp-llgr-reconnect-timers
- Daemon &amp; pluginsbus-2-implied-display-and-grant-refusals
- Daemon &amp; pluginsbus-3-external-command-gating
- Daemon &amp; pluginsbus-observer-delivery-decoupling
- Config &amp; CLIconfig-yang-definition-order
- BGPexabgp-raw-text-event-transport
- Daemon &amp; pluginsfleet-4-inventory-health
- IPsec &amp; IKEipsec-vti-bind-installs-if-id-zero
- APIs &amp; webmcp-protected-resource-metadata-path
- Daemon &amp; pluginsplugin-alias-reaches-the-client
- Daemon &amp; pluginsplugin-restart-bounded-and-configuration-true
- Daemon &amp; pluginsreload-starts-declared-external-programs
- BGPrfc2545-next-hop-truncated-to-sixteen-bytes
- BGPshow-bgp-decode-encode-answer-structured-data

#### 25 November 6 closed

- BGPbgp-next-hop-auto-rewrites-for-ebgp
- Release evidencedataplane-compatibility-guard
- Release evidenceexplicit-plugin-and-attach-config
- Kernel forwardingfib-depth
- Kernel forwardingfib-dummy
- Daemon &amp; pluginsfleet-1-device-registry

#### 24 November 3 closed

- Subscribersppp-l2tp-aaa-one-off-defects
- Release evidencerfc-proof-debt-outside-filter-wire
- APIs &amp; webweb-cli-config-one-off-defects

#### 23 November 10 closed

- BGPbgp-llgr-per-family-config
- Release evidencefinish-l2tp
- Daemon &amp; pluginsfleet-ui-5-tasks-alarms-notifications
- IPsec &amp; IKEike-peer-info-reads-child-after-unlock
- Release evidencelint-backlog-0-umbrella
- Release evidencelint-backlog-3-test-tooling
- Subscriberspppoe-refuse-vpp-backend
- Release evidencerfc4271-med-ibgp-readvertisement
- Release evidencerfc4301-architecture-gaps
- Release evidencerfc7947-adj-rib-in-accepts-filtered-updates

#### 22 November 1 closed

- BGPbgp-next-hop-reachability-admission

#### 20 November 5 closed

- Release evidencedesign-needs-owner-approval
- Daemon &amp; pluginsmanaged-server-hardening
- Release evidencepipe-chain-honored-on-every-command-surface
- Subscribersppp-ncp-independent-lifetime
- Release evidencethanks-third-party-credits

#### 19 November 5 closed

- BGPbgp-best-route-advertised-to-peers
- Daemon &amp; pluginsfleet-6-config-freeze
- Subscribersl2tp-session-identity-and-publish-stall
- Subscribersradius-acct-start-after-stop
- Access &amp; securityssh-editor-authorization

#### 18 November 1 closed

- APIs &amp; weblg-search-matches-what-the-pages-promise

#### 17 November 1 closed

- IPsec &amp; IKEipsec-dual-form-receive-spd-bypass

#### 16 November 5 closed

- Release evidenceapproval-lookup-request-cache
- BGPbgp-atomic-aggregate-export-rewrite
- System servicesfetched-data-survives-restart
- Kernel forwardingiface-mirror-target-reference
- Subscribersl2tp-pool-reload-applies

#### 15 November 8 closed

- BMPbmp-receiver-bind-all-or-none
- OSPFdropped-error-6-routing-protocols
- Kernel forwardingfirewall-prefix-normalize
- Access &amp; securitylcp-restart-counters
- OSPFospfv3-views-every-address-family
- Daemon &amp; pluginsplugin-fork-environment
- Daemon &amp; pluginsruntime-peer-plugin-capabilities
- Release evidencewatchdog-withdraw-read-by-presence

#### 14 November 13 closed

- BGPbgp-session-write-wedge
- BGPbgp-unowned-rfc-rows
- Config &amp; CLIdata-store-maintenance-through-the-daemon
- Release evidencedeployment-user-journeys
- Release evidencedocker-hosts-run-the-ze-kernel
- Release evidenceeor-treats-route-processes-as-peers
- Release evidencerfc-figures-built-and-proven
- Release evidencerfc-verdict-fix-ospf
- Release evidencerfc-verdict-fix-services
- Release evidencerfc-verdict-test-fix-pass
- Kernel forwardingroute-policy-1-gate-proof-and-forked-sysrib
- Daemon &amp; pluginssingle-owner-lifecycle-2-bgp-session
- Daemon &amp; pluginssingle-owner-lifecycle-5-session-end-locals

#### 13 November 2 closed

- BMPbmp-route-action-redistribute-acts-as-monitor
- Config &amp; CLIconfig-enum-refusal-proposes-valid-values

#### 12 November 5 closed

- Daemon &amp; pluginsdoctor-coverage-12-plugin-infra
- Daemon &amp; pluginsplugin-dispatch-pipe-chain-reaches-the-handler
- Release evidencerefuse-instead-of-defaulting
- Release evidencerfc-verdict-fix-access
- Daemon &amp; pluginssingle-owner-lifecycle-4-ike-unauthenticated-input

#### 11 November 4 closed

- Daemon &amp; pluginsplugin-reload-applies-or-refuses
- Release evidencerfc-verdict-fix-ike-eap
- Daemon &amp; pluginsstress-children-die-with-harness
- Release evidencetest-children-die-with-runner

#### 10 November 11 closed

- System servicesddos-blind-detector-diagnostic
- Daemon &amp; pluginsdoctor-coverage-1-audit-and-gate
- Kernel forwardingfirewall-existing-family-and-owner-correctness
- IPsec &amp; IKEike-certificate-revocation-and-purpose
- IPsec &amp; IKEike-responder-eap-preserves-state-on-unauthenticated-input
- IPsec &amp; IKEipsec-esp-offer-requires-esn
- BGPlint-backlog-1-bgp-engine
- Daemon &amp; pluginslint-backlog-5-hub-and-policy
- Appliancelint-backlog-6-access-and-appliance
- System serviceslint-backlog-7-system-and-routing-plugins
- Release evidenceoperator-errors-name-the-fix

#### 9 November 14 closed

- Release evidencehome-cpe-0-umbrella
- Access &amp; securityhome-cpe-12-pppoe-client-lcp-renegotiation
- Access &amp; securityhome-cpe-14-lac-realm-relay
- Access &amp; securityhome-cpe-20-xfrm-cross-family-tunnel-state
- Kernel forwardinghome-cpe-21-mss-clamp-not-raise
- Access &amp; securityhome-cpe-22-ike-responder-reauth
- Release evidencehome-cpe-23-dns-source-fall-through
- Release evidencehome-cpe-23b-dns-source-consumers
- Access &amp; securityhome-cpe-4-ike-dynamic-wan
- Daemon &amp; pluginshome-cpe-7-system-small-defects
- Kernel forwardinghome-cpe-8-ipv6-cpe-chain
- IPsec &amp; IKEipsec-esp-selection-refusal
- BGPlint-backlog-2-bgp-plugins
- Kernel forwardinglint-backlog-9-config-and-forwarding

#### 8 November 13 closed

- Kernel forwardinghome-cpe-1-logical-interface-name
- Release evidencehome-cpe-10-vyos-mapping-guide
- Release evidencehome-cpe-11-lab
- Kernel forwardinghome-cpe-13-pppoe-client-ipcp-dns
- Access &amp; securityhome-cpe-15-lns-lcp-renegotiation
- Kernel forwardinghome-cpe-17-pppoe-client-keepalive-config
- Release evidencehome-cpe-18-interoplab-multi-link-topology
- Release evidencehome-cpe-19-access-chain-scenario
- System serviceshome-cpe-2-dhcp-shared-interface-subnets
- Kernel forwardinghome-cpe-3-conntrack-helpers
- Access &amp; securityhome-cpe-5-ike-eddsa
- Access &amp; securityhome-cpe-6-ipsec-ipv6-in-ipv4-vti
- Kernel forwardinghome-cpe-9-mss-clamp-to-pmtu

#### 6 November 3 closed

- Daemon &amp; pluginshome-cpe-16-mru-enforcement-and-review-fixes
- Release evidencehome-cpe-16e-live-mru-nak
- Release evidencehome-cpe-16f-negotiated-mru-output-proof

#### 5 November 8 closed

- Config &amp; CLIcli-history-blocks-ui
- Access &amp; securityhome-cpe-16a-omitted-mru-transmit-cap
- Release evidencehome-cpe-16b-proxy-mru-transmit-cap
- Access &amp; securityhome-cpe-16c-auth-policy-repair-commands
- Access &amp; securityhome-cpe-16d-mru-protocol-floors
- Release evidencehome-cpe-16g-auth-refusal-order-proof
- Release evidencehome-cpe-16h-subscriber-radius-pppd
- Release evidenceobserver-peer-wait-backlog

#### 4 November 1 closed

- Access &amp; securityhome-cpe-16-lns-mru-and-auth-allow-list

#### 2 November 4 closed

- Config &amp; CLIcommand-surface-parity
- Config &amp; CLIconfig-validate-every-repo-config
- Daemon &amp; pluginslint-backlog-4-plugin-infra-and-core
- Config &amp; CLIlint-backlog-8-api-and-commands

#### 31 October 5 closed

- BGPbgp-rfc8212-ebgp-default-reject
- BGPfixit-redistribution-chain-drops-silently
- IPsec &amp; IKEike-legacy-signature-auth
- Release evidencerfc-figures-sectioned-presentation
- Release evidencerfc-support-derived-proof

#### 30 October 2 closed

- Kernel forwardingprivileged-tests-run-in-a-user-namespace
- Release evidencesite-values-from-one-file

#### 28 October 6 closed

- Applianceappliance-kernel-vpn-modules
- Applianceappliance-ships-ze-kernel
- Config &amp; CLIconfig-fmt-preserves-operator-information
- Config &amp; CLIconfig-list-entries-operator-order
- Subscribersradius-blastradius-message-authenticator
- Release evidencerfc-linux-limit-annotation

#### 27 October 7 closed

- BGPadd-path-limit-send-receive
- Release evidencebcp194-1-communities
- Release evidencebcp194-3-session
- IPsec &amp; IKEike-transport-rekey-nat-state
- IPsec &amp; IKEike-unbound-peer-inner-address
- Daemon &amp; pluginsimprove-5-panic-boundaries
- BGPrpki-cache-preference-and-source-marking

#### 26 October 4 closed

- BGPbgp-rs-replacement-on-withdrawal
- IPsec &amp; IKEike-virtual-ip-assignment
- Release evidencerfc-priority-tree
- Release evidencerfc-profile-declared-membership

#### 24 October 3 closed

- BGPexabgp-6-api-compatibility
- Daemon &amp; pluginsplugin-optional-dependency-refusal
- Release evidencerfc-verdict-fix-bgp

#### 23 October 5 closed

- BGPbgp-explicit-final-policy
- BGPbgp-update-propagation-rfc-defects
- IPsec &amp; IKEike-eap-rfc-defects
- Release evidencelab-docker-cleanup-on-macos
- Release evidenceplan-release-organization

#### 21 October 3 closed

- BGPbgp-open-session-rfc-defects
- BGPbgp-sr-policy-rfc-defects
- Daemon &amp; pluginsplugin-ownership-imports

#### 20 October 4 closed

- BFD &amp; VRRPbfd-link-local-peer-zone
- BGPbgp-prefix-sid-rfc-defects
- MPLSldp-keepalive-expiry-notification
- Subscribersradius-rfc-defects

#### 19 October 4 closed

- System servicesdhcpv4-client-drops-lease-every-period
- System servicesdhcpv6-client-1-gap-annotations
- System servicesdhcpv6-client-lease-maintenance
- System servicesdhcpv6-client-never-requests-a-delegated-prefix

#### 18 October 1 closed

- Config &amp; CLIcli-question-mark-cannot-be-typed

#### 15 October 1 closed

- Kernel forwardingtraffic-vpp-deferred-reply-timeout

#### 13 October 1 closed

- BGPbgp-live-receive-binding-and-bfd-keep-session

#### 12 October 2 closed

- Release evidencerfc-verdict-fix-bfd
- Release evidencerfc-verdict-fix-routing

#### 10 October 4 closed

- BGPannounce-build-key-is-the-builder-argument-set
- IPsec &amp; IKEike-create-child-sa-on-established-ike-sa
- Release evidencesession-editor-file-mode-parity
- Config &amp; CLIyang-rpc-declarations-with-no-handler

#### 9 October 9 closed

- Release evidenceannounce-grammar-stated-and-enforced
- BGPbgp-as-migration
- BGPbgp-local-as-options
- BMPbmp-statistics-timeout-sends-no-report
- Subscribersppp-pap-reanswer-after-auth
- Subscriberspppoe-client-pap-retry
- Subscriberspppoe-lcp-option-reject
- Subscriberspppoe-padt-ends-session
- MPLSrsvpte-frr-backup-path-signaling

#### 8 October 11 closed

- Config &amp; CLIconfig-set-never-echoes-a-secret
- Release evidenceconnected-static-reach-the-locrib
- IPsec &amp; IKEeap-tls-certificate-revocation
- Config &amp; CLIgenerated-command-usage
- OSPFospf-accept-lifetime-receive-window
- OSPFospf-rfc3101-nssa-defaults
- Daemon &amp; pluginsrpc-published-name-does-not-reach-its-handler
- MPLSrsvp-resv-error-tear
- MPLSrsvpte-ero-strict-loose-hops
- Release evidencesite-renderers-in-go
- System servicesstatic-route-tag-reaches-no-consumer

#### 7 October 1 closed

- Release evidenceremove-takes-the-working-tree-copy

#### 4 October 2 closed

- BGPbgp-addpath-best-path-per-prefix
- BGPbgp-reactor-startup-race

[Every spec left, by priority, is on the release roadmap →](https://ze-software.net/project/roadmap/)

 Planned for after the first release [**Fleet**Planned for after the first release6 specs](https://ze-software.net/project/roadmap/) [**Switch data plane**Planned for after the first release1 spec](https://ze-software.net/project/roadmap/) [**Multicast**Planned for after the first release1 spec](https://ze-software.net/project/roadmap/)

## Recent development updates.

The update reports describe changes recorded in git and shared in Discord's `ze-news` channel.

 01

2026-12-07 – 2026-12-31 (25 days)

### [Separate networks on one router, a managed VPP data plane, containers and a CLI drawn on your machine.](https://ze-software.net/project/changes/2026-12-07/)

- **Network instances** Routing One router keeps several customers apart, even when they use the same addresses.
- **VPP** Services Ze now starts, watches and configures its own VPP, and many more features work on it.
- **CLI** Operate The terminal is drawn on your own machine, so a slow link no longer slows your typing.
- **Containers** Setup Ze runs container images itself, without Docker.
- **AI assistant** Automate Ask questions on a router that has no Internet access. It never commits a change.
- **Access** Secure SSH now has to be enabled explicitly, and 18 services accept a list of allowed sources.

 BGP L2TP TACACS+ API 02

2026-11-30 – 2026-12-07 (8 days)

### [Composable route policy, piped CLI selectors, signed updates and coordinated routing drain on shutdown.](https://ze-software.net/project/changes/2026-11-30/)

- **Policy** Routing A route policy is now built from small rules that you combine.
- **Shutdown** Operate Ze can ask its BGP, OSPF and IS-IS neighbours to use another path before it stops.
- **Updates** Secure Ze refuses an update or an appliance image that is not signed with a key you trust.
- **Firewall** Secure Ze no longer starts without its filters when the configuration is wrong.
- **Install** Setup There are .deb and .rpm packages, and several versions can be installed side by side.
- **Health** Observe "ze doctor" now also checks BGP and the plugins while they run.

 BGP ExaBGP Migration Firewall PPPoE 03

2026-11-23 – 2026-11-30 (8 days)

### [Plugins have one place in the configuration, and stricter checks on who may connect.](https://ze-software.net/project/changes/2026-11-23/)

- **Plugins** Automate Each one is set up under "bus", and can only run the commands it is allowed to.
- **BGP** Routing An export filter now sets the next hop, and a refused route also withdraws the one it replaced.
- **VPN** Secure With EAP-TLS, Ze checks the name in the certificate, and not only who signed it.
- **Broadband** Services RADIUS can end a PPPoE session, limit its time and receive its accounting.
- **Fleet (experimental)** Observe The hub shows the health, history and alarms of each device.
- **Logins** Operate You choose which services each account can use.

 BGP IPsec PPPoE Fleet - [See all updates](https://ze-software.net/project/changes/)
- [Read the engineering blog](https://ze-software.net/blog/)
- [View the release roadmap](https://ze-software.net/project/roadmap/)

## Where would you put Ze?

1. [**1**Carry traffic between other networks](https://ze-software.net/release/master/use-cases/#transit)
2. [**2**Easily refuse the routes you should not accept](https://ze-software.net/release/master/use-cases/#edge)
3. [**3**One session for each exchange member](https://ze-software.net/release/master/use-cases/#exchange)
4. [**4**Announce a service only while it works](https://ze-software.net/release/master/use-cases/#service)
5. [**5**Drop an attack at the edge of your network](https://ze-software.net/release/master/use-cases/#ddos)
6. [**6**Connect broadband customers](https://ze-software.net/release/master/use-cases/#access)
7. [**7**Keep the office online when a router fails](https://ze-software.net/release/master/use-cases/#gateway)
8. [**8**Join your sites over the Internet](https://ze-software.net/release/master/use-cases/#branch)
