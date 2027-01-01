# Plugin CLI Modes

Plugins have four distinct operating modes with different input/output formats.

## Offline flag completion

A command registers its flags through `registry.RegisterCommandFlags`, by the
exact path the operator types after `ze`: an offline subcommand
(`exabgp plugin`) and a command whose local handler reads a flag
(`show data cat --path <store>`) alike. A tool with two spellings declares
its flags under each, because the match is exact (`bgp decode` and
`show bgp decode`, `yang tree` and `show yang tree`), and completion offers
only the flags the typed path declares. A rendering flag is declared
nowhere: `| json` renders the answer. Each `FlagSpec` declares its name,
description, and `ValueHint`. `FlagValueNone` means a switch. `FlagValueText`
consumes a value without suggesting candidates. `FlagValueFamily` and
`FlagValueFile` consume values from their named sources. This one declaration
also tells the dispatcher's tail judgment which flag takes the word after it
(`FlagSpec.TakesValue`; `commands.md`, "Per-command declarations").
<!-- source: internal/component/command/registry/flags.go -- FlagSpec, FlagSpec.TakesValue, RegisterCommandFlags, CommandFlag -->

Completion removes registered flags and consumed values before it resolves a
command path. Both `--name value` and `--name=value` retain the command's flag
inventory after the value. The internal `completion flag-value` query receives
completed words followed by the current token, including an empty token.
It returns the current value hint as one completion record, or no record when
the current token is not a registered value.
<!-- source: internal/plugins/completion/flags.go -- flagContext, flagValue, writeFlags -->

## Modes Overview

| Mode | Invocation | Input Format | Use Case |
|------|------------|--------------|----------|
| **CLI Mode** | `ze plugin <name> --nlri <hex>` | Flag value or `-` for stdin | Direct user invocation |
| **Engine Decode Mode** | `ze plugin <name> --decode` | Decode commands on stdin/stdout | Engine decode delegation |
| **Engine Mode** | `ze plugin <name>` | YANG RPC over TLS connect-back | Engine-plugin communication |
| **Query Mode** | `ZE_PLUGIN_MODE=declare ze plugin <name>` | No input: one environment variable | Read what a plugin declares, with no daemon |
<!-- source: internal/component/bgp/cli/cmd_plugin.go -- plugin CLI dispatch -->
<!-- source: internal/component/plugin/cli/main.go -- Run, answerQuery -->

## Design Principle

**CLI mode is for humans. Engine mode is for machines.**

- CLI mode: Simple, direct input. No protocol framing.
- Engine decode mode: stdin/stdout decode commands for one decoder process.
- Engine mode: full YANG RPC protocol over the plugin hub TLS connection.
- Query mode: one Stage 1 declaration on stdout, and none of a live start's work.

## Plugin Features

Plugins declare what decode features they support via `--features`:

```bash
ze plugin bgp-nlri-evpn --features
# Output: nlri

ze plugin bgp-hostname --features
# Output: capa yang

ze plugin bgp-gr --features
# Output: capa

ze plugin bgp-rib --features
# Output: yang
```

### Feature Matrix

| Plugin | --capa | --nlri | Notes |
|--------|--------|--------|-------|
| bgp-hostname | yes | no | FQDN capability (code 73) |
| bgp-gr | yes | no | Graceful Restart (code 64) |
| bgp-nlri-evpn | no | yes | l2vpn/evpn NLRI |
| bgp-nlri-flowspec | no | yes | ipv4/flow, ipv6/flow NLRI |
| bgp-rib | no | no | YANG only |
| bgp-rr | no | no | No decode features |
<!-- source: internal/component/plugin/registry/ -- plugin registration, Features field -->

### Feature Names

- `nlri` - Decode NLRI from UPDATE message (`--nlri <hex>`)
- `capa` - Decode capability from OPEN message (`--capa <hex>`)
- `yang` - Output YANG schema (`--yang`)

## CLI Mode (`--nlri` / `--capa`)

For direct command-line use. Takes raw hex input, outputs decoded result.

### NLRI Plugins (`bgp-nlri-evpn`, `bgp-nlri-flowspec`)

```bash
# JSON output (default)
ze plugin bgp-nlri-evpn --nlri 02210001252C37370001...

# Text output
ze plugin bgp-nlri-evpn --nlri 02210001252C37370001... --text

# From stdin
echo "02210001252C..." | ze plugin bgp-nlri-evpn --nlri -

# With family context (flowspec)
ze plugin bgp-nlri-flowspec --nlri 0718... --family ipv4/flow
```

### Capability Plugins (`bgp-hostname`, `bgp-gr`)

```bash
# JSON output (default)
ze plugin bgp-hostname --capa 07726f7574657231...

# Text output
ze plugin bgp-hostname --capa 07726f7574657231... --text

# From stdin
echo "07726f7574657231..." | ze plugin bgp-hostname --capa -
```

### Unsupported Features

Standard error when requesting unsupported decode type:

```bash
ze plugin bgp-hostname --nlri 02210001252C...
# stderr: error: plugin 'bgp-hostname' does not support --nlri (available: --capa)
# exit code: 1

ze plugin bgp-nlri-evpn --capa 07726f7574657231...
# stderr: error: plugin 'bgp-nlri-evpn' does not support --capa (available: --nlri)
# exit code: 1
```

`--yang` on a plugin that returns no YANG module of its own is refused the
same way, and never falls through to engine mode:

```bash
ze plugin bgp-adj-rib-in --yang
# stderr: error: plugin 'bgp-adj-rib-in' declares no YANG module, so --yang has nothing to print
#         --yang prints the YANG module a plugin returns as its own, and this plugin returns none
#         fix: ze plugin bgp-adj-rib-in --help
# exit code: 1
```

