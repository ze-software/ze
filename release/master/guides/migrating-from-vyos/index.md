# Migrating a Home CPE from VyOS

This page is the procedure a model (Claude Opus 5.5) follows to convert a VyOS
home-CPE configuration to Ze, and the page a person reads to review the result.
No converter program exists. The model reads a redacted VyOS configuration,
writes a Ze configuration with placeholders for the secrets, and writes a
conversion record that maps every VyOS line. The owner fills the secrets on the
router.

The page covers the constructs a home CPE on a PPPoE FTTP line uses: WAN, LAN,
firewall, NAT, DHCPv4, DNS forwarding, WireGuard, an IKEv2 tunnel, VRRP
interoperability notes, and system services. Other VyOS features (BGP, OSPF,
...) are not mapped. A line that this page does not map goes to the record as
dropped, with the reason "not mapped by the guide", and a reviewer decides what
to do with it.

## Where the VyOS side was read

Ze's YANG proves that a Ze form is accepted. It does not prove that the form
does what the VyOS construct did. So the VyOS side of a row is read in VyOS's
own source, not inferred from its CLI. The rows were read in vyos-1x, branch
`rolling`, `git describe` `vyos/1.5dev0-5530-g611550d23` (commit of
2026-09-01). The MSS and conntrack rows were first read at
`vyos/1.5dev0-5851-gdb29bdc89`, and the files below did not change for them. The PPPoE
`holdoff` and keepalive rows were read at `rolling` commit `d6902e6423ec`
(2026-11-07), with pppd's `pppd/lcp.c` `LcpSendEchoRequest` from
`ppp-project/ppp` `master` for the echo count. The `pd` `address` row read Debian
`wide-dhcpv6` `debian/20080615-23`, the version vyos-build packages:
`cftoken.l` reads a number in decimal, and its patch 0007 adds the `ifid` option.
The router-advert row's `AdvDefaultLifetime` default is radvd's documented
default; radvd's source was not read.

| vyos-1x file | Read for |
|--------------|----------|
| `python/vyos/firewall.py` `parse_rule` | `protocol all`, `state`, groups, `inbound-interface` and `outbound-interface` |
| `python/vyos/template.py` `nft_default_rule` | `default-action`, `default-log` |
| `data/templates/firewall/nftables-defines.j2` | groups become nft sets with `flags interval` |
| `python/vyos/ifconfig/interface.py` `set_tcp_ipv4_mss`, `set_tcp_ipv6_mss`; `data/vyos-firewall-init.conf` chain `VYOS_TCP_MSS` | `adjust-mss` |
| `src/conf_mode/system_conntrack.py` `module_map`; `data/templates/conntrack/nftables-helpers.j2` | `system conntrack modules` |
| `data/templates/ssh/sshd_config.j2` | `service ssh listen-address` |
| `src/conf_mode/system_login.py` | `encrypted-password` |
| `src/conf_mode/interfaces_pppoe.py`; `data/templates/pppoe/peer.j2` | `no-default-route`; `holdoff` and the fixed `lcp-echo-interval` and `lcp-echo-failure` |
| `interface-definitions/interfaces_pppoe.xml.in` | `holdoff` range and default |
| `python/vyos/utils/strip_config.py`; `src/helpers/strip-private.py` | redaction |
| `data/templates/dhcp-client/ipv6.j2` `id-assoc pd`; `interface-definitions/include/interface/dhcpv6-options.xml.i` | `dhcpv6-options pd <i> interface` `sla-id` and `address` |
| `data/templates/router-advert/radvd.conf.j2`; `interface-definitions/service_router-advert.xml.in` | `service router-advert interface <i> prefix ::/64`, its lifetimes and `default-lifetime`; `name-server` (the RDNSS block) |
| `src/conf_mode/service_dns_forwarding.py` `apply` | `service dns forwarding name-server`, `system` and `dhcp <if>`: the name-server tags and their order |
| `src/etc/ppp/ip-up.d/98-vyos-pppoe-setup-nameservers` | the PPPoE peer DNS stored under the `dhcp-<if>` tag |
| `python/vyos/kea.py` (`name_server` to `domain-name-servers`) | `service dhcp-server ... option name-server` |

A row whose VyOS producer is not in this table carries the class `not read`.
Its Ze form is verified against the YANG, but nobody has compared the behavior
at both producers yet.

## How the model is fed

1. The owner prints the VyOS configuration in `set` form:
   `show configuration commands` in VyOS operational mode.
2. The owner replaces every value on a secret path (the table below) with a
   placeholder, on the VyOS router or on their own machine. The model never
   sees a password, a private key, a PSK or an API key.
3. The model gets this page and the redacted file, and nothing else.

Do not use VyOS's own redaction for step 2. The `| strip-private` pipe runs
`src/helpers/strip-private.py`, which by default also replaces IP addresses,
MAC addresses, user names, host names and DHCP names, so its output can not be
converted. `show configuration --strip-private` runs
`python/vyos/utils/strip_config.py`, whose `__secret_paths` list does not hold
`interfaces pppoe ... authentication password` or
`interfaces wireguard ... peer ... preshared-key`, so those reach the model. It
also replaces the PKI certificates and the SSH public keys, which are public and
which the conversion needs.

### Secret paths

| VyOS path | Placeholder | Ze leaf the model writes it into |
|-----------|-------------|----------------------------------|
| `interfaces pppoe <n> authentication password` | `<<SECRET:pppoe-<n>-password>>` | `interface pppoe-client <n> authentication password` |
| `interfaces wireguard <n> private-key` | `<<SECRET:wg-<n>-private-key>>` | `interface wireguard <n> private-key` |
| `interfaces wireguard <n> peer <p> preshared-key` | `<<SECRET:wg-<n>-<p>-psk>>` | `interface wireguard <n> peer <p> preshared-key` |
| `pki certificate <n> private key` | `<<SECRET:pki-<n>-key>>` | `pki certificate <n> private-key` |
| `pki ca <n> private key` | `<<SECRET:pki-ca-<n>-key>>` | none: a Ze `pki ca` entry holds no private key, so the line is dropped |
| `system login user <n> authentication encrypted-password` | `<<SECRET:user-<n>-password>>` | `system authentication user <n> plaintext-password` |
| `vpn ipsec authentication psk <n> secret` | `<<SECRET:psk-<n>>>` | `vpn ipsec site-to-site peer <p> authentication pre-shared-secret` |
| `service https api keys id <n> key` | `<<SECRET:api-<n>-key>>` | none: the line is dropped (see the dropped list) |

<!-- source: internal/component/iface/yang/ze-iface-conf.yang -- pppoe-client authentication password, wireguard private-key, peer preshared-key -->
<!-- source: internal/component/pki/yang/ze-pki-conf.yang -- certificate private-key -->
<!-- source: internal/component/authz/yang/ze-authz-conf.yang -- user plaintext-password -->
<!-- source: internal/component/ike/ipsec/yang/ze-ipsec-conf.yang -- peer authentication pre-shared-secret -->

The placeholder form is `<<SECRET:<name>>>`, where the name says which secret
it is. The model copies each placeholder unchanged into the Ze leaf. It never
invents a value for a secret, and it never writes a placeholder anywhere else.

A VyOS password hash is sha512-crypt, and Ze's `password` leaf takes only a
bcrypt hash. The model therefore writes the user's placeholder into
`plaintext-password`. On the router, the owner types the password there, and
the commit hashes it with bcrypt into `password` and removes the plaintext
leaf.
<!-- source: internal/component/authz/yang/ze-authz-conf.yang -- password ze:bcrypt, plaintext-password ze:ephemeral -->

A placeholder is a valid string in most leaves (`plaintext-password`, the PPPoE
`password`, a PSK), so the schema does not catch one left unfilled. Before Ze
loads the file on the router, `grep -n '<<SECRET:' <file>` must print nothing.

## The mapping

Ze's tree has a different shape from VyOS's, so the guide maps by construct,
not by line. Each row gives the Ze form, the rewrite the conversion makes, and
the class of the rewrite.

