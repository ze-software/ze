---
category: platform
topic: testing-and-verification
title: Putting Ze on my home router hardware
date: 2026-12-07
author: Thomas Mangin
description: Taking a VyOS home router configuration onto an Intel-based mini PC, getting working internet on the first try, listing the CLI bugs left before release, and showing what Ze's testing catches upstream.

deck: Getting working internet through Ze on the first try was a good moment. The same test also showed how much work the CLI and known bugs still need before release.

image: assets/blog/testing-ze-on-my-home-router.svg
image-dark: assets/blog/testing-ze-on-my-home-router-dark.svg
image-alt: Three-stage hardware test loop on an Intel-based mini PC showing YANG validation and bootable UEFI ISO creation, working internet on the first try via PPPoE, NAT, DHCP and br0 with WireGuard and Prometheus untested, and the CLI, doctor and IPsec bugs left to fix alongside upstream bugs found in netlink, goyang, go-l2tp and Go.
---

Unit tests, interoperability labs and chaos runs all run in virtual machines and containers. In those environments, the disk layout, Ethernet port order and terminal output stay tidy. Months ago, around my [June LINX presentation](../../talks/linx-2026-06/), I tried putting Ze on a physical box. It was not ready yet, so I stopped and kept all our testing in VMs and labs.

In early December I decided to try again in two steps. First, I got my migrated VyOS home router configuration installed and reachable on an Intel-based mini PC on my desk, and spent time using the CLI over SSH. Then, on 7 December, I plugged that box into a new second FTTP line at home. It gave me working internet on the first try, and the CLI session before it showed clearly how many bugs still need fixing before release.

*This article was drafted with Gemini. The hardware testing, experience and conclusions are mine. Gemini helped sanitise the configuration, collect the upstream patch references, draw the diagram and draft the text.*

## Why test a home router

Ze started as a replacement for ExaBGP, but the first release is not limited to BGP. It also includes OSPF, IS-IS, PPPoE, nftables firewalling, the DHCP server, IKEv2 IPsec, L2TP and WireGuard. We have not implemented every part of every specification, so the [feature catalogue](../../features/) says how far each one goes, and most are still marked experimental.

My longer-term aim for Ze goes further than BGP. At Exa Networks, I want to replace our Faros customer-premises appliances with Ze. I am also interested to see whether Ze can serve as an L2TP Network Server (LNS).

Testing my home router configuration on bare metal checks that appliance goal directly. It also stresses the core that every BGP operator relies on. One home configuration exercises the appliance builder, disk installer, YANG engine, SSH server, CLI, web interface and `ze doctor` together on physical network cards and an NVMe drive. When a diff command breaks or `show doctor` prints bad advice on a read-only appliance, that bug affects BGP routers as much as a home gateway.

## Step 1: Getting the mini PC booted and reachable on my desk

On 3 and 4 December, I started with the box on my desk and no live internet line connected. The goal was simple: take my existing VyOS home router configuration, translate it into Ze, install it onto the mini PC and reach the router over SSH.

First, a quick picture of the hardware layout. The mini PC has four Ethernet ports, `eth0` through `eth3`. `eth0` faces the internet line and runs the PPPoE client (`pppoe0`). The other three ports (`eth1`, `eth2` and `eth3`) are grouped into a Linux software bridge called `br0`. That bridge makes the three LAN ports act like a small switch sharing one router IP address and one DHCP server. When I plug my laptop into any of those three LAN ports, my traffic talks to Ze on `br0`.

With the VyOS configuration translated into a single `ze.conf` file, we ran `ze config validate` before building anything. That checked nearly two hundred lines covering the four Ethernet ports, the `br0` bridge, IPv4 and IPv6 nftables firewalls, TCP MSS clamping and source NAT. The same file carried the DHCP server, the PPPoE client on `eth0`, NTP, DNS, Prometheus telemetry, PKI certificates, an IKEv2 IPsec management tunnel on a virtual tunnel interface (`vti0`), and WireGuard (`wg0`).

