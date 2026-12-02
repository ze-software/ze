# Command Equivalents

654 live Ze commands. 49 have vendor CLI today. 101 have been reviewed for migration intent. Vendor commands are curated migration hints, not exhaustive vendor CLI catalogs.

## Commands with vendor CLI

These rows have at least one listed vendor command.

| Ze | Mode | Junos MX | IOS XR | SR OS | VyOS | Details |
| --- | --- | --- | --- | --- | --- | --- |
| `clear interface counters all` | Daemon | - | - | - | `clear interfaces ethernet <name> counters` | [details](clear-interface-counters-all/) |
| `clear interface name counters` | Daemon | - | - | - | `clear interfaces ethernet <name> counters` | [details](clear-interface-name-counters/) |
| `request commit` | Daemon | - | - | - | `commit` | [details](request-commit/) |
| `request halt` | Daemon | - | - | - | `poweroff` | [details](request-halt/) |
| `request peer refresh` | Daemon | `clear bgp neighbor <peer> soft-inbound` | `clear bgp ipv4 unicast <peer> soft in` | - | `reset bgp <peer> soft in` | [details](request-peer-refresh/) |
| `request peer teardown` | Daemon | `clear bgp neighbor <peer>` | `clear bgp ipv4 unicast <peer>` | - | `reset bgp <peer>` | [details](request-peer-teardown/) |
| `request reboot` | Daemon | - | - | - | `reboot` | [details](request-reboot/) |
| `request shutdown` | Daemon | - | - | - | `poweroff` | [details](request-shutdown/) |
| `resolve dns a` | Read-only | - | - | - | `show dns` | [details](resolve-dns-a/) |
| `resolve dns aaaa` | Read-only | - | - | - | `show dns` | [details](resolve-dns-aaaa/) |
| `resolve dns ptr` | Read-only | - | - | - | `show dns` | [details](resolve-dns-ptr/) |
| `resolve ping` | Read-only | - | - | `ping <target>` | `ping <target>` | [details](resolve-ping/) |
| `resolve traceroute` | Read-only | - | - | - | `traceroute <target>` | [details](resolve-traceroute/) |
| `show arp` | Read-only | - | - | - | `show arp` | [details](show-arp/) |
| `show bgp` | Read-only | `show bgp summary` | `show bgp ipv4 unicast summary`<br>`show bgp summary` | `show router bgp summary` | `show bgp ipv4 summary`<br>`show ip bgp summary` | [details](show-bgp/) |
| `show bgp peer rib` | Read-only | `show route advertising-protocol bgp <peer>`<br>`show route receive-protocol bgp <peer>` | - | - | - | [details](show-bgp-peer-rib/) |
| `show bgp rib best` | Read-only | `show route <prefix> protocol bgp`<br>`show route protocol bgp` | `show bgp ipv4 unicast`<br>`show bgp ipv4 unicast <prefix>` | - | `show ip bgp <prefix>` | [details](show-bgp-rib-best/) |
| `show bgp rpki` | Read-only | `show validation session` | `show bgp rpki server summary` | - | `show rpki cache-connection` | [details](show-bgp-rpki/) |
| `show bgp rpki aspa` | Read-only | `show validation session` | `show bgp rpki server summary` | - | `show rpki cache-connection` | [details](show-bgp-rpki-aspa/) |
| `show bgp rpki cache` | Read-only | `show validation session` | `show bgp rpki server summary` | - | `show rpki cache-connection` | [details](show-bgp-rpki-cache/) |
| `show bgp rpki roa` | Read-only | `show validation session` | `show bgp rpki server summary` | - | `show rpki cache-connection` | [details](show-bgp-rpki-roa/) |
| `show bgp rpki status` | Read-only | `show validation session` | `show bgp rpki server summary` | - | `show rpki cache-connection` | [details](show-bgp-rpki-status/) |
| `show bgp rpki summary` | Read-only | `show validation session` | `show bgp rpki server summary` | - | `show rpki cache-connection` | [details](show-bgp-rpki-summary/) |
| `show config diff` | read-only, offline | - | - | - | `compare`<br>`show configuration` | [details](show-config-diff/) |
| `show config dump` | read-only, offline | - | - | - | `compare`<br>`show configuration` | [details](show-config-dump/) |
| `show config fmt` | read-only, offline | - | - | - | `compare`<br>`show configuration` | [details](show-config-fmt/) |
| `show config history` | read-only, offline | - | - | - | `compare`<br>`show configuration` | [details](show-config-history/) |
| `show dns cache list` | Read-only | - | - | - | `show dns` | [details](show-dns-cache-list/) |
| `show dns cache record` | Read-only | - | - | - | `show dns` | [details](show-dns-cache-record/) |
| `show dns cache stats` | Read-only | - | - | - | `show dns` | [details](show-dns-cache-stats/) |
| `show dns lookup` | Read-only | - | - | - | `show dns` | [details](show-dns-lookup/) |
| `show errors` | Read-only | - | - | - | `show log` | [details](show-errors/) |
| `show interface brief` | Read-only | - | - | - | `show interfaces` | [details](show-interface-brief/) |
| `show interface name detail` | Read-only | - | - | - | `show interfaces <name>` | [details](show-interface-name-detail/) |
| `show log recent` | Read-only | - | - | - | `show log` | [details](show-log-recent/) |
| `show neighbor` | Read-only | - | - | - | `show ipv6 neighbors` | [details](show-neighbor/) |
| `show ping` | read-only, offline | - | - | `ping <target>` | `ping <target>` | [details](show-ping/) |
| `show route` | Read-only | `show route` | - | - | `show ip route` | [details](show-route/) |
| `show route lookup` | Read-only | `show route <prefix>` | - | - | `show ip route <prefix>` | [details](show-route-lookup/) |
| `show system cpu` | Read-only | - | - | - | `show hardware cpu`<br>`show system memory` | [details](show-system-cpu/) |
| `show system date` | Read-only | - | - | - | `show date`<br>`show ntp` | [details](show-system-date/) |
| `show system memory` | Read-only | - | - | - | `show hardware cpu`<br>`show system memory` | [details](show-system-memory/) |
| `show system ntp` | Read-only | - | - | - | `show date`<br>`show ntp` | [details](show-system-ntp/) |
| `show system ntp peers` | Read-only | - | - | - | `show date`<br>`show ntp` | [details](show-system-ntp-peers/) |
| `show system platform` | Read-only | - | - | - | `show hardware cpu`<br>`show system memory` | [details](show-system-platform/) |
| `show traceroute` | read-only, offline | - | - | - | `traceroute <target>` | [details](show-traceroute/) |
| `show uptime` | Read-only | - | - | - | `show system uptime` | [details](show-uptime/) |
| `show version` | read-only, offline | - | - | - | `show system uptime` | [details](show-version/) |
| `show warnings` | Read-only | - | - | - | `show log` | [details](show-warnings/) |

## Full live command catalog

Rows without vendor CLI remain visible so missing coverage is explicit.


### clear

| Ze | Mode | Junos MX | IOS XR | SR OS | VyOS | Details |
| --- | --- | --- | --- | --- | --- | --- |
| `clear bgp healthcheck` | Daemon | - | - | - | - | [details](clear-bgp-healthcheck/) |
| `clear bgp rib advertised` | Daemon | - | - | - | - | [details](clear-bgp-rib-advertised/) |
| `clear bgp rib in` | Daemon | - | - | - | - | [details](clear-bgp-rib-in/) |
| `clear bgp rib out` | Daemon | - | - | - | - | [details](clear-bgp-rib-out/) |
| `clear bgp rib out-excluding-owner` | Daemon | - | - | - | - | [details](clear-bgp-rib-out-excluding-owner/) |
| `clear container layer` | Daemon | - | - | - | - | [details](clear-container-layer/) |
| `clear container layer name` | Daemon | - | - | - | - | [details](clear-container-layer-name/) |
| `clear cymru cache address` | Daemon | - | - | - | - | [details](clear-cymru-cache-address/) |
| `clear cymru cache all` | Daemon | - | - | - | - | [details](clear-cymru-cache-all/) |
| `clear debug` | daemon, offline | - | - | - | - | [details](clear-debug/) |
| `clear dns cache all` | Daemon | - | - | - | - | [details](clear-dns-cache-all/) |
| `clear dns cache record` | Daemon | - | - | - | - | [details](clear-dns-cache-record/) |
| `clear dns cache stats` | Daemon | - | - | - | - | [details](clear-dns-cache-stats/) |
| `clear dns resolver cache all` | Daemon | - | - | - | - | [details](clear-dns-resolver-cache-all/) |
| `clear firewall domain-group` | Daemon | - | - | - | - | [details](clear-firewall-domain-group/) |
| `clear interface counters all` | Daemon | - | - | - | `clear interfaces ethernet <name> counters` | [details](clear-interface-counters-all/) |
| `clear interface name counters` | Daemon | - | - | - | `clear interfaces ethernet <name> counters` | [details](clear-interface-name-counters/) |
| `clear irr as-set` | Daemon | - | - | - | - | [details](clear-irr-as-set/) |
| `clear irr asn` | Daemon | - | - | - | - | [details](clear-irr-asn/) |
| `clear irr cache all` | Daemon | - | - | - | - | [details](clear-irr-cache-all/) |
| `clear irr cache as-set` | Daemon | - | - | - | - | [details](clear-irr-cache-as-set/) |
| `clear isis adjacency all` | Daemon | - | - | - | - | [details](clear-isis-adjacency-all/) |
| `clear isis counters` | Daemon | - | - | - | - | [details](clear-isis-counters/) |
| `clear l2tp session address` | Daemon | - | - | - | - | [details](clear-l2tp-session-address/) |
| `clear l2tp session all` | Daemon | - | - | - | - | [details](clear-l2tp-session-all/) |
| `clear l2tp session id` | Daemon | - | - | - | - | [details](clear-l2tp-session-id/) |
| `clear l2tp session user` | Daemon | - | - | - | - | [details](clear-l2tp-session-user/) |
| `clear l2tp tunnel all` | Daemon | - | - | - | - | [details](clear-l2tp-tunnel-all/) |
| `clear l2tp tunnel id` | Daemon | - | - | - | - | [details](clear-l2tp-tunnel-id/) |
| `clear ospf counters` | Daemon | - | - | - | - | [details](clear-ospf-counters/) |
| `clear ospf neighbor all` | Daemon | - | - | - | - | [details](clear-ospf-neighbor-all/) |
| `clear ospf process all` | Daemon | - | - | - | - | [details](clear-ospf-process-all/) |
| `clear peeringdb cache all` | Daemon | - | - | - | - | [details](clear-peeringdb-cache-all/) |
| `clear peeringdb cache asn` | Daemon | - | - | - | - | [details](clear-peeringdb-cache-asn/) |
| `clear vpn ipsec sa all` | Daemon | - | - | - | - | [details](clear-vpn-ipsec-sa-all/) |
| `clear vpn ipsec sa peer` | Daemon | - | - | - | - | [details](clear-vpn-ipsec-sa-peer/) |
| `clear vrrp statistics all` | Daemon | - | - | - | - | [details](clear-vrrp-statistics-all/) |