| Class | Meaning |
|-------|---------|
| equivalent | the Ze form does what the VyOS producer does, read at both producers |
| conditional | equivalent only while a stated condition holds; the row names the condition |
| behavior change | the Ze form differs in a way the operator sees; the row says what the operator loses or must do |
| not read | the Ze form is checked against the YANG, but the VyOS producer was not read |

### Interfaces and routes

| VyOS construct | Ze form | Rewrite or note | Class |
|----------------|---------|-----------------|-------|
| `interfaces ethernet <n> hw-id <mac>` | `interface ethernet <n> mac match <mac>` | Ze never renames the kernel device: `mac match` maps the name `<n>` to the device that holds the MAC, and the device keeps its kernel name. A firewall, NAT or MSS rule that names `<n>` matches that device only while the kernel name is `<n>` (see "Interface names in firewall rules") | conditional |
| `interfaces ethernet <n> offload gro\|gso\|tso` | `interface ethernet <n> offload gro\|gso\|tso true` | each VyOS presence leaf becomes a boolean set to `true`; an absent leaf keeps the OS default | not read |
| `interfaces bridge <n> member interface <m>` | `interface bridge <n> member [ <m> ]` | | not read |
| `interfaces bonding <n> member interface <m>`, `mode`, `hash-policy`, `lacp-rate` | `interface bond <n>` with `member [ <m> ]`, `mode`, `hash-policy`, and `lacp { rate <slow\|fast>; }` | Ze supports `802.3ad` (default), `active-backup`, `balance-xor`, `broadcast`, and `balance-rr` on the Linux kernel backend. Set `primary`, `primary-reselect`, `fail-over-mac`, `min-links`, `miimon`, `up-delay`, `down-delay`, and `lacp { mode; system-priority; select }` directly under `interface bond <n>`. Kernel runtime QEMU tests and VPP bond support remain pending | not read |
| `interfaces <kind> <n> address <a>` | `unit 0 ipv4 address [ <a> ]` or `unit 0 ipv6 address [ <a> ]` under the same interface | one leaf-list per family | not read |
| `interfaces pppoe <n> source-interface`, `authentication username`, `authentication password`, `mtu` | `interface pppoe-client <n>` with `source-interface`, `authentication username`, `authentication password` (placeholder), `mtu` | keep the VyOS name: Ze creates the kernel device under the configured name | not read |
| `interfaces pppoe <n> no-default-route` | `interface pppoe-client <n> no-default-route` | | equivalent |
| `interfaces pppoe <n> default-route-distance <d>` | `interface pppoe-client <n> route-priority <d>` | | not read |
| `interfaces pppoe <n> holdoff <h>` | `interface pppoe-client <n> reconnect` with `delay-min <h>` and `delay-max <h>` | VyOS hands `holdoff` to pppd, which waits that fixed time before it redials; equal bounds give Ze the same fixed wait instead of its doubling one. VyOS defaults `holdoff` to 30, so a config without the leaf still waits 30 s: write `delay-min 30` and `delay-max 30` to keep that, or leave both out for Ze's 1 to 60 s doubling. VyOS takes 0 to 86400 and Ze 1 to 3600, so `holdoff 0` becomes 1 and a value above 3600 becomes 3600 | behavior change |
| none: VyOS has no keepalive leaf; its pppd template fixes `lcp-echo-interval 20` and `lcp-echo-failure 3` | `interface pppoe-client <n> keepalive` with `interval 20` and `failures 3` | pppd's manual page has it presume the peer dead when 3 requests get no valid reply, and `failures 3` counts the same number. Ze ends the session one interval after the third unanswered request, so a silent peer is dropped about 80 s after its last reply. Leaving both out gives Ze's default of 10 s and 3, about 40 s after the last reply | equivalent |
| `interfaces pppoe <n> no-peer-dns` | an explicit `dns-source` on every consumer, each with `source received` and a `received-interface` that names the other learning interfaces and leaves `<n>` out: `system dns-source` for the router's own lookups, and the same leaf-list in each consumer's `dns-source` | Ze still asks for DNS servers in IPCP and records them, but no list the conversion writes selects `<n>`'s record, which is what VyOS's unstored peer DNS gives. Writing the list on every consumer matters: a consumer left on its built-in default takes every received record, `<n>`'s included | equivalent |
| `interfaces pppoe <n> ipv6 address autoconf`, `dhcpv6-options pd <i> length <l>` | `interface pppoe-client <n> ipv6` with `enabled true`, `autoconf true`, `accept-ra 2`, `forwarding true`, `dhcpv6 enabled true` and `dhcpv6 pd length <l>` | Ze negotiates IPv6CP beside IPCP and runs the DHCPv6 client on the session device; `accept-ra 2` keeps the Router Advertisement default route while the box forwards. The delegated prefix is published as a lease on `<n>`, and a LAN unit numbers itself from it with the next row | not read |
| `interfaces pppoe <n> dhcpv6-options pd <i> interface <lan> sla-id <s>`, `address <a>` | `interface ethernet <lan> unit 0 ipv6 delegated-prefix <n>` with `subnet-id <s>` and `interface-identifier ::<a, written in hex>` | VyOS hands `address` to dhcp6c as `ifid`, which reads it as a decimal number, so `address 10` is the host part `::a`. `address 0` has no Ze form: Ze refuses the all-zero host part, so pick another. Without `address`, VyOS forms an EUI-64 host part and Ze uses `::1`. Without `sla-id`, VyOS numbers each LAN interface by its position in the `pd`'s interface list (0, 1, 2), counting those that set their own `sla-id`, and Ze needs that number written as `subnet-id`. Ze refuses a `subnet-id` the `pd length` cannot hold and two units sharing one. The address takes the lifetimes that remain of the delegation and goes when the lease ends. No interop run has yet shown a LAN host taking an address from it, so check on the router that the LAN device holds the /64 (`ip -6 addr show <dev>`, where `<dev>` is `<lan>` unless the LAN came from a `hw-id` row: see "Interface names in firewall rules") | behavior change |
| `service router-advert interface <lan> prefix ::/64` on a LAN numbered from the delegated prefix | `interface ethernet <lan> unit 0 ipv6` with `forwarding true` and `router-advertisement enabled true` | no `prefix` entry is written: Ze adds the unit's delegated /64 on its own. Three differences the LAN hosts see. VyOS advertises the prefix with configured lifetimes (by default valid 2592000, preferred 14400, `DecrementLifetimes off`), and Ze bounds both by what remains of the delegation. Ze always adds a Route Information option for the whole delegated prefix, and VyOS sends none unless `route` is configured. Ze sends Router Lifetime 0 while no WAN holds a default route or the unit has no live prefix, and VyOS's radvd template writes no condition on it: `AdvDefaultLifetime` when `default-lifetime` is set, radvd's own default otherwise. The same interop condition as the `sla-id` row holds | behavior change |
| `service router-advert interface <lan> name-server <a>` | `interface ethernet <lan> unit 0 ipv6 router-advertisement rdnss server <a>` | radvd's template writes the `name-server` entries in one RDNSS option; the unit's built-in `dns-source` list advertises a set `rdnss server` first | equivalent |
| `service router-advert interface <lan>` with no `name-server` | `interface ethernet <lan> unit 0 ipv6 router-advertisement rdnss dns-source source configured` | radvd's template writes no RDNSS block without `name-server`. A Ze unit with no `rdnss server` and no written list advertises the IPv6 resolvers Ze learned; the written list keeps the option out, as VyOS does. Leave the list off to pass the learned resolvers on | equivalent |
| `protocols static route <p> interface <n> distance <d>` | `static table default route <p>` with `distance <d>` and `next interface <n>` | a route through a `pppoe-client` waits for the session instead of failing | not read |
| `protocols static route <p> next-hop <a>` | `static table default route <p> next hop <a>` | | not read |
| `interfaces wireguard <n> port`, `private-key` | `interface wireguard <n> listen-port`, `private-key` (placeholder) | | not read |
| `interfaces wireguard <n> peer <p> public-key`, `preshared-key`, `allowed-ips`, `persistent-keepalive` | `interface wireguard <n> peer <p>` with the same four leaves | `preshared-key` is a placeholder; `allowed-ips` is a bracket list accepting canonical prefixes, bare hosts, `@<name>` references to `policy address-group`, or lone `none` (host bits on a prefix and duplicate prefixes across peers of one interface are refused) | not read |
| `interfaces vti <n> address <a>` | `interface xfrm <n>` with `if-id <id>` and `unit 0` addresses | choose any `if-id` from 1 up, unique per xfrm interface | not read |

