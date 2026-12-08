# Spec: cli-command-rationalization-families

| Field | Value |
|-------|-------|
| Status | skeleton |
| Priority | P2 |
| Subsystem | config-cli |
| Release reason | Post-release burn-down of remaining non-BGP command families onto the 2026-12-07 structured-tree, metadata, and pipe-modifier gates. |
| Scope | cli |
| Depends | `plan/post-release/engineering/spec-cli-catalog-and-pipe-gates.md`, `plan/post-release/features/spec-cli-pipe-column-modifiers.md`, `plan/post-release/features/spec-show-bgp-structured-tree.md` |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-07 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Burn down the debt ledger created by `spec-cli-catalog-and-pipe-gates.md` across
every non-BGP `show` command family so all operational commands obey
`docs/architecture/cli/output-and-pipes.md` and
`plan/records/ruling-cli-structured-tree-and-pipes.md`.

### Scope by Family

1. **`show ospf` (50 commands, 0 command pipes today) and `show isis` (8 commands):**
   - Retire all 12 `... detail` subcommands in favor of `| depth <n>` /
     `| recursive`.
   - Convert the 6 OSPF LSA-type subcommands (`router`, `network`, `summary`,
     `asbr-summary`, `external`, `nssa-external`), 3 OSPFv3 `scope` subcommands,
     `extended`, and 19 `address-family` path arguments to uniform
     `| limit <key> <value>` pipes.
   - Remove byte-identical duplicates (`show ospf ipv6 database detail`,
     `show ospf ipv6 database segment-routing`).
   - Declare `answer-shape`, `column-orders`, `address-fields`, `| status`, and
     `| summary` across OSPF and IS-IS.
2. **`show host` (11 commands → 1 rich tree):**
   - Retire `show host all`, duplicate `show system platform`, and the 8
     section subcommands (`cpu`, `dmi`, `kernel`, `memory`, `nic`, `platform`,
     `storage`, `thermal`).
   - Make bare `show host` render a clean depth-limited overview with each
     hardware section summarized, zoomed via `| get <section>` (and short
     aliases `| cpu`, `| nics`, `| memory`, `| storage`, `| thermal`, `| dmi`,
     `| kernel`, `| platform`) and `| status` / `| summary` / `| recursive`.
3. **`show interface` (8 commands):**
   - Wrap bare `show interface` in a named envelope with `answer-shape`,
     `column-orders`, and `address-fields`.
   - Convert `show interface brief`, `show interface errors`, and
     `show interface counters` to pipes (`| summary`, `| errors`, `| counters`)
     composable with `| limit name <name>` and `| limit type <type>`.
4. **Session and service families (`show bfd`, `show vrrp`, `show l2tp`, `show pppoe`, `show vpn ipsec`, `show ddos`, `show anomaly`, `show bmp`, `show flow`, `show pki`, `show dns`, `show firewall`, `show traffic`, `show route`, `show rib`, `show fib`, `show mpls`, `show ldp`, `show rsvp-te`, `show sysctl`):**
   - Convert path-baked `status`, `statistics`, `stats`, `counters`, and `all`
     subcommands to `| status`, `| summary`, and `| statistics` pipes on bare
     subject roots.
   - Replace path filter/selector/paging arguments (`address`, `name`, `limit`,
     `count`, `spi`, `dst`, `family`, `prefix`) with `| limit <key> <value>`
     and `| first <n>`.
   - Declare `answer-shape`, human-first `column-orders`, and `address-fields`
     everywhere.
5. **System and meta families (`show system *`, `show log recent`, `show audit`, `show event *`, `show capture *`, `show skill`, `show fleet *`, `show thanks licence`):**
   - Align ad-hoc single-key pipes (`| operation`, `| plugin`, `| protocol`,
     `| subsystem`, `| device`, `| kind`, `| severity`, `| label`, `| name`)
     onto `| limit <key> <value>`.
   - Move path paging/mode arguments (`count`, `full`, `mode`, `level`,
     `component`, `state`, `port`) onto `| first <n>`, `| recursive`, and
     `| limit <key> <value>`.
   - Remove pure duplicates (`show system subsystem list`, `show command list`,
     `plugin command list`).
6. **User documentation consolidation:**
   - Update `docs/guide/cli.md`, `docs/features/formatting.md`, and
     `docs/guide/command-reference.md` into one clear task-oriented guide built
     on the structured-tree + Nushell-inspired pipe model, with generated
     operator tables and live-verified examples.

This umbrella skeleton may be split into per-family child specs when each
family enters design.

## Subsystems changed

- `internal/plugins/ospf` - OSPF/OSPFv3 command consolidation, metadata, and pipes.
- `internal/plugins/isis` - IS-IS command consolidation, metadata, and pipes.
- `internal/plugins/host-cmd` - single rich `show host` tree and branch aliases.
- `internal/component/iface/cmd` - `show interface` envelope, metadata, and pipes.
- `internal/component/cmd/show` - `show system *`, `show audit`, `show errors` alignment onto `| limit`, `| status`, and `| summary`.
- `internal/component/l2tp` - L2TP/PPPoE/subscriber metadata and pipe consolidation.
- `internal/component/ike/cmd` - IPsec bare root, metadata, and pipes.
- `internal/component/bfd/cmd` - BFD bare root, metadata, and pipes.
- `internal/plugins/vrrp` - VRRP metadata and `| statistics` / `| summary` pipes.
- `internal/plugins/ddos` - DDoS bare root with `| status` / `| summary`.

## Required Reading

- [ ] `ai/doors/system.md` - system boundaries
- [ ] `ai/doors/commands-cli.md` - CLI grammar and pipe boundaries
- [ ] `docs/architecture/api/commands.md` - Design decisions
- [ ] `docs/architecture/cli/output-and-pipes.md` - structured-tree and pipe rationale
- [ ] `plan/records/ruling-cli-structured-tree-and-pipes.md` - owner rulings
