# API Commands

Commands sent through `ze cli`, `ze cli -c`, `ze show`, or process stdin.

### Peer Management

| Command | Description |
|---------|-------------|
| `show bgp` | The whole BGP data: the speaker figures and every configured peer's row under `peers`; `\| summary` for the BGP summary, `\| status` for the health check |
| `show bgp peer` | One row per peer with `name`, `address` and full details, including `routes-received` (before import policy), `routes-accepted` (after it) and `routes-sent`. Narrow with `\| limit name <name>`, `\| limit ip <addr>`, `\| limit asn <number>` or `\| limit family <afi/safi>`. |
| `request peer <addr> teardown <code>` | Graceful session closure with NOTIFICATION |
| `create bgp peer <addr> asn <asn>` | Add a peer to the running daemon |
| `delete bgp peer <name>` | Remove peer |
| `update bgp config` | Write the running peer set to the configuration file |
| `request peer <addr> pause` | Pause reading from peer (flow control) |
| `request peer <addr> resume` | Resume reading from peer |
| `show bgp peer \| limit name <name> \| capabilities` | Show negotiated capabilities for matching peers |
| `show bgp peer \| limit ip <addr> \| statistics` | Show update statistics and rates for peers at this remote address |
| `show bgp \| status` | Speaker health rollups and non-established peer count |
| `show bgp \| summary` | Compact BGP summary table with statistics |
<!-- source: internal/component/bgp/plugins/cmd/peer/peer.go -- registerBgpPeerPipes -->

On `show bgp peer`, `name` matches only a configured peer name.
For example, `| limit name as65001` selects the peer named `as65001`.
Use `| limit asn 65001` for all peers in remote AS 65001.
Use `ip` for a remote IPv4 or IPv6 address, an address list or an IPv4 pattern.
Each row must match every limit. Omit all limits to see every peer.
<!-- source: internal/component/bgp/plugins/cmd/peer/peer.go -- registerBgpPeerPipes, peerLimitSelectors -->
<!-- source: internal/component/bgp/plugins/cmd/peer/session_facts.go -- selectPeerEntries, filterSessionFactPeers -->

Teardown, pause, resume and deletion take one peer. They refuse `*`, exclusions and selectors that match multiple peers. Tab completion for peer selectors is available in `ze show` and `ze cli` when the daemon is running.
<!-- source: internal/component/bgp/plugins/cmd/peer/peer.go -- peer management RPC handlers -->
<!-- source: internal/component/bgp/plugins/cmd/peer/yang/ze-peer-cmd.yang -- request peer and delete bgp peer selectors -->

### Route Updates

| Command | Description |
|---------|-------------|
| `send bgp * update text <attrs> (nlri | mp <family>) <op> <prefix>` | Text-format UPDATE |
| `send bgp * update hex <hex>` | Hex-format UPDATE |

Text attribute syntax: `origin set igp`, `nhop set 1.1.1.1`, `local-preference set 100`, `med set 50`, `as-path set [65000 65001]`, `community set [no-export]`, `large-community set [65000:1:1]`.

NLRI operations: `add`, `del`, `eor` per address family.
<!-- source: internal/component/bgp/plugins/cmd/update/update_text_test.go -- text update parsing -->
<!-- source: internal/core/bgp/attribute/builder_parse.go -- text attribute parsing -->

### RIB Operations

| Command | Description |
|---------|-------------|
| `show rib bgp [\| limit peer <selector>] [\| limit family <family>] \| received` | Show Adj-RIB-In |
| `show rib bgp [\| limit peer <selector>] [\| limit family <family>] \| advertised` | Show Adj-RIB-Out |
| `clear bgp rib in <selector>` | Clear Adj-RIB-In (`*` for all peers) |
| `clear bgp rib out <selector> [family <family>]` | Resend Adj-RIB-Out (`*` for all peers) |
| `request bgp rib inject <peer> <family> <prefix> [attrs...]` | Insert route into Adj-RIB-In (no live session needed) |
| `request bgp rib withdraw peer <peer> <family> <prefix>` | Remove route from Adj-RIB-In |

Inject attributes: `origin <igp|egp|incomplete>`, `nhop|nexthop <ip>`, `aspath <asn,asn,...>`, `localpref <n>`, `med <n>`. Peer address is a label (valid IP, no session required). Only simple prefix families (IPv4/IPv6 unicast/multicast).
<!-- source: internal/component/bgp/plugins/rib/rib_commands.go -- injectRoute, withdrawRoute -->
<!-- source: internal/component/bgp/plugins/cmd/rib/ -- RIB command handlers -->

### Cache Management

| Command | Description |
|---------|-------------|
| `show cache` | List cached messages |
| `request cache retain <id>` | Retain message in cache |
| `request cache release <id>` | Release from cache |
| `request cache expire <id>` | Remove a cached message at once |
| `send bgp <sel> cached <id>` | Forward cached message to peer(s) |

### Event Subscription

| Command | Description |
|---------|-------------|
| `request subscribe event <event>` | Subscribe to events, narrowed with `peer`, `plugin`, `namespace` or `direction` |
| `request unsubscribe event <event>` | Unsubscribe from events |

### Commit Workflow

Named update windows that hold route changes until you end them:

| Command | Description |
|---------|-------------|
| `request commit start <name>` | Begin named update window |
| `request commit end <name>` | End window, send updates and answer what each peer took of the withdrawals |
| `request commit eor <name>` | End window, send updates, then End-of-RIB |
| `request commit rollback <name>` | Discard changes |
| `request commit show <name>` | Show commit status |
| `request commit withdraw <name> route <prefix>` | Queue one prefix withdrawal in window |
| `request commit announce <name> peer <selector> text <update text>` | Hold announcements in window until it ends |
| `request commit list` | List named commits |

<!-- source: internal/component/bgp/plugins/cmd/commit/commit.go -- commit workflow handlers -->

### Raw & Introspection

| Command | Description |
|---------|-------------|
| `send bgp * raw hex <data>` | Send raw BGP message bytes |
| `request peer <selector> refresh <family>` | Send route refresh request |
| `help` | Show available commands |
| `system command list` | List all commands with descriptions |
| `show command help <path>` | Detailed help for command |

<!-- source: internal/component/bgp/plugins/cmd/raw/ -- raw BGP message handler -->
