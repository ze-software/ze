# ZeFS File Format

Rooted blob constructors (`CreateIn`, `OpenIn`) reject an in-place mutation when
the descriptor actually opened for that write has more than one hard link.
This check precedes every pwrite region batch, including the container checksum,
and a refusal does not enter recovery publication. Ordinary path constructors
retain their existing hardlink behavior. This is an admission check, not a promise
against a same-user writer adding links after the check. Full rewrites publish a
new inode through the retained root.
<!-- source: pkg/zefs/pwrite_unix.go -- pwriteRegions -->

ZeFS is the blob artifact format used for seeds, backups and explicit imports. A single `.zefs` file holds named entries with hierarchical keys, zero-copy reads via mmap, and capacity-aware framing. The live store is a directory of framed values, described in [Storage backends](storage-backends.md); opening that store never converts or falls back to a blob.
<!-- source: pkg/zefs/store.go -- Store implementation -->

## Netcapstring

A netcapstring is a self-describing, capacity-aware binary frame. It encodes a byte sequence with extra reserved space so that small growth can be written in place without shifting subsequent entries.

### Format

With padding (cap > used):

```
<number>:<cap>:<used>:<crc>\n<data><space padding>\n
```

Exact fit (cap == used):

```
<number>:<cap>:<used>:<crc>\n<data>\n
```

The header separators are `:` (between number, cap, used, and crc) and `\n` (after crc). The header occupies its own line, making it easy to inspect with text tools. Unused capacity is space-filled. `\n` terminates both the header and the data region.

| Field | Content | Size (bytes) |
|-------|---------|-------------|
| `<number>` | Digit count of `<cap>` (decimal ASCII, no leading zeros) | variable (typically 1-2) |
| `:` | Separator | 1 |
| `<cap>` | Capacity in bytes (decimal ASCII, zero-padded to `<number>` digits) | `<number>` |
| `:` | Separator | 1 |
| `<used>` | Used bytes (decimal ASCII, zero-padded to `<number>` digits) | `<number>` |
| `:` | Separator | 1 |
| `<crc>` | CRC32c of the `<used>` data bytes (8-char zero-padded lowercase hex) | 8 |
| `\n` | Header terminator (0x0A) | 1 |
| `<data>` | Actual content | `<used>` |
| `<padding>` | Space bytes (0x20) | `<cap>` - `<used>` |
| `\n` | Terminator (0x0A) | 1 |
<!-- source: pkg/zefs/netcapstring.go -- netcapstring encoding/decoding -->

### Properties

- **Self-describing width.** The `<number>` field tells the parser how many digits to read for `<cap>` and `<used>`. No magic constants needed.
- **Cap-first, fixed-width used.** Since `<used>` is always zero-padded to the same width as `<cap>`, and `<used>` <= `<cap>` by definition, the header size never changes when data grows within capacity. This is the critical invariant for in-place writes.
- **Per-record CRC32c.** Each netcapstring carries a CRC32c (Castagnoli, hardware-accelerated on arm64/amd64) of its `<used>` data bytes. Corruption is detected on decode. The container's CRC covers all encoded entries, giving whole-file structural verification.
- **Bounded parsing.** Decimal fields must fit a Go `int`, and capacity must fit the available bytes including the terminator. Integrity tools also impose file-size and entry-count limits.

### Examples

| Data | Cap | On disk |
|------|-----|---------|
| "hello" (5 bytes), cap 16 | 16 | `2:16:05:9a71bb4c\nhello<11 spaces>\n` |
| empty, cap 8 | 8 | `1:8:0:00000000\n<8 spaces>\n` |
| "abcd" (4 bytes), cap 4 | 4 | `1:4:4:92c80a31\nabcd\n` |
| "x" (1 byte), cap 100 | 100 | `3:100:001:a93c5f93\nx<99 spaces>\n` |

### Header length

The total header length for a given capacity is: `3 + digitCount(digitCount(cap)) + 2 * digitCount(cap) + 1 + 8` (the `+ 1 + 8` is the colon separator and 8-char CRC hex).

| Capacity range | Header bytes |
|---------------|-------------|
| 0-9 | 15 |
| 10-99 | 17 |
| 100-999 | 19 |
| 1000-9999 | 21 |

### Capacity growth

The spare policy is a property of the writer, not of the file. `Create`,
`Open` and `Repair` take a `Spare(percent)` option, with a range of 0 to 100
and a default of 10 (`SpareDefault`). A new key's key slot and data slot, and a
data slot that a larger value outgrows, get a capacity of `used + used*percent/100`,
rounded down. Every key follows the same rule, whatever its namespace. `encode`
uses exact-fit container capacity for the encoded entries plus their
terminating newline, whatever the policy.

The policy is never persisted. Every header carries its own capacity, so a
file written with any policy opens with every reader. A reopen without a
`Spare` option pads at the default, whatever policy wrote the file.

| Policy | Used by | Effect |
|--------|---------|--------|
| `Spare(0)` | artifacts: the appliance seed (`runAssemble`), the image-server seed (`buildZefsDB`) | exact-fit; an equal or shorter write stays in place, and the first growth of a value is a full rewrite |
| default, 10 | every other writer | 10% room to grow before the next full rewrite |

`Check` reports each entry's key and data slot capacity beside its size, so
the spare of a file is visible without opening it for writing.
`CheckIn` applies the same artifact checks through a retained `os.Root` and one
filename. It uses the rooted no-follow opener and bounds its read to the import
limit plus one byte. It does not resolve the directory's former pathname.
<!-- source: pkg/zefs/check.go -- CheckIn -->

`CheckFile` applies that bounded check to an acquired file and preserves its
offset. `OpenFileIn` consumes an acquired descriptor on success or failure and
loads that inode, with the import-size bound. The caller validates its own
ownership/mode policy before transfer and keeps the containing root. Later
mutations follow the rooted constructor policy above. Neither API promises an
immutable snapshot against a writer of the same inode.
<!-- source: pkg/zefs/check.go -- CheckFile -->
<!-- source: pkg/zefs/store.go -- OpenFileIn -->
<!-- source: pkg/zefs/check.go -- CheckIn, checkBlobData -->
<!-- source: pkg/zefs/spare.go -- Spare, writePolicy.capacity -->
<!-- source: pkg/zefs/store.go -- writeFileNoFlush, encode -->
<!-- source: pkg/zefs/check.go -- EntryStatus, Repair -->