### create

| Ze | Mode | Junos MX | IOS XR | SR OS | VyOS | Details |
| --- | --- | --- | --- | --- | --- | --- |
| `create agent skill` | daemon, offline | - | - | - | - | [details](create-agent-skill/) |
| `create bgp peer` | Daemon | - | - | - | - | [details](create-bgp-peer/) |
| `create container image` | Daemon | - | - | - | - | [details](create-container-image/) |
| `create container image reference` | Daemon | - | - | - | - | [details](create-container-image-reference/) |
| `create interface address` | Daemon | - | - | - | - | [details](create-interface-address/) |
| `create interface bridge name` | Daemon | - | - | - | - | [details](create-interface-bridge-name/) |
| `create interface bridge name address` | Daemon | - | - | - | - | [details](create-interface-bridge-name-address/) |
| `create interface bridge name unit` | Daemon | - | - | - | - | [details](create-interface-bridge-name-unit/) |
| `create interface dummy name` | Daemon | - | - | - | - | [details](create-interface-dummy-name/) |
| `create interface dummy name address` | Daemon | - | - | - | - | [details](create-interface-dummy-name-address/) |
| `create interface dummy name unit` | Daemon | - | - | - | - | [details](create-interface-dummy-name-unit/) |
| `create interface unit` | Daemon | - | - | - | - | [details](create-interface-unit/) |
| `create interface veth name` | Daemon | - | - | - | - | [details](create-interface-veth-name/) |

### debug

| Ze | Mode | Junos MX | IOS XR | SR OS | VyOS | Details |
| --- | --- | --- | --- | --- | --- | --- |
| `debug ip ospf inject opaque` | Daemon | - | - | - | - | [details](debug-ip-ospf-inject-opaque/) |
| `debug ipv6 ospf inject lsa` | Daemon | - | - | - | - | [details](debug-ipv6-ospf-inject-lsa/) |
| `debug ospf inject disable` | Daemon | - | - | - | - | [details](debug-ospf-inject-disable/) |
| `debug ospf inject enable` | Daemon | - | - | - | - | [details](debug-ospf-inject-enable/) |

### delete

| Ze | Mode | Junos MX | IOS XR | SR OS | VyOS | Details |
| --- | --- | --- | --- | --- | --- | --- |
| `delete agent skill` | daemon, offline | - | - | - | - | [details](delete-agent-skill/) |
| `delete bgp peer` | Daemon | - | - | - | - | [details](delete-bgp-peer/) |
| `delete config artifact` | Daemon | - | - | - | - | [details](delete-config-artifact/) |
| `delete container image` | Daemon | - | - | - | - | [details](delete-container-image/) |
| `delete container image all` | Daemon | - | - | - | - | [details](delete-container-image-all/) |
| `delete container image digest` | Daemon | - | - | - | - | [details](delete-container-image-digest/) |
| `delete container volume` | Daemon | - | - | - | - | [details](delete-container-volume/) |
| `delete container volume name` | Daemon | - | - | - | - | [details](delete-container-volume-name/) |
| `delete data key` | Daemon | - | - | - | - | [details](delete-data-key/) |
| `delete debug module` | daemon, offline | - | - | - | - | [details](delete-debug-module/) |
| `delete debug profile name` | daemon, offline | - | - | - | - | [details](delete-debug-profile-name/) |
| `delete interface name` | Daemon | - | - | - | - | [details](delete-interface-name/) |
| `delete interface name address` | Daemon | - | - | - | - | [details](delete-interface-name-address/) |
| `delete interface name unit` | Daemon | - | - | - | - | [details](delete-interface-name-unit/) |

### doctor

| Ze | Mode | Junos MX | IOS XR | SR OS | VyOS | Details |
| --- | --- | --- | --- | --- | --- | --- |
| `doctor` | Offline | - | - | - | - | [details](doctor/) |

### help

| Ze | Mode | Junos MX | IOS XR | SR OS | VyOS | Details |
| --- | --- | --- | --- | --- | --- | --- |
| `help` | Read-only | - | - | - | - | [details](help/) |
| `help ai` | Offline | - | - | - | - | [details](help-ai/) |
| `help command` | Offline | - | - | - | - | [details](help-command/) |

### monitor

| Ze | Mode | Junos MX | IOS XR | SR OS | VyOS | Details |
| --- | --- | --- | --- | --- | --- | --- |
| `monitor bgp` | Read-only | - | - | - | - | [details](monitor-bgp/) |
| `monitor event` | Read-only | - | - | - | - | [details](monitor-event/) |
| `monitor interface rate` | Read-only | - | - | - | - | [details](monitor-interface-rate/) |
| `monitor ping` | read-only, offline | - | - | - | - | [details](monitor-ping/) |
| `monitor system netlink` | Read-only | - | - | - | - | [details](monitor-system-netlink/) |
| `monitor traceroute` | read-only, offline | - | - | - | - | [details](monitor-traceroute/) |
| `monitor traffic stat` | Read-only | - | - | - | - | [details](monitor-traffic-stat/) |
| `monitor vpn ipsec` | Read-only | - | - | - | - | [details](monitor-vpn-ipsec/) |

### plugin

| Ze | Mode | Junos MX | IOS XR | SR OS | VyOS | Details |
| --- | --- | --- | --- | --- | --- | --- |
| `plugin ack` | Read-only | - | - | - | - | [details](plugin-ack/) |
| `plugin command complete` | Read-only | - | - | - | - | [details](plugin-command-complete/) |
| `plugin command help` | Read-only | - | - | - | - | [details](plugin-command-help/) |
| `plugin command list` | Read-only | - | - | - | - | [details](plugin-command-list/) |
| `plugin encoding` | Read-only | - | - | - | - | [details](plugin-encoding/) |
| `plugin format` | Read-only | - | - | - | - | [details](plugin-format/) |
| `plugin help` | Read-only | - | - | - | - | [details](plugin-help/) |
| `plugin session bye` | Read-only | - | - | - | - | [details](plugin-session-bye/) |
| `plugin session ping` | Read-only | - | - | - | - | [details](plugin-session-ping/) |
| `plugin session ready` | Read-only | - | - | - | - | [details](plugin-session-ready/) |

### request

