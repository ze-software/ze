# VyOS and Ze: Source Comparison

Reviewed 28 December 2026 by Claude Opus 5.6, an AI model, against VyOS rolling (vyos-1x ef64e150 and vyos-build a25e1fed, both 2026-12-28) and Ze 171c10d1f0. It read source and ran neither.

No test, lab or benchmark was run for this page, so nothing here says which router is faster or that a feature passes today. Ze is pre-release. VyOS has published releases.

We welcome corrections: [report one on GitHub](https://github.com/ze-software/ze/issues).

## 1. How to read this page

VyOS and Ze are both open source router systems with one configuration for the whole router. This page compares how they are built and what each choice means for the person who runs the router. For a list of features, use the [comparison tables](https://ze-software.net/release/master/compare/nos/).

Paths under "VyOS" are in the `vyos-1x` repository unless the text names `vyos-build` or FRR. Paths under "Ze" are in the Ze repository. Line numbers belong to the commits above.

VyOS builds FRR from commit `9d7b378b80fed` on the `stable/10.7` branch (`vyos-build` `scripts/package-build/frr/package.toml:12-14`). The copy of FRR read for this page was release 10.7.1. Statements about the inside of FRR come from that copy, so its line numbers can differ from the commit VyOS builds. The eleven patches VyOS adds to FRR do not touch the graceful restart settings discussed below.

## 2. The two designs in brief

| Area | VyOS | Ze |
|---|---|---|
| Main idea | One command line and one configuration in front of established Linux software | One program that implements the protocols itself |
| Languages | Python, XML definitions and Jinja2 templates, with some C and OCaml | Go, with YANG models |
| Routing | FRR | Ze's own BGP, OSPF, IS-IS, LDP and RSVP-TE |
| Forwarding | Linux kernel, with VPP as an option | Linux kernel. VPP works but is outside the first release |
| Firewall | nftables, from generated rule files | nftables, over netlink |
| Configuration model | XML definitions checked by a Relax NG schema | YANG |
| Installed system | Debian-based image, several images side by side | gokrazy-based image with two root slots, or a program on another Linux system |
| Main test method | Smoke tests inside a booted image | Tests of the program, and labs with other routers |

The central difference is where the protocol code lives. VyOS selects, configures and supervises separate projects. Ze writes most of that code and keeps it in one repository.

- **Where the VyOS choice helps.** An operator gets software that many other systems also use, and can apply what they know of FRR, strongSwan or Kea. A fix made in one of those projects reaches VyOS when VyOS updates the package.
- **Where the Ze choice helps.** One configuration model, one log format and one set of error messages cover every protocol. There is no translation step between the router's configuration and the format of another daemon.

## 3. Configuration model

### VyOS

Each configuration command is described in XML. There are 130 definition files in `interface-definitions/`, and shared parts are included from `interface-definitions/include/`. A Relax NG schema gives the rules for those files (`schema/interface_definition.rng`). The build turns them into the command tree that the shell uses (`Makefile`).

A definition names the script that owns a part of the tree and gives it a priority. For example, Ethernet interfaces have priority 318, the firewall 489 and BGP 820 (`interface-definitions/interfaces_ethernet.xml.in:11`, `interface-definitions/firewall.xml.in:5`, `interface-definitions/protocols_bgp.xml.in:8`). The numbers put interfaces before the services that need them.

Values are checked by small validators that the XML names. The README explains that the XML leaves types and defaults to outside programs on purpose (`README.md`, "Interface/command definitions").

### Ze

Ze describes its configuration in YANG. It builds the parser's schema from the linked YANG modules (`internal/component/config/yang_schema.go:91`). A plugin brings its own YANG module, so its settings join the same tree. For example, the graceful restart plugin imports its model from `internal/component/bgp/plugins/gr/yang` (`internal/component/bgp/plugins/gr/register.go`).

The file format looks like Junos, with braces and semicolons (`docs/architecture/config/syntax.md`).

### What it means for an operator

- VyOS commands follow one pattern, `set`, `delete`, `commit` and `save`, that has a long history and a large set of examples.
- YANG is a standard modelling language, so tools that already read YANG can read Ze's models.
- Both keep the description of a setting outside the code that applies it. Both can therefore complete commands and check values from the description.

## 4. Commit

### VyOS

Every part of the configuration has a Python script with four functions: `get_config`, `verify`, `generate` and `apply`. `verify` checks the values, `generate` writes the files for the service, and `apply` starts or reloads it. There are 130 such scripts in `src/conf_mode/`.

A daemon named `vyos-configd` keeps the scripts loaded, so a commit does not start a new Python process for each one. It runs `get_config` and `verify`, then `generate` and `apply`, for one script at a time (`src/services/vyos-configd:92-127`). It returns a different code when a check fails and when an apply fails. If the daemon cannot be reached, a small C program runs the script directly (`src/shim/vyshim.c:132`).

One change can affect several scripts. A dependency file lists which scripts must run after another. For example, a firewall change can run connection tracking, NAT and policy routing again (`data/config-mode-dependencies/vyos-1x.json`, `python/vyos/configdep.py:149`).

A second path is in the source: `vyos-commitd` takes the whole list of scripts for a commit and supports a dry run (`src/services/vyos-commitd`). It works with a newer configuration backend, which a switch in `python/vyos/utils/backend.py:67-71` turns on "for testing".

Since each script checks and applies before the next one starts, a commit can succeed in one part and fail in another. The daemon is written with that in mind: when a script that is not about routing fails, the routing configuration still goes to FRR (`src/services/vyos-configd`, comment in `process_node_data`).

### Ze

A commit is one transaction over all the parts that changed. Ze first asks every part to verify. If one refuses, the transaction stops and nothing is applied (`internal/component/config/transaction/orchestrator.go:383-393`). Then the parts apply. If one fails, Ze asks those that applied to go back (`internal/component/config/transaction/orchestrator.go:1246`).

The order comes from a graph of operations, not from fixed numbers. It covers cases such as moving an address between interfaces while a BGP session uses it (`docs/architecture/config/apply-ordering.md`).

Going back is work for each part, so it can fail too. Ze then reports which part could not restore its configuration and whether that part was restarted (`internal/component/config/transaction/orchestrator.go:1364`).

### What it means for an operator

- With VyOS, a mistake in one service does not have to hold back a change in another. After a failed commit, look at which parts succeeded.
- With Ze, the aim is that a commit takes effect as a whole or not at all. One refused setting stops the rest of that commit.
- Fixed priorities are easy to read and predict. A graph can handle changes that need a stop, a move and a start in the right order.

## 5. Rollback and commit confirm

### VyOS

VyOS stores numbered revisions as compressed files and a commit log (`python/vyos/config_mgmt.py:529`, `:763`, `:941`). The operator chooses how many to keep (`interface-definitions/system_config-management.xml.in:130`).

There are two ways back:

- `rollback` copies an older revision into place and reboots (`python/vyos/config_mgmt.py:361`).
- The soft rollback loads the older revision into the editor. The operator reviews it and commits, with no reboot (`python/vyos/config_mgmt.py:396`).

Commit confirm uses a systemd timer, counted in minutes (`python/vyos/config_mgmt.py:249-261`). If nobody confirms, VyOS either reboots into the saved configuration or loads the previous revision and commits it. A setting chooses which (`python/vyos/config_mgmt.py:321`, `:332`).

A commit can also be copied to another machine. The operator names each location and picks one protocol for it: SCP, SFTP, SSH, FTP, FTPS, HTTP, HTTPS, Git or TFTP (`interface-definitions/system_config-management.xml.in:16-125`).

### Ze

Ze also stores numbered revisions. `rollback <N>` restores one from the editor or the shell (`docs/guide/config-editor.md`, "Rollback").

Commit confirm takes a time in seconds, up to one hour (`internal/component/cli/contract/commit.go:45`). The daemon owns the timer, so it continues when the SSH session drops. The window belongs to the user who opened it (`internal/component/config/confirm/confirm.go:4-9`). Ze records the open window, and if it stops before the change is accepted, it reverts the change at the next start (`internal/component/config/confirm/confirm.go:677`).

### What it means for an operator

- A reboot into the saved configuration starts every service from a known state. It also interrupts traffic. VyOS offers both this and the reload.
- Ze reverts without a reboot. A window in seconds suits a quick test of a risky change.

## 6. Start with a configuration that does not load

VyOS loads the saved file at boot through one program. If the load fails, it records the failure and exits (`src/helpers/vyos-boot-config-loader.py:124-154`). It does not try an older configuration. After an image upgrade there is another protection: if the operator set `system option reboot-on-upgrade-failure`, VyOS makes the previous image the default again and reboots into it (`src/init/vyos-router:693-709`).

When Ze refuses the configuration text at start, it can start from the last configuration it accepted. It leaves the refused text in place and records why it was refused (`cmd/ze/hub/rescue.go`). While it runs the earlier configuration, it refuses ordinary edits and accepts a full replacement (`internal/component/config/confirm/confirm.go:58-68`).

The two answer different failures. VyOS protects against an upgrade that does not boot well, because the old image still has its own copy of the configuration. Ze protects against configuration text that the running version refuses.

## 7. How services get their settings

VyOS writes the native file of each service. There are 213 Jinja2 templates in `data/templates/`, for software such as FRR, nftables, Kea, strongSwan, HAProxy, chrony and Suricata. The script then starts or reloads the service with systemd.

This has clear benefits for fault finding. The operator can open the generated file, read the service's own log and use its own tools. It also lets VyOS add a feature by adding a definition, a template and a script.

Ze passes the settings to its own code as a tree. Most features are plugins that register with a central registry when the program starts (`internal/component/plugin/registry/registry.go:674`). A plugin can also be a separate program that Ze starts from a configured command (`internal/component/plugin/process/exitwait_linux.go:39`, `docs/guide/plugins.md`). Ze therefore has no generated file to inspect for its own protocols. The operator uses Ze's commands.

Ze still depends on outside software in places. The kernel forwards packets, and VPP is a separate process that Ze starts and configures (`internal/component/vpp/vpp.go`).

| Question | VyOS | Ze |
|---|---|---|
| Where do I see what a service received? | In the generated file | In Ze's show commands |
| Can I use a service's own tools? | Yes, such as `vtysh`, `nft` or `swanctl` | `nft` and `ip` for kernel state. Ze's commands for protocols |
| How is a feature added? | Definition, template and script | Plugin in Go, or an external program |
| What fails together? | Each service is its own process | Built-in protocols share one process |

The last row works both ways. Separate processes contain a crash. One process has no connections between daemons to lose.

## 8. Routing

### VyOS and FRR

VyOS does not implement routing protocols. It produces one FRR configuration for all of them. The class `FRRender` collects the settings of every protocol, renders the templates and writes `/run/frr/config/vyos.frr.conf` (`python/vyos/frrender.py:121`, `:891-902`).

It then works in steps (`python/vyos/frrender.py:1091-1148`):

1. It asks `frr-reload.py` to test the file.
2. If the test passes, it asks `frr-reload.py` to reload FRR. It tries up to five times.
3. It remembers the configuration only after the reload succeeded.

`frr-reload.py` compares the new file with the running configuration and sends the differences. A commit that does not change routing leaves FRR alone, because `generate` compares the settings with the last ones applied (`python/vyos/frrender.py:936`). `vyos-configd` renders FRR once for the whole commit, after the last script.

The daemon list is fixed in a template. BGP, OSPF, IS-IS, RIP, Babel, LDP and BFD always start. EIGRP is off, and VyOS uses keepalived for VRRP and nftables for policy routing in place of the FRR daemons (`data/templates/frr/daemons.frr.tmpl`).

VyOS decides which FRR settings to offer. A feature can be in FRR and still have no VyOS command. Two examples are writing BGP tables to an MRT file and setting the long-lived graceful restart time.

### Ze

Ze has its own BGP engine (`internal/component/bgp/reactor/reactor.go`) and its own OSPF, IS-IS, LDP and RSVP-TE plugins under `internal/plugins/`. BGP features such as graceful restart, RPKI, route reflection and BMP are separate plugins in `internal/component/bgp/plugins/`.

A separate component chooses between the routes of all protocols, and a kernel plugin installs the result. It marks Ze's routes with their own protocol number, so they can be told apart from other routes (`internal/plugins/fib/kernel/backend_linux.go:8`, `:34`).

### Graceful restart, as an example

| Case | VyOS | Ze |
|---|---|---|
| A peer restarts | FRR keeps the peer's routes for a time the operator can set (`interface-definitions/include/bgp/protocol-common-config.xml.i:1534`) | Ze keeps the peer's routes |
| The router itself restarts | VyOS has no setting to tell peers that forwarding continued. FRR has one | Ze delays route selection by default, for at most 120 seconds, when a peer has graceful restart. `bgp update-delay max-delay` changes the limit, and `0` turns the wait off |
| Long-lived graceful restart | FRR exchanges the capability. Its retention time defaults to zero (FRR `bgpd/bgpd.h:2515`) and VyOS has no command for it | Ze has a plugin for it, and it is a partial implementation |

### What it means for an operator

- FRR brings a wide set of protocols, including multicast routing and EVPN with VXLAN, that VyOS exposes. Ze has no multicast routing, and it does not program VXLAN from EVPN routes.
- An operator who knows FRR can read VyOS's generated configuration and use `vtysh` to look at state.
- In Ze, a BGP setting goes to the engine without a second configuration language. Ze can check it against the rest of the router's configuration in one place.
- FRR is used and tested far beyond VyOS. Ze's protocol code is younger, so its evidence comes from its own tests and labs.

## 9. Firewall and NAT

Both use nftables in the Linux kernel. The way they load rules differs.

### VyOS

VyOS renders a full rule file and loads it with the `nft` program. The file declares each VyOS table, deletes it and creates it again (`data/templates/firewall/nftables.j2:33-36`). VyOS runs `nft` in check mode first, then loads the file (`src/conf_mode/firewall.py:774-784`). `nft` applies one file as one kernel transaction.

The firewall, NAT, NAT66 and policy routing each have their own tables, files and scripts. NAT and NAT66 are also checked before they are loaded (`src/conf_mode/nat.py:218-238`, `src/conf_mode/nat66.py:130-144`).

Three kinds of address translation come from different software:

| Kind | Software | How it works |
|---|---|---|
| IPv4 NAT and carrier-grade NAT | nftables | Connection tracking. Carrier-grade NAT gives each inside address a block of ports (`src/conf_mode/nat_cgnat.py`, `generate_port_rules`) |
| IPv6 to IPv6 | nftables | Source and destination rules, for one address or a whole prefix. The rules sit in chains of type `nat`, so each flow has a connection tracking entry (`data/templates/firewall/nftables-nat66.j2:14-32`) |
| IPv6 to IPv4 (NAT64) | Jool | A separate kernel module that VyOS configures (`src/conf_mode/nat64.py:150-208`) |

The help text calls the IPv6 feature "NAT66/NPTv6" (`interface-definitions/nat66.xml.in:5`). It is not the stateless mapping of RFC 6296, which needs no entry for each flow. This matters when traffic leaves through one router and returns through another: a router that keeps an entry for each flow needs to see that flow, or a copy of its state.

VyOS also has firewall zones, groups by country and domain name, flow offload and an SSH guard.

### Ze

Ze builds the rules in Go and sends them to the kernel over netlink, without the `nft` program. All changes go in one batch, which the kernel accepts or refuses as a whole (`internal/plugins/firewall/nft/backend_linux.go:194-222`). Tables that did not change are left alone, and a table with learned addresses can be updated in place.

Ze names its tables with the prefix `ze_` and does not touch others (`internal/plugins/firewall/nft/backend_linux.go:29`, `internal/component/firewall/backend.go:90-99`). Another program can keep its own tables on the same system.

Ze translates IPv4 and IPv6 addresses with nftables (`internal/plugins/firewall/nft/lower_linux.go:3247-3349`). It has no IPv6 prefix translation, no NAT64 and no zone object. Rules can match groups of interfaces instead.

### What it means for an operator

- VyOS covers more kinds of translation. A network that needs NAT64 or IPv6 prefix translation can configure it today.
- The VyOS rule file can be read as text before and after a change.
- Ze leaves unchanged tables in place, so their counters and learned addresses survive a change elsewhere.

## 10. Interfaces, VPN and services

VyOS configures a broad set of services through other projects: OpenVPN, WireGuard and strongSwan for VPNs, Kea for DHCP, PowerDNS Recursor for DNS, keepalived for VRRP, HAProxy for load balancing, Squid as a web proxy and accel-ppp for subscriber access. The [program list](https://ze-software.net/release/master/compare/nos/architecture/) gives the versions.

Ze has its own code for a smaller set. That includes DHCP, VRRP, L2TP, PPPoE and IKEv2. It supports WireGuard through the kernel, and it has no OpenVPN.

For VPP, VyOS has a large configuration tree and its own interface types, such as bridges, bonds, VXLAN, GRE and cross-connects (`interface-definitions/vpp.xml.in`, `interface-definitions/vpp_interface_*.xml.in`). It drives network cards through DPDK. Older versions also had an XDP driver setting, which an upgrade script removes (`src/migration-scripts/vpp/4-to-5`). Ze can start VPP and program it, but does not support it in its first release (`docs/guide/vpp.md`).

An operator who needs a wide choice of VPN types or a web proxy finds them in VyOS. An operator with a smaller set of needs gets one consistent configuration from Ze, and should check the feature list first.

## 11. Image and upgrade

### VyOS

The image builder is in `vyos-build`. It makes an ISO, a raw disk or a virtual machine image (`scripts/image-build/build-vyos-image`). Another script turns an ISO into a container image (`scripts/iso-to-oci`).

The root filesystem is a read-only SquashFS file. Each installed version has its own directory with its own kernel, filesystem and writable layer. Adding an image does the following (`src/op_mode/image_installer.py:1204`):

1. It checks that the image suits this system.
2. It checks the SHA-256 sums on the ISO and the Secure Boot state.
3. It copies the configuration and SSH host keys to the new image, asking first when run by hand.
4. It adds a GRUB menu entry and can make the new image the default.

The installer also checks a Minisign signature on a downloaded image (`src/op_mode/image_installer.py:616`). It supports a RAID 1 pair of disks (`:427`).

Several versions can stay installed. The operator can pick an older one at boot, and it starts with the configuration it had. The configuration file carries a version for each part, and scripts convert old settings when a newer image reads them. There are 265 of these scripts in 48 groups (`src/migration-scripts/`).

### Ze

Ze's appliance image uses gokrazy: a Linux kernel, a small init program and Ze, with no package manager (`docs/guide/appliance.md`). The disk has a boot partition, two root slots and one partition for data that persists (`docs/architecture/appliance/on-device-installer.md`).

An update writes the slot that is not in use. The push command verifies a signed statement for the image before it contacts the router (`docs/architecture/appliance/ota-push.md`). With `--testboot`, the router tries the new slot once and returns to the old one if it does not boot (`internal/appliance/cmd_push.go:53`, `:485`). The boot partition is shared by both slots, so a write interrupted there needs recovery media.

Ze can also run as a program on an existing Linux system. Ze publishes no ready-made packages before its first release.

Configuration conversion between Ze versions has a mechanism but no conversions yet, because there has been no stable release (`docs/architecture/config/syntax.md`).

### What it means for an operator

- VyOS keeps as many images as the disk holds. That suits sites that want to compare or return to several versions.
- Ze keeps two slots. That suits small devices, and the test boot suits remote sites.
- VyOS is a Debian-based system with a shell and familiar tools. The Ze appliance has few parts to update and few tools for work outside Ze.
- VyOS carries configurations forward across many years of changes. Ze has no such history yet.

## 12. Remote management

VyOS offers a REST API and GraphQL in one HTTP application behind nginx (`src/services/vyos-http-api-server`, `data/templates/https/nginx.default.j2:58-60`). The API uses the same configuration session as the command line (`python/vyos/configsession.py`). GraphQL has a browser page for writing requests. The reviewed repositories hold no NETCONF server, gNMI server or web configuration pages.

Ze offers a web interface, REST, gRPC, gNMI, a looking glass and MCP, each from its own component (`internal/component/web`, `internal/component/api`, `internal/component/gnmi`, `internal/component/lg`, `internal/component/mcp`). They read the same YANG models as the command line.

VyOS documents its use with Ansible, Terraform, NAPALM and Salt (see the [comparison tables](https://ze-software.net/release/master/compare/nos/)). That helps a team that already uses them.

## 13. Tests

### VyOS

The main tests run inside a real VyOS system. A test script sets commands, commits them, and checks the generated file, the kernel state or the running service. There are 115 test files with about 1,100 test functions in `smoketest/scripts/cli/`.

Each pull request builds an ISO and starts it in QEMU. Nine jobs cover the command line, interfaces, configuration loading, RAID 1, VPP, encrypted configuration with a TPM and interface naming (`.github/workflows/package-smoketest.yml:215-223`). <!-- doc-links: ignore (VyOS upstream workflow path) -->

A second kind of test loads complete configurations taken from production or lab systems. It runs the migration scripts and checks the resulting commands (`smoketest/README.md`, "Configuration Migration"). This tests what an operator cares about in an upgrade: that an old configuration still loads.

The VyOS repositories hold no test that exchanges routes with a different routing implementation. FRR has its own test suite for its protocols.

### Ze

Ze has 4,350 scenario files (`test/**/*.ci`) and more than 250 editor scenarios (`test/**/*.et`). They cover configuration parsing, exact protocol bytes, reload and the command line. Groups are listed in `internal/le/test/functional/suites.go:212-334`.

Labs connect Ze to other software in containers. There are 315 scenarios in `test/interop/scenarios`, with images for FRR, BIRD, GoBGP, OpenBGPD, freeRtr and others. More labs cover IPsec with strongSwan, L2TP, PPPoE, RADIUS and RSVP-TE. QEMU tests cover the appliance and its update (`internal/le/test/qemu/install_ota.go`).

### What it means for an operator

The two test different risks. VyOS's main risk is in the joins between its configuration and the services, so it tests a whole system. Ze's main risk is in its own protocol code, so it tests protocol bytes and other implementations. File counts measure neither quality nor coverage, and the formats differ too much for the counts to be compared.

## 14. Which choice suits which need

| Need | Where to look first |
|---|---|
| A released system with support offers | VyOS |
| Multicast routing, or VXLAN driven by EVPN | VyOS |
| OpenVPN, a web proxy, NAT64 or IPv6 prefix translation | VyOS |
| Familiar Linux tools and FRR's own commands | VyOS |
| Several installed versions to choose from at boot | VyOS |
| A commit that is undone when one part fails | Ze |
| Return to an accepted configuration when the saved text is refused | Ze |
| gNMI, gRPC and a web interface in the base system | Ze |
| Protocol extensions as plugins, in the program or outside it | Ze |
| A small appliance image with two slots and a test boot | Ze |

Ze is pre-release, so test it in a lab against your own configuration before you rely on any row above. The [migration guide](../guide/migrating-from-vyos.md) shows how a home router configuration moves from VyOS to Ze.