### Parsing

1. Scan forward until next `:` to get the `<number>` field (parse as integer N)
2. Read N bytes for `<cap>` (parse as integer)
3. Read `:` (verify separator)
4. Read N bytes for `<used>` (parse as integer)
5. Read `:` (verify separator)
6. Read 8 bytes for `<crc>` (parse as hex uint32)
7. Read `\n` (verify header terminator)
8. Read `<used>` bytes of data
9. Verify CRC32c of data matches `<crc>` from header
10. Skip `<cap>` - `<used>` bytes of space padding
11. Read `\n` (verify terminator)
12. Next entry starts at the byte after the terminator

`DecodeNetcapstringRef` validates the frame and CRC without copying its payload.
It returns a capped slice into the caller's buffer and the next offset. Blob
decoding chains frames through that offset. A tree value must contain exactly
one frame, so its reader also requires the next offset to equal the file length;
appended bytes and concatenated frames are errors.

## ZeFS File

A ZeFS file is a sequence of two netcapstrings: a magic identifier followed by the container.

### Format

```
1:4:4:<crc>\nZeFS\n<N>:<cap>:<used>:<crc>\n<entries...><padding>\n
```

The first netcapstring contains the magic `ZeFS`. Its header ends with `\n` and its terminator is also `\n` because cap == used. The entire file is pure netcapstrings, all terminated by `\n`.

### Container content

Inside the container, entries are stored as consecutive pairs of netcapstrings (key + value):

```
1:4:4:<crc>\nZeFS\n<N>:<cap>:<used>:<crc>\n
  <kN>:<kCap>:<kUsed>:<kCRC>\n<key><kPad>\n<vN>:<vCap>:<vUsed>:<vCRC>\n<value><vPad>\n
  <kN>:<kCap>:<kUsed>:<kCRC>\n<key><kPad>\n<vN>:<vCap>:<vUsed>:<vCRC>\n<value><vPad>\n
  ...
  \n
<container padding>\n
```

Each entry consists of:
1. A netcapstring containing the key (hierarchical path, e.g., `etc/ze/router.conf`)
2. A netcapstring containing the value (file content)

The entry list ends with a `\n` byte. The container may have additional space padding after the newline (reserved capacity for future entries).

### Keys

Keys are hierarchical paths using `/` as separator. They must be valid `fs.ValidPath` names (no leading `/`, no `.` or `..` components, no empty segments).

### Parsing a ZeFS file

1. Decode the first netcapstring (magic)
2. Verify its data is `ZeFS`
3. Decode the second netcapstring (container)
4. Within the container data, decode entry pairs until `\n`, null, or space byte

### Magic detection

| Bytes | Meaning |
|-------|---------|
| `1:4:4:<crc>\nZeFS\n` at offset 0 | Valid ZeFS file |
| Anything else | Not a ZeFS file |

## Memory mapping

Blob handles retain their containing directory through `os.Root`. Reads, staging,
publication and in-place writes use that handle after the directory moves.
`CreateIn` and `OpenIn` accept an opened root and one filename, and retain their
own root until `Close`. They do not accept descriptor names as paths. On Unix,
rooted artifact opens refuse symbolic links and non-regular files. The path
constructors retain the directory they open, but do not validate its provenance
for callers.
<!-- source: pkg/zefs/store.go -- CreateIn, OpenIn, newBlobIn, atomicWrite, readBacking -->
<!-- source: pkg/zefs/pwrite_unix.go -- openBlobFile, pwriteRegions -->

Ordinary path constructors still accept final symbolic links. They compare
the observed target identities, close the observation descriptors and
retain the resolved target's directory and leaf name for later opens. This
does not pin the target inode or freeze its contents.
A full rewrite replaces the link itself and then reads that published artifact,
as before. Rooted constructors never use this path-alias admission.
<!-- source: pkg/zefs/store_path.go -- newBlobPath, bindAlias, backingName, closeAlias -->
<!-- source: pkg/zefs/store.go -- atomicWrite -->

On unix, the backing file is memory-mapped (`PROT_READ`, `MAP_PRIVATE`). Tree nodes hold sub-slices of the mapped region for zero-copy reads. The `ReadLock` and `WriteLock` guards scope zero-copy slice validity: callers hold the lock while processing raw bytes, and the in-process `sync.RWMutex` prevents `flush()` (which remaps the backing) from running while slices are in use.
<!-- source: pkg/zefs/mmap_unix.go -- mmap implementation -->
<!-- source: pkg/zefs/lock.go -- ReadLock, WriteLock guards -->

## Concurrency model

### Single-process ownership

Blob artifacts are opened offline and require one owning process. The blob's mutex protects goroutines within that process; it does not exclude another process. Live operations use the daemon's tree-backed storage handle and its lifetime ownership lock, as described in [Storage backends](storage-backends.md).

### In-process locking

All blob concurrency is in-process, handled by `sync.RWMutex`:

| Guard | Mutex | Blob access |
|-------|-------|-------------|
| `ReadLock` | `RLock` (shared) | Zero-copy reads; multiple readers concurrent |
| `WriteLock` | `Lock` (exclusive) | Batched writes; single writer, blocks readers |

`WriteLock` batches changes in memory and flushes on `Release()`. A flush uses
either in-place writes or a full temp-and-rename rewrite, as detailed below.
The guard's slices remain valid only while the guard is held.

## Key Namespaces

Keys follow a `<namespace>/<qualifier>/<path>` convention to prevent collisions between metadata and config files.

