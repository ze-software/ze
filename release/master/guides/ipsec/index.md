# Native IKEv2 and IPsec

> **Pre-Alpha.** This page describes behavior that may change.

Ze implements native IKEv2 in Go for route-based and policy-based IPsec VPN tunnels. It does not require strongSwan, libreswan, or another external IKE daemon. The IKE engine, cryptographic primitives, wire codec, and dataplane integration (Linux kernel XFRM by default, and VPP under `ze_vpp`) are all in-tree. The Ze binary negotiates IKE SAs, installs IPsec policies and states in the selected dataplane, and programs routes from the same YANG config tree as every other subsystem.

## Live IPsec demonstration

The recording loads IKE, ESP, peer authentication and selectors, then XFRM
routing into one SSH candidate on a running router. A hidden Ze responder
protects the other host. Kernel SPIs and increasing `packets-in` after a
protected-host ping distinguish installed forwarding from negotiated state.
<!-- source: demos/terminal/topics/ipsec/configure.tape -- sectioned live commit -->
<!-- source: internal/le/site/terminaldemo/validate_topic_ipsec.go -- proveTopicIPsecTraffic, requireTopicIPsecKernel -->

The failure changes only ESP to a cipher the responder does not offer.
`show vpn ipsec | limit peer responder` can still report established IKE with no
Child SA. `show log recent | limit level warn | match NO_PROPOSAL_CHOSEN | last 1 | yaml`
shows the latest refusal with `notify: NO_PROPOSAL_CHOSEN` and `peer: responder`
in the same entry's structured attributes, without unrelated warnings scrolling
it out of view. Empty dataplane
drift means the expected SA identities are present, not that a tunnel exists
or that every forwarding policy is installed. The repair restores the ESP
group, clears that peer's SAs and proves protected traffic again.
<!-- source: internal/component/ike/engine/fsm.go -- handleAuthResponse -->
<!-- source: internal/component/ike/cmd/show_dataplane.go -- handleShowVPNIPsecDataplaneDrift -->
<!-- source: demos/terminal/topics/ipsec/show.tape -- mismatch, diagnosis and recovery -->