The fix names `--features` when the plugin declares features, and `--help`,
which lists the flags the plugin accepts, when it declares none:
`bgp-adj-rib-in` declares none, and `--features` prints nothing for it.
<!-- source: internal/component/plugin/cli/cli.go -- runPlugin, noYANGError -->
<!-- test: internal/component/plugin/cli/cli_test.go TestRunPlugin_YANGFlagWithoutModuleRefuses, TestRunPlugin_FeaturesFlagPrintsNothingWithoutFeatures, TestRunPlugin_YANGFlagPrintsModule -->

A plugin that works only inside the daemon (`RunsInProcessOnly`) and registers
no CLI handler refuses every flag and the engine mode the same way:

```bash
ze plugin mrt
# stderr: error: plugin 'mrt' cannot run as a process of its own
#         it uses state that only the ze daemon holds, so it works only inside the daemon
#         fix: bus { endpoint mrt { internal mrt; } }
# exit code: 1
```

When an `external` block runs that command, the fix names the block's own
endpoint, and the daemon relays the three lines to its log. Query mode
(`ZE_PLUGIN_MODE=declare`) still answers for such a plugin, because it starts
nothing.
<!-- source: internal/component/plugin/cli/main.go -- Run, inProcessOnlyError -->
<!-- test: internal/component/plugin/cli/main_test.go TestRunRefusesAnInProcessOnlyPluginWithItsFix, TestQueryModeAnswersForAnInProcessOnlyPlugin -->
<!-- test: internal/component/plugin/all/cli_handler_real_test.go TestInProcessOnlyPluginsSayWhyTheyStop -->

### Output Formats

**JSON (default):**
```json
[
  {
    "code": 2,
    "parsed": true,
    "name": "MAC/IP advertisement",
    ...
  }
]
```

**Text (`--text` flag):**
```
MAC/IP advertisement rd=1:37.44.55.55:1 mac=FC:15:B4:78:7B:8F
```

### CLI Flags

| Flag | Type | Description |
|------|------|-------------|
| `--nlri <hex\|->` | string | Decode NLRI, output JSON (use `-` for stdin) |
| `--capa <hex\|->` | string | Decode capability, output JSON (use `-` for stdin) |
| `--text` | bool | Output human-readable text instead of JSON |
| `--family <fam>` | string | Address family context (flowspec only) |
| `--features` | bool | List supported decode features |
| `--yang` | bool | Output YANG schema |
<!-- source: internal/component/bgp/cli/cmd_plugin.go -- CLI flag parsing, --nlri, --capa, --text -->

## Engine Decode Mode (`--decode` flag)

For engine decode delegation. Engine calls plugin with `--decode` flag and sends
protocol commands on stdin like `decode nlri l2vpn/evpn <hex>`.

### Invocation

```bash
# Started by engine's decode.go
ze plugin bgp-nlri-evpn --decode
# Then receives: decode nlri l2vpn/evpn <hex>
# Responds: decoded json [...]
```

## Engine Mode (no flags, no args)

For engine-plugin communication. The process manager starts the plugin with
`ZE_PLUGIN_*` environment variables, then the plugin connects back to the
hub TLS listener and speaks newline-framed YANG RPC.

### Invocation

```bash
# Started by engine with ZE_PLUGIN_* env vars
ze plugin bgp-nlri-evpn
```

### Protocol

Uses the plugin process protocol:

```
# Plugin declares its registration
#1 ze-plugin-engine:declare-registration {"families":[{"name":"l2vpn/evpn","mode":"both"}]}

# Engine responds
#1 ok
```

See `docs/architecture/api/process-protocol.md` for the full protocol.

## Query Mode (`ZE_PLUGIN_MODE=declare`)

For reading what a plugin declares. The process starts, and it knows that it is
interrogated rather than started.

### Invocation

```bash
ZE_PLUGIN_MODE=declare ze plugin bgp-rib
# stdout: #1 ze-plugin-engine:declare-registration {"commands":[...],"pipes":[...]}
# exit code: 0
```

### Carrier

The mode is carried by the `ze.plugin.mode` environment variable, read as
`ZE_PLUGIN_MODE`. An external plugin is started as a shell-quoted run string, so
a forker cannot append a flag to it, and the environment block is the one
carrier that string cannot swallow. `declare` is the only value the mode takes.
Any other value, and an absent variable, is a live start.
<!-- source: pkg/plugin/sdk/sdk.go -- EnvPluginMode, ModeDeclare, QueryModeRequested -->

The run string is given to `/bin/sh -c`, by the query and by the daemon's live
start, so a plugin the daemon can start is startable by the query. A host with
no shell starts neither: the query row reads `unstartable` and its reason names
the shell, and `ze doctor` reports the same dependency under
`doctor-plugin-shell-missing`.
<!-- source: internal/component/plugin/shell.go -- Shell, ShellAvailable -->
<!-- source: internal/component/plugin/declarations.go -- unstartableOutcome -->

Ze starts an external plugin's program in this mode for four requests:

| Request | Where it runs |
|---------|---------------|
| `ze show plugin conformance run '<run string>'` | In the process you typed it in, with no daemon |
| `request plugin conformance name <endpoint>` | In a running daemon, for a plugin its configuration declares |
| `show plugin declarations config <file>` | In a running daemon, or in your own process with no daemon |
| Any other command that parses a config with no daemon | In your own process, because the config may need the schema the plugin declares |

