# .ci Test File Format

The `.ci` format is used by Ze's test runner to define functional tests. It supports embedded files (Tmpfs), test options, expectations, and commands.

> For the execution architecture (how tests are scheduled and run concurrently) and the web `.wb` format, see [`runner-architecture.md`](https://github.com/ze-software/ze/blob/main/docs/architecture/testing/runner-architecture.md).

## Syntax Overview

All lines use key=value format with `:` separators:

```
action=type:key=value:key=value:...
```

| Action | Purpose |
|--------|---------|
| `stdin=` | Embed stdin content for processes |
| `tmpfs=` | Embed file content inline |
| `option=` | Test configuration |
| `cmd=` | Commands (API, shell, foreground/background) |
| `expect=` | Expectations to validate |
| `await=` | Block until the daemon's stderr carries every awaited line, then tear down (deterministic fence); `then=stop` makes the runner stop the daemon itself |
| `reject=` | Negative expectations (fail if matched) |
| `action=` | Actions (send notification, raw bytes) |
| `http=` | HTTP endpoint checks and readiness polls |
<!-- source: internal/test/runner/record_parse.go -- parseAndAdd, CI file parsing -->
<!-- source: internal/test/tmpfs/tmpfs.go -- Tmpfs, File, Parse -->
<!-- source: test/plugin -- plugin functional .ci test suite -->
<!-- source: test/ui -- CLI and UI functional .ci test suite -->
<!-- source: test/parse -- config and schema parse .ci test suite -->
<!-- source: test/reload -- live config reload .ci test suite -->
<!-- source: test/flow-export -- flow-export functional .ci test suite -->
<!-- source: test/managed -- managed hub-client functional .ci test suite -->
<!-- source: test/ipsec -- IPsec functional .ci test suite -->
<!-- source: test/vpp -- VPP functional .ci test suite -->
<!-- source: test/container -- container functional .ci test suite -->
<!-- source: test/editor/completion -- editor completion functional .et test suite -->
<!-- source: test/editor/commands -- editor command functional .et test suite -->
<!-- source: test/draft/plugin -- draft plugin functional .ci tests -->
<!-- source: test/draft/README.md -- where the drafts of every suite live -->

## Key Concepts

### An unparseable test file fails; it never hides or vanishes

A file that does not parse is recorded as a **permanent failure** and discovery
continues. It is never dropped, and it never aborts the rest of the directory.
All three discoverers behave identically.

| Discoverer | Format | Marker |
|------------|--------|--------|
| `EncodingTests.Discover` | `.ci`, suites registered by `harnesstool.SuiteAnswer` and the bgp runner (encode, plugin, ui, ...) | `Record.ParseFailed` + `State=StateFail` + `FailureType=parse_error` |
| `ParsingTests.Discover` | `.ci` (parse suite) | `parsingTest.ParseError` |
| `ParsingTests.Discover` | legacy `valid/*.conf` + `invalid/*.conf` with a companion `.expect` | `parsingTest.ParseError` |
| `DecodingTests.Discover` | `.ci` and `.test` (decode suite) | `decodingTest.ParseError` |

The legacy `.conf` layout has no instances in the tree today, and it is held to
the same contract anyway: a missing, empty, or bad-regex `.expect` file records
that one fixture as a failure rather than abandoning the directory. An
unreachable abort becomes reachable the moment someone adds the directory, and
the shape is the bug.

Both alternatives are silent-coverage-loss bugs this project has already paid
for, which is why neither is permitted:

| Anti-pattern | What it costs |
|--------------|---------------|
| Return the parse error out of `Discover` | The whole directory is abandoned. One bad `.ci` made the `test/ui` suite discover and run ZERO tests, and a suite that runs nothing reads as green. |
| `continue` past the bad file | The file leaves the suite with no warning and no failure record. Its coverage disappears and nothing says so. |

A guard that neither denies nor speaks does not exist
(`ai/rules/evidence.md`). The runner short-circuits a parse-failed
test before executing anything, so the reported error is the parse error rather
than a confusing downstream symptom.

**Unparseable outranks skipped.** A file that both fails to parse and carries
a skip marker (`option=needs-linux`, `option=skip-os`, `option=needs-arch`) is
reported FAIL, not SKIP. Its skip
marker was parsed from the same broken file, so it is not trustworthy evidence
that the file need not run: a contradicting directive may sit past the break, or
the marker itself may be what was mis-parsed. Honoring it would mean trusting a
broken file's own claim that it can be ignored.

The consequences are asymmetric, which is what settles the ordering. 158 `.ci`
files carry one of those markers (12 in `test/ui`), and on a non-Linux host they
never run. A wrongly-SKIPPED malformed file is invisible indefinitely, which
is exactly how `test/ui` rotted. A wrongly-FAILED one is loud and costs a single
commit. The check therefore lives in `parallel.go`'s per-test goroutine, ahead of
the skip short-circuit: that is the real entry point, and both
`Runner.runTest` and `parsingRunner.runTest` are reached through it.
<!-- source: internal/test/runner/parallel.go -- per-test goroutine, ParseFailed ahead of SkipReason -->
<!-- source: internal/test/runner/parsing.go -- parsingRunner.Run, ParseError suppresses the SkipReason copy -->
<!-- test: internal/test/runner/discover_malformed_test.go TestSkipMarkedMalformedCIStillFailsThroughParallelRunner, TestSkipMarkedMalformedParseTestFailsThroughParallelRunner -->
<!-- source: internal/test/runner/record_parse.go -- EncodingTests.Discover, the reference shape -->
<!-- source: internal/test/runner/parsing.go -- ParsingTests.Discover, parsingRunner.runTest -->
<!-- source: internal/test/runner/decoding.go -- DecodingTests.Discover, decodingRunner.runTest -->
<!-- test: internal/test/runner/discover_malformed_test.go -- parse and decode discoverers -->
<!-- test: internal/test/runner/record_parse_test.go TestDiscoverSkipsUnparseableFile -->

### Suite label, test id, and failure identity

The verify debugging protocol identifies a functional failure with:

| Field | Source | Purpose |
|-------|--------|---------|
| Suite label | `le test` runner label such as `plugin`, `ui`, or `managed` | First routing boundary inside `./le test functional` |
| Test id | One-based decimal id printed by `--list` and per-test result lines | Exact single-test rerun scope |
| Run number | `N/TOTAL` printed by `--list` and per-test result lines | Human progress marker for long suites |
| CI file path | Parsed `.ci` source path | Full test definition and embedded fixtures |
| Failure kind | Runner failure type, timeout state, or mismatch class | Conservative grouping key |
| Expected / received evidence | `TEST FAILURE` block detail | Full debugging evidence in the stage log |

In `ZE_VERIFY_MODE=1`, failed suites emit native failure-group metadata before
the full failure blocks. The compact verify index uses that metadata for group
routing and keeps the full `TEST FAILURE` blocks in the stage log.
<!-- source: internal/test/runner/failure_group.go -- suite-local failure groups -->
<!-- source: internal/test/runner/report.go -- TEST FAILURE blocks -->
<!-- source: internal/test/runner/display.go -- per-test result lines -->

### Per-step trace output

All three runner families (`.ci`, `.wb`, `.et`) record per-step outcomes during
execution and emit dual-format trace output:

- **Human:** colored checkmark/cross glyph per step with kind, assert, and detail.
- **Machine:** `VERIFY STEP: {"file":"...","step":N,"kind":"...","status":"pass|fail",...}` -- one JSON line per step, matching the `VERIFY FAILURE GROUP:` prefix convention.

Trace is emitted automatically for failed tests. Under `-v`, passing tests also
show their trace. The `.ci` runner includes the trace in its `TEST FAILURE` report
block when `StepTrace` is non-empty.
<!-- source: internal/test/trace/trace.go -- StepResult, PrintTrace, writeHuman, writeMachine -->
<!-- source: internal/test/runner/report.go -- step trace in failure reports -->

### conn and seq

Most directives use `conn=N` and `seq=N` to identify message ordering:

- **conn** (connection): 1-based TCP connection index. Each `le test peer` instance
  manages one TCP connection. Multi-peer tests use `conn=1` for the first peer,
  `conn=2` for the second, etc. The maximum is set by `option=tcp_connections:value=N`.
- **seq** (sequence): 1-based message sequence within a connection. `seq=1` is the
  first BGP message after OPEN/KEEPALIVE, `seq=2` is the second, etc.

A test with two peers and one UPDATE each uses `conn=1:seq=1` and `conn=2:seq=1`,
not `conn=1:seq=1` and `conn=1:seq=2`.

### Port Substitution

Each test owns three consecutive ports, exposed as variables in commands,
`tmpfs=` content, stdin blocks, `option=env` values, and URLs:

| Variable | Meaning |
|----------|---------|
| `$PORT` | BGP peer port (leased by the runner, used by `le test peer --port $PORT`) |
| `$PORT2` | Secondary port, `$PORT`+1 (web UI, looking glass, plugin acceptor) |
| `$PORT3` | Third port, `$PORT`+2 (an RTR cache, a second listener, a session editor) |

`runner.ExpandPorts` expands these placeholders in `tmpfs=` content, `exec=`,
stdin blocks, `option=env` values, and HTTP check and wait URLs. Assertion
values in `expect=` and `reject=` are not expanded. The config sweep in
`internal/component/config/cli` calls the same function. Any other `$PORT<n>`
fails the file at discovery, naming the placeholder: it would name a port the
lease does not hold.
<!-- source: internal/test/runner/runner_exec.go -- tmpfsForRecord, runOrchestrated -->
<!-- source: internal/test/runner/runner_validate.go -- executeHTTPChecks, executeHTTPWaits -->
<!-- source: internal/test/runner/runner_output_assert.go -- checkCommandAssertions -->

Never hardcode port numbers. Use `$PORT` in `cmd=` exec values and `$PORT2` in `http=` URLs.

The span is LEASED when the test starts, not when the suite discovers it
(`runner.LeaseTestPorts`, `internal/test/runner/ports.go`). Discovery numbers the
Nth test of every suite from the same base, so the preference alone collides
whenever two le test processes run at once. The lease takes per-port advisory
locks in `/tmp/le-port-locks-<effective-uid>`, independent of `TMPDIR`, checkout,
or session. The flat per-user directory avoids requiring access through another
user's private lock directory. Directory and file creation modes are 0700 and
0600, respectively; cross-user coordination is unsupported. Lock files MUST NOT
be unlinked: replacing a lock inode splits ownership between old and new users
of the path.

All participating runners MUST be rebuilt for this namespace cutover. Old
runners using `le-port-locks` under their temporary directory do not coordinate
with this namespace; there is no fallback or hybrid locking mode.

While holding the locks, the runner probes `127.0.0.1` with TCP/IPv4 and `::1`
with TCP/IPv6 for every port, keeping all probe listeners open until the whole
span has been checked. IPv6 is omitted only when its family, protocol, or
loopback address is unavailable, not when its port is occupied. Probe listeners
close before children bind; the advisory locks remain until the test releases
its lease. A preferred span that is locked or occupied moves to 25000-32759.

The locks coordinate participating same-user processes on the same host that
share `/tmp`; they do not provide universal port exclusivity across users or
isolated filesystems. An unrelated process can still bind after the probes
close. A hardcoded number in a `.ci` file takes part in neither step, which is
why the rule above is a rule.

<!-- source: internal/test/runner/ports.go -- LeaseTestPorts -->
<!-- source: internal/test/runner/runner_exec.go -- runTest leases before any $PORT expansion -->

There is no `$PORT4` placeholder. A compiled fixture that starts more
listeners than the three placeholders cover MUST reserve their ports with
`runner.ReservePorts` or `runner.LeaseTestPorts`, and MUST retain the
reservation until every child using those ports has stopped and been reaped. An
offset from a placeholder is only a preferred allocation address, never a
reservation.

<!-- source: internal/test/runner/ports.go -- TestPortSpan, ExpandPorts, checkPortPlaceholders -->

The live managed-client restore fixture uses the runner's first two ports for the hub's
SSH and plugin listeners and reserves a third port for its managed listener.
Its hub and client configs declare no BGP peers or dynamic groups, so they bind
no BGP listeners and need no BGP port offsets.


## Stdin Blocks

A stdin block embeds content the runner pipes to a process's standard input.
Two commands take it as a FILE instead, and the table under "Where the block
goes" says which, why, and what the `.ci` writes to select each route.

### Syntax

**Multi-line (with terminator):**
```
stdin=<name>:terminator=<TERM>
<content>
<TERM>
```

**Single-line hex:**
```
stdin=<name>:hex=<hex-value>
```

**Single-line text:**
```
stdin=<name>:text=<text-value>
```

### Parameters

| Parameter | Description |
|-----------|-------------|
| `name` | Identifier referenced by `cmd=...:stdin=<name>` |
| `terminator` | End marker for multi-line content |
| `hex` | Hex-encoded content (single-line) |
| `text` | Plain text content (single-line, newline appended) |
| `refused` | The diagnostic code `ze config validate` refuses this block with, when the test hands ze a config it must refuse (see `refused` under Tmpfs) |
<!-- source: internal/test/tmpfs/tmpfs.go -- StdinBlocks map, parseStdinBlock -->

### Examples

**Multi-line (config):**
```ze-ci
stdin=ze-bgp:terminator=EOF_CONF
bgp {
    router-id 10.0.0.2;
    peer test-peer {
        connection {
            local { ip 127.0.0.1; accept false; }
            remote { ip 127.0.0.1; }
        }
        session { asn { local 65533; remote 65533; } }
    }
}
EOF_CONF

cmd=foreground:seq=1:exec=ze -:stdin=ze-bgp
```

The block goes to a file and the daemon runs as `ze start <file>`. The example
said `exec=ze bgp server -:stdin=ze` until 2026-09-07, naming a command the CLI
does not have and a block the file does not declare.

**Single-line hex (decode test):**
```
stdin=payload:hex=FFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFF003C020000001C...
cmd=foreground:seq=1:exec=ze show bgp decode --family ipv4/unicast - | json:stdin=payload
expect=json:json={ "type": "update", ... }
```

The block is PIPED: the `-` belongs to `decode`, not to the daemon. The decode
suite runs that `exec=` line as written, with `ze` replaced by the binary under
test and the block piped as one line. Until 2026-10-14 it lifted the flags off
the line and ran an argv of its own ending in the hex string, so the command
text was never executed. The line ends in `| json`, the pipe that renders the
decode as JSON: no flag picks a rendering. The suite reads the `bgp-decode` envelope that answers and compares
the Ze event of its one message (`decodedEvent`); an answer that is not that
envelope, holds other than one message, or whose message did not decode fails
the test with what it held.
<!-- source: internal/test/runner/decoding_ci.go -- parseDecodeCmdLine -->
<!-- source: internal/test/runner/decoding.go -- decodingRunner.runTest, decodedEvent -->
<!-- test: internal/test/runner/decoding_exec_test.go TestDecodeRunnerExecutesExecLine, TestDecodeRunnerFailsWhenCommandRefuses -->

**Single-line text:**
```
stdin=cmd:text=update text next-hop 10.0.0.1 nlri add 10.0.0.0/24
```

### Where the block goes

The runner pipes the block, with two exceptions. Each one exists because the
child needs a path it can open, and each is selected by what the `exec=` line
already writes: no new directive chooses between them.

| The `exec=` line | Where the block goes | Why |
|------------------|----------------------|-----|
| `ze -`, and its flagged forms `ze -d -`, `ze --plugin <p> -`, `ze --mcp <port> -`, `ze --web <port> --insecure-web -` | a FILE in a stable per-daemon directory, and argv becomes `ze [flags] start <file>` | SIGHUP reads the source again and a restart reuses its tree |
| `le test peer ...` with NO `-` in argv | a temporary FILE appended to argv | `le test peer` takes its expect script as a path argument |
| `le test peer ... -` | PIPED | `LoadExpectFile` opens its argument through `cliio`, so `-` is standard input there |
| every other line, `ze bgp decode -`, `ze config validate -`, `le test replay -`, `sh -c ...` included | PIPED | `-` is the `cliio` stdin token (`ai/rules/cli.md`), and the command reads standard input |

The daemon `-` is recognized by POSITION, not by a list of verbs: the runner
asks `DaemonConfigArg` which argument is the config, and substitutes only
when that argument is the `-`. A `-` belonging to a verb is left in argv and the
block is piped, so `ze config validate -` and `ze bgp decode pcap -` test the
form the operator types.
<!-- source: internal/test/runner/runner_exec_util.go -- routeStdinBlock -->

The route changes how the block travels, never what the runner reads from it.
Whether a check peer lingers (`option=linger:value=true`, which the
`then=stop` fence below waits on) is read from the `.ci` block itself with the
peer's own parser, so a peer given the block as a file lingers exactly as one
given it on standard input. `TestPeerLingerSurvivesStdinRouting`
(`internal/test/runner/one_off_proof_test.go`) runs both routes through the
fence.
<!-- source: internal/test/runner/peer_contract.go -- peerLingers -->
<!-- source: internal/test/runner/runner_exec.go -- runOrchestrated -->

The first daemon block uses `ze-bgp.conf` in the test work directory, so a
fixture rewriting that bare name still edits the source the daemon reads.
Further distinct blocks use `daemon-2/ze-<block>.conf`, `daemon-3/…`, each
with its own sibling `database/`. Reusing a block reuses its directory.
Numbered directories distinguish even block names that sanitise identically.
Wrapped launches such as `le test fail-syscall … -- ze -` retain real stdin
and receive an isolated `ze.config.dir` by the same allocation rule.
Explicit file paths remain authoritative; the runner does not choose a backend.
<!-- source: internal/test/runner/runner_config.go -- zeConfigFileName -->

Until 2026-09-07 the runner took the FIRST `-` in argv whatever it meant, so
every verb form ran against a file path the author never wrote. A test that
named a stdin block on a verb was testing the path form under a `-` that said
otherwise, and `test/ui/bgp-decode-stdin-hex.ci` failed with
`invalid hex: encoding/hex: invalid byte: U+002F '/'` for that reason.

### What a ze-peer block may carry

A block handed to `le test peer` (named on a `cmd=...:exec=le test peer ...:stdin=<name>`
line) is read first by ze-peer and then by the test runner. The block named
`peer` is validated by the same rules even with no such line, because a `.ci`
with no `cmd=` at all feeds its `expect=` lines to ze-peer by another route. **A line neither of them
acts on fails the file at parse time**, naming the block, the line number and the
directive.

When a file declares `cmd=` lines, every `stdin=peer` block must be named by
a `cmd=...:exec=le test peer ...:stdin=peer` command. An orphan block fails
parsing even without a rejection directive: its wire expectations would have
no consumer. Files with no `cmd=` lines retain the legacy peer execution path.
Peer command recognition uses the execution tokenizer: quoted command words
such as `"le" test 'peer'` and quoted mode values retain their peer role.

| Line | Read by |
|------|---------|
| `expect=bgp`, `reject=bgp`, `action=*`, and the peer's own `option=` (`asn`, `bind`, `tcp_connections`, `conn_map`, `open`, `update`, `linger`, `remote_close`, `silent`, `stop-reading`, `await_eor`, `established-file`, `await-file`) | le test peer |
| `expect=json`, `expect=stderr`, `expect=syslog`, `reject=stderr`, `reject=stdout`, `reject=syslog` | the test runner, where the line stands |
| `cmd=api` | nobody. It documents the command that produced the expected bytes |
| `option=timeout` | the test runner parses it, and **adopts it only when the file declares none.** Its scope is the whole test, not this peer, so a file-level value always wins. 450 tracked peer blocks carry one. Write the one that governs outside the block |
| `option=env` | **refused.** It sets the environment of every process the test starts, not of this peer, so it must be written outside the block |
| a line neither parser accepts | **refused** |

Any OTHER directive the runner parses is accepted where it stands and applies to
the whole test. `option=file`, `expect=exit`, `await=` and `http=` all work
inside a peer block, and none of them is peer-scoped. Only `option=env` and
`option=timeout` are singled out. Those two read as peer scope and are not.

A value the named option does not have is refused as well, not just an unknown
option name. `option=update:value=inspect-update-message` and
`option=asn:value=abc` each used to parse into nothing, which is the same silent
drop one level down.

The accepted set is derived from the two parsers rather than written out a third
time (`peer.ClaimLine` reports what ze-peer did with the line, and the runner's
own line parser answers for the rest), so a directive added to either one cannot
start being dropped here. Before the guard existed the block forwarded only
`expect=` and `action=` lines and discarded everything else in silence: eleven
`reject=bgp` directives across nine RFC-behaviour tests, and the `reject=stderr`
of a tenth, asserted nothing while reading as the negative half of the proof.

<!-- source: internal/test/runner/peer_contract.go -- validatePeerBlockDirectives, the guard -->
<!-- source: internal/test/peer/expect.go -- ClaimLine, ze-peer's own answer -->

## Tmpfs (Virtual File System)

Tmpfs allows embedding multiple files within a single `.ci` file. Files are extracted to a temp directory at runtime.

File contents are arbitrary text or bytes, not implicitly Ze configuration.
There is no special configuration meaning for a `.src` or `.conf` suffix.
For example, a peer's `action=rewrite` may copy a human-readable acknowledgment
into a completion marker without making either file a daemon configuration.

### Syntax

```
tmpfs=<path>[:mode=<octal>][:encoding=<type>][:refused=<code>][:final-newline=<bool>]:terminator=<TERM>
<content>
<TERM>
```

### Parameters

| Parameter | Required | Default | Description |
|-----------|----------|---------|-------------|
| `path` | Yes | - | Relative path (no `..`, no absolute) |
| `mode` | No | Auto | File permissions (octal: 644, 755) |
| `encoding` | No | `text` | Content encoding: `text` or `base64` |
| `terminator` | Yes | - | End marker (alone on line) |
| `refused` | No | - | The diagnostic code `ze config validate` refuses this file with (`config-parse`, `config-yang-reference`, ...): the test feeds Ze a config it must refuse |
| `final-newline` | No | `true` | `false` ends a text block's file at the end of its last line, with no newline after it (see "Exact bytes" below). Text blocks only |
<!-- source: internal/test/tmpfs/tmpfs.go -- File struct, Tmpfs.AddFile -->

`refused=` changes nothing at run time: the runner writes the file like any
other. It is the test's declaration that the body is a Ze config Ze refuses on
purpose. The repository config sweep (`TestRepositoryConfigsValidate`,
`internal/component/config/cli`) validates every config a `.ci` carries, and
for a declared file it asserts the opposite: the body must be refused with
that code, and a declared body that validates, or is refused for another
reason, is a finding.

The sweep discovers tracked files and untracked files that Git's ignore rules
permit, using `git ls-files --cached --others --exclude-standard`. This keeps
launcher exports and other ignored artifacts out while retaining tracked
exceptions and new source files. The runner's draft tree remains outside the
regression corpus. Discovery warnings and source read errors fail the sweep,
including when a narrowed exclusion test would not select that file.
<!-- source: internal/component/config/cli/validate_corpus_discovery_test.go -- sweepSourceFiles -->

Its carrier population also includes browser `.wb` workflows. A browser-selected
file is judged in the parsed workflow's load composition, using the browser
daemon's own baseline, including parsed authentication/profile declarations,
and the shared editor's merge or replace operation. A default web case that
needs multiple users or a reader shares the runner's daemon-selection rule.

Declared logins are checked against the generated fixture credentials. Their
resolved profiles gate editor mutations before a physical input is consumed.
The same authenticated candidate survives CLI and graphical page navigation.
Native import controls provide the selected token path, root or selected-item
scope, and merge or replace operation. Repeated login remains an explicit
unsupported composition: the browser runner cannot fill a second login form
on an authenticated page. Failed authentication, denied mutation and unknown
composition retain the physical file's standalone validation.

An accepted editor draft is counted separately. Its submitted commit snapshot uses
the full configuration validator. Standalone and applied config oracles remain
unchanged. The fragment is
not made standalone by adding settings that the running daemon already supplies.
Unconsumed `.conf` files retain their standalone validation.
<!-- source: internal/component/config/cli/validate_corpus_browser_test.go -- sweepContext.browserSequences -->

### Exact bytes: `final-newline`

A text block writes every line it holds followed by a newline, the last line
included, so a one-line block is that line and a newline. A config file or a
script expects that newline, and it is the default.

A request body does not. A form POST read from a tmpfs file (`http=post` with
`sendfile=`) reaches the server with that newline, and `url.ParseQuery` keeps
it in the last field's value: `prefix=not-a-prefix` arrives as
`not-a-prefix\n`, a value no browser sends from a one-line input. The server
then answers for a value the test never meant to send, and an assertion that
checks only a status code or a page title still passes. Declare
`final-newline=false` and the file ends at the end of its last line:

```
tmpfs=lg-search.body:final-newline=false:terminator=EOF_BODY
prefix=10.20.3.0/24
EOF_BODY
```

The file holds `prefix=10.20.3.0/24`, 19 bytes. Only the newline after the
last line is dropped: a block whose last line is empty keeps the newline that
ends the line before it, and an empty block stays empty. The value is `true`
or `false`; any other spelling is refused, so a misspelled `false` never keeps
the newline in silence. The key is refused on an `encoding=base64` block,
whose decoded bytes are already exact. Use base64 for bytes a text line cannot
hold (binary data, a carriage return), and `final-newline=false` for a body a
reader should be able to read.

A JSON body needs neither: `json.Unmarshal` accepts trailing whitespace, so
the newline changes nothing the server decodes.
<!-- source: internal/test/tmpfs/tmpfs.go -- parseTmpfsBlock, parseFinalNewline -->
<!-- test: internal/test/tmpfs/tmpfs_test.go -- TestFinalNewline, TestFinalNewlineRefusals -->

### Mode Defaults

A file with no `mode=` takes its mode from its extension: `0755` for `.py`,
`.sh`, `.bash`, `.zsh`, `.pl`, `.rb` and `.run`, `0644` for anything else. Use
an explicit `mode=` when the test needs a different permission, such as an
extensionless shim (`wg`, `ip`) put on `PATH`, which only `mode=755` makes
executable.

Both routes a `.ci` takes write the block's bytes unchanged and keep the mode
the block declared: the parse suite writes the parsed tmpfs as it is, and every
other suite rebuilds it per run (to expand `$PORT`) with the mode the record
carries, never one derived again from the path.
`TestTmpfsContentAndModeReachBothRoutes` (`internal/test/runner/one_off_proof_test.go`)
runs an extensionless `mode=755` shim and a control with no `mode=` through
both routes and compares the bytes and the execute bit that reached disk.
<!-- source: internal/test/tmpfs/tmpfs.go -- defaultModeForPath, WriteTo -->
<!-- source: internal/test/runner/runner_exec.go -- tmpfsForRecord -->
<!-- source: internal/test/runner/parsing.go -- setupWorkDir -->

### Terminator Rules

- Must be non-empty
- Must be unique within file (no two Tmpfs blocks can share terminator)
- Alphanumeric and underscore only: `[A-Za-z0-9_]+`
- Matched exactly (no whitespace trimming)
- Recommended: `EOF_<PURPOSE>` (for example, `EOF_CONF`)

### Example

```ze-ci
tmpfs=peer.conf:terminator=EOF_CONF
bgp {
    router-id 10.0.0.2;
    peer test-peer {
        connection {
            local { ip 127.0.0.1; accept false; }
            remote { ip 127.0.0.1; }
        }
        session { asn { local 65533; remote 65533; } }
    }
}
EOF_CONF


option=file:path=peer.conf
option=asn:value=65533
expect=bgp:conn=1:seq=1:hex=FFFF...
```

### Security Constraints

1. **No absolute paths** - must be relative
2. **No parent traversal** - no `..` components
3. **No hidden files** - no `.` prefix in path components
4. **Path length limit** - max 256 characters
5. **Path depth limit** - max 10 levels
<!-- source: internal/test/tmpfs/security.go -- validatePath, Validate -->

### Limits

Configurable via environment variables:

| Limit | Default | Environment Variable |
|-------|---------|---------------------|
| Max file size | 1 MB | `ze.bgp.ci.max_file_size` |
| Max total size | 1 MB | `ze.bgp.ci.max_total_size` |
| Max files | 100 | `ze.bgp.ci.max_files` |
| Max path length | 256 | `ze.bgp.ci.max_path_length` |
| Max path depth | 10 | `ze.bgp.ci.max_path_depth` |

## Options

A peer block may require `option=remote_close:value=true` when its final
expectation must be followed by the remote ending the transport. The check peer
waits for EOF or a connection reset before reporting success. Extra bytes, any
other read error, or cancellation during runner teardown fail the check. The
runner's command timeout bounds the peer if the remote never closes.
It sends nothing and does not close its own connection to obtain that evidence.
It requires check mode and cannot be combined with `linger` or `conn_map`.
Use it after an exact shutdown NOTIFICATION expectation to prove both the
protocol message and the remote close.
<!-- source: internal/test/peer/remote_close.go -- waitRemoteClose, parsePeerOptionRemoteClose -->
<!-- source: internal/test/peer/reject.go -- completed -->
<!-- test: internal/test/peer/remote_close_test.go -- TestRemoteCloseRequiresTransportEnd, TestRemoteCloseOption -->

```
option=<type>:key=value[:key=value...]
```

| Type | Keys | Description |
|------|------|-------------|
| `file` | `path=<name>` | Config file to use |
| `asn` | `value=<N>[:peer=<ip>]` | The AS ze-peer opens with. It reaches BOTH carriers RFC 6793 defines: the two-octet My Autonomous System field, narrowed to AS_TRANS (23456) above 65535, and the Capability Value of capability 65. The range is 1 to 4294967295 and a value outside it fails the file when it is read, naming the option and the value. `peer=<ip>` binds the declaration to one of ze's endpoint addresses, for a peer process that serves several of ze's peers at once (`option=conn_map`). With no `option=asn` line at all the runner derives one from the `session { asn { remote N } }` leaf of the ze configuration the `.ci` names. It reads a `tmpfs=` block, a `stdin=` block and the file an `option=file:path=` points at, and it follows the inheritance chain: the router's own `bgp { session { asn { ... } } }`, then a `group` or `template`, then the peer, each level overriding the one above. Three things fail the file at read time rather than being guessed: two peers ze dials at ONE address expecting different ASNs, a declared AS the reader cannot read, and an eBGP peer the derivation reached with nothing. **That last refusal knows only what the reader knows.** A peer is judged eBGP by comparing the local and remote AS, so a peer for which NO local AS is declared at any level of the chain is not judged eBGP and is not refused; it inherits ze's own AS from the mirror, which is right for an iBGP session and wrong for an eBGP one. The derivation reaches no peer at all when a compiled fixture under `internal/test/fixture` writes the configuration and launches `le test peer` itself, because no `.ci` block is involved; such a fixture passes `--asn` (`cliWirePeerAS`, `internal/test/fixture/ui_fixture_send_bgp.go`). |
| `bind` | `value=ipv6` | Bind to IPv6 |
| `timeout` | `value=<duration>` | Test timeout (e.g., `30s`). Overrides auto-timeout. |
| `tcp_connections` | `value=<N>` | The number of TCP connections the peer serves. It is a BOUND, never a witness: the count says how many connections happened and not who caused them. A peer that closes when its expectations are met makes ze dial again on its retry timer, so `value=2` is reached by a daemon that did nothing. To assert that the DAEMON dropped and restarted a session, add `option=linger`, which makes the peer incapable of causing the second connection. |
| `linger` | `value=true` | Peer-block only: the check peer never closes a connection itself. After ALL expectations complete it prints its success token and holds the session open (answering KEEPALIVEs) until test teardown. BETWEEN connections, where one connection's expectations are met and a later connection is still owed, it holds that connection until the REMOTE closes it, and fails the test if teardown comes first. Without it a completed peer closes, which ze correctly treats as session-down; that withdraws the peer's routes and races any forwarding still in flight toward other peers, and it also makes the daemon's OWN close unobservable, because ze dials again on its retry timer whoever closed (`test/reload/config-apply-ordering-address-swap.ci` asserts a stop and a restart, and needs the peer to be incapable of causing one). A `conn_map` peer is excluded from the between-connections hold: it serves every connection of one batch in turn and then waits for the daemon to close them all, so holding the first would starve the batch. A `reject=bgp` that fires during either hold RETRACTS the success token already printed, so the peer still fails the test. |
| `await_eor` | `value=true` | Peer-block only, with `conn_map`: the peer runs no `action=send` and reads no expectation until ze has sent an End-of-RIB on EVERY connection of the batch. Ze sends the marker after the plugins that forward routes hold the peer as a target, so it is the first frame that proves a receiver is live. A test that expects a route and then its withdrawal on the receiver needs it: a route the source sends earlier reaches the receiver by the peer-up replay, which carries only what is still announced, so a route withdrawn meanwhile is never announced there. The peer consumes the first marker of each connection, so the block MUST NOT also expect it; markers of further families are accepted in silence. Any frame other than a KEEPALIVE that arrives before the marker fails the peer by name. See `test/plugin/mup-t1st-malformed-treat-as-withdraw.ci`. |
| `repeats` | `value=true` | Peer-block only, check mode only: the peer accepts an UPDATE that is byte for byte the last one it matched for the same IPv4 unicast route, however often it comes. It prints it as `msg  repeat` and consumes no expectation. Use it when ze may send an unchanged route again and the number of copies depends on timing, as when a validation store reports a route as pending and then as accepted (`test/plugin/bgp-rs-rpki-withdraw-relay.ci`). Everything that changes what the neighbor holds still needs its expectation: other attributes, a withdrawal, a withdrawn route that comes back. An UPDATE of several routes or of a multiprotocol family is never a repeat, and it forgets the routes held so far. Ze can make such an UPDATE itself: it joins consecutive UPDATEs of a source that have equal attributes when it reads them at once (`readAndProcessCoalesced`), which depends on timing. A source whose routes can come back as repeats therefore gives each UPDATE other attributes, such as another ORIGIN. `reject=bgp` reads repeats too. Refused with `conn_map` |
| `silent` | `value=true` | Peer-block only, check mode only: the peer stops sending the automatic KEEPALIVE reply it otherwise writes for every message it receives. It holds the TCP connection open and keeps reading and matching expectations. Needed to reach ze's receive hold timer: ze sends its own KEEPALIVE every hold/3 seconds, each automatic reply resets ze's hold timer, and "the peer went quiet" is otherwise unexpressible. A closed connection is a different event on a different code path, so `action=close` does not substitute. **Explicit writes still happen**: `action=send`, `action=notification`, the OPEN handshake itself, and `option=linger`'s post-completion KEEPALIVE loop are unaffected, so `silent` with `linger` is not silent. Sink and echo modes ignore it. See `test/plugin/deadpeer-holddown.ci`. |
| `stop-reading` | `value=true[:conn=<N>]` | Peer-block only, check mode only: the mirror of `silent`. On connection `<N>` (counted from 1 like the `conn=` of an `expect=bgp` line, default 1) the peer reads the daemon's first UPDATE, judges it like any other frame, and then reads NOTHING more from that connection. It keeps the TCP connection open and writes a KEEPALIVE every second, so ze's receive hold timer never fires, while everything ze writes piles up unread until ze's own write blocks. Needed to reach a session whose peer stopped accepting data: a closed connection and a quiet peer are both different events. **The fill does not depend on the host's default buffer sizes on the peer's side**: the peer shrinks its receive buffer on that connection before the handshake, which also switches the kernel's receive autotuning off. The daemon's send buffer is still the kernel's, so the test must give ze more to send than a send buffer can autotune to (4 MiB with Linux and macOS defaults). **The peer never closes that connection itself.** It reads nothing, so it sees the daemon's close only on the write side: a KEEPALIVE written to a closed connection is answered with a reset and the write after it fails, within two seconds. It then accepts the next connection, which therefore exists only because the DAEMON dropped the session. If teardown comes first, the peer fails with `the daemon never closed the connection the peer stopped reading`. Every other connection is read normally. The first UPDATE MUST meet the last expectation connection `<N>` holds, because no later frame is read: an expectation left behind fails the peer by name. `value=false` leaves the option off; any other value, a `conn=` below 1 or above `tcp_connections`, and a combination with `conn_map`, `silent` or `remote_close` are refused. See `test/plugin/session-peer-stops-reading.ci`. |
| `established-file` | `path=<name>` | Peer-block only: ze-peer creates an empty marker file on each session's first UPDATE: `<name>` for the first session of the run, `<name>-2` for the second, `<name>-N` for the Nth, so a fixture waits for the session a reload restarted (`await-file established-2`) the way it waits for the first. A relative name resolves in the test's work directory, where ze-peer and every compiled fixture run. The UPDATE, not ze's KEEPALIVE, is the event: RFC 4271 Section 9 permits an UPDATE only in Established, so the file proves the DAEMON is Established, while its KEEPALIVE arrives when it can still be in OpenConfirm. It lets a fixture wait on that state instead of a fixed delay: the reload trigger's `awaitEstablished` (`internal/test/fixture/misc_fixture_shellports.go`) holds the SIGHUP until the file named `established` exists. A session that sends no UPDATE never writes the file. See `test/reload/reload-dynamic-peer-survives.ci`. |
| `await-file` | `path=<name>[:timeout=<duration>]` | Peer-block only: ze-peer sends nothing after the OPEN handshake, not an `action=send`, not an `option=update` route, until the file `<name>` exists. It resolves like `established-file`, so one peer block can hold its first UPDATE until another block's `established-file` proves the daemon has that session Established. A relay test needs it when its sender would otherwise race the receiver: ze forwards nothing to a peer it does not yet hold Established, and a route that arrives first reaches the receiver later through a peer-up replay, whose order is not the send order. The wait is bounded at 15 s, or at the `timeout=` the option declares (a positive Go duration such as `240s`; anything else is refused), and fails naming the file and the bound. While it waits, ze-peer keeps the session alive: it answers and consumes each KEEPALIVE the daemon sends, so a wait longer than the hold time does not expire the daemon's hold timer, and a script never sees a KEEPALIVE that arrived before the file existed. Every other frame that arrives during the wait (an End-of-RIB, an UPDATE) is held in order, up to 1 MiB, and replayed to the script after the wait, which answers and judges it as it always did. See `test/plugin/forward-overflow-two-tier.ci`, and `test/interop/scenarios/bgp-local-pref-strip-gobgp/inject.msg`, whose file the interop checker writes. |
| `open` | `value=<behavior>` | OPEN message behavior |
| `update` | `value=<behavior>` | UPDATE message behavior |
| `env` | `var=<KEY>:value=<V>` | Set environment variable |
| `skip-os` | `value=<os>[,<os>]` | Skip test on listed GOOS values (e.g., `darwin`, `linux`) |
| `needs-arch` | `value=<goarch>[,<goarch>]` | Run only on a host whose CPU arch (`GOARCH`) is in the list. On any other host the test is SKIPPED, and the SKIP line names both arches: `SKIP ... -- needs-arch=arm64, host GOARCH=amd64: ...`. A test that builds or boots for a target arch carries it (owner decision 2026-10-13: a target arch is tested only on a CPU of that arch), because Ze builds every kernel on a host of its own arch, with no CPU emulation. Each token must be an arch the kernel builder supports (`kernelbuilder.SupportedArches`, today `amd64` and `arm64`): an empty token, a typo such as `amd46`, a kernel spelling such as `x86_64` or `aarch64`, a missing `value=` or any other key is a parse error on every host. A fixture whose arch is incidental to what it asserts asks for the host's arch instead (`hostKernelArch`, `internal/test/fixture/install_fixture.go`), so it runs everywhere. The `test/parse` suite has its own parser and does not take `needs-arch`. |
| `needs-linux` | `[caps=<tok>[,<tok>]][:lacks-caps=<tok>[,<tok>]][:lacks-tool=<program>][:daemon=root]` | Linux-only test. It skips on non-Linux hosts and runs in the QEMU guest through `./le test qemu all`; the skip reason ends with the host command that runs that one test there, `./le test qemu ci test <path>`. `caps=` declares required capabilities such as `net-admin`, `net-raw`, `net-bind`, `bpf`, `sys-time` and `sys-admin`; an unavailable capability produces a visible skip. `lacks-caps=` takes the same tokens for capabilities the daemon must NOT hold, and skips when ze would hold one (see "Capabilities the daemon must not hold"). `lacks-tool=` names one program the host must not have in `/usr/sbin`, `/sbin` or `/usr/local/sbin`, the directories ze searches before `PATH`, and skips on a host that has it: a test that asserts what ze answers without `e2fsck` cannot hide an installed one, and its home is the QEMU guest. `daemon=root` keeps the test's processes, ze and every helper, at the root runner's credential in per-test netns mode: the runner drops none of its `exec=` children to `ZE_TEST_UID` and does not hand them the work directory, and `caps=` is judged by the runner's own capabilities rather than the dropped daemon's grant. A test declares it when it proves ze's own drop from root, when its fixture starts ze as root, or when a helper needs root itself rather than the capabilities a dropped helper holds; a network namespace does not scope credentials, so root inside one holds every capability. Outside that mode ze already runs at the runner's credential and the key changes nothing. An unknown token, an unknown key, an empty `caps=` or `lacks-caps=`, a `lacks-tool=` that is not a bare program name, a token in both lists, a `daemon=` value other than `root`, or `daemon=root` beside `lacks-caps=` is refused on every host. |
| `needs-build-tag` | `value=<feature-tag>:state=present\|absent` | Run when the selected DUT has the declared feature state. Repeat for a conjunction over distinct tags. Names come from this CI checkout's `feature-gates.txt` or `developmentBuildTags` (`ze_fleet_ui`, `ze_fleet_ui_sample`). A known mismatch reports SKIP; unreadable, missing, empty, duplicate or malformed Go build-tag metadata reports FAIL. |
| `needs-path` | `value=<repo-rel-path>[:hint=<cmd>]` | Declares an optional heavyweight artifact. The runner resolves the path against the repository root and prints the native `hint` when the artifact is absent. A malformed or escaping path is a parse error. |
| `netns-conntrack` | none | Makes the per-test namespace track connections before ze starts: `nf_conntrack_acct` written to 1 and read back, and an inet `le_test_conntrack` table whose one rule loads `ct state`, which registers the conntrack hooks for that namespace (`provisionNetnsConntrack`). A fresh namespace has neither: accounting starts at the module default (off), and the kernel registers the hooks per namespace only once a ruleset references ct, so a ctnetlink dump there reads no flow. A test that reads flows from conntrack, such as flow-export's recent-flow ring, declares it. Outside per-test netns mode the option is inert, and `./le test qemu all` prepares the guest root namespace itself. |
| `netns-link` | `name=<if>[:peer=<if>][:address=<cidr>][:vlan=<1..4094>]` | Provisions an interface inside the per-test namespace. Without `peer=` it is a dummy, which drops every packet written to it. With `peer=` it is a veth pair with both ends in that namespace, so a daemon on one end exchanges real packets with a client or a second daemon on the other (`test/ospfv3/ospfv3-drain-on-shutdown.ci`). `address=` goes on the `name=` end alone. `vlan=` adds an 802.1Q sub-interface `<if>.<tag>` on each end. The test skips outside the `./le test qemu netns` path because the named link must never be created on the host. |
| `exclusive` | `group=<name>` | Never run concurrently with another test carrying the same group name. Tests outside the group are unaffected and keep running alongside, so this costs far less wall-clock than dropping a whole suite to `-p 1`. Use it when tests contend for a kernel-global observation surface that unique names or addresses cannot partition: the ddos tests (`group=ddos-flood`) all flood the same loopback interface, and each daemon's detector picks its victim by top-destination-bytes over that interface's counters, so a sibling's concurrent flood is indistinguishable from the test's own. Applies on every platform and in every runner mode, because the contention is a property of the tests rather than of the host. |
<!-- source: internal/test/runner/record_parse.go -- parseAndAdd, option parsing -->
<!-- source: internal/test/peer/await_file.go -- awaitFile, awaitFileBound, replayHeld -->
<!-- source: internal/test/runner/caps.go -- capsRequired, the caps= token table -->
<!-- source: internal/test/runner/needs_path.go -- repoRootFrom, the needs-path lookup -->
<!-- source: internal/test/runner/needs_arch.go -- needsArchSkipReason, checkNeedsArchToken -->
<!-- source: internal/test/runner/display.go -- Display.TestFinished, the SKIP line carries the SkipReason -->
<!-- test: internal/test/runner/needs_arch_test.go -- TestNeedsArchSkipReason, TestParseCIOptionNeedsArch -->
<!-- source: internal/test/runner/parallel.go -- per-group lock, taken before the concurrency semaphore -->

`needs-build-tag` is supported by the generic `.ci` and parse runners, and by
the web runner for `.wb` cases (`ParseDUTOption`, admitted through
`DUTAdmission` against the ze the web suite built). Besides the manifest's
tags it accepts the opt-in and review tags no default shipped `ze` build sets
(`developmentBuildTags`, today `ze_fleet_ui` and `ze_fleet_ui_sample`), which a
run adds with `env ze.tags=<tags>`; a missing tag's skip reason names that
command. It reads
the final selected DUT's embedded Go `-tags` setting once per run, only when a
selected case with valid declarations has passed its existing host admission.
Declare each feature once; an unknown feature name, state, key or repeated
declaration is a parse error. Ordinary cases do not read DUT metadata. The
shared resource-only reader used by editor tests refuses this option because
that consumer does not supply a selected DUT to this admission path.
<!-- source: internal/test/runner/build_tags.go -- parseOptionNeedsBuildTag, dutBuildTags.admit, explicitDUTBuildTags -->
<!-- source: internal/test/runner/record_parse_option.go -- ParseResourceOption -->

When `./le feature run feature <id>` records a `.ci` case, it first chooses a
host or guest from the case's Linux requirements. If the normal daemon lacks a
required tag or includes one declared absent, feature run builds a matching
binary set for that target. Cases requiring the same changes share the set.
The suite still checks the selected daemon's embedded tags before running the case.
<!-- source: internal/le/feature/recordrun_buildtags.go -- placeFeatureCI, repoRunner.caseSet -->
<!-- test: internal/le/feature/recordrun_buildtags_test.go TestFeatureRunChoosesDUTFromCaseBuildTags -->

#### Configuration inputs for peer AS derivation

The derivation follows consumers, not filenames or configuration-looking text:

- `option=file:path=` selects the named configuration. An embedded file with
  its basename takes precedence, as it does when the runner launches Ze.
- A daemon's configuration argument selects a file, or its named stdin block
  when the argument is `-`. The runner's registered harness wrappers ending in
  `-- ze ...` use the same selection. `ze start routing` selects `routing`
  even though that filename has no extension. Value-less start flags such as
  `--cli` and `--web-only` are not configuration operands.
- A consumed peer `action=rewrite` selects its source only when its destination
  is a selected configuration path. This includes transitive rewrite ancestry.
  Stdin-backed daemon paths use the same execution-order filename assignment as
  the runtime, including separate paths for additional daemons.

Initial daemon inputs and rewrite source leaves must be readable. An intermediate
created by a rewrite need not exist before execution, but its selected ancestry
must reach readable input; a cycle of absent sources is not a producer. Existing
selected files must parse, and permissions or other read errors still fail
derivation. None of these failures becomes an empty peer list.
Unselected tmpfs files and stdin blocks remain raw sidecars,
even if they contain valid BGP declarations or unmatched quotes. The former
all-block tokenizer incorrectly refused the apostrophe in
`path-asn-filter-export-reject.ci`'s receiver acknowledgment. That fixture still
publishes its marker only after the subject withdrawal and permitted fence
arrive; classification must not rewrite or weaken those receiver checks.
<!-- source: internal/test/runner/peer_asn.go -- peerASConfigInputs, peerASRewriteSources, configuredPeerAS -->
<!-- source: internal/test/runner/runner_exec_util.go -- DaemonConfigArg -->
<!-- test: internal/test/runner/peer_asn_test.go -- TestDeclarePeerASClassifiesConfigConsumers, TestDeclarePeerASRefusesMalformedConfigInputs, TestPathASNExportFenceParsesWithDerivedAS -->

The native derivation corpus gate rejects **every** native `.ci` parse failure,
including failures before AS derivation. It does not feed other execution
dialects into the native parser: `test/decode` uses `DecodingTests.parseCIFile`,
and `test/exabgp-compat` uses `parseExaBGPCI`. The latter's
`option=file:<name>` selects a predecessor configuration relative to the
population's own `etc/` when it has one (`old-4.2`, `old-5.0`), else the shared
`test/exabgp-compat/etc/`; it is
not the native `option=file:path=<name>` directive. Its `option=env:<key>=<value>`
sets one variable in the environment of the daemon under test, ze and
`--dut exabgp` alike, appended after the runner's own variables so a case can
override one: `api-version-env.ci` writes `option=env:exabgp.api.version=4` to
hold every script to API 4 from its start. A line naming no key or no `=` is
refused at discovery. Any `option=` directive outside the union of runner-owned
keys (`file:`, `tcp_connections:`, `serial`, `env:`, `allowed:`, `allowed-error:`,
`allowed-wire:`, `allowed-wire-window:`) and mock-BGP-owned directives (`asn:`,
`bind:ipv6`, `frames:none`, `notification:send-notification`, `open:*`,
`timeout:`, `update:send-default-route`) is also refused at discovery, naming
the file, line, unknown option, and fix. A helper a configuration runs as `le ...`
reaches the le that runs the suite: that le's directory is first on the daemon's
PATH, then the ze under test's, and `ZE_LE_BUILD_NAME` is removed, so the named
build of `./le --name <name>` accepts the call. Those populations are chosen
by their execution owners, not by tolerating parser errors. Native scenarios
that intentionally submit invalid Ze configuration remain in the gate: their
`.ci` itself must still parse.
The shared draft boundary also excludes `test/draft` before discovery; a
malformed unpromoted fixture must not redden repository gates.
<!-- source: internal/test/runner/peer_asn_corpus_test.go -- peerASCorpus, TestPeerASCorpusRejectsNativeParseFailures, TestPeerASCorpusUsesExecutionParsers -->
<!-- source: internal/test/runner/decoding_ci.go -- DecodingTests.parseCIFile -->
<!-- source: internal/test/cli/cmd_exabgp.go -- parseExaBGPCI, isKnownExaBGPMockOption, exaBGPClientEnv -->
<!-- test: internal/test/cli/cmd_exabgp_test.go -- TestParseExaBGPCIEnvOption, TestParseExaBGPCIRefusesUnknownOption -->

#### Observer completion barriers

A peer's last wire expectation is not the observer's completion barrier. In
`cursor-replay.ci`, the observer starts injecting only after `eor-sent`; the
peer MUST linger after receiving that marker. In `initial-sync-barrier-raw.ci`,
the peer MUST linger until the observer has read `eor-sent`, even when it has
already received both expected frames. Without `option=linger:value=true`,
`Peer.completed` returns and closes the session before the remaining work.
When a raw injection races the independent initial-sync marker, put their
exact wire expectations in the same `seq` group: both are required, but neither
is required to arrive first. The observer MUST retain its EOR counter barrier
before requesting shutdown.

A `conn_map` peer serves its whole batch from one process and closes every
connection when the last expectation is met. A route forwarded from another peer
may reach a receiver ahead of that receiver's own End-of-RIB
(`docs/architecture/behavior/peer-lifecycle.md`, "What the End-of-RIB marker
orders, and what it does not"). When that route is the last expectation, the
sessions close before the marker is written: ze logs `end-of-rib send failed`
with `invalid FSM state`, correctly, and an observer that counts `eor-sent` for
each peer waits until its budget ends. A `conn_map` check peer therefore MUST
declare `option=linger:value=true` in a file whose fixture declares
`StopsDaemon`, and the parser refuses the file without it.
<!-- source: internal/test/runner/peer_contract.go -- validateMappedPeerLingers -->
<!-- source: internal/test/peer/peer_connmap.go -- processConnBatch, closeConnBatch, awaitEOR -->
<!-- test: internal/test/peer/conn_map_linger_test.go -- TestMappedPeerStaysUpForTheMarkerAForwardOvertook, TestMappedPeerHoldsItsScriptsForEveryMarker -->

Who stops the daemon decides which side may still be talking to it. For a
compiled fixture that does not declare `StopsDaemon`, the runner waits for its
check peers to exit and then signals the daemon, so a non-lingering peer's
completion ends ze at once: an engine call the fixture still has in flight,
even a `request quiesce`, then fails on the closed connection. Such a fixture
MUST make no engine call after the point at which its peer can complete. When
the fixture has work after that point, the peer lingers and the fixture ends
the test itself through `fixture.Observe`, declaring `StopsDaemon`
(`initial-sync-marker-beside-process-route.ci`, `api-eor-during-initial-sync.ci`,
`ipv4-announce-withdraw.ci`).
<!-- source: internal/test/peer/reject.go -- Peer.completed -->
<!-- source: internal/test/runner/runner_exec.go -- runOrchestrated, the default arm waits peers, then selfStop or terminateGracefully -->
<!-- source: internal/test/fixture/register_initial_sync_marker_beside_process_route.go -- markerBesideProcessRoute -->
<!-- source: internal/test/peer/checker.go -- Checker.consumeMatches -->
<!-- source: internal/test/fixture/register_initial_sync_barrier.go -- initialSyncBarrierRaw -->

The test peer's 100-millisecond read deadline is a cancellation poll, not a
frame boundary. Check, sink, echo and post-success linger consumers MUST retain
any partial BGP header or body across a recoverable idle timeout and resume the
same frame. Only a complete frame reaches expectations, rejections or echo
output; the following frame starts at its own header. Each retry returns through
the context check, so an unfinished frame cannot prevent teardown.
<!-- source: internal/test/peer/message.go -- messageReader.readMessage -->
<!-- source: internal/test/peer/peer.go -- Peer.runMessageLoop -->
<!-- source: internal/test/peer/reject.go -- Peer.holdSession -->

#### Choosing between `needs-linux`, `caps=`, and `skip-os`

| The `.ci` test ... | Use |
|--------------------|-----|
| Only validates config (`ze config validate -`), parses, or runs an offline `ze show` / `ze env`, and does not assert acceptance of a Linux-only host default | Nothing. It runs natively on every OS |
| Validates acceptance with an omitted backend whose host default exists only on Linux | `option=needs-linux`, without `caps=` |
| Boots a daemon that APPLIES Linux-only config (interface, VLAN, firewall, L2TP kernel) | `option=needs-linux` |
| The same, and needs privileged network configuration (creates interfaces, brings links up, programs netlink routes) | `option=needs-linux:caps=net-admin` |
| The same, and opens a raw or packet socket (`resolve ping`, traceroute) | `option=needs-linux:caps=net-raw` |
| The same, and loads eBPF | `option=needs-linux:caps=bpf` |
| The same, and sets the system clock (the NTP plugin restoring persisted time) | `option=needs-linux:caps=sys-time` |
| The same, and starts a container (namespaces, a root mount and a control group on the host) | `option=needs-linux:caps=sys-admin` |
| Asserts what a daemon WITHOUT a capability meets (a listener on a privileged port refused for CAP_NET_BIND_SERVICE) | `option=needs-linux:lacks-caps=net-bind` |
| Asserts what ze answers when a system tool is not installed (`e2fsck`) | `option=needs-linux:lacks-tool=e2fsck` |
| Skips on one non-Linux OS for a reason unrelated to the kernel | `option=skip-os:value=darwin` |
| Builds or boots for one target arch, which only a CPU of that arch can do | `option=needs-arch:value=arm64` |
| Needs an optional heavyweight artifact the checkout does not carry | `option=needs-path:value=<repo-rel>:hint=<cmd>` |
<!-- source: internal/test/runner/record_parse_option.go -- parseOptionNeedsLinux, parseOptionSkipOs, parseOptionNeedsArch, parseOptionNeedsPath -->

Offline validation judges the current host. For example, the interface backend
defaults to `kernel` on Linux and has no default on other hosts. A test that
asserts acceptance with that backend omitted uses `needs-linux` to name where
its question applies. It requires no capability because it changes no kernel
state. A workstation SKIP proves no acceptance: run the exact draft or live
test in Ze's Linux guest and require an executed PASS.
<!-- source: internal/component/iface/default_linux.go -- defaultBackendName -->
<!-- source: internal/component/iface/default_other.go -- defaultBackendName -->
<!-- source: internal/test/runner/parsing.go -- ciFileParser.parseNeedsLinux -->
<!-- source: internal/test/runner/record_parse_option.go -- parseOptionNeedsLinux -->

`caps=` takes a comma-separated list, so a test that programs netlink sockets and loads
eBPF declares `caps=net-admin,bpf` and is gated on both. An unknown token is a
parse error on every host, macOS included, so a typo cannot silently disable the
gate.

`caps=net-admin` exists because Linux alone is not the requirement. On an
unprivileged Linux host, a CI runner or a rootless container, a test that
applies interface config does not fail cleanly: the interface plugin fails its
configure handshake with `operation not permitted` and the DAEMON exits 1, then
the TEST hangs because its check peer waits for a session the exited daemon will
never open. The gate reads `CapEff` from `/proc/self/status`, not uid 0: a
setcap'd binary holds the capability without being root, and a restricted
container can be root without it.

An unreadable status file, malformed `CapEff`, or missing `CapEff` is an admission
failure naming the probe cause, not evidence that capabilities are present or
absent. Both `.ci` and `.et` discovery retain that failure before execution.
Feature and RFC placement both parse the file and propagate a probe failure
before asking whether the case needs a guest. A valid capability set
that lacks a declared bit still produces the documented capability skip.
<!-- source: internal/test/runner/caps_linux.go -- probeCaps, probeCapsFile -->
<!-- source: internal/test/runner/record_parse_option.go -- parseOptionNeedsLinux -->
<!-- source: internal/test/runner/caps.go -- NeedsGuest -->
<!-- source: internal/le/feature/recordrun_buildtags.go -- placeFeatureCI -->

A `caps=` test does not run in the merge gate. `./le verify worktree` runs
unprivileged, so the marker turns an opaque hang into an honest skip there, and
the coverage relocates to `.github/workflows/qemu-nightly.yml`.
`TestCapabilityGatedTestsHaveANativeVMHome` fails when that link is broken:
marking a test with a capability nobody's CI has would be a coverage deletion
wearing a skip's clothing.

<!-- source: internal/test/runner/caps.go -- capsRequired, capsAccepted -->
<!-- source: internal/test/runner/caps_linux.go -- probeCaps, the CapEff read -->
<!-- source: internal/le/workflowcheck/workflowcheck_test.go -- TestCapabilityGatedTestsHaveANativeVMHome -->

#### Capabilities the daemon must not hold

`lacks-caps=` is the mirror of `caps=`. A test that proves what an
unprivileged daemon meets, such as
`test/plugin/bgp-listen-privileged-port-refused.ci` asserting the refusal of a
BGP listener on 127.0.0.1:178, goes red for the host rather than for ze when ze
holds the capability: ze binds the port and starts. The test declares
`option=needs-linux:lacks-caps=net-bind`, and the runner skips it, naming the
capability it found and the remedy, when the process that will run ze holds
any listed token. It runs only when ze holds none.

The credential judged is the one `caps=` judges. In the per-test netns mode ze
runs as `ZE_TEST_UID` with exactly the systemd unit's grant
(`netnsDaemonCapBits`), whatever the root runner holds, so a token is held when
that grant carries it. Off netns mode the runner and ze share one credential,
and the runner's `CapEff` decides. A token can be in `caps=` or `lacks-caps=`,
never both.

Such a test has no home in the QEMU guest: its runner is root, and its
netns-mode daemon is granted `cap_net_bind_service`. `NeedsGuest` therefore
answers false for it, and its skip reason names an unprivileged Linux host
instead of `./le test qemu ci test <path>`. It runs where the gated suites run
unprivileged: the developer machines and GitHub's runners.

The option judges capabilities only. A sysctl that changes the same outcome,
such as `net.ipv4.ip_unprivileged_port_start` at or below the test's port, has
no option: the test's header states the default it assumes (1024).
<!-- source: internal/test/runner/record_parse_option.go -- parseOptionNeedsLinux, parseCapsTokens, applyLacksCapsGate, lacksCapsAdvice, applyLacksToolGate -->
<!-- source: internal/test/runner/caps.go -- daemonHeldCaps, daemonHoldsToken, NeedsGuest -->

### OPEN Behaviors

| Value | Description |
|-------|-------------|
| `send-unknown-capability` | Add unknown capability (code 66) to OPEN |
| `inspect-open-message` | Validate received OPEN against expectations. A NOTIFICATION ze sends in place of the OPEN (a held-down peer refusing a connection) is judged the same way and gets no reply (`test/plugin/peer-admin-shutdown-inbound.ci`) |
| `send-unknown-message` | Send unknown message type (255) after OPEN |
| `drop-capability` | Remove a capability from ze-peer's OPEN response |
| `add-capability` | Add a capability to ze-peer's OPEN response |
| `router-id` | Send an explicit BGP Identifier instead of the mirrored one |
| `hold-time` | State the Hold Time of the OPEN body (`seconds=<N>`) |
| `graceful-restart` | State ze-peer's own Graceful Restart capability (`restart-time=<N>`, `family=`, `forward-state=`) |
| `llgr` | State ze-peer's own Long-Lived Graceful Restart capability (`stale-time=<N>`, `family=`, `forward-state=`) |
| `paths-limit` | State ze-peer's own PATHS-LIMIT entries (`family=`, `limit=<N>`) |
<!-- source: internal/test/peer/expect_keys.go -- peerValueArms "open"; internal/test/peer/open.go -- buildOpen -->

### Sender Facts (hold-time, graceful-restart, llgr, paths-limit)

Each of these four values states a fact about ZE-PEER that a receiver acts on.
They exist because a mirror asserts sameness: mirrored, each one made ze read its
own configuration back out of the peer's OPEN and believe the peer had said it.

```
option=open:value=hold-time:seconds=<N>
option=open:value=graceful-restart:restart-time=<N>[:family=<f>[,<f>]][:forward-state=true|false]
option=open:value=llgr:stale-time=<N>[:family=<f>[,<f>]][:forward-state=true|false]
option=open:value=paths-limit:family=<f>[,<f>]:limit=<N>
```

| Key | Range | What reads it |
|-----|-------|---------------|
| `seconds` | 0, or 3 to 65535 | `session_negotiate` takes the smaller of this and ze's `receive-hold-time`, then calls `timers.SetHoldTime`. RFC 4271 Section 4.2. 1 and 2 fail the file |
| `restart-time` | 0 to 4095 | `grStateManager.onSessionDown` arms the restart timer on it, `runPeer` gives it to `startEORTimer`, and `show bgp peer` prints it. RFC 4724 Section 3 gives the field 12 bits |
| `stale-time` | 0 to 16777215 | `enterLLGRLocked` arms one timer per family on it, lowered first to the `max-stale-time` of ze's entry (one day when not set). RFC 9494 Section 3 gives the field 24 bits |
| `limit` | 0 to 65535 | The Max Paths field of the code 76 entry this peer advertises. `pathsLimitAdmission.filter` drops paths past it, so ze sends this peer no more than `limit` paths for one prefix |
| `family` | a family name, or a comma-separated list | The `<AFI, SAFI, Flags>` tuples of code 64, the 7-octet tuples of code 71, and the entries of code 76 |
| `forward-state` | `true` (default) or `false` | The F bit of every tuple. `onSessionReestablished` purges the stale routes of a family whose F bit is clear |

**The families are what make graceful restart act at all.** RFC 4724 Section 3
pairs the Restart Time with a tuple list, and `onSessionDown` builds its stale
family set from that list and returns without dispatching anything when the set is
empty. Ze's own code 64 carries the time and no tuples (`parseGRCapValue`), so
until ze-peer owned the value, `retain-routes`, `mark-stale` and `purge-stale`
were never dispatched in any test.

**A file that states none of them gets the harness's own defaults, never ze's.**

| Fact | Default |
|------|---------|
| Hold Time | 65535, the largest the two-octet field states. RFC 4271 Section 4.2 takes the smaller of the two, so the negotiated value stays ze's own and no existing test changes cadence. Only a `.ci` stating a smaller one opts in |
| Restart Time | 300 seconds, longer than any functional test runs |
| Long-Lived Stale Time | 600 seconds |
| Max Paths | 65535, which bounds nothing |
| Software version (code 75) | `le test peer`. It has no option, because no session decision turns on it: `capability.Parse` holds no code-75 arm and the only reader is the offline `ze bgp decode` |
| Families, for all three capabilities | the families ze-peer's own OPEN advertises, read from its Multiprotocol capabilities. An OPEN carrying none is an `ipv4/unicast` speaker (RFC 4760 Section 8) |

Two refusals fail the file rather than dropping a line in silence:

- Stating a fact AND `add-capability` or `drop-capability` for the same code. The
  stated octets would win, and the typed line would be read, validated and then
  lost.
- Stating a fact for a capability **ze does not offer**. The capability SET
  le test peer sends mirrors ze's, so the value would have no place to go. Configure
  ze to offer the capability, or drop the option.

<!-- source: internal/test/peer/expect.go -- parseOpenHoldTime, parseGracefulRestartDecl, parseLLGRDecl, parsePathsLimitDecl -->
<!-- source: internal/test/peer/open_capability.go -- ownedCapabilities, refuseUnofferedDeclarations -->

### BGP Identifier Control (router-id)

```
option=open:value=router-id:id=<a.b.c.d>
```

Ze-peer's default OPEN carries ze's own BGP Identifier with the last octet incremented, which is always a distinct, valid identifier. This option replaces it outright, so a test can present an identifier the default can never produce: `0.0.0.0`, or ze's own router-id (RFC 6286 Section 2.2 rejects both, the second only from an internal peer). A malformed or IPv6 value fails the file when it is read. It was ignored until 2026-09-08, which sent the DEFAULT identifier from a test that asked for an invalid one: the file then tested the valid identifier and passed.

<!-- source: internal/test/peer/expect.go -- parseOpenRouterID; internal/test/peer/open.go -- openIdentity -->

### Capability Control (drop-capability / add-capability)

Ze-peer mirrors the capability SET of ze's OPEN, so a `.ci` that says nothing about capabilities still negotiates whatever ze offers. It does NOT mirror the values that describe the SENDER. The AS, the BGP Identifier, the Hold Time, the Role (code 9), the Graceful Restart time, families and flags (code 64), the ADD-PATH directions (code 69), the Long-Lived Graceful Restart stale time and flags (code 71), the FQDN (code 73), the software version (code 75) and the PATHS-LIMIT entries (code 76) are each resolved from the test's own configuration and written into ze-peer's OPEN, because a mirror asserts sameness and every one of those facts is about the speaker rather than about the session. `ownedCapabilities` (`internal/test/peer/open_capability.go`) is the list: a code absent from it is mirrored by construction.

The `drop-capability` and `add-capability` options act on that reconciled OPEN at wire level, allowing tests to control exactly which capabilities ze-peer advertises.

**A capability the `.ci` states REPLACES the one ze-peer would have resolved.** An `add-capability` naming any resolved code -- 9, 64, 65, 69, 71, 73, 75 or 76 -- is sent as written and ze-peer adds no second capability of that code, so a file that drops a code and adds it back gets exactly what it asked for. Dropping code 65 removes the four-octet AS capability, which leaves the two-octet My Autonomous System field as the only carrier of the peer's AS: above 65535 that field can carry AS_TRANS alone, which is what RFC 6793 Section 3 defines for a speaker with no two-octet AS.

**An `add-capability:code=65` carrying four octets IS the AS declaration, and the My Autonomous System field follows it.** It outranks `option=asn` and the derivation, because it names the octets that reach the wire and RFC 6793 Section 4.1 makes those the octets a receiver reads. Letting the header field come from anywhere else would put two ASNs in one OPEN, which is the disagreement ze answers with NOTIFICATION 2/2 Bad Peer AS. A stated code 65 of any OTHER length declares no AS: it is a malformed capability the test is driving on purpose, so it is sent as written and the header field keeps the AS the rest of the configuration resolved. That is the one case where the two carriers differ, and they differ because the `.ci` asked.

**Drop a capability:**

```
option=open:value=drop-capability:code=<N>
```

Removes the capability with the given code from ze-peer's OPEN response. The peer will not see this capability in the mirrored OPEN.

**Add a capability:**

```
option=open:value=add-capability:code=<N>:hex=<value-bytes>
```

Adds a capability with the given code and hex-encoded value bytes to ze-peer's OPEN response.

| Key | Description |
|-----|-------------|
| `code` | Capability code (1-255), e.g., 65 for ASN4, 2 for route-refresh |
| `hex` | Hex-encoded capability value bytes (only for add-capability) |

**Use case: testing capability mode enforcement:**

When Ze is configured with `require` mode for a capability, it sends a NOTIFICATION if the peer lacks that capability. To test this, use `drop-capability` to make ze-peer omit the capability from its response:

```
# Test: Ze requires ASN4, ze-peer drops it → Ze should send NOTIFICATION
option=open:value=drop-capability:code=65
```

When Ze is configured with `refuse` mode, it sends a NOTIFICATION if the peer has a capability. To test this, the default mirror behavior already includes the capability, but `add-capability` can add capabilities not in the original OPEN:

```
# Test: Add a custom capability for refuse testing
option=open:value=add-capability:code=73:hex=067A652D626770
```

**Multiple overrides** can be combined:

```
option=open:value=drop-capability:code=65
option=open:value=drop-capability:code=2
option=open:value=add-capability:code=73:hex=067A652D626770
```

### UPDATE Behaviors

Routes ze-peer sends after the OPEN handshake, before it starts matching
expectations.

| Value | Keys | Description |
|-------|------|-------------|
| `send-default-route` | none | Send one UPDATE for `0.0.0.0/32` via `192.0.2.1`, an address no test host holds, so the route passes the RFC 4271 Section 6.3 next-hop check |
| `send-route` | `prefix`, `origin-as`, `next-hop`, and optionally `as-path`, `as-set`, `originator-id`, `cluster-list`, `label` | Send one UPDATE for one prefix. Repeat the line for more |
| `send-bulk` | `prefix`, `count`, `next-hop`, and optionally `max-msg`, `eor` | Generate `count` sequential prefixes from `prefix` and send them as whole BGP messages |
| `withdraw-route` | `prefix`, and optionally `after-file` | Withdraw one IPv4 or IPv6 CIDR prefix immediately after OPEN (or once `after-file` appears). Repeat the line for more |
<!-- source: internal/test/peer/expect_keys.go -- peerValueArms "update"; internal/test/peer/expect.go -- parseBulkSpec, parseWithdrawRoute -->
<!-- source: internal/test/peer/peer.go -- Peer.flushReadyWithdrawals -->

`send-default-route` and `send-route` build the AS_PATH that a real speaker
sends. On an eBGP session, where ze-peer's OPEN AS differs from ze's, the path
starts with ze-peer's own AS (RFC 4271 Section 5.1.2). An `origin-as` that
names a different AS follows it, so `origin-as=65001` from AS 65002 sends
`[65002 65001]`. On iBGP the path is `origin-as` alone, or empty. An `as-path`
key is the whole path and goes out as written. Ze drops a route from an eBGP
neighbor whose leftmost AS is not the neighbor's (RFC 4271 Section 6.3), so a
hand-written `hex=` UPDATE from an eBGP peer MUST start its AS_PATH with that
peer's AS.
<!-- source: internal/test/peer/message.go -- asPathAttr; defaultRoute -->
<!-- source: internal/test/peer/open.go -- ebgpSenderAS -->

`send-bulk` writes the AS_PATH of a route ze-peer originates (RFC 4271 Section
5.1.2): on eBGP one AS_SEQUENCE holding ze-peer's own OPEN AS, on iBGP an empty
AS_PATH, whose length field is zero. It takes no `origin-as` key, and refuses
one as it refuses any key it does not read.
<!-- source: internal/test/peer/inject.go -- buildUpdates; writeASPath -->

These two generated-route behaviors include `LOCAL_PREF=100` on iBGP and omit
LOCAL_PREF on eBGP, including labeled `send-route` UPDATEs. The session kind
comes from the OPEN exchange, not an option in the fixture. RFC 4271 Section
5.1.5 requires LOCAL_PREF on internal advertisements and forbids it on external
advertisements except within confederations. Raw `hex=` injection remains
unchanged, so a test can still send deliberately malformed attributes.
<!-- source: internal/test/peer/message.go -- buildIPv4RouteMsg; buildLabeledRouteMsg -->

**Generating one oversize UPDATE (`max-msg`):**

```
option=update:value=send-bulk:prefix=10.0.0.0/24:count=16373:next-hop=10.0.0.1:max-msg=65535
```

`max-msg` caps one generated message, header included. It defaults to the RFC
4271 limit of 4096, and accepts 23 to 65535. Raise it to 65535 when the session
negotiates the Extended Message capability (RFC 8654), which ze advertises when
the peer carries `capability { extended-message enable }`. Prefixes that do not
fit one message spill into the next, so the example above is exactly one 65535
byte message: a 65516 byte body, the largest BGP permits.

Use it whenever a test needs an UPDATE too large to write as a hex literal. A
max-size message is 131070 hex characters, which is past the 64 KiB line limit
of both `.ci` scanners and past what a reviewer can check. It is also the only
way to hand the daemon a single oversize body: splitting the same prefixes
across several standard messages is a different input, because the daemon
decides per message.

A malformed key fails the test load rather than sending nothing. That is
deliberate: a spec that silently degraded to `count=0` would let a test asserting
a route was NOT forwarded pass because no route was ever offered.
<!-- source: internal/test/peer/inject.go -- InjectSpec.MaxMsgLen, buildV4Unicast -->

## Commands

```
cmd=<type>:key=value[:key=value...]
```

### API Commands

```
cmd=api:conn=<N>:seq=<N>:text=<command>
```

| Key | Description |
|-----|-------------|
| `conn` | Connection number (1-4) |
| `seq` | Sequence number within connection |
| `text` | API command text |

### Example

```
cmd=api:conn=1:seq=1:text=update text origin igp next-hop 10.0.1.1 nlri add 10.0.0.0/24
```

### Process Commands (Foreground/Background)

For orchestrating multiple processes:

```
cmd=background:seq=<N>:exec=<command>[:stdin=<name>][:name=<handle>][:timeout=<dur>][:ready=<text>]
cmd=foreground:seq=<N>:exec=<command>[:stdin=<name>][:timeout=<dur>][:exit=<N>]
cmd=stop:seq=<N>:name=<handle>[:signal=kill|term][:await=<text>]
```

| Key | Description |
|-----|-------------|
| `seq` | Execution order (lower first) |
| `exec` | Command to execute. In per-test netns mode every child runs as `ZE_TEST_UID`, ze and helpers alike (scripts, interpreters, `le` fixtures, the peer, background processes), so a helper's `ze cli` opens the daemon's store as its owner; a helper also holds the guest `le` copy's capability grant as ambient capabilities, while ze keeps its file capabilities. A `go test` over the module's packages runs in the checkout and keeps the runner's credential, and `option=needs-linux:daemon=root` keeps every child root (`netnsChildDropped`, `dropNetnsChild`). |
| `stdin` | Stdin block name to pipe |
| `timeout` | Foreground test budget, or background process lifetime (e.g., `10s`). |
| `exit` | Exit code asserted for **this** command (0..255). See below. |
| `name` | Handle for a background process, so a later `cmd=stop` can target it. |
| `ready` | `cmd=background` only: text the process prints once it can serve. See below. |
| `signal` | `cmd=stop` only: `kill` (SIGKILL, default) or `term` (SIGTERM). |
| `await` | `cmd=stop` only: text the named process must have printed before the runner signals it. See below. |

Markers may appear in any order; each value runs to the next key in the table
above, whichever key that is.

**The table is the whole vocabulary. Any other `:<word>=` on a `cmd=` line fails
the file**, naming the key, the accepted set and the line. The scan reads the
whole line, `exec=` included, because that is exactly where a key the parser
does not read ends up: a value runs to the next KNOWN key, so an unknown one is
swallowed into the value before it rather than dropped.
`cmd=foreground:seq=2:exec=ze -:stdin=ze-bgp:timeout=15s:env=ZE_FWD_WRITE_DEADLINE=10s`
parsed with `timeout="15s:env=ZE_FWD_WRITE_DEADLINE=10s"`, so the line got
neither the timeout it declared nor the variable, and every assertion still
passed. Set an environment variable with `option=env:var=<name>:value=<value>`.

A ze key that a command inside a `tmpfs=` script must read is declared under
its shell spelling (`ZE_SSH_PASSWORD`, not `ze.ssh.password`). The script runs
under `sh`, and dash, which is `sh` on the Linux test machines, drops every
inherited variable whose name is not a shell identifier, so the dotted name
never reaches the script's children. `env.Get` reads both spellings as one
key, so a command the runner starts directly reads either. A `ze cli` that
loses `ze.ssh.password` this way sends the stored hash as its token: local
authentication accepts it and a TACACS+ server refuses it
(`test/plugin/rib-pipe-received-count-accounted.ci`).
<!-- source: internal/core/env/env.go -- Normalize, ShellSafe -->
<!-- source: internal/component/cli/sshclient/client.go -- resolvePassword -->

One consequence: a command carrying a `:<word>=` span of its own cannot be
written on a `cmd=` line. Put the text in a `tmpfs=` file when the command can
read it from one (a config, a `stdin=` block). Otherwise a compiled fixture in
`internal/test/fixture` builds the command. A `tmpfs=` script is not an answer
("A step never runs a script of its own", below). When the span is text inside
one argument, a quote directly after its colon ends it, and the quote does not
reach the process: `~ze~r:"AHpl=show bgp"` gives the argument `~ze~r:AHpl=show bgp`.

`timeout=` must be a Go duration (`10s`, `1m30s`). Both readers of the value
keep their own default when it does not parse, so it is refused here instead.
<!-- source: internal/test/runner/record_parse_cmd.go -- cmdExecKeys, cmdStopKeys, parseCmdExec -->
<!-- source: internal/test/runner/record_parse_keys.go -- checkMarkerKeys -->
<!-- test: internal/test/runner/record_parse_cmd_test.go TestCmdUnknownKeyRefused, TestCmdUnknownKeyNotSwallowedIntoExec -->

The test deadline ends the whole process tree of every `cmd=` process. Each one
leads its own process group, and the deadline kills that group, so a fixture's
daemon dies with the fixture. A descendant that left the group cannot hold the
test open either: the runner stops reading its output pipes 10s after the kill.
<!-- source: internal/test/runner/runner_exec_util.go -- boundProcessDeadline, processWaitDelay -->
<!-- test: internal/test/runner/process_deadline_test.go TestStartedProcessDeadlineEndsTheTree -->

Every successful start has one Wait owner. Normal completion, named stop,
timeout, and early failure join that owner before the runner removes input
files or releases ports. A peer drain whose grace expires stops and reaps the
peer before reading its final output.
<!-- source: internal/test/runner/process_owner.go -- ownedProcess, cleanup -->
<!-- source: internal/test/runner/runner_exec_util.go -- drainPeers -->

**Background:** Starts and keeps running until its timeout, an explicit stop, or test completion.
**Foreground:** Setup commands finish before the next step. A `ze` daemon starts
without blocking later steps. Its peers or observer determine when teardown starts.
**Stop:** Terminates a named background process mid-test (see below).

Every foreground helper (any program other than `ze` and the test peer) is
waited for, the last `cmd=` line included. Its `exit=` assertion checks its own
status before the next command starts. Without `exit=`, an intermediate helper
must exit zero. The final helper can instead declare `expect=exit:code=`.
If it declares both, both must match. With neither, it must exit zero.
A helper still running at the test deadline fails it as a timeout that
names the command: a process the test does not wait for is `cmd=background`.

Until 2026-10-14 the last helper was classed with the daemons: started, torn
down with no `Wait` unless `expect=exit:code=` was declared, so its output
reached the accumulators only if it won that race, and a helper that never
exited passed as a daemon. `test/ui/update-serve.ci` started its server that
way and now declares it `cmd=background`.
<!-- source: internal/test/runner/runner_exec.go -- runOrchestrated, the last-helper arm and lastHelperErr -->
<!-- test: internal/test/runner/last_helper_test.go TestLastForegroundHelperOutputIsWaitedFor, TestLastForegroundHelperThatNeverExitsTimesOut, TestLastForegroundHelperExitCodeIsItsOwn, TestLastHelperRejectReadsToTheEndOfTheRun -->

When an embedded observer sends `request shutdown`, teardown waits out that
daemon's bounded self-stop grace before it stops any other background process,
whatever order those processes started in. A helper the daemon still talks to
during its own shutdown stays up for that wait.

<!-- source: internal/test/runner/runner_exec.go -- runOrchestrated, startBackgroundLifetime -->
<!-- source: internal/test/runner/runner_exec_util.go -- tmpfsRequestsDaemonShutdown, terminateAfterSelfExit -->

#### How an `exec=` value becomes argv

The runner splits the value on spaces and tabs, and a span inside `"` or `'`
stays ONE argument. Quote an argument that carries a space or a pipe, exactly as
you would in a shell:

```
cmd=foreground:seq=1:exec=ze cli -c "show config dump - | json":stdin=config
```

`-c` receives `show config dump - | json`, and the quotes do not reach the
process. Three limits apply:

- A backslash escape is not handled. `\"` is a backslash and a quote character,
  never a literal quote inside an argument.
- An unbalanced quote fails the test with `unclosed quote in ...`.
- No shell runs, so `|`, `>` and `$HOME` are ordinary characters inside an
  argument. The runner expands `$PORT`, `$PORT2` and `$PORT3`, and
  `le test fixture` expands the environment in its own arguments.

One splitter serves every suite, so a `cmd=` line produces the same argv
wherever it runs.

The first word selects the program. `ze` is the daemon under test, and
`le test <name>`, `le mock <name>` or another harness tool such as `le dns query`
(`docs/functional-tests.md`, "le dns query") runs the harness, which is the runner's own executable. Any
other head, a retired standalone harness name among them, is no head of the
runner's: it reaches the `PATH` lookup, finds no program, and fails the step.
A name that the suite compiled into its temporary directory
runs from there: the chaos suites compile `le`, so `exec=le chaos run ...`
runs that build. Any other name is found on the `PATH` the step itself gets,
in its order: the shim directory, which holds `ze` and `le`, then the
directory beside `ze`, then the inherited `PATH`. So a step reaches a
program the harness builds beside `ze` (`exec=ze-containerprobe ...`), and a
plugin `run "le test ..."` line in a config reaches the same binaries. A name
on none of them fails the step at its start with the `PATH` searched. Until
2026-11-16 the lookup read the runner's own `PATH`, which lacks the directory
beside `ze`, so the container probe was "not found in $PATH" in the guest.
<!-- source: internal/test/runner/runner.go -- childPathEnv, childLookPath -->
<!-- test: internal/test/runner/child_lookpath_test.go TestBareStepProgramResolvesBesideZe, TestBareStepProgramMissNamesTheSearchedPath -->

A step that runs an `le` action names the head `le`, never `./le`. An `le`
head reaches the build the suite chose, as above: the runner's own executable
when the suite compiled none. `./le` is the
repository's launcher script, and the runner drops `ZE_LE_BUILD_NAME` from
every child, so the launcher runs the newest shared build of HEAD in
`bin/builds/`: a suite started with `./le --name <build>` would then test a
binary built without its working-tree edits. The
appliance steps that exec `le test qemu ...` rely on this.

**A non-harness `le` step runs at the repository root, so a `tmpfs=` file's bare
name does not resolve on it.** `go`, `./le` and every `le` head other than a
harness command (`le test <name>`) or a stand-in server (`le mock <name>`) run in
the checkout, because their arguments name packages and paths there. Every other
step runs in the test's own directory, where the runner writes the `tmpfs=`
files. A non-harness `le` step that passes `peer.conf` by that name therefore
looks for it at the root and fails. Start it through a fixture:
`exec=le test fixture runner/run-to-file run le <words>` runs in the test's
directory, gives its child that directory, and exits with the child's status. Its
child `le` is the one the shim directory holds.
<!-- source: internal/test/runner/runner.go -- repositoryAnchoredBinary, childWorkingDirectory -->
<!-- source: internal/test/fixture/run_to_file_fixture.go -- runToFile -->

**A step never runs a script of its own.** A `.ci`, `.et` or `.wb` MUST NOT embed
a shell or Python helper in a `tmpfs=` block, and MUST NOT name `sh`, `bash` or
`python` in `exec=`. `TestNoPythonLeRemains` fails on every tracked test file
that does. It matches text anywhere in the file, comments included, and it
reads tracked files only, so a new file is refused once it is committed and not
while it is a draft. Another shebang or an `env` in front of the interpreter
gets past the match and breaks the same rule. What a script would do has a
direct form:

| A script that would | Write instead |
|---------------------|---------------|
| Replace a file, or write fixed text | A `tmpfs=` file, and `exec=cp <new> <live>` at the step that needs it |
| Wait for a file, or signal with one | `le test fixture plugin/bus-wait-file <path>` and `plugin/bus-touch-file <path>` |
| Keep a program's output in a file | `le test fixture runner/run-to-file` |
| Hold a program back until a file exists | `le test fixture runner/after-files` |
| Name the work directory in a config | `le test fixture runner/expand-workdir` |
| Write a file past a size limit | `le test fixture runner/fill-file` |
| Check that a log holds nothing | `exec=test ! -s <log>:exit=0`. It accepts an absent log and an empty one |
| Empty a log that a running process writes | `exec=truncate -s 0 <log>:exit=0`. Do not remove or replace the file: a mock that holds it open (`le mock irr`, `le mock peeringdb`) then writes to a file no step can read, and a later check that the log holds nothing always passes |
| Check the status of a `ze start` that must refuse its config, with more steps after it | `exec=le test fixture runner/run-to-file run ze start <config>:exit=1`. A `cmd=` line that starts a `ze` daemon itself refuses `exit=` |
| Set a kernel variable | `exec=sysctl -w <name>=<value>:exit=0` |
| Start a daemon, change something once it logged a line, then wait for another line | `cmd=background` with `name=` and `ready=`, the steps that change it, then `cmd=stop` with `await=` |
| Signal a plugin's process | `le test fixture daemon/signal-plugin` |
| Check that a text is absent | `reject=stdout:contains=` on the command's own step. A reject under a helper that is not the last one reads to the end of the run, so put that step last |
| Anything else | A compiled fixture of its own, with its decisions in a unit test (`ai/patterns/functional-test.md`) |

The arguments of these fixtures are in `docs/functional-tests.md`, "Steps that
replace a shell helper".
<!-- test: internal/le/contract_test.go TestNoPythonLeRemains -->
<!-- source: internal/test/fixture/register_run_to_file.go -- init -->
<!-- source: internal/test/fixture/register_after_files.go -- init -->
<!-- source: internal/test/fixture/register_expand_workdir.go -- init -->
<!-- source: internal/test/fixture/register_fill_file.go -- init -->
<!-- source: internal/test/fixture/register_signal_plugin.go -- init -->

An `option=env` directory keeps its meaning on such a step. A `.ci` that sets
`ZE_CONFIG_DIR`, `ze.data.dir`, `ze.crash.dir`, `ze.scratch.dir`, `HOME`,
`XDG_CONFIG_HOME` or `XDG_DATA_HOME` to a relative path (`value=.`) means its
own directory, so a step anchored at the repository root gets that value joined
to the test's directory, and every other step gets it as written. Until
2026-12-12 the anchored step got it as written: `le dns query` in
`test/plugin/dns-resolver-show.ci` resolved `ZE_CONFIG_DIR=.` at the root, and
its crash log wrote `crash/.pending/run-*.log` into the checkout. Any other
variable, a relative path among them, reaches every step as written.
<!-- source: internal/test/runner/record_dut_store.go -- dutEnv, workDirRelativeKeys, anchorRelativeDirectory -->
<!-- test: internal/test/runner/work_dir_test.go TestAnchoredStepKeepsTheTestsRelativePaths -->
<!-- source: internal/test/runner/runner_exec.go -- binNameLE head resolution -->
<!-- source: internal/test/runner/harness_exec.go -- ownExecutable, droppedFromChild -->

**Provenance:** until 2026-09-02 the `.ci` runner split the value on whitespace
alone while the parse suite honored quotes. The example above was already
published here, so four `test/ui` tests were written against it. `-c` received
only the first word of the quoted command, `ze cli` fell through to its SSH
client, and each test failed with `no credentials for 127.0.0.1:2222`.

<!-- source: internal/test/runner/runner_exec_util.go -- SplitCommand -->
<!-- source: internal/test/runner/runner_exec.go -- runExecCommands argv construction and binary resolution -->
<!-- source: internal/test/runner/runner.go -- setupBinShims -->
<!-- source: internal/test/runner/parsing.go -- runOneCommand, the parse suite's own execution -->
<!-- source: internal/test/fixture/fixture.go -- Run, os.ExpandEnv over the fixture's own arguments -->
<!-- test: test/runner/exec-quoted-argument.ci -- a quoted argument carrying a pipe reaches the callee as one argv element -->

#### `ready=` -- wait for a background process to serve

A background process that is not ze-peer gets 100ms to start before the next
step runs. That is a guess, and a loaded host makes it wrong. A fixture that
serves a socket the next step dials (a BMP collector, an RTR cache) then starts
after ze has already dialed, ze gets connection refused, and ze waits out its
reconnect interval: 30s for BMP (RFC 7854), 600s for RTR. The test fails as a
protocol stall.

`ready=<text>` removes the guess. The runner reads the process's stdout and
stderr, and it starts no later step until the text appears:

```
cmd=background:seq=1:exec=le test fixture plugin/bmp-sender-statistics-collector $PORT2:ready=BMP-COLLECTOR: listening on
cmd=background:seq=2:exec=le test peer --port $PORT:stdin=peer
cmd=foreground:seq=3:exec=ze --plugin ze.bgp-bmp -:stdin=ze-bgp
```

- The process MUST print the text AFTER it binds, never before.
- The wait has no deadline of its own. The test budget bounds it. When the
  budget ends first, the test fails with `background_never_ready`, and the
  message names the command, the text, and all output of the process.
- The key is refused on `cmd=foreground` and on a ze-peer line. A foreground
  command is already awaited, and ze-peer has its own "listening on" barrier.
  An empty value is refused because it matches any output.
- The text is a substring match, and any `:<word>=` span ends it, as with every
  other key.

<!-- source: internal/test/runner/record_parse_cmd.go -- parseCmdExec (ready=) -->
<!-- source: internal/test/runner/background_ready.go -- awaitBackgroundReady -->
<!-- source: internal/test/runner/runner_exec.go -- runOrchestrated, the readySW tee -->
<!-- test: internal/test/runner/record_parse_cmd_test.go TestParseCmdExecReady -->
<!-- test: internal/test/runner/background_ready_test.go TestAwaitBackgroundReady -->
<!-- test: test/runner/background-ready.ci -- a server that binds after 1s; the dial step connects only because of ready= -->

#### `cmd=stop` -- terminate a background process mid-test

A background process started with `name=<handle>` can be stopped at a chosen step
by `cmd=stop:seq=<N>:name=<handle>`. The runner looks the process up, signals it,
and **waits for it to exit before the next step runs**, so a later step can
deterministically observe what happens after the process dies (e.g. `show vpn
ipsec sa` emptying once an IKE responder is killed and DPD fires).

- `signal=kill` (default) sends **SIGKILL**: the process gets no chance to flush or
  send a protocol teardown. This is the choice for liveness/dead-peer tests where
  the peer must go **silent** (a clean shutdown would take a different code path).
- `signal=term` sends **SIGTERM**, escalating to SIGKILL if the process does not
  exit within the teardown grace period -- a graceful stop.

`await=<text>` holds the signal until the named process has printed the text on
its stdout or stderr. Use it when an assertion reads the last output of a
process that prints on its own schedule, such as a command that streams: without
it the stop cuts the stream wherever the process is.

```
cmd=background:seq=12:exec=ze cli -c "monitor container log":name=logstream
expect=stdout:pattern="sequence":\s*8
cmd=foreground:seq=13:exec=ze cli -c "request container restart name talking-log | json":exit=0
cmd=stop:seq=14:name=logstream:signal=term:await="sequence":8
```

- The runner watches the process from its start, so a text printed before the
  stop step counts.
- The wait has no deadline of its own. The test budget bounds it. When the
  budget ends first, or the process exits without printing the text, the test
  fails with `stop_text_never_printed`, and the message names the process, the
  text, which of the two ended the wait, and all output of the process.
- An empty value is refused because it matches any output.
- The text is a substring match, and any `:<word>=` span ends it, as with every
  other key.

Fail-closed: a `cmd=stop` naming a process that was never started (no matching
`name=`) **fails the test** with a clear error; it never silently no-ops, and it
can only ever signal a process the runner itself started (never an arbitrary PID).
Teardown still kills every remaining background process, and tolerates one the stop
step already reaped.

<!-- source: internal/test/runner/record_parse_cmd.go -- parseCmdExec (name=), parseCmdStop -->
<!-- source: internal/test/runner/runner_exec_util.go -- stopNamedBackground, stopBackgroundProcess -->
<!-- source: internal/test/runner/runner_exec.go -- modeStop step + namedBg registration -->
<!-- source: internal/test/runner/background_ready.go -- awaitBeforeStop, awaitText, stopAwaitText -->
<!-- test: internal/test/runner/record_parse_cmd_test.go TestParseStopBackgroundDirective, TestParseAndAdd_StopDirective -->
<!-- test: internal/test/runner/runner_stop_test.go TestStopBackgroundKillsNamedProcess, TestTeardownToleratesStoppedProcess -->
<!-- test: internal/test/runner/background_ready_test.go TestStopAwaitsText, TestStopAwaitTextFollowsTheHandle -->
<!-- test: test/runner/stop-background.ci -- full parse->start->stop->assert wiring proof -->

**Provenance:** added by spec-fixit-runner-kill-background to unblock end-to-end
peer-death observation (the deleted `test/ipsec/ipsec-dpd-timeout.ci` needed it).

#### `exit=` vs `expect=exit:code=` (per-command vs file-level)

`expect=exit:code=` is **file-level**: `Record.ExpectExitCode` is a single value
(a later `expect=exit:code=` silently overwrites an earlier one) and the runner
uses the final foreground helper's exit when the final command is a helper.
Otherwise, it uses the foreground daemon's exit, or the last quick-exit `ze`
command's exit when there is no daemon. Await fences retain their daemon/peer
exit selection. A file that runs several `ze config validate` commands
therefore asserts only the final one; every earlier command can exit with any code
and the test still passes.

Use `exit=` on the `cmd=` line to assert a specific command's own exit code. It is
checked the moment that command finishes, and names the offending `seq` on failure:

```
cmd seq=2 (ze config validate -): expected exit code 1, got 0
```

Foreground helpers honor `exit=` in both intermediate and final positions.
A helper mismatch retains its output and stops execution before the next command.
Inspect that output, then correct the helper or its `exit=` assertion.
Timeout and cancellation remain failures regardless of the declared exit code.
<!-- source: internal/test/runner/runner_exec.go -- runOrchestrated -->
<!-- test: internal/test/runner/helper_exit_test.go TestForegroundHelperCommandExit, TestForegroundHelperFileExit -->

Prefer `exit=` whenever a file runs more than one quick-exit `ze` command. A
"quick-exit `ze` command" is any foreground `ze` whose verb is not a daemon verb
(`hub`, `start`, `cli`, `monitor`) and which has no config-file argument or
`--web` flag.

For helpers and quick-exit `ze`, `exit=0` requires a successful wait. A nonzero
exit compares the child's reported status. A wait error with no readable exit
status, including an output pipe that exceeds its drain bound, fails the command
instead of being treated as zero. The failure retains output and names the
command and wait error. Check that the command runs to completion on this host,
then run the test again.
<!-- source: internal/test/runner/runner_exec.go -- runOrchestrated -->
<!-- test: internal/test/runner/quick_exit_test.go TestQuickZeCommandExit -->
<!-- test: internal/test/runner/quick_exit_linux_test.go TestQuickZeUnreadableExit -->

**`exit=` is accepted only where it is checked.** Only the two foreground arms
that await their process compare it: a foreground helper and a foreground
quick-exit `ze`. Every other command refuses `exit=` when the file is read,
naming the reason and the fix:

| Command | Why `exit=` is refused | Write instead |
|---------|------------------------|---------------|
| `cmd=background` | The runner never waits for it to exit; it is killed at teardown | `cmd=foreground`, or an `expect=` on what it produced |
| Foreground `ze` daemon | The runner synchronizes on it and tears it down; its status is the file-level one | `expect=exit:code=` |
| Foreground `le test peer` | The same as a foreground daemon | `expect=exit:code=` |

Until 2026-11-02 these lines parsed, and the assertion was dropped in silence.
`classifyStepArm` names the arm once for the parser and for `runOrchestrated`,
and `runOrchestrated` checks again before it dispatches, so a record built
without the parser cannot slip past either.
<!-- source: internal/test/runner/steparm.go -- classifyStepArm, stepArm.assertsExit, checkExitAssertable -->
<!-- source: internal/test/runner/record_parse.go -- EncodingTests.parseCmd -->
<!-- test: internal/test/runner/steparm_test.go TestParseRefusesExitTheArmDrops, TestStepArmAssertsExitOnlyOnAwaitedArms -->

#### Every stream assertion sits under a command and is scoped to it

Every `expect=stdout:`, `reject=stdout:`, `expect=stderr:` and `reject=stderr:`
line belongs to the `cmd=` line directly above it. Position is the grammar: the
line means what its place in the file says it means.

What each line reads depends on its kind, and no reject reads less than it
did before the scoping:

| Line | Reads |
|------|-------|
| `expect=stdout:`, `expect=stderr:` (`contains=`, `pattern=`) | The stream it names, in the span of the command above it |
| `reject=stdout:contains=`, `reject=stdout:pattern=`, `reject=stderr:contains=` | Both streams of the span of the command above it: the stream name selects nothing. Under the last foreground helper, both streams from its start to the end of the run |
| `reject=stderr:pattern=` | The WHOLE run's stderr, wherever the line sits: a log check |

An expect cannot be satisfied by output its author never named. A
`reject=stderr:pattern=` is the file-wide log check it always was (a panic, a
fatal error, a level a daemon must not log), so it sees every daemon in the
file, one started after it included, and its position is irrelevant. A
`contains=` reject has been scoped to its command since 2026-09-14, so it cannot
trip on a sibling command's output. A reject failure names where the text sits,
narrowed to the latest command whose span inside the asserting one holds it:
`cmd seq=1 (ze start): output unexpectedly contains "panic" on stderr, found
inside the output span of cmd seq=2 (le test fixture x)`. That names a span,
not an author: a daemon's span covers every byte a later command wrote too.
<!-- source: internal/test/runner/runner_output_assert.go -- checkCommandAssertions, rejectSpan, forbid, commandWithin -->
<!-- source: internal/test/runner/runner_validate.go -- validateLogging, reject=stderr:pattern= -->
<!-- test: internal/test/runner/stream_scope_test.go TestRejectUnderASiblingIgnoresTheDaemon, TestStderrPatternRejectReadsTheWholeRun, TestRejectUnderTheDaemonSeesLaterOutput, TestRejectReadsBothStreamsOfItsSpan, TestRejectNamesTheNarrowestWriter, TestExpectUnderAFixtureIgnoresTheDaemon -->

- **A line with no `cmd=` above it is refused at parse time**, naming the file
  and the line. It named no command's output, so there was nothing for it to
  assert. Move it below the `cmd=` line that produces what it describes.
- **A line under a `cmd=stop` is refused for the same reason.** A stop directive
  terminates a named background process; it runs no program and writes nothing.
- **On an expect, the stream name selects the stream.** `expect=stdout:` reads
  the command's stdout span alone and `expect=stderr:` its stderr span alone. A
  miss whose needle the command wrote to the other stream says so. Until
  2026-10-14 a span covered both streams, so a stdout assertion passed on text
  written to stderr. A command-scoped reject still reads both streams, because
  one stream would check less than it did.
<!-- source: internal/test/runner/runner_output_assert.go -- checkCommandAssertions, commandStdout, commandStderr -->
<!-- test: internal/test/runner/stream_scope_test.go TestStreamAssertionReadsTheStreamItNames, TestStreamAssertionMissNamesTheOtherStream -->
- **`expect=stderr:pattern=` reads what `expect=stderr:contains=` reads**: the
  stderr span of the `cmd=` line above it. Until 2026-10-14 it read the whole
  run's stderr, so a regex under one command matched a line another command
  wrote. An expected pattern about a daemon's log lines therefore sits under
  the `cmd=` line that runs the daemon. `reject=stderr:pattern=` still reads the
  whole run's stderr. A pattern inside a `stdin=peer` block is parsed after the
  file's `cmd=` lines, so it belongs to the last of them.
<!-- source: internal/test/runner/record_parse.go -- parseExpect, parseReject, assertionTarget -->
<!-- test: internal/test/runner/stream_scope_test.go TestStderrPatternIsScopedToItsCommand, TestStderrPatternNeedsACommand -->

A command's span is the half-open slice of the run's two accumulators it wrote
between starting and finishing. A quick-exit `ze` marks both ends around its own
fold, so its span is exact. A background process is still writing when the test
ends, and a foreground daemon's bytes arrive throughout its life, so both close
at the final lengths: a long-running command's span can therefore contain bytes
a later command wrote. A foreground helper's span runs from its start to the
end of the run unless it is the last helper or a quick `ze` command, so an
expect under a helper earlier in the file can be satisfied by a later
command's output. The last helper's span ends when it exits, so an expect
under it reads only what it wrote; a reject under it still reads both streams
from its start to the end of the run, so the daemon teardown that follows is
still forbidden. A command the run never reached has an EMPTY span, never the
whole buffer.

A `le test peer` command's output is in no span. The runner captures a test
peer's stdout and stderr in that peer's own buffers, which feed its verdict
and the PEER OUTPUT section of a failure report, and never in the run's two
accumulators. An `expect=stdout:` or `expect=stderr:` line under a peer's
`cmd=` line therefore reads none of what the peer printed, and fails with
"output does not contain" while the text is on screen under PEER OUTPUT. What
a peer received is asserted by its `expect=bgp` lines. What the daemon did
about the peer is asserted on the daemon's log, under the daemon's `cmd=` line
(`test/plugin/session-peer-stops-reading.ci`).
<!-- source: internal/test/runner/runner_exec.go -- runOrchestrated, the isPeerExec arm of the output capture -->

Output snapshots taken between commands do not finish an open span. The runner
closes it only after the output writers have joined, including deferred child
cleanup on an early error. Until 2026-11-03, saving a foreground helper's output
also closed background and daemon spans, so later output reached the report but
not the assertions under those commands.
<!-- source: internal/test/runner/runner_output_assert.go -- setClientOutput, finalizeClientOutput -->
<!-- source: internal/test/runner/runner_exec.go -- runOrchestrated -->
<!-- test: internal/test/runner/last_helper_test.go TestBackgroundSpanSurvivesIntermediateHelper, TestEarlyErrorFinalizesOutputSpans -->

With `--save`, the orchestrated runner writes the final client and peer stdout
and stderr, expected messages, and received wire messages once after the child
owners finish. This includes a helper failure or timeout that returns before
normal teardown. Saving preserves the original verdict; a write failure is
reported as a warning rather than replacing the test's failure.
<!-- source: internal/test/runner/runner_exec.go -- runOrchestrated -->
<!-- source: internal/test/runner/runner_output.go -- saveTestOutput -->
<!-- test: internal/test/runner/last_helper_test.go TestFailedOrchestratedRunSavesLateOutput, TestEarlySaveWaitsForOwnedWriterJoin -->

**This replaced a file-level check over one combined buffer.** Every expect
used to read `Record.ClientOutput`, the concatenated stdout AND stderr of every
command in the file, so an assertion could be satisfied by a command its author
never named. Two files did
exactly that: `test/plugin/kernel-capability-unknown-starts.ci` and
`kernel-capability-doctor-reports.ci` each asserted that `ze doctor` printed a
diagnostic code and then ran `ze show diagnostic <that code>`, whose output satisfied the
assertion on a host where the doctor check does not run at all.

Until 2026-09-14 a `contains=` reject read every command's output, so a
negative assertion that must not see another command's output needed a file of
its own. `test/plugin/vpp-doctor-hugepages.ci` and
`vpp-doctor-hugepages-quiet.ci`, and `test/appliance/no-install-appliance.ci`
and `appliance-help-not-deprecated.ci`, were split for that reason.

A failure names the command: `cmd seq=2 (ze config validate -): output does not
contain "..."`.
<!-- source: internal/test/runner/record.go -- RunCommand.ExpectStdout, stdoutFrom -->
<!-- source: internal/test/runner/record_parse.go -- Record.assertionTarget -->
<!-- source: internal/test/runner/runner_output_assert.go -- checkCommandAssertions, commandStdout, commandStderr, closeOpenSpans -->
<!-- source: internal/test/runner/runner_exec_util.go -- awaitQuickZe marks the exact span -->
<!-- source: internal/test/runner/record_parse_cmd.go -- parseCmdExec, markerExit -->
<!-- source: internal/test/runner/record.go -- RunCommand.ExitCode -->

<!-- test: internal/test/runner/record_newformat_test.go TestParseCmdExec -- exit= parsing, marker order, 0..255 bounds -->
<!-- test: internal/test/runner/record_parse_keys_test.go TestNonContainmentBothPolarities -- both polarities over one command's span -->
<!-- test: test/vrrp/vrrp-config-invalid.ci -- 11 rejections, each asserted via exit=1 -->

**Known gap:** 108 quick-exit `ze` commands across 50 `.ci` files predate `exit=`
and are still unasserted (their `expect=exit:code=` never reaches them). Arming
them may surface real defects; tracked in `plan/known-failures/`.

#### The parse suite reads its own dialect

`test/parse` runs under `ParsingTests`, a second parser with its own execution
model. Two differences are load-bearing for an author.

**A command's own `exit=` is its exit assertion here**, the same one an
`expect=exit:code=` under it states, because this suite awaits every command,
daemon verbs included. A command whose `exit=` and `expect=exit:code=` disagree
is refused at discovery. Until 2026-11-02 this suite parsed `exit=` and dropped
it, so only the `expect=exit:code=` form was checked.
<!-- source: internal/test/runner/parsing.go -- ciFileParser.parseCommand, ciFileParser.parseExitCode -->
<!-- test: internal/test/runner/steparm_test.go TestParseSuiteHonoursCommandExit -->

Parse-suite `cmd=` steps and implicit `ze config validate` both pass the
suite's PATH to their children. A config that launches an external plugin
with bare `le` therefore reaches the running harness even when the selected
daemon has a target-specific filename. A case can override this PATH with
`option=env:var=PATH:value=<directory>`.
<!-- source: internal/test/runner/parsing.go -- parsingRunner.Run, commandEnv, runOneCommand, runLegacyTest -->
<!-- test: internal/test/runner/parsing_test.go TestParseChildrenUseSelectedBinaries -->

**Every assertion is scoped to one command**, as it is in the generic runner
(above). This suite has always worked that way and the generic runner now does
too, so the two dialects no longer disagree about what an assertion's position
means. One difference survives: here `expect=stderr:contains=` MAY appear before
the first `cmd=`, because a `.ci` holding an inline config and no command at all
is a legacy negative test whose expected error it carries.

**The dialect is a subset of the generic vocabulary, and nothing else parses.**
A directive no arm reads **fails the file at discovery**, naming the directive,
the file, and every directive the suite does read. It is the same rule as
"Unknown Keys Are a Parse Error" above, applied to the whole line rather than to
a key inside it.

| Read by the parse suite |
|---|
| `cmd=`, `expect=exit:code=` |
| `expect=stdout:contains=`, `expect=stdout:pattern=` |
| `expect=stderr:contains=`, `expect=stderr:pattern=` |
| `reject=stdout:contains=`, `reject=stdout:pattern=`, `reject=stderr:pattern=` |
| `option=skip-os:value=`, `option=env:`, `option=needs-linux`, `option=needs-build-tag` |
<!-- source: internal/test/runner/parsing.go -- ciDirectives -->

The parse suite uses the shared Linux admission reader for `needs-linux`, with
the test's actual path. A non-Linux skip names that exact test's guest command.
Option keys and capabilities keep the shared validation rules. A later parse
error still fails the file, even when an earlier option marked it skipped.
<!-- source: internal/test/runner/parsing.go -- ciFileParser.parseNeedsLinux, parsingRunner.Run -->
<!-- source: internal/test/runner/record_parse_option.go -- parseOptionNeedsLinux -->

The generic and parse readers share the Linux-only population filter. After
successful parsing, it excludes unmarked tests when `ZE_QEMU_LINUX_ONLY=1`,
retaining any existing skip reason. A malformed file still fails discovery
and its runner, rather than becoming a skipped success.
<!-- source: internal/test/runner/record_parse.go -- linuxOnlySkipReason, EncodingTests.parseAndAdd -->
<!-- source: internal/test/runner/parsing.go -- ParsingTests.parseCIFile, parsingRunner.Run -->

Two spellings this suite once had are **deleted**, not aliased. Both existed
only here, and both are what two parsers over one corpus costs:

- `expect=stdout:regex=` is now `expect=stdout:pattern=`. The generic parser
  reads `pattern=` and refuses `regex=`, so the gates that walk the whole corpus
  with it could not read three `test/parse` files at all.
- `expect=stdout:not:contains=` is now `reject=stdout:contains=`, which this
  suite already read with the identical meaning. This is the one that mattered:
  the generic parser splits `not:contains=` at the `:contains=` key boundary and
  drops the bare `not`, so one written line meant "must be absent" to the suite
  that runs `test/parse` and "must be present" to every gate that reads it.

**`cmd=...:timeout=<duration>` is honored**, and a bare `ze -` runs as
`ze start <file>`, the same translation the generic runner makes. Substituting
the path in place produced `ze <path>`, which is not a command: the daemon
answered `unknown command: <path>` with its usage and exit 1 before reading a
line of config, so a file could assert `expect=exit:code=1` and be satisfied by
the usage error.

<!-- source: internal/test/runner/parsing.go -- ciDirectives, ciFileParser.line, runOneCommand -->
<!-- test: internal/test/runner/parsing_test.go -- TestParseCIRefusesUnknownDirective, TestParseCIAssertionsDiscriminate, TestParseCICorpusReadsUnderTheGenericParser -->

**Daemon readiness (`ze` only):** a `ze` daemon launched **either** foreground or
background is told (via `ZE_READY_FILE`) to write `daemon.ready` once startup
completes, and the runner publishes its PID to `daemon.pid` in the tmpfs directory.
The PID file appears atomically after its complete numeric contents and any
dropped-user ownership are installed, so a fixture that sees it can read the
identity immediately. A publication failure fails the command and reaps its
owned child.
Tests poll both files directly or through a compiled driver in
`internal/test/fixture` before signaling the daemon or asserting on it. The
readiness handshake is armed only for Ze daemons.
<!-- source: internal/test/runner/runner_exec.go -- process orchestration -->
<!-- source: internal/test/runner/runner_exec_util.go -- publishDaemonPID -->

### Example (Decode Test)

```
stdin=payload:hex=FFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFF003C...
cmd=foreground:seq=1:exec=le test decode --family ipv4/unicast -:stdin=payload
expect=json:json={ "type": "update", ... }
```

### Example (Multi-Process)

```ze-ci
stdin=peer:terminator=EOF_PEER
option=asn:value=65000
expect=bgp:conn=1:seq=1:hex=FFFF...
EOF_PEER

stdin=ze-bgp:terminator=EOF_CONF
bgp {
    router-id 10.0.0.2;
    peer test-peer {
        connection {
            local { ip 127.0.0.1; accept false; }
            remote { ip 127.0.0.1; }
        }
        session { asn { local 65000; remote 65000; } }
    }
}
EOF_CONF

cmd=background:seq=1:exec=le test peer --port $PORT:stdin=peer
cmd=foreground:seq=2:exec=ze -:stdin=ze-bgp:timeout=10s
```

### Example (Multi-Peer)

Tests needing two or more BGP peers use the same `$PORT` on different loopback
addresses. The `ze_bgp_tcp_port` override sets all peer ports uniformly, which
is correct because every peer listens on `$PORT`.

```
# Source peer on 127.0.0.1 (default)
stdin=source:terminator=EOF_SOURCE
option=tcp_connections:value=1
action=send:conn=1:seq=1:hex=FFFF...
EOF_SOURCE

# Dest peer on 127.0.0.2 -- sink mode absorbs any UPDATE
stdin=dest:terminator=EOF_DEST
option=tcp_connections:value=1
EOF_DEST

cmd=background:seq=1:exec=le test peer --port $PORT:stdin=source
cmd=background:seq=2:exec=le test peer --bind 127.0.0.2 --mode sink --port $PORT:stdin=dest
cmd=foreground:seq=3:exec=ze -:stdin=ze-bgp:timeout=20s
```

Each ze-peer gets independent output capture and `WaitFor` synchronization.
The runner waits for each peer's "listening on" message before starting the
next command.

On Linux, 127.0.0.2 works automatically (127.0.0.0/8 routes to lo). On macOS
and FreeBSD, the test runner adds loopback aliases via the `SIOCAIFADDR` ioctl.

IPv6 works differently, because a host carries exactly one IPv6 loopback
address. A fixture that needs a second one uses `fd00::2`, which is unique-local
(RFC 4193) and never globally routable. `./le setup install` adds it, and
`./le setup check` reports whether it is there. The runner never adds it:
the ioctl returns EPERM to an unprivileged process, and `./le verify current` runs as
an ordinary user. A test that binds an address this host does not carry fails at
once with `loopback_address_missing` and the command to run, rather than timing
out on a bind that could not succeed.

The per-test network namespace mode is different. A new namespace has 127.0.0.0/8
and `::1` only, whatever the host carries, and the runner has the privilege there.
It adds the IPv6 addresses the fixture binds to the loopback of the namespace.
<!-- source: internal/test/runner/netns_linux.go -- provisionNetnsLoopback -->

The check reads the three places a fixture names an address it binds. One is
`le test peer --bind <ip>` on a `cmd=` line. The second is `connection { local { ip
<addr> } }` in the config the fixture embeds: Ze sends from that address and
listens on it when `accept` is true, so the host must carry it too. The third is
`local-address <addr>;` in an ExaBGP-syntax config the exabgp-compat suite keeps
beside its `.ci` and names with `option=file:`. That suite has a parser and a
runner of its own, so it calls the same scan through
`EnsureConfigFileBindAddresses` rather than through the embedded path.

A local address outside 127.0.0.0/8 and fc00::/7 is left alone. A
config-validation fixture names a routable one (`local { ip 192.0.2.1 }`), the
daemon exits before it binds anything, and `./le setup install` adds no such
address. The `local-link-local fe80::1` leaf that sits beside `local-address` in
an exabgp-compat config is left alone for the same reason.
<!-- source: internal/test/runner/loopback.go -- probe, error text, --bind, config-local and local-address scan -->
<!-- source: internal/test/cli/cmd_exabgp.go -- runOneExaBGPTest, the exabgp-compat preflight call -->
<!-- source: internal/test/runner/loopback_linux.go -- no-op on Linux for IPv4 -->
<!-- source: internal/test/runner/loopback_bsd.go -- SIOCAIFADDR on macOS and FreeBSD -->
<!-- source: internal/le/setup/actions.go -- Answer -->

Before starting the mock server or daemon for an exabgp-compat case,
`runOneExaBGPTest` also runs `ensureExaBGPPythonModule` over the helper scripts
referenced by the case's `option=file:` configs. When any helper script imports
Python's `exabgp` package (such as `api-healthcheck-module.run`, distinct from
local helper modules like `exabgp_api`), the runner probes `python3 -c "import
exabgp"` up front and refuses the case immediately with the
`./le test functional exabgp` / `uv run` fix rather than letting the script
crash repeatedly until the session times out.
<!-- source: internal/test/cli/cmd_exabgp.go -- runOneExaBGPTest, ensureExaBGPPythonModule, exabgpScriptsRequiringPythonModule -->
<!-- test: internal/test/cli/cmd_exabgp_test.go -- TestEnsureExaBGPPythonModule -->

An exabgp-compat case runs TWO processes, ze and the mock BGP server, and its
verdict names which one ended the case:

- `ze exited before the mock BGP server finished its script: <error>` is a
  daemon defect. Read the client stderr in the failure block.
- `the mock BGP server failed: <error>` is a wire or document disagreement. The
  mock prints the frame or the JSON member that did not match.
- `the mock BGP server ended without reporting success` means its script did not
  complete and it said nothing about why.

Both used to print the bare `exit status N` of whichever process failed, which
told a reader nothing about which of the two to open.
<!-- source: internal/test/cli/cmd_exabgp.go -- exaBGPFailure -->

Both processes are stopped by a `defer` beside the start that created them, so
a case that returns by any route, a panic included, leaves neither running. The
stops written inside the branch arms are ORDERING barriers rather than
lifetimes: a process's output must not be read while it is still writing, and
its exit status does not exist until it has one. How the suite's forks are
created and canceled is in
`docs/architecture/testing/runner-architecture.md`, "How a suite's child
processes end".
<!-- source: internal/test/cli/cmd_exabgp.go -- runOneExaBGPTest, the two defers -->

The Ze client uses its private migrated configuration directory as its working
directory, including when started with `--client`. Migration resolves relative
script paths against the directory of the original ExaBGP configuration.
<!-- source: internal/test/cli/cmd_exabgp.go -- startExaBGPClient, runExaBGPClientForeground, absoluteBridgeRun -->

## Expectations

```
expect=<type>:key=value[:key=value...]
```

### BGP Wire Expectations

```
expect=bgp:conn=<N>:seq=<N>:hex=<hex-bytes>
expect=bgp:conn=<N>:seq=<N>:either-hex=<frame-a>,<frame-b>
expect=bgp:conn=<N>:seq=<N>:prefix=<hex-bytes>
expect=bgp:conn=<N>:seq=<N>:contains=<hex-bytes>
expect=bgp:conn=<N>:seq=<N>:announced=<hex-bytes>
expect=bgp:conn=<N>:seq=<N>:withdrawn=<hex-bytes>
expect=bgp:conn=<N>:seq=<N>:ordered=<hex-bytes>
```

Validates the BGP wire message received: `hex=` matches the exact message,
`prefix=` the message start, `contains=` a substring anywhere in one message.
Within one `seq` group, `hex`, `either-hex`, `prefix` and `contains` checks
match in any order and each consumes exactly one received message.

Use `either-hex` in a peer block when exactly two complete frames are valid.
For example, when a source leaves, a single UPDATE can withdraw two VPN
routes in either order. Write both UPDATEs in full to check the flags,
address family and exact route list in each order. The first match satisfies
the expectation. A second frame needs its own expectation.

Write `either-hex` last, after `conn` and `seq`, with no other matcher.
Separate the two distinct frames with one comma. Each frame uses continuous
hex digits, starts with the 16-byte BGP marker and has a length field equal to
its size in bytes. The peer compares every byte, including the marker.
The input line can hold two full 65,535-byte extended messages.
<!-- source: internal/test/peer/expect.go -- ParseExpect -->
<!-- source: internal/test/peer/checker_either.go -- parseEitherHex -->
<!-- source: internal/test/peer/checker.go -- matchRule, groupMatches -->

`ordered=` checks in a `seq` group form a strict FIFO subqueue for asserting
in-order delivery across message boundaries: the front needle must appear in
the received message, and one message may consume several consecutive needles,
each matched at an advancing offset (so order inside a packed message is
enforced too). Use `ordered=` instead of per-message `contains=` when the
sender may legally pack several NLRIs into one UPDATE (the forward rail's
bucket merge): on the forward rail per-message framing is not a property ze
owes, but delivery order is. A message whose content matches only a non-front
needle consumes nothing and is reported as a mismatch.

That delivery order belongs to the forward rail. The RIB's selected output
owes no order between UPDATEs for different prefixes to one destination
(`docs/architecture/plugin/rib-storage-design.md`, "Design decisions"). A test
of that output puts different prefixes the RIB can hold pending together for
one destination in one `seq` group, never in `ordered=` needles or consecutive
groups. Prefixes produced by steps a barrier separates (a receipt the test
waits for before its next step) keep their own groups.
<!-- source: internal/test/peer/checker.go -- parseExpectRule, consumeMatches, consumeOrdered -->

A received message that meets no expectation fails the test with `message
mismatch`, reported against the first expectation still owed. A `hex=`
expectation is a whole message, so both messages are decoded and their
attributes compared. For `either-hex`, the report shows both full alternatives
and the received frame in hex. Every other form holds part of a message, so the report
names the line's key and its needle, decodes the message that arrived, and ends
with `Missing: the received message does not match contains=<hex>, so the
expected message has not arrived`. A needle is never decoded as a message.
<!-- source: internal/test/peer/checker.go -- mismatchDiff -->
<!-- source: internal/test/decode/decode.go -- Diff, DiffPart -->

`announced=` matches byte-aligned bytes only in the legacy NLRI or an
MP_REACH_NLRI's NLRI field. `withdrawn=` matches only in Withdrawn Routes or an
MP_UNREACH_NLRI's NLRI field. Neither searches path attributes or next hops.
Several scoped checks in one `seq` may match one packed UPDATE or separate
UPDATEs; they never consume checks from the next sequence. Keep a fence in its
own later sequence when ordering is the subject and the path owes that order.
On the RIB's selected output, a fence of a different prefix that the RIB can
hold pending with the routes it follows shares their group, because that
output owes no order between those prefixes.

Add `attribute=<decimal-type-code>,<hex-value-bytes>` to a scoped expectation to
require both the NLRI and a value in the named path attribute in the same
UPDATE. For example, the LLGR timer receiver uses
`announced=180A0000:attribute=8,FFFF0006` to require 10.0.0.0/24 with LLGR_STALE.
A stale community on another route does not satisfy that assertion. The
attribute's compact or extended length encoding does not affect the match.
The value is a byte-aligned substring within the named attribute, not a
whole-attribute equality check. This qualifier requires `announced` or
`withdrawn` and cannot be combined with `hex`, `either-hex`, `prefix`,
`contains` or `ordered`. Malformed qualifiers fail parsing.

These are raw NLRI byte patterns, not decoded prefix selectors. ADD-PATH
identifiers remain present: include the four identifier octets when asserting
a particular path. Opaque families need no CIDR conversion. Each field is
searched separately, so a pattern cannot bridge two fields.

The corresponding negative assertion is:

```
reject=bgp:conn=<N>:scope=announced:pattern=<hex-bytes>
reject=bgp:conn=<N>:scope=withdrawn:pattern=<hex-bytes>
```

Put `scope` before `pattern`, whose value consumes the rest of the line.
Without `scope`, the existing rejection still searches every wire byte.
An unknown scope is a parse error. A malformed UPDATE fails a scoped rejection
closed and cannot satisfy a scoped positive expectation.

Use announcement scope for an export prohibition. RFC 1997 forbids advertising
a governed route; it does not forbid withdrawing a previous generation of that
route. The egress scenarios therefore require the withdrawal, reject the
announcement, and require a permitted fence announcement on the same session.
An UPDATE counter alone cannot distinguish those outcomes.
<!-- source: internal/test/peer/checker_update_fields.go -- matchUpdateField, rejectedUpdateField -->
<!-- source: internal/test/peer/reject.go -- ParseRejectRule -->

These forms are peer-block directives (inside a `stdin=<name>:` block);
top-level `expect=bgp` lines support `hex=` only.

### JSON Expectations

```
expect=json:conn=<N>:seq=<N>:json=<json-object>
expect=json:json=<json-object>
```

Validates the decoded message matches expected JSON.

**Validation rules:**
- Parsed and compared field-by-field (key order independent)
- Volatile fields removed before comparison: `exabgp`, `ze-bgp`, `time`, `host`, `pid`, `ppid`, `counter`
- Neighbor normalization: `peer` ↔ `neighbor` treated as equivalent, `direction` field ignored
- All non-volatile fields must match exactly
<!-- source: internal/test/runner/runner_validate.go -- JSON comparison, volatile field removal -->

### Exit Code Expectations

```
expect=exit:code=<N>
```

Validates the foreground process exit code. A test whose ONLY assertion is
`expect=exit:code=0` is **accept-only** (weak) and is gated by a lint; see
[Assertion Strength](#assertion-strength-accept-only-tests-and-readback).

The `.ci` runner itself exits `3` (`runner.ExitExaminedNothing`) and prints
`examined nothing: <selector> matched no test of <suite>` (or
`examined nothing: <n> selected, <n> skipped`) when no test executed; `-h`,
`help`, and `--list` still exit `0` (`../../contributing/testing.md`, "A gate
reports the population it judged").
<!-- source: internal/test/runner/verdict.go -- ExitExaminedNothing, RunVerdict -->
<!-- source: internal/test/cirunner/cirunner.go -- RunCISubcommandInner, WriteExaminedNothing -->

### An Unknown Directive or Key Is a Parse Error

Every directive the runner reads is declared: the `action=` word, the type after
it, and the keys inside it. A word or a key outside its declared set fails the
file at discovery, naming what was written, the accepted set, and the line.
Nothing is dropped in silence, and nothing is guessed.

```
line 12: unknown action "exepct" (accepts action, await, cmd, command, expect, http, option, reject, stream)
line 12: unknown expect type "stdoutt" (accepts bgp, command-error, event, exit, file, json, output, stderr, stdout, stream, syslog)
line 12: cmd=foreground: unknown key "env" (accepts exec, exit, name, ready, seq, stdin, timeout)
```

The accepted set in each message is the list the parser gates on, so it cannot
describe a vocabulary the runner does not have. The line number is the line in
the FILE: comments, blank lines and whole `stdin=` and `tmpfs=` blocks are
consumed before the directives are parsed, and the refusal used to count only
the directives that survived, which named line 2 for a line that was number 69.

The `option=`, `action=`, `cmd=api` and `await=` families each declare one table
that maps a type to the keys its parser reads, and the accepted types and keys
in a refusal come from that table. The type is checked first, so
`option=bogus:65000` is refused as an unknown option type with the accepted
list. Three segment shapes are then refused before any key is checked: a segment
with no `=` (`option=asn:65000`), a key given twice, and a key that does not
start with a letter, which would otherwise be read as part of the value before
it (`path=out.txt:!contains=x`). The value of `json=`, `text=`, `hex=` or
`pattern=` runs to the end of the line, so write those keys last. Those four are
found by substring search in that order, so a value that holds one of them is
cut there: in `contains=hex=AB` the inner `hex=` becomes a key of its own and
`contains=` is left empty. The decode suite, the parse suite's `option=env`, and
the `option=` lines that ze-peer reads in a `stdin=` block refuse in the same
way, and ze-peer's options are one table of entries that pair what is accepted
with the parser that reads it. The decode suite does not read the words of its
`exec=` line: it runs them, so `ze bgp decode` itself refuses a flag it does
not know and the test fails on its exit status.

Colons inside a simple value, including its final colon, are literal. Only a
colon that begins a new `key=` token separates fields. For example,
`reject=stdout:contains="wire-method": "ze-system:` keeps the final colon, so
it permits `ze-system-dns:`. Extracting a complex field removes its preceding
separator alone; a literal colon immediately before that separator stays in
the preceding value.

In a peer block, `expect=bgp:conn=1:seq=1:` lacks a matcher. The peer
reports the missing field after the sequence number. The same rule applies
to missing `text` on `action=notification` and missing `hex` on `action=send`.
For `action=notification:conn=1:seq=1:text=reason:`, the final colon belongs
to the text.
<!-- source: internal/test/peer/checker.go -- parsePayloadKV -->

```
line 3: option=asn: a segment has no key: "65000" has no "="; write each field as key=value (accepts value)
line 4: http=get: key "status" is given twice; keep one
```
<!-- source: internal/test/runner/record_parse_vocabulary.go -- recordOptionArms, recordActionArms, recordCmdArms, recordAwaitArms -->
<!-- source: internal/test/ci/ciformat.go -- ParseKVPairs, gluedKey -->
<!-- source: internal/test/peer/expect_keys.go -- peerOptionArms, peerValueArms -->
<!-- source: internal/test/runner/decoding_ci.go -- decodeCIDirectives, parseDecodeCmdLine -->
<!-- test: internal/test/runner/record_parse_strict_test.go TestParseCIEveryFamilyRefusesUnknownKey, TestParseCIRefusesMalformedSegments -->
<!-- source: internal/test/runner/record_parse_vocabulary.go -- recordActions and the type lists each switch gates on -->
<!-- source: internal/test/tmpfs/tmpfs.go -- Line, the directive text with its file line number -->
<!-- test: internal/test/runner/record_parse_test.go TestUnknownDirectiveNamesLineAndAccepted, TestDirectiveVocabularyIsLive -->

The rule exists because a dropped key takes the whole assertion with it. An
`expect=stdout:not-contains=X` line recorded NO assertion and then passed
whatever the command printed. Ten such lines were live across seven `.ci` files
when the check was added, and one of them was the only assertion its test made.
<!-- source: internal/test/runner/record_parse_keys.go -- checkKeys, retiredKeys -->

Two spellings get a named message, because both are the right key somewhere
else: `not-contains=` belongs to `expect=file:`, and `!contains=` was the
`expect=stdout` spelling until stream non-containment moved to `reject=`.

### Stdout Expectations

```
expect=stdout:contains=<text>
expect=stdout:pattern=<regex>
```

Two modes:
- `contains=` -- substring match against stdout (multiple allowed, all must match)
- `pattern=` -- regex match against stdout (uses Go `regexp` syntax)

Stdout must NOT contain text is `reject=stdout:contains=`, below. A stream has
ONE negation spelling and it lives on `reject=`.

### Stderr Expectations

```
expect=stderr:pattern=<regex>
expect=stderr:contains=<text>
```

Two modes:
- `pattern=`: regex match against stderr (uses Go `regexp` syntax)
- `contains=`: substring match against stderr

Both modes read the stderr the command above them wrote, and nothing it wrote
to stdout or any other command wrote (see the scope note below). A daemon's log
lines are the stderr of the `cmd=` line that runs it.

Stderr must NOT contain text is `reject=stderr:contains=`, below.

### Await (deterministic stderr fence)

```
await=stderr:contains=<text>[:timeout=<dur>][:then=stop]
```

Blocks the runner until the daemon's relayed stderr contains `<text>`, then tears
the daemon down. This is a deterministic replacement for a blind `time.sleep` that only
held the daemon open long enough for a line to appear. `timeout=` is an optional
Go duration (default: 80% of the test budget, at least 10s); on timeout the test
fails with a precise message that names the needles still missing.
`<text>` follows the same rule as `expect=stderr:contains=`.

Several `await=` lines form ONE fence. It holds once every needle has appeared,
in any order: an external plugin's stderr is relayed apart from the daemon's own
writes, so an order between them would be a race of its own. A needle may be
declared once, and `timeout=` on one line only.

Without `then=stop`, the fence is a precondition of the normal end: after it
holds, the runner still waits for the peers to exit (a peer script that signals
the daemon several times, `test/reload/reload-rapid-sighup.ci`, relies on this).

`then=stop` on any await line makes the runner END the test once the fence
holds. Use it when a peer lingers (`option=linger:value=true`), because a
lingering peer never exits by itself, so the default end waits forever and a
fixture then had to stop the daemon a fixed delay after its signal. Under load
that SIGTERM landed while the reload under test was still verifying, and shutdown
canceled it. With `then=stop` the sequence waits on events only:

| Step | Waits for |
|------|-----------|
| 1 | every awaited needle on the daemon's stderr |
| 2 | every lingering check peer to print `successful` (its last expectation met), or to exit |
| 3 | the runner sends the daemon SIGTERM (a kill after the teardown grace) and reaps it; `expect=exit:code=` asserts that exit |
| 4 | every check peer to exit. A lingering peer ends when the daemon closes its session; one still running after the peer drain grace is sent SIGTERM |

A plain fence publishes `daemon.pid` without waiting for `daemon.ready`,
because a plugin that aborts startup may never write it. A `then=stop` fence
keeps that wait: its daemon is expected to run, and a trigger that sends SIGHUP
before the handler is installed kills the daemon.

Steps 1 and 2 share the fence's one deadline. A NON-lingering check peer is not
waited in step 2, because it ends itself, and its expectation can be the Cease
the stop in step 3 produces (`test/reload/reload-dynamic-peer-survives.ci`).
Await the reload's OUTCOME line, never an earlier one: `sighup reload complete`
for a reload that succeeded, `reload error` for one that was refused.

If either fence step fails, the runner retains that failure while stopping the
daemon, signaling the peers immediately, and reaping them. A failed exchange
gets no further completion grace that could exhaust the test's deadline before
SIGTERM reaches the peers. The runner collects their final stdout and stderr
before extracting received messages and writing `--save` files. This includes a
lingering peer's shutdown output: the missing needle must not discard the
dialogue that explains why it never appeared.

```
cmd=foreground:seq=3:exec=ze -:stdin=ze-bgp:timeout=20s
await=stderr:contains=incomplete peer definition:then=stop
await=stderr:contains=reload error
expect=stderr:contains=incomplete peer definition
reject=stderr:contains=sighup reload complete
```

Pair it with a matching `expect=stderr:contains=` so the line is both the fence
and the assertion. Use it for the reject-fence bucket: an external plugin whose
refusal aborts the daemon's plugin-startup coordinator
(`StartupCoordinator.PluginFailed`) leaves no in-daemon observer able to poll it,
so the relayed stderr line is the only non-plugin signal.

Choose a needle that is SPECIFIC to the plugin under test, not just a shared
phrase. Example (`test/plugin/as112-external-refuses.ci`): the bare "refusing to
start as an external plugin process" is emitted verbatim by three plugins, so the
needle includes the as112-only tail `-- the address-ownership registry`:

```
cmd=foreground:seq=1:exec=ze -:stdin=ze-bgp:timeout=15s
await=stderr:contains=refusing to start as an external plugin process -- the address-ownership registry
expect=stderr:contains=refusing to start as an external plugin process -- the address-ownership registry
```

<!-- source: internal/test/runner/await_stderr.go -- parseAwait / awaitDaemonStderr / awaitThenStop -->

### Syslog Expectations

```
expect=syslog:pattern=<regex>
```

Validates that captured syslog output matches the regex pattern. When any `expect=syslog:` line is present, the test runner automatically starts a UDP syslog server and injects `ze.log.destination=127.0.0.1:<port>` and `ze.log.source-address=auto` into the test environment.
<!-- source: internal/test/syslog/testsyslog.go -- UDP syslog server for tests -->

### File Expectations

```
expect=file:path=<rel>:exists=true
expect=file:path=<rel>:absent=true
expect=file:path=<rel>:contains=<text>
expect=file:path=<rel>:not-contains=<text>
expect=file:glob=<rel-pattern>:count=<N>
expect=file:glob=<rel-pattern>:contains=<text>
expect=file:glob=<rel-pattern>:not-contains=<text>
```

Validates files after the test process or peer sequence has completed. Paths and
glob patterns are relative to the test's own work directory, which is where every
child ran and where a daemon writes its artifacts. A test that declares `tmpfs=`
files gets them in that same directory, so the two spellings name one place. For
glob `contains`, at least one matched file must contain the text. For glob
`not-contains`, no matched file may contain it.

Use file expectations for loose source files and exported artifacts such as logs.
Persistent config, versions, pointers and plugin state use key expectations:

```
expect=key:path=meta/config/router.conf/active:exists=true
expect=key:path=meta/config/router.conf/candidate:absent=true
expect=key:glob=file/[0-9]*/router.conf:count=2
expect=key:glob=object/*:count=2
expect=key:glob=object/*:contains=router-id 1.2.3.4
```

A dated history entry holds `sha256:<hex>`, not the config: the bytes live in
`object/<hex>` (`docs/architecture/storage-backends.md`, "Content-addressed
history"). Count versions on the entries and assert config text on `object/*`.

Key expectations resolve beneath `database/` in the work directory and decode
the complete netcapstring frame before inspecting its value. A bad CRC or
trailing frame bytes fail the assertion. They accept the same path, glob,
count and containment checks as files. A missing key satisfies `absent`;
an unreadable or corrupt key does not.
<!-- source: internal/test/runner/runner_validate.go -- validateFileChecks -->

### Negative Expectations (reject)

```
reject=stderr:contains=<text>
reject=stderr:pattern=<regex>
reject=stdout:contains=<text>
reject=stdout:pattern=<regex>
reject=syslog:pattern=<regex>
reject=bgp:conn=<N>:pattern=<hex>
```

Inverse of `expect=` -- the test **fails** if the pattern matches. Used to verify that unwanted output (e.g., deprecated warnings, ERROR-level messages) does NOT appear.

| Type | Description |
|------|-------------|
| `reject=stderr:contains=<text>` | Fail if the command's output (stdout or stderr) contains substring |
| `reject=stderr:pattern=<regex>` | Fail if the whole run's stderr matches regex, wherever the line sits |
| `reject=stdout:contains=<text>` | Fail if the command's output (stdout or stderr) contains substring |
| `reject=stdout:pattern=<regex>` | Fail if the command's output (stdout or stderr) matches regex |
| `reject=syslog:pattern=<regex>` | Fail if syslog output matches regex |
| `reject=bgp:conn=<N>:pattern=<hex>` | Fail if connection N of a ze-peer receives a frame carrying these wire bytes |

"The command" is the `cmd=` line above the reject (see "Every stream assertion
sits under a command and is scoped to it"). A command-scoped reject reads both
of its streams, so the stream name selects nothing.
<!-- source: internal/test/runner/runner_output_assert.go -- checkCommandAssertions, stdout and stderr reject handling -->
<!-- source: internal/test/runner/runner_validate.go -- validateLogging, reject=stderr:pattern= and syslog reject handling -->
<!-- source: internal/test/peer/reject.go -- reject=bgp, the wire rejection -->

#### `reject=bgp` -- bytes a peer must never receive

`reject=bgp` is the only reject type ze-peer reads, because ze-peer is what sees
the wire. It goes inside the peer's stdin block, beside the `expect=bgp` lines.
The hex needle is matched on wire bytes at a byte BOUNDARY, which
`expect=bgp:contains=` is not: that one is a plain substring match over the hex
text, so it can also match at an odd nibble offset.

Five properties make it an assertion rather than a hope:

- It is never consumed. Every frame the peer's message loop reads is checked
  against it. The `option=linger` loop keeps checking after completion. Pair the
  rejection with `option=linger:value=true` to hold it open for the whole test.
- **A rejection found during linger RETRACTS the success token.** Under
  `option=linger` the peer prints its success token BEFORE the loop, because
  teardown is a kill and a post-run print can be lost. The verdict reads that
  token, so a rejection arriving afterwards has to withdraw it: the peer prints
  `ZE-PEER-REJECTED` on its own output, and the verdict reads the retraction
  after the token and lets it win. Without that channel a linger rejection was
  detected, returned, and then discarded, which made every negative assertion
  held open by linger vacuous.
  <!-- source: internal/test/peer/reject.go -- RejectionMarker, (*Peer).rejected -->
  <!-- source: internal/test/runner/peer_contract.go -- failedCheckPeers, peerRejectionMarker -->
- **Check mode only.** Sink and echo peers read every accepted connection
  concurrently against one checker, so a `conn=` could not select the session the
  frame arrived on. The runner refuses the file, and ze-peer refuses to start.
- The block MUST also carry an `expect=bgp:conn=<N>` on the same connection, and
  the runner refuses the file otherwise. That rule is necessary and it is not
  sufficient. It bounds how long the rejection is checked. It cannot say whether
  the forbidden bytes would have arrived inside that window.
  **The author owes the second half.** Send the delivery LAST on that connection,
  so a leak of the governed route arrives ahead of it. Or hold the session open
  with `option=linger`. A connection stops being read once its expectations
  complete, and its rejection then passes for the one reason a rejection must not.
- An odd-length or non-hexadecimal needle is a parse error, because a needle
  that can never match would pass for that same reason. The runner reads the
  line with ze-peer's own parser (`peer.ParseRejectRule`), so a typo fails the
  FILE rather than the peer: a rejection rejected inside ze-peer would stop it
  binding, and the runner would report that as a bind timeout.

```
stdin=external:terminator=EOF_EXTERNAL
option=tcp_connections:value=1
option=linger:value=true
# The delivery that makes the rejection an assertion rather than an empty session.
expect=bgp:conn=1:seq=1:contains=18C00002
# 180A0100 is 10.1.0.0/24, which NO_ADVERTISE forbids on any peer.
reject=bgp:conn=1:pattern=180A0100
EOF_EXTERNAL
```

## Assertion Strength: accept-only tests and readback

A test whose ONLY assertion is `expect=exit:code=0` is **accept-only** (weak): it
proves a config or command was ACCEPTED, never that it parsed to the CORRECT tree.
A parser that accepts `interval 300` but stores `0`, or silently drops a `source
0.0.0.0/0` block, still passes such a test green. This is the functional-suite
analog of the "count-only assertion" mistake class (`ai/rules/testing.md`).

A lint enforces that the class cannot GROW: `TestCIAcceptOnlyLint` walks every
`test/**/*.ci`, classifies each with the single accept-only predicate, and FAILS on
a NEW accept-only test that is neither strengthened nor annotated. Existing
accept-only tests are grandfathered in `test/.accept-only-baseline` (a sorted
allow-list that only shrinks; strengthening or annotating a test removes its line).
Correctly EXCLUDED (never weak): a test whose real check lives in a tmpfs `set -e`
script (e.g. `test/managed/auth-reject.ci`), and any `reject=` test.
<!-- source: internal/test/runner/accept_only.go -- isAcceptOnly, acceptOnlyAnnotation, the accept-only predicate + baseline -->
<!-- source: internal/test/runner/accept_only_lint_test.go -- TestCIAcceptOnlyLint, TestCIAcceptOnlyLintFlags/Allows -->

### Strengthen with a readback

Add a second `cmd=` that dumps the parsed tree and assert a representative value
with `expect=stdout:contains=` / `pattern=`. `show config dump -` reads a config
from stdin and answers the stored tree, and `| json` renders it, so the assertion
observes the parsed VALUE, not just that parsing did not error.

```
cmd=foreground:seq=1:exec=ze config validate -:stdin=config:exit=0
cmd=foreground:seq=2:exec=ze cli -c "show config dump - | json":stdin=config-dump
expect=exit:code=0
expect=stdout:pattern="interval": "300"
```

Two gotchas, both load-bearing:

- **`ze config dump` needs no `bgp { }` block.** A config without one dumps what
  it holds and prints no `bgp` key, so the `validate` step and the `dump`
  readback can share one subsystem-only stdin block. Older tests carry a second
  block with a minimal `bgp { router-id ... }`, which they no longer need.
- **A needle containing `:` followed by something shaped like `key=` must use
  `pattern=`.** ~~Only `json=`/`text=`/`hex=`/`pattern=` preserve colons, and
  `contains=` truncates at the first colon.~~
  - **Corrected 2026-07-30.** That claim was true until `ParseKVPairs` became
    boundary-aware. `contains=` now keeps an ordinary colon, so
    `contains=error: no such peer` asserts the whole sentence.
  - What still splits is a colon that introduces a real key token: a letter,
    then letters, digits, `-` or `_`, then `=`. That split is deliberate,
    because it is how the engine-step form `contains=aes-cbc:timeout=25` keeps
    working. So `contains=note:level=high` still splits at `:level=`, and it is
    the one shape that needs `pattern=`.
  - The old behavior was not harmless while it lasted. A sweep on 2026-07-29
    found **203 assertions across 15 suites** silently reduced to the text
    before their first colon. The re-armed assertions then exposed a security
    test (`test/appliance/appliance-push-image-escape.ci`). That test had never
    once executed the path-traversal guard it was named for.
- **Keep a `pattern=` needle free of the substrings `json=`, `text=`, and `hex=`.**
  `ParseKVPairs` extracts a complex-key value by `strings.Index` of the first such
  marker, so a needle that itself contains one of them is mis-split. None of the
  readback needles above contain these markers. This note is forward guidance for
  new needles.
<!-- source: internal/test/ci/ciformat.go -- ParseKVPairs, complexKeys (json/text/hex/pattern consumed whole), splitOnKeyBoundary (an ordinary colon stays in the value; only a colon introducing a key= token splits) -->
<!-- source: internal/component/config/cli/cmd_dump.go -- cmdDump reads stdin and prints the parsed tree -->

### Annotate when a unit test already covers the value

When a unit test already asserts the parsed value, a readback would duplicate it.
Mark the test accept-only instead, with a comment naming the covering test:

```
# accept-only: md5 { password } value-parsing is unit-covered by
# TestParsePeerMD5FieldsParsed (internal/component/bgp/reactor/config_test.go).
```

The marker is a comment line whose content is `accept-only:` followed by a
non-empty reason. A file carrying it is allowlisted by the lint without a baseline
entry. Keep the reason greppable and truthful (name the covering test).
<!-- source: internal/test/runner/accept_only.go -- acceptOnlyAnnotation, hasAcceptOnlyAnnotation -->

## Actions

```
action=<type>:key=value[:key=value...]
```

### Notification

```
action=notification:conn=<N>:seq=<N>:text=<message>
```

Sends NOTIFICATION with shutdown message.

### Send Raw

```
action=send:conn=<N>:seq=<N>:hex=<hex-bytes>
```

Sends raw bytes to peer.

### Rewrite Config File

```
action=rewrite:conn=<N>:seq=<N>:source=<tmpfs-file>:dest=<config-file>
```

Copies a tmpfs file over the daemon's config file. Used with `action=sighup` to test config reload.

It also writes a marker a second process can wait on, which is its other use:
`test/reload/config-apply-ordering-address-swap.ci` copies one file to
`session-returned.txt` once the restarted BGP session has re-announced its
routes, and the test's own driver waits for that file before it signals the
daemon. When the rewrite is the LAST item the peer block queues, the exchange
is over and the peer completes on it, exactly as `action=sighup` and
`action=sigterm` do. Without that the peer kept matching, and the daemon's
shutdown NOTIFICATION arrived against an empty expectation list and failed the
test as a message mismatch.

An `action=send`, `action=notification` or `action=close` that follows a rewrite
runs at once, after the file is written. It waits for no further message, so a
peer can write a file that arms something and then send or close. A signal action
runs after the others, and what follows it waits for the next matched message.
Only `action=sigterm` directly after `action=sighup` does not wait.
<!-- source: internal/test/peer/peer_actions.go -- runActions, runRewrites -->
<!-- test: internal/test/peer/peer_actions_test.go TestActionAfterRewriteNeedsNoMessage -->

| Key | Description |
|-----|-------------|
| `conn` | Connection number triggering the rewrite |
| `seq` | Sequence number (after matching messages) |
| `source` | Source file name in tmpfs |
| `dest` | Destination file name in tmpfs (usually `ze-bgp.conf`) |

### Send SIGHUP

```
action=sighup:conn=<N>:seq=<N>
```

Sends SIGHUP to the daemon process. Reads PID from `daemon.pid` in the tmpfs directory (written automatically by the test runner).

| Key | Description |
|-----|-------------|
| `conn` | Connection number triggering the signal |
| `seq` | Sequence number (after matching messages) |

### Send SIGTERM

```
action=sigterm:conn=<N>:seq=<N>
```

Sends SIGTERM to the daemon process. Reads PID from `daemon.pid` in the tmpfs directory (written automatically by the test runner). After sending SIGTERM, the connection is expected to close (daemon shuts down gracefully).

| Key | Description |
|-----|-------------|
| `conn` | Connection number triggering the signal |
| `seq` | Sequence number (after matching messages) |

## HTTP Checks

HTTP checks validate web endpoint responses after all `cmd=` processes have started.
Executed in `seq` order with automatic retry on connection errors (server starting up).

Under the per-test namespace mode (`./le test qemu netns`) the daemon listens on
the namespace's own loopback. net/http dials from a goroutine of its own, which
does not run on the runner's locked thread, so the runner's transport opens each
socket inside the test's namespace (`netnsDialContext`). Before it did, every
`http=` line in a namespace test was refused.
<!-- source: internal/test/runner/runner_validate.go -- httpClientForCheck -->
<!-- source: internal/test/runner/netns_linux.go -- netnsDialContext -->
<!-- test: internal/test/runner/netns_linux_test.go -- TestNetnsDialContextReachesTheTestNamespace -->

### Assertion Checks (get/post)

```
http=get:seq=N:url=URL:status=CODE[:contains=TEXT][:bodyfile=PATH][:header=NAME: VALUE]
http=post:seq=N:url=URL:status=CODE[:contains=TEXT][:bodyfile=PATH][:sendfile=PATH][:content-type=TYPE][:header=NAME: VALUE][:insecure-tls=true]
```

| Key | Required | Description |
|-----|----------|-------------|
| `seq` | Yes | Execution order (>= 1, lower first) |
| `url` | Yes | Request URL (supports `$PORT` and `$PORT2` substitution) |
| `status` | Yes | Expected HTTP status code |
| `contains` | No | Expected body substring |
| `bodyfile` | No | Path to file with expected body (exact match, resolved relative to `.ci` file) |
| `sendfile` | No | Path to file sent as POST request body, resolved from tmpfs first. The file's bytes are sent unchanged, so a form body written as a text block declares `final-newline=false` (Tmpfs, "Exact bytes") |
| `content-type` | No | Request body content type for `sendfile`, defaults to `application/json` |
| `header` | No | Request header in `Name: Value` wire form. **Repeatable** -- the only key that can appear more than once on one line |
| `insecure-tls` | No | Set `true` for self-signed local HTTPS endpoints |
<!-- source: internal/test/runner/runner_validate.go -- executeOneHTTPCheck -->

#### Request Headers (`header=`)

`header=` takes the header exactly as it appears on the wire, `Name: Value`.
Repeat `header=` to set several headers on one check. It works on `get`, `post`,
and `wait`.

```
http=post:seq=1:url=http://127.0.0.1:$PORT/mcp:status=200:sendfile=call.json:header=MCP-Protocol-Version: 2026-07-28:header=Mcp-Method: tools/call:header=Mcp-Name: ze
```

| Behavior | Detail |
|----------|--------|
| Splitting | On the **first** colon only, so a value can contain colons (`header=Referer: http://127.0.0.1:8080/page`) |
| Whitespace | Trimmed around both name and value, so `header=Foo: bar` and `header=Foo:bar` are equivalent |
| Precedence | Applied **after** the `sendfile` default `Content-Type`, so an explicit `header=Content-Type: ...` wins |
| Repeats of one name | The first occurrence replaces the value. Each later occurrence adds one more value to that field |
| `Host` | Routed to the request's Host field, because `net/http` ignores a `Host` entry in the header map |
| Malformed | A `header=` value with no colon is a **parse error** naming the offending value, never a silent drop |
| Value stops at | The next known key marker (`:status=`, `:contains=`, the next `:header=`, ...), like every other key |
<!-- source: internal/test/runner/record_parse.go -- parseHTTP header scan loop -->
<!-- source: internal/test/runner/runner_validate.go -- applyCheckHeaders -->

Retries up to 20 times at 200ms intervals on transient connection errors (ECONNREFUSED, ECONNRESET, EOF).
Non-connection errors (wrong status, missing content) fail immediately.

### Readiness Polls (wait)

```
http=wait:seq=N:url=URL:status=CODE[:contains=TEXT][:header=NAME: VALUE][:timeout=DUR]
```

| Key | Required | Default | Description |
|-----|----------|---------|-------------|
| `seq` | Yes | - | Execution order (>= 1) |
| `url` | Yes | - | Request URL |
| `status` | Yes | - | Expected HTTP status code |
| `contains` | No | - | Expected body substring |
| `header` | No | - | Request header in `Name: Value` form, repeatable (see above) |
| `timeout` | No | `15s` | Poll timeout duration |
<!-- source: internal/test/runner/runner_validate.go -- executeOneHTTPWait -->

Unlike assertion checks, `wait` retries on **all** failures: connection errors, wrong status codes,
and content mismatches. Polls at 500ms intervals until the condition is met or the timeout expires.
Wait checks run **before** assertion checks, making them suitable for waiting until a server has
populated data (e.g., routes injected by an async plugin).

### Example

```
cmd=background:seq=1:exec=le test peer --port $PORT:stdin=peer
cmd=background:seq=2:exec=ze -:stdin=ze-bgp

# Wait until routes are available before checking graph output
http=wait:seq=1:url=http://127.0.0.1:$PORT2/lg/graph?prefix=10.10.1.0/24&mode=aspath&format=text:status=200:contains=AS2914:timeout=15s

# Exact SVG match against reference file
http=get:seq=1:url=http://127.0.0.1:$PORT2/lg/graph?prefix=10.10.1.0/24&mode=aspath:status=200:bodyfile=expect/graph.svg

# Substring check
http=get:seq=2:url=http://127.0.0.1:$PORT2/lg/graph?prefix=10.10.1.0/24&mode=nexthop&format=text:status=200:contains=egress
```

## Sleeps and their justification markers

<!-- source: internal/le/doc/wiring -- checkSleepJustification -->
<!-- source: internal/le/hookruntime/writeedit.go -- writeCISleep -->

Every `time.sleep(` in a live `.ci` carries a marker comment in the form
`// sleep(<kind>): <reason>`, on one `#` comment line directly above the sleep,
indented to match it exactly. The embedded `.ci` observer body is indentation
sensitive. Two producers enforce the marker: `checkSleepJustification` in
`internal/le/doc/wiring` (run by `./le doc wiring`, scoped to changed `.ci`
files, listing every unjustified `file:line` and exiting 1), and `writeCISleep`
in `internal/le/hookruntime/writeedit.go`, which blocks a Write or Edit that
introduces an unmarked sleep.

The kinds are a closed set, declared once in
`internal/le/test/sensitivity/sleeps.go`, and each one owes a different reason:

| Kind | What the reason states |
|------|------------------------|
| `poll-interval` | The real condition the enclosing loop breaks or returns on. This is already a deterministic wait; the sleep is only its granularity |
| `timer` | The delay itself IS the behavior under test, and the mechanism plus where its period is set |
| `timeout-under-test` | The fixed internal timeout the sleep waits out, which the test asserts on |
| `needs-linux` | A dataplane effect (traffic control, qdisc, nftables, kernel FIB) with no readback in the driver, convertible only after a QEMU run |
| `no-signal` | The awaited effect exposes no queryable state to this driver, and what is held until instead |

<!-- source: internal/le/test/sensitivity/sleeps.go -- CISleepKinds -->

A free-text `// settle` comment is insufficient: it names no mechanism a reader
can check. "The tracker pushes live carrier once a second" is a reason a later
reader can overturn; "needs a moment" is the shape that makes a deliberate timer
and a guessed duration the same line of code.

A separate ratchet caps how MANY sleeps exist: the total `time.sleep(` count
across `test/**/*.ci` may not exceed the committed baseline in
`test/.ci-sleep-baseline`, and `./le doc wiring` fails when it does. The markers
cap how many are unexplained.

A Go test takes the same marker as a `//` comment above or beside its
`time.Sleep`. It can name one of the five kinds, or one of two more that a `.ci`
test cannot use:

| Kind, in a Go test only | What the reason states |
|-------------------------|------------------------|
| `test-clock` | The sleep moves a virtual clock and waits no real time. The reason says what the time lets happen. A helper needs it, because the check sees a synctest bubble only in the function that opens it |
| `load-model` | A stub or a child process is slow on purpose. The reason says what its delay stands for |

A marker with any other word explains nothing. `./le test sensitivity check`
holds the number of Go sleeps with no reason under a floor
([test-health.md](https://github.com/ze-software/ze/blob/main/docs/architecture/testing/test-health.md), "unexplained-sleep").
<!-- source: internal/le/test/sensitivity/sleeps.go -- GoSleepKinds, sleepMarker -->

## Registered engines launched externally

`le mock plugin-external <name>` runs a registered engine through a genuine TLS
connect-back so a test can exercise its external-process refusal or warning.
Before configuring the engine logger, the launcher calls `crashlog.Flush` to
restore the stderr pipe managed by the parent daemon. The logger therefore
writes each diagnostic into that pipe before returning.

A refusing engine closes its SDK connection on return, and the parent can kill
the child as soon as registration fails. Leaving a second asynchronous stderr
queue inside the child let that kill discard the refusal before the parent's
relay received it. This exception applies to this test launcher only; runtime
crash-file capture remains armed. Standalone production external plugins do not
use this registered-engine launcher.

<!-- source: internal/test/cli/cmd_plugin_external.go -- CmdPluginExternal -->

## Plugin Smoke Fixtures (`<package>/testdata/smoke.ci`)

Every registered shipped plugin carries its own `.ci` fixture at
`<package>/testdata/smoke.ci`, discovered from `registry.All()` through
`reg.RunEngine`. `./le test smoke` parses each fixture with `runner.ParseCIFile`
and runs its embedded `running.conf` and background helpers in both in-daemon
(`internal`) and separate-process (`external`) modes. Separate-process mode structurally injects
`bus { endpoint <name> { internal <name>; process separate; } }` into
`running.conf`. That injection keeps compiled identity and grants intact and
skips registrations marked `RunsInProcessOnly: true`.

Three comment directives apply outside `tmpfs=` and `stdin=` blocks:

- `# smoke-opt-out: <reason>`: skip the plugin in smoke runs (requires a
  non-empty reason, judged at review, never used for a crashing plugin).
- `# smoke-hold: <duration>`: override the default `3s` post-startup hold
  window with a Go duration inside `[1s, caseBudget - stopBound]`.
- `# smoke-no-combine: <reason>`: exclude the fixture from the combined case
  run by `./le test smoke all`, and keep its individual runs.

Standard `.ci` options such as `option=timeout:value=...`, `option=env:...`,
and `option=needs-linux` work as in functional suites.

`internal/test/plugins/fakecrash` is a `zetest`-only test plugin that carries
its own `testdata/smoke.ci` fixture for `./le test smoke selftest`. Because
`le` compiles without `zetest`, `fakecrash` stays outside the shipped
`./le test smoke check` population. `fakecrash` exercises every failure class
and clean mode under `ZE_TEST_FAKECRASH_MODE`. Full harness details are in
[`smoke-run.md`](https://github.com/ze-software/ze/blob/main/docs/architecture/testing/smoke-run.md).
<!-- source: internal/le/test/smoke/discover.go -- DiscoverPlugins, FixturePath, ParseFixtureDirectives, ValidateHoldTime -->
<!-- source: internal/le/test/smoke/config_inject.go -- InjectSeparateProcessConfig -->
<!-- source: internal/test/plugins/fakecrash/fakecrash.go -- runPlugin -->
<!-- source: internal/test/plugins/fakecrash/register.go -- EnvModeKey, init -->

## The compiled observer API

<!-- source: internal/test/fixture/fixture.go -- Register, Run, Observe, observeConfigured, Dispatch, Poll, ReportFailure -->

Compiled `.ci` observers live under `internal/test/fixture`. They use
`pkg/plugin/sdk` for the five-stage plugin protocol (`Plugin.Run` owns it) and
the local `fixture` package for registration, dispatch, polling and failure
reporting.

| Function | Purpose |
|----------|---------|
| `fixture.Register(name, driver)` | Register one compiled fixture command |
| `fixture.Run(args)` | Dispatch `le test fixture <name> [args...]` |
| `fixture.Observe(...)` | Connect through the SDK, complete startup, run the scenario after all plugins are ready, then request shutdown |
| `observeConfigured(...)` | Install callbacks before startup, then run the same observer lifecycle. It is unexported, so only a fixture in this package calls it |
| `fixture.Dispatch(...)` | Send one command and decode its JSON answer into a Go value |
| `fixture.Poll(...)` | Retry a predicate until success, exhaustion, or context cancellation |
| `fixture.ReportFailure(err)` | Emit the `ZE-OBSERVER-FAIL` sentinel `checkObserverSentinel` (`internal/test/runner/runner_validate.go`) detects |
| `sdk.Plugin.DispatchCommand(...)` | Send a typed command request through the plugin connection |

`fixture.Poll` around `fixture.Dispatch` is the payload-predicate wait: it blocks
until the observed payload matches, within a bounded attempt count. It is what
replaces a `time.Sleep` followed by a one-shot assertion.

`fixture.Observe` can request a clean daemon shutdown even after an assertion
failed, so the daemon's exit code does not prove the observer's assertion. A
successful scenario must also complete `request quiesce` with status `done`.
Transport errors, engine refusals and other statuses fail the observer. The
observer reports `ZE-OBSERVER-FAIL` before requesting shutdown, then returns the
error to `fixture.Run`.
<!-- source: internal/test/fixture/fixture.go -- observeConfigured, Run, ReportFailure -->

For process-status assertions, `le test fixture runner/helper-command-exit
<stdout-line> <exit-code>` writes the line and exits with the requested status
from 0 through 255. A requested nonzero status is test input, not an observer
failure, so it emits no `ZE-OBSERVER-FAIL`. Invalid arguments and output errors
still follow the normal fixture failure path.
<!-- source: internal/test/fixture/register.go -- helperCommandExit -->

**A fixture-driven `.ci` needs no `bgp` block and no `le test peer` to get a daemon
that stops.** `request shutdown` reaches a reactorless daemon through the
shutdown callback the daemon wires beside its plugin server, before any plugin
can dispatch, so a BFD-only or DHCP-only configuration stops on the fixture's
request like a BGP one. Adding a BGP peer only to make the daemon stoppable adds
a second protocol to the test's failure surface: `test/bfd/bfd-detection-interval.ci`
was red for exactly that reason until 2026-09-07.
<!-- source: cmd/ze/hub/main.go -- apiServer.SetShutdownFunc; internal/component/plugin/server/system.go -- handleDaemonShutdown -->

**`option=asn` moves both AS numbers.** The AS is resolved once and written into
the two-octet My Autonomous System field AND the four-octet AS capability, so the
two disagree only where a `.ci` states a malformed capability 65 itself (see
"Capability Control" above). RFC 6793 Section 4.1 states the precedence a receiver
applies: it "MUST use the AS number encoded in the Capability Value field of the
'support for four-octet AS number capability' in lieu of the 'My Autonomous
System' field of the OPEN message". So a half-applied option leaves the
capability carrying ze's own AS, ze reads THAT, finds an AS the session is not
configured for, and answers OPEN Message Error / Bad Peer AS under RFC 4271
Section 6.2. The refusal is RFC 4271's; RFC 6793 decides which field ze read.
<!-- source: internal/test/peer/open.go -- buildOpen; internal/component/bgp/reactor/peer.go -- openAdvertisedAS -->

**The sentinel is written where the scenario fails, BEFORE `request shutdown`.**
The runner reads it out of the DAEMON's stderr, and the daemon relays a plugin's
stderr only while both processes live (`internal/component/plugin/process`,
`relayStderrFrom`). `fixture.Run` reports the same error after `Plugin.Run`
returns, which is after the daemon was asked to stop, so that line reaches the
runner only when it wins the race with the shutdown. Measured 2026-09-02: an
observer asserting a route that can never arrive still passed
`test/plugin/rpki-group-action.ci`, and three plugin cases (`fib-table`,
`metrics-name-show`, `modify-increment-localpref`) passed with a failing
observer. `fixture.ReportFailure` emits the FIRST failure only, so the report at
the failure site and the one on the way out are one line.
<!-- source: internal/test/fixture/fixture.go -- observeConfigured, ReportFailure -->
<!-- source: internal/component/plugin/process/process.go -- relayStderrFrom -->

Custom shutdown owners retain the same order: complete the successful
scenario's final quiesce, report its error, publish its result, then request
shutdown. `runPlugin13` supplies that barrier when its shutdown flag is true.
A started scenario retains its verdict if the plugin transport closes first.
The actual `runPlugin13` and
`plugin15ObserveStarted` regressions cover successful quiesce, transport loss,
engine refusal and warning status through the authenticated SDK transport.
<!-- source: internal/test/fixture/plugin_fixture_13.go -- runPlugin13 -->
<!-- source: internal/test/fixture/plugin_fixture_15.go -- plugin15ObserveStarted -->
<!-- source: internal/test/fixture/fixture.go -- awaitObserverResult -->
<!-- test: internal/test/fixture/plugin_fixture_custom_quiesce_test.go -- TestRunPlugin13RequiresCompletedQuiesceBeforeShutdown, TestPlugin15StartedReportsBarrierFailureBeforeShutdown -->

**A driver's working directory is the per-test directory, so a driver names its
files relatively and `fixture.Run` refuses to start in the checkout.** The
runner creates one directory for each test, gives it to every child of that test
and removes it at the end (`Record.WorkDir`, `internal/test/runner/runner_exec.go`),
so `daemon.ready`, `testkey` and `<case>.conf` are written where the test can
find them and nothing survives the run. The same names in the checkout land
beside tracked source: on 2026-09-05 a run left two ed25519 private keys and
five config files at the repository root, none of them ignored, so a `git add -A`
from any session would have committed a private key. `fixture.Run` therefore
reads its own working directory first and exits 1 when that directory holds the
ze `go.mod` (`sessionpath.IsRepoRoot`). The runner never starts a fixture
there, so the refusal is written for a person who typed
`./le test fixture <name>` at the root: plain text, not a `ZE-OBSERVER-FAIL`
line, ending with the command that runs each `.ci` test whose step starts the
fixture, such as `./le test ui pipe-interactive-save`. It reads every
`test/<dir>/*.ci`, skips `#` comment lines, and asks the one resolver of which
runner walks a directory (`testfunctional.CIRunnerWords`): the functional suite
table, then the `le test bgp` directories, then a registered `le test <dir>`
command. A suite's name is not always its directory (suite `installer` runs
`test/install/` through `./le test install`), and registered runners need not
have a suite row, so the suite table alone cannot resolve every harness.
PPPoE has a non-gating suite row and uses its existing `le test pppoe` runner,
including for `suite "pppoe --draft"` stress reproduction; its platform and
namespace requirements remain unchanged. Each fixture command is its runner's
words before `--all`, then the file's stem. When no `.ci` test starts the
fixture, it prints the `exec=` step to add instead. A driver that needs the checkout reads `$ZE_REPO_ROOT`, which the
runner exports; it never reads the working directory for one.
<!-- source: internal/test/fixture/fixture.go -- Run, refuseRepoRoot, fixtureTestCommands, startsFixture -->
<!-- source: internal/le/test/functional/cirunner.go -- CIRunnerWords, Suite.OneTestWords -->
<!-- test: internal/test/fixture/fixture_test.go -- TestRunRefusesADriverStartedInTheCheckoutRoot, TestRunRefusalInTheCheckoutRootNamesTheStepWhenNoTestStartsTheFixture, TestRunDispatchesADriverStartedOutsideTheCheckoutRoot -->

An observer assertion is therefore worth only what its wait is worth: a value
that a plugin fills asynchronously (the Adj-RIB-In after RPKI validation, the
SPF table after the first run, a session that drops when the peer completes)
needs `fixture.Poll` around the read, never a fixed settle before it.

## Engine Steps

Engine steps drive a live daemon through CLI dispatch, first-class in `.ci`
instead of an embedded Python observer. The runner serializes the parsed steps
to `engine-steps.json` in the test tmpfs, and links it into the `daemon-N/`
config directory of every further daemon, because a plugin runs in its daemon's
config directory; the `.ci` declares the executor as an
external plugin (`run "le mock engine-steps ./engine-steps.json"`), which runs
the steps from `OnAllPluginsReady` and reports failures via the
`ZE-OBSERVER-FAIL` sentinel the runner gates on.

The executor reads JSON from a file, or stdin when the path is `-`. Every
numeric `kind` must name an `EngineStepKind` before any steps are published or
TLS is attempted. Missing, zero, and unknown values fail with
`ZE-OBSERVER-FAIL` and an indexed unknown-kind parse error; they are not skipped.
<!-- source: internal/test/runner/engine_steps.go -- UnmarshalEngineSteps -->
<!-- source: internal/test/cli/cmd_engine_steps.go -- CmdEngineSteps -->

```
command=<cli command text>
stream=<monitor command text>
expect=output:<predicate>[:timeout=<dur>]
expect=event:namespace=<ns>:name=<name>[:timeout=<dur>]
expect=stream:<predicate>[:timeout=<dur>]
expect=command-error:contains=<text>
```

`command=`/`stream=` keep their full raw text (colons included). `expect=output`
re-dispatches the most recent `command=` until its predicate holds or the
timeout expires; `expect=stream` matches delivered `stream=` events;
`expect=event` matches a delivered event by its `(namespace, name)` identity.

A `command=` line carrying a pipe chain (`show rib | best`) reaches the daemon
as typed. The daemon's dispatcher partitions the chain against the operations
each command declares, runs the declared ones in the handler and applies the
rest over the answer, as for any caller that does not render the chain itself
(`docs/architecture/api/commands.md`, "Command Dispatch"). The executor reads
no chain: it runs in a plugin process, and a plugin declares its pipe
operations, aliases and answer shapes to the daemon alone, at Stage 1, so the
executor's own registries cannot tell a view such as `show rib | best`, which
the system RIB plugin declares, from an unknown operator.

A chain naming no format is sent with the default format stage `ze cli -c`
renders it in appended (`command.DefaultFormatStage`: the configured
`ze.cli.format`, text when unset, and text for a command declaring the blob
shape), so `show bgp peer | limit name peer1` is sent as
`show bgp peer | limit name peer1 | text`. A live peer's JSON row includes
`connections-established`, which would satisfy `matches=established` before
the session is up. A chain holding a format that prints text (`| text`,
`| table`, `| yaml`, `| ndjson`), typed or appended, answers that text, which
the step reads: what `ze cli -c` prints for the line. A chain naming `| json`
or `| raw` answers the JSON document `json=` predicates walk, and a line with
no pipe keeps its answer byte for byte. A chain the daemon refuses fails the
step, and `expect=command-error` can read the refusal.
<!-- source: internal/test/cli/cmd_engine_steps.go -- pipedEngineDispatch, chainAnswerText -->
<!-- source: internal/component/bgp/plugins/cmd/peer/summary.go -- addSummarySessionFields -->
<!-- source: internal/component/command/pipe.go -- DefaultFormatStage -->

### expect=event

The executor declares ONE startup event subscription, derived from the
`expect=event` steps of the file itself, and asks for enveloped delivery. A `.ci`
therefore names each event once, in the step that waits for it, and nothing else
declares the subscription.

A startup subscription rides the `ready` RPC, so it is registered before any
plugin's `OnAllPluginsReady` runs. That is what lets a step observe the FIRST
delivery of an event the daemon emits while it starts. `test/ipsec/ipsec-sa-installed.ci`
is the case that forced it: the IKE engine emits `vpn-ipsec`/`sa-up` from its
startup peer reconciliation, so a subscription dispatched from the step could
only ever see a SECOND establishment, and a test with no re-negotiation has none.

Enveloped delivery wraps each event with its `(namespace, event)` identity
(`rpc.EventEnvelope`), which is what tells one subscribed event from another once
several share the one subscription. A bare payload decodes with an empty
namespace and event, so a delivery the executor did not ask to be enveloped can
never satisfy a step.

Two consequences follow, and both are load-bearing when writing a test:

- **A step list names ONE namespace.** `rpc.SubscribeEventsInput` carries one, so
  steps naming two are REFUSED before the executor dials, with a message naming
  both. Split the test rather than subscribing to one and dropping the rest.
- **A step matches ANY delivery of that identity, scrollback included.** It cannot
  assert "another one, after this point". A second `sa-up` after an operator
  `clear` re-matches the first, so re-establishment is asserted by a separate
  test (`test/ipsec/ipsec-clear-reestablish.ci`), not by a second `expect=event`.

<!-- source: internal/test/runner/engine_steps.go -- EngineStepSubscriptionFor, RunEngineSteps -->
<!-- source: internal/test/cli/cmd_engine_steps.go -- CmdEngineSteps -->
<!-- source: internal/component/plugin/server/dispatch.go -- buildEventEnvelope, resolveSubscriptionNamespace -->

### expect=command-error

`expect=command-error:contains=<text>` asserts that the PRECEDING `command=`
FAILED, and that its message contains the text.

Use it for a command that must refuse. The plugin SDK turns a `StatusError`
response into a Go error, so without this directive the command step aborts the
run before any `expect=` is reached, and no `.ci` can assert an operational
error at all. That left one class untestable end to end, and it is the class
where a wrong answer costs most: a command that must refuse is exactly the one
whose failure mode is answering confidently instead. `test/ipsec/ipsec-dataplane-show.ci`
uses it to prove that a dataplane which cannot be read SAYS so rather than
rendering an empty table.

It takes `contains=` only, and no timeout. An error is the result of one
dispatch, so re-dispatching until one appears would wait for a state change no
`expect=` can cause.

A command failure that NO `expect=command-error` consumes still fails the run,
whether the next step is of another kind or the command is the last step in the
file. Every `.ci` written before this directive existed relies on that.

<!-- source: internal/test/runner/engine_steps.go -- parseEngineExpectCommandError, RunEngineSteps -->

**It must not be vacuous.** A `command=` that SUCCEEDS does not satisfy
`expect=command-error`: the step fails with "the preceding command succeeded".
Without that rule the directive would pass for the very regression it guards, a
refusal quietly becoming a successful empty answer
(`TestRunEngineStepsCommandErrorRequiresAFailure`).

### expect=output / expect=stream predicates

The optional trailing `:timeout=<dur>` is split off the END first, so a predicate
operand may itself contain `:` (a compact-JSON fragment, an IPv6 address). The
remainder is one predicate:

| Predicate | Surfaces | Holds when |
|-----------|----------|-----------|
| `contains=<text>` | output, stream | the output contains the substring (the default) |
| `matches=<regexp>` | output, stream | the Go `regexp` matches the output (compiled at parse time, so a bad regexp fails the test immediately, not at timeout) |
| `absent=<text>` | output only | the output does NOT contain the substring |
| `json=<dotted.path>=<value>` | output only | the dotted path into the JSON `data` field stringifies to `<value>` |

`json=` walks the raw `data` field (not `status data`): each `.`-segment indexes
a JSON object by key or a JSON array by integer index (0..len-1; out-of-range or
missing is "not yet", named at timeout). The leaf is compared as a string
(numbers/bools stringified via JSON). `absent=`/`json=` are `expect=output` only:
they re-dispatch a query, whereas `expect=stream` is an append-only event stream
with no "absent" and no single-event JSON path.

**`absent=` must be non-vacuous.** An `absent=` on output that was never populated
passes instantly (false green). Precede it with a step that makes the substring
present (a `contains=`/`json=` after an inject), then the transition (e.g. a
withdraw) the `absent=` proves. See `test/plugin/engine-steps-predicates.ci`.

<!-- source: internal/test/runner/engine_steps.go -- parseEngineExpectContains, engineOutputSatisfied, engineJSONPathValue -->

### Example

```
command=request bgp rib inject 10.0.0.1 ipv4/unicast 172.16.0.0/16 origin igp nexthop 10.0.0.2
command=show rib | best
expect=output:matches=172\.16\.[0-9.]+/16:timeout=10
command=show rib 172.16.0.0/16
expect=output:json=routes.0.prefix=172.16.0.0/16:timeout=10
command=request bgp rib withdraw peer 10.0.0.1 ipv4/unicast 172.16.0.0/16
command=show rib | best
expect=output:absent=172.16.0.0/16:timeout=10
```

## Complete Example

In `test/encode/tmpfs-ebgp.ci`, the peer's `update` block originates
the route. The `cmd=api` lines describe the expected messages.

```ze-ci
# tmpfs-based encoding test - embeds config directly in .ci file
tmpfs=tmpfs-ebgp.conf:terminator=EOF_CONF
bgp {
	# RFC 8212: an EBGP direction with no policy is refused; this test exchanges routes.
	filter {
		import { final accept; }
		export { final accept; }
	}
	peer peer1 {
		connection {
			remote {
				ip 127.0.0.1
			}
			local {
				ip 127.0.0.1
				accept false
			}
		}
		session {
			asn {
				local 65533
				remote 65000
			}
			router-id 10.0.0.2
			family {
				ipv4/unicast { prefix { maximum 10000; } }
			}
		}
		timer {
			receive-hold-time 180
		}

		update {
			attribute {
				origin igp
				next-hop 10.0.1.254
				local-preference 200
			}
			nlri {
				ipv4/unicast add 10.0.0.0/24
			}
		}
	}
}
EOF_CONF

option=file:path=tmpfs-ebgp.conf
option=asn:value=65000
cmd=api:conn=1:seq=1:text=send bgp * update text origin igp as-path [65533] nhop 10.0.1.254 nlri add 10.0.0.0/24
expect=bgp:conn=1:seq=1:hex=FFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFF002F02000000144001010040020602010000FFFD4003040A0001FE180A0000
expect=json:conn=1:seq=1:json={"meta":{"version":"1.0.0","format":"ze-bgp"},"message":{"type":"update"},"as-path":[65533],"origin":"igp","ipv4/unicast":[{"action":"add","nlri":["10.0.0.0/24"],"next-hop":"10.0.1.254"}]}
cmd=api:conn=1:seq=1:text=send bgp * update text nlri eor
expect=bgp:conn=1:seq=1:hex=FFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFF00170200000000
```

## Consumers

Different components consume different line types:

| Line Type | Consumer |
|-----------|----------|
| `stdin=` | Test runner (pipes to processes) |
| `tmpfs=` | Test runner (writes to temp) |
| `option=` | Test runner + ze-peer |
| `cmd=api:` | nobody. `parseCmd` stores the text on the message and only the failure reporter prints it, so the line documents the command that produced the expected bytes and executes nothing. A test that expects it to inject routes asserts against an empty RIB |
| `cmd=foreground:`, `cmd=background:` | Test runner (process orchestration) |
| `expect=exit:`, `stdout:`, `stderr:`, `json:`, `syslog:`, `file:` | Test runner |
| `reject=stderr:`, `reject=syslog:` | Test runner (negative expectations) |
| `http=get:`, `http=post:` | Test runner (HTTP assertion checks) |
| `http=wait:` | Test runner (HTTP readiness polls) |
| `expect=bgp:` | le test peer |
| `action=notification:`, `action=send:` | le test peer |
| `action=rewrite:`, `action=sighup:`, `action=sigterm:` | le test peer (reload/signal tests) |
<!-- source: internal/test/peer/expect.go -- ConsumesLine, the ze-peer-consumed set -->
<!-- source: internal/test/runner/record.go -- Record, State -->

Lines not recognized by a consumer are ignored.

### A check-mode peer block MUST declare a ze-peer-consumed expectation

**The consumer split above is load-bearing, not trivia.** Only the four
le test peer rows reach le test peer. Everything else -- including `expect=json` --
is validated by the test runner from its own copy of the messages.

A check-mode `le test peer` with no consumed directive has nothing to check, so it
prints `no test data available to test against` and exits 1 **before binding a
listening socket**. ze then dials a dead port, gets connection refused, and backs
off 5->10->20->40s. That looks exactly like a BGP establishment stall and cost a
multi-day investigation before the cause was found in the harness.

So a peer block whose only expectation is `expect=json` runs no BGP at all. The
parser now rejects that at discovery time, naming the file and the remedy:

```
stdin=peer block: check-mode ze-peer (cmd seq=1) declares no ze-peer-consumed
expectation, so it exits with "no test data available to test against" before
binding a listening socket and the test can only pass vacuously.
```

| Want | Do |
|------|----|
| Assert the wire exchange | Add `expect=bgp:conn=N:seq=N:hex=...` (or an `action=send/notification/rewrite/close/sighup/sigterm`) to the peer block |
| A peer that is only a dial target for ze (routes injected through an external process plugin, assertions made by that plugin or `http=`) | Run it as `le test peer --mode sink` -- sink/echo/inject peers legitimately declare nothing |

`expect=json` still works, but only **in addition to** a consumed directive: it
cannot make the peer listen.
<!-- source: internal/test/runner/peer_contract.go -- validatePeerBlocks, the parse-time guard -->
<!-- test: internal/test/runner/peer_contract_test.go TestParseAndAdd_CheckPeerWithOnlyJSONExpectRejected -->

### A ze-peer always governs its test's result

A test with a **check-mode** ze-peer is never self-validated: the peer must print
`successful` and its `expect=json` expectations must match, whatever else the file
asserts. An `expect=exit:code=0` is additive and does NOT disable the BGP checks.

Until 2026-07-16 it did, which is how a test could pass on ze's exit code while its
peer never listened and its JSON assertion never ran. sink/echo/inject peers do not
govern (they never report completion), so a test whose only peers are scaffolding
is still governed by its own exit/output/file assertions.
<!-- source: internal/test/runner/peer_contract.go -- isSelfValidated, hasCheckPeer -->
<!-- test: internal/test/runner/peer_contract_test.go TestIsSelfValidated, TestHasCheckPeer -->

A non-zero `expect=exit:code=N` beside a check peer works the same way. When the
foreground process exits with the code the file asserts, that exit is the outcome
under test and not a failed run, so the peer's exchange alone decides the peer
verdict: the test passes when every check peer printed `successful`, and fails on
`peer-exchange` when one did not. A different exit code fails on `exit-code`
before the peer is judged. This holds whichever arm supplies the exit: a
foreground `ze` daemon, a quick-exit `ze` command, or a final foreground helper.
Until 2026-11-15 the matched exit error reached the peer verdict as a failure, so
every such test (`test/plugin/failure-policy-fatal-live-peer.ci` among them)
reported `peer-exchange -> unknown` while its peer printed `successful`.
<!-- source: internal/test/runner/runner_exec.go -- runOrchestrated, the exit-code block clears a matched exit -->
<!-- test: internal/test/runner/expect_exit_check_peer_test.go TestAssertedExitBesideCheckPeer -->

A check peer prints `successful` only when EVERY expectation it holds was met:
every `expect=bgp` line of every `conn=N` it declares. A peer stopped before that,
by SIGTERM from the runner, by the test's timeout, or because a dialing peer's one
connection ended while `conn=2` was still owed, exits 1 with
`stopped with expectations unmet: conn=N still owes <expectation> (K expectations unmet)`.
Until 2026-09-24 a peer that SIGTERM reached while it waited for its next
connection printed `successful`, so a test passed with its later connections
never opened.
<!-- source: internal/test/peer/peer.go -- (*Peer).Run, ErrExpectationsUnmet -->
<!-- test: internal/test/peer/unmet_expectations_test.go TestListeningCheckPeerStoppedWhileWaitingForNextConnectionFails -->

### A scaffolding ze-peer is signaled at teardown

A sink, echo or inject `le test peer` never ends itself: its accept loop runs until its
context is cancelled, and `le test peer` maps SIGTERM to that cancel. The runner
sends that SIGTERM at teardown, after the last step and before the barrier that
collects peer output. The peer exits with status 0 and its capture is complete, so
a `.ci` author needs no teardown directive and must not add one.

A **check-mode** peer is never signaled. It exits by itself when its expectations
are met, and the runner reads its verdict from the capture a signal would truncate.

Before 2026-08-10 no code signaled a scaffolding peer, so the drain barrier waited
out its full 10s grace on every `--mode sink` or `--mode echo` test. That cost was
not only latency: `test/plugin/event-predicate-wait.ci` failed at its 15s budget
with `TYPE: timeout` while the daemon itself completed correctly.
<!-- source: internal/test/runner/runner_exec_util.go -- terminateScaffoldPeers, drainPeers -->
<!-- source: internal/test/runner/runner_exec.go -- runOrchestrated teardown, terminateScaffoldPeers call -->
<!-- source: internal/test/cli/cmd_peer.go -- CmdPeer, SIGTERM mapped to the peer's context cancel -->
<!-- test: internal/test/runner/peer_teardown_test.go TestTerminateScaffoldPeersReapsSinkPeer, TestTerminateScaffoldPeersLeavesCheckPeer -->

## Migration from Old Format

Old format (deprecated):
```
option:file:test.conf
option:asn:65000
1:raw:FFFF...
1:json:{...}
```

New format:
```
option=file:path=test.conf
option=asn:value=65000
expect=bgp:conn=1:seq=1:hex=FFFF...
expect=json:conn=1:seq=1:json={...}
```

Key changes:
- `=` instead of `:` after action
- Explicit `conn=` and `seq=` for message ordering
- `hex=` prefix for wire bytes
- `json=` prefix for JSON data

## Editor Test Format (.et)

Editor resource declarations use the shared `.ci` grammar for
`option=needs-linux[:caps=<tokens>][:lacks-caps=<tokens>]` and `option=exclusive:group=<name>`.
Discovery rejects unknown resource keys, duplicate keys, invalid capabilities,
missing groups, and invalid or overflowing effective timeouts. A parse failure
outranks a capability skip. The native editor runner retains the discovered
snapshot and holds its group lease through child reaping and cleanup.
<!-- source: internal/test/runner/record_parse_option.go -- ParseResourceOption -->
<!-- source: internal/test/cli/cmd_editor.go -- discoverEditorTests, runEditorTests -->

The `.et` format extends `.ci` for interactive editor testing. Tests are located in `test/editor/`.
<!-- source: internal/component/cli/testing/parser.go -- editor test parsing -->
<!-- source: test/editor/session/ -->

### Overview

Editor tests simulate user input sequences against the headless configuration editor and verify state changes.

### Input Actions

| Action | Purpose | Example |
|--------|---------|---------|
| `input=type:text=<text>` | Type text | `input=type:text=edit bgp` |
| `input=key:name=<key>` | Send special key | `input=key:name=tab` |
| `input=tab` | Tab key (shorthand) | `input=tab` |
| `input=enter` | Enter key (shorthand) | `input=enter` |
| `input=ctrl:key=<c>` | Ctrl+key | `input=ctrl:key=u` |
| `input=space` | Space key | `input=space` |

Named keys `input=key:name=<key>` accepts: `tab`, `enter`, `esc`, `escape`,
`up`, `down`, `left`, `right`, `backspace`, `delete`, `home`, `end`, `pgup`,
`pgdn`, `pgdown`, `space`. `shift+tab` is handled separately as a modifier.
<!-- source: internal/component/cli/testing/input.go -- keyNameToCode, toKeyMessages -->


### API candidate fixtures

`fixture=api-set:path=<full setting path>:value=<value>` writes a candidate
through the same `Editor.SetValue` API that config sessions use. The path is
absolute and uses the editor's quoted word syntax; the value is the complete
text after `:value=`, including colons or an empty string. The fixture runs
in step order on the selected editor, including a named session. Unknown
fixtures and declarations missing a path or value are parse errors.

Use it to test commit-time validation of a candidate another surface could
leave. A typed `set` still runs the normal immediate validation and cannot
seed a refused value. The next `commit`, `commit verify` or `show | errors`
validates the candidate through the product code; the fixture supplies no
validation result and writes nothing to the active configuration.

`fixture=commit:path=<full setting path>:value=<value>` is the other side: a
value committed to the active configuration behind every session's back, as a
writer outside the editors (an API config session, a managed push) commits
one. It runs on the simulated daemon's window worker and is refused, failing
its step, while a confirmed commit is pending (`confirm.WriteOutside`). It
stages the active configuration with the value set through a non-session
editor and promotes it, with or without `option=reload`. No session's change
file or draft changes, so a session that changed the same leaf meets a STALE
conflict at its next `commit now`. Path and value follow the api-set rules.
<!-- source: internal/component/cli/testing/fixture.go -- parseFixture, applyFixture, commitOutOfBand -->
<!-- test: internal/component/cli/testing/api_set_fixture_test.go -- TestAPISetFixtureReachesCommit, TestAPISetFixtureRefusesBadDeclarations -->

### Expectations

| Expectation | Purpose | Example |
|-------------|---------|---------|
| `expect=context:path=<p>` | Context equals path | `expect=context:path=bgp.peer.1.1.1.1` |
| `expect=context:root` | Context is root | `expect=context:root` |
| `expect=completion:contains=<list>` | Completions include all items | `expect=completion:contains=set,delete,edit` |
| `expect=completion:excludes=<list>` | Completions must NOT include items | `expect=completion:excludes=vpp,kernel` |
| `expect=completion:count=<N>` | Number of completions | `expect=completion:count=5` |
| `expect=completion:order=<list>` | The listed items appear in the menu in this order, other items allowed around them; two items at least. `contains`, `excludes` and `exact` judge membership only | `expect=completion:order=peer,router-id,session` |
| `expect=ghost:text=<suffix>` | Ghost text suggestion | `expect=ghost:text=-id` |
| `expect=dirty:true` | Has unsaved changes | `expect=dirty:true` |
| `expect=content:contains=<text>` | Config content includes text | `expect=content:contains=router-id` |
| `expect=content:not-contains=<text>` | Config content must NOT include | `expect=content:not-contains=old-value` |
| `expect=content:lines=<N>` | Config content line count | `expect=content:lines=5` |
| `expect=content:pattern=<regex>` | Config content or displayed output matches a Go regular expression (RE2). `.` stops at a newline unless the expression starts with `(?s)`; an empty or invalid expression fails the step | `expect=content:pattern=(?s)peer zulu.*peer alpha` |
| `expect=viewport:contains=<text>` | Displayed output includes text | `expect=viewport:contains=10.0.0.1` |
| `expect=viewport:not-contains=<text>` | Displayed output must NOT include | `expect=viewport:not-contains=error` |
| `expect=viewport:pattern=<regex>` | Displayed output matches a Go regular expression, as `content:pattern`. The way to assert order: `(?s)a.*b` passes only when `a` prints before `b` | `expect=viewport:pattern=(?s)peer zulu.*peer alpha` |
| `expect=errors:count=<N>` | Validation error count | `expect=errors:count=0` |
| `expect=status:contains=<text>` | Status message | `expect=status:contains=committed` |
| `expect=hint:contains=<text>` | Second message line includes text | `expect=hint:contains=show the peers` |
| `expect=hint:empty` | Second message line is blank | `expect=hint:empty` |
| `expect=explanation:contains=<text>` | Revealed long explanation includes text | `expect=explanation:contains=established` |
| `expect=explanation:empty` | No explanation is revealed | `expect=explanation:empty` |
| `expect=error:none` | No command error | `expect=error:none` |
| `expect=timer:active` | Confirm timer running | `expect=timer:active` |
| `expect=file:path=<rel>:contains=<text>` | On-disk file content | `expect=file:path=test.conf:contains=bgp` |
| `expect=file:path=<rel>:not-contains=<text>` | File must NOT contain | `expect=file:path=test.conf:not-contains=old` |
| `expect=file:path=<rel>:absent=true` | File does not exist | `expect=file:path=test.conf:absent=true` |
| `expect=key:path=<key>:contains=<text>` | Decoded persistent value | `expect=key:path=file/active/test.conf:contains=bgp` |
| `expect=key:path=<key>:not-contains=<text>` | Decoded value excludes text | `expect=key:path=file/active/test.conf:not-contains=old` |
| `expect=key:path=<key>:pattern=<regex>` | Decoded value matches a Go regular expression, as `content:pattern`: the way to assert the line order of a stored file. Refused beside `glob` | `expect=key:path=file/active/test.conf:pattern=(?s)router-id .*peer p1` |
| `expect=key:path=<key>:absent` | Key does not exist | `expect=key:path=file/active/test.conf.draft:absent` |
<!-- source: internal/component/cli/testing/expect.go -- editor expectation types -->
<!-- source: internal/component/cli/testing/runner_store.go -- createRunnerStore -->

Pattern expectations match displayed output after stripping ANSI escape sequences,
so a line anchor sees the configuration row rather than its color prefix. The
viewport is not trimmed or reordered, and missing rows still fail. The working
configuration alternative of `expect=content:pattern=` remains literal. Literal
`contains` and `not-contains` expectations are unchanged. Failed viewport patterns
retain the original output in their diagnostic.
<!-- source: internal/component/cli/testing/expect.go -- checkContent, checkViewport -->

Editor tests use a tree store by default; `option=storage:value=tree` states
that choice explicitly. The tree mode is held in memory (`storage.CreateMemory`),
not on disk: it is the live store's contract (name mapping, guards, versions,
metadata, observers) over a map, so no commit waits on a sync, and it closes
with the test. `option=storage:value=blob` runs the test on an on-disk backup
artifact the way `ze config edit --backup` opens one: the runner creates
`backup.zefs`, seeds it, closes it, reopens it writable through
`storage.OpenBlob`, and builds each session with
`cli.NewOfflineSessionEditor`, so a commit publishes into the artifact. Blob
mode needs `option=session:user=...`. Other values are refused. The runner seeds config
fixtures once and all sessions and `restart=` steps share the same lifetime
store handle. `expect=key` reads that handle, while `expect=file` reads the
original loose fixture or a separate exported artifact.

`hint` reads the second message line with every style stripped. That row carries
the completion hint, and the summary of the candidate the operator selected.
`explanation` reads the long explanation Tab reveals, without the box that frames
it on screen. Both accept `empty` and `contains=`. Both refuse an expectation
that names neither key.
<!-- source: internal/component/cli/testing/expect.go -- checkHint, checkExplanation -->

A test that runs `option=mode:value=command` or `option=mode:value=operational`
completes against the real command tree, built from the registered `-cmd` YANG
modules. The tree carries no value hints and no plugin commands. A hint provider
reads the live RIB, and a plugin command comes from the live dispatcher. A
headless test has neither, so a completion over a VALUE stays empty there.
<!-- source: internal/component/cli/testing/headless.go -- headlessCommandTree -->

### Dimensions and Timeout

Editor dimensions use `option=width:value=<columns>` and
`option=height:value=<rows>`. Missing, nonnumeric, nonpositive and overflowing
integer values are parse errors. Dimensions default to 80×24 and apply to the
initial model, each new session and every restarted model through the terminal
resize event. `option=timeout:value=<duration>` defaults to 30 seconds and
refuses nonpositive durations or overflow after concurrency headroom is applied.
<!-- source: internal/component/cli/testing/parser.go -- parseOption -->
<!-- source: internal/component/cli/testing/runner.go -- testBudget, runTestCaseIn -->

`restart=editor` recreates the selected editor using its own construction mode
and session identity. A named `session=` keeps its user, origin and session id
across restart and switch-back; it does not inherit the initial file session's
identity. The restarted editor gets every option the first one had (reload,
lifecycle executor, fake monitor, history), and a session editor loads the
saved draft, as an SSH session editor does when it opens.
<!-- source: internal/component/cli/testing/runner.go -- runTestCaseIn -->

### Sessions and the simulated daemon

`session=<name>:user=<user>,origin=<origin>[,start=<RFC 3339 time>]` opens a
session editor and selects it; `session=<name>` selects it again, and
`session=initial` selects the editor the test started with (a new session may
not take that name). Each session editor, and the initial one under
`option=session:user=<user>:origin=<origin>`, is built by
`cli.NewSessionEditor`, the constructor of the SSH session editor: the user is
validated, the daemon's validation context is set, a saved draft is loaded,
and the simulated daemon's reload and window are installed. The session id is
`<user>@<origin>%<start>`. Without `start=` the start is the creation time,
so a test that types an id
(`discard session alice@ssh%2026-01-01T00:00:00Z`) or asserts one in
`show sessions` names a `start=`. Two sessions of one user need distinct
origins or starts, as two logins in one second share an id.

`option=reload:mode=success` simulates the daemon's reload: it promotes the
staged candidate, as the daemon promotes one it applied, so a commit reaches
`file/active/<config>`. `mode=fail` refuses every reload with "daemon not
reachable". A missing or other mode is refused. Every editor of the test gets
the reload: a session editor at construction, the initial file editor after
it, and every restarted editor.

`option=confirm-window` gives every session editor one daemon
confirmed-commit window, recorded in the test's store
(`confirm.NewStoreRecorder`) and reverting through the running daemon's own
revert, `confirm.StagedReloadRevert`, which stages the rollback and accepts it
through the reload, so it needs `option=reload`. Session `commit confirmed`,
`commit accept` and `commit abort` then run through it, another user's commit
is refused while it is open, `wait=timer:expire` waits for its deadline revert,
and a session reports a window closed elsewhere at its two-second draft poll.
<!-- source: internal/component/cli/testing/daemon.go -- newHeadlessDaemon, accept -->
<!-- source: internal/component/config/confirm/store.go -- StagedReloadRevert -->
<!-- source: internal/component/cli/testing/parser.go -- parseSession -->
<!-- source: internal/component/cli/session_editor.go -- NewSessionEditor -->

### Wait Actions

Model copies share one session context and clock. Validation, draft polling,
confirmation countdown and live-view poll ticks use stoppable timers; closing
the model cancels pending ticks. Delivery checks the originating model lifetime
before applying the message, so an expired tick cannot affect a restarted
editor. Validation also retains its generation check. Authored editor runs use
real timers; controlled clocks are confined to focused runtime tests.
<!-- source: internal/component/cli/model_timer.go -- tick, modelTickMsg -->
<!-- source: internal/component/cli/model.go -- Update, Close -->

The model declares timer work with `TimerMsg`. Headless execution runs ordinary
commands and every state-command result to completion, including nested batches
and sequences. Only declared timers run asynchronously; command duration never
classifies work as a timer. Expectations settle validation without waiting for
recurring display ticks. Restart and case cleanup cancel and join pending model
timers before releasing the editor.
<!-- source: internal/component/cli/model_timer.go -- TimerMsg, Wait -->
<!-- source: internal/component/cli/testing/headless.go -- processCmd, processMsg, settleWait, close -->

| Action | Purpose | Example |
|--------|---------|---------|
| `wait=ms:<N>` | Wait N milliseconds | `wait=ms:200` |
| `wait=validation` | Wait for validation | `wait=validation` |
| `wait=timer:drain` | Apply timers pending at entry once | `wait=timer:drain` |
| `wait=timer:expire` | Wait for timer expiry | `wait=timer:expire` |

`wait=ms:<N>` pumps timer deliveries for at least N real milliseconds (zero is
allowed). Negative, noninteger and overflowing durations are parse errors.
`wait=validation` applies the current generation before the next state command;
older debounce ticks cannot satisfy it. A settled editor returns immediately.
`wait=timer:drain` waits for and applies every declared timer pending at entry,
including its complete state-command chain. Timers rearmed by those deliveries
remain pending for later steps. No elapsed-time threshold establishes readiness;
an empty entry set or cancellation fails the wait. For a fake ping monitor,
place it immediately after Enter so the real 50ms first poll drains the prepared
replies before viewport or saved-file assertions.
`wait=timer:expire` requires an active confirmation timer on entry and waits for
observed timeout rollback. An inactive timer, accept/abort, cancellation, missing
countdown/poll or rollback error fails the wait. Session editors observe the
real daemon window through draft polling; they do not synthesize its expiry.
If the daemon's rollback fails and its window remains open for retry, the wait
reports the structured rollback cause at the next poll instead of waiting for
the case timeout. The window stays open; reporting failure does not accept it.
<!-- source: internal/component/cli/model_commit_window.go -- Poll -->
<!-- source: internal/component/cli/model.go -- Error -->
Unknown wait actions and malformed arguments are parse errors. Wait failures
are recorded on the wait step, including its cause.
<!-- source: internal/component/cli/testing/headless_wait.go -- parameters, wait, waitEvent -->
<!-- source: internal/component/cli/testing/runner.go -- runTestCaseIn -->

### Example

```ze-ci
# Test: Edit navigation
tmpfs=test.conf:terminator=EOF_CONF
bgp {
  router-id 1.2.3.4;
  peer upstream1 {
    connection {
      local { ip auto; }
      remote { ip 1.1.1.1; }
    }
    session { asn { local 65000; remote 65001; } }
  }
}
EOF_CONF

option=file:path=test.conf

expect=context:root
input=type:text=edit bgp
input=enter
expect=context:path=bgp
expect=error:none

input=type:text=set
input=space
expect=completion:contains=router-id,session,peer
```

### Test Categories

| Category | Location | Tests |
|----------|----------|-------|
| Navigation | `test/editor/navigation/` | edit, up, top, context |
| Completion | `test/editor/completion/` | commands, YANG paths, values |
| Commands | `test/editor/commands/` | set, delete, show, compare |
| Lifecycle | `test/editor/lifecycle/` | commit, rollback, load, history |
| Validation | `test/editor/validation/` | `timer receive-hold-time`, `session asn remote` |
| Pipe | `test/editor/pipe/` | grep, head, tail |
<!-- source: internal/component/cli/testing/parser.go -- editor test file parsing -->
<!-- source: internal/component/cli/testing/session_test.go -- editor session tests -->

Full format specification: `plan/spec-editor-testing-framework.md`