<!-- source: internal/component/iface/yang/ze-iface-conf.yang -- ethernet mac match, offload, bridge member, list bond, unit ipv4/ipv6 address, unit ipv6 delegated-prefix, unit ipv6 router-advertisement, pppoe-client, pppoe-client keepalive and reconnect, pppoe-client ipv6, grouping ipv6-host, wireguard, xfrm if-id -->
<!-- source: internal/component/iface/register.go -- reconcileDHCP -->
<!-- source: internal/component/iface/delegated_consumer.go -- applyDelegatedAddresses, installDelegatedAddress -->
<!-- source: internal/component/iface/ra_dns_source.go -- raRDNSSDefault -->
<!-- source: internal/component/iface/config_ra.go -- raParseRDNSS -->
<!-- source: internal/core/ndp/ra.go -- RALen -->
<!-- source: internal/plugins/iface/ra/advertiser.go -- delegatedPrefixInfo, withRoute, routerLifetime -->
<!-- source: internal/component/l2tp/pppoeclient/network_phase.go -- keepaliveLoop -->
<!-- source: internal/component/l2tp/pppoeclient/session.go -- negotiateIPCP -->
<!-- source: internal/plugins/static/yang/ze-static-conf.yang -- table route distance, next hop, next interface -->
<!-- source: internal/component/config/system/resolv.go -- RegisterResolverOrigin -->

### Firewall and NAT

| VyOS construct | Ze form | Rewrite or note | Class |
|----------------|---------|-----------------|-------|
| `firewall ipv4 input filter` | `firewall table <t> family ip`, `chain input type filter hook input priority 0` | one table per VyOS family; `ipv6` becomes `family ip6` | equivalent |
| `firewall ipv4 forward filter`, `output filter` | the same, with `hook forward` or `hook output` | | equivalent |
| `rule <N>` | `term rule-<N>`, written in rule-number order | the term list is ordered by the user, and the order is the evaluation order | equivalent |
| `rule <N> action accept\|drop\|reject` | `then accept`, `then drop`, `then reject` | | equivalent |
| `protocol ipv6-icmp` | `protocol icmpv6` | | equivalent |
| `protocol all` | no `protocol` match | VyOS writes no match for `all` | equivalent |
| `protocol tcp_udp` (in firewall or NAT rules) | two terms, one with `protocol tcp` and one with `protocol udp` | applies to both filter chains and NAT chains (`snat`, `dnat`, `masquerade`, `redirect`) | equivalent |
| `source address <host-ip>` or `destination address <host-ip>` (bare host IP without prefix length) | `source-address <host-ip>/32` (IPv4) or `<host-ip>/128` (IPv6) | Ze accepts a bare host address on input and stores and presents it back as `/32` or `/128`; host bits on an explicit CIDR prefix such as `10.10.10.1/30` are still refused | equivalent |
| `state established`, `state related` | `connection-state established,related` | one comma list | equivalent |
| `inbound-interface name <i>`, `outbound-interface name <i>` | `input-interface <i>`, `output-interface <i>` | the rule follows the card of the interface, whatever Linux calls it | equivalent |
| `firewall group interface-group <g> interface <i>` | `policy interface-group <g> interface [ <i> ... ]`; the term writes `input-interface @<g>` or `output-interface @<g>` | defined once under `policy` and shared across tables; follows the card of each interface, as a literal match does | equivalent |
| `firewall ipv6 ... rule <N> hop-limit eq <M>` | `hop-limit <M>` in the term's `when` block (`ip6` or `inet` table) | exact IPv6 hop-limit match (`0..255`), kernel backend only | not read |
| `default-action accept\|drop` | chain `policy accept\|drop` | | equivalent |
| `default-action reject` | a final term `then reject`, chain `policy drop` | Ze's `policy` is accept or drop only | equivalent |
| `default-log` | the final term of the chain carries `counter`, `log prefix "[<family>-<chain>-default-<A>]"` and the verdict of `default-action` (`drop`, `accept` or `reject`) in one `then` block | VyOS writes this rule itself; `<A>` is the first letter of the action in upper case. The prefix differs: for the IPv4 input filter, VyOS writes `[ipv4-INP-filter-default-D]`, so change a log parser that matches the VyOS prefix. `log` does not decide the packet, so a term holding only `counter` and `log` lets it through to the chain policy, which never rejects | behavior change |
| `firewall group address-group <g> address <a>` | `policy address-group <g> cidr [ <a> ... ]`; the term writes `@<g>` | defined once under `policy` and shared across tables; bare hosts normalize to `/32` or `/128`, and one group may hold both IPv4 and IPv6 | equivalent |
| `address-group` holding a range `<a>-<b>` | one entry per host or minimal covering canonical CIDRs in `policy address-group <g> cidr [ ... ]` | `cidr` accepts bare host addresses and canonical prefixes | equivalent |
| `firewall group network-group <g> network <p>` | `policy address-group <g> cidr [ <p> ... ]`; the term writes `@<g>` | defined once under `policy`; the firewall builds per-table interval sets automatically (`pg4_<g>`, `pg6_<g>`), coalesces overlapping prefixes in the kernel, and warns once per group in `ze doctor` (`doctor-firewall-set-overlap`) with the exact `delete policy address-group <g> cidr ...` repair. Keep prefixes canonical (no host bits) | equivalent |
| `firewall group remote-group <g> url <u>` | `policy address-group <g> url <u>`, `source-address <ip \| auto>`; the term writes `@<g>` | fetched by the `address-group` plugin over HTTP or HTTPS with explicit `source-address` (`<ip \| auto>`), `ETag`/`Last-Modified` conditional requests, 64 MiB decompressed body cap, and 500,000 raw prefixes per family bound; configure `refresh-interval` and `retry-interval` per group or under `system address-group`; firewall terms follow refreshes without a commit | not read |
| `firewall group domain-group <g> address <d>` | `policy address-group <g> dns [ <d> ... ]`; the term writes `@<g>` | resolved through Ze's hub DNS resolver per name and family on each answer TTL (bounded by `ttl-floor`, default `60` s, ceiling 24 h, up to 64 addresses per name/family); stored across restarts; inspect with `show policy address-group <g>` | not read |
| `firewall ... rule <N> source geoip country-code <cc>` / `destination geoip country-code <cc>` (with optional `inverse-match`) | `policy address-group <g> country [ <CC> ... ]` (with `invert yes` for `inverse-match`), and the term writes `source-address @<g>` or `destination-address @<g>` | Ze reads the five free RIR delegated-extended statistics files (registration holder country, not a DB-IP or MaxMind physical geolocation database) and refreshes them under `system address-group country-refresh-interval` (default `86400` s). Ze contacts no unconfigured registry: all five registries (`ripencc`, `arin`, `apnic`, `afrinic`, `lacnic`) must be configured explicitly under `system rir delegation-source` with `url` + `source-address` or a local `file` (tab completion on `url` suggests the five published registry HTTPS URLs). Country codes must be uppercase assigned ISO 3166-1 alpha-2 codes (`GB` instead of `UK`, while `EU`, `AP`, and `UK` are refused in config). `invert yes` complements each represented family at the nftables interval level | behavior change |
| `firewall group port-group <g> port <x>` | `policy port-group <g> port [ <x> ... ]`; the term writes `source-port @<g>` or `destination-port @<g>` | defined once under `policy`; each entry is one decimal port (`1..65535`) or an inclusive range (`8000-8080`), and the firewall builds `pgp_<g>` automatically (adding `flags interval` when any entry is a range) | equivalent |
| `firewall global-options all-ping`, `broadcast-ping`, `syn-cookies`, `receive-redirects`, `send-redirects`, `source-validation`, `log-martians`, `ipv6-receive-redirects`, `ipv6-src-route` | the same leaf under `firewall global-options` | | not read |
| `firewall global-options ip-src-route disable` | `sysctl setting net.ipv4.conf.all.accept_source_route value 0` | Ze has no IPv4 source-route leaf | not read |
| `nat source rule <N> outbound-interface name <i>`, `source address <p>`, `translation address masquerade` | `table <t> family ip`, `chain postrouting type nat hook postrouting priority 100 policy accept`, `term rule-<N> when output-interface <i> source-address <p> then masquerade` | `output-interface <i>` matches an ethernet only while its kernel name is the configured name | not read |
| `nat destination rule <N> inbound-interface name <i>`, `protocol <p>`, `destination address <a>`, `destination port <d>`, `translation address <t>` (`port <tp>`) | `table <t> family ip`, `chain prerouting type nat hook prerouting priority -100 policy accept`, `term rule-<N> when input-interface <i> protocol <p> destination-address <a> destination-port <d> then dnat to <t>[:<tp>]` | `dnat to` takes `<addr>` or `<addr>:<port>` (or ranges); omit `:<tp>` when the destination port stays unchanged. For `protocol tcp_udp`, write two terms (one `protocol tcp`, one `protocol udp`). `input-interface <i>` matches an ethernet only while its kernel name is the configured name | not read |
| `interfaces <kind> <n> ip adjust-mss <N>` | a chain `type filter hook postrouting priority -300 policy accept` with `term when output-interface <n> protocol tcp then tcp-mss <N>` | Ze writes no MSS comparison and relies on the kernel, which skips a write that would raise the MSS, so both clamp and neither raises; postrouting keeps the router's own SYNs clamped. On an ethernet, `output-interface <n>` matches only while its kernel name is `<n>` | conditional |
| `ip adjust-mss clamp-mss-to-pmtu` | the same chain with `then tcp-mss-clamp-to-pmtu` | the same condition as `ip adjust-mss <N>` | conditional |
| `ipv6 adjust-mss ...` | the same in a `family ip6` table; one `family inet` table when the IPv4 and IPv6 values are the same | the same condition as `ip adjust-mss <N>` | conditional |
| `system conntrack modules ftp\|h323\|pptp\|sip\|tftp` | `system conntrack module <m>`, one line each | Ze builds these helpers into its kernel and assigns only the listed ones, on the same ports as VyOS's `module_map` | equivalent |
| `system conntrack modules rtsp` | none: dropped | VyOS ships a separate RTSP kernel module, and Ze has no RTSP helper | behavior change |
| `system conntrack modules nfs\|sqlnet` | none: dropped | no kernel module provides them and Ze has no user-space helper, so Ze refuses the names | behavior change |