With no daemon, one run of `show plugin declarations config <file>` serves both
needs. The config reader runs each program for its schema, and the row of the
plugin is built from what that same run answered. A program that gave no
declaration keeps its row, with the cause. An interrupt stops the program with
the command. A plugin the `ze` binary carries is answered from its registration
in every case.
<!-- source: internal/component/plugin/declarations.go -- configuredDeclarationRow, declarationRowOf, QueryDeclaration -->
<!-- source: internal/component/plugin/conformance/request.go -- the daemon conformance request -->

### The answer

The answer is the Stage 1 `declare-registration` message, in the protocol's own
newline framing, written to stdout instead of to the hub connection. It carries
the commands and the pipe aliases the plugin declares. One message in one
format: a reader parses the framed line and ignores every other line, so a
banner or a log line does not corrupt the answer.

A plugin that declares no command and no pipe still writes the line, with an
empty declaration. "Declared nothing" and "sent nothing" are different answers,
and a reader that cannot tell them apart reports a working plugin as silent.

### Inertness

For a plugin the ze binary carries, inertness is unreachability rather than a
promise. `Run` looks the plugin up in the registry and answers from that
registration, so `CLIHandler` is never called and no plugin code runs at all: no
data initialization, no connection, no bind, no listener, no timer. The query
process reads no hub variable and opens no connection, so it joins no hub.

For a plugin binary ze does not carry, the same guarantee is bought by adopting
`sdk.RunOrDeclare(declaration, activate)`: the declaration and the activation
function are separate arguments, and the mode returns before `activate` is
called, so the plugin's side-effecting code is unreachable under a query. What
the plugin's `main` does ABOVE that call is outside the guarantee. A plugin that
adopts neither route runs its live start under a query, and the reader records
it as having sent nothing. For third-party code this is enforcement for adopters
and convention for everyone else.
<!-- source: pkg/plugin/sdk/sdk_query.go -- RunOrDeclare -->

## Why Four Modes?

### CLI Mode Benefits

- **Simple invocation**: No need to know the API protocol
- **Pipeline friendly**: Works with standard Unix tools
- **Self-documenting**: `--help` shows all options
- **Discoverable**: `--features` shows what plugin can do

### Engine Decode Mode Benefits

- **Stateless delegation**: Engine delegates decode to plugin
- **Protocol-based**: Consistent request/response format for decode delegation

### Engine Mode Benefits

- **Multiplexed**: Single process handles multiple requests
- **Stateful**: Can maintain state across requests
- **Bidirectional**: Engine can send config, receive events
- **Lifecycle managed**: Engine handles respawn, backpressure
<!-- source: internal/component/plugin/server/ -- plugin process management -->

### Query Mode Benefits

- **No daemon**: the declarations of the plugins the binary carries are readable with nothing running, and the conformance check reads an external program's
- **Inert**: no plugin code runs for a plugin the ze binary carries
- **One format**: the answer is the Stage 1 message the engine already receives

## Implementation Pattern

Plugins implement using type-specific flags (`--nlri` or `--capa`):

```go
func cmdPluginFoo(args []string) int {
    fs := flag.NewFlagSet("plugin foo", flag.ExitOnError)
    decodeMode := fs.Bool("decode", false, "Engine decode protocol mode")
    nlriHex := fs.String("nlri", "", "Decode NLRI hex (- for stdin)")
    textOutput := fs.Bool("text", false, "Output text instead of JSON")
    features := fs.Bool("features", false, "List supported features")
    fs.Parse(args)

    // Features query
    if *features {
        fmt.Println("nlri yang")
        return 0
    }

    // CLI mode: --nlri <hex>
    if *nlriHex != "" {
        hex := *nlriHex
        if hex == "-" {
            hex = readLineFromStdin()
        }
        return runCLIDecode(hex, *textOutput)
    }

    // Unsupported feature check
    if capaHex != "" {
        fmt.Fprintln(os.Stderr, "error: plugin 'foo' does not support --capa (available: --nlri)")
        return 1
    }

    // Engine decode mode
    if *decodeMode {
        return runDecodeProtocol()
    }

    // Engine mode
    return runEngineMode()
}
```

## Decode Command Plugin Invocation

The `ze bgp decode` command supports three plugin invocation modes based on naming syntax.

### Syntax Overview

| Syntax | Mode | Execution | Use Case |
|--------|------|-----------|----------|
| `name` | Fork | Subprocess (`ze plugin <name> --decode`) | Default, with in-process fallback |
| `ze.name` | Internal | Goroutine + io.Pipe | Engine-style API, no fallback |
| `ze-name` | Direct | Synchronous in-process | CLI decode, tests, fastest |
| `/path/to/bin` | Fork | External binary with `--decode` | Custom decoders |
| `/path/to/bin --args` | Fork | External binary with args + `--decode` | Custom decoders with options |
<!-- source: internal/component/bgp/format/decode.go -- decode dispatch, fork/internal/direct modes -->

### Examples

```bash
# Fork mode: subprocess (default)
ze bgp decode --plugin bgp-nlri-flowspec --nlri ipv4/flow 0501180a0000

# Internal mode: goroutine + pipe
ze bgp decode --plugin ze.bgp-nlri-flowspec --nlri ipv4/flow 0501180a0000

# Direct mode: synchronous in-process (fastest)
ze bgp decode --plugin ze-bgp-nlri-flowspec --nlri ipv4/flow 0501180a0000

# Fork mode: external binary
ze bgp decode --plugin /usr/local/bin/my-decoder --nlri ipv4/custom abc123

# Fork mode: external binary with arguments
ze bgp decode --plugin "/usr/local/bin/my-decoder --verbose --format yaml" --nlri ipv4/custom abc123
```

### Mode Comparison

