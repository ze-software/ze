# SRv6 (Segment Routing over IPv6)

<!-- source: internal/component/bgp/plugins/rib/pool/srv6sid.go -- SRv6 SID extraction and transposition -->
<!-- source: internal/component/bgp/plugins/rib/rib_bestchange.go -- SID lookup at best-path emission -->
<!-- source: internal/component/bgp/plugins/rib/rib_next_hop.go -- candidateSRv6SIDResolved pre-selection resolvability -->
<!-- source: internal/component/bgp/plugins/rib/rib_srv6_resolvability_config.go -- srv6-sid-resolvability local-policy bypass -->
<!-- source: internal/component/sysrib/sysrib.go -- defense-in-depth SID resolvability guard and FIB emission -->
<!-- source: internal/plugins/fib/kernel/nexthop_linux.go -- Linux SEG6 encap -->
<!-- source: internal/plugins/fib/vpp/srv6.go -- VPP SR steer -->
<!-- source: internal/component/bgp/message/rfc7606.go -- PrefixSID attribute validation -->
<!-- source: internal/component/bgp/reactor/session_validation.go -- EBGP PrefixSID filtering -->
<!-- rfc: standards/rfc/short/rfc8669.md -- BGP Prefix-SID attribute (code 40) -->
<!-- rfc: standards/rfc/short/rfc9252.md -- SRv6 overlay services -->

Ze receives BGP routes carrying SRv6 Prefix-SID attributes (RFC 8669, RFC 9252),
extracts SRv6 SIDs, validates them, and programs Linux or VPP ingress
encapsulation. VPP creates an encapsulation policy before prefix steering,
using a distinct local binding SID (BSID), not the advertised egress Service SID.
Static route configuration and `update text` can advertise an explicit Service
SID. Ze does not allocate egress Service SIDs or install endpoint behaviors.
<!-- source: internal/plugins/fib/vpp/srv6.go -- acquirePolicy, addSRv6Steer -->

| Feature | Description |
|---------|-------------|
| Attribute parsing | PrefixSID (code 40) stored as opaque bytes; SRv6 SID extracted lazily at best-path time |
| L3/L2 Service TLVs | Types 5 (L3 Service) and 6 (L2 Service) per RFC 9252 Section 3.1 |
| SID extraction | First SRv6 SID Information Sub-TLV (type 1) within the first L3 (type 5) and the first L2 (type 6) Service TLV; a later instance of a type is ignored even when the first holds no valid SID |
| Transposition | SID Structure Sub-Sub-TLV reconstructs full SID from NLRI label bits (VPN/EVPN) |
| Path ineligibility | Excludes a path whose Service TLVs leave it no SID valid for its family: no SID, an invalid SID Structure, a transposition wider than the label field, or any transposition on a family without one |
| SID resolvability | Reconstructed SRv6 Service SID must have a resolving route in Loc-RIB before BGP best-path selection (RFC 9252 Sections 5 and 6), with optional per-peer/per-family `srv6-sid-resolvability` local-policy bypass; `sysrib` keeps a FIB-time guard as defense-in-depth |
| EBGP filtering | PrefixSID from EBGP peers discarded unless `accept-srv6-prefix-sid` is set |
| EBGP propagation | PrefixSID removed on every rail that writes an UPDATE unless `propagate-srv6-prefix-sid` is set: the two forward rails, the two origination rails, and the API/readvertise announce rail |
| Validation | Malformed SRv6 Service TLVs trigger treat-as-withdraw (RFC 9252 Section 3.4) |
| Propagation | Label-Index Reserved and Flags are cleared on every transmission on IPv4/IPv6 labeled unicast, including relay; on every other family the Label-Index TLV is unrecognized and leaves octet-equal. Originator SRGB and unknown TLVs remain byte-identical. A next-hop change removes only the SRv6 Service TLVs (types 5 and 6), with the whole attribute leaving if no TLV remains; the SR domain boundary strips it whole |
| Linux FIB | SEG6 lwtunnel encap via netlink |
| VPP FIB | Single-Service-SID encapsulation policy, deterministic local BSID allocated from a configured `routing segment srv6 locator` prefix (fail-closed when unset, ambiguous, or exhausted), and per-prefix/table steering; shared policies are removed after their last reference |

