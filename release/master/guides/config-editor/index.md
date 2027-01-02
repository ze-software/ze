# Configuration Editor

Ze includes an interactive configuration editor with YANG-driven tab completion, rollback history, and live validation.
<!-- source: internal/component/config/cli/cmd_edit.go -- cmdEditWithStorage; internal/component/cli/ -- editor model -->

## Usage

```bash
ze config edit                      # Edit default config
ze config edit myconfig.conf        # Edit specific file
```

Stored editing connects to the owning daemon over the `ze-cli` SSH subsystem
and renders the editor TUI locally on your terminal (`ze config edit -f` and
`ze config edit --backup` remain completely offline). When no daemon answers,
the editor starts an ephemeral daemon and connects to it, and stops that
daemon when the editor quits. The config's folder must hold a store (`ze init`
creates one); a running daemon creates it at start. The ephemeral daemon serves
that folder's store even when the operator's environment sets `ze.config.dir`
(or `ZE_CONFIG_DIR`) to another folder.
<!-- source: internal/component/config/cli/cmd_edit.go -- ephemeralDaemonEnv, runStoredEditor -->
Once connected, the local process holds no writable store handle. Typing,
terminal resizing, viewport scrolling, diff-gutter rendering, `/` search, and
static YANG Tab completion run locally against the shadow candidate tree while
the daemon executes mutations, enforces validation and secret masking, and
persists drafts and command history. If the target router does not support the
`ze-cli` subsystem, live stored `ze config edit` fails closed before opening the
TUI and tells you to run `ze ssh` instead.
<!-- source: internal/component/cli/localclient/local_session.go -- RunLocalInteractiveSession -->
<!-- source: internal/component/cli/remote_editor.go -- RemoteEditorBackend -->

Three more surfaces reach the same editor against a running daemon. An SSH
session opens in configuration mode. The web interface gives each authenticated
user an editor of their own. The console of `ze start --cli` opens at the
operational prompt, where `configure` enters configuration mode. A `commit now`
from any of the three reloads the daemon.
<!-- source: cmd/ze/hub/session_editor.go -- newSessionEditor, attachedConsoleEditorWithHooks -->
<!-- source: internal/component/cli/model_keys.go -- handleEnter, the configure arm -->

Command history is immediately available to Up/Down after Enter. A session-owned
worker publishes detached whole snapshots without holding up input, timers or
delivered command results. It keeps only the newest waiting snapshot for each
of the two modes, plus the active write. The model owner MUST close the model
before releasing its editor or borrowed store: graceful close cancels dispatch,
drains and joins history, then closes the transcript. SSH (including no-PTY
refusal), attached consoles, local loose-file/backup programs and headless
restarts use that lifetime. Construction alone starts no history worker.
Each SSH channel holds its own model closer, even when channels share one
authenticated connection. The SSH model owner's `Server.Stop` seals new model
admission and joins all admitted factories/model cleanup before its caller may
close the borrowed store. Its network deadline does not cancel this history
drain: a network error closes remaining connections, then Stop still waits for
accepted history. Expiry of the network grace permits forced closure; successful
closure and history cleanup complete a normal stop. Independent listener,
transport or close failures remain stop failures. A storage call that has stopped
answering holds Stop for at most 5 seconds, a share of the teardown margin the
service manager's stop timeout allows. Stop then logs an error naming the storage
and returns, so the daemon's teardown continues without that write, and that
session's history or unsaved edit
may be lost: a write it has not begun yet fails once the store closes. The stuck
write still holds the store's own lock, so closing the store waits for it after
everything else has stopped, and a second stop signal or the service manager's
stop timeout forces the exit. `Server.Start` refuses a new generation while such a
session is still running.
`Server.Start` waits for every bound listener's actual Serve registration, so
an immediate Stop cannot miss a primary/extra listener still starting.
Hook-built daemon SSH is retained by the actual plugin server's `OnStop`
callbacks. `runYANGConfig` immediately defers one `sync.OnceFunc` stop owner and
uses that same owner at explicit shutdown sites. Normal shutdown and startup
failure therefore both join SSH cleanup before the outer caller releases its
store. A private hook-admission seal also joins a constructor already running;
a just-built server refused by the stopping owner is closed synchronously.
This does not depend on stop-callback ordering or a live editor Update loop.
Abrupt process death can lose queued command history; draft, configuration and
commit durability are unchanged. Slow draft I/O can still delay a command's own
result. Separate sessions keep independent whole snapshots, not merged history.
Missing history is an empty successful read. A history storage failure instead
shows recovery instructions and disables publication for that mode until the
session is reopened; diagnostic commands remain usable. Recall and newly
published snapshots mask credentials using the shared schema-aware command
display producer, including records written by older sessions.
Completed publication failures remain visible when the model closes. A final
write status is meaningful only after that close has joined the history worker;
the absence of an earlier error does not prove an outstanding write succeeded.
An editor resolves these assignments against its own schema before either mode
is loaded, so ordinary values remain usable when the editor's schema differs
from the process-wide schema. Recalled credentials contain a display marker;
commit refuses that marker in a secret leaf and asks for the real value.

A `set` entered at a relative configuration address is recalled as the equivalent
absolute `top set <address> ...` command. This retains its original target after
reconnecting or moving to another configuration context. Safe nonsecret values
remain usable after reopening; an older relative record whose address was not
stored is masked conservatively. Mode snapshots are detached, bounded by the
configured entry count, and deduplicate consecutive displayed commands.
<!-- source: internal/component/cli/history.go -- Save, publish, Close -->
<!-- source: internal/component/cli/history.go -- Load, Snapshot, Record -->
<!-- source: internal/component/config/mask.go -- DisplayCommandAtPath, DisplayCommandWithSchema, RejectMaskedSecretLeaves -->
<!-- source: internal/component/cli/editor_mask.go -- DisplayCommandAtPath -->
<!-- source: internal/component/cli/model.go -- SetHistory, recordHistory -->
<!-- source: internal/component/cli/model_render.go -- feedbackLine -->
<!-- source: internal/component/cli/model.go -- Close, SetHistory -->
<!-- source: internal/component/cli/client/main.go -- runInteractiveWithDispatch, runInteractiveWithProgram -->
<!-- source: internal/component/config/cli/cmd_edit.go -- runEditorProgram, runEditorProgramWith, runBackupModel, runEditor -->
<!-- source: internal/component/ssh/ssh.go -- Start, Stop, teaHandler, sessionCloseMiddleware -->
<!-- source: internal/component/ssh/model_lifetime.go -- modelSessions, modelSession -->
<!-- source: internal/component/ssh/listener_start.go -- registeredListener, serveListener -->
<!-- source: internal/component/cli/testing/headless.go -- close -->
<!-- source: cmd/ze/hub/main.go -- runYANGConfig -->
<!-- source: cmd/ze/hub/infra_setup.go -- setupHubManagement -->
<!-- source: cmd/ze/hub/ssh_infra.go -- sshServer -->

### Who may change the configuration

When `system.authorization` is configured, the SSH and web terminals check
`config enter` in the profile’s `edit` section before opening the editor.
This includes `ze config edit` in session mode. Once inside, you can browse
with `edit`, `up`, `top` and `show`.

Each change needs its own permission. For example, `set` needs `config set`
and `commit` needs `config commit`. If Ze refuses a commit, the candidate
stays as it was and you see this message.

```
command restricted by access control: config commit
ask an administrator for a profile whose edit section allows `config commit`
```

To allow the change, an
administrator adds an `allow` entry for that string, or for `config`, to the
`edit` section of one of your profiles. [Authorization](../authorization/index.md),
"Configuration mode", lists every verb's string, and the configuration name a
session on another stored configuration adds to it.

The console of `ze start --cli`, and the file and backup modes of
`ze config edit`, authenticate nobody and are not checked.
<!-- source: internal/component/cli/model_commands.go -- dispatchCommandWords -->
<!-- source: internal/component/cli/config_permission.go -- ConfigPermission -->
<!-- source: cmd/ze/hub/session_factory.go -- buildSessionModelFactory -->

## Editor Commands

In an SSH session, `load file` reads only a regular configuration file inside
the daemon's configured configuration directories. Paths through symlinks are
checked against the same directories; the configuration store's private files
are excluded. The opened file must remain regular, and opening refuses any
path component replaced by a symlink after validation. Remote file imports
accept up to 4 MiB. To import a file held elsewhere, use
`load terminal absolute merge` and paste its configuration, or choose the file
in the browser. Local loose-file editors retain the local
operator's filesystem permissions.
Relative SSH import paths are resolved beside the active configuration; a
stored configuration name uses the configured store directory as its base.
<!-- source: internal/component/cli/model_load_path.go -- loadFile -->