For Junos operators, the equivalent observations are
[`show security ike security-associations`](https://www.juniper.net/documentation/us/en/software/junos/cli-reference/topics/ref/command/show-security-ike-security-associations.html)
for IKE and
[`show security ipsec security-associations`](https://www.juniper.net/documentation/us/en/software/junos/cli-reference/topics/ref/command/show-security-ipsec-security-associations.html)
for the installed IPsec SAs and SPIs.

### Demo: Find out why an encrypted tunnel stopped working

Internet Protocol Security (IPsec) protects packets between two networks. We’ll send a ping through an encrypted tunnel, change one encryption setting and use the logs to find the disagreement.

[Download the asciicast recording](../../../../assets/demos/ipsec.cast?v=6d6d00ce5a) · [Plain-text transcript](../../../../assets/demos/ipsec.txt?v=897917dc71)

Recorded with Ze a16790b4c3 in a Linux namespace lab using Ze recorder. Duration: 4 minutes 16 seconds.

```console
Native IKEv2 and Linux IPsec, configured live

Lab: shown Ze 172.30.0.1 initiates to a hidden Ze responder at 172.30.0.2.
Protected hosts 10.78.1.2 and 10.78.2.2 live behind different routers.
The shown daemon starts with no VPN configuration or XFRM interface.

$ ze-demo card topic-ipsec lab
$ ze-demo card topic-ipsec overview

In one SSH candidate, load topics/ipsec/1-ike.conf, 2-esp.conf, 3-peer.conf,
and 4-xfrm.conf with load file absolute merge. Review show | compare and
commit now. The sections define IKE, ESP, authenticated peer and selectors,
and the route through vpn-xfrm (if-id 42).

$ sshpass -e ssh ze-demo
ze> configure
ze# load file absolute merge topics/ipsec/1-ike.conf
ze# show | compare
ze# load file absolute merge topics/ipsec/2-esp.conf
ze# show | compare
ze# load file absolute merge topics/ipsec/3-peer.conf
ze# show | compare
ze# load file absolute merge topics/ipsec/4-xfrm.conf
ze# show | compare
ze# commit now
ze# exit
ze> exit

$ ze-demo card topic-ipsec proof
$ ze cli -c 'show vpn ipsec | status | no-more'
$ ze cli -c 'show vpn ipsec | no-more'
$ ze cli -c 'show vpn ipsec dataplane sa | no-more'
$ ze-demo run showcase-lab control vpn ping
$ ze cli -c 'show vpn ipsec | no-more'

The kernel SPIs must match the negotiated Child SA. The protected ping
must succeed and the same inbound SA's packets-in must increase.

Failure: load 5-mismatch.conf and commit. It changes only ESP to AES-128;
the far end offers AES-256. IKE can stay established while no Child SA exists.

$ ze-demo card topic-ipsec failure
$ sshpass -e ssh ze-demo
ze> configure
ze# load file absolute merge topics/ipsec/5-mismatch.conf
ze# show | compare
ze# commit now
ze# exit
ze> exit

$ ze-demo card topic-ipsec diagnosis
$ ze cli -c 'show vpn ipsec | limit peer responder | no-more'
$ ze cli -c 'show log recent | limit level warn | match NO_PROPOSAL_CHOSEN | last 1 | yaml | no-more'
$ ze cli -c 'show vpn ipsec dataplane sa | yaml | no-more'
$ ze cli -c 'show vpn ipsec dataplane drift | yaml | no-more'

The same log entry carries peer responder and notify NO_PROPOSAL_CHOSEN
under attributes beside the message that IKE remains established. An empty
drift result means the engine and kernel agree, not that a tunnel carries traffic.
Load 2-esp.conf, review and commit, then clear vpn ipsec sa peer responder.
Verify the new kernel SPIs, successful protected ping and increasing packets-in.
The shown Ze process is never restarted.

$ sshpass -e ssh ze-demo
ze> configure
ze# load file absolute merge topics/ipsec/2-esp.conf
ze# show | compare
ze# commit now
ze# exit
ze> exit
$ ze cli -c 'clear vpn ipsec sa peer responder | no-more'
$ ze-demo run showcase-lab control vpn ping
$ ze cli -c 'show vpn ipsec | no-more'
$ ze cli -c 'show vpn ipsec dataplane sa | no-more'
$ ze-demo card topic-ipsec recap

Vendor mapping: Junos show security ike security-associations reads IKE state;
show security ipsec security-associations reads the IPsec SAs and their SPIs.
https://www.juniper.net/documentation/us/en/software/junos/cli-reference/topics/ref/command/show-security-ike-security-associations.html
https://www.juniper.net/documentation/us/en/software/junos/cli-reference/topics/ref/command/show-security-ipsec-security-associations.html
https://www.juniper.net/documentation/us/en/software/junos/cli-reference/topics/ref/statement/security-edit-proposal.html
```


## Architecture

The IPsec stack is split across several packages:

| Package | Role |
|---|---|
| `internal/component/ike/wire` | IKEv2 wire format codec for RFC 7296 payloads |
| `internal/component/ike/crypto` | DH groups, PRFs, integrity, encryption, and key derivation |
| `internal/component/ike/transport` | UDP transport with NAT-T keepalives and port 4500 encapsulation |
| `internal/core/eap` | EAP-MSCHAPv2, EAP-TLS and EAP MD5-Challenge authentication |
| `internal/component/ike/engine` | IKE_SA_INIT, IKE_AUTH, CREATE_CHILD_SA, and INFORMATIONAL state machines for initiator and responder roles, rekeying, and DPD |
| `internal/component/ike/ipsec` | YANG schema, configuration, and validation |
| `internal/component/ike/dataplane` | Child SA and SPD programming (Linux kernel XFRM via netlink, and VPP via GoVPP under `ze_vpp`) |
| `internal/component/pki` | X.509 certificate and private-key store |

The IPsec engine is the `ike` plugin, and it runs inside the daemon only. The
`show vpn ipsec` and `clear vpn ipsec sa` commands, the `ipsec` health check and
the redistribution of tunnel routes work on what the engine holds in the
daemon's memory, so an engine in a process of its own would install live tunnels
that none of them sees. A configuration with `vpn { ipsec { } }` starts the
engine, and no `bus` block is needed. A commit refuses `process separate;` for
it, `ze doctor` reports an `external` block that runs it, and `ze plugin ike`
says why it stops. Each gives the `internal` endpoint to write, as in
`bus { endpoint ike { internal ike; } }`.

<!-- source: internal/component/ike/engine/register.go -- init, RunsInProcessOnly with no CLIHandler -->
<!-- test: test/ipsec/ipsec-engine-own-process-refused.ci -->

## Configuration

IPsec is configured under `vpn { ipsec { } }`. Named `ike-group` and `esp-group` blocks hold the IKE and ESP proposals and lifetimes. Each `site-to-site` peer references a group pair, sets its authentication, and binds to an XFRM interface for route-based forwarding. A peer's and `remote-access`'s `ike-group` and `esp-group` are leafrefs: commit, a SIGHUP reload and `ze config validate` refuse a name no group declares, naming the groups that exist, and the editor completes the names.

`vpn ipsec backend` selects which IPsec dataplane backend Ze programs:

- `kernel` (the default): programs Linux kernel XFRM states and policies via netlink.
- `vpp` (compiled in only with the `ze_vpp` build tag): programs VPP's IPsec SPD and SAD through GoVPP.

`vpn ipsec backend` must match `interface backend`. Under `interface backend vpp`, leaving `vpn ipsec backend` at `kernel` fails validate, commit, and reload with `set vpn ipsec backend vpp`. At daemon start, Ze leaves `vpn` off in memory and reports `doctor-dataplane-mismatch`. Under `interface backend kernel`, selecting `vpn ipsec backend vpp` is refused with `set vpn ipsec backend kernel`. Retired names such as `xfrm` and test-only backends such as `noop` are refused at validate, commit, reload, and start. In a build without `ze_vpp`, `vpn ipsec backend vpp` is refused as an absent optional provider. See [Features by Data Plane](../dataplane-features/index.md).

Under `vpn ipsec backend vpp`, `ze config validate`, commit, and reload enforce VPP's static capability limits:

- `interface backend vpp` (with `vpp { enabled true; }`) must be selected.
- `vpn ipsec interface <name>` must be set so Ze can bind VPP's single SPD to that WAN interface.
- `vpn ipsec unmatched` accepts `discard` (the default) or `bypass`, enforcing the final `catch-all` `IN` and `OUT` entries on that bound WAN SPD.
- Every peer must set `icmp-error-check false` (VPP does not perform RFC 4301 Section 6.2 ICMP error checks) and must not set `df-bit set`.
- Every `esp-group` must omit volume lifetimes (`life-bytes` and `life-packets`).

```ze-security-psk
vpp {
    enabled true;
}

interface {
    backend vpp;
    ethernet wan0 {
        unit default { ipv4 { address [ 198.51.100.2/30 ]; } }
    }
}

vpn {
    ipsec {
        backend   vpp;
        interface wan0;
        unmatched bypass;

        ike-group site-b-ike {
            lifetime 28800;
            proposal 1 { encryption aes256gcm; hash sha256; dh-group 14; }
        }

        esp-group site-b-esp {
            lifetime 3600;
            proposal 1 { encryption aes256gcm; }
        }

        site-to-site {
            peer site-b {
                ike-group        site-b-ike;
                esp-group        site-b-esp;
                local-address    198.51.100.2;
                remote-address   198.51.100.1;
                icmp-error-check false;
                traffic-selector 1 {
                    local  { prefix 10.2.0.0/24; }
                    remote { prefix 10.1.0.0/24; }
                }
                authentication {
                    mode              pre-shared-secret;
                    local-id          "198.51.100.2";
                    remote-id         "198.51.100.1";
                    pre-shared-secret "$9$encoded";
                }
            }
        }
    }
}
```

Always name a `traffic-selector` on a VPP policy-based peer too: VPP binds its IPsec policy
database to the WAN interface, so an unnamed peer draws `doctor-ipsec-tunnel-unnamed` warning
that clear traffic from the WAN to this router matches the inbound `PROTECT` entry and is
dropped while the tunnel is up (hosts behind the LAN are unaffected).
<!-- source: internal/component/ike/ipsec/yang/ze-ipsec-conf.yang -- vpn ipsec backend -->
<!-- source: internal/component/ike/engine/register.go -- init, DataPlaneSelector, ConfigNeeds -->
<!-- source: internal/component/ike/dataplane/register_vpp.go -- RegisterProduction, RegisterCapabilities -->
<!-- source: internal/component/ike/engine/config_verify_commit.go -- verifyStaticBackendCapabilities -->
<!-- source: internal/component/ike/engine/tunnel_hold_commit.go -- vppUnnamedTunnelWarnings -->
<!-- source: internal/component/config/dataplane_verdict.go -- evaluateDataPlaneVerdict -->

IPsec runs in the default instance only. Ze refuses an `interface` or a `vti bind` that names
an interface of a named [network instance](../network-instances/index.md), and a peer `local-address`
that only such an interface has.
<!-- source: internal/component/ike/ipsec/register_interface_use.go -- init -->

Two settings are accepted and have no effect: `key-exchange ikev1` still runs
IKEv2, and `close-action` is never read. Use a peer that speaks IKEv2.
<!-- source: internal/component/ike/ipsec/yang/ze-ipsec-conf.yang -- key-exchange, close-action -->

```ze-security-x509
pki {
    ca my-ca {
        certificate "<ca-certificate-der-base64>";
    }
    certificate my-cert {
        certificate "<device-certificate-der-base64>";
        private-key "<device-private-key>";
    }
}

vpn {
    ipsec {
        interface uplink;   # declared under the top-level interface block

        ike-group site-b-ike {
            key-exchange ikev2;
            lifetime     28800;
            proposal 1 {
                encryption aes256gcm;
                hash       sha256;
                dh-group   14;
            }
            dead-peer-detection { interval 30; timeout 120; }
        }

        esp-group site-b-esp {
            lifetime     3600;
            life-bytes   1073741824;
            life-packets 1000000;
            pfs          enable;
            proposal 1 { encryption aes256gcm; }
        }

        site-to-site {
            peer site-b {
                ike-group       site-b-ike;
                esp-group       site-b-esp;
                connection-type initiate;
                local-address   198.51.100.2;
                remote-address  198.51.100.1;
                authentication {
                    mode           x509;
                    remote-id      198.51.100.1;
                    certificate    my-cert;
                    ca-certificate my-ca;
                }
                vti { bind vti0; }
            }
        }
    }
}
```

Keep `remote-id` in every certificate peer. It ties the peer to one identity,
which its certificate must carry: here the address `198.51.100.1` in the
`subjectAltName`. Without it, any certificate that `my-ca` issued authenticates
as this peer.

When a peer's `remote-address`, a certificate URL, or an OCSP responder is
written as a hostname instead of an IP address, Ze resolves it strictly through
Ze's own DNS client (never `/etc/resolv.conf`). Configure `system name-server`
with an explicit `source-address` (or let DHCP/PPPoE/RA provide a learned
server); without a usable DNS server, resolution fails closed and raises
`doctor-dns-no-server` until a server is available.
<!-- source: internal/component/ike/engine/cycle_addr.go -- resolveRemoteFn -->
<!-- source: internal/component/ike/engine/respond_names.go -- lookupNameFn -->
<!-- source: internal/component/ike/engine/certurl.go -- certURLClient -->

Traffic selectors constrain which protected networks a peer negotiates.
Route-based forwarding also needs a route through the bound XFRM interface.
The generated [configuration reference](https://ze-software.net/release/master/reference/configuration/#interface/xfrm)
documents the XFRM interface leaves.
<!-- source: demos/terminal/topics/ipsec/3-peer.conf -- protected traffic selectors -->
<!-- source: demos/terminal/topics/ipsec/4-xfrm.conf -- XFRM interface and protected route -->

In the live demonstration, the route is `10.78.2.0/24` with
`next { interface vpn-xfrm {} }`. The empty next-hop entry is meaningful:
it selects the XFRM interface without a gateway or another leaf. The editor
records this as an owned entry, not as a side effect of configuring the nearby
interface leaves. It must survive the SSH candidate commit and appear in the
kernel routing table. Established IKE, installed SAs and an up XFRM interface
do not substitute for that route.
If the protected ping receives `Destination Net Unreachable` from the local
router, inspect the committed route and kernel route lookup before changing
selectors or proposals.
<!-- source: internal/component/cli/editor_draft.go -- writeThroughCreate -->
<!-- source: internal/component/cli/editor_create_entry.go -- creationReplayPlan -->

If the routes exist but a protected-host ping still loses every packet, compare
SA counters with the receiving router's `/proc/net/xfrm_stat` and
`show vpn ipsec dataplane policy`. Decryption alone is not forwarding. On Linux,
a tunnel needs a `fwd` PROTECT policy as well as `in` and `out`: the `fwd` policy
uses the inbound protected prefixes, tunnel endpoints, owner and XFRM `if-id`.
Ze installs and removes these together; this is not another configuration knob.

A receiving SA whose packet count increases while `XfrmInNoPols` increases
has decrypted packets rejected by a later policy lookup. In the live
demonstration, both routes and both SAs existed, but the receiving router had
only `in` and `out` policies at `if-id 42`. The missing `fwd` policy caused that
drop. A wildcard bypass at `if-id 0` does not satisfy a lookup at `if-id 42`.
Changing the traffic test to ping the router itself, disabling policy checks,
or adding a bypass would not repair protected-host forwarding.
<!-- source: internal/component/ike/engine/child.go -- childReceivePolicies, childInstalledPolicies, removeChildSAIncoming -->
<!-- source: internal/component/ike/dataplane/xfrm_linux.go -- RequiresForwardPolicy -->
<!-- source: internal/le/site/terminaldemo/validate_topic_ipsec.go -- requireTopicIPsecPolicies -->

## Which edits restart a tunnel

Committing a change to ANY leaf inside a `peer` block restarts that peer, and so does a
change to the `ike-group` or `esp-group` that peer names. The tunnel drops, Ze re-negotiates
it, and the new configuration is what the new IKE SA and its Child SA carry. There is no
list of leaves that count and leaves that do not: the whole peer configuration and both
resolved groups are compared, so a leaf that Ze gains in a later release restarts the tunnel
from the day it exists.

Rotating a cipher is the case worth naming, because it edits no peer block at all. A peer
holds the NAME of its groups and none of the crypto, so `ike-group IKE-1 { proposal 1 {
encryption ...` restarts every peer that names `IKE-1` and no other.

One edit does not restart the tunnel. When a peer's IKE SA is up with no Child SA, because
the two sides could not agree on ESP when it was established, a commit that changes only that
peer's `esp-group` keeps the IKE SA. Nothing is carrying traffic yet, so nothing runs under
the old settings; the new `esp-group` applies when the Child SA is created on that IKE SA,
with no reconnect. Change the `ike-group` or the `peer` block in the same commit, or make the
edit while a Child SA exists, and the peer restarts as above.

A commit that leaves a peer's block and its two groups unchanged does not touch that peer,
whatever else in the configuration moved. Adding a second peer, editing a firewall rule or
changing a log level leaves a running tunnel carrying traffic.

Three consequences are worth planning around:

- **A tunnel bounce is how a narrowing takes effect.** Narrowing a peer's
  `traffic-selector` list to stop carrying a prefix works, and it costs the tunnel a
  re-negotiation. RFC 7296 Section 2.9.2 leaves no other route: a Child SA cannot be
  narrowed in place.
- **Batch peer edits into one commit.** Three commits touching one peer bounce it three
  times. One commit carrying all three edits bounces it once.
- **A group is shared, so an edit to it bounces every peer that names it.** Give a peer its
  own group when you want to rotate its crypto without touching the others.

A commit is REFUSED when `interface` cannot supply an address and some peer uses
`local-address auto` (or a `respond` peer leaves `local-address` out). The transaction rolls back and every running tunnel keeps
carrying traffic, because applying that configuration would restart each of those peers
into a state that cannot bind. The error names the interface and how many peers depend on
it. Give those peers an IP `local-address`, or bring the interface up, then commit again. At
DAEMON START the same configuration is applied and the condition is logged instead: there
is no running tunnel to protect, and the peers that carry their own IP `local-address` still
come up.

<!-- source: internal/component/ike/engine/reconcile.go -- reconcilePeers, peerConfigChanged -->
<!-- source: internal/component/ike/ipsec/types.go -- SiteToSitePeer.Equal -->

## IKE features

| Feature | Detail |
|---|---|
| IKEv2, RFC 7296 | Full IKE_SA_INIT, IKE_AUTH, CREATE_CHILD_SA, and INFORMATIONAL exchange support |
| Role | Initiator or responder per peer through `connection-type initiate` or `respond` |
| Proposals | AES-CBC and AES-GCM 128/256 for the IKE SA and ESP; AES-CCM 128/256 with an 8, 12 or 16 octet ICV for the IKE SA only (RFC 5282), refused at commit in an `esp-group`; NULL encryption with an integrity algorithm for ESP only (integrity-only ESP, RFC 4303 Section 1), refused at commit in an `ike-group` (RFC 7296 Section 5); ESP-only `chacha20poly1305` with no hash, and legacy ESP `3des` with `hash sha1`; DH groups 14 (MODP 2048), 19 (ECP 256) and 20 (ECP 384); SHA-256/384/512 PRFs. ChaCha20, 3DES and SHA-1 remain unavailable for the IKE control channel |
| Authentication | Pre-shared key, X.509 certificates, EAP-MSCHAPv2, and EAP-TLS; Ze acts as the EAP authenticator in responder mode |
| NAT-T, RFC 3948 | Automatic NAT detection, UDP encapsulation on port 4500, and keepalives |
| DPD | Dead Peer Detection through INFORMATIONAL exchanges with configurable interval and timeout |
| Rekeying | On-wire CREATE_CHILD_SA rekeying for IKE and Child SAs, make-before-break installation, and collision handling |
| MOBIKE, RFC 4555 | Tunnel-mode endpoint movement as initiator or responder, with authenticated return-routability checks; requires the Linux atomic XFRM state-migration API |
| Denial-of-service | COOKIE challenge before a half-open slot is committed, and the INVALID_KE_PAYLOAD group retry |
| Dataplane read-back | `show vpn ipsec dataplane` reads the kernel SAD and SPD, and a drift check reports each Child SA the engine expects that the kernel does not hold. It does not check policies or report extra SAs |
| Virtual IP pool | A `respond` peer with `virtual-ip-pool` is leased a unique inner address from the named `remote-access pool` in IKE_AUTH (RFC 7296 Section 2.19), and its Child SAs name that address |

Prefer AES-GCM or ChaCha20-Poly1305 for new ESP deployments. `3des` and `sha1`
are explicit legacy interoperability choices, not defaults. ChaCha20-Poly1305
uses a 32-byte key plus a four-byte salt and a 16-byte tag. 3DES uses a 24-byte
key including DES parity; SHA-1 integrity uses a 20-byte key and a 12-byte ICV.
The fixed-size ciphers send no Key Length attribute. Linux XFRM and VPP have
explicit algorithm mappings; an unavailable backend algorithm fails installation,
never falls back to AES. The strongSwan scenarios `esp-chacha20poly1305` and
`esp-3des-sha1` prove both combinations with Ze as initiator and traffic in both
directions. No strongSwan scenario covers their rekey.

<!-- source: internal/component/ike/crypto/transform.go -- espOnlyEncryptionRegistry, espOnlyIntegrityRegistry -->
<!-- source: internal/component/ike/crypto/keys.go -- encKeyMaterialLen, prepare3DESKey -->

## MOBIKE endpoint movement

IPv4 tunnel peers negotiate MOBIKE automatically when the dataplane can migrate a
live ESP state without resetting its sequence number or replay window. The Linux
backend requires Linux 7.2's `XFRM_MSG_MIGRATE_STATE` API and `CONFIG_XFRM_MIGRATE`.
Kernels without that API, other backends and transport-mode peers do not advertise
MOBIKE; their existing IKE and IPsec behavior is unchanged.

The initiator keeps the configured responder address. If its local address disappears,
it selects the routed source address and sends an authenticated address update. The
responder accepts explicit updates from that initiator. Both roles require a matching
COOKIE2 return-routability response before moving the Child SA. The IKE and Child
SPIs, keys and inner traffic selectors remain the same. An invalid COOKIE2 closes the
IKE SA rather than installing an unverified path.

MOBIKE uses UDP 4500 even without a NAT. This alone does not enable outbound ESP-in-UDP;
the NAT detection result still controls ESP encapsulation. The per-peer
`nat-traversal` policy defaults to `allow`, preserving existing NAT tunnels.
Set `vpn ipsec site-to-site peer <name> nat-traversal` to `prohibit` to reject
translated paths. This protects the first IKE_AUTH and every address update with
`NO_NATS_ALLOWED`. A prohibiting peer also refuses an unprotected MOBIKE address
update from its correspondent; configure the corresponding prohibition there.
NAT detection remains active to detect forbidden translation, and UDP 4500
capability does not override the prohibition.

There is no separate MOBIKE enable leaf. An operator configuration edit, including
a NAT-policy change, restarts the peer. Mobility handles a live network address
change, not a configuration replacement.

<!-- source: internal/component/ike/engine/mobike.go -- negotiation, path selection and return routability -->
<!-- source: internal/component/ike/dataplane/dataplane.go -- TunnelMigrator -->

## IKEv2 responder role

Ze can act as an IKEv2 responder or initiator. A peer with `connection-type respond` waits for an unsolicited inbound IKE_SA_INIT from its configured `remote-address`, answers IKE_AUTH, and installs the first Child SA. `connection-type initiate`, the default, starts the exchange. The UDP transport always listens, so responder mode does not need a separate listen switch.

As responder, Ze authenticates with a pre-shared key, X.509 certificate, or EAP. For EAP it acts as the EAP-MSCHAPv2 or EAP-TLS server for a road-warrior client. It presents its own certificate or PSK first, runs the EAP method, and derives session keys from the EAP MSK.

A new inbound IKE_SA_INIT can proceed while an older established SA for the
same peer is still being maintained. Once the replacement authenticates, its
INITIAL_CONTACT notification tells the remote endpoint to discard the stale SA.
This lets a responder recover immediately after an operator clear or peer
restart instead of waiting for Dead Peer Detection.

<!-- source: internal/component/ike/engine/established.go -- owned SA routing -->
<!-- source: internal/component/ike/engine/auth.go -- INITIAL_CONTACT -->

The replacement takes over only once its Child SA is installed. If Ze refuses
that Child SA (no matching ESP proposal, traffic selectors it cannot accept),
the new IKE SA is held beside the old one and the old tunnel keeps carrying
traffic; the log names the refusal and its fix. The peer can still create the
Child SA on the replacement later, and the tunnel then moves onto it; it can also
delete the replacement, which leaves the old tunnel as it was. If the old IKE SA then ends
while the replacement still has no Child SA, Ze deletes the replacement and the
session reconnects.

A gateway can also reauthenticate a tunnel that Ze started (RFC 7296 Section
2.8.3 lets either end create the new IKE SA). An `initiate` peer accepts a new
IKE_SA_INIT while its IKE SA is established, and only from the address that SA
talks to; with no established SA it still refuses every unsolicited initiation.
The new IKE SA authenticates with the same peer configuration, and Ze moves the
tunnel onto it, new Child SA first, without reconnecting. A peer that
authenticates with EAP refuses it, because RFC 7296 says reauthentication then
has to come from the side that started the original IKE SA: set
`reauth_time = 0s` on a strongSwan gateway for such a peer. If the gateway's
reauthentication crosses Ze's own IKE SA rekey, or Ze's reconnect after it gave
the old SA up, Ze keeps the IKE SA the gateway started and deletes its own, in
whichever order the two complete, so one tunnel remains.

<!-- source: internal/component/ike/engine/reauth_receive.go -- matchReauthenticatingPeer, adoptPeerStartedSuccessor, relinquishToSuccessor -->
<!-- source: internal/component/ike/engine/responder.go -- finishResponderEstablish -->


```ze-security-psk
vpn {
    ipsec {
        interface uplink;
        ike-group IKE-PSK {
            key-exchange ikev2;
            proposal 1 { encryption aes256gcm; hash sha256; dh-group 14; }
        }
        esp-group ESP-PSK {
            pfs enable;
            proposal 1 { encryption aes256gcm; }
        }
        site-to-site {
            peer swan {
                ike-group       IKE-PSK;
                esp-group       ESP-PSK;
                connection-type respond;
                local-address   172.28.0.2;
                remote-address  172.28.0.3;
                traffic-selector 1 {
                    local  { prefix 10.2.0.0/24; }
                    remote { prefix 10.1.0.0/24; }
                }
                authentication {
                    mode              pre-shared-secret;
                    local-id          "172.28.0.2";
                    remote-id         "172.28.0.3";
                    pre-shared-secret "$9$encoded";
                }
            }
        }
    }
}
```

For a road-warrior EAP server, set `authentication { mode eap-mschapv2 }`, `eap-tls` or `eap-md5`, then reference a device `certificate` and `ca-certificate` from the PKI store. Configure the client as a `site-to-site` peer. Read the EAP MD5-Challenge section below before you select `eap-md5`.

A `remote-access pool` serves the `site-to-site` peers whose `virtual-ip-pool` leaf
names it. Such a peer must use `connection-type respond` and send a CFG_REQUEST in
IKE_AUTH: Ze leases it an inner address no other live peer holds (RFC 3948 Section
5.1), answers with a CFG_REPLY carrying the address and the pool's DNS servers, and
narrows every Child SA the peer asks for to the address. A Child SA Ze asks for on
that IKE SA, a rekey included, proposes only that address for the peer's side, and
an answer naming a wider one is refused. The peer's proposed inner
selector must contain that address, as a strongSwan client's 0.0.0.0/0 does: a
Child SA proposing only other addresses is refused with TS_UNACCEPTABLE, because
the answer may only narrow what the peer proposed. A bound peer that asks for no
address is refused its Child SA with FAILED_CP_REQUIRED, and one Ze cannot serve
with INTERNAL_ADDRESS_FAILURE; both keep the IKE SA. The address returns to the
pool when the IKE SA ends, and the same peer gets it back on reconnect while it is
free. `show vpn ipsec` lists it under `virtual-ip`. Admission of clients from
unconfigured sources and the `eap-user` list are not served yet, so an `eap-user`
authenticates nobody.

A peer bound to no pool keeps the inner source it proposes when its
configuration names no remote traffic selector. Ze still never gives two peers
tunnels that one packet could be sent into (RFC 3948 Section 5.1). When a peer
proposes inner selectors that overlap a live tunnel of another peer, those
selectors are left out of the answer, and when nothing is left the peer gets
TS_UNACCEPTABLE: its IKE SA stays up with no Child SA, and Ze logs a warning that
names both peers, both selector pairs and the fix. The first peer to hold the
address keeps it until its tunnel goes away. The fix is to configure disjoint
remote prefixes (`set vpn ipsec site-to-site peer <name> traffic-selector <n>
remote prefix <prefix>`), to bind the peer to a pool (`set vpn ipsec
site-to-site peer <name> virtual-ip-pool <pool>`), or, for an overlap you
configured on purpose, to give one of the two peers a different priority (`set
vpn ipsec site-to-site peer <name> policy-priority <n>`). A leased address
counts like any other, so keep pool ranges disjoint from other peers' remote
prefixes.

When Ze is the side that asks for the Child SA and the tunnel the responder
answers with overlaps another peer's, Ze refuses the answer itself. It deletes the
Child SA pair it just negotiated, keeps the IKE SA with no Child SA, and asks
again 30 seconds later, doubling the wait after each refusal up to 300 seconds.
The warning it logs names the fix, which is the same as above without the pool,
since a pool is the responder's to lease.

The same happens when Ze is the side that started the IKE SA and cannot install
or bind the Child SA it negotiated in IKE_AUTH: the kernel refused the install
(a transform it lacks, or a container started without `/dev/net/tun` for a
Child SA that must receive both ESP forms), the peer's `vti` binding names no
XFRM interface, or Ze could not build the Child SA at all (its esp-group holds no
proposal Ze can use, or its keys could not be derived). Ze deletes the Child SA pair, keeps the IKE SA with no Child SA,
and asks again 30 seconds later, doubling the wait after each refusal up to 300
seconds. The warning repeats only at each retry, and it carries the fix the
refusal names, such as `--device /dev/net/tun` for the missing device. The first
attempt after the cause is gone installs the Child SA with no restart.

<!-- source: internal/component/ike/engine/established.go -- runEstablished, the errChildInstall and errChildBinding arm, and the build-failure arm -->
<!-- source: internal/component/ike/engine/child.go -- createFirstChildSA -->
<!-- source: internal/component/ike/engine/create_child.go -- errChildProposal, errChildKeying -->
<!-- source: internal/component/ike/engine/create_child.go -- childCreateSchedule, childCreateFirst, childCreateMax, childInstallRefusedFix, finishChildCreate -->

`show doctor` reports each peer whose Child SA this node refused after the peer
accepted it, under `doctor-ipsec-child-install-refused` (check
`ipsec-child-install`): the peer, when, the cause, the next attempt and the fix.
The row clears once a Child SA installs, whichever exchange installs it.

<!-- source: internal/component/ike/engine/doctor_child_install.go -- recordChildRefused, childInstallFindings, childInstallRefused -->
<!-- source: internal/component/ike/engine/reconcile.go -- setChildSA -->
<!-- test: internal/component/ike/engine/doctor_child_install_test.go TestChildInstallFindings -->
<!-- test: internal/component/ike/engine/doctor_child_install_test.go TestRecordChildRefusedClearsOnInstall -->

A tunnel keeps its selectors until its kernel policies are gone, not only until
the tunnel ends. If Ze cannot remove a policy when a tunnel ends, after a
transient netlink error for example, the policy can still send packets into the
old tunnel, so its selectors stay reserved and a peer proposing an overlapping
tunnel is refused. The warning lists, for each policy left, the command that
removes it in the dataplane's own tool: `ip xfrm policy delete ...` on the Linux
kernel, `vppctl ipsec policy del ...` on VPP. Ze tries the removal again each time a peer proposes a tunnel
and each time a configuration is committed, and releases the selectors as soon
as the policies are gone. Running the listed commands lets the next proposal
succeed, and restarting Ze is the last resort. The refusal names no
configuration of the peer that held the tunnel, which may no longer exist.

Remote prefixes that you configure on two peers, and that each peer negotiates
exactly as written, may overlap only when the two peers have different
`policy-priority` values: you ordered them, and the lower value decides which
tunnel a packet takes (RFC 4301 Section 4.4.1). At one value, the default 2000
on both for example, nothing orders them, so the second peer to establish is
refused like an unconfigured one. An overlap a peer chose by narrowing inside a
configured selector, to a smaller prefix, one protocol or one port, is refused at
any priority. Route-based peers on distinct XFRM interfaces never conflict.

The same rule covers a peer in transport mode. Its connection is held from its
own address to Ze's, so a tunnel that another peer negotiates around that
address, for example an unbound peer proposing `198.18.0.9/32` to `0.0.0.0/0`
while a transport-mode peer runs from 198.18.0.9, is refused, and so is a
transport-mode connection inside a tunnel another peer already holds, whichever
of the two comes first. The warning names both peers, and the fix is on the
tunnel peer: remote prefixes that leave out the transport-mode peer's address,
or a pool. Where the overlap is on purpose, different `policy-priority` values
order the two, exactly as for two tunnels, when the tunnel is exactly a traffic
selector you configured on the tunnel peer, both sides, and the transport-mode
connection runs exactly from that peer's `remote-address` to its `local-address`,
for every protocol and port. A transport-mode peer that narrows its proposal to
one protocol or one port, on its own address or on Ze's (`198.18.0.9/32` to
`192.0.2.1/32` TCP port 80 for example), chose that itself, and is refused at any
priority. The refusal names the traffic selector that would order the connection,
both prefixes at the connection's own addresses, /32 for IPv4 and /128 for IPv6. A host-to-host
transport-mode peer at 198.18.0.9 beside a full-tunnel peer configured with
`0.0.0.0/0` on both sides is therefore served at two different priorities, and
refused at one. A transport-mode peer whose `remote-address` or `local-address`
is a DNS hostname is ordered only by a traffic selector you configured on it. Two
transport-mode peers that overlap, two clients behind one NAT for example, are
refused by the dataplane instead (RFC 3948 Section 5.2).

strongSwan protects the same case differently: its default `remote_ts` is
`dynamic`, the peer's observed address, so a client behind a NAT that proposes
its private address gets no tunnel at all without a pool. Ze serves every
client whose inner address is free, and refuses only the one that would share
an address with another peer.

<!-- source: internal/component/ike/engine/cp.go -- assignVirtualIP, buildCFGReply, substituteVirtualIP -->
<!-- source: internal/component/ike/engine/ts_narrow.go -- narrowSelectors -->
<!-- source: internal/component/ike/engine/inner_selectors.go -- dropForeignInnerOverlaps, innerSelectorConflict -->
<!-- source: internal/component/ike/dataplane/policy_owner.go -- claim -->
<!-- source: internal/component/ike/engine/virtual_ip.go -- virtualIPState.reload builds every pool -->

Every EAP mode and X.509 needs a `ca-certificate`. The daemon refuses a remote
certificate it cannot chain to that anchor. A certificate with no trust anchor
authenticates nobody: any self-signed certificate that carries a valid signature
would pass. RFC 7296 Section 2.16 requires EAP to run with a public-key
authentication of the responder, and the anchor is what makes that signature
attributable.

`ca-certificate` holds one anchor, not a path. A two-level authority therefore
needs the peer to send its intermediate certificates. RFC 7296 Section 3.6 puts
the peer certificate first, and Ze reads every later CERT payload as a link
toward the anchor. Ze sends its own chain the same way: the `certificate` entry
first, then the intermediate that PKI entry carries. A refusal names the anchor
and the number of intermediate certificates the peer supplied.

The signature method follows the peer. Ze announces RFC 7427 signature
authentication in every IKE_SA_INIT, and a peer that announces it too gets an
RFC 7427 Digital Signature (method 14). A peer that does not, such as strongSwan
with `charon.signature_authentication = no`, gets the method that fits Ze's
certificate key: RSA Digital Signature (method 1, SHA-1) for an RSA key, and
ECDSA-256, ECDSA-384 or ECDSA-521 (methods 9, 10, 11) for an ECDSA key on P-256,
P-384 or P-521. An Ed25519 or Ed448 key signs under RFC 7427 only, as RFC 8420
defines it: Ze announces the Identity hash in every IKE_SA_INIT, and when the
peer announces it too (strongSwan does with its openssl plugin, and for Ed25519
with its curve25519 plugin too) Ze signs the AUTH octets whole with pure Ed25519
or pure Ed448. A peer that does not announce Identity, or sends no notify at all,
cannot be signed for with an EdDSA key, and the IKE_AUTH fails with a message
naming the peer: use an ECDSA or RSA certificate for it. Ze verifies all of these
methods from the peer, Ed25519 and Ed448 included. An Ed448 certificate must be
issued by an RSA, ECDSA or Ed25519 CA: Ze cannot check a chain whose CA signs
with Ed448.
A ze started with `GODEBUG=fips140=only` refuses method 1, because Go refuses
SHA-1 signatures in that mode: enable RFC 7427 on the peer instead.
<!-- source: internal/component/ike/engine/auth_legacy.go -- computeLegacySignatureAuth, signLegacyRSAAuth, verifyLegacyRSAAuth -->
<!-- source: internal/component/ike/engine/auth_signature_scheme.go -- selectSignatureAlgorithm, announcedHashAlgos -->
<!-- source: internal/component/ike/engine/register_signature_eddsa.go -- chooseEd25519Signature, signEd25519, verifyEd25519 -->
<!-- source: internal/component/ike/engine/register_signature_ed448.go -- chooseEd448Signature, signEd448, verifyEd448 -->
<!-- source: internal/component/ike/engine/auth_ecdsa.go -- signECDSAAuth -->

### What a peer certificate must allow

Ze refuses a peer certificate issued for another purpose, as RFC 4945 requires.
The rules apply to the peer's own certificate, not to its CAs:

| Extension in the peer certificate | Accepted when |
|-----------------------------------|---------------|
| no extendedKeyUsage | always |
| extendedKeyUsage | it names id-kp-ipsecIKE (1.3.6.1.5.5.7.3.17) or anyExtendedKeyUsage, beside any other purpose |
| no keyUsage | always |
| keyUsage | it sets digitalSignature or nonRepudiation |

A certificate whose extendedKeyUsage names only TLS purposes is refused. This
includes a Let's Encrypt certificate (serverAuth, and on older ones
clientAuth), and strongSwan's recipe for Windows clients,
`pki --issue --flag serverAuth --flag ikeIntermediate`. strongSwan and
libreswan accept such a peer, so a tunnel that worked against them can fail
against Ze. The refusal names the extension found. To fix it, reissue the peer
certificate with no extendedKeyUsage, or add id-kp-ipsecIKE to it. With
openssl, put this line in the extension file given to `openssl x509 -req
-extfile` or `openssl ca -extfile`:

```text
extendedKeyUsage = 1.3.6.1.5.5.7.3.17
```

Add `serverAuth` after a comma when the same certificate also serves a Windows
client. strongSwan's `pki --issue` cannot write id-kp-ipsecIKE: the extended key
usages its `--flag` option writes are serverAuth, clientAuth, ikeIntermediate,
ocspSigning and msSmartcardLogon only. Issue that certificate with openssl, or with
strongSwan and no `--flag`, which writes no extendedKeyUsage.
<!-- source: internal/component/ike/engine/cert_payload.go -- getRemoteCert -->

Ze also holds the CAs on the peer's chain to these rules of RFC 5280:

| On the peer's chain | Refused when |
|---------------------|--------------|
| A CA certificate with a keyUsage extension | it does not set keyCertSign, or, for a CA with a `crl`, cRLSign. An extension that sets no bit is refused too |
| A CA that constrains mail addresses | a certificate below it has a mail address the CA does not allow, in its subject or in its subject alternative name |
| A CA that constrains URIs | a certificate below it has a URI on a host the CA does not allow, or a URI whose host is an IP address or a single label, such as `https://router/` |

For mail addresses and URIs, a permitted name of `example.net` covers that host
alone. To permit the hosts below it, the CA certificate needs `.example.net`.

A CA with no keyUsage extension and no name constraints is not affected. The
refusal names the certificate, the CA and what to reissue. The same rules apply
to EAP-TLS and to the certificates in the `pki` block, so a commit refuses a
`pki certificate` whose own chain breaks one. It also refuses a `pki ca` whose
keyUsage extension sets no bit.
<!-- source: internal/core/certpath/certpath.go -- Conforming, CheckCRLIssuer, coversHost -->
<!-- source: internal/component/pki/config.go -- parseCACert -->

### Revoking a peer certificate

Ze checks a certificate peer against the revocation lists in the PKI store. To
revoke a peer certificate, add the list its CA published to the `crl` of the
`pki ca` entry that holds that CA:

```ze-security-crl
pki {
    ca corp-root {
        certificate "<ca-certificate-der-base64>";
        crl "<ca-crl-der-base64>";
    }
}
```

Ze then checks every certificate on the peer's chain, except the trust anchor,
against the lists of each `pki ca` entry whose certificate is on that chain. A
peer whose certificate is on a list is refused, and the log names the
certificate, its serial number and the CA that revoked it. When the peer's
certificate comes from an intermediate CA that the peer sends in its CERT
payloads, add that intermediate as a `pki ca` entry with its own `crl`. It
needs no other reference: Ze finds it on the chain.

Once any `ca` on the chain holds a list, the check is strict. A certificate
whose issuer has no current list is refused, so publish a fresh list before the
`nextUpdate` of the one in the config passes. A list with a critical extension
Ze cannot process (a delta CRL, an issuing distribution point) answers nothing
and refuses the same way. When no `ca` on the chain holds a list, the peer
authenticates and Ze logs a warning that its revocation status was not
checked. Ze fetches no list from a CRL distribution point and asks no OCSP
responder for an IKE peer.
<!-- source: internal/component/pki/store.go -- CAEntriesFor -->
<!-- source: internal/core/eap/revocation.go -- VerifyChainsNotRevoked, crlSet.currentListFrom -->

An `eap-tls` peer whose EAP-TLS client sends its certificate without the
intermediate that issued it can still authenticate. Store that intermediate as a
PKI `ca` entry and name it in `intermediate-certificate`, a list. When Ze is the
EAP-TLS authenticator, it builds the client's path from the certificates the
client sent plus this list, anchored at `ca-certificate` only: an intermediate
completes a path and never ends one. On TLS 1.3 the client certificate's
revocation status must be read, so give the intermediate entry its own `crl`.
RFC 5216 Section 5.3 asks the authenticator to obtain the intermediates a path
needs. Ze does not fetch them from the Authority Information Access URL, so
that SHOULD is not met; this list is the pre-configuration the same section
names for a server that cannot retrieve them.

```ze-security-responder
pki {
    ca corp-root {
        certificate "<ca-certificate-der-base64>";
        crl "<ca-crl-der-base64>";
    }
    ca corp-sub {
        certificate "<intermediate-certificate-der-base64>";
        crl "<intermediate-crl-der-base64>";
    }
}
vpn ipsec site-to-site peer branch {
    connection-type respond
    authentication {
        mode eap-tls
        certificate ze-server
        ca-certificate corp-root
        intermediate-certificate corp-sub
        allowed-identities "*.branch.example.com"
    }
}
```

Commit and reload refuse a name that is not a PKI `ca` entry (as does
`ze config validate`, because the leaf-list is a `ze:reference "pki-ca"`), an
entry that holds no CA certificate, and the list on a peer whose mode is not
`eap-tls`, where nothing would read it.

<!-- source: internal/component/pki/pkiref/reference.go -- CAReferenceSource -->
<!-- source: internal/component/ike/ipsec/validate.go -- ValidateIntermediateRefs -->
<!-- source: internal/core/eap/client_chain.go -- clientChainVerifier.verify -->
<!-- source: internal/component/ike/engine/responder_eap.go -- eapTLSServerConfig reads intermediate-certificate -->

Ze refuses a config that names no `ca-certificate` at commit, at reload and
under `ze config validate`.

<!-- source: internal/component/ike/ipsec/validate.go -- ValidatePKIRefs -->
<!-- source: internal/component/ike/engine/config.go -- validateIPsecSections is the ike plugin's OnConfigVerify body -->
<!-- source: internal/component/ike/engine/auth.go -- getRemoteCert -->

## Pre-shared secret encoding

`pre-shared-secret-encoding` reads the secret as `ascii`, the default, or as `hex`. RFC
7296 Section 2.15 requires the management interface to accept both. Use `hex` for a secret
that holds non-printable octets.

The encoding is stated and is never guessed from the value. A secret such as
`abcdef0123456789` is valid ASCII and valid hex. A daemon that read the value to decide
would silently reinterpret a deployed secret. A `hex` value with an odd length or a
non-hexadecimal character is refused at commit rather than read as ASCII.

The at-rest `$9$` obfuscation is unwrapped first, so a hex secret can also be stored
obfuscated.

<!-- source: internal/component/ike/ipsec/config.go -- parsePreSharedSecret -->

## Remote identity

`remote-id` is the identity Ze expects the remote endpoint to assert. When it is
set, Ze enforces it twice on every authentication.

| Check | What it compares | Refusal |
|-------|------------------|---------|
| Policy | The IDi or IDr payload the peer sent against `remote-id` | Every authentication mode |
| Certificate | The same asserted identity against the remote certificate | Certificate modes only |

The certificate check is the half that matters when one authority issues to
several clients. The chain proves the authority issued the certificate. It does
not prove the certificate speaks for this peer, because the peer chooses the
identity its signature covers. Without the second check any client of that
authority authenticates as any peer.

A subject alternative name binds. The subject common name binds only when the
certificate carries no alternative name extension at all. The two fields do not
carry the same attestation: X.509 name constraints on a `dNSName` reach the
alternative names and never the subject common name. An authority that permits only
`dNSName .branch.example.com` leaves the common name free, so a common name read
after a present alternative name would defeat that constraint.

The value you configure picks the field. An address `remote-id` binds against
the address alternative names alone, never against a domain name that spells the
same address. Certificate authorities issue an address alternative name under a
tighter policy than a name, and this stops the peer from choosing the weaker
field.

Ze compares six identity types: `ID_IPV4_ADDR`, `ID_IPV6_ADDR`, `ID_FQDN`,
`ID_RFC822_ADDR`, `ID_KEY_ID`, and `ID_DER_ASN1_DN`. A domain name and a mail
address compare with the ASCII letters folded. An address compares as an address,
so the encoding does not matter. A distinguished name compares in RFC 4514 string
form, and it binds against the certificate subject octet for octet. A peer that
asserts `ID_DER_ASN1_GN` is refused, because Ze compares no general name.

A `local-id` written as a distinguished name is still refused at commit. Ze
derives the type it SENDS from the shape of the value, and that derivation has no
`ID_DER_ASN1_DN` form.

### One peer, or a set of peers

A `remote-id` can name one peer or a group of them. RFC 4301 Section 4.4.3.1
requires both forms of Peer Authorization Database entry. Write a group with the
hierarchy separator in front. Such an entry admits the identities BELOW it and
never the entry text itself.

| You write | It admits |
|-----------|-----------|
| `vpn.example.com` | that name alone |
| `.example.com` | `vpn.example.com`, `gw.branch.example.com` |
| `gateway@example.com` | that address alone |
| `@example.com` | `gateway@example.com` |
| `CN=hq,O=Example` | that distinguished name alone |
| `,ST=MA,C=US` | every distinguished name whose top RDNs are `ST=MA,C=US` |
| `10.0.0.1` | that address alone |
| `10.0.0.0/24` | every address in the block |

RFC 4514 renders the most significant RDN last, so a distinguished-name group is
written with the top of the tree at the end and a leading comma in front. An
address group takes the same CIDR prefix a traffic selector takes. `ID_KEY_ID`
is always compared exactly: an opaque octet string has no hierarchy, so a
leading `.` or `@` in one is content.

Substring matching is not offered. `.example.com` refuses `notexample.com`, and
it refuses the bare `example.com` too. Write the apex exactly when you mean it.

**A group never widens what one certificate proves.** The certificate check
above still binds the identity the peer ASSERTED, so a peer admitted by
`.example.com` must hold a certificate that carries its own name. A `local-id`
that names a group is refused at commit, because Ze asserts exactly one identity
and would send the pattern text verbatim.

RFC 7296 Section 4 requires that you can configure Ze to accept a PKIX peer whose
identity is `ID_KEY_ID`. An opaque key id matches no certificate field, so Ze
cannot derive that binding and denies it by default. Set `remote-id-type key-id`
to state that the chain to `ca-certificate` plus the exact key id IS the binding
you intend.

`remote-id-type` also pins ONE identity type for the peer. Without it a text
`remote-id` accepts `ID_FQDN`, `ID_RFC822_ADDR` and `ID_KEY_ID` alike. All three
compare as text. Set `remote-id-type rfc822-address` when you know the value is a
mail address. Ze then refuses a peer that asserts `ID_FQDN` with the same text.

The leaf governs what Ze ACCEPTS. The type Ze sends still follows `local-id`.

**An unset `remote-id` runs neither check.** Every certificate the configured
authority issued then authenticates as this peer. Ze logs a warning that names
the peer and the identity it accepted. Set `remote-id` whenever the authority
issues to more than one client.

<!-- source: internal/component/ike/engine/remote_id.go -- checkRemoteIdentity, certificateCarriesIdentity, assertedIdentity, hasSubjectAltName, configuredClass, subtreeMatches, addressEntryMatches -->
<!-- source: internal/component/ike/engine/cert_payload.go -- getRemoteCert, storeRemoteCerts, buildCertPayloads -->
<!-- source: internal/component/ike/ipsec/validate.go -- ValidateIdentities -->

## Certificate chain length

`certificate-count` bounds the X.509 chain in both directions. It is the most
certificates Ze sends for the peer, and the most it accepts from it. RFC 7296
Section 3.6 sets that figure at four, and the default is four, so a peer you never
configure gets the conformant behaviour.

A peer that sends more than the bound is REFUSED. Ze does not truncate the chain.
A silent trim hides from you that the limit was reached. It also makes the
surviving certificates depend on the order the peer chose.

Name the intermediates on the PKI certificate entry, in order from the issuer of
your device certificate toward the trust anchor. Ze refuses at commit a peer whose
`certificate-count` is smaller than the chain its PKI entry holds.

<!-- source: internal/component/ike/engine/cert_payload.go -- storeRemoteCerts, localCertChain -->
<!-- source: internal/component/ike/ipsec/validate.go -- ValidateCertificateChains -->

## Hash and URL certificates

`hash-and-url` replaces the certificate on the wire with a 20-octet SHA-1 hash and
a URL that resolves to it (RFC 7296 Section 3.6). It keeps IKE messages short. Set
`certificate-url` to the http URL where you publish this device's certificate.

**The leaf defaults to false, and that default is a security property.** Resolving
a URL a peer sends makes an outbound request on behalf of a peer that is NOT yet
authenticated. Ze must fetch the certificate before it CAN authenticate the
peer. With the leaf false Ze advertises nothing, a conforming peer
sends no such payload, and Ze drops one from a peer that sends it anyway.

When you enable it, the lookup is bounded:

| Control | Bound |
|---------|-------|
| Scheme | `http` only. Every other scheme is refused before any name resolution |
| Response size | 64 KiB |
| Total timeout | 5 seconds |
| Redirects | None. A redirect is refused |
| Destination | Loopback, private, link-local, multicast and metadata addresses are denied |
| Hash | The SHA-1 is verified BEFORE any parser reads the fetched bytes |
| Cache | Keyed by the hash, never by the URL |

Use `certificate-url-allow` to permit a destination the deny list refuses. The
leaf uses `policy:address-member`, so it accepts canonical IPv4 and IPv6 CIDR
prefixes, bare host addresses (normalized to `/32` or `/128`), `@<name>`
references to static CIDR `policy address-group` definitions, and lone `none`.
An empty placeholder group is accepted beside real members, while an all-empty
list is refused. Explicit prefixes with host bits set are refused with the
network address as the fix. Writing `none` or a group holding `none` adds no
private-destination exception while public destination checks stay unchanged.
Setting `certificate-url-allow` requires `hash-and-url true` and is refused when
`hash-and-url` is false. Run `ze doctor` to check a configured `certificate-url`
using the same resolved exceptions.

<!-- source: internal/component/ike/ipsec/config_auth_policy.go -- parseCertificatePolicy -->
<!-- source: internal/component/ike/engine/certurl.go -- fetchHashAndURL, certURLDenied, certURLClient -->
<!-- source: internal/component/ike/engine/certbundle.go -- encodeCertBundle, decodeCertBundle -->
<!-- source: internal/component/ike/engine/doctor_certurl.go -- checkIPsecCertURL -->

## EAP-TLS certificate identity authorization

Both EAP-TLS roles verify the remote certificate chain and authorize the certificate identity.
RFC 5216 Section 5.2 sets Peer-Id and Server-Id from the `subjectAltName` extension when present.
Ze checks Subject Common Name only when the certificate has no `subjectAltName` extension.

`ze config validate`, commit, and reload fail closed when an `eap-tls` peer has no identity constraint.
Both `allowed-identities` and `server-identity` are refused on non-`eap-tls` peers and on the wrong `connection-type`.

### Authenticator `allowed-identities` (`connection-type respond`)

An EAP-TLS responder peer MUST set `allowed-identities` to authorize client certificates (RFC 5216 Section 5.3).
A client certificate passes when any configured entry matches any extracted SAN entry.

| Form | Example | Match rule |
|------|---------|------------|
| Exact DNS name | `swan-eap-client` | Case-insensitive ASCII exact match on `dNSName` SAN |
| Single-label DNS wildcard | `*.branch.example.com` | One DNS label before `.branch.example.com` (RFC 2818 Section 3.1) |
| Exact NAI | `alice@example.com` | Case-insensitive ASCII exact match on `rfc822Name` or UPN SAN |
| NAI realm | `@example.com` | Any non-empty username in realm `example.com` |
| Exact IP address | `192.0.2.10` | Exact match on `iPAddress` SAN alone |
| Exact URI | `spiffe://corp.example/node/1` | Exact octet match on URI SAN alone |
| Explicit allow-any | `*` | Accepts any valid CA-signed client with a non-empty identity |

Use `*` alone when you opt in to all certificates from `ca-certificate`.
Commit refuses `*` beside any other entry so no rule becomes dead configuration.

### Peer `server-identity` (`connection-type initiate`)

An EAP-TLS initiator peer verifies the authenticator certificate under RFC 2818 Section 3.1.
Set `server-identity` to an exact IP address, DNS hostname, or `user@realm` NAI without wildcards.

```ze-security-initiator
vpn ipsec site-to-site peer hq {
    connection-type initiate
    remote-address 198.51.100.1
    authentication {
        mode eap-tls
        certificate ze-client
        ca-certificate corp-root
        server-identity "vpn.example.com"
    }
}
```

When `server-identity` is unset, Ze uses `remote-address` only if it is an unambiguous multi-label FQDN such as `vpn.example.com`.
An IP literal, single-label name, or empty `remote-address` requires an explicit `server-identity`.

On a mismatch, either role sends a fatal TLS `bad_certificate` alert and closes the handshake.
Resumed TLS 1.3 sessions re-check certificate identity against the cached leaf, and policy edits invalidate cached tickets.
Each completed EAP-TLS exchange logs `peer-id` on the responder or `server-id` on the initiator.
Run `ze doctor` to detect an unvalidated startup config that lacks an EAP-TLS identity constraint (`doctor-ipsec-eap-tls-identity`).

<!-- source: internal/core/eap/identity.go -- ParseAllowedIdentity, ParseServerIdentity, IsUnambiguousFQDN, authorizePeerCertificate, verifyServerCertificate -->
<!-- source: internal/core/eap/peer.go -- startTLSClient -->
<!-- source: internal/core/eap/peer_chain.go -- serverChainCheck.verifyPeerCertificate, serverChainCheck.verifyConnection -->
<!-- source: internal/component/ike/ipsec/validate.go -- ValidateEAPTLSIdentities, ValidatePeerEAPTLSIdentity -->
<!-- source: internal/component/ike/engine/responder_eap.go -- eapTLSServerConfig -->
<!-- source: internal/component/ike/engine/fsm.go -- buildPeerTLSConfig -->
<!-- source: internal/component/ike/engine/resumption.go -- recordEAPTLSAuthentication -->
<!-- source: internal/component/ike/engine/doctor_eap_tls_identity.go -- checkIPsecEAPTLSIdentity -->

## A second authentication round (RFC 4739)

A site-to-site peer can authenticate twice in each direction: for example a
device certificate first, then a pre-shared key that belongs to a user or to a
third party behind the gateway. The first round is the `authentication` block
you already have. This excerpt adds `second-round` to an existing peer. Keep its
IKE and ESP groups, name your configured certificates and replace both secrets.

```ze-second-round
vpn ipsec site-to-site peer branch-1 {
    authentication {
        mode x509
        local-id ze-device.example.com
        remote-id 192.0.2.1
        certificate ze-device
        ca-certificate site-ca
        second-round {
            local {
                mode pre-shared-secret
                pre-shared-secret <secret>
                id ze-user.example.com
            }
            remote {
                mode pre-shared-secret
                pre-shared-secret <secret>
                id gateway-user.example.com
            }
        }
    }
}
```

`local` is the credential Ze proves in its second round, and `remote` the one
it requires from the peer. Either can be left out. Each round runs in its own
IKE_AUTH exchange and signs over its own identity, and the tunnel comes up only
once every configured round has succeeded. A round is `mode pre-shared-secret`
or `mode x509`; an x509 round names its own `certificate` (local) or
`ca-certificate` (remote).

| Situation | What Ze does |
|-----------|--------------|
| The peer asks for a round that `second-round remote` does not configure | Refuses with AUTHENTICATION_FAILED |
| `second-round remote` is set and the peer finishes without that round | Refuses with AUTHENTICATION_FAILED, and the log names the leaf |
| The peer asks for a third round | Refuses with AUTHENTICATION_FAILED. Ze runs at most one extra round each way |
| `second-round local` is set and the peer does not announce RFC 4739 support | Completes with the first round alone, and logs one warning naming the leaf to remove |

Commit refuses a second round on a peer whose first round is an EAP method, a
round of mode pre-shared-secret with no secret, a local x509 round with no
certificate, and a remote x509 round with no `ca-certificate`. It also refuses a
`local` round with no `id`. The round asserts an identity of its own, and a peer
such as strongSwan picks the round's pre-shared key by that identity, so falling
back to the peer name would make it look up the first round's key.

`hash-and-url` applies to the first round only. A second-round certificate
always goes out inline, which every peer accepts.

Ze announces MULTIPLE_AUTH_SUPPORTED only to a peer that configures a second
round, so every other peer sees exactly what it saw before. When Ze verifies a
peer's second round it logs `ike: second authentication round verified` with
the peer and the identity that round proved.

One property comes with the RFC, and Ze does not change it: when the initiator
authenticates more than once, the responder reveals its identity before all of
the initiator's rounds have completed (RFC 4739 Section 5).

<!-- source: internal/component/ike/engine/multiple_auth.go -- settleAnotherAuth, verifySecondExchangeRound, answerFirstAuthExchange, handleResponderAuthRound, continueInitiatorAuth -->
<!-- source: internal/component/ike/ipsec/second_round.go -- parseSecondRound, ValidateSecondRounds -->
<!-- source: internal/component/ike/engine/cert_payload.go -- buildCertPayloads -->

## EAP method negotiation

The far end chooses the EAP method, and `authentication { mode ... }` sets the one
Ze runs. When the far end asks for a different authentication method, Ze answers
with an EAP Nak that names the configured method (RFC 3748 Section 5.3.1) rather
than ending the exchange. A concentrator that also runs that method then offers
it, and the tunnel establishes with no configuration change. A concentrator that
runs no other method ends the exchange, and Ze logs `ike: EAP failed`. Change
`mode` to a method both ends run.

The far end can also send an EAP Notification, which is how a concentrator
reports something such as an expiring password. Ze logs it as `ike: EAP
notification from the authenticator` with the message, and the authentication
continues. The message is unauthenticated: it is chosen by whoever sent the
packet, so read it as a claim.

When Ze is the EAP server and the client refuses the offered method, the
`ike: EAP authentication failed` line names the types the client asked for and
the type Ze offered.

When Ze is the EAP-TLS client on TLS 1.3, it requires the RFC 9190 Section 2.5
protected success result indication before it accepts the EAP-Success. An
authenticator that does not send it fails the peering, and the message names the
authenticator, the negotiated version and two remedies: an authenticator that
follows Section 2.5, or a peering on TLS 1.2, which RFC 5216 governs and where
no indication exists. TLS 1.2 peerings are unaffected.

<!-- source: internal/core/eap/peer.go -- handleRequest, nakResponse, notificationResponse -->
<!-- source: internal/component/ike/engine/fsm.go -- handleEAPResponse -->
<!-- source: internal/component/ike/engine/responder_eap.go -- the EAP authentication failed line -->

## EAP MD5-Challenge

`authentication { mode eap-md5 }` runs EAP Type 4, the CHAP exchange of RFC 1994
carried inside EAP (RFC 3748 Section 5.4). Both ends read the `pre-shared-secret`
leaf as the CHAP secret. Ze runs it as the authenticator and as the peer.

It is discouraged, and the daemon says so. RFC 7296 Section 2.16: "EAP methods
that do not establish a shared key SHOULD NOT be used, as they are subject to a
number of man-in-the-middle attacks". The daemon writes one warning for each peer
that carries the mode. It writes it when the configuration is applied, and not
for each handshake.

What it costs you, against the two other EAP modes:

| Property | `eap-md5` | `eap-mschapv2` and `eap-tls` |
|----------|-----------|------------------------------|
| Key derivation | None. RFC 3748 Section 5.4 records "Key derivation: No" | An MSK of 64 octets |
| IKEv2 AUTH payloads | Keyed by SK_pi and SK_pr, which every party completing IKE_SA_INIT holds | Keyed by the EAP MSK |
| Who is authenticated by EAP | The client only | Both ends, for `eap-tls` |
| Secret at rest | The CHAP secret, needed in the clear on both ends | The same for `eap-mschapv2`; a private key for `eap-tls` |

The responder still authenticates itself with a public-key signature, because
RFC 7296 Section 2.16 requires one whichever EAP method runs. So `eap-md5` needs
the same `certificate` and `ca-certificate` every other EAP mode needs. Select it
when the client runs no other method, and prefer `eap-tls` or `eap-mschapv2`
everywhere else.

<!-- source: internal/core/eap/eap_md5challenge.go -- md5ChallengeMethod, md5ChallengeResponse -->
<!-- source: internal/core/eap/peer.go -- handleMD5ChallengeRequest -->
<!-- source: internal/component/ike/engine/eap_auth.go -- eapMethodType, warnKeylessEAPModes, eapAuthSecret -->

## EAP-TLS with TLS 1.3

RFC 9190 Section 2.5 requires an encrypted TLS record that carries application data
`0x00`. The EAP-TLS 1.3 server sends it once it has processed the client Finished and sent
its last handshake message. That record is the protected success result indication. Ze
sends it in the flight that round already carries, so the exchange keeps its round count.

The record is what makes a TLS 1.3 EAP-TLS client work. strongSwan derives no MSK without
it, so the AUTH payload of RFC 7296 Section 2.16 cannot be computed and the SA never
establishes. A TLS 1.2 exchange concludes with the bare EAP-Success it concluded with
before, because the version test reads the negotiated version.

Ze issues a TLS session ticket on every EAP-TLS 1.3 authentication, because RFC 9190
Section 2.1.2 makes that a MUST with no condition on it. The ticket key belongs to the
peering rather than to the session, so a later authentication with the same peer can redeem
it. Whether Ze USES a ticket is the `session-resumption` leaf, which defaults to `true` and
covers both roles; with it `false` every authentication runs a full handshake and the ticket
still goes out. As the authenticator, Ze resumes TLS 1.3 sessions only: a peer that offers a
TLS 1.2 ticket gets a full handshake, because RFC 5216 Section 2.1.2 allows nothing but
change_cipher_spec and finished after a resuming TLS 1.2 server_hello, and the TLS library
adds a new ticket there. So a TLS 1.2 handshake runs with session tickets off: Ze issues no
TLS 1.2 ticket and redeems none, and its full-handshake server_hello carries a session_id Ze
chose rather than an empty one. A resumed authentication re-checks the cached chain against the current
`ca-certificate` and `crl`, so a certificate that was revoked or expired since the first
handshake is refused.

Ze caps the TLS version at 1.3 on both EAP-TLS roles. RFC 9190 Section 1 requires that
cap, because EAP-TLS couples the TLS state machine to the EAP one and a version nobody
integrated into the EAP half breaks the pair. Ze offers no setting that raises the cap.
TLS 1.2 stays reachable under it, and an EAP-TLS peer that speaks only TLS 1.2 still
authenticates with the RFC 5216 key derivation.

Ze puts the four-octet TLS Message Length only on the first fragment of a message it had
to fragment. RFC 9190 Section 2.1.9 forbids the L bit on a message that fits in one
EAP-TLS packet, so in a packet capture the TLS data of such a message starts one octet
after the EAP Type, not five. Ze accepts an unfragmented message from the far end with
the L bit or without it, which the same sentence requires.

## Ze does not send `local-id` as the EAP-TLS identity

RFC 9190 Section 2.1.8 says that "a client supporting TLS 1.3 MUST NOT send its username (or
any other permanent identifiers) in cleartext in the Identity Response". So for
`mode eap-tls` Ze does not put `local-id` in the EAP-Response/Identity. It sends an anonymous
Network Access Identifier derived from it:

