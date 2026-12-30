# The bcrypt hash is a local-only credential and read-only views mask it

The stored bcrypt password hash was accepted as a credential in its own right.
That branch existed for the on-box CLI, which sends the stored hash, but it was
reachable over EVERY transport: remote SSH, web basic and form authentication,
and the REST and gRPC bearer path. The same hash was exported unmasked by the
show commands, the web views, the config dump and the config download. Any
config read was therefore a remote escalation from read-only to administrator.

The fix has four parts: restrict hash-as-token to local transports, mask the
bcrypt leaf on display, gate the raw download behind the edit authorization, and
redact credential tokens in the command log.

<!-- source: internal/component/ssh/passwordauth.go -- authenticatePasswordResult, isLocalTransport, loggedCommand -->
<!-- source: internal/component/authz/auth.go -- CheckPassword, authenticateUser -->
<!-- source: internal/component/config/mask.go -- LeafHoldsSecret, MaskBcrypt, MaskSecrets, MaskSecretsInPlace, SecretKeys, DisplayValueAtPath, DisplayMessageAtPath, MaskSecretInMessage, RejectMaskedSecretLeaves -->
<!-- source: internal/component/config/schema.go -- Schema.LookupTokenPath -->
<!-- source: internal/component/cli/editor_mask.go -- DisplayContentAtPath, DisplayOriginalContentAtPath -->
<!-- source: internal/core/redact/redact.go -- IsBcryptHash, IsPasswordHash, PrivateKeyPEM, Command, JSON, URL, URLError, Placeholder -->
<!-- source: internal/core/redact/cmdline.go -- KernelCmdline -->
<!-- source: internal/component/host/kernel_linux.go -- Detector.DetectKernel -->
<!-- source: internal/component/cli/transcript.go -- TranscriptWriter.Record -->

## Design decisions

| Decision | It forbids | Source | Date |
|----------|------------|--------|------|
| A configuration that no parser reads is shown with what follows a secret keyword hidden (`MaskUnreadText`). Asked whether it is, Thomas answered "Yes". The rest of this row is the main session's wording | Printing the text of an unreadable configuration with the value after a secret keyword in clear | plan/release/fixes/spec-config-draft-replay-marker.md | 2026-12-29 |

## Decisions

**The transport signal is an explicit boolean whose zero value means remote.**
Only the SSH password callback sets it, from the accepted socket peer: a unix
socket or a loopback TCP connection is local. Web and API never set it, so they
always reject the hash as a token. `CheckPassword` and `authenticateUser` take
the permission as a required parameter, not an option, so a future caller has to
state the transport class. The socket peer is the only signal that cannot be
spoofed, and it lives at the transport layer, not inside the authorization
package.

**Masking happens on a display CLONE, never in the shared serializers.**
`MaskSecrets` clones the tree and replaces every non-empty secret leaf value
with the secret-data placeholder. It reads `LeafHoldsSecret`, which is the one
answer to "does this leaf hold a secret". `MaskSecretsInPlace` serves a caller
that already holds a private clone. `MaskBcrypt` stays narrow for the config
dump, which writes a sensitive value back in its reversible form. The mask is
applied at each display choke point: the CLI show, annotated, diff and search
paths, the display twins of the unmasked accessors, the web CLI terminal
serializers, the web per-leaf builders, and the config dump.

An operator who can commit the selected configuration can also restore it
from the configuration-mode `show` output. This view renders the actual
one-way login verifier on `password`. A reversible key appears in its
stored `$9$` form so a destination can recover the same key. A read-only
session receives the masked tree. A local file owner can read the restorable
form in the terminal editor under the file's operating-system permissions.

Command recall uses `DisplayCommandAtPath` before publication and when projecting
legacy records. It resolves relative configuration addresses and leading
`top`/`run` words through the same schema-aware display mask. The executed
command retains its original bytes; the history display copy may use an
absolute `top set` address to preserve a relative assignment's target.
Editor-owned history binds `Editor.DisplayCommandAtPath` before either mode is
loaded or recorded. It supplies the editor's actual schema to
`DisplayCommandWithSchema`; an operational owner without an editor uses the
process-wide producer. An unavailable schema still masks assignments closed.
<!-- source: internal/component/config/mask.go -- DisplayCommand, DisplayCommandAtPath, DisplayCommandWithSchema -->
<!-- source: internal/component/cli/editor_mask.go -- DisplayCommandAtPath -->
<!-- source: internal/component/cli/history.go -- Snapshot, Record -->

