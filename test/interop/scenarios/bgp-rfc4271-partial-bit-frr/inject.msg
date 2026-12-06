# Raw BGP injector for RFC 4271 Section 5 Partial bit preservation across eBGP re-encoding.
#
# RFC 4271 Section 5: "If a path with a recognized, transitive optional attribute
# is accepted and passed along to other BGP peers and the Partial bit in the
# Attribute Flags octet is set to 1 by some previous AS, it MUST NOT be set back
# to 0 by the current AS."
#
# Readiness barrier: FRR originates 10.20.0.0/24; receiving it here proves both
# FRR <-> speaker2 <-> Ze and Ze <-> injector are Established and forwarding via bgp-rib.
# Then this injector sends two routes:
#   1. 203.0.113.0/24 with COMMUNITIES 65001:100 flagged 0xE0 (Partial=1)
#   2. 198.51.100.0/24 with COMMUNITIES 65001:200 flagged 0xC0 (Partial=0, control)
# Ze re-encodes both (prepending AS 65001 and rewriting NEXT_HOP to 172.30.0.2).
# speaker2 captures Ze's exact transmitted wire bytes; FRR installs both routes.
option=tcp_connections:value=1
# Bind all interfaces: the default is loopback only, which Ze cannot dial from another container.
option=bind:value=0.0.0.0
option=timeout:value=180s
# Keep the source session alive until lab teardown.
option=linger:value=true

# Readiness barrier: wait for FRR's 10.20.0.0/24 relayed through Ze.
expect=bgp:conn=1:seq=1:announced=180A1400

# Partial=1 route: 203.0.113.0/24, ORIGIN IGP (40010100), AS_PATH [65004] (40020602010000FDEC),
# NEXT_HOP 172.30.0.9 (400304AC1E0009), COMMUNITIES 65001:100 with Partial=1 (E00804FDE90064).
action=send:conn=1:seq=2:hex=FFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFF0036020000001B4001010040020602010000FDEC400304AC1E0009E00804FDE9006418CB0071

# Complete control route: 198.51.100.0/24, ORIGIN IGP, AS_PATH [65004], NEXT_HOP 172.30.0.9,
# COMMUNITIES 65001:200 with Partial=0 (C00804FDE900C8).
action=send:conn=1:seq=3:hex=FFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFF0036020000001B4001010040020602010000FDEC400304AC1E0009C00804FDE900C818C63364

# End-of-RIB for IPv4 unicast.
action=send:conn=1:seq=4:hex=FFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFF00170200000000
