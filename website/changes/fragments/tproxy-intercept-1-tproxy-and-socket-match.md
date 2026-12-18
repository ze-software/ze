---
spec: tproxy-intercept-1-tproxy-and-socket-match
topic: Firewall
feature: firewall
---

## Before

Ze's firewall could not match packets belonging to an existing local `IP_TRANSPARENT` socket or hand matched TCP/UDP packets to a local transparent proxy without rewriting IP and transport headers (`redirect` performs destination NAT and replaces the original destination).

## After

Operators on the Linux `kernel` firewall backend can match established transparent sockets with `when { socket-transparent; }` and transparently intercept TCP or UDP packets on `prerouting` `type filter` chains with `then { tproxy { to-port <port>; to-address <ip>; } }` (where `to-address` is optional). Commit-time verification enforces prerouting filter placement for `tproxy`, Linux `nft_socket_validate` hook placement (`prerouting`, `input`, and `output` only, including regular chains reached via `jump` or `goto`) for `socket-transparent`, explicit `tcp`/`udp` protocol matching, NAT-action exclusivity, and address-family rules while refusing both leaves under `backend vpp`. Lowering emits `meta l4proto` ahead of family guards to preserve the IPsec ESP fast path and places `tproxy` before packet marking so missing listeners (`NFT_BREAK`) never mark packets. `show firewall`, `show firewall trace`, and the web firewall workbench render both primitives, `ze doctor` checks `CONFIG_NFT_TPROXY` and `CONFIG_NFT_SOCKET`, and appliance runtime kernels pin all six TPROXY and socket netfilter symbols.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