| Namespace | Purpose | Example |
|-----------|---------|---------|
| `meta/` | Instance metadata (credentials, identity, flags) | `meta/auth/local/username`, `meta/instance/managed` |
| `meta/plugin/last-stop` | Why Ze stopped after a plugin failure, a startup refusal, or late cleanup. JSON entries carry the reason, detail, time, the plugin and fix when known, and the owning component's `diagnostic-code` for a `dependency-refused` startup. The record includes `run`, the start time of the process that wrote it. `ze doctor` reads it until the next clean start deletes it. | `meta/plugin/last-stop` |
| `meta/iface/original-mac` | Boot-scoped JSON map (`version`, `boot-id`, `devices`) of pre-override MAC addresses for devices that report no `IFLA_PERM_ADDRESS` (Linux veths and post-release VPP interfaces), written by the `interface` plugin through SDK `StatePut`/`StateRemove` and discarded after a kernel reboot (`KeyIfaceOriginalMAC`) | `meta/iface/original-mac` |
| `meta/iface/original-mtu` | Boot-scoped JSON map (`version`, `boot-id`, `devices`) of the MTU and kernel index each device had before Ze first changed its MTU, written by the `interface` plugin through SDK `StatePut`/`StateRemove` and discarded after a kernel reboot (`KeyIfaceOriginalMTU`) | `meta/iface/original-mtu` |
| `meta/iface/open-window` | Boot-scoped JSON record (`version`, `boot-id`, `earlier`, `devices`, `added`, `applied`, `named`, `moved`) of the interfaces as they were before the commits of an open `commit confirmed` window, written by the `interface` plugin through SDK `StatePut`/`StateRemove`. In `devices`, `stayed` marks each address and route that was still there after the commits. The end of the window deletes it, and so does a start of Ze (`KeyIfaceOpenWindow`) | `meta/iface/open-window` |
| `meta/fleet/device/{name}/record` | The hub's JSON history of one managed device, including its sessions, fetches and acknowledgements. An operator can delete this runtime key on a running hub to forget the device's history | `meta/fleet/device/edge-01/record` |
| `meta/fleet/history/latest/{name}` | Latest accepted fleet metric sample observation for one managed device (`KeyFleetHistoryLatest`, JSON, `Private: true`, `ValueMax: 16 KiB`) | `meta/fleet/history/latest/edge-01` |
| `meta/fleet/history/shard/{name}/{shard}` | Bounded `ZEH1` zlib-compressed fine or coarse metric history shard for one managed device (`KeyFleetHistoryShard`, binary, `Private: true`, `ValueMax: 2 MiB`) | `meta/fleet/history/shard/edge-01/fine` |
| `meta/fleet/history/delete-intent/{name}` | Durable deletion intent fencing fleet metric history checkpoint writers while erasing a forgotten device's history (`KeyFleetHistoryDeleteIntent`, JSON, `Private: true`, `ValueMax: 4 KiB`) | `meta/fleet/history/delete-intent/edge-01` |
| `meta/fleet/alarm/device/{name}` | Managed device declaration timing, active alarm occurrences, and bounded closed episode history (`KeyFleetAlarmDevice`, JSON, `Private: true`, `ValueMax: 256 KiB`) | `meta/fleet/alarm/device/edge-01` |
| `meta/fleet/alarm/hub` | Hub-scoped active alarm occurrences, monotonic occurrence sequence state, and bounded hub closed episode history (`KeyFleetAlarmHub`, JSON, `Private: true`, `ValueMax: 64 KiB`) | `meta/fleet/alarm/hub` |
| `meta/fleet/audit/manifest` | Hub fleet audit manifest holding immutable page references, retained sequence bounds, and per-device receipt cursors (`KeyFleetAuditManifest`, JSON, `Private: true`, `ValueMax: 256 KiB`) | `meta/fleet/audit/manifest` |
| `meta/fleet/audit/page/{page}` | Immutable hub fleet audit page holding up to 128 sequenced entries (`KeyFleetAuditPage`, JSON, `Private: true`, `ValueMax: 512 KiB`) | `meta/fleet/audit/page/0000000000000001` |
| `meta/fleet/saved-filters/{account}` | Per-account saved devices table filters for the fleet web interface, including the default filter mark (`KeyFleetSavedFilters`, versioned JSON, `Private: true`, `ValueMax: 64 KiB`) | `meta/fleet/saved-filters/operator` |
| `meta/managed/base-version` | The baseline of a managed client: the version hash (`fleet.VersionHash`) of the last configuration its hub gave it. `show fleet \| status` reports it beside the hash of the configuration the device runs. An absent key is a valid state, no baseline recorded. It sits under `meta/managed/`, beside the hub bootstrap keys, because `meta/instance/managed` is a value and the store refuses a key below a value | `meta/managed/base-version` |
| `meta/managed/hub/dns-server` | First-start DNS server IP(s) stored by `ze init --managed` or `ze appliance assemble` when the hub is named rather than given as an IP (`KeyManagedFirstStartDNS`, `Private: false`). Read only during the initial `fetchInitialConfig` before the first configuration is cached, and never queried once the daemon starts | `meta/managed/hub/dns-server` |
| `meta/managed/audit-receipts` | Bounded device outbox of offline fleet mode-change audit receipts awaiting hub acknowledgement (`KeyManagedAuditReceipts`, JSON, `Private: true`, `ValueMax: 1,536 KiB`) | `meta/managed/audit-receipts` |
| `meta/managed/audit-intent` | Recoverable write intent that guards a managed mode transition and its receipt entry (`KeyManagedAuditIntent`, JSON, `Private: true`, `ValueMax: 8 KiB`) | `meta/managed/audit-intent` |
| `meta/managed/chain-state` | Persisted SHA-1 configuration hash chain state for a managed client (`KeyManagedChainState`, JSON `fleet.ChainState`, `Private: true`, `ValueMax: 4 KiB`) | `meta/managed/chain-state` |
| `meta/managed/client/{name}/chain` | Hub-side persisted SHA-1 configuration hash chain state for one managed client (`KeyManagedClientChain`, JSON `fleet.ChainState`, `Private: true`, `ValueMax: 4 KiB`, `ManagedClientChainPrefix`) | `meta/managed/client/edge-01/chain` |
| `meta/config/client-<name>.conf/held` | The hub's copy of the configuration a managed client holds (`KeyConfigHeld`), one record per client, written only on the hub: a JSON value of the configuration bytes the client uploaded with `config-held`, their version hash, when that configuration became active on the client, and any revert decision an operator recorded. It sits under the client's own configuration name, beside its version pointers, so the running daemon's `update data key` and `delete data key` refuse it (`storage.RuntimeKey`). It is Private, so `show data registered` hides it, and it carries the client's secrets as `client-<name>.conf` does | `meta/config/client-edge1.conf/held` |
| `file/active/` | Current committed config files | `file/active/router.conf` |
| `file/draft/` | Live edits in progress | `file/draft/router.conf` |
| `file/<date>/` | Historical config version entries, each holding `sha256:<hex>` | `file/20260318-100000.000/router.conf` |
| `object/` | Config version bytes, named by their lowercase SHA-256; reached by raw key only | `object/9f86d081884c7d65...` |
| `support/archive/` | A support archive (tar.gz, secrets redacted) the daemon collected for `request support archive` from a caller in another process; `show data cat \| limit key <key>` reads it back | `support/archive/ze-support-router1-20261102-101500.tar.gz` |
| `meta/address-group/rir/{registry}/{digest}/{index}` | Owner-only immutable 256 KiB chunk of a validated RIR delegated-extended statistics file persisted by the `address-group` plugin (`KeyAddressGroupRIRChunk`, binary, `ValueMax: 256 KiB`, up to 256 chunks per 64 MiB file) | `meta/address-group/rir/ripencc/<sha256>/0` |
| `meta/address-group/rir-current/{registry}` | Owner-only active JSON manifest for one RIR delegated-extended statistics file persisted by the `address-group` plugin (`KeyAddressGroupRIRManifest`, JSON, `ValueMax: 16 KiB`) | `meta/address-group/rir-current/ripencc` |
| `meta/container/` | The container image store's records, written by the container plugin only: the digest each image reference is bound to, keyed by the SHA-256 of the reference because a reference holds a slash; each container's current and previous image with its last 20 events; the counter of storage project ids; each network's address record (`meta/container/address/{network}`); and each container's persisted runtime state record (`meta/container/state/{name}`: state, last exit status and time, restart count, last cause). The images, layers and volumes themselves are folders on the data directory, never keys | `meta/container/binding/<sha256>`, `meta/container/generation/web`, `meta/container/project-id`, `meta/container/state/web` |
<!-- source: pkg/zefs/keys.go -- KeyLocalAdminUsername, KeySupportArchive, KeyPluginLastStop, KeyIfaceOriginalMAC, KeyIfaceOriginalMTU, KeyIfaceOpenWindow, KeyAddressGroupRIRChunk, KeyAddressGroupRIRManifest, KeyContainerBinding, KeyContainerGeneration, KeyContainerProjectID, KeyContainerNetworkAddress, KeyContainerState, KeyManagedBaseVersion, KeyManagedFirstStartDNS, KeyConfigHeld, KeyFleetSavedFilters -->
<!-- source: internal/component/managed/baseline.go -- BaselineVersion -->
<!-- source: internal/component/plugin/server/last_stop.go -- RecordLastStop, ReadLastStop, clearLastStop -->

