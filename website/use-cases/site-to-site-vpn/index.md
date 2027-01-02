# Site-to-site IPsec and WireGuard VPN

Connect branch offices or cloud sites to a Linux router using Ze's native IKEv2 IPsec stack (programmed directly into Linux XFRM VTI interfaces) or kernel WireGuard interfaces, paired with static or dynamic routing through the tunnel interface.

## Role and topology

```text
Site A (Ze, 10.78.1.0/24)                  Site B (strongSwan or Ze, 10.78.2.0/24)
  172.30.0.1 ═══ IKEv2/ESP (XFRM vpn-xfrm) ═══ 172.30.0.2
  198.51.100.1 ═══ WireGuard (wg0)         ═══ 198.51.100.2
```

## Ze configuration: route-based IPsec IKEv2

Route-based IPsec binds an IKEv2 peer to an `xfrm` interface (`if-id 42`) and routes remote subnets into that interface (based on `demos/terminal/topics/ipsec/` and `test/interop-ipsec/scenarios/psk-site-to-site/ze.conf`):
<!-- source: internal/component/iface/yang/ze-iface-conf.yang -- xfrm and if-id -->
<!-- source: internal/component/ike/ipsec/yang/ze-ipsec-conf.yang -- site-to-site and vti -->
<!-- source: internal/plugins/iface/netlink/xfrm_linux.go -- netlinkBackend.CreateXFRM -->
<!-- source: internal/component/ike/engine/child.go -- installChildSA -->
<!-- source: internal/component/ike/dataplane/xfrm_linux.go -- xfrmBackend.InstallSA -->

```ze
interface {
    ethernet uplink {
        mac { match 00:00:5e:00:53:01; }
    }
    xfrm vpn-xfrm {
        if-id 42;
        mtu 1400;
    }
}

static {
    table default {
        route 10.78.2.0/24 {
            next {
                interface vpn-xfrm {}
            }
        }
    }
}

vpn {
    ipsec {
        interface uplink;
        unmatched bypass;
        ike-group IKE-PSK {
            key-exchange ikev2;
            lifetime 28800;
            proposal 1 {
                encryption aes256gcm;
                hash sha256;
                dh-group 14;
            }
            dead-peer-detection { interval 30; timeout 120; }
        }
        esp-group ESP-PSK {
            lifetime 3600;
            pfs enable;
            proposal 1 {
                encryption aes256gcm;
            }
        }
        site-to-site {
            peer responder {
                ike-group IKE-PSK;
                esp-group ESP-PSK;
                connection-type initiate;
                mode tunnel;
                local-address 172.30.0.1;
                remote-address 172.30.0.2;
                vti {
                    bind vpn-xfrm;
                }
                traffic-selector 1 {
                    local { prefix 10.78.1.0/24; }
                    remote { prefix 10.78.2.0/24; }
                }
                authentication {
                    mode pre-shared-secret;
                    local-id "172.30.0.1";
                    remote-id "172.30.0.2";
                    pre-shared-secret "interop-test-psk";
                }
            }
        }
    }
}
```

`unmatched bypass` lets traffic that no IPsec rule names pass, as on a router without IPsec, so a firewall has to decide about it. Without the line Ze drops that traffic, and today it also drops the answers that the tunnel brings for the hosts of the LAN. What the route sends into `vpn-xfrm` goes through the tunnel or is dropped, with the line too.

X.509 certificate authentication uses `pki { ca ...; certificate ...; }` with `authentication { mode x509; remote-id ...; ca-certificate ...; certificate ...; }` (see `test/interop-topology/cpe/ze-cpe.conf`). Set `remote-id` to the identity in the peer's certificate: without it, any certificate from that CA authenticates as the peer.
<!-- source: internal/component/ike/engine/cert_payload.go -- getRemoteCert -->

## Ze configuration: WireGuard site-to-site

This template routes traffic for the remote LAN through `wg0`. Before validation,
generate a separate key pair on each router with `request wireguard keypair`.
Replace the placeholders with the local private key and the remote public key.
If you use a preshared key, configure the same one on both ends of this tunnel.
Otherwise remove the `preshared-key` line.
<!-- source: test/reload/tx-iface-wireguard-apply.ci -->
<!-- source: internal/plugins/iface/netlink/wireguard_linux.go -- netlinkBackend.ConfigureWireguardDevice -->
<!-- source: internal/plugins/diag/diag.go -- runWgKeypair -->

