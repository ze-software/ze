# Command Reference

Ze commands fall into two categories: **shell commands** that run locally
and **runtime commands** sent to the running daemon via SSH.
<!-- source: cmd/ze/main.go -- main dispatch -->

This page explains the command model. For a live list of every command, run
`ze help command`. `./le cli catalog update file <destination>` writes the
Markdown catalog from the same live registries; the published copy is the
[command catalogue](https://github.com/ze-software/ze/blob/main/docs/guide/command-catalogue.md), and it is the list to read when
this page and the product disagree.

A `show` command names its subject and stops. A view, a narrowing filter, a
nested section or a depth is a pipe operator typed after `|`
(`show interface | summary`, `show bfd | limit address 192.0.2.2`,
`show host | cpu`), never a word of the command. The
[CLI guide](../cli/index.md#reading-command-output) teaches those operators, and the
generated [pipe operator list](https://github.com/ze-software/ze/blob/main/docs/features/pipe-operators.generated.md) names
every one.
<!-- source: internal/component/command/pipe_catalog.go -- pipeCatalog -->

`ze help` lists each top-level command name once. A command registered as a
root keeps its owner's section and summary when the YANG tree also declares
that name. Other YANG verbs appear under Operations.
<!-- source: cmd/ze/ze_core_usage.go -- zeUsage -->

For the generated cross-vendor migration view (Junos MX, Cisco IOS XR,
Nokia SR OS, and VyOS), use the website's
[Command Equivalents](https://ze-software.net/release/master/reference/command-equivalents/) page.
The native renderer joins the live command registry with the curated vendor
mapping in `website/data/command-equivalents.json`, so a new Ze command appears
as unmapped until its vendor equivalents are added.
<!-- source: internal/le/site/equivalents.go -- renderCommandEquivalents -->
<!-- source: website/data/command-equivalents.json -- vendor mapping -->

## Conventions

Every command that takes a **filename argument** accepts `-` as an alias for
**stdin** when reading and **stdout** when writing, so configs and data stream
through pipes without temp files:

```
generate | ze config show -                 # read a config from stdin
ssh host cat rib.mrt | ze analyze show -    # analyse an MRT streamed in
ze config show - | ze config set - bgp session asn local 65001 | ze config validate -
ze config migrate -o - router.conf          # write the set form to stdout
```

stdin can be consumed once: a second `-` in a single command fails with a clear
error rather than reading empty. A file literally named `-` is addressed as
`./-`. Interactive/history-dependent editor commands (`ze config edit`,
`ze config rollback`, `ze config history`) reject `-` because they need a TTY or
on-disk revision history that a pipe does not have.
<!-- source: internal/core/cliio/cliio.go -- ReadFile/OpenReader/Create/WriteFile, ErrStdinClaimed -->

When the input is on another machine, the daemon can inspect supplied bytes
without reading a caller-named path. Use `show config supplied dump`,
`validation`, `fmt`, `graph`, `migrate`, `fix-plan` or `source` with `content <base64>` and an optional
`name <filename>` diagnostic label. Dump also accepts `strip-private`; fmt
accepts `check` or `diff`. These read-only commands use the same producers as
the file commands and do not stage or apply configuration.
<!-- source: internal/component/config/cli/register.go -- registerSuppliedCommands -->
<!-- source: internal/component/config/cli/config_supplied.go -- suppliedHandler -->

Supplied `migrate` accepts `format set|hierarchical`; `fix-plan` returns repair
candidates without applying them. Supplied `source` accepts an optional quoted
`path`, such as `path "bgp peer edge"`, and shows the masked source subtree
before inheritance is resolved. These three also have daemon-host file forms
under `show config <operation> file <path>`; remote filenames are confined to
the daemon's configuration directories. Supplied input is at most 195,840
decoded bytes, and produced remote text is at most 8 MiB; larger conversions
remain available through the local command on the host holding the file.
<!-- source: internal/component/config/cli/config_supplied_tools.go -- fileToolAnswer, suppliedMigrate, suppliedFixPlan, sourceBytesAnswer -->
<!-- source: internal/component/config/cli/config_supplied.go -- suppliedAnswer -->

Daemon-host file commands that return complete configuration bytes or resolved
values require edit authorization: `show config dump`, `fmt`, `migrate`, `set`,
`activate`, `deactivate` and `replace`. They can return credentials, including
reversible `$9$` values. Permission is checked before the file is read, even
when the requested form is a preview or strips private values. Caller-supplied
forms remain read-authorized because their input belongs to the caller.
`show config source` provides the read-authorized, masked view of a host file;
an unparseable host file is refused because its secrets cannot be masked.
<!-- source: internal/component/config/cli/register.go -- init, registerSuppliedCommands -->

`show config supplied diff content <base64>` compares one encoded JSON object
with `before` and `after` fields containing the two native configuration
strings. Encode the whole object once. The combined object, or one ordinary
source, is limited to 195,840 bytes before base64 encoding. The encoded
content is masked in command records.
<!-- source: internal/plugins/config-cli/yang/ze-config-cli-cmd.yang -- supplied-content, show config supplied diff -->
<!-- source: internal/component/config/cli/config_supplied.go -- suppliedPair -->
<!-- source: internal/core/redact/redact.go -- Command -->

To change a detached source without changing the router, use `show config
supplied set`, `activate`, `deactivate` or `replace`. Encode one JSON object
containing `before` and `after` strings as `content`. For the editing verbs,
`before` is the source configuration and `after` is one matching command, for
example `set bgp router-id 192.0.2.1`. For `replace`, both are complete
configuration sources. The result is configuration text to download or pass
to another tool. `dry-run` returns the masked diff instead. Replacement
validation warnings remain visible with either result. Invalid values,
paths, replacement configurations and multiple commands are refused without
changing a file or the live candidate. The registered browser forms accept
the two inputs directly and compose the encoded request.
<!-- source: internal/component/config/cli/config_detached.go -- detachedStatement, detachedMutationAnswer, detachedReplaceAnswer, detachedEditorAnswer -->
<!-- source: internal/component/config/cli/register.go -- registerSuppliedCommands -->

MRT analysis (`le mrt show`, `density`, and content filters) derives mixed-family
ADD-PATH decoding from both actual directional OPEN messages in the same input.
Missing or ambiguous negotiation is an explicit decoding error, not a successful
partial count or filter nonmatch. Input files never inherit another file's
session context. Replay, inject and serve do not negotiate ADD-PATH; they refuse
Path-Identifier-bearing or ambiguous UPDATEs before writing them. Empty EOR
messages remain safe to replay even under an ADD-PATH MRT subtype.
An empty MP family still counts when deciding whether a mixed UPDATE needs
both OPENs. BGP4MP replay also refuses trailing bytes beyond the declared BGP
length and structurally truncated attributes, even with complete OPEN context.
<!-- source: internal/mrt/context.go — SessionContexts, BGPMessage.updateContext -->
<!-- source: internal/analyze/replay_context.go — checkReplayUpdate -->

## Shell Commands

Run directly from the terminal. No daemon required (except `ze signal`, `ze status`,
`ze cli`, and daemon-targeted `ze show` subcommands).
Some `ze show` subcommands run locally: `version`, `bgp decode`, `bgp encode`,
`env`, `schema`, `yang`, `completion`.

An external plugin's command is typed in the shell as any other command:
`ze show acme-monitor status`. The `ze` binary does not hold it, because the
plugin brings it in its own YANG, so `ze` asks the running ze, whose answer,
exit code and format keyword (`ze show acme-monitor status json`) are those of
`ze cli -c "show acme-monitor status"`. A path the running ze does not know
either is refused as an unknown command. With no ze running, `ze` starts no
plugin: when the stored config declares an external plugin, the command is
reported as not available, naming the plugin, why no ze answered, and the fix
(`ze start` when none runs); otherwise it is an unknown command. Help and shell
completion of such a command need the running ze: use `ze cli`.
<!-- source: cmd/ze/internal/cmdutil/unheld.go -- unheldRoute.answer -->

### ze

Start the daemon or access subcommands. When invoked with no arguments in an
interactive terminal, shows a navigable menu of all commands grouped by section.
When piped or scripted (stdin is not a TTY), prints static help and exits 1.
<!-- source: cmd/ze/tui_menu.go -- runTUILauncher, buildTopLevel -->

```
ze                               # Interactive command menu (TTY only)
ze start <config-file>           # Start daemon from a config file (keyword-first)
ze start                         # Start from the stored active config
ze -                             # Start daemon reading config from stdin
```
<!-- source: cmd/ze/ze_core_start.go -- cmdStart, startConfigPath (ze start <config-file>) -->
<!-- source: cmd/ze/ze_core_dispatch.go -- zeDispatch (- stdin sentinel; no free-form config-path sink) -->

`ze start <config-file>` reads that file on every start. It creates `database/`
beside the file only when neither a tree nor a legacy blob exists. Daemon commits
update that file and stored history. An external edit causes a commit conflict.
Bare `ze start` reads the stored active config instead.

`ze -` does not create a missing store. Without a store, it uses a temporary
in-memory CA and reports unavailable persistent features.

The bare `ze <config-file>` form was **removed**: a free-form path in the first
position can collide with a command name (a config file named `bgp` or `signal`
would dispatch as that command). Use `ze start <config-file>`. Reading config
from stdin (`ze -`) is unaffected.

### Demo: Find a command from a few letters

Type part of a command to narrow the menu. We’ll find traceroute, go back and look for the command that checks whether Ze is ready to run.

[Download the asciicast recording](../../../../assets/demos/launcher.cast?v=532959ba8f) · [Plain-text transcript](../../../../assets/demos/launcher.txt?v=0399dbc59f)

Recorded with Ze dev-26.52.70 on macOS and Linux using Ze recorder. Duration: 1 minute 52 seconds.

```console
$ ze

Type "show" to filter the command launcher, then press Enter to open the show command tree.
Type "traceroute" to find the path diagnostic command.
Press Escape and Left to return, then type "doctor" to find the readiness checker.
Press Escape to move back through the menu and return to the shell.
```


| Flag | Purpose |
|------|---------|
| `-d`, `--debug` | Enable debug logging |
| `-f <file>` | Start from an explicit config file |
| `--plugin <name>` | Load plugin before starting a YANG/native config (repeatable). Hub/orchestrator configs reject this; use `bus { endpoint ... }` in the config instead. |
| `--pprof <addr:port>` | Start pprof HTTP server |
| `-V`, `--version` | Show version (also available as `ze show version`; `ze version` rejects unknown words and directs to `ze show version list`). `ze version --extended` adds the build details, with a `vpp` line that says whether this `ze` has VPP <!-- source: internal/component/vpp/register_version.go -- describeCarriedVPP --> |

### Installed Version and Removal Commands

| Command | Purpose |
|---------|---------|
| `ze show version list` | List installed Ze releases (`release`, `latest`, `selected`, `daemon-running`, `owner`, `path`); works locally and over the daemon RPC (`\| json` and `\| table` render identical rows). Shows one row on package installs and appliances. |
| `ze install release <tarball>` | Verify a signed release tarball via the installed `ze` binary (`install verify-release`) and extract its version directory and launcher into the prefix of the launcher you ran. An archive older than an installed release keeps the launcher that is there. If that prefix holds no version, the archive is installed with a warning that it was not verified. `/`, `/usr` and a prefix that a package owns are refused. A nightly archive has no signature, so it is refused once a version is installed: extract it with `sudo tar -C / -xzf <archive>`. |
| `ze uninstall version <release>` | Remove one installed release directory. Refuses if a running daemon uses that release (naming `sudo systemctl stop ze.service`), on package installs (naming `apt`/`dnf`/`brew`), or on appliances (naming `ze appliance push <name>`). Removing the latest stopped release is allowed for rollback. |
| `ze uninstall all` | Remove every installed release directory, the launcher, and the systemd service while preserving `/etc/ze` (pass `--purge` to also delete `/etc/ze`). Refuses while the service runs, while a manual daemon holds the store of this prefix, and on package installs (naming `apt`/`dnf`/`brew`). `--prefix` defaults to the prefix of the launcher you ran, and any other is refused. `--dry-run` prints the paths and removes nothing. The launcher deletes files only when `ze` reports a completed removal. Bare `ze uninstall` is refused. |
<!-- source: internal/component/cmd/show/version_list.go -- handleShowVersionList, showVersionListLocal -->
<!-- source: internal/plugins/local/versions.go -- RunCheckUninstallVersion, RunUninstallVersion, RunInstallVerifyRelease -->
<!-- source: internal/plugins/local/native.go -- RunBareUninstallRefusal, RunUninstallAll -->
<!-- source: cmd/ze/ze_core_dispatch.go -- dispatchVersionRoot -->
| `--chaos-seed <N>` | Enable chaos self-test mode |
| `--chaos-rate <0-1>` | Fault probability per operation |
| `--server <host:port>` | Override hub address for managed mode |
| `--name <name>` | Override client name for managed mode |
| `--token <token>` | Override auth token for managed mode |
| `--color` | Force colored output (even when not a TTY) |
| `--no-color` | Disable colored output (also: `NO_COLOR` env var, `TERM=dumb`) <!-- source: cmd/ze/main.go -- global flag parsing --> |

### ze config validate

Validate a configuration file without starting the daemon.

```
ze config validate <config-file>
ze config validate -q <config-file>     # Quiet: exit code only
ze cli -c "show config validation <config-file> | json"   # the same verdict as JSON
```

| Flag | Purpose |
|------|---------|
| `-v` | Verbose output: a summary of the config, a refused one included, with one line per BGP peer |
| `-q` | Quiet mode (exit code only) |

The `-v` summary shows each BGP peer as the daemon builds it, after group
inheritance and defaults: its name, address, remote AS, group, and any
connection direction turned off. A peer the daemon skips is listed as
incomplete instead, with the setting it lacks after inheritance (a remote IP,
a remote AS, or a peer-level `ip dynamic`, which only a group accepts). A
missing global local AS never reaches the summary: validation refuses it first.

```text
Peers:
  - edge-a 192.0.2.1 AS64500 group edge
  - edge-b 192.0.2.2 AS64501 group edge (connect disabled)
  - bare-a: incomplete, the daemon does not start it: missing required session > asn > remote
```

A peer with no remote AS or no remote IP after inheritance makes the config invalid,
because every commit of it is refused. The error names the peer and the command that
completes it:

```text
configuration invalid: router.conf

Errors:
  bgp peer bare-a has no session asn remote, so its session cannot start and a commit is refused
    fix: set bgp peer bare-a session asn remote <value>
```

`ze start` still starts with such a file and leaves that peer down, so you can correct it
from the editor.
<!-- source: internal/component/config/cli/cmd_validate.go -- runValidationUnansweredWithContext, writeConfigSummary -->
<!-- test: internal/component/config/cli/cmd_validate_missing_peer_test.go TestValidateRefusesAPeerNoCommitAccepts -->
<!-- source: internal/component/config/cli/cmd_validate.go -- buildValidationSummary, peerSummaryLine -->
<!-- source: internal/component/bgp/config/register.go -- peerSummariesFromTree -->
<!-- source: internal/component/bgp/reactor/config.go -- PeersAndSkippedFromTree -->

Exit codes: 0 = valid, 1 = invalid, 2 = file not found.

A value the schema does not accept (outside an enumeration, a range, a length
or a format, a list key included) is refused with the line, the setting's full
path, the value, the accepted values with their help or the bounds or the
format in words, a closest match when one is close, and a last line that is
the file line to write:

```text
line 11: ospf interfaces interface uplink cost: "0" is outside the accepted range
cost accepts a value in 1..65535
fix: cost <1..65535>;
```

In a set-format file the fix is the `set` line, corrected. In the JSON form
each such refusal is one diagnostic whose `code` names its kind
(`config-yang-enum`, `config-yang-range`, `config-yang-length`,
`config-yang-pattern`) and whose `fix` holds the fix line. Every kind, with
examples: [Value refusals](https://github.com/ze-software/ze/blob/main/docs/architecture/config/yang-config-design.md#value-refusals).
<!-- source: internal/component/config/cli/cmd_validate.go -- refusalDiagnostic, yangErrorCode -->

Validation includes the commit-time backend capability gate: a config whose
active `backend` leaf does not implement a feature it uses (e.g. `backend vpp`
with a `veth`, `xfrm`, or `pppoe-client` interface entry) is
rejected with one error per offending YANG path, matching the diagnostic
the running daemon produces on reload. See
[Backend Capability Errors](../configuration-model/index.md#backend-capability-errors).
<!-- source: internal/component/config/cli/cmd_validate.go -- cmdValidate, backend-gate loop -->
<!-- source: internal/component/config/backend_gate.go -- validateBackendFeatures -->

Some refusals are about the machine running the command, not about the file.
Each carries a code of its own, so a config written for a router and
validated on a workstation is not mistaken for a broken one; the same file
validates on the host it is written for:

| Code | When |
|------|------|
| `config-kernel-capability` | The config uses a subsystem this kernel cannot carry |
| `config-node-other-os` | The config uses a node the schema holds only on another operating system (`interface xfrm`, `interface pppoe-client` and `mirror` exist only on Linux). The message names the node and its OS, and says to validate on that OS |
| `config-host-backend` | A subsystem names no backend and this OS has no default (interface, firewall and traffic-control default to kernel on Linux only), the config has a named [network instance](../network-instances/index.md) and this OS is not Linux, a hardware inventory a verifier reads (the CPU list for VPP) is absent here, a configured value exceeds a hardware or driver numeric bound measured on this host (such as a kernel-driver NIC channel limit), or the command does not run with a privilege the config needs (an enabled container needs root) |

`ze show diagnostic <code>` explains each one.
<!-- source: internal/component/config/os_restricted.go -- NodeOfAnotherOSError -->
<!-- source: internal/core/diagnostic/host_verdict.go -- HostVerdict, IsHostVerdict -->
<!-- source: internal/core/diagnostic/codes.go -- CodeConfigNodeOtherOS, CodeConfigHostBackend -->

Validation warns, and still exits 0, for every EBGP peer direction that has no
explicit import or export policy. RFC 8212 Section 3 closes that direction: Ze
uses none of the routes the peer sends, or sends it none, so the session comes
up and carries nothing. The warning uses the words of the daemon's
establishment warning and names the editor command that adds a policy at the
level the peer is configured at
([RFC 8212 default](../bgp-policy/index.md)):

```text
configuration valid: router.conf

Warnings:
  warning: peer transit-a: RFC 8212: this EBGP peer has no import policy, so Ze uses none of the routes it receives from it; to exchange routes, run `set bgp peer transit-a filter import final accept`, then `commit now`
    fix: set bgp peer transit-a filter import final accept
```

Every finding that carries a fix prints it on a line of its own under the
message, after `fix:`. A finding that also says why it matters prints that line
first, as an operator error does: problem, why, then the fix.
<!-- source: internal/component/config/cli/cmd_validate.go -- writeFindingDetail -->

Validation also warns when an IBGP peer has an eligible ordinary selecting
owner and no export policy. Ze sends that peer no routes learned from other
peers, while local announcements remain permitted. This warning uses
`doctor-bgp-learned-export-no-policy` and names the editor command that adds the
policy. An eligible explicit role, an internal peer without an ordinary owner,
and a configured accepting or rejecting export policy raise no internal absence.
<!-- source: internal/component/bgp/reactor/policy_absence.go -- PolicyAbsences -->
<!-- source: internal/component/config/cli/cmd_validate.go -- addRFC8212Warning -->

A dynamic group with no remote AS is judged only when each member's OPEN says
whether it is EBGP. Its configuration alone cannot determine that session type.
<!-- source: internal/component/bgp/config/register.go -- policyAbsencesFromTree -->
<!-- source: internal/component/bgp/reactor/rfc8212_warning.go -- RFC8212Absences -->

### ze config

Configuration management.

**Editing:**

```
ze config edit [file]            # Interactive editor
ze config edit --backup <artifact> [name]  # Edit a config inside a backup, no daemon
ze config set <file> <path> <value>
ze config set --backup <artifact> <name> <path> <value>
ze config deactivate <file> <path>  # Mark a node inactive (kept in file, skipped at apply)
ze config activate <file> <path>    # Clear the inactive flag on a node
```

`deactivate` and `activate` accept any node type: leaf, container, list entry,
or leaf-list value. The deactivated node round-trips through save/load and is
skipped at apply time. See `docs/guide/config-deactivate.md`.

Inside the editor (`ze config edit`, the SSH session, the web terminal and the
web CLI bar), `top` alone moves to the root, and `top <command>` runs that one
command as if at the root and leaves you where you are: `top set bgp router-id
192.0.2.9`, `top show`, `top show | errors`, `top delete <path>`,
`top run <command>`, `top load terminal relative merge`. Only a command that
moves you keeps its move, so `top edit bgp` goes to `bgp`. A fix line the
editor prints inside an `edit` context reads `top set <full path> ...`, which
is exact from any position. The editor commands are in
[Configuration Editor](../config-editor/index.md#editor-commands).
<!-- source: internal/component/cli/model_commands.go -- cmdTop, LineBehindTop -->

**Storage:**

```
ze config import <file>...       # Import files into the database
ze config import --name <n> <file>  # Import under a different name
ze config import --yes <file>...  # Replace existing configs without asking
ze config import-host-dns [--dry-run]  # One-shot import of host /etc/resolv.conf into local ze.conf
ze config rename <old> <new>     # Rename a config in the database
ze config list                   # List stored and nearby configuration files
ze config list --backup <artifact>  # List the configs inside a backup
ze config cat <key>              # Print database entry
```

`ze config import-host-dns` is the explicit one-shot bootstrap for offline CLI
name resolution. Running Ze never reads `/etc/resolv.conf` at runtime; invoking
`ze config import-host-dns` reads IP `nameserver` entries from `/etc/resolv.conf`
and writes `system { name-server <ip> { source-address auto; } }` into the
located local `ze.conf` (selected by `--config-file` / `ze.config.file`,
`--config-dir` / `ze.config.dir`, or defaults) via atomic rename. Pass
`--dry-run` to preview without writing. Loopback stub addresses (such as
`127.0.0.53`) emit a warning instead of being silently written.
<!-- source: internal/component/config/cli/import_host_dns.go -- cmdImportHostDNS, runImportHostDNS, readHostResolvConf -->

Configuration listing fails if the store or a searched directory cannot be
read; it reports the cause and returns no partial list. A missing optional
configuration directory is allowed, as is a genuinely empty store. The backup
form lists only stored records and does not scan nearby host directories.

While ze runs and owns the store, `ze config import` sends each input to the
daemon as `update data config name <name> content <base64>` after the same
name checks and confirmation, and prints the same lines; an input over 195,840
bytes stops it before anything is sent. With ze stopped, an import into a
config whose confirmed commit a stopped daemon left open is refused, naming
`ze start <config>`. [Configuration Editor](../config-editor/index.md) gives the whole
contract.
<!-- source: internal/component/config/cli/cmd_import.go -- cmdImportWithStorage, cmdImportThroughDaemon -->
<!-- source: internal/component/config/storage/daemonroute/daemonroute.go -- ConfigLine, Send -->

**Inspection:**

```
ze config validate <file>        # Validate configuration file
ze config show <file> [path...]  # Show the config tree at a path (one-shot)
ze config dump <file>            # Dump parsed configuration
ze config dump --strip-private <file>  # Same, with every secret masked
ze config diff <f1> <f2>         # Compare two configs
ze config diff <N> <file>        # Compare with rollback revision
ze config fmt <file>             # Format and normalize
ze config show --backup <artifact> <name> [path...]  # Read a config inside a backup
ze config diff --backup <artifact> <N> <name>        # Diff inside a backup
```

`ze config diff` and `show config diff` compare every part of the two
configurations: the `bgp` block as resolved values (a value a peer inherits
from its group shows on the peer, at `peer/<name>/...`), every other root as
written (`~ bus/hub/client/edge-01/address: 10.0.0.1 -> 10.0.0.2`), and the
order of every `ordered-by user` list. A changed secret is listed with
`/* SECRET-DATA */` on both sides. The text of a configuration template is shown
with each secret in it masked. When a secret in it changed and the two masked
texts do not show it, the line ends with ` (secret changed)` and the JSON entry
has `"secret-changed": true`.
<!-- source: internal/component/config/infra/diff.go -- DiffConfigs, maskDiffTemplates -->

`ze config dump` keeps a `$9$` secret inside a template and masks a password hash
or a clear secret there. With `--strip-private` it masks all of them.
<!-- source: internal/component/config/cli/cmd_dump.go -- resolveDumpBytes -->

`show config diff` and `show config supplied diff` answer one document of three
keyed sets, `added`, `removed` and `changed`, which `| json` and `| yaml` print
as it is. Their text output, the bare command included, is the lines
`ze config diff` prints: `+ path: value`, `- path: value` and
`~ path: old -> new`, however long the values, or `No differences`.
<!-- source: internal/component/config/cli/cmd_diff.go -- drawConfigDiff -->
<!-- source: internal/component/config/cli/config_data.go -- diffAnswer, renderConfigDiffText -->

For a config that declares an external plugin, `validate`, `dump`, `diff`,
`fmt` and `graph` ask the running Ze first, since only it holds that plugin's
schema, and print its answer as a local one; `--user <name>` names the account
that asks. With no Ze running they answer from the schema compiled into `ze`,
and refuse a section of the plugin with the reason and one fix
(`docs/plugin-development/schema.md`, "What works today").

From a daemon surface (SSH, the web, MCP, REST, gRPC) the daemon runs
`show config dump`, `validation`, `diff`, `history`, `graph` and `fmt` only on a
file inside the configuration directories `show config list` searches, never
on standard input (`-`), and never rewrites a file with `fmt -w`; the refusal
names the local `ze` command to run where the file is. The secret mask is the
keyword `strip-private` there: `show config dump strip-private <file>`, and
`fmt --check` and `--diff` are the keywords `check` and `diff`:
`show config fmt diff <file>`. The diff arrives as the answer's warnings.

`show config validation file <file> pending` checks the saved `<file>.draft`,
as `ze config validate --pending <file>` does locally. The daemon checks that
the draft itself stays inside the allowed directories before reading it.
`show config history file <file>` lists the selected file's stored revisions;
the positional file spelling also remains available.
<!-- source: internal/component/config/cli/config_validation_source.go -- readValidationSource -->
<!-- source: internal/component/config/cli/config_data.go -- dataValidate, dataHistory -->
<!-- source: internal/plugins/config-cli/yang/ze-config-cli-cmd.yang -- show config validation pending, show config history file -->

`ze config rename <old-name> <new-name>` moves the complete stored configuration,
including its versions, pointers and saved editor work. If a daemon owns the
store, it sends `request data config rename old <name> new <name>` to that
daemon. The daemon refuses its running configuration and configured managed
client identities. Destination collisions and unfinished publication intents
also refuse the operation. A successful daemon answer must identify both
requested names before the local tool reports success.
<!-- source: internal/component/config/storage/rename_config.go -- RenameConfig -->
<!-- source: internal/component/config/storage/cli/data_rpc_rename.go -- handleDataConfigRename -->
<!-- source: internal/component/config/cli/config_rename_daemon.go -- renameConfigThroughDaemon -->

`--backup <artifact>` points `edit`, `show`, `diff`, `set` and `list` at the
configs inside a backup artifact instead of the live store, with no daemon. A
commit or a `set` publishes a new version and its pointers into the artifact,
and the artifact's lock refuses a second writer. `--backup` with `-f` is
refused. See "Backup mode" in `docs/guide/config-editor.md`.
<!-- source: internal/component/config/cli/backup_flag.go -- openBackup -->

`show` is the one-shot, non-interactive way to inspect a config subtree:
`ze config show ze.conf bgp peer edge1` prints only that subtree (list entries
are addressed by key). With no path it prints the whole parsed tree; `--json`
emits the subtree as a JSON object. Shell completion for the path tokens is
served by the `ze config completion` engine (`ze completion bash|zsh|fish`).
<!-- source: internal/component/config/cli/cmd_show.go -- cmdShow, showConfig, openShowEditor -->

**Shell completion (`--family`, config sections):**

```
ze completion flags <command path>   # Flags a subcommand accepts (registry inventory)
ze completion families               # Address families (completes --family <TAB>)
```

The generated bash/zsh/fish scripts (`ze completion <shell>`) complete
subcommand flag names from the registry inventory and `--family` values from the
address-family registry. Each record is the candidate, a tab, the summary, a
newline. A summary carrying a tab or a newline is folded to single spaces, so
one candidate never reads as two.
<!-- source: internal/component/command/registry/flags.go -- RegisterCommandFlags, CommandFlags -->
<!-- source: internal/plugins/completion/flags.go -- writeFlags, writeFamilies -->

**History:**

```
ze config history <file>         # List rollback revisions
ze config rollback <N> <file>    # Restore revision N
ze config archive <name>         # Trigger the daemon's named config archive
```

Rollback uses the one-based revision order shown by `history`, including the
active version when recorded. A stored rollback publishes a new active version
and retains the previous active version as rollback. If a daemon owns the store,
the local command sends `request data config rollback name <name> revision <N>`
to that owner and requires a complete matching response before reporting
success.
<!-- source: internal/component/config/cli/cmd_rollback.go -- cmdRollbackThrough, rollbackStoredConfig -->
<!-- source: internal/component/config/cli/config_rollback_daemon.go -- rollbackConfigThroughDaemon, configRollbackDaemonAnswer.selectedTime -->

The daemon stages and reloads its running source. Other stored names
commit without a reload. A loose file restores directly from its folder's
history when that store has no daemon owner.
<!-- source: internal/component/config/cli/cmd_rollback.go -- cmdRollbackThrough, rollbackStoredConfig -->
<!-- source: internal/component/config/storage/cli/data_rpc_rollback.go -- handleDataConfigRollback, rollbackDaemonConfig -->

**Form conversion:**

```
ze config migrate <file>                        # Rewrite in the set form
ze config migrate format hierarchical <file>    # Rewrite as nested blocks
```

`ze config migrate` reads a config in either form and applies the format
conversions `--list` names; Ze writes the conversion of one format change only
once it has a stable release, so none is registered today. An ExaBGP config is
converted by `ze exabgp migrate` (below).
<!-- source: internal/component/config/cli/cmd_migrate.go -- cmdMigrate, printTransformationList, cmdMigrateDryRun -->
<!-- source: internal/component/config/cli/main.go -- subcommandHandlers, storageHandlers -->

| Flag | Purpose |
|------|---------|
| `-f` | Edit a loose file offline without bypassing store ownership |
| `-o <output>` | Output file (migrate) |
| `format <form>` | Output form, typed before the file: `set` (default) or `hierarchical` (migrate) |
| `--dry-run` | Show which conversions the file needs without writing (migrate) |
| `--list` | List the format conversions this binary carries (migrate) |

### Config tools for a file or supplied text

These commands read a configuration and return a result. None of them writes a
file, stages a candidate or changes the running router. Each tool has two forms:

| Form | Input | Typed as |
|------|-------|----------|
| File | A file on the host that answers | `show config <tool> file <path>` |
| Supplied | Bytes the caller holds, in padded base64 | `show config supplied <tool> content <base64>` |

In your own `ze` process, the file form also takes `-` for stdin. Through the
daemon, the path must be inside the daemon's configuration directories.
<!-- source: internal/component/config/cli/config_supplied_tools.go -- fileToolAnswer -->
<!-- source: internal/plugins/config-cli/yang/ze-config-cli-cmd.yang -- source-file, supplied-content -->

| Tool | Options | Answer |
|------|---------|--------|
| `validation` | | The verdict, with one diagnostic for each problem |
| `fix-plan` | | The diagnostics and the repair candidates. Nothing is applied, and an invalid configuration still gets its plan |
| `migrate` | `format set` (the default) or `format hierarchical` | The configuration in that written form, with any password warnings beside it |
| `fmt` | `check`, `diff` | The formatted text, or the selected check or diff |
| `graph` | | The dependencies between components, as JSON. Inactive blocks are left out |
| `source` | `path "<words>"` | The source tree before inheritance, with secrets masked |
| `set`, `activate`, `deactivate` | `dry-run` | The configuration after one editing command |
| `replace` | `dry-run` | The replacement text, validated against the original |

`dry-run` returns the masked difference in place of the text. The supplied form
of the first six tools also takes `name <label>`, a filename without a directory
that the diagnostics use. The default is `supplied.conf`.
<!-- source: internal/component/config/cli/register.go -- registerSuppliedCommands -->
<!-- source: internal/component/config/cli/config_supplied_tools.go -- suppliedMigrate, suppliedFixPlan, suppliedSource -->

What `content` holds depends on the command:

| Command | `content` |
|---------|-----------|
| `show config supplied validation`, `show config supplied fix-plan`, `show config supplied migrate`, `show config supplied fmt`, `show config supplied graph`, `show config supplied source` | The configuration |
| `show config set`, `show config activate`, `show config deactivate` | One editing command that starts with the same verb. The configuration is in `file` |
| `show config replace` | The complete replacement configuration. The original is in `file` |
| `show config supplied set`, `show config supplied activate`, `show config supplied deactivate`, `show config supplied replace` | One JSON object with `before` and `after` strings, as described under [Conventions](#conventions) |
<!-- source: internal/component/config/cli/config_detached.go -- fileMutation, fileReplace, suppliedMutation -->

This example previews one change to a file, converts the file, then lists its
repairs. The encoded text of the first command is `set bgp router-id 192.0.2.1`.
The last command sends the bytes of a file the daemon cannot read:

```
ze show config set file router.conf content c2V0IGJncCByb3V0ZXItaWQgMTkyLjAuMi4x dry-run
ze show config migrate file router.conf format hierarchical
ze show config fix-plan file router.conf
ze cli -c "show config supplied validation content $(base64 -w0 router.conf) name router.conf"
```

An editing command with a pipe, a second line or a different first word is
refused. So is content of more than 195,840 bytes after decoding.
<!-- source: internal/component/config/cli/config_detached.go -- detachedEditingStatement -->
<!-- source: internal/component/command/content.go -- DecodeContent, ContentOctetsMax -->

`show config environment-validation` takes no argument. It checks the
environment variables of the process that answers, and returns one diagnostic
with the corrected line for each registered variable Ze cannot use. Typed as
`ze show config environment-validation`, it judges your own shell. Through the
daemon, it judges the daemon's environment.
<!-- source: internal/component/config/cli/config_environment.go -- environmentValidationAnswer -->

### show, request and delete config artifact

An artifact is a private copy of a `.zefs` backup that the daemon holds for your
account while you inspect or edit it. The [backup
workspace](../web-interface/index.md#offline-backup-workspace) in the browser uses the
same commands. Only the `request config artifact restore` commands change the
running device. All artifact commands need edit authorization, because an
artifact can hold credentials.
<!-- source: internal/component/config/cli/register_artifact.go -- init -->
<!-- source: internal/component/config/artifact/owner.go -- Owner.find -->

Type each value after its keyword, as the tables show. A bare value at the end of
one of these commands is refused.
<!-- source: internal/component/config/cli/artifact_rpc.go -- artifactCommandOwner -->

**Transfers.** Bytes go in and out in chunks of at most 195,840 bytes. Each
`begin` returns a `transfer` identity. Each answer gives `next`, the offset of
the next chunk.

| Command | Purpose |
|---------|---------|
| `request config artifact upload begin name <label> [total <bytes>]` | Start the upload of a backup, 64 MiB at most. The label holds no directory. With `total`, a different length is refused at the end |
| `request config artifact text begin [total <bytes>]` | Start the upload of a configuration or of one editing statement, 4 MiB at most |
| `request config artifact upload append transfer <id> offset <next> content <base64>` | Append one chunk. A wrong offset is refused and appends nothing |
| `request config artifact upload finish transfer <id>` | Complete the upload. A backup is checked and must hold at least one committed configuration. The answer gives its `artifact` identity and its configuration `names`. A text upload keeps its `transfer` identity |
| `request config artifact upload abort transfer <id>` | Remove a transfer and its bytes, for an upload or a download |
| `request config artifact system snapshot` | Snapshot the complete store of this device for download. The answer is a transfer, not an artifact |
| `request config artifact download begin artifact <id>` | Snapshot the whole artifact with its saved edits |
| `request config artifact source begin artifact <id> name <config>` | Snapshot the raw committed text of one configuration, secrets included |
| `show config artifact transfer read transfer <id> offset <next>` | Read one chunk. `complete` is true on the last one. Abort the transfer afterward |
<!-- source: internal/component/config/cli/artifact_rpc.go -- artifactBegin, artifactUploadAppend, artifactUploadFinish, artifactTransferRead -->
<!-- source: internal/component/config/artifact/transfer.go -- Owner.begin, Owner.Append, Owner.Finish, Owner.Snapshot, Owner.Read, Owner.Abort -->
<!-- source: internal/component/config/cli/artifact_system.go -- artifactSystemSnapshot -->

**Artifacts.**

| Command | Purpose |
|---------|---------|
| `show config artifact list` | Your artifacts, with `artifact`, `label`, `bytes` and `names` |
| `show config artifact info artifact <id>` | One artifact, with the SHA-256 `digest` of its file |
| `delete config artifact artifact <id>` | Close one artifact and remove its private copy |
<!-- source: internal/component/config/cli/artifact_rpc.go -- artifactList, artifactInfo, artifactDelete -->

**Edit the committed text.** `set`, `activate` and `deactivate` apply one
statement and publish the result into the artifact at once. `validate`, `review`
and `save` take a complete text and publish it only after a review.

| Command | Purpose |
|---------|---------|
| `request config artifact set artifact <id> name <config> text <transfer> [dry-run]` | Apply one `set` statement |
| `request config artifact activate artifact <id> name <config> text <transfer> [dry-run]` | Apply one `activate` statement |
| `request config artifact deactivate artifact <id> name <config> text <transfer> [dry-run]` | Apply one `deactivate` statement |
| `request config artifact validate artifact <id> name <config> text <transfer> base <digest>` | Check the text. Nothing is saved |
| `request config artifact review artifact <id> name <config> text <transfer> base <digest>` | Check the text, then return a `review` token and `diff-transfer`, a transfer that holds the masked difference |
| `request config artifact save artifact <id> name <config> text <transfer> base <digest> review <token>` | Publish the reviewed text into the artifact |

`base` is the SHA-256, in hexadecimal, of the committed text you started from. If
that configuration changed since, the command is refused and the artifact keeps
its content. `save` is refused when the text is not the text you reviewed.
<!-- source: internal/component/config/artifact/edit.go -- Owner.Edit, Digest, ReviewToken -->
<!-- source: internal/component/config/cli/artifact_config.go -- artifactConfigMutation -->

**Resume saved edits.** A backup can hold edits that your account saved from the
local CLI and never committed. The `session` commands continue them. Each one
also takes `artifact <id> name <config>`.

| Command | Purpose |
|---------|---------|
| `request config artifact session resume`, `request config artifact session diff` | Show the masked difference between the saved edits and the committed text |
| `request config artifact session changes` | List each pending change, with `path`, `kind` and `detail` |
| `request config artifact session history` | List the stored revisions of the configuration |
| `request config artifact session set`, `request config artifact session activate`, `request config artifact session deactivate`, `request config artifact session delete`, with `text <transfer>` | Apply one statement that starts with the same word |
| `request config artifact session replace`, `request config artifact session merge`, with `text <transfer>` | Load a complete text in place of the candidate, or into it |
| `request config artifact session save` | Save the pending changes into the shared draft |
| `request config artifact session discard` | Drop your pending edits. When a copy or a rename of yours made an entry that somebody else changed, the discard is refused and names the commands to run first ([what they remove](../web-interface/index.md#offline-backup-workspace)) |
| `request config artifact session commit [force]` | Validate and publish. A conflict or a validation warning is refused, and `force` accepts both |
<!-- source: internal/component/config/cli/artifact_session.go -- artifactSessionOperation -->

This example uploads a backup, reads its inventory and closes it. `<transfer>` is
the identity that `begin` returned, and `<artifact>` the one that `finish`
returned:

```
request config artifact upload begin name edge1.zefs
request config artifact upload append transfer <transfer> offset 0 content <base64>
request config artifact upload finish transfer <transfer>
show config artifact info artifact <artifact>
delete config artifact artifact <artifact>
```

A transfer expires after two minutes without use, and an artifact after one hour.
The daemon holds at most 32 artifacts, eight for each account, in 256 MiB. An
artifact of another account is reported as unavailable, as an expired one is.
Raw keys, integrity checks and restore are in the [web interface
guide](../web-interface/index.md#offline-backup-workspace).
<!-- source: internal/component/config/artifact/owner.go -- Idle, TransferIdle, CountMax, AccountMax, OwnerBytesMax, missing -->

### ze secret

Decode a `$9$` secret to its plaintext, or encode a plaintext. A `ze:sensitive`
leaf (a BGP MD5 password, an API token, a pre-shared key) is stored in the
reversible `$9$` form, and every display path masks it. `ze secret decode`
gives the operator the actual key from a config. It works offline, reads no
config. The daemon forms below convert caller-supplied values with the same
codecs.
<!-- source: internal/component/config/cli/cmd_secret.go -- runSecret -->
<!-- source: internal/component/config/cli/register_supplied_utilities.go -- init -->

```
ze secret decode '$9$...'        # Print the plaintext behind a $9$ value
ze secret decode -               # Read the $9$ value from stdin
ze secret encode '<plaintext>'   # Print a $9$ value for a plaintext
ze secret encode -               # Read the plaintext from stdin
```

Put the value in single quotes: an unquoted `$` starts a shell variable, and
the shell changes the value before ze sees it. Pass `-` to read the value from
stdin, so it stays out of the shell history. One trailing line ending is
dropped from stdin. A value that starts with `-` reads as an option, so pass it
on stdin.

A `ze:bcrypt` leaf holds a one-way hash (`$2a$`, `$2b$`, `$2y$`, and the crypt
forms `$1$`, `$5$`, `$6$`). A hash keeps no copy of the password, so
`ze secret decode` refuses it and names `ze config set` to set a new password.
`ze secret encode` refuses a value that already starts with `$9$`, because the
config reads such a value as encoded.

The corresponding daemon commands are `show secret encode content <base64>`
and `show secret decode content <base64>`. They convert only the caller's
supplied bytes with the same codecs; they read no daemon configuration or key.
Their file and paste controls accept the value directly. API callers encode
the operand as padded base64. Literal bytes are preserved unless
`trim-line-ending` is selected, which drops the one trailing line ending that
the standalone stdin form drops. The answer has the same final newline as the
standalone command. Supplied operands are masked in command records; decoded
plaintext is deliberately returned to the requesting caller.
<!-- source: internal/component/config/cli/register_supplied_utilities.go -- init -->
<!-- source: internal/component/config/cli/config_supplied_utilities.go -- suppliedSecret -->

| Exit code | Meaning |
|-----------|---------|
| 0 | Success |
| 1 | The value cannot be decoded or encoded: a one-way hash, no `$9$` prefix, a damaged `$9$` value, or an empty value |
| 2 | Usage error (no value, two values, an unknown option or action), or stdin could not be read |
<!-- source: internal/component/config/cli/cmd_secret.go -- runSecret, decodeSecret, encodeSecret -->

### request shutdown, halt, restart, and reboot

- **`request shutdown`**: writes `shutdown initiated` first, fences any running
  config reload, and runs the daemon stop drain for every protocol with a
  configured `drain-on-shutdown` wait (BGP RFC 8326 `GRACEFUL_SHUTDOWN`, OSPF
  RFC 6987 `MaxLinkMetric` plus raised external/stub metrics, IS-IS RFC 3787
  overload plus raised prefix metrics) before tearing down plugins and sending
  BGP Cease (Administrative Shutdown). With all waits at `0`, teardown starts
  immediately.
- **`request halt`**: logs every goroutine stack trace at warning level, then
  shuts down through the same hub config fence and stop drain as
  `request shutdown`.
- **`request restart`**: restarts the daemon in place through the same
  dispatcher as SSH and the browser CLI. It requires permission to run
  `request restart`. When BGP graceful restart is enabled, Ze saves the restart
  marker on this router before it accepts the request; if the write fails, Ze
  reports the storage error and keeps the daemon and its peers running. On
  success, Ze writes `restart initiated`, drops BGP sessions silently without a
  Cease notification, and runs the stop drain with kind `restart` and cause
  `in-place` (BGP replies immediately for RFC 4724 graceful restart; OSPF with
  the restarter role originates RFC 3623/5187 Grace-LSAs with reason 1 and waits
  for neighbour acknowledgements; non-GR OSPF and IS-IS run their stop drain).
  The daemon exits with status 75 and the host stays running. The generated
  systemd unit and gokrazy start the next process; a foreground caller must
  start it again. Takes no arguments.
- **`request reboot`**: performs the same BGP graceful-restart marker check and
  writes `reboot initiated`, drops BGP sessions silently, runs the stop drain
  with kind `restart` and cause `reboot` (OSPF restarter uses Grace-LSA reason 2
  for software reload/upgrade), tears down, and reboots the host (requires root
  on Linux).
<!-- source: internal/core/ipc/yang/ze-system-cmd.yang -- request shutdown, request halt, request restart, request reboot -->
<!-- source: internal/component/plugin/server/system.go -- handleDaemonShutdown, handleDaemonQuit, handleDaemonReboot -->
<!-- source: internal/component/plugin/server/daemon_restart.go -- handleDaemonRestart -->
<!-- source: cmd/ze/hub/drain.go -- runStopDrain, requestRestartStop, requestRebootStop -->
<!-- source: cmd/ze/hub/infra_setup.go -- infraSetup -->

### request ai prompt

Runs one prompt against the LLM forwarded over an interactive `ze cli` SSH
session using a reverse SSH channel (`ze-ai-forward@ze-software.com`). The
text after `prompt` is one `ze:rest-of-line` leaf (`1..16384` bytes), so words in the prompt
are never interpreted as command keywords.

- **Compile-out-able build gate:** `ze_ai` is listed in `feature-gates.txt`,
  so default builds include it. Stripped builds that omit `ze_ai` from `-tags`
  drop `charm.land/fantasy` and `internal/component/ai/runner`, and answer
  `request ai is unavailable in this build of ze` with the rebuild command
  (`go build -tags "... ze_ai" ./cmd/ze`).
- **Interactive session required:** REST, gRPC, MCP, `ze cli -c`, and plain SSH
  sessions without `ZE_AI_FORWARD=1` refuse `request ai` and explain how to
  connect with `ze cli --remote <host:port>` and `~/.config/ze/ai.conf`.
- **Staging-only invariant:** Configuration edits land only in the session
  candidate tree. The agent never commits automatically; the view prints
  `show config diff` with a reminder to run `commit` or `commit confirmed`.
- **Gated `ze_execute`:** Finite read-only verbs from `command.Verbs`
  (`show`, `resolve`) run directly. Operational action verbs (`clear`,
  `request`, `create`, `send`, `update`, `cache`, `debug`) require interactive
  `[y/N]` operator confirmation per command (redacted via `redact.Command`;
  `n`, `Esc`, and `Enter` deny). `commit`, `request commit`,
  `request data config commit`, recursive `request ai`, `set`/`delete`,
  `monitor`, `LocalOnly` pipe operators (`| save`), and continuous `| log` are
  always refused.
- **Multi-turn chat (`request ai chat`):** Opens a full-screen interactive
  overlay (`ze-ai:chat`) inside the session editor using the same relay,
  compact tool set, and staging-only invariant, with bounded ephemeral history
  (`2..200` messages default `40`, `4096..524288` bytes default `65536`; oldest
  user+assistant pair evicted with a visible notice, cleared on close). `Ctrl+C`
  cancels an active turn (or clears input when idle), `Esc` or empty `Ctrl+D`
  closes back to the editor with any pending `show config diff`, and non-empty
  `Ctrl+D` forward-deletes.
- **RBAC kill switch and audit attribution:** `request ai prompt` and
  `request ai chat` carry `VerbRequest` (`RoleAction`, evaluated under `authz`
  `edit` rules; built-in `read-only` denies them by default). Denying them
  blocks the turn before opening any reverse SSH channel and names the denying
  profile via `Store.AuthorizeWithProfilesDetail` (or reports no applicable
  profile resolved). Turns and tool calls record structured `ai-turn` and
  `ai-tool-call` audit entries (`Surface: audit.SSH`, redacted `via=ai ...`
  `Detail`).

See [SSH-Forwarded AI Assistant](../ssh-ai-assistant/index.md) for laptop
configuration, tool descriptions, resource caps, and security boundaries.
<!-- source: internal/component/ai/yang/ze-ai-cmd.yang -- container ai, leaf prompt, container chat -->
<!-- source: internal/component/ai/register.go -- handleAIRequest -->
<!-- source: internal/component/ai/seam.go -- AbsentFeatureError, InteractiveRequiredError -->
<!-- source: internal/component/cli/model_ai_chat.go -- startAIChatView, aiChatHistory, aiChatView.key, closeAIChatView -->
<!-- source: internal/component/authz/authz.go -- Store.AuthorizeWithProfilesDetail -->
<!-- source: internal/core/audit/action_ai.go -- ActionAITurn, ActionAIToolCall -->
<!-- source: cmd/ze/hub/view_ai.go -- classifyAIExecuteCommand, isPermanentlyRefusedAIBase, checkAIPipeStages, runAISessionTurn, recordAITurn, hubAIToolBridge.recordTool -->

### ze signal

Send commands to the running daemon via SSH.

```
ze signal reload                 # Reload configuration
ze signal stop                   # Graceful shutdown: stop drain, then Cease (no GR marker)
ze signal restart                # Graceful restart: GR marker, silent BGP drop, drain kind restart (in-place)
ze signal reboot                 # Graceful reboot: GR marker, silent BGP drop, drain kind restart (reboot), OS reboot
ze signal status                 # Dump process status
ze signal quit                   # Goroutine dump to stderr, then graceful shutdown (stop drain included)
```

| Flag | Purpose |
|------|---------|
| `--host` | SSH host |
| `--port` | SSH port |
| `--user`, `-u` | SSH login username (default: the login `ze init` stored) |

Options go before or after the command: `ze signal stop --port 7022` and
`ze signal --port 7022 stop` are the same. Any other word after the command is
refused, and nothing is sent.

`ze signal` dials the address `ze cli` dials. Each of host and port comes from
the first of:

1. its flag, `--host` or `--port`;
2. the `ze.ssh.host` / `ze.ssh.port` environment pair (`ZE_SSH_HOST`,
   `ZE_SSH_PORT`): setting either one replaces the stored address, and the
   other then defaults to 127.0.0.1 or 2222;
3. the address `ze init` stored with the login;
4. 127.0.0.1:2222.

Exit codes: 0 = ok, 1 = the command line was refused, 2 = no SSH credentials
(run `ze init`), 4 = command failed, including no daemon listening.
Reload is transactional: the daemon stages the new config as a candidate version,
runs verification and apply, then promotes the candidate to active only after the
runtime accepts it.
<!-- source: internal/plugins/signal/main.go -- Commands registry, Run, cmdSSHExec, overlayFlags, ExitSuccess/ExitNotRunning/ExitNoCredentials/ExitSignalFailed -->
<!-- source: internal/component/cli/sshclient/client.go -- resolveHostPort, DaemonAddress -->

### ze status

Check if the daemon is running by connecting to its SSH port.

```
ze status
```

| Flag | Purpose |
|------|---------|
| `--host` | SSH host |
| `--port` | SSH port |

`ze status` dials the same address as `ze signal`, resolved in the same
order. Without a store it dials 127.0.0.1:2222. With both `--host` and
`--port` it does not read the store. `ze status` takes no other word.

Exit codes: 0 = running, 1 = not running or the command line was refused,
2 = the stored daemon address could not be read (pass `--host` and `--port`).
<!-- source: internal/plugins/signal/main.go -- RunStatus, daemonTarget -->

### ze bgp

BGP protocol tools (offline, no daemon needed).

```
ze bgp decode <hex>              # Decode one BGP message from hex
ze bgp decode -                  # Decode one hex message for each line of standard input
ze bgp decode pcap <file>        # Decode every BGP message in a capture
ze bgp decode pcap -             # Decode a capture read from standard input
ze bgp encode <route-command>    # Encode route command to BGP hex
ze bgp plugin cli                # Plugin debug shell (5-stage handshake + interactive)
ze bgp plugin cli --name <name>  # Debug shell with custom plugin name

# Also available via YANG verb dispatch (no daemon needed), answering data:
ze show bgp decode <hex>
ze show bgp decode type open <hex>
ze show bgp encode <route-command>
ze show bgp encode family ipv6/unicast part nlri <route-command>
```

`ze show bgp decode` and `ze show bgp encode` answer data, so a pipe applies to
them (`ze cli -c "show bgp decode <hex> | json"`), and their text rendering is
the output `ze bgp decode` and `ze bgp encode` print. A decode answers each
message as its hexadecimal and its decoding in the Ze event format; an encode
answers the family, the part of the UPDATE it carries and the hexadecimal. A
typed payload that does not decode is refused by `show bgp decode`, with the
decoder's reason, on every surface; `ze bgp decode` prints that reason on
stdout and exits 1, as it always has. The
options keep working on both spellings, and each option that selects what is
answered also has a keyword, which is the form a remote surface takes:

| Command | Option | Keyword |
|---------|--------|---------|
| decode | `--open`, `--update`, `--notification`, `--keepalive` | `type <open\|update\|notification\|keepalive>` |
| decode | `--nlri <family>` | `nlri <family>` |
| decode | `-f`, `--family <family>` | `family <family>` |
| decode | `pcap <file>` | `pcap <file>` |
| decode | `--plugin <name>` (repeatable) | `plugin <name>` |
| encode | `-f <family>` | `family <family>` |
| encode | `-a <asn>`, `-z <asn>` | `local-as <asn>`, `peer-as <asn>` |
| encode | `-i` | `path-id include` |
| encode | `-n`, `--no-header` | `part nlri`, `part body` |
| encode | `--asn4=false` | `asn-width two-octet` |

A choice given both ways is refused. No option picks how the answer is
rendered: the pipe does, so `ze show bgp decode --update <hex> '|' json`
answers the decode as JSON, each message's hexadecimal beside its Ze event,
and a flag the command does not declare is refused by name on both
spellings, its fix the command's help. The forms that read standard input (`decode -`,
`decode pcap -`, and `encode` with no route) need the local `ze` process.

A plugin named on decode is asked to decode every capability and NLRI before
the registered decoders are, and the answer lists the plugins it was decoded
under. The registered decoders answer what no named plugin decodes, so a
registered plugin decodes its capabilities and families without being named.
`<name>` forks `ze plugin <name> --decode`, `ze.<name>` runs the plugin in a
goroutine and `ze-<name>` calls it in-process; a name no registered plugin
decodes under is refused, with the names that do. `--plugin /path/to/program`
runs a third-party program that answers the same `decode capability <code>
<hex>` and `decode nlri <family> <hex>` requests on standard input. Only the
local `ze` process runs a program path, so the `plugin` keyword takes a name.
<!-- source: internal/component/bgp/cli/decode_answer.go -- answerDecode, applyDecodeLeaves -->
<!-- source: internal/component/command/route.go -- Route, CallerLocal -->
<!-- source: internal/component/bgp/cli/decode_plugin.go -- parseDecodePlugin, decodePlugins -->
<!-- source: internal/component/bgp/cli/encode.go -- answerEncode, applyEncodeLeaves -->
<!-- source: internal/component/bgp/cli/yang/ze-bgp-tools-cmd.yang -- decode, encode -->

The `pcap` keyword precedes the path, so the first word after `decode` is always
a keyword or a hex payload and never an ambiguous file name. A capture may be
one `show capture raw dump bgp pcap` wrote or one from tcpdump: the reader takes
either byte order and the Ethernet, raw IP and Linux cooked link types, reads
only TCP flows with port 179 at either end, and reassembles each direction
before it frames messages. A hole in the capture is reported and never read
across, and a capture with no BGP in it exits non-zero naming what it examined.

**decode flags:**

| Flag | Purpose |
|------|---------|
| `--open` | Decode as OPEN message |
| `--update` | Decode as UPDATE message |
| `--nlri <family>` | Decode as NLRI for family |
| `-f <family>` | Address family |
| `--json` | JSON output |
| `--plugin <name>` | Load plugin (repeatable) |

**encode flags:**

| Flag | Purpose |
|------|---------|
| `-f <family>` | Address family (default: ipv4/unicast) |
| `-a <asn>` | Local ASN (default: 65533) |
| `-z <asn>` | Peer ASN (default: 65533) |
| `-i` | Enable ADD-PATH (include path-id) |
| `-n` | Output only NLRI bytes |
| `--no-header` | Exclude BGP header |
| `--asn4` | 4-byte ASN (default: true) <!-- source: internal/component/bgp/cli/main.go -- Run; internal/component/bgp/cli/decode_answer.go -- cmdDecode; internal/component/bgp/cli/encode.go -- cmdEncode --> |

An IPv4 unicast route needs an IPv4 `next-hop`. `encode` refuses any other
next hop, and exits 1 with an error that names the requirement, rather than
print an UPDATE whose NLRI has no NEXT_HOP attribute.
<!-- source: internal/component/bgp/message/update_build.go -- checkUnicastNextHop -->

### ze show warnings / ze show errors

Operational report bus. A single place for Ze subsystems to surface
operator-visible issues. Warnings are state-based (a condition is currently
problematic and may resolve). Errors are event-based (something already
happened; no clear API). Both commands query the same in-process report
bus and return newest-first JSON snapshots.

```
ze show warnings                       # JSON: {"warnings": [...], "count": N}
ze show warnings '|' limit source bgp          # only warnings from the bgp subsystem
ze show errors                         # JSON: {"errors":   [...], "count": N}
ze show errors '|' limit source l2tp           # only errors from the l2tp subsystem
ze show errors '|' limit source l2tp '|' first 5  # last 5 errors from l2tp
ze cli -c "show errors | limit operation <id>"  # errors correlated with one operation ID
```

`show errors` accepts the command-owned `| limit operation <id>` pipe filter
(over MCP: `pipe: [{"name": "limit", "args": ["operation", "<id>"]}]`).

**Issue shape** (every entry in both responses):

| Field | Type | Description |
|-------|------|-------------|
| `source` | string | Subsystem that raised the issue (`bgp`, `config`, `iface`, ...) |
| `code` | string | Stable kebab-case identifier of the condition or event |
| `severity` | string | `warning` or `error` |
| `subject` | string | What the issue is about: peer address, transaction id, file path |
| `message` | string | Human-readable one-liner |
| `detail` | object | Optional structured context (family, code/subcode, reason, ...) |
| `fix` | string | Optional: the command that fixes the subject, when the producer knows one; omitted when empty |
| `operation-id` | string | Optional: process-scoped correlation ID (`op-<N>`) of the command or reload that raised the issue; omitted when empty |
| `raised` | RFC 3339 time | When the issue first appeared on the bus |
| `updated` | RFC 3339 time | Most recent raise time (warnings advance; errors equal raised) |

<!-- source: internal/core/report/report.go -- Issue struct -->

**Day-one BGP vocabulary** (raised by the BGP reactor):

| Severity | Source/Code | When raised | When cleared |
|----------|-------------|-------------|--------------|
| warning | `bgp / doctor-bgp-prefix-threshold` | Per-family prefix count crosses the configured warning threshold upward | Per-family count drops below threshold |
| warning | `bgp / doctor-bgp-prefix-stale` | `peer { prefix { updated ... } }` date is older than 180 days | Peer re-added with a fresher date, or peer removed |
| error | `bgp / doctor-bgp-notification-sent` | This ze instance sends a NOTIFICATION to a peer (code/subcode in `detail`) | Never (errors are events) |
| error | `bgp / doctor-bgp-notification-received` | A peer sends a NOTIFICATION to this ze instance | Never |
| error | `bgp / doctor-bgp-session-dropped` | An Established session ends without a NOTIFICATION exchange (TCP loss, hold-timer with no notification, peer FIN) and no other event reported the close | Never |
| error | `bgp / doctor-bgp-peer-not-reading` | Ze closes a session because the peer accepted no data for a whole write budget (the budget is in `detail`, the fix on the event) | Never |
| error | `bgp / doctor-bgp-write-path-held` | Ze closes a session while another writer still holds its write path, so what that writer had not sent is dropped, and a NOTIFICATION that was due is not sent (the fix is on the event) | Never |

<!-- source: internal/component/bgp/reactor/session_prefix.go -- report code constants and helper functions -->
<!-- source: internal/component/bgp/reactor/peer_stats.go -- incrNotificationSent, incrNotificationReceived -->
<!-- source: internal/component/bgp/reactor/peer_run.go -- raiseSessionDropped at FSM Established->Idle transition -->

**Capacity limits** (configurable via env vars):

| Env var | Default | Maximum | Purpose |
|---------|---------|---------|---------|
| `ze.report.warnings.max` | 1024 | 10000 | Cap on active warning set, oldest-by-Updated evicted at cap |
| `ze.report.errors.max` | 256 | 10000 | Ring buffer size for recent error events |

Over-limit raise calls are silently rejected and logged at debug level.
Field length limits (Source 64, Code 64, Subject 256, Message 1024, Detail 16 keys)
prevent any producer from pushing multi-megabyte entries.

<!-- source: internal/core/report/report.go -- validFields, maxWarningCap, maxErrorCap -->

**Login banner integration**: the Ze CLI login banner reads from the same bus,
filtered by source `bgp`. One active warning shows the detail line; multiple
warnings collapse to a count line pointing at `show warnings`.

<!-- source: internal/component/bgp/config/loader.go -- collectPrefixWarnings -->

### ze show audit / ze show aaa accounting

Audit and accounting visibility for operator actions.

```
ze show audit
ze show audit '|' limit action config-commit
ze show audit '|' limit actor alice '|' limit surface web '|' first 20
ze show audit '|' limit since 2026-05-24T10:00:00Z '|' limit until 2026-05-24T11:00:00Z
ze cli -c "show audit | limit operation <id>"
ze show aaa accounting
```

`show audit` returns `entries` and `count`. Each entry includes `timestamp`,
`actor`, `remote-addr`, `surface`, `action`, `detail`, `outcome`, and optional
`operation-id`. Filters are optional and can be combined, including the
command-owned `| limit operation <id>` pipe filter (over MCP:
`pipe: [{"name": "limit", "args": ["operation", "<id>"]}]`). Time filters use RFC 3339.

`show aaa accounting` currently reports TACACS+ accounting queue drops:
`dropped-records` is the number of START/STOP accounting records that could not
be queued because the worker was stopped or the queue was full.

<!-- source: internal/component/cmd/show/audit.go -- handleShowAudit -->
<!-- source: internal/component/aaa/cmd/show.go -- handleShowAAAAccounting -->

### ze show aaa servers

The RADIUS and TACACS+ servers in use, and which of them are down.

```
ze show aaa servers
ze show aaa servers '|' json
```

| Column | Value |
|--------|-------|
| `protocol` | `radius` or `tacacs` |
| `purpose` | `login` for the servers that decide who logs in to this device, `subscriber` for the ones that decide which subscriber opens a session |
| `server` | The address and the port |
| `state` | `up`, or `down` after the server did not answer a request |
| `cause` | Why the server is down, from the last request or check: it did not answer, it refused the connection, its answers are malformed, or its answers do not pass verification and which settings to check. JSON gives `null` while the server is up |
| `since` | When the state last changed, or when Ze began to use the server |
| `next-check` | When Ze next checks a server that is down. JSON gives `null` while the server is up |

With no server configured, `servers` is an empty list. Ze skips a server that is
down while another server or another login method can decide. It checks the server
at once, then every 30 seconds, and uses it again when it answers. See
[RADIUS](../radius/index.md#server-order) and
[TACACS+](../tacacs/index.md#when-the-servers-are-silent).

<!-- source: internal/component/aaa/cmd/show.go -- handleShowAAAServers, serverRow -->
<!-- source: internal/component/aaa/server_states.go -- ServerState, ServerStates -->

### ze show system

Daemon process introspection for the running ze process. `show runtime
memory` is the Go allocator view; `show system memory` (below) is the
OS view. Available via daemon SSH (online RPC); YANG registration only.

```
ze show runtime memory             # runtime.MemStats (alloc, heap, GC) + hardware enrichment
ze cli -c "show runtime memory | limit plugin <name>"  # Go runtime memory and CPU vitals of one plugin process
ze show system cpu                 # goroutine count, logical CPUs, GOMAXPROCS + hardware
ze show system date                # wall-clock time: RFC3339, Unix, timezone
ze show host '|' platform          # runtime platform type and capabilities
ze show system subsystem list      # running subsystems with stage, running, command-count, process-mode, and pid (when forked)
ze show system dns                 # learned resolver records and each dns-source consumer's selection
ze show system diagnostics         # daemon health, recent errors, crashes, and runtime statistics
ze show system reload '|' status     # reload generation fence, last outcome, and last-operation-id
ze show system reload '|' history    # bounded 32-entry reload transaction journal (optional | first <N> and | limit operation <id>)
ze show system watchdog            # daemon liveness watchdog status, probes, hung handlers, and recent stalls
ze show system drift               # read-only dataplane drift check across registered subsystems (| limit subsystem <name>)
ze show system bad-packets         # recent malformed or task-panic wire frames (| first <1..16>, | limit protocol <name>)
ze show system kernel              # running Linux kernel metadata, mitigations, provenance, and verification (works offline)
```

Each response is a flat JSON map with kebab-case keys:

| Command | Top-level keys |
|---------|----------------|
| `show runtime memory` | `alloc`, `total-alloc`, `sys`, `heap-alloc`, `heap-sys`, `heap-in-use`, `heap-objects`, `stack-in-use`, `num-gc`, `gc-cpu-pct`, `hardware` (optional: physical memory + ECC from `host.DetectMemory()`); with `\| limit plugin <name>`, inspects that plugin process and includes `plugin`, `process-mode`, `pid`, `num-goroutines`, `num-cpu`, `max-procs`, `go-version` (or `fallback: true` host snapshot if an external plugin cannot answer) |
| `show system cpu` | `num-cpu`, `num-goroutines`, `max-procs`, `go-version`, `hardware` (optional: `host.DetectCPU()`) |
| `show system date` | `time` (RFC3339), `unix`, `unix-nano`, `timezone`, `utc-offset-secs`; an enabled NTP client adds `ntp-synced`, `ntp-source`, `ntp-offset` |
| `show system dns` | `records` (each learned record: `origin`, `rank`, `interface`, `unit`, `addresses`, `received`, `expires`, and when set `fallback`, `priority`, `name`, `transport`, `port`, `path`), `consumers` (each: `consumer`, `selections` with `path`, `instance`, `sources`, `mode`, `default`, `received-interfaces`, `used`, `servers`, `self`, `serves`); the router is first, as consumer `system` (`docs/features/dns-resolver.md`) |
| `show host \| platform` | `type` (gokrazy, systemd, container, plain-linux, darwin), `read-only-root`, `perm-available`, `systemd-available`, `gokrazy-update-socket`, `gokrazy-ui-available`, `reboot-allowed`, `persistent-storage-writable`, `fd-limit-soft-current`, `fd-limit-hard-max`, `fd-limit-raisable` |
| `show system subsystem list` | `subsystems` (one row per registered subsystem: `name`, `stage`, `running`, `command-count`, `process-mode` (`internal` or `external`), and `pid` for forked processes with a live OS PID, omitted for in-daemon rows), `count`, built by `SystemSubsystemListResponse` |
| `show system conntrack` | `count`, `max`, `buckets`, `expect-max`, `accounting`, `timestamp`, `checksum`, `log-invalid`, `modules` (loaded nf_conntrack_* list), `helpers` (one row per assigned kernel helper: `module`, `kernel-helper`, `protocol`, `ports`, `families`), `timeouts` (per-protocol), `tcp-behavior` (be-liberal, loose, max-retrans, ignore-invalid-rst) |
| `show system diagnostics` | `version`, `health`, `doctor`, `errors`, `warnings`, `crashes`, `plugins`, `reload`, `recent-logs`, `runtime` (includes `watchdog-running`, `stall-count`, `hung-handler-count`, and `bad-packet-count`; bounded newest-first lists with `total-count` and `truncated`; unavailable sources return `available: false`) |
| `show system reload \| status` | `generation`, `last-outcome`, `last-reload-at`, `last-operation-id` (optional) |
| `show system reload \| history` | `entries` (newest-first, up to 32: `generation`, `operation-id`, `trigger`, `outcome`, `started-at`, `finished-at`, `duration-ms`, `changed-roots`, `tx-state`, `plugins`, `error`), `count`; accepts `\| first <N>` and `\| limit operation <id>` |
| `show system watchdog` | `running`, `interval-ms`, `stall-threshold-ms`, `ticks`, `stall-count`, `last-tick-at`, `probes`, `hung-handlers`, `recent-stalls` |
| `show system drift` | `status` (`clean`, `drifted`, or `error`), `subsystems` (per-subsystem `subsystem`, `status`, `checked`, `drifted`, `truncated`, `findings`, `error`), `count`, `drifted-count`; accepts `\| limit subsystem <name>` |
| `show system bad-packets` | `packets` (newest-first, up to 16: `id`, `captured-at`, `protocol`, optional `network-instance`, optional `family`, optional `route-hex`, `peer`, `message-type`, `action`, `reason`, `length`, `truncated`, `hex`), `count`, `total-recorded`, `capacity`; accepts `\| first <1..16>` and `\| limit protocol <name>` |
| `show system kernel` | `installation-mode`, `runtime`, `provenance`, `verification`, `unavailable` (Linux only, works offline. See [`show system kernel`](#show-system-kernel)) |

`show system date` refuses when the NTP state provider is unavailable, including
a build without NTP support. Install a build with NTP support and retry
`ze show system date`. A registered but unconfigured or disabled NTP client
still permits the date answer, without synchronization metadata. The daemon
uses its accepted configuration to distinguish that inactive client from an
enabled client whose state cannot be read. An enabled client reports its
published synchronization state, including `false` and a zero offset.
<!-- source: internal/component/plugin/registry/registry.go -- GetNTPSyncInfo -->
<!-- source: internal/plugins/ntp/register.go -- ntpSyncInfo -->

The NTP status, peers and date metadata come from the running NTP process,
whether it runs inside the daemon or as an external plugin. An active client
with no published snapshot, a disabled worker that disagrees with the accepted
configuration, a failed command connection or a malformed reply is refused.
The initial unsynchronized snapshot can carry a zero offset before any server
exchange; it does not claim a successful synchronization.
<!-- source: internal/plugins/ntp/register_commands.go -- forwardNTPCommand, executeNTPCommand -->
<!-- source: internal/plugins/ntp/register.go -- ntpReplyEnabled, ntpActiveMetadata, handleShowSystemNTP, handleShowSystemNTPPeers -->
<!-- source: internal/plugins/ntp/ntp.go -- syncWorker.run, syncWorker.publishState -->

If the final write of the last-known time fails, the NTP plugin exits with an
error that retains the storage cause and asks for write access to be restored.
It stops its worker and releases its subscriptions before returning, including
when startup fails after configuration.
<!-- source: internal/plugins/ntp/register.go -- runNTPPlugin, finishNTPWorker -->

The `hardware` subobject under `memory` and `cpu` mirrors the data
returned by `show host | memory` / `show host | cpu`. Both paths are
correct; pick `show system *` when you want runtime-first with hardware
as context, `show host` when you want hardware-first.

<!-- source: internal/component/cmd/show/system.go -- handleShowSystemMemory, handleShowSystemCPU, handleShowSystemDate, handleShowSystemSubsystemList -->
<!-- source: internal/component/plugin/server/system.go -- SystemSubsystemListResponse -->
<!-- source: internal/component/cmd/show/diagnostics.go -- handleShowSystemDiagnostics, diagnosticsRuntime -->
<!-- source: internal/component/cmd/show/drift.go -- handleShowSystemDrift, subsystemLimitPipeFilter -->
<!-- source: internal/component/cmd/show/bad_packets.go -- handleShowSystemBadPackets, protocolLimitPipeFilter -->

### show plugin list

The plugins compiled into this binary, and what each one's own `init()`
recorded when it set itself up. Answered in the operator's own process from the
plugin registry, so it needs no daemon and no configuration. A plugin that this
build compiles out is absent from the answer.

```
ze show plugin list                          # every plugin, one row each
ze show plugin list | ze pipe match rpki     # narrow the list from a shell
ze show plugin list | ze pipe match memlock  # one plugin and its setup outcome
```

In the interactive CLI and through `ze cli -c`, the whole operator language
applies to the answer: `show plugin list | json`, `| yaml`, `| table`, `| count`,
`| match <text>`, `| first <n>`. The rows carry these keys:

| Key | Value |
|-----|-------|
| `name` | The plugin name, as `bus { endpoint <name> { internal ... } }` spells it |
| `description` | What the plugin does |
| `outcome` | `succeeded`, `soft-failure`, `hard-failure`, or `unknown` |
| `families` | The address families it handles, when it declares any |
| `rfcs` | The RFCs it implements, when it declares any |
| `capabilities` | The BGP capability codes it owns, when it declares any |
| `config-roots` | The config roots whose presence loads it, when it declares any |
| `dependencies` | The plugins that must load with it, when it declares any |
| `optional-dependencies` | The plugins it uses when they are loaded, when it declares any |
| `start-after` | The plugins it starts after when both are selected, when it declares any |
| `features` | Its space-separated feature list, when it declares one |
| `yang` | `true` when it carries a YANG schema. Absent otherwise |
| `nlri-decoder` | `true` when it decodes NLRI in process. Absent otherwise |
| `nlri-encoder` | `true` when it encodes NLRI in process. Absent otherwise |
| `reason` | What the plugin said about a failure. Absent when it gave none |

`unknown` means the plugin registered and recorded nothing. It is not an error,
and it is not a success: it is the plugin owing a record.

A `soft-failure` names a feature the daemon runs correctly without, so the
daemon starts. A `hard-failure` stops the daemon at its first statement, with
the plugin name and the reason on stderr and in the log. A CLI verb never
reaches that gate, so this command still answers on a host where the daemon
refuses to boot. A plugin that recorded an outcome and then failed to register
keeps its row, and its `description` says so.

The outcome is not `show health`. `show health` runs a probe NOW and reports
what the daemon is doing at this moment. The outcome replays a past event: a
record written once, before `main()`, which is why it can answer for a plugin
that failed before it had anything to probe.

`| resolve` and `| origin` are refused by name: no field of this answer holds an
IP address.

<!-- source: internal/component/plugin/register.go -- dataPlugins, pluginRows, show plugin list registration -->
<!-- source: internal/component/plugin/registry/setup.go -- SetupResults, the outcome each row carries -->

### show plugin declarations

What each plugin declares: the commands it serves and the pipe aliases it puts
on them. `show plugin list` answers which plugins the binary carries; this
command answers what they declare. Answered in the operator's own process, so
it needs no daemon for the plugins this binary carries.

```
ze show plugin declarations                             # the plugins this binary carries
ze show plugin declarations config /etc/ze/ze.conf      # plus the plugins that file names
```

The bare form answers from the compiled-in registration and starts no process.
The `config <path>` form adds one row for each plugin the file declares, and
the config block decides where that row's declaration comes from. An `internal`
block names code this binary carries, so the row is answered from the
registration. An `external` block names another program, and only that program
can say what it declares.

To read the row of an external plugin, Ze runs the program the block's `run`
command names in declare mode, as the user Ze runs as. With no daemon running
that user is you, so name only a file whose programs you trust. The `ze` command
and `ze cli -c` answer in your own process, and a row reads the same states
there as in a running Ze. Each program runs once for one command, in the
directory of the config file, and an interrupt stops it.

When a program gives no declaration, the reason says what happened and ends with
the command that checks the program, ready to paste:

```
(cd '/etc/ze' && ze show plugin conformance run './my-plugin --flag')
```

Ze starts the program with
`ZE_PLUGIN_MODE=declare` in its environment, with every `ze.plugin.` variable
removed, and reads the one framed declaration line it writes to stdout.
Anything else the child writes is ignored, so a banner or a log line cannot
corrupt the answer. SSH, the web UI, MCP, REST and gRPC reach the same handler.

Every pipe operator applies: `| json`, `| yaml`, `| table`, `| count`,
`| match <text>`, `| first <n>`. The rows carry these keys:

| Key | Value |
|-----|-------|
| `name` | The plugin name, as the registry or the config block spells it |
| `kind` | `internal` for code this binary carries, `external` for another program |
| `state` | One of the six below |
| `commands` | The commands the plugin declares. Absent when it declares none |
| `pipes` | The pipe aliases and pipe operations the plugin declares: an alias carries an `expansion`, an operation an `argument`. Absent when it declares none |
| `reason` | Why a row carries no declaration. Absent when one was read |

| State | What it means |
|-------|---------------|
| `declared` | an answer arrived carrying declarations |
| `declared-none` | an answer arrived carrying an empty declaration |
| `no-answer` | the process ran and wrote no declaration, which is what a plugin with no query mode in it does |
| `unstartable` | the process could not be started, or it wrote a declaration the daemon refuses at Stage 1 |
| `timeout` | the process started, wrote no declaration inside the budget, and was stopped |
| `not-judged` | an answer arrived in a binary that holds no Stage 1 checks, so nobody judged the declaration |

No plugin is ever omitted: a plugin that could not answer keeps its row and says
why. `declared-none` and `no-answer` stay apart, because a plugin with nothing
to declare and a plugin that answered nothing are different facts. An external
block that names no `run` command reads `unstartable`: no
process could start it.

A declaration that was read is judged by the checks the daemon applies at
Stage 1, so a row reads `declared` only when the daemon would start the plugin.
A refused declaration reads `unstartable`, and its reason is the daemon's own.
The `ze` binary holds the checks, so `not-judged` appears only in another
binary, and its reason says to run the command from `ze`.

The budget is 5 seconds per plugin, the same wait a startup stage gets, and
`ze.plugin.query.timeout` sets it. Zero or less is refused rather than read as
"wait no time". A plugin that runs out of it is stopped with everything it
started.

<!-- source: internal/component/plugin/declarations.go -- dataDeclarations, declarationRows, configuredDeclarationRow, declarationRowOf, reasonWithCheck -->
<!-- source: internal/component/config/register_plugin_declarations.go -- readConfiguredPlugins -->
<!-- source: internal/component/config/declared_schemas.go -- PublishDeclaredSchemasForInspection -->
<!-- source: internal/component/plugin/register.go -- the two show plugin declarations registrations -->
<!-- source: internal/component/plugin/declaration_judge.go -- JudgeDeclaration, ErrNoDeclarationJudge -->

### show plugin conformance run

Checks that a program behaves as a Ze plugin. The command starts the program in
declare mode and judges what it wrote, with the checks the daemon applies at
Stage 1. It needs no daemon and no config file.

```
ze show plugin conformance run "./my-plugin --flag"                     # judge the program
ze show plugin conformance run "./my-plugin --flag" name acme-monitor   # name the plugin in the report
```

The value after `run` is the run string of `bus { endpoint <name> { external { run
...; } } }`, as one quoted token. A shell starts it. Without `name`, the plugin
name is the file name of the program. The budget is `ze.plugin.query.timeout`,
5 seconds by default.

The answer holds one row for each check, with these keys:

| Key | Value |
|-----|-------|
| `check` | The name of the check |
| `stage` | `declare`, a stage number, `transport`, `runtime`, `shutdown` or `schema` |
| `verdict` | `pass`, `fail` or `not-judged` |
| `reason` | What the check found. Absent on a passed row |
| `fix` | The change that clears the row. Absent on a passed row |

A `not-judged` row is a behavior this version does not check, such as the TLS
connect-back and Stages 2 to 5. An answer with no failed row is therefore not
full conformance. Each check is described in
[plugin-development/testing.md](../../developers/plugins/testing/index.md).

| Exit code | Meaning |
|-----------|---------|
| 0 | No row failed |
| 1 | One row or more failed |
| 2 | The run did not happen, so there is no answer |

The command runs in your own `ze` process only. Through the daemon (SSH, the
web UI, REST, gRPC, MCP) it starts nothing: the daemon starts no program that a
remote caller names, and it answers a refusal that gives the command to run in
your own shell.

<!-- source: internal/component/plugin/conformance/register.go -- dataConformance, refuseRemoteCaller, init -->
<!-- source: internal/component/plugin/conformance/conformance.go -- Run, Row, ExitConforms, ExitViolation, ExitNoRun -->

### request plugin conformance

```
ze request plugin conformance <name>
```

The daemon form of the check above, for a plugin you already configured. The
daemon starts the program behind the external bus endpoint `<name>` in declare
mode, in its configured working directory. The answer holds the same rows under
`checks`, and a failed row makes the command fail.

Only an external endpoint of the running configuration is accepted. For an
unknown name, or an endpoint that is staged and not committed, the command is
refused and starts nothing. It needs edit authorization.
<!-- source: internal/component/plugin/conformance/request.go -- handleRequestConformance -->
<!-- source: internal/component/plugin/conformance/register.go -- init -->
<!-- source: internal/component/plugin/yang/ze-plugin-show-cmd.yang -- request plugin conformance -->

### request container restart

Stops the named container, then starts it again. The command exists in a build
with the `ze_container` tag and runs in the daemon, in the `container` plugin.

```
ze request container restart name <name>     # <name> is the container's configured name
```

A line that names no container is refused by the daemon before the plugin
runs: the command's schema makes the name mandatory.

There is no start command and no stop command: the `enabled` statement of a
container says whether it runs.

For an enabled container the command stops it when it runs (resetting its
failed-start count and backoff), starts it when it is `stopped` or `failed`,
and answers JSON carrying `name`, `state`, and `process-id`. The default daemon
and appliance builds link the image store; a container whose image has not been
fetched yet stays `waiting-image` and is refused with the fetch command. The
command answers one of these refusals:

| Refusal | When | Fix the refusal names |
|---------|------|-----------------------|
| `request container restart name was not run: it arrived with <n> words, not the values its proxy forwards` | the plugin's process was handed other words than the one name the daemon's proxy forwards: a Ze defect | `ze request container restart name NAME` |
| `no container named <name> is configured` | the configuration holds no container of that name | `ze show config running` |
| `container <name> is disabled in the configuration` | its `enabled` statement is false: a restart would start what the configuration keeps stopped | `set container instance <name> enabled true` |
| `container <name> is waiting for its image` | the image store does not hold the container's configured reference yet | `ze create container image reference <reference>` (or `set container registry <host> source-address auto` first when the image's registry has no entry) |
| `container <name> cannot start: this build of ze holds no image store` | the container is enabled, and the build has no store to take its image from | `set container instance <name> enabled false` |
| `container <name> cannot start: containers run on Linux only` | the daemon runs on another platform | `set container instance <name> enabled false` |
| `container <name> was not created: <step>`, or another start step that failed | a step of the start failed; the container was removed | `ze request container restart name <name>` once the cause is fixed |

<!-- source: internal/plugins/container/container.go -- handleCommand, commandDecls -->
<!-- source: internal/plugins/container/supervise.go -- supervisor.restart, supervisor.stopThenStart, unknownInstance, noImageStore, noRuntime -->
<!-- source: internal/plugins/container/library_linux.go -- createFailed -->
<!-- source: internal/plugins/container/yang/ze-container-cmd.yang -- YANG schema -->

### request container shell name

Opens an interactive shell or runs one program inside a running container
(`ze-container:request-shell`). The command exists in a build with the
`ze_container` tag and runs on Linux only. See
[Container Shell Sessions](../container-shell/index.md).

```
ze request container shell name <name> [command "<program args>"] [input "<text>"] [timeout <1..600>]
```

- Mandatory leaf: `name` (1..63 characters, matching `[a-z0-9]([a-z0-9-]*[a-z0-9])?`).
- Optional leaf: `command` (1..4096 characters), split by Ze's quoted-word
  grammar without a host shell. Defaults to `/bin/sh` when omitted.
- Optional leaf: `input` (0..65536 characters), delivered to stdin before
  closing input on bounded one-shot surfaces.
- Optional leaf: `timeout` (`uint16` `1..600` seconds, default `30`), bounding
  one-shot runs.

On SSH (with or without PTY), `ze cli`, and gRPC `ZeService.Session`, Ze opens
a live session. On REST, MCP, web, and gRPC `ZeService.Execute`, Ze runs a
bounded non-terminal invocation returning `exit-status`/`signal`, `stdout`,
`stderr`, `truncated`, `timed-out`, and `duration` (bare invocation without
`command` or `input` is refused on web, REST, and MCP).

<!-- source: internal/plugins/container/shell.go -- shellCommandDecl, handleShellOpen, checkShellPreconditions -->
<!-- source: internal/plugins/container/yang/ze-container-cmd.yang -- request container shell name -->

### show container session list

Lists every open container shell session across containers, sorted by ascending
session ID, under the `sessions` key (`ze-container:show-session-list`).

```
ze show container session list
```

Columns: `id`, `container`, `user`, `surface`, `remote-address`, `started-at`,
and `idle-seconds`.

<!-- source: internal/plugins/container/shell_sessions.go -- shellSessionRecord, answerSessionList -->
<!-- source: internal/plugins/container/yang/ze-container-cmd.yang -- show container session list -->

### delete container session id

Force-closes one open container shell session with reason `operator-closed`,
leaving other sessions and the container running (`ze-container:delete-session`).

```
ze delete container session id <id>     # <id> is 1..4294967295
```

Returns `id` and `closed: true`. An unknown ID is refused with
`ze show container session list`.

<!-- source: internal/plugins/container/shell_sessions.go -- answerDeleteSession, shellSessionTable.closeByID -->
<!-- source: internal/plugins/container/yang/ze-container-cmd.yang -- delete container session id -->

### show container list

Lists every configured container, sorted by name, under the `containers` key
(`ze-container:show-list`). The command exists in a build with the
`ze_container` tag.

```
ze show container list
ze show container list '|' limit name <name> '|' extensive
ze show container list <name> '|' extensive
```

Columns: `name`, `state` (`running`, `waiting-image`, `restarting`, `stopped`,
`disabled`, `failed`), `reason`, `image`, `digest`, `restart-count`,
`last-exit-status`, and `since`. Adding `| extensive` includes `process-id`,
`previous-digest`, `description`, `limits`, `storage-used`, `capabilities`,
`environment` (names only, never values or secrets), `attachments`, `ports`,
and `volumes`.

<!-- source: internal/plugins/container/list_cmd.go -- listCommandDecl, containerPipeDecls, answerContainerList -->
<!-- source: internal/plugins/container/command_detail.go -- buildDetailRows, environmentNamesOnly -->
<!-- source: internal/plugins/container/yang/ze-container-cmd.yang -- show container list -->

### show container log

Reads sanitized stdout and stderr rows from one configured container's bounded
in-memory log buffer under the `rows` key (`ze-container:show-log`).

```
ze show container log '|' limit name <name>
ze show container log <name>
ze show container log lines 200 '|' limit name <name>
ze show container log after 42 '|' limit name <name>
```

Optional leaves: `lines` (`1..10000`, default `100`) and `after` (`uint64`
sequence cursor). Columns: `sequence`, `time`, `stream`, `line`. Refused when
the container's `log` setting is `none`, fixing with
`set container instance <name> log buffer`.

<!-- source: internal/plugins/container/command_log.go -- logCommandDecl, answerContainerLog, parseLogArgs -->
<!-- source: internal/plugins/container/yang/ze-container-cmd.yang -- show container log -->

### monitor container log

Streams new stdout and stderr rows from one configured container as they arrive
(`ze-container:monitor-log`). Over SSH and CLI it polls every 250 ms using
`after` until interrupted; on REST, gRPC, MCP, and web it returns a one-shot
sample of the newest 100 rows.

```
ze monitor container log '|' limit name <name>
ze monitor container log <name>
```

<!-- source: internal/plugins/container/register_stream.go -- streamContainerLog, handleMonitorContainerLog -->
<!-- source: internal/plugins/container/yang/ze-container-cmd.yang -- monitor container log -->

### show container network list

Lists every configured container network, sorted by name, under the `networks`
key (`ze-container:show-network-list`). The command exists in a build with the
`ze_container` tag.

```
ze show container network list
```

| Column | Type | Meaning |
|--------|------|---------|
| `name` | string | Configured container network name |
| `prefix` | string list | Configured IPv4/IPv6 prefixes for the network |
| `gateway` | string list | Gateway addresses installed on the bridge |
| `interface` | string | Kernel bridge device name (`zcn-NAME`) |
| `mtu` | uint32 | Configured MTU applied to the bridge and attached links |
| `masquerade` | bool | Whether outbound traffic is source-translated |
| `attached` | int | Number of configured container instances attached to the network |

<!-- source: internal/plugins/container/network/command.go -- networkListDecl, NetworkRow, manager.handleShowNetworkList, manager.networkRows -->
<!-- source: internal/plugins/container/yang/ze-container-cmd.yang -- show container network list -->

### show container interface list

Lists every configured container network attachment, sorted by instance name,
under the `interfaces` key (`ze-container:show-interface-list`). The command
exists in a build with the `ze_container` tag.

```
ze show container interface list
```

| Column | Type | Meaning |
|--------|------|---------|
| `instance` | string | Configured container instance name |
| `network` | string | Container network name the attachment joins |
| `interface` | string | Host-end veth device name while running; empty when stopped |
| `address` | string | Assigned IP addresses (address field), comma-separated when dual-stack |
| `mac-address` | string | Configured or derived hardware address |
| `state` | string | Link state: `up` while running, or `stopped` |

<!-- source: internal/plugins/container/network/command.go -- interfaceListDecl, InterfaceRow, manager.handleShowInterfaceList, manager.interfaceRows -->
<!-- source: internal/plugins/container/yang/ze-container-cmd.yang -- show container interface list -->

### Container image store commands

In a build with the `ze_container` tag, ten commands manage the container
image store, generations, writable layers, and uncapped persistent volumes
([image-store.md](https://github.com/ze-software/ze/blob/main/docs/architecture/container/image-store.md#the-commands)):

| Command | Effect |
|---------|--------|
| `show container image list` | Lists published images (`present`, `previous`), in-flight fetches (`fetching` with `received` bytes), and up to 16 failed fetches (`failed` with `error` and `code`) |
| `show container store` | Reports `path`, filesystem `total`, `free`, `reserve`, `caps-enforced` (`false` while capped storage is deferred post-release), and per-instance `layers` |
| `show container volume list` | Lists declared (`in-use`) and on-disk undeclared (`orphan`) volumes with configured `size` and measured `used` bytes |
| `create container image reference <image>` | Queues a fetch of `<image>` on the store's serialized worker (answers within 20s; fetch continues in the worker if longer). Requires an explicit `container registry <host> source-address` entry (including `docker.io` for short names); refuses with `fix: set container registry <host> source-address auto` and sends no requests when absent |
| `update container image name <container>` | Re-fetches the container's configured image; no-op if unchanged, refuses matching `previous` naming rollback, writes generation record before restart, and removes the displaced third-generation writable layer |
| `update container image rollback name <container>` | Swaps `current` and `previous` generations, writes the generation record before restart, and restarts the container |
| `delete container image digest <digest>` | Removes one image via staging unless actively held or recorded as a configured container's `current` or `previous` generation; clears any associated report-bus fetch issue |
| `delete container image all` | Removes every unprotected image (reporting protected digests under `kept`), empties `blobs/` when no fetch is active, and clears deleted images' report-bus fetch issues |
| `delete container volume name <volume> instance <container>` | Removes an orphaned, unheld volume via staging; refuses a volume still declared in config naming `delete container instance <inst> volume <vol>` |
| `clear container layer name <container>` | For a configured container, stops it via `WithStoppedInstance`, replaces `layers/<container>/<current>` with an empty `0700` folder leaving volumes intact, and restarts it if it was running; for an orphan, removes `layers/<container>` if unheld without recreating it |

<!-- source: internal/plugins/container/image_cmd.go -- imageCommandDecls, imageCommandRPCs, imageCommandHandlers -->
<!-- source: internal/plugins/container/imagestore/store.go -- ListImages -->
<!-- source: internal/plugins/container/imagestore/fetch.go -- FetchImage -->
<!-- source: internal/plugins/container/imagestore/generations.go -- UpdateImage, RollbackImage, ClearLayer -->
<!-- source: internal/plugins/container/imagestore/delete.go -- DeleteImage, DeleteAllImages, ListVolumes, DeleteVolume, StoreTotals -->

### request plugin restart

Restarts a configured plugin without restarting ze, whether it runs or not.
A plugin can stop for good on several paths: its failure policy left it
stopped, the respawn limit disabled it, a restart failed, or its startup
handshake failed. `ze doctor` names each such plugin under
`doctor-plugin-stopped`, with this command as its fix. A running plugin can
hold state only a new process clears: a config-committed it was never told of,
an event it failed to apply, a post-startup callback it never received.
`ze doctor` names this command as the fix of those rows too, and as the last
step of a dropped subscription's fix, once the plugin subscribes in a namespace
the build registers. A row that counts entries past what the doctor keeps names
`ze show log recent` instead, which lists them. The command runs in the daemon.

```
ze request plugin restart <name>     # <name> is the plugin's configured name
```

The name may also follow its keyword, `ze request plugin restart name <name>`,
which is the form the web admin page posts. Both forms are the same command.

Restarting a running plugin stops it, which cuts the commands it was serving,
and starts it again; its failure policy is not applied, so a plugin whose
failure stops ze does not stop ze here. The order lifts a respawn-limit disable
and resets the plugin's respawn count, because the limit guards against a crash
loop nobody asked for and this restart was asked for. The daemon then respawns
the plugin and runs its startup handshake again, which delivers the running
configuration, and answers `plugin <name> started again`, or `plugin <name> was
running: stopped and started again` (the `was-running` field says which).

BGP sessions stay up. A restarted plugin that receives a peer's state is told
which sessions are up. When it also receives the peer's UPDATEs, Ze sends the
peer a ROUTE-REFRESH for each negotiated family, so the plugin learns the routes
again. A peer that does not support Route Refresh is asked for nothing: the
plugin holds its routes again after that peer's next session, which `ze request
peer <address> teardown 4` starts.
<!-- source: internal/component/bgp/reactor/register_process_replacement.go -- attachReplacedProcess -->

| Refusal | When |
|---------|------|
| `required argument missing: name` | no name was given. The daemon refuses the line against the command's schema, explains why it needs the name, and gives the full corrected command on its `fix:` line, before the command runs |
| `"request plugin restart <name> <other>" holds the word <other>, which request plugin restart does not take` | more than one name was given. The command takes one name, so the daemon refuses the second word before the command runs, and its `fix:` line names the command |
| `plugin <name> is not a configured plugin` | neither the configuration nor its auto-load started a plugin of that name. The name is refused, never guessed |
| `plugin <name> cannot restart itself` | the plugin sent the command for its own name. The restart waits until the plugin's calls into ze have ended, and this request is one of them, so it is refused before anything stops; type the command at the CLI |
| `plugin <name> was not restarted: a config transaction is in flight` | a reload or commit is running, whichever plugins it talks to; run the command again once it has answered |
| `plugin <name> was not restarted: the restart of plugin <other> is still in progress` | ze changes one plugin at a time; run the command again once that restart has answered |
| `plugin <name> was not restarted: ze is still <work>` | ze itself is busy with a plugin and no reload or commit is running: it is cleaning up after a plugin that exited, starting one again, finishing a removal, or rebuilding the peers. The message names the work, which ends without your help; run the command again after it |
| `plugin <name> was not restarted: its removal is still pending` | a reload removed the plugin and the removal has not settled: the plugin has not acknowledged it, or putting it back failed. `ze request reload` retries the removal's recovery |
| `plugin <name> cannot be restarted: no plugin server runs here` | the process that answered holds no plugin server; the fix is `ze start` |
| `plugin <name> cannot be restarted: plugin startup has not begun` | the daemon has not handed its plugins to a process manager yet |
| `plugin <name> cannot be restarted while startup is in progress` | plugin startup has not finished wiring runtime supervision yet; wait for startup to finish, run `ze show doctor`, then run `ze request plugin restart <name>` |
| `plugin <name> did not start again` | the restart itself failed. The plugin stays down, and `ze doctor` names it with the error |

The restart waits 3 seconds, the daemon's stop budget, for the stopped process
to clean up after its calls into ze. When one of those calls has not returned
by then, the restart fails rather than wait: the new process is stopped, the
plugin stays down under `doctor-plugin-stopped`, and the answer is `plugin
<name> did not start again` with the cause `the stopped process has not
finished its cleanup`. Until that cleanup has run, every restart of the plugin
is refused with the same cause and starts nothing, and so is a reload that
would start it again, because the late cleanup would remove what a new process
registered under the same name. Once the call returns, the restart works
again. A call that never returns ends only when ze restarts, so the answer and
the `doctor-plugin-stopped` row name the restart once the call has returned,
and a restart of the ze daemon if it never does: `sudo systemctl restart ze`
only when ze runs under ze.service, otherwise `ze signal stop`, then a start
the way ze was started.

Each refusal the command itself answers says why and names the command that
helps: `ze show doctor`, except for the missing server (`ze start`), a pending
removal (`ze request reload`), an unfinished cleanup (the restart once the
call has returned, or that restart of the ze daemon), and a self-restart or a
transaction in flight, which name the same restart command to run again.

In the interactive CLI (SSH and `ze cli`), Tab after `request plugin restart`
offers every configured plugin, the names the command knows; a plugin offered
can still meet a refusal above, such as a pending removal or an unfinished
cleanup. Each is marked `configured plugin, running: the restart stops it first` or
`configured plugin, not running`. The candidates are asked of the running
daemon at each Tab, so the marks follow the plugin's state. Shell completion
(`ze completion`) has no daemon to ask and offers no plugin names.

<!-- source: internal/component/plugin/server/register_plugin_restart.go -- handlePluginRestart, pluginRestartRefusal, pluginRestartFailure, completePluginRestart -->
<!-- source: internal/component/plugin/server/instance_record.go -- removalPendingOf -->
<!-- source: internal/component/plugin/server/reload_tx.go -- restartPluginReplacementMode, restartPluginProcess -->
<!-- source: internal/component/plugin/server/restart.go -- restartCleanupGrace, awaitReplacedCleanup, lateCleanupRecord -->
<!-- source: internal/component/plugin/server/startup.go -- runPluginPhaseWithin -->
<!-- source: internal/component/plugin/doctor/checks_runtime.go -- pluginStoppedRow -->
<!-- source: internal/component/plugin/process/manager.go -- RestartReenabled -->
<!-- source: internal/component/plugin/process/stopped.go -- RestartCommand -->
<!-- source: internal/core/ipc/yang/ze-system-cmd.yang -- request plugin restart -->

### request fleet disable

Takes this device out of the fleet its hub manages. It takes no argument.

```
ze request fleet disable
ze cli -c "request fleet disable"
```

The command stores the managed flag (`meta/instance/managed`) as false, then
ends the hub connection, and answers once the connection has ended. A
configuration the device was applying is applied first. The device keeps the
configuration it runs. The command needs no hub and no connection, so it also
works on a managed device whose configuration names no hub. When sent over a
hub command relay (`request fleet command`), it is refused because severing the
connection requires local access on the device (`ze request fleet disable`).

<!-- source: internal/component/managed/cmd_fleet.go -- handleFleetDisable -->

With no daemon running, `ze request fleet disable` writes the flag into the
store and the next `ze start` follows it. While a daemon owns the store, the
same line is sent to that daemon.

| Field | Meaning |
|-------|---------|
| `managed` | The flag the command stored: `false` |
| `client` | The daemon's hub client after the command: `stopped`, `not-started` in a daemon that started unmanaged, `no-daemon` when the flag was written with no daemon running |
| `connection` | `not-connected`, or `no-daemon` |
| `note` | What the command did, in one sentence: the hub connection was closed, there was none to close, or no daemon runs |

<!-- source: internal/component/managed/cmd_fleet.go -- disableOnDaemon, disableStopped, changeFleetLocal, fleetChange -->
<!-- source: internal/component/managed/register.go -- request fleet disable registration -->
<!-- source: internal/component/managed/yang/ze-managed-cmd.yang -- container disable -->

### request fleet enable

Puts this device back in the fleet. It takes no argument.

```
ze request fleet enable
ze cli -c "request fleet enable"
```

The command stores the managed flag as true. A daemon that started managed
then starts its hub client from the configuration it runs, with no restart,
and the device fetches from its hub. A daemon that started unmanaged stores
the flag and answers that the hub connection starts at the next `ze start`.
With no daemon running, `ze request fleet enable` writes the flag into the
store and the next `ze start` follows it.

The command is refused, and the flag left as it was, while the configuration
the device runs names no hub-level `client` block. Add the block to this
device's configuration on the hub, then provision the device again:

```
ze init --managed --force
```

| Field | Meaning |
|-------|---------|
| `managed` | The flag the command stored: `true` |
| `client` | The daemon's hub client after the command: `running`, `not-started` in a daemon that started unmanaged, `no-daemon` when the flag was written with no daemon running |
| `connection` | `connected`, `not-connected` while the client is still connecting, or `no-daemon` |
| `note` | What the command did, in one sentence: the hub client started, one already ran, or the connection starts at the next `ze start` |

<!-- source: internal/component/managed/cmd_fleet.go -- enableOnDaemon, enableStopped, requireDeclaredHub, noDeclaredHub -->
<!-- source: internal/component/managed/register.go -- request fleet enable registration -->
<!-- source: internal/component/managed/yang/ze-managed-cmd.yang -- container enable -->

### show fleet | status

Where this device stands with the hub that manages its configuration.
Read-only. It takes no argument.

```
ze show fleet '|' status
ze cli -c "show fleet | status | json"
```

The answer is one document. Most of it is read from the store, so the command
answers with no daemon running. With a daemon running, `ze show fleet '|' status`
asks it first and prints its answer, and `daemon-answered` says which of the
two you are reading.

| Field | Meaning |
|-------|---------|
| `managed` | The device follows a hub: the store key `meta/instance/managed` is `true` |
| `frozen` | The store refuses a local change to the device's own configuration, naming `request fleet disable`. True when the device is managed and its daemon runs a stored configuration, or when no daemon runs and the device is managed. A daemon started from a file or from standard input is never frozen, so `frozen` is false there even when `managed` is true |
| `hub-declared` | The device's configuration holds a hub-level `client` block |
| `hub-name`, `hub-address` | The name and `host:port` of that block, empty when `hub-declared` is false |
| `baseline-recorded` | The store holds a baseline in `meta/managed/base-version` |
| `baseline-hash` | The version hash of the last configuration the hub gave, empty when none is recorded |
| `active-recorded` | The store holds the device's own configuration |
| `active-hash` | The version hash of that configuration, empty when the store holds none |
| `diverged` | Both hashes are recorded and they differ. A device with no baseline is not diverged |
| `daemon-answered` | A running daemon produced this answer |
| `client` | The daemon's hub client: `running`, `stopping` while a stop such as `request fleet disable` is in progress (the status never waits for it), `stopped`, or `not-started` in a daemon that started unmanaged and so owns no hub client. `no-daemon` when no daemon answered |
| `connection` | `connected` once the hub accepted the client, until that connection ends; `not-connected` otherwise. `no-daemon` when no daemon answered |
| `holding` | `holding` when the client's last fetch applied nothing, because the configuration the device runs differs from its baseline or could not be compared with it; `not-holding` otherwise. `no-daemon` when no daemon answered |
| `held-by-hub` | The version of the copy of this device's configuration the hub keeps, as the hub's last fetch answer named it (`held-version`): what `update fleet divergence name <client> adopt version <hash>` and the revert on the hub take. `none` when the hub keeps no copy, `not-fetched` before the hub answered a fetch of this run of the client or when the daemon runs no hub client. `no-daemon` when no daemon answered |
| `revert-offered` | What the hub's last fetch answer said of a revert (`discard-version`): `none` when it offered none, `offered` when it offered to discard the version this device runs, `stale` when it named another version, so the offer does not apply to what the device runs now. `not-fetched` and `no-daemon` as for `held-by-hub` |
| `chain-hash` | The persisted or runtime 40-character lowercase hex SHA-1 configuration hash chain head (`meta/managed/chain-state`), or `none` when unanchored |
| `chain-state` | Runtime hash-chain synchronization state: `in-sync` (client and hub chains agree), `mismatched` (chains disagree or resync failed), `uninitialized` (not yet anchored), or `no-daemon` when no daemon answered |
| `last-resync` | Delivery method of the last configuration change applied in this daemon run: `none`, `diff`, or `full-replay` |
| `relay-grant` | `granted` when the configuration the device runs lets its hub run commands on it, `not-granted` when it does not. A daemon that started unmanaged says `not-granted`. `no-daemon` when no daemon answered |
| `relay-profile` | The authorization profile that limits those commands (`relay-profile` in the `client` block), or `none`. `no-daemon` when no daemon answered |
| `relay-held` | How many commands of the hub were ended and have not stopped, `0` to `4`. Each keeps one of the four places for commands of the hub until it stops. `no-daemon` when no daemon answered |

The command refuses, and prints no status, when the store cannot be opened or
one of the keys above cannot be read: `ze show data check` says why. It also
refuses when the `plugin` block of the configuration cannot be read, and names
`ze config validate`.

<!-- source: internal/component/managed/cmd_fleet.go -- fleetStatus, answerFleetStatusWith, readFleetStatus, decodeDaemonFleetStatus, daemonClientReport, reportOf, hubAnswerOf, heldByHubWord, revertOfferedWord -->
<!-- source: internal/component/managed/chain.go -- ChainStatus, NewChainAccess, ChainStateInSync, ChainStateMismatched, ChainStateUninitialized, ChainStateNoDaemon, LastResyncNone, LastResyncDiff, LastResyncFullReplay -->

### show fleet devices

Run `ze cli -c "show fleet devices"` on the hub to list devices by name.
The table includes disconnected devices, declarations that have never
connected and retained records whose client entry was removed. Use
`ze cli -c "show fleet devices | limit label site=lon"` for devices whose
declaration assigns the label `site=lon`. A removed device has no labels.

| Columns | What they tell you |
|---------|--------------------|
| `connected`, `ever-connected`, `connected-since`, `last-seen`, `source-address` | Whether the device has a session now, whether it has ever authenticated, when the most recent session opened and closed, and which address the hub saw |
| `hub-version`, `device-version`, `last-fetch`, `last-fetch-result` | The hash the hub currently serves, the hash the device presented on its last fetch, when it fetched, and whether the hub served a configuration, confirmed it was current or returned an error |
| `running-version` | The hash the device last said it runs: the one it presented on a fetch or the one it acknowledged as applied, whichever came last. After a push it is the new hash, while `device-version` is still the one before. A configuration edited on the device shows here from its next fetch on |
| `config-state`, `diverged` | A held configuration is `diverged`. Otherwise a device that has never fetched is `never-fetched`, a refused acknowledgement is `rejected`, and an applied acknowledgement for the hub's current hash is `in-sync`. The other devices are `pending` |
| `labels`, `removed` | The labels on the current declaration and whether the hub retains history for a device whose declaration is gone |
| `unreadable` | Whether the hub holds a history record of the device that it cannot read. The empty times and versions of such a row are then unknown, and do not mean that the device never connected. `ze show doctor` names the record |
| `relay-grant`, `relay-profile` | What the device last stated that this hub may run on it, connected or not. `granted` comes with the name of the authorization profile, `not-granted` with `none`. Both read `not-known` for a device that stated nothing, such as one that has not connected yet or one that runs an older version of Ze |

Run `ze cli -c "show fleet device | limit name edge-01"` to read the same fields
for one device with its first connection, most recent acknowledgement,
fetch and acknowledgement errors, removal time, and record storage status.
`ze show fleet device edge-01` is the short form of the same command. A name
the hub does not hold, or one you may not read, is refused the same way: the
refusal lists up to 16 of the devices the hub holds that you may read and
directs you to `show fleet devices`. When the running hub cannot supply
its registry, the error directs you to `ze show doctor`.

<!-- source: internal/component/managed/cmd_devices.go -- handleFleetDevices, handleFleetDevice, relayColumns, registryReadRefusal -->
<!-- test: internal/component/managed/cmd_devices_test.go TestShowFleetDevicesRelayGrant -->

### show fleet divergence list

On a hub: every managed client whose held configuration the hub keeps. A
managed client that holds, because its own configuration was changed on the
device, sends the hub a copy of the configuration it runs. It takes no
argument.

```
ze show fleet divergence list
ze cli -c "show fleet divergence list"
```

One row per copy, sorted by client:

| Field | Meaning |
|-------|---------|
| `client` | The managed client the copy is held for |
| `declared` | `true` when a server block declares the client. `false` is an orphaned copy: the hub serves no such client, so the client cannot connect to resolve it |
| `device-version` | The hash of the configuration the client runs, computed by the hub over the copy |
| `hub-version` | The hash of the configuration the hub serves the client, empty when the hub holds none for it |
| `edited-at` | When the client's configuration was written on the client, empty when its store records no time |
| `received-at` | When the hub stored the copy |
| `revert` | The revert decision the copy carries: `none` when none was taken, `pending` while the client is offered it at its next fetch, `void` when the hub now serves the client another configuration than the one the decision was taken on, so the client is offered nothing and keeps holding |
| `unreadable` | Present only when the store could not read the copy, or the configuration the hub serves the client: what could not be read, on one line; check the store with `ze show data check`. A row whose copy could not be read answers only `client` and `declared`. A row whose served configuration could not be read also answers `device-version`, `edited-at` and `received-at` from the copy, and leaves `hub-version` and `revert` empty. The other rows are answered as usual |

The copies are in the hub's store, so the command answers with the hub
running or stopped. Only the running hub knows which clients its server
serves, so `ze show fleet divergence list` asks a running hub first and shows
its answer. With no hub running, `declared` is read from the server blocks of
the hub's stored configuration: the clients the next `ze start` serves.

A running hub lists only the devices your account may read: those for which
its profile allows `show fleet device | limit name <device>`
([Which Devices an Account Sees](../fleet-config/index.md#which-devices-an-account-sees)).

<!-- source: internal/component/managed/cmd_divergence_show.go -- handleDivergenceList, answerDivergenceListWith, readDivergenceList, divergenceRowOf, storedServedClients, daemonServedClients, daemonDivergenceList -->
<!-- source: internal/component/managed/register.go -- show fleet divergence list registration -->
<!-- source: internal/component/managed/yang/ze-managed-cmd.yang -- container list -->

### show fleet divergence

On a hub: what differs between the configuration the hub serves a managed
client and the one the client holds. Narrow to one client with `| limit name <client>`.

```
ze cli -c "show fleet divergence | limit name edge-01"
```

The answer carries every field of the list row, and:

| Field | Meaning |
|-------|---------|
| `unchecked-plugins` | The external plugins whose sections the hub could not check when it took the copy |
| `diff-available` | `true` when the hub compared the two configurations |
| `change-count` | The number of changes, absent when the diff is not available |
| `changes` | Each change from the hub's configuration to the client's: `path`, `change` (`added`, `removed` or `changed`), `old` and `new`. A value under a secret leaf is shown masked, and so is each secret inside a template. `secret-changed` is `true` when a secret inside a template changed and the two masked texts do not show it |
| `diff-unavailable` | Why the diff is not available, and the command that fixes it, when it is not |
| `revert-void` | When `revert` is `void`: the hash of the configuration the decision was taken on, the one the hub serves now, and, last, the revert to run again |

The answer never carries the text of either configuration: both carry the
client's secrets. The diff compares the whole configuration, as
`ze config diff` does. When the hub cannot parse one of the two, because it
holds a section of an external plugin the hub did not start, the answer still
carries the hashes and the times, `diff-available` is `false`, and
`diff-unavailable` names the plugins. A client with no copy is refused, and
the refusal names `show fleet divergence list`. A running hub refuses a device
your account may not read in the same words. A word after the client name is
refused, beside a running hub and with the hub stopped alike, and the refusal
names the word; `update ... adopt` and `request ... revert` refuse a word they
do not declare the same way.

In the interactive CLI, Tab after `| limit ` offers `name`.

<!-- source: internal/component/managed/cmd_divergence_show.go -- answerDivergenceShowWith, divergenceShowLimitName, readDivergenceDetail, divergenceDiff, divergenceParseRefusal, divergenceChanges, handleDivergenceShow -->
<!-- source: internal/component/managed/register.go -- show fleet divergence registration, ze-managed:fleet-divergence-show -->
<!-- source: internal/component/managed/yang/ze-managed-cmd.yang -- container divergence -->

### update fleet divergence name adopt

On a hub: make the copy the hub keeps of a holding client's configuration
the configuration the hub serves that client, so the client stops holding.
It takes the client's name and the `device-version` that
`show fleet divergence | limit name <client>` answered.

```
ze update fleet divergence name edge-01 adopt version 3f9c2a7e1b0d4c58
ze cli -c "update fleet divergence name edge-01 adopt version 3f9c2a7e1b0d4c58"
```

| Field | Meaning |
|-------|---------|
| `client` | The client whose copy was adopted |
| `device-version` | The hash of the adopted copy: the configuration the client runs |
| `stamp` | The version of `client-<name>.conf` the copy became |

The hub publishes the copy as a new version of `client-<name>.conf`, removes
the copy, and tells the client, which finds its hub current and records the
hash as its baseline. The check of the hash, the write and the removal run
under one lock, so a newer copy from the client cannot slip between them.
Nothing is written when the hash is not the copy's (the refusal names the
copy's hash, then `show fleet divergence | limit name <client>`), when the hub keeps
no copy for the client, when no server block declares it or your account may
not read it (one refusal for both), or when a change to `client-<name>.conf` is staged (the fix is
`ze config edit client-<name>.conf`). Beside a running hub, `ze update`
sends the line to it. With the hub stopped it is refused, fix `ze start`:
only the running hub records the audit action `fleet-divergence-adopt`, so an
adopt is taken only there. `update` needs the edit permission.

<!-- source: internal/component/managed/cmd_divergence.go -- handleDivergenceAdopt, updateDivergenceAdoptLocal, adoptLocal, adoptThroughDaemon, adoptHeld, adoptHeldLocked -->
<!-- source: internal/component/managed/register.go -- ze-managed:fleet-divergence-adopt, update fleet divergence name adopt registration -->
<!-- test: internal/component/managed/cmd_divergence_adopt_test.go TestAdoptServesHeldBytes, TestAdoptRefusesStaleHash, TestAdoptRefusesUndeclaredClient, TestAdoptRefusesStagedCandidate, TestAdoptLocalOnStoppedHubRefused -->

### request fleet divergence name revert

On a hub: decide that a holding client drops the configuration it runs and
takes the one the hub serves it. It takes the client's name and the two
hashes that `show fleet divergence | limit name <client>` answered: the `device-version` as
`version` and the `hub-version` as `hub-version`.

```
ze request fleet divergence name edge-01 revert version 3f9c2a7e1b0d4c58 hub-version 8a1d0c6e2f4b9a73
ze cli -c "request fleet divergence name edge-01 revert version 3f9c2a7e1b0d4c58 hub-version 8a1d0c6e2f4b9a73"
```

| Field | Meaning |
|-------|---------|
| `client` | The client the revert was decided for |
| `device-version` | The hash of the copy the client is to discard |
| `hub-version` | The hash of the configuration the hub serves the client: the one the client takes |

The hub stores the decision with the copy, bound to the two hashes you gave,
and tells the client. The hub's answer to the client's next fetch offers the revert
only while the client still runs `device-version` and the hub still serves
`hub-version`; the client then applies the hub's configuration, as any change
from its hub, and acknowledges it, and the hub removes the copy. A client that
is not connected takes it at its next connection. A newer copy from the
client replaces the record and drops the decision, and a new configuration
for the client on the hub makes it `void` in the show. Nothing is stored when
`version` is not the copy's hash, or `hub-version` is not the hash of what
the hub serves the client now (each refusal names the current hash, then
`show fleet divergence | limit name <client>`), when the hub keeps no copy for the
client, when no server block declares it or your account may not read it (one
refusal for both), or when the hub holds no configuration for it. Beside a running hub, `ze request` sends the line to
it; with the hub stopped it is refused with `ze start` as the fix, because
only the running hub records the decision in its audit log and offers it.
`request` needs the edit permission, and the hub records the audit action
`fleet-divergence-revert`.

<!-- source: internal/component/managed/cmd_divergence.go -- handleDivergenceRevert, requestDivergenceRevertLocal, revertLocal, revertThroughDaemon, revertHeld, revertHeldLocked -->
<!-- source: internal/component/managed/hub/managed.go -- HandleConfigFetch -->
<!-- source: internal/component/managed/register.go -- ze-managed:fleet-divergence-revert, request fleet divergence name revert registration -->
<!-- test: internal/component/managed/cmd_divergence_revert_test.go TestRevertStoresDecisionAndNotifies, TestRevertRefusesStaleHash, TestRevertRefusesHubWrittenSinceShow, TestRevertThroughDaemonSendsBothHashes, TestRevertRefusesUndeclaredClient, TestRevertLocalOnStoppedHubRefused, TestShowDivergenceReportsVoidDecision -->

### request fleet command

On a hub: relay an operational command, help lookup, or labeled group read to
connected managed devices over their existing hub-client session. A device only
accepts relayed commands when its own configuration sets `relay-profile` under
its `hub client` block.

```
ze cli -c 'request fleet command device edge-01 run "show system uptime"'
ze cli -c 'request fleet command device edge-01 operate "clear bgp peer 192.0.2.1"'
ze cli -c 'request fleet command device edge-01 help "show fleet"'
ze cli -c 'request fleet command label rack=r1 run "show fleet"'
```

| Subcommand | Meaning |
|------------|---------|
| `device <name> run "<cmd>"` | Execute a read-only command on `<name>` (`read` class). Streaming-only commands are refused (`monitor fleet command` runs monitors). |
| `device <name> operate "<cmd>"` | Execute a state-changing or operational command on `<name>` (`operate` class), subject to the device's `relay-profile`. |
| `device <name> help ["<prefix>"]` | Fetch command help from `<name>` for an optional command prefix (`read` class). |
| `label <key=value> run "<cmd>"` | Fan out a read-only command across every connected, authorized device carrying `<key=value>` (returning per-device results bounded at 4 MiB total). It runs as a fleet task that `show fleet task` lists and `request fleet task` cancels while it runs, and is refused when 24 operator tasks are active or the hub cannot record the task in its store. |

Single-device `run`, `operate`, and `help` answer their caller at once and open no
background task; each relayed execution is bounded on the device by up to four
concurrent relay slots, 4 MiB response output (and 1 MiB per wire line), and a
5-minute deadline. On-request
Tab and `?` completion after the device or label name completes the inner line
from the target device within a 2-second timeout. Every accepted attempt writes a
`command.relay` audit entry on both the hub and the device; pre-dispatch refusals
and hub admission denials are audited on the hub (up to 24 entries per account
per hour, followed by a counted summary entry). Devices named `run`, `operate`,
or `help` cannot be addressed by relay commands until renamed.

<!-- source: internal/component/managed/cmd_relay.go -- registerRelayCommands, executeSingleDeviceRelay, handleFleetCommandDeviceRun, handleFleetCommandDeviceOperate, handleFleetCommandDeviceHelp, handleFleetCommandLabelRun, ExecuteRelayGroupRead, completeRelayDeviceWithClass, completeRelayLabelRun -->
<!-- source: internal/component/managed/relay.go -- startRelaySession, execute, executeComplete, executeHelp -->
<!-- source: internal/component/managed/hub/managed_relay.go -- ManagedServer.RelayExecute, ManagedServer.RelayHelp, ManagedServer.RelayComplete -->
<!-- source: internal/component/managed/yang/ze-managed-cmd.yang -- container command -->
<!-- test: test/managed/fleet-command-relay.ci -->

### show fleet task

On a hub: list the tasks it keeps, or open one. A task is a configuration push, a
divergence decision, a diagnostic tool run, or a command run on a label.

```
ze show fleet task
ze show fleet task task-12
ze show fleet task '|' limit state failed
ze show fleet task '|' limit id task-12 '|' limit cursor <cursor>
```

One task answers `results`, with the `state`, `reason` and times of each device that you
may read, and `audit-ids`, the entries of `show fleet audit` that belong to it.
`degraded` is true when the hub could not read all of its saved tasks, and `not-saved`
marks a task it could not save. See
[Fleet Tasks](../fleet-config/index.md#fleet-tasks).
<!-- source: internal/component/managed/cmd_tasks.go -- handleFleetTask, handleFleetTaskDetail, fleetTaskTargetRow -->
<!-- test: test/managed/fleet-task-show.ci -->

### request fleet task

On a hub: retry the failed devices of a finished task, or cancel an active one.

```
ze cli -c 'request fleet task id task-12 retry'
ze cli -c 'request fleet task id task-12 cancel'
```

A retry needs the right to do the same work on each device. It answers the new task's
`id`, `retry-of`, the `devices` it covers, and `left-out` with a reason for each device
it did not take. Retrying `diagnostic-run` runs the tool's registered command, and
retrying `relayed-command` runs its kept command when it was neither masked nor
truncated at 1,024 bytes (at most 200 devices). Both commands write a fleet audit entry
for each device.
<!-- source: internal/component/managed/cmd_tasks_actions.go -- fleetTaskRetryDoc, handleFleetTaskRetry, handleFleetTaskCancel, executeRetrySideEffect -->

### request fleet tool

On a hub: run a declared read-only diagnostic tool (`inspect` or `diagnose`,
no `${...}` placeholders) over 1 to 200 named devices, starting a cancellable
`diagnostic-run` task.

```
ze cli -c 'request fleet tool id system-version run "edge-01 edge-02"'
```

Checks in order before sending to any device: tool exists, 1..200 unique
devices, every device is declared and visible to the caller, caller holds relay
`read` class on each device, the request authorizer permits running the tool's
command on each device, and active-task bounds hold.
<!-- source: internal/component/managed/cmd_tool.go -- handleFleetToolRun, DeviceWideTools -->
<!-- test: test/web/fleet-run-diagnostic.wb -->

### monitor fleet command

On a hub: stream a continuous monitoring command from one connected managed
device over SSH, the web terminal stream (`/cli/stream`), REST stream, or gRPC
stream until stopped by the caller or device disconnect.

```
ze cli -c 'monitor fleet command device edge-01 run "monitor event"'
```

Only streaming-capable monitor commands are accepted under `monitor fleet
command device <name> run "<cmd>"`. Each hub and device authorization check and
`command.relay` audit rule matches `request fleet command`, bounded by four
concurrent device relay slots (64 across the hub), 4 MiB total streamed output, a
5-minute maximum stream duration, and 10-second consumer stall cancellation.

<!-- source: internal/component/managed/cmd_relay.go -- registerRelayCommands, handleMonitorFleetCommandDeviceRun, completeRelayDeviceMonitor -->
<!-- source: internal/component/managed/relay_stream.go -- runMonitor -->
<!-- source: internal/component/managed/hub/managed_relay_monitor.go -- ManagedServer.RelayMonitor, handleInboundRelayEvent -->
<!-- source: internal/component/managed/yang/ze-managed-cmd.yang -- container monitor -->
<!-- test: test/managed/fleet-command-relay.ci -->
<!-- test: internal/component/managed/cmd_fleet_test.go TestFleetStatusHeldFields -->
<!-- source: internal/component/managed/baseline.go -- ManagedFlag, ActiveVersion, BaselineVersion -->
<!-- source: internal/component/config/storage/freeze.go -- refuseFrozenConfigLocked -->
<!-- source: cmd/ze/hub/managed_owner.go -- state -->
<!-- source: internal/component/managed/register.go -- show fleet | status registration -->
<!-- source: internal/component/managed/yang/ze-managed-cmd.yang -- container fleet -->

### show host

Host hardware inventory. Read-only. Walks sysfs/procfs (and issues best-effort
`ethtool` ioctls for NIC firmware/rings) to produce a structured JSON description
of the machine. Served by the daemon when reachable; when the daemon gives no
answer it falls back to the same in-process detection library, so `show host`
works whether or not the daemon is up. The fallback then adds a note on stderr
that says this `ze` process answered, why the daemon did not (nothing listens, or
this account has no credentials for it), and the command that gets the daemon's
answer; stdout holds the inventory alone. A daemon that refuses the login is
reported as a refused login, and nothing is answered. `show host trend` has no
local answer: with no daemon answer it refuses, naming the same cause and its fix.
JSON output for pipeline consumption (`jq`, Prometheus scrapers, SNMP shims).

```
ze show host                       # Overview; deeper sections summarized
ze show host '|' recursive         # Full inventory (every section expanded)
ze show host '|' cpu               # CPU only (same as | get cpu)
ze show host '|' nics              # Physical NICs (virtual interfaces filtered)
ze show host '|' dmi               # DMI/SMBIOS board identity
ze show host '|' memory            # /proc/meminfo (incl. hugepages) + ECC counters (edac)
ze show host '|' thermal           # hwmon sensors + per-CPU throttle counts
ze show host '|' storage           # Block devices + NVMe firmware
ze show host '|' kernel            # Kernel release, redacted cmdline, microcode, arch flags
ze show host '|' platform          # Runtime platform type and capabilities
ze show host '|' status            # Host health, platform, and memory status
```

You can type a registered view directly after `show host`. For example,
`ze show host kernel` selects the same section as `show host | kernel` in
the CLI. An unknown view produces an error listing the available views.

A section is collected only when the chain asks for it, through its alias,
`| get <section>`, `| depth <n>` or `| recursive`.

### Demo: Check a Linux machine before starting Ze

We’ll find the Linux version, count processor cores and check how much memory is available. These checks still work when the Ze service is stopped.

[Download the asciicast recording](../../../../assets/demos/host-inventory.cast?v=b1b4c516ad) · [Plain-text transcript](../../../../assets/demos/host-inventory.txt?v=c197a8f8ea)

Recorded with Ze dev-26.51.50 in a Linux namespace lab using Ze recorder. Duration: 1 minute 11 seconds.

```console
An operator needs to inspect an unfamiliar Linux host before starting Ze.

$ ze show host '|' kernel '|' yaml
The complete live kernel inventory is displayed.

$ ze show host '|' cpu '|' yaml
The complete CPU topology, model, core, and thread inventory is displayed.

$ ze show host '|' memory '|' yaml
The complete memory capacity, availability, cache, swap, and ECC inventory is displayed.

The commands work without a running Ze daemon. Every field returned by `ze show host` remains visible and machine-readable.
```


<!-- source: internal/plugins/host-cmd/cmd/show_host.go -- registerShowHost -->
<!-- source: internal/plugins/host/host.go -- runShowOfflineData offline fallback (command.MustRegisterOfflineDataFallback in register.go) -->
<!-- source: internal/component/host/inventory.go -- Inventory struct and types -->

Online (daemon) and offline (fallback) paths share the same detection library, so
the JSON shapes are identical either way.

`ze request system storage grow` is the command that grows the persistent
storage of an appliance to the size of its disk. The daemon serves it on every
command surface. On an appliance with an ext4 `/perm` partition on a
512-byte-sector GPT disk it extends the GPT partition, updates the kernel's
partition size with `BLKPG_RESIZE_PARTITION`, and grows the mounted ext4
filesystem online. It returns `changed`, `message`, `device`, `disk-bytes`,
`partition-bytes-before`, `partition-bytes-after`, `filesystem-bytes-before`,
`filesystem-bytes-after`, and `duration-ms`. On a system that is not a Ze
appliance (or fails those checks) it refuses and changes no disk.

<!-- source: internal/plugins/host-cmd/yang/ze-host-request-cmd.yang -- request system storage grow -->
<!-- source: internal/plugins/host-cmd/cmd/storage_grow_linux.go -- handleStorageGrow -->
<!-- source: internal/plugins/host-cmd/cmd/storage_grow_other.go -- handleStorageGrow -->

**Sections:**

| Section | Fields (kebab-case keys) |
|---------|--------------------------|
| `cpu` | `vendor`, `model-name`, `family`, `model`, `stepping`, `logical-cpus`, `physical-cores`, `threads-per-core`, `hybrid`, `scaling-driver`, `hwp-available`, `base-freq-mhz`, `max-freq-mhz`, `microcode`, `numa-nodes[]` (multi-node hosts), `cores[]` with per-core `role` (`performance`/`efficient`/`uniform`), `numa-node` (multi-node hosts), `smt-siblings[]` (when SMT siblings exist), `current-freq-mhz`, `core-throttle-count`, `package-throttle-count` |
| `nics` | Per physical interface: `name`, `driver`, `pci-vendor`, `pci-device`, `numa-node` (multi-node hosts), `mac`, `link-speed-mbps`, `duplex`, `carrier`, `rx-queues`, `tx-queues`, `ring-rx`, `ring-tx`, `firmware-version` |
| `dmi` | `system-vendor`, `system-product`, `board-*`, `bios-*`, `chassis-*` |
| `memory` | `total-bytes`, `free-bytes`, `available-bytes`, `buffers-bytes`, `cached-bytes`, `swap-total-bytes`, `swap-free-bytes`, `hugepages-total`, `hugepages-free`, `hugepage-size-bytes`, `ecc-correctable-errors`, `ecc-uncorrectable-errors`, `ecc-present` |
| `thermal` | `sensors[]` (hwmon: `name`, `device`, `temp-mc`, `alarm`; a reading of 0 is listed as 0), `throttle[]` (per-CPU `core-throttle-count`, `package-throttle-count`), `errors[]` (`path`, `error`: a hwmon channel whose value could not be read, so it has no entry in `sensors[]`) |
| `storage` | `devices[]` with `name`, `size-bytes`, `model`, `serial`, `transport` (`nvme`/`sata`/`mmc`/`virtio`/`unknown`), `rotational`, `nvme-firmware-version` (NVMe only), `smart` (via direct ioctl, no smartctl binary: `healthy`, `temp-celsius`, `power-on-hours`, `error-count`, `percent-used` (NVMe), `available-spare` (NVMe); `unavailable` + `unavailable-note` when device lacks SMART or insufficient privileges); `persistent` (when `/perm` is mounted or unreadable: `device`, `disk-bytes`, `partition-bytes`, `filesystem-bytes`, `growth` (`grown`/`not-grown`/`unknown`), `growth-error` (when unreadable), `project-quota` (`enforced`/`not-enforced`/`no-feature`/`unknown`/`unspecified`)) |
| `kernel` | `release`, `version`, `architecture`, `cmdline` (sensitive parameters replaced with `<redacted>` through `redact.KernelCmdline`), `boot-time` (RFC3339), `boot-time-unix`, `microcode-revision`, `arch-flags[]` (security-relevant subset: `smep`, `smap`, `ibt`, `user_shstk`, `ibrs`, `ibrs_enhanced`, `ssbd`) |
<!-- source: internal/component/host/kernel_linux.go -- Detector.DetectKernel -->
<!-- source: internal/core/redact/cmdline.go -- KernelCmdline -->

All temperatures are reported in **millicelsius** (kernel hwmon convention).
All sizes in **bytes**. All frequencies in **MHz**. Unreadable sysfs files
are omitted from the JSON rather than returning `null` or an empty string.
Permission errors are recorded in the inventory's `errors[]` array.

**Virtual interface filtering**: `ze show host '|' nics` only reports physical
interfaces. The filter is structural (presence of
`/sys/class/net/<n>/device/`) rather than a driver-name allowlist, so
new virtual drivers (wireguard, ipvlan, etc.) are filtered uniformly.

**Platform**: Linux only. Darwin and other platforms return
`ErrUnsupported` per section; `ze show host` reports "unsupported on this
platform" so scripts can probe gracefully.

### show system kernel

Read-only Linux kernel audit command. It separates live runtime facts read from
`/proc` and `/sys` (`runtime`) from root-slot build provenance read from
`/etc/ze/kernel-manifest.json` (`provenance`) and running-versus-installed
checks (`verification`). Every missing or unreadable item appears in
`unavailable` with a reason instead of an empty value.

The daemon serves `show system kernel` across CLI, SSH, REST, gRPC, Web, and
MCP with read-only RBAC. When no daemon answers, `ze show system kernel` falls
back to the same in-process evaluator offline and prints an offline note on
stderr. Both routes produce identical JSON.

On Ze appliances (`installation-mode: appliance`), `show system kernel` verifies
running `release`, `architecture`, ELF `build-id`, and `/proc/config.gz`
`config-sha256` against `/etc/ze/kernel-manifest.json` and `/lib/modules`. On
externally managed Linux hosts (`installation-mode: host-managed`), it reports
`provenance.status: absent` and `verification.status: unverifiable` while still
returning every available runtime fact and CPU vulnerability mitigation.

Sensitive parameters in `/proc/cmdline` are replaced with `<redacted>` through
the shared `redact.KernelCmdline` helper, and `runtime.command-line-redacted`
records whether any token changed. On non-Linux hosts, the command returns an
unsupported-platform error.

```
ze show system kernel                        # Full kernel audit document
ze show system kernel '|' status             # Installation mode, provenance, and verification status
ze show system kernel '|' summary            # Compact running kernel and provenance summary
ze show system kernel '|' runtime            # Live /proc and /sys kernel metadata (get runtime)
ze show system kernel '|' provenance         # Build manifest provenance (get provenance)
ze show system kernel '|' mitigations        # CPU vulnerability mitigations (get runtime.mitigations)
ze show system kernel '|' patches            # Ordered build patches (get provenance.patches)
ze show system kernel '|' verification       # Running-versus-installed checks (get verification)
ze show system kernel '|' get <branch>       # Extract one branch or nested field
ze show system kernel '|' depth <n>          # Expand nested branches to depth N
ze show system kernel '|' recursive          # Expand every nested branch
ze show system kernel '|' json               # Structured JSON (also | yaml and | table)
ze show system kernel '|' mitigations '|' where status == vulnerable
```

<!-- source: internal/plugins/host-cmd/yang/ze-host-cmd.yang -- container kernel -->
<!-- source: internal/plugins/host-cmd/cmd/show_system_kernel.go -- registerShowSystemKernel, handleShowSystemKernel -->
<!-- source: internal/plugins/host/kernel_audit.go -- runShowSystemKernelOffline -->
<!-- source: internal/component/host/show_system_kernel.go -- EvaluateShowSystemKernel -->

| Top-level key | Meaning |
|---------------|---------|
| `installation-mode` | `appliance` on a Ze appliance root, or `host-managed` on an externally managed Linux host |
| `runtime` | Live facts: `release`, `version`, `architecture`, `machine`, `build-id`, `build-date`, `compiler`, `config-sha256`, `command-line`, `command-line-redacted`, `tainted`, `microcode-revision`, `security-flags[]`, and dynamic `mitigations[]` (`name`, `status`, `detail`) |
| `provenance` | Root-slot `/etc/ze/kernel-manifest.json` data: `status` (`present`, `absent`, `malformed`), `manifest-path`, `reason`, `schema-version`, `kernel-release`, `architecture`, `build-id`, `build-date`, `compiler`, `config-sha256`, `vmlinuz-sha256`, `upstream-version`, `source-url`, `source-sha256`, `source-revision`, `builder`, `profile`, `patches[]`, and explicit `security-backports[]` |
| `verification` | `status` (`verified`, `mismatch`, `unverifiable`), `checks[]` (`name`, `status`, `runtime`, `expected`, `detail`), and `discrepancies[]` (`field`, `runtime`, `expected`, `detail`) |
| `unavailable` | Explicit rows (`item`, `reason`) for every missing, unreadable, or unmounted source |

`show system kernel` declares zero `| limit` keys and zero default selector.
You can type a registered view name directly after the command (for example,
`show system kernel status`), and any unknown trailing word is refused with the
available pipe views.

<!-- source: internal/component/host/kernel_audit.go -- KernelAudit, detectKernelAuditFromRoot -->
<!-- source: internal/component/host/kernel_audit_verify.go -- readKernelManifest, verifyKernelAudit -->
<!-- source: internal/core/redact/cmdline.go -- KernelCmdline -->

### show host trend

Lists the host resources the daemon watches for growth that ends in
exhaustion. The daemon's trend monitor samples each resource with a built-in
rule and warns on the report bus when one is heading for exhaustion; this
command shows every rule, whether or not it warns. Read-only, and served by the
daemon on every command surface. The first version has one rule,
`kernel-memory`: the kernel memory that cannot be reclaimed (`SUnreclaim`),
against a limit of that level plus `MemAvailable`.

```
ze show host trend                 # Every rule, JSON
ze show host trend '|' yaml        # The same answer as YAML
```

The answer is one object per rule under `rules`:

| Key | Present | Meaning |
|-----|---------|---------|
| `name` | always | The rule, for example `kernel-memory` |
| `state` | always | `not-present` (the resource does not exist on this box), `warming-up` (not observed long enough to judge), `quiet`, `confirming` (growth seen, not yet confirmed), `active` (the warning stands) or `unreadable` |
| `unit` | always | What `level`, `limit` and `growth` count: `bytes` |
| `observed-seconds` | always | How long the rule has watched the resource without a gap, counted in closed buckets (hours, for `kernel-memory`) |
| `level`, `limit` | when the latest sample read the resource | The current level and the level at which the resource runs out |
| `growth`, `growth-window-seconds` | when the latest judgment measured a rise | How much the level rose, and over which window |
| `exhaustion-seconds` | when a projection exists | How long until the growth reaches the limit at its current rate |
| `warning` | when `state` is `active` | The warning's message, the one `show warnings` shows |
| `failure-source`, `failure-cause` | when `state` is `unreadable` | What could not be read, and why |

A figure the rule does not have is absent, never `0`: a rule still warming up
shows its observed duration and no projection. When the trend monitor is not
running the command refuses, says why that matters, and names the fix, the
restart for this ze: `sudo systemctl restart ze` only when ze runs under ze.service, otherwise `ze signal stop`, then a start the way ze was started; it never answers an empty list. With no daemon reachable
it says the daemon is needed, because the history lives in the daemon.

<!-- source: internal/plugins/host-cmd/cmd/show_trend.go -- handleShowTrend, trendRuleOf -->
<!-- source: internal/plugins/host/trend_offline.go -- runShowTrendOffline -->
<!-- source: internal/component/host/trend/trend.go -- Rules, RuleStatus, State -->

### show storage smart

Online RPC (requires running daemon with `storage { smart { enabled true } }` config):

```
show storage smart                 # Per-device SMART health status
```

<!-- source: internal/component/storage/show.go -- handleShowStorageSmart -->
<!-- source: internal/component/storage/manager.go -- Manager.Status -->

Returns a JSON array of per-device objects:

| Field | Description |
|-------|-------------|
| `name` | Block device name (e.g. `sda`, `nvme0n1`) |
| `transport` | `nvme`, `sata`, or `unknown` |
| `healthy` | SMART overall health assessment |
| `temp-celsius` | Current temperature (0 = not reported) |
| `power-on-hours` | Cumulative powered-on hours |
| `error-count` | Reallocated sector count (ATA) or media errors (NVMe) |
| `percent-used` | NVMe endurance estimate (0-255, NVMe only) |
| `available-spare` | NVMe spare capacity percentage (NVMe only) |
| `smart-enabled` | Whether SMART enable command succeeded |
| `last-checked` | Timestamp of last health poll |
| `last-short-test` | Timestamp of last short self-test (if scheduled) |
| `last-long-test` | Timestamp of last extended self-test (if scheduled) |

Temperature alerts are emitted to the report bus (`show warnings` / `show errors`):
`temp-high` (informational threshold), `temp-rising` (rate-of-change), `temp-critical` (critical threshold), `smart-failing` (health status failed).

### ze request support archive

Generate a tech-support archive for troubleshooting. Collects system state,
health checks, configuration, logs, and diagnostics into a compressed tar.gz
with one JSON file per module. No shell-outs; gokrazy-safe.

```
ze request support archive                          # Full bundle, all registered modules (20 static + live runtime)
ze request support archive --module version,doctor  # Only named modules
ze request support archive --exclude dmesg          # All except named modules
ze request support archive '|' json                 # Print the manifest as JSON
ze request support archive --list-modules           # List available modules
ze request support archive --reason "BGP flap"      # Embed reason in manifest
ze request support archive --sensitive              # Include passwords (default: redacted)
ze request support archive --since 2h               # Time scope for log collection
ze request support archive --output /var/support/   # Output directory (default: cwd)
```

Alongside the 20 static host/config modules, `internal/core/supportreg`
registers 10 bounded live runtime modules: 7 core modules (`log-ring`,
`report`, `health`, `watchdog`, `bad-packets`, `drift`, `goroutines`) always
present, plus 3 daemon-backed modules (`event-ring`, `plugins`,
`reload-history`) registered while the plugin server is running.

Through the daemon (SSH, `ze cli -c`, MCP, REST, gRPC, the web), the caller's
host is not the router, so no directory of the caller's can be named. The
daemon keeps the archive in its store under `support/archive/<name>` and
answers the manifest, whose `archive-key` names the key and `archive-octets`
its size. Read the bytes back with `show data cat | limit key <key>`. The leaves `module`,
`exclude`, `since` and `reason` make the choices their flags make; `--output`
is refused there by name. An archive larger than one remote answer carries
(8 MiB) is refused with its size: narrow it with `module` or `exclude`, or run
the local command on the router.

```
ze cli -c "request support archive module version,doctor reason 'BGP flap'"
ze cli -c "request support archive module log-ring,report,health,watchdog,bad-packets,drift,goroutines,event-ring,plugins,reload-history"
ze cli -c "show data cat | limit key support/archive/ze-support-router1-20261102-101500.tar.gz"
```

<!-- source: internal/component/support/support.go -- Run, Answer, storeAnswer, collect, SupportManifest -->
<!-- source: internal/component/command/blob.go -- BlobRemoteOctetsMax -->
<!-- source: internal/core/supportreg/registry.go -- Register, Names, Snapshot -->
<!-- source: internal/component/support/modules.go -- ModuleNames, ModuleList, filterModules -->
<!-- source: internal/component/support/runtime_collectors.go -- collectLogRing, collectReport, collectHealth, collectWatchdog, collectBadPackets, collectDrift, collectGoroutines -->
<!-- source: internal/component/plugin/server/support_modules.go -- registerSupportModules, unregisterSupportModules -->

### ze thanks / ze thanks licence

Ze is built on other people's work. `ze thanks` lists every third-party work
compiled into this binary: one row per work, ordered by the categories of the
website's Dependencies page, with the version this binary carries, its licence,
its copyright holder, why Ze uses it and where its source is. `ze thanks
licence` prints the licence texts the binary carries as one document: for each
distinct text, the works it covers with their copyright lines and source, then
the text as the works ship it. `| limit name <work>` narrows the document to
the one work with that exact name, as the list prints it. Quote a name that
holds spaces: `| limit name "Go standard library and runtime"`.

```
ze thanks                                     # One row per carried work
ze thanks licence                             # Every licence text
ze cli -c "thanks licence | limit name github.com/miekg/dns"
```

Both are answered in the caller's own process, with no daemon. The daemon
serves the same answers as `show thanks list` and `show thanks licence`, so
SSH, the web command pages, REST, gRPC and MCP offer them too:

```
ze cli -c "show thanks list | json"
ze cli -c "show thanks licence | limit name github.com/miekg/dns"
```

The list's columns, and its JSON keys, are `name`, `version`, `licence`,
`copyright`, `why`, `category` and `source`. A work whose own files name no
copyright holder reads `no copyright holder stated`. A name no carried work has is
refused, and the refusal names `show thanks list` as the way to see the names.

What a binary lists is what it carries. A Go module is listed when the
binary's build information links it, at the version that information states,
and Go itself at the Go version the binary was built with. A work that is not
a module (htmx, swagger-ui, ExaBGP's ported encoders) is listed only by a
build that compiles in the feature carrying it, so a build without the
looking glass, the web interface and the REST server lists no web asset.

```
name                             version   licence       copyright       why  category      source
Go standard library and runtime  go1.27.4  BSD-3-Clause  The Go Authors  ...  Go Toolchain  https://github.com/golang/go
...
```

A linked module the build's credits record lacks is still listed, with its
version and the licence `not recorded`. The command then prints the whole list
and exits 1, naming each such module and `./le deps credits update`: the
binary was built from a declaration that does not credit it, which is a defect
of the build, not of the box. A binary built without build information refuses
both commands, because it cannot tell what it links, and names `./ze thanks`,
which builds `bin/ze` from the Ze repository with that information.

Each text of the licence document is headed by the works that ship it:

```
================================================================================
github.com/miekg/dns v1.1.73, LICENSE
  Copyright: The Go Authors, Miek Gieben
  Source: https://github.com/miekg/dns
--------------------------------------------------------------------------------
<the text, byte for byte>
```

A work whose files state no copyright holder reads
`Copyright: no copyright holder stated`.

<!-- source: internal/plugins/thanks/register.go -- the two registrations, their daemon paths and the name operation -->
<!-- source: internal/plugins/thanks/thanks.go -- listHandler, licenceHandler, withUnrecorded, creditsRefusal -->
<!-- source: internal/core/credits/credits.go -- carried, document, writeWorkHeader -->

### ze interface

OS network interface management (standalone, no daemon needed for most commands).
Show uses the verb syntax: `ze show interface`.

```
ze show interface                                       # List all interfaces (also via daemon SSH)
ze show interface '|' summary                               # One-line-per-interface summary
ze show interface scan                                  # Discover and classify every OS interface
ze cli -c "show interface | limit name <n> | extensive" # Show details for one interface
ze cli -c "show interface | limit name <n> | counters"    # Counters only for named interface
ze cli -c "show interface | limit type <type>"          # Filter by type (ethernet, bridge, vxlan, wireguard, ...)
ze show interface '|' errors                              # Interfaces with non-zero Rx/Tx error or drop counters
ze show interface rate                                  # Per-second rate data for all interfaces
ze cli -c "show interface rate | limit name <name>"     # Per-second rate data for one interface
ze show interface pppoe-client                          # Each PPPoE client: name, state, source-interface, ppp-interface,
                                                        # session-id, local-ip, peer-ip, uptime, dns-servers (IPCP-learned,
                                                        # primary first, [] when none), delegated-prefixes (DHCPv6 IA_PD:
                                                        # prefix, valid-lifetime, preferred-lifetime remaining, [] when none)
ze show interface delegated-prefix                      # Each LAN unit's delegated-prefix entry: interface, unit, source,
                                                        # subnet-id, state; installed adds device, address, prefix (the /64),
                                                        # delegated, valid-lifetime, preferred-lifetime; others add a reason
ze show interface json                                  # JSON output (same as: ze show interface "| json")
ze interface create dummy <name>                        # Create a dummy interface
ze interface create veth <n> <p>                        # Create a veth pair
ze interface delete <name>                              # Delete an interface
ze interface unit add <name> <id> [vlan-id <vid>]       # Add a logical unit
ze interface unit del <name> <id>                       # Delete a logical unit
ze interface addr add <name> unit <id> <cidr>           # Add IP address
ze interface addr del <name> unit <id> <cidr>           # Remove IP address
ze interface routes [<cidr>] [--limit <n>]              # Kernel routes, read without the daemon (default limit 1000)
ze interface network instance <name> routes             # The same for one network instance
```

**`show interface | limit name <name> | extensive`** (and the standalone
`ze interface show <name>`) shows the OS device name (`OS Name`) alongside the
configured name, and the NIC's permanent/factory MAC (`Perm MAC`) alongside the
operational MAC, so overriding an interface's MAC does not hide the device's
stable hardware identity.
<!-- source: internal/component/iface/cli/show.go -- showOne / formatInterfaceDetail -->

`ze interface network instance <name> routes` finds the instance from the VRF
devices that Ze made in the kernel, so it works while the daemon is stopped. `routes`
is the only `ze interface` subcommand that answers for one instance.
<!-- source: internal/component/iface/cli/routes_instance.go -- kernelInstance, refuseInstanceSubcommand -->

`show interface rate` needs the interface plugin. An `interface` section
starts it directly. Other plugins can also request it. On Linux, for example,
the BGP RIB can load the connected route plugin, which needs the interface
plugin. If no plugin requests it, `set interface backend kernel` followed
by a commit enables the kernel backend.
<!-- source: internal/component/iface/rate_command.go -- ErrRatePluginAbsent -->

**Every subcommand above goes to the daemon; only `ze show interface` itself,
with its pipes and its one-word forms (`ze show interface <name>`,
`ze show interface errors`), is served in-process,** from the producer the
daemon's `show interface` answers from, so one line answers alike on both
routes. `show interface` is a local handler registered at two words
(internal/component/iface/cli/register.go). A word typed after it is judged
before the handler runs, into its view or its `| limit name`, and the command
declares no flag. command.LookupLocal refuses it for any argv that
reaches a declared command below it, so `scan`, `rate`, `pppoe-client` and
`delegated-prefix` are answered by the daemon. Before that rule existed,
subcommands reached the in-process handler and were read as interface names:
`ze show interface scan` looked for an interface called "scan". The views
`| summary`, `| errors` and `| counters` are pipe operations of
`show interface`, never words of the command. A view word typed alone after
the command runs as that view (`show interface errors` answers what
`show interface | errors` answers); typed inside a longer line it is refused
with the pipe operation to type.
<!-- source: internal/component/command/tail_judgment.go -- judgeTailWords, isViewOf, operationWordRefusal -->
<!-- source: internal/component/iface/cli/show_interface_local.go -- showInterfaceLocal, refuseShowInterfaceTokens -->

**`show interface | limit type <type>`** is case-insensitive and takes two kinds
of word: a type Ze knows (`ethernet`, `loopback`, `tunnel` and the other types
the configuration names, each tunnel encapsulation such as `gre` or `vxlan`,
`vlan` for a VLAN unit, `ppp` for a PPP session such as a PPPoE client's, `vrf` for
a Linux VRF device, and `macvlan`), and the link type an interface of the host has now, which is what the
`type` field shows. On Linux a physical port and `lo` both have the link type
`device`: `| limit type loopback` lists `lo`, and `| limit type device` lists
both. `| limit type ethernet` lists the physical ports, and any other link that
has a MAC address and a link type Ze does not know. It lists no
VLAN, no macvlan, no bond and no VRF device. A known type the host has no interface of answers an empty
list; any other word is refused with the sorted list of accepted types. An
interface with no type is never matched by a link type.
<!-- source: internal/component/iface/discover.go -- KnownInterfaceTypes, HasInterfaceType -->
<!-- source: internal/component/iface/cmd/register_value_kinds.go -- checkInterfaceType, interfaceTypes -->

**`show interface | errors`** skips interfaces without stats and interfaces
whose `RxErrors`, `RxDropped`, `TxErrors`, `TxDropped` counters are all
zero. The response includes only the four counter fields per interface
for compact diffing across snapshots.

### request class-of-service cleanup

```
ze show class-of-service               # Each profile with its ingress and egress maps
ze request class-of-service cleanup    # Retry cleanup that failed earlier
```

When Ze cannot finish the cleanup of an interface whose class-of-service maps
subscriber sessions changed, it keeps that work. Correct the cause, then run the
cleanup command. It retries each kept item once and answers `attempted` and
`recovered`. Live subscribers keep their maps. If an item fails again, the
command returns an error with both counts and keeps the item for the next run.
The command takes no argument.
<!-- source: internal/plugins/cos/cleanup.go -- executeCoSCleanup, retrySharedCleanup, sharedCoSCleanupFailure -->
<!-- source: internal/plugins/cos/yang/ze-cos-cmd.yang -- request class-of-service cleanup -->

### show traffic control

Traffic control (TC) state and live qdisc/class statistics. Queries the active
traffic-control backend when configured, or falls back to the stateless
read-only `kernel` reader on Linux even when `traffic { control { } }` is absent.
Returns `"traffic control not available on this platform"` when neither an active
backend nor a platform reader is registered (e.g. on macOS).

```
ze show traffic control            # Summary of all interfaces with qdiscs
ze show traffic control '|' limit name <ifname>  # Detail for one interface (with stats and classes)
```

One word after the command is the interface: `ze show traffic control uplink`
runs as `ze show traffic control '|' limit name uplink`. A name the backend cannot
read is refused, listing the interfaces traffic control holds. Under
`backend vpp`, the same refusal answers a name no applied traffic control config covers.

Each summary row reports `interface`, `qdisc` (the real kernel qdisc kind such as
`htb`, `tbf`, `fq_codel`, `pfifo_fast`, or `noqueue`), `handle`, `rate-bps`,
`class-count`, and `filter-count`. When the backend reports queue statistics
(Linux kernel), summary rows also carry flat `bytes`, `packets`, `qlen`,
`backlog`, `drops`, `overlimits`, and `requeues` fields. Single-interface detail
returns `interface`, `qdisc`, `handle`, `rate-bps`, `class-count`,
`default-class`, a `stats` object (when available), and a `classes` array where
each entry carries `name`, `handle`, `rate-bps`, `ceil-bps`, `priority`, and its
own `stats` object (when available). Under `backend vpp`, `stats` is omitted
rather than reporting synthetic zeros.

For a Linux TBF root, `rate-bps` reports the kernel's rate in bits per second,
not its native byte-per-second unit. It is zero when the root has no TBF rate.
TBF has no configured classes; its rate is a root property.
<!-- source: internal/component/traffic/cmd/traffic.go -- handleShowTraffic, buildTrafficDetail, buildTrafficSummaryRow -->
<!-- source: internal/component/traffic/backend.go -- ReadQdiscs, ReadAllQdiscs -->

### show flow export

Per-collector flow export statistics for the `flowexport` component (sFlow v5,
NetFlow v9, IPFIX). Returns `{"status": "not-configured"}` when no
`flow-export { }` section is present.

```
ze show flow export               # All configured collectors
ze show flow export '|' limit name <collector>  # One collector by name (error if not found)
```

Each entry reports `name`, `address`, `port`, `protocol`, `datagrams-sent`,
`bytes-sent`, `errors`, `sequence`, and `last-export-time` (Unix seconds,
omitted before the first poll). The answer is rendered in the format
`environment cli format default` names, whose registered value is `text`. The
full pipe operator set applies.
See the [Flow Export guide](../flow-export/index.md).

<!-- source: internal/plugins/flowexport/cmd_show.go -- handleShowFlowExport, ze-flowexport:show-flow-export -->
<!-- source: internal/plugins/flowexport/exporter.go -- newExporter, exporter.status -->

### show traffic stat
<!-- source: internal/component/trafficstat/cmd/traffic.go -- handleShowTraffic -->

Aggregated traffic snapshot from the trafficstat service: per-interface rates,
top-N source/dest IPs, top ports (with service names from the portname table),
protocol mix (TCP/UDP/...), severity tier, and 60s history. Returns a degraded
snapshot (interface rates only) when no collector (traffic-usage / flow-export)
is active.

```
show traffic stat                     # All interfaces
show traffic stat | limit name <interface>    # One interface by name
```

### monitor traffic stat
<!-- source: internal/component/trafficstat/cmd/render.go -- createTrafficMonitorSession -->

Full-screen live traffic monitor. Renders per-interface rates, top talkers,
top ports with service names and amplification labels, protocol mix percentages,
severity badge, and a sparkline history. Esc/q to quit.

```
monitor traffic stat                  # All interfaces
monitor traffic stat | limit name <interface> # One interface by name
```

For both commands, one word after the command is the interface
(`show traffic stat eth0` runs as `show traffic stat | limit name eth0`). An
interface the sampled snapshot does not hold is refused, listing the
interfaces it holds; before the first sample, when no interface is listed yet,
the answer is the degraded snapshot. `monitor traffic stat` judges the name
once, against the first snapshot that can answer it.

### show traffic feature
<!-- source: internal/component/trafficfeature/cmd/traffic_feature.go -- handleShowTrafficFeature, ze-trafficfeature:show-traffic-feature -->

Neutral per-source traffic feature signals (facts, not verdicts): fan-out
(distinct destinations), out/in byte ratio (exfiltration), destination-port
entropy, new-peer, rare-port/proto, and coarse beaconing. Returns
`{"degraded": bool, "top-source-ips": [{address, fan-out, out-in-ratio,
port-entropy, new-peer, rare-port, beaconing}]}`; `out-in-ratio` is the string
`"inf"` when a source has no inbound bytes. `| limit name <address>`, or the
address alone after the command (`show traffic feature 203.0.113.7` runs as
`show traffic feature | limit name 203.0.113.7`), narrows to one source. An
address the signals do not hold is refused, listing up to 16 of the sources they
hold; the address is matched as Ze prints it.

```
show traffic feature                  # Top source entities
show traffic feature | limit name <address>   # One source by address
```

### show anomaly detect
<!-- source: internal/plugins/anomaly/detect/show.go -- handleShowAnomaly, ze-anomaly:show-anomaly -->

Recent behavioral anomaly incidents from the report-only `anomaly-detect` plugin.
Returns `{"enabled": bool, "incidents": [{entity, cohort, score, severity,
at, fired-features: [{name, z}]}]}`; the ring is empty until an entity's
correlated deviation confirms. The detector reports only; the `anomaly/shape`
responder acts on these incidents.

```
show anomaly detect                   # Recent anomaly incidents
```

### show anomaly observe
<!-- source: internal/plugins/anomaly/observe/show.go -- handleShowAnomalyObserve, ze-anomaly:show-observe -->

The incident lifecycle held by the `anomaly-observe` plugin, newest first. Returns
`{"enabled": bool, "active-count": N, "incidents": [{id, interface, entity, cohort,
fired-features: [{name, z}], score, severity, start-time, end-time, active}]}`.
A finalized incident stays in the list and carries its `end-time`. So this
command reports how long a finished incident lasted. `show anomaly detect`
records confirmations only, and cannot report it.

`end-time` is absent while `active` is true. An incident that receives no clear
event is finalized after `stale-incident-timeout`.

```
show anomaly observe                  # Incident lifecycle, newest first
```

### show anomaly shape
<!-- source: internal/plugins/anomaly/shape/show.go -- handleShowAnomalyShape, ze-anomaly:show-shape -->

Status of the shadow-first anomaly responder. Returns `{"enabled": bool, "mode":
"shadow"|"armed", "action": "limit"|"drop", "kill-switch": bool, "armed-count": N,
"armed": [source, ...]}`. In shadow mode (default) nothing is installed; armed
sources carry a live rate-limit with a timed auto-revert. When the firewall did not
take a change, the answer also has `unconfirmed`, `withdrawing`, `refused` and `error`
([what they mean](../anomaly/index.md#when-the-firewall-does-not-take-a-change)).

```
show anomaly shape                    # Responder mode + armed sources
```

### show traffic usage

Per-interface eBPF byte accounting for the `traffic-usage` plugin (TCX
per-port/protocol, and per-IP when `track-ip` is enabled). Returns
`{"status": "not-configured"}` when no `traffic { usage { } }` section is present.

```
ze show traffic usage                 # All monitored interfaces
ze show traffic usage '|' limit name <interface>  # One interface by name
```

One word after the command is the interface (`ze show traffic usage lan`). An
interface traffic usage does not monitor is refused, listing the
monitored ones.

Each entry reports `ingress-ports`, `egress-ports`, `map-entries`, and (only
when `track-ip` is enabled) `ingress-ips` and `egress-ips`. The answer is
rendered in the format `environment cli format default` names, whose registered
value is `text`. The full pipe operator set applies. See the
[Traffic Usage guide](../traffic-usage/index.md).

<!-- source: internal/plugins/trafficusage/show.go -- handleShowTrafficUsage, ze-trafficusage:show-traffic-usage -->

### show route / show neighbor

Kernel routing and neighbor tables. These commands are object-rooted (no
`ip` namespace); they dispatch through the iface backend. The kernel backend
reads the live kernel state. The VPP backend reads the FIB and the neighbor
table of VPP, because they do the forwarding there.
<!-- source: internal/plugins/iface/vpp/fib.go -- ListKernelRoutes, RouteLookup -->
<!-- source: internal/plugins/iface/vpp/neighbor.go -- ListNeighbors -->

```
ze show neighbor                       # Kernel neighbor table (IPv4 ARP + IPv6 ND)
ze show neighbor '|' limit family ipv4                # IPv4 only (alias: ze show arp)
ze show neighbor '|' limit family ipv6                # IPv6 only (ND)
ze show route                          # Full kernel routing table (all protocols)
ze show route '|' limit prefix <cidr>                 # Filter to an exact CIDR match
ze show route '|' limit prefix default                # Default route(s) (0.0.0.0/0, ::/0)
ze show route '|' first <n>                           # Cap the routes read (default 100000)
ze show route lookup <ip>                             # The route a lookup of that address selects
ze show network instance red route                    # Routes of the network instance red
ze show network instance red route lookup <ip>        # The same lookup in the table of red
```

**`show neighbor`** (IPv4-only shortcut: **`show arp`**) returns per-entry
`address`, `mac-address`, `device`, `family`, and `state` (reachable,
stale, delay, probe, failed, permanent, noarp, incomplete). Unresolved
entries (no IP) are skipped. FAILED and INCOMPLETE entries are kept with
an empty MAC so operators can diagnose neighbor discovery problems.

**`show route`** returns one row per kernel route under `routes`, naming
its prefix `prefix`, its gateway `next-hop` and its egress interface
`interface`, the field names `show route lookup` uses, beside
`protocol`, `metric` and `family` (`ipv4` or `ipv6`). It renders the
`protocol` field by name for well-known values (kernel, static, bgp, ra,
dhcp, zebra, `ze-fib` for RTPROT_ZE=250, plus ospf/isis/rip/eigrp/babel) and as a
decimal string otherwise. `ze-fib` marks a route that Ze selected, whatever protocol
it came from: `show rib <cidr>` names that protocol. A connected route carries no
`next-hop`; the `source` field carries the preferred-source IP when the kernel reports one.
`show route lookup <ip>` answers the route a lookup of that address selects,
with the same `prefix`, `next-hop` and `interface`, and `destination` for the
address it was asked about. `prefix`, `protocol` and `metric` are those of the route
that matches, such as `0.0.0.0/0` for the default route. On the `vpp` backend a route
that Ze selected has the protocol `ze-fib` too.
<!-- source: internal/plugins/iface/netlink/route_linux.go -- RouteLookup, describeMatch -->
<!-- source: internal/plugins/iface/vpp/fib.go -- RouteLookup, routeMark -->
<!-- test: internal/plugins/iface/netlink/route_match_linux_test.go TestLookupAnswersMatchedRouteNetNS -->

Without an instance both commands answer for the default one. In a
[network instance](../network-instances/index.md) they read the table of that instance alone,
and the pipes work as before. On the `kernel` backend, the list includes the unreachable
default routes that Ze writes there, with metric 4278198272: they end a lookup that no
other route answers. `route lookup` refuses an address with no route in the instance, and
does not answer from the default one. On the `vpp` backend, `ListKernelRoutes`,
`RouteLookup`, and `AddressIsLocal` map `default` (table 254) to `fib vpp table-id` (`0`
by default) and named instances to their matching VPP FIB table (`1000..1999`), refusing
with an operator error when VPP does not hold the requested table. `show neighbor` does
not answer for one instance.

<!-- source: internal/component/iface/cmd/route_instance.go -- routeInstance -->
<!-- source: internal/plugins/iface/netlink/route_instance_linux.go -- listInstanceRoutes, routesTo, noRouteInInstance -->
<!-- source: internal/core/iprule/iprule.go -- UnreachableDefaultMetric -->
<!-- source: internal/plugins/iface/vpp/fib_instance.go -- resolveInstanceTables -->

<!-- source: internal/component/iface/iface.go -- KernelRoute -->
<!-- source: internal/component/iface/cmd/show_route.go -- init, handleShowRoute -->

OSPF's computed routes, OSPFv2 and OSPFv3 together, are **`show rib ospf`**
(the short form of `show rib | limit protocol ospf`), in the same row form as
bare `show rib`: one row per equal-cost next hop with `protocol` `ospf`, the
canonical `family`, `prefix`, `next-hop`, `interface`, `metric`, `route-type`
(`intra-area`, `inter-area`, `external-1`, `external-2`, `nssa-1`, `nssa-2`)
and `ecmp-paths`, and the OSPF fields `area`, `origin`, `version`,
`instance-id` and `tag` under `attributes`. `| limit family` takes
`ipv4/unicast`, `ipv4/multicast`, `ipv6/unicast` or `ipv6/multicast`.
**`show rib ospf | fast-reroute`** adds, on the row of each primary next hop,
`protected` and, for a protected one, the RFC 5286 LFA / TI-LFA `backup`, its
`backup-class` (node/link/downstream) and the TI-LFA `repair-labels`;
unprotected primaries are shown as unprotected.

```
show rib ospf | limit family ipv6/unicast
show rib ospf | where attributes.area == 0.0.0.0 | sort metric
show rib ospf | fast-reroute
```
<!-- source: internal/plugins/ospf/show_rib_provider.go -- ribProvider, appendRIBRows, addRIBBackup -->

**`show ospf
spf`** returns per-area SPF run state: last run time, duration, node count,
pending state, and current throttle delay. **`show ospf border-routers`**
returns reachable ABRs and ASBRs with area, metric, and next-hop set. **`show
ospf virtual-links`** returns each configured OSPF virtual link (RFC 2328 §15)
with its transit area, remote router-id, adjacency state, transit-area-computed
cost, and transit next hop.
**`show ospf database | limit type opaque-link`**, **`show ospf database | limit type opaque-area`**, and
**`show ospf database | limit type opaque-as`** filter the LSDB to the RFC 5250 opaque LSAs of
Type 9 (link-local), Type 10 (area), and Type 11 (AS) respectively; the opaque-area
and opaque-as views decode any RFC 3630 / RFC 5392 Traffic Engineering body inline.
**`show ospf te-database`** renders the Traffic Engineering Database: router addresses
plus TE links with their Link ID, local/remote address, link type, TE metric,
bandwidths, admin group, and (for inter-AS links) remote AS and remote ASBR.
**`show ospf database router-information`** decodes the RFC 7770 Router Information
LSAs for both address families (OSPFv2 Opaque type 4 and OSPFv3 function code 12) into
the advertised informational capability bits and the TLV list. Its OSPFv3 entries come
from every running OSPFv3 instance, and each one names its `address-family` and
`instance-id` after `af`; **`show ospf ipv6 database router-information`** shows those
OSPFv3 entries alone.

**`show ospf segment-routing`** and **`show ospf ipv6 segment-routing`** render the
RFC 8665 / RFC 8666 Segment Routing state for each address family: the configured
SRGB/SRLB label ranges, the advertised SR-Algorithm, this node's node Prefix-SIDs, and
the Adjacency-SIDs allocated per adjacency.

OSPFv3 runs one instance per configured address family (RFC 5838), and every
`show ospf ipv6` view answers for all of them: **`neighbor`**, **`interface`**,
**`spf`**, **`graceful-restart`**, **`segment-routing`** and
**`database`** (`| recursive` or `| depth <n>` expands the nested fields of
`neighbor`, `interface`, `spf` and `database`). Each row names its
`address-family` and `instance-id`, so the rows of the IPv6-unicast and
IPv4-unicast instances can be told apart in `| json` and `| table`.
With no OSPFv3 address family configured, `segment-routing` answers one record:
the IPv6 Segment Routing state of the OSPFv2 Router ID, which belongs to no
OSPFv3 instance and carries neither key.
The routes each OSPFv3 instance computed are rows of `show rib ospf`, each
naming its canonical `family` and, under `attributes`, `version` 3 and the
instance's `instance-id`. Each `show ospf ipv6` view, and
**`show ospf database router-information`** for its OSPFv3 part, takes
`| limit address-family` followed by `ipv6-unicast`, `ipv6-multicast`,
`ipv4-unicast` or `ipv4-multicast`, which narrows the answer to that instance.
`show ospf ipv6 database` answers each LSA's scope-aware header, and decodes each
body under `| recursive` or `| depth 2`. It also takes `| limit type <type>` and
`| limit scope <link|area|as>`:

```
show ospf ipv6 neighbor | limit address-family ipv4-unicast
show ospf ipv6 database | limit scope area
show ospf ipv6 database | limit type router | recursive
```
<!-- source: internal/plugins/ospf/cmd_pipes.go -- pipeDecls, ospfV3DatabaseTypeMap -->

Any other word is refused with the four accepted names. A family the config does not run
is refused with the running ones named; **`show ospf ipv6 instance`** lists them.
**`debug ipv6 ospf inject lsa`** takes the same keyword to choose which instance's LSDB
receives the LSA, and without it injects into the IPv6-unicast instance. Until `debug ospf
inject enable` arms injection, the command is refused whatever family it names.

<!-- source: internal/plugins/ospf/yang/ze-ospf-cmd.yang -- typedef ospfv3-address-family-name -->
<!-- source: internal/plugins/ospf/register_multiaf.go -- unknownAFError -->
<!-- source: internal/plugins/ospf/debug_wiring.go -- v3Views, v3SegmentRoutingView -->
<!-- source: internal/plugins/ospf/register.go -- OnExecuteCommand show ospf spf/border-routers -->
<!-- source: internal/plugins/ospf/te_show.go -- teDatabaseSnapshot, teDecodeOpaqueLSA -->
<!-- source: internal/plugins/ospf/ri_show.go -- routerInformationView, v3RouterInformationView, riDatabaseSnapshot, decodeRIBody -->
<!-- source: internal/plugins/ospf/inject_v3.go -- debugInjectIntoAF, splitInjectAddressFamily -->
<!-- source: internal/plugins/ospf/show_database.go -- dbSubviewType opaque-link/opaque-area/opaque-as -->
<!-- source: internal/plugins/ospf/spf/route.go -- RouteEntry -->
<!-- source: internal/plugins/ospf/spf/interarea.go -- BorderRouterSnapshotEntry -->
<!-- source: internal/plugins/ospf/spf/computer.go -- spfSnapshotEntry and BorderRouterSnapshot -->

<!-- source: internal/component/iface/cmd/show_neighbor.go -- handleShowNeighbor, handleShowArp -->
<!-- source: internal/component/iface/cmd/show_route.go -- handleShowRoute -->
<!-- source: internal/plugins/iface/netlink/neighbor_linux.go -- ListNeighbors -->
<!-- source: internal/plugins/iface/netlink/route_linux.go -- ListKernelRoutes -->

### show mpls

MPLS label-switching forwarding table, read directly from the kernel
AF_MPLS routing table (the authoritative dataplane state, like `show ip
route` for IP).

```
ze show mpls forwarding                 # All installed MPLS forwarding entries
ze show mpls forwarding '|' first 500     # Cap the response size
```

Each entry reports the incoming label (`in-label`), the `operation`
applied (`swap` when an outgoing label stack is programmed, `pop` for
disposition / implicit-null), any `out-labels`, the `next-hop`, and the
egress `device`. An IP route that pushes labels has `operation` `push`, its
prefix in `fec`, and under `kernel` its route table in `table-id`: 254 for the
main table, 1000 to 1999 for the table of a network instance. The kernel
reader lists no labeled route of another table. The table is the one used by the data plane that
`interface { backend }` selects: the kernel MPLS FIB under `kernel`, and
VPP MPLS table 0 plus VPP's labeled IP routes under `vpp`. The rows otherwise
have the same format on both. When the table cannot be read, the command fails and
says why. That happens on a non-Linux host (the error names the OS), when VPP
is unreachable, or when the build has no reader for the selected data plane.
The command never answers an empty table in place of a table it could not read.

<!-- source: internal/component/mpls/show_forwarding.go -- handleShowMPLSForwarding -->
<!-- source: internal/plugins/fib/vpp/mplsforwarding.go -- readMPLSForwarding -->
<!-- source: internal/component/mpls/forwarding_linux.go -- dumpMPLSRoutes -->
<!-- source: internal/component/mpls/forwarding_other.go -- dumpMPLSRoutes -->

### show rsvp-te

RSVP-TE (RFC 3209) LSP, admission, and RFC 4090 fast-reroute state, reported as
JSON by the rsvp-te component.

```
ze show rsvp-te lsp             # All LSPs: state, role, bandwidth, in/out labels, ERO/RRO
ze show rsvp-te interface       # Per-interface reserved / available / max bandwidth
ze show rsvp-te tunnel          # Configured ingress tunnels and their state
ze show rsvp-te fast-reroute    # RFC 4090 protection: bypass LSPs and protected LSPs
```

`show rsvp-te fast-reroute` lists each configured `bypass` LSP and each protected
transit LSP with its armed bypass, the protection `mode` (`facility`), whether
`node-protection` is requested, and whether local protection is `available` and
`in-use`.

<!-- source: internal/plugins/rsvpte/cmd_show.go -- show rsvp-te RPC proxies -->
<!-- source: internal/plugins/rsvpte/show_data.go -- show rsvp-te data builders -->

### show isis

IS-IS link-state IGP state, read from the running IS-IS engine. Each command
is a thin proxy to a fixed engine command; the output routes through the pipe
machinery (`| json`, `| table`, `| text`, `| count`, `| match`, `| resolve`,
`| origin`).

```
ze show isis neighbor                   # Adjacencies: system-id, interface, level, state, hold time
ze show isis database                   # LSDB summary: LSPID, sequence, lifetime, checksum, overload, own
ze show isis database '|' recursive          # LSDB with each LSP expanded into its decoded TLVs (same columns plus tlvs)
ze show isis interface                  # Circuits: level, type, metric, hello/hold, passive, DIS, adjacency count
ze show isis hostname                   # System ID -> dynamic hostname mapping (TLV 137, RFC 5301)
ze show isis spf-log                    # Recent SPF runs: timestamp, level, trigger, duration, node count
```

The IS-IS-computed routes are the `isis` scope of `show rib`: one row per next
hop, with the IS-IS fields (`level`, `up-down`, `external`, `external-metric`,
`internal-metric`, `table-id`, `unsupported`) under `attributes`. Bare
`show rib isis` lists routes across all configured network instances (`table`
naming `default` or the instance name, with `attributes.table-id` on named
instances), while `show network instance <name> rib isis` lists `<name>` alone.
Prefix any `show isis ...` command with `network instance <name>` to inspect
one named instance (`show network instance <name> isis neighbor`,
`database`, `interface`, `hostname`, `spf-log`).

```
ze show rib isis '|' limit family ipv4/unicast        # IS-IS-computed IPv4 routes across all instances
ze show rib isis '|' limit family ipv6/unicast        # IS-IS-computed IPv6 routes (RFC 5308)
ze show network instance red isis neighbor            # Adjacencies in network instance red
ze show network instance red rib isis                 # IS-IS-computed routes in network instance red
```
<!-- source: internal/plugins/isis/show_rib_provider.go -- isisRuntime.showRIBProvider, appendRIBRowsForScope -->
<!-- source: internal/plugins/isis/instance.go -- isisRuntime.executeCommand -->

The neighbour and database views are also available in the web UI at `/isis`
and `/isis/database`, with live updates over SSE.

<!-- source: internal/plugins/isis/cmd_show.go -- ze-isis:show-* RPC proxies -->
<!-- source: internal/plugins/isis/show.go -- hostname/interface/spf-log render -->
<!-- source: internal/plugins/isis/yang/ze-isis-cmd.yang -- show/clear command tree -->

### clear isis

Runtime actions that reset IS-IS operational state without changing the
configuration.

```
ze clear isis adjacency all                           # Tear down default-instance adjacencies; neighbors re-form from the next Hello
ze clear isis counters                                # Reset default-instance SPF-run log (observational state)
ze clear network instance red isis adjacency all      # Tear down adjacencies in network instance red alone
ze clear network instance red isis counters           # Reset the SPF-run log in network instance red alone
```

`clear isis adjacency all` drops the adjacency records so each neighbor re-learns
from the next Hello, triggering LSP re-origination and an SPF re-run; the
circuit is not closed. `clear isis counters` clears the SPF-run history surfaced
by `show isis spf-log`; the monotonic Prometheus series are process counters and
are not reset (resetting them mid-process breaks `rate()`). Prefix either command
with `network instance <name>` to act on one named instance without disturbing
other instances. The bare `clear isis adjacency` is refused and names the `all`
form: a prefix typed by mistake never tears down every adjacency.

<!-- source: internal/plugins/isis/cmd_show.go -- ze-isis:clear-* RPC proxies -->
<!-- source: internal/plugins/isis/show.go -- clearAdjacencies/clearCounters -->
<!-- source: internal/plugins/isis/instance.go -- isisRuntime.executeCommand -->

### IS-IS (Offline Tools)

IS-IS protocol tools that run without a daemon, mirroring `ze bgp decode`.

| Command | Access | Purpose |
|---------|--------|---------|
| `isis decode [--pretty] [<path> \| -]` | offline | Decode an IS-IS PDU from a file or stdin and emit JSON on stdout |

`ze isis decode` runs without a daemon. Supply a file path or `-` for stdin.
With no input operand, a pipe is accepted and a terminal prints usage without
waiting. Both file and stdin input are limited to 256 KiB. Input is ASCII hex
(whitespace and newlines allowed); raw PDU bytes piped straight from a capture also work (an
IS-IS PDU starts with the protocol discriminator `0x83`, which is not an ASCII
hex digit, so the two encodings are never confused). Output is the JSON view of
the decoded PDU (common header, body, and decoded TLVs). Use `--pretty` for
indented output. The verb is `isis decode` (a dedicated offline tool), distinct
from the `show isis` / `clear isis` command tree above.

Example:

```
echo 831b0100... | ze isis decode --pretty
ze isis decode --pretty capture.hex
```

Exit code is 0 on a successful parse, 1 on unreadable input, oversized input, or
a malformed PDU; stderr carries the reason.

<!-- source: internal/plugins/isis/cli/decode.go -- cmdDecode, toWire -->
<!-- source: internal/plugins/isis/cli/register.go -- isis root namespace, decode member -->

### OSPF (Offline Tools)

`ze ospf decode [--pretty] [--opaque | --v3] [<path> | -]` reads an OSPFv2
packet from a file or stdin and emits JSON without a daemon. Use `--opaque`
for an IPv4 opaque LSA, or `--v3` for an OSPFv3 LSA. ASCII hex and raw packet
bytes are accepted. Flags precede the input operand.

Use `-` for stdin. Omitting the input accepts a pipe; at a terminal it prints
usage without waiting. Both sources are limited to 256 KiB. Unreadable,
oversized or malformed input exits 1 with the reason on stderr; a successful
decode exits 0. A file literally named `-` is addressed as `./-`.

```
ze ospf decode --pretty capture.hex
ze ospf decode --opaque opaque-lsa.hex
cat router-lsa.hex | ze ospf decode --v3 -
```

<!-- source: internal/plugins/ospf/cli/decode.go -- cmdDecode, readWire -->
<!-- source: internal/plugins/ospf/cli/run.go -- usage -->

### show ospf ldp-sync

Lists each interface where OSPF synchronizes with LDP (RFC 5443, RFC 6138), under
`interfaces`. OSPF keeps transit traffic off such a link until LDP is ready on it.

| Key | Value |
|-----|-------|
| `interface` | The interface name |
| `state` | `not-synchronized`, `hold-down` or `synchronized` |
| `holddown-seconds` | The configured hold-down |
| `remaining-holddown-seconds` | What is left of it |
| `effective-metric` | The metric in use now. A point-to-point link that is not synchronized takes the maximum metric. A broadcast link keeps its cost |
| `stuck` | True when the link was synchronized before and is held not synchronized now |
<!-- source: internal/plugins/ospf/ldp_sync.go -- ldpSyncSnapshotEntry, ldpSyncManager.snapshot -->
<!-- source: internal/plugins/ospf/cmd_pipes.go -- ospfLDPSyncEnvelope -->

### debug ospf inject

Puts a crafted LSA into the local database, to test how a decoder reads it. Ze
floods the LSA to its neighbors, so use these commands in a lab.

| Command | Purpose |
|---------|---------|
| `debug ospf inject enable` | Permit injection for OSPFv2 and OSPFv3. It is off at startup |
| `debug ospf inject disable` | Refuse injection again. It withdraws nothing, so withdraw your LSAs first |
| `debug ip ospf inject opaque scope <link\|area\|as> id <0..16777215> [type <128..255>] [hex <octets>] [tlv <type> <value-hex>] [withdraw]` | Originate one opaque LSA (RFC 5250), or withdraw it |
| `debug ipv6 ospf inject lsa` | The OSPFv3 form |

`hex` and `tlv` can repeat, and the body grows in the order typed. Without
`type`, Ze uses a Private-Use type. `scope area` uses the backbone area.
`scope link`, and a link-scope LS Type on OSPFv3, use the first OSPF interface in
name order that is up and neither passive nor a loopback: with `core-a` down, that
is `core-b`. With no such interface, Ze refuses the injection.

To withdraw an LSA, repeat its `scope`, `id` and `type`, then add `withdraw`. Ze
finds a link-scope LSA on whichever link it was injected, also when that link is
down or another one came up since. Ze refuses to withdraw an LSA that you did not
inject.

An injected LSA stays until you withdraw it. A change of the OSPF router ID
withdraws every injected LSA. When OSPF stops, or when the interface of a
link-scope LSA leaves the OSPF configuration, Ze drops its own copy only: each
neighbor keeps the LSA until it ages out, within an hour. Withdraw your LSAs first
to remove them at once.

On OSPFv3 you can inject over an LSA that Ze originates itself, such as its
Router-LSA. Ze then sends yours, and originates its own again after the
withdrawal. Ze refuses LS Type `000b`, the Grace-LSA, because Ze needs that LSA for
its own graceful restart.

```
debug ospf inject enable
debug ip ospf inject opaque scope area id 1 hex 00010004c0000201
debug ip ospf inject opaque scope area id 1 withdraw
debug ospf inject disable
```

An injection is refused while injection is off, and on a router with no OSPF
router ID.
<!-- source: internal/plugins/ospf/inject.go -- debugInjectOpaque, parseOpaqueInject, injectionLink -->
<!-- source: internal/plugins/ospf/lsdb/injected.go -- InjectSelf, InjectLinkSelf, WithdrawInjected, EndInjections -->
<!-- source: internal/plugins/ospf/lsdb/router_id.go -- RetireRouterID -->
<!-- source: internal/plugins/ospf/cmd_pipes.go -- cmdDebugInjectEnable, cmdDebugInjectDisable -->

### show pki

PKI certificate store introspection. Shows certificates loaded from
the `pki {}` config section.

```
ze show pki certificates                                           # List all loaded certs (CA + device)
ze cli -c "show pki certificate | limit name <name>"               # Full details for a named certificate
ze cli -c "show pki certificate pem | limit name <name>"           # PEM-encoded certificate (+ intermediate)
ze cli -c "show pki certificate bundle pem confirm | limit name <name>"  # Certificate + private key (explicit RBAC + confirm)
ze cli -c "show pki certificate fingerprint | limit name <name>"   # SHA-256 fingerprint (colon-separated hex)
ze cli -c "show pki certificate fingerprint sha512 | limit name <name>"  # SHA-512 fingerprint
ze show pki local-ca pem                                           # Root of the local certificate authority
```

**`show pki certificates`** returns a sorted list of all loaded
certificates with name, type (ca/device), subject CN, issuer CN,
expiry date, key algorithm, and validity status.

**`show pki certificate | limit name <name>`** returns full details: subject,
issuer, serial, validity period, key algorithm, key size, SANs,
key usage, private key presence, and chain validation status.

**`show pki certificate pem | limit name <name>`** returns the certificate in PEM
format. Includes the intermediate certificate if one is stored.

**`show pki certificate bundle pem confirm | limit name <name>`** returns the
certificate and its PKCS#8 private key in one PEM stream (device certificates
only). This command requires both an explicit RBAC `edit` grant and the
`confirm` keyword. Every allowed export and every refused attempt writes a
redacted `pki-private-key-export` audit entry with zero private-key bytes.
Certificate-only `show pki certificate pem | limit name <name>` needs neither grant nor
`confirm`.

**`show pki certificate fingerprint [sha256|sha384|sha512] | limit name <name>`**
returns the DER fingerprint as colon-separated hex. Defaults to SHA-256.

**`show pki local-ca pem`** returns the public certificate of the local
authority selected at daemon startup, with its subject and expiry date.
`pki local-ca` can select a directory or an inline bundle. With the block
omitted, a normal persistent start uses the daemon's ZeFS store. If the
command reports that the daemon has no local authority, run `ze doctor`
for the source and repair instructions.

Give the PEM to each node that must trust this one and place it in that
node's `pki { ca <name> { certificate ... } }` block. The client trusts the
issuer, so it can verify new listener certificates issued by the same CA.

<!-- source: internal/component/pki/show.go -- handleShowPKICertificates, handleShowPKICertificate, handleShowPKICertificatePEM, handleShowPKICertificateBundlePEM, handleShowPKICertificateFingerprint, handleShowPKILocalCAPEM -->
<!-- source: internal/component/pki/ca.go -- PublishLocalCARoot, Root.CertificatePEM -->

### show firewall

Firewall (nftables) introspection. Requires the `firewall { ... }`
section in config so the firewall plugin loads and applies a backend;
without it the handlers reject under exact-or-reject.

```
ze cli -c "show firewall ruleset | limit name <name>" # Rules + per-term counters for table <name>
ze show firewall group                                # List all known group names (applied sets)
ze show firewall group '|' limit name <name>          # Elements of a named group
ze show firewall trace table <name> ...               # Read-only synthetic packet trace against applied rules
```

**`show firewall ruleset`** joins the applied desired state (chains and
terms) with kernel counters read back through the kernel firewall backend's
`GetCounters` call. Every operator rule carries an anonymous counter expression
and stores the term name in nftables' `Rule.UserData`, so the join is explicit.
Synthetic `_ze_dyn_` helper chains are omitted from `chains`. For `dynamic`
(`SetFlagDynamic`) sets, each entry under `sets` queries live kernel elements
and includes `dynamic`, `size`, `timeout`, live occupancy `count`, and
`elements` (each with `value` and remaining `expires`). Rejects when no
firewall backend is loaded or when the active backend is not `kernel`.

**`show firewall group`** reads static and sourced groups from the
applied-state snapshot, and queries live kernel elements through
`ReadDynamicSetElements` for `dynamic` (`SetFlagDynamic`) groups. Calling with
no argument returns `{ name, tables[], members }` per group, adding `dynamic`,
`size`, `timeout`, and `count` on dynamic groups. Narrowing with
`| limit name <group>` or the group name alone
(`show firewall group web-servers`) returns static elements for non-dynamic
groups, or `{ name, table, type, dynamic, size, timeout, count, elements }`
(each element carrying `address` and remaining `expires`) for a dynamic group.
A group that has not been applied is refused, listing the applied groups. The
same one-word form names a table for `show firewall ruleset`
(`show firewall ruleset wan` runs as `show firewall ruleset | limit name wan`).

**`show firewall trace`** evaluates a synthetic packet read-only against
`firewall.LastApplied()` across both kernel and VPP backends without touching
nftables or VPP. Accepts mandatory `table <name>` (bare table name without
`ze_`) and optional `chain <name>`, `protocol <tcp|udp|icmp|icmpv6>`,
`source-address <ip>`, `destination-address <ip>`, `source-port <1..65535>`,
`destination-port <1..65535>`, `input-interface <if>`, `output-interface <if>`,
and `connection-state <new|established|related|invalid>`. Returns `table`,
`family`, `chain`, `verdict`, `steps`, and optional `matched-chain`,
`matched-term`, `default-policy`, and `incomplete` (set when a term relies on a
kernel-only predicate marked `unevaluated: true`).

<!-- source: internal/plugins/firewall/nft/cmd_show.go -- handleShowFirewallRuleset, handleShowFirewallGroup, readLiveDynamicSetElements -->
<!-- source: internal/plugins/firewall/nft/readback_linux.go -- backend.ReadDynamicSetElements, raiseKernelSet, raiseTableChains -->
<!-- source: internal/component/firewall/cmd_trace.go -- handleShowFirewallTrace, parseTraceQuery -->
<!-- source: internal/component/firewall/explain.go -- EvaluatePacket, TraceQuery, TraceStep, TraceResult -->
<!-- source: internal/component/firewall/engine.go -- runEngine; OnConfigApply stores LastApplied -->
<!-- source: internal/plugins/firewall/nft/backend_linux.go -- addChainRules (UserData + auto Counter), readRuleCounter -->

### show, update and clear irr

The IRR datasets the `irr` plugin fetches, schedules and stores for every IRR
consumer. One stored dataset serves every consumer that names its AS-SET, and a
restart enforces the stored copy without asking the server.

```
ze show irr                       # Stored datasets, their schedule and consumers
ze update irr all                 # Fetch every referenced AS-SET now
ze update irr asn <asn>           # Ask PeeringDB for the AS-SET, then fetch it now
ze update irr as-set <as-set>     # Fetch one AS-SET now, referenced or not
ze clear irr asn <asn>            # Remove the AS number's binding and its dataset
ze clear irr as-set <as-set>      # Remove one stored dataset
```

**`show irr`** answers `server`, `refresh-interval`, `schedule` (`automatic`, or
`manual` with `system irr refresh-interval 0`) and one `datasets` row per
stored or referenced AS-SET: `as-set`, `server`, `status` (`stored`, `stale`,
`pending`, `failing` or `cleared`), `ipv4-count`, `ipv6-count`,
`refreshed-at`, `checked-at` (the last time the server answered), `stale-since`,
`next-refresh` (a time, `manual`, or `none`), `generation` and `consumers`.
AS-SET names are stored in upper case, whatever case a consumer or the operator
wrote.

**`update irr ...`** answers the dataset's row, or an error when the server gave
nothing Ze can store; the stored list stays enforced then. An answer that names
no prefix keeps the stored list and marks it `stale`.

**`clear irr ...`** removes the stored copy and answers `removed` and the
`consumers` whose configuration still references it. Those consumers stop
enforcing it, and it is not fetched again until `update irr` runs or a commit
newly names it.

<!-- source: internal/plugins/irr/command.go -- handleCommand, showIRR, updateASSet, updateASN, updateAll, clearASSet, clearASN, rowOf -->

### show firewall irr

The IRR lists firewall rules and interface bindings enforce. Provided by the
`firewall-irr` plugin, which fetches nothing: `update irr` and `clear irr`
above fetch, store and remove the lists it reads.

```
ze show firewall irr                                     # One entry per reference: what is enforced, and from which stored copy
ze cli -c "show firewall irr prefix | limit name <name>" # Prefixes enforced for an ASN or AS-SET
```

One word after `show firewall irr prefix` is the reference
(`show firewall irr prefix AS-EXAMPLE` runs as `| limit name AS-EXAMPLE`). A
reference with no enforced list is refused, listing the references that have
one.

**`show firewall irr`** answers `{"entries":[...]}`, one entry per configured
reference, in name order (an empty array with no reference). `status` is `ok`
when the stored copy is what the IRR last answered, `stale` when a later refresh
returned nothing and the stored prefixes stay in force, `oversized` when one
family holds more prefixes than a firewall set takes, `unreadable` when a
stored value exists and cannot be used (its `error` says why; the copy read
before stays enforced), and `missing` when nothing is stored. An enforced
entry carries `as-set`, `server`, `generation`, `ipv4-count`, `ipv6-count`,
`checked-at`, `refreshed-at` and `data-age-seconds`, and a stale one
`stale-since`.

<!-- source: internal/component/firewall/plugins/irr/command.go -- handleCommand, showIRR, writeShowEntry, showIRRPrefix -->

### show, update and clear policy address-group

Live status, members, per-RIR feed status, and change history for `url`-,
`dns`-, and `country`-sourced `policy address-group` definitions. Provided by
the `address-group` plugin.

```
ze show policy address-group                         # Every sourced group: source, counts, times, outcome
ze show policy address-group '|' limit name <name>   # One sourced group (or: ze show policy address-group <name>)
ze show policy address-group <name> '|' get members  # Stored IPv4/IPv6 members (and per-name DNS status)
ze show policy address-group <name> '|' get registries  # Per-RIR status rows for a country group
ze show policy address-group <name> '|' get history  # Bounded membership change history
ze update policy address-group <name>                # Fetch URL list, resolve DNS names, or refresh RIR country data now
ze clear policy address-group <name>                 # Clear stored members and pause automatic polling
```

One word after `show policy address-group` selects the group
(`ze show policy address-group drop-list` runs as `| limit name drop-list`).
An unknown or static `cidr`-only group name is refused, listing the configured
sourced groups. Tab completion after `update policy address-group `,
`clear policy address-group `, and `show policy address-group | limit name `
offers the running config's sourced groups.

**`show policy address-group`** reports one row per configured sourced group
carrying `name`, `source` (`url`, `dns`, or `country`), `members-ipv4`,
`members-ipv6`, `fetched-at`, `validated-at`, `last-outcome`, `next-attempt`,
`stale-since`, `unparsed-lines`, `first-bad-line`, nested `registries` (for
`country` groups, one row per RIR in deterministic registry order carrying
`registry`, `source`, `fetched-at`, `file-date`, `records`, and `last-error`),
nested `members` (including per-name DNS status: `NOERROR`, `NXDOMAIN`,
`SERVFAIL`, `REFUSED`, or `missing` and `failing-since`), and `history`.

**`update policy address-group <name>`** fetches a URL list, resolves every
DNS name, or refreshes RIR delegated-extended feeds for a `country` group
immediately, persists the validated raw dataset, notifies consumers, and
resumes automatic polling if the group was previously cleared. For a cleared or
unpopulated `country` group, `update` rebuilds from valid stored RIR inputs and
fetches any missing, stale, or failed registry first. For an active `country`
group, `update` refreshes all five registries and rebuilds every unpaused
`country` group when any registry changes. Populate a new sourced group before
committing a firewall term that names it.

**`clear policy address-group <name>`** cancels any in-flight fetch, writes a
durable clear tombstone that pauses automatic polling, removes the group's
stored dataset, validators, and DNS answers, notifies consumers, and waits on
the firewall clear barrier so tables naming the group are withdrawn (reporting
storage and enforcement outcomes separately). On a `country` group, `clear`
retains the shared raw RIR manifests and chunks used by other configured
`country` groups. Garbage collection removes those RIR keys only when no
`country` group remains in configuration. Polling resumes only on an explicit
`update policy address-group <name>`.

<!-- source: internal/plugins/addressgroup/command.go -- handleCommand, showAddressGroup, updateAddressGroup, clearAddressGroup, showGroupRow, showRIRRow -->
<!-- source: internal/plugins/addressgroup/owner.go -- refreshURLGroup, refreshDNSUnit, refreshCountryGroupNow -->
<!-- source: internal/plugins/addressgroup/rir_store.go -- rirStore.showRows, rirStore.gcUnusedAll -->

### show uptime

```
ze show uptime               # Daemon start time, uptime and host inventory
```

Returns `start-time` (RFC3339), `uptime` (truncated to seconds) and `hardware`,
the inventory of the host. When detection fails, `hardware-error` gives the
cause. On a system Ze cannot inventory, both keys are absent. The command
returns an error when the daemon is not running.

<!-- source: internal/component/cmd/show/show.go -- handleShowUptime -->
<!-- source: internal/component/cmd/show/yang/ze-cli-show-cmd.yang -- show uptime -->

### show system ntp

```
ze show system ntp           # Is the clock synchronized, and to which server
ze show system ntp peers     # One row for each configured NTP server
```

| Command | Answer |
|---------|--------|
| `show system ntp` | `enabled`, `synced`, `source`, `offset`, `stratum` and `poll-interval`. `synced` is true after a round that corrected the clock, and stays true while Ze repeats a query that got no reply. It is false when that burst of eight queries ends with no answer, when Ze could not use the replies, or when the clock could not be set. `poll-interval` is the configured `interval`; Ze waits less than that after a round with no reply ([NTP Client](../configuration-model/index.md#ntp-client)). `last-sync` is present once a synchronization has happened, and stays when a later round fails. With NTP off, the answer is `enabled` false alone |
| `show system ntp peers` | `peers`, one row for each server, and `count`. A row holds `address`, `offset`, `rtt`, `stratum` and `reach`, then `last-query` and `last-error` when they exist. The `offset` of a server that stopped answering is its last one, and Ze no longer uses it. With NTP off, `peers` is empty and `count` is 0 |

Before the NTP client has recorded a first state, both commands return an error
rather than an empty answer. To configure the client, see
[NTP Client](../configuration-model/index.md#ntp-client).
<!-- source: internal/plugins/ntp/register.go -- handleShowSystemNTP, handleShowSystemNTPPeers -->
<!-- source: internal/plugins/ntp/register_commands.go -- forwardShowSystemNTP, forwardShowSystemNTPPeers -->

### show system sockets

```
ze show system sockets                          # All TCP and UDP sockets
ze show system sockets tcp                      # TCP only
ze show system sockets tcp state ESTABLISHED    # Filter by state
ze show system sockets tcp port 179             # Filter by port
```

Returns JSON array of sockets with protocol, local-addr, local-port,
remote-addr, remote-port, state, tx-queue, rx-queue. Linux only.

<!-- source: internal/component/cmd/show/sockets_linux.go -- handleShowSystemSockets -->

### show system kernel log

```
ze show system kernel log                                   # Last 50 entries
ze show system kernel log '|' first 20                      # Last 20 entries
ze show system kernel log '|' limit level err               # Errors and above
ze show system kernel log '|' limit level err '|' first 10  # Combined
```

Reads /dev/kmsg. Returns entries with level, sequence, timestamp-us, message.
Levels: emerg, alert, crit, err, warning, notice, info, debug, or their
numbers 0 to 7. `| first` takes a count from 1 to 10000; any other count is
refused. Linux only. The daemon reads the log, so with no daemon answer the
command refuses, naming the cause and its fix.

<!-- source: internal/plugins/host-cmd/cmd/show_kernel_log_linux.go -- handleShowSystemKernelLog, parseKernelLogPipeOps, parseFirstArg -->
<!-- source: internal/plugins/host/kernel_log_offline.go -- runShowKernelLogOffline -->

### show system goroutines

```
ze show system goroutines '|' summary            # Count by state (the default)
ze show system goroutines '|' limit mode blocked  # Only waiting goroutines
ze show system goroutines '|' recursive          # Full stack dump (same as | limit mode full)
ze cli -c "show system goroutines | limit mode blocked | limit plugin <name>"  # Goroutines of one plugin process
```

`| summary` after `| recursive`, or after a `| limit mode` other than `summary`,
and `| recursive` beside a `| limit mode` other than `full`, ask for two views at
once and are refused. `| summary` replaces the command's answer, so nothing typed
after it reaches the command: a `| recursive` there runs over the counts, and a
`| limit` there is refused with the line that types it before `| summary`. The `full` mode uses singleflight deduplication: concurrent requests share
a single 16 MB allocation. Pipe through `| limit plugin <name>` to inspect an internal
or forked plugin process on its independent runtime-inspect worker (returning
`plugin`, `process-mode`, and `pid`, or a non-destructive `fallback: true` host
`/proc/<pid>` and `stderr-tail` snapshot if an external plugin cannot answer).

<!-- source: internal/component/cmd/show/goroutines.go -- handleShowSystemGoroutines -->

### show tcp-check

```
ze show tcp-check <host> <port>                    # Basic connectivity test
ze show tcp-check <host> <port> timeout 3s         # Custom timeout (1s-30s)
ze show tcp-check <host> <port> source 10.0.0.1    # Bind source IP
```

Returns result (connected/refused/timeout) and latency-ms.

<!-- source: internal/plugins/diag/cmd/tcp_check.go -- HandleTCPCheck -->

### show mtu

```
ze show mtu                          # Measure every IPsec and non-IPsec tunnel endpoint plus the reference address
ze show mtu host 192.0.2.1           # Measure one address instead of the tunnel endpoints
ze show mtu exhaustive               # Probe every size on the wire, discarding cached and reported path MTU
ze show mtu host 2001:db8::1 '|' recursive  # Report every probe sent and every reply received
ze show network instance red mtu host 192.0.2.1  # Measure one address in the network instance red
```

`host` takes one IPv4 or IPv6 address, and the grammar refuses non-address
values. `exhaustive` is a bare word and `| recursive` a pipe. Both work with either form.
A default run measures every IPsec peer and every GRE, GRETap, IP6GRE,
IP6GRETap, VXLAN, WireGuard, IPIP, SIT, IP6Tnl, and IPIP6 tunnel with a
unicast remote endpoint. Multi-peer WireGuard interfaces size to the tightest
peer ceiling and emit one `set interface wireguard` command. The answer is one
document with `status`, `measurements`, `tunnels`, `commands`, `notes`, and
`caveats`. A default run adds `inventory`, `reference`, and `verdict` (when
IPsec inventory is registered or any non-IPsec tunnel exists). `underlay`
appears once Ze reads the route interface. Every measurement row names its
prober (`ike` when a live IKE SA confirmed or measured the path, `icmp`
otherwise). The reference address comes from `environment { mtu {
reference-address } }` or the first `system { name-server }`. Without either,
Ze refuses a default run before it sends any probe. See
`docs/architecture/diagnostics/path-mtu.md` for all keys and outcomes. The
command changes nothing on the router and lists remediation commands for the
operator to apply.

In a [network instance](../network-instances/index.md) the command needs `host`, and the
answer has the name of the instance in `network-instance`. The tunnels send from
the default instance, so Ze refuses `show network instance red mtu` with no host. When
the table of `red` has no route to the address, Ze refuses the command and sends no probe.

For IPsec, `encapsulation` says whether the child receives ESP in UDP.
`outbound-encapsulation` says whether this router sends ESP in UDP and
determines the UDP contribution to `overhead`. A padded IKE exchange on the UDP/4500 socket can still
carry a different-path caveat. On an untranslated MOBIKE path the router sends
bare ESP, which a middlebox can handle differently from IKE. The caveat clears
when IKE and outbound ESP-in-UDP use the same UDP endpoints.

When several tunnels share a remote address, Ze measures ICMP once. The IKE
measurement names the `peer` that confirmed it. Other tunnels using that
peer's figure report `assumed: true`. If the IKE destination moves after the
ICMP measurement, `ike-declined` reports `target-moved` and the ICMP figure stands.

A run over two aes128gcm tunnels whose path is clamped at 1400, as
`test/plugin/show-mtu-oversized-tunnels.ci` builds it, answers (the notes, the
caveats and each row's `exchanges` elided). The two far peers initiate plain
IKE sessions. With aes256-cbc and SHA-256 integrity, an unmarked exchange
requested at 1400 octets fits the 1388-octet grid point.

```json
{
  "status": "ok",
  "inventory": "registered",
  "verdict": "action-needed",
  "measurements": [
    {"target": "10.99.2.1", "label": "peer", "outcome": "measured", "path-mtu": 1400, "method": "via ICMP", "probes": 4, "lossy": false, "prober": "ike", "peer": "site-b", "ike-confirmed": 1388},
    {"target": "10.99.2.3", "label": "peer", "outcome": "measured", "path-mtu": 1400, "method": "via ICMP", "probes": 4, "lossy": false, "prober": "ike", "peer": "site-c", "ike-confirmed": 1388}
  ],
  "reference": {"host": "10.99.2.9", "path-mtu": 1400, "method": "via ICMP", "prober": "icmp"},
  "underlay": {"interface": "sr0", "kind": "veth", "mtu": 1600, "source": "route to 10.99.2.1", "advice": "circuit-clamped"},
  "tunnels": [
    {"kind": "ipsec", "peer": "site-b", "remote": "10.99.2.1", "interface": "xa", "overhead": 52, "mode": "tunnel", "encapsulation": false, "outbound-encapsulation": false, "transform": "aes128gcm/none",
     "path-mtu": 1400, "assumed": false, "current-mtu": 1500, "ceiling": 1346, "recommended": 1314, "mss": 1274,
     "verdict": "oversized", "octets": 154, "sized": true}
  ],
  "commands": ["set interface xfrm xa mtu 1314", "set interface xfrm xb mtu 1314", "set interface veth sr0 mtu 1400"]
}
```

<!-- source: internal/component/mtu/cmd/mtu.go -- handleShowMTU -->
<!-- source: internal/component/mtu/cmd/instance.go -- refuseTunnelsInInstance -->
<!-- source: internal/component/mtu/cmd/run.go -- runMTU -->

### show traceroute

```
ze show traceroute 8.8.8.8                        # Trace path to target
ze show traceroute 8.8.8.8 max-hops 10            # Limit to 10 hops (1-64)
ze show traceroute 8.8.8.8 timeout 2s             # Per-probe timeout (1s-30s)
ze show traceroute 8.8.8.8 probes 1               # 1 probe per hop (1-10)
ze show traceroute 8.8.8.8 do-not-fragment honor-cache  # DF bit set (see ping for bypass-cache)
ze show traceroute 2001:db8::1                     # IPv6 target
ze show traceroute example.com                     # Hostname (resolved to IP)
```

Returns JSON with target and per-hop array. Each hop has: hop (int), addr
(string or "*" for timeout), rtt-ms (float or null), ttl (int). Under
`do-not-fragment` a hop that refused the probe's size also carries
`next-hop-mtu-reported` (bool) and, when true, `next-hop-mtu` (int, octets),
and the trace ends at that hop. Requires CAP_NET_RAW: the kernel delivers
Time Exceeded to a raw ICMP socket only, so without the capability the
command refuses to run and names it.

<!-- source: internal/component/traceroute/cmd/traceroute.go -- handleTraceroute -->

### show probe-round

```
ze show probe-round 192.0.2.1                 # one probe at each hop, all at once
ze show probe-round 192.0.2.1 max-hops 32     # a longer path
ze show probe-round 192.0.2.1 timeout 5s      # a slow path: wait up to 5s
ze show probe-round 192.0.2.1 probes 3        # three probes at each hop
```

Sends the probes of every hop at the same time and answers `hops`, one row for
each hop. The target is an address or a hostname.

| Option | Values | Default |
|--------|--------|---------|
| `probes` | 1 to 10 probes at each hop | 1 |
| `max-hops` | 1 to 64 | 16 |
| `timeout` | 1s to 30s | 1s |

The answer comes as soon as every hop up to the target has replied to all its
probes. Otherwise it comes when `timeout` ends, so one lost probe makes the
command wait that long. A hop that replied to no probe reads `*`. With several
probes, a hop shows the address that replied to its first answered probe and the
round-trip time of its last answered one, as on `show traceroute`.

The REST and MCP servers close a connection 30 seconds after they read the
request header. With `timeout 30s` and one lost probe, the round ends too late and
the client gets no answer. Over REST or MCP, use a shorter `timeout`, such as `timeout 25s`, or run
the command from the CLI.
<!-- source: internal/component/api/rest/server.go -- WriteTimeout -->
<!-- source: cmd/ze/hub/service_mcp.go -- WriteTimeout -->
<!-- source: internal/component/traceroute/cmd/probe_round.go -- roundArgsOf, handleProbeRound, doProbeRound -->
<!-- source: internal/component/traceroute/yang/ze-traceroute-cmd.yang -- show probe-round -->

### monitor traceroute

```
monitor traceroute 8.8.8.8                          # Live mtr-style path trace (alt screen)
monitor traceroute 8.8.8.8 max-hops 10              # Limit to 10 hops (1-64, default 16 in the live view)
monitor traceroute 8.8.8.8 timeout 5s               # Wait up to 5s for each round (1s-30s, default 1s)
monitor traceroute 8.8.8.8 | log                    # Appending scrollback, one line per round
monitor traceroute 8.8.8.8 | log | resolve          # Log with reverse DNS in hop legend
monitor traceroute 8.8.8.8 | log | origin           # Log with ASN/network in hop legend
monitor traceroute 8.8.8.8 | table                  # Alt screen with formatted output
monitor traceroute 8.8.8.8 | json                   # Alt screen with JSON per round
```

Continuous mtr-style traceroute. Plain mode uses the alt screen with columns:
Hop, Address, Loss%, Snt, Last, Avg, Best, Wrst, StDev. Each round is a
complete trace. Esc/q/Ctrl-C to stop; last snapshot copied to scrollback.

The target can also follow its keyword: `monitor traceroute destination 8.8.8.8`.
A `max-hops` outside 1 to 64 is refused, and no trace starts.

A round sends one probe to each hop. It ends once every hop up to the target has
replied, after one second at the earliest, or when `timeout` ends. A hop that
never replies therefore makes every round last the whole `timeout`. The text
streams (`ze monitor traceroute` and `ze cli -c`) probe 30 hops by default.
<!-- source: internal/component/traceroute/cmd/stream.go -- streamProbeRound -->

In `| log` mode, the hop legend (printed every 25 rounds) is enriched by
`| resolve` (adds reverse DNS hostnames) or `| origin` (adds ASN name
or AS number via the DNS zone configured in `system asn-lookup zone`; refused
with `fix: set system asn-lookup zone asn.cymru.com` when unset).

Requires CAP_NET_RAW, as `show traceroute` does.

<!-- source: internal/component/cli/model_traceroute.go -- traceroute monitor model -->

### monitor ping

```
monitor ping 8.8.8.8                                # Live ping (alt screen, 1s interval)
monitor ping 8.8.8.8 interval 500ms                 # Custom interval (100ms-30s)
monitor ping 8.8.8.8 timeout 3s                     # Custom timeout (1s-30s)
monitor ping 8.8.8.8 | log                          # Appending scrollback, one line per reply
monitor ping 8.8.8.8 | table                        # Alt screen with formatted stats
monitor ping 8.8.8.8 | json                         # Alt screen with JSON per reply
```

Continuous ICMP ping. Plain mode uses the alt screen showing: Sent, Recv,
Loss%, Last, Min, Avg, Max, StDev. Esc/q/Ctrl-C to stop.

Default interval: 1s. Default timeout: 5s.

Runs with CAP_NET_RAW, or without it when the daemon's group is inside
`net.ipv4.ping_group_range` (see "ping / traceroute").

<!-- source: internal/component/cli/model_ping.go -- ping monitor model -->

### show capture interface

```
ze show capture interface uplink                                  # Capture 100 packets, pcap output
ze show capture interface uplink '|' first 10                     # Capture 10 packets
ze show capture interface uplink duration 5s                      # Capture for 5 seconds
ze show capture interface uplink tcp port 179 '|' first 10        # BPF filter: TCP port 179
ze show capture interface uplink format text                      # Human-readable one-line-per-packet
ze show capture interface uplink snap-len 128 format text         # Truncate packets to 128 bytes
ze show capture interface uplink format text udp port 53 '|' first 5  # DNS traffic, text output
```

Live packet capture using AF_PACKET raw sockets with BPF filters. Replaces
`tcpdump` on gokrazy appliances. Default output is base64-encoded pcap (pipe to
`base64 -d > capture.pcap` for Wireshark). `format text` produces one line per
packet: `TIMESTAMP PROTO SRC:PORT -> DST:PORT FLAGS LEN HEX`. Limits: `| first`
1-10000 packets (default 100), duration 1s-60s (default 10s), snap-len
64-65535. One active capture per interface. Capture filters accept IPv4/IPv6
addresses, CIDR prefixes, port names (such as `bgp`), and hardware addresses,
and refuse hostnames before BPF compilation so capture never performs DNS
lookups.
Linux only (requires CAP_NET_RAW). Pure Go, no libpcap/cgo dependency.

<!-- source: internal/plugins/diag/cmd/capture_interface_linux.go -- handleCaptureInterface, compileBPF -->

### show system file-descriptors

```
ze show system file-descriptors '|' summary  # Counts by type + limits
ze show system file-descriptors '|' recursive   # Full FD list with targets
```

Returns total, by-type (socket/pipe/file/anon_inode), soft-limit, hard-limit.
`| summary` after `| recursive` asks for two views at once and is refused.
`| summary` replaces the command's answer, so a `| recursive` typed after it runs
over the totals. Linux only.

<!-- source: internal/component/cmd/show/fd_linux.go -- handleShowSystemFD -->

### show dns lookup

```
ze show dns lookup example.com                 # A record (default)
ze show dns lookup example.com type AAAA       # AAAA record
ze show dns lookup example.com type MX         # MX record
```

Returns structured JSON with name, type, records, count, query-time-ms.
Supported types: A, AAAA, MX, NS, TXT, CNAME, PTR. Queries route strictly
through Ze's registered DNS client and refuse when no DNS client or usable
server is configured (never falling back to Go's resolver or `/etc/resolv.conf`).

<!-- source: internal/component/resolve/cmd/show_dns.go -- handleDNSLookup, lookupViaRegisteredClient -->

### show dns cache list / record

```
ze cli -c "show dns cache list | statistics"            # Cache hit/miss/eviction counters + hit-rate/miss-rate
ze show dns cache list                                   # List all non-expired cached entries (sorted by TTL ascending)
ze cli -c "show dns cache record | limit name example.com" # Show cached entries for a specific name
```

`| statistics` returns entries, capacity, hits, misses, evictions, expired, hit-rate, miss-rate.
`list` returns each entry with name, type, records, and ttl-seconds.
`record | limit name <name>` filters cached entries by name (all types for that name).

<!-- source: internal/component/resolve/cmd/show_dns.go -- handleDNSCacheList, getDNSCacheStats, handleDNSCacheRecord -->

### clear dns cache all / stats / record

`clear dns cache` alone is refused and lists these forms: flushing everything
needs the word `all`.

```
clear dns cache all                                 # Flush all entries and reset all counters
clear dns cache stats                               # Zero counters without removing entries
clear dns cache record example.com                  # Delete all entries matching name (all types)
clear dns cache record example.com type AAAA        # Delete a single entry by name and type
```

<!-- source: internal/component/resolve/cmd/dns.go -- handleClearDNSCache, handleClearDNSCacheStats, handleClearDNSCacheRecord -->

### show dns resolver / clear dns resolver cache all

The LAN DNS resolver (`service dns-resolver`, [guide](../dns-resolver/index.md)), which
answers the hosts behind Ze. It is separate from the `show dns` and
`clear dns` commands above, which cover the resolver Ze uses for its own
lookups.

```
ze show dns resolver                   # Config in force, listener state, cache entries, hit rate, refusals, drops, upstream results
ze clear dns resolver cache all        # Empty the answer and the negative cache; the counters are kept
```

`clear dns resolver cache` alone has no handler and empties nothing: it exits 1
and lists `all`, the word emptying needs. `show dns resolver` answers `running false` while the
plugin is not running, and `clear dns resolver cache all` answers an error that
names the config to commit.

<!-- source: internal/plugins/dnsresolver/show.go -- handleShowDNSResolver, handleClearDNSResolverCache -->
<!-- source: internal/plugins/dnsresolver/yang/ze-dns-resolver-cmd.yang -- show and clear command tree -->

### clear peeringdb cache / clear irr cache / clear cymru cache

Each owner of a resolver client clears the client it uses now. The hub clears
the one `resolve peeringdb`, `resolve irr` or `resolve cymru` uses, and every
plugin that declared that cache clears its own: the `irr` plugin holds an IRR
and a PeeringDB client, inside the daemon or as its own process. A client a plugin replaced on a reload is not cleared or counted.
The client `bgp peer prefix update` builds lives for one command, so no clear
reaches it. The bare form is refused and lists the two forms: clearing
everything needs the word `all`.

```
clear peeringdb cache all                           # Remove every cached PeeringDB answer
clear peeringdb cache asn 65001                     # Remove one AS number (decimal or asdot)
clear irr cache all                                 # Remove every cached AS-SET expansion and prefix list
clear irr cache as-set AS-EXAMPLE                   # Remove one AS-SET, matched exactly
clear cymru cache all                               # Remove every cached origin and AS name
clear cymru cache address 2001:db8::1               # Remove the origin of one address
```

Every answer carries `removed`, the entries removed in total, and `owners`, one
row per owner with its `owner` name and its `removed` count. A keyed form also
answers `found`, true when any owner held the key. An owner that does not answer
makes the command an error that names it, says how many entries the others
removed, and points at `ze show system subsystem list`, which says whether the
plugin runs. The prefix lists the `irr` plugin stores are not a cache and stay:
`clear irr as-set` removes one.

```
clear irr cache all | json
{"action":"clear-all","removed":3,"owners":[{"owner":"hub","removed":0},{"owner":"irr","removed":3}]}
```

<!-- source: internal/component/resolve/cmd/clear_caches.go -- handleClearPeeringDBCacheAll, handleClearPeeringDBCacheASN, handleClearIRRCacheAll, handleClearIRRCacheASSet, handleClearCymruCacheAll, handleClearCymruCacheAddress, clearAnswer -->
<!-- source: internal/component/resolve/irr/store/clear.go -- ClearResolverCache -->

### show resolve rir

```
ze show resolve rir 15169                      # Which registry holds AS15169
ze show resolve rir 15169 '|' json             # The same answer as structured data
```

Returns `asn`, `registry`, `whois`, `range-start` and `range-end`. It reads the
shipped delegation table, or the copy `update resolve rir` stored when that copy
is newer, so it answers with no network. An AS number in no delegated range and
a table that cannot be read are two different answers, and both are errors.

<!-- source: internal/component/resolve/cmd/rir.go -- handleRIRASN -->

### resolve irr expand / resolve irr prefix / resolve peeringdb / resolve cymru

```
resolve irr expand AS-EXAMPLE                       # The AS numbers in an AS-SET, nested sets included
resolve irr prefix AS-EXAMPLE                       # The prefixes those AS numbers registered
resolve irr prefix as-set AS-EXAMPLE                # The same, with the keyword
resolve peeringdb max-prefix 13335                  # IPv4/IPv6 prefix limits from PeeringDB
resolve peeringdb as-set 13335                      # Registered IRR AS-SETs from PeeringDB
resolve cymru asn-name 13335                        # AS organization name via system asn-lookup zone
```

Each daemon resolve command reads the running configuration and refuses with the
exact `set` lines (without contacting any server) when its service is not
configured: `system irr server` + `source-address` for `resolve irr`,
`system peeringdb url` + `source-address` for `resolve peeringdb`, and
`system asn-lookup zone` for `resolve cymru` (and `| origin`). Committing those
lines takes effect immediately with no restart. For `resolve irr`, the AS-SET
name is required; the offline tool spells the first one `ze resolve irr as-set`
(see [ze resolve](#ze-resolve)).
<!-- source: internal/component/resolve/cmd/resolve.go -- handleIRRExpand, handleIRRPrefix, handlePeeringDBMaxPrefix, handlePeeringDBASSet, handleCymruASNName, ASNameNotConfigured -->
<!-- source: internal/plugins/resolve-cmd/yang/ze-resolve-cmd.yang -- resolve irr, resolve peeringdb, resolve cymru -->

### update resolve rir

```
update resolve rir                             # Refresh the RIR delegation table
```

Fetches the five registry delegation files, parses them, and stores the table
under the `meta/rir/delegation` key. It answers `key`, `ranges` (how many ranges
the stored table holds) and `generated` (the date it stored).

The refresh is all or nothing. A registry that does not answer, a file the
parser refuses, and a run that read no ASN record each store nothing, report
which one it was, and leave the previous table answering. A run that could not
store reports an error and never reports success.

Ze contacts no registry that the configuration does not name: all five
registries (`ripencc`, `arin`, `apnic`, `afrinic`, and `lacnic`) must be
configured under `system rir delegation-source` with both `url` and
`source-address` (`<ip>` or `auto`). Missing registries are refused before any
request is sent, naming only the missing registries and their `set` lines. A
registry configured with local `file` is also refused because `update resolve
rir` downloads over HTTP/HTTPS (naming that registry and its file, without
printing `set ... url`, while the stored table stays in use). A mirror is read
over HTTPS, or over plain HTTP when it is loopback. The sources are read when
the command runs, so a commit after startup needs no restart, and the stored
table's `Source:` lines name the URLs that run actually read.

<!-- source: internal/component/resolve/cmd/rir.go -- handleRIRRefresh, validateRIRRefreshEntries, configuredDelegationEntries -->
<!-- source: internal/component/config/system/yang/ze-system-conf.yang -- system/rir/delegation-source -->

### show vpn ipsec dataplane

```
show vpn ipsec dataplane sa                  # The Security Association Database the kernel holds
show vpn ipsec dataplane sa | limit spi <spi>        # Matching SAs, by SPI (1-4294967295)
show vpn ipsec dataplane policy              # The Security Policy Database the kernel holds
show vpn ipsec dataplane drift               # Where engine belief and kernel state disagree
```

Every other `show vpn ipsec` command reports what the IKE engine believes it
installed. These three read the kernel back, so a kernel expiry, an external
flush, or a policy a rekey stranded becomes visible.

`show vpn ipsec` lists, under `virtual-ip`, the inner addresses an IKE SA
leased its peer from a `remote-access` pool (RFC 7296 Section 2.19), and an
empty list for a peer bound to no `virtual-ip-pool`. Under `child-sa`, it also
reports whether 64-bit Extended Sequence Numbers were negotiated (`esn`).
<!-- source: internal/component/ike/cmd/show_ipsec.go -- virtualIPText, saToMap -->

`sa` lists each installed ESP SA with its SPI, addresses, if_id, mode, reqid,
encryption and integrity algorithm names, replay window, Extended Sequence
Numbers (`esn`), byte and packet counters, and the add and use timestamps. It
never renders key material.
`policy` lists each policy with its selector prefixes and ports, direction,
priority, upper-layer protocol, if_id, tunnel endpoints, and the peer that
installed it. A port reads `any` under a zero mask, a decimal number under mask
`0xffff`, and `<port>/0x<mask>` under any other mask, so a masked selector never
appears as one exact port. A policy Ze did not install reports its owner as
unknown.

`drift` names each expected Child SA identity the kernel does not hold and exits
non-zero when it finds one. Identity includes SPI, destination, protocol, and
XFRM interface ID. Extra kernel SAs are permitted during rekey. Engine belief
and the kernel dump come from one observation, taken under a generation check.
A failed observation, an install or a removal running across the read, and a
Child SA whose removal has started each return an error rather than a clean
result.
<!-- source: internal/component/ike/cmd/show_dataplane.go -- handleShowVPNIPsecDataplaneDrift -->
<!-- source: internal/component/ike/engine/health_drift.go -- ObserveDataplane, driftingPeersFrom -->

A backend that cannot enumerate the dataplane, VPP and the noop backend among
them, reports that it cannot rather than rendering an empty table. So does a
process without CAP_NET_ADMIN, a security module's denial (`EACCES`), a kernel
built without `CONFIG_XFRM_USER`, and a daemon that loaded no dataplane backend
at all, each with its own fix. An empty table would answer "nothing is installed" to a question
nobody asked the kernel.

RFC 4303 Section 2.1 reserves SPI 0, so the `spi` selector refuses it rather
than reading it as "every SPI".

<!-- source: internal/component/ike/cmd/show_dataplane.go -- handleShowVPNIPsecDataplaneSA, handleShowVPNIPsecDataplanePolicy, handleShowVPNIPsecDataplaneDrift -->
<!-- source: internal/component/ike/yang/ze-ipsec-cmd.yang -- show/vpn/ipsec/dataplane -->

### clear vpn ipsec sa

```
clear vpn ipsec sa all                      # Terminate all IPsec SAs
clear vpn ipsec sa peer <name>              # Terminate SAs for one peer (1-255 chars)
```

`clear vpn ipsec sa all` terminates every active Security Association and
returns the count. With `peer <name>`, terminates only the named
peer's SAs and returns the peer name. The bare `clear vpn ipsec sa` is
refused and names both forms, so a prefix typed by mistake never
terminates every SA. Peers configured with `connection-type initiate` re-establish
automatically; `respond`-only peers wait for the remote side.

When no IKEv2 engine runs, both commands refuse with `ipsec engine not running`
and `fix: show vpn ipsec | status`. Neither returns `terminated: 0` or
`"peer not found"`. While the engine runs, peer names take 1-255 characters. A
missing name returns an error, and an unknown peer returns "peer not found".

<!-- source: internal/component/ike/cmd/ipsec.go -- handleClearIPsecSAAll, handleClearIPsecSAPeer -->
<!-- source: internal/component/ike/cmd/show_ipsec.go -- ipsecEngineNotRunningResponse -->

### show system profile

```
ze show system profile heap                     # Heap profile (base64 pprof)
ze show system profile cpu duration 10s         # CPU profile (1s-60s)
ze show system profile goroutine                # Goroutine profile
ze show system profile allocs                   # Allocation profile
ze show system profile mutex                    # Contended mutex profile
ze show system profile block                    # Blocking wait profile
ze cli -c "show system profile type heap | summary"   # Top 32 functions in JSON
ze cli -c "show system profile type mutex | summary"  # Top contended mutex stacks
ze cli -c "show system profile type heap | limit plugin <name> | summary"  # Top functions in one plugin process
```

Bare output returns base64-encoded pprof bytes (`format: "pprof-base64"`) for
`go tool pprof`. Pipe through `| summary` to decode the profile inside the
daemon and return up to 32 top functions sorted by cumulative then flat total
(`format: "summary"`, `sample-type`, `sample-unit`, `total`, `top-functions`,
and `truncated`). `mutex` and `block` responses also include `sampling-rate`.
Pipe through `| limit plugin <name>` (composable with `| summary` in either order) to
profile an internal or forked plugin process; unreachable external plugins
return a non-destructive `fallback: true` host snapshot.
CPU profiling is mutex-protected: concurrent requests return an error.

<!-- source: internal/component/cmd/show/profile.go -- handleShowSystemProfile -->
<!-- source: internal/component/cmd/show/profile_summary.go -- summarizePprof -->

### show system trace

```
ze show system trace                  # Flight-recorder status and snapshot metadata
ze show system trace '|' limit id <id>        # Fetch one snapshot (go-trace-base64)
```

Without `id`, returns recorder status (`enabled`, `min-age`, `max-bytes`,
`snapshot-count`, `max-snapshots`) and metadata for retained snapshots without
raw trace bytes. With `id <id>`, returns that snapshot's metadata plus
`format: "go-trace-base64"` and base64-encoded Go execution trace bytes for
`go tool trace`.

### request system trace snapshot

```
ze request system trace snapshot      # Capture a flight-recorder snapshot now
```

Freezes the daemon's rolling Go execution flight recorder into the 4-slot
in-memory snapshot ring immediately (bypassing the automatic capture cooldown)
and returns the captured snapshot's `id`, `captured-at`, `trigger`, `detail`,
and `bytes`.

<!-- source: internal/component/cmd/show/trace.go -- handleShowSystemTrace, handleRequestSystemTraceSnapshot -->

### show system reload | status

```
ze show system reload '|' status        # Reload generation counter, last outcome, timestamp, and last-operation-id
```

Returns `generation`, `last-outcome` (`applied`, `failed`, or `none`),
`last-reload-at`, and optional `last-operation-id` (`op-<N>`) of the most recent
processed reload. Reads only under a leaf lock and never acquires
`Server.txLock`.

<!-- source: internal/component/cmd/show/reload_status.go -- handleShowSystemReload, reloadStatusData -->

### show system reload | history

```
ze show system reload '|' history                            # Recent reload transactions (up to 32, newest first)
ze show system reload '|' history '|' first 5                  # Last 5 reload transactions
ze cli -c "show system reload | history | limit operation <id>"    # Filter to one reload operation-id
```

Returns `entries` (newest-first, bounded to 32) and `count`, recording
`generation`, `operation-id`, `trigger`, `outcome`, `started-at`, `finished-at`,
`duration-ms`, `changed-roots`, `tx-state` (`committed`, `aborted`,
`rolled-back`, or `no-op`), per-plugin `plugins` steps (`plugin`,
`network-instance`, `verify-ms`, `apply-ms`, `rollback-ms`, `status`, `error`),
and optional top-level `error`. A step has `network-instance` only for a copy of
a plugin that serves a named network instance. Every plugin serves the default
one today, so you do not see that field yet.
Accepts the command-owned `| limit operation <id>` pipe filter (over MCP:
`pipe: [{"name": "limit", "args": ["operation", "<id>"]}]`) and never acquires
`Server.txLock`.

<!-- source: internal/component/cmd/show/reload_history.go -- reloadHistoryData -->

### show system watchdog

```
ze show system watchdog               # Liveness watchdog status, probes, hung handlers, and recent stalls
```

Returns live status from the always-on daemon liveness watchdog (`running`,
`interval-ms`, `stall-threshold-ms`, `ticks`, `stall-count`, `last-tick-at`,
`probes`), the 16-slot `hung-handlers` ring (operator handlers that ignored
cancellation past their bounded timeout and raised
`doctor-command-handler-hung`), and the 8-slot `recent-stalls` ring (captured
goroutine stacks capped at `256 KiB` and any auto-captured `trace-snapshot-id`
when `doctor-daemon-stall-detected` fired). Reads only under leaf locks and
never acquires `Server.txLock`.

<!-- source: internal/component/cmd/show/watchdog.go -- handleShowSystemWatchdog -->

### show system memory

```
ze show system memory        # OS process memory (VmRSS/VmSize) from /proc/self/status
ze cli -c "show system memory | limit plugin <name>"  # OS memory, wchan, and FD count of one plugin process
```

Returns vm-rss-kb, vm-size-kb, vm-swap-kb, vm-peak-kb, vm-data-kb,
vm-stack-kb, threads. With `| limit plugin <name>`, reads `/proc/<pid>/status`,
`wchan`, and `fd-count` for forked external plugins (`process-mode: "external"`),
or reads `/proc/self/status` with `shared-daemon-process: true` for in-daemon
plugins. Linux only.

<!-- source: internal/component/cmd/show/memory_map_linux.go -- handleShowSystemMemoryMap -->

### show system update

```
ze show system update           # Firmware update status
ze show system update '|' json  # Machine-readable output
```

Returns: running-version, remote-version, update-available, status, last-check, last-error,
download-status, download-sha256, staged-version, staged-path, restart, server-paused.

Status values: "up to date", "update available", "downloading", "verifying", "staged",
"paused by server", "waiting for maintenance window", "waiting for spread",
"check failed", "not configured", "error: ...".

<!-- source: internal/plugins/update-cmd/cmd/show.go -- handleShowSystemUpdate -->

### show system update history

```
ze show system update history           # Last 20 update events
ze show system update history '|' table  # Tabular view
```

Returns an array of events with: timestamp, from (version), to (version), result.
Result values: "success", "failed-download", "failed-checksum", "failed-stage",
"blocked-minimum-version", "paused".

History is persisted to `ze-update-history.json` in the binary's directory and
survives restarts.

<!-- source: internal/plugins/update-cmd/cmd/show.go -- handleShowSystemUpdateHistory -->

### update system firmware

```
ze update system firmware check       # Immediate version check (bypass interval timer)
ze update system firmware download    # Download now (bypass spread, maintenance window)
ze update system firmware apply       # Full cycle: download+verify+stage+restart
ze update system firmware restart     # Restart into staged version now
ze update system firmware rollback    # Print how to return to the previous release; changes nothing
```

All firmware commands are RPC-only (no config state change). They override the
automated schedule for one-shot operation.

`apply` and `download` bypass server-side pause (pause is for automated fleet
rollout, not manual intervention). Both check minimum-version and warn when
sha256 is absent from the manifest.

`rollback` always refuses, because a running daemon cannot remove the release it
runs from. On a versioned install the refusal prints the three commands that
return to the previous release: stop `ze.service`, `ze uninstall version
<release>`, start `ze.service`. See [self-update](../self-update/index.md#rollback).

<!-- source: internal/plugins/update-cmd/cmd/firmware.go -- firmware CLI handlers -->

### update serve

```
ze update serve --listen :8080           # Foreground server in this process (SIGUSR1 toggles pause)
ze cli -c "update serve"                 # The daemon's server status: running, listen address, paused
ze update serve start listen :8080       # The daemon starts its server and answers the listen address
ze update serve pause                    # Toggle the daemon's server pause
ze update serve stop                     # Stop the daemon's server; answers once it has ended
```

Both forms serve `GET /version.json`, the running binary at `GET /<goos>/<goarch>`
and its digest at `GET /<goos>/<goarch>/sha256`, for build infrastructure rather
than for a router in production. `--listen` and `update serve start listen`
accept an IP address (`192.0.2.1:8080`, `[2001:db8::1]:8080`), an empty host
(`:8080`), or `localhost:<port>`, and refuse any other hostname without DNS
lookup. The `start`, `stop` and `pause` commands act on
the daemon's one server and reach it from every surface; a second `start` is
refused until `stop`. A signal sent to the daemon reaches the daemon, so `pause`
replaces `SIGUSR1` there. The `update-paused` file beside the binary pauses
either form. See [self-update](../self-update/index.md).

<!-- source: internal/plugins/update-cmd/cmd/serve.go -- runUpdateServe, validateUpdateServeListenFor -->
<!-- source: internal/plugins/update-cmd/cmd/serve_daemon.go -- updateServeOwner start, stop, pause -->

### show bgp

```
ze show bgp
ze cli -c "show bgp | summary"
ze cli -c "show bgp | status"
```

Bare `show bgp` answers the whole BGP data: the router figures, the peer counts
and, with the BGP RIB running, the RIB figures, with every configured peer's row
under `peers`. Each row is the row `show bgp peer` answers. The peer counts
cover every configured peer, and `peers-admin-down` counts the peers an
operator shut down apart from the others:

```json
{"router-id": "…", "local-as": 64500, "uptime": "4h",
 "peers-configured": 2, "peers-established": 1, "peers-not-established": 1,
 "peers-admin-down": 0, "table-version": 12, "rib-entries": 9, "peers": [ … ]}
```
<!-- source: internal/component/bgp/plugins/cmd/peer/summary.go -- buildBgpOverviewResponse, speakerFigures, mergeRIBTableStats -->

`show bgp | summary` is the BGP summary, as `show bgp summary` is on other
NOSes: a speaker header above a compact table of every configured peer. The
header holds the router id, the local AS, the uptime, the table version, the RIB
entries, and the peers configured, established, down (`peers-down`) and
administratively down (`peers-admin-down`). A peer an operator shut down is not
counted as down. The compact row keeps every field it carries, more than other
NOSes show: `address`, `name`, `remote-as`, `bgp-version`, the state fields,
`up-down`, `established-at`, the message counters, the queue depths,
`accepted-prefixes`, `sent-prefixes`, the route counts `routes-received`,
`routes-accepted` and `routes-sent` (as on a `show bgp peer` row),
`administrative-down`, `flap-count`, `last-error` and `description`.
<!-- source: internal/component/bgp/plugins/cmd/peer/summary.go -- buildBgpSummaryResponse, bgpSummaryPeerFields -->

An Established session has an `established-at` UTC timestamp. Message counters
count complete frames read or accepted by the transport. The End-of-RIB UPDATE
counts once. The `messages-received` and `messages-sent` totals follow the
configured peer across reconnects. The rows of `show bgp` and `show bgp peer`
also carry the current connection's `session-messages-received` and
`session-messages-sent` totals.

`incoming-queue-updates` counts UPDATEs waiting in the peer's receive queue.
`outgoing-queue-work-items` counts entries waiting in the outbound worker's
queue and overflow buffer, including synchronization entries. Both depths cover
the whole peer.

With the BGP RIB running, the summary shows distinct accepted and sent prefixes
per peer. The table revision and destination count describe the learned
best-path records across all families. The byte totals `rib-record-bytes` and
`peer-record-bytes` cover the inline records. `peer-outgoing-buffer-bytes`
measures the backing arrays allocated for the peers' outbound buffers.
<!-- source: internal/component/bgp/plugins/cmd/peer/summary.go -- addSummarySessionFields, addPeerMemoryFigures -->
<!-- source: internal/component/bgp/reactor/reactor_api.go -- Peers, peerSnapshots, Stats -->
<!-- source: internal/component/bgp/reactor/forward_pool.go -- outboundSnapshotForKey -->
<!-- source: internal/component/bgp/plugins/rib/rib_commands.go -- RIBManager.statusWithPrefixCounts -->
<!-- source: internal/component/bgp/plugins/rib/bestprev_shard.go -- bestPrevShards.selectedTableStatus -->

`show bgp | status` is the health check. It answers `peers-configured`,
`peers-established`, `peers-down`, `peers-admin-down`, and `healthy`, which is
true when no configured peer is down for a reason other than an operator
shutdown. Each configured peer has a row with `address`, `name`, `remote-as`,
the state fields, `administrative-down`, `last-error` where it has one, and
`up-down`, the time since the session last went up or down.
<!-- source: internal/component/bgp/plugins/cmd/peer/health.go -- buildBgpStatusResponse, buildStatusPeerRow -->

`show bgp` takes no peer word. A word typed after it names one of its subjects
(`peer`, `rib`, `rpki`, `irr`, `rs` and the others) or one of its two views:
`show bgp summary` runs as `show bgp | summary`, and `show bgp edge1` is refused
as unknown. It takes no `| limit` key: narrow the peers with `show bgp peer`.
Put `network instance <name>` directly after `show` to inspect BGP in one named
[network instance](../network-instances/index.md#bgp-in-a-network-instance)
(`show network instance red bgp`, `show network instance red bgp peer`,
`show network instance red rib bgp`).
<!-- source: internal/component/bgp/plugins/cmd/peer/yang/ze-peer-cmd.yang -- container show bgp -->
<!-- source: internal/component/bgp/plugins/cmd/peer/summary.go -- handleBgpOverview -->
<!-- source: internal/component/bgp/plugins/cmd/peer/instance.go -- effectiveInstance -->

### show bgp peer

`name` matches the configured peer name exactly, including case.
These two commands select the same peer in the homepage lab.

```
ze cli -c "show bgp peer | limit name Ze2"
ze cli -c "show bgp peer Ze2"
```
<!-- source: internal/component/bgp/plugins/cmd/peer/peer.go -- registerBgpPeerPipes, peerLimitSelectors -->
<!-- source: internal/component/bgp/plugins/cmd/peer/session_facts.go -- peerMatchesSelector, appliedPeerMatchesSelector -->

A name such as `as65001` is literal. Use `asn` for the remote AS and
`ip` for the remote address. Omit the filter to list all peers.

```
ze show bgp peer
ze cli -c "show bgp peer | limit name as65001"
ze cli -c "show bgp peer | limit asn 65001"
ze cli -c "show bgp peer | limit ip 127.0.0.2"
ze cli -c "show bgp peer | limit ip 2001:db8::1 | session-facts"
ze cli -c "show bgp peer | limit family ipv4/unicast"
ze cli -c "show bgp peer | select name state routes-received routes-accepted"
ze cli -c "show bgp peer | where state != established"
```
<!-- source: internal/component/bgp/plugins/cmd/peer/peer.go -- registerBgpPeerPipes -->

`show bgp peer` answers the peer rows themselves: a list with no wrapper and no
totals, so every row operator acts on the rows. It has one row for every
configured peer. A configured peer with no running session is a row in state
`idle`, with the reason it is not running.

```json
[{"address": "192.0.2.1", "name": "edge1", "state": "established",
  "routes-received": 125, "routes-accepted": 120, "routes-sent": 40, … }]
```
<!-- source: internal/component/bgp/plugins/cmd/peer/summary.go -- handleBgpPeers, buildPeerRows -->

Each peer row names the peer with four keys before its session state and
counters:

| Key | Holds |
|-----|-------|
| `address` | The peer's address |
| `name` | The peer's name, the key of its `peer` entry in the configuration |
| `description` | The text of the peer's `description` leaf, written on the peer or inherited from its group. Empty when the configuration states none: Ze derives no description |
| `group` | The name of the group the peer belongs to. Empty for a peer outside any group |

A changed `description` reaches the row on the next configuration reload, and
the session stays up.

Until 2026-11 `description` held the group name and the row had no `group`
key. A script that read the group from `description` reads `group` now.
<!-- source: internal/component/bgp/plugins/cmd/peer/summary.go -- handleBgpPeers -->
<!-- source: internal/component/bgp/reactor/config.go -- parsePeerSettings -->
<!-- source: internal/component/bgp/reactor/peer_settings_apply.go -- hotSwappableSettings -->

A row always carries the peer's detail: its configuration, state, counters,
timers, `capabilities`, `statistics`, the `prefix-updated` date, and the
`doctor-bgp-prefix-stale` warning. `routes-received` counts the routes the
peer holds at Ze before the import policy: each route its current session
announced and did not withdraw, counted once, accepted or denied by the policy.
The BGP engine's peer session counts it, so it is there whether or not the RIB
runs, and a peer with no session has none. With `| limit family` it counts
that family alone. With the BGP RIB running, `routes-accepted` counts the
routes the peer sent that the import policy accepted (the Adj-RIB-In), and
`routes-sent` counts the routes Ze sent the peer; without the RIB the row has
neither, never a 0. `routes-received` minus `routes-accepted` is the routes the
import policy denied, except while the RIB keeps a restarting peer's stale
routes (Graceful Restart), which count only in `routes-accepted`.
<!-- source: internal/component/bgp/plugins/cmd/peer/peer.go -- addPeerDetailFields -->
<!-- source: internal/component/bgp/plugins/cmd/peer/summary.go -- addSessionRoutesReceived, mergeRibRouteCounts -->

The `asn` key accepts decimal and dotted AS numbers (without an `as` prefix).
For example, `65546` and `1.10` select the same peers. A peer whose remote AS
is unknown matches no AS number.
<!-- source: internal/component/bgp/plugins/cmd/peer/peer.go -- registerBgpPeerPipes, peerLimitSelectors -->
<!-- source: internal/core/bgp/asn/asn.go -- Parse -->
<!-- source: internal/component/bgp/plugins/cmd/peer/session_facts.go -- peerMatchesSelector, appliedPeerMatchesSelector -->

`| limit ip` matches the remote `address` field. Sessions on different
ports at the same address all match; `host:port` is refused so a port never
silently widens the selection. Use an IPv4 or IPv6 address, a
comma-separated list of addresses, an IPv4 pattern such as `192.0.2.*`
or `*` for all peers. In an IPv4 pattern, each `*` replaces a whole octet.
<!-- source: internal/core/selector/selector.go -- ParsePeerIP, validIPv4Glob -->
<!-- source: internal/component/bgp/plugins/cmd/peer/session_facts.go -- selectSessionFactPeers, selectAppliedStaticPeers -->

Prefix a name, address or IPv4 pattern with `!` to exclude it.
For example, `| limit name !as65001` excludes the peer named `as65001`.
Use `| limit ip !192.0.2.*` to exclude all peers at those addresses.
<!-- source: internal/core/selector/selector.go -- ParsePeerName, ParsePeerIP, parse -->
<!-- source: internal/component/bgp/plugins/cmd/peer/peer.go -- peerLimitSelectors -->

A row must match every limit. For example,
`show bgp peer | limit asn 65001 | limit family ipv4/unicast`
shows only peers in remote AS 65001 configured for IPv4 unicast.
<!-- source: internal/component/bgp/plugins/cmd/peer/session_facts.go -- filterSessionFactPeers, filterAppliedStaticPeers -->

`| limit family <afi/safi>` narrows the rows to the peers configured for a
registered address family, including those that are down, and each row then
carries `family-negotiated`, which says whether the session negotiated it. When
no peer is configured for the family, the list is empty. `| limit family`
takes registered names only, so `show bgp peer | limit family ipv4` is refused
with `unknown address family ipv4` and the fix
`show bgp peer | limit family ipv4/unicast`. A word that names an AFI, or an AFI
and a SAFI joined by `-` or `_`, is still refused, and its fix names the
family it means: `show bgp peer | limit family ipv6` and
`show bgp peer | limit family ipv6-unicast` are both fixed with
`show bgp peer | limit family ipv6/unicast`.
<!-- source: internal/component/bgp/plugins/cmd/peer/summary.go -- parseLimitFamilies, filterPeersByFamilies -->

`show bgp peer` has two views and two short names. `| history` answers the FSM
transitions and `| session-facts` the session facts of the selected peers, and
each works them out for those peers only. `| capabilities` is short for
`| select name address state capabilities`, and `| statistics` for
`| select name address remote-as state up-down statistics`. The generic
`| summary` and `| status`, which work on any answer, still answer over the
rows, with no speaker header: the BGP summary and health check are
`show bgp | summary` and `show bgp | status`.
<!-- source: internal/component/bgp/plugins/cmd/peer/peer.go -- registerBgpPeerPipes -->

An address selects the `ip` key, so `show bgp peer 127.0.0.2` runs as
`show bgp peer | limit ip 127.0.0.2`.
A view takes precedence over a peer of the same name. For example,
`show bgp peer history` shows the transition history.
To see the peer named `history`, use
`show bgp peer | limit name history`.
<!-- source: internal/component/bgp/plugins/cmd/peer/peer.go -- registerBgpPeerPipes -->
<!-- source: internal/component/bgp/plugins/cmd/peer/session_facts.go -- selectSessionFactPeers, peerMatchesSelector, appliedPeerMatchesSelector -->

A peer selector that selects no peer you may see is refused on every view,
never answered with no rows: `show bgp peer ghost` reports `no BGP peer matches
"ghost"`, lists the peers you may see (at most 16, then how many more), and
its fix selects the first of them by name or, for an unnamed peer, by IP.
`| limit ip *`, an exclusion such as `| limit name !edge1`,
two selectors that each select a peer but none in
common, and a known peer narrowed by a family it lacks still answer, with no
rows when nothing is left.
<!-- source: internal/component/bgp/plugins/cmd/peer/selector_refusal.go -- unmatchedPeerSelector, unmatchedSelectorResponse -->
<!-- source: internal/component/bgp/plugins/cmd/peer/peer.go -- init -->
<!-- source: internal/component/sysrib/register_route_value_kinds.go -- checkAddressFamily, nearestAddressFamily -->
<!-- source: internal/component/bgp/plugin/register_limit_value_kinds.go -- checkPeerName, checkPeerIP, checkASNumber -->

`show bgp` and `show bgp peer` declare their columns and pipes, and the other `show bgp`
subjects (`show rib bgp`, `show bgp rpki` and the rest) declare their own
metadata. A branch with its own declaration takes precedence.
<!-- source: internal/component/command/column_order.go -- RegisterChildBoundary, lookupPath -->
<!-- source: internal/component/bgp/plugins/cmd/peer/peer.go -- init, registerColumns -->

`ze help command "<path>" '|' json` shows a command's declared metadata.
<!-- source: internal/component/command/column_order.go -- declarationRegistry.declare -->
<!-- source: internal/component/bgp/plugins/cmd/peer/peer.go -- registerColumns, registerShapes -->

`show bgp rpki` declares a `summary` override of its own, so
`show bgp rpki | summary` answers the RPKI counters.

The bare command answers the seven validation counters and one row for each
cache server as siblings. When `| summary` is requested, the handler skips
serializing `cache-servers` and returns the seven counters directly. The RPKI
plugin declares the override on its `registry.Registration` (`pipeDecls`),
which every reader that links the composition root sees, so
`ze help command '|' json` and `./le cli list` both list `summary` on the
command. Each row carries the command's summary and explanation, and the full
RPKI command list is in `docs/guide/rpki.md`.
<!-- source: internal/component/bgp/plugins/rpki/rpki.go -- pipeDecls, handleCommandWithPipes, summaryCommand -->
<!-- source: internal/component/bgp/plugins/rpki/rpki_command.go -- showRPKICommand, overviewCommand -->
<!-- source: internal/plugins/help/help_command.go -- appendPluginCommands -->
<!-- source: internal/le/cli/list/commandlist.go -- Collect -->
<!-- source: internal/le/cli/list/report.go -- joinAliases -->
<!-- source: internal/plugins/help/help_command.go -- collectCommands, pipeOperationsFor -->

`show bgp summary` runs as the view, so it answers what `show bgp | summary`
answers, the spelling this reference uses. An authorization entry for this view
keys on `show bgp`.

<!-- source: internal/component/bgp/plugins/cmd/peer/yang/ze-peer-cmd.yang -- module ze-peer-cmd; internal/component/bgp/plugins/cmd/peer/summary.go -- handleBgpOverview -->
<!-- source: internal/component/bgp/plugins/cmd/peer/peer.go -- registerColumns -->
<!-- source: internal/component/command/column_order.go -- ColumnsForCommand, commandMatchesPrefix -->

### ping / traceroute

`show ping` and `show traceroute` use Ze's internal ICMP engine and work without
the daemon running (registered as local handlers). `monitor ping` and `monitor
traceroute` also work offline, streaming results until Ctrl-C. Through the
daemon, `ze cli -c` and SSH stream them the same way from the router, and MCP,
REST, gRPC and the web admin console get one sample: the rows of a bounded ping
run, or one traceroute probe round.

All four commands send from the default [network instance](../network-instances/index.md) and
have no setting to choose another. For the instance `red`, use
`show network instance red route lookup <ip>` to see the route, and test from a host on
its network.

```
ze show ping 8.8.8.8                          # 5 probes, 5s timeout
ze show ping 8.8.8.8 count 10 timeout 3s      # count 1-100, timeout 1s-30s
ze show ping 8.8.8.8 size 1400                # ICMP payload bytes (1-65507)
ze show ping 8.8.8.8 size 1400 do-not-fragment honor-cache   # DF bit set, kernel path-MTU cache honored
ze show ping 8.8.8.8 size 1400 do-not-fragment bypass-cache  # DF bit set, cached path MTU ignored
ze monitor ping 8.8.8.8 interval 500ms        # stream until Ctrl-C (100ms-30s)
ze monitor ping 8.8.8.8 count 5               # stop after 5 probes
ze monitor ping 8.8.8.8 size 1400 count 20    # 20 probes carrying a 1400-byte payload
```

`size` is the ICMP **payload** length, not the total packet: `size 1400` sends
1400 bytes of payload plus the 8-byte ICMP and 20-byte IPv4 headers. This differs
from `ping(8)`, whose familiar "64 bytes" counts the whole ICMP message (56
payload + 8 header). Omit `size` and the engine sends its small default payload.
The 65507 ceiling is what still fits a 65535-byte IP datagram after both headers.

Both commands take `count` (1-100) and `size` (1-65507). They mean the same thing
in each: `show ping` runs a bounded batch and prints a summary, while `monitor
ping` streams live statistics. Omitting `count` on `monitor ping` streams until
Ctrl-C, which is the difference between them; `monitor ping` additionally takes
`interval` (100ms-30s). The two accept identical arguments whether or not a
daemon is running.

`do-not-fragment` sets the Don't Fragment bit on every probe, on `show ping`,
`resolve ping`, `show traceroute` and `resolve traceroute`, and it takes one
of two values. `do-not-fragment honor-cache` honors the kernel's cached path
MTU: a probe larger than the cached value is refused at send time.
`do-not-fragment bypass-cache` ignores the cached value, so the probe is put
on the wire at its full size and the path answers for itself. The keyword
without a value is refused, as every keyword of an operational command is.
Absent, the DF bit is clear and the kernel fragments a probe larger than the
path, as before. `monitor ping` does not take the keyword. Linux only:
elsewhere the keyword is refused as unsupported and a probe without it still
runs.

A probe the path refused for its size is a reply row with `status`
`too-big`, `next-hop-mtu-reported` (bool) and, when true, `next-hop-mtu`
(int, the octets the router reported). A probe the kernel refused against
its cached path MTU, which `honor-cache` asks for, has `status`
`too-big-cached` with the cache's estimate, never reached the wire, and is
left out of `sent`. When any probe was refused, the summary carries the same
two keys with the smallest value reported. A refusal with no usable value
(RFC 1191's zero from an old router, or an IPv6 value below 1280) says
`next-hop-mtu-reported: false` and carries no `next-hop-mtu` key. Every run
with the keyword also carries `path-mtu` (int, octets) on the summary: the
estimate the kernel holds for the destination once the probes have run. The
key is absent when the kernel holds no estimate.

Ping runs on a raw ICMP socket when the daemon holds CAP_NET_RAW, and
otherwise on Linux's unprivileged ICMP socket when the daemon's group is
inside `net.ipv4.ping_group_range`; `do-not-fragment` and the reported MTU
work on both. Traceroute needs the raw socket and refuses to run without it.
`ze doctor` reports the state before the first probe: `doctor-icmp-probe`
when neither socket opens, naming which of the two fixes applies, and
`doctor-icmp-probe-unprivileged` when ping runs on the fallback.

<!-- source: internal/component/ping/cmd/register.go -- showPingLocal -->
<!-- source: internal/component/ping/cmd/ping.go -- parsePingArgs -->
<!-- source: internal/component/ping/yang/ze-ping-cmd.yang -- show/ping size leaf -->
<!-- source: internal/component/traceroute/cmd/register.go -- showTracerouteLocal -->

### show crashes

```
ze show crashes                      # List crash reports with size, kind and readiness
ze show crashes '|' latest           # Display the most recent crash report
ze show crashes '|' limit name <file>  # Display a specific crash report
ze show crashes '|' json             # The listing as JSON
```

`show crashes` is served by the daemon when reachable; when no daemon is running
it falls back to reading the crash files in-process. That fallback matters most
here: you inspect a crash precisely when the daemon has died, so the command must
work with no daemon. Both routes give the same answer and run the same pipes over
it, so the output renders in your default format (text, unless `ze.cli.format`
names another) whether the daemon is up or not; add `| json` or `| yaml` for
machine-readable output. A selection that names no stored report answers
`no crash report found`, and offline it exits 1.

Each row carries a `kind`. `panic` is a Go panic this daemon caught and wrote
itself. `kernel` is a kernel fault, which leaves no process behind to write a
report: the kernel writes its own record into a reserved memory region, and Ze
reads it on the next boot. Both kinds live in one directory, share the
`ze.crash.keep` retention count, and are listed by this one command.

Crash reports contain the panic stack trace or the kernel backtrace, ring buffer
context (last 64 log entries), version, build date, and uptime. Crash files
are stored in the autodetected crash directory (see `ze.crash.dir` env var).

The listing also carries a `readiness` block, which answers **configured** and
**armed** separately:

| Field | Meaning |
|-------|---------|
| `configured` | `system crash-dump enabled` is set in the running config |
| `armed` | the RUNNING kernel booted with the reservation, and its record store is readable |
| `reason` | what to do next when the two disagree |
| `region`, `reserve-megabytes` | the reservation the running kernel carries |
| `directory-writable` | a crash directory was resolved and is writable |
| `pstore-available` | kernel crash records can be read back |
| `memory-image` | the same two states for the full-memory-image option, with `shortfall-bytes` when the target lacks room |

The two fields come from different places on purpose. A reservation is a kernel
boot argument, so a commit looks like it took effect and changes nothing until
the box reboots into an image built with `image.crash-dump`. Reporting one field
would hide exactly that gap. See `docs/guide/appliance.md` for the reservation
and `docs/guide/configuration.md` for the config leaves.
<!-- source: internal/plugins/crashes/readiness.go -- Readiness, the one answer every surface reads -->
<!-- source: internal/core/crashlog/kernel.go -- CrashReadiness, configured versus armed -->
<!-- source: internal/core/crashlog/list.go -- CrashKind, CrashListFields -->

Three `ze doctor` checks report the same facts with stable diagnostic codes:
`doctor-crash-capture-unarmed`, `doctor-crash-capture-pstore` and
`doctor-crash-directory-unwritable`.
<!-- source: internal/plugins/crashes/doctor.go -- the three checks -->
<!-- source: internal/plugins/crashes/register.go -- their registration -->

<!-- source: internal/plugins/crashes/cmd/register.go -- online show crashes RPC -->
<!-- source: internal/plugins/crashes/register.go -- offline fallback (command.MustRegisterOfflineDataFallback) -->

<!-- source: internal/plugins/crashes/cmd/show.go -- show crashes command -->
<!-- source: internal/plugins/crashes/crashes.go -- ShowAnswer, the answer of both routes -->

### clear interface counters

```
ze clear interface counters all            # Reset counters on every managed interface
ze clear interface name <name> counters    # Reset counters on one interface
```

Every interface is reset only when `all` is typed. The bare
`ze clear interface counters` is refused and names the `all` form, so a
prefix typed by mistake never resets every counter. One interface is
selected with the `name` keyword before its value (`clear interface name
<name> counters`), because action commands keep their mandatory selector
before the pipe. A trailing token after either form is refused with the usage
line rather than silently defaulting to "all".

The `clear` verb resets runtime/operational state without touching
configuration. Backends that expose a real counter-reset syscall
(VPP's `sw_interface_clear_stats`, once wired) zero the kernel
counters directly. Linux netlink API has no generic counter-reset, so ze
falls back to a per-interface baseline: the current raw counter
values are captured, and every subsequent `show interface [counters]`
read subtracts the baseline before returning so the operator sees
"since last clear" deltas.

Wrap detection: if a subsequent read observes a raw counter lower than
its baseline (interface bounce, driver reload, delete+recreate), ze
treats it as a kernel-level reset, drops the baseline, and returns
the raw value. Subsequent reads resume from the kernel's new zero
without underflow.

<!-- source: internal/component/iface/cmd/clear.go -- handleClearInterfaceCounters -->
<!-- source: internal/component/iface/counters.go -- baselineStore, applyBaseline (wrap rebases) -->
<!-- source: internal/component/iface/dispatch.go -- ResetCounters, GetStats/ListInterfaces/GetInterface apply baseline -->
<!-- source: internal/component/iface/cli/main.go -- Run; internal/component/iface/cli/show.go -- cmdShow -->

### delete interface

```
ze delete interface name <name>                      # delete the interface
ze delete interface name <name> unit <vid>           # delete the VLAN device <name>.<vid>
ze delete interface name <name> address <prefix>     # remove one address
```

These commands act on the live interface and do not edit the configuration.
`unit` takes a VLAN ID of 1 to 4094 and keeps the parent. `address` takes the
CIDR form the address was added with, such as `192.0.2.1/24`, and keeps the other
addresses. The `create interface` forms are in
[Interfaces](../../features/interfaces/index.md#compound-commands-auto-ensure-parent).
<!-- source: internal/component/iface/cmd/manage.go -- handleDelete, handleUnitDel, handleAddrDel -->
<!-- source: internal/component/iface/yang/ze-iface-cmd.yang -- delete interface name -->

### ze exabgp

ExaBGP compatibility tools.

```
ze exabgp plugin <cmd> [args]    # Run ExaBGP plugin with ze
ze exabgp migrate <file>         # Convert ExaBGP config to ze
ze exabgp migrate --env <file>   # Convert ExaBGP env file to ze config
```

**migrate flags:**

The same byte converters are registered as `show exabgp migration config
content <base64> [name <filename>] [dry-run]` and `show exabgp migration
environment content <base64> [name <filename>] [dry-run]`. Browser file/paste
controls discover both registrations. Names are diagnostic labels, never
daemon filenames. Config dry-run returns diagnostics without converted text;
environment dry-run preserves the local warning and still returns converted
text. Neither command stages or applies the result.
<!-- source: internal/plugins/exabgp/register_migration.go -- init -->
<!-- source: internal/plugins/exabgp/migration_bytes.go -- migrationConfigBytes, migrationEnvironmentBytes -->

| Flag | Purpose |
|------|---------|
| `--dry-run` | Show what would be done without output |
| `--env <file>` | Migrate ExaBGP INI environment file |

**plugin flags:**

| Flag | Purpose |
|------|---------|
| `--family <family>` | Address family (repeatable) |
| `--route-refresh` | Enable route-refresh |
| `--add-path <mode>` | ADD-PATH mode: receive, send, both |

When launched by ze's process manager (as an external plugin), the bridge detects
`ZE_PLUGIN_HUB_TOKEN` and automatically uses TLS connect-back with the SDK.
In standalone mode (no env var), it uses stdin/stdout with inline MuxConn framing.

<!-- source: internal/plugins/exabgp/main.go -- Run, cmdPlugin, cmdMigrate -->
<!-- source: internal/plugins/exabgp/main_sdk.go -- runSDKMode TLS connect-back -->

### ze schema

Schema discovery.

```
ze schema list                   # List registered schemas
ze schema show <module>          # Show YANG module content
ze schema handlers               # List handler-to-module mapping
ze schema methods [module]       # List RPCs from YANG
ze schema events [module]        # List notifications
ze schema protocol               # Show protocol version
```

No subcommand takes a rendering flag. Each answer is registered, so the pipe
layer renders it, and `| json`, `| yaml` and `| table` are three renderings of
one payload:

```
ze cli -c "show schema list | json"
ze cli -c "show schema methods | match peer"
```
<!-- source: internal/component/config/yang/cli/main.go -- Run -->

`ze schema show <module>` is a local command only. A running Ze serves the other
five as `show schema list`, `show schema handlers`, `show schema methods`,
`show schema events` and `show schema protocol`, and has no `show schema show`.
<!-- source: internal/plugins/config-schema/yang/ze-schema-cli-cmd.yang -- show schema -->

`ze schema` starts no program. A `--plugin` that names an external program
adds nothing to the answer: the command answers from the modules compiled into
`ze`, exits 0, and writes a warning on stderr that the plugin's schema is not
available with no running Ze. The running Ze holds the module that plugin
declared when it started. Open a session with `ze cli` and type
`show schema list` to see the module listed, or `show yang tree config` to see
its nodes. An empty `--plugin` value is refused with exit 1.
<!-- source: internal/component/config/schema/cli/main.go -- externalNotShown, emptyPluginSpecRefusal, buildSchemaRegistry -->

### ze yang

YANG analysis.

```
ze yang completion               # Detect prefix collisions
ze yang tree                     # Print unified tree
ze yang doc [command]            # Command documentation
```

| Flag | Purpose |
|------|---------|
| `--commands` | Show command tree (tree) |
| `--config` | Show config tree (tree) |
| `--min-prefix <N>` | Minimum prefix length (completion, default: 1) |
| `--list` | List commands (doc) |

Each flag has a keyword, the form a remote surface takes, where the daemon
refuses a flag: `show yang tree commands`, `show yang tree config`,
`show yang completion min-prefix <N>` (1 to 10), `show yang doc list` and
`show yang doc command <words>`. Giving a keyword and its flag together is
refused. The tree and the collision report are registered answers, so the pipe
layer renders them: `ze cli -c "show yang tree config | json"`.
<!-- source: internal/component/config/yang/cli/main.go -- Run -->

### ze appliance init

Create a named appliance: its config, its secrets and its TLS certificate.

```sh
./bin/ze-host appliance init lab
./bin/ze-host appliance init --model <model> lab
./bin/ze-host appliance init --config input.json --managed lab
./bin/ze-host appliance init --batch manifest.json
```

| Option | Purpose |
|--------|---------|
| `--model <model>` | Hardware model of the box, written as `image.model`. The architecture comes from the model, and the installer kernel profile is read from the model file. `./bin/ze-host appliance model list` prints the names |
| `--config <file>` | Read the config from a JSON file, and ask nothing about it |
| `--managed` | Turn managed (fleet) mode on. Beside `--config`, the option wins over the file, `--managed=false` too |
| `--cert <file>`, `--key <file>` | Use a certificate and key from another CA |
| `--batch <manifest>` | Create every appliance of a JSON manifest. Any other option, or a name, is refused, because a manifest entry has no field for it |

With `--config`, a value the file states is kept. `--model` fills `image.model`,
and the model fills `image.arch`, only where the file leaves the field out.
The name comes last. `init` refuses anything after it, because an option there
would be ignored.

`init` refuses a file that names another model than `--model`, and an
architecture that is not the model's.

`init`, `build`, `iso` and `kernel` read the model file when the appliance names
a model, so run them from the top of the Ze source tree. Elsewhere, the refusal
ends with the same command, with absolute paths, to run there. With no model, or
with `generic`, no command reads the model directory.
<!-- source: internal/appliance/cmd_init.go -- runInit, initModel, checkBatchAlone, checkInitWords -->
<!-- source: internal/appliance/config.go -- checkArchAgainstModel, modelRefusal -->

### ze appliance kernel

The build-host binary builds or resolves Ze's installer or runtime kernel.
Builds run only on a host of the target architecture.

```sh
./bin/ze-host appliance kernel --target runtime --arch amd64 --builder docker --jobs 4
```

`--jobs <count>` limits parallel kernel compilation to a positive integer.
Omitting it keeps the builder's CPU-count default. Zero, negative and malformed
values are refused before building. This scheduling option does not change the
kernel cache key or the existing two-hour build limit; a warm cache still skips
compilation. See [the appliance guide](../appliance/index.md) for the build-host setup.
<!-- source: internal/appliance/cmd_kernel.go -- runKernel, defaultKernelBuild -->

### ze appliance key

Manage per-appliance image signing keys on the build host. A signing key is
`ecdsa-sha2-nistp384` or `ssh-mldsa-87`; every other key type is refused.

```sh
./bin/ze-host appliance key show <name>
./bin/ze-host appliance key generate <name>
./bin/ze-host appliance key generate --rotate <name>
./bin/ze-host appliance key generate --agent-key "ecdsa-sha2-nistp384 AAAA..." <name>
```

| Action / Flag | Purpose |
|---------------|---------|
| `generate <name>` | Generate a new local ECDSA P-384 key pair (`secrets/image-signing.key` and `secrets/image-signing.pub`) |
| `--rotate` | Keep existing trusted public keys in `secrets/image-signing.pub` and append the new key |
| `--agent-key <pubkey>` | Trust an `ecdsa-sha2-nistp384` or `ssh-mldsa-87` public key held in an SSH agent (`SSH_AUTH_SOCK`) without storing a local private key |
| `show <name>` | Print each trusted public key line and its `SHA256:` fingerprint |
<!-- source: internal/appliance/cmd_key.go -- runKey, runKeyGenerate, runKeyShow -->

### ze appliance sign

Create signed statements (OpenSSH SSHSIG) for standalone Ze daemon binaries or
appliance disk images.

```sh
./bin/ze-host appliance sign binary <path> version <v> [os <os>] [arch <arch>] [flavor <flavor>] [minimum-version <mv>] [key <keyfile>] [agent <pubkey-or-fingerprint>]
./bin/ze-host appliance sign image <name> <image-path> [version <v>]
```

| Target / Keyword | Purpose |
|------------------|---------|
| `binary <path>` | Hash `<path>` and write `<path>.statement` and `<path>.statement.sig` (namespace `ze-update@ze-software.net`) |
| `version <v>` | Release version bound into the statement (required for `binary`, optional override for `image`) |
| `os <os>`, `arch <arch>`, `flavor <flavor>` | Target OS (default host), arch (default host), and build flavor (`distro` default, or `appliance`) |
| `minimum-version <mv>` | Signed minimum running release required before upgrading |
| `key <keyfile>` | Sign using an unencrypted ECDSA P-384 or ML-DSA-87 private key file (PKCS#8, SEC1 EC or OpenSSH format; mutually exclusive with `agent`) |
| `agent <selector>` | Sign through `SSH_AUTH_SOCK` using an `ecdsa-sha2-nistp384` or `ssh-mldsa-87` public key line, `SHA256:...` fingerprint, or `auto` |
| `image <name> <image-path>` | Sign or re-sign `<image-path>` for appliance `<name>`, writing `.statement`, `.statement.sig`, and `.spdx.json` if absent |
<!-- source: internal/appliance/cmd_sign.go -- runSign, runSignBinary, runSignImage -->

### ze appliance model

List the hardware models the appliance builder knows, or show one. A hardware
model is a file that states the facts of one box, such as its architecture and
its serial console. `appliance init --model` creates an appliance for one. Run the
command from the top of the Ze source tree, because it reads the files of
`deploy/appliance/models/` there.

```sh
./bin/ze-host appliance model list
./bin/ze-host appliance model show <name>
```

| Action | Purpose |
|--------|---------|
| `list` | Print the name, the architecture and the description of each model. The first row is `generic`, the name of having no model. It serves both architectures, so its architecture is `any` |
| `show <name>` | Print every fact the model states, one on each line. A model that states no console shows `default`: the box keeps the consoles of an appliance with no model |

With one model file, `basalt-9.model`, `list` prints:

```
NAME      ARCH   DESCRIPTION
generic   any    No hardware model: the builder's defaults
basalt-9  amd64  Rack box with four network ports
```

A model file that breaks the format is reported on stderr with the file, the key
and the form the key accepts. The other models stay usable. `ze-host doctor`
reports the same file as `doctor-appliance-model`.

`show` compares the drivers the model states with what the fragments of the
runtime kernel request. It prints one warning on stderr for each driver that they
do not request in the form it needs: built in (`=y`) for a `boot-critical`
driver, a module (`=m`) for a `nic` driver. The last line of the warning is the
change to make and the fragment file to make it in. When the fragments cannot be
read, such as outside the Ze source tree, one warning says that the drivers were
not checked. `ze-host doctor` gives the same warnings for every model.
<!-- source: internal/appliance/modeldrivers.go -- driverGaps, driversNotChecked -->

| Exit code | `list` | `show <name>` |
|-----------|--------|---------------|
| 0 | Every file was read, or there is no model directory. Without the directory, only `generic` is listed, and stderr names the directory | The model was printed, even when another model's file is malformed, or a warning about its drivers was printed |
| 1 | A model file is malformed, so the list is not complete, or the directory cannot be read | The model's own file is malformed, no model has that name, or the directory is absent or cannot be read. `show generic` reads no directory, so it always works |

To add a model, write one file. The format is in
`deploy/appliance/models/README.md`.
<!-- source: internal/appliance/cmd_model.go -- runModel, runModelList, runModelShow -->
<!-- source: internal/appliance/modelreg.go -- scanModels -->

### ze init

Initialize `database/` in `ze.config.dir`, or the default config directory.
The populated tree becomes visible only after credentials and initial config
are durable. An existing tree or blob refuses initialization.

```
ze init                          # Interactive setup
ze init --automatic              # Noninteractive package bootstrap (loopback-only)
ze init --confirm                # Ask before writing each discovered interface
ze init --managed                # Fleet mode
ze init --managed --hub-ca hub-root.pem   # Fleet mode, with the hub's root
ze init --managed --system-name-server "192.0.2.53 source-address auto"  # Fleet mode when hub is a hostname
ze init --force --yes             # Replace an unowned store with a backup
ze init --from database.zefs      # Import a local blob into the live store
ze init --from https://provision.example.net/install/database.zefs --sha256 <hex>
ze init --from tftp://192.0.2.1/install/database.zefs --sha256 <hex>
```

Input fields are username, password, host, port, and instance name. With
`--managed` two more follow: the hub address as `host:port`, and this client's
secret on the hub. Both may be empty ([Fleet configuration](../fleet-config/index.md)).
The default host is `127.0.0.1`, the port is `2222`, and the name is the hostname.
Normal initialization discovers interfaces and stores their initial config, every
discovered interface included. With `--confirm`, one more answer follows per
discovered interface the config can hold, in `ze interface scan` order: `yes` or
`y` writes it, and `no` or `n` leaves it out. An empty line or any other answer is
not accepted: a notice on stderr names the accepted answers and the same interface
is asked again, from the next line. Input that ends early is refused before a store
is written.

| Flag | Purpose |
|------|---------|
| `--automatic` | Noninteractive package bootstrap: generates a 32-byte CSPRNG password for `admin` (stored hashed only, never written in plaintext), validates a loopback-only `127.0.0.1:2222` configuration through `config.ReadConfig`, and atomically populates `/etc/ze/database` (`0700`/`0600`). On re-run, validates existing safe state byte-identically without mutating it. Refused with `--confirm`, `--managed`, `--hub-ca`, `--hub-trust-first-use`, `--force`, `--yes`, `--from`, `--sha256`, `--seed`, `--web-cert`, or `--web-cert-name`, and refuses symlinks or corrupt state without mutation |
| `--managed` | Enable managed configuration |
| `--hub-ca <file>` | With `--managed`: the hub's root, one PEM certificate of a certificate authority. The client checks its hub against it |
| `--hub-trust-first-use` | With `--managed`: keep the certificate authority the hub presents on the first connection. Cannot be given with `--hub-ca` |
| `--system-name-server <servers>` | With `--managed`: DNS server(s) stored beside the hub address (`meta/managed/hub/dns-server`) for the first start only when the hub is written as a hostname (for example `"192.0.2.53 source-address auto"`). Required when the hub is a hostname and `ze.system.name-server` / `ZE_SYSTEM_NAME_SERVER` is not set; refused if a server is given as a hostname |
| `--force` | Preserve the old store as `.replaced-<stamp>` before replacement |
| `--yes` | Skip the replacement confirmation |
| `--web-cert <address>` | Generate a web TLS certificate |
| `--web-cert-name <name>` | Add a DNS name to that certificate |
| `--seed` | Build a `database.zefs` appliance seed without host interface discovery |
| `--confirm` | Ask about each discovered interface, showing its kind, name, MAC address, the bridge or bond it is a member of and its alias, and write only the ones answered yes. Only `yes`, `y`, `no` or `n` answers, and anything else is asked again. Refused with `--seed`, `--managed` and `--from`, which write no discovered interface |
| `--from <source>` | Import a blob from a local path or an `http`, `https` or `tftp` URL into the live store; reads no credentials; refuses `--seed`; with `--force --yes` replaces an existing store. A local blob is retired as `.replaced-<stamp>`. A URL is fetched into a `database.fetch-*` folder beside the store, and that folder is removed after the import |
| `--sha256 <hex>` | Refuse the `--from` source unless its bytes have this SHA-256, 64 hex digits; the check runs before a key is written |

`--web-cert` and `--web-cert-name` consume text values in shell completion.
After the value, completion offers the other `init` flags. Both separate values
and `--web-cert=<address>` forms retain that flag inventory.
<!-- source: internal/plugins/init/register.go -- init -->
<!-- source: internal/plugins/completion/flags.go -- flagContext, writeFlags -->

Every `--from` source is checked whole (`zefs.Check`) before a key is written.
A digest mismatch, a body that is not a blob, or a corrupt entry imports
nothing, and the error names the reason or the key. Any other scheme is refused
with the supported list. A redirect is followed only within the scheme and host
of the URL. A `tftp://host[:port]/file` URL is read in octet mode (`;mode=octet`
is accepted, `;mode=netascii` is refused) from port 69 unless another port is
given. TFTP authenticates nothing, so give `--sha256` with a TFTP source. When an import stops after it recorded its intent, the fetched copy
stays and the error names it, because the recovery command
`ze init --from <copy>` reads it.

Replacement refuses a live store owner, regardless of the selected SSH target.
Run maintenance as the store owner, including when you have root access.
<!-- source: internal/plugins/init/main.go -- Run, runInit, runImport, runFetchImport, defaultHost, defaultPort -->
<!-- source: internal/plugins/init/automatic.go -- runAutomatic, validateExistingAutomaticDir -->
<!-- source: internal/core/fetch/scheme.go -- Resolve, Schemes -->
<!-- source: internal/component/iface/discover.go -- DiscoverInterfaces -->
<!-- source: internal/component/iface/emit.go -- EmitConfig -->

### ze install

Set up a Ze that a release archive placed, its systemd service, or provision
remote devices. No form of this command copies a program: extract an archive
first ([installation](../ze-install/index.md#quick-start)).

```
ze install local                     # create the config directory of an extracted Ze
ze install local --prefix /usr/local # non-interactive prefix selection
ze install local --dry-run           # preview what would be done
sudo ze install systemd              # write and enable ze.service
sudo ze install systemd --start      # install, enable, and start
ze install systemd --dry-run         # print the unit file, no writes
# eth0 is the Linux name of the card on the provisioning host
sudo ./bin/ze-host install remote --interface eth0 --network 10.0.0.0/24 \
  --image /path/to/gokrazy.img \
  --ipxe-dir ./ipxe-boot \
  --ssh-username admin --ssh-password-stdin
```
<!-- source: internal/plugins/provision/main.go -- parseFlags, Run -->

#### ze install local

| Flag | Purpose |
|------|---------|
| `--prefix` | Installation prefix (default: interactive selection) |
| `--dry-run` | Print what would be done without making changes |

The command refuses, and changes nothing, when the prefix holds no launcher
(`<prefix>/bin/ze`) or no version (`<prefix>/lib/ze/<release>/ze`). The message
names what is missing and the `tar` command that places it. Bare `ze install`
refuses the same way.
<!-- source: internal/plugins/local/placement.go -- requirePlacedZe, placementFix -->

#### ze install systemd

| Flag | Purpose |
|------|---------|
| `--config <dir>` | Override the config directory used in the unit file |
| `--start` | Start the service after enabling it |
| `--force` | Overwrite an existing `/etc/systemd/system/ze.service` |
| `--dry-run` | Print the generated unit file to stdout without root, systemctl, or filesystem writes |

`ze install systemd` requires Linux, `systemctl`, root, and an initialized
`<config-dir>/database/`. It transfers the complete store to user/group `ze`
under the same ownership lock. Stop the daemon before installation or replacement.
Later store maintenance runs as `ze`, not root.

The generated unit sets `XDG_RUNTIME_DIR=/run/ze`, creates `/run/ze`, and grants
`CAP_NET_ADMIN`, `CAP_NET_RAW`, `CAP_NET_BIND_SERVICE`, and `CAP_BPF` (for the
eBPF programs of the IPsec ESP form fast path, the IPsec application override
guard and traffic-usage).
<!-- source: internal/plugins/systemd/cmd_install.go -- cmdInstall, chownConfig -->
<!-- source: internal/component/config/storage/ownership.go -- TransferOwnership -->

The service account `ze` owns the runtime directory. To use its stored
credentials, run the CLI as that account with the unit's environment.
For a store in `/etc/ze`, the following command opens an SSH session.

```bash
sudo -u ze env ZE_CONFIG_DIR=/etc/ze XDG_RUNTIME_DIR=/run/ze ze cli
```
<!-- source: internal/plugins/systemd/unit.go -- BuildUnitFile -->
<!-- source: internal/component/cli/sshclient/client.go -- readCredentials -->
<!-- source: internal/component/cli/client/main.go -- runInteractiveCLI, runLocalInteractiveSession -->

#### ze install remote

| Flag | Purpose |
|------|---------|
| `--interface` | Network interface for provisioning (required) |
| `--network` | Provisioning network CIDR, /8../30 (required) |
| `--image` | Path to gokrazy disk image (required) |
| `--ssh-username` | Admin username for installed target (required) |
| `--ssh-password-stdin` | Read one password from standard input (required). Takes no value. Terminal input is hidden. |
| `--kernel`, `--initrd` | Copy the installer kernel and initrd into the boot directory |
| `--ipxe-dir` | Directory containing `ipxe.pxe` and `ipxe.efi`. Files already in the TFTP directory take precedence. |
| `--pxe-dir` | Root of the `boot` and `tftp` directories (default `build/pxe`) |
| `--address` | Override server IP (default: first IPv4 on interface, or from `--network` if none) |
| `--reformat` | Answer when the target disk holds other data or an unusable persistent partition: `accept` erases it, `refuse` stops, `ask` prompts on the target's console (default: `refuse`) |

<!-- source: internal/plugins/provision/main.go -- parseFlags, Run, generateConfig -->

On the Linux build host, use `./bin/ze-host` to start DHCP, TFTP and HTTP
on an isolated network. The example assumes that you already staged the
kernel and initrd. Supply both [iPXE boot files](../ze-install/index.md#ipxe-boot-files)
and enter the target password at the prompt (1 to 72 bytes).
<!-- source: cmd/ze/setup_features_setup.go -- provisioning import -->
<!-- source: internal/plugins/provision/staging.go -- stageArtifacts, validateStaging -->
<!-- source: internal/plugins/provision/password.go -- readPassword, readPasswordLine -->
<!-- source: cmd/ze/install/dispatch.go -- dispatch -->
<!-- source: internal/plugins/local/cmd_install.go -- cmdInstall -->
<!-- source: internal/plugins/systemd/ -- unit file -->
<!-- source: internal/plugins/provision/ -- PXE provisioning -->
<!-- source: internal/plugins/systemd/ -- shared service runtime -->

### ze uninstall

Remove the systemd service or the local state. To remove the program, use
`ze uninstall version <release>` or `ze uninstall all`.

```
sudo ze uninstall systemd            # stop, disable, and remove the unit
sudo ze uninstall systemd --purge    # also remove the ze user and group
ze uninstall local                   # remove nothing; name the commands that do
ze uninstall local --purge           # remove the config directory and database
```
<!-- source: cmd/ze/uninstall/dispatch.go -- dispatch -->
<!-- source: internal/plugins/local/cmd_uninstall.go -- cmdUninstall -->
<!-- source: internal/plugins/systemd/ -- unit removal -->

### ze ipsec

`sudo ze ipsec hold remove` takes the IPsec rules of an earlier Ze out of the Linux kernel, one that
was killed or that restarted and did not come back. It
changes nothing while an IPsec engine uses them, and names that process. When there are rules and
no engine is seen, it watches for 5 seconds whether one appears before it removes them. `'|' json`, `yaml`
and `table` show the list of what went.

| Exit code | Meaning |
|-----------|---------|
| 0 | The rules are gone, or there were none |
| 1 | It refused, or it failed |
| 2 | The pipe failed after the removal |
| 3 | The save failed after the removal |

See [Rules that a killed Ze leaves in the Linux kernel](../ipsec/index.md#rules-that-a-killed-ze-leaves-in-the-linux-kernel).
<!-- source: internal/component/ike/cmd/hold_remove.go -- runHoldRemove -->

### ze kernel

Load the Linux kernel modules declared by in-use features in the configuration
when running on a vendor distribution kernel (a release not ending in `-ze`).
On Ze's own `-ze` kernel, all networking features are built in and the command
executes no external binary.

```
sudo ze kernel module load                               # Load modules for the stored active config
sudo ze kernel module load --config /etc/ze/ze.conf      # Load modules for an explicit config file (or - for stdin)
sudo ze kernel module load '|' json                      # Structured JSON output (also supports yaml, table)
```

Reads the same startup configuration tree as `ze start`, skips modules already
present in `/proc/modules` or `modules.builtin`, and runs the host's configured
`/proc/sys/kernel/modprobe` binary with a 10 s bound per module. Prints one row
per required module (`loaded`, `present`, `failed` with stderr, `timed-out`, or
`not-attempted`) and exits `0` whether or not a module failed (the daemon's
start gate refuses missing capabilities); exits `1` only on usage errors or
configuration read/parse errors. DEB and RPM package units invoke this command
as a bounded root `ExecStartPre=+` and `ExecReload=+` pre-step so the long-lived
daemon stays unprivileged.
<!-- source: internal/component/kernelcap/loader/register_cmd.go -- init -->
<!-- source: internal/component/kernelcap/loader/cmd_kernel_module.go -- runKernel, runKernelModuleLoad, KernelModuleLoadAnswer, KernelModuleRow -->


### ze passwd

Bcrypt-hash a plaintext password for use in `system.authentication.user.password`.
Reads from stdin (piped, single line) or interactive TTY (prompts twice for
confirmation). Uses `bcrypt.DefaultCost` (10), the same cost as `ze init`.

```
echo "secret" | ze passwd                                # one-shot pipe
ze passwd                                                # interactive
```

The output is suitable for direct paste into a YANG `password` leaf, or as a
shell substitution into `ze config set ... password "$(echo s | ze passwd)"`.

A weak password draws `warning: weak password (<reason>)` on stderr. The hash
still goes to stdout and the exit code stays 0, so a pipeline is unaffected. See
[authentication](../authentication/index.md) for the policy.
<!-- source: internal/plugins/passwd/main.go -- runImpl -->

### --user / -u flag (all client CLIs)

`ze cli`, `ze bgp plugin cli`, `ze signal`, `ze config set`, and
`ze config edit` accept `--user <name>` (long) and `-u <name>`
(short) to override the bootstrap super-admin username. Without the flag,
the CLI uses the username stored for the selected zefs SSH target. By default it
follows `meta/ssh/default`, then reads `meta/ssh/<host>/<port>/username`.

| Source | Wins over |
|--------|-----------|
| `--user`/`-u` flag | env, zefs |
| `ze.ssh.username` env var | zefs |
| zefs `meta/ssh/<host>/<port>/username` | (default) |

The password for a non-super-admin user must come from `ze.ssh.password`
(env) or an interactive prompt. There is intentionally no `--password`
flag (passwords in argv leak into shell history and `ps`).

The `database/` store is one source among these, not a prerequisite. Its
directories are created `0700` and its frames `0600`, all owned by whoever
installed ze, so an operator who cannot read it can still log in by naming themselves with `--user` and supplying `ze.ssh.password`:
resolution falls back to the built-in `127.0.0.1:2222` target. Set `ze.ssh.host`
and `ze.ssh.port` (or pass `--remote`) if the daemon listens elsewhere, because
the `meta/ssh/default` pointer lives in the store and cannot be read either.
With no username from flag or env and no readable store, the CLI fails and names
`--user` and `ze.ssh.password` rather than guessing an identity. A store that
exists but is unsafe (a `database` that is not a directory, a loose mode) is not
"unreadable": the CLI refuses with the path and the repair, because that is a
defect to fix, not a lack of access.
<!-- source: internal/component/cli/sshclient/client.go -- readCredentials, openStoreIfReadable -->

See [authentication.md](../authentication/index.md) for the full multi-user workflow.
<!-- source: internal/component/cli/sshclient/client.go -- ReadCredentialsWithFlags -->
<!-- source: docs/guide/authentication.md -- Logging in as a YANG user -->

### ze cli AI forwarding flags

For interactive SSH sessions (when `-c` is not set), `ze cli` accepts four
GNU-style client flags to control reverse SSH AI forwarding. These flags are
parsed locally by `ze cli` and are never sent to the daemon.

| Flag | Effect |
|------|--------|
| `--ai-profile <name>` | Select a named profile from `$XDG_CONFIG_HOME/ze/ai.conf` (default `~/.config/ze/ai.conf`) for this session |
| `--no-ai` | Disable AI forwarding for this session even when `forward-by-default true` |
| `--ai-endpoint <url>` | Override the active profile's `base-url` for this session |
| `--ai-model <model>` | Override the active profile's `model` for this session |

Use them alongside `--remote <host:port>`. See
[SSH-Forwarded AI Assistant](../ssh-ai-assistant/index.md) for `ai.conf` syntax,
owner-only (`0600`) permission checks, and the default-on `ze_ai` build gate.
<!-- source: internal/component/cli/client/main.go -- usage, runBGP -->
<!-- source: internal/component/cli/client/ai_config.go -- loadAndResolveAI, resolveAIConfig -->

### ze start --web

Add the HTTPS web interface alongside the BGP daemon. The web server runs on a
separate port and provides configuration viewing, editing, and admin commands.

```
ze start --web 8443                               # Start daemon + web on port 8443
ze start --web 8443 --insecure-web                # No authentication (forces 127.0.0.1)
ze start --mcp 9718 --mcp-secret mcp-secret-value # Start daemon + MCP server
ze start --web 8443 --mcp 9718 --mcp-secret mcp-secret-value # Both web and MCP
```

| Flag | Purpose |
|------|---------|
| `--web <port>` | Start web interface on `0.0.0.0:<port>` (requires config) |
| `--web-only` | Start web UI only, no daemon (config editing only, default port 3443) |
| `--insecure-web` | Disable authentication (forces `127.0.0.1`, requires `--web` or `--web-only`) |
| `--mcp <port>` | Start MCP server on `127.0.0.1:<port>` (AI control interface). It needs a credential, or Ze does not open it |
| `--mcp-secret <secret>` | Shared secret MCP clients send as `Authorization: Bearer <secret>` (auto-derived from `ze.mcp.secret`). It is visible in the process arguments; `ZE_MCP_SECRET` or the config keeps it out of them |

The web server uses a self-signed ECDSA P-256 certificate (persisted in zefs) with SANs
for localhost, 127.0.0.1, ::1, and the listen address.

See [Web Interface Guide](../web-interface/index.md) for full usage documentation.
<!-- source: cmd/ze/ze_core_start.go -- cmdStart, flagStartWeb, flagStartWebOnly, flagStartInsecureWeb, flagStartMCP -->
<!-- source: cmd/ze/hub/main.go -- RunWebOnly, resolveWebListeners -->

### debug (set / delete / show / clear)

Granular debug edited as persistent state in `debug.zefs`. Verb-first grammar
(`set`/`delete`/`show`/`clear`), matching VyOS syslog-level configuration: enabling
debug for a subsystem is `set`, disabling is `delete`.

```
ze set debug module <name>                       # Enable debug for a subsystem
ze set debug module <name> level <level>         # Set level (debug/info/warn/error)
ze set debug module <name> flag <flag>           # Add a debug flag
ze set debug module <name> scope <kind> <value>  # Add a scope filter (e.g. scope direction receive)
ze delete debug module <name>                    # Disable debug for a subsystem
ze delete debug module <name> flag <flag>        # Remove a flag
ze delete debug module <name> scope <kind> <value>  # Remove a scope filter
ze show debug profile                            # List stored profiles
ze show debug profile '|' limit name <name>              # Show a stored profile (e.g. name default)
ze show debug profile '|' limit name <name> '|' limit module <prefix>  # Filter the table to one subsystem subtree
ze set debug profile name <name>                 # Save current state as a named profile
ze set debug active name <name>                  # Load and apply a named profile
ze delete debug profile name <name>              # Delete a named profile
ze clear debug                                   # Clear the default profile
ze set debug timeout <duration>                  # Auto-disable timer (e.g. 30m, 1h, 90s; 0=off)
```

Each command sets or removes one option. A word after that option is refused with an error naming it (`set debug module m level debug flag x` names `flag`), so run one command per option.

`level` and `flag` are given only after their keyword, so a bare word after the module name is refused naming it (`set debug module bgp debug` names `debug`; type `set debug module bgp level debug`). The module name is typed bare or after `module-name`, and the `scope <kind> <value>` group may come before or after it. A `scope` missing its kind or value is refused with the usage.
<!-- source: internal/plugins/debug/debug.go -- moduleArgsOf, moduleUsage -->
<!-- source: internal/plugins/debug/yang/ze-debug-cmd.yang -- set debug module, delete debug module -->

Hierarchical prefixes work: `ze set debug module bgp` covers all bgp.* subsystems.
Not auto-applied on reboot (safety). Use `ze set debug active name <name>` after restart.
Each plugin declares valid flags via the debug YANG registry; invalid flags are rejected.
Each of these commands is a node in the YANG command tree (`ze-debug-cmd`), so
`ze help`, `ze <command> help` and completion offer it. The same holds for
`show diagnostic`, `show skills`, `show skill`, `request support archive`, `show config validation`, `show config graph` and
`request wireguard keypair`, and `./le doc yang-contract command-contract`
fails on a local command it finds with no node.
<!-- source: internal/plugins/debug/yang/ze-debug-cmd.yang -- set/delete/clear debug, show debug profile -->
<!-- source: internal/le/doc/yangcontract/contract.go -- Validate, OrphanLocalHandlers -->

`show debug profile | limit name <name>` reads a stored profile (offline). To see the daemon's
actual live state, use `show debug` (YANG-dispatched RPC, requires a running daemon).

These debug commands, and `show diagnostic`, `show skills`, `show skill` and
`request wireguard keypair`, answer data rather than printed text. `ze <command>`
prints the same text as before, and `ze cli -c "<command> | json"` (or any other
pipe) applies the operator to the answer's fields: `show debug profile | limit name default | json`
gives one `module`, `level`, `flags`, `scopes` object per row.
<!-- source: internal/plugins/debug/show.go -- debugModulesAnswer, drawDebugModules -->
<!-- source: internal/plugins/explain/main.go -- Run, render, drawText -->
<!-- source: internal/plugins/skills/main.go -- showSkills, showSkill, render -->
<!-- source: internal/plugins/diag/diag.go -- runWgKeypair, drawWgKeypair -->
<!-- source: internal/plugins/debug/debug.go -- runSetModule, runDeleteModule, applyProfile -->
<!-- source: internal/plugins/debug/register.go -- set/delete/show/clear debug registrations -->
<!-- source: internal/plugins/debug/cmd/handlers.go -- show debug live state RPC -->
<!-- source: internal/component/debug/yang/register.go -- RegisterModule, ValidateFlag -->

### create agent skill

```
ze create agent skill [agent <claude|codex|opencode|pi>]
```

Installs a stub skill named `ze` that sends the agent to `ze cli -c "show skill | limit name ze"`.
Without `agent` it acts on every harness whose configuration directory exists
(`~/.claude` or `CLAUDE_CONFIG_DIR`, `~/.codex` or `CODEX_HOME`,
`~/.config/opencode`, `~/.pi`); with no harness found it writes the shared
stub `~/.agents/skills/ze/SKILL.md`, which Codex, OpenCode and Pi read. Claude
Code's stub is `skills/ze/SKILL.md` under its configuration directory. With
`agent <name>` it sets up that harness even where its directory does not
exist. `agent all` is refused here: the bare form is the every-harness form.

For Claude Code (`settings.json`) and Codex (`hooks.json`), it also installs
a session-start hook: one group appended at the end of `hooks.SessionStart`,
with no matcher and one entry, type `command`, command
`/bin/sh -c 'ze show agent context 2>/dev/null || true'`, timeout 5 seconds.
The hook runs `show agent context` at every session start; the shell makes it
print nothing and succeed when `ze` is not on the harness's path. Ze splices
the group into the file's text, so every other byte stays as it was, inserts
a missing `hooks` or `SessionStart` key, and creates a missing file
owner-only. A linked file is written through to its final target and the
link stays.

Each stub row answers `created`, `updated` (a stub an older ze wrote),
`unchanged`, `foreign` (a `SKILL.md` without Ze's marker, or a file where the
`ze` directory belongs, left as it is, with the command that replaces it) or
`refused` (with the reason and the fix). Each
hook row answers `created`, `updated` (Ze's group as an older ze wrote it,
rewritten in place), `unchanged` or `refused`. A hook row is refused, and the
file left as it is, for a file Ze does not fully understand (not valid JSON, a
byte-order mark, a second `hooks` or `SessionStart` key, a `hooks` value that
is not an object, a `SessionStart` value that is not a list, a group that is
not an object), with the line and column. It is also refused for a dangling
link, a target that is not a regular file, a file or directory Ze cannot write,
and a file that changed while Ze edited it. The Codex hook row says Codex
skips the hook until you trust it with `/hooks` in Codex. OpenCode and Pi's
hook rows answer `unsupported`. The command exits 1 when a row is refused.

### show agent skill

```
ze show agent skill [agent <claude|codex|opencode|pi>]
```

Reports, for every harness the plugin knows (or the one named), whether it was
found and the state of its stub: `current`, `outdated`, `missing`, `foreign`,
`refused` or `unsupported`. Its hook rows answer `current`, `outdated`,
`missing`, `refused` or, for OpenCode and Pi, `unsupported`: whether the hook
is installed, never whether it ran. The Codex row says Ze cannot see whether
Codex trusts the hook, and to check with `/hooks`. It changes no file.

### delete agent skill

```
ze delete agent skill [agent <claude|codex|opencode|pi|all>]
```

Removes the stub Ze wrote, and its directory when that leaves it empty. It
leaves a `SKILL.md` without Ze's marker, and anything else Ze did not write
at the stub's place (`foreign`). Without `agent` it acts on every harness
found, and `agent all` does the same. With one harness named, the shared stub
stays while another harness found on the machine still reads it (`kept`,
naming that harness). Rows answer `removed`, `absent`, `kept`, `foreign`,
`refused` or `unsupported`. A hook row answers `removed`, `absent` or
`refused`: Ze removes its group and its separating comma and leaves every
other byte, and a `SessionStart` list or file left empty stays. In Codex's
file a group of Ze's that is not the last is emptied in place
(`{"hooks": []}`) instead, because Codex trusts each hook by its position.

Through the daemon (`ze cli`, SSH, REST, gRPC, MCP, web) the three commands
read and write nothing on the daemon's host. They answer, per harness, the
stub's default path relative to the home directory with the state
`not-inspected`, and for create and show the stub to place, whose body tells
the agent to ask the Ze system it is connected to for `show skill | limit name ze`. The
answer carries no hook.
<!-- source: internal/plugins/skills/agent_skill.go -- harnesses, localRun, remoteAnswer, exitCode -->
<!-- source: internal/plugins/skills/agent_stub.go -- findStub, createStub, inspectStub, removeStub -->
<!-- source: internal/plugins/skills/agent_hook.go -- hookCommand, createHook, inspectHook, deleteHook, readLayout, withoutGroup -->
<!-- source: internal/plugins/skills/yang/ze-skills-cmd.yang -- leaf agent -->

### show agent context

```
ze show agent context
```

Prints the few lines an agent session starts with: the Ze version, whether
the daemon answered, the config directory, and the guide to read
(`ze cli -c "show skill | limit name ze"`). At a shell, the command dials the daemon's address (the
one `ze cli` connects to) once, for at most one second, and closes the
connection without sending anything. It prints `answering at <host:port>`
or `not answering at <host:port>` with the reason. An address it cannot
read is reported as not answering, with the reason. The command exits 0 in
every case. It is what the session-start hook `ze create agent skill`
installs runs, and it never fails a session.

Through the daemon (`ze cli`, SSH, REST, gRPC, MCP, web) the answer is the
version, a line saying the caller reached the daemon, and the guide. It
carries no directory and dials nothing, so a read-only caller does not learn
where the daemon keeps its config.
<!-- source: internal/plugins/skills/agent_context.go -- showAgentContextLocal, handleShowAgentContext, daemonState, configDirectory, drawAgentContext -->

### ze pipe

Apply pipe formatting to stdin. Offline commands that print text rather than answer data do not pass
through the YANG-dispatched pipe infrastructure. `ze pipe` provides the same
operators as a standalone filter.

```
<command> | ze pipe json [compact]     # Format as JSON (pretty or compact)
<command> | ze pipe yaml               # YAML output
<command> | ze pipe table              # Box-drawing table
<command> | ze pipe text               # Space-aligned columns
<command> | ze pipe ndjson             # One compact JSON object per line
<command> | ze pipe match <pattern>    # Grep lines (case-insensitive)
<command> | ze pipe count              # Count items (JSON-aware)
<command> | ze pipe first <n>          # Take first N items
<command> | ze pipe last <n>           # Take last N items
<command> | ze pipe resolve            # Add reverse DNS for IP values
<command> | ze pipe select <field>...  # Answer with these fields, in this order
<command> | ze pipe fill [alpha] [reverse]  # Bring the rest back
```

Format operators (json, yaml, table, text, ndjson) expect JSON input. Filter
operators (match, count, first, last, select) work on both JSON and plain text.
`resolve` adds a `<key>-name` sibling field for each IP address value in JSON.
<!-- source: cmd/ze/ze_core_pipe.go -- runPipe -->

### ze data

Inspect a live tree read-only, or modify a tree or explicit blob artifact offline.
Mutations refuse an active writer, except `rm`, which sends its removal to the
daemon that owns the store. Keys are raw, namespaced paths, and `list`
recursively lists matching keys.

```
ze data --path /etc/ze/database list meta/
ze data --path /etc/ze/database cat meta/instance/name
ze data write <key> <file>         # A file of "-" reads stdin
ze data import <file>...           # Import as the config <basename>, a new version when it exists
ze data rm <key>...                # Through the daemon while ze runs
ze data registered [pattern]
ze data check
ze data repair --output <new-path>
ze data backup <file> [spare <n>]  # Copy every key to one blob artifact
ze data restore <file> config [name <source-name>]  # Commit the artifact's config
ze data restore <file> full        # Replace the whole tree with the artifact's keys
ze data encode [--crc|--header] [--cap N] <string|->
```

`show data list prefix <prefix>` selects the same key prefix as the local list
command. `show data registered pattern <exact-pattern>` selects one registered
key description; an unknown pattern is a refusal on both routes, rather than
an empty success. Omitting either selector retains the complete inventory.
<!-- source: internal/component/config/storage/cli/storage_data.go -- dataList, dataRegistered -->
<!-- source: internal/component/config/storage/cli/registered.go -- registeredAnswer -->
<!-- source: internal/plugins/config-storage/yang/ze-storage-cli-cmd.yang -- show data list, show data registered -->

`show data encode content <base64> [part full|header|crc] [capacity <bytes>]`
uses the local encoder and returns its exact frame, header or CRC bytes.
`part` defaults to `full`; capacity defaults to input length plus ten percent.
The declared capacity must hold the input and is at most 8,388,480 bytes, so
the frame fits one daemon answer. The registered input descriptor supplies a
native browser file/paste control; no live store is opened or changed.
<!-- source: internal/component/config/storage/cli/encode.go -- dataEncode, encodeNetcap, netcapCapacityMax -->
<!-- source: internal/plugins/config-storage/yang/ze-storage-cli-cmd.yang -- show data encode -->

`--path <store>` selects the exact tree directory or `.zefs` artifact.
Without it, commands use `database/` under the configured directory.
Data commands never initialize a missing live store.

`check` verifies every frame and names corrupt keys. A corrupt frame exits `1`
before the history walk, because a frame that does not read cannot be told
apart from a missing one: run `repair`, then `check` the output. With every frame
intact, it walks config history, where each dated entry `file/<stamp>/<name>` holds `sha256:<hex>` and
the bytes live once under `object/<hex>`. Each finding is one row,
`<severity>: <kind>: <key>: <detail>`:

| Kind | Severity | Meaning |
|------|----------|---------|
| `orphan-object` | warning | no history entry names the object (an interrupted write) |
| `dangling-entry` | error | the entry names an object that is absent or does not hash to its name |
| `malformed-entry` | error | the entry value is not `sha256:` plus 64 lowercase hex |
| `wrong-hash-object` | error | the object's bytes do not hash to its name, both hashes named |
| `dangling-pointer` | error | `meta/config/<name>/<pointer>` names a stamp whose entry does not resolve |
| `removed-during-check` | warning | a writer removed the key after the walk listed it, so it was not read |

`check` reads a live store while ze writes it, so the daemon can remove a key
after the walk lists it and before the walk reads it. That key is not an error
and is not skipped in silence: it is named on one stdout line,
`removed while the check ran, not read (<n>): <key>, <key>`, a directory key
ending in `/`, and the closing line counts it apart from what was read,
`ok: <n> entries read, <n> removed during the check not read, magic ok, container ok`.
No error is drawn from a removed key: an entry whose object was removed, and a
pointer whose entry was removed, are not judged dangling. The exit code is the
one the other rows give.

`repair` preserves the source and writes verified keys to a new tree or blob. It
refuses an existing output. It then drops every dangling or malformed entry and
every wrong-hash object from the output, one `dropped:` row each, keeps orphan
objects, and reports every pointer left naming a dropped entry without moving
it. A key the daemon removed from the source while the walk ran is not in the
output: it gets one `removed: <key>` line, and the summary line counts it,
`<n> recovered, <n> skipped, <n> removed while the repair ran -> <output>`.
Integrity exits are `0` for success, `1` for corruption, skipped or dropped
keys, or a history error, and `2` for an I/O failure or unsafe path. A removed
key does not change the exit code.

Both run while ze runs: neither opens the live store as its writer. A remote
operator runs the same through the daemon, below: `show data check` answers
the rows `check` prints, and `request data repair path <file>` writes the
salvage on the daemon's host. Installing a repaired store in place of the live
one needs ze stopped.
<!-- source: internal/component/config/storage/cli/cmd_integrity.go -- cmdCheck, printVerdict, integrityVerdict, reportVerdict, cmdRepair, printRepair, salvageHistory -->
<!-- source: internal/component/config/storage/cli/repair_verdict.go -- newRepairVerdict, repairVerdict.printHistory, repairVerdict.exitCode -->
<!-- source: internal/component/config/storage/history_check.go -- CheckHistory, RepairHistory -->

`backup` copies every key of the store, at any depth and in any namespace, to
one new blob artifact under one write lock, so a commit is in the backup whole
or not at all. The artifact is exact-fit unless `spare <n>` names a percentage
from 0 to 100, is created mode 0600, and holds credentials and private keys.
It refuses an existing file and every name the live store owns in its folder
(`database`, `database.zefs`, `*.lock`, `database.import-intent`, the
`.replaced-*` names and the init and import stages). It is offline only: while
a daemon owns the store it refuses, naming as `host:port` the SSH endpoint
`ze init` recorded in `meta/ssh/default` (or saying that none is recorded, or
that the record cannot be read) and the live route,
`request data backup path <file>`.

`restore <file> config` runs `ze data check`'s verification over the artifact, then
commits one config from it as a new version of this device's config (the name
in `meta/instance/name`, or `ze.conf`). The active pointer moves to the new
version, the previous active becomes the rollback, and `file/active/<name>`
holds the new bytes. Ze also installs the saved IRR lists and firewall DNS
answers the configuration references. Credentials, identity, unrelated
configuration and unrelated filter data stay on the destination. The artifact's
config is its active version, or its
`file/active/<name>` mirror when it has no pointer (a seed). `name
<source-name>` selects one config from an artifact that holds several. Without
it the artifact's only config is taken, else the one named like this device;
any other case is refused, listing the artifact's configs. A differing source
name is printed. A staged candidate refuses the restore. It is offline only:
while a daemon owns the store it names the live route, `request data restore
path <file> config`. A confirmed commit a stopped daemon left open on this
device's config refuses it with that window's refusal, naming
`ze start <config>`, because that daemon's next start reverts the commit and
would undo the restore.

A backup with complete saved filter inputs works while the IRR and DNS
servers are unavailable. If a required record is absent or invalid, Ze names
the selected configuration and the affected reference before writing the
destination. Refresh that input on the source and take a new backup.
<!-- source: internal/component/config/storage/cli/cmd_restore.go -- restoreConfig -->

`ze data restore <file> full` replaces the whole live tree with every key of the
artifact, history, credentials and identity included. The previous tree moves to
`database.replaced-<stamp>`, and an unrelated `database.zefs` beside it moves to
`database.zefs.replaced-<stamp>`. The artifact stays at its name, unchanged. An
artifact that fails `ze data check` is refused before anything is written. The
canonical seed name `<configdir>/database.zefs` is refused before the store lock,
because the live store refuses that name: import it with `ze init --from`, or
move it to another name and restore that. While a daemon owns the store,
`ze data restore <file> full` asks that daemon to stage the artifact. A
successful reply confirms the daemon accepted the full restore. It applies the
recovery after clean shutdown. An offline restore records a durable
`database.import-intent` before it moves anything. When it is interrupted, every
opener, `ze start` included, refuses and prints `ze data restore <file> full`,
and that command alone finishes the restore.
<!-- source: internal/component/config/storage/cli/cmd_restore.go -- cmdRestoreFullThrough, restoreFullThroughDaemon -->

`rm` removes each key it is given, printing `removed <key>` for each and then
`<n> entries removed from <store>`. A key the store does not hold is an error
line, and the next key is still removed. It exits `0` when at least one key was
removed and `2` when none was. While a daemon owns the store, the store refuses
the local writer, so `rm` sends each key to that daemon as
`delete data key <key>`, one command per key, and prints the same lines with
the same exit codes. It reaches the daemon the way `ze doctor` does: the
address and login of the store it was given (the `ze.ssh.*` settings, then what
`ze init` recorded), with no password prompt. The daemon command reaches
runtime state only, so while ze runs `rm` removes runtime-state keys only, and
its refusals are the ones `delete data key` gives below. When no daemon
answers, `rm` keeps the store's refusal, says why the daemon did not answer (no
listener at its address, no credentials to log in, or no answer) and names the
command that fixes that, and exits `2`. With ze stopped, `rm` removes any key.
<!-- source: internal/component/config/storage/cli/main.go -- cmdRm, removeKeys, removeKeysThroughDaemon -->
<!-- source: internal/component/config/storage/daemonroute/daemonroute.go -- Send, OverSSH, UnansweredRefusal -->

`write` writes the bytes of a file, or of stdin for `-`, into one key, creating
it or replacing it, and prints `wrote <key> (<n> bytes) into <store>`. While a
daemon owns the store, `write` sends the bytes to that daemon as
`update data key <key> content <base64>`, by the route `rm` takes, and prints
the same line with exit `0`. The daemon command writes runtime state only, and
its refusals are the ones `update data key` gives below. A file over 195,840
bytes is refused before anything connects, with the daemon's own refusal: one
SSH packet carries the whole command, and 195,840 bytes is what it holds. Write
a larger value with ze stopped. With ze stopped, `write` writes any key, of any
size. An empty file is the one input the two routes answer differently. While a
daemon owns the store it is refused before anything connects: the daemon
command takes no empty content, because a key is taken out with
`delete data key`, never emptied. With ze stopped it writes an empty key.
<!-- source: internal/component/config/storage/cli/main.go -- cmdWrite, writeKey, writeKeyThroughDaemon -->

`import` lands each file in the config named by its file name, under the key
`file/active/<basename>`, and prints `imported <key> (<n> bytes)` per file and
`<n> files imported into <store>`. Stdin (`-`) is refused on both routes,
because it has no file name to name the config: import it with
`ze config import --name <name> -`. A config the store already holds is
committed as a new active version and the previous one is kept as rollback, as
`ze config import` replaces one, so a daemon started after the import runs the
imported config. A config the store does not hold yet is written as its key.
While a daemon owns the store, `import` sends each file to that daemon as
`update data config name <name> content <base64>`, one command per file, by
the route `rm` takes, and prints the same lines. A file the daemon refuses is
an error line and the next file is still sent, so a refusal of the third file
leaves the first two imported. A file over 195,840 bytes is refused before
anything connects; restore a larger config from a backup file on the daemon's
host with `request data restore path <file> config`. The command exits `0`
when at least one file was imported and `2` when none was. With ze stopped, a
file whose config has a confirmed commit a stopped daemon left open is refused
with that window's refusal, naming `ze start <config>`, because that daemon's
next start reverts the commit and would undo the import.
An unfinished file-commit record also refuses an offline import before its
active bytes or history change. Recover that publication before importing again.
<!-- source: internal/component/config/storage/cli/main.go -- cmdImport, importConfigs, ImportConfig, importConfigsThroughDaemon -->
<!-- source: internal/component/config/confirm/store.go -- WriteOutsideRecorded -->

The daemon answers these store commands on every surface (SSH, REST, gRPC,
MCP, the web), acting on the store it owns. The `request data` commands read
or write a file on the daemon's own host:

```
request data backup path <absolute-file> [spare <n>] [force]
request data restore path <absolute-file> config [name <source-name>] [client <name>]
request data restore path <absolute-file> full
request data repair path <absolute-output>
delete data key <key>
update data key <key> content <base64>
update data config name <name> content <base64>
show data check
```

Caller-owned artifacts use private transfer tokens instead of daemon-host paths:

```
request config artifact import artifact <id> name <config-name> transfer <token>
request config artifact restore config artifact <id> [name <source-name>] [client <name>]
```

Import accepts complete raw input under one basename, including unvalidated
configuration bytes. Existing configurations gain a native active version;
new names gain their active file key. Restore selects the active configuration
and checks its required saved filter inputs while the private artifact is open.
It applies that selection through the same live restore as a daemon-host path.
An unserved managed client, ambiguous source, missing or invalid required input,
pending candidate, open confirmed-commit window or missing runtime owner
refuses the affected restore.
Both commands require edit authorization and retain their source unchanged.
Abort completed source transfers after use and delete artifacts when finished.
<!-- source: internal/component/config/cli/artifact_import.go -- artifactImport -->
<!-- source: internal/component/config/cli/artifact_restore.go -- artifactRestoreConfig -->
<!-- source: internal/component/config/storage/cli/data_rpc.go -- RestoreSelectedConfigFromSource -->

`request data repair path <absolute-output>` writes the salvage `ze data
repair --output` writes, from the store the daemon owns, while it runs. The
daemon holds its own writes for the walk, so a key it would write or remove
meanwhile waits, and the copy is one moment of the store. The history of the
copy is then repaired as `ze data repair` repairs it. It answers `path`,
`recovered`, `recovered-keys`, `skipped`, a row per skipped entry and per history
finding, and a warning when an entry did not read or a history key was dropped.
Each history row retains its `severity` and its `action` (`reported` or
`dropped`). Unresolved history errors fail the command while retaining the
salvage result and the command that checks it. `ze cli -c` and a plain
`ssh <host> <command>` print the result on stdout and the warnings and the error
on stderr. REST, gRPC, the web terminal and an interactive `ze cli` or SSH
session show all three. The operational mode of `ze config edit` shows the
result and the error without the warnings. An MCP tool and the web admin card
show the warnings and the error without the result. The local repair shares that
verdict and exits 1 for unresolved errors. It also
answers `vanished` and one `vanished-keys` row per key removed during the walk,
which the held writes keep at zero on the daemon. A relative
path, a `..` element, a symlink, an existing path, a name the store owns in
its folder and a path inside the live tree are refused, each naming the rule.
The live store is not changed; check the copy with
`ze data --path <output> check`. The built-in read-only profile is denied it.
<!-- source: internal/component/config/storage/cli/data_rpc_repair.go -- handleDataRepair, repairAnswer -->
<!-- source: internal/component/config/storage/cli/repair_verdict.go -- newRepairVerdict, exitCode -->
<!-- source: internal/component/config/storage/salvage.go -- HoldWrites, Salvage -->

If the complete repair report exceeds the 8 MiB response limit, the command
fails with its path, counts, `salvage-written: true` and `details-omitted: true`.
The saved salvage remains available. The answer names the command that checks
it, instead of presenting a partial list as the complete report.
<!-- source: internal/component/config/storage/cli/data_rpc_repair.go -- repairDetailsTooLarge, repairReportRefusalWithFix -->
<!-- source: internal/component/command/blob.go -- BlobRemoteOctetsMax -->

`show data check` answers the store's integrity verdict: `entries`,
`corrupt-entries`, `vanished-entries`, `history-checked` and one `findings` row
(`severity`, `check`, `kind`, `key`, `detail`) per corrupt entry, per key
removed during the check (kind `removed-during-check`, a warning) and per
history finding, the rows `ze data check` prints. Any error row makes the
answer an error.
`| json` and `| table` render the same rows. In `ze cli -c` it runs in your own
process over the store `--path` or the configured directory names; every
other surface asks the daemon, which checks its own store with its writes held
for the walk.
<!-- source: internal/component/config/storage/cli/storage_data.go -- dataCheck, answer -->

`delete data key <key>` removes one runtime-state key while ze runs: a key
under `meta/` outside `meta/config/`. It answers `key`. A configuration key
(under `file/` or `meta/config/`, or outside both) is refused before the store
is touched, because a raw removal bypasses its versions, pointers and history;
the refusal names `update data config name <name> content <base64>`. A key a
plugin is granted is refused while that plugin runs, because the plugin manages
the key while it runs: the refusal names the plugin and
`ze request plugin restart <name>`. A key granted to a plugin that does not
run, and a key no plugin is granted, are removed. Until the daemon has started
its plugins, a key a plugin is granted is refused, because the daemon cannot
tell yet whether that plugin runs. A key the
store does not hold is an error, as it is for `ze data rm`. The built-in
read-only profile is denied the command. Runtime state includes the login and
HTTPS credentials, so removing one of them can lock you out:
`meta/auth/local/...` holds the local administrator's name, password hash and
SSH public keys, `meta/ssh/...` the SSH login the CLI uses, and `meta/web/cert`
and `meta/web/key` the HTTPS certificate and private key.
<!-- source: pkg/zefs/keys.go -- KeySSHUsername, KeySSHPassword, KeyLocalAdminUsername, KeyLocalAdminPassword, KeyLocalAdminAuthorizedKeys, KeyWebCert, KeyWebKey -->

`update data key <key> content <base64>` writes one runtime-state key while ze
runs, creating it or replacing it with the bytes `content` decodes to, and
answers `key` and `bytes`. `content` is base64 (RFC 4648 Section 4, with `=`
padding), 4 to 261,120 characters: 1 to 195,840 bytes, the most one SSH packet
carries with the command around it. The bound is the same on every surface. A
longer content, an empty one and one that is not base64 are refused before the
command runs, naming the bound or the encoding and never the value; a larger
value is written with `ze data write` while ze is stopped. A configuration key
and a key whose granted plugin runs are refused as `delete data key` refuses
them, before the store is touched. The audit log, the accounting record, the
SSH exec log and the session transcript record the command with
`<redacted>` in place of the content. The built-in read-only profile is denied
the command. The credential keys named above can be restored this way from a
copy, without stopping ze.
<!-- source: internal/component/config/storage/cli/data_rpc.go -- handleDataKeyUpdate, configurationKeyError, runningOwnerError -->

On a managed device, `delete data key` and `update data key` refuse the keys that
hold how the device follows its hub when the hub sends the command, because the
change could end the connection between them. These keys are `meta/instance/managed`,
`meta/instance/name` and the keys under `meta/managed/hub/`. Log in to the device to
change them.
<!-- source: internal/component/config/storage/cli/data_rpc_relayed.go -- hubLinkKeys, hubLinkFromHubError -->
<!-- source: internal/component/config/storage/yang/ze-data-cmd.yang -- update data key, the content leaf -->
<!-- source: internal/component/command/argvalidate.go -- outsideEveryLength -->

`update data config name <name> content <base64>` imports one config while ze
runs and answers `name`, `version` and `bytes`. `name` is a file name with no
directory; a path, `.` and `..` are refused. For the daemon's own config, the
content is staged as the candidate and the same reload a SIGHUP runs promotes
it, as `request data restore ... config` does: the config becomes active only
when the reload accepts it, and a config the reload refuses leaves the active
config, its pointers and the daemon unchanged, with the reload's reason in the
refusal. The import is refused while a `commit confirmed` window is open, with
the window's own refusal, and while another change is staged, naming commit or
discard. Any other name is committed as a new active version, the previous one
kept as rollback, and nothing reloads; on a hub, a name of the form
`client-<name>.conf` is the config the hub serves to that managed client, and
the hub pushes `config-changed` to it. Such a name is refused, as
`request data restore ... client` refuses it, when the hub has no client entry
of that name or the daemon serves no managed client, because no client would
fetch it. `content` has the bound and the
encoding of `update data key`; a larger config is restored from a backup file
on the daemon's host with `request data restore path <file> config`. The
records hold `<redacted>` in place of the content, and the audit log records
the import under `data-config-import`. The built-in read-only profile is
denied the command.
<!-- source: internal/component/config/storage/cli/data_rpc_config.go -- handleDataConfigUpdate, importDaemonConfig, daemonConfigImportRefusal, importOtherConfig, unservedClientRefusal -->
<!-- source: internal/component/config/storage/yang/ze-data-cmd.yang -- update data config, the content leaf -->

Both refuse a relative path, a `..` element and a symlink, each naming the
rule. `backup` walks the daemon's own store under its write lock and answers
`path`, `keys` and `bytes`. `force` replaces an existing file and never lifts
the refusal of a name the store owns. A `config` restore stages the artifact's
configuration and any required saved IRR prefixes and firewall DNS answers. Ze
holds affected BGP route evaluations while the firewall switches its rules and
sets, even when the configuration text matches the running version. A
config-only restore uses the ordinary candidate and reload. The answer contains
`path`, `source-name`, `config-name` and `version`.

For example, `request data restore path /var/backups/router.zefs config name
router.conf` can restore the firewall's saved DNS answers while its resolver
is unavailable. If the backup lacks a valid answer for a required name and
address family, Ze names the configuration and reference and refuses before
staging. Refresh the required input on the source and take a new backup.

A `full` restore stages the entire artifact. The daemon returns an acceptance
receipt with its byte count and digest and applies the recovery after a clean
shutdown. This form takes neither a config name nor a managed client. A managed
device refuses it when the hub sends it, because the backup also replaces what
the device knows about its hub.
<!-- source: internal/component/config/storage/cli/data_rpc_full_restore.go -- acceptFullRestore -->
<!-- source: internal/component/config/storage/cli/data_rpc_relayed.go -- fullRestoreFromHubError -->

`client <name>` restores the config a hub serves to one managed client when
the selected config requires no saved filter inputs. It becomes a new active
version of `client-<name>.conf` under the store guard, and
`file/active/client-<name>.conf` holds it. The hub does not reload. The write
pushes `config-changed` to the client, which fetches the config and applies it
through its own reload. The
source selection is the same, with `client-<name>.conf` in place of the
device's name. A daemon that serves no managed client refuses, and so does a
hub with no `client <name>` entry under `bus hub server`. The hub also refuses
before staging if the selected configuration needs saved filter inputs because
managed delivery carries only text. To restore those inputs directly on a
client, run `ze request fleet disable` there, stop Ze, and use `ze data restore
<file> config` on the client. A successful hub restore also answers `client`.
<!-- source: internal/component/config/storage/cli/main.go -- Run, openStore, cmdWrite, cmdImport -->
<!-- source: internal/component/config/storage/cli/cmd_restore.go -- cmdRestore, parseRestoreArgs -->
<!-- source: internal/component/config/storage/restore.go -- ReadRestoreSourceWithInputs, RestoreConfig -->
<!-- source: internal/component/config/storage/cli/data_rpc.go -- handleDataBackup, handleDataRestore, restoreSelectedConfigFromSource, handleDataKeyDelete, configurationKeyError, removeKeyError -->
<!-- source: internal/component/config/storage/store.go -- RuntimeKey -->
<!-- source: internal/component/config/storage/cli/cmd_backup.go -- cmdBackup, daemonAddress -->
<!-- source: internal/component/config/storage/backup.go -- Backup, storeOwnedName -->
<!-- source: internal/component/config/storage/cli/cmd_integrity.go -- cmdCheck, cmdRepair, cmdEncode -->

### ze plugin

Plugin management.

```
ze plugin <name> [args]          # Run plugin CLI handler
ze plugin test                   # Test plugin schema/config
```

A plugin that works only inside the daemon has no CLI handler. `ze plugin <name>`
refuses it with exit code 1, says why, and prints the `bus` endpoint that runs
it as an internal plugin.
<!-- source: internal/component/plugin/cli/main.go -- Run, inProcessOnlyError -->

### ze completion

Generate shell completion scripts for bash, zsh, fish, and nushell. The scripts provide tab completion for subcommands, flags, plugin names, YANG schema modules, `show`/`run` command trees, and argument values (address families, log levels).

```
ze completion bash
ze completion zsh
ze completion fish
ze completion nushell
```

#### Installation

| Shell | Quick (current session) | Persistent |
|-------|------------------------|------------|
| Bash | `eval "$(ze completion bash)"` | `ze completion bash > /etc/bash_completion.d/ze` |
| Zsh | `eval "$(ze completion zsh)"` | `ze completion zsh > ~/.zsh/completions/_ze && autoload -Uz compinit && compinit` |
| Fish | `ze completion fish \| source` | `ze completion fish > ~/.config/fish/completions/ze.fish` |
| Nushell | `ze completion nushell \| save -f ($nu.default-config-dir \| path join "completions" "ze.nu")` | Add `source completions/ze.nu` to `config.nu` |

Shell completion is registered by command name (`ze`), not by path. If using a local build (`./bin/ze`), ensure the binary is reachable as `ze` in your PATH for completion to activate.
<!-- source: internal/plugins/completion/main.go -- Run -->

### ze env

Environment variable management.

```
ze env registered                # List all registered env vars + log subsystems
ze env registered <key>          # Show details for a specific env var
ze env list -v                   # List with current effective values
ze env get <key>                 # Show single env var details
ze env get ze.log.bgp            # Inspect a concrete log-subsystem key
```

| Flag | Purpose |
|------|---------|
| `-v`, `--verbose` | Show current effective values (list) |

Shell completion offers env keys after `ze env get` and `ze env registered` via `ze completion words env`. Concrete `ze.log.<subsystem>` keys that appear in `ze env list` are completable and inspectable.
<!-- source: internal/plugins/env/env.go -- Run -->
<!-- source: internal/core/envcatalog/catalog.go -- VisibleEntries -->

### ze resolve

Query DNS, Team Cymru, PeeringDB, and IRR resolution services. Offline tool -- no running daemon required. Ze never reads `/etc/resolv.conf` at runtime: offline commands load `system name-server` from standard local `ze.conf` under `--system-name-server` > `ze.system.name-server` / `ZE_SYSTEM_NAME_SERVER` > `ze.conf` (or populate local `ze.conf` once with `ze config import-host-dns`). No external server, URL, or DNS zone is built in: pass `--server`, `--url`, or `--zone` explicitly (omitting a required flag prints a refusal with the runnable command, including `--system-name-server` when no offline DNS server is configured).

```
ze resolve dns --server 9.9.9.9 a example.com                                     # IPv4 address records
ze resolve dns --server 9.9.9.9 aaaa example.com                                  # IPv6 address records
ze resolve dns --server 9.9.9.9 txt example.com                                   # TXT records
ze resolve dns --server 9.9.9.9 ptr 8.8.8.8                                       # Reverse DNS
ze resolve cymru --zone asn.cymru.com --dns-server 9.9.9.9 asn-name 13335         # ASN to org name
ze resolve peeringdb --url https://www.peeringdb.com max-prefix 13335             # IPv4/IPv6 prefix counts
ze resolve peeringdb --url https://www.peeringdb.com as-set 13335                 # Registered IRR AS-SETs
ze resolve irr --server whois.radb.net as-set AS-CLOUDFLARE                       # Expand AS-SET to member ASNs
ze resolve irr --server whois.radb.net prefix AS-CLOUDFLARE                       # Lookup announced prefixes
ze resolve rir 15169                                                              # Which registry holds an AS number (offline table)
```

| Flag | Subcommand | Purpose |
|------|------------|---------|
| `--server <ip[:port]>` | dns | DNS server IP address to ask (hostnames are refused). Falls back to `--system-name-server` > `ze.system.name-server` / `ZE_SYSTEM_NAME_SERVER` > local `ze.conf` when omitted |
| `--server <host>` | irr | Whois server to query (for example `whois.radb.net`). Required; hostnames resolve through Ze's offline DNS server |
| `--zone <domain>` | cymru | DNS zone for ASN/origin TXT queries (for example `asn.cymru.com`). Required |
| `--dns-server <ip[:port]>` | cymru | DNS server IP address for TXT queries (hostnames are refused). Falls back to `--system-name-server` > `ze.system.name-server` / `ZE_SYSTEM_NAME_SERVER` > local `ze.conf` when omitted |
| `--url <url>` | peeringdb | PeeringDB API base URL (for example `https://www.peeringdb.com`). Required; hostnames resolve through Ze's offline DNS server <!-- source: internal/component/resolve/cli/main.go -- Run --> <!-- source: internal/component/resolve/cli/offline_dns.go -- ResolveOfflineNameServers, ValidateServerIPFlag --> <!-- source: internal/component/resolve/cli/cmd_cymru.go -- cmdCymru --> <!-- source: internal/component/resolve/cli/cmd_irr.go -- cmdIRR --> <!-- source: internal/component/resolve/cli/cmd_peeringdb.go -- cmdPeeringDB --> |

### le perf

BGP propagation latency benchmark tool, run by the development tool `le`.

<!-- source: internal/perf/cli/register.go -- perf CLI entry point -->

`le perf send` runs one benchmark against a DUT, `le perf compare` compares
result files, and `le perf track` follows the history.
<!-- source: internal/le/perf/actions.go -- programVerbs -->

```
./le perf <command> [flags]
```

| Command | Purpose |
|---------|---------|
| `send` | Run benchmark against a BGP DUT |
| `report` | Generate comparison report from result files |
| `track` | Track performance history and detect regressions |

#### le perf send

Run a BGP propagation benchmark against a device under test (DUT). Establishes
sender and receiver sessions with the DUT, injects routes from the sender, and
measures how quickly they propagate through to the receiver.

<!-- source: internal/perf/cli/cmd_run.go -- run subcommand -->

```
./le perf send --dut-addr 172.31.0.2 --dut-asn 65000
./le perf send --dut-addr 172.31.0.5 --dut-asn 65000 --dut-name gobgp --routes 10000 --json
./le perf send --dut-addr 172.31.0.2 --dut-asn 65000 --family ipv6/unicast
./le perf send --dut-addr 172.31.0.2 --dut-asn 65000 --force-mp --repeat 10
```

**DUT flags:**

| Flag | Type | Default | Purpose |
|------|------|---------|---------|
| `--dut-addr` | string | (required) | DUT BGP address |
| `--dut-port` | int | 179 | DUT BGP port |
| `--dut-asn` | int | (required) | DUT autonomous system number |
| `--dut-name` | string | `unknown` | DUT implementation name (appears in results) |
| `--dut-version` | string | | DUT version string |

**Sender/receiver flags:**

| Flag | Type | Default | Purpose |
|------|------|---------|---------|
| `--sender-addr` | string | `127.0.0.1` | Sender local address |
| `--sender-asn` | int | `65001` | Sender autonomous system number |
| `--sender-port` | int | `0` | DUT port for sender (0 = use `--dut-port`) |
| `--receiver-addr` | string | `127.0.0.2` | Receiver local address |
| `--receiver-asn` | int | `65002` | Receiver autonomous system number |
| `--receiver-port` | int | `0` | DUT port for receiver (0 = use `--dut-port`) |

**Benchmark flags:**

| Flag | Type | Default | Purpose |
|------|------|---------|---------|
| `--routes` | int | `1000` | Number of routes to inject |
| `--family` | string | `ipv4/unicast` | Address family (`ipv4/unicast` or `ipv6/unicast`) |
| `--force-mp` | bool | `false` | Force MP_REACH_NLRI for IPv4 unicast |
| `--seed` | uint64 | `0` | Deterministic seed (0 = random) |
| `--warmup` | duration | `2s` | Warmup delay after session establishment |
| `--connect-timeout` | duration | `10s` | TCP connection timeout |
| `--duration` | duration | `60s` | Maximum time to wait for convergence per iteration |
| `--sender-first` | bool | `false` | Connect the sender before the receiver: the result records `"pass": "rib-propagation"` instead of `"pass": "live-forwarding"` |

**Iteration flags:**

| Flag | Type | Default | Purpose |
|------|------|---------|---------|
| `--repeat` | int | `5` | Number of benchmark iterations |
| `--warmup-runs` | int | `1` | Warmup iterations (discarded from results) |
| `--iter-delay` | duration | `3s` | Delay between iterations |
| `--reconnect-wait` | duration | `0` | How long to keep dialing a DUT that closes a new connection before sending its OPEN, as a DUT holding the peer idle after the previous iteration's reset does (OpenBGPD). `0` fails the run at the first such close |
| `--batch-size` | int | `0` | Prefixes per UPDATE (`0` = as many as fit in a 4096-byte message, `1` = one prefix per UPDATE) |

**Output flags:**

| Flag | Type | Default | Purpose |
|------|------|---------|---------|
| `--json` | bool | `false` | JSON output |
| `--output` | string | | Output file path (implies `--json`) |

Every result JSON carries a `pass` field naming the pass it measured,
`live-forwarding` or `rib-propagation` ([Passes](../benchmarking/index.md#passes)).

<!-- source: internal/perf/result.go -- Pass -->

Exit codes: 0 = success, 1 = error (missing flags, validation failure, benchmark failure).

#### le perf compare

Generate a comparison report from one or more result JSON files.

<!-- source: internal/perf/cli/cmd_report.go -- report subcommand -->

```
./le perf compare result-ze.json result-gobgp.json
./le perf compare --html result-ze.json result-gobgp.json > report.html
```

| Flag | Type | Default | Purpose |
|------|------|---------|---------|
| `--md` | bool | `true` | Markdown output |
| `--html` | bool | `false` | HTML output (overrides `--md`) |
| `--doc` | bool | `false` | Full performance.md document with disclaimers and methodology (overrides `--html` and `--md`) |

Reads result JSON files produced by `le perf send --json` and generates a
side-by-side comparison table. It keeps the newest result per DUT, family,
force-mp and pass, so the `live-forwarding` and `rib-propagation` results of
one DUT render as two rows, each naming its pass in the Pass column; in HTML
each chart bar is labelled with the DUT and the pass. A result with no `pass`
field reads `not recorded` in that column and displaces neither pass. A file
whose `pass` names no known pass is refused with the file name, the value and
the accepted values, and the command exits 1.

All raw rows are validated before latest-sample selection and before any report
byte is written. Nonzero `routes-lost`, or missing/null `convergence-ms`, refuses
the whole comparison with the source file and measurement identity. A measured
explicit zero is valid. Older lossy duplicates are not silently discarded.
There is no JSON comparison format: raw result JSON remains diagnostic evidence,
including loss. Stdout write errors fail the command without rolling back bytes
already written; shell redirection itself may truncate a destination first.

<!-- source: internal/perf/report/markdown.go -- latestComparisonResults -->

#### le perf track

Track performance history and detect regressions from an NDJSON file.

<!-- source: internal/perf/cli/cmd_track.go -- track subcommand -->

```
./le perf track history.ndjson
./le perf track --check history.ndjson
./le perf track --html history.ndjson > trend.html
./le perf track --check --threshold-convergence 15 history.ndjson
```

| Flag | Type | Default | Purpose |
|------|------|---------|---------|
| `--md` | bool | `true` | Markdown output |
| `--html` | bool | `false` | HTML output (overrides `--md`) |
| `--check` | bool | `false` | Compare the newest two runs (exit 1 on a regression, or with fewer than two runs) |
| `--last` | int | `0` | Only consider last N entries (0 = all) |
| `--threshold-convergence` | int | `20` | Convergence regression threshold (%) |
| `--threshold-throughput` | int | `20` | Throughput regression threshold (%) |
| `--threshold-p99` | int | `30` | P99 latency regression threshold (%) |

<!-- source: internal/perf/regression.go -- regression detection thresholds -->

Exit codes: 0 = no regression (or report mode), 1 = regression detected or error.

Every history row is validated before `--last` filters the window, including in
`--check` mode. Nonzero loss or missing/null convergence anywhere in the input
refuses with the history file and row identity before report output; explicit
zero convergence remains valid.

---

## Runtime Commands

Commands sent to the running daemon. Access through three entry points:

| Entry | Access | Usage |
|-------|--------|-------|
| `ze cli` | Full (interactive) | Exploration, monitoring |
| `ze show <cmd>` | Read-only | Scripting, dashboards |

**Note:** Some `ze show` subcommands run locally without a daemon (version,
bgp decode/encode, env, schema, yang, completion). These are dispatched
via local handlers before attempting SSH connection. The daemon serves the
same commands to SSH, the web, MCP, REST and gRPC, through the same handler
or, for `show version`, `show ping` and `show interface`, through an RPC that
calls the same producer, so the answer is the one `ze <verb>` prints.

`ze cli` accepts `-c <command>` for single-shot execution and
`--format <format>`. The flag has no default of its own. A command that names no
format is rendered in the configured default, the `environment cli format
default` leaf. A format pipe inside the command wins over the flag, so
`ze cli -c "show bgp peer | json compact"` prints JSON.
<!-- source: internal/component/cli/client/main.go -- Run, commandWithFormat -->
<!-- source: internal/component/command/pipe.go -- HasFormatPipe -->

### Peer Selector

To see the peer named `upstream1`, use `show bgp peer | limit name upstream1`.
To see routes from that peer, use `show rib bgp | limit peer upstream1`.
The table lists the selectors for `show rib bgp | limit peer`.
For filters on the peer list, see [show bgp peer](#show-bgp-peer).
<!-- source: internal/component/bgp/plugins/cmd/peer/peer.go -- registerBgpPeerPipes -->
<!-- source: internal/component/bgp/plugins/rib/rib_peer_name.go -- selectsPeer -->

| Selector | Example | Description |
|----------|---------|-------------|
| `*` | `*` | All peers |
| Name | `upstream1` | By configured peer name, compared exactly: the config holds `edge-A` and `edge-a` as two peers, so a name in another case selects the other peer, in every command and view (`show bgp peer`, `show rib bgp`, `\| adj-rib-in`, `\| pre-policy`). A peer configured without a name is selected by no name, and by every `!<name>` <!-- source: internal/core/selector/selector.go -- MatchesPeerName --> |
| IP address | `10.0.0.1` | By peer IP |
| Address list | `10.0.0.1,10.0.0.2` | Peers at either address |
| ASN | `as65001` | By remote ASN, case-insensitive (matches all peers with that ASN) |
| Glob | `192.168.*.*` | Pattern match |
| Exclusion | `!10.0.0.1` | All except this peer |
| ASN exclusion | `!as65001` | All except peers with this ASN |
<!-- source: internal/core/selector/selector.go -- Parse, parsePositive -->
<!-- source: internal/component/bgp/plugins/rib/rib_peer_name.go -- selectsPeer -->

### Peer Commands

| Command | Access | Purpose |
|---------|--------|---------|
| `show bgp` | read-only | The whole BGP data: the router figures, the peer counts, the RIB figures, and every configured peer's row under `peers` <!-- source: internal/component/bgp/plugins/cmd/peer/summary.go -- buildBgpOverviewResponse --> |
| `show bgp \| summary` | read-only | The speaker header (router id, local AS, table version, RIB entries, and the peers configured, established, down and administratively down) above a compact table of every configured peer, with its administrative-down marking, flap count and last error <!-- source: internal/component/bgp/plugins/cmd/peer/summary.go -- buildBgpSummaryResponse --> |
| `show bgp \| status` | read-only | The health check over every configured peer: `peers-configured`, `peers-established`, `peers-down`, `peers-admin-down`, `healthy`, and one row per peer with `up-down` <!-- source: internal/component/bgp/plugins/cmd/peer/health.go -- buildBgpStatusResponse --> |
| `show bgp peer` | read-only | The peer rows as a list, each with `name` and `address` and every detail field (configuration, state, counters, `routes-received`, `routes-accepted`, `routes-sent`, `prefix-updated` date, `doctor-bgp-prefix-stale` warning). Narrow with `\| limit name <name>`, `\| limit ip <address>`, `\| limit asn <number>` or `\| limit family <afi/safi>`. A dynamic peer whose OPEN has not arrived has no AS yet, so its row omits `remote-as` rather than showing AS 0. Plugins see only the peers their `cli:show bgp peer` bus grant admits. Operators see all matching peers. <!-- source: internal/component/bgp/plugins/cmd/peer/peer.go -- registerBgpPeerPipes, setRemoteAS, addPeerDetailFields; internal/component/bgp/plugins/cmd/peer/session_facts.go -- selectPeerEntries --> |
| `show bgp peer \| limit asn <number>` | read-only | Select all peers in the specified remote AS. <!-- source: internal/component/bgp/plugins/cmd/peer/peer.go -- registerBgpPeerPipes, peerLimitSelectors --> |
| `show bgp peer \| limit ip <address>` | read-only | Select peers by remote address, address list or IPv4 pattern. <!-- source: internal/component/bgp/plugins/cmd/peer/peer.go -- registerBgpPeerPipes, peerLimitSelectors --> |
| `show bgp peer \| limit name <name> \| session-facts` | read-only | Deterministically ordered (`address`, `configured-port`, `canonical-path`) neutral per-session peer projection joining live peers with authorized configured-only static peers, carrying configured/remote OPEN facts, directional ADD-PATH, selected-session message counts, and validated receive-boundary prefix counts while omitting authentication secrets <!-- source: internal/component/bgp/plugins/cmd/peer/session_facts.go -- selectPeerEntries, buildSessionFactsResponse --> |
| `show bgp peer \| limit name <name> \| capabilities` | read-only | Short for `\| select name address state capabilities`: the `capabilities` branch of each matched peer's row (omit `\| limit name` for all peers) <!-- source: internal/component/bgp/plugins/cmd/peer/peer.go -- registerBgpPeerPipes --> |
| `show bgp peer \| limit name <name> \| statistics` | read-only | Short for `\| select name address remote-as state up-down statistics`: each matched peer's update statistics with rates (omit `\| limit name` for all peers) |
| `show bgp peer \| limit name <name> \| history` | read-only | FSM transition history across matched peers (also `\| get history`). Omit `\| limit name` for all peers. |
| `show bgp peer \| limit family <afi/safi>` | read-only | Select peers configured for the registered family, including down sessions. Each row carries `family-negotiated`, which says whether the session negotiated it |
| `show bgp update-delay` | read-only | The startup convergence hold of the default network instance: whether Ze is withholding its first advertisement there, which condition ended a hold that has finished (`converged`, `establish-wait`, `max-delay`, `selection-not-reported`), and how many of the expected peers have converged. While Ze still selects its routes, it answers `holding` true with every expected peer converged. `max-delay-default` is true when Ze holds after a restart although no `max-delay` is written. `show network instance blue bgp update-delay` answers the hold of the instance `blue`. Read it when a speaker has come up and advertised nothing: it separates a working hold from a wedged daemon <!-- source: internal/component/bgp/plugins/cmd/peer/update_delay.go -- handleBgpUpdateDelay --> |
| `request peer <sel> pause` | write | Pause read loop (flow control) |
| `request peer <sel> resume` | write | Resume read loop |
| `request peer <sel> teardown <cease-subcode> [<message>]` | write | Graceful close with a Cease NOTIFICATION; every word after the subcode is the RFC 9003 Shutdown Communication |
| `request peer <sel> notify <code> <subcode> [<text>]` | write | Close one peer's session with a NOTIFICATION of exactly that error code and subcode (each 0 to 255, assigned or not). The text, as UTF-8, is the RFC 9003 Shutdown Communication under Cease 2 and 4 and the Data field under every other pair; no text sends no Data. A text that does not fit is refused and the session stays up: more than 128 octets under Cease 2 and 4 (RFC 9003 Section 3, as Ze cannot know the peer takes 255), more than 4075 octets otherwise, or text that is not valid UTF-8. Every word after the subcode is the text, so a text can hold the words `code`, `subcode`, `text` or `hex`; a text whose first word is `text` or `hex` is typed after the keyword `text`. The keyword form `notify code <code> subcode <subcode> [text <text> \| hex <octets>]` is the same command, and the one MCP and the web form send. One specific peer only <!-- source: internal/component/bgp/plugins/cmd/peer/notify.go -- handlePeerNotify; internal/component/bgp/message/notification.go -- BuildTeardownData --> |
| `request peer <sel> notify <code> <subcode> hex <octets>` | write | The same, with the Data field given verbatim as one word of hexadecimal digits, two per octet (`request peer 192.0.2.1 notify 6 2 hex 0474657374`). Ze sends the octets as they are, with no encoding and no check of their content, so the form can test how a peer handles a malformed Data field. More than 4075 octets (8150 digits), an odd number of digits, or a character other than 0-9, a-f or A-F is refused and the session stays up. The ExaBGP bridge sends this form for `teardown` <!-- source: internal/component/bgp/plugins/cmd/peer/notify.go -- notifyData --> |
| `request peer <sel> disable [<message>]` | write | Hold the peer administratively down: a running session closes with Cease subcode 2 (Administrative Shutdown) carrying the words after `disable` as the RFC 9003 Shutdown Communication, and ze opens no session and answers an inbound connection with Cease subcode 5 until `enable`. It overrides the config `shutdown` container until a commit adds or removes that container <!-- source: internal/component/bgp/plugins/cmd/peer/admin.go -- disable handler; internal/component/bgp/reactor/peer_admin.go -- Peer.Disable --> |
| `request peer <sel> enable` | write | Release the hold of `disable` or of the config `shutdown` container; the peer connects straight away. Takes no argument <!-- source: internal/component/bgp/reactor/peer_admin.go -- Peer.Enable --> |
| `request peer <sel> flush` | write | Block until all queued updates for peer are on the wire <!-- source: internal/component/bgp/plugins/cmd/peer/peer.go -- peer command handlers; internal/component/bgp/plugins/cmd/peer/yang/ze-peer-cmd.yang --> |

The `| capabilities` and `| statistics` pipes on `show bgp peer` select
fields from each peer row that matches all limits. The answer is a list
even when only one peer matches.

```json
[{"name": "edge1", "address": "192.0.2.1", "state": "idle",
  "capabilities": {"negotiation-complete": false, … }}]
```
<!-- source: internal/component/bgp/plugins/cmd/peer/peer.go -- registerBgpPeerPipes, buildPeerCapabilitiesBranch -->

Once the session negotiates, the `capabilities` branch of a peer row adds the
negotiated `families`, and `add-path` and `graceful-restart` when negotiated.

The `capabilities` branch carries `paths-limit` when the session negotiated
PATHS-LIMIT (capability 76) for a family that also negotiated ADD-PATH. The
`send` map holds the limit the peer advertised, which caps the number of paths
Ze announces to that peer for each prefix. The `receive` map holds the limit Ze
advertised, which is what Ze asked the peer for. A family with ADD-PATH and no
limit is in neither map, because no limit is not a limit of zero.
<!-- source: internal/component/bgp/plugins/cmd/peer/fields.go -- addPathsLimitFields -->

When a peer advertised a valid FQDN capability (code 73,
`draft-walton-bgp-hostname-capability`), `show bgp peer` includes its
`hostname` and/or `domain` on the peer row, and the row's `capabilities` branch
(`capabilities.fqdn`, which `show bgp peer | capabilities` selects) carries the
same fields under `fqdn`. Empty halves and absent
capabilities are omitted, and strings containing invalid UTF-8 or control
characters are withheld.
<!-- source: internal/component/bgp/plugins/cmd/peer/fields.go -- addPeerFQDNRowFields, addFQDNFields -->

Every answer of `show bgp peer` is the list of rows, so
`show bgp peer | statistics | count` counts the matched peers whether a router
has one peer or many. A script that reads one peer reads the first element of
the list.
<!-- source: internal/component/bgp/plugins/cmd/peer/summary.go -- handleBgpPeers -->

Peer rows come in ascending order of peer address and port. This holds for every
command that reads the reactor's peer table, `show bgp`, `show bgp peer`,
`show bgp | status` and these two included. The order was the Go map order until 2026-08, so `| first 1`
answered a different peer on each call.
<!-- source: internal/component/bgp/reactor/reactor_api.go -- reactorAPIAdapter.Peers -->

Every BGP verb in this section supports a named
[network instance](../network-instances/index.md#bgp-in-a-network-instance) by placing
`network instance <name>` immediately after the verb: `show network instance red bgp ...`,
`request network instance red peer 192.0.2.2 teardown 4`,
`clear network instance red bgp rib out 192.0.2.2`,
`monitor network instance red bgp`,
`update network instance red bgp peer 192.0.2.2 prefix`,
`create network instance red bgp peer ...`, and
`delete network instance red bgp peer ...`. Bare commands act on the default instance.
<!-- source: internal/component/bgp/plugins/cmd/peer/instance.go -- effectiveInstance -->
<!-- source: internal/component/command/instance_line.go -- SplitInstance, AnswersInInstance -->

### Policy Inspection and Test (Dry-Run)

| Command | Access | Purpose |
|---------|--------|---------|
| `show policy list` | read-only | List registered filter types, configured `statement` instances (rule count and `default`), and match lists (`prefix-list`, `as-path-list`, `community-match`) |
| `show policy chain [import\|export] \| limit peer <sel>` | read-only | Show the effective import/export filter chain for matching peers, annotating configured `statement` members |
| `show policy test export update <HEX> \| limit peer <sel>` | read-only | Dry-run the peer's configured export chain against a BGP UPDATE |
| `show policy test export route-kind local update <HEX> \| limit peer <sel>` | read-only | Predict export of a local announcement instead of the default learned route |
| `show policy test import update <HEX> \| limit peer <sel>` | read-only | Dry-run the peer's configured import chain against a BGP UPDATE |
| `show policy test export filter <NAME> update <HEX> \| limit peer <sel>` | read-only | Dry-run a single named filter against a BGP UPDATE |

The direction (`import`/`export`), optional `filter <NAME>`, and `update <HEX>` sit on the command path, and the peer selector narrows after the pipe (`| limit peer <sel>`).

`<HEX>` is a hex-encoded full BGP UPDATE message (including the 19-byte header). The `0x` prefix is optional.

Optional: `source-asn4 false` to paste an UPDATE as received over a two-octet session (default: ASN4). The dry-run first merges its AS4_PATH and AS4_AGGREGATOR into the four-octet form, as the live import does (RFC 6793 Section 4.2.3), and explains that route, which is the one the filters see.

On export, `route-kind learned` is the default and `route-kind local` predicts
a local announcement. The result reports `simulated-route-kind`. A resolved
explicit role keeps its default for either choice, identified by
`role-default: true`. The choice is read-only and authorizes no live route.
Import refuses this argument; unknown values are also refused. Without an
export policy, an internal destination rejects learned routes and permits
local routes, while an external destination rejects both. An internal
learned-route rejection reports `policy.final-source: learned-export-policy`.

Output is structured JSON with fields: `direction`, `peer`, `action` (accept/reject/modify/undetermined), `trace` (per-filter decisions), `text-before`, `text-after`, `changed-attrs`, `wire-changes` (the wire-level attribute operations the chain applies, such as `AS_PATH set`, which `text-before` and `text-after` cannot show), and optional `groups` when a multi-prefix UPDATE splits across statement rules.

For each `statement` member in `trace`, an optional `rules` array records each evaluated rule (`statement`, `rule`, `matched`, `action`, optional `delta`, and `prefix` when evaluated per prefix). When a packed multi-prefix UPDATE splits across rules with distinct attribute deltas or mixed accept/deny outcomes, `groups` lists each resulting prefix group (`prefixes`, `verdict`, `text-after`, and `wire-changes`) including any denied group (`verdict: "deny"`). An export dry-run toward an internal peer lists no `AS_PATH` operation, because the export chain applies no `as-path-prepend` or `remove-private` toward one (RFC 4271 Section 5.1.2).
<!-- source: internal/component/cmd/show/show_policy.go -- handleShowPolicyList, collectPolicyInstances -->
<!-- source: internal/component/bgp/plugins/cmd/policy/handler.go -- handleShowPolicyChain, handleShowPolicyTest -->
<!-- source: internal/component/bgp/reactor/policy_dryrun_library.go -- traceLibraryChain, renderDryRunSplitGroups -->

If the dry-run discards AS4_PATH during reconstruction, `reason` gives the
cause and the route text shows the encoded AS_PATH. An attribute the display
had to omit is also named in `reason`. The policy decision appears in `action`.

If the remote AS is unresolved, `action` is `undetermined` and `reason` tells you
to wait for establishment and repeat `show policy test`. No filter executes,
including a single-filter override. Trace and text are empty, with no wire
changes. For a known EBGP session, an absent direction has a rejecting final.
`policy` reports the simulated route class's effective final:
`final-source: rfc8212` marks the RFC 8212 default reject on an EBGP direction
with no policy, and `undetermined` an absent direction whose session type is not
known yet.
<!-- source: internal/component/bgp/reactor/policy_dryrun.go -- PolicyDryRun -->

The chain `show policy chain` and `show policy test` read is the peer's
effective chain, so it carries the members a plugin inserted as well as the
ones the operator named: on a peer with an RFC 9234 role, the upstream check
`bgp-role:upstream-asn` appears in the import chain of a `provider`, `peer` or
`rs` session and in the export chain of a `peer` or `rs-client` session
([BGP roles](../bgp-role/index.md), "The Upstream Check a Role Inserts").
<!-- source: internal/component/bgp/plugins/cmd/policy/handler.go -- toPolicyChain -->
<!-- source: internal/component/bgp/config/filter_insertion.go -- insertForPeer -->

`text-before` and `text-after` name every attribute the UPDATE carries. Five of
those names first appeared on 2026-09-04: `origin`, `med`, `local-preference`,
`atomic-aggregate` and `cluster-list`. The renderer named a Go type no parser
built for each of them, so the dry-run output was silent about all five.

This command does not forward routes, update the RIB, populate cache, or mutate peer state.
<!-- source: internal/component/bgp/plugins/cmd/policy/handler.go -- handleShowPolicyTest -->

### Set Commands

| Command | Access | Purpose |
|---------|--------|---------|
| `set system file-descriptors <N\|max>` | write | Raise process FD soft limit (Linux only; `max` sets to hard limit) |

#### Peer Config Keys

Config keys are parsed from the YANG `peer-fields` schema via `ParseInlineArgs`. Container prefixes (`remote`, `local`) scope sub-keys. The parser walks the YANG tree to determine how many tokens each field consumes (leaf = name + value, container = name + recurse into children).

| Key | Value | Required | Description |
|-----|-------|----------|-------------|
| `remote ip` | IP address | Yes | Peer remote IP address |
| `remote as` | ASN (uint32) | Yes | Peer AS number |
| `local as` | ASN (uint32) | No | Local AS override |
| `local ip` | IP address | No | Local IP for this session |
| `router-id` | IPv4 address | No | Router ID override |
| `timer hold-time` | seconds (0-86400) | No | Hold time (default: 90) |
| `timer connect-retry` | seconds | No | Dynamic peers only: how long Ze keeps a disconnected dynamic peer (default: 120). It does not change how a configured peer reconnects |
| `remote connect` | true/false | No | Initiate outbound connections (default: true) |
| `local accept` | true/false | No | Accept inbound connections (default: true) |
| `description` | text | No | Peer description |
| `link-local` | IPv6 address | No | Link-local next-hop |
| `port` | 1-65535 | No | Per-peer listen port |
| `group-updates` | enable/disable | No | UPDATE grouping |

<!-- source: internal/component/config/setparser_inline.go -- ParseInlineArgs YANG-driven parser -->
<!-- source: internal/component/config/setparser.go -- parseSet structural-only commands -->
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- grouping peer-fields, the source of every key in this table -->
<!-- source: internal/component/plugin/types_bgp.go -- AddDynamicPeer, which takes the parsed peer-fields tree -->

### Create Commands

| Command | Access | Purpose |
|---------|--------|---------|
| `create bgp peer <address> asn <asn> local-address <ip\|auto> [...]` | write | Add a peer to the running daemon <!-- source: internal/component/bgp/plugins/cmd/peer/create.go -- handleBgpPeerCreate --> |

The peer address comes first, and `asn` and `local-address` are required.
`local-address` accepts an IP address of this router or `auto` (letting the
operating system choose); `0.0.0.0`, `::`, `::0` and `::ffff:0:0` are refused
when `accept` is `false`. The rest are optional: `local-as`, `router-id`,
`receive-hold-time`, `send-hold-time`, `connect-retry`, `connect`, `accept`,
`family`, `graceful-restart`, `group-updates` and `endpoint`. `family` and
`endpoint` each take a comma-separated list. A keyword the command does not take
is refused by name, and so is a value it cannot use.

An address inside the range of a running dynamic group is refused: it belongs to
the peer or to the group, never to both. For the same reason, a commit or a
reload that brings a range over the address of a peer created here is refused,
and the peer keeps its session. A revert of a confirmed commit is not refused:
when the range it brings back contains the address, Ze removes the peer and logs
`doctor-bgp-created-peer-removed` with the command that creates it again. The
peer stays removed until you run that command, which Ze accepts once the range
leaves the address out. Add the options the peer was created with.
<!-- source: internal/component/bgp/reactor/created_peer_in_range.go -- createdPeerInRangeLocked, refuseRangesOverCreatedPeersLocked, yieldCreatedPeersLocked -->

The peer lives in the running daemon. The running configuration carries it, and
the configuration FILE does not, so `show config` does not carry it. A commit or
a reload whose configuration does not declare the peer keeps it running, with its
session and its routes; one that declares it, by its name or its address, makes
it a configured peer from then on. `delete bgp peer` is how it leaves: it takes
the peer out of the running daemon and out of the running configuration, and
leaves the file on disk alone.
<!-- source: internal/component/bgp/reactor/reactor_api.go -- ReloadRunning, SetConfigTree -->

`update bgp config` is what makes either change permanent. It writes the running
peer set into the file: a peer created here is added to it, and a peer the file
declares that `delete bgp peer` removed is taken out of it.
<!-- source: internal/component/bgp/plugins/cmd/peer/save.go -- handleBgpPeerSave -->

### Del Commands

| Command | Access | Purpose |
|---------|--------|---------|
| `delete bgp peer <sel>` | write | Remove peer <!-- source: internal/component/bgp/plugins/cmd/peer/peer.go -- handleBgpPeerDelete --> |

### Route Injection

```
send bgp <sel> update text <attrs> (nlri | mp <family>) <op> <prefixes>
send bgp <sel> update hex <hex-data>
send bgp <sel> update b64 <b64-data>
send bgp <sel> raw <hex|b64> <data> [type <type>]
```

Raw UPDATEs, whether supplied as a complete packet or with `type update`, obey
the destination's export final. An absent EBGP export policy blocks announcements;
an absent IBGP policy still accepts. A rejecting final preserves explicit
withdrawals and EOR, and removes announcements from mixed UPDATEs. Opaque bytes
that cannot be proved safe, including a control packet followed by an UPDATE,
are suppressed when export rejects. A complete, recognized non-UPDATE control
packet is unaffected. Raw AS_SET diagnostics remain available when export accepts.
<!-- source: internal/component/bgp/reactor/session_write.go -- writeUpdateBody, SendRawMessage, rawControlPacket -->

On-demand origination, tracked by tag so a later withdraw can name it:

```
send bgp <sel> unicast <prefix> [next-hop <address>] [community <value> ...] [tag <key> <value>] [for <duration>]
send bgp <sel> blackhole <prefix> [tag <key> <value>] [for <duration>]
send bgp <sel> flowspec <match components> (community <value>|rate-limit <bytes-per-second>|discard) [tag <key> <value>] [for <duration>]
send bgp <sel> withdraw tag <key> [value <value>]
send bgp <sel> withdraw id <id>
send bgp <sel> withdraw all
```

A flowspec rule takes exactly one action, and `ze send bgp flowspec help` lists
the seventeen match components. A word that no option claims is refused and
names that word, so `discard rate-limit 500` announces nothing.
<!-- source: internal/component/bgp/plugins/cmd/announce/yang/ze-cli-announce-cmd.yang -- announce-forms, withdraw-forms -->
<!-- source: internal/component/bgp/plugins/cmd/announce/announce.go -- parseTrailingOpts -->

`show announcements` lists what these commands originated and did not yet
withdraw, under `announcements`, with a `count`. Each row holds the `id` that
`withdraw id` takes, `tag-key`, `tag-value`, `family`, `selector`, `source` and
`created`. A row made with `for` also holds `expires`. Narrow the list with
`tag <key>`, `selector <sel>` or `family <afi/safi>`. The selector is compared as
text, so spell it as the announcement did:

```
show announcements tag maintenance family ipv4/unicast
```
<!-- source: internal/component/bgp/plugins/cmd/announce/announce.go -- handleShowAnnouncements -->
<!-- source: internal/component/bgp/plugins/cmd/announce/yang/ze-cli-announce-cmd.yang -- show announcements -->

Text format attributes:

| Attribute | Syntax |
|-----------|--------|
| `origin` | `origin igp` / `egp` / `incomplete` |
| `nhop` | `nhop 192.168.1.1` or `nhop self` |
| `med` | `med 100` |
| `local-preference` | `local-preference 200` |
| `as-path` | `as-path [ 65001 65002 ]` |
| `community` | `community [ 65000:100 no-export ]` |
| `large-community` | `large-community [ 65000:1:1 ]` |
| `extended-community` | `extended-community [ rt:65000:100 ]` |

NLRI operations: `nlri add <prefixes>`, `nlri del <prefixes>` and `nlri eor` for IPv4
unicast; `mp <family> add <prefixes>`, `mp <family> del <prefixes>` and
`mp <family> eor` for every other family.
<!-- source: internal/component/bgp/plugins/cmd/update/ -- update text/hex/b64 parsing; internal/component/bgp/plugins/cmd/raw/ -- raw message injection -->

### RIB Commands

| Command | Access | Purpose |
|---------|--------|---------|
| `show rib bgp \| status` | read-only | RIB status (`peers`, `routes-in`, `routes-out`, `stale-routes`, and row arrays `route-counts[]`, `route-counts-by-owner[]`, `gr-state[]`), counted over the routes the operations before it select. `\| limit family` scopes the table counts, under `\| best` too; any other `\| limit` key, a scope (`\| received`), `\| first`, `\| last` or `\| match` narrows them to the selected routes, so `show rib bgp \| limit exact 10.0.0.0/8 \| status` counts that prefix's routes and the peers holding them, without the table facts (`rib-entries`, `table-version`). `\| status` is the last operation the RIB is handed: a catalog operation after it works on the counts (`show rib bgp \| status \| where peer == edge1`), a route operation or a `\| limit` there is refused with the line that runs it first (`show rib bgp \| received \| status`), and a view of the RIB's own (`\| totals`, `\| histogram`, `\| graph`) with that view alone <!-- source: internal/component/bgp/plugins/rib/rib_pipeline_status.go -- statusPipeline, walkedStatusAnswer, viewNotLastRefusal --> <!-- source: internal/component/command/pipe_partition.go -- partitionPipeChainWith, lateOperationRefusal --> |
| `show rib bgp \| summary` | read-only | Compact RIB totals with no route rows, narrowed as `\| status` is |
| `show rib bgp` | read-only | Stream BGP received routes in the unified `show rib` envelope (`routes`, `routes-total`, `prefixes-total`, `routes-selected`), with the fourteen core keys at top level and BGP route metadata + path attributes under `attributes` |
| `show rib bgp \| pre-policy` | read-only | Show the original routes retained by `bgp pre-policy-rib`. Use `\| limit peer`, `\| limit asn`, `\| limit family`, or `\| limit exact` before the view to select routes. `\| limit peer` takes every peer selector form (a name, an address, a comma-separated list, a glob such as `192.0.2.*`, `as<N>`, and their `!` exclusions), and `\| limit asn <N>` selects the sessions whose negotiated remote AS is N, as in the Adj-RIB-In; a line selects its peers once. `selection-totals` counts the retained destinations and paths for that selection, and `coverage` reports which snapshots are complete. <!-- source: internal/component/bgp/plugins/adj_rib_in/pre_policy_view.go -- show, readPrePolicySelection --> <!-- source: internal/component/bgp/plugins/adj_rib_in/rib_commands.go -- admitsPeer, readPeerLimit --> |
| `show rib bgp \| received` | read-only | Stream received routes only (default scope of `show rib bgp`). Each row carries `age`, the whole seconds since the route's stored attributes last changed: an equal re-announcement keeps it growing, and a daemon restart starts every route again <!-- source: internal/component/bgp/plugins/rib/rib_route_age.go -- writeRouteAge --> |
| `show rib bgp \| advertised` | read-only | Stream advertised routes only |
| `show rib bgp \| limit family <family> \| candidates` | read-only | Show accepted paths and locally originated contributions for the family, with `\| limit exact` for one prefix or `\| limit covering` for an address. Local rows identify the destination peer and receipt of the origination. |
| `show rib bgp \| limit exact <prefix> \| recursive` | read-only | Show available paths and provenance (`advertised-peers`, `learned-best-path`, source metadata) for one prefix. Use `\| limit covering <address> \| recursive` for the longest match per selected family. |
| `show rib bgp \| limit family <family> \| totals` | read-only | Count routes, distinct prefixes, and selected routes (`ribrows.Totals`) after applying the preceding RIB filters. A prefix can have several paths, including paths with different ADD-PATH IDs. <!-- source: internal/component/bgp/plugins/rib/rib_pipeline_totals.go -- totalsTerminal, appendItemDestination --> |
| `show rib bgp \| limit peer <selector>` | read-only | Stream routes for one peer selector |
| `show rib bgp \| limit asn <asn>` | read-only | Stream the routes learned from the peers whose remote AS is the number (plain or dotted). It selects the same peers as `\| limit peer as<asn>`, and a line takes one of the two <!-- source: internal/component/bgp/plugins/rib/rib_peer_name.go -- selectsPeer, peerSelectorOfASN --> |
| `show rib bgp \| limit origin <igp\|egp\|incomplete>` | read-only | Narrow BGP routes by RFC 4271 ORIGIN attribute |
| `show rib bgp \| limit rpki <valid\|invalid\|not-found>` | read-only | Narrow BGP routes by RFC 6811 RPKI validation state |
| `show rib bgp \| limit stale <gr\|llgr>` | read-only | Narrow BGP routes to Graceful Restart (`gr`) or Long-Lived Graceful Restart (`llgr`) stale paths |
| `show rib bgp \| limit longest-match <address>` | read-only | Stream the received paths of the most specific prefix containing the address, taken over every selected peer, one prefix per family, each row carrying `selected`; no row when no route contains the address. Refused on advertised routes and on `show rib bgp \| best` <!-- source: internal/component/bgp/plugins/rib/rib_pipeline_covering.go -- longestMatchRead, resolveLongestMatch, refuseLongestMatchScope, longestMatchOnBestRefusal --> |
| `show rib bgp \| limit covering <address> \| received` | read-only | Stream the received routes whose prefix contains the address, most specific first within each peer. Refused on advertised routes and on `show rib bgp \| best` <!-- source: internal/component/bgp/plugins/rib/rib_pipeline_covering.go -- receivedWalk, refuseCoveringScope, coveringOnBestRefusal --> |
| `show rib bgp \| limit exact <prefix> \| received` | read-only | Stream the received routes of exactly that prefix, every ADD-PATH path of it, for example `show rib bgp \| limit exact 10.0.0.0/8 \| received`. `limit prefix` is a text filter that also matches longer prefixes sharing its leading text. Refused on advertised routes, on `show rib bgp \| best`, and beside `limit covering` <!-- source: internal/component/bgp/plugins/rib/rib_pipeline_covering.go -- receivedWalk, convertExactPrefix, refuseExactScope, exactOnBestRefusal, walkConflictRefusal --> |
| `show rib bgp \| limit path <pattern>` | read-only | Stream the routes whose AS path matches the pattern: AS numbers joined by commas, matched as a run anywhere in the path. `^` first ties the run to the start of the path and `$` last ties it to the end, so `limit path 65001$` lists the routes AS 65001 originates and `limit path ^65010,65001$` lists the routes whose path is exactly those two AS numbers. A `$` anywhere but directly after the last AS number is refused. `show rib bgp \| best` takes the same filter <!-- source: internal/core/bgp/aspathmatch/aspathmatch.go -- ParsePattern, Pattern.Matches --> |
| `show rib bgp \| limit regexp <expression>` | read-only | Match an RE2 expression against space-separated decimal ASNs. For example, `limit regexp _65001$` selects paths ending with AS 65001. Quote expressions containing whitespace or pipes |
| `show rib bgp \| cidr-only` | read-only | Select IPv4 unicast prefixes that differ from the natural /8, /16 or /24 mask for their address class |
| `show rib bgp \| limit community-list <name>` | read-only | Select retained candidates permitted by the named `policy community-match` list, using its ordered standard, extended or large community entries. Use `\| received` for accepted learned paths only. A name no `community-match` list holds is refused, listing the configured ones |
| `show rib bgp \| limit as-path-list <name>` | read-only | Select retained candidates permitted by the named `policy as-path-list`. Use `\| received` for accepted learned paths only. A name no `as-path-list` holds is refused, listing the configured ones |
| `show rib bgp \| best` | read-only | Best path and multipath siblings per prefix in the unified `routes` envelope (`selected: true`, `ecmp-paths`, `attributes.best`; combine with `\| reason` for RFC 4271 Section 9.1.2 selection explanation) |
| `show rib bgp \| hidden` | read-only | BGP paths excluded from candidacy (`hidden: true`, with `hidden-reason` such as `next-hop-unresolvable`, `srv6-sid-unresolvable`, `validation-ineligible`, `import-policy-denied`) |
| `show rib bgp \| ecmp` | read-only | Selected BGP equal-cost multipath rows (`ecmp-paths >= 2`, one row per member path) |
| `show rib bgp \| adj-rib-in` | read-only | Show raw Adj-RIB-In entries as a flat `routes[]` array holding `address` and `peer`. Each route includes `filtered` (`bool`) and, when import-filtered, `filter-step` naming the denying ingress step. Narrow it with `\| limit peer` (every peer selector form, `as<N>` and `!` exclusions included) or `\| limit asn <N>` (the peers whose observed remote AS is N, as `show rib bgp \| limit asn` selects in the RIB), and `\| limit family`, `prefix`, `exact` or `covering`; a line selects its peers once, so a second `\| limit peer` or `\| limit asn` is refused <!-- source: internal/component/bgp/plugins/adj_rib_in/rib_commands.go -- queryRoutes, parseAdjRIBInQueryPipes, admitsPeer, readPeerLimit --> |
| `show rib bgp \| adj-rib-in \| status` | read-only | Adj-RIB-In summary with `total-routes`, `filtered-routes`, `validation-decisions-dropped`, and per-peer `peers[]` count rows. The counts cover only the routes every `\| limit peer`, `asn`, `family`, `prefix`, `exact` and `covering` selects, so `show rib bgp \| limit exact 10.0.0.0/8 \| adj-rib-in \| status` counts that prefix's routes; every peer the peer limit admits keeps its row. A route operation (`\| first`, `\| match`, `\| count`) is refused <!-- source: internal/component/bgp/plugins/adj_rib_in/rib_commands.go -- queryStatus, status, adjRIBInStatusLimits --> |
| `clear bgp rib in <selector>` | write | Clear Adj-RIB-In for the peers the selector matches (`*` for all peers; the bare `clear bgp rib in` is refused) |
| `clear bgp rib out <selector> [family <family>]` | write | Regenerate and re-advertise Adj-RIB-Out (`*` for all peers; the bare `clear bgp rib out` is refused, and so is a selector other than `*` that matches no peer of that network instance). Each family is sent between a BoRR and an EoRR to a peer that negotiated Enhanced Route Refresh (RFC 7313). `family` limits the replay to one family, typed after its keyword: `clear bgp rib out * family ipv4/unicast`; a family with no keyword is refused. Before Ze has sent its End-of-RIB for a family, the refresh of that family is postponed: the answer lists the peer and the family under `postponed` with the reason and what ends the wait, and the routes follow the End-of-RIB. With `manual-eor` that is when the End-of-RIB is requested. A family with a route that Ze cannot send yet, because a route election has not decided it, is listed there too: its other routes are sent at once, and Ze offers that route again every second until the refresh is complete. A family is also listed there, at any time in a session, while Ze has not recorded every route that it sent before the refresh. When a record is still missing 10 seconds after the BoRR, Ze sends the routes it has and no EoRR, and logs it. It sends the whole refresh again when the record arrives. For a peer whose routes `bgp-rib` selects, the command only queues the refresh and lists nothing under `postponed`: the refresh waits in the same way. A route that export policy withdrew from the peer earlier on the session is offered again: it is sent and counted in `resent` if policy now permits it, and is in neither count if it stays withdrawn. When an export filter with `on-error reject` gives no answer about a route the peer holds, when such a route is refused or its recorded export input cannot be read, or when a BoRR or an EoRR could not be sent, the command serves every other peer and family and then answers an error that names the peer, the family and the reason, with the filter where one gave no answer. No EoRR leaves for that family, so that peer keeps the routes it was not sent again: repair the cause and run the command again for that peer and family. `request bgp reset peer-group soft out` gives such a peer the result `failed`, or `postponed`, with the same reason |
| `clear bgp rib advertised <selector> [family <family>]` | write | Withdraw every route advertised to the matching peers, configured routes included. The peers hold nothing from Ze until routes are announced again. To resend the table instead, use `clear bgp rib out`. `*` selects every peer. The bare form is refused, and so is a selector that matches no peer <!-- source: internal/component/bgp/plugins/cmd/peer/advertised.go -- handleRibClearAdvertised --> |
| `clear bgp rib out-excluding-owner owner <id> [family <family>]` | write | Replay to live destinations except one nonzero unsigned 64-bit configured owner. Same-address owners remain separate. Ordinary destinations use selected routes; auxiliary destinations reoffer held output under the captured receipt (original export input for full policy, sent view for opted-only stale policy). When a newer change replaces a route that the peer holds while the command offers it, or a route election has not decided that route yet, auxiliary replay sends every other route first, then waits 1 s, reads the route again under the same session, and offers it again between the same BoRR and EoRR, until each route is sent or withdrawn or the 30 s budget ends. A route that export policy withdrew from the peer earlier on the session is offered too, while its source still offers it: it is sent if policy now permits it. One that stays withdrawn does not fail the refresh, because the peer does not hold it, and Ze logs why it was refused. Completion waits for the captured session's output. A BoRR that did not leave, a route the peer holds that could not be sent again, an answer that was lost, or a session that ended fails that peer: Ze sends it no EoRR, and the command returns one operator error naming each failed peer, family, and cause with one fix command. Returns refreshed and refused destination counts on completion. A neighbor that negotiated none of the families is sent nothing and is in neither count. <!-- source: internal/component/bgp/plugins/rib/rib_resend_excluding_owner.go -- parseOwnerExcludedResend, resend, resendExcludedFamily --> |
| `request bgp rib source retain-routes owner <id> connection <id> on-down families <afi/safi>...` | internal write | Prepare only the original received connection's negotiated GR/LLGR families |
| `request bgp rib source mark-stale owner <id> connection <id> restart-time <seconds> [stale-level <level>] [family <afi/safi>]` | internal write | Mark only the original retained received and sent provenance |
| `request bgp rib source purge-stale owner <id> connection <id> [family <afi/safi>] [if-held]` | internal write | Purge original stale routes and join their captured output. A connection the RIB no longer holds is refused, or answered with zero under `if-held` |
| `request bgp rib source release-routes owner <id> connection <id>` | internal write | Release the original retained physical connection and join its existing leases |
| `request bgp rib source attach-community owner <id> connection <id> family <afi/safi> community <hex>` | internal write | Decorate the original stale routes; the community is exactly eight hexadecimal digits. Only LLGR_STALE (`ffff0006`) also raises them to stale level 2, least preferred; any other community leaves their stale level as it was |
| `request bgp rib source delete-with-community owner <id> connection <id> family <afi/safi> community <hex>` | internal write | Delete matching original stale routes and join their captured output |
| `request bgp rib source readvertise owner <id> connection <id> family <afi/safi>` | internal write | Send the marked routes of one original connection again, once, to each neighbor whose routes `bgp-rib` does not choose, when their long-lived period starts |
| `request bgp rib inject <peer> <family> <prefix> [attrs...]` | write | Insert a synthetic forwarding candidate; the supplied address grants no learned-source authority |
| `request bgp rib withdraw peer <peer> <family> <prefix>` | write | Remove the matching synthetic candidate while preserving independently owned learned routes |
| `show rib [<address>\|<prefix>\|<start of a prefix>\|<protocol>]` | read-only | Every Loc-RIB path each protocol offered, selected, standing by or hidden by an import chain, as flat rows of `{"routes": [...], "routes-total", "prefixes-total", "routes-selected", "other-tables-total"}`: one row per path and one per equal-cost next hop. The rows are the main table's, and `other-tables-total` counts the other route tables that hold a route. Each row carries `prefix`, `family`, `protocol`, `selected`, `next-hop`, `interface`, `distance`, `metric`, `age`, `table`, `route-type`, `hidden`, `hidden-reason` and `ecmp-paths`, `null` where the path holds no value, and the rest under `attributes` (such as `hidden-by`, `forwarding-action`, `priority`, `tag` and `level`). One word after the command runs as `\| limit longest-match` (an address), `\| limit exact` (a prefix), `\| limit prefix` (the start of one) or `\| limit protocol` (a registered protocol); the other keys are `family`, `covering`, `longer`, `next-hop` and `table` (`docs/guide/route-policy.md`, "Seeing the hidden paths") <!-- source: internal/component/sysrib/show_rib.go -- ShowRIB --> |
| `show rib \| limit table-id <number>` | read-only | The rows of one route table by its kernel number: `254` is the main table. A table with no name writes `table` null and its number in `attributes.table-id`. A number no table has is refused with the numbers that exist <!-- source: internal/component/sysrib/register_route_value_kinds.go -- checkRoutingTableID --> |
| `show rib \| limit table <name>` | read-only | The rows of one route table by name: `default` is the main table, and the name of a network instance is the table of that instance. The name of a routing table lists no route here, because its routes are in `show rib static \| limit table <name>` only. A name that does not exist is refused <!-- source: internal/component/sysrib/cmd_show.go -- forwardShowRIB --> |
| `show rib \| best` | read-only | The selected rows only, the paths the Loc-RIB selected and their equal-cost members; `show rib best` runs it too |
| `show rib \| hidden` | read-only | The rows an import chain hid, each with its `hidden-reason` |
| `show rib \| ecmp` | read-only | The selected rows of equal-cost groups, one row per group member, `ecmp-paths` carrying the member count |
| `show rib nexthop` | read-only | The next hops the system RIB tracks, as `{"next-hops": [...]}`: `next-hop`, `table-id` (the table it is looked up in), `resolved`, `direct-next-hop`, `igp-metric`, and `dependents`, the routes that use it, each with its `prefix` and `table-id` <!-- source: internal/component/sysrib/show_rib_children.go -- showRIBNexthop --> |
| `show rib rpf family <family> address <source-addr>` | read-only | RPF lookup: the selected Loc-RIB path a reverse-path check of the address uses (`source`, `family`, `found`, `matched-prefix`, `next-hop`, `distance`, `metric`), for IPv4 and IPv6 families <!-- source: internal/component/sysrib/show_rib_children.go -- showRIBRPF --> |

The system RIB serves `show rib`, `show rib nexthop` and `show rib rpf` in
either internal or external placement. `show rib` reads the daemon's full
Loc-RIB and joins the selected worker's route cache and equal-cost groups. The
two child commands read the worker's own view of the Loc-RIB and its recursive
next hops. An unavailable authority returns an error, rather than an empty
table.
<!-- source: internal/component/sysrib/register.go -- routeViewCommandHandler -->
<!-- source: internal/component/sysrib/route_view_worker_operations.go -- candidates, enqueue, stoppedError -->
<!-- source: internal/component/sysrib/route_view.go -- open -->

### FIB Dummy Commands

| Command | Access | Purpose |
|---------|--------|---------|
| `show fib dummy` | read-only | Table of selected system RIB routes held in memory by `fib-dummy` and written nowhere, one row for each table that holds the prefix. Columns: `table` (`254` for the main table), `prefix`, `protocol`, `route-type` (omitted for ordinary routes, otherwise `blackhole`, `unreachable`, or `prohibit`), `next-hop` (omitted when none), `interface` (omitted when none), `paths`, and `programmed` (always `no`). |
| `show fib dummy \| counters` | read-only | Document reporting `forwarding` (always `none`), `routes-held`, `installs`, `replaces`, `removals`, `invalid-changes`, `label-entries-refused`, and `since`. |

Both commands are declared once by `fib-dummy` and support generic pipes such as
`| count`, `| json`, and `| match` on every command surface. Named-table static
routes, policy routing, IPsec tunnel-source guards, and interface addresses are
outside the system RIB and do not appear in `show fib dummy`.

<!-- source: internal/plugins/fib/dummy/register.go -- commandDecls -->
<!-- source: internal/plugins/fib/dummy/show.go -- routeRow, countersSnapshot, routeRows, counters -->

### Other FIB Backends

| Command | Access | Purpose |
|---------|--------|---------|
| `show fib kernel` | read-only | The routes `fib-kernel` programmed into the Linux forwarding table, one row each with `prefix`, `table-id` and `next-hop` <!-- source: internal/plugins/fib/kernel/backend.go -- fibKernel.showInstalled --> |
| `show fib vpp` | read-only | The routes `fib-vpp` programmed into VPP, one row each with `prefix`, `next-hop` (absent on a labeled route), `mpls` (`true` on a labeled route) and `table-id`, the VPP table, `0` included. A route that VPP did not take also has `skipped` (`true`) and `skip-reason` ([When VPP does not answer](../vpp/index.md#when-vpp-does-not-answer)) <!-- source: internal/plugins/fib/vpp/fibvpp.go -- fibVPP.showInstalled --> |
| `show fib p4` | read-only | The routes `fib-p4` holds, one row each with `prefix` and `next-hop`. It takes routes of the main table only, and refuses any other route with an error in the log and in `ze show doctor`. This backend has no connection to a P4 switch yet: it writes each route to the log and programs nothing <!-- source: internal/plugins/fib/p4/fibp4.go -- fibP4.showInstalled; internal/plugins/fib/p4/backend.go -- noopBackend --> |

Each command is answered by its own plugin and takes no argument. To see every
kernel route, whoever installed it, use `show route`.
<!-- source: internal/plugins/fib/kernel/cmd_show.go -- forwardShowKernel -->
<!-- source: internal/plugins/fib/p4/cmd_show.go -- forwardShowP4 -->

### VPP Commands

| Command | Access | Purpose |
|---------|--------|---------|
| `show vpp` | read-only | How Ze runs VPP (`enabled`, `start-method`, `connected`, `api-socket`), and the state of its statistics under `telemetry`. `show vpp \| telemetry` shows the second part only <!-- source: internal/component/vpp/show_status.go -- handleShowVPP --> |
| `show vpp runtime` | read-only | Statistics of each VPP graph node, as text in `output` <!-- source: internal/plugins/iface/vpp/cmd_show.go -- handleVPPRuntime --> |
| `show vpp trace start [node <node>] [packets <n>]`, `show vpp trace show`, `show vpp trace clear` | read-only | Trace the next packets that enter at a node, show them, and discard them ([VPP guide](../vpp/index.md#observing-what-vpp-is-doing)) <!-- source: internal/plugins/iface/vpp/cmd_show.go -- handleVPPTraceStart, handleVPPTraceShow, handleVPPTraceClear --> |

### Watchdog Commands

A watchdog is a named group of routes that you announce and withdraw together.
To add routes to a group, put `watchdog { name <name>; }` in an `update` block at
the `bgp`, group or peer level. The [healthcheck](../bgp-healthcheck/index.md) plugin uses the same groups.

| Command | Access | Purpose |
|---------|--------|---------|
| `request bgp watchdog announce <name> [med <n>] [peer <peer>] [if-exists]` | write | Announce the routes of the group. `med` replaces the MED of each route |
| `request bgp watchdog withdraw <name> [peer <peer>] [if-exists]` | write | Withdraw the routes of the group |

`<peer>` is one peer address. Without it, or with `*`, the command acts on every
peer that has the group:

```
request bgp watchdog announce dns
request bgp watchdog announce dns med 500 peer 192.0.2.1
request bgp watchdog withdraw dns
```

The arguments after the name can be in any order. You can leave out the keyword
`peer`, but not `med`. To use a group whose name is a keyword, such as `med`,
type `name` before it: `request bgp watchdog announce name med`.

The routes stay announced or withdrawn across a reconnect. For one peer, `count`
is the number of routes that changed. For every peer, `peers` counts the peers
that have the group.

If no selected peer has the group, Ze refuses the command and names the groups
it knows. These cases are not errors:

- The routes of the group are already announced or withdrawn.
- You add `if-exists`. A script can use it when the group is possibly not there.
  With `peer <peer>`, it also covers a group that only another peer has.

A group that a configuration reload removed is unknown, so Ze refuses it. The
reload already withdrew its routes.

`med` is refused for a group that holds routes a process gave, because Ze cannot
change their MED.
<!-- source: internal/component/bgp/plugins/watchdog/server.go -- handlePoolAction, handlePoolActionAll, handlePoolActionSingle -->
<!-- source: internal/component/bgp/plugins/watchdog/pool_request.go -- readPoolRequest, answerNoGroup, unknownGroupError -->
<!-- source: internal/component/bgp/plugins/watchdog/yang/ze-watchdog-cmd.yang -- request bgp watchdog -->

### IRR Filter Commands

| Command | Access | Purpose |
|---------|--------|---------|
| `show bgp irr` | read-only | One row for each AS number, filter, AS-SET and way it was chosen: `asn`, `filter`, `as-set`, `selected-by` (`peer`, `group`, `peeringdb`, `as-number`, `unconfirmed` or `filter`), `status` (`ok`, `pending`, `error` or `opted-out`), `reason` when no route is filtered by the row, prefix counts, the stored copy (`server`, `generation`, `checked-at`, `refreshed-at`) and `peers`: the configured peers, and the [listen-range members](../irr-filtering/index.md#listen-ranges) the filter remembers. [What each value means](../irr-filtering/index.md#verify-before-carrying-traffic). `show irr` gives the refresh schedule |
| `show bgp irr \| status` | read-only | The rows, and their counts: `total-asns`, `total-policies`, `ok`, `pending`, `error`, `opted-out` and the prefix totals. `\| summary` gives the counts alone |
| `show bgp irr \| prefixes \| limit peer <peer>` | read-only | List all IRR-resolved prefixes for a peer (also `\| get prefixes` and `\| limit asn <asn>`) |
| `show bgp irr check <peer> <prefix>` | read-only | Test whether that peer's IRR filters accept a prefix: `accepted`, `filter`, `as-set`, `selected-by`, the `matched-entry`, and a `reason` on a refusal (`not-in-list`, `no-list-yet` or `list-unreadable`). An opted-out peer answers `accepted: true` with the reason `opted-out`. The IRR fetch commands are the `irr` plugin's (`update irr ...`, "show, update and clear irr") <!-- source: internal/component/bgp/plugins/filter_irr/command.go -- handleCommandWithPipes, showIRRWithPipes --> <!-- source: internal/component/bgp/plugins/filter_irr/rows.go -- appendIRREntries, renderIRRStatusInInstance, renderIRRPrefixesInInstance, showIRRCheck --> |
| `update bgp peer <sel> prefix` | write | Refresh maximum prefix limits from PeeringDB. Review the saved draft in the configuration editor and run `commit now` to apply it. <!-- source: internal/component/bgp/plugins/cmd/peer/prefix_update.go -- handleBgpPeerPrefixUpdate --> |
| `update bgp config` | write | Write the running peer set to the configuration file: a peer `create bgp peer` built is added, and a peer `delete bgp peer` removed is taken out. Takes no selector <!-- source: internal/component/bgp/plugins/cmd/peer/save.go -- handleBgpPeerSave --> |

### Reject-ASN Filter Commands

| Command | Access | Purpose |
|---------|--------|---------|
| `show bgp reject-asn` | read-only | Every reject-asn list: each ASN with its effective position set, the network the curated table names for it, and the peers whose import and export chains reach the list through a match instance, a deactivated reference not counted |
| `show bgp reject-asn \| limit name <name>` | read-only | The same answer for one list, narrowed server-side |
| `show bgp reject-asn known transit-free` | read-only | Print the well-known transit-free ASNs as an `indirect [ ... ];` block to paste inside a `reject-asn` list, with the sources and the curated date as comments <!-- source: internal/component/bgp/plugins/filter_path_asn/command.go -- handleCommand, showRejectASN, limitNameFromPipe, showKnownTransitFree --> |

An ASN the curated table does not know is listed with an EMPTY annotation. It is
never omitted and never guessed: an operator has to make a policy decision about
that ASN, and an invented network name would be an input to it.

Ze acts on no ASN it was not configured with, so `known transit-free` is how the
well-known set reaches a config. After the paste the config holds the numbers,
and a later change to the curated table cannot alter what that config does.
<!-- source: internal/component/bgp/plugins/filter_path_asn/curated.go -- curatedTransitFree, curatedAnnotation -->

### Healthcheck Commands

| Command | Access | Purpose |
|---------|--------|---------|
| `show bgp healthcheck` | read-only | One row per probe inside `{"probes": [...]}` with all ten probe fields (also `\| status` and `\| summary`) |
| `show bgp healthcheck \| limit name <name>` | read-only | Narrow healthcheck rows to one named probe |
| `clear bgp healthcheck <name>` | write | Withdraw route, reset FSM to INIT, and re-check once the old probe's exit has finished: its withdraw command returned, whether it succeeded, failed or timed out after 5 s, and its IPs were removed. A withdraw that failed or timed out leaves the route announced while the probe re-checks. The reply can return before the withdraw has run. Error if DISABLED. <!-- source: internal/component/bgp/plugins/healthcheck/healthcheck.go -- handleCommandWithPipes, handleShowWithPipes, handleReset --> |

`show bgp healthcheck` answers a `{"probes": [...]}` table and declares the
`tab` shape with a 10-column order, so `| count`, `| first`, `| match`, and
`| fill` all act on its rows.
<!-- source: internal/component/bgp/plugins/healthcheck/healthcheck.go -- commandDecls, pipeDecls -->

### BMP (RFC 7854)

| Command | Access | Purpose |
|---------|--------|---------|
| `show bmp \| sessions` | read-only | Show active BMP receiver sessions (router address, sysName, uptime) |
| `show bmp \| peers` | read-only | Show monitored BGP peers (AS, BGP ID, up/down status, and `rib-peer`, the key `show rib bmp \| limit peer` takes, plus `rib-feeds`, the key of each stream the router has sent routes on: pre-policy, post-policy and Adj-RIB-Out each keep their own routes) |
| `show bmp \| collectors` | read-only | Show BMP sender collector connection status |
| `show bmp \| rib` | read-only | Show BMP-monitored routes <!-- source: internal/component/bgp/plugins/bmp/cmd_show.go -- ForwardToPlugin proxy --> |

### Commit

| Command | Access | Purpose |
|---------|--------|---------|
| `request commit start <name>` | write | Begin named update window |
| `request commit end <name>` | write | Send what the commit holds, and answer which withdrawals each peer was sent, still waits for, or lost |
| `request commit eor <name>` | write | Do what `end` does, then send End-of-RIB |
| `request commit show <name>` | read-only | Show queue status |
| `request commit rollback <name>` | write | Discard queued updates |
| `request commit withdraw <name> route <prefix>` | write | Withdraw prefix from window |
| `request commit announce <name> peer <selector> text <update text>` | write | Hold announcements for the selected peers, in the text `send bgp <selector> update text` takes |
| `request commit list` | read-only | List active commits |

The action (`list`, `start`, `end`, `eor`, `rollback`, `show`, `withdraw`,
`announce`) comes first and the name after it. A line whose first word is no
action is refused, naming the actions. Nothing is sent before `end` or `eor`,
and `rollback` sends nothing. `announce` also needs the authorization for
`send bgp`. See [Commit Workflow](../route-injection/index.md#commit-workflow).
<!-- source: internal/component/bgp/plugins/cmd/commit/ -- commit command RPCs -->

### Cache Commands

| Command | Access | Purpose |
|---------|--------|---------|
| `show cache` | read-only | List cached message IDs |
| `request cache retain <id>` | write | Pin in cache (prevent eviction) |
| `request cache release <id>` | write | Release from cache |
| `request cache expire <id>` | write | Remove immediately |
| `send bgp <peer-sel> cached <id>` | write | Re-inject UPDATE to peer(s) |

Batch operations: `send bgp <selector> cached <id1>,<id2>`.
<!-- source: internal/component/bgp/plugins/cmd/cache/yang/ze-cli-cache-cmd.yang -- module ze-cli-cache-cmd -->

### Static Routes

| Command | Access | Purpose |
|---------|--------|---------|
| `show rib static` | read-only | Every configured static route, main table, named tables, network instances and skipped routes, as `show rib` rows: one row per next hop and one for a blackhole, reject, or `local` route (a `local` route sets top-level `interface` and `attributes.forwarding-action` `"local"`), `selected` on each member static installed, `table` `default`, the routing-table name or the network-instance name, and the static fields (`forwarding-action`, `weight`, `bfd-profile`, `active`, `tag`, `description`, `table-id`, `skip-reason`) under `attributes` |
| `show rib static \| skipped` | read-only | Only the routes static could not program, each with its `skip-reason` |
| `show rib static \| limit table <name>` | read-only | The static routes of one routing table or network instance (`default` for the main table) |
| `show network instance <name> rib static` | read-only | The static routes of one network instance |

A static route of the main table or of a network instance reaches the FIB through the Loc-RIB, and a named-table route (configured inside `routing { table <name> { static { ... } } }`) is programmed directly to the kernel (netlink route multipath, or `RTN_LOCAL` for `local { interface <name>; }`) or VPP. Skipped and named-table routes are not in the Loc-RIB, so bare `show rib` does not list them: `show rib static` answers them from the static plugin. The plugin auto-loads when the config contains a top-level `static { }` section or a `static` block in a `routing { table <name> { ... } }` or `network { instance <name> { ... } }`. See [Static Routes Guide](../static-routes/index.md).

```
ze show rib static                          # every static route, one row per next hop
ze show rib static '|' skipped              # the routes static could not program, with their reason
ze show rib static '|' limit table lns      # the routes of routing table lns
```
<!-- source: internal/plugins/static/show_rib_provider.go -- ribProvider, routeManager.answerShowRIB, ribRoute.appendRows -->
<!-- source: internal/plugins/static/cmd_show.go -- forwardShowRIBProvider -->

### Routing Rules

| Command | Access | Purpose |
|---------|--------|---------|
| `show routing rule` | read-only | List active standalone kernel fwmark routing rules (`name`, `priority`, `family`, `mark`, `mark-mask`, `input-interface`, `table`, `table-id`), sorted by address family, priority, and name |
| `show routing rule \| limit name <name>` | read-only | Show a single standalone routing rule by name (default selector: `show routing rule <name>`) |
| `show routing rule \| limit family <ipv4\|ipv6>` | read-only | Show IPv4 or IPv6 standalone routing rules only |
| `show routing rule \| limit table <name>` | read-only | Show standalone routing rules targeting a named routing table |

```
ze show routing rule                        # all active standalone fwmark routing rules
ze show routing rule tproxy-v4              # default selector (same as | limit name tproxy-v4)
ze show routing rule '|' limit family ipv6  # IPv6 routing rules only
ze show routing rule '|' limit table tproxy  # rules targeting routing table tproxy
```
<!-- source: internal/plugins/routingtable/yang/ze-routing-table-cmd.yang -- show routing rule command schema -->
<!-- source: internal/plugins/routingtable/cmd_show.go -- commandDecls, pipeDecls, handleCommand -->

### Network Instances

| Command | Access | Purpose |
|---------|--------|---------|
| `show network instance` | read-only | List the network instances (`name`, `table-id`, `state`, `interfaces`, and optional `route-distinguisher`, `route-target-import`, `route-target-export`, `route-target-allow-ce` when configured) |
| `show network instance \| limit name <name>` | read-only | Show one instance by name (default selector: `show network instance <name>`) |
| `show network instance \| limit table <id>` | read-only | Show the instance of a kernel routing table |
| `<verb> network instance <name> <command>` | that of the command | Run a command in one instance: `show network instance red rib` is `show rib` for `red`. Today `show rib` (including `connected`, `static`, `isis`, `ospf`, `bgp`, and `rpf`), `show`/`clear isis ...`, `show`/`clear`/`request ospf ...`, every BGP verb (`show`/`clear`/`request`/`monitor`/`update`/`create`/`delete`/`send` for BGP, peer, RIB, RPKI, IRR, route-server, and route-reflector commands), `show route`, `show route lookup <ip>`, and `show mtu host <address>` answer in an instance, and any other command is refused with the line to use in place |

The answer has one row for `default`, in kernel table 254, and one for each
[network instance](../network-instances/index.md) of the config. The `interfaces`
of `default` are the configured interfaces that no instance lists, with each VLAN unit
under its device name (`eth0.100`) and both ends of a veth pair. The loopback is not
listed. Those of a named instance are the ones the kernel has in it, so an interface
that did not join is absent. `state` is `active`, or `failed` when the Linux device of
the instance is missing or has another table. When a named instance configures a
`route-distinguisher` or `route-target` (`import`, `export`, `allow-ce`), those
canonical fields appear on that instance's row; `default` and non-VPN instances omit
them. The command needs no `network` block in
the config, and refuses a filter value that no instance holds.

```
ze show network instance                     # every instance
ze show network instance default             # default selector (same as | limit name default)
ze show network instance '|' limit table 254  # the instance of kernel table 254
```
<!-- source: internal/plugins/networkinstance/yang/ze-network-instance-cmd.yang -- show network instance -->
<!-- source: internal/plugins/networkinstance/cmd_show.go -- commandDecls, pipeDecls, instanceView.rows, buildNetworkInstanceRow -->
<!-- source: internal/core/networkinstance/l3vpn.go -- ParseL3VPNMap -->

### Connected Routes

| Command | Access | Purpose |
|---------|--------|---------|
| `show rib connected` | read-only | Every connected interface prefix as `show rib` rows: one row per interface address covering it, `selected` true, `next-hop` and `distance` null, `table` `default` or the network instance of the interface, the covering address and unit under `attributes`, with `table-id` for an instance |
<!-- source: internal/plugins/connected/show_rib_provider.go -- ribProvider, routeObserver.ribRows -->

### Sysctl (Kernel Tunables)

| Command | Access | Purpose |
|---------|--------|---------|
| `show sysctl` | read-only | Show all active sysctl keys with value, source (config/transient/default), and persistence |
| `show sysctl keys` | read-only | List all known sysctl keys with descriptions and types |
| `show sysctl keys \| limit key <key>` | read-only | Show detail for one key: description, type, range, current value, source |
| `set sysctl <key> <value>` | write | Set a transient sysctl value (overrides defaults, blocked by config) |
| `show sysctl profiles` | read-only | List all registered sysctl profiles (built-in and user-defined) with key counts |
| `show sysctl profiles \| limit profile <name>` | read-only | Show detail for one profile: description, all key/value pairs |

`set sysctl` takes exactly two words, the key and then the value. A word typed
after the value is refused rather than dropped, so a value of several words is
quoted: `set sysctl net.ipv4.ip_local_port_range "32768 60999"`.
<!-- source: internal/component/sysctl/yang/ze-sysctl-cmd.yang -- set sysctl, leaves key and value -->
<!-- source: internal/component/sysctl/register_commands.go -- forwardSetSysctl -->

The sysctl plugin manages kernel tunables with three-layer precedence: config (persistent, from YANG) wins over transient (CLI `set sysctl`), which wins over defaults (plugin-declared via EventBus). Original values are restored on clean daemon stop.

Config example: `sysctl { setting net.ipv4.conf.all.forwarding { value 1; } }`

Named profiles group co-dependent tunables for common use cases. Apply them per interface unit: `sysctl-profile [ dsr hardened ]`. Built-in profiles: `dsr`, `router`, `hardened`, `multihomed`, `proxy`. User-defined profiles declared in `sysctl { profile <name> { ... } }`.

When fib-kernel is loaded, it automatically enables IPv4 and IPv6 forwarding as defaults.
<!-- source: internal/component/sysctl/register.go -- OnExecuteCommand, CommandDecl -->
<!-- source: internal/core/sysctl/profiles.go -- ProfileDef, builtinProfiles -->

### L2TPv2 (Operational)

| Command | Access | Purpose |
|---------|--------|---------|
| `show l2tp` | run | L2TP subsystem summary (tunnel/session counts) |
| `show l2tp tunnel` | run | List all active L2TP tunnels |
| `show l2tp tunnel \| limit id <tid>` | run | Show one tunnel by local tunnel ID |
| `show l2tp session` | run | List all active L2TP sessions |
| `show l2tp session \| limit id <sid>` | run | Show one session by local session ID, including its `proxy-lcp` outcome; on a LAC, a session relayed by realm adds `relay-realm`, `relay-remote`, `proxy-lcp-sent`, `proxy-auth-sent` and, when no proxy authentication was sent, `proxy-auth-reason` (`no-shared-secret`, `no-authentication`, `proxy-data-too-large`); a Service-Name relay or a local session carries none of these keys |
| `show l2tp \| statistics` | run | Protocol counters |
| `show l2tp listeners` | run | Bound UDP listener endpoints |
| `show l2tp config` | run | Effective runtime configuration |
| `show l2tp observer [tunnel-id <tid>] [listener <name-or-endpoint>] \| limit id <sid>` | run | Capture one original session and read its event ring; ambiguous numeric IDs refuse |
| `show l2tp session history [tunnel-id <tid>] [listener <name-or-endpoint>] \| limit id <sid>` | run | Read state transitions from the captured original |
| `show l2tp session traffic [tunnel-id <tid>] [listener <name-or-endpoint>] \| limit id <sid>` | run | Read the captured original PPP counters; unavailable diagnostics are null |
| `show l2tp session traffic` | run | Current inventory traffic; an ended original keeps an error row while survivors remain readable |
| `show l2tp observer` | run | Summary of current event rings, including complete subscriber references and original tunnel IDs |
| `show l2tp cqm \| limit login <login>` | run | Per-login CQM bucket history (100s echo RTT/loss aggregates) |
| `show l2tp cqm` | run | Aggregate CQM state across all tracked logins |
| `show l2tp health` | run | One row for each subscriber login, highest echo loss (`loss-ratio`) first and unknown loss last, with `count` and `degraded`, the logins whose last state is not `established` <!-- source: internal/component/l2tp/show_health.go -- handleShowL2TPHealth --> |
| `show l2tp echo \| limit login <login>` | run | Current echo state for a login (RTT, loss ratio, interval) |
| `show l2tp reliable \| limit id <tid>` | run | Reliable transport window state (Ns, Nr, cwnd, retransmits) |
| `clear l2tp tunnel id <tid>` | run | Send StopCCN for one tunnel |
| `clear l2tp tunnel all` | run | Send StopCCN for every tunnel |
| `clear l2tp session id <sid> [expected-id <birth>] [tunnel-id <tid>] [listener <name-or-endpoint>] [reason <text...>] [cause <code>]` | run | Clear a captured original session after confirming local physical cleanup |
| `clear l2tp session user <name> [actor <label>] [reason <text...>] [cause <code>]` | run | Clear the one live session whose user name equals `<name>` exactly; several matches clear nothing and list one `clear l2tp session id` command each |
| `clear l2tp session address <ipv4> [actor <label>] [reason <text...>] [cause <code>]` | run | Clear the one live session IPCP assigned `<ipv4>`; several matches clear nothing and list one `clear l2tp session id` command each |
| `clear l2tp session all` | run | Send CDN for every session |

The `user` and `address` forms select the session the way a RADIUS
Disconnect-Request does, from the `username` and `assigned-addr` of
`show l2tp session`, and answer `session-id`, `tunnel-id` and the selecting
`username` or `address`. Tab offers the live values after each keyword.

The `clear l2tp session id` command accepts optional keyword arguments:
- `reason <text...>`: free-text audit reason, recorded in the per-session event ring
- `cause <code>`: RADIUS Disconnect-Cause value (uint32), recorded alongside the reason
- `expected-id <birth>`: require the complete canonical `birth` value from a session list or detail row
- `tunnel-id <tid>`: restrict selection to one original local tunnel
- `listener <name-or-endpoint>`: restrict selection to a configured listener name or bound IP:port

`show l2tp session` and `show l2tp session | limit id <sid>` include `birth` when the
original snapshot carries a valid reference; an absent reference is omitted.
The rows also expose the original bound `listener` endpoint when available.
Every single-session read accepts `tunnel-id`, `listener` and an optional
`expected-id`. Names resolve through the current listener inventory. A shared
SID requires enough readable qualifiers to identify one original; refusal
lists qualifying commands. Reads retain that capture for snapshots, history
and original PPP counter access, so reusable labels never trigger a second
lookup. Duplicate, missing or malformed qualifiers refuse before capture.
The guard is optional for interactive use. Stale guards, ambiguous selections,
unknown listener names, duplicate keywords and missing values refuse before
audit or mutation. Tab after `listener` offers current original listener names.
A cleanup refusal retains the original reference for an exact retry; queued or
logical removal alone does not report success.

Observer event rows include `subscriber-id`. Summary rows also include
`tunnel-id`, so equal numeric session IDs remain distinguishable. A detail
history read uses its captured original rather than looking the ID up again.
The existing bare and `all` observer summary forms remain available.

<!-- source: internal/component/l2tp/cmd/l2tp.go -- handleObserver -->

<!-- source: internal/component/l2tp/cmd/yang/ze-l2tp-cmd.yang -->
<!-- source: internal/component/l2tp/cmd/l2tp.go -- handleSessionTeardown, parseKeywordArgs, sessionJSON -->
<!-- source: internal/component/l2tp/iccn_proxy.go -- proxyAuthReasonNoSharedSecret, proxyAuthReasonNoAuth, proxyAuthReasonTooLarge -->

### PPPoE Commands

| Command | Mode | Description |
|---------|------|-------------|
| `show pppoe` | run | PPPoE subsystem summary (session/interface counts) |
| `show pppoe session` | run | List all active PPPoE sessions |
| `show pppoe session \| limit id <sid>` | run | Show one session by session ID |
| `show pppoe \| statistics` | run | Per-interface session counts and limits |
| `show pppoe interfaces` | run | Configured PPPoE access interfaces |
| `clear pppoe session id <sid> [interface <name>] [cause <code>] [reason <text>]` | run | Disconnect one live PPPoE session by local session ID; shared SIDs require `interface` |
| `clear pppoe session user <name> [cause <code>] [reason <text>]` | run | Disconnect the single live PPPoE session matching `<name>` |
| `clear pppoe session address <ip> [cause <code>] [reason <text>]` | run | Disconnect the single live PPPoE session holding assigned IP `<ip>` |

<!-- source: internal/component/l2tp/pppoe/cmd/yang/ze-pppoe-cmd.yang -->
<!-- source: internal/component/l2tp/pppoe/cmd/pppoe.go -- RPC handlers -->
<!-- source: internal/component/l2tp/pppoe/cmd/clear.go -- handleClearSessionID, handleClearSessionUser, handleClearSessionAddress -->

### L2TPv2 Web UI

The web interface at `/l2tp` provides session management and CQM graphing.

| URL | Method | Purpose |
|-----|--------|---------|
| `/l2tp` | GET | Session list with sortable columns |
| `/l2tp/<sid>` | GET | Session detail: state, PPP options, CQM chart, event timeline, disconnect |
| `/l2tp/<login>/samples` | GET | CQM buckets as columnar JSON (uPlot data shape) |
| `/l2tp/<login>/samples.csv` | GET | CQM buckets as CSV download |
| `/l2tp/<login>/samples/stream` | GET | SSE stream pushing new CQM buckets every 100s |
| `/l2tp/<sid>/disconnect` | POST | Disconnect session (requires `reason` form field; optional `cause`) |

Disconnect is gated by authz: the `clear` prefix is denied in the built-in read-only profile.
The CQM chart uses vendored uPlot rendered client-side with CSS color variables
(`--color-l2tp-established`, `--color-l2tp-negotiating`, `--color-l2tp-down`).

<!-- source: internal/component/web/handler_l2tp.go -->

### L2TPv2 (Offline Tools)

| Command | Access | Purpose |
|---------|--------|---------|
| `l2tp decode [--pretty]` | offline | Decode a hex L2TPv2 control message on stdin and emit JSON on stdout |

`ze l2tp decode` runs without a daemon. Input is ASCII hex (whitespace
allowed); output is a JSON object with a parsed `header` and an `avps`
array. Each AVP carries its vendor, numeric type, RFC 2661 catalog name
(when vendor 0), flag booleans, and the raw value as lowercase hex. Use
`--pretty` for indented output.

Example:

```
echo c8020044... | ze l2tp decode --pretty
```

Exit code is 0 on successful parse, 1 on invalid hex, truncated header, or
malformed AVPs; stderr carries the reason.
<!-- source: internal/component/l2tp/cli/decode.go -- cmdDecode, avpName -->

### Event Monitoring

```
monitor event [| limit event [!]<types>] [| limit peer <selector>] [| limit direction received|sent]
monitor event <types>
```

| `\| limit` key | Values |
|----------------|--------|
| `event` | Comma-separated event types to keep, such as `update,state`; after a leading `!`, the types to leave out, such as `!keepalive`. The `!` applies to the whole list, so `update,!keepalive` is refused; spaces around the `!` and each type are ignored |
| `peer` | IP address, peer name (at most 255 bytes, as in the config), list, glob, `as<N>`, `*`, or any of them after `!` to exclude it |
| `direction` | `received` or `sent` |

Each key is given at most once. One word after the command is the `event` selection (`monitor event update` streams as `monitor event | limit event update`). The old `include`, `exclude`, `peer` and `direction` words are refused, and the refusal names the pipe form.

`monitor bgp` takes the same keys, its `event` key holding BGP event types only, and one word after it is the peer (`monitor bgp 192.0.2.1` streams as `monitor bgp | limit peer 192.0.2.1`). Place `network instance <name>` directly after `monitor` (`monitor network instance red bgp`, `monitor network instance red event`) to stream events from one named [network instance](../network-instances/index.md#bgp-in-a-network-instance) alone.

Streaming command: use in interactive `ze cli` or via SSH. In the interactive CLI, `monitor bgp` opens the live peer dashboard, documented in the [Monitoring guide](../monitoring/index.md).
<!-- source: internal/plugins/meta/yang/ze-command-monitor-cmd.yang -- module ze-command-monitor-cmd; internal/component/bgp/plugins/cmd/monitor/yang/ze-monitor-cmd.yang -- module ze-monitor-cmd; internal/component/bgp/plugins/cmd/monitor/register.go -- registerMonitorLimits; internal/component/plugin/server/event_monitor.go -- ParseMonitorLimits -->

### Netlink Monitoring

```
monitor system netlink [route|link|address|all]
```

Stream kernel netlink events as one JSON line per event. Replaces `ip monitor` on gokrazy appliances. Linux only.

| Group | Events |
|-------|--------|
| `route` | Route add/delete with prefix, gateway, table, protocol |
| `link` | Interface up/down/create/delete with name, state, MTU, MAC |
| `address` | Address add/remove with CIDR, interface |
| `all` | All of the above (default when no group specified) |

Streaming command: use in interactive `ze cli` or via SSH. Press Esc to stop.
<!-- source: internal/component/iface/cmd/monitor_netlink_linux.go -- streamNetlinkMonitor -->

### Interface Rate Monitoring

```
monitor interface rate [| limit name <name>]
```

Stream per-second interface rate data as JSON lines (one line per tick, 1s interval). Bare, it streams all interfaces sorted by name. With `| limit name <name>`, it streams only that interface; a name typed as one word after the command (`monitor interface rate eth0`) runs as `monitor interface rate | limit name eth0`, and two words are refused with the pipe form as the fix.

Each JSON line contains: `name`, `rx-bps`, `tx-bps`, `rx-pps`, `tx-pps`, and the raw kernel `stats` snapshot (8 counters). Rate values are computed from raw kernel counter deltas; counter wraps produce 0 rather than negative spikes.

Streaming command: use in interactive `ze cli` or via SSH. Press Esc to stop.
<!-- source: internal/component/iface/cmd/interface_rate.go -- streamInterfaceRate -->

### Metrics

| Command | Access | Purpose |
|---------|--------|---------|
| `show metrics values` | read-only | Prometheus text format metrics |
| `show metrics list` | read-only | List metric names |
| `show metrics pool` | read-only | Memory use and dedup rate of the 11 tables of BGP route attributes, with totals. `live` is in use. `waiting` is released and not freed yet: some always wait, and a number that grows and does not come down means that one read lasts too long (`ze show doctor` names it). `free` is room for the next values, and needs no action. [What each key means](../../architecture/api/commands/index.md#metrics-commands-ze) <!-- source: internal/component/bgp/plugins/rib/poolcmd/pool_stats.go -- handlePoolStats --> |

### gNMI

| Command | Access | Purpose |
|---------|--------|---------|
| `show gnmi` | read-only | Show live gNMI server status when `ze_gnmi` is compiled in: `enabled`, `listeners` (list of rows with `name`, `address`, `network-instance`, and `state`), `auth-mode` (`user` or `secret`), `secret-set` (replaces `token-set`), `tls-configured`, and `subscribers` <!-- source: internal/component/gnmi/show.go -- handleShowGNMI; internal/component/gnmi/server.go -- ServerStatus --> |

### Logging

| Command | Access | Purpose |
|---------|--------|---------|
| `show log levels` | read-only | List subsystems with current log levels |
| `show log recent` | read-only | Show recent log entries from in-memory ring; supports `\| limit plugin <name>` to query one plugin process's log ring (with non-destructive host `stderr-tail` fallback for unreachable external plugins) and `\| limit operation <id>` (composable with `\| limit plugin <name>`, MCP `pipe: [{"name": "limit", "args": ["operation", "<id>"]}]`) to filter by `operation-id` |
| `request log level <subsystem> <level>` | write | Set log level at runtime |

Levels: debug, info, warn, err, disabled.
<!-- source: internal/plugins/log/cmd/handlers.go -- show log levels/recent, request log level RPCs; internal/core/slogutil/slogutil.go -- level definitions -->

### Debug (live state)

| Command | Access | Purpose |
|---------|--------|---------|
| `show debug` | read-only | Show live debug state from the running daemon (levels, flags, scopes) |

Unlike `show debug profile | limit name <name>` (offline, reads a stored profile from debug.zefs),
`show debug` queries the daemon's actual runtime slogutil state. Use this to verify what is
active after enabling debug or applying a profile.
<!-- source: internal/plugins/debug/cmd/handlers.go -- show debug RPC -->

### Plugin Configuration (from plugin context)

| Command | Access | Purpose |
|---------|--------|---------|
| `bgp plugin encoding <json\|text>` | write | Set event encoding |
| `bgp plugin format <hex\|base64\|parsed\|full>` | write | Set wire format display |
| `bgp plugin ack <sync\|async>` | write | Set ACK timing <!-- source: internal/component/cmd/subscribe/ -- subscribe/unsubscribe RPCs --> |

### Discovery

| Command | Access | Purpose |
|---------|--------|---------|
| `help` | read-only | List available subcommands |
| `system command list [verbose]` | read-only | List each command once with its help. Add `verbose` to see the registered plugin instance or `builtin`. |
| `show command help <name>` | read-only | Detailed help for a command; for a word or words that start commands (`show command help "show bgp"`), the commands below them. It is the fix an unknown command names |
| `show command catalog [filter <text>]` | read-only | Every command this binary carries, with its grammar and summary: the daemon form of `ze help command` |
| `show command reference [cli] [api] [mcp] [dispatch] [all]` | read-only | The agent reference built from this binary's registries: the daemon form of `ze help ai` <!-- source: internal/plugins/help/yang/ze-help-cmd.yang -- module ze-help-cmd --> |
| `show doctor [config <file>] [kernel-capabilities]` | read-only | The readiness checks, with the daemon's plugin checks: the daemon form of `ze doctor` <!-- source: internal/component/doctor/yang/ze-doctor-cmd.yang -- container doctor --> |
| `request fleet disable` | write | Leave the fleet: store the managed flag as false, end the hub connection and answer once it has ended. Needs no hub and no connection <!-- source: internal/component/managed/yang/ze-managed-cmd.yang -- container disable --> |
| `request fleet enable` | write | Rejoin the fleet: store the managed flag as true and start the hub client with no restart, or, in a daemon that started unmanaged, at the next `ze start`. Refused while the configuration names no hub <!-- source: internal/component/managed/yang/ze-managed-cmd.yang -- container enable --> |
| `show fleet \| status` | read-only | Whether this device follows a hub, the hub its configuration declares, and its baseline and active hashes: the same answer `ze show fleet \| status` gives <!-- source: internal/component/managed/yang/ze-managed-cmd.yang -- container fleet --> |
| `show fleet devices` | read-only | List declared and remembered managed devices on a hub (`\| limit label <key>=<value>` narrows by declared label) <!-- source: internal/component/managed/yang/ze-managed-cmd.yang -- container devices --> |
| `show fleet device \| limit name <name>` | read-only | Connection, configuration, fetch, and acknowledgement history of one managed device on a hub <!-- source: internal/component/managed/yang/ze-managed-cmd.yang -- container device --> |
| `show fleet device inventory` | read-only | Latest reported hardware and software inventory of every managed device on a hub that you may read, one row for each device, with explicit `not-reported` and `removed` marks (`\| limit name <name>` answers the same list with the row of one device) <!-- source: internal/component/managed/yang/ze-managed-cmd.yang -- container inventory --> |
| `show fleet device health` | read-only | Latest reported per-component health of every managed device on a hub that you may read, one row for each device, with explicit `not-reported` and `removed` marks (`\| limit name <name>` answers the same list with the row of one device) <!-- source: internal/component/managed/yang/ze-managed-cmd.yang -- container health --> |
| `show fleet health` | read-only | Aggregated healthy, degraded, down, and unreported device counts plus the degraded and down device rows on a hub <!-- source: internal/component/managed/yang/ze-managed-cmd.yang -- container health --> |
| `show fleet sample latest` | read-only | Latest metric observations reported by authorized managed devices on a hub (`\| limit device`, `\| limit label`, `\| limit figure`, `\| reduce`, `\| limit rank`) <!-- source: internal/component/managed/yang/ze-managed-cmd.yang -- container latest --> |
| `show fleet sample series` | read-only | Dual-resolution metric history series across authorized managed devices over a half-open UTC range (`\| limit declared`, `\| limit device`, `\| limit label`, `\| limit label-absent`, `\| limit version`, `\| limit figure`, `\| limit from`, `\| limit until`, `\| reduce`, `\| points`), with `whole-period` and `part-period` contributor counts on reduced set rows <!-- source: internal/component/managed/yang/ze-managed-cmd.yang -- container series --> |
| `show fleet sample storage` | read-only | Metric history size, budgets, effective retention, checkpoint health, and per-device byte usage. `whole-hub` says whether the totals are of the whole hub or of the devices you may read <!-- source: internal/component/managed/yang/ze-managed-cmd.yang -- container storage --> |
| `show fleet alarm` | read-only | Open hub-derived fleet alarms visible to the caller, with derived `hidden-behind` cause IDs, complete authorized counts, and continuation pagination (`\| limit severity`, `\| limit kind`, `\| limit device`, `\| limit hidden true\|false`, `\| limit cursor`, `\| first`) <!-- source: internal/component/managed/yang/ze-managed-cmd.yang -- container alarm --> |
| `show fleet alarm history \| limit name <name>` | read-only | Retained alarm openings and clearings for one authorized managed device, with derived cause-overlap fields (`hidden`, `hidden-behind`, `hidden-unknown`), `retained-since`, `truncated`, and pagination (`\| limit cursor`, `\| first`) <!-- source: internal/component/managed/yang/ze-managed-cmd.yang -- container history --> |
| `show fleet audit` | read-only | Centralized hub fleet audit log entries visible to the caller, newest first, recording connect/disconnect, config delivery, hold, divergence resolution, and offline mode-change receipts (`\| limit device`, `\| limit type`, `\| limit actor`, `\| limit outcome`, `\| limit since`, `\| limit until`, `\| limit task`), at most 1,000 entries a page (`\| limit cursor`, `\| first`), with `\| count` over every match <!-- source: internal/component/managed/yang/ze-managed-cmd.yang -- container audit --> |
| `show fleet task [<id>]` | read-only | The tasks a hub keeps, newest first, or one task with its result for each device that you may read, 128 a page (`\| limit id`, `\| limit state`, `\| limit kind`, `\| limit device`, `\| limit actor`, `\| limit cursor`) <!-- source: internal/component/managed/yang/ze-managed-cmd.yang -- container task --> |
| `request fleet task id <id> retry` | write | Open a new task for the devices that failed, or whose result is not known, in a finished task <!-- source: internal/component/managed/cmd_tasks_actions.go -- handleFleetTaskRetry --> |
| `request fleet task id <id> cancel` | write | End the outstanding work of a task that can be stopped. A configuration push and a divergence decision cannot <!-- source: internal/component/managed/cmd_tasks_actions.go -- handleFleetTaskCancel --> |
| `show event list` | read-only | List available event types <!-- source: internal/plugins/meta/yang/ze-command-meta-cmd.yang -- module ze-command-meta-cmd --> |
| `show event delivery` | read-only | Show which peers feed which attached processes <!-- source: internal/component/cmd/show/yang/ze-cli-show-cmd.yang -- container delivery --> |
| `show event namespaces` | read-only | Each namespace in the recent event ring, with the number of its events the ring holds now. Give the name to `show event recent \| limit namespace <name>` <!-- source: internal/component/cmd/show/show.go -- handleShowEventNamespaces; internal/component/plugin/server/event_ring.go -- EventRing.NamespaceCounts --> |
| `show event recent [\| limit namespace <name>] [\| first <n>]` | read-only | Show recent events from the global event ring with `timestamp`, `namespace`, `event-type`, and optional `source`, `subject`, `direction`, and `operation-id`; supports `\| limit operation <id>` (MCP `pipe: [{"name": "limit", "args": ["operation", "<id>"]}]`) <!-- source: internal/component/cmd/show/show.go -- handleShowEventRecent --> |

---

## Interactive CLI Features

Inside `ze cli`:

| Feature | Syntax |
|---------|--------|
| Pipe operators | `show <subject> \| <operator> ...`: taught in [Reading command output](../cli/index.md#reading-command-output), listed in [pipe operators](https://github.com/ze-software/ze/blob/main/docs/features/pipe-operators.generated.md) |
| Output formats, `\| raw`, `ze pipe`, `\| save` | [Output Formatting](../../features/formatting/index.md) |
| Set default format | `set cli format json` (session override) |
| Show current format | `set cli format` (no argument) |
| Tab completion | Contextual command/argument completion <!-- source: internal/component/cli/client/main.go -- pipe operators, interactive model --> <!-- source: internal/component/command/pipe_catalog.go -- pipeCatalog --> <!-- source: internal/component/cli/model_keys.go -- handleSetCLIFormat --> |
| Command help at the prompt | Tab, then Tab again: [keys that reveal help](../cli/index.md#keys-that-reveal-help) |

---

## Signal Handling

The daemon handles these Unix signals directly:

| Signal | Effect |
|--------|--------|
| `SIGHUP` | Reload configuration |
| `SIGTERM` / `SIGINT` | Graceful shutdown: config fence, stop drain, then teardown and BGP Cease. A second signal during the fence skips the drain, during the drain aborts it cleanly into teardown, and during teardown forces exit 1 |
| `SIGUSR1` | Dump status to stderr <!-- source: internal/component/bgp/reactor/signal.go -- SignalHandler, SIGTERM/SIGINT/SIGHUP/SIGUSR1 --> |

## le chaos run

Chaos monkey for testing Ze BGP route server propagation. Run it as
`./le chaos run <flags>`, which takes every flag below.
<!-- source: internal/le/chaos/run/run.go -- Answer -->

### AI Integration Flags

| Flag | Description |
|------|-------------|
| `--mcp <addr:port>` | Start chaos MCP server for AI queries (e.g. `:8001`) |
| `--ze-mcp <port>` | Inject Ze MCP server port into generated config |
| `--mcp-token <token>` | Bearer token for both MCP servers. Without it or `ze.chaos.mcp.token`, the run makes a random token and prints it on stderr |
| `--ai-help` | Print chaos MCP tool definitions as JSON and exit |

```bash
./le chaos run --mcp :8001 --mcp-token mcp-secret-token --web :8000 --peers 4  # MCP + web dashboard
./le chaos run --ze-mcp 9718 --mcp-token mcp-secret-token --peers 4             # Inject MCP into Ze config
./le chaos run --ai-help                           # Print tool schemas
```
<!-- source: internal/chaos/orchestrator/cli.go -- CLI flags -->


## Related features

### Host Inventory

- [Jump to Host Inventory](https://ze-software.net/release/master/guides/command-reference/#show-host)
- [Host Inventory overview and evidence](https://ze-software.net/release/master/features/#feature-host-inventory)
- [Resource trends](https://ze-software.net/release/master/guides/command-reference/#show-host-trend)
- [Inspect a disk](https://ze-software.net/release/master/guides/command-reference/#show-storage-smart)
- [OS metrics](https://ze-software.net/release/master/guides/monitoring/#os-metrics-netdata-compatible)


### Traffic Monitor

- [Jump to Traffic Monitor](https://ze-software.net/release/master/guides/command-reference/#show-traffic-stat)
- [Traffic Monitor overview and evidence](https://ze-software.net/release/master/features/#feature-traffic-monitor)
- [Watch traffic](https://ze-software.net/release/master/guides/command-reference/#monitor-traffic-stat)
- [Inspect signals](https://ze-software.net/release/master/guides/command-reference/#show-traffic-feature)
- [Export flows](https://ze-software.net/release/master/guides/flow-export/)


### AS Number Lookup

- [Jump to AS Number Lookup](https://ze-software.net/release/master/guides/command-reference/#show-resolve-rir)
- [AS Number Lookup overview and evidence](https://ze-software.net/release/master/features/#feature-rir)
- [Registry data](https://ze-software.net/release/master/guides/configuration-model/#rir-delegation-sources)
- [Filter command output](https://ze-software.net/release/master/guides/cli/#pipe-syntax)


## Browse

- [All guides](https://ze-software.net/release/master/guides/)