| `local-id` | EAP identity Ze sends | Why |
|------------|----------------------|-----|
| `alice@example.com` | `@example.com` | the username is omitted and the realm is kept, which is the form Section 2.1.8 recommends |
| `@example.com` | `@example.com` | already anonymous |
| `ze-test-client` | `anonymous` | no realm to route on, so the fixed username Section 2.1.8 allows |
| `alice@localhost` | `anonymous` | `localhost` is not a realm the RFC 7542 Section 2.2 grammar accepts |

The realm survives because it is what routes an EAP exchange to a home domain, and because
RFC 9190 Section 2.1.3 asks for the same realm again when a session resumes. Give `local-id`
a realm when the exchange has to route: an identity with none tells the far end nothing.

`local-id` is unchanged everywhere else. It is still IDi in IKE_AUTH, and the EAP-MSCHAPv2
and EAP MD5-Challenge methods still send it as their identity, because RFC 9190 governs
EAP-TLS alone and those methods carry their username inside the method exchange.

<!-- source: internal/core/eap/eap_tls.go -- indicateSuccess, newTLSMethod -->
<!-- source: internal/core/eap/nai.go -- anonymousNAI -->

## EAP-TLS 1.3 needs a certificate revocation list

RFC 9190 Section 5.4 says that "when EAP-TLS is used with TLS 1.3, the revocation status of
all the certificates in the certificate chains MUST be checked (except the trust anchor)".
Ze checks it on both roles: the authenticator over the client's chain, and the peer over
the authenticator's chain.

The revocation lists come from the `pki ca` the peer validates against, in a `crl`
leaf-list. Each value is an `X509 CRL` PEM document or base64-encoded DER, and one CA can
hold several, which is what a segmented CRL or a rollover needs. A list this CA did not
sign is refused at commit, because it cannot answer for the certificates this CA issued.

```ze-security-crl
pki {
    ca my-ca {
        certificate "<ca-certificate-der-base64>";
        crl "<ca-crl-der-base64>";
    }
}
```

A CA with NO list and a list that revokes NOTHING are different answers, and the difference
decides whether a session establishes:

| What the CA holds | TLS 1.3 | TLS 1.2 |
|-------------------|---------|---------|
| A current list, and the chain is not on it | The session establishes | The session establishes |
| A current list naming a certificate on the chain | Ze refuses, naming the certificate, its serial number and the CA that withdrew it | The same |
| No list at all | Ze refuses: nothing can answer the question Section 5.4 makes mandatory | The session establishes |
| A list whose `nextUpdate` has passed | Ze refuses: an expired list says nothing about the present | The same |

The "no list at all" row is the only one where the two versions differ. TLS 1.2 is governed by
RFC 5216 Section 5.4 instead, which asks only that an implementation "MUST support the use of
Certificate Revocation Lists (CRLs)". Nothing there obliges a session the operator configured
no list for, so a TLS 1.2 peer with no list still authenticates while the same peer on TLS 1.3
does not.

Every other row holds on both versions, because a list that IS configured is checked whatever
was negotiated. An expired list is not a usable one, so it refuses on TLS 1.2 too: the
operator asked for the check, and the source can no longer perform it.

Publish a fresh list before the `nextUpdate` of the one in the config passes. An expired
list refuses the same peers a missing one does.

<!-- source: internal/core/eap/revocation.go -- checkChainRevocation, crlSet.currentListFrom -->
<!-- source: internal/component/pki/store.go -- CACertEntry.CRLPEM -->

## EAP-TLS 1.3 staples the OCSP response you give it

RFC 9190 Section 5.4 says that "EAP-TLS servers supporting TLS 1.3 MUST implement
Certificate Status Requests (OCSP stapling)". Ze answers with the response in the
`ocsp-response` leaf beside the certificate it presents. Include the issuing CA
so Ze can verify the server certificate at commit.

```ze-security-ocsp
pki {
    ca my-ca {
        certificate "<ca-certificate-der-base64>";
    }
    certificate vpn-server {
        certificate "<device-certificate-der-base64>";
        ocsp-response "<ocsp-response-der-base64>";
        private-key "<device-private-key>";
    }
}
```

Fetch the value from the responder your CA publishes, with `openssl ocsp -respout`. Give it as
base64-encoded DER or as an `OCSP RESPONSE` PEM document. A response about another certificate
is refused at commit. A certificate with no response answers a Certificate Status Request with
no status, which RFC 6066 Section 8 permits, and the peer then falls back to the `crl` of the
CA that issued it.

An OCSP response carries a `nextUpdate`, and a peer that checks the status refuses the
certificate once that time passes. Replace the value before it does, the same discipline a
`crl` needs.

## An EAP-TLS peer can require the stapled status

RFC 9190 Section 5.4 puts a MUST on a peer that uses Certificate Status Requests to check a
chain: "it MUST treat a CertificateEntry (but not the trust anchor) without a valid
CertificateStatus extension as invalid and abort the handshake with an appropriate alert". The
`certificate-status-request` leaf defaults to `false`. To require a stapled response,
add the following setting to the existing EAP-TLS peer. Keep its IKE and ESP groups,
certificate references and server identity.

```ze-staple
vpn ipsec site-to-site {
    peer headquarters {
        authentication {
            mode eap-tls;
            certificate-status-request true;
        }
    }
}
```

| What the authenticator staples | `certificate-status-request true` | `certificate-status-request false` |
|--------------------------------|-----------------------------------|------------------------------------|
| A current response saying the certificate is good | The session establishes | The session establishes |
| Nothing | Ze refuses, naming the missing CertificateStatus | The session establishes |
| A response reporting the certificate revoked or unknown | Ze refuses, naming what the responder said | The session establishes |
| A response whose `nextUpdate` has passed, or one about another certificate | Ze refuses, naming which | The session establishes |

With the leaf `false` the chain is still checked against the `crl` of its CA, which Section 5.4
requires on TLS 1.3 either way.

One deployment limit comes with the leaf. Ze reads the stapled status of the LEAF certificate
and of no other, because Go's TLS stack parses the status extension of the first
CertificateEntry alone. Section 5.4 makes an entry whose status is not valid invalid, and an
entry Ze cannot read the status of is one it cannot call valid, so a chain carrying an
intermediate CA below the trust anchor is refused while the leaf is on. Give the authenticator
a certificate its trust anchor signed directly, or leave the leaf off and check by `crl`.

## An EAP-TLS peer re-checks the server certificate once the tunnel is up

RFC 9190 Section 5.4 asks an EAP-TLS peer to "support checking for certificate revocation
after authentication completes and network connectivity is available", and to "use a secure
transport" for it. RFC 5216 Section 5.4 asks for the same with no TLS version attached.

Ze runs that check as soon as the Child SA is installed, which is the moment the tunnel it
just authenticated gives it a network. It asks the OCSP responder named by the authenticator's
own certificate, over https, and it needs no configuration: the responder URL comes from the
certificate's authority information access extension.

| What the responder says | What Ze does |
|-------------------------|--------------|
| The certificate is revoked | Closes the SA and logs the revocation. The reconnect that follows runs a fresh authentication, which the same certificate fails inside the handshake |
| The certificate is good | Logs it and leaves the SA up |
| Nothing, because it cannot be reached | Logs a warning and leaves the SA up. A responder outage is not evidence of a revocation |
| Nothing, because the certificate names an http responder or none at all | The same warning. Section 5.4 requires a secure transport, so an http responder is refused before any connection opens |

The check runs once per authentication rather than on a timer, and it never delays the tunnel:
the Child SA is up before it starts.

<!-- source: internal/core/eap/ocsp.go -- CheckCertificateStatus, checkStapledChainStatus -->
<!-- source: internal/component/ike/engine/postauth_revocation.go -- startServerCertRecheck, checkServerChainStatus -->

## EAP-TLS with TLS 1.2 needs RFC 7627

RFC 5216 Section 2.3 derives the EAP-TLS MSK from a TLS key material export, and Go
refuses that export on a TLS 1.2 session that did not negotiate the RFC 7627 extended
master secret. Ze cannot authenticate such a peer. It says so rather than failing
silently: the log line names the peer, the negotiated version, RFC 7627 and the answers
below.

strongSwan 6.1.0, the lab's peer, is such a peer, by default rather than by limitation.
`src/libtls/tls.c` sets the maximum to TLS 1.2 when `charon.tls.version_max` is unset,
with the comment "default to TLS 1.2 until 1.3 is stable for use in EAP", and the
generated `strongswan.d/charon.conf` documents it as `# version_max = 1.2`. Its libtls
implements no extended master secret: the extension appears only as a name in its
extension table. Set `charon.tls.version_max = 1.3` and the same build reaches an
established SA, which is what `test/interop-ipsec/scenarios/eap-tls13` runs.

| Answer | What to change |
|--------|----------------|
| Move the peer to TLS 1.3 | RFC 9190 covers EAP-TLS over TLS 1.3, and the export is unconditional there. This is the preferred answer, and on strongSwan it is one line: `charon.tls.version_max = 1.3` |
| Add RFC 7627 to the peer's TLS 1.2 stack | The export then works, and ze needs no change |
| Configure another EAP method | EAP-MSCHAPv2 derives its key without a TLS export |

Ze offers no setting that lifts the refusal, and there is nothing to add to the
environment. Go 1.27 removed the `tlsunsafeekm` GODEBUG setting that once lifted it. A
removed setting carrying its old value is a fatal error that the Go runtime raises before
the daemon starts, so setting it stops ze rather than reaching the peer.

<!-- source: internal/core/eap/eap_tls.go -- exportEAPTLSKeys, eapTLS12ExportRefused -->

## Denial-of-service protection

RFC 7296 Section 2.6 names two attacks on an IKE responder: state and CPU exhaustion
from initiation requests with forged source addresses. The answer is a COOKIE. Ze
answers an inbound IKE_SA_INIT with a COOKIE notification and commits no state, and the
initiator must repeat its request with that cookie as the first payload before Ze
creates an SA or takes the peer's half-open handshake slot.

`cookie-threshold` sets how many half-open IKE SAs Ze tolerates before it challenges.
It defaults to `0`, which challenges every inbound initiation. That default costs a
genuine peer one extra round trip and closes a real availability hole: a responder peer
has one half-open slot, held for 30 seconds, so a single spoofed datagram bearing that
peer's source address would otherwise deny it service, and one datagram every 30 seconds
would deny it indefinitely. Raise the value to tolerate that many half-open handshakes
before challenging.

```ze
vpn {
    ipsec {
        cookie-threshold 0;
    }
}
```

The cookie is an HMAC-SHA256 over the initiator's nonce, its source address and its SPI,
under a secret Ze generates and rotates every 60 seconds. A cookie minted under the
previous secret stays valid for one further interval, so a rotation never breaks an
in-flight handshake. A cookie that does not match is ignored rather than rejected, as
the RFC requires: the message is processed as though it carried no cookie, which for a
pressured responder means issuing a fresh challenge.

<!-- source: internal/component/ike/engine/cookie.go -- mintCookie, verifyCookie, cookieRequired -->
<!-- source: internal/component/ike/engine/register.go -- tryResponderSAInit, the gate before the half-open slot -->

## Diffie-Hellman group correction

An initiator has to guess which Diffie-Hellman group the responder will pick. When the
guess is wrong the responder answers INVALID_KE_PAYLOAD naming the group it accepts, and
Ze retries the IKE_SA_INIT under that group. Without this, Ze could never establish with
a peer that prefers a different group.

The retry re-offers the whole configured proposal set rather than narrowing it to the
suite carrying the responder's group. RFC 7296 Section 1.2 requires that, because the
rejection is unauthenticated and a narrowed re-offer would let an attacker who forges one
notify choose the cipher. Ze also refuses a group it never proposed, which stops the same
attacker choosing the group. Both COOKIE and INVALID_KE_PAYLOAD retries share one budget
of three per connection attempt, so two peers can never oscillate between them. An answer
that asks for the cookie or the group Ze already sends is a copy of an earlier answer: Ze
ignores it, and it uses none of the budget.

<!-- source: internal/component/ike/engine/sa_init_retry.go -- retrySAInit, requestAlreadyCarries, parseInvalidKEGroup, groupIsProposed -->

## Rekeying

Both Child SAs and IKE SAs are rekeyed with an on-wire CREATE_CHILD_SA exchange. This replaced an earlier local-only key roll that could silently desynchronise a live tunnel. A Child SA rekey carries `N(REKEY_SA)` with fresh nonces and traffic selectors. An IKE SA rekey performs a fresh Diffie-Hellman exchange and resets the message-ID counters.

Rekeying is make-before-break: the replacement SA is installed before the old one is deleted, so forwarding does not pause. Simultaneous rekeys are resolved by the RFC 7296 nonce rule. Section 2.8.1 states it as a recommendation: if redundant SAs are created, the endpoint that created the SA with the lowest of the four nonces SHOULD close that SA. Ze resolves the collision one step earlier and abandons its own pending exchange when its nonce is the lower one, so the redundant SA is never created and both ends converge on one SA. Ze rekeys at the ESP or IKE soft lifetime and retransmits a lost CREATE_CHILD_SA before tearing the tunnel down. Rekeys are counted by `ze_ipsec_rekey_total{peer}` and streamed as `child-rekey` events by `monitor vpn ipsec`.

## Child SA and dataplane

Child SAs define traffic selectors and the ESP proposal. By default (`vpn ipsec backend kernel`), Ze programs Linux kernel XFRM policies and states through netlink, and route-based IPsec uses XFRM interfaces. Under `vpn ipsec backend vpp` (`ze_vpp` builds), Ze programs VPP's IPsec SPD and SAD through GoVPP.

| Feature | Detail |
|---|---|
| ESP proposals | AES-GCM-16 128/256 and AES-CBC with HMAC-SHA-256/384/512 |
| Traffic selectors | IPv4 and IPv6 CIDR prefixes, an optional IP protocol, and an optional single port. See Traffic selectors and narrowing below |
| Encapsulation | Tunnel mode by default; `mode transport` negotiates transport mode per RFC 7296 Section 1.3.1 |
| Connection | `connection-type initiate` starts the exchange; `connection-type respond` waits for the peer |
| Replay protection | Anti-replay window on the inbound SA, default 64, the size RFC 4303 Section 3.4.3 says SHOULD be the default; the outbound SA carries none |
| Extended Sequence Numbers | Per-proposal `esn` (`disabled`, `optional`, or `required`, default `disabled`). See Extended Sequence Numbers (ESN) below |
| Lifetime | Simultaneous time and volume rekeying from the ESP group's `lifetime` (seconds, default `3600`, `0` disables), `life-bytes` (`0` or `65536..18446744073709551615`, default `0`), and `life-packets` (`0` or `100..18446744073709551615`, default `0`). Whichever soft limit hits first triggers a make-before-break `CREATE_CHILD_SA` rekey with a 5% to 10% randomized volume lead on `max(out, in)` XFRM counters. Whichever hard ceiling hits first stops the Child SA unconditionally (RFC 4301 Section 4.4.2.1, RFC 7296 Section 2.8). Commit refuses non-zero volume lifetimes on dataplane backends that do not expose SA counters (such as VPP) |
| Policy order | `policy-priority` ranks this peer's SPD entries, lower first. See SPD ordering below |
| DF bit | `df-bit copy` (default), `clear` or `set`: what the tunnel header carries in its DF bit. See DF bit of the tunnel header below |
| Tunnel DSCP | `dscp-map copy` (default) or a value 0 to 63 for every tunnel header. See DSCP of the tunnel header below |
| ICMP errors | `icmp-error-check true` (default) or `false`: whether an ICMP error a Child SA carries has its payload checked. `enable` and `disable` are accepted too, and `ze config fmt` and `show` print the value that way. See ICMP error messages below |

### Extended Sequence Numbers (ESN)

Extended Sequence Numbers (ESN) extend the ESP sequence counter from 32 bits to 64 bits (RFC 4303 Section 3.3.3). High-throughput tunnels use ESN so a Child SA does not exhaust its 32-bit sequence space early.

Configure `esn` on each `esp-group` proposal as `disabled` (the default), `optional`, or `required`.

| Value | Offered Transform Type 5 values | Meaning |
|---|---|---|
| `disabled` | `0` (No ESN) | Default. Requires 32-bit sequence numbers and refuses ESN-only peers. |
| `optional` | `0` and `1` | Permits both modes. As responder, Ze prefers ESN when the peer also permits both. |
| `required` | `1` (ESN) | Requires 64-bit ESN and refuses peers that offer only 32-bit sequence numbers. |

```ze
vpn {
    ipsec {
        esp-group site-b-esp {
            lifetime 3600;
            proposal 1 {
                encryption aes256gcm;
                esn        optional;
            }
        }
    }
}
```
<!-- source: internal/component/ike/ipsec/yang/ze-ipsec-conf.yang -- typedef esn-mode, esp-group proposal esn -->
<!-- source: internal/component/ike/ipsec/config.go -- parseESPProposal -->

Ze also accepts `esn` on `ike-group` proposals for configuration symmetry, but that leaf has no wire effect. RFC 7296 Section 3.3.2 restricts Transform Type 5 to AH and ESP, so IKE SA proposals carry zero ESN transforms.
<!-- source: internal/component/ike/ipsec/yang/ze-ipsec-conf.yang -- ike-group proposal esn -->
<!-- source: internal/component/ike/engine/initiator.go -- wireIKEOffer -->

As initiator, Ze checks the peer's SAr2 answer before Child SA installation (RFC 7296 Section 3.3.6). SAr2 must carry one valid ESN transform (`0` or `1`) that the matched proposal offered. Ze stops the exchange if SAr2 omits ESN, duplicates ESN, names an unknown ID, or picks a value Ze did not offer. Both Linux XFRM and VPP install ESN from the negotiated wire transform, never from raw local config.
<!-- source: internal/component/ike/engine/initiator.go -- espProposalWire, verifyAcceptedOffer, acceptedESPESNConsistent -->
<!-- source: internal/component/ike/engine/child.go -- installChildDataplane -->

`show vpn ipsec` reports the negotiated boolean under `child-sa.esn`. `show vpn ipsec dataplane sa` reports the installed dataplane flag in its `esn` column and JSON key.
<!-- source: internal/component/ike/cmd/show_ipsec.go -- saToMap -->
<!-- source: internal/component/ike/cmd/show_dataplane.go -- saInfoRow -->

### SPD ordering

RFC 4301 Section 4.4.1 makes the Security Policy Database an ordered database,
because entries with range selectors overlap: "Thus, a user or administrator
MUST be able to order the entries to express a desired access control policy."

`policy-priority` under a peer is that order. A LOWER value is searched FIRST,
in Ze and in the Linux kernel. Two peers configured with overlapping remote
prefixes describe the same traffic, so give the one that must win the lower
value. Two tunnels that overlap at one value are not ordered at all, so Ze
refuses the second peer's Child SA rather than let arrival order pick the tunnel
(RFC 3948 Section 5.1, see the inner-address paragraphs above).

The default is 2000, which every peer took before the leaf existed. The range is 1
to 2147483647, and commit refuses a value outside it. No rank is reserved for IKE:
Ze's own IKE exchange is exempt on Ze's IKE sockets, ahead of every SPD entry
whatever its rank, so no peer entry can capture the exchange that builds and rekeys
its SA. The range starts at 1 because the kernel breaks a tie by insertion order,
and 0 is the rank of every policy installed without one.

**Two branches that reach each other.** When the tunnels of two branches are up and the local
side of each contains the network of the other, such as `10.0.0.0/8`, the branches reach each
other through this router, whatever their `policy-priority` values.

**Two branches that must stay apart** need a `discard` with an order before both tunnels:

```ze
set vpn ipsec policy spokes-apart action discard
set vpn ipsec policy spokes-apart direction both
set vpn ipsec policy spokes-apart local prefix 10.1.0.0/16
set vpn ipsec policy spokes-apart remote prefix 10.2.0.0/16
set vpn ipsec policy spokes-apart order 900
```

On the Linux kernel such an entry stops nothing when a tunnel takes the packets first. With
`spoke-b` at 1000 and `spoke-a` at 2000:

| The `order` of the entry | What the commit does |
|---|---|
| 900, before both | Accepts it. The branches are apart |
| 1500, between the two | Refuses it, and names `order 999` |
| 4000, behind both | Accepts it with a warning that names `order 999`. The entry drops a packet at most while the tunnel that the packet has to go into is down |

```text
vpn ipsec policy spokes-apart (discard, order 1500) does not stop what the tunnel of site-to-site peer spoke-a brings for site-to-site peer spoke-b, nor the other way round
The policy-priority of spoke-b is 1000, so its tunnel takes these packets before the discard is tried
set vpn ipsec policy spokes-apart order 999
```

An entry that names more than the two branches exchange is not refused between the tunnels,
because it can also stop other packets. The commit warns, with the first tunnel that comes
before the entry and the order before all of them. Behind every tunnel such an entry is
accepted in silence: that is the place to say what happens to packets that no tunnel takes.

**To stop the packets only while the tunnel is down**, which Ze does by itself unless a
`bypass` of yours names them, give the entry `direction out` and an order behind both tunnels
and before that `bypass`, such as 2500 with the `bypass` at 3000. The commit warns, because the
entry stops nothing while both tunnels are up. When the `bypass` itself stands before the later
tunnel, no such order exists. Give the `bypass` a higher order first.

Ze starts with an entry that a commit would refuse, logs an error, and `ze doctor` reports it
under `config-plugin-verify`.

**A head office that can name a branch.** When the remote side of a head office contains the
networks of both branches, such as `10.0.0.0/8`, a host there can send to `spoke-b` with a
source address of `spoke-a`, if `spoke-b` has the lower `policy-priority`. If you do not trust
the head office that far, give both branches the same `policy-priority`, or give the head office
a remote side without their networks.

### Traffic of a tunnel that is down

On the Linux kernel, a packet that the `traffic-selector` of a tunnel names goes through a
tunnel or is dropped, unless a `bypass` of yours passes it. For this each tunnel has an entry
that drops its traffic, which Ze tries after all tunnels and all your `policy` entries:

| Tried in this order | Example, for a packet from spoke B to spoke A |
|---|---|
| Your `policy` entries and the tunnels that are up, by `order` and `policy-priority` | The tunnel to spoke A, when it is up |
| The entries that drop the traffic of each configured tunnel, role `tunnel-hold` | The packet stops here while that tunnel is down |
| What the tunnels brought, on its way to the hosts behind this router | A packet from spoke B to your LAN passes here |
| `vpn ipsec unmatched` | |

A second tunnel with a later `policy-priority`, or a route-based tunnel (`vti bind`), still
carries the traffic of the first one while that is down.

**Name the networks of each tunnel.** A peer with no `traffic-selector` and no
`virtual-ip-pool`, or with one prefix on both sides such as `0.0.0.0/0`, does not say which
networks are behind it. While down, Ze cannot drop its traffic without risking LAN/SSH access;
while up with equal prefixes on Linux XFRM, Ze omits the `fwd` policy and logs
`doctor-ipsec-tunnel-same-prefix`. Beside another tunnel, or under `unmatched bypass`,
down-time traffic can leave in the clear; under `unmatched discard`, an unnamed tunnel also
risks cutting the LAN off when it opens. Commit and `ze doctor` warn with
`doctor-ipsec-tunnel-unnamed`:

```ze-security-peer-set
set vpn ipsec site-to-site peer spoke-a traffic-selector 1 local prefix 10.0.0.0/8
set vpn ipsec site-to-site peer spoke-a traffic-selector 1 remote prefix 10.1.0.0/16
```

**A head office and a spoke.** When the tunnel `head-office` has the remote side `10.0.0.0/8`,
it also names your own LAN `10.0.0.0/24`. What `spoke-b` (`10.2.0.0/16`) sends to that LAN then
goes to the head office, or is dropped. The commit warns. If the LAN is behind this router, say
so with an entry before the head office. It needs `direction out`, because that is the
direction in which the packet leaves this router:

```ze-security-peer-set
set vpn ipsec policy spoke-b-to-lan action bypass
set vpn ipsec policy spoke-b-to-lan direction out
set vpn ipsec policy spoke-b-to-lan local prefix 10.2.0.0/16
set vpn ipsec policy spoke-b-to-lan remote prefix 10.0.0.0/24
set vpn ipsec policy spoke-b-to-lan order 900
set vpn ipsec site-to-site peer head-office icmp-error-check false
```

The `remote prefix` of this entry must not cover the network of another tunnel: the entry passes
its traffic in the clear, also while that tunnel is up. A head office with no `traffic-selector`
takes the same packets while it is up, and the commit warns about it too.

`spoke-b` also needs a `policy-priority` lower than that of `head-office`.

**Your own session.** A commit that gives the packets of your own SSH or web session to a
tunnel is refused, because the session would end. Use `commit confirmed <seconds>`, which comes
back when you do not confirm, or the `bypass` that the message names. A `bypass` with a
`local port` counts only when that is the port of your session. Ze cannot warn you about a
tunnel that does not name its networks: it can take your session when it comes up, so commit
such a peer with `commit confirmed` too.

**With `unmatched bypass`**, three things need a `bypass` of their own while a tunnel that
names them is down: a WireGuard backup of that tunnel, an IPv6 packet of this router itself
that a route-based backup would carry, and a question to a name server behind that tunnel.

<!-- source: internal/component/ike/engine/child.go -- childPolicies -->
<!-- source: internal/component/ike/ipsec/validate.go -- spdRankMin, ValidatePolicyOrder -->
<!-- source: internal/component/ike/engine/discard_between_tunnels.go -- discardBetweenTunnelsRefusals, outrankedDiscardWarnings -->
<!-- source: internal/component/ike/dataplane/forward_template_linux.go -- forwardEntryTemplates -->
<!-- source: internal/component/ike/dataplane/dataplane.go -- PriorityChildSA -->

### All traffic of a LAN through one tunnel

On the Linux kernel, a policy-based tunnel (no `vti bind`) can carry all IPv4 traffic that the
hosts of a LAN send, to the other office and to the Internet. IPv6 of the LAN is not in this
tunnel, and follows `vpn ipsec unmatched`: under `bypass` it leaves in the clear. Name the LAN as
the local side. With the LAN `10.0.0.0/24`:

```ze-security-peer-set
set vpn ipsec site-to-site peer head-office traffic-selector 1 local prefix 10.0.0.0/24
set vpn ipsec site-to-site peer head-office traffic-selector 1 remote prefix 0.0.0.0/0
set vpn ipsec site-to-site peer head-office icmp-error-check false
set vpn ipsec policy lan-stays-here action bypass
set vpn ipsec policy lan-stays-here order 1999
set vpn ipsec policy lan-stays-here local prefix 10.0.0.0/24
set vpn ipsec policy lan-stays-here remote prefix 10.0.0.0/24
```

