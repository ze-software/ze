Protocol lab

# L2TP PPP/NCP Interop

Ze as an LNS against a real `xl2tpd`/`pppd` LAC, with FRR checking that a subscriber route makes it all the way into BGP.

`Daemon`

A peer-isolated Docker lab runs Ze as an LNS, a real `xl2tpd`/`pppd` LAC, and FRR as a BGP peer in separate privileged containers on an isolated bridge network. It tests the complete path from L2TP control tunnel through PPP LCP/IPCP, kernel `pppN` interface creation, dataplane connectivity, and BGP route redistribution from a live PPP session.

20 scenarios. One tests the PPP/IPv4 dataplane end to end and verifies the cleanup. Another tests BGP redistribution of a subscriber /32: advertised to FRR when the session comes up, withdrawn on teardown. The others include Ze as the LAC that dials an `xl2tpd` LNS, RADIUS accounting, LCP renegotiation, MRU limits, and many sessions from `kl2tpd` LACs.

- **What this lab tests:** Full L2TP control tunnel, PPP LCP/IPCP negotiation, kernel pppN creation, BGP redistribution
- **Peer:** Real xl2tpd/pppd, or kl2tpd for many sessions, optionally FRR as BGP peer
- **Requires:** Docker and a host kernel with PPPoL2TP support (Docker Desktop on macOS typically lacks this -- use the QEMU path instead)
- **Source:** [docs/labs/l2tp-interop.md](https://github.com/ze-software/ze/blob/main/docs/labs/l2tp-interop.md)

```
# Docker lab, all scenarios
$ ./le test deployment docker-l2tp-ppp

# single scenario, verbose
$ ZE_L2TP_INTEROP_SCENARIO=01-ppp-ipv4 ./le test deployment docker-l2tp-ppp

# QEMU path instead of Docker (needs tmp/kernel/vmlinuz)
$ ./le test deployment gokrazy-l2tp-ppp
```

`Prerequisites`

Docker for the primary path. The QEMU path uses the runtime kernel built by `ze appliance kernel --target runtime --arch arm64` and works where Docker Desktop's VM lacks the PPPoL2TP kernel module.

- [test/interop-l2tp/ lab source](https://github.com/ze-software/ze/tree/main/test/interop-l2tp)