**Map-shaped data is masked by leaf NAME.** `SecretKeys` answers that set from
the same predicate. The BGP resolver flattens group and peer inheritance, so a
path in the resolved map addresses no schema node. The config dump and the
config diff both read a name there. The text of a template is the exception:
`VisitTemplateSources` finds the leaf by its schema path, because an ordinary
leaf can have the same name.

**What a command echoes back is masked by PATH.** `DisplayValueAtPath` answers
the text a command may print for the value the operator supplied, and
`DisplayMessageAtPath` answers the same for the sentence that refuses it. This
is the third shape, and no tree mask fits it: an acknowledgement is written from
the operator's own tokens before any tree is read. `set %s %s`, the dry-run
line, the SSH CLI status line, the web terminal answer, the adoption prompt of
`ze config edit` and both sides of a commit conflict each wrote the raw value.
Both functions read the same predicate through `Schema.LookupTokenPath`, which
resolves a path that interleaves a list name with one entry's key.

**The path mask fails CLOSED.** A nil schema resolves nothing and an unknown
path resolves nothing, so neither can be told from a path that names a
credential, and both answer the placeholder. A node that is not a leaf answers
its value: `ze:sensitive` and `ze:bcrypt` are fields of `LeafNode`, so no other
node kind can carry the marking.

**The placeholder is never the reversible sensitive-value marker.** A sensitive
leaf uses a reversible encoding; bcrypt is one way and the parser refuses the
reversible marker on a bcrypt leaf. In the config dump the sensitive encoder
skips a value that already equals the placeholder, because a leaf name can be
both bcrypt in one module and sensitive in another.

**The commit guard fails closed.** `RejectMaskedSecretLeaves` rejects a secret
leaf that holds either the tree display placeholder `SECRET-DATA` or command
recall's `<redacted>` rather than silently resolving it. Ordinary leaves may
retain those strings as literal values. It reads
`LeafHoldsSecret`, so it covers a `ze:sensitive` leaf as well as a `ze:bcrypt`
one, and it answers the one predicate the display mask reads. It is wired
at every commit and validate entry point, which is also what backs the web
upload. The web value setter no-ops a resubmitted placeholder as a
user-interface backstop.

**A template is masked inside its text.** A `ze:config-template` leaf holds a
configuration text, and that text can hold secrets. `LeafHoldsSecret` answers no
for it, because a display must still show the rest. `MaskTemplateSource` finds
each secret with the template parser and puts the placeholder in its place.
Every other byte stays, except that a word without quotes gets quotes. It also
hides every other `$9$` text and password hash, in a comment too. A clear secret
in a comment, or in a leaf that is not marked, looks like any other word and is
shown. A text that does not parse is hidden whole, because no secret in it can be
found.

| Surface | `$9$` text | Hash, clear value |
|---------|------------|-------------------|
| `MaskSecrets` (the support bundle too), `MaskSecretsInPlace`, `DisplayValueAtPath` | hidden | hidden |
| `MaskTemplateValue` (`show config running`), `MaskTemplatePair` (a config diff, `show fleet divergence`) | hidden | hidden |
| `MaskBcrypt` with `DisplayEncode` (`ze config dump`), `EncodeSecrets`, `SecretValueAtPath` (gNMI) | kept | hidden |
| `MaskBcrypt` with `DisplayStrip` (`ze config dump --strip-private`) | hidden | hidden |
| A refusal, and the record of a command | the whole text is hidden | the whole text is hidden |
| `Serialize`, `SerializeSet`, `SerializeSetWithMeta` | kept | kept: they write the stored text |

**A configuration that does not parse is masked by its keywords.** The editor and
`ze config show` print its text, because the operator needs the damaged line to
repair it. No tree says where a value ends, and the damage can be in the value: a
password that holds a semicolon. So `MaskUnreadText` hides everything after a
keyword that can name a secret, up to the end of the line, and further when the
value opens a quote that the line does not close. It can hide a setting that is no
secret. A secret after a misspelled keyword is shown. The line numbers stay.
<!-- source: internal/component/config/mask_unread_text.go -- MaskUnreadText -->

`ChangedSecretPaths` reports a template when a secret in it changed and the
display hides the change. `RejectMaskedEdit` is the commit guard: it asks
`RejectMaskedSecretLeaves`, and then `RejectMaskedTemplateSources`, which refuses
a template that holds a placeholder and names its line. The session commit, the
commit of the working text, the delta commit that REST, gRPC and gNMI use, and
the two validators ask it. A load asks `RejectMaskedSecretLeaves` only.

