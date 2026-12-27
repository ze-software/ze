# Raw BGP injector for the RFC 9234 Section 5 Internet-facing OTC boundary
# scenario (bgp-role-otc-private-boundary-frr-forked).
#
# It sends Ze (AS 64497, public) two IPv4 unicast routes from AS 64512 (RFC 6996
# Private Use, no role configured on Ze's side so both enter Ze's RIB):
#
#   P1: 10.10.1.0/24 carrying OTC = 64512 (0x0000FC00, Private Use).
#       Ze MUST withhold P1 on its public-to-public eBGP session to FRR
#       (AS 64498, Customer) and count ze_role_route_suppressions_total{reason="private-otc"}.
#
#   P2: 10.10.2.0/24 carrying NO OTC (control prefix).
#       Ze MUST relay P2 to FRR stamped with OTC = 64497 (Ze's public ASN).
#
# P1 is sent before P2 on one TCP connection, so P2 arriving at FRR proves Ze
# already received and judged P1. ASN is pinned via inject-args (--asn 64512);
# NEXT_HOP is 172.30.0.9 (this container, host 9 on the lab /24).
option=tcp_connections:value=1
option=bind:value=0.0.0.0
option=timeout:value=180s
# Hold the session open while the checker observes FRR across the 30-second
# absence window and reads Ze's RIB and metrics. Closing the session would make
# Ze withdraw P1 and P2 for the wrong reason.
option=linger:value=true

# BARRIER -- FRR is established and the forward rail carries traffic.
# 10.20.0.0/24 (180A1400) is FRR's readiness prefix, relayed here by Ze.
expect=bgp:conn=1:seq=1:contains=180A1400

# (1) P1: 10.10.1.0/24 with ORIGIN=IGP, AS_PATH=[64512], NEXT_HOP=172.30.0.9,
#     OTC=64512 (flags=0xC0, type=35=0x23, len=4, value=0x0000FC00).
action=send:conn=1:seq=2:hex=FFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFF0036020000001B4001010040020602010000FC00400304AC1E0009C023040000FC00180A0A01
# (2) P2: 10.10.2.0/24 with ORIGIN=IGP, AS_PATH=[64512], NEXT_HOP=172.30.0.9,
#     no OTC (control route).
action=send:conn=1:seq=3:hex=FFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFF002F02000000144001010040020602010000FC00400304AC1E0009180A0A02
# (3) End-of-RIB for IPv4 unicast.
action=send:conn=1:seq=4:hex=FFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFF00170200000000
