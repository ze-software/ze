# Home and SMB FTTP CPE

Use Ze as a single-box Linux CPE on a PPPoE fiber circuit: terminate PPPoE on the WAN interface, request an IPv6 prefix via DHCPv6-PD, advertise delegated `/64` subnets on the LAN via Router Advertisements, serve DHCPv4 leases, forward LAN DNS queries to upstream resolvers learned over PPPoE, and filter, clamp TCP MSS and apply source NAT with nftables.
<!-- source: internal/component/iface/pppoe_client.go -- PPPoEClient.runSession -->
<!-- source: internal/component/iface/delegated_prefix.go -- deriveDelegatedAddress -->
<!-- source: internal/plugins/iface/ra/advertiser.go -- advertiser.build -->
<!-- source: internal/plugins/dhcpserver/handler.go -- dhcpHandler.buildReply -->
<!-- source: internal/plugins/firewall/nft/lower_linux.go -- lowerSetTCPMSS, lowerMasquerade -->

## Role and topology

```text
ISP / BNG (accel-ppp)
       │ PPPoE + IPv6CP + DHCPv6-PD (/56 or /60)
       ▼ fiber -> pppoe0 (MTU 1492)
   Ze CPE (Linux, kernel backend)
       │ office -> br0 (192.168.50.1/24 + delegated /64)
       ▼
  LAN hosts (DHCPv4 + IPv6 SLAAC + local caching DNS)
```

## Ze configuration

This is one complete configuration. `fiber` faces the fiber terminal, and `office` is the LAN port in the bridge `br0`. Replace the two `mac match` addresses, the PPPoE account and the addresses with your own. It is based on `test/interop-topology/cpe/ze-cpe.conf`, `test/interop-topology/scenarios/pppoe-dhcpv6-pd-ze-client/ze-cpe.conf` and `test/pppoe/dns-resolver-forward-ppp-lease.ci`.
<!-- source: internal/component/iface/yang/ze-iface-conf.yang -- pppoe-client, delegated-prefix and router-advertisement -->
<!-- source: internal/plugins/dhcpserver/yang/ze-dhcp-server-conf.yang -- dhcp-server; internal/plugins/dnsresolver/yang/ze-dns-resolver-conf.yang -- dns-resolver -->