| Aspect | Fork | Internal | Direct |
|--------|------|----------|--------|
| Process | New process | Same process | Same process |
| Concurrency | OS-level | Goroutine | None (blocking) |
| Communication | stdin/stdout decode protocol | Go io.Pipe | Function return |
| Isolation | Full | Memory shared | Memory shared |
| Speed | Slowest | Medium | Fastest |
| Fallback | In-process retry | None | None |
<!-- source: internal/component/bgp/format/decode.go -- fork/internal/direct mode dispatch -->

### External Plugin API Contract

External plugins (paths containing `/`) must:

1. Accept `--decode` flag (appended after any user-provided arguments)
2. Read protocol commands from stdin: `decode nlri <family> <hex>`
3. Write responses to stdout: `decoded json <json>`

**Example external decoder:**

```bash
#!/bin/bash
# /usr/local/bin/my-decoder --decode
# Receives: decode nlri ipv4/custom abc123
# Returns: decoded json {"custom": "data"}

while read -r line; do
    if [[ "$line" == decode\ nlri\ * ]]; then
        echo 'decoded json {"custom": "parsed"}'
    fi
done
```

### Path Arguments

When specifying a path with arguments, use quotes:

```bash
# Arguments are passed before --decode
ze bgp decode --plugin "/opt/decoder --verbose --format json" --nlri ...

# Executes: /opt/decoder --verbose --format json --decode
# Then sends: decode nlri <family> <hex>
```

Arguments are split by whitespace. The `--decode` flag is always appended last.

### Error Handling

| Syntax | On Unknown Plugin |
|--------|-------------------|
| `ze.unknown` | Error: "internal plugin 'unknown' not registered" |
| `ze-unknown` | Error: "direct decoder 'unknown' not available" |
| `unknown` | Try subprocess -> fallback to direct -> nil |
| `/missing/path` | Process spawn fails, returns nil |
<!-- source: internal/component/bgp/format/decode.go -- error handling per mode -->

## Native installation commands

The bare `ze install` command dispatches to the default registered by the local
plugin (host initialization and systemd service setup). Bare `ze uninstall` is
refused and names both explicit forms: `ze uninstall version <release>` to
remove one installed release and `ze uninstall all` to remove every installed
release, the launcher, and the service while preserving `/etc/ze`. Help and
unknown targets do not call the default. Offline options reach the target's
flag parser. The launcher script at `<prefix>/bin/ze` handles file operations
(`ze install release <tarball>`, `ze uninstall version <release>`, and `ze
uninstall all`) and delegates verification, daemon/lock checks, and service
management to the installed `ze` binary.
<!-- source: internal/core/subdispatch/subdispatch.go -- RegisterDefault, Dispatch, usage -->
<!-- source: internal/plugins/local/register.go -- init -->
<!-- source: internal/core/installlayout/layout.go -- LauncherScript, PrefixFromBinary, ListVersions -->

The install registry also holds the bootstrap and service owners. The init
plugin registers the bootstrap callback. The systemd plugin registers service
availability, preflight, running-state, active-executable, stop, and removal
callbacks. A successful stop returns the installation and recovery operations
bound to the prior service state. The local plugin invokes those registrations
without importing either sibling plugin.

Linking the install package does not make `install` a command. The init plugin
is always linked and imports it for the bootstrap seam alone, so the `install`
root is registered by the first action a feature adds (`Register` or
`RegisterDefault`), never from the package's `init`. A build that links no
install action, such as `ze-stripped`, answers `unknown command: install`.
<!-- source: cmd/ze/install/native.go -- NativeService, RegisterBootstrap, RegisterService -->
<!-- source: cmd/ze/install/register.go -- registerRoot -->
<!-- source: internal/plugins/init/register.go -- init -->
<!-- source: internal/plugins/systemd/register.go -- init -->

Native installation (`ze install`) selects `/usr/local` unless `--prefix`
supplies another absolute prefix. Go `ze install` no longer copies or replaces
any executable: release versions arrive by extracting a release tarball or via
`ze install release <tarball>` through the launcher (which runs `ze install
verify-release` first when a `ze` is installed, and extracts into the launcher's
own prefix). The launcher follows the symbolic links that lead to it, so its
prefix is the one the real file stands in. When no version is installed, nothing
can check the signature: the launcher says that the archive was not verified and
installs it. It refuses `/` and `/usr`, which belong to the distribution, and a
prefix whose marker names a package manager. A marker that is empty, unreadable or
names anything else is refused too, in the words of
`installlayout.InstallMethod`. The launcher reads a symbolic link through, as
that function does.

The launcher first copies the archive and its signature files into
`<prefix>/bin/.ze-installing-<pid>`, which only the caller can enter, and both
the check and the extraction read that copy. Another user who can write the
original therefore cannot change it between the two. The copy is not in the Ze
home, because the `ze` account owns that directory. The archive is extracted into
`<prefix>/lib/ze/.installing-<pid>` under umask 022, written to disk with `sync`,
and then renamed, so an interrupted extraction is never chosen as a version. The
next `ze install release` deletes such a leftover once the process that made it
has ended.

The version is staged in the Ze home because a rename needs one file system. The
launcher is not taken from there, because the `ze` account could change it and
root runs it: it is extracted from the private copy into the private directory,
and renamed from there. The launcher in place stays when the archive holds none,
and when any installed release, hidden ones included, is newer than the archive.
An older launcher could lack the exit status contract below.

A version of the same number is renamed to `.replaced-<release>.<pid>` before the
new one takes its name. A stop between the two renames leaves neither visible, so
every start of the launcher puts such a version back when its release is absent
and its process has ended. This happens before the launcher looks for versions,
so the next install still has a program that verifies the archive.