| Ze | Mode | Junos MX | IOS XR | SR OS | VyOS | Details |
| --- | --- | --- | --- | --- | --- | --- |
| `request as112 healthcheck` | Daemon | - | - | - | - | [details](request-as112-healthcheck/) |
| `request bgp adj-rib-in accept-routes` | Daemon | - | - | - | - | [details](request-bgp-adj-rib-in-accept-routes/) |
| `request bgp adj-rib-in batch-validate` | Daemon | - | - | - | - | [details](request-bgp-adj-rib-in-batch-validate/) |
| `request bgp adj-rib-in disable-validation` | Daemon | - | - | - | - | [details](request-bgp-adj-rib-in-disable-validation/) |
| `request bgp adj-rib-in enable-validation` | Daemon | - | - | - | - | [details](request-bgp-adj-rib-in-enable-validation/) |
| `request bgp adj-rib-in reject-routes` | Daemon | - | - | - | - | [details](request-bgp-adj-rib-in-reject-routes/) |
| `request bgp adj-rib-in replay` | Daemon | - | - | - | - | [details](request-bgp-adj-rib-in-replay/) |
| `request bgp adj-rib-in revalidate` | Daemon | - | - | - | - | [details](request-bgp-adj-rib-in-revalidate/) |
| `request bgp reset all` | Daemon | - | - | - | - | [details](request-bgp-reset-all/) |
| `request bgp reset external` | Daemon | - | - | - | - | [details](request-bgp-reset-external/) |
| `request bgp reset peer-group hard` | Daemon | - | - | - | - | [details](request-bgp-reset-peer-group-hard/) |
| `request bgp reset peer-group soft both` | Daemon | - | - | - | - | [details](request-bgp-reset-peer-group-soft-both/) |
| `request bgp reset peer-group soft in` | Daemon | - | - | - | - | [details](request-bgp-reset-peer-group-soft-in/) |
| `request bgp reset peer-group soft out` | Daemon | - | - | - | - | [details](request-bgp-reset-peer-group-soft-out/) |
| `request bgp rib attach-community` | Daemon | - | - | - | - | [details](request-bgp-rib-attach-community/) |
| `request bgp rib delete-with-community` | Daemon | - | - | - | - | [details](request-bgp-rib-delete-with-community/) |
| `request bgp rib fastpath` | Daemon | - | - | - | - | [details](request-bgp-rib-fastpath/) |
| `request bgp rib inject` | Daemon | - | - | - | - | [details](request-bgp-rib-inject/) |
| `request bgp rib mark-stale` | Daemon | - | - | - | - | [details](request-bgp-rib-mark-stale/) |
| `request bgp rib purge-stale` | Daemon | - | - | - | - | [details](request-bgp-rib-purge-stale/) |
| `request bgp rib release-routes` | Daemon | - | - | - | - | [details](request-bgp-rib-release-routes/) |
| `request bgp rib retain-routes` | Daemon | - | - | - | - | [details](request-bgp-rib-retain-routes/) |
| `request bgp rib withdraw` | Daemon | - | - | - | - | [details](request-bgp-rib-withdraw/) |
| `request bgp rib withdraw-protocol` | Daemon | - | - | - | - | [details](request-bgp-rib-withdraw-protocol/) |
| `request bgp rib withdraw-router` | Daemon | - | - | - | - | [details](request-bgp-rib-withdraw-router/) |
| `request bgp rpki validate` | Daemon | - | - | - | - | [details](request-bgp-rpki-validate/) |
| `request bgp watchdog announce` | Daemon | - | - | - | - | [details](request-bgp-watchdog-announce/) |
| `request bgp watchdog forget` | Daemon | - | - | - | - | [details](request-bgp-watchdog-forget/) |
| `request bgp watchdog give` | Daemon | - | - | - | - | [details](request-bgp-watchdog-give/) |
| `request bgp watchdog withdraw` | Daemon | - | - | - | - | [details](request-bgp-watchdog-withdraw/) |
| `request cache expire` | Daemon | - | - | - | - | [details](request-cache-expire/) |
| `request cache release` | Daemon | - | - | - | - | [details](request-cache-release/) |
| `request cache retain` | Daemon | - | - | - | - | [details](request-cache-retain/) |
| `request class-of-service cleanup` | Daemon | - | - | - | - | [details](request-class-of-service-cleanup/) |
| `request commit` | Daemon | - | - | - | `commit` | [details](request-commit/) |
| `request config archive` | Daemon | - | - | - | - | [details](request-config-archive/) |
| `request config artifact activate` | Daemon | - | - | - | - | [details](request-config-artifact-activate/) |
| `request config artifact bytes begin` | Daemon | - | - | - | - | [details](request-config-artifact-bytes-begin/) |
| `request config artifact deactivate` | Daemon | - | - | - | - | [details](request-config-artifact-deactivate/) |
| `request config artifact download begin` | Daemon | - | - | - | - | [details](request-config-artifact-download-begin/) |
| `request config artifact import` | Daemon | - | - | - | - | [details](request-config-artifact-import/) |
| `request config artifact key delete` | Daemon | - | - | - | - | [details](request-config-artifact-key-delete/) |
| `request config artifact key read` | Daemon | - | - | - | - | [details](request-config-artifact-key-read/) |
| `request config artifact key write` | Daemon | - | - | - | - | [details](request-config-artifact-key-write/) |
| `request config artifact repair` | Daemon | - | - | - | - | [details](request-config-artifact-repair/) |
| `request config artifact replace` | Daemon | - | - | - | - | [details](request-config-artifact-replace/) |
| `request config artifact restore config` | Daemon | - | - | - | - | [details](request-config-artifact-restore-config/) |
| `request config artifact restore full` | Daemon | - | - | - | - | [details](request-config-artifact-restore-full/) |
| `request config artifact review` | Daemon | - | - | - | - | [details](request-config-artifact-review/) |
| `request config artifact rollback` | Daemon | - | - | - | - | [details](request-config-artifact-rollback/) |
| `request config artifact save` | Daemon | - | - | - | - | [details](request-config-artifact-save/) |
| `request config artifact session activate` | Daemon | - | - | - | - | [details](request-config-artifact-session-activate/) |
| `request config artifact session changes` | Daemon | - | - | - | - | [details](request-config-artifact-session-changes/) |
| `request config artifact session commit` | Daemon | - | - | - | - | [details](request-config-artifact-session-commit/) |
| `request config artifact session deactivate` | Daemon | - | - | - | - | [details](request-config-artifact-session-deactivate/) |
| `request config artifact session delete` | Daemon | - | - | - | - | [details](request-config-artifact-session-delete/) |
| `request config artifact session diff` | Daemon | - | - | - | - | [details](request-config-artifact-session-diff/) |
| `request config artifact session discard` | Daemon | - | - | - | - | [details](request-config-artifact-session-discard/) |
| `request config artifact session history` | Daemon | - | - | - | - | [details](request-config-artifact-session-history/) |
| `request config artifact session merge` | Daemon | - | - | - | - | [details](request-config-artifact-session-merge/) |
| `request config artifact session replace` | Daemon | - | - | - | - | [details](request-config-artifact-session-replace/) |
| `request config artifact session resume` | Daemon | - | - | - | - | [details](request-config-artifact-session-resume/) |
| `request config artifact session save` | Daemon | - | - | - | - | [details](request-config-artifact-session-save/) |
| `request config artifact session set` | Daemon | - | - | - | - | [details](request-config-artifact-session-set/) |
| `request config artifact set` | Daemon | - | - | - | - | [details](request-config-artifact-set/) |
| `request config artifact source begin` | Daemon | - | - | - | - | [details](request-config-artifact-source-begin/) |
| `request config artifact system snapshot` | Daemon | - | - | - | - | [details](request-config-artifact-system-snapshot/) |
| `request config artifact text begin` | Daemon | - | - | - | - | [details](request-config-artifact-text-begin/) |
| `request config artifact upload abort` | Daemon | - | - | - | - | [details](request-config-artifact-upload-abort/) |
| `request config artifact upload append` | Daemon | - | - | - | - | [details](request-config-artifact-upload-append/) |
| `request config artifact upload begin` | Daemon | - | - | - | - | [details](request-config-artifact-upload-begin/) |
| `request config artifact upload finish` | Daemon | - | - | - | - | [details](request-config-artifact-upload-finish/) |
| `request config artifact validate` | Daemon | - | - | - | - | [details](request-config-artifact-validate/) |
| `request container restart` | Daemon | - | - | - | - | [details](request-container-restart/) |
| `request container restart name` | Daemon | - | - | - | - | [details](request-container-restart-name/) |
| `request data backup` | Daemon | - | - | - | - | [details](request-data-backup/) |
| `request data config rename` | Daemon | - | - | - | - | [details](request-data-config-rename/) |
| `request data config rollback` | Daemon | - | - | - | - | [details](request-data-config-rollback/) |
| `request data repair` | Daemon | - | - | - | - | [details](request-data-repair/) |
| `request data restore` | Daemon | - | - | - | - | [details](request-data-restore/) |
| `request fleet disable` | daemon, offline | - | - | - | - | [details](request-fleet-disable/) |
| `request fleet divergence name revert` | daemon, offline | - | - | - | - | [details](request-fleet-divergence-name-revert/) |
| `request fleet enable` | daemon, offline | - | - | - | - | [details](request-fleet-enable/) |
| `request halt` | Daemon | - | - | - | `poweroff` | [details](request-halt/) |
| `request interface down` | Daemon | - | - | - | - | [details](request-interface-down/) |
| `request interface mac` | Daemon | - | - | - | - | [details](request-interface-mac/) |
| `request interface migrate` | Daemon | - | - | - | - | [details](request-interface-migrate/) |
| `request interface mtu` | Daemon | - | - | - | - | [details](request-interface-mtu/) |
| `request interface up` | Daemon | - | - | - | - | [details](request-interface-up/) |
| `request l2tp outgoing-call remote called` | Daemon | - | - | - | - | [details](request-l2tp-outgoing-call-remote-called/) |
| `request log level` | Daemon | - | - | - | - | [details](request-log-level/) |
| `request mrt dump-rib` | Daemon | - | - | - | - | [details](request-mrt-dump-rib/) |
| `request ospf graceful-restart` | Daemon | - | - | - | - | [details](request-ospf-graceful-restart/) |
| `request peer borr` | Daemon | - | - | - | - | [details](request-peer-borr/) |
| `request peer clear soft` | Daemon | - | - | - | - | [details](request-peer-clear-soft/) |
| `request peer disable` | Daemon | - | - | - | - | [details](request-peer-disable/) |
| `request peer enable` | Daemon | - | - | - | - | [details](request-peer-enable/) |
| `request peer eorr` | Daemon | - | - | - | - | [details](request-peer-eorr/) |
| `request peer flush` | Daemon | - | - | - | - | [details](request-peer-flush/) |
| `request peer notify` | Daemon | - | - | - | - | [details](request-peer-notify/) |
| `request peer pause` | Daemon | - | - | - | - | [details](request-peer-pause/) |
| `request peer plugin session ready` | Daemon | - | - | - | - | [details](request-peer-plugin-session-ready/) |
| `request peer refresh` | Daemon | `clear bgp neighbor <peer> soft-inbound` | `clear bgp ipv4 unicast <peer> soft in` | - | `reset bgp <peer> soft in` | [details](request-peer-refresh/) |
| `request peer resume` | Daemon | - | - | - | - | [details](request-peer-resume/) |
| `request peer teardown` | Daemon | `clear bgp neighbor <peer>` | `clear bgp ipv4 unicast <peer>` | - | `reset bgp <peer>` | [details](request-peer-teardown/) |
| `request plugin conformance` | Daemon | - | - | - | - | [details](request-plugin-conformance/) |
| `request plugin restart` | Daemon | - | - | - | - | [details](request-plugin-restart/) |
| `request quiesce` | Daemon | - | - | - | - | [details](request-quiesce/) |
| `request reboot` | Daemon | - | - | - | `reboot` | [details](request-reboot/) |
| `request reload` | Daemon | - | - | - | - | [details](request-reload/) |
| `request restart` | Daemon | - | - | - | - | [details](request-restart/) |
| `request shutdown` | Daemon | - | - | - | `poweroff` | [details](request-shutdown/) |
| `request subscribe` | Daemon | - | - | - | - | [details](request-subscribe/) |
| `request support archive` | daemon, offline | - | - | - | - | [details](request-support-archive/) |
| `request system storage grow` | Daemon | - | - | - | - | [details](request-system-storage-grow/) |
| `request system trace snapshot` | Daemon | - | - | - | - | [details](request-system-trace-snapshot/) |
| `request unsubscribe` | Daemon | - | - | - | - | [details](request-unsubscribe/) |
| `request wireguard keypair` | daemon, offline | - | - | - | - | [details](request-wireguard-keypair/) |

