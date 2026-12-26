---
spec: vpp-nat44-pool-ownership
topic: VPP
feature: vpp-firewall-backend
pages: docs/guide/firewall.md, docs/guide/vpp.md, docs/guide/dataplane-features.md, docs/architecture/testing/interop.md
compare: none: grep -ril "masquerade\|nat44" docs/comparison.md website/compare/bgp.md website/compare/nos.md found no VPP NAT claim (the first release excludes VPP)
checked: website/labs/index.html, website/labs/vpp-dataplane/index.html
---

## Before

With `firewall backend vpp` (paired with `interface backend vpp`), no accepted NAT configuration translated traffic on VPP:

- `masquerade` marked every VPP interface as an output interface while leaving the NAT44 pool empty, dropping every new outbound connection.
- `snat` added pool addresses and marked every interface as inside with no outside interface, translating nothing, and failed on a second unchanged commit with `VALUE_EXIST` while never removing departed pool addresses.
- `dnat` created mappings with external address `0.0.0.0`, ignored `destination-address` and `source-address`, and never matched real traffic.
- Interface matches (`output-interface`, `input-interface`) were refused in NAT terms, partial apply failures left orphaned NAT state behind, and Ze could not tell its own NAT44 pool addresses or interface bindings from foreign VPP configuration.

## After

With `firewall backend vpp`, operators can write the same single-outside-interface IPv4 NAT44-ED configuration they use on Linux (`masquerade` or `snat` in `family ip`, `hook postrouting`, `policy accept` with one exact `output-interface`, plus any number of non-duplicate `dnat` terms in `hook prerouting` on that same `input-interface` with one `/32` `destination-address`, `protocol tcp` or `udp`, and one `destination-port`), and traffic translates in both directions on VPP v26.06:

- Every unsupported NAT form, second source NAT action, multi-address `masquerade` interface, bond/bridge conflict or deletion of the referenced outside interface, and conflicting filter chain beside NAT is refused at commit and `ze config validate` with the reason and fix.
- Ze marks its NAT44 state inside VPP (`ze-nat/outside` and `ze-nat/pool` records plus `ze/<table>/<chain>/<term>` DNAT tags), so unchanged recommits write nothing and keep open sessions alive, shrinking or removing NAT cleans up only Ze-owned state, foreign VPP NAT state refuses the apply before any write with the exact `vppctl` removal command, and partial write failures roll back cleanly.
- Orderly shutdown removes Ze NAT under the default `flush-on-shutdown`, while `flush-on-shutdown false` and crashes preserve active translations and adopt them on restart; VPP restarts, late outside interfaces, recreated outside tunnels, and moved `masquerade` addresses reapply automatically, reporting `doctor-firewall-vpp-nat-pending` or `doctor-firewall-vpp-nat-reapply` (with 30-second retries) when needed.
- VPP NAT44-ED drops arriving unicast packets with TTL 1 (including directly connected eBGP peers unless configured with `ebgp-multihop 2` / `multihop 2`) and remains post-release (not supported in the first release).

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