A version stays hidden while the process number in its name is in use, or when the
caller may not write the Ze home. The launcher then runs the newest visible
version. It prints the `mv` command that puts the newest hidden one back in three
cases: as a warning when that one is newer than the version it runs, and as a
refusal when no version is visible or `ZE_VERSION` names a hidden release. The
warning belongs to a start alone, so `install release` and the removals do not
print it. An install deletes a `.replaced-` directory only when its release is
installed and its process has ended.

When a step fails, the launcher says what is installed now. A directory it cannot
write gets the `sudo` command only when a permission is missing, and otherwise the
command that shows the file system. A failed rename of the version changes
nothing. If the old version cannot be renamed back either, the message holds the
`mv` command. If only the launcher cannot be placed, the version is installed and
the message holds the command that installs both again.

The launcher refuses to install or remove when its Ze home is reached through a
symbolic link, because the versions there can belong to another launcher. It
still runs them.
<!-- source: internal/core/installlayout/launcher.sh -- read_install_method, copy_archive, stage_launcher, place_release, restore_replaced, find_hidden, warn_hidden_version, clear_leftovers, refuse_linked_home -->

An archive is the only source of the program files. `ze install` and `ze install
local` therefore refuse a prefix that holds no executable launcher or no
runnable version, before they change the host. The refusal names each missing
path and the `tar` command that places an archive under that prefix. A dry run
prints the same refusal after the selected paths and exits 0. `ze install` also refuses symlink
paths on the launcher, Ze home, or configuration directory, package ownership
markers (resolved via `installlayout.PrefixFromBinary` for both `<prefix>/bin/ze`
and `<prefix>/lib/ze/<release>/ze`), and conflicting services before
initializing absent state or updating the service. A fresh private store
contains prompted credentials and a loopback SSH listener, without discovered
host interfaces, so it asks no interface question: `ze init --confirm` has no
counterpart there. An existing store is retained.
<!-- source: internal/plugins/local/placement.go -- requirePlacedZe, placementFix, placementNote -->
<!-- source: internal/plugins/local/native.go -- nativeRuntime.install, selectNativeTarget, nativeTarget.preflight, nativePath, packageOwnership -->
<!-- source: internal/plugins/local/versions.go -- RunInstallVerifyRelease, RunUninstallVersion, RunCheckUninstallVersion -->
<!-- source: internal/plugins/init/main.go -- runInstallInit, runInitPublishedProfile -->

On a running systemd host, the service owner records the selected service's
active state before service setup. A compatible administrator unit and its
drop-ins are retained. A previously inactive service remains inactive. If a
service install fails after stopping an active service, recovery resumes the
service that was previously active. A fresh unit uses `BuildUnitFile`, writing
`ExecStart` for the launcher `<prefix>/bin/ze` (mapping a running
`<prefix>/lib/ze/<release>/ze` back to `<prefix>/bin/ze`). On standalone
`/usr/local` installs (never on `/usr` package installs), the unit adds
`ReadWritePaths=<prefix>/lib/ze` alongside `ProtectSystem=true`, and
`ze install systemd` transfers ownership of `<prefix>/lib/ze` and its version
directories to `ze:ze` after creating the `ze` account so automatic updates
can stage new version directories without root. `UnitSpec.LoadKernelModulesPreStep`
is an explicit fail-closed opt-in (false by default, and ignored whenever
`WritableZeHome` is non-empty) set only by `PackageUnitContent` for root-owned
`/usr` `.deb`/`.rpm` package installs: when enabled with empty `WritableZeHome`,
`BuildUnitFile` emits `ExecStartPre=+<binary> kernel module load` and a
matching `ExecReload=+<binary> kernel module load` line before SIGHUP (derived
from `KernelModuleLoadCommand`), leaving `User=ze`, `Group=ze`,
`privilege.DaemonCapabilities()`, and `NoNewPrivileges=true` unchanged. A
package unit has no `ReadWritePaths`: root owns everything under `/usr/lib/ze`,
and user `ze` writes nothing there, with VPP or without it.
Standalone `/usr/local` units omit the root pre-step so a `ze`-writable version
tree is never executed as root. From the same single source (`vppunit.go`),
`ze install systemd` (and Linux packages) also install `ze-vpp@.service`,
`50-ze-vpp.rules` (authorizing user `ze` to manage `ze-vpp@<YY.WW.DR>.service`
instances via polkit), `ze-vpp.conf` (`tmpfiles.d`), and `/dev/vhost-net`
udev/tmpfiles ACL configuration without granting broad `/dev/vfio` access. Generated `ze.service` units
set `TimeoutStopSec=90` (derived from `rpc.DrainCeilingSeconds +
rpc.DrainTeardownMarginSeconds`: 60 s drain ceiling plus 30 s teardown margin)
and `KillMode=mixed` so systemd sends `SIGTERM` to `ze` alone rather than
killing external plugins before the drain runs, while still sending `SIGKILL`
to the whole cgroup on timeout. `ze doctor` inspects systemd's effective unit and ordered drop-ins via a single
bounded 12-property `systemctl show` call (2 s timeout, 64 KiB cap) covering
`LoadState`, `FragmentPath`, `DropInPaths`, `ExecStart`, `User`, `Group`,
`TimeoutStopUSec`, `KillMode`, `Restart`, `SuccessExitStatus`,
`RestartForceExitStatus`, and `RestartPreventExitStatus`. It merges
`FragmentPath` and ordered `DropInPaths` through `parseServiceUnitInto` (parsing
`ExecStartPre`, `ExecStart`, `ExecReload`, `ReadWritePaths`, `WorkingDirectory`,
`Environment=ZE_CONFIG_DIR`, `User`, and `Group`) to check `ExecStartPre`,
`ExecStart`, `ExecReload`, `User`, `Group`, `/usr/local/bin/ze` shadow
warnings, stop settings (`doctor-service-stop` if `TimeoutStopUSec` is below
90 s or `KillMode` is not `mixed`), and restart policy (`doctor-service-restart`),
while reporting bounded query failures under `doctor-service-query` and honoring
`LoadState=masked` without unmasking. Without a service manager, or with
`--no-service`, installation prints the foreground start command.
<!-- source: internal/plugins/systemd/unit.go -- UnitSpec, BuildUnitFile, KernelModuleLoadCommand, stopTimeoutSeconds, stopKillMode -->
<!-- source: internal/plugins/systemd/doctor.go -- checkServiceInstall, systemctlShowUnit, parseServiceUnitInto, checkServiceExecutable, checkServiceStop, checkServiceStopOutput -->
<!-- source: internal/plugins/systemd/register_doctor_codes.go -- codeDoctorServiceQuery -->
<!-- source: internal/plugins/systemd/native.go -- nativeService.Available, nativeService.Preflight, nativeService.Running, nativeService.ActiveExecutable, nativeService.Stop, nativeService.installSelected, nativeStoppedService.Restore -->
<!-- source: internal/plugins/local/native_replace.go -- nativeRuntime.recoverInstall -->
<!-- source: internal/plugins/local/native.go -- nativeRuntime.selectedService, nativeRuntime.install -->