A config diff compares the stored texts and masks them after that. When a
secret changed and the two masked texts do not show it,
`DiffPair.SecretChanged` says so.

The dump and the diff show the top-level `bgp` block resolved, so its paths are
not the paths of the schema and no template would be found there. The schema
build refuses a `ze:config-template` leaf below that block. One below the `bgp`
block of a network instance is accepted, because that block is shown as written.

The report of an override (an environment variable or an option for a
configuration path) asks `isSecretSchemaNode`, which reads `leafHidesLine` for
the node and for every leaf below it. It hides the whole value, as the record of
a command does (`docs/architecture/config/environment.md`, "Values that can hold
a secret").
<!-- source: internal/component/config/config_path_override.go -- isSecretSchemaNode -->
<!-- source: internal/component/config/template_mask.go -- MaskTemplateSource, MaskTemplateSources, VisitTemplateSources, MaskTemplateValue, MaskTemplatePair, RejectMaskedTemplateSources, templateSecretChanged -->
<!-- source: internal/component/config/yang_schema.go -- yangToNodeOfAnyOS -->
<!-- source: internal/component/config/diff.go -- DiffPair -->
<!-- source: internal/component/config/mask.go -- RejectMaskedEdit, leafHidesLine, ChangedSecretPaths -->
<!-- source: internal/component/config/secret_text.go -- EncodeSecrets, encodedForPrint, SecretValueAtPath -->
<!-- source: internal/component/cli/editor_delta.go -- prepareDeltaCommit -->

**The redaction regex has one home.** The core redact package owns the
bcrypt-shape pattern and the config helper delegates to it. `redact.IsPasswordHash`
answers for every stored format Ze accepts: bcrypt, and the SHA-crypt `$5$` and
`$6$` hashes of migrated accounts. Its SHA-crypt shape is looser than the
verifier's parser (`internal/core/shacrypt`), so a near-valid hash is hidden too
and redaction fails closed. Command and JSON redaction scrub every such token and password-family key
values BEFORE the log truncation, so a secret straddling the cut cannot
half-leak.

**Five shapes of input, five entry points, and each surface asks the one that
fits it.** A surface leaks because it did not ask, never because the answer was
missing, so the vocabulary is short and each shape has exactly one home.

| The input | The entry point | Where it lives |
|-----------|-----------------|----------------|
| A command line the operator typed | `redact.Command` | `internal/core/redact` |
| A captured JSON payload | `redact.JSON` | `internal/core/redact` |
| A URL the operator configured, and the transport failure carrying one | `redact.URL`, `redact.URLError` | `internal/core/redact` |
| A Linux kernel command line (`/proc/cmdline`) | `redact.KernelCmdline` | `internal/core/redact` |
| A config leaf value | `config.DisplayValueAtPath`, `config.DisplayMessageAtPath` | `internal/component/config` |
<!-- source: internal/core/redact/redact.go -- Command, JSON, URL, URLError -->
<!-- source: internal/core/redact/cmdline.go -- KernelCmdline -->
<!-- source: internal/component/config/mask.go -- DisplayValueAtPath, DisplayMessageAtPath -->

The split is not arbitrary. The first four read the STRING, so they live in a
leaf package any tier may import. The fifth reads the YANG SCHEMA to decide
whether the leaf at that path is marked, so it cannot live below the config
component. `redact.KernelCmdline` is shared by `show system kernel` and
`show host | kernel` (`Detector.DetectKernel`) so sensitive `/proc/cmdline`
parameters cannot leak through either host-inspection view.
<!-- source: internal/core/redact/cmdline.go -- KernelCmdline, isKernelCmdlineSecretKey -->
<!-- source: internal/component/host/kernel_linux.go -- Detector.DetectKernel -->

The config command-display producer judges a line that starts with `set` or
`delete`, or a prefix of one such as `config`, by the schema. When either word
stands later in the line, after another command or inside a quote, the walk over
free text below reads the whole line. Every other line goes to `redact.Command`
without a schema lookup, so a misspelled verb (`sett`) leaves a secret after a
path in clear. For a `set` or `delete` line, the producer resolves the path word
by word and shows a statement that ends on a node with no secret: a leaf and its
one value, a container or a list entry. Whatever follows such a node belongs to
no path, so it is masked, whether a space, a `;`, a line break, a pipe or a
block separates it. Only the `config set` flags `--dry-run` and `--reload` stay.
A path that does not resolve is masked closed. A bare `delete` also starts
operational commands, so an unresolved one is masked only after an entry that
holds a secret leaf. History uses the keyword producer directly for operational
CLI-format settings, which are not configuration assignments. Other command
records reach it through `DisplayCommand`: the accounting record
(`Dispatcher.BeginAccounting`, and `beginAccountingArgs` for a typed
inter-plugin call), the audit log entry (`recordCommandAudit`, which records
builtins whose registration declares an `AuditAction`, and records denied and
error outcomes for `RequireExplicitAuthz` commands), the
SSH exec log (`loggedCommand`), the CLI session transcript
(`TranscriptWriter.Record`), the unauthorized refusal, the dispatch failure log
lines and the TACACS+ authorization log lines. The transcript is the one that
writes to a FILE, so a credential typed at the prompt outlived the session until
`Record` was routed through it.

**Free text is masked by the config paths inside it.** An AI audit record holds
an operator prompt or a tool line, which can state a config assignment without
being one. `config.DisplayText` splits the text on every byte a schema name does
not hold, so `key=x`, `a/b`, `a.b` and JSON read as paths. It reads each word as
a child of every node the text named before it, and hides everything after a
secret leaf or after the words before that leaf's position in a one-line list
entry. A named node stays open to the end of the text, so a leaf after an
address or a `}` is still read; the cost is that a prompt can lose more than its
secret. In a one-line entry, the first word after the list name is the key even
when it spells a schema name, and a field with no ASCII letter or digit counts.
A leaf name alone in a later field stops the count until the entry ends. A
credential keyword joined to its value by `=` or `:` is hidden the same
way. The AI bridge asks it for the prompt, and after `DisplayCommand` for each
tool line. `DisplayCommand` runs the same walk over every statement it shows. The
walk cannot see a secret in prose, a leaf named without its parents or below a
misspelled one, a one-line entry with no space between its values, or the rest
of a one-line entry after a value spelled like one of the list's leaves.
<!-- source: internal/component/config/mask.go -- DisplayText, maskStatedSecrets, statedSecretStart -->
<!-- source: cmd/ze/hub/view_ai.go -- recordTool, runAISessionTurn -->

**Private-key PEM blocks are scrubbed fail-closed.** `redact.PrivateKeyPEM`
replaces any `-----BEGIN ... PRIVATE KEY-----` block (PKCS#8, RSA, EC, or
OpenSSH) with `<redacted>` while `CERTIFICATE` blocks stay readable. If an end
marker is missing or truncated, redaction continues to the end of the string.
`redact.Command`, `redact.JSON`, `redact.KernelCmdline`, and
`TranscriptWriter.Record` (on command output) all call `redact.PrivateKeyPEM` so
private-key bytes never reach logs, command history, transcript files, or kernel
command-line views.

<!-- source: internal/component/config/mask.go -- DisplayCommand -->
<!-- source: internal/component/plugin/dispatch/command.go -- BeginAccounting, beginAccountingArgs, recordCommandAudit, recordCommandAuditOutcome -->
<!-- source: internal/component/ssh/passwordauth.go -- loggedCommand -->

**A daemon command that carries caller bytes names them `content`, and
`content` is a command-line credential keyword.** `update data key <key>
content <base64>` and `update data config name <name> content <base64>` carry a
file from the caller's side, and that file can be a credential: a host key, a
login record, a config holding secrets. No record can tell which, so the value
after `content` is redacted on every command line, by the keyword's name, as
the value after `password` is. The keyword is in the command-line set only
(`isCredentialKey`), never in the config-name set `redact.JSON` reads, so a
captured payload keyed `content` keeps its value.

**A refusal is a fifth place a typed value surfaces, and it asks the same
predicate.** A command argument the validator refuses is quoted back in the
problem and the fix, and the refusal reaches the terminal, the web notice and
any log of either, none of which `redact.Command` sees. So the validator asks
`redact.IsCredentialKeyword`, the exported form of `isCredentialKey`, with no
list of its own: a refused value of a leaf named by a credential keyword is
quoted as the placeholder (`command.newValueFault`), and the whole-command fix
writes the placeholder for a valid value typed after such a keyword
(`ArgumentFaults.wholeCommand`). The route the local `ze data` and
`ze config import` commands take to the daemon passes the line through
`redact.Command` before it enters the reason or the fix it prints when the
daemon gives no answer (`daemonroute.CommandFix`, `daemonroute.Send`,
`daemonroute.OverSSH`). A value bound to a credential leaf by position, with no
keyword before it, is quoted as the placeholder in its own fault, but is
written back as typed in the fix of a line whose other leaf is refused, as
`redact.Command` keeps it in a record.

`ValidateArgString` also refuses an exact `<redacted>` value for those same
credential keywords before a handler can run. The typed value fault asks for
the real value; ordinary arguments remain free to contain the literal marker.

<!-- source: internal/core/redact/redact.go -- IsCredentialKeyword -->
<!-- source: internal/component/command/argvalue.go -- newValueFault -->
<!-- source: internal/component/command/argvalidate.go -- ValidateArgString -->
<!-- source: internal/component/command/argfaults.go -- wholeCommand -->
<!-- source: internal/component/config/storage/daemonroute/daemonroute.go -- CommandFix, Send, OverSSH -->


**A URL's secret is its userinfo, and the WHOLE userinfo goes.** `redact.URL`
replaces `user:password@` with the placeholder, and it replaces `token@` too.
`(*url.URL).Redacted` and net/http's own `stripPassword` keep the username and
blank the password, so a bare-token userinfo survives both, and a bare token is
a credential. `redact.URLError` rebuilds the `*url.Error` that net/url and
net/http attach to a failure, because that wrapper carries the URL into any
error text a caller prints. Both fail CLOSED: a string that does not parse
cannot be searched for its userinfo, so the answer carries none of the input.

## Traps this code exists to avoid

**Masking must be line-preserving.** Only the value token changes, so validation
line numbers computed on the unmasked content still align with the masked view.
Do NOT mask the content accessors themselves: they feed validation and
persistence. Only the display twins mask. Getting this wrong either leaks the
hash or makes commits fail.

**The web CLI has TWO show paths.** The terminal endpoint serializes the tree at
a path, and the older CLI dispatcher reaches the editor manager's content
accessor. The second carried only the authentication wrapper and the same-origin
check, with no edit gate, so a read-only session could read the raw hash through
it. It now routes through the display accessor, which was added to the editor
contract interface and to every implementer and fake. Grep ALL whole-subtree
serialize call sites, not only the obvious one.

**The editor test harness cannot load a system authentication config.** Both the
file load and the equivalent set command return an unknown path, even though the
same binary's config validate accepts the file and the daemon loads it. Display
masking is proven end to end by a functional config-dump test plus the unit
tests instead.

## Residual exposure, recorded and not closed here

- gNMI `Get` answers a `ze:sensitive` leaf in its reversible `$9$` form
  (`docs/guide/gnmi.md`, "Sensitive values") and every other leaf as stored, a
  bcrypt hash included, never masked. It is a separate component with its own
  authorization.
- An operator-installed local TCP proxy in front of the loopback SSH port is
  outside Ze's control. A dedicated unix-socket listener would close it.
- Redaction is scoped to the names `isSecretConfigKey` answers for: the words
  `password`, `secret`, `passphrase`, `psk`, `md5` and `token`, the suffixes
  `-password`, `-secret`, `-passphrase` and `-key`, and on a command line the
  `plaintext-` prefix and the word `content` as well. For Linux `/proc/cmdline`,
  `redact.KernelCmdline` (`isKernelCmdlineSecretKey`) also matches `passwd`,
  `cryptkey`, `luks.*`, `rd.luks.*`, `systemd.credential*`,
  `systemd.set_credential*`, `sshkey`, and `plaintext-*`. It matches
  underscore-, dot-, or hyphen-separated secret suffixes (`-token`, `-passwd`,
  `-psk`, `-cryptkey`, `-sshkey`), plus password hashes, URL userinfo, and PEM
  private keys under any key name. The bare word `key` is deliberately absent, because it names a
  key-chain entry id and a YANG list key far more often than it names a secret,
  and every real secret leaf spells the suffix.
  <!-- source: internal/core/redact/redact.go -- isSecretConfigKey, isCredentialKey -->
  <!-- source: internal/core/redact/cmdline.go -- KernelCmdline, isKernelCmdlineSecretKey -->
- `content` is judged by its name alone, so it also matches a process
  binding's `content` container. In the record of a line that reaches
  `redact.Command` (`... process <name> content <leaf> <value>`), the
  placeholder replaces the child leaf name. Execution keeps the whole line.
- A store key named like a credential keyword (`meta/ssh/host-key` ends in
  `-key`) is itself a keyword, so in the record of `update data key
  meta/ssh/host-key content <base64>` the word `content` reads as the
  placeholder too. The content is still redacted, because the next keyword is
  judged from the original token: the record loses the word, never the
  protection.
- `cmd/ze/hub/main_system.go` logs the configured update-check URL at daemon
  start without `redact.URL`, so a mirror credential still reaches that one
  line.