## Configuration

EBGP peers require explicit opt-in, in each direction. IBGP peers accept and
advertise PrefixSID by default.

```ze
bgp {
    router-id 192.0.2.1
    session {
        asn {
            local 65000
        }
    }
    peer pe1 {
        connection {
            local {
                ip 192.0.2.1
            }
            remote {
                ip 192.0.2.2
            }
        }
        session {
            asn {
                remote 65001
            }
            accept-srv6-prefix-sid true
            propagate-srv6-prefix-sid true
        }
    }
}
```

| Option | Location | Default | Description |
|--------|----------|---------|-------------|
| `accept-srv6-prefix-sid` | `bgp/peer/session` | `false` | Accept PrefixSID attribute from this EBGP peer (RFC 8669 Section 4) |
| `propagate-srv6-prefix-sid` | `bgp/peer/session` | `false` | Advertise PrefixSID attribute to this EBGP peer (RFC 8669 Section 8) |

Both leaves say the same thing about one neighbor: it is inside ze's SR domain.
RFC 8669 Section 8 puts the boundary at "a single SR/administrative domain that
may include one or more ASes", so the boundary is not the AS boundary and ze
cannot derive it from the ASN pair. Set both leaves on an EBGP neighbor that is
part of the same SR domain, and leave both unset on every other EBGP neighbor.
Set neither on an IBGP peer: the section governs propagation to other ASes, so
it does not reach a peer in this one.

No additional configuration is needed for IBGP sessions or Linux FIB
programming. A resolvable best-path Service SID selects ingress encapsulation.
VPP requires `interface backend vpp` and a local SRv6 locator prefix under
`routing { segment { srv6 { locator <name> { prefix <ipv6-prefix>; } } } }`, plus
an IPv6 underlay route, encapsulation source, and the relevant tables:

```ze
vpp { enabled true; }
interface { backend vpp; }

routing {
    segment {
        srv6 {
            locator local {
                prefix 2001:db8:96::/64;
            }
        }
    }
}

fib {
    vpp {
        srv6 {
            locator local;
        }
    }
}
```
<!-- source: internal/component/config/segmentrouting/yang/ze-segment-routing-conf.yang -- locator -->
<!-- source: internal/plugins/fib/vpp/yang/ze-fib-vpp-conf.yang -- srv6 -->

When one locator is configured, `fib vpp srv6 locator` is optional and Ze
selects that sole locator automatically. When multiple locators are configured,
set `fib vpp srv6 locator <name>` explicitly. With zero locators, multiple
locators and no selector, or an exhausted locator prefix, `fib-vpp` fails closed
before writing durable state or calling VPP and reports the exact `set ...` fix
under `doctor-fib-vpp-srv6-refused`. `fib vpp table-id` selects the policy and
outer IPv6 lookup table for every route. A main route is steered in that VPP
table, and a route of a network instance in the VPP table of the instance's
number. Ze refuses an SRv6 route whose VPP table does not exist. Changing the
active locator live keeps existing confirmed policies forwarding and warns under
`doctor-fib-vpp-srv6-former-locator` until their routes refresh (migrating
make-before-break onto the new locator) or withdraw.