Service trust rules separate root-owned entry points from the writable Ze home.
Unit files, drop-ins, the launcher `<prefix>/bin/ze`, and every directory above
`<prefix>/lib/ze` require root ownership. Under `<prefix>/lib/ze` (the Ze home
and every version directory and binary inside it), the owner may be `root` or
the `ze` service user; any other owner is refused, naming the path and its
owner. Symlinks and group or other write permissions (`0o022`) are refused
everywhere before bootstrap, service stop, or unit installation. Foreground
installation with `--no-service` retains support for a user-owned prefix.
Explicit `ze install systemd` applies the same trust guard.
<!-- source: internal/plugins/systemd/native_trust.go -- nativeService.trustedExecutable, nativeService.trustedVersionTree, nativeService.trustedNodeWithPolicy, nativeService.verifyRootOwnedPackageInstall -->
<!-- source: internal/plugins/systemd/native.go -- nativeService.Preflight -->
<!-- source: internal/plugins/systemd/cmd_install.go -- serviceRuntime.cmdInstall, serviceRuntime.chownZeHome -->

Preflight reads systemd's effective load state, fragment and ordered drop-in
paths. Runtime units, masks, unsupported effective fragments and orphan
unit-specific drop-ins refuse installation. Compatible global tuning remains
supported. Indirect environment files, environment removal, root or mount
overrides, arbitrary execution hooks (`ExecStartPre`, `ExecStartPost`,
`ExecCondition`, `ExecStop`, `ExecStopPost`, or privileged `ExecReload`) and
alternate configuration arguments refuse the native path before mutation. Ze's
exact `KernelModuleLoadCommand` pre-step (`ExecStartPre=+` and first
`ExecReload=+` before SIGHUP) is admitted only for verified root-owned `/usr`
package installs (`/usr/bin/ze` with root-owned `/usr/lib/ze` and no
`ReadWritePaths`), never for `/usr/local` standalone installs. Their
administrator policy remains unchanged.
<!-- source: internal/plugins/systemd/native_unit.go -- nativeService.effectiveUnit, validateNativePolicy, admitsKernelModulePreStep -->
<!-- source: internal/plugins/systemd/native.go -- nativeService.compatibleUnit -->
<!-- source: internal/plugins/systemd/vppunit.go -- VPPSetupLayout, BuildVPPUnitFile, BuildVPPPolkitRule, BuildVPPTmpfiles, BuildVPPVhstUdevRule -->
<!-- source: internal/plugins/systemd/doctor.go -- parseServiceUnit -->

Complete removal (`ze uninstall all`) never stops a running service. It checks
`NativeService.Running()` and the store lifetime lock (`AcquireMaintenance`)
before making any change: while `ze.service` is active it refuses, leaves the
service and all files untouched, and prints `sudo systemctl stop ze.service` on
its last line; while a manual daemon holds the store lock of this prefix it
refuses with the stop command. Once stopped, Go stops any active
`ze-vpp@<release>.service` instances, returns any cards recorded under
`/run/ze-vpp-cards`, removes `ze.service`, `ze-vpp@.service`, the polkit/tmpfiles/udev
VPP files, and `/run/ze-vpp`, `/run/ze-vpp-cards`, `/var/log/ze-vpp`, preserving
`/etc/ze` and the service account unless `--purge` is passed (in which case
`/etc/ze` is removed and `NativeService.PurgeAccount` removes the `ze` user and
group last), and the launcher removes
every version directory (atomically renamed to `.removing-*` first) and then
itself. The launcher deletes only its own prefix, so `--prefix` defaults to the
one the running version is installed under. A version refuses any other prefix and
names the launcher to run instead. A prefix typed through a symbolic link is
refused with the command for the directory the link leads to. A prefix that a
package owns, and `/` or `/usr` in any case, is refused with a package manager
command. When the launcher was started through a symbolic link, the removal
deletes the real launcher and leaves the link.

`--no-service`, and a host where systemd does not answer, leave the unit alone.
The removal then asks `NativeService.UnitStarting()`, which reads the unit files
and their drop-ins from disk, and refuses when one starts this installation. The
fix is the removal without `--no-service`, or in a chroot the command that
disables and deletes the unit.

