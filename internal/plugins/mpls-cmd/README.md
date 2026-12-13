# MPLS Command Schema Plugin (internal/plugins/mpls-cmd)

Embeds and registers the `ze-mpls-cmd` YANG schema augmenting `/show` with `show mpls forwarding` (`ze-mpls:show-forwarding`) for plugin self-containment. Does not own the MPLS forwarding reader or handler implementation (`internal/component/mpls/`) or dataplane label programming (`internal/plugins/fib/`).

## Primary design document (read first)

`docs/architecture/mpls/README.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide YANG command registration and compile-tag (`ze_mpls`) boundaries |
| `ai/doors/system-plugins.md` | Command-only plugin shape and YANG ownership gates |
| `docs/architecture/mpls/mpls-kernel.md` | Kernel and VPP MPLS forwarding table model exposed by `show mpls forwarding` |
| `docs/architecture/command-ownership.md` | Separation between `*-cmd` YANG schema plugins and owning components |
| `docs/architecture/api/commands.md` | YANG `ze:command` dispatch keys and shared command registry |
| `ai/rules/cli.md` | CLI verb/noun/pipe grammar for `show` commands |
| `ai/rules/config.md` | YANG schema authoring and regeneration rules |

## Packages here

- `yang` -- Embedded compiled YANG command schema (`ze-mpls-cmd.yang`) registering `show mpls forwarding`.
