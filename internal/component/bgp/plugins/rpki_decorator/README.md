# BGP RPKI Event Decorator Plugin (`internal/component/bgp/plugins/rpki_decorator`)

Owns the `bgp-rpki-decorator` plugin: subscribing to received `bgp:update` and `bgp:rpki` events, correlating them by peer and message ID via `sdk.NewUnion`, merging the RPKI validation payload into the UPDATE JSON envelope, and emitting `bgp:update-rpki` events for downstream consumers. Does not perform RPKI validation or RTR cache management (`internal/component/bgp/plugins/rpki/`) or own the generic `sdk.Union` helper (`pkg/plugin/sdk/`).

## Primary design document (read first)

`docs/architecture/api/process-protocol.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `docs/architecture/api/commands.md` | `update-rpki` event contract and bus message naming |
| `docs/architecture/plugin/plugin-system.md` | Plugin registration, event declarations (`Sends`, `Receives`), and process-split rules |
| `docs/architecture/plugin/plugin-relationships.md` | Startup tier dependency on `bgp` and `bgp-rpki` and no-config-transaction participation |
| `docs/architecture/bgp/README.md` | BGP engine architecture and plugin boundary overview |
| `docs/guide/rpki.md` | Upstream `bgp-rpki` validation event structure |
| `ai/doors/bgp-plugins.md` | BGP plugin boundaries, process-split rules, traps, and verification gates |

## Packages here

- `.` — `bgp-rpki-decorator` plugin registration, `sdk.Union` event correlation loop, emit-failure issue reporting, and JSON merge logic.