### resolve

| Ze | Mode | Junos MX | IOS XR | SR OS | VyOS | Details |
| --- | --- | --- | --- | --- | --- | --- |
| `resolve cymru asn-name` | Read-only | - | - | - | - | [details](resolve-cymru-asn-name/) |
| `resolve dns a` | Read-only | - | - | - | `show dns` | [details](resolve-dns-a/) |
| `resolve dns aaaa` | Read-only | - | - | - | `show dns` | [details](resolve-dns-aaaa/) |
| `resolve dns ptr` | Read-only | - | - | - | `show dns` | [details](resolve-dns-ptr/) |
| `resolve dns txt` | Read-only | - | - | - | - | [details](resolve-dns-txt/) |
| `resolve irr expand` | Read-only | - | - | - | - | [details](resolve-irr-expand/) |
| `resolve irr prefix` | Read-only | - | - | - | - | [details](resolve-irr-prefix/) |
| `resolve peeringdb as-set` | Read-only | - | - | - | - | [details](resolve-peeringdb-as-set/) |
| `resolve peeringdb max-prefix` | Read-only | - | - | - | - | [details](resolve-peeringdb-max-prefix/) |
| `resolve ping` | Read-only | - | - | `ping <target>` | `ping <target>` | [details](resolve-ping/) |
| `resolve traceroute` | Read-only | - | - | - | `traceroute <target>` | [details](resolve-traceroute/) |

### send

| Ze | Mode | Junos MX | IOS XR | SR OS | VyOS | Details |
| --- | --- | --- | --- | --- | --- | --- |
| `send bgp blackhole` | Daemon | - | - | - | - | [details](send-bgp-blackhole/) |
| `send bgp cached` | Daemon | - | - | - | - | [details](send-bgp-cached/) |
| `send bgp flowspec` | Daemon | - | - | - | - | [details](send-bgp-flowspec/) |
| `send bgp raw` | Daemon | - | - | - | - | [details](send-bgp-raw/) |
| `send bgp unicast` | Daemon | - | - | - | - | [details](send-bgp-unicast/) |
| `send bgp update` | Daemon | - | - | - | - | [details](send-bgp-update/) |
| `send bgp withdraw all` | Daemon | - | - | - | - | [details](send-bgp-withdraw-all/) |
| `send bgp withdraw id` | Daemon | - | - | - | - | [details](send-bgp-withdraw-id/) |
| `send bgp withdraw tag` | Daemon | - | - | - | - | [details](send-bgp-withdraw-tag/) |

### set

| Ze | Mode | Junos MX | IOS XR | SR OS | VyOS | Details |
| --- | --- | --- | --- | --- | --- | --- |
| `set debug active name` | daemon, offline | - | - | - | - | [details](set-debug-active-name/) |
| `set debug module` | daemon, offline | - | - | - | - | [details](set-debug-module/) |
| `set debug profile name` | daemon, offline | - | - | - | - | [details](set-debug-profile-name/) |
| `set debug timeout` | daemon, offline | - | - | - | - | [details](set-debug-timeout/) |
| `set sysctl` | Daemon | - | - | - | - | [details](set-sysctl/) |
| `set system file-descriptors` | Daemon | - | - | - | - | [details](set-system-file-descriptors/) |

### show

