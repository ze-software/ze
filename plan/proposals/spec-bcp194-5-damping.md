# Spec: BCP 194 child 5 — route-flap dampening decision

| Field | Value |
|-------|-------|
| Status | done |
| Priority | P2 |
| Release reason | Owner declined route-flap dampening, including opt-in support. |
| Scope | protocol |
| Depends | spec-bcp194-0-umbrella |
| Phase | - |
| Updated | 2026-12-02 |

## Decision

On 2026-12-02, Thomas excluded BGP route-flap dampening, including opt-in
support. The [design decision and evidence](../../docs/architecture/bgp/interface-event-reactions.md#bgp-route-flap-dampening)
record the operational reason and the later guidance on adjusted thresholds.
This resolves P7 in the [BCP 194 umbrella](../release/validation/spec-bcp194-0-umbrella.md).
The owner decision closes this proposal without an implementation phase.

The BGP FSM's `EventAutomaticStartWithDampPeerOscillations` is the RFC 4271
§8.1.2 session oscillation event. Its input is the session lifecycle.