The configuration storage layer maps config paths into this key space and also
exposes raw-key operations for data commands. Its mapping, per-config pointers
and recursive enumeration contract are described in
[Storage backends](storage-backends.md). `ze data` accepts either an explicit
blob artifact or the live tree root; its mutations require offline ownership,
except `ze data rm`, `ze data write` and `ze data import`: when the store
refuses any of them a writer (`storage.ErrBusy`), `rm` sends each key to the
daemon that owns the store as `delete data key <key>`, `write` sends the file
as `update data key <key> content <base64>` and `import` sends each file as
`update data config name <name> content <base64>`, over SSH with that store's address
and login and no prompt, as `ze doctor` reaches `show doctor`, and each prints
the lines of its local route. `ze config import` takes the same route for a
busy destination store, after its name checks and confirmation. The route is
one package, `storage/daemonroute`, which both command packages call. The lock is never lifted: the daemon removes or
writes the key through its own handle. `write` and `import` judge each command
against the model before they connect, so a file over the 195,840 bytes one
SSH packet carries is refused there with the daemon's own refusal. An empty
file given to `write` is refused there too, while the offline route writes an
empty key: the one input the two routes answer differently. `import` refuses
stdin on both routes, because the config is named after the file. Offline,
`import` commits a config the store already holds as a new active version
(`storage.ImportConfig`), because a raw write of its `file/active/<name>` key
is shadowed by its active pointer (`storage.ReadActiveConfig` reads the
pointer's version first and the mirror only when no pointer exists).
<!-- source: internal/component/config/storage/cli/main.go -- importConfigs, ImportConfig, importConfigsThroughDaemon -->
<!-- source: internal/component/config/storage/import_config.go -- ImportConfig -->
<!-- source: internal/component/config/storage/pointer.go -- ReadActiveConfig -->
A running daemon changes its own store only through the handle it owns, by the
store commands it serves on every surface: `request data backup`,
`request data restore ... config`, `request data repair path <file>`, which
writes a salvage copy and changes nothing in the store, and
`delete data key <key>`, which removes one runtime-state key, and
`update data key <key> content <base64>`, which writes one from base64 content
of at most 195,840 bytes, and `update data config name <name> content
<base64>`, which imports one config as a new version, through the reload for
its own config and as `storage.RestoreConfig` commits it for any other name.
Runtime state is a key under `meta/` outside
`meta/config/` (`storage.RuntimeKey`), the same split that picks the lock a
write takes; both key commands refuse every other key, because a raw change
of a configuration key bypasses its versions, pointers and history. Both also
refuse a runtime key while a plugin granted that key runs, reading the
plugin's grants (`statestore.PluginKeyOwners`) and the daemon's plugin
snapshot, and refuses such a key while the plugins have not started, since it
cannot tell then whether the owner runs.
<!-- source: internal/component/config/storage/store.go -- RuntimeKey -->
<!-- source: internal/component/config/storage/cli/data_rpc.go -- handleDataKeyDelete, handleDataKeyUpdate, runningOwnerError -->
<!-- source: internal/component/config/storage/cli/main.go -- writeKeyThroughDaemon -->
<!-- source: internal/component/config/storage/daemonroute/daemonroute.go -- Send, OverSSH -->
<!-- source: internal/core/statestore/permissions.go -- PluginKeyOwners -->

## Key Registry

All known key patterns are registered in `pkg/zefs/keys.go` via `MustRegister()`, following the same pattern as `env.MustRegister()` for environment variables. Each `KeyEntry` has a Pattern, Description, Private flag, and ValueMax.
<!-- source: pkg/zefs/registry.go -- MustRegister, KeyEntry -->

ValueMax is the bound, in bytes, of a value a plugin reads or writes under the
key through the plugin state RPCs. Zero takes those RPCs' default of one MiB
(`rpc.StateDataMax`). One key declares more: `meta/irr-data/{server}/{as-set}/{digest}`
holds a whole IRR prefix list and declares `IRRDatasetValueMax`, 12,000,000
bytes, which is 500,000 IPv4 and 500,000 IPv6 prefixes at their widest plus
the header. Its base64 form, 16,000,000 bytes, still fits one RPC message
(`rpc.MaxMessageSize`, 16 MiB) with its envelope. The bound is declared once,
on the registration: `rpc.StateDataMaxFor` reads it for the SDK and the
daemon, and `ze-plugin-engine.yang` models the largest one
([process protocol](./api/process-protocol.md), "Persistent runtime state"). The
store itself bounds no value by key.
<!-- source: pkg/zefs/keys.go -- IRRDatasetValueMax, KeyIRRDataset -->
<!-- source: pkg/plugin/rpc/state.go -- StateDataMaxFor, StateDataLargest -->

The `address-group` plugin registers two owner-only key families for chunked
RIR delegated-extended statistics. Each key family declares a `ValueMax` bound
and a trailing-slash `ListKeys` prefix constant. `KeyAddressGroupRIRChunk`
(`meta/address-group/rir/{registry}/{digest}/{index}`) uses
`AddressGroupRIRChunkValueMax` (256 KiB) and `AddressGroupRIRChunkPrefix`
(`meta/address-group/rir/`). `KeyAddressGroupRIRManifest`
(`meta/address-group/rir-current/{registry}`) uses
`AddressGroupRIRManifestValueMax` (16 KiB) and `AddressGroupRIRManifestPrefix`
(`meta/address-group/rir-current/`). The firewall holds no grant for these raw
RIR keys.
<!-- source: pkg/zefs/keys.go -- AddressGroupRIRChunkValueMax, AddressGroupRIRManifestValueMax, AddressGroupRIRChunkPrefix, AddressGroupRIRManifestPrefix, KeyAddressGroupRIRChunk, KeyAddressGroupRIRManifest -->

Hub-side fleet metric history registers three `Private: true` raw state key
families with explicit `ValueMax` bounds enforced by the history store before
`WriteKey` and before decoding bytes read back from storage:
`KeyFleetHistoryLatest` (`meta/fleet/history/latest/{name}`,
`FleetHistoryLatestValueMax` = 16 KiB), `KeyFleetHistoryShard`
(`meta/fleet/history/shard/{name}/{shard}`, `FleetHistoryShardValueMax` = 2 MiB),
and `KeyFleetHistoryDeleteIntent` (`meta/fleet/history/delete-intent/{name}`,
`FleetHistoryDeleteIntentValueMax` = 4 KiB). Each family also exports a
trailing-slash `ListKeys` prefix constant (`FleetHistoryLatestPrefix`,
`FleetHistoryShardPrefix`, `FleetHistoryDeleteIntentPrefix`) for directory
enumeration through `storage.Storage.ListKeys`.
<!-- source: pkg/zefs/keys.go -- FleetHistoryLatestValueMax, FleetHistoryShardValueMax, FleetHistoryDeleteIntentValueMax, FleetHistoryLatestPrefix, FleetHistoryShardPrefix, FleetHistoryDeleteIntentPrefix, KeyFleetHistoryLatest, KeyFleetHistoryShard, KeyFleetHistoryDeleteIntent -->

Hub-side fleet alarms register two `Private: true` raw state key families with
explicit `ValueMax` bounds enforced by the alarm writer before `WriteKey` and
before decoding bytes read back from storage: `KeyFleetAlarmDevice`
(`meta/fleet/alarm/device/{name}`, `FleetAlarmDeviceValueMax` = 256 KiB, with
trailing-slash `ListKeys` prefix `FleetAlarmDevicePrefix`) and `KeyFleetAlarmHub`
(`meta/fleet/alarm/hub`, `FleetAlarmHubValueMax` = 64 KiB).
<!-- source: pkg/zefs/keys.go -- FleetAlarmDeviceValueMax, FleetAlarmHubValueMax, FleetAlarmDevicePrefix, KeyFleetAlarmDevice, KeyFleetAlarmHub -->

Managed configuration hash-chain synchronization registers two `Private: true`
raw state key families bounded to 4 KiB each, enforced before `WriteKey` and
before strict JSON decode: `KeyManagedChainState` (`meta/managed/chain-state`,
`ManagedChainStateValueMax` = 4 KiB) on managed clients, and
`KeyManagedClientChain` (`meta/managed/client/{name}/chain`,
`ManagedClientChainValueMax` = 4 KiB, with trailing-slash `ListKeys` prefix
`ManagedClientChainPrefix`) on the hub.
<!-- source: pkg/zefs/keys.go -- ManagedChainStateValueMax, ManagedClientChainValueMax, ManagedClientChainPrefix, KeyManagedChainState, KeyManagedClientChain -->

The fleet audit trail registers four `Private: true` raw state key families
with explicit `ValueMax` limits. Each owner checks the byte limit before it
writes a key and before it decodes stored JSON:

- `KeyFleetAuditManifest` (`meta/fleet/audit/manifest`,
  `FleetAuditManifestValueMax` = 256 KiB): owned and read by `ManagedAuditStore`
  on the hub. It holds the active page list, monotonic sequence counters, and
  per-device receipt cursors.
- `KeyFleetAuditPage` (`meta/fleet/audit/page/{page}`,
  `FleetAuditPageValueMax` = 512 KiB, `FleetAuditPagePrefix` =
  `meta/fleet/audit/page/`): owned and read by `ManagedAuditStore` on the hub.
  Each page is immutable and stores up to 128 audit entries.
- `KeyManagedAuditReceipts` (`meta/managed/audit-receipts`,
  `ManagedAuditReceiptsValueMax` = 1,536 KiB): owned by the device managed
  component (`executeManagedModeChange`, `drainAuditReceipts`) and read by
  `auditReceiptOutboxHealth` for doctor reporting.
- `KeyManagedAuditIntent` (`meta/managed/audit-intent`,
  `ManagedAuditIntentValueMax` = 8 KiB): owned and reconciled by
  `executeManagedModeChange` and `recoverAuditReceiptIntent` on the device.

While a daemon runs, `handleDataKeyDelete` and `handleDataKeyUpdate` check
`zefs.IsFleetAuditProtectedKey` (which matches all four patterns plus any key
under `FleetAuditPrefix`) and refuse direct live mutation with
`fleetAuditProtectedKeyError`. Only the internal audit writers publish or
prune these keys while the daemon runs.
<!-- source: pkg/zefs/keys.go -- FleetAuditManifestValueMax, FleetAuditPageValueMax, ManagedAuditReceiptsValueMax, ManagedAuditIntentValueMax, FleetAuditPagePrefix, FleetAuditPrefix, KeyFleetAuditManifest, KeyFleetAuditPage, KeyManagedAuditReceipts, KeyManagedAuditIntent, IsFleetAuditProtectedKey -->
<!-- source: internal/component/config/storage/cli/data_rpc.go -- handleDataKeyDelete, handleDataKeyUpdate, fleetAuditProtectedKeyError -->
<!-- source: internal/component/managed/hub/audit.go -- ManagedAuditStore -->
<!-- source: internal/component/managed/audit_receipts.go -- executeManagedModeChange, recoverAuditReceiptIntent, drainAuditReceipts, auditReceiptOutboxHealth -->

`KeyEntry.Matches` is the one rule that says whether a concrete key is an
instance of a pattern: literal parts match exactly and each `{param}` matches
one or more bytes of a single path segment. `zefs.Lookup` uses it to find the
entry a concrete key instantiates (a fixed pattern equal to the key first),
and the plugin state grants in `statestore` judge a key with the same method.
<!-- source: pkg/zefs/registry.go -- KeyEntry.Matches, Lookup, ValueMaxLargest -->
<!-- source: pkg/zefs/keys.go -- registered key definitions -->

Local bootstrap credentials use `meta/auth/local/username`, `password` and
`authorized-keys`. The public-key frame holds complete OpenSSH public-key
lines; the daemon validates it before publishing the local recovery identity.
Outbound `meta/ssh/{host}/{port}/*` records select remote client credentials
and cannot authorize inbound administrative login.
<!-- source: pkg/zefs/keys.go -- KeyLocalAdminUsername, KeyLocalAdminPassword, KeyLocalAdminAuthorizedKeys -->
<!-- source: cmd/ze/hub/main_servers.go -- usersFromStore -->

Template keys use `{param}` placeholders for variable segments. The `Key()` method substitutes params and validates them (rejects empty and `..`). `Prefix()` and `Dir()` extract the fixed prefix for directory listing.

| Method | Purpose | Example |
|--------|---------|---------|
| `.Pattern` | Raw pattern string | `"meta/history/{username}/{mode}"` |
| `.Key(params...)` | Instantiate with concrete values | `KeyHistory.Key("alice", "edit")` returns `"meta/history/alice/edit"` |
| `.Prefix()` | Fixed prefix with trailing `/` | `KeyFileActive.Prefix()` returns `"file/active/"` |
| `.Dir()` | Fixed prefix without trailing `/` | `KeyFileActive.Dir()` returns `"file/active"` |

Command recall retains its line-delimited format under `KeyHistory`, with one
key per user and configuration/operational mode. The shared history owner masks
new records and legacy recall projections; contextual `set` commands use an
absolute `top set` address so their target remains resolvable after reopening.
A failed read does not become an empty snapshot or authorize overwriting it.
Publication keeps the latest completed write outcome for each mode. After
`Close` joins the worker, `LastWriteError` is the final known publication status;
before that join, no known error does not prove an outstanding write succeeded.
The shared producer also records a failed read or publication on the bounded
report bus as `doctor-cli-history-read` or `doctor-cli-history-write`. Missing
history is an empty successful read and raises no event. One event per class
per minute covers all users and modes, with no user keys or command text in
the event. Messages classify the failed operation without copying storage error
values, which may contain private data. A later successful write clears the
mode's current failure but retains the recent event. `ze show doctor` includes
these events and the existing storage checks used to diagnose recovery.
Web owners share the registered keys, with bounded in-memory per-user submission
receipts; receipts contain no command text or uploaded configuration.
An editor owner binds its own schema-aware mask before the first load or record;
`NewHistoryWithMask` refuses a missing producer. An owner without an editor uses
the process-wide command mask through `NewHistory`.
<!-- source: internal/component/cli/history.go -- NewHistory, NewHistoryWithMask, Load, Snapshot, Record, Save, Close -->
<!-- source: internal/component/cli/history_diagnostic.go -- reportHistoryReadFailure, reportHistoryWriteFailure -->

Discovery: `ze data registered` lists all public key patterns. `ze data registered <pattern>` shows details for one.

The Private flag hides a PATTERN from that listing. It is not a file mode, and
ZeFS has no per-key mode: `BlobStore.WriteFile` accepts its `perm` argument and
ignores it, and `storeFileInfo.Mode()` returns `0o444` for every entry that is
not a directory. The mode that
protects stored key material is the blob file's own. `atomicWrite` creates it
with `os.CreateTemp`, which gives 0600, and renames it into place, so the whole
store is 0600 from the moment it is created.
<!-- source: pkg/zefs/store.go -- BlobStore.WriteFile, atomicWrite -->
<!-- source: pkg/zefs/file.go -- storeFileInfo.Mode -->

The daemon's default certificate authority uses two registered keys.
`meta/ca/cert` holds the public root certificate, which an operator copies into
a peer's trust anchors. `meta/ca/key` holds the signing key and is Private.
<!-- source: pkg/zefs/keys.go -- KeyCACert, KeyCAKey -->

An eligible start using the default source creates the pair when both keys
are absent. Later starts using that source read the same pair from the owned
store. A partial pair needs explicit repair.
<!-- source: internal/component/pki/local_ca_source.go -- LocalCASource.Inspect, LocalCAInspection.Activate, inspectStoredLocalCA -->

## In-place writes

When a value changes but fits within its existing slot capacity, `flush()` uses `pwrite` to update only the changed entry and the container header, avoiding a full file rewrite.

| Condition | Write strategy |
|-----------|---------------|
| Existing entry value fits slot capacity and layout is unchanged | pwrite: entry header+data + container header CRC |
| Entry value exceeds slot capacity | Full rewrite via temp+rename |
| Entry added, regardless of container capacity | Full rewrite via temp+rename |
| Entry removed | Full rewrite (entries shift) |
| Non-unix platform | Full rewrite (no pwrite) |

After pwrite, the backing mmap is released and re-acquired so the read path sees the changes. On non-unix platforms, the in-place path falls back to full rewrite.

A selected configuration restore releases its batch through `ReleaseAtomic`.
ZeFS writes a complete private image, syncs the file, renames it onto the
canonical name and syncs the parent. If that last barrier fails, the writer
checks the inode currently at that name and fences the handle with
`ErrAtomicPublicationUncertain` rather than retrying `fsync` on a fresh
directory descriptor (Linux `errseq_t` can report 0 on a newly opened
descriptor after `EIO`). The fenced handle refuses reads and writes until
a fresh open reconciles the installed artifact.
Before encoding, ZeFS checks the full image size, including padding and frames,
against the reader's 256 MiB ceiling. An oversized batch leaves the existing
artifact in place.
If a staging write fails before publication, `Discard` restores the prior
view without touching the canonical file.

The private `meta/config/filter-restore/` keys hold the restore intent, one
manifest per pending stamp and immutable objects named by content digest. A
read of native filter state never consults them.
<!-- source: pkg/zefs/store.go -- flushInPlace, flushFull -->
<!-- source: pkg/zefs/store.go -- recoverRenamed -->
<!-- source: pkg/zefs/lock.go -- ReleaseAtomic, Discard -->
<!-- source: pkg/zefs/keys.go -- KeyConfigRestoreIntent, KeyConfigRestoreManifest, KeyConfigRestoreObject -->
<!-- source: pkg/zefs/pwrite_unix.go -- pwriteRegions -->

## Integrity checking

`zefs.Check(path)` reads a blob, validates the magic, container CRC, and each
entry's CRC32c, and returns a `CheckReport`. A failed container checksum remains
a failure even when its framing permits a bounded scan of the inner entries.
The scan reports the damaged key where recoverable, otherwise the blob path
and byte offset.

`zefs.Repair(src, dst)` reads a damaged blob and writes recoverable entries to
a new artifact. It follows intact frame boundaries and stops when a boundary
cannot be recovered; bytes resembling headers inside damaged payloads do not
become keys.

`zefs.CheckPath(path)` and `zefs.RepairPath(src, dst)` dispatch on a blob file or
a framed directory tree. On Linux and Darwin, traversal opens every source and
destination-parent component from `/` using descriptor-relative, no-follow opens.
It refuses symlinks anywhere in those paths and special files in the tree.
Ancestors are not checked for mode or owner: the tree root's own check bounds
the tree (owner decision, 2026-09-17). The tree root and its descendants
require caller ownership, directories exactly 0700 and files exactly 0600,
including when the caller is root.

Darwin's fixed `/tmp` and `/var` system aliases select `/private/tmp` and
`/private/var` directly before that walk. Their symlink entries are never
followed, and the canonical base and every supplied component remain checked.
Other platforms retain blob support and explicitly refuse tree integrity operations.

Tree checks verify one complete frame per key. Tree repair skips corrupt frames,
preserves good frames byte-for-byte in a new tree, and never changes the source.
Its private staging directory is beside the destination, outside the key tree;
publication refuses an existing destination with Linux `RENAME_NOREPLACE`,
Darwin `RENAME_EXCL`, or on FreeBSD a `linkat` or `mkdirat` claim of the target
name. Staging creation, key writes, publication and cleanup all
use retained directory descriptors, so a replaced ancestor cannot redirect them.
Files and directories are synced before publication and created with modes
suitable for reopening the live store.
Traversal is iterative and enumerates directory entries in bounded batches.
Tree depth, key count and value size have no smaller integrity-only limits than
the live writer: native path, descriptor and available-memory limits apply.
Each frame read is bounded by the opened inode's size and refuses a size change.

`zefs.MoveAside(path)` preserves a file or tree under
`<path>.replaced-<date>T<time>`. Live open is non-mutating: a blob or corrupt store
is refused rather than moved aside and replaced with empty credentials.

CLI: `ze data check`, `ze data repair --output <path>`, `ze data encode`.
Checks retain exit codes 0 for clean, 1 for corruption, and 2 for unreadable or
unsafe paths. The check and the repair open no writer on the source, so both
run beside a running daemon. Their daemon forms are `show data check`, a
local-data command answering the same rows, and `request data repair path
<file>`. On the daemon both walk the live tree under one guard that holds the
configuration and runtime-state locks (`storage.HoldWrites`), so no writer
changes the tree during the walk.

The local forms hold no lock of the daemon's, and a second process cannot take
one, so the daemon's writer runs beside their walk. That writer publishes a
key by renaming a complete staged frame over it, so an open finds the old or
the new frame, each whole. It removes a key by unlinking the frame, then
removing each ancestor directory the removal emptied. The walk lists a
directory entry, then opens it. An entry gone at its open, and on Linux a
directory removed while the walk reads it, is a key the daemon removed: the
walk carries on and names it in the report's `Vanished` list, a directory key
ending in `/`. A vanished entry was not read, so it is reported as neither
clean nor corrupt, and a check that lists one claims only the entries it read.
A repair leaves it out of the output. Any other open or read error still fails
the walk, and a frame that opens and fails its decode is still corrupt.
`ze data check` and `show data check` show each vanished key as a warning row
of kind `removed-during-check` and count it apart from the entries read;
`ze data repair` and `request data repair` list it and count it. The history
walk (`storage.CheckHistory`) does the same for a key gone at its read, and
draws no error finding from it.
Installing a repaired tree needs the daemon stopped.
<!-- source: internal/component/config/storage/cli/cmd_integrity.go -- reportVerdict, printVerdict, printRepair -->
<!-- source: internal/component/config/storage/history_check.go -- inspectHistory, HistoryRemovedDuringCheck -->
<!-- source: pkg/zefs/check.go -- Check, Repair, CheckPath, RepairPath, MoveAside, CheckReport, RepairReport, frameWalk, checkFrameTree -->
<!-- source: pkg/zefs/check_tree_unix.go -- walkFrameDirectory, prunedDirectory, vanishedKey -->
<!-- source: internal/component/config/storage/tree.go -- installBytes, treeEncoding.Remove -->
<!-- source: internal/component/config/storage/salvage.go -- HoldWrites, Salvage -->
`zefs.OpenDirectory` refuses a component it cannot open with a
`ComponentError` that carries the refused component, its parent and the whole
folder asked for, each as the absolute path the walk built, so a caller can
tell the folder itself from a folder on the path to it without reading text.
The type is declared on every platform, so a caller names it in an untagged
file even where `OpenDirectory` refuses secure traversal outright.
<!-- source: pkg/zefs/check_tree_unix.go -- OpenDirectory, walkFrameTree, repairFrameTree -->
<!-- source: pkg/zefs/component_error.go -- ComponentError -->
<!-- source: pkg/zefs/check_tree_linux.go -- RenameNoReplace -->
<!-- source: pkg/zefs/check_tree_darwin.go -- RenameNoReplace, trustedFramePath -->
<!-- source: pkg/zefs/check_tree_freebsd.go -- RenameNoReplace -->

### Integrity design decisions

- **Per-record CRC in the header, not a whole-file checksum under a key.** The
  container is itself a netcapstring, so one mechanism gives both entry-level
  pinpointing and whole-file coverage. A checksum stored as an entry would give
  neither.
- **CRC32c, not SHA-256.** The threat model is accidental corruption and bit
  rot, not an adversary rewriting the store. CRC32c is hardware-accelerated on
  arm64 and amd64.
- **In-place pwrite is not atomic, and that is the accepted trade.** A crash
  mid-write leaves corruption the CRC detects, which is a weaker durability
  guarantee than temp and rename. It is accepted because detection plus
  `Repair` is a recovery path, and because it finally uses the capacity design
  the format was built for.
- **The container CRC is written twice.** It covers the entry bytes, so it
  cannot be known before they exist. The encoder writes a placeholder, writes
  the entries, then patches the CRC.
- **Repair never writes over the source.** The caller keeps the damaged file
  for a post-mortem.
<!-- source: pkg/zefs/store.go -- flushInPlace, flushFull, container CRC patching -->
<!-- source: internal/component/config/storage/cli/cmd_integrity.go -- check, repair and encode commands -->
<!-- source: internal/component/config/storage/open.go -- Open, Create -->

## Runtime state through statestore

Runtime state uses the daemon's shared store handle through
`internal/core/statestore`, which declares the `Storage` contract the config
storage component implements, with registered keys from `pkg/zefs/keys.go`.
Plugins persist through the daemon rather than opening another store.
`Put` retains its best-effort no-store result for unwired callers; operations
that require acknowledged persistence use the state RPC contract.

The appliance imports its `database.zefs` seed explicitly into `database/` on
first boot and retires the seed only after verification. Persistent runtime
state then lives in framed keys under that tree. See
[Storage backends](storage-backends.md) for ownership, import recovery and the
live-store contract.
<!-- source: internal/core/statestore/statestore.go -- Put, Get, SetStore -->

The fs-persistence guard rejects blob-constructor calls and function references
in runtime code, including core packages and test harnesses. It recognizes
`Open`, `OpenIn`, `OpenFileIn`, `Create` and `CreateIn` through normal, aliased
and dot imports of `pkg/zefs`. Only config storage and declared artifact
producers are exempt from this rule. Raw-write exemptions do not permit blob
constructors, and an exemption counts as used only when it suppresses a finding.
<!-- source: internal/le/arch/fspersistence/fspersistence.go -- ScanFile, check, CheckCheckout -->

## Implementation

Reference implementation: `pkg/zefs/` in the ze repository.
<!-- source: pkg/zefs/store.go -- BlobStore, Create, Open -->
<!-- source: pkg/zefs/lock.go -- ReadLock, WriteLock -->
<!-- source: pkg/zefs/tree.go -- in-memory tree representation -->
<!-- source: pkg/zefs/check.go -- Check, Repair, CheckReport, RepairReport -->
<!-- source: pkg/zefs/pwrite_unix.go -- pwrite for in-place writes -->
<!-- source: pkg/zefs/pwrite_other.go -- pwrite fallback for non-unix -->
<!-- source: pkg/zefs/file.go -- file-level operations -->
