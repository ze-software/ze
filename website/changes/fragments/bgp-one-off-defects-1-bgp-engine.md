---
spec: bgp-one-off-defects-1-bgp-engine
topic: BGP
found-by: review
---

## Before

Several BGP engine paths mis-encoded messages, dropped diagnostics, or behaved inconsistently across peers and reloads:

- A BGP peer configured without an explicit `family` block advertised every compiled-in decode plugin family (such as FlowSpec, BGP-LS, and MUP) instead of scoping automatic plugin families to plugins attached to that peer and falling back to RFC 4271 implicit `ipv4/unicast`.
- Configuring capabilities that pushed an OPEN message past RFC 8654's 4096-octet limit serialized and sent the oversized OPEN anyway, causing peers to tear down the session with NOTIFICATION 1/2 instead of refusing the configuration or isolating the peer at startup.
- Relayed UPDATE messages that carried the same prefix in both withdrawn routes and NLRI could emit a withdrawal frame before the announcement across both same-context and cross-context forwarding paths; optional transitive attributes arriving with the Partial bit set (`0xE0`) could lose that flag on re-encoding or be dropped when rendering text events and evaluating FlowSpec redirect-to-next-hop batches.
- Relayed IPv6 routes with a link-local next hop could retain the link-local address when the receiving interface did not share a common subnet with the destination peer; `ze bgp decode` in human mode displayed only seven path attributes and silently omitted all others (including unknown attribute codes).
- Unsplit multiprotocol NLRIs were silently omitted from native text-mode plugin events instead of emitting an explicit error section; `ParseSingleExtCommunity` accepted only 2-octet-AS Direct-Type `mup` extended communities rather than all six Direct and Interwork administrator forms.
- Under buffer-pool pressure, idle 64K extended-message read buffers did not yield memory budget to 4K standard read buffers, and peer-up replay failed instead of waiting and retrying when the read-buffer pool was temporarily empty.
- Inbound connections or reconnects could race against reactor shutdown; per-peer listeners could swallow dynamic-group inbound connections; peer and group name collisions or `create bgp peer` collisions against operator-configured peers could overwrite existing definitions; API-added peers could omit `Name` from parsed settings; `op-queue-full` warnings stayed stuck after queue drain or peer cleanup; `lowerReplayFence` could stall if its owner exited; recovered forward-batch panics left the affected peer session up; static-route send failures logged at `DEBUG` and stopped sending later routes; raw capture snapshots rounded timestamps to whole seconds; and initial-sync End-of-RIB or update-delay replay could race against peer-up routes.

## After

- Peers without an explicit `family` block advertise only families decoded by plugins attached to that peer, falling back to RFC 4271 implicit `ipv4/unicast` when no decode plugin is attached.
- OPEN messages exceeding 4096 octets are refused at `ze config validate`, commit, and reload; at `ze start`, Ze stays in service with healthy peers established while holding only the oversized peer down under `doctor-bgp-open-too-large`, and an accepted corrective commit retries the held peer automatically.
- Same-prefix combined withdraw+announce UPDATEs relay as announce-only with zero withdrawal frame across both same-context and cross-context paths (verified live against FRR), and optional transitive attributes preserve their Partial bit across eBGP re-encoding, text events, and FlowSpec next-hop evaluation (verified live against FRR).
- IPv6 link-local next hops are preserved only when the destination shares the receiving interface's common subnet per RFC 2545 Section 3, and `ze bgp decode` human mode renders every present attribute (printing unknown attribute codes as code plus hex).
- Unsplit multiprotocol NLRIs emit top-level `nlri-error <family> <action> <reason-token> raw <hex>` in native text events, log a `Warn` under `doctor-bgp-text-nlri-unsplittable`, and are parsed cleanly by `bgp-rs`; `ParseSingleExtCommunity` accepts all six Direct and Interwork MUP extended community forms across 2-octet AS, IPv4, and 4-octet AS administrators.
- Idle 64K read-buffer pool blocks yield budget to 4K demand, and peer-up replay waits and retries across transient dry-pool conditions without dropping routes.
- Reactor shutdown seals inbound accepts and reconnects cleanly, dynamic-group listeners dispatch independently of per-peer listeners, peer/group and `create bgp peer` name collisions are refused with clear operator errors and startup isolation, `peerSettingsFromOperationConfig` preserves peer names, `op-queue-full` clears on drain and cleanup, `lowerReplayFence` releases on owner exit or timeout, recovered forward-batch panics tear down the affected session, static-route send errors warn under a registered doctor code and continue with remaining routes, raw capture snapshots record nanosecond RFC 3339 timestamps, and initial-sync EOR and update-delay peer-up replay preserve route ordering.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
