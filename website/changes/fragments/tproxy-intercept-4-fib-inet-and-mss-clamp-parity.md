---
spec: tproxy-intercept-4-fib-inet-and-mss-clamp-parity
topic: Firewall
feature: firewall
---

## Before

`when { destination-local; }` was refused in `family inet` tables (forcing operators to duplicate rules across separate `ip` and `ip6` tables) and lacked a `ze:backend "kernel"` annotation. General kernel FIB route-type matching (`fib saddr/daddr type`) did not exist. `when { tcp-flags ... }` accepted only unmasked flag lists (neither `<flags>/<mask>` nor `none/<mask>`), and firewall text formatting dropped TCP flag masks. Appliance runtime kernels did not pin `CONFIG_NFT_FIB_INET`.

## After

Operators on the Linux `kernel` firewall backend can now use `when { destination-local; }` directly in dual-stack `family inet` tables as well as `ip` and `ip6`, and can match kernel FIB route types on either address with `when { fib { lookup source-address|destination-address; type [ local unicast broadcast multicast anycast blackhole unreachable prohibit ]; invert true|false; } }`. Both `destination-local` and `fib` carry `ze:backend "kernel"` and are refused under `firewall backend vpp` and in non-IP table families (`arp`, `bridge`, `netdev`). Under exact-or-reject, `local`, `unicast`, `broadcast`, `multicast`, and `anycast` work across `ip`, `ip6`, and `inet`, while `blackhole`, `unreachable`, and `prohibit` are accepted on IPv6 (`family ip6` tables and IPv6-only `family inet` terms, with IPv6 `unreachable` also matching unrouted addresses) and refused at verify/commit on IPv4-capable terms because Linux IPv4 `nft_fib` (`inet_dev_addr_type`) queries only `RT_TABLE_LOCAL` and never reports those three types. `ze doctor` enrols `firewall-fib-inet` (`CONFIG_NFT_FIB_INET`, codes `doctor-firewall-fib-inet-unavailable` and `doctor-firewall-fib-inet-unknown`), and appliance runtime kernels pin `CONFIG_NFT_FIB_IPV4`, `CONFIG_NFT_FIB_IPV6`, and `CONFIG_NFT_FIB_INET`.

`when { tcp-flags ... }` now accepts `<flags>`, `<flags>/<mask>` (such as `syn/syn,rst`), and `none/<mask>` (such as `none/syn,rst`) across both `kernel` and `vpp` backends (`leaf tcp-flags` stays backend-agnostic), validates masks at verify time, and renders masked flags accurately in CLI and web views, pairing cleanly with dual-stack `family inet` `tcp-mss-clamp-to-pmtu` and `tcp-mss-set`.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
