# Route Metadata Keys

Parent: [Architecture Documentation](../README.md)

Route metadata (`map[string]any`) travels with UPDATEs through the forwarding
pipeline. Ingress filters set metadata; egress filters read it.

Each plugin documents the meta keys it sets and reads below.

## Key Registry

| Key | Set By | Read By | Type | Description |
|-----|--------|---------|------|-------------|
| `src-role` | role (ingress) | role (egress) | `string` | Source peer's role from our config (e.g., "provider", "customer", "peer", "rs", "rs-client") |
| `src-peer-role` | role (ingress) | filter_community (ingress) | `string` | What the source peer IS to us: the Role capability it announced, or the complement of our configured role, from RFC 9234 Table 2. Absent when the role cannot be resolved |
| `stale` | gr (ingress, `LLGRIngressFilter`); rib (replay, resend and `rib_commands.go` refresh, from `storage.AdvertisedStaleLevel` over the copy's stale level and its source route's received LLGR_STALE); reactor (the sent event of a replay transaction, `handleReplayCommit`, and of a route that an election chose, `relay_recovery.go`) | rib (received store, `receivedLLGRStaleFromMeta`, and the sent event of an election's write, `recoveryWriteLevel`); gr (egress, `LLGREgressFilter`) | `uint8` | The route's stale level: 2 marks an LLGR-stale route. The ingress step writes 2 for a received route carrying LLGR_STALE on a session whose own OPEN carried the LLGR Capability (RFC 9494 Section 4.3), and writes nothing otherwise. A subscriber can see `"stale": 2` beside `"replay": true` in the `route-meta` of a sent event |
| `rebuilt` | reactor (`buildRelayUpdate`, every route rebuilt from storage: the `bgp-adj-rib-in` replay and relay recovery) | gr (egress, `LLGREgressFilter` through `advertisedStaleLevel`) | `bool` | `true` on a route no ingress step ran on, so a key an ingress step writes is absent because nobody computed it. The GR egress step then takes the highest of three levels: the one in `stale`, level 2 when its ingress predicate holds over the source's `LLGRAdvertised` and the stored bytes, and level 2 when its own record says that the source connection (`source-peer-owner`, `source-connection-id`) became long-lived stale for a family the route announces. A live route never carries it |
| `replay` | rib (`rib_replay.go`, `rib_replay_input.go`, `rib_drain.go`) | cmd/update (`update_text.go`), reactor (`session_write.go`), rib (`handleSent`, `handleSentStructured`) | `bool` or `string` | Marks a replay command and its observational sent feedback. `true` marks an ordinary/refresh replay. `"drain"` marks a BGP stop-drain replay issued by `request bgp rib drain-replay` (with no `drain-epoch` key: the reactor reads the live drain scope directly). Command/sent-event metadata only; not registered in `policyview` |
| `reconcile` | rib (`rib_reconcile_local.go`) | cmd/update (`update_text.go`), reactor (`session_ownership.go`) | `bool` | `true` on held local Adj-RIB-Out replays issued by `request bgp rib reconcile-export-local` (`bgptypes.ReconcileMeta`). Carried beside `replay: true` and `sent-owner-message` so the reactor suppresses unchanged local wire signatures while withdrawing genuine policy denials. Absent on normal RFC 2918 refreshes. Command metadata only; not registered in `policyview` |

**Each policy-view key (`src-role`, `src-peer-role`, `stale`, `rebuilt`) is a field of the BGP route view.** Its owner registers it with
`policyview.MustRegisterMetadata` from its own `init` (`bgp-role` for
`src-role` and `src-peer-role`, `bgp-gr` for `stale`, the engine's
`policyview` for `rebuilt`), with the type above. A plugin filter declares a
read of it like any field, and a filter at `bgp import` may set it: the set
lands in this map, so a later ingress step and the received event see it. An
export filter reads the map and never writes it, because every destination
of the route shares it.

**Where the map is visible.** The reactor puts the ingress steps' map on the
received event (`RawMessage.Meta`), so an in-process consumer reads the decision
with no second scan, and a JSON event for a received UPDATE carries the same
keys in its `route-meta` object. A sent event carries `ReceivedUpdate.Meta`
there, beside the forward provenance keys (`source-peer`, `source-message-id`,
`source-id`, `source-owner`, `source-local`, `sent-path-sources`). A JSON reader
gets `stale` as a number.

**`src-role` and `src-peer-role` carry OPPOSITE values for the same peer.**
The first is OUR role toward that peer, read from the `import` keyword. The
second is that peer's role toward us. A peer we configure `role import
customer` sets `src-role` to `customer` and `src-peer-role` to `provider`. A
reader that wants "is this a provider" wants the second key. Reading the first
gives the exact inverse, silently.

## Convention

Keys are short, lowercase, no prefix needed (the map is per-UPDATE, not
global). Use the attribute or concept name directly: `otc`, `stale`, `weight`.

**Collision prevention:** check the Key Registry above before adding a key.
Two plugins using the same key silently overwrite each other.

**Type contract:** the type in the Key Registry is the contract. Readers MUST
type-assert and treat wrong-type as absent (not panic). The map is
`map[string]any` -- a plugin setting `"true"` (string) instead of `true`
(bool) would silently bypass readers.

## Per-Plugin Documentation

| Document | Plugin |
|----------|--------|
| [filter-community.md](filter-community.md) | Community filter plugin metadata usage |
| [role.md](role.md) | Role plugin metadata keys and OTC fallback behavior |

Each plugin that sets or reads metadata keys should have a file
`docs/architecture/meta/<plugin>.md` with these sections:

| Section | Required | Content |
|---------|----------|---------|
| Keys Set | Yes | Key, type, stage, when set, description |
| Keys Read | Yes | Key, type, stage, how used, description |
| Absence | Yes | What happens when the key is missing (default behavior) |
| Ordering | If applicable | Which filter stage sets/reads, how ordering is enforced (pipeline structure vs convention) |
| Coupling | If applicable | Other plugins that read keys this plugin sets, or vice versa |
| Performance | If applicable | Cost of setting/reading (wire scan, map lookup, etc.) |
