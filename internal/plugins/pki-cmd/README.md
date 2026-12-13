# PKI Command Schema Plugin (internal/plugins/pki-cmd)

Embeds and registers the `ze-pki-cmd` YANG schema augmenting `/show` with `show pki certificates`, `show pki local-ca pem`, and `show pki certificate` detail/export commands (`pem`, `bundle pem`, `fingerprint`) for plugin self-containment. Does not own the certificate store, TLS listener wiring, or command handlers (`internal/component/pki/`).

## Primary design document (read first)

`docs/architecture/pki/README.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide YANG command registration and multi-interface dispatch |
| `ai/doors/system-plugins.md` | Command-only plugin shape and YANG ownership gates |
| `docs/architecture/pki/pki-store.md` | Shared CA and device certificate store backing these show commands |
| `docs/architecture/pki/tls-listeners.md` | Local CA and listener certificate presentation rules |
| `docs/architecture/command-ownership.md` | Separation between `*-cmd` YANG schema plugins and owning components |
| `docs/architecture/api/commands.md` | YANG `ze:command` / `ze:rpc` dispatch keys and shared command registry |
| `ai/rules/cli.md` | CLI verb/noun/pipe grammar and `confirm` guard conventions |
| `ai/rules/config.md` | YANG schema authoring and regeneration rules |

## Packages here

- `yang` -- Embedded compiled YANG command schema (`ze-pki-cmd.yang`) registering `show pki` inspection and export commands.