Next, Ze's appliance pipeline built a bootable UEFI installer ISO from one directory ([VM and gokrazy guide](../../guides/appliance/)). `ze appliance build` compiled Ze onto a read-only gokrazy root filesystem with a Linux 7.3 kernel. It also wrote my SSH authorized keys, TLS certificates and `ze.conf` into the persistent storage partition. `ze appliance iso` then wrapped that image into a 162 MB bootable ISO.

Installing onto the mini PC's NVMe drive worked without a hitch and took only a few minutes from a Ventoy USB stick. Because the AI had already bundled the operating system and my migrated configuration into one ISO, I plugged in the stick, selected the image, pressed Enter a few times and rebooted. On boot, Ze started straight into its own SSH server and web interface, with no Linux shell or host distribution underneath.

Getting the desk box reachable over `br0` needed two adjustments in `ze.conf`. Neither was a problem with the hardware or the installer.

The first adjustment came up on the very first boot. I plugged my laptop into a LAN port on `br0` and tried to ping and SSH to the router, and every packet timed out. The cause was a difference in IPsec defaults between VyOS and Ze. On Linux, when an IPsec tunnel is bound to a virtual tunnel interface (VTI), the tunnel only intercepts traffic routed into it, so normal LAN traffic keeps passing in the clear on VyOS. Ze takes a stricter default from [RFC 4301 Section 4.4.1](https://datatracker.ietf.org/doc/html/rfc4301#section-4.4.1): whenever `vpn ipsec` is configured, Ze installs a catch-all kernel drop rule for any packet that matches neither an IPsec rule nor an explicit bypass rule.

If you type that configuration in the CLI and run `commit`, Ze catches the mistake and refuses it. Because I booted the box directly from a static `ze.conf` file, Ze loaded the drop rule on startup (logging `doctor-ipsec-implicit-discard`) and silently dropped my laptop's packets on `br0`. Adding one line, `set vpn ipsec unmatched bypass`, told Ze to let non-IPsec traffic pass in the clear. Once we rebuilt the ISO with that line, ping and SSH to `br0` worked immediately. We still need to document that difference clearly for anyone migrating a VTI setup from VyOS.

The second adjustment was port numbering. Four identical Intel RJ45 ports give no visual clue which socket is `eth0` and which is `eth3`. I plugged a cable into each port in turn to read its hardware MAC address, then pinned all four ports in `ze.conf` with `set interface ethernet eth0 mac match ...`. From then on, `eth0` stayed the WAN port and `eth1` to `eth3` stayed on `br0` across every reboot.

## What happened when I logged in over SSH

Once SSH worked on 4 December, I sat down and used the CLI the way an operator uses a router. Ten minutes of routine commands turned up plenty of bugs and rough output.

- `show | compare` failed on pending configuration edits with `pending change address cannot be resolved`, so I could not review a diff before committing.
- `show doctor` printed a noisy table with missing `message` and `severity` columns, three identical `doctor-iface-down` rows without naming the ports, false alarms on the appliance layout (including `doctor-ssh-hostkey-missing` while I was logged in over SSH), and a fix line telling me to run `sudo ss -ltnp` on a read-only appliance that has neither `sudo` nor `ss`.
- `show host storage` first rendered a blank screen, then dumped eight empty Linux `loop0` to `loop7` devices (each taking four lines to say `SMART not supported`) and pushed the NVMe drive off the terminal. Trying `show host storage | raw` returned `unknown pipe filter: raw`.
- `show vpn ipsec status` reported `configured-peers: 0` while `pppoe0` was waiting for a link, making it look like the IPsec peer had been ignored.
- Pasting multi-line WireGuard and PKI blocks over live SSH (`load terminal relative merge`) did not work cleanly, so I edited `ze.conf` on my laptop and rebuilt the ISO instead.

I stopped there. After trying those few commands and seeing how rough the output was, I did not go any further and decided we will have to review the CLI commands in depth in the coming weeks.

## Step 2: Plugging into a live FTTP line on 7 December

With the mini PC now carrying my full configuration, the next step was testing against a live internet connection. To develop and test on live lines without breaking my household network, I had a second FTTP line installed at home, alongside our test endpoints at the office. The installation went in on 7 December 2026, and I put the mini PC onto it the same day.

First, we rebuilt the ISO from current `main`. In the two days since our desk test, Ze's appliance builder gained mandatory image signing. On the build host, `ze appliance key generate` creates an ECDSA P-384 signing keypair. `ze appliance build` then bakes the public key into `/etc/ze/image-signing.pub` so the device can verify future over-the-network A/B updates, and signs the disk image.

We also changed one LAN setting before flashing the new ISO. My laptop stayed on Wi-Fi using `192.168.1.0/24` on my main home router. Keeping the same IP range on both Wi-Fi and USB-Ethernet made it hard to test and switch cleanly between the two routers, since a machine should not share the same subnet across two interfaces. Moving the mini PC's `br0` bridge and DHCP pool to `192.168.2.0/24` solved that cleanly.

I ran another quick Ventoy install onto the mini PC, plugged `eth0` into the new FTTP line and unplugged Wi-Fi. I was very happy to get working internet on the first try.

Two parts of the configuration were not tested live yet. WireGuard (`wg0` with two peers, preshared key, listen port, firewall and NAT rules) and Prometheus telemetry both passed YANG validation, and I have not tested either one live. Now that the second FTTP line is active on hardware, we can test software updates on the mini PC, validate security, and exercise WireGuard and Prometheus directly on the box. There is still plenty of work to do.

## When our testing catches bugs in other projects

Being blunt about Ze's unfinished CLI and known bugs is only half the picture. While we are still closing plenty of bugs of our own, the amount of testing behind Ze has also caught bugs in many of the third-party libraries we depend on, including one in the Go runtime itself.

- **Go runtime and standard library:** Crash-dump tests under `-race` hit a `SIGQUIT` hang and crash in the Go runtime, which we reported in [`golang/go#83101`](https://github.com/golang/go/issues/83101) with a proposed fix in [`golang/go#83102`](https://github.com/golang/go/pull/83102). We also carry a build-time diff in `crypto/tls` for RFC 5216 EAP-TLS session IDs ([patching the standard library](https://github.com/ze-software/ze/blob/main/docs/contributing/patching-the-standard-library.md)).
- **`vishvananda/netlink`:** IPsec dataplane tests turned up 13 patches for XFRM state, replay-window and address-family bugs, including three reported in [`vishvananda/netlink#1213`](https://github.com/vishvananda/netlink/issues/1213).
- **`openconfig/goyang`:** YANG RFC 7950 tests found five bugs, with fixes proposed in [`openconfig/goyang#317`](https://github.com/openconfig/goyang/pull/317) and [`openconfig/goyang#318`](https://github.com/openconfig/goyang/pull/318).
- **VPP and `go.fd.io/govpp`:** Alongside our own VPP features (PPPoE, IPsec and policer extensions), testing led to patches in both VPP ([`third_party/vpp-patches/`](https://github.com/ze-software/ze/tree/main/third_party/vpp-patches)) and `govpp` socket handling. <!-- doc-links: ignore (historical directory consolidated into third_party/vpp-patches-v26.06/) -->
- **Charm (`charm.land/ssh`), `insomniacslk/dhcp`, `runc` and `gokrazy`:** We carry fixes for SSH shutdown error handling in Charm, `runc` and `gokrazy`, and keep a regression guard for a short-packet panic we hit in `insomniacslk/dhcp` before upstream fixed it.
- **Interop peers and Linux kernel:** L2TP interop tests caught a concurrent map crash in `katalix/go-l2tp` ([`katalix/go-l2tp#11`](https://github.com/katalix/go-l2tp/pull/11)) and a reload issue in GoBGP, and our appliance kernel carries 22 patches under [`deploy/kernel/runtime/patches/`](https://github.com/ze-software/ze/tree/main/deploy/kernel/runtime/patches) for SRv6, MPLS, XFRM and PPP gaps found by our tests.

Every Go library change is kept as a version-stamped diff under [`internal/le/vendorpatch/patches/`](https://github.com/ze-software/ze/tree/main/internal/le/vendorpatch/patches) rather than a hidden fork. Once upstream ships a fix, we delete our patch.

## Strict on protocol rules, blind to first-use friction

At first glance, it looks strange that our tests catch bugs in `netlink`, `goyang`, `go-l2tp` and the Go runtime while basic CLI commands are hard to read or break on first login. The reason lies in how AI writes and reviews code.

When an RFC or a specification pins down exact rules, an AI can be very strict about formal correctness. That is why our sessions raise so many specifications for defects in existing code, and why our tests catch bugs in third-party libraries. At the same time, those models often miss inconsistent command syntax, awkward output or commands that break the pattern used elsewhere in the CLI. A human operator feels those mistakes on first use.

That contrast reflects a wider shift in how software developers will build software going forward. Up to now, programmers owned the code they wrote and babysat it line by line to keep it right. Once a codebase grows to millions of lines of code and tests written largely by AI, that model stops working. The engineer's job shifts to writing clear specifications for the intended behaviour, and making sure anything that can go wrong is pinned down by a test so regressions cannot creep back in.

Measured against that standard, Ze still has a long way to go. When I started the project, I thought a first version would take a month. Scope creep, design changes along the way and the complexity of building a network operating system turned it into a year-long project, and it is still not finished. Before release, we still have to tighten our specifications, clean up the inconsistent CLI commands, test software updates on hardware and validate security.

## The sanitised home router configuration

If you are curious, here is what we have done. The original `ze.conf` passed `ze config validate` and booted on the mini PC. The copy below is sanitised for publication and uses the current `when icmp-type` syntax. Replace the placeholders before validating it.

All secrets and private identifiers have been replaced. Passwords, WireGuard keys, PKI private keys and X.509 certificates use `<placeholder>` values, while the hostname and PPPoE login use example names. Public management prefixes, DNS resolvers and NTP servers use RFC 5737 documentation space (`192.0.2.0/24`, `198.51.100.0/24`, `203.0.113.0/24`), and the IPv6 management tunnel uses RFC 3849 (`2001:db8:400::/48`). The LAN, rescue and WireGuard ranges use RFC 1918 (`192.168.2.0/24`, `192.168.99.0/24`, `10.200.25.0/24`), and the hardware MAC addresses use RFC 7042 (`00:00:5e:00:53:xx`). SSH and WireGuard listen ports are set to `2222` and `51820`, and extra internal monitoring port rules from my VyOS firewall have been removed.

A few settings reflect my existing home setup rather than general recommendations. SSH (`2222`) and web (`8080`) ports are set in the appliance identity file (`appliance.json`), so `ze.conf` only enables those services. Under IPsec, `pfs disable` and `ike-group IKE-RW lifetime 0` match the remote management gateway. The `wan-mss` rule and `conntrack` modules came straight from the existing VyOS box. As noted above, WireGuard and Prometheus passed validation and were not tested live on this run. Things are still moving fast, so by the time you read this article this configuration is probably already out of date; the generated [configuration reference](../../reference/configuration/) always reflects the current tree.

```ze-home
comment head "Sanitised home router configuration validated and booted on an Intel-based mini PC."
comment head "Replace <placeholder> values, MAC addresses, and prefixes before use."
set firewall backend kernel
set firewall global-options all-ping enable
set firewall global-options broadcast-ping disable
set firewall global-options syn-cookies enable
set firewall global-options receive-redirects disable
set firewall global-options send-redirects enable
set firewall global-options source-validation disable
set firewall global-options log-martians disable
set firewall global-options ipv6-receive-redirects disable
set firewall global-options ipv6-src-route disable
set firewall table v4-input family ip
set firewall table v4-input chain input type filter
set firewall table v4-input chain input hook input
set firewall table v4-input chain input priority 0
set firewall table v4-input chain input policy drop
set firewall table v4-input chain input term rule-1 when source-address 198.51.100.0/24
set firewall table v4-input chain input term rule-1 then accept
set firewall table v4-input chain input term rule-2 when destination-port 67-68
set firewall table v4-input chain input term rule-2 when protocol udp
set firewall table v4-input chain input term rule-2 then accept
set firewall table v4-input chain input term rule-3 when source-address 192.168.2.0/24
set firewall table v4-input chain input term rule-3 then accept
set firewall table v4-input chain input term rule-6 when source-address 203.0.113.0/24
set firewall table v4-input chain input term rule-6 then accept
set firewall table v4-input chain input term rule-7 when source-address 192.0.2.0/24
set firewall table v4-input chain input term rule-7 then accept
set firewall table v4-input chain input term rule-8 when protocol esp
set firewall table v4-input chain input term rule-8 then accept
set firewall table v4-input chain input term rule-9 when source-address 192.168.99.0/24
set firewall table v4-input chain input term rule-9 then accept
set firewall table v4-input chain input term rule-12 when destination-port 51820
set firewall table v4-input chain input term rule-12 when protocol udp
set firewall table v4-input chain input term rule-12 then accept
set firewall table v4-input chain input term rule-13 when source-address 10.200.25.0/24
set firewall table v4-input chain input term rule-13 then accept
set firewall table v4-input chain input term rule-20 when protocol icmp
set firewall table v4-input chain input term rule-20 when icmp-type echo-request
set firewall table v4-input chain input term rule-20 then accept
set firewall table v4-input chain input term rule-25 when connection-state established,related
set firewall table v4-input chain input term rule-25 then accept
set firewall table v6-input family ip6
set firewall table v6-input chain input type filter
set firewall table v6-input chain input hook input
set firewall table v6-input chain input priority 0
set firewall table v6-input chain input policy drop
set firewall table v6-input chain input term rule-10 when protocol icmpv6
set firewall table v6-input chain input term rule-10 then accept
set firewall table v6-input chain input term rule-20 when source-address 2001:db8:400::1/128
set firewall table v6-input chain input term rule-20 when destination-port 2222
set firewall table v6-input chain input term rule-20 when protocol tcp
set firewall table v6-input chain input term rule-20 then accept
set firewall table v6-input chain input term rule-30 when source-address 2001:db8:400::1/128
set firewall table v6-input chain input term rule-30 when destination-port 19999
set firewall table v6-input chain input term rule-30 when protocol tcp
set firewall table v6-input chain input term rule-30 then accept
set firewall table v6-input chain input term rule-90 when connection-state established,related
set firewall table v6-input chain input term rule-90 then accept
set firewall table v6-input chain input term default-action then drop
set firewall table v6-input chain input term default-action then counter
set firewall table v6-input chain input term default-action then log prefix "[ipv6-input-default-D]"
set firewall table wan-mss family ip
set firewall table wan-mss chain mss type filter
set firewall table wan-mss chain mss hook forward
set firewall table wan-mss chain mss priority -150
set firewall table wan-mss chain mss policy accept
set firewall table wan-mss chain mss term rule-5 when protocol tcp
set firewall table wan-mss chain mss term rule-5 when input-interface br0
set firewall table wan-mss chain mss term rule-5 when tcp-flags syn
set firewall table wan-mss chain mss term rule-5 then tcp-mss 1400
set firewall table nat-source family ip
set firewall table nat-source chain postrouting type nat
set firewall table nat-source chain postrouting hook postrouting
set firewall table nat-source chain postrouting priority 100
set firewall table nat-source chain postrouting policy accept
set firewall table nat-source chain postrouting term rule-5 when source-address 192.168.2.0/24
set firewall table nat-source chain postrouting term rule-5 when output-interface pppoe0
set firewall table nat-source chain postrouting term rule-5 then masquerade
set firewall table nat-source chain postrouting term rule-10 when source-address 10.200.25.0/24
set firewall table nat-source chain postrouting term rule-10 when output-interface pppoe0
set firewall table nat-source chain postrouting term rule-10 then masquerade
set firewall table nat-source chain postrouting term rule-15 when source-address 10.200.25.0/24
set firewall table nat-source chain postrouting term rule-15 when output-interface br0
set firewall table nat-source chain postrouting term rule-15 then masquerade
set system log level info
set environment ntp enabled enable
set environment ntp server ntp0 address 192.0.2.123
set environment ntp server ntp0 source-address auto
set environment ssh enabled enable
set environment web enabled enable
set interface backend kernel
set interface ethernet eth0 mac match 00:00:5e:00:53:01
set interface ethernet eth0 offload gro enable
set interface ethernet eth0 offload gso enable
set interface ethernet eth0 offload sg enable
set interface ethernet eth0 offload tso enable
set interface ethernet eth1 mac match 00:00:5e:00:53:02
set interface ethernet eth1 offload gro enable
set interface ethernet eth1 offload gso enable
set interface ethernet eth1 offload sg enable
set interface ethernet eth1 offload tso enable
set interface ethernet eth2 mac match 00:00:5e:00:53:03
set interface ethernet eth2 offload gro enable
set interface ethernet eth2 offload gso enable
set interface ethernet eth2 offload sg enable
set interface ethernet eth2 offload tso enable
set interface ethernet eth3 mac match 00:00:5e:00:53:04
set interface ethernet eth3 offload gro enable
set interface ethernet eth3 offload gso enable
set interface ethernet eth3 offload sg enable
set interface ethernet eth3 offload tso enable
set interface bridge br0 member [ eth1 eth2 eth3 ]
set interface bridge br0 unit 0 ipv4 address [ 192.168.2.1/24 192.168.99.1/24 ]
set interface wireguard wg0 listen-port 51820
set interface wireguard wg0 private-key <wireguard-private-key>
set interface wireguard wg0 peer laptop-1 public-key <laptop-public-key>
set interface wireguard wg0 peer laptop-1 preshared-key <laptop-preshared-key>
set interface wireguard wg0 peer laptop-1 allowed-ips [ 10.200.25.10/32 ]
set interface wireguard wg0 peer phone-1 public-key <phone-public-key>
set interface wireguard wg0 peer phone-1 allowed-ips [ 10.200.25.11/32 ]
set interface wireguard wg0 unit 0 ipv4 address [ 10.200.25.1/24 ]
set interface xfrm vti0 if-id 1
set interface xfrm vti0 unit 0 ipv6 address [ 2001:db8:400::2/112 ]
set interface pppoe-client pppoe0 source-interface eth0
set interface pppoe-client pppoe0 authentication username subscriber@dsl.example.net
set interface pppoe-client pppoe0 authentication password <pppoe-password>
set interface pppoe-client pppoe0 no-default-route
set interface pppoe-client pppoe0 mtu 1492
set vpn ipsec interface pppoe0
set vpn ipsec unmatched bypass
set vpn ipsec esp-group ESP-RW lifetime 86400
set vpn ipsec esp-group ESP-RW pfs disable
set vpn ipsec esp-group ESP-RW proposal 10 encryption aes128gcm
set vpn ipsec ike-group IKE-RW key-exchange ikev2
set vpn ipsec ike-group IKE-RW lifetime 0
set vpn ipsec ike-group IKE-RW close-action start
set vpn ipsec ike-group IKE-RW dead-peer-detection action restart
set vpn ipsec ike-group IKE-RW dead-peer-detection interval 10
set vpn ipsec ike-group IKE-RW dead-peer-detection timeout 30
set vpn ipsec ike-group IKE-RW proposal 10 encryption aes128gcm
set vpn ipsec ike-group IKE-RW proposal 10 hash sha256
set vpn ipsec ike-group IKE-RW proposal 10 dh-group 14
set vpn ipsec site-to-site peer management-bridge ike-group IKE-RW
set vpn ipsec site-to-site peer management-bridge esp-group ESP-RW
set vpn ipsec site-to-site peer management-bridge connection-type initiate
set vpn ipsec site-to-site peer management-bridge local-address auto
set vpn ipsec site-to-site peer management-bridge remote-address vpn-gw.example.net
set vpn ipsec site-to-site peer management-bridge traffic-selector 1 local prefix 0.0.0.0/0
set vpn ipsec site-to-site peer management-bridge traffic-selector 1 remote prefix 0.0.0.0/0
set vpn ipsec site-to-site peer management-bridge traffic-selector 2 local prefix ::/0
set vpn ipsec site-to-site peer management-bridge traffic-selector 2 remote prefix ::/0
set vpn ipsec site-to-site peer management-bridge authentication mode x509
set vpn ipsec site-to-site peer management-bridge authentication local-id CPE-0001
set vpn ipsec site-to-site peer management-bridge authentication remote-id vpn-gw.example.net
set vpn ipsec site-to-site peer management-bridge authentication ca-certificate mgmt-ca
set vpn ipsec site-to-site peer management-bridge authentication certificate CPE-0001
set vpn ipsec site-to-site peer management-bridge vti bind vti0
set pki ca mgmt-ca certificate <ca-certificate-der-base64>
set pki certificate CPE-0001 certificate <device-certificate-der-base64>
set pki certificate CPE-0001 private-key <device-private-key>
set service dhcp-server enabled enable
set service dhcp-server listen-interface br0
set service dhcp-server shared-network LAN subnet 192.168.2.0/24 range 0 start 192.168.2.10
set service dhcp-server shared-network LAN subnet 192.168.2.0/24 range 0 stop 192.168.2.209
set service dhcp-server shared-network LAN subnet 192.168.2.0/24 lease-time 86400
set service dhcp-server shared-network LAN subnet 192.168.2.0/24 default-router 192.168.2.1
set service dhcp-server shared-network LAN subnet 192.168.2.0/24 server-identifier 192.168.2.1
set service dhcp-server shared-network LAN subnet 192.168.2.0/24 dns-server [ 192.0.2.10 192.0.2.11 ]
set service dhcp-server shared-network LAN subnet 192.168.2.0/24 static-mapping nas mac-address 00:00:5e:00:53:10
set service dhcp-server shared-network LAN subnet 192.168.2.0/24 static-mapping nas ip-address 192.168.2.210
set static table default route 0.0.0.0/0 distance 230
set static table default route 0.0.0.0/0 next interface pppoe0
set system host home-router
set system name-server 192.0.2.10 source-address auto
set system name-server 192.0.2.11 source-address auto
set system conntrack module [ ftp h323 pptp sip tftp ]
set system commit-revisions 200
set telemetry prometheus enabled enable
set telemetry prometheus server main ip 2001:db8:400::2
set telemetry prometheus server main port 19999
set telemetry prometheus netdata enabled enable
```

If you have a spare x86 box and want to try a similar run, the [appliance guide](../../guides/appliance/) walks through building an ISO, and the [release roadmap](../../project/roadmap/) tracks the open work ahead of the first release. You can open an issue on GitHub or find me on Discord with anything that breaks on your own hardware.

*Originally written: 7 December 2026. The history of this article is available in the [project's Git repository](https://github.com/ze-software/ze/commits/main/website/blog/posts/testing-ze-on-my-home-router.md).*
