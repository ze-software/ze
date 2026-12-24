# Deactivating configuration

Use `deactivate` to mark a configuration node inactive without removing
it. Ze keeps the node and its values when you save and reload the file,
but treats it as absent when applying the configuration.

## What can be deactivated

Deactivation requires no extra schema annotation.

| Node kind | Example syntax in file | Effect at apply |
|-----------|------------------------|-----------------|
| Leaf | `inactive: router-id 10.0.0.1;` | leaf invisible to consumers; default applies |
| Container | `inactive: filter { ... }` | whole subtree absent |
| List entry | `inactive: peer peer1 { ... }` | entry absent, other entries unaffected |
| Leaf-list value | `filters [ inactive:no-self-as reject-bogons ];` inside `filter { import { ... } }` | only that one value skipped |

An active import or export policy still requires `final accept;` or
`final deny;` when all its filter members are inactive. Deactivate the
direction container to remove that policy.
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- filter-policy -->

You can deactivate one list entry if its schema defines a child container
or list, or if its first key uses the shared address type. An address key
works even when every child is a leaf. For example, `192.0.2.7` and
`192.0.2.7/32` select the same entry for both `deactivate` and `activate`.

For positional entries such as `nlri` and `capability nexthop`, deactivate
the parent container instead. `ze config deactivate`, the SSH editor and
the web terminal apply the same rule.
<!-- source: internal/component/config/yang_schema.go -- SupportsEntryActivation -->
<!-- source: internal/component/cli/editor_activation.go -- applyNodeActivation -->

## CLI

One-shot verbs (mirror the existing `ze config set`):

```sh
ze config deactivate <file> <path...>
ze config activate   <file> <path...>
```

Examples:

```sh
ze config deactivate router.conf bgp router-id
ze config deactivate router.conf bgp peer peer1
ze config deactivate router.conf bgp filter import filters no-self-as
ze config activate   router.conf bgp router-id
```

Flags:

| Flag | Purpose |
|------|---------|
| `--dry-run` | Show what would change without writing |
| `--reload` | Notify the running daemon to reload after save (off by default) |
| `--user` / `-u` | SSH login username (overrides zefs super-admin) |

## TUI

Inside `ze config edit`, the same verbs work as model commands:

```
deactivate bgp router-id
activate   bgp router-id
```

Tab completion drives the path. The status line reports the result.

## Round-trip

Parse-serialize-parse preserves the inactive flag exactly. The on-disk
form is the `inactive: ` prefix on the structural statement, or the
`inactive:` prefix on a leaf-list value. A file containing
`inactive: router-id 1.2.3.4;` re-saved by the editor produces the same
prefix.

### Set / single-line format

When a config is dumped or migrated to the set format (one statement
per line: `set <path> <value>`), inactivity is declared with a separate
`inactive` line:

```ze
set bgp router-id 10.0.0.1
inactive bgp router-id

set bgp peer peer1 connection remote ip 10.0.0.2
inactive bgp peer peer1
```

Single-keyword design: there is no `activate` counterpart in the file
syntax. The presence of `inactive <path>` means the node is inactive;
its absence means active. Re-activating is just removing the line, so
the editor's `ze config activate <file> <path>` clears the marker and
re-serializes the file without the `inactive` line.

The legacy round-trip form `set <path> inactive true` (which leaked the
engine's auto-injected leaf into the user-facing file) is no longer
emitted. The setparser still parses it for backward compatibility.

## Apply-time behavior

`PruneInactive` runs at every documented apply site (the daemon
loader, the editor preview, and the BGP peer materialization). After
prune:

- A deactivated leaf returns "not present" from `tree.Get` -- the
  consumer falls back to the schema default if any.
- A deactivated container or list entry has its entire subtree removed.
- A deactivated leaf-list value is dropped from the slice; the rest of
  the leaf-list is unaffected.

## Co-existence with per-feature disable

Some features carry their own administrative switch, which the
protocol respects. A BGP peer has the `shutdown` container:
`set bgp peer <name> shutdown` and a commit hold the peer
administratively down. The protocol knows the peer exists: it stays in
`show bgp peer`, its `administrative-down` field reads `true`, and an
Established session is closed with a Cease NOTIFICATION, subcode 2
(Administrative Shutdown).

<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- container shutdown -->
<!-- source: internal/component/bgp/plugins/cmd/peer/summary.go -- administrative-down -->

`deactivate` is the orthogonal generic mechanism: at apply time the
node is *absent*, not *present-but-disabled*. A deactivated BGP peer is
removed like a deleted one: its neighbour receives a Cease
NOTIFICATION, subcode 3 (Peer De-configured), its routes are
withdrawn, and it leaves `show bgp peer`. Activating it and committing
brings it back as a new session.

<!-- source: internal/component/bgp/reactor/reactor_peers.go -- doRemovePeer -->

Pick the right tool:

- "I want the peer to stay in `show bgp peer`, held administratively
  down" -- use `set bgp peer <name> shutdown`.
- "I want this block of config parked for a week, and the runtime
  should not know about it" -- use `deactivate`.


## Related tasks

- [Edit configuration](https://ze-software.net/release/master/guides/config-editor/) — Inspect a diff and commit the candidate.
- [Reload configuration](https://ze-software.net/release/master/guides/config-reload/) — Check which changes require a restart.
- [Roll back a change](https://ze-software.net/release/master/guides/config-editor/#rollback) — Return to a previous configuration.


## Feature overview

- [Inactive Configuration](https://ze-software.net/release/master/features/#feature-inactive) — Keep settings in the file while excluding them from the active configuration.


## Implementation evidence

- [Deactivate / Activate](https://ze-software.net/release/master/reference/feature-status/#feature-deactivate-activate) — Check support, known limits and tests.


## Browse

- [All guides](https://ze-software.net/release/master/guides/)