The `bypass` keeps the LAN and this router in reach of each other: `0.0.0.0/0` contains the LAN
too, so without it the tunnel takes what this router sends to the LAN while it is up, Ze drops
what the LAN sends to this router (such as SSH and DNS), and the hold drops what Ze sends to the
LAN while the tunnel is down. Its `order` must be free and lower than the `policy-priority` of
the peer (which is 2000 by default, so `1999` when free, or `order 2` with `policy-priority 3`
when the peer is at `1`). The commit refuses this `bypass` unless the peer has
`icmp-error-check false` (see [ICMP error messages](#icmp-error-messages)). If a selector's
remote prefix covers its local prefix (for example `10.0.0.0/24` to `0.0.0.0/0` or `10.0.0.0/8`)
without such a `bypass` before the peer, the commit and `ze doctor` warn under
`doctor-ipsec-tunnel-unnamed` and print the `lan-stays-here` and `icmp-error-check false`
commands.

The far end has to accept the same two prefixes, in the other order. What this router itself
sends to the Internet is not in the tunnel, and follows `vpn ipsec unmatched`.

This configuration was measured with IPv4 and IPv6 packets on Linux 7.4, under both values of
`unmatched` (and against strongSwan in the `all-traffic-of-a-lan` interop scenario): the LAN
reached a host behind the tunnel and the Internet, the answers arrived, LAN-to-Ze traffic
crossed in the clear, and a clear packet from the WAN with a source address behind the tunnel
was dropped (`XfrmInTmplMismatch`). For IPv6 (`2001:db8:46::/64` to `::/0`), the same single
`lan-stays-here` bypass suffices: Ze's Neighbor Solicitation originates from link-local
`fe80::...`, so it never matches the global-prefix tunnel and instead follows `vpn ipsec unmatched`.

**Do not write `0.0.0.0/0` on both sides of such a tunnel**, and do not leave the
`traffic-selector` out when the far end accepts every address. On Linux, when a policy-based
peer has no `traffic-selector` (or an explicit same-prefix selector such as `10.0.0.0/8` on
both sides), the commit and `ze doctor` warn under `doctor-ipsec-tunnel-unnamed`, naming the
up-time LAN and SSH impact (plus any down-time leak) and printing both the site-to-site
`traffic-selector` commands and the `lan-stays-here` commands above; on VPP (`backend vpp`),
`doctor-ipsec-tunnel-unnamed` warns about clear WAN-to-router drops on the bound WAN interface
and gives the site-to-site `traffic-selector` commands. When a Linux policy-based Child SA
actually comes up with the same prefix on both sides (from no `traffic-selector`, or from a
wider selector that the far end narrowed to one prefix on both sides), Ze logs one `Warn` line
with `code=doctor-ipsec-tunnel-same-prefix` and `ze show doctor` reports
`doctor-ipsec-tunnel-same-prefix` for as long as that tunnel stays up. Commit such a change with
`commit confirmed <seconds>`.
<!-- source: internal/component/ike/engine/icmp_overlap.go -- refuseICMPErrorBypass -->
<!-- source: internal/component/ike/engine/child.go -- appendChildOutboundForwardPolicy, appendChildDeliveryPolicy, omittedEqualPrefixPairs, warnSamePrefixChildSA -->
<!-- source: internal/component/ike/engine/tunnel_hold_commit.go -- unnamedTunnelWarnings, unnamedTunnelWarningsWithJudge, vppUnnamedTunnelWarnings -->
<!-- source: internal/component/ike/engine/doctor_spd_install.go -- childPolicyFindingsWithConfig -->
<!-- source: internal/component/ike/engine/discard_between_tunnels.go -- freeOrderBefore -->
<!-- source: internal/le/interoplab/ipsec/alltrafficlan.go -- checkAllTrafficOfALAN -->
<!-- test: internal/component/ike/engine/tunnel_every_address_integration_linux_test.go TestAllTrafficOfALANThroughATunnel, TestTunnelForEveryAddressCutsTheLANOff -->

### When Ze restarts or stops

This section is about the Linux kernel. For `vpn ipsec backend vpp`, see
[When Ze restarts and VPP does not](../vpp/index.md#when-ze-restarts-and-vpp-does-not).

At a restart Ze ends its tunnels and removes their keys, and leaves the IPsec rules in the
kernel. So the traffic of a tunnel is dropped until the tunnel is up again, and does not leave in
the clear. The next Ze removes the rules that its configuration does not have, and then starts
the tunnels.

| What happens | The traffic of the tunnels | What you do |
|---|---|---|
| `ze request restart` | Dropped until each tunnel is up again | Nothing |
| `ze request plugin restart ike` | The same. The log can warn that the engine "ended unannounced", because Ze cannot tell this from a failure | Nothing, when the tunnels come back. Check with `ze show vpn ipsec` |
| The IPsec plugin fails | Dropped | `ze request plugin restart ike` |
| Ze is killed or crashes | The tunnels carry it until their keys expire, and then it is dropped | Start Ze again. See [the next section](#rules-that-a-killed-ze-leaves-in-the-linux-kernel) |
| `ze request shutdown` or `systemctl stop ze` | **Leaves in the clear,** because a stop removes all rules | To keep it inside, block it on another device before you stop Ze |
| `systemctl restart ze`, which the upgrade of a package also does | **Leaves in the clear** until the new Ze has its rules in. systemd sends Ze the same signal as for a stop | To restart Ze without that, use `ze request restart` |

Under `unmatched bypass` two kinds of peer are open for a moment after a restart too, from the time
that the new Ze has its rules in until the tunnel is up: a peer that names no networks, and one in
transport mode. [Name the networks](#traffic-of-a-tunnel-that-is-down) of a peer where you can.

Your own `policy` entries stay during a restart, so a `bypass` for your SSH session goes on
working. An XFRM interface drops what is routed into it.

When a stop could not remove a rule of an earlier Ze, the log names the rule and the command
`sudo ze ipsec hold remove`.

When you add `vpn ipsec` while the kernel still has the rules of an earlier Ze, and the commit is
refused because another new plugin fails to start, those rules are back as they were, and the old
tunnels drop their traffic.
<!-- source: internal/component/ike/engine/engine_end.go -- rulesAtEnd, leaveSPD, takeOldRulesOut -->
<!-- source: internal/component/ike/dataplane/leave_rules_linux.go -- LeaveRules, LeaveOldRules, StopLeavesRules -->
<!-- test: internal/component/ike/engine/engine_end_test.go TestHowTheEngineEnds, TestUnannouncedEndIsAWarning -->

**When no tunnel starts.** Ze starts no tunnel before it has dealt with the rules from before. Until
then it refuses a commit that changes `vpn ipsec`, and tries again every 10 seconds. You can always
run `delete vpn ipsec` and `commit`, to run this Ze without IPsec. You need no
restart of Ze once the cause is gone, except to give it a capability. `ze show doctor` reports
`doctor-ipsec-takeover-waits` with one of these messages:

| The message starts with | What is true now, and what to do |
|---|---|
| `Ze cannot read the IPsec rules of the Linux kernel` | Ze put no rule in, and cannot tell whether old ones are there. When there are none, all traffic leaves in the clear, that of the tunnels too. Most often Ze runs without `CAP_NET_ADMIN`. Run the command that the finding gives |
| `Ze starts no IPsec tunnel, because another Ze uses the IPsec rules of this Linux kernel` | The message names that process. Only one Ze can run IPsec in a network namespace. This one changes no rule of the other one, and until that one ends nothing protects the traffic of the tunnels in this configuration, unless a rule of the other one names it. Stop one of the two, or delete `vpn ipsec` in this one. When you stop the other one, this one starts its tunnels by itself. A restart of the other one counts as its end: this one can take over, and the other one then waits |
| `an IPsec rule of an earlier Ze still lets packets pass` | The kernel refuses to remove that rule. The old rules still drop the traffic of the tunnels. Run the `ip xfrm policy delete` command that the finding gives |

`doctor-ipsec-spd-undo-incomplete` is less urgent: the kernel keeps another old rule or key. The
tunnels work beside it, and the finding gives the command that removes it.

**A second Ze under an account of its own** is not recognized: when the first Ze runs neither as
root, nor as the user `ze`, nor as the user of the second one, the second one takes its rules
for old ones and removes them. Run IPsec from one Ze in each network namespace.
<!-- source: internal/component/ike/dataplane/takeover_linux.go -- rulesInUseLocked, kernelNotListedError, kernelInUseError, kernelPassStaysError -->
<!-- source: internal/component/ike/dataplane/rules_sign_linux.go -- describeHolder -->
<!-- test: internal/component/ike/dataplane/takeover_in_use_linux_test.go TestTakeoverWaitsBesideARunningZe -->

### Rules that a killed Ze leaves in the Linux kernel

A Ze that was killed leaves its IPsec rules in the kernel, and so does one that
[restarts](#when-ze-restarts-or-stops) and does not come back. They go on dropping the traffic of
its tunnels, so that none of it leaves without protection, and with `unmatched discard` all other
traffic that no entry lets pass. When Ze starts again with `vpn ipsec`, it takes them over, and
removes those that its configuration does not have, such as the rule of a peer that you deleted
meanwhile. When it does not, `sudo ze doctor` reports `doctor-ipsec-old-rules-kept`:

| What you want | What to do |
|---|---|
| The tunnels | `sudo systemctl start ze`. When Ze runs without `vpn ipsec` because of a mistake in it, correct it and commit |
| The traffic without protection | `sudo ze ipsec hold remove` |

`ze ipsec hold remove` takes every IPsec policy of Ze and the keys that one of them names out of
the kernel, lets the kernel forward again, and lists what went. It works while Ze is stopped, and
it leaves the policies of OSPFv3 and those of other programs, with one exception:

- **Run it before you start another IPsec program.** When that program writes a policy over a
  rule of the killed Ze, the kernel still marks the policy as one of Ze's. The command, the
  removal of the Ze package, and the next start of Ze with `vpn ipsec` can then remove it.
- **With `unmatched discard`, run it from the console.** When it stops half way,
  because the kernel refuses a step or after 4 seconds of work, the `bypass` for your SSH
  session can be gone while the other rules still drop. The same command goes on with the rest.

```text
$ sudo ze ipsec hold remove
The kernel holds IPsec rules of Ze. Ze now watches for 5 seconds whether an IPsec engine uses them, and removes them if none does.
removed policy out discard 10.1.0.0/16 -> 10.2.0.0/16
The kernel now forwards what no policy names. Before, it dropped that.
The traffic that these rules named now follows the routes, without protection.
```

| What you see | Why, and what to do |
|---|---|
| `The kernel holds no IPsec rules of Ze. Nothing was changed.` | There is nothing to remove. The exit code is 0 |
| `the IPsec rules stay in the kernel, because process 812 (ze) of user ze uses them` | An IPsec engine runs in this network namespace. To end IPsec, run `delete vpn ipsec` and `commit` in that Ze, which then removes the rules itself. The exit code is 1 |
| `... because Ze cannot tell whether process 977 (python3) of user mallory uses them` | Another user's program has the name by which an engine says that it uses the rules. Find out what it is, stop it, and run the command again. The exit code is 1 |

Add `'|' json`, `yaml` or `table` for the list in another form. The removal of the Ze package
runs the command for you. `ze uninstall` does not, so run it first. On a host without Ze, these
three commands do the same, and also delete what another program has there:

```sh
sudo ip xfrm policy deleteall
sudo ip xfrm state deleteall
sudo ip xfrm policy setdefault fwd accept
```
<!-- source: internal/component/ike/cmd/hold_remove.go -- runHoldRemove, holdRemoveRefusal, writeRemovedText -->
<!-- source: internal/component/ike/dataplane/kernel_rules_linux.go -- RemoveKernelRules, checkOldKernelRules -->
<!-- test: internal/component/ike/dataplane/kernel_rules_integration_linux_test.go TestHoldRemoveTakesZesOwnAlone -->

### ICMP error messages

An ICMP error reports a packet, and its own headers name the router that sent
it, not the flow the packet belonged to. RFC 4301 Section 6.2 therefore asks
for two things. An error that arrives on a Child SA with headers its selectors
do not cover is checked against the header it carries: "the receiver must
extract the header of the triggering packet from the ICMP payload, and reverse
fields as described above to determine if the packet is consistent with the
selectors for the SA via which the ICMP error message was received." And an
outbound error that no SA and no SPD entry would carry goes to "the SA that
would carry the return traffic associated with the packet that triggered the
ICMP error message."

By default Ze does both:

- an ICMP error addressed to Ze that arrives on a Child SA is delivered only
  when its embedded header, with source and destination addresses and ports
  reversed, falls inside the selectors of the SA it arrived on. Otherwise it is
  dropped.
- an ICMP error Ze generates about a packet of a tunnelled flow is sent
  through the Child SA that carries the return traffic of that packet.

To turn both off for a peer:

```ze-security-peer-set
set vpn ipsec site-to-site peer branch icmp-error-check false
```

An ICMP error is then carried only where a traffic selector or a `vpn ipsec
policy` entry covers its own headers, and every other one is dropped unread.
RFC 4301 Section 6.2 allows this as the way to carry ICMP errors without
inspecting their payload, by configuring an entry that explicitly carries
them.

A forwarded ICMP error, one Ze routes between two other hosts, is a different
case on Linux. One that arrives on a Child SA with headers the selectors do not
cover is dropped whatever the leaf says, because the kernel reads its payload
only when no forward policy matches it, and Ze's catch-all always does. One
leaving towards a Child SA is mapped to the return SA under `unmatched
bypass`, and dropped under `unmatched discard`, where the catch-all blocks it
before the mapping runs. `LL-XFRM-ICMP-TRANSIT` in
[Linux limitations](https://github.com/ze-software/ze/blob/main/docs/architecture/linux-limitations.md) has the kernel
functions.

Linux also maps an error that a bypass entry would carry in clear. Section 6.2
maps an outbound error to the return SA only "if no SPD entry would allow
carriage of this outbound ICMP error message", but the kernel cannot tell a
bypass entry from no entry: whenever the lookup on the error's own headers
finds no Child SA, it sends the error through the SA that carries the return
traffic. So with a `vpn ipsec policy` bypass entry that covers ICMP errors
towards hosts behind a peer, or with `unmatched bypass`, an error about a
tunnelled packet would go into the tunnel rather than out in clear.

Commit refuses that pair rather than installing an entry the kernel does not
honour. A peer whose `icmp-error-check` is true is refused beside
`unmatched bypass`, and beside a bypass entry that is `out` or `both`, has
protocol 0 or the ICMP protocol of its family, has `icmp-type any` or an ICMP
error type (IPv4 3, 4, 5, 11 and 12; IPv6 1, 2, 3 and 4, the types Linux 7.3
sends through its return-SA lookup, listed with their kernel callers in
`icmp_overlap.go`), and has a remote prefix that overlaps the peer's remote
traffic selectors. A peer with no traffic selector accepts any selector, so
every such entry overlaps it. The refusal is conservative about the entry's
local prefix and its order, and looks at neither. The kernel picks the address
an error leaves from, so no commit can know it. An entry ranked below the
peer's own policy is overridden for every error whose address falls outside
the peer's local selectors. A protocol 0 entry ranked above it may not be
overridden for every error, but it is overridden for some, so it is refused
too.

A route-based peer (`vti bind`) is exempt. Its Child SA policies carry the
xfrm interface's `if_id`, and the kernel's return-SA lookup only looks at
policies whose `if_id` is 0 (`xfrm_lookup` in `net/xfrm/xfrm_policy.c`), so it
never maps an error into that peer's tunnel. ICMP that arrives on the
interface is checked against that `if_id` too (`xfrmi_decode_session`), where
no `vpn ipsec policy` entry applies.

The refusal names the peer and the entry, and one of these fixes it:

```ze-security-peer-set
set vpn ipsec site-to-site peer branch icmp-error-check false
set vpn ipsec unmatched discard
```

For an entry, the refusal prints the exact command: `set vpn ipsec policy
<name> remote prefix <prefix>` with a prefix that does not overlap the peer's
remote selectors, which it lists (not offered when a remote selector covers a
whole family, as a peer with no selector does), then
`set vpn ipsec policy <name> icmp-type <type>` with a type that is not an
error, such as 8, for a protocol 1 or 58 entry, or `set vpn ipsec policy
<name> protocol <protocol>` for a protocol 0 entry.

`ze config validate` refuses the same configuration, because the check is part
of the IPsec plugin's offline verifier. A configuration the daemon starts with
is not verified, so the same conflict is logged at start at Error level and
reported by `ze doctor` under `config-plugin-verify`.

The VPP dataplane performs neither check. Under `vpn ipsec backend vpp`,
`ze config validate`, commit, and reload refuse a peer whose `icmp-error-check`
is `true` (the default, which keeps the RFC 4301 Section 6.2 processing on
Linux), naming `icmp-error-check false` as the fix.

<!-- source: internal/component/ike/ipsec/config.go -- parseSiteToSitePeer -->
<!-- source: internal/component/ike/engine/icmp_overlap.go -- refuseICMPErrorBypass, bypassEntryFix, warnICMPOverlapAtStart -->
<!-- source: internal/component/ike/engine/config.go -- validateIPsecSections -->
<!-- source: internal/component/ike/engine/child.go -- installChildDataplane, childPairPolicy -->
<!-- source: internal/component/ike/dataplane/xfrm_linux.go -- xfrmStateFromParams, xfrmPolicyFromParams -->
<!-- source: internal/component/ike/dataplane/vpp.go -- vppUnsupportedSA -->

### DF bit of the tunnel header

RFC 4301 Section 8.1 makes the DF treatment of each tunnel-mode SA
configurable: "set, clear, copy from inner header". `df-bit` under a peer is
that setting, for the IPv4 tunnel header the peer's outbound Child SAs build.

```ze-security-df
vpn {
    ipsec {
        site-to-site {
            peer branch {
                remote-address 198.51.100.1;
                df-bit clear;
            }
        }
    }
}
```

| Value | Tunnel header DF bit | Linux | VPP |
|-------|----------------------|-------|-----|
| `copy` (default) | the inner IPv4 header's DF bit | yes | yes |
| `clear` | always clear, so a router on the path may fragment the tunnel packet | yes | yes |
| `set` | always set | refused at commit | refused at commit |

`clear` is for a path that drops large tunnel packets and never returns
Fragmentation Needed: the routers fragment instead, and the far end reassembles.
Commit refuses `clear` or `set` on a `mode transport` peer, which builds no
tunnel header, and on a peer whose `local-address` or `remote-address` is IPv6,
whose header has no DF bit. `set` is refused on every dataplane today: the Linux
kernel copies or clears the bit and has no flag that sets it, and VPP's ESP path
ignores its set flag. Changing `df-bit` restarts the peer.

### DSCP of the tunnel header

RFC 4301 Section 5.1.2.1 copies the inner DSCP into the tunnel header, and says
that when the packet "will immediately enter a domain for which the DSCP value
in the outer header is not appropriate, that value MUST be mapped to an
appropriate value for the domain". `dscp-map` under a peer is that mapping:
`copy` (the default), or one value 0 to 63 written into every tunnel header.

| Value | Linux | VPP |
|-------|-------|-----|
| `copy` | yes | yes (before this leaf, VPP wrote 0) |
| `0` | yes | yes |
| `1` to `63` | refused at commit: the kernel can only copy or write 0 | yes |

Commit refuses a value on a `mode transport` peer. Changing `dscp-map`
restarts the peer.

### Path MTU of a tunnel

On Linux the path MTU of a tunnel-mode SA is the path MTU of its outer route.
When a router on the way between the tunnel endpoints sends back an ICMP
Fragmentation Needed or Packet Too Big about an ESP packet, the kernel finds
the SA from the SPI in the quoted packet, lowers the outer route's PMTU, and
takes the ESP header, IV, ICV, padding and outer IP header off it to give the
inner MTU (RFC 4301 Section 8.2.1). A packet larger than that inner MTU is then
handled as Section 8.2.1 says:

| Packet | What happens |
|--------|--------------|
| IPv4 with DF set | dropped, and the sender gets an ICMP Fragmentation Needed carrying the inner MTU |
| IPv4 with DF clear | encrypted, then the ESP packet is fragmented and forwarded; no ICMP |
| IPv6 | dropped, and the sender gets a Packet Too Big carrying the inner MTU |

With the default `df-bit copy` the tunnel header carries the inner packet's DF
bit, so the routers return Fragmentation Needed and the PMTU is learned. With
`df-bit clear` an IPv4 tunnel header always carries DF clear, so the routers
fragment the tunnel packets, return nothing, and no PMTU is learned from them.
The SA's PMTU is then the MTU of the outer route: the first-hop link's, or a
PMTU other traffic to the same tunnel endpoint learned, which ages as below.
The table above still holds against that MTU, and a tunnel packet larger than
a link further on is fragmented by that router and reassembled by the far end.
The kernel also clears the DF bit of every IPv4 outbound SA when
`net.ipv4.ip_no_pmtu_disc` is set, whatever `df-bit` says, and `show vpn ipsec
dataplane sa` then reads `df-bit` `clear`. `ze doctor` reports it as
`doctor-ipsec-no-pmtu-disc`, naming each IPv4 `df-bit copy` peer it affects and
the fix, `set sysctl setting net.ipv4.ip_no_pmtu_disc value 0`.

<!-- source: internal/component/ike/engine/doctor_pmtu_disc.go -- checkIPsecNoPMTUDisc -->

A learned PMTU expires: after the aging period the SA's PMTU returns to the
MTU of the first-hop link, and the next large packet finds the path MTU again
(RFC 4301 Section 8.2.2, the RFC 1191 Section 6.3 reset). The period is the
kernel's route PMTU expiry, 600 seconds by default, one value per address
family of the tunnel endpoints, set like any other kernel tunable:

```ze
sysctl {
    setting net.ipv4.route.mtu_expires {
        value 300;
    }
    setting net.ipv6.route.mtu_expires {
        value 300;
    }
}
```

Commit refuses a period below 1 second or above 2147483. The period applies to
every PMTU the box learns, not only IPsec ones, and a PMTU already learned
keeps the period it was learned with.

The VPP dataplane learns no PMTU: VPP takes no action on an ICMP
Fragmentation Needed or Packet Too Big about an ESP packet, and its only path
MTU is a value configured per destination (`ip path-mtu`), which never ages.
Over VPP the SA's PMTU is the MTU of the outgoing interface.

<!-- source: internal/core/sysctl/known_linux.go -- init -->
<!-- source: internal/component/ike/dataplane/xfrm_linux.go -- xfrmNoPMTUDisc -->

<!-- source: internal/component/ike/ipsec/outer_header.go -- parseDFBit, parseDSCPMap, ValidateOuterHeader -->
<!-- source: internal/component/ike/dataplane/xfrm_linux.go -- xfrmDontEncapDSCP -->
<!-- source: internal/component/ike/dataplane/xfrm_linux.go -- xfrmNoPMTUDisc -->
<!-- source: internal/component/ike/dataplane/vpp.go -- vppTunnelFlags -->

## Security Policy Database entries

RFC 4301 Section 4.4.1 gives the Security Policy Database three dispositions:
"PROTECT, BYPASS, or DISCARD". A site-to-site peer produces the PROTECT
entries, because a protect entry names an ESP transform and a peer to negotiate
keys with. The other two name neither, so no negotiation can produce them and
they are written directly:

```ze
set vpn ipsec policy drop-guest action discard
set vpn ipsec policy drop-guest local prefix 10.0.0.0/24
set vpn ipsec policy drop-guest remote prefix 192.168.99.0/24
set vpn ipsec policy drop-guest order 800
```

Section 7.4 makes the discard disposition an obligation: "All implementations
MUST support DISCARDing of fragments using the normal SPD packet classification
mechanisms." The list above is the management interface Section 4.4.1 requires
for it.

| Leaf | Values | Default | Meaning |
|---|---|---|---|
| `action` | `bypass`, `discard` | none, required | What the entry does with matching traffic |
| `order` | 1 to 2147483647 | 1000 | Rank, lowest searched first |
| `direction` | `out`, `in`, `both` | `both` | Which half of the database the entry joins |
| `protocol` | 0 to 255 | 0 (any) | Next-layer protocol selector |
| `local prefix` | CIDR, bare host, `@group`, or `none` | none, required | Ze's own side of the boundary |
| `local port` | 1 to 65535, or `any` | `any` | Local port selector |
| `remote prefix` | CIDR, bare host, `@group`, or `none` | none, required | The far side of the boundary |
| `remote port` | 1 to 65535, or `any` | `any` | Remote port selector |
| `icmp-type` | 0 to 255, or `any` | `any` | ICMP message type, under protocol 1 or 58 |
| `icmp-code` | 0 to 255, `start-end`, or `any` | `any` | ICMP code or inclusive code range, under one `icmp-type` |

`both` installs a mirrored pair, one entry in each direction: the outbound entry
keeps local and remote as written, and the inbound entry swaps them, because the
local side of a flow is the destination of an inbound packet.

An entry also decides the traffic Ze forwards between a host behind it and the
outside, on a gateway where `local prefix` is a protected subnet. RFC 4301
Section 6 requires that the disposition of ICMP messages "that are not addressed
to the IPsec implementation itself" be "explicitly accounted for using SPD
entries", and the same entries account for any other forwarded traffic. Linux
checks a forwarded packet in its `fwd` policies and then in `out`, never in
`in`, so Ze installs more than the two halves above:

| Direction | Forwarded remote to local | Forwarded local to remote |
|---|---|---|
| `in` | a `fwd` entry with the entry's action, at its order, and for a bypass an `out` allow beneath every other entry | not decided by this entry |
| `out` | not decided by this entry | the `out` entry decides; a bypass also gets a `fwd` allow beneath every other entry |
| `both` | as `in` | as `out` |

The allows beneath every other entry only keep the final disposition of
`unmatched discard` from dropping what the entry passed: they never outrank a
tunnel or another entry. So an `in` or `both` bypass does not pass forwarded traffic
that a configured tunnel names. That takes `direction out`. `show vpn ipsec dataplane policy` lists every one of
these with role `operator`. Linux tells which way a forwarded packet travels only
by its addresses, so an entry whose local and remote prefixes overlap also
decides the overlapping part of the other direction.

A bypass with a port decides forwarded traffic only on Ze's runtime kernel.
RFC 4301 Section 7.4 requires "stateful fragment checking to accommodate BYPASS
traffic for which a non-trivial port range is specified". Ze's kernel performs
it: while any entry with a port is installed, its XFRM fragment guard
reassembles every forwarded fragment before the forward check, so that check
reads the ports of the whole datagram, and a fragment of no complete datagram is
never forwarded. Ze projects the bypass onto the forward check there and accepts
it. Any other Linux kernel classifies a forwarded fragment before reassembling
it, reading port 0 from every fragment but the first, so on such a kernel a
commit refuses a bypass with a port, unless its `local prefix` is one address of
this host (a /32 or /128 that an interface holds), because forwarded traffic on
that port would meet the next entry instead:

```ze
set vpn ipsec policy ssh-ze action bypass
set vpn ipsec policy ssh-ze protocol 6
set vpn ipsec policy ssh-ze local prefix 192.0.2.1/32
set vpn ipsec policy ssh-ze local port 22
set vpn ipsec policy ssh-ze remote prefix 198.51.100.0/24
```

is accepted on such a kernel when 192.0.2.1 is an address of this host, and
refused for a protected subnet such as 10.1.0.0/16. The refusal names two fixes:
`set vpn ipsec policy ssh-ze local port any`, which passes every port, or
building and booting Ze's runtime kernel, which keeps the port. A discard with a
port is accepted on every kernel and decides forwarded traffic; on a kernel
without the fragment guard a fragment after the first escapes it, because no
port can match that fragment. With VPP the refusal does not apply, because VPP
checks forwarded traffic in its inbound SPD. A configuration Ze starts with is
not refused: the entry is
installed for Ze's own traffic, logged at Error, and `ze doctor` reports it
(`ipsec-spd-forward-bypass`, code `doctor-ipsec-spd-forward-bypass`), also when
an address the entry named has left the host.

The default order of 1000 sits between the lowest order Ze accepts, 1, and a
peer's default rank of 2000, so an entry written with no order outranks the
tunnels and carves its hole out of them. Raise it above 2000 to let a tunnel
win instead. The order shares the range of `policy-priority` above, and no
order captures Ze's own IKE exchange.

A `discard` with an order after a peer also meets the packets that the tunnel of that peer
brought, on their way to the hosts behind this router. Commit refuses it and names two ways out:
a `local prefix` with the networks behind this router alone, or an `order` before every peer
whose packets the entry names, when you do want to drop those packets. That order also stops what the entry names and this router or
its hosts send into those tunnels. For a peer that does not name its networks it is a warning.

A `discard` that names only what the tunnel of one peer brings for another peer is another case,
in [SPD ordering](#spd-ordering). With an order after both peers it is accepted with a warning,
because it stops nothing while both tunnels are up.

A `bypass` with an order after a peer passes the traffic of that peer in the clear while its
tunnel is down.

The order must be total wherever it decides something (RFC 4301 Section 4.4.1:
the management interface "MUST support (total) ordering of these entries").
Two entries that overlap in selector and direction must carry different
orders, and so must an entry and a site-to-site peer whose traffic selectors
overlap it: commit refuses the pair, naming both, the shared order and the
`set vpn ipsec policy <name> order <n>` that separates them. Two overlapping
entries both left at the default 1000 are such a pair. Entries that do not
overlap may share an order, because no packet matches both. Two entries that
name the same selector in the same direction are refused whatever their
orders, because the kernel holds one policy per selector and the second would
replace the first. An entry and a site-to-site peer are refused for the same
reason when a policy the entry installs has the same selector and direction as the
policy that protects the peer's traffic, the one that drops it while the tunnel is down, or
the one that forwards it into the tunnel: the entry would replace it. To put an entry in the place of a peer, commit the deletion of
the peer first and the entry after it. The `out` and `fwd`
allows of a `bypass` that stand beneath every other entry do not count, because they wait. The refusal names both and
`delete vpn ipsec policy <name>`. Where the peer negotiates a narrower selector
than it configures, the kernel install is refused instead: the commit that adds
the entry fails with the same fix, and `ze doctor` reports an entry or a tunnel
refused at start. A peer bound with `vti bind` is not compared: its policies
live in the XFRM interface's own SPD. The entries reach the kernel lowest order
first, then by name.

An entry the kernel refuses to install fails the commit: the error names the
entry, the kernel's answer and `commit` as the retry, and the entries in force
before stay as they were. An edit installs the new form of an entry before it
removes the old one, and replaces it in place when the selector did not change,
so the traffic a discard entry names stays dropped while the edit lands. The
configuration the daemon starts with is never refused: an entry the kernel
refuses at start is left out, logged at Error, and reported by `ze doctor`
(`ipsec-spd-install`, code `doctor-ipsec-spd-install-refused`) with
a restart of Ze (`sudo systemctl restart ze` under ze.service, otherwise `ze signal stop`, then start ze again the way it was started) as the retry; any commit that changes `vpn ipsec` retries it
too. Ze also tries the entry again by itself, every 10
seconds while the catch-all is installed ([When the entry is not
there](#when-the-entry-is-not-there)). Ze logs one cause once, and one line when
the entry is in. When the kernel also refuses a step that puts things back (the old form of
an entry after a refused commit, or a half written before the refusal), or a
commit cannot remove the old form of an entry it changed or removed, the kernel
is left holding something the running configuration does not: `ze doctor`
reports it under the same check, code `doctor-ipsec-spd-undo-incomplete`, with
the direction, the prefixes, the priority and the kernel's answer, until a
commit rewrites that entry or a restart of Ze rebuilds the SPD. A tie the start finds is installed as it stands, logged at Error, and
reported by `ze doctor` under `config-plugin-verify`.

These rules are refused at commit rather than approximated at install time,
because a widened selector fails in both directions: a widened bypass passes
protected traffic in the clear, and a widened discard black-holes traffic the
operator meant to carry.

- Both prefixes are required, and they must share an address family. Each side accepts a canonical CIDR prefix, a bare host
  (normalized to `/32` or `/128`), a `@<name>` reference to a static CIDR
  `policy address-group`, or literal `none`. Prefixes with host bits set and
  live `dns`, `url`, `country`, or `dynamic` groups are refused at commit.
  One kernel policy selector carries one family, so when `@group` expands to
  multiple members, Ze projects every distinct same-family `(local, remote)`
  pair in flat XFRM policies (IPv4 pairs, then IPv6 pairs), keeping the
  entry's direction, protocol, ports, ICMP masks, and forwarded transit
  projections on every pair. Each named entry allows at most 256 projected
  pairs (`MaxSPDPolicyPairs`, up to 1,024 kernel policies across OUT, IN, FWD,
  and gate), checked before materializing the cross product and independent of
  the 64-pair negotiated peer limit.
- Family compatibility is checked before empty-complement inertness. Pairing
  two nonempty sides with no represented family in common (for example, an
  IPv6-only `cidr [ ::/0 ]; invert yes;` group with an IPv4 prefix) is refused
  as a family mismatch. When either side is explicit nobody (`none` or a group
  holding `none`), or when family-compatible sides leave zero concrete pairs
  after `invert yes`, the named policy becomes inert and installs zero kernel
  policies (even for `action discard`), withdrawing any earlier projections on
  reload.
- A port other than `any` needs `protocol` to name a transport that has ports:
  6 (TCP), 17 (UDP), 132 (SCTP) or 136 (UDP-Lite). DCCP (33) defines ports
  too, but Linux XFRM does not select on them, so a specific DCCP port is
  refused.
- A port range is not accepted. Each projected kernel selector carries a single
  port and mask, which expresses a block aligned on a power of two but not an
  arbitrary range, and Ze does not split a port range into multiple selectors.
- `action` has no default. A bypass written where a discard was meant passes
  exactly the traffic the entry exists to stop.
- `icmp-type` and `icmp-code` need `protocol` 1 (ICMP) or 58 (ICMPv6), and
  `icmp-code` needs an `icmp-type`. RFC 4301 Section 4.4.1.1 allows "a single
  type and a range of codes, a single type and ANY code, and ANY type and ANY
  code", and nothing else.
- An `out` or `both` entry with `icmp-type 0` and an `icmp-code` that includes
  0 (`any`, `0`, or a range starting at 0) is refused. Linux reads no ICMP type
  or code from an IP fragment, so the kernel classifies every fragment as type 0
  code 0, and it classifies forwarded traffic before reassembling it. The
  outbound half of such an entry would also pass in the clear, or drop, every
  forwarded ICMP fragment between its prefixes, whatever message it belongs to:
  the hazard RFC 4301 Section 7.4 names for a bypass. Write it with `direction
  in`, because traffic for Ze itself is reassembled before it is classified, or
  with an `icmp-code` range that starts at 1. Such an `in` entry decides only
  traffic for Ze: it installs no `fwd` entry, which would take every forwarded
  ICMP fragment the same way.

`vpn/ipsec` is a scoped startup block (`RegisterServiceBlock`), so a bad
`@group` reference or invalid SPD policy at daemon start leaves IPsec off with
`doctor-service-not-started` while unrelated services start. Commit, reload,
and `ze config validate` refuse the same configuration strictly.

<!-- source: internal/component/ike/ipsec/spd_policy.go -- parseSPDPolicy, SPDPolicy.EffectivePairs -->
<!-- source: internal/component/ike/ipsec/policy_group.go -- MaxSPDPolicyPairs, resolutionIsNobody, resolutionRepresentedFamilies -->
<!-- source: internal/component/ike/engine/spd_policy.go -- spdEntryPolicies, reconcileSPDPolicies, installSPDPoliciesAtStart -->
<!-- source: internal/component/ike/engine/register.go -- init -->

### ICMP type and code selectors

The kernel reads an ICMP message's type into the selector's source port and its
code into the destination port, and matches each under a mask. Ze installs a
type as one exact match, and a code range as the fewest mask-aligned blocks that
cover exactly that range, one kernel policy per block, added and removed
together. RFC 4301 Section 4.4.1.1 requires the test
`(T-start*256) + C-start <= (t*256) + c <= (T-end*256) + C-end`, and no code
outside the range matches. An ICMP message has one type whichever way it
travels, so a `both` entry installs the same type and code in each direction.

The same entries are the ICMP controls of RFC 4301 Section 6.1. Section 6.1.1
requires that an administrator can "accept or reject unauthenticated ICMP
traffic", at the granularity of ICMP type. An `in` entry with `discard` rejects
one type arriving at Ze, and with `bypass` accepts it. The Linux kernel checks
every ICMP message delivered to Ze against the inbound policies before it
processes it (`icmp_rcv`, `net/ipv4/icmp.c`, and its IPv6 counterpart):

```ze
set vpn ipsec policy no-redirect action discard
set vpn ipsec policy no-redirect direction in
set vpn ipsec policy no-redirect protocol 1
set vpn ipsec policy no-redirect icmp-type 5
set vpn ipsec policy no-redirect local prefix 0.0.0.0/0
set vpn ipsec policy no-redirect remote prefix 0.0.0.0/0
```

An `in` entry with an order after a peer does not stop what the tunnel of that peer brings. This
one has the default order 1000. Beside a peer with a lower `policy-priority`, such as 900,
redirects that its tunnel brings pass, for another tunnel, for your LAN and for this router.
So do redirects that go into its tunnel. When another peer has a higher `policy-priority`, such
as 2000, the commit warns, and names an order before both:

```text
vpn ipsec policy no-redirect (discard, order 1000) does not stop the packets that it names when the tunnel of site-to-site peer spoke-b brings them or takes them. The policy-priority of spoke-b is 900, so its tunnel comes before the discard.
```

With that order the entry is tried before the tunnel of each policy-based peer that it meets, and
stops the redirects there, unless an entry of yours with a lower order passes them. It does not
cover a peer with `vti bind`: what such a tunnel carries meets no `vpn ipsec policy` entry at its
interface. The commit is silent when every peer comes before the entry, so give it an order
before all peers in that case too.

To stop less, leave `no-redirect` as it is and write an entry of your own. This one stops the
redirects that `spoke-a` (`10.1.0.0/16`) sends to `spoke-b` (`10.2.0.0/16`) and no others. In an
`in` entry the sender is the remote side:

```ze
set vpn ipsec policy no-redirect-a-to-b action discard
set vpn ipsec policy no-redirect-a-to-b direction in
set vpn ipsec policy no-redirect-a-to-b protocol 1
set vpn ipsec policy no-redirect-a-to-b icmp-type 5
set vpn ipsec policy no-redirect-a-to-b local prefix 10.2.0.0/16
set vpn ipsec policy no-redirect-a-to-b remote prefix 10.1.0.0/16
set vpn ipsec policy no-redirect-a-to-b order 800
```

The warning about `no-redirect` stays, because the other redirects still pass.
<!-- source: internal/component/ike/engine/discard_between_tunnels.go -- outrankedDiscardWarnings -->

Section 6.1.2 asks for controls over ICMP error messages "received on the
protected side of the boundary, and directed to the IPsec implementation". Write
the same kind of `in` entry with the protected-side subnet as the remote prefix,
for example `remote prefix 10.1.0.0/16` and `icmp-type 3` to refuse Destination
Unreachable from the hosts behind Ze. Those hosts send in the clear, so the
entry decides every such message.

An `in` discard entry also decides ICMP that arrives on a Child SA. When the
peer's `icmp-error-check` is true (the default) and the message's own headers
do not match the SA, Ze's kernel checks the header an ICMP error carries after
its ICMP header, with addresses and ports reversed, and delivers the error when
that header matches the SA it arrived on. That check runs only for an ICMP
error type, so an echo request or any other non-error message from outside the
SA's selectors is dropped whatever bytes follow its ICMP header. And it never
passes a discard entry: an error that an `in` or `both` discard entry covers,
protocol 0 included, is dropped even when its payload matches the SA. Only the
`unmatched discard` catch-all lets a consistent error through, because Section
6.2 matches that error to the SA. Stock Linux does neither (`LL-XFRM-ICMP-TRANSIT`
in [Linux limitations](https://github.com/ze-software/ze/blob/main/docs/architecture/linux-limitations.md)); Ze refuses to
install a Child SA on a kernel that does not report the behaviour, and the
refusal names the command that builds Ze's kernel.

For an ICMP error forwarded to a protected host, Linux can search the reversed
quoted header before applying the final forwarding disposition. Ze uses the
namespace's XFRM forwarding default for `unmatched`, rather than a forwarding
catch-all that would hide that lookup. The Child SA's forwarding PROTECT
entries remain in force, including on an XFRM interface. With the check enabled,
a consistent quoted header can select that SA's policy; an inconsistent one is
dropped. Disabling the check requires the error's own headers to be allowed by
the SA's selectors and receive policy. It does not authorize an error outside
them. Ze preserves the namespace's inbound and outbound default dispositions
and restores the previous forwarding default when its SPD is released. Another
XFRM policy manager must coordinate default-policy writes with Ze; an observed
external change refuses a reload or restoration rather than being overwritten.
The diagnostic code `doctor-ipsec-forward-default` reports a missing host
permission, an unreadable default, a conflicting policy manager, or a restoration
that has not completed, as an error. Its finding names the next command. A shutdown failure
also remains in the error log when the daemon connection has already closed.

So commit accepts a discard entry beside a peer with `icmp-error-check true`,
in the default direction and protocol too, and the entry drops what it names.
A peer with `vti bind` checks ICMP that arrives on its xfrm interface at the
interface's `if_id`, where no `vpn ipsec policy` entry applies and the
interface's own catch-all decides.

These entries also decide forwarded ICMP traffic between a host behind Ze and
the outside. An `in` or `both` entry installs a `fwd` policy at its order, and
an `out` or `both` entry decides forwarded traffic leaving Ze, as shown in the
forwarding table above.

The VPP dataplane compares ports only for TCP, UDP and SCTP, so an ICMP type
entry there would match every ICMP message. The VPP backend refuses an operator
entry that sets `icmp-type` or `icmp-code` rather than matching every ICMP
message.

A tunnel can negotiate an ICMP selector too. IKE carries the type in the high
eight bits of the port and the code in the low eight; Ze programs the type and
code from the sending side's value in each direction.

On Linux a discard entry is an XFRM policy with action `block` and a bypass is
`allow` with no template. Ze's own entry that hands packets on into a tunnel is a bypass too.
`ip xfrm policy` shows it in `dir fwd` with one template of `level use`, which no packet has to
meet. `show vpn ipsec dataplane` reports the disposition of
every installed policy, including one another daemon installed.

On the VPP dataplane (`vpn ipsec backend vpp`), `vpn ipsec policy` entries
install into Ze's one VPP SPD bound to the interface `vpn ipsec interface` names
(`ze config validate`, commit, and reload refuse a VPP configuration that leaves
`vpn ipsec interface` unset). An entry VPP cannot express fails the apply rather
than being dropped silently.

Ze installs these entries when the configuration is applied and removes them
when the entry leaves the configuration or the engine stops. They need no peer,
no key and no negotiation, so they are in force whether or not any tunnel is up.

### The catch-all entry

RFC 4301 Section 5: "If no policy is found in the SPD that matches a packet
(for either inbound or outbound traffic), the packet MUST be discarded." The
Linux kernel does the opposite with no matching policy: it passes the packet in
the clear. Ze installs last IN and OUT entries for IPv4 and IPv6 at the largest
priority the kernel holds, so every entry above is searched first. Forwarding
uses the namespace's XFRM default disposition, after ordinary policies and the
ICMP quoted-header lookup. Its disposition is one leaf:

```ze
set vpn ipsec unmatched discard
```

| Value | Meaning |
|---|---|
| `discard` (default) | Traffic no entry matches is dropped, the disposition Section 5 names |
| `bypass` | Traffic no entry matches crosses the boundary in the clear, which is what the kernel did before the entry existed |

The default is `discard`, the entry RFC 4301 Section 4.4.1 asks for: "Every
SPD SHOULD have a nominal, final entry that matches anything that is otherwise
unmatched, and discards it." Until 2026-10-18 the default was `bypass`.

The catch-all also drops the router's own traffic wherever it crosses in
the clear:

- BGP sessions, SSH and web logins, DNS and NTP.
- ICMP: ping, traceroute, the probes of `show mtu`, and the path-MTU errors
  ("fragmentation needed", "packet too big") that tell the router to send
  smaller packets.
- IPv6 neighbor discovery. It is ICMPv6 (protocol 58), and the catch-all
  matches every protocol, so with no bypass the router cannot resolve an IPv6
  neighbor on a link and sends it nothing.

Only Ze's own IKE sockets (UDP 500 and 4500, exempted by per-socket bypass
policies with SPD `socket` and role `ike-bypass`), the negotiated tunnels, and
your `policy` entries stay open. So write a `bypass`
entry under `policy` for every flow that must still cross in the clear, for
example a BGP neighbor:

```ze
set vpn ipsec policy frr-bgp action bypass
set vpn ipsec policy frr-bgp local prefix 172.28.0.2/32
set vpn ipsec policy frr-bgp remote prefix 172.28.0.4/32
```

and ICMP for both address families, which keeps ping, traceroute, `show mtu`,
path-MTU errors and IPv6 neighbor discovery working:

```ze
set vpn ipsec policy icmp4 action bypass
set vpn ipsec policy icmp4 protocol 1
set vpn ipsec policy icmp4 order 3000
set vpn ipsec policy icmp4 local prefix 0.0.0.0/0
set vpn ipsec policy icmp4 remote prefix 0.0.0.0/0
set vpn ipsec policy icmp6 action bypass
set vpn ipsec policy icmp6 protocol 58
set vpn ipsec policy icmp6 order 3000
set vpn ipsec policy icmp6 local prefix ::/0
set vpn ipsec policy icmp6 remote prefix ::/0
```

Order 3000 ranks these entries after a tunnel's default 2000, so ICMP that a
tunnel's traffic selectors cover still goes through the tunnel. While that tunnel is
down, the same ICMP leaves in the clear, because your entry passes it. To keep it inside, give
the entries the prefixes that need ICMP in the clear instead of `0.0.0.0/0` and `::/0`. These entries
carry ICMP errors in clear, so commit refuses them beside a site-to-site peer
whose `icmp-error-check` is true and that has no `vti bind` (see ICMP error
messages above): set `icmp-error-check false` on each such peer, and the
entries then decide where an error goes. The refusal and the startup log below print the same ICMP
example.

Or write `set vpn ipsec unmatched bypass` to pass all of that traffic, with
the same `icmp-error-check false` on each site-to-site peer that has no
`vti bind`.

Ze cannot list those flows for you: they live in every other part of the
configuration and in the routing table, and an exemption list that missed one
would cut it with nobody told. Instead, a commit that would turn the discard on
while `unmatched` is unset is refused, so nobody configuring `vpn ipsec` over
SSH cuts their own session by default:

```
ike config: this commit turns on the SPD catch-all DISCARD without saying so: `vpn ipsec unmatched` is not set and its default is discard (RFC 4301 Section 4.4.1). ...
```

The refusal names what stays open, including how many `policy` bypass entries
you have, and the two commands that settle it: add the `bypass` entries, then
`set vpn ipsec unmatched discard`; or `set vpn ipsec unmatched bypass`. It
fires only when the commit would turn the discard on: a written `unmatched`
leaf, either value, always passes, and so does a commit to a box whose catch-all
already discards.

The check runs on commit only. A configuration the daemon starts with is not
verified, so a file that leaves `unmatched` unset starts with the discard, the
default, whichever release saved it: write `unmatched bypass` into it to keep
passing unmatched traffic, or `unmatched discard` to state the default.
Ze writes the conversion of an older config format only once it has a stable
release, so no start-time step writes the former bypass default into a file
([config migration](https://github.com/ze-software/ze/blob/main/docs/config-migration.md)).
<!-- source: internal/component/ike/engine/unmatched.go -- warnImplicitDiscardAtStart -->

When the daemon starts with the discard in force by default, it logs it at
error level, with the same facts and commands as the refusal, so the console
says why BGP or SSH went quiet:

```
ike: the SPD catch-all DISCARD is in force because `vpn ipsec unmatched` is not set and its default is discard (RFC 4301 Section 4.4.1): ... bypass-entries=0 code=doctor-ipsec-implicit-discard
```

`ze doctor` reports the same state for as long as it lasts, as the error
`doctor-ipsec-implicit-discard` with the same text, and names
`set vpn ipsec unmatched discard` as the fix that confirms the default.
<!-- source: internal/component/ike/engine/doctor_implicit_discard.go -- checkIPsecImplicitDiscard -->

A box with no `vpn ipsec` block keeps a `bypass` catch-all: it configured no
IPsec boundary.

Ze's own IKE traffic crosses either way, so the tunnels can still be
negotiated and rekeyed. The exemption is not an SPD entry: each IKE socket Ze
opens on UDP 500 and 4500 carries a bypass policy of its own, in both
directions, which the kernel consults before any SPD entry. It covers only
datagrams that start or end on those sockets, so a host behind Ze that sends
from port 500 or 4500 is still protected by the tunnel, and the bypass goes
with its socket. `show vpn ipsec dataplane policy` lists each one with SPD
`socket` and role `ike-bypass`. When the kernel refuses that bypass, Ze keeps
the socket and `ze doctor` reports it under `ipsec-ike-socket-bypass`, code
`doctor-ipsec-ike-socket-bypass`, with the cause the kernel's answer shows and
its fix. `EPERM`: Ze runs without `CAP_NET_ADMIN`; under ze.service run
`sudo systemctl stop ze && sudo ze install systemd --force --start`, otherwise
restart ze as root or holding `CAP_NET_ADMIN`. `ENOPROTOOPT`: the kernel lacks
`CONFIG_XFRM`; boot a kernel built with it (Ze's own kernel carries it), then
restart Ze. `EACCES`: SELinux or AppArmor refused the socket option; find the
denial with `sudo journalctl -b --grep 'avc:|apparmor="DENIED"'`, allow it, then
restart Ze. Any other answer names both causes. Restart Ze with
`sudo systemctl restart ze` under ze.service, otherwise `ze signal stop`, then
start ze again the way it was started. Ze's SPD entries appear on the first apply,
the catch-all first. The catch-all is re-asserted on every apply. When the
engine stops, every tunnel is torn down first, then your `policy` entries are
removed, and the catch-all goes last, so no Ze entry is ever in
force without it. If any of those entries cannot be removed, the catch-all
stays installed beneath it, and the daemon logs a warning naming each entry
left as the command that removes it in the dataplane's own tool. On the Linux
kernel that is the exact `ip xfrm policy delete` command: direction, prefixes,
protocol, ports and `if_id`, so two entries that differ only by port get two
different commands. On VPP it is the `vppctl ipsec policy del` command for the
entry VPP holds.

#### When the entry is not there

A catch-all that is not installed leaves a packet no entry matches meeting no
entry at all, which RFC 4301 Section 5.2 forbids ("If there is no match,
discard the traffic"), so Ze never reports such a commit as applied,
whichever value `unmatched` holds. The configuration the daemon starts with is
never refused for it: Ze installs every catch-all entry the kernel accepts and
the rest of the block, logs the failure at Error, and `ze doctor`
(`ipsec-spd-install`, code `doctor-ipsec-spd-catch-all-missing`) says the
catch-all, under `discard` the default discard, is not in force, with the
kernel's answer and its fix. Until the catch-all is in, the kernel passes
traffic that no entry matches in the clear.

On the Linux kernel backend Ze then tries the catch-all again every 10 seconds,
until the kernel accepts it. You need no commit and no restart once the cause is
gone. Ze logs one cause once, not at each try. When the catch-all goes in, the
`ze doctor` finding is gone and the log says:

```
ike: the SPD catch-all is now installed, `vpn ipsec unmatched discard` is in force
```

Ze also tries again each `policy` entry the kernel refused at the start: right
after the catch-all goes in, then every 10 seconds while the catch-all is
installed, until the kernel accepts the entry. This matters most with `discard`,
because a refused `bypass` entry can be the one that lets your SSH session in. Ze
does not try these entries while the catch-all is missing. When an entry goes in,
its `ze doctor` finding is gone and one log line names it. An entry that drops the
traffic of a tunnel that is down is tried again every 10 seconds too, also while the
catch-all is missing.
<!-- source: internal/component/ike/engine/final_entry_retry.go -- retryRefusedFinalEntries, operatorEntryRetryClause -->
<!-- test: internal/component/ike/engine/final_entry_retry_operator_test.go TestRefusedOperatorEntryRetriedUnderTheDiscard -->

If `unmatched` is not set, the log line about the default discard (above) follows
the first try of the `policy` entries after the catch-all goes in, because the
discard now drops the router's own clear traffic.

Some causes do not go away by themselves. A running Ze cannot gain
`CAP_NET_ADMIN`, and a kernel cannot gain a feature it was built without. For
those, the fix `ze doctor` names is needed. It restarts Ze: with
`sudo systemctl restart ze` under ze.service, otherwise with `ze signal stop`,
then a start of ze the way it was started.

On the VPP backend Ze tries again in the same way. While `vpn ipsec interface` names
an interface that VPP does not have yet, each try looks for that interface first.

On both backends, when Ze cannot take over the rules of an earlier Ze yet, each try repeats that
takeover, and no tunnel starts before it succeeds ([on the Linux kernel](#when-ze-restarts-or-stops),
[on VPP](../vpp/index.md#when-ze-restarts-and-vpp-does-not)).

**When Ze holds the discard back.** A commit can be refused at the catch-all
while Ze still tries to install the one from the start. That commit has already
changed the `policy` entries, so an entry of the running configuration can be
missing. It may be the entry that lets your SSH session in. So Ze does not
install the `discard` catch-all in that state. `ze doctor` keeps the finding,
names the missing entry, and gives the restart of Ze as the fix. Until then the
kernel still passes unmatched traffic in the clear. There are two ways out:

- Restart Ze. The start installs the catch-all and your `policy` entries again.
- Commit a change to `vpn ipsec`. When the kernel accepts it, the `policy`
  entries and the catch-all of the new configuration are in.

Ze never holds back a `bypass` catch-all, because it drops nothing. On the VPP backend
the hold ends when VPP restarts, because Ze puts no IPsec rules in force without the
catch-all.

What happens in each situation:

| Situation | `discard` | `bypass` |
|---|---|---|
| The VPP backend, whose single SPD is bound to `vpn ipsec interface <name>` | Accepted; Ze installs the `catch-all` `IN` and `OUT` `DISCARD` entries at `PriorityUnmatched` (`math.MinInt32` in VPP) on that bound WAN SPD | Accepted; Ze installs the `catch-all` `IN` and `OUT` `BYPASS` entries at `PriorityUnmatched` on that bound WAN SPD, passing unmatched traffic in the clear. This is not an RFC 4301 gap: the packet matches an SPD entry, and the entry says bypass |
| A build off Linux, or a kernel without XFRM | Refused at commit; a start runs without the entry and reports it, as in the row above | A commit is refused; a start runs without the entry, logs it at Error and `ze doctor` reports it. Fix: run Ze on a Linux kernel with XFRM (`CONFIG_XFRM_USER`) |
| No dataplane loaded (the daemon logged that the load failed) | Refused at commit, and a start fails: the configure step returns the error | The apply fails, at start too. Fix: the cause the daemon logged |
| The install itself fails when the configuration is applied, which includes a daemon without `CAP_NET_ADMIN`: it can open the XFRM socket, so the commit check passes, and the kernel refuses the install | A commit fails with the error and is not reported applied. A start installs every entry the kernel accepts, logs the failure at Error, and `ze doctor` reports that the default discard is not in force | Same as `discard`, the finding naming the bypass entry. Fix: the one for the kernel's answer, in the table below |
| Before the first configuration is applied, and after Ze stops | The IPsec engine holds no SPD entry and no SA, so it is not acting as an IPsec implementation and no packet is looked up in an SPD of its own; the kernel passes traffic as it does with no IPsec configured. Three exceptions: an entry the engine could not remove on stop keeps the catch-all beneath it (the warning names both), the entries of a Ze that [restarts](#when-ze-restarts-or-stops), was killed or crashed stay in force in the kernel or in VPP until the next Ze has its own in ([how to remove them](#rules-that-a-killed-ze-leaves-in-the-linux-kernel)), and OSPFv3 authentication with manual keys installs its own SAs, protocol 89 PROTECT policies, and per-interface `ospf-catch-all` `DISCARD` entries | Same |

A start of Ze and a later commit install the entries in a different order:

| Step | Start of Ze | Commit on a running engine |
|---|---|---|
| 1 | the catch-all | the `policy` entries, then on the Linux kernel the entries that drop the traffic of a tunnel that is down |
| 2 | the `policy` entries, then on the Linux kernel the entries that drop the traffic of a tunnel that is down | the catch-all |
| 3 | the cookie threshold, then the peers | the cookie threshold, then the peers |

The order of a start has a cost with `discard`. Between the catch-all and your
`bypass` entries, traffic those entries are meant to pass matches only the
catch-all and is dropped. The window lasts as long as Ze takes to install the
`policy` entries. The commit that adds the first `vpn` block starts the engine,
so it has the order and the window of a start. To avoid the window on a router
that is in service, commit the `bypass` entries with `unmatched bypass` first,
then set `unmatched discard` in a later commit.

A commit on a running engine has no such window. When it turns `discard` on, your
`bypass` entries are in before the catch-all starts to drop, and the new form of
a changed entry goes in before the old one comes out. That order has another cost. A commit refused at the catch-all has
already changed the `policy` entries, and Ze does not put the previous ones back.
The cookie threshold and the peers stay as they were. The next accepted commit
that changes `vpn ipsec`, or a restart of Ze, installs the entries of its own
configuration.
<!-- source: internal/component/ike/engine/final_entry_retry.go -- finalEntryRetry, retryNodeWideFinalEntry, missingRunningEntry, unmatchedHeldRefusal -->
<!-- source: internal/component/ike/engine/apply.go -- applyConfigLocked, assertUnmatched, retryPolicyInterface -->
<!-- source: internal/component/ike/engine/spd_policy.go -- reconcileSPDPolicies, installSPDPoliciesAtStart -->
<!-- test: internal/component/ike/engine/final_entry_retry_test.go TestFinalEntryRetriedAfterStart -->
<!-- test: internal/component/ike/engine/final_entry_retry_node_test.go TestOperatorEntriesFollowTheNodeWideEntry, TestRetryHoldsTheDiscardWhileARunningEntryIsMissing, TestVPPFinalEntryRetriedKeepsTheTunnelEntries -->
<!-- test: internal/component/ike/engine/final_entry_retry_kernel_linux_test.go TestFinalEntryRetryInstallsAgainstTheKernel -->

#### Route-based tunnels under `discard`

The Linux kernel keeps one policy database for each XFRM `if_id`. The
catch-all lives at `if_id` 0, and a peer with `vti bind` installs its Child SA
policies at the `if_id` of that XFRM interface. A packet routed into the
interface is looked up at `if_id` 0 first, and only reaches the interface's own
policies once it gets there. Under `discard` it would meet the catch-all on
the way and be dropped, and under both values the entry that drops the traffic of
another tunnel that is down. So for every XFRM interface a peer binds, Ze installs
`bypass` entries at `if_id` 0, ranked just before those and below every
`policy` entry and every Child SA policy:

| Entry | Matches | Why |
|---|---|---|
| out and fwd, IPv4 and IPv6 | any address, output device the XFRM interface | Forwarded traffic, and the router's own IPv4 traffic, carry the output device into the lookup |
| out, IPv6 | source each IPv6 address the XFRM interface holds, any destination | The router's own IPv6 traffic is looked up before the kernel records the output device |

The first row is installed under both values of `unmatched`, the second under `discard`
alone.

**Known defect: under `discard` no answer reaches the LAN.** A host behind Ze can send into a
route-based tunnel, and the answer that comes out of it is dropped at the `if_id` 0 catch-all
(`XfrmOutPolBlock`). Ze's own traffic through the tunnel works. Until this is corrected, write
`unmatched bypass` beside a route-based tunnel. What a route sends into the XFRM interface still
goes through the tunnel or is dropped. Everything that no entry names then passes in the clear,
so a firewall has to decide about it.

Each bound XFRM interface's own database also gets final `discard` entries in
IN and OUT for IPv4 and IPv6 at the interface's `if_id`, ranked last, so
the interface's Child SA policies are always searched first. A packet routed
into the interface that no Child SA covers is dropped there and counted by the
kernel's `XfrmOutPolBlock` counter. This entry discards under both values of
`unmatched`: an XFRM interface has no path in the clear, because the kernel
drops a packet there that matches no Child SA whatever entry it meets, so a
`bypass` at the interface would only be listed as one. It goes in before the
`if_id` 0 entries above hand any packet to the interface, and comes out after
them. Its FWD lookup uses the namespace default after the Child policies and
ICMP quoted-header lookup; a tunnel-mode packet no policy covers is still
rejected even when that default accepts.

The entries follow the interface: Ze reads its index and
addresses and `if_id` through the interface resolver, and reads them again when an
interface address is added or removed or an interface is created. An address
the interface loses takes its entry with it, and the entries are removed when
no peer binds the interface and when the engine stops; the `if_id` 0 entries also
leave when `unmatched` turns to `bypass`. An interface that reports `if_id` 0 is
treated as one that cannot be read, because `if_id` 0 is the node-wide database. If the interface cannot be read, its entries stay as they were and
the daemon logs a warning. If an `if_id` 0 entry cannot be installed, the daemon
logs an error and `ze doctor` reports it (`doctor-ipsec-spd-exemption-missing`)
until the next commit or address change installs it: the tunnel's traffic is then
dropped by the catch-all. If an
interface's own final entry cannot be installed, which includes a daemon without
`CAP_NET_ADMIN`, a commit is refused as it is for the node-wide catch-all. A
start is not refused: the daemon logs it at Error and `ze doctor`
(`doctor-ipsec-spd-catch-all-missing`) says that interface's default discard is
not in force. Either way no `if_id` 0 entry hands that interface any traffic. Without its final entry the
kernel would still accept an unmatched inbound packet that arrived under a
transport-mode or offloaded state. Fix: the one for the kernel's answer, in the
table below, then commit again. An interface address change meets the same failure with no commit
to refuse, so the daemon logs it as an error, `ze doctor` reports it under the same
code, and the next commit that changes `vpn ipsec` fails until the entry goes in.
After a refusal at a start or at an address change, Ze tries that interface's entry again
every 10 seconds, as it does for the node-wide catch-all, and logs one line when
it is in. The `if_id` 0 entries of that interface follow it. An interface
whose entry is missing holds back neither the node-wide catch-all nor another
interface. If Ze cannot read such an interface, the finding stays, and the
warning comes once for each cause. All of this section is about the Linux kernel
backend. VPP keeps no policy database for each XFRM interface, so there is no
such entry to try again. On a reload that
turns `discard` on, the entries go in before the catch-all changes, so a
running tunnel never loses traffic.
<!-- source: internal/component/ike/engine/final_entry_retry.go -- retryInterfaceFinalEntries -->
<!-- source: internal/component/ike/engine/unmatched_xfrm_interface.go -- followXFRMInterfaces, recordInterfaceCatchAllRefusals, readBoundXFRMInterface -->
<!-- test: internal/component/ike/engine/final_entry_retry_interface_test.go TestInterfaceFinalEntryRetriedAfterStart, TestAddressEventRecordsARefusedInterfaceFinalEntry, TestUnreadInterfaceKeepsItsFinalEntryFinding -->

Each of these refusals, of the node-wide catch-all, of an interface's final
entry or of an `if_id` 0 exemption, names its cause from the kernel's answer,
and so does a refused tunnel-source rule (NETLINK_ROUTE) or a refused
publication of the tunnel-source guard's nft table (NETLINK_NETFILTER). The fix
ends in a restart of Ze (`sudo systemctl restart ze` under ze.service, otherwise
`ze signal stop`, then start ze again the way it was started); a refused commit
also needs the commit again. On the Linux kernel backend a catch-all or an
interface's final entry that was refused at a start needs that restart only when
the cause is in Ze's own process or in the kernel's build. Otherwise remove the
cause, and Ze installs the entry at its next try.

| Kernel answer | Cause | Fix |
|---------------|-------|-----|
| `EPERM` | Ze runs without `CAP_NET_ADMIN`, which the kernel asks of the request | under ze.service `sudo systemctl stop ze && sudo ze install systemd --force --start`; otherwise restart ze as root or holding `CAP_NET_ADMIN` |
| `EPROTONOSUPPORT` (XFRM, nftables), `EOPNOTSUPP` (nftables), `EAFNOSUPPORT` (IPv6 rule) | the kernel is built without `CONFIG_XFRM_USER`, `CONFIG_NF_TABLES` or `CONFIG_IPV6_MULTIPLE_TABLES` | boot a kernel built with it (Ze's own kernel carries all three), then restart Ze |
| `EACCES` | SELinux or AppArmor refused the netlink request; no capability changes that | find the denial with `sudo journalctl -b --grep 'avc:\|apparmor="DENIED"'`, allow Ze those netlink requests in that policy, then restart Ze |
| Ze's own SPD record refused the entry | the kernel was not asked: another entry holds that selector, as the error says | remove that cause, then restart Ze |
| anything else | Ze does not classify the answer, so the error is the only account of the cause | remove that cause, then restart Ze |
<!-- source: internal/component/ike/engine/netlink_refusal.go -- netlinkRequest.faultOf, cause, fix -->

The IPv6 source entry is wider than the interface it stands for: an IPv6
packet sourced from the XFRM interface's own address but routed out of another
interface would match it too. Under `unmatched discard` Ze therefore guards each
such address, and installs its source entry only while the guard holds:

- A rule `from <address>/128` looks the packet up in a routing table Ze owns
  for the interface (tables 3000 to 3999, routes marked `ze-ipsec-guard`). The
  table holds a route into the interface for every IPv6 remote traffic selector
  of a Child SA bound to it, and ends in `unreachable ::/0`. A program that
  binds the tunnel address as its source is sent into the tunnel, or told the
  destination is unreachable.
- The nft table `ze_ipsec_source_guard` drops, at postrouting, IPv6 from the
  address leaving through any other interface. This catches the packet whose
  source the kernel picked after routing it, which no source rule sees.

So traffic from a tunnel address leaves only through its tunnel, and the
operator's own routing table IDs 1000 to 3999 are refused because Ze reserves
them. If the kernel refuses the rule or the nft table, the address gets no
source entry, so IPv6 host traffic from it routed into the interface is dropped
by the catch-all. The daemon logs an error and `ze doctor` reports the
interface, the address and the refused step
(`doctor-ipsec-source-guard-missing`), with the cause and the fix from the
table above, until the next commit or address change installs it. A peer whose `local-address` is an address of an interface some peer
binds with `vti bind` is refused at commit: the guard would send its IKE
traffic into its own tunnel. Set `local-address` to an address of the WAN
interface instead.

<!-- source: internal/component/ike/engine/unmatched_xfrm_interface.go -- xfrmInterfaceExemptions, interfaceSPDCatchAll, planXFRMInterfaceEntries, installXFRMInterfaceEntries, pruneXFRMInterfaceEntries -->
<!-- source: internal/component/ike/engine/source_guard.go -- guardSources, refuseTunnelAddressAsIKEEndpoint, install, prune, sourceGuardTerms, guardTunnelRoute -->
<!-- source: internal/core/iprule/iprule.go -- IPsecSourceGuardTables, Reserved -->
<!-- source: internal/core/iprule/priorities.go -- IPsecSourceGuardPriority -->
<!-- source: internal/component/ike/engine/dynamic_wan.go -- startAddressWorker, followAddress -->
<!-- source: internal/component/ike/dataplane/dataplane.go -- PriorityUnmatchedXFRMInterface -->

<!-- source: internal/component/ike/ipsec/config.go -- parseUnmatched -->
<!-- source: internal/component/ike/engine/unmatched.go -- unmatchedPolicies, installUnmatched, verifyUnmatchedEnforceable, refuseImplicitDiscard, warnImplicitDiscardAtStart -->
<!-- source: internal/component/ike/engine/apply.go -- applyConfig -->
<!-- source: internal/component/ike/dataplane/dataplane.go -- CatchAllInstaller -->
<!-- source: internal/component/ike/ipsec/spd_policy.go -- SPDPolicy, parseSPDPolicy, ValidateSPDPolicies -->
<!-- source: internal/component/ike/engine/spd_policy.go -- spdPolicyParams, reconcileSPDPolicies, installSPDPoliciesAtStart, spdInstallOrder -->
<!-- source: internal/component/ike/engine/spd_order.go -- spdOrderRefusals, verifySPDOrder, warnSPDOrderAtStart -->
<!-- source: internal/component/ike/engine/doctor_spd_install.go -- answerSPDInstall, recordSPDReconcile -->
<!-- source: internal/component/ike/engine/doctor_ike_socket_bypass.go -- answerIKESocketBypass -->
<!-- source: internal/component/ike/engine/doctor_source_guard.go -- answerSourceGuard, sourceGuards.findings -->
<!-- source: internal/component/ike/dataplane/xfrm_linux.go -- xfrmPolicyAction -->
<!-- source: internal/component/ike/dataplane/vpp_policy.go -- vppSPDAction -->

### Application overrides

RFC 4301 Section 4.4.1: "However, the system administrator MUST be able to
specify whether or not a user or application can override (default) system
policies." On Linux an application overrides the SPD by setting a per-socket
policy (`IP_XFRM_POLICY`, `IPV6_XFRM_POLICY`, and the older `IP_IPSEC_POLICY`
and `IPV6_IPSEC_POLICY`). The kernel consults it before any SPD entry, so one
ALLOW socket policy takes that socket past every entry, the discard catch-all
included. Linux asks only for `CAP_NET_ADMIN`, and a Ze appliance gives that to
every external plugin it starts. One leaf decides:

```ze
set vpn ipsec application-override deny
```

| Value | Meaning |
|---|---|
| `deny` (default) | Ze attaches a cgroup BPF program to the cgroup2 root that refuses those four options with `EPERM` to every process in Ze's network namespace except Ze itself. Every other setsockopt passes untouched, and a process in another network namespace (which has its own SPD) is not affected |
| `allow` | No program. Linux's own `CAP_NET_ADMIN` check is the only gate, and you accept that a holder can take its sockets out of the SPD |

A box with no `vpn ipsec` block attaches nothing: it has no SPD to protect.

Ze sets a socket policy on three kinds of socket of its own, and the program lets
Ze do so. `show vpn ipsec dataplane policy` names each by its role:

| Role | Socket | What the policy does |
|---|---|---|
| `esp-form-socket` | The ESP form reader (see "Both ESP wire forms") | Lets the reader receive the ESP packets it hands back to IPsec |
| `ike-bypass` | The IKE sockets | Keeps IKE outside the IPsec policy, so it can negotiate the SAs |
| `ospf` | The OSPFv3 socket of an interface with an `ipsec` block (see the [OSPF guide](../ospf/index.md#ospfv3-ipsec-rfc-4552)) | Refuses every packet that IPsec did not protect. It exempts nothing |

The program recognises Ze by its process id inside Ze's own PID namespace, so
this holds when Ze runs in a container. It does not hold for OSPF run as a
separate process: OSPFv3 then stays down on an interface with an `ipsec` block
while the value is `deny`.
<!-- source: internal/component/ike/dataplane/policy_role.go -- socketPolicyRole -->
<!-- source: internal/component/ike/dataplane/override_guard_linux.go -- overrideGuardInstructions -->

`deny` needs `CAP_BPF` and `CAP_NET_ADMIN`, a cgroup2 mount (Ze finds it in
`/proc/self/mountinfo`; gokrazy's init and systemd both mount it at
`/sys/fs/cgroup` at boot) and a kernel with
`CONFIG_CGROUP_BPF`, Linux 6.10 or later, both of which Ze's kernel carries. The
version matters on a distribution kernel: the guard names its caller with
`bpf_get_ns_current_pid_tgid`, which Linux offers to a cgroup program only from
6.10 (`bpf_base_func_proto` in `kernel/bpf/helpers.c`; 6.9's
`cg_sockopt_func_proto` does not offer it), so an older kernel refuses to load the
guard. When any of them is missing the apply fails rather than run without the
guard, and the refusal names the cause Ze reads from the kernel's answer, that
cause's fix and no other cause's, and `allow` as the way to accept the risk instead:

```
vpn ipsec application-override deny: Ze could not attach its setsockopt guard to the cgroup2 root: <cause> (<kernel error>). Without it any process holding CAP_NET_ADMIN can exempt its sockets from the IPsec policy. To fix it: <fix>
```

| Kernel answer | Cause | Fix |
|---------------|-------|-----|
| `EPERM` | ze lacks `CAP_BPF` or `CAP_NET_ADMIN`, which `bpf_prog_load` asks of a cgroup setsockopt program | the capability remedy for this process, then commit again, or set `vpn ipsec application-override allow` to accept that risk |
| no cgroup2 mounted | the guard has no cgroup2 hierarchy to attach to | `sudo mount -t cgroup2 none /sys/fs/cgroup`, then commit again, or set `vpn ipsec application-override allow` to accept that risk |
| anything else | Ze cannot tell the cause: a kernel before Linux 6.10 refuses the guard's `bpf_get_ns_current_pid_tgid` call (`EINVAL`), and a security module can refuse the program (`EACCES`, which the verifier also answers) | `set vpn ipsec application-override allow` to accept that risk, or keep `deny` on Linux 6.10 or later (Ze's own kernel) |
<!-- source: internal/component/ike/engine/application_override.go -- attachOverrideGuard, overrideGuardFaultOf, overrideGuardRefusalFix -->
<!-- source: internal/component/ike/dataplane/override_guard_linux.go -- overrideGuardInstructions -->

Until an apply succeeds, `show doctor` reports the same refusal as
`doctor-ipsec-override-guard` with its cause-specific fix (the systemd repair
only when Ze established that it runs under `ze.service`, otherwise the
capabilities to start Ze with; the cgroup2 mount when no cgroup2 hierarchy is
mounted; or `set vpn ipsec application-override allow`). Because
`ipsec-application-override` is a runtime check declared by the IKE engine,
`show doctor` and a daemon-answered `ze doctor` reach it, while an offline `ze doctor` with no running daemon
reports `doctor-runtime-not-checked` instead of reading empty engine state as
healthy.

<!-- source: internal/component/ike/engine/doctor_runtime.go -- engineDoctorChecks -->
<!-- source: internal/component/ike/engine/doctor_application_override.go -- applicationOverrideCheckDecl, answerApplicationOverride, checkIPsecApplicationOverride -->
<!-- source: internal/component/ike/engine/application_override.go -- overrideRefusal, appliedOverride -->
<!-- source: internal/component/doctor/answer.go -- Answer -->
<!-- source: internal/component/doctor/local_route.go -- answerLocalWith -->

A reload moves between the two values with no restart, and removing `vpn ipsec`
detaches the program after the catch-all leaves.

What the guard cannot do, and what `ze doctor` reports instead:

| Limit | Why | Doctor |
|---|---|---|
| A socket policy set before the guard attached, or while `allow` held, stays until its socket closes | The kernel offers no way to delete a socket policy, and its dump names no owning process | `doctor-ipsec-socket-policy`, a warning per policy that is not Ze's, under `deny` |
| A `CAP_NET_ADMIN` holder can still write the SPD itself over netlink | cgroup BPF has no hook on a netlink write, and Linux treats that holder as an administrator | `doctor-ipsec-spd-writer`, a warning naming each such process and its command; `doctor-ipsec-spd-writer-unknown` when `/proc` hides processes from Ze (not mounted, `hidepid`, no ptrace access), so it cannot tell |
| A process holding `CAP_SYS_ADMIN` or `CAP_BPF` can detach the program | It is an ordinary cgroup link | `doctor-ipsec-override-guard`, an error when the guard is not attached under `deny` |

`show vpn ipsec dataplane policy` lists every socket policy with SPD `socket`,
its direction, and its role: `esp-form-socket`, `ike-bypass` or `ospf` for Ze's own, and
`socket-override` for any other.

<!-- source: internal/component/ike/ipsec/yang/ze-ipsec-conf.yang -- application-override -->
<!-- source: internal/component/ike/dataplane/override_guard_linux.go -- attach, overrideGuardInstructions, currentPIDNamespace -->
<!-- source: internal/component/ike/engine/application_override.go -- applyApplicationOverride, releaseApplicationOverride -->
<!-- source: internal/component/ike/engine/doctor_application_override.go -- checkIPsecApplicationOverride, checkIPsecSPDWriters -->

## Both ESP wire forms

RFC 7296 Section 2.23 requires a device that supports NAT traversal to receive
UDP-encapsulated ESP and bare ESP at any time. One Linux XFRM state serves one form
([LL-XFRM-STATE-ONE-ESP-FORM](https://github.com/ze-software/ze/blob/main/docs/architecture/linux-limitations.md#ll-xfrm-state-one-esp-form)).
Ze serves the second form beside the kernel, on a Child SA whose inbound state
is UDP-encapsulated: one whose IKE SA runs on port 4500, with or without a NAT.
One established Child SA therefore keeps carrying traffic when its peer changes
ESP form mid-session, with no rekey and no delete.

<!-- source: internal/component/ike/dataplane/xfrm_linux.go -- InstallSA, the AcceptBothESPForms branch -->
<!-- source: internal/component/ike/engine/child.go -- inbound.AcceptBothESPForms -->
<!-- source: internal/component/ike/engine/create_child.go -- newChildSA, UDPEncap -->

Bare ESP for such a Child SA reaches XFRM through one of two paths. On both, the
packet XFRM decrypts arrives on an interface where Linux runs the inbound IPsec
policy check, so the Child SA's traffic selectors and `unmatched discard` hold
for it as RFC 4301 Section 5.2 requires.

| Path | What it carries | Interface the decrypted packet arrives on |
|---|---|---|
| Fast path, in the kernel | Every whole bare ESP datagram from the SA's peer to its local address, received on a link the program is attached to | The link the datagram arrived on |
| Complete path, in Ze | What the fast path leaves alone: fragmented datagrams (read after the kernel reassembles them), an IPv4 header with options, a frame that carries a VLAN tag (a rule on the VLAN's parent interface can match the tag, and would see UDP where it matches ESP), and a link the program is not attached to. It reads IPv4 only | `ze-espform` |

<!-- source: internal/component/ike/dataplane/espform_program_linux.go -- espFormFastPathIPv4, espFormFastPathIPv6 -->
<!-- source: internal/component/ike/dataplane/espform_linux.go -- espFormReceiver, run -->
<!-- source: internal/component/ike/dataplane/espform_tun_linux.go -- espFormTUNSysctls -->

On a distribution kernel, the loaded module `esp4_offload` can consume bare
ESP during Generic Receive Offload (GRO), before either of Ze's paths sees it.
While a dual-form SA is installed, `ze doctor` reports that module under
`doctor-ipsec-esp-form-offload`. When Ze established that it runs under
`ze.service`, its fix is:

```sh
sudo systemctl stop ze && sudo modprobe -r esp4_offload && sudo systemctl start ze
```

Otherwise the fix tells the operator to stop Ze, run `sudo modprobe -r esp4_offload`,
and start Ze again the way it was started (with an uncertainty prefix when
service membership cannot be read).

Stopping Ze interrupts all its tunnels and removes their SAs, which can hold
references that prevent the module from unloading. Ze does not request
hardware offload for its SAs, so negotiating them again does not autoload this
module. Another IPsec owner can still hold or load it: if unloading fails,
the command leaves Ze stopped. Stop that owner and retry before starting Ze.
If another owner needs the module, disable GRO on the receiving interfaces
through their existing `offload { gro false; }` configuration instead. Without
systemd, stop and start Ze with the supervisor that runs it, with
`sudo modprobe -r esp4_offload` between those steps.

An unreadable receiver state or module list is a separate
`doctor-ipsec-esp-form-offload-unknown` warning, with the command to inspect the
dataplane's warnings or restore missing procfs. A readable module list proves
only whether the module is loaded; it cannot detect an ESP GRO implementation
built into the kernel. Ze's runtime kernel does not enable that feature.
<!-- source: internal/component/ike/engine/doctor_esp_form_offload_linux.go -- answerESPFormOffload, espFormOffloadModuleFindings -->
<!-- source: internal/component/ike/engine/register_esp_form_offload_linux.go -- init -->
<!-- source: internal/component/ike/engine/apply.go -- shutdown, stopAllPeers -->
<!-- source: vendor/github.com/vishvananda/netlink/xfrm_state_linux.go -- xfrmStateAddOrUpdate -->
<!-- source: internal/component/iface/offload_linux.go -- applyOffloads -->

The fast path is a tc ingress program. It adds a UDP header with the IKE ports
to a bare ESP datagram for a watched Child SA, in place, so the kernel receives
the form the state expects on the real link. Ze attaches it to every interface
except `lo` and `ze-espform` while any Child SA is served this way, and to an
interface created later. An interface type the program cannot read is logged by
name, and its bare ESP goes to the complete path. When the program cannot load
at all, the complete path carries all bare ESP.

<!-- source: internal/component/ike/dataplane/espform_program_linux.go -- espFormFastPathSpec, espFormFastPathEthernetL2, espFormFastPathL3L2 -->
<!-- source: internal/component/ike/dataplane/espform_fastpath_linux.go -- the fast path's attach lifecycle -->

The doctor check `ipsec-esp-form-fast-path` reports a fast path that could not
load, or that stopped following new interfaces, as a
`doctor-ipsec-esp-form-fast-path` warning carrying the cause and the fix
(`CAP_BPF` and `CAP_NET_ADMIN`, which a unit written by an older ze lacks: stop ze
and rewrite the unit with
`sudo systemctl stop ze && sudo ze install systemd --force --start`; or a kernel
with TCX), and each interface it does not serve as a `doctor-ipsec-esp-form-link`
warning naming the interface and the reason. That warning's fix is a step on the
peer, so its message carries it (on strongSwan, set `encap = yes` in the
connection and run `swanctl --load-conns`), or routing the traffic over an
interface of a type the fast path serves. Its fix line is the command that shows
the interface, `ze cli -c "show interface | limit name <interface> | extensive"`, or `ze show interface`
when the interface's name cannot be typed as one command word. A fast path
whose state Ze could not read is the same warning, with the command that lists
the warnings naming the cause.

A fast path that loaded and then detached itself is a different warning under
the same code. Ze shuts the program's firewall gate while it checks the
nftables ruleset, and when the kernel refuses that write, Ze removes the program
from every interface rather than let it rewrite bare ESP past a firewall rule
that should see it. All bare ESP then takes the complete path, at its rate
bound, until ze restarts or until no Child SA is served in both ESP forms and
one is installed again. The warning says the gate could not be shut and names
the refused write, and its fix is `sudo systemctl restart ze`. It names no
capability or kernel step: the program had loaded. Only a fast path that never
loaded gets the `CAP_BPF` warning above.

<!-- source: internal/component/ike/dataplane/espform_fastpath_gate_linux.go -- writeGateLocked, detachLocked -->
<!-- source: internal/component/ike/engine/doctor_esp_form_fast_path.go -- espFormFastPathFindings, espFormFastPathDetached -->
<!-- test: internal/component/ike/engine/doctor_esp_form_fast_path_test.go TestDoctorESPFormFastPathDetached -->

Ze picks each inbound SPI at random, so two Child SAs on two different local
addresses can draw the same one. The kernel serves both, but the fast path
serves one SA per SPI, the first one installed, so bare ESP for the second SA
takes the complete path at its rate bound. The same check reports this as a
`doctor-ipsec-esp-form-fast-path` warning that names the SPI and both local
addresses. Its fix is `ze clear vpn ipsec sa peer <name>` for the peer that
holds the second SA: Ze has no command that rekeys one Child SA, so the clear
negotiates that peer's SAs again, and the new Child SA draws a new SPI. That
peer's tunnel carries no traffic until its new SAs are up. When Ze cannot name
the peer, for example while a rekey replaces the SA, or when the peer's name
cannot be typed as one command word, the fix is `ze show vpn ipsec`, which
lists each peer with its inbound SPI but not its local address. Clear either
peer whose Child SA carries that SPI: either way the cleared peer's new Child
SA draws a new SPI, the other SA holds the SPI alone, and the fast path serves
it. The warning goes when either SA is removed.

Ze also logs the collision at Warn when the second SA is installed, but only
while the fast path is attached: a fast path that could not load or detached
itself serves no SA, so the collision costs nothing more and that status has
its own warning. The log line's fix is the listing, `ze show vpn ipsec`, and
its message says that clearing either peer whose Child SA carries the SPI, with
`ze clear vpn ipsec sa peer <name>`, ends the collision. A MOBIKE move that
would put an SA on the local address where another SA with the same inbound SPI
is received is refused before Ze changes anything, and the tunnel stays on its
old address. The refusal's fix is `ze show vpn ipsec`; clear either of the
two peers to end the collision.

A MOBIKE move also needs the complete path. After the move the SA's inbound
state carries the ESP-in-UDP template, so the kernel refuses its bare ESP and
only Ze's receiver, its raw ESP socket and the `ze-espform` device, serves that
form. When the SA was not served in both forms before the move and those cannot
open, Ze refuses the move with nothing changed, and the tunnel stays on its old
address. The refusal names the SPI and both local addresses, and its fix is the
one the cause names, shown once. Every cause the host can produce names its own
fix:

| Cause | Fix |
|-------|-----|
| No permission to open the raw ESP socket (no `CAP_NET_RAW`), or to exempt it from the inbound policy check (no `CAP_NET_ADMIN`) | `sudo systemctl stop ze && sudo ze install systemd --force --start` |
| A Linux security module (SELinux or AppArmor) refuses the raw ESP socket or its exemption (`EACCES`); no capability changes that | `sudo journalctl -b --grep 'avc:\|apparmor="DENIED"'`, which lists the denials, then change the policy for ze |
| ze reached its limit of open files (`EMFILE`); the ze unit sets `LimitNOFILE=65536` | `sudo systemctl stop ze && sudo ze install systemd --force --start` |
| The host reached its limit of open files (`ENFILE`) | `sudo sysctl -w fs.file-max=9223372036854775807`, the value systemd sets at boot |
| The kernel is short of memory (`ENOMEM`, `ENOBUFS`) | `free -m` |
| The TUN device does not open, or `ze-espform` cannot be created | The fix the TUN refusal names, such as `ls -l /dev/net/tun` or `modprobe tun` |
| No permission to configure `ze-espform` after Ze created it | `sudo systemctl stop ze && sudo ze install systemd --force --start`; in Docker, start the container with `--cap-add NET_ADMIN` |
| Another step of the configuration of `ze-espform` failed, and Ze removed it again | `ze show log recent \| limit level warn \| limit component ike.dataplane`, whose warnings carry the kernel's answer |
| An IPv4 setting of `ze-espform` that Ze could not write, for a reason other than a read-only `/proc/sys` | `sudo sysctl -w net.ipv4.conf.default.<setting>=<value>`, as the refusal names it |
| Any other answer of the socket or its exemption | `ze show log recent \| limit level warn \| limit component ike.dataplane`: Ze tries again at the next install, and by itself while such an SA is installed |

The same causes refuse the install of a Child SA that must receive both ESP
forms, with the same fix. Ze records its last failure to open its own receiver
for bare ESP, and the doctor check reports it as a `doctor-ipsec-esp-form-tun`
error with the cause, the time and the fix, until an open succeeds, while an
IPsec peer is configured. Removing the last peer silences that finding without
clearing the receiver's record; adding a peer reports it again if no open has
succeeded. When the TUN outcome the last configuration apply recorded has the
same cause, the check reports this one error alone.

The raw ESP socket can also fail after it opened. The Child SAs it served stay
installed, so Ze opens the receiver again by itself while such an SA is
installed: at once, then further apart, doubling up to 30 seconds. The wait
starts again at once only after a receiver that served for a minute, so a socket
that fails right after each open is not reopened in a tight loop. Ze logs each
stop at Warn and raises it on the report bus as a
`doctor-ipsec-esp-form-reader-stopped` error event, which `ze show errors` and
`ze show doctor` report even when the receiver opened again at once. Until it
opens, bare ESP for those SAs is received only where the fast path rewrites it,
and the next install, or a move onto the ESP-in-UDP form, opens it or is refused
with the cause.

<!-- source: internal/component/ike/engine/doctor_esp_form_fast_path.go -- espFormSharedSPI, espFormSharedSPIPeer, espFormCompletePathFindings -->
<!-- source: internal/component/ike/dataplane/espform.go -- espFormRegistry.shared -->
<!-- source: internal/component/ike/dataplane/espform_linux.go -- espFormReceiver.Watch, serveLocked, espFormReceiver.acquire, reopenReaderLocked -->
<!-- source: internal/component/ike/dataplane/espform_open_linux.go -- openESPFormPaths, espFormSocketRefusal, espFormBypassRefusal, espFormSecurityModuleRefusal, espFormOpenFailure, espFormReceiver.revive, reopenWaitLocked -->
<!-- source: internal/component/ike/dataplane/espform_tun_linux.go -- espFormTUNStepRefusal, espFormTUNSysctlWriteRefusal -->
<!-- source: internal/component/ike/engine/register_esp_form_reader.go -- espFormReaderStoppedSink, espFormReaderStoppedIssue -->
<!-- test: internal/component/ike/dataplane/espform_reopen_linux_test.go TestESPFormReceiverBacksOffAReaderThatDiesAtOnce -->
<!-- test: internal/component/ike/engine/register_esp_form_reader_test.go TestESPFormReaderStoppedSinkRaisesEachStopOnce -->
<!-- source: internal/component/ike/dataplane/xfrm_migrate_linux.go -- MigrateTunnel, xfrmMigrationCollision, xfrmMigrationUnserved -->
<!-- test: internal/component/ike/engine/doctor_esp_form_fast_path_test.go TestDoctorESPFormSharedSPI -->
<!-- test: internal/component/ike/engine/doctor_esp_form_complete_path_test.go TestDoctorESPFormCompletePathFailure -->
<!-- test: internal/component/ike/engine/doctor_esp_form_peer_removal_test.go TestDoctorESPFormPeerRemovalHidesRetainedFailure -->
<!-- test: internal/component/ike/dataplane/espform_reopen_linux_test.go TestESPFormReceiverReopensAStoppedReaderByItself -->

The fast path runs before netfilter, so Ze keeps it off while a firewall rule or
policy on the input path could drop ESP. The check then reports a
`doctor-ipsec-esp-form-firewall` warning naming the first site that could drop
it. Bare ESP takes the complete path, after the input path, so the firewall
still decides on it. The warning says what that costs: the complete path's rate
bound, the datagrams above it dropped before XFRM sees them, and the input
interface a rule sees, which is `ze-espform`. To keep the fast path, and only if
that ESP should be accepted, accept `protocol esp` ahead of that site in its
chain; otherwise leave the firewall as it is. The warning says who writes the
site's table, and its fix depends on that:

- A table Ze does not own (its kernel name does not start with `ze_`) takes the
  nft command that inserts the accept at the head of the base chain, such as
  `sudo nft 'insert rule inet "filter" "input" meta l4proto esp accept'`. When
  the table or chain name holds a quote or a control character, Ze prints no
  command to paste: the fix is `sudo nft list ruleset`, and the warning says to
  insert that rule with nft. A table created with the owner flag, which
  `nft list ruleset` marks `# owner`, takes that change only from the process
  that owns it.
- A table of Ze's firewall configuration (its kernel name is `ze_` and the
  table's name in the configuration) is rewritten at each firewall commit, so an
  nft rule there would be gone after the next one. The fix is the lines to
  paste into `ze config edit`, here for table `wan` and chain `input`, whose
  first term is `drop-esp`:

  ```console
  set firewall table wan chain input term accept-esp when protocol esp
  set firewall table wan chain input term accept-esp then accept
  insert firewall table wan chain input term accept-esp before drop-esp
  commit now
  ```

  The editor adds a new term after the chain's existing terms, and `insert`
  puts it before the first one, so no earlier term can drop ESP. In a chain
  with no terms there is no `insert` line. There is none either when Ze has not
  applied the chain yet: if the warning is still there after the commit, its fix
  then has the line.

  Ze never changes a term you wrote. If the chain already has an `accept-esp`
  that does anything else, the lines add `accept-esp-2` instead. If `accept-esp`
  already accepts all ESP but is not first, there is only the `insert` line.
  <!-- source: internal/component/ike/engine/doctor_esp_form_fast_path.go -- espFormOwnedTableAccept, espFormAppliedTerms -->
  <!-- test: internal/component/ike/engine/doctor_esp_form_fix_typed_test.go TestESPFormFixPlacesAcceptFirst -->
- A table a Ze plugin or component writes (it reserved the table's name) has
  rules that follow that plugin's state, and Ze rewrites the table whenever the
  state changes, so neither an nft rule nor the configuration editor changes it
  for long. The warning names the plugin and what decides its rules, and the fix
  is the command that shows that state: `show rib bgp | limit family ipv4/flow | best`
  for the flowspec-firewall plugin's `ze_flowspec`, or
  `show firewall ruleset | limit name ipsec_source_guard` for the IKE engine's tunnel-source
  guard. The rule changes only with that state.
- A `ze_` table that no plugin reserved and whose table or chain name the
  configuration cannot hold is neither, and the fix is `show firewall ruleset`.

When the fast path started and Ze could not open its nftables reader or join
the monitor that follows the ruleset's changes, or that monitor was closed, the
fast path is off for safety, and the same warning names the cause, with
`sudo systemctl restart ze` as the fix: nothing reads the ruleset again until
ze restarts, or until no Child SA is served in both ESP forms and one is
installed again. When the reader and the monitor are open but one read of the
ruleset failed, Ze needs no restart: the monitor still runs, so the next commit
to the ruleset, by Ze's firewall or by any other program, makes Ze read it
again, and nothing reads it before then. The warning says so, and its fix,
`sudo systemctl restart ze`, reads the ruleset at once. When the monitor
fails, Ze needs no restart: it watches the ruleset again by itself, after a wait
that doubles from one second up to thirty seconds, and turns the fast path back
on once a fresh read of the ruleset finds no rule that can drop ESP. While the
fast path is off for that reason, the warning says no restart is needed for the
firewall reading, and its
fix is `ze show log recent | limit level warn | limit component ike.dataplane`, which names why
the monitor keeps failing, usually a missing `CAP_NET_ADMIN`.

<!-- source: internal/component/ike/engine/doctor_esp_form_fast_path.go -- espFormFirewallFindings, espFormFirewallBlocked, espFormFirewallUnread, espFormFirewallDumpFailed, espFormFirewallRewatching -->
<!-- source: internal/component/ike/dataplane/espform_fastpath_gate_linux.go -- firewallWatchEnded, firewallRewatchFailed, publishFirewall, adoptFirewallLocked, espFormFirewallAccept, espFormForeignTableAccept, espFormNFTQuotable -->
<!-- source: internal/component/ike/engine/doctor_esp_form_fast_path.go -- espFormOwnedTableAccept, espFormConfigSite -->
<!-- source: internal/component/firewall/reservation.go -- TableControl, TableControlOf -->
<!-- source: internal/plugins/flowspec-firewall/register_tables.go -- the flowspec table's TableControl -->
<!-- source: internal/component/ike/engine/register_tables.go -- the tunnel-source guard's TableControl -->
<!-- source: internal/component/ike/dataplane/espform_state.go -- ESPFormFirewallReading, espFormNFTRewatchMax, FirewallAcceptFix, FirewallAcceptHow -->
<!-- test: internal/component/ike/engine/doctor_esp_form_fast_path_test.go TestESPFormOwnedTableAccept -->


Ze's own firewall commits hold the fast path off while they land: the IKE
engine registers a firewall commit observer that takes the hold before the
nftables backend applies a reconcile and releases it once the apply returns.

<!-- source: internal/component/ike/engine/doctor_esp_form_fast_path.go -- checkIPsecESPFormFastPath, espFormFastPathUnavailable, espFormLinkRefused, espFormLinkFix, espFormFastPathUnread, espFormFirewallBlocked, espFormFirewallUnread -->
<!-- source: internal/component/ike/engine/register_firewall_observer.go -- holdESPFormFastPathForCommit -->
<!-- source: internal/component/firewall/commit_observer.go -- CommitObserver, RegisterCommitObserver, applyObserved -->

The check reads the state the running IKE engine holds, so it is a runtime
check the engine answers: `show doctor` runs it, and so does `ze doctor` when the
running daemon answers it. A `ze doctor` no daemon answered reports
`doctor-runtime-not-checked` instead.

<!-- source: internal/component/ike/engine/doctor_esp_form_fast_path.go -- espFormFastPathCheckDecl -->
<!-- source: internal/component/ike/engine/doctor_runtime.go -- engineDoctorChecks, answerDoctorCheck -->
<!-- source: internal/component/doctor/local_route.go -- answerLocalWith, runtimeNotChecked -->

The same check reports `doctor-ipsec-esp-form-tun`, an error, when Ze could not
create a usable `ze-espform` interface for the complete path. For example, Ze
can neither open nor create `/dev/net/tun`. Or Ze cannot write `/proc/sys` (it
is read-only, as in a container), and the interface would take from
`net.ipv4.conf.default` a `disable_policy` of 1, which skips the inbound policy
check, or a strict `rp_filter` (the larger of `conf.default` and `conf.all` is
1). Every Child SA on UDP port 4500 is then refused at install, because such an
SA must receive bare ESP as well as ESP-in-UDP.

The IKE engine checks this itself on every configuration apply that configures
an IPsec peer on the Linux kernel dataplane, because any IKE SA can move to UDP
port 4500. The apply opens the device as a Child SA install would, so where the
node is missing the apply creates it. It logs a refusal once per apply, at WARN.
The doctor check only reads the outcome that apply recorded, so `show doctor`
never creates the device node. While the receiver watches a Child SA it holds
the device, and the check reports no finding. The message names the cause, and
the fix is the one the refusal gives, listed below after the complete path. A
refusal that names no fix gets `ze show log recent | limit level warn | limit component
ike.dataplane`.

<!-- source: internal/component/ike/engine/doctor_esp_form_fast_path.go -- espFormTUNFindings, espFormTUNUnavailable -->
<!-- source: internal/component/ike/engine/apply.go -- recordESPFormTUN -->
<!-- source: internal/component/ike/dataplane/espform_tun_probe_linux.go -- ESPFormTUNAvailable, predictESPFormTUNSysctls -->
<!-- source: internal/component/ike/dataplane/espform_tun_linux.go -- settleESPFormTUNUnwritable -->
<!-- test: internal/component/ike/engine/doctor_esp_form_fast_path_test.go TestRecordESPFormTUN -->
<!-- test: internal/component/ike/engine/doctor_esp_form_fast_path_test.go TestDoctorESPFormFastPath -->

The complete path is a raw `IPPROTO_ESP` reader. Linux gives it a copy of the
bare datagram XFRM refused. Ze writes that datagram again with the UDP header
into its own TUN interface `ze-espform`, which has `disable_policy` 0, and the
kernel receives it there. The complete path runs in Ze, so it is bounded to 5000
datagrams per second, with a burst of 10000. The fast path has no such bound.

<!-- source: internal/component/ike/dataplane/espform_linux.go -- espFormReceiver, run -->
<!-- source: internal/component/ike/dataplane/espform.go -- espFormRate, espFormBurst, writeESPForm -->
<!-- source: internal/component/ike/dataplane/espform_tun_linux.go -- openESPFormTUN, espFormTUNSysctls -->

The complete path needs the TUN clone device `/dev/net/tun`. Where the node is
missing, as in a container started without `--device /dev/net/tun`, Ze creates
it (`c 10 200`, mode 0600, in `/dev/net`) when the kernel allows it: the process
must hold `CAP_MKNOD` in the initial user namespace, and the device cgroup must
grant the device. A default Docker container meets both. Ze never changes a node
that exists. When Ze can neither open nor create the node, it refuses every
Child SA that must receive both ESP forms, with an error that names the cause and
the fix. Under Docker the fix is `--device /dev/net/tun` (Compose:
`devices: [/dev/net/tun]`); on a host it is `modprobe tun`; a kernel without
`CONFIG_TUN` needs a new kernel; and creating `ze-espform` needs `CAP_NET_ADMIN`.
The refusal is not a configuration error: without the device, Ze cannot receive
bare ESP on the SA and still run the inbound policy check (RFC 4301 Section 5.2).

<!-- source: internal/component/ike/dataplane/espform_tun_linux.go -- openESPFormTUNClone, createESPFormTUNNode, espFormTUNNodeMode -->
<!-- source: internal/component/ike/dataplane/espform_tun_linux.go -- espFormTUNMissingRefusal, espFormTUNOpenRefusal, espFormTUNNoDriverRefusal, espFormTUNSetIffRefusal, espFormTUNWhy -->

The kernel gives the new `ze-espform` interface the values of
`net.ipv4.conf.default`, and Ze writes `disable_policy` 0 and `rp_filter` 2 on it
only where the interface does not already hold them. In a container whose
`/proc/sys` is read-only, start the container with
`--sysctl net.ipv4.conf.default.disable_policy=0 --sysctl net.ipv4.conf.default.rp_filter=2`
(Docker accepts `net.*` sysctls for the container's own network namespace).
Otherwise Ze refuses a Child SA that must accept both ESP forms when the
interface would skip the inbound policy check or use strict reverse-path
filtering.

Setting `net.ipv4.conf.all.disable_policy` to 1 turns the inbound policy check
off on every interface of the host, `ze-espform` included, and Ze reports
nothing about it: that is the operator's choice for the whole host, and Ze does
not override it.

<!-- source: internal/component/ike/dataplane/espform_tun_linux.go -- espFormTUNSysctls, settleESPFormTUNSysctls, settleESPFormTUNUnwritable -->
<!-- source: internal/component/ike/dataplane/espform_tun_linux.go -- espFormTUNDisablePolicyRefusal, espFormTUNRPFilterRefusal -->

Both paths keep the outer TOS octet the bare datagram arrived with, so XFRM copies an ECN
congestion mark (CE) from the outer header into the decrypted packet, as RFC 7296 Section
2.24 requires: the fast path never rewrites that octet, and the complete path copies it into
the header it builds.

<!-- source: internal/component/ike/dataplane/espform.go -- writeESPForm, espFormBareIPv4 -->
<!-- source: internal/component/ike/dataplane/espform_program_linux.go -- espFormFastPathIPv4 -->
<!-- test: internal/component/ike/engine/rfc4301_espform_policy_integration_linux_test.go TestRFC7296BareESPOnTemplatedSAKeepsTheOuterCE -->

**The cost for a firewall rule.** A packet the complete path carries arrives on
`ze-espform`, not on the link it came in on. A firewall rule that matches the
input interface sees `ze-espform` for that traffic.

The fast path does not take a decision away from the firewall. It adds the UDP
header at tc ingress, and Linux runs tc ingress before the firewall: before the
netdev ingress hook and before `prerouting`. A datagram it rewrote would reach a
rule on `protocol esp` as UDP to port 4500. So the fast path rewrites only while
no nftables rule or chain policy on the input path could drop or change the
peer's ESP: a
base chain on the `ingress`, `prerouting` or `input` hook of an `inet`, `ip`,
`netdev` or `bridge` table. While one could, the fast path leaves bare ESP as it
arrived, and the rule keeps deciding. That holds for a Ze firewall term on
`protocol esp` and for a rule an operator added with `nft` alike, because Ze
reads the kernel's ruleset, not its own configuration. A rule Ze cannot read in
full, such as one using an iptables extension or an expression Ze does not know,
counts as one that could drop ESP.

Ze tells a rule that cannot match ESP from one that can only by the match the
rule opens with: `meta l4proto` equal to a protocol other than ESP, in any
table; the IPv4 protocol field (`ip protocol`) equal to one, in an `inet` or `ip`
table only; or `meta nfproto ipv6`, in an `inet` or `ip` table, as the rule's
first match. In a `netdev` or `bridge` table an `ip protocol` match does not
count, because the packet there need not be IPv4. `meta l4proto udp drop` cannot match ESP. A rule
whose first match is an address, a port or an interface counts as one that can,
even when a protocol match follows, and so does a rule on `meta l4proto != esp`.
Ze's own drops open with their protocol for that reason, so the GTSM drops of a
BGP peer with `connection ttl max`, and an on-host DDoS mitigation against a
protocol other than ESP, keep the fast path on. A DDoS mitigation against ESP
itself, or against a protocol Ze has no name for, keeps it off: the first
opens with ESP, the second with the victim's address, and both can drop ESP
sent to that address.

<!-- source: internal/component/gtsm/gtsm.go -- listenPortTerm, peerTerms -->
<!-- source: internal/plugins/ddos/local/match.go -- buildDropTerm -->

A rule that can match ESP keeps the fast path on only when all it does is
select, count, log or rate-limit, and it then accepts or goes on to the next
rule. A rule that matches nothing but `protocol esp`, counts at most and
accepts ends the check of its chain: ESP is accepted there. Any rule that can match ESP and
changes something counts as one that could drop it: a mark or conntrack mark
set, `notrack`, a DSCP or other header rewrite, a TCP option strip, a set
lookup (`ip saddr @trusted`, because a set element can carry a `connlimit` or
`quota` of its own that the rule does not show), a map lookup, a set update,
`dup`, a named object, `quota` or `connlimit`. The warning and `show doctor`
name the rule and the reason.

Ze reads the tables, chains and rules itself, through nftables dumps of its own,
so no expression is lost in the reading. One reading is several dumps, so Ze
reads the ruleset's generation number before the first dump and after the last.
Every commit changes that number. When the two differ, a commit landed while Ze
read, so what it read is not one ruleset: Ze turns the fast path off and reads
again. The comparison does not catch every such commit: the kernel changes the
number before it applies a commit's table and chain changes, so a reading that
begins in between sees the new number and the old rules. The notice the kernel
sends once a commit is applied covers that case, because every commit Ze hears
of turns the fast path off until Ze has read the ruleset again. While commits
keep coming faster than Ze can read (fail2ban adding addresses to a set every
few milliseconds, each addition a commit), the fast path stays off, and Ze
waits between readings, 50 ms at first, doubling to one second. A dump the
kernel flags as interrupted (`NLM_F_DUMP_INTR`, a commit inside one dump) counts
the same way: it is a commit, never a failed read, so it turns the fast path off
and Ze reads again, waiting between readings while such dumps keep coming. The
fast path comes back on once a reading finds the ruleset unchanged and safe, and
no restart is needed.

When the commits keep coming for ten seconds or longer, `show doctor` reports it
under `doctor-ipsec-esp-form-firewall`: the nftables ruleset has kept changing
since at least the time it names, so the fast path stays off, and bare ESP takes the
complete path at its rate bound, at most 5000 datagrams per second. The fix line
is `sudo nft monitor`, which shows each commit as it lands, so you can see which
tool keeps committing. Then make that tool batch its changes, or stop it:
fail2ban, for example, commits each ban on its own. For the firewall reading, no
restart is needed: the fast path comes back on once the commits pause long
enough for one reading, and that reading finds no rule that can drop ESP. The
warning says it that way because another warning beside it, for a fast path
that stopped following new interfaces, does name a restart. A stream shorter
than ten seconds is reported nowhere: the fast path outlasts a burst of commits.
While the fast path is unavailable or detached, `show doctor` reports that
alone: no program reads the firewall gate then, so a stream of commits changes
nothing for bare ESP.

<!-- source: internal/component/ike/dataplane/espform_fastpath_gate_linux.go -- espFormNFTRejudgeFirst, espFormNFTRejudgeMax, firewallCommitted, judgeWatched, espFormRulesetMoved, firewallMoving -->
<!-- source: internal/component/ike/dataplane/espform_state.go -- ESPFormFirewallMoving, ESPFormFirewallMovingReportAfter, ESPFormFixMoving -->
<!-- source: internal/component/ike/engine/doctor_esp_form_fast_path.go -- espFormFastPathFindings, espFormFirewallMoving -->
<!-- source: internal/component/ike/dataplane/espform.go -- espFormRate -->

Ze reads base chains only. A rule that can match ESP and jumps to another chain,
goes to one, returns, or picks its verdict from a verdict map counts as one that
could drop ESP, and Ze does not read the chain it leads to: in the kernel a
return in a base chain skips every later rule and meets the chain's policy, so a
later accept would prove nothing. To keep the fast path, accept ESP ahead of the
jump. The flowspec-firewall plugin's base chain `flowspec-in`, in table
`ze_flowspec`, holds such a jump with no match while Ze selects a FlowSpec route
whose action is a traffic-rate limit above zero, or a traffic-action whose
terminal bit asks for later routes to apply too, and ends with a `goto` with no
match while it selects a route that marks traffic. Either keeps the fast path
off while that route is selected, and the warning names the plugin's command,
`show rib bgp | limit family ipv4/flow | best`, which lists the routes the table
follows.

<!-- source: internal/component/ike/dataplane/espform_firewall_linux.go -- espFormJudgeRule, espFormFirstLoad, espFormExcludesESP, espFormAcceptsESP, espFormHarmless, espFormJudgeVerdict -->
<!-- source: internal/component/ike/dataplane/espform_firewall_kernel_linux.go -- espFormKernelReader, espFormDumpMessage, errESPFormDumpInterrupted -->
<!-- source: internal/component/ike/dataplane/espform_program_linux.go -- espFormFastPathInstructions, the VLAN tag skip -->
<!-- source: internal/plugins/flowspec-firewall/rule_chains.go -- ruleChains, beforeMarkActions -->
<!-- source: internal/plugins/flowspec-firewall/state.go -- the flowspec-in base chain, the finish-matching goto -->
<!-- source: internal/plugins/flowspec-firewall/translate.go -- the rate-limit, traffic-action and mark actions -->

<!-- source: internal/component/ike/dataplane/espform_firewall_linux.go -- espFormFirewallBlocks, espFormBaseChains -->
<!-- source: internal/component/ike/dataplane/espform_fastpath_gate_linux.go -- judgeFirewall, publishFirewall, espFormNFTRewatchFirst, nextWait, watchAgain -->
<!-- source: internal/component/ike/dataplane/espform_state.go -- espFormNFTRewatchMax -->
<!-- source: internal/component/ike/dataplane/espform_program_linux.go -- espFormFastPathInstructions, the gate lookup -->
<!-- test: internal/component/ike/engine/rfc4301_espform_policy_integration_linux_test.go TestRFC4301BareESPFirewallDropKeepsTheFastPathOff -->

With the fast path off, the complete path carries the bare ESP the firewall lets
through. It reads a datagram after the `input` chain, so a rule there has
already judged it, and writes it into `ze-espform`, where it reaches the firewall
a second time, as UDP to port 4500. That costs what the complete path costs: at
most 5000 datagrams per second, with a burst of 10000. Ze drops the datagrams
above that rate before XFRM decrypts them. A rule keyed on the input interface
sees `ze-espform`, not the link the datagram arrived on.

<!-- source: internal/component/ike/dataplane/espform.go -- espFormRate, espFormBurst, espFormLimiter -->
<!-- source: internal/component/ike/dataplane/espform_linux.go -- run, the limiter.allow skip -->
<!-- source: internal/component/ike/dataplane/espform_tun_linux.go -- espFormTUNName -->

The fast path cannot see every filter on the host, and it cannot take back a
datagram it already rewrote. Ze reads only the nftables ruleset, so anything else
that decides on bare ESP after tc ingress sees the rewritten datagram as UDP to
port 4500. The list below holds the limits known today, each with what to do
about it. It is not a complete list of what can run on a Linux host: a filter of
another kind that matches ESP after tc ingress meets the same limit, and the
same fix applies to it: match UDP to port 4500 from the peer as well as ESP.

- Rules loaded with iptables-legacy live in the kernel's x_tables, which Ze
  does not read, so the fast path rewrites bare ESP past them. Write the rule
  in nftables, or load it with iptables-nft, whose rules are nftables rules
  that Ze reads.
- Bridge rules loaded with ebtables-legacy live in the kernel's ebtables
  tables, which Ze does not read either, so on a bridge port the fast path
  rewrites bare ESP past them. Write the rule in an nftables `bridge` table,
  which Ze reads, or load it with ebtables-nft.
- A BPF program attached to a netfilter hook (a `BPF_LINK_TYPE_NETFILTER`
  link, at `prerouting` or `input`) runs inside netfilter, but it is not an
  nftables rule, and no nftables dump shows it. It sees a rewritten datagram as
  UDP to port 4500. `sudo bpftool link show` lists these links. Make the
  program match UDP to port 4500 from the peer as well as ESP, or detach it.
- A tc ingress program or filter that Ze did not install and that runs after
  Ze's program sees a rewritten datagram as UDP to port 4500. Ze attaches its
  program at the head of the interface's TCX chain and passes every packet on.
  Match UDP port 4500 from the peer there as well as ESP, or remove that
  program.
- Linux chooses a route for each packet, and checks its source address, after
  tc ingress, so an `ip rule` that selects on the protocol (`ipproto esp`)
  sees a rewritten datagram as UDP. Two cases reach that difference:
  - With reverse-path filtering on (`rp_filter` 1 or 2), Linux checks the
    source with a route lookup back to the peer. That lookup walks the rules,
    and the `local` rule at priority 0 does not stop it, because the peer's
    address is not local. An `ipproto esp` rule that answers `prohibit`,
    `blackhole` or `unreachable`, or that sends the lookup to a table with no
    route back to the peer (in strict mode, `rp_filter` 1, no route back
    through that link), then drops bare ESP as a reverse-path failure and lets
    the rewritten datagram through. With `rp_filter` 0 the check drops nothing.
  - When the `local` rule no longer sits at priority 0, as the usual Linux VRF
    setup moves it, the route lookup for the packet itself reaches the rules
    placed ahead of the `local` rule. An `ipproto esp` rule there then decides
    on bare ESP and not on the rewritten datagram.

  Only an `ip rule` you wrote that selects on `ipproto esp` reaches this
  difference. Ze does not read the routing rules, as it does not read
  iptables-legacy rules. A firewall rule that sets a mark on ESP, for an
  `fwmark` rule to pick up, keeps the fast path off, so no datagram the fast
  path rewrote misses a mark that rule would have set.

  Ze adds no `ipproto` rule. On a router with no named network instance, the
  `local` rule stays at priority 0 and all of Ze's rules (MPLS at 1010 and 1011,
  default-instance policy routing at 10000..19999, and the IPsec source guard at
  30000) sit behind it. With a named network instance, Ze moves the `local` rule
  to priority 1001 so that member policy routing fwmark rules (100..999) and the
  `l3mdev` rule (1000) come before it, while MPLS, default-instance policies,
  and the IPsec source guard remain behind it. Because no Ze rule selects on
  `ipproto`, the fast path is unaffected. Where you
  <!-- source: internal/core/iprule/priorities.go -- LocalPriorityWithInstance, MemberPolicyPriorities, L3mdevPriority -->
  <!-- source: internal/component/iface/instance_place.go -- placeInterfaces -->
  added such a rule, give UDP from the peer to port 4500 the same priority and
  the same action, keeping any other selector your rule has. For the route
  lookup of the packet itself (the second case):

  ```
  sudo ip rule add priority <priority> from <peer> ipproto udp dport 4500 <action>
  ```

  For the reverse-path lookup (the first case), which looks up the route back
  to the peer, so the peer is its destination, and in which Linux swaps the two
  ports, so `sport 4500` names the datagram's destination port:

  ```
  sudo ip rule add priority <priority> to <peer> ipproto udp sport 4500 <action>
  ```

  `<priority>` and `<action>` are your `ipproto esp` rule's (for example
  `prohibit`, or `lookup <table>`), and `<peer>` is the IPsec peer's address.
  For the second case, keeping the `local` rule at priority 0 also removes the
  difference, because locally addressed traffic is then delivered before any
  later rule is read.
- Ze learns of a commit another program makes (an `nft` command, firewalld)
  only after it lands, from the nftables monitor, which turns the fast path off
  until Ze has judged the ruleset again. A reading that such a commit lands in
  the middle of is not used when the generation number Ze reads around it
  moved. When the commit moved that number just before the reading began and
  applied its changes during it, the reading can be used, and the monitor's
  notice of that commit then turns the fast path off again. Bare ESP that
  arrives in between, the monitor's latency plus the end of a reading already
  under way, is rewritten past the new rule. It is still decrypted and
  checked against the Child SA's selectors: what it misses is the rule. If that
  window matters, commit the rule that drops ESP through Ze's firewall, whose
  commits hold the fast path off while they land.
- The hold Ze's own firewall commit takes stops the fast path from rewriting
  from the moment it begins. A datagram the fast path rewrote just before that
  is still on its way to the firewall hooks as UDP to port 4500, and if the
  commit lands before those hooks see it, a rule the commit adds for bare ESP
  does not see it. The window is the time one datagram takes from tc ingress to
  the input hook, and no setting closes it. Where that matters, commit the rule
  before the IPsec peer comes up.
- A rule that drops UDP, such as `meta l4proto udp drop`, cannot match bare
  ESP, so Ze reads it as one that cannot drop ESP and keeps the fast path on,
  yet it drops the datagram the fast path rewrote into UDP. That fails closed:
  the ESP is lost, never let through. Such a rule also drops the peer's IKE
  messages on UDP port 4500 unless an earlier rule accepts them, and the
  rewritten datagram carries the same ports as those messages, so an earlier
  rule that accepts the peer's IKE on UDP port 4500 accepts it too. Accept the
  peer's IKE ahead of the UDP drop, as the IKE SA needs anyway.

<!-- source: internal/core/iprule/priorities.go -- IPsecSourceGuardPriority, the rules Ze adds behind the local rule -->
<!-- source: internal/plugins/policyroute/translate.go -- allocator.translate, the fwmark rule priorities from 10000 -->
<!-- source: internal/plugins/fib/kernel/mplscontext_linux.go -- ensureMPLSSelector, the local rule kept at priority 0 -->
<!-- source: internal/component/firewall/commit_observer.go -- CommitObserver, the hold's window -->
<!-- source: internal/component/ike/dataplane/espform_program_linux.go -- espFormFastPathPorts -->
<!-- source: internal/component/ike/dataplane/espform_firewall_kernel_linux.go -- openESPFormNFTReader, startESPFormNFTWatch -->
<!-- source: internal/component/ike/dataplane/espform_fastpath_linux.go -- linkAdded, serve -->
<!-- source: internal/component/ike/dataplane/espform_program_linux.go -- espFormFastPathNext -->
<!-- source: internal/component/ike/engine/register_firewall_observer.go -- holdESPFormFastPathForCommit -->

A peer that encapsulates ESP itself (strongSwan `encap = yes`) never uses either
path.

The reader carries a per-socket inbound policy exemption. Linux applies the inbound IPsec
policy check before it queues a packet to a raw socket. Ze's own Child SA policy refuses
exactly the datagrams this reader exists to recover. The exemption reaches that one socket,
and covers only the reading of the still-encrypted copy: the datagram Ze writes into
`ze-espform` gets the inbound policy check like any other. XFRM still decrypts and still
owns the replay window.

<!-- source: internal/component/ike/dataplane/espform_linux.go -- espFormBypassInboundPolicy -->

Receiving both forms over an IPv6 outer header is a gap owed after the first release.
Ze has no IPv6 IKE transport yet: the IKE listener opens IPv4 sockets only, so no Child SA
has IPv6 outer addresses. An SA that asks for both forms over IPv6 is refused rather than
installed with one form. The fast path's program already holds an IPv6 rewrite, which nothing reaches yet,
and it leaves alone an IPv6 header followed by an extension header and an IPv6 datagram
whose checksum the network card already summed; no complete path serves those over IPv6
either, since it reads IPv4 only. The form Ze SENDS is a separate decision and follows the NAT verdict alone: Ze
encapsulates when it detected a NAT.

<!-- source: internal/component/ike/transport/udp.go -- newTransport, the udp4 listener -->
<!-- source: internal/component/ike/dataplane/xfrm_linux.go -- InstallSA -->
<!-- source: internal/component/ike/engine/child.go -- installChildDataplane, outbound.UDPEncap -->

## Traffic selectors and narrowing

A peer's `traffic-selector` list states which traffic its Child SAs carry. It is also the
policy RFC 7296 Section 2.9 narrows a peer's proposal against.

```ze-security-selectors
vpn { ipsec { site-to-site { peer branch-1 {
    traffic-selector 1 {
        protocol 6
        local  { prefix 10.3.0.0/24; port 179; }
        remote { prefix 10.2.0.0/16; }
    }
    traffic-selector 2 {
        protocol 6
        local  { prefix 10.3.0.0/24; port 179; }
        remote { prefix 10.4.0.0/24; }
    }
} } } }
```

<!-- source: internal/component/ike/ipsec/yang/ze-ipsec-conf.yang -- traffic-selector list -->

Both `local prefix` and `remote prefix` use `policy:address-member`, so one
entry can reference static CIDR `policy address-group` definitions instead of
repeating one entry per subnet:

```ze-security-selectors
policy {
    address-group sites {
        cidr [ 10.2.0.0/24 ];
    }
    address-group branches {
        cidr [ 10.1.0.0/24 10.3.0.0/24 ];
    }
}
vpn {
    ipsec {
        site-to-site {
            peer branch-1 {
                traffic-selector 1 {
                    local {
                        prefix @sites;
                    }
                    remote {
                        prefix @branches;
                    }
                }
            }
        }
    }
}
```

Bare host addresses normalize to `/32` or `/128`, prefixes with host bits set
are refused with the corrected network address, and live `dns`, `url`,
`country`, or `dynamic` groups are refused at commit. Each entry expands to
distinct same-family `(local, remote)` pairs (IPv4 pairs, then IPv6 pairs)
carrying the entry's protocol and ports, and checks family compatibility ahead
of `EmptyComplements` inertness so disjoint families fail as a family mismatch.

A peer allows at most 64 distinct traffic-selector pairs across all its
`traffic-selector` entries (`MaxPeerTrafficSelectorPairs`), checked before
materializing oversized cross products. Ze never truncates a proposal, so a
configured peer exceeding 64 pairs (including a literal-only list) is refused
at validation.

When the list is absent the peer accepts whatever the remote endpoint proposes. That is the behavior of every configuration written
before the list existed, so adding the list is what restricts a peer, never
omitting it. An explicitly configured list whose entries resolve to zero pairs
in total (through literal `none`, a group holding `none`, or a family-compatible
empty complement) is refused instead of falling back to unrestricted
negotiation. Beside another usable entry, a nobody entry contributes zero pairs.

<!-- source: internal/component/ike/ipsec/traffic_selector.go -- parseTrafficSelectors -->
<!-- source: internal/component/ike/ipsec/policy_group.go -- MaxPeerTrafficSelectorPairs -->
<!-- source: internal/component/ike/engine/ts_narrow.go -- narrowSelectors, the empty-policy branch -->

A Child SA carries every combination of its local and remote selectors. RFC 7296 Section
3.13: "a packet matches a given TSi/TSr if it matches at least one of the individual
selectors in TSi, and at least one of the individual selectors in TSr." So the list must
name every combination of the local and remote selectors it uses, as the example above
does with one local and two remote selectors. A packet is either IPv4 or IPv6, so an IPv4
selector is never combined with an IPv6 one: a dual-stack peer with one IPv4 entry and one
IPv6 entry already names every combination. A list such as local 10.1.0.0/16 with remote
10.2.0.0/16, then local 10.3.0.0/16 with remote 10.4.0.0/16, would be offered as
10.1.0.0/16 with 10.4.0.0/16 as well. Run `ze config validate <file>` to check
the list offline. The IKE validator rejects the list and names a missing
combination. Add the missing entries, or remove the entry that brings in the
extra prefix.

<!-- source: internal/component/ike/engine/config.go -- validateSelectorCombinations -->

An omitted `port`, or `port any`, leaves that side unconstrained. A specific port
requires a protocol that defines the field: TCP (6), UDP (17), SCTP (132) or
UDP-Lite (136). DCCP (33) defines ports too, but Linux XFRM cannot select them,
so Ze refuses a specific DCCP port; DCCP with `port any` is accepted. Protocols
without ports, including GRE (47) and ESP (50), require `port any`.

For ICMP, the number is the IKE type/code value: type times 256 plus code.
For IPv6 Mobility Header protocol 135, the IKE value is the Type times 256,
with a zero low octet: Type 5 is 1280, rather than 5. Ze understands that
encoding, but refuses every specific MH Type at config verify and negotiation.
The Linux receive-flow decoder does not fill the Type used by XFRM: an exact
Type 5 policy drops even matching received and forwarded packets.
`protocol 135` with `port any` remains usable.

The VPP backend refuses constrained MH and UDP-Lite selectors because its SPD
does not compare those fields. Linux supports UDP-Lite ports.

<!-- source: internal/component/ike/ipsec/traffic_selector.go -- ValidForProtocol, ProgrammableForProtocol, checkPortProgrammable -->
<!-- source: internal/component/ike/engine/child.go -- childPairPolicy -->
<!-- source: internal/component/ike/dataplane/vpp_policy.go -- vppICMPSelectorError -->

The inner family of a tunnel does not have to match its outer family. RFC 4301
Section 5.1.2: "IPsec allows the IP version of the encapsulating header to be
different from that of the inner header." On Linux, a tunnel-mode SA Ze installs
carries IPv4 or IPv6 inner traffic over an outer pair of either family, so one Child
SA whose selectors hold an IPv4 and an IPv6 pair carries both. The two outer
addresses of a tunnel always share one family.

What you can configure today is narrower, because Ze's IKE sockets are IPv4 only: a
tunnel has an IPv4 outer pair and carries IPv4 or IPv6 inside it. IPv4 inside an
IPv6 outer pair works in the kernel datapath, but no configuration reaches it until
IKE runs over IPv6.

<!-- source: internal/component/ike/dataplane/xfrm_linux.go -- xfrmStateFromParams -->
<!-- source: internal/component/ike/transport/udp.go -- newTransport -->

### IPv6 inside an IPv4 tunnel on a VTI

A route-based peer that carries both families writes one entry for each family. A peer
with no list proposes the wildcard of its outer family alone, so a peer reached over IPv4
would never propose IPv6.

```ze-security-vti
interface {
    xfrm vti0 {
        if-id 7;
        unit 0 { ipv6 { address [ fd00:db8:1::1/128 ]; } }
    }
}
static {
    table default {
        route fd00:db8:1::/112 { next { interface vti0 { } } }
    }
}
vpn { ipsec { site-to-site { peer hq {
    vti { bind vti0; }
    traffic-selector 1 { local { prefix 0.0.0.0/0; } remote { prefix 0.0.0.0/0; } }
    traffic-selector 2 { local { prefix ::/0; } remote { prefix ::/0; } }
} } } }
```

Ze proposes both entries, the IPv4 one first. A responder whose own policy names IPv6
alone, such as strongSwan with `local_ts = ::/0` and `remote_ts = ::/0`, answers `::/0`
on both sides. RFC 7296 Section 2.9 allows that: "When the responder chooses a subset of
the traffic proposed by the initiator, it narrows the Traffic Selectors to some subset
of the initiator's proposal (provided the set does not become the null set)." Ze then
installs what the responder answered and nothing more: an IPv6 policy for each of the
in, out and forward directions, each carrying vti0's if_id, and no IPv4 policy, so the
router's own IPv4 traffic never enters vti0. An answer wider than the entry Ze proposed
is refused. `show vpn ipsec` reports the narrowed selectors and the if-id. The
`vti-ipv6-inner-ipv4-outer` interop scenario runs this configuration against strongSwan,
with a ping before and after a Child SA rekey.
The `mgmt-tunnel` and `mgmt-tunnel-ed25519` topology scenarios run the same shape
from a CPE behind PPPoE, authenticating with a P-256 and an Ed25519 certificate:
strongSwan narrows the selectors to `::/0`, an IPv6 ping crosses vti0 with each
direction's ESP counters advancing, and MOBIKE moves the IKE SA to UDP 4500.
<!-- source: internal/le/interoplab/topology/check_vpn.go -- checkMgmtTunnel, checkMgmtTunnelEd25519 -->

<!-- source: internal/component/ike/engine/rekey.go -- proposeChildTSPayloads -->
<!-- source: internal/component/ike/engine/ts_narrow.go -- recordInitiatorSelectorsIn -->
<!-- source: internal/component/ike/engine/child.go -- childPolicies, childInstalledPolicies -->
<!-- source: internal/le/interoplab/ipsec/vtiipv6.go -- checkVTIIPv6InnerIPv4Outer -->

As responder, Ze narrows the initiator's proposed TSi and TSr to a subset the list allows,
and leads the answer with the initiator's first choices. When the pairs it accepts are not
every combination of their own selectors, it answers the largest part that is, starting
from the first choice, because the initiator installs every combination it is answered. A proposal it cannot narrow to a
non-empty subset draws a `TS_UNACCEPTABLE` notification. As initiator, Ze proposes the list
in order, because RFC 7296 reads the order as the preference order.

<!-- source: internal/component/ike/engine/ts_narrow.go -- narrowSelectors, narrowChildSelectorsIn -->

The selectors Ze puts on the wire are the selectors it programs. A proposal it cannot
program exactly is narrowed FURTHER, never rounded outward: an address range that is not a
prefix becomes the largest prefix inside it, and a port range that is neither all ports nor
one port becomes its first port. A rekey is never narrowed below the scope in use.

A proposed or answered selector of exactly port 0, or under ICMP of type 0 code 0 (the
IKE port value 0), is dropped from the answer as responder and refused as initiator. Linux
reads no port, ICMP type or ICMP code from an IP fragment, so it classifies every fragment
as port 0, type 0 and code 0, and it classifies forwarded traffic before reassembling it.
A Child SA with such a selector would carry every fragment between its prefixes, and RFC
4301 Section 7.3 forbids that: "a receiver MUST discard non-initial fragments that arrive
on an SA with non-trivial port (or ICMP type/code or MH type) selector values unless this
feature has been negotiated." Ze negotiates no `NON_FIRST_FRAGMENTS_ALSO`. Any port, any
other single port, and an ICMP selector of any other type or code are unaffected.

<!-- source: internal/component/ike/engine/ts_narrow.go -- programmableSelector, portMatchesEveryFragment -->
<!-- source: internal/component/ike/engine/child.go -- childPolicyPair -->

Editing a peer's `traffic-selector` list and committing restarts that peer. The tunnel
drops and comes back carrying the new selectors, and the kernel policy follows. This is
what RFC 7296 Section 2.9.2 asks for: a rekey that would need a narrower scope means the
policy changed, and the SA should have been deleted when the change took effect. Narrowing
a live tunnel by waiting for the rekey timer is not an option the protocol offers.

A REMOTE peer whose selectors narrow while a tunnel is up proposes exactly that at its next
rekey. Ze refuses such a rekey with `TS_UNACCEPTABLE` instead of replacing the SA with a
narrower one, and the log line names both selector sets. A repeating refusal means the
other end narrowed its policy and left its tunnel up. Narrow the selectors on the Ze end
too, or clear the peer.

The same floor applies to a rekey Ze STARTS. Ze installs the selectors the peer answered
with, never the retired SA's, so both ends program the same traffic. An answer narrower
than the scope in use is refused: Ze keeps the SA that is carrying traffic, sends no error
notification (RFC 7296 Section 2.21.3), and logs both selector sets. It retries at each
lifetime tick, so a repeating `narrows the scope in use` line means the peer's policy
shrank and the tunnel will hard-expire unless one end is corrected.

<!-- source: internal/component/ike/engine/ts_narrow.go -- programmableSelector, largestPrefixIn, floorWithinProposal, coversFloor -->
<!-- source: internal/component/ike/engine/rekey.go -- applyChildRekeyResponse, newRekeyedChild -->

| Port value | Meaning | RFC 7296 Section 3.13.1 encoding |
|---|---|---|
| `any` (the default) | every port | start 0, end 65535 |
| `1`..`65535` | one port | start N, end N |

A port other than `any` needs `protocol` to name a protocol that defines ports, such as 6
for TCP or 17 for UDP. Section 3.13.1 requires the port fields to be 0 and 65535 whenever
the protocol is 0, so the combination is refused at commit rather than widened silently.
Opaque ports are refused at commit too. OPAQUE names a port that is not visible in the
packet, and Ze does not yet map that meaning onto a dataplane selector, so it refuses
rather than install a guess.

<!-- source: internal/component/ike/ipsec/traffic_selector.go -- checkPortProgrammable, PortSelector.Wire -->

## Transport mode

`mode transport` asks the peer for transport mode with the `USE_TRANSPORT_MODE`
notification of RFC 7296 Section 1.3.1. Tunnel mode is the default, and it is the RFC's own
default.

```ze-security-transport
vpn { ipsec { site-to-site { peer host-1 {
    mode transport
    transport-required true
    traffic-selector 1 {
        local  { prefix 10.0.0.3/32; }
        remote { prefix 10.0.0.4/32; }
    }
} } } }
```

<!-- source: internal/component/ike/ipsec/yang/ze-ipsec-conf.yang -- mode, transport-required -->

Transport mode constrains the selectors. RFC 7296 Section 2.23.1 requires exactly one IP
address in TSi and in TSr, so every prefix must be a single host, and a `vti` binding is
refused because an XFRM interface carries tunnel encapsulation. A transport-mode Child SA
also carries exactly one selector pair: the kernel's transport-mode SA holds one selector
([LL-XFRM-STATE-ONE-SELECTOR](https://github.com/ze-software/ze/blob/main/docs/architecture/linux-limitations.md#ll-xfrm-state-one-selector)),
and one wide enough for several pairs would admit traffic that no pair negotiated.
<!-- source: internal/component/ike/engine/config.go -- validateTransportOnePair -->

Check a file offline with `ze config validate <file>`. When you run `commit now`
in the configuration editor, the IKE plugin checks the selectors before the
daemon applies the change. Both checks reject multiple `traffic-selector`
entries or an `@group` that expands to several host pairs or a non-host subnet.
Keep one host pair in one entry, or set `mode tunnel`.
<!-- source: internal/component/ike/engine/config.go -- validateIPsecSections, validateIPsecConfigTree -->
<!-- source: internal/component/ike/engine/config_verify_commit.go -- verifyIPsecCommit -->

The far end can still propose several pairs. As responder Ze answers such a proposal with the first one. As
initiator it refuses an answer of several pairs and deletes the SA, so configure one selector
on the far end too.

<!-- source: internal/component/ike/engine/config.go -- validateTransportOnePair -->
<!-- source: internal/component/ike/engine/transport_mode.go -- transportSelectorPairs -->
<!-- source: internal/component/ike/engine/ts_narrow.go -- oneTransportPair, recordInitiatorSelectorsIn -->

A tunnel-mode peer's `vti { bind <name> }` names an `interface { xfrm <name> { if-id } }`
block. The Child SA is installed with that interface's if_id, so the tunnel's traffic
enters and leaves through the named interface and the interface's MTU is the tunnel's.
The interface has to exist when the peer's first Child SA is created: a binding that names
no xfrm interface, or one configured with `if-id 0`, fails the Child SA with an error
naming the interface. `show mtu` reports whether that interface's MTU fits the measured
path (`docs/architecture/diagnostics/path-mtu.md`).

<!-- source: internal/component/ike/engine/established.go -- resolveIfID -->

A peer that declines the request establishes the Child SA in tunnel mode. Set
`transport-required true` when that downgrade is unacceptable: Ze then deletes the SA
instead, which is what Section 1.3.1 asks of an initiator. It defaults to false, so a peer
without transport mode keeps a working tunnel.

<!-- source: internal/component/ike/engine/transport_mode.go -- recordInitiatorTransportMode -->

### Transport mode behind a NAT

Transport mode works across an address-translating NAT, on both roles, and it needs no
extra configuration. Write the addresses each end's own stack holds in `local-address`,
`local-id` and the local half of every `traffic-selector`, and write the address you DIAL
in `remote-address`, `remote-id` and the remote half. A `respond` peer writes the address
it SEES the far end at, which is the translated one, because Ze accepts an unsolicited
IKE_SA_INIT only from the configured `remote-address`.

Ze then substitutes the selector addresses for you. RFC 7296 Section 2.23.1 requires it:
the peer answers in the addresses ITS stack sees, and those exist on neither node. Ze
replaces them with the addresses it observed, so the policy it programs matches the packets
its own kernel handles. This is the one place where the selectors on the wire and the
selectors in `show vpn ipsec` differ, and the command reports what was programmed.

`show vpn ipsec` names which side is translated. `nat-detected` says a NAT is on the
path, `behind-nat` says this node's own address was translated, and `peer-behind-nat` says
the far end's was. Both can be true at once. A transport tunnel that does not come up
behind a NAT is diagnosed with those three fields first: all false means the peer sent no
NAT_DETECTION notification, which no conforming IKEv2 implementation omits.

The command shows both selector pairs, so you can see the substitution rather than infer
it. `original-tsi` and `original-tsr` are the addresses the peer put on the wire, and
`ts-local` and `ts-remote` inside `child-sa` are the addresses the kernel programs. On a
tunnel-mode peer, and on any peer that never negotiated transport mode, the two original
fields are null.

Tunnel mode across the same NAT is unaffected. Section 2.23.1 governs transport mode alone,
so a tunnel-mode Child SA negotiates the selectors you configured, untouched.

<!-- source: internal/component/ike/engine/ts_nat_substitute.go -- substituteResponderSelectors, substituteInitiatorSelectors -->
<!-- source: internal/component/ike/cmd/show_ipsec.go -- saToMap -->

The VPP dataplane backend does not implement transport mode. It refuses a transport-mode
install with a clear error rather than programming a tunnel-mode entry and reporting
success. The SA path and the policy path each refuse it on their own.

<!-- source: internal/component/ike/dataplane/vpp.go -- vppUnsupportedSA -->
<!-- source: internal/component/ike/dataplane/vpp_policy.go -- vppProtectMode -->

**Selecting the VPP dataplane backend (`ze_vpp`).**
Set `vpn ipsec backend vpp` alongside `interface backend vpp` in a `ze_vpp`
build to program VPP's IPsec SPD and SAD instead of Linux kernel XFRM (`kernel`
is the default). VPP has no node-wide
policy database: Ze binds its single VPP SPD to the interface `vpn ipsec
interface` names and installs the `catch-all` disposition (`unmatched discard`
by default, or `unmatched bypass`), Child SA policies, and operator `vpn ipsec
policy` entries there. Offline `ze config validate`, commit, and reload enforce
VPP's capability limits (`vpn ipsec interface`, `icmp-error-check false`, no
`df-bit set`, and no `life-bytes` or `life-packets`). The private `ze.test.ike.dataplane` environment override still
takes precedence over `vpn ipsec backend` for unprivileged control-plane tests.

<!-- source: internal/component/ike/dataplane/vpp_policy.go -- vppPolicyInterface -->
<!-- source: internal/component/ike/dataplane/register_vpp.go -- RegisterProduction, RegisterCapabilities -->
<!-- source: internal/component/ike/engine/child.go -- childPolicies -->
<!-- source: internal/component/ike/engine/testport.go -- ikeDataplaneNameFor -->

## PKI certificate store

The `pki { }` block stores X.509 certificates, private keys, CA certificates, and the certificate revocation lists each CA published. A `ca` entry holds a CA `certificate` and its `crl` list; a `certificate` entry holds its `certificate`, its `intermediate` list and an optional `private-key`. Each value is written inline in the config, not read from a file, and is validated at commit time. The key leaf accepts PKCS8, SEC1 and PKCS1 encodings, and IKEv2 signs with RSA, ECDSA, Ed25519 and Ed448 keys (Ed25519 and Ed448 only for a peer that announces RFC 8420's Identity hash). An Ed448 key is read from its PKCS8 encoding, and its certificate must come from a CA that does not itself sign with Ed448. The PKI store also serves TLS certificates for the web UI and gRPC API.

Health monitoring reports certificate expiry as a warning at 30 days and an error after expiry. Prometheus exposes `ze_pki_certificate_expiry_seconds` and `ze_pki_certificate_valid`.

## XFRM interfaces

XFRM interfaces provide route-based IPsec. Traffic routed through the XFRM interface is encrypted, and incoming traffic is decrypted before it appears on the interface. The generated [configuration reference](https://ze-software.net/release/master/reference/configuration/#interface/xfrm) documents the interface settings.

## Reading the kernel dataplane

Every other IPsec command reports what the IKE engine believes it installed. The `show vpn
ipsec dataplane` commands read the kernel instead. Three failures become visible: a state
the kernel refused, a state it expired, and a policy that outlived its owner.

| Command | What it reads |
|---|---|
| `show vpn ipsec dataplane sa [\| limit spi <spi>]` | The Security Association Database: SPI, addresses, if-id, mode, algorithms, replay window, `esn`, counters, and timestamps. Each row also reports `df-bit`, `dscp-map`, and `icmp-error-check`. `\| limit spi <spi>` selects every matching SPI, which can occur under different destinations or interfaces. The short form `show vpn ipsec dataplane sa <spi>` runs the same read. SPI 0 is refused under RFC 4303 Section 2.1 |
| `show vpn ipsec dataplane policy` | The Security Policy Database: selector prefixes and ports, direction, priority, upper-layer protocol, if-id, if-index, tunnel endpoints, and the peer that installed each policy. `spd` names the SPD holding the policy (`node` for if-id 0, the XFRM interface a peer binds with `vti bind`, or `if-id <n>` for one no bound interface has). On VPP, `spd` names the bound WAN interface or `vpp-spd-<id>`. VPP does not say whether a policy is for IPv4 or IPv6. For a policy Ze did not install, `src` and `dst` can therefore show both readings, as in `0.0.0.1/32 or ::1/128`. `role` names the job Ze installed it for (`catch-all`, `interface-catch-all`, `interface-exemption`, `ike-bypass`, `tunnel-encap-bypass`, `child-sa`, `tunnel-hold`, `operator`, `ospf`, `ospf-catch-all`). A policy Ze did not install reports its owner and its role as unknown |
| `show vpn ipsec dataplane drift` | Each expected Child SA identity absent from the kernel. The command exits non-zero when it finds drift, so a script can test it |
<!-- source: internal/component/ike/cmd/show_dataplane.go -- handleShowVPNIPsecDataplaneSA, handleShowVPNIPsecDataplanePolicy, handleShowVPNIPsecDataplaneDrift, parseIPsecSPI -->
<!-- source: internal/component/ike/dataplane/policy_role.go -- PolicyRoleTunnelEncapBypass, policyRoleNames, PolicyInfo.SPDName -->
<!-- source: internal/component/ike/dataplane/vpp_readback.go -- policyInfoFromVPP, recordedSPDEntriesLocked -->

RFC 4301 Section 4.4 keeps the SPD and the SAD separate, and so does this command tree.

Each SA row also carries the options the SA holds, read back from the kernel, never from
the config: `df-bit` (`copy` or `clear`, RFC 4301 Section 8.1), `dscp-map` (`copy`, or the
fixed outer DSCP as a decimal value, Section 5.1.2.1) and `icmp-error-check` (`true` or
`false`, Section 6.2). On Linux they come from the state's `XFRM_STATE_NOPMTUDISC`,
`XFRM_SA_XFLAG_DONT_ENCAP_DSCP` and `XFRM_STATE_ICMP` flags. The row says what the kernel
does, which can differ from the config: the kernel clears the DF bit of an IPv4 outbound
SA whenever `net.ipv4.ip_no_pmtu_disc` is set, and the row then reads `df-bit` `clear`. A backend that
cannot read them back sets `options-known: false` and the three keys to null.

An SA row's `direction` is `in` or `out` only when the kernel recorded one for the state
(its `XFRMA_SA_DIR` attribute), and `unknown` otherwise. A known direction nulls the
options that side cannot carry: an `in` row shows `df-bit` and `dscp-map` as null, an `out`
row shows `icmp-error-check` as null. Ze installs each IKE Child SA state with its direction,
so those rows read `in` or `out`. The OSPFv3 multicast states serve both directions and read
`unknown`, as does a state another program installed without a direction, and every state on a
kernel older than 6.10; such a row shows all three options as the kernel holds them. The
replay window shows on the `in` row only: the outbound state carries none.

Each policy row carries `icmp-error-return` (`true` or `false`): whether the kernel may send
an outbound ICMP error that no SA and no entry carries through the SA this entry resolves to,
the RFC 4301 Section 6.2 mapping. On Linux it is the policy's `XFRM_POLICY_ICMP` flag, which Ze
sets on the outbound policy of a peer with `icmp-error-check true`. It also carries
`icmp-error-yield`: `true` on the catch-all's inbound discard alone, whose `XFRM_POLICY_ICMP` flag
lets Ze's kernel deliver an ICMP error whose reversed payload matches the SA it arrived on. An
operator discard entry shows `false`, and drops the ICMP it covers. The row also carries
`icmp-error-payload`: `true` on the forward policies of an operator bypass alone, its forward
transit gate and the forward decision of an `in` or `both` bypass. Their `XFRM_POLICY_ICMP` flag
lets Ze's kernel judge a forwarded ICMP error that arrived on an SA by the policy its quoted
header selects rather than by the bypass it matched. Every other row shows `false`.

A peer that negotiates all traffic (`0.0.0.0/0` to `0.0.0.0/0`, or `::/0` to `::/0`) installs
policies with the same selector as the catch-all of `vpn ipsec unmatched`, and the kernel
holds one policy per selector and direction. While that peer is up its `protect` row takes
the catch-all's place, since it matches everything the catch-all would, and the listing shows
no `catch-all` row for that direction and address family. The `protect` row says so:
`displaced-final-entry` reads `catch-all` (or `interface-catch-all` for a peer with
`vti bind`) and `displaced-final-action` reads the disposition, `discard` or `bypass`, that Ze
puts back when the peer's policy is removed. The outbound `protect` row of a tunnel that names
its networks reads `tunnel-hold` and `discard`: the entry that drops its traffic once the
tunnel is down. Every other row shows `none` in both.

<!-- source: internal/component/ike/engine/spd_policy.go -- spdTransitPolicies -->
<!-- source: internal/component/ike/dataplane/xfrm_linux.go -- saOptionsFromState, saDirFromKernel -->
<!-- source: internal/component/ike/cmd/show_dataplane.go -- saInfoToMap, policyInfoToMap -->

A read that cannot happen is an error, never an empty table. No backend loaded, a backend
that cannot enumerate, a process without CAP_NET_ADMIN, a security module's denial and a
kernel without `CONFIG_XFRM_USER` each get their own message and fix. An
empty table answers "is my tunnel programmed?" with "no", and that is the wrong answer when
the truth is that nobody asked the kernel.

<!-- source: internal/component/ike/cmd/show_dataplane.go -- handleShowVPNIPsecDataplaneSA, dataplaneReadError, activeDataplane -->

Drift compares expected SA identities: SPI, destination, protocol, and XFRM
interface ID. Extra kernel SAs are permitted during rekey. RFC 7296 Section 2.8
permits the old and new Child SAs to coexist until cleanup.
<!-- source: internal/component/ike/engine/health_drift.go -- absentChildSAsFrom -->

`show system drift` runs the same comparison under the subsystem name `ipsec`, beside
the other dataplanes of the router:

```
show system drift | limit subsystem ipsec
```

| Status | Meaning |
|---|---|
| `clean` | The dataplane holds each Child SA that Ze expects. `checked` counts the peers that hold a Child SA |
| `drifted` | One `missing` finding for each peer names the SPIs that are absent and the direction: inbound, outbound or both |
| `unavailable` | Ze cannot compare now: a Child SA is being installed or removed, or no IPsec dataplane backend is loaded. `error` gives the reason |
| `error` | Ze could not read the SAs. `error` gives the cause |

A router with no `vpn` configuration has no `ipsec` row. `show doctor` reports the
`drifted` and `error` answers as `doctor-dataplane-drift`.
<!-- source: internal/component/ike/engine/drift_check.go -- answerDriftCheck, driftReadFailure, driftAnswerFrom -->
<!-- source: internal/component/ike/engine/register.go -- runEngine, DriftSubsystems -->
<!-- source: internal/core/drift/register.go -- checkDataplaneDrift -->

`show vpn ipsec` and `show vpn ipsec | limit peer <name>` carry the kernel counters in each
child SA object: `bytes-in`, `packets-in`, `bytes-out`, and `packets-out`. They come from
the kernel because the IKE engine never sees ESP payload. A failed or changing
observation sets `counters-known: false` and all counters to null. A stable SAD
read sets `counters-known: true`; a missing SA then has null counters, while an
SA that carried no traffic has numeric zero counters.

<!-- source: internal/component/ike/cmd/show_ipsec.go -- readSADCounters, addChildCounters -->

The health registry uses the same observation. A missing expected Child SA
reports `degraded` and names the peer. An unreadable or changing observation
also reports `degraded`, with an unknown-dataplane diagnosis.

<!-- source: internal/component/ike/engine/health_drift.go -- driftingPeers, driftDetail -->
<!-- source: internal/component/ike/engine/health.go -- checkIPsecHealth -->

IPsec is an enrolled kernel capability. When the configuration installs a Security
Association and the kernel holds no XFRM dataplane, `ze doctor` reports
`doctor-ipsec-xfrm-unavailable` as an ERROR, `ze` refuses to start with the same message
and exit 1, and `ze config validate` fails. There is no override: a daemon that negotiates
a tunnel and encrypts nothing is the hazard this removes.

The probe opens the XFRM netlink socket, which needs no CAP_NET_ADMIN, and it reports
absence only for the errno that means the kernel carries no XFRM protocol. Every other
failure, a permission denial included, is `doctor-ipsec-xfrm-unknown` at warning severity
and ze still starts: no kernel rebuild fixes a privilege fault.

An empty `vpn { ipsec { } }` block installs no Security Association, so it is not IPsec in
use. It gates nothing, warns about no kernel module, and binds no IKE listener.

`doctor-ipsec-udp-encap` is an error, and it covers a NAT-T socket that would not bind as
well as one the kernel will not decapsulate through. Both leave a tunnel that establishes
and carries no traffic.

<!-- source: internal/component/ike/engine/kernelcap_linux.go -- the ipsec enrolment -->
<!-- source: internal/component/kernelcap/kernelcap.go -- Evaluate, Refuse -->
<!-- source: internal/component/kernelcap/predicate.go -- IPsecInUse -->
<!-- source: internal/component/ike/engine/udpencap.go -- checkIPsecUDPEncap, udpEncapReady -->

## CLI

| Command | Description |
|---|---|
| `show vpn ipsec \| status`, `show vpn ipsec \| summary` | Engine running state, peer counts, and SA totals. Returns `engine-running: false` with zero counts when no IKEv2 engine is running |
| `show vpn ipsec` | Active IKE and Child SAs, including algorithms, negotiated ESN (`child-sa.esn`), kernel byte and packet counters, rekey timers, SPIs, NAT detection, and initiator role. Refuses when no IKEv2 engine is running |
| `show vpn ipsec \| limit peer <name>` | Detail for one configured peer that holds an active SA. Refuses when no IKEv2 engine is running |
| `show vpn ipsec dataplane sa [\| limit spi <spi>]` | The SAs the kernel holds. See Reading the kernel dataplane |
| `show vpn ipsec dataplane policy` | The policies the kernel holds |
| `show vpn ipsec dataplane drift` | Child SAs the engine expects that the kernel does not hold. Exits non-zero on drift |
| `show system drift \| limit subsystem ipsec` | The same comparison as a status with findings. Exits zero on drift |
| `clear vpn ipsec sa all`, `clear vpn ipsec sa peer <name>` | Tear down and re-establish every SA, or one peer's. The bare `clear vpn ipsec sa` is refused and names both forms. Both forms refuse when no IKEv2 engine is running |
| `sudo ze ipsec hold remove` | On the host itself: take the rules of a killed Ze out of the Linux kernel. See [Rules that a killed Ze leaves in the Linux kernel](#rules-that-a-killed-ze-leaves-in-the-linux-kernel) |
| `monitor vpn ipsec` | Stream `sa-up`, `sa-down`, `child-up`, `child-down`, and `child-rekey` lifecycle events. Subscribes before `vpn ipsec` starts so operators can capture initial `sa-up` events |
| `show pki certificates` | List loaded certificates with expiry information |

When no IKEv2 engine is running (for example, before `vpn ipsec` is configured,
after a commit removes `vpn`, or when `vpn` is left off at boot), `show vpn ipsec`,
`show vpn ipsec | limit peer <name>`, `clear vpn ipsec sa all`, and
`clear vpn ipsec sa peer <name>` return an error naming `ipsec engine not running`
with `fix: show vpn ipsec | status`. None of those commands collapses a stopped
engine into an empty SA list, `terminated: 0`, or `peer not found`. Use
`show vpn ipsec | status` or `show vpn ipsec | summary` to check `engine-running`
state directly.
<!-- source: internal/component/ike/cmd/show_ipsec.go -- ipsecEngineNotRunningResponse, showVPNIPsecAllSAs, showVPNIPsecPeerDetail, showVPNIPsecStatus, showVPNIPsecSummary -->
<!-- source: internal/component/ike/cmd/ipsec.go -- handleClearIPsecSAAll, handleClearIPsecSAPeer -->
<!-- source: internal/component/ike/cmd/monitor_ipsec.go -- streamIPsecMonitor -->

The pipe form is the canonical spelling. One word after `show vpn ipsec` is a
short form of it: `show vpn ipsec site-b` runs as
`show vpn ipsec | limit peer site-b`, and `show vpn ipsec status` runs as
`show vpn ipsec | status`. For a peer named `status`, `summary`, `sa` or
`peer`, type `| limit peer <name>`. A peer with no active SA is refused, and
the refusal names the peers that hold one. The retired spellings
`show vpn ipsec sa`, `show vpn ipsec peer <name>` and
`show vpn ipsec peer name <name>` are refused, and each
refusal gives the command to type.
<!-- source: internal/component/ike/cmd/show_ipsec.go -- registerShowVPNIPsecSelector, showVPNIPsecPeerDetail, activePeersWhy -->

When scripting these commands with `| json`, decode the rendered answer rather
than the handler's internal wrapper. The JSON formatter unwraps a single-key
object whose value is an array:

| Command with `\| json` | JSON shape |
|---|---|
| `show vpn ipsec` | Array of SA records (`[]` while the engine runs with no SAs, or a command error when stopped) |
| `show vpn ipsec \| status` | Object with `engine-running`, `configured-peers`, `active-ike-sas`, and `established-sas` |
| `show vpn ipsec dataplane sa` | Array of kernel SA records; `[]` when none exist |
| `show vpn ipsec dataplane drift` | `[]` when there is no drift; drift is a command error |
| `show vpn ipsec \| limit peer <name>` | Object with `peer-name` and the `ike-sas` array |
| `show log recent \| limit level warn` | Object with `count` and the `entries` array, including each entry's structured `attributes` |
| `clear vpn ipsec sa peer <name>` | Object with `action: "clear-peer"` and `peer` |

The live demonstration validator uses these same rendered shapes for its absence,
negotiation, kernel and refusal-log checks.
<!-- source: internal/component/command/pipe.go -- applyJSON, unwrapSingleKeyArray -->
<!-- source: internal/component/ike/cmd/show_ipsec.go -- handleShowVPNIPsec, showVPNIPsecAllSAs, showVPNIPsecStatus, showVPNIPsecPeerDetail -->
<!-- source: internal/component/ike/cmd/show_dataplane.go -- handleShowVPNIPsecDataplaneSA, handleShowVPNIPsecDataplaneDrift -->
<!-- source: internal/component/ike/cmd/ipsec.go -- handleClearIPsecSAPeer -->
<!-- source: internal/plugins/log/cmd/handlers.go -- handleLogRecent -->
<!-- source: internal/le/site/terminaldemo/validate_topic_ipsec.go -- requireTopicIPsecAbsent, checkTopicIPsecAbsentStatus, requireTopicIPsecState, requireTopicIPsecKernel -->

`show vpn ipsec` also reports `peer-window-size`, the number of outstanding requests
the peer promised in its SET_WINDOW_SIZE notification. Zero means the peer sent none, which
RFC 7296 Section 2.3 reads as a window of one. Ze holds one request outstanding and accepts
exactly one request id.

<!-- source: internal/component/ike/engine/msgid.go -- reserveRequestWindow, releaseRequestWindow -->

The `child-sa` object of `show vpn ipsec` describes the Child SA as installed.
`esp-encryption` and `esp-integrity` name the proposal the peer accepted: with two
proposals in the `esp-group` and a peer that accepts only the second, the payload names
the second. If Ze cannot resolve that proposal's transforms, which only a Ze defect
produces, `esp-integrity` is absent and `esp-transform-error` says why. `mode` is
`tunnel` or `transport`, `udp-encapsulation` says the SA receives
ESP inside UDP on the ports the IKE SA uses: Ze's NAT-T port (4500) and the port the
peer's authenticated IKE traffic comes from, which a NAT may have translated to any
port, and `remote-address` is the endpoint the SA was installed
on, which behind a NAT differs from the configured `remote-address` of the peer. Those
three, with the transform, are what size an ESP packet on the tunnel.

<!-- source: internal/component/ike/cmd/show_ipsec.go -- saToMap -->

Both `clear vpn ipsec sa` forms send a best-effort encrypted IKE Delete before removing
local state. Initiator peers then re-establish immediately. If the UDP Delete is
lost, the normal DPD path still removes the stale remote SA.

<!-- source: internal/component/ike/engine/established.go -- graceful stop and sendDeleteIKE -->


## Health and metrics

`show health` has an `ipsec` row while the configuration holds a `vpn` block. A router with no such block has no row.

| Status | When |
|--------|------|
| `healthy` | Every configured peer is established, or no peer is configured |
| `degraded` | A peer is not established, or the kernel does not hold the state that Ze installed, or Ze cannot read it |
| `down` | IPsec is configured and its IKE engine does not run |

`down` makes `/health` answer 503. Run `ze doctor` to see why the engine does not run.
<!-- source: internal/component/ike/engine/health.go -- RegisterHealthCheck, ipsecHealthApplies, checkIPsecHealth -->

Prometheus exposes `ze_ipsec_sa_count`, `ze_ipsec_tunnel_up{peer}`, `ze_ipsec_tunnel_degraded{peer}`, and `ze_ipsec_rekey_total{peer}`.

`ze_ipsec_error_notify_sent_total{type,protected}` counts error notifications Ze sent, by
notify type and by whether the carrying message was encrypted.
`ze_ipsec_error_notify_suppressed_total{reason}` counts the ones a guard stopped, by the
name of that guard. Four reasons count IKE messages that failed their integrity check,
which Ze drops without answering and without changing the SA (RFC 7296 Section 2.4):
`handshake-unauthenticated` during the IKE_AUTH exchange, in either role;
`established-unauthenticated` on an established SA; `invalid-msgid-unauthenticated` for
an out-of-window request on an established SA; and `held-successor-decrypt-failed` on a
re-authenticated IKE SA held before adoption. A rising count means someone is sending
datagrams under the SPIs of a live SA, or a path is damaging them.
`sa-init-not-a-repeat` counts an IKE_SA_INIT that carries both SPIs of a handshake in
progress and is not the message that opened it. Ze sends its first answer again only for
the same message, octet for octet (RFC 7296 Section 2.1), so nobody can have that answer
sent to an address of their choice.
<!-- source: internal/component/ike/engine/responder.go -- resendResponderSAInit -->
`ze doctor` warns under `ipsec-unauthenticated-input` for each peer whose handshake in
progress dropped such a message, naming the peer, how many were dropped and the
handshake state. The handshake keeps waiting for the peer's genuine answer, so the
tunnel comes up late or not at all while the forgeries win the race. The warning
clears when the handshake establishes or a new attempt starts.
`ze doctor` also warns under `ipsec-peer-malformed-message` for each peer whose live IKE
SA received messages that passed their integrity check and do not parse. Only the peer
can build such a message, so the defect is in the peer's IKE software: Ze drops it and
keeps the SA, but the exchange it carried is lost. Collect the peer's log and report it
to the peer's vendor.
<!-- source: internal/component/ike/engine/doctor_peer_malformed.go -- checkIPsecPeerMalformedMessage --><!-- source: internal/component/ike/engine/protected_input.go -- openProtected, dropUnauthenticated -->
<!-- source: internal/component/ike/engine/doctor_unauthenticated_input.go -- checkIPsecUnauthenticatedInput -->
<!-- source: internal/component/ike/engine/inbound.go -- handleOwnedInbound -->
<!-- source: internal/component/ike/engine/held_successor.go -- handleHeldSuccessorInbound -->

Three more counters report the COOKIE challenge described under [Denial-of-service protection](#denial-of-service-protection). `ze_ipsec_cookie_challenges_total{peer}` counts the challenges Ze issues, `ze_ipsec_cookie_verify_failures_total{peer}` counts inbound cookies that did not verify, and `ze_ipsec_sa_init_retries_total{peer,cause}` counts the IKE_SA_INIT retries Ze sends, labeled `cookie` or `invalid-ke-payload`. A rising verify-failure count is either an attacker probing the half-open slot or a secret rotation catching an in-flight challenge. A rising retry count on the `cookie` cause is the signature of the forged-notify flood RFC 7296 Section 2.6 describes.

Two more gauges report kernel state. `ze_ipsec_dataplane_sa_count{if_id}` counts
SAs under each interface ID used by an installed Child SA.
`ze_ipsec_dataplane_drift{peer}` reads 1 when the kernel lacks an expected SA
identity. Kernel expiry or an external flush can produce drift while
`ze_ipsec_tunnel_up` still reports a successful install.
<!-- source: internal/component/ike/engine/metrics.go -- publishDataplaneGauges -->

`ze_ipsec_virtual_ip_leases{pool}` counts the virtual IP addresses live IKE SAs
hold in each `remote-access pool`. `ze doctor` warns under `ipsec-virtual-ip-pool`
when one family of a pool is at least 90% held, because a full pool refuses the
next client with INTERNAL_ADDRESS_FAILURE; widen `range` or `range6`, or bind some
peers to another pool.
<!-- source: internal/component/ike/engine/metrics.go -- publishVirtualIPGauges -->
<!-- source: internal/component/ike/engine/doctor_virtual_ip.go -- checkIPsecVirtualIPPool -->

A failed or changing dataplane observation removes both gauge families'
previous series. Absent series mean the observation is unknown, not that the
kernel holds no SAs or that no drift exists. Peer removal also removes the
peer's drift series and unused interface-ID series.
<!-- source: internal/component/ike/engine/metrics.go -- clearDataplaneGauges, publishDataplaneGauges, setGaugeSeries -->

`ze_ipsec_tunnel_up` reads 1 only when the IKE SA is established and the Child SA is
installed in the dataplane. A tunnel whose ESP install the kernel refused reads
`ze_ipsec_tunnel_up` 0 and `ze_ipsec_tunnel_degraded` 1. Such a tunnel has a live
control plane and carries no encrypted traffic. Alert on the degraded gauge, because
the two gauges together separate a lost session from a session with no ESP.

<!-- source: internal/component/ike/engine/metrics.go -- tunnelUp, tunnelDegraded, cookieChallenges, cookieVerifyFailures, saInitRetries -->
<!-- source: internal/component/ike/engine/child.go -- ChildSA.ESPInstalled -->

The daemon logs `child-sa: dataplane refused the ESP state, tunnel is degraded and
carries no encrypted traffic` when this happens.

## Interop testing

The IKE implementation includes interop tests against strongSwan 6.1.0, built from the
upstream release on Alpine 3.24.3 (`test/interop-ipsec/Dockerfile.strongswan`).
The infrastructure in `test/interop-ipsec/` drives strongSwan containers as remote
IKE peers. The scenarios cover:

| Area | Scenarios |
|---|---|
| Authentication | PSK, EAP-MSCHAPv2, EAP-TLS, and EAP-TLS over TLS 1.3 |
| Ze as responder | PSK, EAP-MSCHAPv2, EAP-TLS over TLS 1.3, IKE SA rekey started by strongSwan, and a fresh IKE_SA_INIT accepted beside an established SA |
| Rekey and teardown | Child SA rekey with make-before-break, `clear vpn ipsec sa` and re-establishment, and a Delete sent while the one request window is held |
| Negotiation | The INVALID_KE_PAYLOAD retry and the COOKIE challenge |
| Dataplane | A live Child SA whose peer changes ESP form mid-session, BGP routes exchanged with FRR over the tunnel, and IPv6 carried inside an IPv4 Child SA on an xfrm interface after strongSwan narrows a two-family proposal to `::/0` (`vti-ipv6-inner-ipv4-outer`) |
| NAT traversal | Transport mode and tunnel mode with ESP in UDP 4500, each measuring what Ze's stack does with the inner TCP and UDP checksum after decapsulation (RFC 3948 Section 3.1.2) |
| MOBIKE | `mobike-initiator` and `mobike-responder` remove the mobile peer's original outer address, retain the same IKE and Child SPIs, and require encrypted traffic in both directions after migration |
| Traffic selectors | Child SA rekey narrowing, an answer that narrows the initiator's proposal, ESN offered both ways, and a peer reload that narrows |

The `x509-*` scenarios authenticate with certificates alone (`mode x509`): Ed25519 and
Ed448 in both roles, RSA and ECDSA signatures, CRL revocation and extended key usage.
The EAP-TLS scenarios also authenticate both ends with certificates.

<!-- source: test/interop-ipsec/scenarios -- the strongSwan scenario directories -->

`standards/rfc/short/rfc7296.md` records the extracted requirements and their tagged-test
status. Those unit checks and the independent-peer scenarios cover different
boundaries; neither is a claim that every IKE extension is implemented.

## See also

- The configuration reference lists the [IPsec settings](https://ze-software.net/release/master/reference/configuration/#vpn/ipsec) and [XFRM interface settings](https://ze-software.net/release/master/reference/configuration/#interface/xfrm).
- [Monitoring](../monitoring/index.md) covers the health registry and operational visibility.
- [Feature inventory](https://ze-software.net/release/master/reference/feature-status/) shows the maturity of each IKE and IPsec capability.

<!-- source: internal/component/ike/engine/fsm.go -- IKE exchange state machine -->
<!-- source: internal/component/ike/engine/responder.go -- responder role -->
<!-- source: internal/component/ike/engine/rekey.go -- make-before-break rekeying -->
<!-- source: internal/component/ike/dataplane/dataplane.go -- XFRM state and policy programming -->
<!-- source: internal/component/ike/ipsec/config.go -- configuration and validation -->
<!-- source: internal/le/interoplab/ipsec/ipsec.go -- strongSwan interoperability scenarios -->

## A WAN address that comes and goes

A CPE often dials its tunnel from a PPPoE or DHCP WAN whose address does not exist
at boot and can change on every reconnect. Ze follows it.

| You write | Local address Ze sends from |
|-----------|-----------------------------|
| `vpn ipsec interface <name>` and `local-address auto` | The first IPv4 address of that interface, followed as it changes |
| `local-address auto` alone | The source address the route to the remote selects, looked up at the start of every connection attempt |
| `connection-type respond` with no `local-address` | Optional; treated the same as `local-address auto` (answers leave from the address the request reached, RFC 7296 Section 2.11) |

With `interface` set and `local-address auto`:

- At boot with no address yet, Ze warns, starts the peers that carry a stated IP
  `local-address`, and waits on the `local-address auto` peers (and any
  `respond` peer without one). `ze doctor` reports each waiting peer (check
  `ipsec-interface-address`).
- When the address appears, the waiting peers start from it.
- When it changes, those peers restart from the new address, and their old
  Child SAs are removed.
- When it leaves, those peers stop, remove their Child SAs, and wait.
- A peer with a stated IP `local-address` has its own socket and is never
  restarted by any of this.

An initiating peer (explicit `connection-type initiate`, or no
`connection-type`) whose configuration leaves `local-address` out, sets
`0.0.0.0` or `::`, or uses a family that differs from a literal
`remote-address` is refused at validate, commit and reload. At `ze start`, only
that peer is held down (not placed in the waiting group above) and reported
under `doctor-service-not-started` with the `set` command that fixes it.

Ze hears these changes from the kernel's interface address table, so it follows
the interface whether or not the configuration has an `interface` block for it,
and also when the interface does not exist yet at boot.

An interface that is deleted, as `ppp0` is when a PPPoE session ends, holds no
address: its peers stop and wait exactly as when the address leaves, and start
again when the interface returns with an address. Ze logs one warning when the
interface goes missing, not one for every address change while it stays
missing. A read of the interface that fails for another reason (a
netlink error) is not taken as absence: the running peers are kept, and Ze logs a
warning.

A reload whose interface has no IPv4 address is still refused: an address that
arrives later is followed without a commit.

`local-address` takes an IP address or `auto`. `local-address any`, `0.0.0.0`,
`::`, and interface names are refused: write an IP address or
`local-address auto`. An initiating peer must set one; a `respond` peer may omit
it.

`remote-address` may be a DNS name. It is resolved at the start of every
connection attempt: a name that does not resolve yet is retried with the
reconnect backoff (1 s, doubling to 60 s, never giving up), and the address it
resolves to is the one NAT detection, the Child SA and transport mode use. A
`respond` peer configured by name accepts an initiation from any address the
name resolved to at the last refresh (every 60 s and after each commit); an
incoming packet never causes a DNS query.

On a host with several addresses, the route-chosen source is also the address
replies to an initiating peer leave from, which is not always the address the
request reached (RFC 7296 Section 2.11).


## Related tasks

- [Check the tunnel MTU](https://ze-software.net/release/master/guides/ipsec/#path-mtu-of-a-tunnel) — Find the largest packet the path carries.
- [Check IPsec forwarding](https://ze-software.net/release/master/guides/command-reference/#show-vpn-ipsec-dataplane) — Inspect the installed data plane state.
- [Inspect certificates](https://ze-software.net/release/master/guides/command-reference/#show-pki) — Check the contents of the PKI store.
- [MOBIKE](https://ze-software.net/release/master/guides/ipsec/#mobike-endpoint-movement) — Handle a change of address on a tunnel endpoint.


## Feature overview

- [IPsec VPN](https://ze-software.net/release/master/features/#feature-ipsec) — Connect sites or remote clients with encrypted tunnels.


## Implementation evidence

- [IKEv2 Engine](https://ze-software.net/release/master/reference/feature-status/#feature-ikev2-engine) — Check support, known limits and tests.
- [IPsec NAT Traversal](https://ze-software.net/release/master/reference/feature-status/#feature-ipsec-nat-traversal) — Check support, known limits and tests.
- [XFRM Interfaces](https://ze-software.net/release/master/reference/feature-status/#feature-xfrm-interfaces) — Check support, known limits and tests.
- [IPsec EAP Authentication](https://ze-software.net/release/master/reference/feature-status/#feature-ipsec-eap-authentication) — Check support, known limits and tests.
- [IPsec CLI and Diagnostics](https://ze-software.net/release/master/reference/feature-status/#feature-ipsec-cli-and-diagnostics) — Check support, known limits and tests.
- [IPsec Data Model](https://ze-software.net/release/master/reference/feature-status/#feature-ipsec-data-model) — Check support, known limits and tests.
- [IPsec MOBIKE](https://ze-software.net/release/master/reference/feature-status/#feature-ipsec-mobike) — Check support, known limits and tests.


## Browse

- [All guides](https://ze-software.net/release/master/guides/)
