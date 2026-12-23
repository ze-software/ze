# Raw BGP injector of the control routes: labeled unicast with an ordinary label.
#
# FRR gives every prefix it originates label 3, so the ordinary label comes from
# here. The checker reads Ze's kernel once for both, and the encapsulation of
# these routes shows that a missing one on FRR's routes is measured.
#
# ASN is pinned via inject-args (--asn 65004). The OPEN offers Multiprotocol for
# ipv4/mpls-label and ipv6/mpls-label (AFI 1 and 2, SAFI 4, RFC 8277).
option=tcp_connections:value=1
# Bind all interfaces: the default is loopback only, which Ze cannot dial from
# another container.
option=bind:value=0.0.0.0
option=timeout:value=400s
option=open:value=add-capability:code=1:hex=00010004
option=open:value=add-capability:code=1:hex=00020004
# Hold the session open after the last directive, or Ze would withdraw the
# routes before the checker reads them.
option=linger:value=true

expect=bgp:conn=1:seq=1:hex=FFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFF001304

# 10.204.0.0/24 with label 100, next hop 172.30.0.9, this container.
#   0037 02 0000 0020   length 55, UPDATE, no withdrawal, 32 octets of attributes
#   40 01 01 00         ORIGIN IGP
#   40 02 06 02 01 0000FDEC   AS_PATH, one AS_SEQUENCE [65004], four-octet
#   80 0E 10            MP_REACH_NLRI, 16 octets
#      0001 04          AFI 1, SAFI 4
#      04 AC1E0009      next hop 172.30.0.9 (the lab rewrites it to its network)
#      00               reserved
#      30 000641 0ACC00   Length 48, label 100 with S set, 10.204.0.0/24
action=send:conn=1:seq=2:hex=FFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFF003702000000204001010040020602010000FDEC800E1000010404AC1E000900300006410ACC00

# 2001:db8:204::/48 with label 300, next hop 2001:db8:9::9, which ze.conf reaches
# over eth0.
#   0046 02 0000 002F   length 70, UPDATE, no withdrawal, 47 octets of attributes
#   80 0E 1F            MP_REACH_NLRI, 31 octets
#      0002 04          AFI 2, SAFI 4
#      10 20010DB8000900000000000000000009   next hop 2001:db8:9::9
#      00               reserved
#      48 0012C1 20010DB80204   Length 72, label 300 with S set, the prefix
action=send:conn=1:seq=3:hex=FFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFF0046020000002F4001010040020602010000FDEC800E1F0002041020010DB800090000000000000000000900480012C120010DB80204