```ze-wireguard
interface {
    wireguard wg0 {
        listen-port 51820;
        fwmark 0;
        private-key "$9$...";
        peer site2 {
            public-key "<base64-32-byte-pubkey>";
            preshared-key "$9$...";
            endpoint {
                ip 198.51.100.2;
                port 51820;
            }
            allowed-ips [ 10.0.0.2/32 192.168.10.0/24 ];
            persistent-keepalive 25;
        }
        unit 0 {
            ipv4 {
                address [ 10.0.0.1/24 ];
            }
        }
    }
}

static {
    table default {
        route 192.168.10.0/24 {
            next {
                interface wg0 {}
            }
        }
    }
}
```

## Adjacent peer configuration (strongSwan 6.1.0)

Responder configuration tested in `test/interop-ipsec/scenarios/psk-site-to-site/swanctl.conf`:

```ini
connections {
    ze {
        local_addrs = 172.30.0.2
        remote_addrs = 172.30.0.1
        local { auth = psk; id = 172.30.0.2 }
        remote { auth = psk }
        proposals = aes256gcm16-sha256-modp2048
        children {
            ze-child {
                local_ts = 0.0.0.0/0
                remote_ts = 0.0.0.0/0
                esp_proposals = aes256gcm16
                mode = tunnel
            }
        }
    }
}
secrets {
    ike-ze { secret = "interop-test-psk" }
}
```

## Verification commands

```text
show vpn ipsec | status
show vpn ipsec
show vpn ipsec | limit peer responder
show vpn ipsec dataplane sa
show vpn ipsec dataplane policy
show vpn ipsec dataplane drift
show interface type wireguard
show rib static
```

`show vpn ipsec dataplane drift` checks that each Child SA the IKE engine expects is present in the kernel, and exits non-zero if one is missing. It does not check policies and does not report extra SAs. Use `show vpn ipsec dataplane policy` to read the kernel policies.
<!-- source: internal/component/ike/cmd/show_dataplane.go -- handleShowVPNIPsecDataplaneDrift, handleShowVPNIPsecDataplanePolicy -->

## Lab evidence

- **strongSwan 6.1.0 interop (PSK, IPv6-in-IPv4 VTI, Child rekey, MOBIKE, BGP over IPsec, EAP-TLS 1.3):** `IPSEC_INTEROP_SCENARIO=psk-site-to-site ./le test integration interop-ipsec` and `IPSEC_INTEROP_SCENARIO=vti-ipv6-inner-ipv4-outer ./le test integration interop-ipsec` (`test/interop-ipsec/scenarios/`)
- **Linux kernel XFRM cipher proof (AES-GCM, AES-CBC/SHA256, ChaCha20-Poly1305):** `./le test qemu vpn-kernel`
- **X.509 management tunnel and WireGuard road-warrior topologies:** `./le test integration interop-topology scenario mgmt-tunnel` and `road-warrior`
- **Functional reload and dataplane checks:** `test/ipsec/ipsec-sa-installed.ci`, `test/ipsec/ipsec-child-rekey-xfrm.ci`, `test/reload/tx-iface-wireguard-apply.ci`

## Current limits

- **Experimental status:** Ze's native IPsec engine is currently marked Experimental / Pre-Alpha.
- **Linux kernel backend only for XFRM:** `interface { xfrm }` requires Linux with `backend kernel`. Establishing an IKE and Child SA does not install routes automatically; add a static route or run a routing protocol over the XFRM interface.
- **MOBIKE kernel requirement:** MOBIKE address migration requires Linux 7.2's `XFRM_MSG_MIGRATE_STATE` API (`CONFIG_XFRM_MIGRATE`).
- **WireGuard constraints:** `endpoint.ip` accepts a numeric IP address only (no DNS resolution). `$9$` values in configuration files are reversible obfuscation rather than encryption. A WireGuard interface on VPP needs `vpp plugins wireguard true` and a `source-address`. Interface-only static next-hops (`next { interface wg0 {} }`) do not support BFD.
<!-- source: internal/component/ike/dataplane/xfrm_migrate_linux.go -- xfrmMigrationProbe -->
<!-- source: internal/component/iface/yang/ze-iface-conf.yang -- the endpoint of a wireguard peer -->
<!-- source: internal/plugins/iface/vpp/wireguard.go -- CreateWireguardDevice -->
<!-- source: internal/plugins/static/config.go -- parseInterfaceNextHop -->

## Related guides

- [IPsec VPN guide](../../guides/ipsec/)
- [Interfaces](../../features/interfaces/)
- [IPsec interop lab](../../labs/ipsec-interop/)