<!-- source: internal/component/policy/yang/ze-policy-conf.yang -- list address-group, list port-group, list interface-group -->
<!-- source: internal/plugins/addressgroup/yang/ze-address-group-conf.yang -- country, url, dns, refresh-interval, retry-interval, ttl-floor, system address-group, system rir delegation-source file/verify-md5 -->
<!-- source: internal/component/firewall/yang/ze-firewall-conf.yang -- table family, chain type/hook/priority/policy, term, when-block, then-block, dnat, hop-limit, global-options -->
<!-- source: internal/plugins/firewall/nft/lower_linux.go -- lowerSet, lowerAddressIntervalElements, portRangeSetElements, lowerIfaceSetLookup, lowerIPv6HopLimitMatch -->
<!-- source: internal/component/firewall/model.go -- Set.Validate, Set.OverlappingIntervals -->
<!-- source: internal/component/firewall/doctor_overlap.go -- checkOverlappingIntervalSets -->
<!-- source: internal/component/firewall/register_doctor_codes.go -- codeDoctorFirewallSetOverlap -->
<!-- source: internal/component/firewall/policy_group.go -- ResolveAddressLeaf, ResolvePortMatch, ResolveInterfaceMatch -->
<!-- source: internal/component/sysctl/yang/ze-sysctl-conf.yang -- setting value -->
<!-- source: internal/component/config/system/yang/ze-system-conf.yang -- conntrack module -->

#### Interface names in firewall rules