A host has one `ze.service`, and it can start the Ze of another prefix. The
service check then answers `install.OtherInstallationError` before it judges the
unit. `ze uninstall all` and `ze install` refuse, say which installation owns the
service, and print this prefix's own launcher with the same command and
`--no-service`. `UnitStarting` answers no unit for this prefix, so that command
goes on and leaves the service alone.
<!-- source: cmd/ze/install/native.go -- OtherInstallationError -->
<!-- source: internal/plugins/systemd/native.go -- nativeService.Preflight, nativeService.startedProgram -->

The removal also deletes what a stopped self-update left (`.staging-*` and
`.update-archive-*`), because no daemon runs by then. When a file that is not a
version keeps the Ze home, the launcher names it and still exits 0.

The launcher deletes on one answer alone: exit status 10
(`installlayout.ExitRemovalComplete`), which `ze uninstall all` returns after a
real removal. Success also answers a dry run, a request for help and a removal by
a version older than this contract, so on success the launcher deletes nothing and
prints no command that deletes files. For an operator who did ask for the
removal, it says to check that the service is gone and then to run
`ze uninstall version <release>` for each release, and to delete the launcher file
last. The launcher never reads the program's flags. A binary outside any version
directory was started by no launcher, so its removal exits 0 and prints the
command that deletes the files.

The reverse pairing exists because a self-update places a version and keeps the
launcher, and a launcher older than the contract deletes on success. On its
`uninstall all` call alone, the launcher therefore sets `ZE_REMOVAL_REPORT` to
the status it waits for. A program in a version directory that does not find that
value refuses `ze uninstall all`, its dry run and its help. When the launcher file
is the one this program carries and can be executed, the program was started by
its own path, and the fix is to run that launcher. Otherwise the fix is the command that extracts an
archive of this release or newer and so replaces the launcher. The
program clears the variable when it reads it, so nothing it starts inherits it.

Single-version removal (`ze uninstall version <release>`) refuses only
a version used by a running daemon (checked via `AcquireMaintenance` and
`NativeService.ActiveExecutable()`), every version when a daemon runs and its
version cannot be told, a package-managed install, an appliance, a
missing or unknown release, or an unwritable directory; removing the latest or
only stopped version is allowed. The version of a running service cannot be told
after `ze install release` replaced its release, until the service restarts. The removal first deletes
every `.replaced-<release>.*` of that release, whatever process number it carries,
because a later start would put it back. If one cannot be deleted, the release
stays and the message holds the command that deletes both. Copies of other
releases stay. The launcher and the program do this alike. The default `/usr/local` prefix shares
`/etc/ze` with distribution packages: before installation or purge, the local
owner checks `/usr/share/ze/install-method` independently of the selected
binary's presence or the service manager, refusing adoption or deletion of
package-owned state. Explicit `ze uninstall local --purge` uses the same state
ownership check.
<!-- source: internal/core/installlayout/launcher.sh -- handle_uninstall_all -->
<!-- source: internal/core/installlayout/layout.go -- ExitRemovalComplete, EnvRemovalReport, LauncherAwaitsRemoval -->
<!-- source: internal/core/installlayout/launcher.sh -- handle_install_release, place_release, clear_leftovers -->
<!-- source: internal/plugins/local/native.go -- nativeRuntime.uninstallAll, removalPrefix, requireOwnPrefix, requireReportingLauncher, packageRemoval, RunBareUninstallRefusal, RunUninstallAll, packageStateOwnership -->
<!-- source: internal/plugins/local/versions.go -- RunCheckUninstallVersion, RunUninstallVersion, removeReplaced -->
<!-- source: internal/core/installlayout/launcher.sh -- remove_replaced -->
<!-- source: internal/plugins/local/cmd_uninstall.go -- cmdUninstall -->
<!-- source: internal/plugins/systemd/cmd_uninstall.go -- serviceRuntime.cmdUninstall -->
<!-- source: internal/plugins/systemd/native.go -- nativeStoppedService.Restore -->

## Related

- `docs/architecture/api/process-protocol.md` - Engine-plugin protocol
- `docs/architecture/debugging/plugin-testing.md` - Testing plugins
- `plan/learned/DESIGN-HISTORY.md`, "Plugin system: architecture" - invocation-mode design history (retired summary 198), including the internal-plugin 5-stage startup deadlock its Load-bearing invariants record

## Design decisions

The row of 2026-11-28 that begins "A first-release version directory holds ze alone"
expects a VPP folder beside `ze` in a later release. No release has one: VPP is inside
`ze` and starts from there (the first row, and
[vpp-direct-start.md](../vpp-direct-start.md)).

