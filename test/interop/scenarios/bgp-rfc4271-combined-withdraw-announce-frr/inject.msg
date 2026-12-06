# Raw BGP injector for RFC 4271 Section 4.3 combined withdraw+announce same-prefix relay.
#
# RFC 4271 Section 4.3: "A BGP speaker SHOULD treat an UPDATE message of this
# form as though the WITHDRAWN ROUTES do not contain the address prefix."
# RFC 7606 Section 5.1: an emitted UPDATE MUST NOT carry both withdrawn routes
# and NLRI.
#
# Phase 1: pre-announce replay control 10.0.0.0/24 and seed 203.0.113.0/24 with
# initial community 65004:100 (originator AS, not route-server AS 65001 control),
# then End-of-RIB. The checker observes 203.0.113.0/24 installed at FRR with
# 65004:100 before releasing Phase 2 via 192.0.2.0/24.
#
# Phase 2: send ONE UPDATE that withdraws 203.0.113.0/24 AND announces 203.0.113.0/24
# with updated community 65004:200, followed by completion fence 198.51.101.0/24.
# speaker2 proves ZERO withdrawal frame was emitted for 203.0.113.0/24 and the
# updated announcement arrived cleanly; FRR keeps 203.0.113.0/24 installed with 65004:200.
option=tcp_connections:value=1
# Bind all interfaces: the default is loopback only, which Ze cannot dial from another container.
option=bind:value=0.0.0.0
option=timeout:value=180s
# Keep this source session alive until lab teardown.
option=linger:value=true

# Phase 1: replay control 10.0.0.0/24, initial seed 203.0.113.0/24 (65004:100), then EoR.
action=send:conn=1:seq=1:hex=FFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFF002F02000000144001010040020602010000FDEC400304AC1E0009180A0000
action=send:conn=1:seq=2:hex=FFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFF0036020000001B4001010040020602010000FDEC400304AC1E0009C00804FDEC006418CB0071
action=send:conn=1:seq=3:hex=FFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFF00170200000000

# Explicit release barrier: checker sends 192.0.2.0/24 to this injector only after
# observing 203.0.113.0/24 installed at FRR with initial community 65004:100.
expect=bgp:conn=1:seq=4:announced=18C00002

# Phase 2: ONE UPDATE withdrawing 203.0.113.0/24 AND announcing 203.0.113.0/24 with 65004:200,
# followed by completion fence 198.51.101.0/24.
action=send:conn=1:seq=5:hex=FFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFF003A02000418CB0071001B4001010040020602010000FDEC400304AC1E0009C00804FDEC00C818CB0071
action=send:conn=1:seq=6:hex=FFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFF002F02000000144001010040020602010000FDEC400304AC1E000918C63365