The `cpe-filter` table drops what the Internet sends to the router or to the LAN unasked. It accepts SSH, DHCP and DNS from the LAN only. **Commit it from the LAN side with `commit confirmed 120`**, then type `commit accept` once you still have access; without that answer Ze restores the previous configuration. In `ze cli` or `ze ssh`, [`commit monitored 120`](../../guides/config-editor/#commit-monitored) checks your access for you, a new SSH login included, and needs no `commit accept`.
<!-- source: internal/component/firewall/yang/ze-firewall-conf.yang -- the tables, chains and terms of the firewall -->
<!-- source: internal/component/cli/commit_window.go -- WindowCommit.Run, WindowCommit.RunMonitored -->

```ze
interface {
    ethernet fiber {
        mac { match 00:00:5e:00:53:01; }
    }
    ethernet office {
        mac { match 00:00:5e:00:53:02; }
    }
    bridge br0 {
        member [ office ];
        unit 0 {
            ipv4 {
                address [ 192.168.50.1/24 ];
            }
            ipv6 {
                forwarding true;
                delegated-prefix pppoe0 {
                    subnet-id 1;
                }
                router-advertisement {
                    enabled true;
                    maximum-interval 4;
                    minimum-interval 3;
                    router-lifetime 1800;
                }
            }
        }
    }
    pppoe-client pppoe0 {
        source-interface fiber;
        mtu 1492;
        service-name internet;
        authentication {
            username alice;
            password s3cr3t;
        }
        ipv6 {
            enabled true;
            accept-ra 2;
            autoconf true;
            forwarding true;
            dhcpv6 {
                enabled true;
                pd {
                    length 56;
                }
            }
        }
    }
}

static {
    table default {
        route 0.0.0.0/0 {
            distance 10;
            next {
                interface pppoe0 {
                }
            }
        }
    }
}

firewall {
    backend kernel;
    table cpe-filter {
        family inet;
        chain input {
            type filter;
            hook input;
            priority 0;
            policy drop;
            term established {
                when { connection-state established,related; }
                then { accept; }
            }
            term loopback {
                when { input-interface lo; }
                then { accept; }
            }
            term icmpv4 {
                when { protocol icmp; }
                then { accept; }
            }
            term icmpv6 {
                when { protocol icmpv6; }
                then { accept; }
            }
            term lan-ssh {
                when { input-interface br0; protocol tcp; destination-port 22; }
                then { accept; }
            }
            term lan-dhcp {
                when { input-interface br0; protocol udp; destination-port 67; }
                then { accept; }
            }
            term lan-dns-udp {
                when { input-interface br0; protocol udp; destination-port 53; }
                then { accept; }
            }
            term lan-dns-tcp {
                when { input-interface br0; protocol tcp; destination-port 53; }
                then { accept; }
            }
            term wan-dhcpv6-reply {
                when { input-interface pppoe0; protocol udp; destination-port 546; }
                then { accept; }
            }
        }
        chain forward {
            type filter;
            hook forward;
            priority 0;
            policy drop;
            term established {
                when { connection-state established,related; }
                then { accept; }
            }
            term from-lan {
                when { input-interface br0; }
                then { accept; }
            }
            term icmpv6 {
                when { protocol icmpv6; }
                then { accept; }
            }
        }
    }
    table wan-mss {
        family ip;
        chain mss {
            type filter;
            hook postrouting;
            priority -300;
            policy accept;
            term pppoe0-mss {
                when { output-interface pppoe0; protocol tcp; }
                then { tcp-mss 1400; }
            }
        }
    }
    table nat-source {
        family ip;
        chain postrouting {
            type nat;
            hook postrouting;
            priority 100;
            policy accept;
            term rule-100-a {
                when { output-interface pppoe0; source-address 192.168.50.0/24; }
                then { masquerade; }
            }
        }
    }
}

service {
    dhcp-server {
        enabled true;
        listen-interface br0;
        shared-network LAN {
            subnet 192.168.50.0/24 {
                range 0 {
                    start 192.168.50.100;
                    stop 192.168.50.199;
                }
                lease-time 86400;
                default-router 192.168.50.1;
                dns-source {
                    source self;
                }
                static-mapping res-a {
                    mac-address 02:00:5e:50:00:30;
                    ip-address 192.168.50.30;
                }
            }
        }
    }

    dns-resolver {
        enabled true;
        listener lan {
            ip 192.168.50.1;
            port 53;
        }
        allow-from [ 192.168.50.0/24 127.0.0.0/8 ];
        forward {
            server 192.0.2.53 {
                port 53;
                source-address auto;
            }
            dns-source {
                source [ received configured ];
                received-interface [ pppoe0 ];
                mode first-usable;
            }
        }
    }
}
```

The `wan-mss` table lowers the TCP segment size so that packets fit the 1492-byte PPPoE MTU. The DNS resolver asks the servers learned over PPPoE first and uses `192.0.2.53` as the fallback: replace that address with a resolver you can reach.
<!-- source: internal/plugins/firewall/nft/lower_linux.go -- lowerSetTCPMSS -->
<!-- source: internal/component/iface/pppoe_client.go -- PPPoEClient.leaseDNS -->
<!-- source: internal/plugins/dnsresolver/config.go -- parseForwardSources -->

## Access concentrator configuration (accel-ppp)

Tested against accel-ppp 1.14.0 (`test/interop-topology/scenarios/pppoe-dhcpv6-pd-ze-client/accel-ppp.conf`). `eth1` is the Linux name of the card on the access concentrator:

```ini
[modules]
log_file
cli
pppoe
auth_pap
chap-secrets
ippool
ipv6pool
ipv6_nd
ipv6_dhcp

[pppoe]
interface=eth1
ac-name=ze-pd-ac
service-name=internet
verbose=1

[ppp]
mtu=1492
mru=1492
ipv4=require
ipv6=allow
ipv6-intf-id=0:0:0:1
ipv6-accept-peer-intf-id=1
lcp-echo-interval=30
lcp-echo-failure=3
mppe=deny

[ip-pool]
gw-ip-address=10.198.0.1
10.198.0.2-10

[ipv6-pool]
2001:db8:198::/48,64
delegate=2001:db8:2000::/40,60

[ipv6-nd]
AdvAutonomousFlag=1

[ipv6-dhcp]
pref-lifetime=60
valid-lifetime=120
route-via-gw=1
```

## Verification commands

```text
show interface pppoe-client
show interface delegated-prefix
show system dns
show dns resolver
show route
ze doctor
```

- `show interface pppoe-client` reports session state, negotiated addresses, learned WAN DNS servers, and delegated IPv6 prefixes with remaining lifetimes.
- `show interface delegated-prefix` reports each LAN unit's delegated `/64`, interface address, and prefix lifetimes.
- `show system dns` shows learned WAN DNS records alongside the upstream server selected by `dns-resolver` and the local address advertised by `dhcp-server`.
<!-- source: internal/component/iface/pppoe_client_command.go -- pppoeClientAnswer -->
<!-- source: internal/component/iface/delegated_prefix_command.go -- delegatedPrefixAnswer -->
<!-- source: internal/plugins/system-dns-cmd/cmd/show_dns.go -- showSystemDNS -->

## Lab evidence

- **PPPoE + DHCPv6-PD + RA against accel-ppp:** `./le test integration interop-topology scenario pppoe-dhcpv6-pd-ze-client` (`test/interop-topology/scenarios/pppoe-dhcpv6-pd-ze-client/`)
- **Full CPE over PPPoE -> LAC -> L2TP -> LNS with DHCP, NAT, and MSS:** `./le test integration interop-topology scenario access-up`, `access-reconnect`, and `lan-services` (`test/interop-topology/cpe/ze-cpe.conf`)
- **PPPoE client interop against accel-ppp:** `ZE_PPPOE_INTEROP_SCENARIO=01-pppoe-chap-ipv4 ./le test deployment docker-pppoe-accel` (and `./le test qemu pppoe-accel`)
- **WAN DNS lease forwarding and DHCP self-DNS:** `test/pppoe/dns-resolver-forward-ppp-lease.ci`, `test/dhcp/dhcp-server-dns-source-self.ci`, `test/plugin/show-interface-pppoe-client.ci`, and `test/plugin/show-system-dns.ci`

## Current limits

- **WAN client is PPPoE only:** Ze has `interface { pppoe-client }` for CPE WANs. Ze's L2TP implementation is an RFC 2661 BNG LNS/LAC rather than a CPE L2TP client.
- **DHCPv4 server only:** `service { dhcp-server }` serves IPv4 leases; LAN IPv6 hosts autoconfigure via SLAAC and Router Advertisements. There is no `show dhcp` lease table command yet.
- **Linux kernel backend required:** `pppoe-client` and `router-advertisement` require Linux with `backend kernel`, and Router Advertisements require `ipv6 { forwarding true; }`.
- **Forwarding DNS resolver:** `service { dns-resolver }` operates in forwarding mode over plain UDP/TCP only (no full root recursion, DNSSEC validation, DoT/DoH, or wildcard `0.0.0.0`/`::` listeners).
<!-- source: internal/plugins/iface/ra/doctor.go -- checkRAForwarding -->
<!-- source: internal/plugins/dnsresolver/config.go -- parseListener -->

## Related guides

- [PPPoE guide](../../guides/pppoe/)
- [DNS resolver guide](../../guides/dns-resolver/)
- [Interfaces](../../features/interfaces/)
- [PPPoE interop lab](../../labs/pppoe-interop/)