| Ze | Mode | Junos MX | IOS XR | SR OS | VyOS | Details |
| --- | --- | --- | --- | --- | --- | --- |
| `show aaa accounting` | Read-only | - | - | - | - | [details](show-aaa-accounting/) |
| `show agent context` | read-only, offline | - | - | - | - | [details](show-agent-context/) |
| `show agent skill` | read-only, offline | - | - | - | - | [details](show-agent-skill/) |
| `show announcements` | Read-only | - | - | - | - | [details](show-announcements/) |
| `show anomaly detect` | Read-only | - | - | - | - | [details](show-anomaly-detect/) |
| `show anomaly observe` | Read-only | - | - | - | - | [details](show-anomaly-observe/) |
| `show anomaly shape` | Read-only | - | - | - | - | [details](show-anomaly-shape/) |
| `show arp` | Read-only | - | - | - | `show arp` | [details](show-arp/) |
| `show as112` | Read-only | - | - | - | - | [details](show-as112/) |
| `show audit` | Read-only | - | - | - | - | [details](show-audit/) |
| `show bfd profile` | Read-only | - | - | - | - | [details](show-bfd-profile/) |
| `show bfd profile name` | Read-only | - | - | - | - | [details](show-bfd-profile-name/) |
| `show bfd session address` | Read-only | - | - | - | - | [details](show-bfd-session-address/) |
| `show bfd sessions` | Read-only | - | - | - | - | [details](show-bfd-sessions/) |
| `show bgp` | Read-only | `show bgp summary` | `show bgp ipv4 unicast summary`<br>`show bgp summary` | `show router bgp summary` | `show bgp ipv4 summary`<br>`show ip bgp summary` | [details](show-bgp/) |
| `show bgp adj-rib-in` | Read-only | - | - | - | - | [details](show-bgp-adj-rib-in/) |
| `show bgp adj-rib-in pre-policy` | Read-only | - | - | - | - | [details](show-bgp-adj-rib-in-pre-policy/) |
| `show bgp adj-rib-in status` | Read-only | - | - | - | - | [details](show-bgp-adj-rib-in-status/) |
| `show bgp decode` | read-only, offline | - | - | - | - | [details](show-bgp-decode/) |
| `show bgp encode` | read-only, offline | - | - | - | - | [details](show-bgp-encode/) |
| `show bgp family` | Read-only | - | - | - | - | [details](show-bgp-family/) |
| `show bgp health` | Read-only | - | - | - | - | [details](show-bgp-health/) |
| `show bgp healthcheck` | Read-only | - | - | - | - | [details](show-bgp-healthcheck/) |
| `show bgp irr` | Read-only | - | - | - | - | [details](show-bgp-irr/) |
| `show bgp irr check` | Read-only | - | - | - | - | [details](show-bgp-irr-check/) |
| `show bgp irr prefix` | Read-only | - | - | - | - | [details](show-bgp-irr-prefix/) |
| `show bgp peer capabilities` | Read-only | - | - | - | - | [details](show-bgp-peer-capabilities/) |
| `show bgp peer detail` | Read-only | - | - | - | - | [details](show-bgp-peer-detail/) |
| `show bgp peer history` | Read-only | - | - | - | - | [details](show-bgp-peer-history/) |
| `show bgp peer list` | Read-only | - | - | - | - | [details](show-bgp-peer-list/) |
| `show bgp peer rib` | Read-only | `show route advertising-protocol bgp <peer>`<br>`show route receive-protocol bgp <peer>` | - | - | - | [details](show-bgp-peer-rib/) |
| `show bgp peer statistics` | Read-only | - | - | - | - | [details](show-bgp-peer-statistics/) |
| `show bgp reject-asn` | Read-only | - | - | - | - | [details](show-bgp-reject-asn/) |
| `show bgp reject-asn known transit-free` | Read-only | - | - | - | - | [details](show-bgp-reject-asn-known-transit-free/) |
| `show bgp reject-asn name` | Read-only | - | - | - | - | [details](show-bgp-reject-asn-name/) |
| `show bgp rib` | Read-only | - | - | - | - | [details](show-bgp-rib/) |
| `show bgp rib best` | Read-only | `show route <prefix> protocol bgp`<br>`show route protocol bgp` | `show bgp ipv4 unicast`<br>`show bgp ipv4 unicast <prefix>` | - | `show ip bgp <prefix>` | [details](show-bgp-rib-best/) |
| `show bgp rib best status` | Read-only | - | - | - | - | [details](show-bgp-rib-best-status/) |
| `show bgp rib commands` | Read-only | - | - | - | - | [details](show-bgp-rib-commands/) |
| `show bgp rib events` | Read-only | - | - | - | - | [details](show-bgp-rib-events/) |
| `show bgp rib help` | Read-only | - | - | - | - | [details](show-bgp-rib-help/) |
| `show bgp rib protocol` | Read-only | - | - | - | - | [details](show-bgp-rib-protocol/) |
| `show bgp rib rpf` | Read-only | - | - | - | - | [details](show-bgp-rib-rpf/) |
| `show bgp rib status` | Read-only | - | - | - | - | [details](show-bgp-rib-status/) |
| `show bgp rpki` | Read-only | `show validation session` | `show bgp rpki server summary` | - | `show rpki cache-connection` | [details](show-bgp-rpki/) |
| `show bgp rpki aspa` | Read-only | `show validation session` | `show bgp rpki server summary` | - | `show rpki cache-connection` | [details](show-bgp-rpki-aspa/) |
| `show bgp rpki cache` | Read-only | `show validation session` | `show bgp rpki server summary` | - | `show rpki cache-connection` | [details](show-bgp-rpki-cache/) |
| `show bgp rpki roa` | Read-only | `show validation session` | `show bgp rpki server summary` | - | `show rpki cache-connection` | [details](show-bgp-rpki-roa/) |
| `show bgp rpki status` | Read-only | `show validation session` | `show bgp rpki server summary` | - | `show rpki cache-connection` | [details](show-bgp-rpki-status/) |
| `show bgp rpki summary` | Read-only | `show validation session` | `show bgp rpki server summary` | - | `show rpki cache-connection` | [details](show-bgp-rpki-summary/) |
| `show bgp rs peers` | Read-only | - | - | - | - | [details](show-bgp-rs-peers/) |
| `show bgp rs status` | Read-only | - | - | - | - | [details](show-bgp-rs-status/) |
| `show bgp update-delay` | Read-only | - | - | - | - | [details](show-bgp-update-delay/) |
| `show bmp collectors` | Read-only | - | - | - | - | [details](show-bmp-collectors/) |
| `show bmp peers` | Read-only | - | - | - | - | [details](show-bmp-peers/) |
| `show bmp rib` | Read-only | - | - | - | - | [details](show-bmp-rib/) |
| `show bmp sessions` | Read-only | - | - | - | - | [details](show-bmp-sessions/) |
| `show cache` | Read-only | - | - | - | - | [details](show-cache/) |
| `show capture` | Read-only | - | - | - | - | [details](show-capture/) |
| `show capture interface` | Read-only | - | - | - | - | [details](show-capture-interface/) |
| `show capture raw` | Read-only | - | - | - | - | [details](show-capture-raw/) |
| `show class-of-service` | Read-only | - | - | - | - | [details](show-class-of-service/) |
| `show command catalog` | Read-only | - | - | - | - | [details](show-command-catalog/) |
| `show command complete` | Read-only | - | - | - | - | [details](show-command-complete/) |
| `show command help` | Read-only | - | - | - | - | [details](show-command-help/) |
| `show command list` | Read-only | - | - | - | - | [details](show-command-list/) |
| `show command reference` | Read-only | - | - | - | - | [details](show-command-reference/) |
| `show config activate` | read-only, offline | - | - | - | - | [details](show-config-activate/) |
| `show config artifact check` | Read-only | - | - | - | - | [details](show-config-artifact-check/) |
| `show config artifact config list` | Read-only | - | - | - | - | [details](show-config-artifact-config-list/) |
| `show config artifact diff` | Read-only | - | - | - | - | [details](show-config-artifact-diff/) |
| `show config artifact history` | Read-only | - | - | - | - | [details](show-config-artifact-history/) |
| `show config artifact info` | Read-only | - | - | - | - | [details](show-config-artifact-info/) |
| `show config artifact key list` | Read-only | - | - | - | - | [details](show-config-artifact-key-list/) |
| `show config artifact list` | Read-only | - | - | - | - | [details](show-config-artifact-list/) |
| `show config artifact source` | Read-only | - | - | - | - | [details](show-config-artifact-source/) |
| `show config artifact transfer read` | Read-only | - | - | - | - | [details](show-config-artifact-transfer-read/) |
| `show config cat` | read-only, offline | - | - | - | - | [details](show-config-cat/) |
| `show config deactivate` | read-only, offline | - | - | - | - | [details](show-config-deactivate/) |
| `show config diff` | read-only, offline | - | - | - | `compare`<br>`show configuration` | [details](show-config-diff/) |
| `show config dump` | read-only, offline | - | - | - | `compare`<br>`show configuration` | [details](show-config-dump/) |
| `show config environment-validation` | read-only, offline | - | - | - | - | [details](show-config-environment-validation/) |
| `show config fix-plan` | read-only, offline | - | - | - | - | [details](show-config-fix-plan/) |
| `show config fmt` | read-only, offline | - | - | - | `compare`<br>`show configuration` | [details](show-config-fmt/) |
| `show config graph` | read-only, offline | - | - | - | - | [details](show-config-graph/) |
| `show config history` | read-only, offline | - | - | - | `compare`<br>`show configuration` | [details](show-config-history/) |
| `show config list` | read-only, offline | - | - | - | - | [details](show-config-list/) |
| `show config migrate` | read-only, offline | - | - | - | - | [details](show-config-migrate/) |
| `show config replace` | read-only, offline | - | - | - | - | [details](show-config-replace/) |
| `show config running` | Read-only | - | - | - | - | [details](show-config-running/) |
| `show config set` | read-only, offline | - | - | - | - | [details](show-config-set/) |
| `show config source` | read-only, offline | - | - | - | - | [details](show-config-source/) |
| `show config supplied activate` | read-only, offline | - | - | - | - | [details](show-config-supplied-activate/) |
| `show config supplied completion` | read-only, offline | - | - | - | - | [details](show-config-supplied-completion/) |
| `show config supplied deactivate` | read-only, offline | - | - | - | - | [details](show-config-supplied-deactivate/) |
| `show config supplied diff` | read-only, offline | - | - | - | - | [details](show-config-supplied-diff/) |
| `show config supplied dump` | read-only, offline | - | - | - | - | [details](show-config-supplied-dump/) |
| `show config supplied fix-plan` | read-only, offline | - | - | - | - | [details](show-config-supplied-fix-plan/) |
| `show config supplied fmt` | read-only, offline | - | - | - | - | [details](show-config-supplied-fmt/) |
| `show config supplied graph` | read-only, offline | - | - | - | - | [details](show-config-supplied-graph/) |
| `show config supplied migrate` | read-only, offline | - | - | - | - | [details](show-config-supplied-migrate/) |
| `show config supplied replace` | read-only, offline | - | - | - | - | [details](show-config-supplied-replace/) |
| `show config supplied set` | read-only, offline | - | - | - | - | [details](show-config-supplied-set/) |
| `show config supplied source` | read-only, offline | - | - | - | - | [details](show-config-supplied-source/) |
| `show config supplied validation` | read-only, offline | - | - | - | - | [details](show-config-supplied-validation/) |
| `show config validation` | read-only, offline | - | - | - | - | [details](show-config-validation/) |
| `show container image list` | Read-only | - | - | - | - | [details](show-container-image-list/) |
| `show container list` | Read-only | - | - | - | - | [details](show-container-list/) |
| `show container store` | Read-only | - | - | - | - | [details](show-container-store/) |
| `show container volume list` | Read-only | - | - | - | - | [details](show-container-volume-list/) |
| `show crashes` | Read-only | - | - | - | - | [details](show-crashes/) |
| `show data cat` | read-only, offline | - | - | - | - | [details](show-data-cat/) |
| `show data check` | read-only, offline | - | - | - | - | [details](show-data-check/) |
| `show data encode` | read-only, offline | - | - | - | - | [details](show-data-encode/) |
| `show data list` | read-only, offline | - | - | - | - | [details](show-data-list/) |
| `show data registered` | read-only, offline | - | - | - | - | [details](show-data-registered/) |
| `show ddos flowspec` | Read-only | - | - | - | - | [details](show-ddos-flowspec/) |
| `show ddos incidents` | Read-only | - | - | - | - | [details](show-ddos-incidents/) |
| `show ddos local` | Read-only | - | - | - | - | [details](show-ddos-local/) |
| `show ddos status` | Read-only | - | - | - | - | [details](show-ddos-status/) |
| `show debug` | Read-only | - | - | - | - | [details](show-debug/) |
| `show debug profile` | read-only, offline | - | - | - | - | [details](show-debug-profile/) |
| `show diagnostic` | read-only, offline | - | - | - | - | [details](show-diagnostic/) |
| `show dns cache list` | Read-only | - | - | - | `show dns` | [details](show-dns-cache-list/) |
| `show dns cache record` | Read-only | - | - | - | `show dns` | [details](show-dns-cache-record/) |
| `show dns cache stats` | Read-only | - | - | - | `show dns` | [details](show-dns-cache-stats/) |
| `show dns lookup` | Read-only | - | - | - | `show dns` | [details](show-dns-lookup/) |
| `show dns resolver` | Read-only | - | - | - | - | [details](show-dns-resolver/) |
| `show doctor` | Read-only | - | - | - | - | [details](show-doctor/) |
| `show ecmp-groups` | Read-only | - | - | - | - | [details](show-ecmp-groups/) |
| `show env get` | read-only, offline | - | - | - | - | [details](show-env-get/) |
| `show env list` | read-only, offline | - | - | - | - | [details](show-env-list/) |
| `show env registered` | read-only, offline | - | - | - | - | [details](show-env-registered/) |
| `show errors` | Read-only | - | - | - | `show log` | [details](show-errors/) |
| `show event delivery` | Read-only | - | - | - | - | [details](show-event-delivery/) |
| `show event list` | Read-only | - | - | - | - | [details](show-event-list/) |
| `show event namespaces` | Read-only | - | - | - | - | [details](show-event-namespaces/) |
| `show event recent` | Read-only | - | - | - | - | [details](show-event-recent/) |
| `show exabgp migration config` | read-only, offline | - | - | - | - | [details](show-exabgp-migration-config/) |
| `show exabgp migration environment` | read-only, offline | - | - | - | - | [details](show-exabgp-migration-environment/) |
| `show fib dummy` | Read-only | - | - | - | - | [details](show-fib-dummy/) |
| `show fib dummy counters` | Read-only | - | - | - | - | [details](show-fib-dummy-counters/) |
| `show fib kernel` | Read-only | - | - | - | - | [details](show-fib-kernel/) |
| `show fib p4` | Read-only | - | - | - | - | [details](show-fib-p4/) |
| `show fib vpp` | Read-only | - | - | - | - | [details](show-fib-vpp/) |
| `show firewall domain-group` | Read-only | - | - | - | - | [details](show-firewall-domain-group/) |
| `show firewall group` | Read-only | - | - | - | - | [details](show-firewall-group/) |
| `show firewall irr` | Read-only | - | - | - | - | [details](show-firewall-irr/) |
| `show firewall irr prefix` | Read-only | - | - | - | - | [details](show-firewall-irr-prefix/) |
| `show firewall ruleset` | Read-only | - | - | - | - | [details](show-firewall-ruleset/) |
| `show firewall trace` | Read-only | - | - | - | - | [details](show-firewall-trace/) |
| `show fleet alarm` | Read-only | - | - | - | - | [details](show-fleet-alarm/) |
| `show fleet alarm history device` | Read-only | - | - | - | - | [details](show-fleet-alarm-history-device/) |
| `show fleet audit` | Read-only | - | - | - | - | [details](show-fleet-audit/) |
| `show fleet device health name` | Read-only | - | - | - | - | [details](show-fleet-device-health-name/) |
| `show fleet device inventory name` | Read-only | - | - | - | - | [details](show-fleet-device-inventory-name/) |
| `show fleet device name` | Read-only | - | - | - | - | [details](show-fleet-device-name/) |
| `show fleet devices` | Read-only | - | - | - | - | [details](show-fleet-devices/) |
| `show fleet divergence list` | read-only, offline | - | - | - | - | [details](show-fleet-divergence-list/) |
| `show fleet divergence name` | read-only, offline | - | - | - | - | [details](show-fleet-divergence-name/) |
| `show fleet health` | Read-only | - | - | - | - | [details](show-fleet-health/) |
| `show fleet sample latest` | Read-only | - | - | - | - | [details](show-fleet-sample-latest/) |
| `show fleet sample series` | Read-only | - | - | - | - | [details](show-fleet-sample-series/) |
| `show fleet sample storage` | Read-only | - | - | - | - | [details](show-fleet-sample-storage/) |
| `show fleet status` | read-only, offline | - | - | - | - | [details](show-fleet-status/) |
| `show flow export` | Read-only | - | - | - | - | [details](show-flow-export/) |
| `show flow recent` | Read-only | - | - | - | - | [details](show-flow-recent/) |
| `show geodns` | Read-only | - | - | - | - | [details](show-geodns/) |
| `show gnmi` | Read-only | - | - | - | - | [details](show-gnmi/) |
| `show health` | Read-only | - | - | - | - | [details](show-health/) |
| `show host` | Read-only | - | - | - | - | [details](show-host/) |
| `show host all` | Read-only | - | - | - | - | [details](show-host-all/) |
| `show host cpu` | Read-only | - | - | - | - | [details](show-host-cpu/) |
| `show host dmi` | Read-only | - | - | - | - | [details](show-host-dmi/) |
| `show host kernel` | Read-only | - | - | - | - | [details](show-host-kernel/) |
| `show host memory` | Read-only | - | - | - | - | [details](show-host-memory/) |
| `show host nic` | Read-only | - | - | - | - | [details](show-host-nic/) |
| `show host platform` | Read-only | - | - | - | - | [details](show-host-platform/) |
| `show host storage` | Read-only | - | - | - | - | [details](show-host-storage/) |
| `show host thermal` | Read-only | - | - | - | - | [details](show-host-thermal/) |
| `show host trend` | Read-only | - | - | - | - | [details](show-host-trend/) |
| `show interface` | read-only, offline | - | - | - | - | [details](show-interface/) |
| `show interface brief` | Read-only | - | - | - | `show interfaces` | [details](show-interface-brief/) |
| `show interface delegated-prefix` | Read-only | - | - | - | - | [details](show-interface-delegated-prefix/) |
| `show interface errors` | Read-only | - | - | - | - | [details](show-interface-errors/) |
| `show interface name counters` | Read-only | - | - | - | - | [details](show-interface-name-counters/) |
| `show interface name detail` | Read-only | - | - | - | `show interfaces <name>` | [details](show-interface-name-detail/) |
| `show interface pppoe-client` | Read-only | - | - | - | - | [details](show-interface-pppoe-client/) |
| `show interface rate` | Read-only | - | - | - | - | [details](show-interface-rate/) |
| `show interface scan` | Read-only | - | - | - | - | [details](show-interface-scan/) |
| `show interface type` | Read-only | - | - | - | - | [details](show-interface-type/) |
| `show irr` | Read-only | - | - | - | - | [details](show-irr/) |
| `show isis database` | Read-only | - | - | - | - | [details](show-isis-database/) |
| `show isis database detail` | Read-only | - | - | - | - | [details](show-isis-database-detail/) |
| `show isis hostname` | Read-only | - | - | - | - | [details](show-isis-hostname/) |
| `show isis interface` | Read-only | - | - | - | - | [details](show-isis-interface/) |
| `show isis neighbor` | Read-only | - | - | - | - | [details](show-isis-neighbor/) |
| `show isis route` | Read-only | - | - | - | - | [details](show-isis-route/) |
| `show isis route ipv6` | Read-only | - | - | - | - | [details](show-isis-route-ipv6/) |
| `show isis spf-log` | Read-only | - | - | - | - | [details](show-isis-spf-log/) |
| `show l2tp` | Read-only | - | - | - | - | [details](show-l2tp/) |
| `show l2tp config` | Read-only | - | - | - | - | [details](show-l2tp-config/) |
| `show l2tp cqm` | Read-only | - | - | - | - | [details](show-l2tp-cqm/) |
| `show l2tp echo` | Read-only | - | - | - | - | [details](show-l2tp-echo/) |
| `show l2tp health` | Read-only | - | - | - | - | [details](show-l2tp-health/) |
| `show l2tp listeners` | Read-only | - | - | - | - | [details](show-l2tp-listeners/) |
| `show l2tp observer` | Read-only | - | - | - | - | [details](show-l2tp-observer/) |
| `show l2tp observer all` | Read-only | - | - | - | - | [details](show-l2tp-observer-all/) |
| `show l2tp observer id` | Read-only | - | - | - | - | [details](show-l2tp-observer-id/) |
| `show l2tp pool` | Read-only | - | - | - | - | [details](show-l2tp-pool/) |
| `show l2tp reliable` | Read-only | - | - | - | - | [details](show-l2tp-reliable/) |
| `show l2tp session history id` | Read-only | - | - | - | - | [details](show-l2tp-session-history-id/) |
| `show l2tp session id` | Read-only | - | - | - | - | [details](show-l2tp-session-id/) |
| `show l2tp session traffic` | Read-only | - | - | - | - | [details](show-l2tp-session-traffic/) |
| `show l2tp session traffic id` | Read-only | - | - | - | - | [details](show-l2tp-session-traffic-id/) |
| `show l2tp sessions` | Read-only | - | - | - | - | [details](show-l2tp-sessions/) |
| `show l2tp shaper` | Read-only | - | - | - | - | [details](show-l2tp-shaper/) |
| `show l2tp statistics` | Read-only | - | - | - | - | [details](show-l2tp-statistics/) |
| `show l2tp tunnel history` | Read-only | - | - | - | - | [details](show-l2tp-tunnel-history/) |
| `show l2tp tunnel id` | Read-only | - | - | - | - | [details](show-l2tp-tunnel-id/) |
| `show l2tp tunnels` | Read-only | - | - | - | - | [details](show-l2tp-tunnels/) |
| `show ldp binding` | Read-only | - | - | - | - | [details](show-ldp-binding/) |
| `show ldp neighbor` | Read-only | - | - | - | - | [details](show-ldp-neighbor/) |
| `show log levels` | Read-only | - | - | - | - | [details](show-log-levels/) |
| `show log recent` | Read-only | - | - | - | `show log` | [details](show-log-recent/) |
| `show metrics list` | Read-only | - | - | - | - | [details](show-metrics-list/) |
| `show metrics name` | Read-only | - | - | - | - | [details](show-metrics-name/) |
| `show metrics pool` | Read-only | - | - | - | - | [details](show-metrics-pool/) |
| `show metrics values` | Read-only | - | - | - | - | [details](show-metrics-values/) |
| `show mpls forwarding` | Read-only | - | - | - | - | [details](show-mpls-forwarding/) |
| `show mtu` | Read-only | - | - | - | - | [details](show-mtu/) |
| `show neighbor` | Read-only | - | - | - | `show ipv6 neighbors` | [details](show-neighbor/) |
| `show nexthop-table` | Read-only | - | - | - | - | [details](show-nexthop-table/) |
| `show ospf` | Read-only | - | - | - | - | [details](show-ospf/) |
| `show ospf border-routers` | Read-only | - | - | - | - | [details](show-ospf-border-routers/) |
| `show ospf database` | Read-only | - | - | - | - | [details](show-ospf-database/) |
| `show ospf database asbr-summary` | Read-only | - | - | - | - | [details](show-ospf-database-asbr-summary/) |
| `show ospf database external` | Read-only | - | - | - | - | [details](show-ospf-database-external/) |
| `show ospf database network` | Read-only | - | - | - | - | [details](show-ospf-database-network/) |
| `show ospf database nssa-external` | Read-only | - | - | - | - | [details](show-ospf-database-nssa-external/) |
| `show ospf database opaque-area` | Read-only | - | - | - | - | [details](show-ospf-database-opaque-area/) |
| `show ospf database opaque-area detail` | Read-only | - | - | - | - | [details](show-ospf-database-opaque-area-detail/) |
| `show ospf database opaque-as` | Read-only | - | - | - | - | [details](show-ospf-database-opaque-as/) |
| `show ospf database opaque-as detail` | Read-only | - | - | - | - | [details](show-ospf-database-opaque-as-detail/) |
| `show ospf database opaque-link` | Read-only | - | - | - | - | [details](show-ospf-database-opaque-link/) |
| `show ospf database opaque-link detail` | Read-only | - | - | - | - | [details](show-ospf-database-opaque-link-detail/) |
| `show ospf database router` | Read-only | - | - | - | - | [details](show-ospf-database-router/) |
| `show ospf database router-information` | Read-only | - | - | - | - | [details](show-ospf-database-router-information/) |
| `show ospf database summary` | Read-only | - | - | - | - | [details](show-ospf-database-summary/) |
| `show ospf graceful-restart` | Read-only | - | - | - | - | [details](show-ospf-graceful-restart/) |
| `show ospf instance` | Read-only | - | - | - | - | [details](show-ospf-instance/) |
| `show ospf interface` | Read-only | - | - | - | - | [details](show-ospf-interface/) |
| `show ospf interface detail` | Read-only | - | - | - | - | [details](show-ospf-interface-detail/) |
| `show ospf ipv6` | Read-only | - | - | - | - | [details](show-ospf-ipv6/) |
| `show ospf ipv6 database` | Read-only | - | - | - | - | [details](show-ospf-ipv6-database/) |
| `show ospf ipv6 database detail` | Read-only | - | - | - | - | [details](show-ospf-ipv6-database-detail/) |
| `show ospf ipv6 database extended` | Read-only | - | - | - | - | [details](show-ospf-ipv6-database-extended/) |
| `show ospf ipv6 database router detail` | Read-only | - | - | - | - | [details](show-ospf-ipv6-database-router-detail/) |
| `show ospf ipv6 database router-information` | Read-only | - | - | - | - | [details](show-ospf-ipv6-database-router-information/) |
| `show ospf ipv6 database scope area` | Read-only | - | - | - | - | [details](show-ospf-ipv6-database-scope-area/) |
| `show ospf ipv6 database scope as` | Read-only | - | - | - | - | [details](show-ospf-ipv6-database-scope-as/) |
| `show ospf ipv6 database scope link` | Read-only | - | - | - | - | [details](show-ospf-ipv6-database-scope-link/) |
| `show ospf ipv6 database segment-routing` | Read-only | - | - | - | - | [details](show-ospf-ipv6-database-segment-routing/) |
| `show ospf ipv6 graceful-restart` | Read-only | - | - | - | - | [details](show-ospf-ipv6-graceful-restart/) |
| `show ospf ipv6 instance` | Read-only | - | - | - | - | [details](show-ospf-ipv6-instance/) |
| `show ospf ipv6 interface` | Read-only | - | - | - | - | [details](show-ospf-ipv6-interface/) |
| `show ospf ipv6 interface detail` | Read-only | - | - | - | - | [details](show-ospf-ipv6-interface-detail/) |
| `show ospf ipv6 neighbor` | Read-only | - | - | - | - | [details](show-ospf-ipv6-neighbor/) |
| `show ospf ipv6 neighbor detail` | Read-only | - | - | - | - | [details](show-ospf-ipv6-neighbor-detail/) |
| `show ospf ipv6 route` | Read-only | - | - | - | - | [details](show-ospf-ipv6-route/) |
| `show ospf ipv6 segment-routing` | Read-only | - | - | - | - | [details](show-ospf-ipv6-segment-routing/) |
| `show ospf ipv6 spf` | Read-only | - | - | - | - | [details](show-ospf-ipv6-spf/) |
| `show ospf ipv6 spf detail` | Read-only | - | - | - | - | [details](show-ospf-ipv6-spf-detail/) |
| `show ospf ldp-sync` | Read-only | - | - | - | - | [details](show-ospf-ldp-sync/) |
| `show ospf neighbor` | Read-only | - | - | - | - | [details](show-ospf-neighbor/) |
| `show ospf neighbor detail` | Read-only | - | - | - | - | [details](show-ospf-neighbor-detail/) |
| `show ospf route` | Read-only | - | - | - | - | [details](show-ospf-route/) |
| `show ospf route fast-reroute` | Read-only | - | - | - | - | [details](show-ospf-route-fast-reroute/) |
| `show ospf segment-routing` | Read-only | - | - | - | - | [details](show-ospf-segment-routing/) |
| `show ospf spf` | Read-only | - | - | - | - | [details](show-ospf-spf/) |
| `show ospf spf detail` | Read-only | - | - | - | - | [details](show-ospf-spf-detail/) |
| `show ospf te-database` | Read-only | - | - | - | - | [details](show-ospf-te-database/) |
| `show ospf virtual-links` | Read-only | - | - | - | - | [details](show-ospf-virtual-links/) |
| `show ping` | read-only, offline | - | - | `ping <target>` | `ping <target>` | [details](show-ping/) |
| `show pki certificate name` | Read-only | - | - | - | - | [details](show-pki-certificate-name/) |
| `show pki certificate name bundle pem` | Read-only | - | - | - | - | [details](show-pki-certificate-name-bundle-pem/) |
| `show pki certificate name fingerprint` | Read-only | - | - | - | - | [details](show-pki-certificate-name-fingerprint/) |
| `show pki certificate name pem` | Read-only | - | - | - | - | [details](show-pki-certificate-name-pem/) |
| `show pki certificates` | Read-only | - | - | - | - | [details](show-pki-certificates/) |
| `show pki local-ca pem` | Read-only | - | - | - | - | [details](show-pki-local-ca-pem/) |
| `show plugin conformance run` | read-only, offline | - | - | - | - | [details](show-plugin-conformance-run/) |
| `show plugin declarations` | read-only, offline | - | - | - | - | [details](show-plugin-declarations/) |
| `show plugin declarations config` | read-only, offline | - | - | - | - | [details](show-plugin-declarations-config/) |
| `show plugin list` | read-only, offline | - | - | - | - | [details](show-plugin-list/) |
| `show policy chain peer` | Read-only | - | - | - | - | [details](show-policy-chain-peer/) |
| `show policy list` | Read-only | - | - | - | - | [details](show-policy-list/) |
| `show policy routes` | Read-only | - | - | - | - | [details](show-policy-routes/) |
| `show policy test peer` | Read-only | - | - | - | - | [details](show-policy-test-peer/) |
| `show pppoe` | Read-only | - | - | - | - | [details](show-pppoe/) |
| `show pppoe interfaces` | Read-only | - | - | - | - | [details](show-pppoe-interfaces/) |
| `show pppoe session id` | Read-only | - | - | - | - | [details](show-pppoe-session-id/) |
| `show pppoe sessions` | Read-only | - | - | - | - | [details](show-pppoe-sessions/) |
| `show pppoe statistics` | Read-only | - | - | - | - | [details](show-pppoe-statistics/) |
| `show probe-round` | Read-only | - | - | - | - | [details](show-probe-round/) |
| `show resolve rir` | Read-only | - | - | - | - | [details](show-resolve-rir/) |
| `show rib` | Read-only | - | - | - | - | [details](show-rib/) |
| `show rib candidates` | Read-only | - | - | - | - | [details](show-rib-candidates/) |
| `show route` | Read-only | `show route` | - | - | `show ip route` | [details](show-route/) |
| `show route lookup` | Read-only | `show route <prefix>` | - | - | `show ip route <prefix>` | [details](show-route-lookup/) |
| `show rr peers` | Read-only | - | - | - | - | [details](show-rr-peers/) |
| `show rr status` | Read-only | - | - | - | - | [details](show-rr-status/) |
| `show rsvp-te fast-reroute` | Read-only | - | - | - | - | [details](show-rsvp-te-fast-reroute/) |
| `show rsvp-te interface` | Read-only | - | - | - | - | [details](show-rsvp-te-interface/) |
| `show rsvp-te lsp` | Read-only | - | - | - | - | [details](show-rsvp-te-lsp/) |
| `show rsvp-te session` | Read-only | - | - | - | - | [details](show-rsvp-te-session/) |
| `show rsvp-te tunnel` | Read-only | - | - | - | - | [details](show-rsvp-te-tunnel/) |
| `show runtime memory` | Read-only | - | - | - | - | [details](show-runtime-memory/) |
| `show schema events` | read-only, offline | - | - | - | - | [details](show-schema-events/) |
| `show schema handlers` | read-only, offline | - | - | - | - | [details](show-schema-handlers/) |
| `show schema list` | read-only, offline | - | - | - | - | [details](show-schema-list/) |
| `show schema methods` | read-only, offline | - | - | - | - | [details](show-schema-methods/) |
| `show schema protocol` | read-only, offline | - | - | - | - | [details](show-schema-protocol/) |
| `show secret decode` | read-only, offline | - | - | - | - | [details](show-secret-decode/) |
| `show secret encode` | read-only, offline | - | - | - | - | [details](show-secret-encode/) |
| `show skill` | read-only, offline | - | - | - | - | [details](show-skill/) |
| `show skills` | read-only, offline | - | - | - | - | [details](show-skills/) |
| `show static` | Read-only | - | - | - | - | [details](show-static/) |
| `show status` | Read-only | - | - | - | - | [details](show-status/) |
| `show storage smart` | Read-only | - | - | - | - | [details](show-storage-smart/) |
| `show subscriber` | Read-only | - | - | - | - | [details](show-subscriber/) |
| `show subscriber id detail` | Read-only | - | - | - | - | [details](show-subscriber-id-detail/) |
| `show sysctl` | Read-only | - | - | - | - | [details](show-sysctl/) |
| `show sysctl key` | Read-only | - | - | - | - | [details](show-sysctl-key/) |
| `show sysctl keys` | Read-only | - | - | - | - | [details](show-sysctl-keys/) |
| `show sysctl profile` | Read-only | - | - | - | - | [details](show-sysctl-profile/) |
| `show sysctl profiles` | Read-only | - | - | - | - | [details](show-sysctl-profiles/) |
| `show system bad-packets` | Read-only | - | - | - | - | [details](show-system-bad-packets/) |
| `show system conntrack` | Read-only | - | - | - | - | [details](show-system-conntrack/) |
| `show system cpu` | Read-only | - | - | - | `show hardware cpu`<br>`show system memory` | [details](show-system-cpu/) |
| `show system date` | Read-only | - | - | - | `show date`<br>`show ntp` | [details](show-system-date/) |
| `show system dns` | Read-only | - | - | - | - | [details](show-system-dns/) |
| `show system drift` | Read-only | - | - | - | - | [details](show-system-drift/) |
| `show system file-descriptors` | Read-only | - | - | - | - | [details](show-system-file-descriptors/) |
| `show system goroutines` | Read-only | - | - | - | - | [details](show-system-goroutines/) |
| `show system kernel-log` | Read-only | - | - | - | - | [details](show-system-kernel-log/) |
| `show system memory` | Read-only | - | - | - | `show hardware cpu`<br>`show system memory` | [details](show-system-memory/) |
| `show system ntp` | Read-only | - | - | - | `show date`<br>`show ntp` | [details](show-system-ntp/) |
| `show system ntp peers` | Read-only | - | - | - | `show date`<br>`show ntp` | [details](show-system-ntp-peers/) |
| `show system platform` | Read-only | - | - | - | `show hardware cpu`<br>`show system memory` | [details](show-system-platform/) |
| `show system profile` | Read-only | - | - | - | - | [details](show-system-profile/) |
| `show system reload history` | Read-only | - | - | - | - | [details](show-system-reload-history/) |
| `show system reload status` | Read-only | - | - | - | - | [details](show-system-reload-status/) |
| `show system sockets` | Read-only | - | - | - | - | [details](show-system-sockets/) |
| `show system subsystem list` | Read-only | - | - | - | - | [details](show-system-subsystem-list/) |
| `show system trace` | Read-only | - | - | - | - | [details](show-system-trace/) |
| `show system triage` | Read-only | - | - | - | - | [details](show-system-triage/) |
| `show system update` | Read-only | - | - | - | - | [details](show-system-update/) |
| `show system update history` | Read-only | - | - | - | - | [details](show-system-update-history/) |
| `show system watchdog` | Read-only | - | - | - | - | [details](show-system-watchdog/) |
| `show tcp-check` | Read-only | - | - | - | - | [details](show-tcp-check/) |
| `show thanks licence` | Read-only | - | - | - | - | [details](show-thanks-licence/) |
| `show thanks list` | Read-only | - | - | - | - | [details](show-thanks-list/) |
| `show traceroute` | read-only, offline | - | - | - | `traceroute <target>` | [details](show-traceroute/) |
| `show traffic control` | Read-only | - | - | - | - | [details](show-traffic-control/) |
| `show traffic feature` | Read-only | - | - | - | - | [details](show-traffic-feature/) |
| `show traffic stat` | Read-only | - | - | - | - | [details](show-traffic-stat/) |
| `show traffic usage` | Read-only | - | - | - | - | [details](show-traffic-usage/) |
| `show uptime` | Read-only | - | - | - | `show system uptime` | [details](show-uptime/) |
| `show version` | read-only, offline | - | - | - | `show system uptime` | [details](show-version/) |
| `show vpn ipsec dataplane drift` | Read-only | - | - | - | - | [details](show-vpn-ipsec-dataplane-drift/) |
| `show vpn ipsec dataplane policy` | Read-only | - | - | - | - | [details](show-vpn-ipsec-dataplane-policy/) |
| `show vpn ipsec dataplane sa` | Read-only | - | - | - | - | [details](show-vpn-ipsec-dataplane-sa/) |
| `show vpn ipsec peer name` | Read-only | - | - | - | - | [details](show-vpn-ipsec-peer-name/) |
| `show vpn ipsec sa` | Read-only | - | - | - | - | [details](show-vpn-ipsec-sa/) |
| `show vpn ipsec status` | Read-only | - | - | - | - | [details](show-vpn-ipsec-status/) |
| `show vpp runtime` | Read-only | - | - | - | - | [details](show-vpp-runtime/) |
| `show vpp trace clear` | Read-only | - | - | - | - | [details](show-vpp-trace-clear/) |
| `show vpp trace show` | Read-only | - | - | - | - | [details](show-vpp-trace-show/) |
| `show vpp trace start` | Read-only | - | - | - | - | [details](show-vpp-trace-start/) |
| `show vrrp` | Read-only | - | - | - | - | [details](show-vrrp/) |
| `show vrrp interface` | Read-only | - | - | - | - | [details](show-vrrp-interface/) |
| `show vrrp interface name` | Read-only | - | - | - | - | [details](show-vrrp-interface-name/) |
| `show vrrp statistics` | Read-only | - | - | - | - | [details](show-vrrp-statistics/) |
| `show warnings` | Read-only | - | - | - | `show log` | [details](show-warnings/) |
| `show yang completion` | read-only, offline | - | - | - | - | [details](show-yang-completion/) |
| `show yang doc` | read-only, offline | - | - | - | - | [details](show-yang-doc/) |
| `show yang tree` | read-only, offline | - | - | - | - | [details](show-yang-tree/) |