The rows that write `input-interface`, `output-interface` or a `mac match`
are conditional because of a Ze defect. The NAT rows have the same condition
but keep the class `not read`, because their VyOS producer was not read.
Ze never renames a kernel device: a `mac match` or an `os-name` binds the
configured name to a device and leaves the device's kernel name as it is
([logical name resolution](https://github.com/ze-software/ze/blob/main/docs/architecture/iface/logical-name-resolution.md)).
The firewall writes the configured name into the nft rule unchanged, so a rule
that names `eth0` matches the device the kernel calls `eth0`, which is not the
device `mac match` chose when the two names differ. A filter, NAT or MSS rule
on such an ethernet then matches nothing, or matches another device. A
`pppoe-client` is not affected: Ze creates its kernel device under the
configured name. Check on the router that each converted ethernet name is also
its kernel name (`ip link show <n>`).
<!-- source: internal/plugins/firewall/nft/lower_linux.go -- lowerIfaceMatch -->

A firewall term can match TCP header flags with `tcp-flags` in its `when`
block, for example `tcp-flags syn;` or `tcp-flags syn,ack;`. An MSS clamp
needs no `tcp-flags` match: only a SYN carries the MSS option, and a packet
without the option is not changed.
<!-- source: internal/component/firewall/yang/ze-firewall-conf.yang -- leaf tcp-flags, tcp-mss, tcp-mss-clamp-to-pmtu -->

### Services and VPN

| VyOS construct | Ze form | Rewrite or note | Class |
|----------------|---------|-----------------|-------|
| `service dhcp-server listen-interface <i>` | `service dhcp-server enabled true`, `listen-interface <i>` | | not read |
| `service dhcp-server shared-network-name <s> subnet <p>` | `service dhcp-server shared-network <s> subnet <p>` | | not read |
| `subnet <p> range <r> start <a> stop <b>` | `subnet <p> range <r> start <a> stop <b>` | the range name is any string, so VyOS's number is kept | not read |
| `subnet <p> option default-router`, `option domain-name`, `lease` | `default-router`, `domain-name`, `lease-time` | | not read |
| `subnet <p> option name-server <a>` | `subnet <p> dns-server <a>` | VyOS's kea mapping sends option 6 from `name-server`; the subnet's built-in `dns-source` list sends a set `dns-server` first | equivalent |
| a subnet with no `option name-server` | `subnet <p> dns-source source configured` | VyOS's kea mapping sends no option 6 without `name-server`. A Ze subnet with no `dns-server` and no written list hands its clients the IPv4 resolvers Ze learned; the written list keeps option 6 out, as VyOS does. Leave the list off to pass the learned resolvers on | equivalent |
| `service dns forwarding listen-address <a>` | `service dns-resolver enabled true` and `service dns-resolver listener <name> { ip <a>; port 53; }` (one named listener per address) | Ze refuses wildcard addresses (`0.0.0.0` or `::`) on `dns-resolver listener` so the LAN resolver cannot become an open WAN resolver; bind each LAN or loopback address explicitly | not read |
| `service dns forwarding allow-from <p>` | `service dns-resolver allow-from [ <p> ... ]` (and optional `deny-from [ ... ]`) | `allow-from` and `deny-from` sit directly under `service dns-resolver`, not under `listener`; they accept hosts, canonical prefixes (no host bits), `@name` references to `policy address-group`, or lone `none`, and an enabled resolver requires at least one allowed address | not read |
| `service ssh` / `service https` / `interfaces wireguard <n>` client source restrictions | `allow-from [ ... ]` and `deny-from [ ... ]` directly under `environment ssh`, `environment web`, `environment api-server rest`/`grpc`, `environment gnmi`, `environment mcp`, `environment looking-glass`, `telemetry prometheus`, `bus hub`, `environment bmp`, `service image-server`, `service tftp-server`, `service as112`, `service geodns`, `environment l2tp`, `l2tp auth radius`, and `interface wireguard <n>` | Shared `policy:source-access` grouping across all 18 client-facing services; longest-prefix wins with deny resolving ties; named `policy address-group` entries (`@name`) are shared across services without duplicating firewall rules. See [Service source access lists](../source-access-lists/index.md) | not read |
| `service dns forwarding name-server <a>` (`port <p>`) | `service dns-resolver forward server <a>` (`port <p>`), `source-address <ip \| auto>` | the resolver's built-in `dns-source` list asks a set `forward server` first | equivalent |
| `service dns forwarding dhcp <if>` | `service dns-resolver forward dns-source source received`, `forward dns-source received-interface <if>` | VyOS asks the servers stored under the `dhcp-<if>` and `dhcpv6-<if>` tags, and its PPPoE `ip-up` script stores the IPCP servers under `dhcp-<if>`, so `<if>` may be the PPPoE interface. Several `dhcp` entries keep their order in `received-interface`. Beside `name-server`, write `source [ configured received ]` and `mode merge`: VyOS asks every tag's servers in tag order, its own static tag first | equivalent |
| `service dns forwarding system` | each `system name-server <a>` copied into `forward server`, and each `system name-server <if>` into `forward dns-source received-interface`, with the `source` and `mode` rule of the `dhcp <if>` row | the resolver's list has no class that reads the router's own selection, so the conversion copies the entries | equivalent |
| `subnet <p> static-mapping <m> mac <x> ip-address <a>` | `subnet <p> static-mapping <m> mac-address <x> ip-address <a>` | | not read |
| `subnet <p> option server-identifier <a>` | `subnet <p> server-identifier <a>` | the listen interface must hold `<a>`: while it does not, Ze answers nothing for the subnet and logs a warning | not read |
| `subnet <p> subnet-id <n>` | none: dropped | Ze keys a subnet by its prefix | not read |
| `pki ca <n> certificate <b64>` | `pki ca <n> certificate <b64>` | copy the body as it is: Ze takes base64 DER as well as PEM | not read |
| `pki certificate <n> certificate <b64>`, `private key` | `pki certificate <n> certificate <b64>`, `private-key` (placeholder) | | not read |
| a certificate with an Ed25519 or Ed448 key, used by IKE | the same entry | IKE signs with it under RFC 7427 and RFC 8420 when the peer announces the Identity hash, as strongSwan with its openssl plugin does (and for Ed25519 its curve25519 plugin); an Ed448 certificate must come from a CA that does not sign with Ed448; a peer that does not, or that sends no SIGNATURE_HASH_ALGORITHMS notify, needs an ECDSA or RSA certificate | not read |
| `vpn ipsec interface <i>` | `vpn ipsec interface <i>` | | not read |
| `vpn ipsec ike-group <g> key-exchange ikev2`, `proposal <N> encryption`, `hash`, `dh-group` | `vpn ipsec ike-group <g>` with the same leaves | `aes128gcm128` becomes `aes128gcm`, `aes256gcm128` becomes `aes256gcm` | not read |
| `vpn ipsec esp-group <g> proposal <N> encryption`, `pfs` | `vpn ipsec esp-group <g>` with `proposal <N> encryption`, `pfs enable\|disable` | the same encryption renames | not read |
| a peer with no ESP group | an explicit `esp-group` with `pfs disable` and the IKE group's encryption, named on the peer | Ze needs the peer's group named, and its `pfs` default is `enable` | not read |
| `site-to-site peer <p> remote-address <a>`, `ike-group`, `authentication remote-id` | `site-to-site peer <p>` with the same leaves | | not read |
| `site-to-site peer <p> local-address <a>` | `site-to-site peer <p> local-address auto` | With `vpn ipsec interface` set, `auto` sends from that interface's first IPv4 address and follows it when it changes (as after a PPPoE reconnect), waiting while the interface has none. Without `interface`, `auto` uses the route's source address at each attempt. A peer that keeps a literal `local-address` stays on that literal | behavior change |
| `site-to-site peer <p> authentication mode x509`, `x509 ca-certificate`, `x509 certificate` | `authentication mode x509`, `ca-certificate`, `certificate` directly under `authentication` | the `x509` container is deprecated in Ze | not read |
| `vpn ipsec site-to-site peer <p> tunnel <n> local prefix`, `remote prefix` | `vpn ipsec site-to-site peer <p> traffic-selector <n> local prefix`, `remote prefix` | when a policy-based tunnel sends all LAN IPv4 traffic (`remote prefix 0.0.0.0/0`), add `icmp-error-check false` on the peer and a `vpn ipsec policy <name> action bypass` entry for the LAN (`local prefix` and `remote prefix` set to the LAN, `order` before the peer's `policy-priority`) so the LAN and Ze still reach each other | not read |
| `site-to-site peer <p> vti bind <v>` | `vti bind <v>`, plus two `traffic-selector` entries, `0.0.0.0/0` to `0.0.0.0/0` and `::/0` to `::/0`, and `vpn ipsec unmatched bypass` | without the IPv6 selector a VTI over IPv4 carries IPv4 only. Without `unmatched bypass` Ze drops what no IPsec entry names, which VyOS passes, and today also the answers for the LAN ([known defect](../ipsec/index.md#route-based-tunnels-under-discard)) | not read |

<!-- source: internal/plugins/dhcpserver/yang/ze-dhcp-server-conf.yang -- shared-network, subnet, range, static-mapping, server-identifier -->
<!-- source: internal/plugins/dhcpserver/segment.go -- segment.serverID, segment.withheld -->
<!-- source: internal/plugins/dhcpserver/config.go -- subnetDNSDefault, parseSubnetSources -->
<!-- source: internal/plugins/dhcpserver/handler.go -- offerDNS -->
<!-- source: internal/plugins/dnsresolver/config.go -- forwardDefault, parseForwardSources -->
<!-- source: internal/plugins/dnsresolver/yang/ze-dns-resolver-conf.yang -- enabled, listener, allow-from, forward server, port -->
<!-- source: internal/component/policy/yang/ze-policy-conf.yang -- source-access, address-member -->
<!-- source: internal/core/dnssource/select.go -- List.Received -->
<!-- source: internal/component/pki/yang/ze-pki-conf.yang -- ca certificate, certificate private-key -->
<!-- source: internal/component/ike/engine/register_signature_eddsa.go -- chooseEd25519Signature -->
<!-- source: internal/component/ike/engine/register_signature_ed448.go -- chooseEd448Signature -->
<!-- source: internal/component/ike/engine/auth_legacy.go -- legacyKeyName -->
<!-- source: internal/component/ike/engine/dynamic_wan.go -- peerPlan, followAddress -->
<!-- source: internal/component/ike/ipsec/yang/ze-ipsec-conf.yang -- interface, esp-group pfs, ike-group, site-to-site peer, traffic-selector, vti bind -->

#### DNS forwarding structure

VyOS configures DNS forwarding under `service dns forwarding` with flat `listen-address` and `allow-from` leaves. Ze places the LAN resolver under `service dns-resolver`, requires `enabled true`, puts each listen IP inside a named `listener <name>` entry (with default `port 53`), and keeps `allow-from` directly under `service dns-resolver` rather than inside `listener`. Each `forward server` also needs a `source-address`, the address Ze sends queries from; `auto` lets the operating system choose it:

```ze
service {
    dns-resolver {
        enabled true
        listener lan {
            ip 192.0.2.1
            port 53
        }
        allow-from [ 192.0.2.0/24 ]
        forward {
            server 198.51.100.53 {
                source-address auto
            }
        }
    }
}
```

### High availability (VRRP)

| VyOS construct | Ze form | Rewrite or note | Class |
|----------------|---------|-----------------|-------|
| `high-availability vrrp group <g> interface <i>`, `vrid <id>`, `address <vip>`, `priority <p>` | `interface <kind> <i> unit 0 ipv4 vrrp group <g>` with `vrid <id>`, `virtual-address [ <vip> ]`, `priority <p>` | Ze nests VRRP under the interface unit's address family (`ipv4` or `ipv6`) rather than under a top-level `high-availability` block; see [VRRP](../vrrp/index.md) | not read |
| VyOS (`keepalived`) VRRPv3 over IPv4 | `interface <kind> <i> unit 0 ipv4 vrrp group <g> checksum rfc5798-compatible` | VyOS runs `keepalived`, which computes the IPv4 VRRPv3 checksum over the RFC 5798 IPv4 pseudo-header. Ze defaults to the RFC 9568 message-only form (`checksum rfc9568`), so two peers with different checksum modes discard each other's advertisements and both claim Active (split-brain). Set `checksum rfc5798-compatible` on Ze when peering with VyOS or keepalived; `ze doctor` (`doctor-vrrp-checksum-mismatch`) reports any runtime mismatch with the exact `set interface ... checksum ...` command | behavior change |
| IPv4 VRRP with no `global-parameters version`, or with version `2` | `version 2` on each IPv4 VRRP group | VyOS writes no version unless you set one, and `keepalived` then uses version 2 for IPv4. Ze defaults to version 3. If the versions differ, each router ignores the other's advertisements and both claim the virtual address. With `version 2`, `advertise-interval-milliseconds` must be a multiple of 1000, and `accept-mode` and `checksum rfc5798-compatible` are refused | behavior change |
| `global-parameters version 3`, or an IPv6 group | no `version` leaf | version 3 is Ze's default, and VyOS always uses it for IPv6. On an IPv4 group, set the checksum as in the VRRPv3 row above | behavior change |
| `track interface <if>` | `track interface` on the group | in VyOS a tracked interface that goes down takes the group out of the election (FAULT state). In Ze it lowers the advertised priority, so check that the lowered value is below the priority of the other router | behavior change |

<!-- source: internal/plugins/vrrp/yang/ze-vrrp-conf.yang -- group, vrid, virtual-address, priority, checksum -->
<!-- source: internal/plugins/vrrp/doctor.go -- codeVRRPChecksumMismatch, doctorChecksumMismatchFindings -->

### System

| VyOS construct | Ze form | Rewrite or note | Class |
|----------------|---------|-----------------|-------|
| `service ssh port <x>`, `listen-address 0.0.0.0` and `listen-address ::` | one `environment ssh server main ip :: port <x>`, `environment ssh enabled true` | `::` alone serves both families; Ze refuses `::` beside `0.0.0.0` on one port | behavior change |
| `service ssh listen-address <a>` (one address) | `environment ssh server main ip <a> port <x>` | | equivalent |
| `service ssh vrf <name>` | `environment ssh server <name> network-instance <name>` | Ze binds the `network-instance` per `server` entry rather than for the whole SSH service, so SSH can answer in both a named VRF and the default instance (for example a `local` entry on `127.0.0.1` so local `ze` shell commands still reach the daemon) | behavior change |
| `system login user <n> authentication encrypted-password` | `system authentication user <n> plaintext-password` (placeholder) | the hash is not carried: the owner types the password again and Ze stores it as bcrypt | behavior change |
| `system login user <n> authentication public-keys <k> key`, `type` | `system authentication user <n> public-keys <k> key`, `type` | a key name with `@` becomes a plain name such as `admin-laptop` | not read |
| `system host-name`, `domain-name`, `name-server` | `system host`, `domain`, `name-server <addr> { source-address <ip \| auto>; }` | Ze sets the kernel host name on the appliance build; no DNS server is built in, and tab completion on `system name-server` offers 40 known public DNS servers with comments | not read |
| `system name-server <if>` (the servers learned on `<if>`) | `system dns-source source received`, `system dns-source received-interface <if>` | several interface entries keep their VyOS order in `received-interface`; with a static `system name-server <a>` beside them write `source [ configured received ]` and `mode merge`, because VyOS merges both | equivalent |
<!-- source: internal/component/config/yang/coreyang/ze-types.yang -- grouping dns-source, received-interface -->
<!-- source: internal/core/dnssource/select.go -- List.Received, NewWrittenList -->
| `service ntp server <s>` | `environment ntp enabled true`, `server <name> address <s>`, `source-address <ip \| auto>` | No NTP server is built in; tab completion on `address` offers `pool.ntp.org` with a comment | not read |
| `system config-management commit-revisions <N>` | `system commit-revisions <N>` | | not read |
| `system config-management commit-archive location <name> <protocol> ...` (`location <url>` in releases before T6304) | `system archive <name> location <url>`, `source-address <ip \| auto>` | `file://` archives need no `source-address` | not read |
| `service https api keys ...` | `environment api-server grpc server <n>` with `ip` and `port`; `tls-cert` and `tls-key` beside it under `grpc` | REST scripts move to gRPC over TLS; the API key line is dropped | behavior change |
| `container name <n> ...` used for monitoring | `telemetry prometheus enabled true`, `server <n>`, `netdata enabled true` | Netdata-named metrics replace the container | behavior change |

<!-- source: internal/component/ssh/yang/ze-ssh-conf.yang -- environment ssh server, public-keys -->
<!-- source: internal/component/config/yang/coreyang/ze-types.yang -- grouping listener ip, network-instance -->
<!-- source: internal/component/authz/yang/ze-authz-conf.yang -- user password, plaintext-password -->
<!-- source: internal/component/config/system/yang/ze-system-conf.yang -- host, domain, name-server, commit-revisions, archive -->
<!-- source: internal/plugins/ntp/yang/ze-ntp-conf.yang -- server address -->
<!-- source: internal/component/api/grpc/yang/ze-grpc-conf.yang -- grpc server, grpc tls-cert, grpc tls-key -->
<!-- source: internal/component/telemetry/exporter/yang/ze-telemetry-conf.yang -- prometheus server, netdata enabled -->

## Dropped constructs

Each of these lines goes to the record as `dropped:` with the reason given.

| VyOS construct | Reason |
|----------------|--------|
| `system conntrack modules nfs`, `sqlnet` | no kernel module provides them, and Ze refuses the names |
| `system conntrack modules rtsp` | Ze has no RTSP helper |
| `service dhcp-server ... subnet-id` | Ze keys a subnet by its prefix |
| `pki ca <n> private key` | a Ze `pki ca` entry holds no private key |
| `service https ...` (REST API, its keys and its listener) | REST automation moves to gRPC over TLS |
| `container ...` (monitoring) | the Prometheus exporter with Netdata metrics replaces it |
| `system update-check ...` | on gokrazy, gokrazy manages the image updates |
| `policy prefix-list ...`, `policy route-map ...` that nothing references | unused BGP policy |
| a line under a feature this page does not map | not mapped by the guide |

<!-- source: internal/component/config/system/yang/ze-system-conf.yang -- conntrack module enum, update-check -->
<!-- source: internal/plugins/dhcpserver/yang/ze-dhcp-server-conf.yang -- subnet key prefix -->
<!-- source: internal/component/pki/yang/ze-pki-conf.yang -- list ca -->

## The conversion record

Beside the Ze configuration, the model writes a table with one row for every
line of the VyOS input, in input order. A reviewer reads it, and the lab's
`conversion` scenario checks it.

| Column | Content |
|--------|---------|
| `#` | the line number in the redacted VyOS file |
| `VyOS` | the line, as it is in the file |
| `Ze` | the Ze lines it became, as config paths, or `dropped: <reason>` |
| `Class` | the class of the mapping row the model used |
| `Note` | the rewrite the row names, if any |

Several VyOS lines can map to one Ze line, and one VyOS line can map to several
Ze lines. Every VyOS line has a row, so "every source line mapped or listed as
dropped" is checked by counting rows.

## The check

1. Substitute lab values for the placeholders. A placeholder is not a valid
   value in a leaf with a format (a bcrypt hash, a WireGuard key, a PEM key),
   so the check never runs on the file with placeholders.
2. Run `ze config validate <file>`. It runs the YANG checks and each plugin's
   in-process verifier, but not a plugin's live verifier.
3. Start Ze with the file, so the commit-time verifiers run as well.
4. Run the lab scenarios against it.
5. On the router, the owner fills the placeholders, types each user password
   into `plaintext-password`, and confirms that `grep '<<SECRET:'` prints
   nothing before Ze loads the file.

<!-- source: internal/component/config/cli/cmd_validate.go -- cmdValidate -->
<!-- source: internal/component/config/plugin_verify.go -- VerifyPluginConfigContent -->

## Interim rewrites

Two rewrites need a check on the router:

- A LAN numbered from the delegated prefix is not yet proven against a LAN
  host. Check its /64 on the router.
- A firewall, NAT or MSS rule names an ethernet by a name that must also be its
  kernel name.

## Worked example

All values are invented: RFC 5737 and RFC 3849 addresses, ULA prefixes and
`example.net` names. The certificate bodies are shortened here. The Ze side,
with lab values in place of the placeholders and full certificate bodies, is
`test/parse/vyos-guide-example.ci`, which runs `ze config validate` on it.

### VyOS input (redacted)

```text
set interfaces ethernet eth0 hw-id '02:00:5e:10:00:01'
set interfaces ethernet eth0 offload gro
set interfaces ethernet eth0 offload gso
set interfaces ethernet eth1 hw-id '02:00:5e:10:00:02'
set interfaces bridge br0 address '192.0.2.1/24'
set interfaces bridge br0 address 'fd00:db8:10::1/64'
set interfaces bridge br0 member interface eth1
set interfaces pppoe pppoe0 authentication password '<<SECRET:pppoe-pppoe0-password>>'
set interfaces pppoe pppoe0 authentication username 'subscriber@isp.example.net'
set interfaces pppoe pppoe0 ip adjust-mss 'clamp-mss-to-pmtu'
set interfaces pppoe pppoe0 ipv6 adjust-mss 'clamp-mss-to-pmtu'
set interfaces pppoe pppoe0 mtu '1492'
set interfaces pppoe pppoe0 no-default-route
set interfaces pppoe pppoe0 source-interface 'eth0'
set interfaces vti vti0 address '198.51.100.253/30'
set interfaces vti vti0 address 'fd00:db8:20::2/64'
set interfaces wireguard wg0 address '198.51.100.1/24'
set interfaces wireguard wg0 peer phone allowed-ips '198.51.100.2/32'
set interfaces wireguard wg0 peer phone persistent-keepalive '25'
set interfaces wireguard wg0 peer phone preshared-key '<<SECRET:wg-wg0-phone-psk>>'
set interfaces wireguard wg0 peer phone public-key 'ZXhhbXBsZS1waG9uZS13Zy1wdWJsaWMta2V5LWxhYjA='
set interfaces wireguard wg0 port '51820'
set interfaces wireguard wg0 private-key '<<SECRET:wg-wg0-private-key>>'
set protocols static route 0.0.0.0/0 interface pppoe0 distance '10'
set firewall global-options all-ping 'enable'
set firewall global-options ip-src-route 'disable'
set firewall global-options log-martians 'enable'
set firewall global-options syn-cookies 'enable'
set firewall group address-group ADMIN address '192.0.2.10'
set firewall group address-group ADMIN address '192.0.2.11'
set firewall group network-group TRUSTED network '192.0.2.0/24'
set firewall group network-group TRUSTED network '198.51.100.0/24'
set firewall group port-group MGMT port '22'
set firewall group port-group MGMT port '9273'
set firewall ipv4 input filter default-action 'drop'
set firewall ipv4 input filter default-log
set firewall ipv4 input filter rule 10 action 'accept'
set firewall ipv4 input filter rule 10 state 'established'
set firewall ipv4 input filter rule 10 state 'related'
set firewall ipv4 input filter rule 20 action 'accept'
set firewall ipv4 input filter rule 20 destination group port-group 'MGMT'
set firewall ipv4 input filter rule 20 protocol 'tcp'
set firewall ipv4 input filter rule 20 source group network-group 'TRUSTED'
set firewall ipv4 input filter rule 30 action 'accept'
set firewall ipv4 input filter rule 30 destination port '51820'
set firewall ipv4 input filter rule 30 protocol 'udp'
set firewall ipv4 input filter rule 40 action 'accept'
set firewall ipv4 input filter rule 40 protocol 'icmp'
set firewall ipv4 input filter rule 50 action 'accept'
set firewall ipv4 input filter rule 50 protocol 'all'
set firewall ipv4 input filter rule 50 source group address-group 'ADMIN'
set firewall ipv6 input filter default-action 'reject'
set firewall ipv6 input filter rule 10 action 'accept'
set firewall ipv6 input filter rule 10 state 'established'
set firewall ipv6 input filter rule 10 state 'related'
set firewall ipv6 input filter rule 20 action 'accept'
set firewall ipv6 input filter rule 20 protocol 'ipv6-icmp'
set nat source rule 100 outbound-interface name 'pppoe0'
set nat source rule 100 source address '192.0.2.0/24'
set nat source rule 100 translation address 'masquerade'
set service dhcp-server listen-interface 'br0'
set service dhcp-server shared-network-name LAN subnet 192.0.2.0/24 lease '86400'
set service dhcp-server shared-network-name LAN subnet 192.0.2.0/24 option default-router '192.0.2.1'
set service dhcp-server shared-network-name LAN subnet 192.0.2.0/24 option domain-name 'home.example.net'
set service dhcp-server shared-network-name LAN subnet 192.0.2.0/24 option name-server '192.0.2.1'
set service dhcp-server shared-network-name LAN subnet 192.0.2.0/24 range 0 start '192.0.2.100'
set service dhcp-server shared-network-name LAN subnet 192.0.2.0/24 range 0 stop '192.0.2.199'
set service dhcp-server shared-network-name LAN subnet 192.0.2.0/24 static-mapping printer ip-address '192.0.2.20'
set service dhcp-server shared-network-name LAN subnet 192.0.2.0/24 static-mapping printer mac '02:00:5e:10:00:20'
set service dhcp-server shared-network-name LAN subnet 192.0.2.0/24 subnet-id '1'
set pki ca HQ-CA certificate 'MIIBgDCCASWg...'
set pki certificate CPE certificate 'MIIBnjCCAUSg...'
set pki certificate CPE private key '<<SECRET:pki-CPE-key>>'
set vpn ipsec esp-group ESP-HQ proposal 1 encryption 'aes128gcm128'
set vpn ipsec ike-group IKE-HQ key-exchange 'ikev2'
set vpn ipsec ike-group IKE-HQ proposal 1 dh-group '19'
set vpn ipsec ike-group IKE-HQ proposal 1 encryption 'aes128gcm128'
set vpn ipsec ike-group IKE-HQ proposal 1 hash 'sha256'
set vpn ipsec interface 'pppoe0'
set vpn ipsec site-to-site peer hq authentication mode 'x509'
set vpn ipsec site-to-site peer hq authentication remote-id 'hq.example.net'
set vpn ipsec site-to-site peer hq authentication x509 ca-certificate 'HQ-CA'
set vpn ipsec site-to-site peer hq authentication x509 certificate 'CPE'
set vpn ipsec site-to-site peer hq ike-group 'IKE-HQ'
set vpn ipsec site-to-site peer hq local-address '203.0.113.2'
set vpn ipsec site-to-site peer hq remote-address 'hq.example.net'
set vpn ipsec site-to-site peer hq vti bind 'vti0'
set service ssh listen-address '0.0.0.0'
set service ssh listen-address '::'
set service ssh port '22'
set service ntp server time.example.net
set service https api keys id automation key '<<SECRET:api-automation-key>>'
set service https listen-address '127.0.0.1'
set container name netdata image 'docker.io/netdata/netdata:stable'
set system conntrack modules ftp
set system conntrack modules nfs
set system conntrack modules sip
set system config-management commit-revisions '100'
set system domain-name 'home.example.net'
set system host-name 'cpe'
set system login user admin authentication encrypted-password '<<SECRET:user-admin-password>>'
set system login user admin authentication public-keys admin@laptop key 'AAAAC3NzaC1lZDI1NTE5AAAAIGV4YW1wbGUtdnlvcy1ndWlkZS1zc2gta2V5LWxhYjA0'
set system login user admin authentication public-keys admin@laptop type 'ssh-ed25519'
set system name-server '192.0.2.53'
set system update-check auto-check
set policy prefix-list UNUSED rule 10 action 'permit'
set policy prefix-list UNUSED rule 10 prefix '0.0.0.0/0'
```

### Ze output

The Ze side is the configuration in `test/parse/vyos-guide-example.ci` with
these differences: each secret holds its placeholder, the user has
`plaintext-password "<<SECRET:user-admin-password>>"` in place of the bcrypt
`password`, and the gRPC `tls-cert` and `tls-key` paths name files the owner
installs. The Ze side keeps the VyOS names of the interfaces. The blocks below are an excerpt. They omit other rules of that file,
such as `eth0 { mac { match 02:00:5e:10:00:01; } }`, which carries the `hw-id`
line of `eth0`:

```ze-guide-migration
interface {
    ethernet eth0 { }
    pppoe-client pppoe0 {
        source-interface eth0
        mtu 1492
        no-default-route
        authentication {
            username subscriber@isp.example.net
            password "<<SECRET:pppoe-pppoe0-password>>"
        }
    }
}
static {
    table default {
        route 0.0.0.0/0 {
            distance 10
            next { interface pppoe0 { } }
        }
    }
}
policy {
    address-group ADMIN {
        cidr [ 192.0.2.10 192.0.2.11 ]
    }
    address-group TRUSTED {
        cidr [ 192.0.2.0/24 198.51.100.0/24 ]
    }
    port-group MGMT {
        port [ 22 9273 ]
    }
}
firewall {
    table v4-input {
        family ip
        chain input {
            type filter
            hook input
            priority 0
            policy drop
            term rule-10 {
                when { connection-state established,related; }
                then { accept; }
            }
            term rule-20 {
                when { protocol tcp; source-address @TRUSTED; destination-port @MGMT; }
                then { accept; }
            }
            term rule-30 {
                when { protocol udp; destination-port 51820; }
                then { accept; }
            }
            term rule-40 {
                when { protocol icmp; }
                then { accept; }
            }
            term rule-50 {
                when { source-address @ADMIN; }
                then { accept; }
            }
            term default-action {
                then {
                    counter
                    log { prefix "[ipv4-input-default-D]"; }
                    drop
                }
            }
        }
    }
    table v6-input {
        family ip6
        chain input {
            type filter
            hook input
            priority 0
            policy drop
            term rule-10 {
                when { connection-state established,related; }
                then { accept; }
            }
            term rule-20 {
                when { protocol icmpv6; }
                then { accept; }
            }
            term default-action {
                then { reject; }
            }
        }
    }
    table wan-mss {
        family inet
        chain mss {
            type filter
            hook postrouting
            priority -300
            policy accept
            term pppoe0-clamp {
                when { output-interface pppoe0; protocol tcp; }
                then { tcp-mss-clamp-to-pmtu; }
            }
        }
    }
}
vpn {
    ipsec {
        interface pppoe0
        esp-group ESP-HQ {
            pfs disable
            proposal 1 { encryption aes128gcm; }
        }
    }
}
system {
    authentication {
        user admin {
            plaintext-password "<<SECRET:user-admin-password>>"
        }
    }
}
```

<!-- source: internal/component/iface/yang/ze-iface-conf.yang -- pppoe-client, wireguard peer allowed-ips -->
<!-- source: internal/plugins/static/yang/ze-static-conf.yang -- route distance, next interface -->
<!-- source: internal/component/policy/yang/ze-policy-conf.yang -- address-group, port-group -->
<!-- source: internal/component/firewall/yang/ze-firewall-conf.yang -- tcp-mss-clamp-to-pmtu -->
<!-- source: internal/component/ike/ipsec/yang/ze-ipsec-conf.yang -- esp-group pfs -->
<!-- source: test/parse/vyos-guide-example.ci -- converted VyOS migration configuration example -->

### Conversion record (excerpt)

| # | VyOS | Ze | Class | Note |
|---|------|----|-------|------|
| 10 | `set interfaces pppoe pppoe0 ip adjust-mss 'clamp-mss-to-pmtu'` | `firewall table wan-mss family inet chain mss term pppoe0-clamp then tcp-mss-clamp-to-pmtu` | conditional | one inet table, because the IPv6 value is the same; the condition holds, because Ze creates a `pppoe-client` device under its configured name |
| 11 | `set interfaces pppoe pppoe0 ipv6 adjust-mss 'clamp-mss-to-pmtu'` | the same term as line 10 | conditional | the same condition as line 10 |
| 31 | `set firewall group network-group TRUSTED network '192.0.2.0/24'` | `policy address-group TRUSTED cidr [ 192.0.2.0/24 198.51.100.0/24 ]` | equivalent | rule 20 matches `source-address @TRUSTED` and `destination-port @MGMT` |
| 35 | `set firewall ipv4 input filter default-action 'drop'` | `firewall table v4-input chain input policy drop`; `term default-action then drop` | equivalent | |
| 36 | `set firewall ipv4 input filter default-log` | `firewall table v4-input chain input term default-action then { counter; log prefix "[ipv4-input-default-D]"; drop; }` | behavior change | the same term as line 35; VyOS writes the prefix `[ipv4-INP-filter-default-D]` |
| 50 | `set firewall ipv4 input filter rule 50 protocol 'all'` | none | equivalent | no `protocol` match |
| 52 | `set firewall ipv6 input filter default-action 'reject'` | `firewall table v6-input chain input policy drop`; `term default-action then reject` | equivalent | no `default-log`, so no `counter` or `log` |
| 70 | `set service dhcp-server shared-network-name LAN subnet 192.0.2.0/24 subnet-id '1'` | dropped: Ze keys a subnet by its prefix | not read | |
| 85 | `set vpn ipsec site-to-site peer hq local-address '203.0.113.2'` | `vpn ipsec site-to-site peer hq local-address auto` | behavior change | With `vpn ipsec interface pppoe0`, `local-address auto` sends from the interface's address and follows it after a reconnect |
| 87 | `set vpn ipsec site-to-site peer hq vti bind 'vti0'` | `vpn ipsec site-to-site peer hq vti bind vti0`; `traffic-selector 1`, `traffic-selector 2` | not read | both families on the VTI |
| 92 | `set service https api keys id automation key '<<SECRET:api-automation-key>>'` | dropped: REST automation moves to gRPC over TLS | behavior change | |
| 96 | `set system conntrack modules nfs` | dropped: no kernel module provides it | behavior change | |
| 105 | `set system update-check auto-check` | dropped: on gokrazy, gokrazy manages the image updates | behavior change | the router no longer checks for updates itself |
| 106 | `set policy prefix-list UNUSED rule 10 action 'permit'` | dropped: unused BGP policy | behavior change | nothing referenced it, so routing does not change; the list is no longer in the configuration |


## Feature overview

- [YANG Configuration](https://ze-software.net/release/master/features/#feature-yang-configuration) — Use one configuration model across the CLI, files and management APIs.


## Main guide

- [YANG Configuration guide](https://ze-software.net/release/master/guides/configuration-model/)


## Browse

- [All guides](https://ze-software.net/release/master/guides/)