| Decision | It forbids | Source | Date |
|----------|------------|--------|------|
| An install of Ze that is not a package lives under /usr/local, as the Filesystem Hierarchy Standard says, and several versions are installed side by side. The real ze program lives inside the Ze folder of its version, with its VPP inside the program, and the entry in the bin directory is a launcher script, never a symbolic link. A DEB or RPM install has the same layout: the launcher at /usr/bin/ze, and /usr/lib/ze/<release>/ze. In Thomas's words (voice-transcribed): "install following the FSB on a linux FS (probably /usr/local/) and then add a script in /usr/local/bin so we can have multiple version installed and change based on a env variable", "same for vpp install it in the same folder as ze and make sure ze will scan that folder"; asked where the Ze folder is on a package install: "Neither, like B, but the /usr/bin/ze is a script, not a symlink."; asked whether a package install uses version directories too, (a) one layout and one launcher everywhere or (b) a second, simpler layout for packages: "a"; on 2026-12-31, on VPP: "the idea would be to not have to unpack it for some usages", "I want ONE ze not two" | A real ze program or a symbolic link at the bin path. A second layout or a second launcher for a package install. The files of Ze's VPP placed beside the ze that carries it | plan/records/ruling-vpp-runs-from-the-ze-binary.md | 2026-12-31 |
| The launcher runs the latest installed version, unless an environment variable set in the shell that runs it names another of the installed versions. Nothing else records a selected version, neither a file nor a link. In Thomas's words (voice-transcribed), asked whether the selected version is recorded in a file or in a link: "It should be the latest one, unless an environment value is set in the shell running it setting another version in the list of valid options." This replaced his earlier answer, a current marker | A current link, a marker file or any other stored selection. A version chosen by anything other than version order and that variable | plan/release/delivery/spec-release-build.md | 2026-11-28 |
| The systemd unit that ze install systemd writes runs the launcher. In Thomas's words (voice-transcribed), asked what the unit executes, (A) the launcher or (B) the real program of one version: "A" | A unit whose start command names the ze program of one version directory | plan/release/delivery/spec-release-build.md | 2026-11-28 |
| Old versions are kept: installing a version removes no other. The ze script provides the uninstall, as ./le does. Removing one version removes its whole directory, ze and its VPP together. The removal refuses only a version that a running daemon is using, so a bad latest release is rolled back by stopping the service, removing that release and starting the service. One explicit command removes a /usr/local Ze completely, every version directory, the launcher and the service unit, and leaves /etc/ze alone. A package install is removed by its package manager. In Thomas's words (voice-transcribed): "old version are kept the ze script providing an uninstall option a bit like we do with ./le"; "lgtm" to a listing of the installed versions and to a removal of one version with its directory; asked how a bad latest release is rolled back, (A) removal refuses only a version a running daemon uses, and the operator stops the service, removes the bad release and starts the service, or (B) removal refuses the latest and the operator pins the old one through the variable: "A"; asked how a /usr/local Ze is removed completely, (A) one explicit command removes every version directory, the launcher and the service unit, and leaves /etc/ze alone, (B) no command, or (C) as A and also deletes the configuration: "a". The answer "A" on rollback replaced his earlier answer that the removal also refuses the selected version | Removing or replacing an installed version as a side effect of installing another. Refusing to remove a version only because it is the latest. A complete removal that takes /etc/ze with it when the operator did not ask for that | plan/release/delivery/spec-release-build.md | 2026-11-28 |
| The version commands take the spelling the CLI grammar requires (ai/rules/cli.md), with no exception for "ze version list" and "ze version uninstall". In Thomas's words (voice-transcribed), asked whether the commands take the grammar's spelling (A) or keep "ze version list" and "ze version uninstall <version>" as an exception (B): "a" | A version command spelled outside the grammar, kept as an exception or as an alias | plan/release/delivery/spec-release-build.md | 2026-11-28 |
| There is no install.sh. The Linux tarball holds its files under the paths where they are installed, so extracting it puts every file in the right location, and the ze launcher script carries the install and uninstall functions itself. In Thomas's words (voice-transcribed): "I don't think we need an install.sh; we just need a tar with absolute path for installation, and people can get directly files in the right location.", "I don't want an install.sh , That way we have a script for ze so that can be built inside of it." This reverses install.sh as a release artifact, agreed on 2026-09-28 | An install.sh, or any other separate installer script, as a release artifact. A tarball whose files must be moved after it is extracted | plan/release/delivery/spec-release-build.md | 2026-11-28 |
| Ze does not require root to run. It runs as the ze user, provided the capabilities its programs need are available, and the version directories live where the ze user can write, so that user installs a version and an automatic update needs no operator. In Thomas's words (voice-transcribed), asked who installs a self-update when Ze runs as its service, (A) the daemon downloads and verifies and root installs with one command, (B) A plus a root-owned helper, or (C) version directories live where user ze can write, fully automatic: "C We do not require root users to run Ze. It could be run as a Ze user, provided the capability required to run the programs is available." | Requiring root to run Ze, or an operator to install an update. Refusing a version directory only because the ze user, and not root, owns it | plan/release/delivery/spec-release-build.md | 2026-11-28 |
| A first-release version directory holds ze alone: the VPP folder beside ze (/usr/lib/ze/<release>/vpp/ on a package install, the same under /usr/local) exists only from the release that ships Ze's VPP, because VPP is post-release. In Thomas's words (voice-transcribed): "VPP is for post-release", "yes we do not have the time to complete VPP before the release" | A first-release version directory, package or tarball that holds a VPP folder | plan/release/delivery/spec-release-build.md | 2026-11-28 |
| On vendor Linux kernels, the generated ze.service unit emits the root-privileged kernel-module loading pre-step (`ExecStartPre=+` and the matching `ExecReload` pre-step) only for package installs where the version tree under `/usr/lib/ze` is root-owned; standalone `/usr/local` installs where user `ze` owns `/usr/local/lib/ze` for automatic updates omit the root pre-step and refuse missing modules with the `sudo modprobe` commands. In Thomas's words, choosing between (a) root pre-step only on root-owned `/usr` package installs, (b) root pre-step on `/usr/local` too, or (c) `CAP_SYS_MODULE` everywhere: "a" | Running the launcher as root in a systemd unit pre-step when `/usr/local/lib/ze` is writable by user `ze`, or granting `CAP_SYS_MODULE` to the long-lived daemon service | plan/release/delivery/spec-ze-loads-kernel-modules-on-vendor-kernels.md | 2026-12-06 |
| VPP is supported in the first release alongside the Linux kernel dataplane, so first-release builds carry Ze's VPP rather than deferring it to post-release. This supersedes the 2026-11-28 row above that kept VPP out of first-release version directories. In Thomas's words (voice-transcribed): "VPP is supported in the first release that what we're working on" | Describing VPP as post-release or unsupported in the first release, or withholding VPP from first-release builds on the basis of the superseded 2026-11-28 deferral | 3c5ba4d6da | 2026-12-30 |