### system

| Ze | Mode | Junos MX | IOS XR | SR OS | VyOS | Details |
| --- | --- | --- | --- | --- | --- | --- |
| `system command complete` | Read-only | - | - | - | - | [details](system-command-complete/) |
| `system command help` | Read-only | - | - | - | - | [details](system-command-help/) |
| `system command list` | Read-only | - | - | - | - | [details](system-command-list/) |
| `system dispatch` | Read-only | - | - | - | - | [details](system-dispatch/) |
| `system help` | Read-only | - | - | - | - | [details](system-help/) |
| `system subsystem list` | Read-only | - | - | - | - | [details](system-subsystem-list/) |
| `system version api` | Read-only | - | - | - | - | [details](system-version-api/) |
| `system version software` | Read-only | - | - | - | - | [details](system-version-software/) |

### thanks

| Ze | Mode | Junos MX | IOS XR | SR OS | VyOS | Details |
| --- | --- | --- | --- | --- | --- | --- |
| `thanks` | Offline | - | - | - | - | [details](thanks/) |
| `thanks licence` | Offline | - | - | - | - | [details](thanks-licence/) |

### update

| Ze | Mode | Junos MX | IOS XR | SR OS | VyOS | Details |
| --- | --- | --- | --- | --- | --- | --- |
| `update bgp config` | Daemon | - | - | - | - | [details](update-bgp-config/) |
| `update bgp peer prefix` | Daemon | - | - | - | - | [details](update-bgp-peer-prefix/) |
| `update container image` | Daemon | - | - | - | - | [details](update-container-image/) |
| `update container image name` | Daemon | - | - | - | - | [details](update-container-image-name/) |
| `update container image rollback` | Daemon | - | - | - | - | [details](update-container-image-rollback/) |
| `update container image rollback name` | Daemon | - | - | - | - | [details](update-container-image-rollback-name/) |
| `update data config` | Daemon | - | - | - | - | [details](update-data-config/) |
| `update data key` | Daemon | - | - | - | - | [details](update-data-key/) |
| `update firewall domain-group` | Daemon | - | - | - | - | [details](update-firewall-domain-group/) |
| `update fleet divergence name adopt` | daemon, offline | - | - | - | - | [details](update-fleet-divergence-name-adopt/) |
| `update irr all` | Daemon | - | - | - | - | [details](update-irr-all/) |
| `update irr as-set` | Daemon | - | - | - | - | [details](update-irr-as-set/) |
| `update irr asn` | Daemon | - | - | - | - | [details](update-irr-asn/) |
| `update resolve rir` | Daemon | - | - | - | - | [details](update-resolve-rir/) |
| `update serve` | daemon, offline | - | - | - | - | [details](update-serve/) |
| `update serve pause` | Daemon | - | - | - | - | [details](update-serve-pause/) |
| `update serve start` | Daemon | - | - | - | - | [details](update-serve-start/) |
| `update serve stop` | Daemon | - | - | - | - | [details](update-serve-stop/) |
| `update system firmware apply` | Daemon | - | - | - | - | [details](update-system-firmware-apply/) |
| `update system firmware check` | Daemon | - | - | - | - | [details](update-system-firmware-check/) |
| `update system firmware download` | Daemon | - | - | - | - | [details](update-system-firmware-download/) |
| `update system firmware restart` | Daemon | - | - | - | - | [details](update-system-firmware-restart/) |
| `update system firmware rollback` | Daemon | - | - | - | - | [details](update-system-firmware-rollback/) |

## Vendor-only gaps

| Intent | Junos MX | IOS XR | SR OS | VyOS | Notes |
| --- | --- | --- | --- | --- | --- |
| LLDP neighbor discovery | `show lldp neighbors` | `show lldp neighbors` | - | `show lldp neighbors` | No Ze LLDP subsystem is present in the live command catalog. |
| NAT translations and pools | - | - | - | `show nat source translations` | No Ze NAT command is present in the live command catalog. |
