# BGP Route Reflector Plugin (`internal/component/bgp/plugins/rr`)

Owns the `bgp-rr` plugin: RFC 4456 route-reflection dissemination role ownership, client/non-client forwarding and withdrawal tracking, peer-up replay and settlement from retained Adj-RIB-In state, source-policy lifecycle coordination, validation-change relays, `show bgp rr` commands, and replay/runtime doctor checks. Does not own Adj-RIB-In route storage (`internal/component/bgp/plugins/adj_rib_in/`), ORIGINATOR_ID/CLUSTER_LIST wire attribute encoding (`internal/component/bgp/reactor/`), or IXP route-server forwarding (`internal/component/bgp/plugins/rs/`).

## Primary design document (read first)

`docs/architecture/plugin/rib-storage-design.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `docs/guide/route-reflection.md` | Operator configuration, client/non-client rules, and bus grants for route reflection |
| `docs/architecture/bgp/structural-forwarding.md` | Forwarding rails, validation relays, replay fences, and final writer ownership rules |
| `docs/architecture/rib-transition.md` | Dissemination-role ownership model and engine/plugin separation |
| `docs/architecture/plugin/plugin-system.md` | `Claims`, `Dissemination`, `SignalsSessionReady`, `FencesLiveForwards`, and registration fields |
| `docs/architecture/plugin/plugin-relationships.md` | `bgp-gr/retention` bus ordering and plugin startup tiers |
| `docs/architecture/api/process-protocol.md` | Source-policy prepare/apply/abort/finalize and event-settlement wire contracts |
| `docs/architecture/api/commands.md` | `show bgp rr` command declarations and answer shapes |
| `docs/architecture/doctor-and-health-checks.md` | `bgp-rr-replay`, `bgp-rr-runtime`, and attach-grants doctor checks |
| `docs/architecture/bgp/README.md` | BGP engine architecture and plugin boundary overview |
| `ai/doors/bgp-plugins.md` | BGP plugin boundaries, process-split rules, traps, and verification gates |
| `standards/rfc/short/rfc4456.md` | BGP Route Reflection requirements |

## Packages here

- `.` — `bgp-rr` plugin runtime, actor/forward queues, reflection and withdrawal logic, peer-up replay and settlement, source-policy coordination, show command, and doctor checks.
- `yang` — Embedded compiled YANG schema for `bgp rr` configuration and show commands.