The graphical web editor's **Import into candidate** forms use the same load
producer as these editor commands. A local file or pasted text can merge into
or replace the root or selected subtree. Import stages changes for your account;
review and commit them separately to publish them. A refused import leaves your
candidate intact. See [Web interface](../web-interface/index.md#collections-and-configuration-actions).
<!-- source: internal/component/web/graphical_import.go -- HandleGraphicalImport -->

| Command | Description |
|---------|-------------|
| `set <path> <value>` | Set a configuration value |
| `delete <path>` | Delete a configuration value or section |
| `insert <list path> <entry> before\|after <entry>` | Move a list entry before or after another entry of its list ([Moving a list entry](#moving-a-list-entry)) |
| `insert <leaf-list path> <value> first\|last`, `insert <leaf-list path> <value> before\|after <value>` | Place a value in an ordered leaf-list |
| `show` | Display current configuration |
| `show <path>` | Display a specific section |
| `show \| blame` | Annotate with authorship |
| `show \| changes [all]` | Pending changes (session or all) |
| `show \| compare` | Diff against committed config; shows only the parts that differ |
| `show \| errors` | Validation issues |
| `show \| history` | List rollback revisions |
| `commit now` | Save changes and notify daemon |
| `commit now force` | Commit even though validation reports warnings (never errors) |
| `commit confirmed <N>` | Commit with N-second auto-revert window (1-3600) |
| `commit monitored <N>` | Commit, and roll back if the change cuts you off within N seconds ([Commit Monitored](#commit-monitored)) |
| `commit accept` | Make a pending confirmed commit permanent |
| `commit abort` | Roll back a pending confirmed commit immediately |
| `commit verify` | Validate the candidate and apply nothing |
| `discard all` | Drop every pending change (in an editing session, every change of this session) |
| `discard <path>` | Drop the pending changes at or under the path, and keep every other change. Refused when you have none there |
| `rollback <N>` | Restore revision N |
| `show sessions` | List the editing sessions that hold pending changes, with their session ids |
| `discard session <session-id>` | Drop the pending changes of another editing session, named by its id as `show sessions` lists it |
| `discard saved all` | Remove the saved draft of every user, when it cannot be read. Ze asks first |
| `discard force <path>`, `discard force all`, `discard force session <session-id>`, `discard force saved all` | Confirm a discard that Ze stopped because it takes a change from somebody else |
| `resume session all` | Take over the pending changes of every earlier session of your account |
| `resume session <session-id>` | Take over the pending changes of one earlier session of your account, named by its id as `show sessions` lists it |
| `top` | Navigate to config root |
| `top <command>` | Run one command as if at the root, and stay where you are unless the command moves you |
| `up` | Navigate up one level |
| `edit <path>` | Navigate into a section |
| `exit` | Exit editor |
<!-- source: internal/component/cli/editor_commands.go -- editor commands (set, delete, show, diff, commit, rollback) -->
<!-- source: internal/component/cli/editor_help.go -- editorCommands, EditorHelpEntries -->

`delete` names a setting, never its value. A path the configuration schema
cannot reach is refused before anything is recorded, so a mistyped delete
leaves your pending changes exactly as they were. Typing the value after a
single-value setting, as in
`delete system authentication user alice public-keys k1 type ssh-ed25519`,
is refused with the command to use instead,
`delete system authentication user alice public-keys k1 type`. A name the
level does not define is refused with the closest name it does.
<!-- source: internal/component/cli/editor_commands.go -- DeleteByPath, refuseUnresolvableDelete -->

A schema flag takes no value: `set firewall table filter chain input term
allow-bgp then accept` enables the presence action, and `set system conntrack
accounting` enables an empty leaf. The same spelling works relative to an
`edit` context. An ordinary leaf still requires its value, and a value after an
empty flag is refused. Flags stay in the candidate until committed, including
when the candidate is saved and reopened. Bare presence flags and empty leaves
also retain activate/deactivate state through save, reload and commit. If a
presence flag also has configured children, activating or deactivating its path
covers both forms together. Saving retains the flag, its children and their
assignment records; a deactivated block cannot leave an active flag alias.
<!-- source: internal/component/cli/model_commands_edit.go -- cmdSet -->
<!-- source: internal/component/cli/editor_activation.go -- applyNodeActivation -->
<!-- source: internal/component/cli/editor_commands.go -- DeactivatePath, ActivatePath, presenceFlagParent -->
<!-- source: internal/component/cli/editor_draft.go -- applyToggleOp -->

`top <command>` takes any command the editor accepts and runs it once with
the position at the root, then leaves you where you were. Inside
`edit bgp peer peer1`, `top set bgp router-id 192.0.2.9` sets the root path,
`top show` displays the whole configuration, and `top show | errors` lists
every issue. Only a command that moves you keeps its move: `top edit bgp`
goes to `bgp`, as `edit bgp` typed at the root would. `top run <cmd>`,
`top exit`, `top clear`, `top stop` and `top restart` do exactly what they do
without `top`. `top load terminal relative merge` pastes at the root. History
keeps the line as you typed it, and completion after `top ` offers what the
root offers. This form runs in the SSH editor and `ze config edit`.
<!-- source: internal/component/cli/model_commands.go -- cmdTop, LineBehindTop -->
<!-- source: internal/component/cli/model_keys.go -- handleEnter, finishPasteMode -->

Session discard removes only the current session's assignments and structural
operations, even when several sessions share an account's change file. Only a
confirmed `discard force`, described below, takes changes of others. Browser
discard includes preserved browser work reopened for that account; separate
SSH edits remain pending.
<!-- source: internal/component/cli/editor_commit.go -- DiscardSessionPath -->
<!-- source: internal/component/cli/editor_resume.go -- ResumeSession -->

`show sessions` lists every editing session that holds pending changes, by
its id (`user@origin%start`), with its change count, and marks your own with
`*`. It takes no further word, and outside an editing session it is refused.
`sessions` is a keyword after `show`, as `confirmed` and `saved` are; no
configuration node bears the name.
<!-- source: internal/component/cli/model_commands_session.go -- cmdShowSessions, cmdShowSessionsRequest -->

`discard session <session-id>` drops another session's pending changes the
way that session's own `discard all` would: its assignments and structural
operations, and the changes it saved to the draft. It closes no connection.
The other sessions of the same account keep theirs, unless you confirm with `force`
that they lose what is in a discarded entry. Copy the id from
`show sessions`. `discard session` with no id, and an id that no session
holds, are refused and name `show sessions`, so a mistyped id never reads as
done. Your own session is refused too and names `discard all`, which drops
your changes and keeps the session open. A store failure fails the command,
and the session's changes stay pending. The command needs the
`config discard` permission. `session` is a keyword after `discard`, as `all`
is, so `discard all` and `discard <path>` keep their meaning.
<!-- source: internal/component/cli/editor_commit.go -- DiscardPending, discardOther, errDiscardUnknownSession, errDiscardOwnSession -->
<!-- source: internal/component/cli/model_commands_session.go -- cmdDiscardOtherSession -->
<!-- source: internal/component/cli/contract/discard.go -- ParseDiscard -->
<!-- source: internal/component/cli/config_permission.go -- configPermissions -->

`resume session <session-id>` takes over the pending changes of an earlier
session of your own account over the same access (SSH, or the attached
console): its assignments and structural operations, saved or not. They
become changes of your session, so `show | changes` lists them and
`commit now` publishes them. A change that was not saved stays not saved.
`resume session all` takes over every such session at once. Where two sessions
set the same leaf, the value of the session that started later stays, whichever
of them you resume. This includes the session you are in. The answer lists what
was taken over, and then each value that was replaced. For example, an older
session left mtu 1400 and a later one 1500:

```
Two of your sessions had changed the same settings, and the change of the later session was kept:
- interface dummy target mtu 1400
+ interface dummy target mtu 1500
```

A list of values works the same way: a value that the later session added or
deleted is added to, or taken out of, the list that the earlier one typed.

A secret shows as a placeholder there. A resume that fails, for example because
a file could not be written, loses nothing and applies nothing twice: run it
again. Another account's session, your
own session and an id that no session holds are refused and name
`show sessions`. `resume session all` with nothing to resume is refused the
same way, and so is `resume` without `session`. The command needs the
`config set` permission, because it puts changes into your candidate as
typing them does.
[Session mode](#editing-modes) describes when the editor offers it.
<!-- source: internal/component/cli/editor_resume_earlier.go -- ResumableSessions, ResumeEarlierSession, errResumeNotEarlierSession, errResumeNoEarlierSession -->
<!-- source: internal/component/cli/model_commands_resume.go -- cmdResumeSession -->
<!-- source: internal/component/cli/editor_resume.go -- ResumeSessionChanges, resume -->
<!-- source: internal/component/cli/editor_resume_notice.go -- resumeNoticeText -->

In an editing session a bare `discard` is refused, and says what each form drops.
Without an editing session, a bare
`discard` drops every change, and `discard <path>` puts back the committed
content at the path, or removes what the path holds when the committed
config has nothing there.
<!-- source: internal/component/cli/editor_discard_path.go -- DiscardPath, restoreElement -->
<!-- source: internal/component/config/tree_restore.go -- RestoreValue -->
The help overlay (`help`), Tab completion and `ze config edit --help` all read
one command table, so their wording for a command is the same.

`commit` always takes a subcommand: a bare `commit`, a bare `force`, or an
unknown word is refused with the list of subcommands, so a typo never applies a
configuration. `force` is a modifier that only follows `commit now`,
`commit confirmed <seconds>` or `commit monitored <seconds>`. While a confirmed commit is pending, `commit now`
and a second `commit confirmed` are refused: answer the window first with
`commit accept` or `commit abort`. The SSH editor, `ze config edit` and the web
terminal share this grammar.
With nothing pending, the SSH editor, `ze config edit` and the web terminal
answer `commit now` and `commit now force` with "no changes to commit" and
apply, record and reload nothing, and `commit confirmed <seconds>` with "no
changes to commit: no confirmed commit was opened", because a window over no
change would revert nothing. Inside an open window, a `commit confirmed
<seconds> force` with nothing pending gets the same answer and leaves the
countdown as it was. A commit still checks the configuration first, so an
invalid configuration is refused even with nothing pending. `ze config edit -`
is the exception: its commit always writes the configuration to stdout, so the
pipeline stage produces it whether or not you changed anything.
<!-- source: internal/component/cli/contract/commit.go -- NothingToCommit -->
<!-- source: internal/component/cli/model_commands_commit.go -- fileCommitHasNothingPending -->
<!-- source: internal/component/cli/contract/commit.go -- ParseCommit, commitSubcommands -->

A commit that validation refuses says on the status line how many errors and
warnings block it. When only warnings block it, that line names the forced
form of what you typed (`commit now force`, or
`commit confirmed <seconds> force`), and a forced commit reports how many
warnings it skipped. `force` never commits over an error. A peer with no remote AS
or no remote IP is shown as a warning while you type, because you write a peer one
setting at a time. A commit counts it as an error, so `force` does not pass it and is
not offered. The viewport shows
the same header, then each issue on its own lines, indented: the problem, why,
and a `fix:` line you can type where you are. At the root the fix is
`set <full path> <value>`; inside an `edit` context it is
`top set <full path> <value>`, which works from any position. A refused member
of a leaf-list gets `delete <path> <member>` instead. A missing mandatory leaf
names its `set` in brackets the same way, with `top` in front inside a
context. `commit verify` gives the same static list and applies nothing. Both judge
the configuration as your commit would leave it: a colleague's saved changes are not
part of your commit, so a mistake in them does not block you. `show | errors` judges
what the screen shows, their saved changes included. `commit verify` first asks what
`commit now` would ask: about an earlier commit of yours that did not finish, and about
conflicts. It also refuses a change that would lock your own session out, as `commit now`
does. When connected to a running daemon, `commit verify` (over SSH, Web, or
API) also runs the live verify-only plugin transaction (`TxCoordinator.VerifyOnly`),
passing the committing session origin and hub-resolved `session-route` to each
participating plugin (internal and external), displaying any structured warnings
(`code`, `severity`, `subject`, `message`, `fix`), and discarding staged
capabilities via `EventVerifyAbort` without changing running state.

When a remote plain `commit now` triggers any plugin warning with severity
`"risk"` (for example, a BGP, OSPF, IS-IS, static, interface, firewall, or policy-route
change that affects the committing session's egress path), Ze stops before apply
and lists each warning and fix (`commit confirmed <seconds>` or
`commit now force`). Ze looks for the route of your session in the network instance you
connected to. When it cannot tell which protocol owns that route, each of them warns
about a change that could affect it. When it cannot find the route at all, OSPF, IS-IS and
BGP warn about a change to any interface or peer that could carry your session, and the
warning says that it may. `force` overrides plugin `"risk"` warnings only; direct
service ACL and interface-VRF lockouts remain hard-gated on `commit confirmed`.
Local console commits proceed and still report the warnings.

For BGP, the warning covers the peer that gave the route, its group, and the settings of the
`bgp` level. Any change there counts, unless it is known to be harmless, such as a new
description or one more route to announce. A new static route gives a warning too, when it
covers your address and would take over from the route you use now.

No warning is not a promise that you stay connected. Ze gives none when you change the route
that leads to the next hop of your route, the content of a filter that the peer names, a
`bgp healthcheck`, or the value of a TCP MD5 password. It gives none when you correct a static
route that did not work before, for the first static route of a router that had none, or for a
change in another network instance from which your route is leaked.
When you are not sure, use `commit monitored` or `commit confirmed`.
<!-- source: internal/component/cli/verify_live.go -- FormatVerifyWarning, FormatVerifyWarnings -->
<!-- source: cmd/ze/hub/verify_hook.go -- newLiveVerifyHook, newReloadWithOriginFunc -->
<!-- source: cmd/ze/hub/verify_origin.go -- VerifyCandidateConfig, resolveVerifyOrigin -->
<!-- source: internal/component/iface/verify_risk.go -- ResolveSessionRoute -->
<!-- source: pkg/plugin/rpc/session_route.go -- VerifyOrigin.SessionRouteFor -->
They judge the configuration the daemon loads, without its
deactivated entries: a deactivated peer beside an active one at the same
remote address is no duplicate, and a list entry written beside a deactivated
one under the same key is judged under that key. The editor's own messages
and their `fix:` lines name such an entry by the key you reach it by at the
prompt: the active `peer edge` written after `inactive: peer edge` is
`peer edge#1`, so `fix: set bgp peer edge#1 session asn remote <value>` sets
the active peer, never its deactivated twin. A plugin's own refusal names the
entry as written.
The web terminal and the web CLI bar run the same validation and
answer with the same text, the CLI bar as an error notification, and a
refused commit leaves your changes pending there too.

A `set` or `insert` the schema refuses (a value outside an enumeration, a
range, a length or a format), and a `rename` or `copy` whose new key the list
refuses, names the setting path, lists what the leaf
accepts, and ends with the command you typed, corrected, in the form you typed
it: relative inside an `edit` context, and behind `top` when you typed it
behind `top`. A refusal of several lines is shown whole in the viewport, and
the line above the prompt keeps its first line. Inside `edit bgp peer peer1`,
a mistyped `set session capability route-refresh requre` ends with
`fix: set session capability route-refresh require`.
The refusal's full shape, for every kind of value and every surface, is
[Value refusals](https://github.com/ze-software/ze/blob/main/docs/architecture/config/yang-config-design.md#value-refusals).

Command input in the SSH editor, web terminal and web CLI bar uses the config
token codec. Double-quoted words decode `\"`, `\\`, `\n`, `\r` and `\t`. Single-quoted
words keep their contents raw, so `'C:\Users\test'` preserves each backslash;
the double-quoted form is `"C:\\Users\\test"`. A quoted `"|"` is a literal key or
value; a bare `|` starts a pipe. For example, `show | match "|"` shows only
lines with a literal pipe, and `show | match "|" | head 1` shows the first one.
Printed fixes preserve these boundaries, including behind `top`, so a group
named `"edge routers"` keeps its name when
you type the proposed correction.
<!-- source: internal/component/cli/command_words.go -- ParseCommandWords, Tail, SplitPipe -->
<!-- source: internal/component/cli/model_load.go -- ParsePipeFilters -->
<!-- source: internal/component/config/list_key.go -- splitQuotedTokensMarked, readQuotedToken -->

A commit refused because of an API-supplied value keeps that value and your
other pending changes. Apply the proposed correction and commit again. A
session's stored candidate remains readable and editable even when one of its
leaf values or leaf-list members is invalid; you do not need to discard your
changes to repair it.
<!-- source: internal/component/cli/editor_draft.go -- readChangeFile, writeThroughSet -->
<!-- source: internal/component/cli/fix_frame.go -- FrameFix, FramedSetRefusal -->
<!-- source: internal/component/cli/model_render.go -- setError, feedbackLine -->
<!-- source: internal/component/cli/validator.go -- ConfigValidationError.Text, refusalIssue, missingFieldIssue -->
<!-- source: internal/component/cli/model_commands_commit.go -- CommitRefusal, commitValidationRefusal, WithSkippedWarnings, cmdCommitVerify -->
<!-- source: internal/component/cli/validator.go -- ConfigValidationError.Missing, refusing -->
<!-- test: internal/component/cli/commit_missing_field_test.go TestNoCommitGoesOverAMissingPeerSetting -->
<!-- source: internal/component/cli/contract/commit.go -- ForcedCommand -->
<!-- source: internal/component/web/editor_commit_window.go -- runCommit, validateTransition -->
<!-- source: internal/component/web/cli_terminal.go -- runWebCommit, terminalCommitOutput -->

`show | errors` validates the current candidate with the same checks as commit,
including errors that `force` cannot override. It lists those errors and any
warnings in the viewport, with line numbers referring to the hierarchical
configuration view. After a repair, run it again: the list reflects the candidate
now, not the validation hints cached before your edit. It applies nothing and
keeps pending changes.

If the daemon refuses a reload from your terminal editor, `show | errors`
also shows the cause under `Reload errors:`, including any error clearing
the rejected candidate. You can inspect it after other commands. The next
successful reload in that editor clears it.
<!-- source: internal/component/cli/model_commands_commit.go -- cmdErrors, formatIssueList -->
<!-- source: internal/component/cli/editor.go -- notifyReload -->

`show | changes` keeps each setting's `inactive:` spelling in the candidate
view, including a deactivated leaf whose value is unchanged. A change between
active and inactive is still marked as a change in the gutter. Container and
list-entry openings retain their activation markers too. `show confirmed`
continues to display the last committed state until the candidate is committed.

`show` prints a statement at the edge of the tree in a short form, to keep the
screen easy to read. A `next` block that holds one hop with no options shows as
`next hop 192.0.2.1`, and one weighted interface shows as `next interface ppp0
2`. Only the screens you read use the short form: `show`, `show config` and
the web config view. `show | compare`, the change view, a saved file in the
hierarchical form and `ze config fmt` print the full block form. You can type
either form. For example, the route that `show` displays as:

```
route 10.0.0.0/8 {
	next hop 192.0.2.1
}
```

is written to a saved file in the hierarchical form, and printed by
`ze config fmt`, as:

```
route 10.0.0.0/8 {
	next {
		hop 192.0.2.1 {
		}
	}
}
```

The change view and a tree comparison (`show | compare` with a target, below)
show a removed statement as removed lines inside the full block that held it. Deleting one of two hops shows
`hop 192.0.2.1 {` and its `}` as removed lines inside `next`'s block. Dropping
a hop's weight shows `weight 5` as a removed line inside the block of
`hop 192.0.2.1`.
<!-- source: internal/component/cli/diff_tree.go -- diffLeaf, diffMultiLeaf, diffBracketLeaf, diffValueOrArray, diffContainer, diffListEntry -->
<!-- source: internal/component/config/serialize.go -- Serialize, Form, FormFile, FormScreen, Form.Serialize -->

`show <path>`, `show confirmed <path>` and `show saved <path>` show the
candidate, the committed configuration or the saved draft at that path. A path
that ends on a leaf, such as `show confirmed bgp router-id`, shows that one
statement. A path the source does not hold shows `(empty configuration)`, never
the whole configuration. A secret leaf shows its placeholder, never its value. A
path the configuration schema does not define is refused, and the refusal names
the nearest path that exists.
<!-- source: internal/component/cli/editor_mask.go -- serializeView, serializeLeafAtPath -->
<!-- source: internal/component/cli/model_commands_show.go -- refuseUnknownShowPath -->

The web interface's CLI page uses these same editor command producers without
an SSH connection. `show | blame`, `show | changes`, `show | history`,
`show | active`, `show | inactive` and `show | errors` retain their editor
meanings. `option` preferences remain with your editing session. The shared
display-option catalog supplies CLI completion and the graphical editor's
preference controls: author, date, source and changes columns, all or no
columns, and diagnostic hints or hiding. `insert` places an ordered leaf-list
member with `first`, `last`, `before` or `after`, and moves a list entry `before`
or `after` another ([Moving a list entry](#moving-a-list-entry)). It creates no
entry: create a named list entry with `set`.
<!-- source: internal/component/cli/contract/editor_options.go -- EditorOptions -->
<!-- source: internal/component/cli/model_commands_edit.go -- cmdInsert -->

In operational mode (`ze>`), `set cli format` shows your current output format
and `set cli format json` changes it for your browser editing session. Tab
offers the formats declared by the same schema as the SSH CLI. The preference
stays with your authenticated user when you switch modes; `run` uses it from
config mode too. An explicit format pipe such as `| yaml` takes precedence for
that command. Other users keep their own preference or the configured default.
In config mode, `set` continues to address the configuration schema.

<!-- source: internal/component/cli/session_format.go -- ExecuteSessionFormat, SessionFormatCompletions -->
<!-- source: internal/component/web/cli_format.go -- sessionFormatCommand, executeTerminalOperationalForUser -->

To paste into the browser candidate, type `load terminal absolute merge`, or
use `relative` and `replace` as in the terminal editor, then paste in the box
and select **Load candidate**. For a file, type a `load file` command and choose
the file from your computer. Its path does not read the router's filesystem.
Both forms accept up to 4 MiB, use the same atomic loader, and leave committing
as a separate action. Commands run in their entered order, including navigation.

Display limits use only the rows or lines already available. Asking `tail`,
`first` or `last` for more results keeps the available results without
reserving memory for the requested count.

<!-- source: internal/component/cli/editor_transport.go -- ExecuteConfigCommand -->
<!-- source: internal/component/web/editor.go -- ConfigCommand -->

Inline validation hints follow the highlighted configuration line; they never
replace it. An invalid intermediate edit, such as copying a peer before changing
its duplicate remote IP, therefore keeps the peer's configuration visible.
While you have pending changes, the view at the root prints full blocks, and a
hint sits on the line of the statement it names: on `hop 192.0.2.1 {` for a
route the plain `show` prints as `next hop 192.0.2.1`.

A `show` inside an `edit` context, and a `show` of a path such as `show bgp
peer`, place their hints the same way: each hint sits on the row of the
statement it names, the row `top show` marks. Two cases show no hint in such
a view:

- A hint on the line that opens the context itself, such as `peer edge {` for
  a missing mandatory field. The view starts after that line. `show | errors`
  lists the issue, and `top show` and `show bgp peer` draw it on its line.
- A context the editor cannot place in the validated text: a candidate whose
  text does not parse for a reason other than a value (a broken structure, a
  list key out of its type), and a block that is not written statement by
  statement. `top show` shows those hints. A value out of its type or range,
  such as `receive-hold-time 1` set through the API, does not stop the
  placement: its hint sits on its statement's row.
<!-- source: internal/component/cli/model_render.go -- highlightValidationIssues, Model.validationLineMapping, Model.validationLinePlacer -->
<!-- source: internal/component/cli/validated_span.go -- Editor.validatedSpanAt -->
<!-- source: internal/component/cli/line_fold.go -- unfolding -->

In the SSH editor and the web terminal, `commit now` is refused when your
change conflicts with another user's pending change (LIVE) or with a value
committed since your session last read the committed configuration (STALE). That
can be before you typed your change: when a colleague commits a leaf after you
opened the editor, and you then set or delete that leaf, the commit asks and
shows both values. Your session reads the committed configuration again when it
opens, after your own commit or `discard`, and when it shows a colleague's newly
saved change. Typing the change again is not an answer. `discard <path>` drops it
and shows the committed value, and what you type after that commits.
`commit now force` applies your change anyway.

A colleague's pending change conflicts with yours, saved or not, when:

- both of you changed the same setting to different values
- one of you deletes an entry, a list or a container, and the other changed something in it
- one of you renames or copies an entry, and the other changed something at its old or new name
- both of you moved the same list entry, and your last `insert` of it differs from theirs

A moved list entry (`insert <entry> before <entry>`) does not conflict with a colleague
who copies, activates or deactivates that entry. When you move an entry under the new
name that a colleague's copy or rename gives it, your commit waits for theirs, and
theirs asks nothing.

If you delete an entry and then set it again, your commit publishes the entry as you
set it. It asks nothing about a colleague's change to another setting in that entry,
which stays pending for them.

The commit asks before it validates and before it saves, so after a refusal your
changes are where they were. It names the colleague and lists what a forced commit
would discard, with passwords masked:

```
Commit blocked by conflicts:
commit refused: alice has pending changes in interface dummy target, which you delete
    - interface dummy target mtu 1400
    + interface dummy target mtu 1500
    fix: commit now force applies your change and discards theirs, or discard interface dummy target drops your changes there
```

When a colleague renamed an entry and you changed something at the new name, the
new name is not committed yet. The answer says so: a forced commit publishes that
name with your listed settings only, and the old name stays.

When the pending changes of a colleague cannot be read, the commit is refused
and names the colleague. `commit now force` then applies your changes and leaves
that file as it is.
<!-- source: internal/component/cli/editor_commit_questions.go -- commitQuestions, refusedQuestions, meetingQuestion, withoutSameMove, moveWaits -->
<!-- source: internal/component/cli/editor_draft.go -- pendingChangesConflict, insertMeetsEntryMove -->
<!-- test: internal/component/cli/editor_insert_entry_question_test.go TestInsertEntryKeepsColleagueChange, TestInsertEntryOfColleaguesNewName -->
<!-- test: internal/component/cli/editor_commit_questions_test.go TestDeleteKeepsColleagueEditCommit, TestRenameKeepsColleagueLeafCommit, TestUnreadableColleagueCommit -->

The commit also asks when the entry you worked on is not what you saw:

- You delete an entry, a list or a container, and somebody committed a change in it
  since. The answer lists the difference.
- You set something in an entry, and somebody removed that entry from the
  configuration. Your commit would bring it back with your settings only.
- You set something in an entry that is only a colleague's pending change. Your
  commit would publish it without theirs.
- You have no setting left in such an entry, but your commit would still publish it,
  empty. This happens when you delete a setting in a colleague's pending entry and
  then copy that entry or move an entry of the same list. It also happens when you
  insert a member there and delete it again.
- You resumed a session, and one of the two sessions deletes or renames an entry in
  which the other set something.

For example, alice committed `mtu 1500` after you opened the editor, and you delete
the entry:

```
Commit blocked by conflicts:
commit refused: interface dummy target was changed by alice since you deleted it
    - interface dummy target mtu 1400
    + interface dummy target mtu 1500
    fix: commit now force deletes it anyway, or discard interface dummy target keeps it
```

When Ze no longer has the configuration you worked from, for example because the file
was replaced outside Ze, it says that it cannot tell what changed, and asks.
<!-- source: internal/component/cli/editor_commit_stale.go -- askDeletions, askMissingEntries -->
<!-- source: internal/component/cli/editor_commit_pending.go -- askPending -->
<!-- source: internal/component/cli/editor_commit_joined.go -- askJoined -->
<!-- test: internal/component/cli/editor_commit_stale_test.go TestDeletionComparedWithHistory, TestSettingInRemovedEntry, TestJoinedSettingAsks -->
<!-- test: internal/component/cli/editor_implied_creation_test.go TestImpliedCreationOfCopySource, TestImpliedCreationOfDeletedMember -->

Each other user's pending change that a forced commit overrides is removed from that
user's change file, and from the shared draft when they already ran `save`. With a
rename or a copy go the settings that user made at its new name. Nothing else of
theirs is touched, and the shared draft then shows what you committed there.
Their next commit does not bring the change back. Every
editor session of theirs, SSH or web, reports "Your change at <path> was
discarded by <you>'s forced commit" once: an SSH session on its status line at
its next check for changes by other sessions (every two seconds, a check that
waits while one of their own commands runs, or when they next connect), a web
session in the notification bar of each open page within a second, or when a
page next opens if none was open, and again at the next second for a page whose
event stream was too full to take it. From then on each session shows the
committed value in place of theirs, and `show | changes` there no longer lists
it. A notice does not expire with time: it stays on disk until each session of
theirs has shown it, so a web session with no page open is told when its page
opens. A session they open later is told only of discards no session of theirs
has reported yet. The log keeps their 64 newest discards. Validation errors
still block a forced commit. When the commit applies but the discard fails, for
example because a file could not be written, the answer says the commit applied
and adds a warning with the cause. It names each colleague whose changes were not
discarded, and says that their next command drops them. You do not have to do
anything. The same holds when Ze stops right after the commit: the changes you
overrode are pending for nobody, and the colleague's next command removes them and
reports "Your change at <path> was discarded by a forced commit or a confirmed
discard" once. A value they
typed since stays.
<!-- source: internal/component/cli/editor_commit_force.go -- CommitSessionForce, overriddenNotDiscarded, PendingDiscardNotice, AckDiscardNotice, startDiscardNotice, discardNoticeLinesMax -->
<!-- source: internal/component/cli/editor_overridden.go -- cleanupCommit, finishOverridden -->
<!-- source: internal/component/web/window_notices.go -- WindowNotices.push, pushDiscardNotice -->
<!-- source: internal/component/web/sse.go -- EventBroker.SendNotice -->
<!-- source: internal/component/cli/editor_commit.go -- reloadSessionView -->
<!-- source: internal/component/cli/model.go -- handleDraftPoll, draftPollInterval -->
<!-- source: internal/component/web/editor.go -- EditorManager.commitWithOrigin -->
<!-- source: internal/component/cli/model_commands_commit.go -- cmdCommitRequest -->

A STALE conflict on a leaf-list member names the change as you made it,
`deactivate <path> <member>`, `activate <path> <member>` or
`insert <path> <member> <position> [<reference>]`, and follows it with a
`fix:` line. When the commit no longer holds the member, the line names
`discard <path> <member>`, which drops your changes to that one member and
leaves your other edits pending, a rename of the entry above the list
included; adding the member back resolves it too. An insert refused for its
reference is reported once: its `discard` also drops a later deactivate or
activate of the member it inserted. The SSH editor, `commit confirmed`, the
web terminal, the web CLI bar and the web editor's Commit button all print the
`fix:` line, and `discard <path>` works on each of them: in the web terminal
and the CLI bar, `discard` alone or `discard all` drops every change, and a
path holding none of your pending changes is refused with the command that
lists them.

`discard <path> <member>` drops any change you made to that member, a `set` or a
`delete` of it included. When you gave the whole list a new value, that is one change
to the list: `discard <path>` drops it, and the path of one member is refused.
<!-- source: internal/component/cli/editor_take_out.go -- takeOutPath -->
<!-- test: internal/component/cli/model_commands_discard_test.go TestDiscardCommandOfOneMember, TestDiscardCommandOfWholeList -->

Every other conflict has a `fix:` line too, with the commands that end it:

| Conflict | Fix |
|----------|-----|
| STALE, on a setting | `commit now force applies your change, or discard <path> drops your changes there` |
| LIVE | `commit now force applies your change and discards theirs, or discard <path> drops your changes there` |
| a colleague's changes cannot be read | `commit now force applies your changes and discards none of theirs, or <user> runs discard all, which drops what cannot be read` |
| STALE, on a change that no longer fits: a rename or a copy whose source is gone or whose new name is taken, or an activation in a removed entry | `discard <path> drops your changes there`. Force does not pass it |
| an entry you moved, or the one you placed it beside, is not in the configuration | `discard <path> drops the insert and your other changes to <entry>`. Force does not pass it |
| an entry you moved has another place now | `commit now force applies your insert, or discard <path> keeps the committed order and drops your other changes to <entry>` |
| an entry you delete changed since | `commit now force deletes it anyway, or discard <path> keeps it` |
| an entry you set something in is not in the configuration | `commit now force publishes <entry> with that only, or discard <path> drops it` |
| the same, and you have no setting left in it | `commit now force publishes <entry> with no settings, or discard <entry> drops your changes there`, and your copies of the entry when there are any |

The `<path>` of a LIVE conflict is that of your own change. A LIVE conflict also
ends when the other user commits or discards the change. Your commit is then
judged against what is committed. A forced commit applies all of your changes or
none, so the `fix:` line of a change that no longer fits the committed
configuration, a rename or a leaf-list member for example, does not name force,
and neither does any other conflict of that commit. A session in an
artifact names the `ze request config artifact session` commands instead. Its
discard drops every change of the session.

You can copy an entry that a colleague made and has not committed. Your save tells
you that the source is not committed, and your commit is refused until theirs. Their
commit is not held up by your copy, unless they renamed or deleted their entry, or changed
something in your copy. After it, your copy holds what they committed.

When you changed something in that entry before you copied it, the copy holds both their
saved changes and yours. If you commit before them, Ze asks: `commit now force` publishes
the entry and the copy with your changes only, and discards theirs. When you set something
in the entry after you copied it, the saved draft shows that in the copy too until you
commit, and the commit publishes the copy without it.
<!-- source: internal/component/cli/editor_create_entry.go -- staysCopy -->
<!-- test: internal/component/cli/editor_copy_contested_test.go TestCopyOfContestedEntryKeepsItsContent, TestCopyOfContestedEntryBeforeTheColleague -->

A leaf you set or delete below an entry you renamed is judged against the
committed value at the old name, so a rename followed by an edit commits with no
conflict when nobody else committed.
<!-- source: internal/component/cli/editor_commit.go -- memberOpStaleConflict, memberOpFix, insertSummary, memberOpConflicts, structuralOpUnderDiscard, committedPathOf -->
<!-- source: internal/component/cli/conflicts_text.go -- ConflictsText, conflictFix, discardPathOf, unreadableFix, refusedStale -->
<!-- source: internal/component/config/cli/artifact_session.go -- artifactSessionConflicts -->
<!-- source: internal/component/web/cli_terminal.go -- executeTerminalDiscard, terminalCommitOutput -->
<!-- source: internal/component/web/editor.go -- EditorManager.DiscardPath -->
<!-- source: internal/component/web/handler_config_commit.go -- handleCommitPost -->
<!-- source: internal/component/config/change_file.go -- PendingChange.Summary -->
<!-- source: internal/component/config/confirm/confirm.go -- ErrPending -->

A rename, a copy, a `deactivate`, an `activate` and a change to one member of a list
can stop fitting the configuration, because somebody committed something else since.
`commit now force` is then refused too, with the same text about that change, and it
does not ask about anything else. Nothing is applied, and your changes stay pending.
For example, you set and deactivated a setting, and somebody removed the term around
it:

```
Commit blocked by conflicts:
commit refused: firewall table flags chain input term allow was removed from the configuration while you were editing
    + firewall table flags chain input term allow then counter true
    fix: discard firewall table flags chain input term allow then counter drops it
  STALE firewall table flags chain input term allow then counter: you=deactivate firewall table flags chain input term allow then counter, committed=path removed
    fix: discard firewall table flags chain input term allow then counter drops your changes there
```

Sometimes Ze cannot tell whether the entry was removed, because the configuration you
made the change over is not stored any more, for example after the file was replaced
outside Ze. The answer then says "Ze cannot tell whether somebody removed <entry>",
and the same `discard` ends it.
<!-- source: internal/component/cli/editor_commit_unfitting.go -- unfittingChanges, copyStaleConflict, toggleStaleConflict -->
<!-- source: internal/component/cli/editor_activation_baseline.go -- targetIsNew, textGone -->
<!-- test: internal/component/cli/editor_commit_unfitting_test.go TestUnfittingChangeNoticeAndRefusal, TestUnfittingChangesAreAllNamed, TestForcedCommitRefusesRenameThatDoesNotFit -->

`save` never asks, and it always saves. When the next commit would be refused over a
change that no longer fits, over an entry that was removed while you were editing, or
over an entry that is only a colleague's pending change, each `save` says so, also when
there is nothing new to save:

```
As things stand now, the next commit is refused:
  STALE interface dummy target: you=rename interface dummy target to interface dummy moved, committed=rename source missing
    fix: discard interface dummy target drops your changes there
```

The other questions wait for the commit. In an artifact, the same text is in the
`warnings` of `ze request config artifact session save`. The web editor shows
it after `save` in its terminal and after the save button.
<!-- source: internal/component/cli/editor_save_notice.go -- SaveNotice, refusedNext -->
<!-- source: internal/component/config/cli/artifact_session.go -- artifactSessionOperation -->
<!-- test: internal/component/cli/editor_commit_unfitting_test.go TestUnfittingChangeNoticeAndRefusal, TestSaveNoticeNamesColleaguesPendingEntry -->
<!-- test: internal/component/config/cli/artifact_session_notice_test.go TestArtifactSaveWarnsOfUnfittingChange -->
<!-- source: internal/component/web/cli_editor.go -- executeTerminalEditorCommand -->
<!-- test: internal/component/web/graphical_actions_test.go TestWebSaveTellsWhatTheNextCommitRefuses -->

A newly created list entry is a pending change even when it contains no leaf
values. `show | changes` lists it as `set <entry path>`. Loading a block such as
an empty dummy interface or an interface-only static next hop preserves that
entry through save and commit; it does not need a placeholder description or
another leaf. Discarding the creation removes the pending entry, including
after it was saved to the draft or subsequently deleted without saving, unless
another pending edit or the committed configuration still owns it. Newly
materialized list-entry ancestors are removed too when nothing still owns them;
existing ancestors are retained.
<!-- source: internal/component/cli/editor_draft.go -- writeThroughCreate -->
<!-- source: internal/component/cli/editor_take_out.go -- takeOut, settleDraft -->

You can delete a list entry, a container or a whole list and then set parts of
it again. The commit replaces the committed content with what you set after the
delete, however many times you save in between. Discarding the deleted path
brings the committed content back whole, saved or not, also below an entry that
you renamed. After the delete you can also rename or copy another entry to the
deleted name. The commit then puts that entry in place of the committed one.

What another login of your account typed there and did not save stays pending in
that login. When you save and Ze cannot show it on your screen, the answer says why:
your own changes are saved, and you save or discard the others in that login.
<!-- source: internal/component/cli/editor_save_notice.go -- SaveNotice -->
<!-- source: internal/component/cli/editor_saved_delete.go -- restoreOtherAssignments -->

Discarding a saved copy removes the new name and leaves the source as it is.
Discarding a saved rename of a committed entry removes the new name and brings
back the name the configuration holds. What you set at the new name goes with it.
A setting that another user saved at the old name stays, with its owner.

`rename a to b` and `rename b to c` with no save between them are one change, and
discarding `c` brings back `a`. With a save between them they are two changes.
Discarding `c` then brings back `b`, and discarding `a` or `b` brings back `a`.

When another user changed something in the entry that your rename or copy made, the
discard stops and asks, because their change would go with the entry. Nothing is
discarded yet:

```
discarding interface dummy moved takes away the entry interface dummy moved, in which alice changed settings, so nothing was discarded
these changes would be lost with it:
    - interface dummy moved mtu 1300
    + interface dummy moved mtu 1500
They are told when you confirm
fix: discard force interface dummy moved
```

Type the command on the last line to go on. Alice's change then goes too, and their
sessions show "Your change at interface dummy moved mtu was discarded by bob, who
discarded the rename or copy that made its entry". `discard all` and `discard session
<session-id>` ask in the same way, and `force` comes right after `discard` in each of
them. Passwords are masked in the list. A discard that takes nothing from anybody asks
nothing.

When the pending changes of a user cannot be read, the discard asks too, because
nobody can tell whether they are in that entry. Confirmed, it leaves that file as it
is. When the change of a user could not be removed, the answer says that yours were
discarded and adds a warning. The next command of that user drops the change and
says so. A user whose change file cannot be read has to type `discard all` first,
which drops all their changes.
<!-- source: internal/component/cli/editor_discard_question.go -- askDiscard, discardQuestion, takeDiscarded -->
<!-- test: internal/component/cli/editor_discard_question_test.go TestDiscardAsksForColleague, TestDiscardAsksForUnreadableColleague -->
<!-- source: internal/component/cli/editor_take_out.go -- takeOut, takeAlong -->
<!-- source: internal/component/config/change_file_merge.go -- CoalesceRenameOps -->

When the last saved change of all users is discarded or committed, the saved
draft is gone, and `show saved` answers `(no saved draft)`. An open SSH editor
follows the draft: when another session saves, or removes the draft, the view
changes at the next check, and the status line says "Draft updated by another
session". Your own unsaved changes stay on the screen.
<!-- source: internal/component/cli/editor_take_out.go -- settleDraft -->
<!-- source: internal/component/cli/editor_draft.go -- checkDraftChanged, showChangedDraft -->

An entry you created with `set` alone can be renamed or copied before you commit
it, saved or not. `show | changes` then lists its creation as one more change,
`set <entry path>`. That creation goes away when you discard what you set in the
entry, so no empty entry is committed. The one exception is a copy. After you
set `fresh` and copy it to `final`, discarding each leaf of `fresh` leaves
`fresh` in place, empty, because the copy reads it. Discard `fresh` itself to
drop it. If you saved the entry, renamed it and have not saved since, discarding
the new name brings back the old name with the leaves you saved. If you saved
after the rename, discarding the new name drops the entry.
If another commit adds an entry of the same name first, your rename or copy
takes that entry's content too, with your own leaves over it.
<!-- source: internal/component/cli/editor_implicit_create.go -- recordImplicitCreation, dropIdleSources, withoutCommittedSources -->

Saving an entry before renaming it does not leave a second, unowned copy at
the old name. Copying an entry retains this session's pending leaf edits,
including edits already saved to the draft, without copying another session's
ownership. Its member inactivity and child edits remain as they were at copy
time, even if the source is renamed or edited afterward. Renaming or copying
an ancestor also preserves the ordered effects of its pending child edits:
a child created and then deleted stays deleted.
An existing entry renamed more than once still checks its original committed
source, not an intermediate name. Saving between those renames continues from
the materialized entry without moving it back through its old name; another
session's new entry at that old name is preserved. String keys containing spaces
or `#` keep their boundaries through save, rename, copy, commit and discard,
including leaf-list member toggles below those keys.
<!-- source: internal/component/cli/editor_create_entry.go -- planCreations, rebaseCreatedMetadata -->
<!-- source: internal/component/cli/editor_draft_rebuild.go -- rebuildDraft, saveOperations -->
<!-- source: internal/component/config/meta.go -- SessionEntries -->
<!-- source: internal/component/config/change_file.go -- structural operation codecs -->

If a pending creation's ownership path cannot be parsed or resolved against
the schema, commit and discard report an error rather than treating it as
unowned. A forced commit does not bypass that uncertainty. After an edit has
already succeeded, an inconclusive overlap check is reported as
`conflict check failed`, separately from a known conflict; the edit stays
pending.
<!-- source: internal/component/cli/editor_draft.go -- overlapsBetween, detectConflicts -->
<!-- source: internal/component/cli/model_commands_edit.go -- appendConflictStatus -->

`commit now` reaches the same reload as `ze signal reload`. Which configuration
changes stop a session, and in what order, is in
[The order of a commit](../config-reload/index.md#the-order-of-a-commit).

The `|` after an editor command belongs to the editor's own filter language.
It is separate from the operational command operators published by
`ze help command '|' json`, so names such as `blame`, `compare`, and `history`
apply here without becoming operational pipe operators.
<!-- source: internal/component/cli/model_load.go -- dispatchWithPipe, ClassifyShowPipes -->
<!-- source: internal/component/cli/completer.go -- showPipeFilters, completePipeFilter -->

### Structural operations appear in the diff

`show | changes` and the default `show | compare` include the session's structural operations,
not only its leaf values. A deleted list entry, a deleted container, a deleted
list, a `rename`, an `insert` at a position, and a `deactivate` or `activate` are
recorded in the per-user change file rather than in the value tree. The tree
store exposes those change files to both display surfaces, so the reviewed diff
includes the operations that commit will apply.
<!-- source: internal/component/cli/editor.go -- listChangeFiles, readChangeFileContent -->
<!-- source: internal/component/config/change_file.go -- StructuralOp and its seven types -->

In an active editing session, bare `show | compare` prints path-qualified
pending changes, using the same masked renderer as the browser's graphical
review. A changed leaf has separate removed and added rows, each naming its
complete configuration path. Equal text in another entry cannot hide it.
The removed value comes from the current committed configuration; the review
does not change the candidate or the original metadata used to detect conflicts.
Renames, copies, creation and activation retain their recorded operation kinds.
At an editing context, review includes only operations overlapping that path.
When one of the session's pending changes is recorded at an address the schema
cannot read back, review refuses and names `discard all` as the fix: nothing
else removes such a record, and the discard removes the session's other
pending changes too, so run `show` first to note them. A review that cannot
read the committed configuration or the session's files names `show doctor`,
which checks the configuration store.
<!-- source: internal/component/cli/editor_pending_diff.go -- PendingReview, RenderPendingChanges, pendingReviewFailure, pendingRecordFailure -->

An explicit comparison target, an alternate `show` source or an explicit
`format tree` or `format config` pipe selects the tree comparison described
below. Without an active session, comparison also uses that tree view.
<!-- source: internal/component/cli/model_load.go -- cmdShowPipe, ClassifyShowPipes -->

`show` follows the working configuration's recorded list-entry order.
`show saved` and `show | compare saved` report `(no saved draft)` when nobody saved one.
A saved draft that cannot be read is refused with the command that clears it, as
`save` refuses it. Its text is never printed, because it can hold the secrets of
every user who saved. When one line is damaged, the refusal gives its number only.

The saved draft holds what every user saved and nobody committed yet. While it cannot
be read, every `save`, `commit`, `resume` and `discard` is refused with the fix
`discard saved all`. The daemon keeps running, so you do not stop it:

1. Type `discard saved all`. Nothing is removed yet. Ze gives the number of the
   damaged line, and the users that the draft still names. Others can be missing,
   because a line whose start is damaged names nobody. Tell these users. When Ze
   names an external plugin here, the draft can be a good one: start Ze with that
   plugin working, and look again before you go on.
2. Ze can also say that an earlier commit may already have been applied. It then
   cannot rule out that a commit stopped halfway, and will not ask about it again.
   Compare the configuration in use with what that commit should have changed.
3. Type `discard force saved all`. The saved draft is removed, for every user.

Saved settings are then gone: set them again. Changes that were not saved stay
pending, for every user. So do saved renames, copies and deletes of whole entries,
because Ze keeps those with the pending changes until they are committed. When the
entry of such a rename was only in the draft, a commit refuses the rename, and
`discard <path>` drops it. A user who has the editor open is told that their saved
settings are gone. The audit log records who removed the draft, and the users that it named.

If your own pending changes cannot be read either, the draft is removed all the
same, and a warning names `discard all`, which drops them. `discard saved all` is
refused while the draft can be read, and when there is none.
<!-- source: internal/component/cli/editor_discard_draft.go -- discardSaved, askSavedDiscard, showClearedDraft, TakeDiscardAudit -->
<!-- source: internal/component/config/draft_record.go -- DescribeUnreadDraft -->
<!-- source: internal/component/cli/model_commands_commit.go -- discardSavedDraft -->
<!-- test: internal/component/cli/editor_discard_draft_test.go TestDraftUnreadable, TestDraftUnreadableWithChangeFile, TestDiscardForms -->

A damaged file of your own pending changes is refused in the same way.
`discard all` clears it: the unsaved changes of every login of your account are
lost, and so are the changes that this login saved. What your other logins saved
stays pending. When the saved draft cannot be read either, `discard all` is refused
until the draft is cleared.
In the browser, use `/config/recover`.
<!-- source: internal/component/cli/editor_unread_text.go -- unreadText -->
<!-- source: internal/component/cli/editor_commit.go -- DiscardSessionPath -->

An unchanged scoped comparison produces empty output. Tree comparisons can show
a modified leaf's replacement value with a `*` marker. The line comparison used
for flat set commands keeps separate removed and added statements: matching
indentation alone cannot prove that two flat statements address the same item,
and must not hide a deleted setting when another setting changes.
<!-- source: internal/component/cli/model_commands_show.go -- Model.compareView, Model.savedSource -->
<!-- test: internal/component/cli/model_show_unreadable_test.go TestShowRefusesUnreadableDraft, TestShowAbsentDraft, TestShowDraftStoreFault, TestShowReadableDraftMasked -->
<!-- test: test/editor/session/show-saved-unreadable-draft.et -->
<!-- source: internal/component/cli/diff.go -- detectModifications, diffRunHasFlatStatements -->

Tree comparison omits unchanged entries, except for the context retained within
a reordered `ordered-by user` list. Reordering a plain list alone creates no
change marker. For a list declared `ordered-by user` in YANG, order is part of
the configuration: a moved entry is shown removed at its old position and added
at its new position. Surviving entries follow working order;
deleted entries appear after their original predecessor. Removed rows have no
working line number, so they do not shift validation highlighting onto another
entry. Bracket leaf-list rows keep their leaf name and indentation in every
change state, so a surviving bracket statement maps to its working line.
<!-- source: internal/component/cli/diff_tree.go -- diffList, diffBracketLeaf, renderDiffLines -->
<!-- source: internal/component/config/prune.go -- PruneUnchanged -->

An ordered leaf-list insertion may create its schema-validated parent. The
parent creation and insertion are recorded together, so saving, reopening and
committing preserve the dependency. A refused position or failed write leaves
the candidate unchanged.
<!-- source: internal/component/cli/editor_leaflist.go -- Editor.writeThroughMemberOp -->
<!-- source: internal/component/cli/editor_commands.go -- Editor.InsertLeafListValue -->

### Moving a list entry

`insert` also moves a list entry before or after another entry of the same list:

```
insert bgp peer mike before zulu
insert firewall table wan chain input term c after a
```

The entry keeps its content, and the other entries keep their order. An entry
of a list whose key has several leaves is named by its whole key, on both sides
of the position. `first` and `last` place leaf-list members only. An entry of a
list without a key, such as `update` under a peer, or of a list under one,
cannot be moved. A refusal names the word at fault, changes nothing, and ends
with a `fix:` line. Where that line holds a word in angle brackets, such as
`<name>` or `<before|after>`, replace it with a value.

After a move in an `ordered-by user` list, such as the terms of a firewall
chain, `show | compare` shows the change. In any other list the order has no
meaning: `show` prints the new order and `show | compare` stays empty.

The SSH editor, the web terminal and `ze config edit` on a stored
configuration edit in a session. There a move is one pending change: `save` keeps
it in the shared draft, `commit` writes the new order, and `discard` of the
entry's path drops it. When you made entries of that list in the session with
`set`, each is listed once more as a pending change, because the move needs them
in their order. Inside an entry, `insert before <entry>` moves the entry you are
in.

A commit is refused when the entry you moved, or the one you placed it beside, is
not in the configuration: another commit deleted or renamed it, or it is a
colleague's change that is not committed yet. `commit now force` does not pass
this, because the move has no place:

```
commit refused: insert bgp peer zulu before alpha cannot be applied: alpha is not in the configuration
    fix: discard bgp peer zulu drops the insert and your other changes to zulu; then insert it beside another entry
```

You can delete the entry you named after `before` or `after`: the entry you moved keeps
the place it has on your screen. When another commit deleted that entry too, the place
is not known any more. The commit is refused in the same way, unless the order comes
out as on your screen:

```
commit refused: insert bgp peer zulu before alpha cannot be applied: alpha is not in the configuration, and you deleted it after the insert, so its place is not known
    fix: discard bgp peer zulu drops the insert and your other changes to zulu; then insert it beside another entry
```

A commit also asks when another commit gave the entry you moved another place since
you typed the `insert`: another entry stands directly before it, or an entry went
from one side of it to the other. A place that differs for the entry you named after
`before` or `after` alone is not asked about, and neither is an entry that already
stands where your `insert` puts it.

```
commit refused: insert bgp peer zulu before alpha: zulu stood after mike and now stands after oscar
    fix: commit now force applies your insert, or discard bgp peer zulu keeps the committed order and drops your other changes to zulu
```

The discard of a moved entry also drops the copies you made of it. The `fix:` line then
names them: `drops your other changes to zulu, and also z2, which you made from it`.

A `save` succeeds in all these cases and prints the same text as a notice. The commit
alone asks in three more cases: the configuration you typed the `insert` against is not
stored any more, another commit created an entry of the name you made, and the entry
was a colleague's pending change when you moved it and is committed now.
<!-- source: internal/component/cli/editor_commit_moves.go -- moveConflict, askMoves, losesPlace, standsAsAsked, madeFrom, changedPlace -->
<!-- test: internal/component/cli/editor_insert_entry_question_test.go -- TestInsertEntryStaleConflict, TestInsertEntryMovedByAnother, TestInsertEntryReferenceDeletedByBoth, TestInsertEntryStandsAsAsked, TestInsertEntryDiscardNamesCopies -->
<!-- source: internal/component/cli/model_commands_insert.go -- Model.cmdInsertEntry -->
<!-- source: internal/component/cli/model_commands_insert_path.go -- Model.insertPathRefusal -->
<!-- source: internal/component/cli/editor_commands.go -- Editor.InsertListEntry -->
<!-- source: internal/component/config/tree.go -- Tree.InsertListEntry -->

### Secrets are masked on every display path

One predicate answers whether a leaf holds a secret, and every display path reads
it. A leaf the schema marks `ze:sensitive` or `ze:bcrypt` is masked in the tree
view, the annotated view, the search results, the blame view, `ze config show`,
`ze config dump`, and `ze config diff`. `ze config diff` masks the COMPUTED diff,
so a rotated credential still reports as changed and neither value is shown. The
text output and the JSON output agree.

What a command says back is masked too. `ze config set` writes
`set <path> /* SECRET-DATA */` rather than the password the operator typed, and
so do its `--dry-run` line, the `set` status line of the SSH CLI editor, the
resume offer a session opens on and the answer of `resume session`, and both
sides of a commit conflict. A refusal names the rule the value broke and not
the value. The path stays in the clear, so the operator still reads which leaf
was written.

To read the actual value of a `ze:sensitive` leaf, copy its `$9$` form from
the config file and run `ze secret decode '$9$...'`, or `ze secret decode -`
to keep the value out of the shell history. A `ze:bcrypt` leaf holds a one-way
hash, which no command can decode.
<!-- source: internal/component/config/mask.go -- LeafHoldsSecret, MaskSecrets, SecretKeys, DisplayValueAtPath, DisplayMessageAtPath -->
<!-- source: internal/component/config/infra/diff.go -- maskDiffSecrets -->
<!-- source: internal/component/config/cli/cmd_set.go -- cmdSetImpl -->

### Commands run one at a time, in order

The config commands of one session run serially, in the order the operator
entered them. Pasting a block of `set` lines followed by `commit now` over SSH lands
every `set` before the `commit` reads the draft. Nothing is dropped and no
command is refused for arriving while another is in flight. A command starts
only once the answer of the one before it is on screen, so answers appear in
the same order: `commit abort` typed straight after `commit confirmed` always
ends with the abort's answer. Leaving takes its turn the same way: `exit`,
`quit`, Ctrl-D and Escape on an empty prompt, typed or pasted behind a command
still in flight, are never refused for it. Once that command's answer is on
screen the editor does what it does with nothing in flight: it leaves, or
asks first when changes are pending (Escape always asks). The question, like
the one `stop` and `restart` ask, then holds the message line above the prompt
until you answer it, so the next key answers a question you can see. A command
typed after the exit still runs in its turn and its output still fills the
screen, but its status line or its error lands beneath the question: the key
that cancels the question (any key but `y`, and on a question to quit any key
but `y` and Escape) dismisses it and shows that line. While a command is in flight, the two-second
check for changes by other sessions waits: it neither re-reads the draft under
the running command nor looks at a confirmed-commit window, so a session's own
accept or abort is never reported as another session's. When the session ends with
commands still queued, because the SSH client went away or the operator left,
those commands are dropped unrun: a command that no operator will ever see the
answer of does not change the draft.
<!-- source: internal/component/cli/model_commands.go -- dispatchQueue -->
<!-- source: internal/component/cli/model_keys.go -- requestExit, decideExit, askQuestion, endQuestion -->
<!-- source: internal/component/cli/model_render.go -- feedbackLine -->
<!-- source: internal/component/cli/model.go -- handleDraftPoll -->

## Other Config Subcommands

| Command | Description |
|---------|-------------|
| `ze config validate <file>` | Validate configuration file |
| `ze config migrate <file>` | Rewrite a config in the set or hierarchical form |
| `ze config fmt <file>` | Normalize formatting (output to stdout) |
| `ze config dump <file>` | Dump parsed config as JSON tree |
| `ze config diff <a> <b>` | Compare two config files |
| `ze config diff <N> <file>` | Compare rollback revision N against current |
| `ze config set <file> <path> <value>` | Set a single value programmatically, in a stored config or a loose file |
| `ze config history <file>` | List available rollback revisions |
| `ze config rollback <N> <file>` | Restore revision N |
| `ze config archive <name>` | Ask the running daemon to archive its config to the named destination ([details](../config-archive/index.md)) |
| `ze config completion <file>` | Query YANG completion engine (debugging). With no daemon running, it first runs the program of each external plugin the file declares, to read the plugin's config schema, and refuses when a program gives none |
<!-- source: internal/component/config/cli/main.go -- subcommandHandlers, storageHandlers -->

Completion for caller-held configuration is also available through
`show config supplied completion`. Its generated controls take configuration
and editing input as separate file or paste inputs, with optional slash-separated
`context` and `ghost`. API callers put `configuration` and `input` strings in
one JSON object and pass its padded base64 as `content`. The same completion
engine answers both forms. The standalone `--input` adapter treats `+` as a
space; the supplied form preserves the literal editing input, including `+`.
<!-- source: internal/component/config/cli/cmd_completion.go -- completerForBytes -->
<!-- source: internal/component/config/cli/config_supplied_utilities.go -- suppliedCompletion -->

Every `<file>` above accepts `-` for **stdin**. The read-modify commands
`ze config set`, `ze config deactivate`, and `ze config activate` become
pipeline stages when given `-`: they read the config from stdin, apply the
change, and emit the modified config to **stdout** instead of writing back, so
they compose (`ze config show - | ze config set - bgp session asn local 65001`).
`ze config edit -`, `ze config rollback <N> -`, and `ze config history -` are
rejected with a clear error: an interactive editor needs a TTY, and rollback/history
need on-disk revision history that a piped config does not have.
<!-- source: internal/component/config/cli/editor_stdin.go -- openEditableConfig -->
<!-- source: internal/component/cli/editor.go -- NewEditorFromContent, SetStdoutSink -->

`validate`, `show`, and a diff between two explicit paths read those paths
without opening a store. Equal filenames in different folders remain separate
inputs. An offline `set`, `deactivate` or `activate` of a stored config (one
the folder's store holds, the rule shell rollback follows, see
[Rollback](#rollback)) edits the store's active version and publishes the
result as a new active version, the previous one kept as its rollback, as
import's replace and shell rollback do: `ze config cat` prints it and bare
`ze start` boots it. Note that `ze config cat` and `show config cat` print the
raw configuration text, including secrets in plain text; handle their output
accordingly. While Ze runs an earlier configuration after refusing the stored
text at startup, `ze config cat file/active/<name>` still shows the refused
text on trial. A file of the same name in the folder is left as it is.
Such an edit is refused, naming `ze start <config>`, while a daemon that
stopped during a confirmed commit left its window recorded, because that
daemon's next start would revert it. Any other name is a loose file: the
command writes it and records its previous content only when that folder
already holds a store. Without one it prints `no version recorded`; it does
not create a store. `ze config edit -f <file>` edits the file it names as a
loose file, and refuses a name the store holds as a stored config, naming
`ze config edit <name>` (see [Editing Modes](#editing-modes)). `history`,
numbered `diff`, and `rollback` require the
folder's history and name `ze init` when it is absent. An offline writer
refuses while the daemon owns that store. Import, stored rename and indexed
rollback instead send their operations to that store's owning daemon.
<!-- source: internal/component/config/cli/editor_stdin.go -- openEditableConfig, openOfflineConfig, publishStoredEdit, noticeUnrecordedVersion -->
<!-- source: internal/component/config/cli/cmd_diff.go -- compareDiffInputs -->
<!-- source: internal/component/config/cli/cmd_import.go -- cmdImportThroughDaemon -->
<!-- source: internal/component/config/cli/config_rename_daemon.go -- renameConfigThroughDaemon -->
<!-- source: internal/component/config/cli/config_rollback_daemon.go -- rollbackConfigThroughDaemon -->

An offline `ze config set` refuses an invalid value or a new list key before
it writes the file. It exits with code 2 and prints the
[value refusal](https://github.com/ze-software/ze/blob/main/docs/architecture/config/yang-config-design.md#value-refusals)
on stderr. The last line gives the corrected `set` command from the root,
including the words after a refused key. For example,
`ze config set router.conf ospf redistribute bogus nssa-propagate true`
ends with `fix: set ospf redistribute <connected|static|kernel|bgp|isis> nssa-propagate true`.
<!-- source: internal/component/config/cli/cmd_set.go -- cmdSetImpl -->

`ze config import --dir <folder> <file>...` selects a destination independently
of its input files. Without `--dir`, the destination follows `ze.config.dir`
and then the default config folder. `--name` supplies the destination name for
one input, including stdin. Duplicate basenames are refused before any input is
written. A destination name the store already holds is replaced only once
confirmed: on a terminal the command names the configs it would replace and asks,
and `y` or `yes` replaces them while any other answer writes nothing and exits
non-zero. Without a terminal, including when the input is stdin, it asks nothing
and refuses, naming `--yes`; `--yes` confirms in advance. A replaced config is
committed as a new active version and the previous one becomes its rollback, so
`ze config rollback` restores it. A config the store holds through its active
version alone, with no file key, counts as held. A name is a plain config name:
not `.`, `..`, a path or `-`.

While a running daemon owns the destination store, the import goes through that
daemon. The name checks and the confirmation run first, exactly as above, over
a reader of the store. Every input is then read and encoded before anything is
sent, so an unreadable input, or one over 195,840 bytes (the most one command
carries), stops the import with nothing sent; a larger config is restored from
a backup on the daemon's host with `request data restore path <file> config`.
Each input then goes to the daemon as
`update data config name <name> content <base64>`, which stages the daemon's
own config and reloads, or commits another name as a new version, and the
command prints the same `imported` or `replaced` lines and file count. The
first refusal ends the import with the daemon's reason and fix, leaving the
inputs before it imported. When no daemon answers, the command keeps the
store's refusal, says why the daemon did not answer and names the fix. It
reaches the daemon as `ze data import` does: the address and login of that
store, with no password prompt. `--dir` naming a store no daemon owns stays
offline.

Offline, an import into a config whose confirmed commit was left open by a
daemon that then stopped is refused, as `ze config rollback` is: that daemon's
next start reverts the commit, which would undo the import. The refusal names
`ze start <config>`.
<!-- source: internal/component/config/cli/cmd_import.go -- cmdImportWithStorage, cmdImportThroughDaemon, cmdImportNames, storeHoldsConfig, cmdImportConfirm -->
<!-- source: internal/component/config/storage/daemonroute/daemonroute.go -- ConfigLine, Send, OverSSH, UnansweredRefusal -->
<!-- source: internal/component/config/confirm/store.go -- WriteOutsideRecorded -->
<!-- source: internal/component/config/storage/config_name.go -- PlainConfigName -->
<!-- source: internal/component/config/storage/restore.go -- RestoreConfig -->

## Editing Modes

The selected source determines the editor's mode.
<!-- source: internal/component/config/cli/cmd_edit.go -- cmdEditWithStorage, runEditor, runStoredEditor -->

**File mode** (`ze config edit -f <file>`): the editor reads and writes the
explicit loose file. It keeps its `.edit` recovery file alongside it, and
records rollback versions in an existing store in the file's folder. A name
that store holds as a stored config (the rule shell rollback follows, see
[Rollback](#rollback)) is not a loose file, whether or not a file of that
name sits in the folder: `-f` refuses it before the editor opens and names
`ze config edit <name>`, which edits the stored config through the daemon.
Saving such a file would add it to the stored config's history while the
config `ze start` boots stays unchanged.
<!-- source: internal/component/config/cli/editor_stdin.go -- refuseFileModeStoredConfig -->

`commit confirmed` restores from that history, so in a folder with no store it
refuses before writing anything and names `ze init`. A file changed externally
since it was opened causes commit to fail rather than overwrite the edit.
`-f` cannot be combined with `--web` or `--insecure-web`; use session mode
without `-f` to serve the web editor from the owning daemon.

A file can hold a line this build of Ze does not know, such as a setting of
another release. The editor opens the file all the same, and no commit drops
the line until you accept it:

| File format | At the opening | `commit now`, `commit confirmed <seconds>` | With `force` |
|-------------|----------------|--------------------------------------------|--------------|
| Set (`set ...` lines) | A notice gives the number and text of each unknown line, with secrets masked. The configuration view leaves them out | Refused, naming the lines | The file is written without the lines, and the status line gives their numbers |
| Hierarchical (blocks) | The text of the file is shown as it is, with a validation error for the line | Refused | Refused |

To keep what the line was for, correct it in the file and open the file again.
Replacing the whole configuration with `load` in its `replace` form removes the
unknown lines too, and needs no `force`. `save` never writes the file itself, so
it drops nothing. `ze config edit -` follows the same rules. `update bgp config`
has no `force`: it refuses to write a stored configuration that holds such a
line.
<!-- source: internal/component/cli/editor_unknown_lines.go -- unknownLinesRefusal, showUnknownLines, validateCommit -->
<!-- source: internal/component/cli/editor_commands.go -- commitContent -->

**Session mode** (`ze config edit`, SSH, web, or the attached console): the
owning daemon gives each session an identity (`user@origin%timestamp`) and a
per-user change file. Commit applies the session's changes with conflict
detection. The same store holds draft recovery and history for every surface.
Each `set` and `delete` records the value it replaces, which commit's conflict
detection compares against. That is the value in the committed configuration as
your session last read it, not one that somebody committed since, so the commit
asks about the newer value (STALE). When the committed configuration no longer
reads or parses, the edit is refused and the change file is left as it was: it is
never treated as an empty configuration.

A line this build does not know can also come into the committed configuration while
your session has changes. You can still view and discard them. A commit is refused, also
with `force`, and so are a `save` of something new and a `set`. Your changes stay
pending. A session reads the version in the store of the daemon, so the corrected text
has to be imported there. The answer gives the commands:

```
This configuration has 1 line(s) that this build of Ze does not know:
  line 5: set bgp peer peer1 no-such-setting red (<what is wrong with it>)
The editor cannot keep a line it cannot read, so a commit would write the configuration without it.
fix: in a shell on the router, run `ZE_CONFIG_DIR=/etc/ze ze config cat router.conf > fixed.conf`, correct or delete each line in fixed.conf, run `ZE_CONFIG_DIR=/etc/ze ze config import --name router.conf fixed.conf`, then try again here. Delete fixed.conf after that, because it holds the passwords
```

In a backup and in an artifact, the last line gives the commands for that file. An API
session gets the same text when it commits.
<!-- source: internal/component/cli/editor_unknown_lines.go -- sessionLinesRefusal, howToCorrect, SetLineCorrection -->
<!-- test: internal/component/cli/editor_take_out_test.go TestSessionRefusesUnknownCommittedLine, TestObsoleteFieldStillDiscards -->
<!-- test: internal/component/web/discard_question_test.go TestWebOverUnknownCommittedLine -->
<!-- source: internal/component/cli/editor_draft.go -- readCommittedTreeFrom, writeThroughSet, writeThroughDelete -->
<!-- source: internal/component/cli/editor_change_base.go -- openedValue -->
<!-- test: internal/component/cli/editor_contested_typing_test.go TestContestedLeafCommittedBeforeTyping, TestContestedLeafTypedAgain -->

The committed configuration is written as `set` lines, and each leaf a session
committed carries the user and time of its last commit. A later commit of the
same leaf, a committed `rollback` included, replaces that line: the file holds
the leaf's current value once and never the value it replaced. Earlier values
are in the history `show | history` lists.
<!-- source: internal/component/cli/editor_commit.go -- buildCommitMeta -->

The session CLI retains its shared saved-draft view, including other sessions'
saved values and annotations. Commit still publishes only the committing
session's changes. The browser instead keeps its candidate view isolated.
<!-- source: internal/component/cli/editor.go -- NewEditorWithStorage, NewIsolatedEditorWithStorage -->
<!-- source: internal/component/cli/editor_view.go -- workingViewMetadata -->

A session that was lost, such as an SSH connection that dropped, leaves its
pending changes behind under its own session id. A later session cannot commit
them until it resumes them. When you open an SSH session, `ze config edit` or
the attached console, and an earlier session of your account over the same
access holds pending changes, the editor opens on an offer: each such session
with its id and its changes, secrets masked, and the commands that take them
over (`resume session <session-id>`, or `resume session all`) or drop them
(`discard session <session-id>`). Typing anything else declines: the changes
stay pending, `show sessions` and `show | changes all` keep counting them, and
the next session you open is offered them again.

The editor cannot tell a lost session from one you still have open in another
terminal: the daemon learns that a connection dropped only when SSH notices,
which can be long after you reconnected. The offer therefore lists every other
session of your account over the same access, and you decide. Resuming the
changes of a session that is still open moves them to the resuming session,
and the other session no longer commits them. A user whose profile does not
allow `config set` is not offered to resume them.
<!-- source: internal/component/cli/model_commands_resume.go -- OfferResume, cmdResumeSession -->
<!-- source: internal/component/cli/editor_resume_earlier.go -- ResumableSessions -->
<!-- source: cmd/ze/hub/session_factory.go -- buildSessionModelFactory -->
<!-- source: internal/component/cli/client/main.go -- newAttachedModel -->

The browser automatically resumes pending changes from your earlier web
sessions. It keeps your SSH intent separate. Saving publishes your assignments
into the shared draft while retaining your own live candidate; it does not
import another session's draft values into your view or the candidate text
used for validation. Values that a later web session replaced are named in the
notification bar.

When the saved draft cannot be read, the browser still opens. It shows the
committed configuration with the changes you did not save, and records your
edits. The notification bar says so and gives the command that clears the
draft. Save, commit, resume and discard are refused until then. Once the draft is
readable or cleared, the browser resumes your changes by itself. Until the draft
changes, your view does not follow what others commit.
<!-- source: internal/component/web/window_notices.go -- draftNotice -->
<!-- source: internal/component/web/editor.go -- resumeAgain -->
<!-- source: internal/component/cli/editor_resume.go -- ResumeSession -->
<!-- source: internal/component/cli/editor_draft.go -- SaveDraft -->

After a commit applies, a warning can still follow. The configuration is in use, so
do not make the changes again:

- **"commit applied, but its session cleanup failed"**: the next command that
  changes something finishes the cleanup. Type `save` to do it now.
- **"the commit is stored as the configuration, but an error followed"**: the
  warning gives the error. Run `show doctor`.
<!-- source: internal/component/cli/editor_session_cleanup.go -- sessionCleanupWarning -->
<!-- source: internal/component/cli/editor_publishing_note.go -- resolveFailedCommit -->

Ze notes in the saved draft that a commit is about to be published. When a commit
stops halfway, the note keeps the changes from being applied twice:

| Ze says | It means | Type |
|---------|----------|------|
| "your commit is still being applied" | the daemon has not answered yet. If `ze` stopped, this ends when it starts again | wait, then the same command |
| "an earlier commit of yours did not finish" | Ze cannot tell whether the commit was applied. The daemon stopped before it answered, or the configuration was replaced since, by a rollback for example | `commit now force` or `discard all` |

In the second case `commit now` lists the changes. Compare them with the
configuration in use, because they may already be there:

- `commit now force` applies all of them to the configuration as it is now. If they
  were applied before, this does it once more: a swap of two names is then undone.
- `discard all` drops them and leaves the configuration as it is.
- `discard <path>` drops one change. Do this when a forced commit says that a change
  does not fit the configuration. After the last one, Ze stops asking.

Until you choose, new edits are not recorded. `save` works and repeats the notice.
You also see the notice when you open the editor, and in the notification bar of the
browser. When the commit was made in an earlier session, first take its changes over
with the `resume session` command that the notice gives.
<!-- source: internal/component/cli/editor_settle.go -- settleForEdit, refuseUnfinished, refuseWhileCommitRuns, UnfinishedCommitNotice -->
<!-- source: internal/component/web/window_notices.go -- draftNotice -->

**Backup mode** (`ze config edit --backup <artifact> [config-name]`): the
editor opens a config inside a backup artifact (a `.zefs` file that `ze data
backup` or `request data backup` wrote) with no daemon. No SSH credentials are
read, no daemon is probed or started, and `run` commands have nothing to reach.
The session behaves as a daemon session does: it has an identity, a draft and
history, all inside the artifact. A commit publishes into the artifact: a new
version, the active and rollback pointers, and `file/active/<name>`. The
status line ends in "and published". `ze data restore <artifact> config` then
applies the edited config to a device.

The editor holds the artifact's `<artifact>.lock` sidecar for the whole
session, so a second `--backup` editor, and any other `--backup` command, on
the same file is refused with an error that names it. A lock on the artifact
itself would not do: each commit rewrites the artifact through a rename,
which installs a new file. Writes pad each changed slot by 10%, so a later
edit of about the same size stays in place; `ze data backup` writes
exact-fit artifacts because nothing edits them. `--backup` cannot be combined
with `-f`, `--web` or `--insecure-web`, and the refusal names both flags.
Without a config name the editor uses the artifact's `<instance>.conf` and
otherwise asks which `.conf` config to edit. Discovery includes active pointers,
so opening an existing pointer-only default does not create a replacement
mirror. The same discovery is used before attaching to a daemon editor.
<!-- source: internal/component/config/cli/cmd_edit.go -- cmdEditBackup, cmdEditWithStorage, doSelectConfig -->

For browser editing, open the separate
[offline backup workspace](../web-interface/index.md#offline-backup-workspace).
Upload a `.zefs` artifact there, edit its selected configuration, and download
the updated artifact. This workspace changes the uploaded copy independently
of the live configuration. The CLI flag restrictions above still apply.
The same private artifact commands are available through native command forms.
Use `request config artifact import artifact <id> name <name> transfer <token>`
to import complete source bytes under a new or existing configuration basename.
Import retains raw input, including input that is not yet valid configuration;
use the editor's validation and replacement operations when validation is needed.
To apply a selected configuration and its required saved filter inputs, use
`request config artifact restore config artifact <id> name <source-name>`.
Omitting `name` uses ordinary restore selection and refuses an ambiguous source.
An optional `client <client-name>` selects a managed client this hub serves.
The hub accepts that target only when the configuration requires no saved
filter inputs.
<!-- source: internal/component/config/cli/artifact_import.go -- artifactImport -->
<!-- source: internal/component/config/cli/artifact_restore.go -- artifactRestoreConfig -->
The same page's **Check or repair a data file** form opens damaged or arbitrary
binary input for native integrity checks and a separate salvage download;
it does not require the source to pass the editor's normal backup admission.
<!-- source: internal/component/web/backup_source.go -- uploadSource, source -->
The picker lists committed configurations. Saved drafts and per-account pending
changes stay in the artifact, and opening a configuration starts from its
committed content. The downloaded artifact preserves those saved sessions.
<!-- source: internal/component/web/backup_workspace.go -- HandleBackupWorkspace -->
<!-- source: internal/component/web/register_backup_workspace.go -- init -->

When the editor takes the config name from the store, it reads the store's
instance name. If that key exists but cannot be read (a CRC mismatch, an I/O
error), `ze config edit` exits with an error that names `ze doctor` and
`ze init`, rather than opening `ze.conf`. With no store at all in the config's
folder, `ze config edit` exits with `no configuration store` and names
`ze init`, before it looks for a daemon or starts one; `ze config edit -f`
needs no store and, given no file, edits `ze.conf`.
<!-- source: internal/component/config/cli/cmd_edit.go -- cmdEditWithStorage -->
<!-- source: internal/core/resolve/resolve.go -- DefaultConfig -->
<!-- source: internal/component/config/cli/backup_flag.go -- openBackup, publishInBackup -->
<!-- source: internal/component/cli/editor.go -- NewOfflineSessionEditor, SetOfflinePromotion -->

`ze config show`, `diff`, `set` and `list` take the same `--backup <artifact>`
flag and work on the configs inside it: `show` and `diff` read under a shared
lock, `set` publishes the way an editor commit does, and `list` names only
the artifact's configs. `set --backup` refuses `--reload`, because an artifact
has no daemon. Local backup changes and daemon-owned artifact changes share
`PublishArtifactConfig`; publishing committed content preserves a separate
pending candidate, its identity and saved draft bytes.

Backup show, diff and editing read the active version, so a missing or stale
`file/active` mirror cannot select a different configuration. A broken active
pointer refuses the operation instead of opening that mirror. Explicit saved
sessions use the same committed version when they resume and commit; saved
drafts and other accounts' changes stay separate.
<!-- source: internal/component/config/cli/cmd_show.go -- openBackupShowEditor -->
<!-- source: internal/component/config/cli/cmd_diff.go -- readDiffSource -->
<!-- source: internal/component/cli/editor.go -- NewEditorWithStorage -->
<!-- source: internal/component/cli/editor_resume.go -- resume -->
<!-- source: internal/component/cli/editor_commit.go -- commitSessionCandidate -->

A stored editor's direct `Save` needs its owning publication callback when the
configuration has an active version. Without that owner, it refuses before
creating history or writing the mirror, and keeps the edit unsaved. Daemon
sessions and backup sessions already supply their respective publication paths;
explicit loose-file saves keep their filesystem behavior.
<!-- source: internal/component/cli/editor_commands.go -- Save -->
<!-- source: internal/component/cli/editor_file.go -- checkSaveAuthority -->
<!-- source: internal/component/cli/editor.go -- SetCommitWriter -->

When the daemon was started with an explicit file, every start reads that
file, and daemon commits update it together with stored history. An external
edit must be reconciled before a competing daemon commit can succeed. Bare
`ze start` takes its active configuration from the store.
<!-- source: internal/component/cli/editor.go -- NewLooseFileEditor, NewEditorWithStorage -->
<!-- source: internal/component/cli/editor_commands.go -- Save -->

In a session editor, `commit confirmed <seconds>` runs through the daemon's
confirmed-commit window (see [Commit Confirmed](#commit-confirmed)). A session
editor of a configuration the daemon does not run has no such window, and
validates its candidate first, showing any blocking issues with the same
status header and viewport corrections as `commit now`. A valid candidate is
refused with "commit confirmed needs a daemon that runs this configuration
from its store"; `commit now` still works there. The web editor of
`ze start --web-only` has no daemon and answers the same way.
<!-- source: internal/component/cli/commit_window.go -- errCommitConfirmedNeedsDaemon, WindowCommit.Run -->
<!-- source: internal/component/cli/model_commands_commit.go -- cmdCommitRequest, commitValidationRefusal -->

For a list keyed by an address, `deactivate` and `activate` select the same
entry whether you type a bare host or its full host prefix. For a positional
entry such as `capability nexthop`, toggle the parent container instead.
<!-- source: internal/component/config/yang_schema.go -- SupportsEntryActivation -->
<!-- source: internal/component/cli/editor_activation.go -- applyNodeActivation -->

`insert` of a leaf-list member is supported in session mode: `InsertLeafListValue`
routes through `writeThroughMemberOp`, and so do `deactivate` and `activate` when they name a
leaf-list member rather than a leaf or a path. A deactivated member stays in
its leaf-list, bracket ones such as `address [ ... ]` included: the file writes
the whole list and then one `inactive: address <member>` statement for it
(`nop <path> <member>` in `set` form, as for any leaf-list), so a save, a
commit and a reload all keep it deactivated. You can deactivate a member your
session has just added: `commit now` applies that deactivation after the `set`
that adds the member. Setting a bracket leaf-list whole keeps every
deactivated member deactivated: one the new list names stays deactivated in
its new place, and one the new list does not name is kept, still deactivated,
after the members the list names.
`delete address <member>`
removes that one member, deactivated or not, and leaves the rest of the list,
and an earlier `deactivate` or `insert` of it goes with it, so adding,
deactivating and then deleting a member commits as if it was never added.
Setting the list whole replaces your session's earlier member changes to it:
a member you deleted and then list again stays in the list, and an `insert`
position gives way to the order the new list states. When another commit has
removed a member you deactivate, or the member an `insert` is placed against,
`commit` reports a conflict on that path rather than failing. A reference
member your own session adds, by a `set` or by an earlier `insert`, is no
conflict, and neither is a deactivated reference, which holds its place in the
list.
<!-- source: internal/component/cli/editor_leaflist.go -- writeThroughDeleteMember, replaceSessionMembers, dropSessionMemberOps -->
<!-- source: internal/component/cli/editor_commit.go -- appendStructuralOpConflict, memberOpConflicts, memberOpStaleConflict -->
<!-- source: internal/component/cli/editor_commands.go -- InsertLeafListValue, DeactivateLeafListValue, ActivateLeafListValue, storeLeaf, DeleteByPath -->
<!-- source: internal/component/cli/editor_draft.go -- applyStructuralOpsAroundEntries, memberOpWaitsForEntries -->
<!-- source: internal/component/config/serialize.go -- serializeBracketLeafList -->
<!-- source: internal/component/config/tree.go -- SetLeafListMembers -->
<!-- source: internal/component/cli/editor_leaflist.go -- writeThroughMemberOp -->

`copy`, and `deactivate` or `activate` on a leaf or a path, are supported in
session mode too. Each records one structural op in your change file
(`copy-entry`, `deactivate-leaf`, `activate-leaf`, `deactivate-path`,
`activate-path`), shows as one change in `show | changes`, and is applied by
`commit now` before your leaf edits. `copy` and `rename` never overwrite: a
destination that is another existing entry is refused, so delete it first, and
a destination equal to the entry's own key is refused with "new key must differ
from current key".
<!-- source: internal/component/cli/editor_draft.go -- writeThroughCopy, writeThroughToggle, writeThroughStructuralOp, applyToggleOp -->

`load` works in session mode and in file mode through one path. The input,
from a file or pasted after `load terminal ...` and ended with Ctrl-D, is
parsed against the schema first: at the root it may be hierarchical or `set`
lines, and a `relative` load takes a hierarchical body checked against the
children of your current context, so a key that node does not hold is refused
by name. A `merge` then applies each leaf, leaf-list member, list entry and
inactive marker the input carries that the configuration does not already hold,
and a leaf both name takes the loaded value while every leaf the input omits is
kept; a `replace` also deletes what the node holds and the input omits, scoped to the
context for a `relative` load. A bracket leaf-list such as
`address [ 192.0.2.1/24 ]` or `virtual-address [ 203.0.113.1 ]` is written as
one value, the way a typed `set` writes it: a `merge` adds the loaded members
the configuration lacks to the ones it holds, and a member you deactivated
stays deactivated, while a `replace`, and an ordered sequence whose repeats
matter, take the loaded members as they are; a `replace` takes their inactive
markers too. In session mode each applied difference is one
tracked change, the same entry a typed `set` or `delete` records, so a leaf
equal to its current value records nothing and `show | changes` lists exactly
what the load changed.

A replacement of a plain leaf-list also takes the input's member order, and a
schema-declared ordered sequence retains repeated values. A multi-word leaf
loads as one statement with each quoted word's boundary intact. Freeform blocks
load their parsed entry names and values through the same per-user transaction.
The browser's graphical collection forms use this replacement path, so a saved
row order and the committed order agree.

An empty address restriction such as `allow-from [ ]` fails validation.
Deleting its last member leaves the same empty list. Set the list to
`none` to admit nobody, or delete the whole leaf to remove the restriction.
If you delete a whole list and add members before committing, only the
new members remain. A group's own `cidr` list may be empty.

For a list of named entries, a `merge` keeps existing entries in their current
positions and appends new entries in the order the input names them. A `replace`
removes the entries the input omits. In an `ordered-by user` list, such as the terms
of a firewall chain, it also gives the entries the order of the input. In a session it
records an `insert` for each entry that has to move, and none for the others. In any
other list the order has no meaning, and a `replace` leaves it as a `merge` does.
<!-- source: internal/component/cli/editor_load.go -- loadTree, loadOrder -->
<!-- test: internal/component/cli/editor_rollback_session_test.go -- TestSessionRollbackRestoresListOrder, TestSessionRollbackLeavesOrderWithoutMeaning -->

An entry of a list whose key has several leaves, such as a BFD session, is loaded under
its whole key. A key leaf spelled at its default value names the same entry as one that
is left out, so the load records no change for it.
<!-- source: internal/component/cli/editor_load.go -- inAddress -->
<!-- test: internal/component/cli/editor_load_test.go -- TestSessionLoadMultiLeafKeyEntry -->

Entries created by typed `set` commands keep their creation order through draft
save, commit and reload too. Session replay takes that order from the candidate
tree, not from metadata map iteration or the session's timestamp.
<!-- source: internal/component/config/meta.go -- SessionEntriesOrdered -->

A load is all or nothing. A parse error, a refused entry, or a failed write of
the change file leaves the candidate exactly as it was, and the error says
`load refused, candidate unchanged`. In session mode the load holds the change
file's lock for its whole run, reads the change file and the committed
configuration once, applies every difference in memory, and writes the change
file once, at the end, so its cost grows with the size of the input rather than
with its square.
<!-- source: internal/component/cli/model_load.go -- cmdLoadNew, applyLoad -->
<!-- source: internal/component/cli/editor_load.go -- ParseLoad, LoadMerge, LoadReplace, load, loadStage, loadWholeLeafList -->
<!-- source: internal/component/cli/editor_draft.go -- openChangeFile, writeChangeFile, readCommittedTree -->
<!-- source: internal/component/config/parser.go -- ParseAt -->

File mode (`ze config edit -f`) edits a loose file the store does not hold;
a configuration the store holds is edited in session mode
(`ze config edit <name>`), and `-f` refuses it.

| Feature | File mode | Session mode | Backup mode |
|---------|-----------|--------------|-------------|
| Commit | Writes explicit file | Applies tracked changes in the owning daemon | Publishes a version and its pointers into the artifact |
| Multi-user | Offline writer only | Per-user change files | One editor; the artifact lock refuses a second |
| Conflict detection | External file changes | Live and stale changes | Live and stale changes |
| Blame / authorship | No | Yes | Yes |
| Crash recovery | `.edit` file | Change files and draft | Change files and draft, inside the artifact |
| Draft / discard path | No | Yes | Yes |

## YANG Completion

Tab completion is driven by registered YANG schemas. The editor suggests:
- Valid config keys at the current level
- Enum values for leaf nodes
- Address family names from registered plugins
- The keys of a list whose key is an enumeration, including the ones the config
  does not hold yet, each with the help text the schema declares
- For a list whose key names several leaves (`bfd single-hop-session`, keyed
  `peer network-instance interface`), the first value of each configured entry, once, so
  one peer on two links is offered once; the key leaf names follow it
- Well-known values a plugin offers for one of its own leaves, such as the
  transit-free ASNs on `policy reject-asn ... via`
- For a leaf that names another configured entry, the entries it may name at
  that position: Tab on traffic-control `default-class` offers the classes of
  that qdisc, and Tab on a filter chain's `filters [ ` offers the policy
  filters that chain's protocol accepts. The other references completed this
  way: a bfd session, BGP peer or static next-hop bfd profile; an OSPF or IS-IS
  key-chain; a user's or tacacs-profile's authorization profile; an IPsec
  peer's or remote-access gateway's `ike-group` and `esp-group`; a firewall
  term's `jump` and `goto` chain; a geodns source's `host-set`; a policy match
  instance's `prefix-list`; and every PKI certificate or CA name a web, looking
  glass, plugin, IPsec, RPKI, geodns or AS112 block carries. Completion and commit run the same
  check over the active configuration, so commit accepts every value offered:
  an entry that is deactivated is not offered, and one written beside a
  deactivated entry under the same name is offered under that name. The block
  you are typing in counts as active, so Tab inside a deactivated block offers
  what its references name once you activate it: `../slot/id` offers the
  block's own active slots, never another block's or a deactivated one. With
  none configured, Tab shows the type hint
- Inside a leaf-list's brackets, the next value: `set filters [ P ` completes
  a second filter
<!-- source: internal/component/cli/completer.go -- valueCompletions, referenceCompletions, data, activateLeafBlocks, yieldRepeats, validateCompletions, listKeyCompletions, completeSetPath -->
<!-- source: internal/component/config/yang/reference_instances.go -- ReferenceInstances -->
<!-- source: internal/component/policy/reference_source.go -- filterReference -->

List keys and every other value read from the config come from your own
candidate configuration, uncommitted edits included. In the web CLI each user
completes from their own session, so another user's uncommitted entries never
appear in your suggestions.
<!-- source: internal/component/cli/completer.go -- Complete -->
<!-- source: internal/component/web/cli.go -- completeCLIInput -->

**A suggestion is never a constraint.** A leaf that offers well-known values
still accepts every value its YANG type admits, so an ASN outside the offered
set is entered and committed with no warning.

A menu row is the config key alone. The second message line above the prompt
shows the summary of the selected key, which the YANG `ze:help` statement
declares. Tab on the value of an enumeration key does the same for each value:
the message line shows the `ze:help` that value declares, and a value that
declares none shows an empty line rather than a placeholder.
<!-- source: internal/component/cli/model_render.go -- renderDropdownBox, warningText -->
<!-- source: internal/component/cli/completer.go -- valueCompletions -->

Press `?` on a highlighted key to read its long explanation, in a box above the
prompt. That text is the `description` statement the schema declares, and it
is often a paragraph. The message line holds one row, so the box is the only place
the paragraph fits. A key that declares no `description` says so on the message
line, and its summary is not repeated in the box.
<!-- source: internal/component/cli/model_keys.go -- revealCandidateExplanation, revealDeclared -->

Tab on a complete config path reveals nothing more to read: `?` is the key that
opens the explanation of a config key. Operational command help is reachable
from configuration mode behind `run `, and the keys are in the
[CLI guide](../cli/index.md#keys-that-reveal-help).
<!-- source: internal/component/cli/model.go -- commandCompleterInput -->

## Commit Confirmed

`commit confirmed <seconds>` writes the configuration and notifies the daemon, but starts a countdown timer. If `commit accept` is not issued before the timer expires, the configuration automatically reverts to the previous version. This prevents lockouts when making changes remotely -- if a bad config breaks connectivity, the auto-revert restores access.
<!-- source: internal/component/cli/model_load.go -- cmdCommitConfirmed, handleConfirmCountdown, rollbackConfirmed -->

| Step | What happens |
|------|-------------|
| `commit confirmed 60` | Config saved, daemon notified, then, once the commit has applied, a 60-second timer starts |
| Verify the change works | BGP sessions come up, routes propagate, etc. |
| `commit accept` | Timer stops, config is permanent |
| *or* `commit abort` | Config reverts immediately |
| *or* timer expires | Config reverts automatically |

The seconds parameter accepts values from 1 to 3600 (one hour).

PPPoE does not stop a revert when the `commit confirmed` itself brought it up: if
it cannot start on the restored configuration, it goes down again, as it was
before the commit, and `ze doctor` reports it. A running service can refuse the
revert when it can no longer serve the earlier configuration, for example a PPPoE
that ran before the commit and whose access interface has since gone. Ze then
keeps the unconfirmed configuration, tries the revert up to eight times in all,
and refuses the commits of other users. Correct what the refusal names and run
`commit abort`, or restart Ze, which reverts the commit before it reads the
configuration.
<!-- source: internal/component/engine/engine.go -- BeginTrialReload, ReloadAttempt.Apply -->
<!-- source: internal/component/config/confirm/confirm.go -- defaultRevertRetry, deadlineRevert -->

An interface or an address can be on the router before a commit names it, for
example the management address that the installer gave the management card. When the
configuration reverts, Ze leaves that interface and that address in place, so your
connection stays. Ze removes what the unconfirmed commits added, and gives back the
addresses and the routes of the system that they removed. This is also so when Ze
restarts before `commit accept`. An interface that the commits made can then stay.

An address or a route that you remove yourself in the window does not come back.

Do not rely on this in these cases:

- The commit changes the interface `backend`. Ze goes back to the earlier backend and
  its configuration, but gives back nothing that only the system had. An interface that
  an earlier commit of the window made there stays. The interfaces that the commit made on
  the other backend stay there too, also when the commit fails: delete them by hand.
- A PPPoE session of the unconfirmed commit does not end, and the earlier configuration
  gives its name to another interface. The revert fails until `ze request restart`.
- A second commit in the window deletes an interface that the first one took over.
  Ze does not make that interface again.
- The address came from the DHCP client of the system, and its lease ended in the
  window. The client has to get the address again.
- The address had a label, a peer, a scope or `noprefixroute`. It comes back without
  them, and Ze logs a warning with the commands that set them.

When you delete the address and commit, Ze removes it, also before `commit accept`.
<!-- source: internal/component/iface/adoption.go -- released, applyFor -->
<!-- source: internal/component/iface/adoption_store.go -- applyAtStart -->

Closing an editor cancels its display countdown, validation debounce and
live-view polling timers. A delayed tick from that editor cannot update a
restarted editor. This session lifetime does not cancel the daemon's
commit-confirm window: the daemon still owns its deadline and rollback.
The model retains a polled daemon rollback failure as a structured error as
well as displaying its status. The error clears when the watch observes
recovery, closure or a stopped window, even if shutdown interrupted watch
initialization; reporting it does not close the daemon window.
<!-- source: internal/component/cli/model_timer.go -- tick -->
<!-- source: internal/component/cli/model.go -- Update, Close -->
<!-- source: internal/component/cli/model_commit_window.go -- Poll -->

Every write to the daemon's configuration (a commit from any editor, an
accept, an abort, a gNMI Set, an API config session, a managed push) runs on
the daemon's one commit-confirm worker. A Ze defect met during one write ends
that write only: its caller gets an error saying the write may be partly
applied and naming the `ze show crashes` record, and the worker serves the
next write and keeps the open window's deadline. A `commit confirmed` whose
apply met the defect still opens its window, so its deadline, or `commit
abort`, reverts whatever part of it applied. A `commit monitored` is rolled
back before its caller gets the answer. The panic is counted in
`ze_task_panics_total{component="config-confirm",task="write"}`
([Monitoring](../monitoring/index.md), "Contained Panics").
<!-- source: internal/component/config/confirm/panic_guard.go -- Window.write, writeEndedByPanic -->
<!-- source: internal/component/config/confirm/confirm.go -- Window.applyArmed -->

In an SSH session editor or the web editor of the daemon's own
configuration, the daemon owns the window, not your session. Both editors
commit through the same window code, so the rules below hold for a web user
too, from the web terminal, the CLI bar and the "Review & Commit" button.
While a window is open, the config writers outside the editors' commit are refused
for every user, its owner included, with the same "A confirmed commit by <user>
is pending" refusal, because the revert would wipe what they wrote: a REST,
gRPC or gNMI config session commit, `request data restore` of the daemon's
config, `update bgp config`, the web raw-source editor, a config push from the
managed hub, which the hub receives as the error in its acknowledgement, and
`rollback <N>` in a session editor (SSH or web terminal), which writes the file
directly. `ze config rollback <N> <file>` from the shell, while the daemon
owns the store, goes to that daemon as `request data config rollback`, which
the window refuses the same way.
With the daemon stopped, it reads the window's record in the store: a daemon
that stopped during a window reverts that window when it starts, so the
rollback is refused, and the refusal names `ze start <file>` to start the
daemon and revert the window first. The owner's
`rollback <N>` refusal points to `commit abort`, which reverts the window and
lets the rollback run. Accept or abort the window first. Closing or losing the session leaves the countdown
running, and the revert still happens at the deadline. The window belongs to
the user who opened it: from any session as that user, `commit accept` and
`commit abort` answer it, and the status line shows "Confirm within <N>s or
auto-revert". Every other user's `commit now`, `commit confirmed`,
`commit accept` and `commit abort` are refused while it is open, and their
status line shows "A confirmed commit by <user> is pending:
<N>s left." A session that saw the window open reports how it closed: a
timeout says "Timeout: configuration automatically rolled back", and an accept
or abort from another of your sessions says the window "was closed by another
session". In an SSH session these lines, like every notice of the two-second
check for changes by other sessions, take the status line and never replace a
command's answer on screen: a conflict list, a `show` or an error with its fix
stays until your next command or Esc, and the configuration view drawn then
holds the configuration the window left. How a window ended is shown over the
error of an earlier command, in `ze cli` and in `ze ssh`: that error moves to
the line below, and a newer one appears there too. The line stays until you enter
the next line.
<!-- source: internal/component/cli/model.go -- handleDraftPoll -->
<!-- source: internal/component/cli/model_commit_window.go -- showWindowOutcome, outcomeCompanion -->
<!-- test: internal/component/cli/model_window_outcome_test.go TestWindowOutcomeOverAnEarlierError, TestWindowOutcomeOverAnEarlierErrorInLocalClient -->

A web user with a page open sees the same lines in the
notification bar, refreshed every second over the page's live-update stream:
the countdown or whose window is pending, and how a window ended unless the
web user closed it themselves. Inside your own window, `commit confirmed <seconds> force` applies
your new changes and restarts the countdown at `<seconds>`, counted from when
they have applied; the revert still restores the configuration from before the
first commit.

File mode (`ze config edit -f`) keeps the countdown in the editor itself
rather than in a daemon. Inside that window, `commit now` and a plain
`commit confirmed` are refused as in a session editor, and
`commit confirmed <seconds> force` takes the same nested form: the new changes
apply, the countdown restarts at `<seconds>`, and an abort or a timeout restores
the backup the first commit recorded. `rollback <N>` is refused inside that
window, because the abort or timeout would restore that backup and undo the
rollback. The refusal names `commit abort`: abort the window, then roll back.
Editing the candidate (`set`, `delete`, `load`, `discard`) stays open in the
window, because it writes nothing to the configuration until a commit.
<!-- source: internal/component/cli/model_commands_commit.go -- cmdCommitRequest, cmdCommitConfirmedNested, cmdRollback, errRollbackInConfirmWindow -->

The open window is recorded in the store before the commit applies, so no
commit is ever applied without its revert: a record that cannot be saved
refuses the commit and applies nothing. If the daemon stops while the window
is open, even just after the commit applied, the next start reverts it before
the configuration is read, so the daemon boots the configuration from before
the unconfirmed commit.

The daemon's countdown starts when the commit has applied, not when you typed
it: validating and reloading a large change can take a while, and that time is
not taken from your `<seconds>`. Once the commit has applied, the record is
saved again with the deadline the countdown started at. If that save fails,
the commit stays applied and its window stays open and counting down, the
record saved before the apply still makes a restart revert the commit, and
the commit answers with the store's error and says to run `commit accept` or
`commit abort`. The SSH session editor and the web editor report such a commit
as committed, with its countdown, and show that answer after it as one warning
on the same line: the advice first, then the store's error.
A `commit confirmed` whose apply met a Ze defect keeps the deadline it was
given before the apply began, so a part-applied commit reverts no later than
the countdown you asked for.
<!-- source: internal/component/config/confirm/confirm.go -- Window.applyArmed, ErrDeadlineNotRecorded -->
<!-- source: internal/component/cli/model_commit_window.go -- cmdCommitConfirmedWindow -->
<!-- source: internal/component/web/editor_commit_window.go -- runCommit -->

If the revert at the deadline fails, the window stays open and its record
stays in the store. The daemon logs each failure and retries with a doubling
wait, from one second up to one minute, eight attempts in all. Every SSH
session's status line says the revert failed, with the error and when the next
retry runs, and every other user's commit is refused with the same error,
because a commit made meanwhile would be wiped by the revert that later
succeeds. The owner may run `commit abort` to retry the revert at once, or
`commit accept` to keep the configuration and close the window. Once the
retries are spent, the window waits for one of those two, or for a restart,
which reverts from the record. The countdown never shows a negative number.
<!-- source: internal/component/config/confirm/confirm.go -- Window, Confirmed, RecoverOnStart -->
<!-- source: internal/component/config/confirm/store.go -- StoreRecorder, WriteOutsideRecorded -->
<!-- source: internal/component/config/cli/cmd_rollback.go -- cmdRollbackImpl -->
<!-- source: internal/component/cli/commit_window.go -- WindowCommit.Run -->
<!-- source: internal/component/cli/model_commit_window.go -- cmdCommitWindowRequest, pollDaemonWindow, WindowWatch.Poll -->
<!-- source: internal/component/web/window_notices.go -- WindowNotices -->
<!-- source: internal/component/web/editor_commit_window.go -- runCommit -->
<!-- source: internal/component/web/handler_config_commit.go -- handleCommitPost -->
<!-- source: cmd/ze/hub/confirm_window.go -- startConfirmWindow, recoverConfirmWindow -->

The revert restores the rollback revision the commit records, so `commit
confirmed` needs config history. An editor without one, such as
`ze config edit -f` on a file whose folder holds no store, refuses before it
writes the file and names `ze init`; `commit now` still works there.

The demonstration uses the running daemon's SSH editor, not file mode. It
load-merges a trial hostname and uses `commit confirmed 15`. After the
unaccepted window expires, `show system` shows the restored `edge-original`
hostname. `show | compare` is empty and `show | changes` reports no pending
changes. A second change uses `commit confirmed 15` and `commit accept`.
`show system` still shows `edge-confirmed` after the deadline. After leaving
the editor, the demo runs
`ze cli -c "show config history $ZE_CONFIG_DIR/ze.conf | yaml | no-more"`
to read the running lab's stored revisions. History is a local read and
resolves the supplied file's folder: a bare `ze.conf` selects the shell's
current folder, even when `ZE_CONFIG_DIR` points at the daemon's store.
The explicit path selects that store without creating another one. The
live validator reads the same history as JSON and requires at least two
stored revisions after the automatic rollback, before testing acceptance.
<!-- source: demos/terminal/topics/commit-confirmed/configure.tape -- live fifteen-second probation -->
<!-- source: demos/terminal/topics/commit-confirmed/show.tape -- rollback, acceptance and history -->
<!-- source: internal/le/site/terminaldemo/validate_commit_confirmed.go -- checkTopicCommitConfirmed -->


### Demo: Make a remote change you can undo

What if a change cuts off your connection? We’ll use a harmless hostname change to see how Ze restores the previous settings unless you confirm in time.

[Download the asciicast recording](../../../../assets/demos/commit-confirmed.cast?v=2f457c6d9f) · [Plain-text transcript](../../../../assets/demos/commit-confirmed.txt?v=abc89d4000)

Recorded with Ze dev-26.51.50 in a Linux namespace lab using Ze recorder. Duration: 1 minute 54 seconds.

```console
Commit confirmed: rollback and acceptance on the running router

Connect with sshpass -e ssh ze-demo and type configure. The editor starts from edge-original.
Load topics/commit-confirmed/1-trial-host.conf, review
show | compare, then run commit confirmed 15. Ze's timeout is in seconds,
unlike Junos commit confirmed, whose timeout is in minutes.

$ ze-demo card topic-commit-confirmed lab
$ ze-demo card topic-commit-confirmed overview
$ sshpass -e ssh ze-demo
ze> configure
ze# show system
ze# load file absolute merge topics/commit-confirmed/1-trial-host.conf
ze# show | compare
ze# commit confirmed 15

Show the active edge-trial value, then deliberately leave the change
unaccepted. Wait for the actual automatic rollback notice. Use show system
to check that host is edge-original, then check the empty show | compare view and
show | changes for the explicit No pending changes response.

ze# show system

After the automatic rollback:
ze# show system
ze# show | compare
ze# show | changes

Load topics/commit-confirmed/2-confirmed-host.conf,
compare, commit confirmed 15, then commit accept. Wait beyond the fifteen-second
deadline and inspect edge-confirmed again. The accepted value must remain.

ze# load file absolute merge topics/commit-confirmed/2-confirmed-host.conf
ze# show | compare
ze# commit confirmed 15
ze# commit accept

After waiting beyond the deadline:
ze# show system

Leave the editor and run:
ze# exit
ze> exit
$ ze cli -c "show config history $ZE_CONFIG_DIR/ze.conf | yaml | no-more"
The explicit config folder selects the running lab's stored revisions.
History is a local read: a bare ze.conf selects the shell's current folder,
not ZE_CONFIG_DIR. Both outcomes use the running daemon's session editor,
never an offline file editor or a router restart.

$ ze-demo card topic-commit-confirmed recap

These are the authored walkthrough steps. Runtime validation and recording
must succeed before this source is published as a recording.
```


## Commit Monitored

`commit monitored <seconds>` is for a change that can cut you off from a remote
router. Ze applies it at once and then checks that you can still reach the router. It
rolls the change back as soon as you cannot, and keeps it when you could until the end
of the period. You type no second command.

```
commit monitored 60
```

Ze tests two things. Heartbeats on the connection that you already have show that the
router can still be reached. One new connection shows that a new login still works, for
example after a firewall change.

| Step | What happens |
|------|-------------|
| The change applies | The period starts when the change has applied, as for `commit confirmed` |
| A new login | Your client opens a new SSH connection, and closes it once the login has worked. It asks you nothing |
| Heartbeats | The router sends a heartbeat to your client each second, on the connection of your session |
| 3 heartbeats in a row get no answer | The router rolls back: "Connectivity lost: 3 heartbeats in a row got no answer. Configuration automatically rolled back." |
| The new login does not work in 3 seconds | The router rolls back: "A new login did not work within 3s. Configuration automatically rolled back." |
| The connection of your session closes | The router rolls back at once |
| The period ends, and the last heartbeat is answered | The change is permanent: "Connectivity held for 60s: the configuration is saved permanently." |

The router decides alone, so a client that is cut off has to do nothing. A heartbeat
that is answered late sets the count of losses back to zero.

A change can cut you off before the answer to the command reaches you. Your screen then
shows nothing new, and no count of losses, because your client has not heard a heartbeat
yet. Wait: when the router has rolled back and your connection carries data again, the
message that says why appears.

### Where it works

It works in `ze cli`, `ze config edit <name>` and `ze ssh`, for the configuration that
the daemon runs. OpenSSH, the web editor and `ze config edit -f` have no heartbeat: the
command is refused there, nothing is applied, and the message names the commit that
works. It is also refused for a session from the router itself, because such a session
stays up when the router cannot be reached.

A risk warning, such as a route change that can affect your session, does not stop a monitored commit. A change that would certainly lock you out,
such as one that removes your address from `allow-from`, is refused: use `commit
confirmed <seconds>`.

### How long the period must be

The period must be longer than the time that Ze needs to see that you are cut off, which is
the interval times the loss limit. Otherwise the period could end before Ze knows. With the
defaults that time is 3 seconds, so the lowest value is 4. The highest is 3600.

Ze refuses a shorter period, or one that is equal, before it applies anything. For example,
an interval of 5 seconds and a loss limit of 3 need 15 seconds, so `commit monitored 10`
answers:

```
this session accepts a monitored commit of 16 to 3600 seconds, not 10
```

The message also says whether the values come from the router or from your client, and names
the shortest command that works, here `commit monitored 16`. Your changes stay in the
editor, so you can type it at once.

The interval times the loss limit must also be shorter than the
[SSH idle timeout](../cli/index.md#ssh-idle-timeout), 600 seconds by default. Otherwise SSH could
close your session before Ze has decided, so Ze refuses the commit and names the setting to
change.
<!-- source: internal/component/ssh/heartbeat_admit.go -- refusePeriod, refuseLossTime -->

### On a slow or a bad line

The interval and the loss limit can be set on the router, for a bad line to that router,
and on your side, for a bad connection of yours. One side's pair applies whole: the one
whose interval times loss limit is longer. For example, a router at 1 second and 10 losses
waits 10 seconds, and a client at 5 seconds and 3 losses waits 15, so 5 and 3 apply. The
answer to the command names the values in force. They stay the same until the period ends,
also when the change itself sets others.

On the router:

```ze
set system ssh heartbeat loss-limit 10
```

On your machine:

```
ze --system-ssh-heartbeat-loss-limit 20 cli
```

Raise the loss limit when a good change needs more than about 3 seconds to work:

| The change | Loss limit with an interval of 1 second |
|------------|------------------------|
| Your path crosses a switch with the classic spanning tree protocol | 60 |
| Your path crosses a switch with the rapid spanning tree protocol | 10 |
| The route to you comes from OSPF or IS-IS, and the adjacency starts again | 60 |

A higher loss limit also needs a longer period: with 60, the lowest value is
`commit monitored 61`.

### During the period

The message line above the prompt shows the seconds left and the heartbeat:

```
Monitored commit: 42s left, heartbeat ok
Monitored commit: 40s left, heartbeat lost 2 of 3
```

The second form wears the warning color. While a question, an error or the answer to a
command is on that line, the state is on the line below it. `ze cli` counts the lost
heartbeats itself, so it goes on while the router cannot be reached. `ze ssh` keeps its
last screen then, because the router draws it. At the end, that line says how the commit
ended, also when an error was on it: the error is then on the line below. It stays until
you enter the next line. When the change cuts you off before the router has answered the command, `ze cli`
shows nothing new until the connection works again. The outcome then follows the answer.

When you quit the session that started the commit, the CLI asks first, because your
connection closes with the session and Ze then rolls the change back:

| Key | What happens |
|-----|--------------|
| `a` | Ze runs `commit accept`, keeps the change and quits. If the accept fails, the session stays and shows the error |
| `y` | The session ends and Ze rolls the change back. You do not see the result |
| Any other key, Escape included | You stay |

Leaving configuration mode for operational mode asks nothing and stops nothing. Another
session of yours can quit at any time.

Inside your own window, `commit monitored <seconds> force` and `commit confirmed
<seconds> force` apply your new changes and start the period again. The newest command
decides how the window ends, and a rollback goes back to before the first commit. A new
monitored commit needs a new login of its own. `commit accept` keeps the change at once
and `commit abort` rolls it back at once, from any of your sessions. For everything else
the rules of [Commit Confirmed](#commit-confirmed) hold: other users and other writers are
refused, and a daemon that stops during the period rolls back when it starts. Other users
read "A monitored commit by <user> is pending: <N>s left." A defect in Ze that ends a
heartbeat counts as a closed connection, so the change is rolled back.

When a rollback fails, Ze tries again as for a confirmed commit, and a heartbeat that is
answered meanwhile never keeps the change. When the period ended well but the store does
not let Ze make the change permanent, the change stays in use, the status line shows the
error and the commands that end it, and Ze tries again with the same waits. A restart in that state rolls back. In both
cases `show doctor` reports `doctor-commit-window-stuck` until the window ends.

When a defect in Ze stops the change before it is complete, Ze rolls it back at once, and
not at the end of the period. Inside an earlier window it goes back to before the first
commit. The answer says so, and names the command that shows the crash record. When that
rollback fails, Ze tries again as above, and a restart also rolls back. Until then you can
only run `commit abort`: Ze refuses `commit accept` and every new commit, because a part
of a change is never kept.

### What it does not promise

- **The new login is checked once**, just after the change. A login that stops working
  later in the period is not noticed while your session stays up.
- **A login that cannot work twice is a failed login.** With a one-time password, or when
  the change is your own password, use `commit confirmed`. When the authentication server
  needs more than 3 seconds, raise the loss limit.
- **A long output can delay a heartbeat** on a slow line, because both use one connection.
  Raise the loss limit if that rolls back a good change.
- **The answer can come after the period.** Without an answer to the last heartbeat, or
  while the new login is undecided, the window stays open until that is decided. Nothing is
  kept without proof.
- **A rollback after a defect in Ze can be incomplete** when the defect is in the part of Ze
  that applies a change to all of its plugins. If `ze show crashes` has a record of that
  time and the router does not behave as before, restart Ze: it then starts from the
  configuration that it rolled back to.
- **With the SSH idle timeout turned off and a very long loss time**, the operating system
  can close the connection before the loss limit is reached. Ze then rolls back at once.
<!-- source: internal/component/config/confirm/monitored.go -- Window.Monitored, tryMonitored, judge, keep, lose -->
<!-- source: internal/component/config/confirm/watch.go -- watch -->
<!-- source: internal/component/cli/commit_window.go -- WindowCommit.RunMonitored -->
<!-- source: internal/component/cli/contract/commit.go -- MonitoredFor, MonitoredPending, MonitoredQuit, MonitoredKept, MonitoredLost, MonitoredLoginFailed -->
<!-- source: internal/component/cli/model_monitored.go -- monitoredView, quitSession, answerMonitoredQuit -->
<!-- source: internal/component/config/confirm/panic_guard.go -- heartbeatTask -->
<!-- test: internal/component/cli/model_monitored_test.go TestMessageLineShowsHeartbeat, TestQuitQuestionDuringMonitoredCommit -->
<!-- test: internal/component/config/confirm/monitored_test.go TestMonitoredWindowKeepsAtEnd, TestMonitoredWindowRevertsAtLossLimit, TestMonitoredWindowNeedsNewLogin, TestMonitoredCommitStoppedByADefectIsUndoneAtOnce, TestMonitoredCommitStoppedByADefectIsNeverKept -->

## Rollback

The editor automatically saves a rollback revision before each commit. Inside the editor, use `show | history` to list revisions and `rollback <N>` to restore. From the shell: `ze config history <file>` and `ze config rollback <N> <file>`.

Stored daemon history includes the active version, so its newest entry can
be the configuration already in use. To undo a commit, select and review an
earlier version rather than assuming the first entry is the previous state.
<!-- source: internal/component/config/storage/store.go -- ListVersions -->
<!-- source: internal/component/config/storage/pointer.go -- WriteCandidateVersionWithGuard, promoteCandidateLocked -->

Shell rollback of a stored configuration publishes the selected revision as a
new active version and keeps the previous active version as rollback. While a
daemon owns that store, `ze config rollback <N> <file>` sends
`request data config rollback name <name> revision <N>` to its owner. The daemon
stages and reloads its running source. It commits another stored name without
reloading. An open confirmed commit, unfinished file publication or existing
candidate refuses the operation. The shell reports success only after the
owner confirms the requested name, revision and published version.
<!-- source: internal/component/config/cli/cmd_rollback.go -- cmdRollbackThrough, rollbackStoredConfig -->
<!-- source: internal/component/config/cli/config_rollback_daemon.go -- rollbackConfigThroughDaemon, configRollbackDaemonAnswer.selectedTime -->
<!-- source: internal/component/config/storage/cli/data_rpc_rollback.go -- handleDataConfigRollback, rollbackDaemonConfig -->

A config is stored when the folder's store holds its name: an active version,
or the file an import wrote, the config `ze config cat <name>` prints. Such a
config always rolls back through the store, whether or not a file of the same
name sits in the folder; that file is left as it is. A numbered
`ze config diff <N> <file>` likewise compares revision N against the stored
config. A loose file, which the store keeps only history for, restores
directly from its folder's history when no daemon owns that store: the file is
rewritten and the content it replaced is recorded as a new revision.
<!-- source: internal/component/config/cli/cmd_rollback.go -- cmdRollbackThrough, fileNamesStoredConfig, rollbackLooseFile -->
<!-- source: internal/component/config/cli/cmd_import.go -- storeHoldsConfig -->
<!-- source: internal/component/config/cli/cmd_diff.go -- readDiffInputs -->

In a session editor, rollback restores the saved configuration to that
session's candidate. That includes the order of every `ordered-by user` list, such as
the terms of a firewall chain: each entry that has to move is one pending `insert`, as
in [Moving a list entry](#moving-a-list-entry). Review the changes and commit them to
publish and apply the restoration. A malformed saved configuration is refused without replacing
the candidate or the committed configuration. Offline editors without a session
retain their direct file restoration behavior.

<!-- source: internal/component/cli/editor.go -- rollback -->
<!-- source: internal/component/cli/editor_load.go -- LoadReplace, loadOrder -->

## Exit Codes

| Code | Meaning |
|------|---------|
| 0 | Success |
| 1 | Configuration has errors (from `validate` command) |
| 2 | Error (file not found, parse failure) |
<!-- source: internal/component/config/cli/main.go -- exitOK, exitError -->

## Example Workflow

```bash
ze config validate config.conf      # Pre-flight validation
ze config edit config.conf          # Interactive editing
ze config diff 3 config.conf       # Compare with revision 3
ze config rollback 3 config.conf   # Restore revision 3
ze config archive prod             # Archive the daemon's config to the prod destination
```


## Feature overviews

- [Web Workbench](https://ze-software.net/release/master/features/#feature-web-workbench)
- [SSH CLI](https://ze-software.net/release/master/features/#feature-ssh-cli)
- [YANG Configuration](https://ze-software.net/release/master/features/#feature-yang-configuration)
- [Configuration Reload](https://ze-software.net/release/master/features/#feature-reload)
- [Configuration Archives](https://ze-software.net/release/master/features/#feature-archive)
- [Inactive Configuration](https://ze-software.net/release/master/features/#feature-inactive)
- [Configuration Rescue](https://ze-software.net/release/master/features/#feature-config-rescue)


## Main guides

- [Web Workbench guide](https://ze-software.net/release/master/guides/web-interface/)
- [SSH CLI guide](https://ze-software.net/release/master/guides/cli/)
- [YANG Configuration guide](https://ze-software.net/release/master/guides/configuration-model/)
- [Configuration Reload guide](https://ze-software.net/release/master/guides/config-reload/)
- [Configuration Archives guide](https://ze-software.net/release/master/guides/config-archive/)
- [Inactive Configuration guide](https://ze-software.net/release/master/guides/config-deactivate/)
- [Configuration Rescue guide](https://ze-software.net/release/master/guides/operations/#daemon-wont-start)


## Browse

- [All guides](https://ze-software.net/release/master/guides/)