VPP ownership is durable in daemon state. Restore checks confirmed policy
contents and steering references before mutation; foreign or ambiguous live
resources fail closed rather than being adopted or deleted. Reconnecting to
VPP requests replay, but partial replay is not a complete snapshot and
does not withdraw omitted live routes; a Ze restart against a still-running VPP
reconciles from durable state rather than receiving a reconnect event from the
prior run. See the [VPP guide](../../guides/vpp/index.md)
and [runtime proof contract](../../architecture/testing/interop/index.md#real-vpp-srv6-service-route-proof).
These implementation details are not evidence of an executed forwarding proof.
<!-- source: internal/plugins/fib/vpp/srv6.go -- addSRv6Steer, acquirePolicy, releasePolicy -->
<!-- source: internal/plugins/fib/vpp/srv6_state.go -- restore -->
<!-- source: internal/plugins/fib/vpp/register.go -- runFibVPPPlugin -->

The VPP writer exists only when VPP answers. With no vpp connector, or a GoVPP
channel that will not open, `fib-vpp` programs nothing and logs `no route is
programmed into VPP`, rather than running a no-op backend that reported every
route installed; the Connected and Reconnected events retry, and the replay
then installs every route. Meanwhile `show fib vpp` refuses with the cause
instead of answering an empty list.
<!-- source: internal/plugins/fib/vpp/register.go -- openFibVPPWriter, answerShowFibVPP -->
<!-- source: internal/component/vpp/vpp.go -- runOnce -->

Durable admission is bounded by 4,096 ownership keys across policies, steering,
and temporary IP/SRv6 transition records. New growth is refused before mutation
when it cannot fit; existing-key replay and withdrawal remain available.
Ordinary-route cleanup ownership survives restart as confirmed installation
history, not adoption of matching live routes. VPP cannot expose every hidden
API-source route through its winning-source dump, so external writers must not
replace those owned entries.
<!-- source: internal/plugins/fib/vpp/srv6_fallback.go -- reserveState, checkpointSRv6Fallback, srv6Fallback -->
<!-- source: internal/plugins/fib/vpp/srv6.go -- restoreSRv6 -->
<!-- source: pkg/plugin/rpc/state.go -- StateListMax -->

### SRv6 Service SID resolvability policy (`srv6-sid-resolvability`)

By default Ze enforces RFC 9252 Section 5 (and Section 6 for EVPN) strictly:
every received path carrying a valid SRv6 Service SID must resolve its
reconstructed 128-bit Service SID in the Loc-RIB before competing in BGP
best-path selection. Unresolvable paths stay retained in Adj-RIB-In, appear in
`show rib bgp | hidden` (or `show rib bgp | match srv6-sid-unresolvable`) with `"hidden": true`
and `"hidden-reason": "srv6-sid-unresolvable"`, raise the
`doctor-bgp-srv6-sid-unresolvable` warning in `show doctor`, and automatically
re-enter selection when a covering IPv6 locator route appears.

Per the RFC 9252 Section 5 local-policy clause, operators can bypass BGP
pre-selection Service SID reachability checking at `bgp`, `group`, `peer`, or
`group/peer` scope (globally or per address family):

```ze
bgp {
    router-id 192.0.2.1
    session {
        asn {
            local 65000
        }
    }
    group rr-clients {
        srv6-sid-resolvability {
            ignore true;
            family ipv4/mpls-vpn {
                ignore false;
            }
        }
        peer pe1 {
            connection {
                local {
                    ip 192.0.2.1
                }
                remote {
                    ip 192.0.2.2
                }
            }
            session {
                asn {
                    remote 65001
                }
            }
            srv6-sid-resolvability {
                family ipv4/mpls-vpn {
                    ignore true;
                }
            }
        }
    }
}
```
<!-- source: internal/component/bgp/plugins/rib/yang/ze-rib.yang -- srv6-sid-resolvability-fields -->
<!-- source: internal/component/bgp/plugins/rib/rib_srv6_resolvability_config.go -- parseSRv6ResolvabilityConfig, srv6SIDResolvabilityIgnoredLocked -->

Precedence is strictly most-specific wins: peer family > peer > group family >
group > global `bgp` family > global `bgp` > strict default (`false`). Reload
and rollback re-evaluate retained routes immediately without waiting for a new
BGP UPDATE. Enabling `ignore true` bypasses only the BGP pre-selection Service
SID reachability check (for example on a route reflector or when an alternate
steering mechanism reaches the egress PE): `sysrib` still guards single-SID
SEG6/VPP FIB installation as defense-in-depth, and neither RFC 9252 Section 7
semantic SID validity nor RFC 4271 `NEXT_HOP` resolvability is bypassed.

### Explicit Service SID advertisement

The `bgp-prefix-sid-srv6` route attribute accepts an IPv6 Service SID, an optional
endpoint behavior, and an optional SID structure:

```
bgp-prefix-sid-srv6 ( l3-service 2001:db8:1:2:: 0x13 [64,0,32,0,16,64] )
```

The six structure fields are Locator Block Length, Locator Node Length, Function
Length, Argument Length, Transposition Length, and Transposition Offset, in bits.
The example advertises End.DT4 with 16 function bits supplied separately in the
NLRI label field. Those bits must already be zero in the configured SID; Ze
rejects a conflicting SID rather than discarding its bits. A zero Transposition
Length requires a zero offset, and the structure must fit within 128 bits.

Argument Length must be zero except for End.DT2M (`0x18`), whose Arg.FE2 carries
the egress Ethernet-segment filtering argument. An endpoint behavior unknown to
the encoder can be advertised without arguments. This is explicit signaling,
not local endpoint installation: the configured SID must belong to an endpoint
provisioned outside this ingress FIB path.

### Per-neighbor service export

Use a peer's export chain to control which SRv6 services it receives. Match the
service's Route Target with a `policy { statement }` (using pure-data
`community-match` or inline `extended-community`); denying a route withholds the
whole route, not just its Prefix-SID attribute:

```ze
policy {
    community-match SERVICE-20 {
        entry target:65000:20 {
            type extended;
        }
    }
    statement export-service-20 {
        rule allow-service-20 {
            when { community-match SERVICE-20; }
            action accept;
        }
    }
}

bgp {
    router-id 192.0.2.1
    session {
        asn {
            local 65000
        }
    }
    peer pe1 {
        connection {
            local {
                ip 192.0.2.1
            }
            remote {
                ip 192.0.2.2
            }
        }
        session {
            asn {
                remote 65001
            }
        }
        filter {
            export {
                filters [ export-service-20 ];
                final deny;
            }
        }
    }
}
```
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- filter-policy -->

This peer receives service 20 but not service 10. Other peers can use different
statements or no filter. Unmatched routes fall through to `final deny`, so include
each service the peer should receive. This route-level control is separate from
`propagate-srv6-prefix-sid`, which only controls the attribute at an EBGP SR
domain boundary.

<!-- source: internal/component/bgp/plugins/filter_community_match/match.go -- Route Target matching and implicit deny -->
<!-- source: internal/component/bgp/reactor/session_write.go -- originated UPDATE export gate -->

## Data Flow

```
BGP UPDATE with PrefixSID (attr 40)
  |
  v
Wire parser: stores PrefixSID in OtherAttrs (opaque bytes)
  |
  v
RFC 7606 validator: checks TLV structure, rejects malformed
  |
  v
EBGP filter: discards attr 40 unless accept-srv6-prefix-sid is set
  |
  v
RIB pre-selection admission:
  |  isSRv6Ineligible(fam, entry) excludes SRv6 paths with no SID valid for the family (RFC 9252 S7)
  |  candidateSRv6SIDResolved checks merged Service SID reachability in Loc-RIB / route-metrics (RFC 9252 S5/S6)
  |    unresolvable paths stay in Adj-RIB-In (show rib bgp, show doctor) and re-elect on Loc-RIB / config changes
  |    srv6-sid-resolvability { ignore true; } may bypass reachability per peer or per family
  |
  v
Best-path selection & emission: entrySRv6SID() extracts SID from the winner's OtherAttrs
  |  For VPN/EVPN: applies transposition (label bits -> SID function)
  |
  v
sysrib (defense-in-depth): stores srv6SID on protocolRoute, tracks SID for resolution
  |  Still withholds single-SID FIB emission if SID has no covering route in Loc-RIB
  |  Cascade re-evaluates when SID reachability changes
  |
  v
FIB backend:
  Linux: netlink.SEG6Encap{Mode: encap, Segments: [SID]}
  VPP:   sr.SrPolicyAdd{BsidAddr: local BSID, segment list: [SID]}
         sr.SrSteeringAddDel{BsidAddr: local BSID, TrafficType: IPv4/IPv6}
```

The egress side is a separate decision, taken once per destination peer:

```
Route selected for a destination peer
  |
  v
prefixSIDAllowedTo(isIBGP, propagate-srv6-prefix-sid)
  |  true  -> attr 40 is retained, with Label-Index transmit fields cleared
  |  false -> attr 40 is removed for this peer alone
  v
Forward rails:     applyFactsPrefixSID records an attribute suppression
Origination rails: the configured PrefixSID and any raw attribute 40 are dropped
```

The final session writers clear the Label-Index Reserved octet and both Flags
octets in their private outgoing buffer after export policy (RFC 8669 Section
3.1), on IPv4/IPv6 labeled unicast only. RFC 8669 Section 3.1 defines the TLV
for those families alone ("It MUST be ignored when received for other BGP
AFI/SAFI combinations"), so elsewhere it is an unknown TLV and is propagated
unmodified (Section 6). The family is read (`attribute.PrefixSIDRouteFamily`)
only once a TLV that needs clearing is met; an unreadable family leaves the
body unmodified. This applies to forwarded routes as well as originated routes, without an
extra buffer or a change to the borrowed received UPDATE. The Section 3.2
unchanged-propagation rule applies specifically to Originator SRGB: its bytes
are never normalized on relay.
<!-- source: internal/component/bgp/reactor/session_prefix_sid.go -- clearLabelIndexTLVs -->

Forwarding compares the received next-hop entity with the effective address
after export policy, configured rewriting and Link-Local scope normalization.
An explicit third-party A-to-A rewrite keeps the Service TLVs, including their
Reserved octets and unknown nested fields. A policy-only A-to-B rewrite removes
them even with next-hop `auto` or `unchanged`, including raw-policy export and
the route-server export fallback. Only the route's actual legacy or MP field
participates: unused companion rewrite operations do not imply a change.
IPv4-mapped and native IPv4 forms identify the same address, as do a Global
address with or without its optional Link-Local half. For the VPN exception
whose Global is unspecified, the Link-Local is the entity.
RFC 9252 service carriers use MP_REACH. In a mixed UPDATE its MP next hop governs
the Service TLVs; a legacy sibling's independent NEXT_HOP cannot change that
decision. Legacy-only input retains the same propagation safeguard, without
implying support for originating SRv6 services on a legacy carrier.
When a raw export result has an empty or undecodable MP next-hop field and a
configured rewrite repairs it before admission, the repaired address still
governs this comparison. The MP carrier did not disappear with its intermediate
address, and policy is not run again.
<!-- source: internal/component/bgp/reactor/forward_prefix_sid.go -- applyEgressPrefixSIDNextHop -->

<!-- source: internal/component/bgp/reactor/forward_prefix_sid.go -- prefixSIDAllowedTo -->

### The API and readvertise announce rail

The fifth rail asks the same question at the same site.
`buildBatchAnnounceUpdate` (`internal/component/bgp/reactor/reactor_api_batch.go`)
copies the caller's attribute block verbatim, so "say nothing" would emit
attribute 40; it drops the code when `prefixSIDAllowedTo` answers no, beside the
RFC 4271 Section 5.1.5 LOCAL_PREF drop. The destination's leaf joins
`announceBuildKey`, so two peers of one update group that answer differently no
longer share a built UPDATE. The rail carries an API announce, a grouped
announce, and the RFC 9494 stale readvertise (`sendStaleReadvertise`), which
replays a stored received block.

<!-- source: internal/component/bgp/reactor/reactor_api_batch.go -- buildBatchAnnounceUpdate -->


## Transposition (VPN/EVPN)

For SAFI 128 (VPN) and SAFI 70 (EVPN), RFC 9252 Section 3.2.1 specifies that
part of the SRv6 SID function bits are encoded in the MPLS label field of the
NLRI instead of in the SID Information Sub-TLV. Ze reconstructs the full SID:

1. Extract partial SID from SID Information Sub-TLV
2. Read transposition parameters from SID Structure Sub-Sub-TLV (offset, length)
3. Read label from NLRI (stored as side-data in PeerRIB)
4. OR label bits into SID at the specified bit offset

When Transposition Length is 0, no reconstruction is needed (the full SID is
in the Sub-TLV). This is the common case for IPv6 unicast, and the only one
valid there: RFC 9252 Section 7 requires the offset and length to be 0 on a
family the Transposition Scheme does not apply to, so a non-zero length on
IPv6 unicast or labeled unicast leaves the path with no valid SID.

A SID Structure that fails a Section 3.2.1 condition makes the SID invalid,
and nothing is installed from it: a length other than 6, LBL+LNL+FL+AL above
128 or below Transposition Offset + Transposition Length (erratum 7817), a
Transposition Length of 0 with a non-zero offset, or a non-zero Argument
Length (ze knows no Endpoint Behavior, so it ignores every SID with
arguments). The family-free checks are in `parseSIDStructure`; the label
width bound, 20 bits on VPN and 24 on EVPN, is `nlrisplit.TranspositionLabelWidth`.

## FIB Backends

### Linux Kernel

Routes with SRv6 SID are installed with SEG6 lightweight tunnel encapsulation:

```
ip route add <prefix> via <nexthop> encap seg6 mode encap segs <SID>
```

Implemented with `netlink.SEG6Encap` in `buildRichRoute` and `buildSEG6Encap`. A
valid SRv6 Service SID selects IPv6 encapsulation even when the NLRI carries
labels. Those fields can contain transposed SID bits and are not MPLS forwarding
labels.
<!-- source: internal/plugins/fib/kernel/nexthop_linux.go -- buildRichRoute, buildSEG6Encap -->

The kernel needs `CONFIG_IPV6_SEG6_LWTUNNEL`. Ze's runtime kernel builds it in
and carries `deploy/kernel/runtime/patches/0014-seg6-forward-ttl.patch`
(`CONFIG_IPV6_SEG6_FORWARD_TTL=y`) and
`deploy/kernel/runtime/patches/0015-seg6-forward-df-clear-frag.patch`
(`CONFIG_IPV6_SEG6_FORWARD_FRAG=y`), and `deploy/kernel/runtime/runtime.require` pins
all three. On Ze's kernel, forwarded packets traverse `ip_forward` or
`ip6_forward` before encapsulation: the inner IPv4 TTL or IPv6 Hop Limit
decrements once (RFC 8986 Section 5.1 H.Encaps S05), expiry at 1 returns ICMP
Time Exceeded, and forwarded DF-clear IPv4 packets exceeding the egress MTU
minus seg6 headroom are fragmented at the inner IPv4 layer before encapsulation
so every emitted outer IPv6+SRH packet fits within the egress MTU.

On a stock kernel with seg6 but without patch 0014, forwarded packets leave with
their inner TTL or Hop Limit unchanged (`LL-SEG6-HEADEND-NO-TTL-DECREMENT` in
`docs/architecture/linux-limitations.md`), and without patch 0015 oversized
DF-clear IPv4 packets are dropped after encapsulation
(`LL-SEG6-HEADEND-NO-DF-CLEAR-FRAG`). `ze doctor` reports those gaps as
warnings under `doctor-srv6-forward-ttl-not-decremented` and
`doctor-srv6-forward-frag-unavailable`, and reports missing
`CONFIG_IPV6_SEG6_LWTUNNEL` under `doctor-srv6-encap-unavailable`. On a kernel
without `CONFIG_IPV6_SEG6_LWTUNNEL`, an install fails with an error naming the
prefix, the missing option, and `ze doctor`.
<!-- source: deploy/kernel/runtime/runtime.config -- CONFIG_IPV6_SEG6_LWTUNNEL, CONFIG_IPV6_SEG6_FORWARD_TTL, CONFIG_IPV6_SEG6_FORWARD_FRAG -->
<!-- source: deploy/kernel/runtime/runtime.require -- CONFIG_IPV6_SEG6_LWTUNNEL, CONFIG_IPV6_SEG6_FORWARD_TTL, CONFIG_IPV6_SEG6_FORWARD_FRAG -->
<!-- source: deploy/kernel/runtime/patches/0014-seg6-forward-ttl.patch -- seg6_build_state, CONFIG_IPV6_SEG6_FORWARD_TTL -->
<!-- source: deploy/kernel/runtime/patches/0015-seg6-forward-df-clear-frag.patch -- seg6_output_core, seg6_output_ipv4_fragment, CONFIG_IPV6_SEG6_FORWARD_FRAG -->
<!-- source: internal/plugins/fib/kernel/nexthop_linux.go -- addRichRoute, replaceRichRoute, wrapSEG6InstallError -->
<!-- source: internal/plugins/fib/kernel/kernelcap_linux.go -- srv6EncapCapability, srv6ForwardTTLCapability, srv6ForwardFragCapability -->
<!-- source: internal/plugins/fib/kernel/register_doctor_codes.go -- doctorDiagnosticCodes -->

### VPP

Routes with an SRv6 SID use VPP's SR policies. Ze creates one encapsulation
policy for each service SID, under a deterministic local binding SID (BSID)
allocated sequentially from the active configured
`routing segment srv6 locator` prefix starting at host offset `1` (reserving
host offset `0` and skipping the remote Service SID, owned policies, and live
VPP policies). It then steers each prefix to that BSID. The BSID is never the
service SID, and Ze never falls back to a random address when no locator is
configured, when multiple locators are ambiguous, or when the prefix is
exhausted (refusing under `doctor-fib-vpp-srv6-refused` instead):

```
sr_policy_add bsid=<local BSID> segments=[<SID>] encap
sr_steering_add_del bsid=<local BSID> prefix=<prefix> traffic_type=IPv4|IPv6
```
<!-- source: internal/plugins/fib/vpp/srv6.go -- resolveActiveLocator, allocateBSID, acquirePolicy, steer -->
<!-- source: internal/plugins/fib/vpp/doctor_srv6.go -- srv6RefusalFix, srv6FormerLocatorFindings, codeSRv6Refused, codeSRv6FormerLocator -->

Implemented via GoVPP `sr.SrPolicyAdd` and `sr.SrSteeringAddDel`. Requires `go.fd.io/govpp/binapi/sr`
(vendored). SRv6 steering takes precedence over both MPLS and plain routes in
the VPP dispatch logic.

## RFC Compliance

### RFC 8669 (Prefix-SID Attribute)

| Requirement | Section | Status |
|-------------|---------|--------|
| Attribute code 40, optional transitive | 3 | Implemented |
| TLV format: 1B type + 2B length | 3 | Implemented |
| Unknown TLVs preserved on propagation | 3 | Implemented (opaque forwarding) |
| EBGP: discard unless configured to accept | 4 | Implemented (`accept-srv6-prefix-sid`) |
| Propagation to other ASes explicitly configured | 8 | Implemented (`propagate-srv6-prefix-sid`): every rail that writes an UPDATE asks |
| Malformed attribute: attribute-discard | 6 | Implemented: on IPv4/IPv6 labeled unicast a Label-Index TLV of a length other than 7, an Originator SRGB TLV of a length other than 2 + 6N (N >= 1), a TLV overrunning the attribute and trailing octets discard attribute 40; an empty attribute is discarded on every family. Off labeled unicast types 1 and 3 are unrecognized and kept whatever their length (`attribute.ClassifyPrefixSID`) |
| Invalid attribute (no Label-Index on labeled unicast) | 4.1, 6 | Implemented: attribute-discard on IPv4/IPv6 labeled unicast; kept on other families |
| Repeated single-occurrence TLV: all but the first discarded | 6 | Implemented: Label-Index, SRv6 L3 and L2 Service TLVs, at ingest, so neither the RIB nor any relay sees the repeat |

### RFC 9252 (SRv6 Overlay Services)

| Requirement | Section | Status |
|-------------|---------|--------|
| L3 Service TLV (type 5) | 3.1 | Implemented |
| L2 Service TLV (type 6) | 3.1 | Implemented |
| SID Information Sub-TLV (type 1) | 3.2 | Implemented |
| First SID Sub-TLV preferred | 3.2 SHOULD | Implemented |
| SID Structure Sub-Sub-TLV | 3.2.1 | Implemented |
| Transposition reconstruction | 3.2.1 | Implemented (VPN/EVPN) |
| LBL+LNL+FL+AL <= 128 validation | 3.2.1 | Implemented: a SID Structure that fails the sum (errata 7817), is not 6 octets, carries a zero length with a non-zero offset, or carries a non-zero AL makes the SID invalid |
| Second L3 or L2 Service TLV ignored | 7 | Implemented: only the first instance of each type is read, whatever it holds |
| NH unchanged: preserve TLVs | 2 | Implemented: effective address identity, including explicit A-to-A; Reserved and unknown nested bytes are retained |
| NH changed: SRv6 Service TLVs removed, other TLVs kept | 2 | Implemented removal after policy and configured rewrites, including policy-only changes under `auto` or `unchanged`. Local SID allocation/rebuilding remains unimplemented |
| Malformed Service TLV: treat-as-withdraw | 7 | Implemented: on every family, including a Service TLV whose length overruns the attribute and stray octets inside a SID Information Sub-TLV; off labeled unicast a framing error met after a Service TLV is that TLV's length disagreeing with the attribute, so treat-as-withdraw too |
| Path ineligibility (no valid SID) | 7 | Implemented: `candidateAdmitted` excludes a path whose only SID is invalid, or whose transposition is wider than its family's label field; an unreadable attribute set is excluded too, logged once |
| SID resolvability before best-path selection | 5, 6 | Implemented: `candidateSRv6SIDResolved` verifies merged Service SID reachability via `nextHopResolved` (`igpcost` / forked `route-metrics`) before Phase 2 ranking across unicast, VPN, and EVPN, with optional `srv6-sid-resolvability` local-policy bypass, `show rib bgp` (`srv6-sid-unresolvable`), `show doctor` (`doctor-bgp-srv6-sid-unresolvable`), and `sysrib` defense-in-depth |

<!-- source: internal/component/bgp/plugins/rib/rib_bestchange.go -- isSRv6Ineligible, srv6SIDFromResult -->
<!-- source: internal/component/bgp/plugins/rib/rib_next_hop.go -- candidateSRv6SIDResolved -->
<!-- source: internal/component/bgp/plugins/rib/pool/srv6sid.go -- ExtractSRv6SIDFull, ExtractSRv6SIDForFamily, parseSIDStructure -->
<!-- source: internal/core/bgp/nlri/nlrisplit/transposition.go -- TranspositionLabelWidth -->

## Limitations

- **A Service SID is always looked up in the main table.** RFC 9252 Section 5
  leaves the choice to local policy when several tables reach the SID. Ze's
  policy is fixed: the system RIB looks up every
  Service SID in the main table, for a route of any table. On Linux, the kernel
  then picks the table of the encapsulated packet from its routing rules. A rule
  that matches the packet's mark, such as one of a `policy route`, can send it
  through a table other than main.
- **No installation without a route to the SID, even under `ignore true`.** When an
  operator configures `srv6-sid-resolvability { ignore true; }` without an
  underlay route covering the Service SID, BGP selects and propagates the route
  while `sysrib` continues withholding single-SID SEG6/VPP FIB installation
  until SR Policy steering exists.

- **No local SID allocation or endpoint installation.** Ze can advertise an
  explicitly configured SID but does not provision its egress behavior. When
  re-advertising with a changed next-hop, the SRv6 Service TLVs are removed
  rather than rebuilt with a local SID; the rest of the PrefixSID is kept.
- **No SRv6 capability negotiation.** PrefixSID is optional-transitive, so it
  propagates without negotiation. Ze does not signal SRv6 support via capabilities.
- **No SRv6 policy.** Ze programs single-SID encapsulation. SRv6 segment lists
  (multi-hop SR paths) are not supported.
