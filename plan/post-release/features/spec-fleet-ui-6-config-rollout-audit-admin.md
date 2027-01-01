# Spec: fleet-ui-6 -- Configuration, Rollouts, Audit and Administration Pages

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | web, fleet |
| Priority | P3 |
| Subsystem | fleet |
| Release reason | Adds a capability absent from the supported release; existing supported behavior and its obligations remain required. |
| RFC gaps | - |
| Depends | spec-fleet-ui-2-estate-tree-and-device-tables (closed 2026-12-29; documented in `docs/architecture/fleet-interface.md` and `docs/guide/fleet-interface.md`), spec-fleet-ui-5-alarm-list (closed 2026-11-27; documented in `docs/architecture/fleet-alarms.md`), spec-fleet-ui-9-tasks-notifications-and-alarm-pages (closed 2027-01-01; documented in `docs/architecture/fleet-interface.md` and `docs/architecture/fleet-config.md`), spec-fleet-2-config-templates.md, spec-fleet-3-audit-trail (closed 2026-11-28; documented in `docs/architecture/fleet-config.md` and `docs/guide/audit.md`), spec-fleet-5-staged-rollout.md, spec-fleet-7-config-reconnect-resolution |
| Phase | 6/9 of plan/post-release/features/spec-fleet-ui-0-umbrella.md |
| Handoff | - |
| Updated | 2026-12-27 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

**Re-read after compaction:** this file, `spec-fleet-ui-0-umbrella.md`,
`spec-fleet-0-umbrella.md` (the single-writer rule and the divergence model).

## Task

Give every remaining fleet capability a page. The `fleet` set specifies config
templates, an audit trail, staged rollouts and the resolution of a diverged
device, each with CLI commands and, until now, a one-line "web view". Those
views are specified here, in the shell and with the components of
`spec-fleet-ui-0-umbrella.md`, together with the administration pages of the
Fleet mode.

This spec is the last of the set and the one with the most dependencies. Each
of its four page families can land on its own as soon as the `fleet` child
behind it exists.

### Device Config tab (needs `fleet-6`, `fleet-7`; templates need `fleet-2`)

The hub holds the desired configuration of every client it declares. The Config
tab lets an authorized operator edit that copy before the first connection,
during a session, or while a device is offline. A device that has a local edit
holds it on reconnect until the difference is resolved.

| Section | Content |
|---------|---------|
| State line | Configuration state word (In sync, Pending, Rejected, Diverged, Never fetched), the version the device runs, the version the hub holds, the time and result of the last fetch |
| Source | Whether the device's configuration comes from a template and its group, or is its own; a link to the template. Return to template, when the device has its own configuration and its group has a template |
| Configuration | The configuration as the hub holds it, in the YANG editor's tree, read-only for an operator who may not edit. Editing uses the shared editor and commit bar with a candidate isolated by user and device |
| History | A table of versions the hub has held for this device: time, actor, summary, result on the device. A row's side panel shows the diff against the version before it, in the existing diff view. Row action: Roll back to this version, which stages it as a candidate |
| Offline or newly declared device | Authorized operators can stage, review and commit the hub's configuration. The page shows the last contact time or Never fetched. A committed hub version awaits contact until the device supplies a result. |

Divergence, when the device is Diverged:

```
+--------------------------------------------------------------------------+
| (!) edge-lon-04 was edited locally while out of the fleet and is holding |
|     its own configuration. Nothing has been overwritten.                 |
|     Edited: 3 changes, last at 02:14.   [Review the difference]          |
+--------------------------------------------------------------------------+
|  HUB CONFIGURATION (a3f9)          |  DEVICE CONFIGURATION (c71e)        |
|    commit-style diff, hub on the left, device on the right               |
+--------------------------------------------------------------------------+
|  [Keep the device's changes]              [Restore the hub's version]    |
+--------------------------------------------------------------------------+
```

| Rule | Detail |
|------|--------|
| Banner | Shown on the device's Dashboard and Config tabs and counted on the estate's Needs attention card |
| Diff | The existing commit-style diff; the hub's configuration on the left, the device's on the right |
| Keep the device's changes | The device's configuration becomes the hub's copy. Confirmed in a dialog stating that the hub's version is replaced and, when a template serves the device, that the device leaves its template, with the way back |
| Restore the hub's version | The hub's configuration is pushed to the device and the local edit is discarded. A destructive action: confirmed by typing the device's name, and only offered after the diff has been opened |
| Result | A task (`docs/architecture/fleet-config.md`, "Fleet tasks and change notices"; `spec-fleet-ui-9-tasks-notifications-and-alarm-pages`) and an audit entry |

### Rollouts tab of the estate (needs `fleet-5`)

| View | Content |
|------|---------|
| Rollouts table | The umbrella's table stack: name (the rollout's id), target (its group and the name of the prepared set), state word (Pending, Rolling, Paused, Complete, Failed, Aborted), progress as batches and as devices, actor, started. Filter fields: `state`, `actor`, `target` |
| Rollout page (the row's link) | A header with the state and the controls valid for it: Pause, Resume, Abort, Force complete. A batch strip: one segment per batch with its state. A devices table: device, batch, result word, the device's answer, time |
| Paused rollout | A banner stating why it paused, in the hub's own words, and which devices caused it, with links to them |
| New rollout form | Target: one group whose configuration has a `rollout` block (`fleet-5`), chosen in the form or carried from the group's tree node, showing the count of connected devices it resolves to and the count it skips as offline. What it sends: the group's committed template, frozen when the form is previewed. Batch size as a percentage. Failure threshold. Optional health gate. A preview of the batches before starting |
| Start | Confirmed in a dialog naming the count of devices and batches. Creates a task per batch |
| Destructive controls | Abort and Force complete are separated from Pause and Resume and confirmed by typing the rollout's name |

### Audit page (needs `fleet-3`)

Under Administration, at `/fleet/admin/audit/`, and scoped copies as a section of
the device's Tasks tab.

| Rule | Detail |
|------|--------|
| Table | Time, actor, event, device or target, result, summary. Newest first |
| Filter | The umbrella's query bar with fields `actor`, `event`, `device`, `result`, and a time range picker writing `after` and `before` terms |
| Side panel | The full entry, the task it belongs to, and the diff when the event changed a configuration |
| Export | The filtered entries as CSV or JSON, bounded by the existing auditExportMax of 1,000 entries |
| Read-only | No page control edits or removes an entry |

### Templates page (needs `fleet-2`)

Under Administration: a table of templates (name, groups using it, devices
using it, last change, actor). A template's page shows its text in the editor,
the variables it uses, the groups assigned to it, and a Preview control that
renders it for a chosen device and shows the result and its diff against what
that device runs. Changing a template shows, before commit, how many connected
devices will receive a new configuration and offers to push it as a rollout
instead of at once. For a group with no `rollout` block, taking that offer adds
the block to the same candidate, because staging belongs to the group
(`fleet-5`). For a group that has one, the change already waits for a rollout,
and the page says so.

### Administration pages (sidebar tab Administration)

| Page | Content | Backing |
|------|---------|---------|
| Devices | Declared devices: name, group, labels, whether a secret is set, connected or not. Add, edit, remove. Adding a device shows the configuration the device needs to join, and never shows a secret after it is set | Hub configuration (`fleet-1`), through the editor and commit |
| Labels | Every label key with its values and the count of devices carrying each; rename a value across devices; remove a key | Hub configuration |
| Tree views | The named tree views and their ordered levels; add, reorder, remove | Hub configuration (`fleet-ui-2`) |
| Saved filters | The operator's saved filters; rename, remove, set the default | Per-user state |
| Templates | As above | `fleet-2` |
| Access | Which authorization profiles may use the Fleet mode, the device console, relayed diagnostics, configuration pushes and rollouts; shown as a table of profile against capability, edited through the existing authorization configuration | Hub configuration |
| Audit | As above | `fleet-3` |
| History | The metric history's retention, its size on disk against its cap, the oldest sample held, the devices using most | `fleet-8` |
| Settings | Offline alarm delay, resource alarm thresholds, finished task retention, the maximum number of live streams | Hub configuration |

Every administration page that changes hub configuration uses the existing
candidate, pending change bar, diff and commit. Nothing is applied on save.

### Key design decisions

| Decision | Detail |
|----------|--------|
| The hub's copy is edited with the existing editor | A device's configuration on the hub is a configuration tree like any other. No second editor is built |
| Divergence is resolved only after the diff is seen | The control that discards the device's edit is offered only once the difference has been opened, so nothing is overwritten unseen |
| A rollout shows what it will skip | A staged batch needs an acknowledgement, so the form counts offline devices separately before starting. The operator can still edit a declared offline client's desired configuration. |
| Administration changes are configuration changes | Reviewable, committed and audited like every other change |
| Each page family lands with its back-end | The four families do not wait for each other |

### Dependencies and readiness

State read on 2026-12-27. "Work packages" names the package each part waits for.

| Page family | Depends on | State |
|-------------|-----------|-------|
| Device Config tab, history | `fleet-1`, `fleet-6`, `fleet-2`, `fleet-ui-2`, `fleet-ui-9` | The registry, the baseline and the hold are built. The hub stores the versions of a client file, but no command lists them with the account or the device's answer. This spec adds that command |
| Divergence resolution | `fleet-7` | The hub's commands are built and mask every secret. They do not check which devices the caller may see, and adopt does not check the hub's version. This spec adds both checks, the page and Return to template |
| Rollouts | `fleet-5` | Specified, not built. It owns the rollout commands, the batch list of `prepare`, and registers `RolloutPart`. This spec owns the pages and the task of a batch |
| Audit | `fleet-3` | The hub's audit and `show fleet audit` are built. The command has no key for the actor or the outcome, and no bound. This spec adds them |
| Templates | `fleet-2` | Specified, not built. It owns the templates and registers `TemplatePart`. This spec owns the page and the preview of a change that is not committed |
| Administration of devices, labels, tree views, saved filters | `fleet-1`, `fleet-ui-2` | The declaration is built. `fleet-ui-2` owns the tree views, the saved filters, the label edits and the pending change bar |
| Settings, history, access | `fleet-ui-9` (settings part), `fleet-ui-3` (history part), `fleet-9` (relay classes) | The metric history is built. The access table is this spec's |
| The editor, candidate, diff and commit bar | `internal/component/web` | Built for the hub's own file. This spec adds a second mount of the same editor, on one declared device |

### What the hub answers

Every read goes through the command dispatcher as the viewer of the request
(`fleet-ui-2`, package 1e). A request with no account is refused. Each command
finds the devices the caller may see with `ResolveFleetDeviceScope`, and a
device the caller may not see gets the same refusal as a device that does not
exist.

| Part | Reads | What this spec changes in it |
|------|-------|------------------------------|
| `ConfigHistoryPart` | `show fleet device versions` and `show fleet audit` | Its list of versions answers the rows below. Its read of one raw text is replaced by a read of one version's masked text and masked changes. `AuditEntries` takes a query and answers a page |
| `DivergencePart` | `show fleet divergence \| limit name <device>` | `HubText` and `DeviceText` go. The part answers the masked changes, their count as a `Fact`, and the reason when no difference can be shown |
| `AccessPart` | The accepted configuration tree of the hub | Each cell answers for every device, some devices or none |
| `RolloutPart`, `TemplatePart`, `DeviceConfigPart`, `AssignmentPart`, `SettingsPart`, `HistoryPart` | Their owners' commands | Used as their specs define them |

**A new command, `show fleet device versions | limit name <device>`.** It lists
the versions the hub has held for one device, newest first, at most 100, with
`truncated` true when it left older ones out. It reads two things the hub
already keeps: the stored versions of the client file (`Storage.ListVersions`)
and the audit entries of that device (`config.commit`, `config.push`,
`config.ack`, `config.reject`). A version that only the audit remembers, such as
an earlier rendering of a template, has a row too. The version a template serves
now, and the earlier renderings `fleet-2` keeps for a difference, come from
`fleet-2`'s resolver and cache.

| Field | Meaning |
|-------|---------|
| `version` | The hash the device reports, as in every other fleet answer |
| `current` | True for the version the hub serves now |
| `source` | `device` for the device's own file, or `template <name>` |
| `stored-at` | When the hub stored it. Absent when only the audit names it |
| `actor`, `summary` | From the `config.commit` entry. Absent when no entry names one, and the page says "Not recorded" |
| `result`, `answer`, `answered-at` | The device's newest answer to this version. Absent until it answers, and the page says "Not fetched yet" |
| `readable` | False when the hub no longer holds the text |

With `| limit version <hash>` the one row also holds `configuration`, the text
with every secret masked by the schema (`config.MaskSecrets`), and `changes`,
the masked rows against the version before it, in the form `show fleet
divergence` answers. The masking is the hub's: no unmasked value leaves the
command, so a reader without write access may use it (AC-1, AC-2).
`show fleet device config` of `fleet-2` stays the raw answer for an account that
may write the file. When the text is above 1 MiB or cannot be parsed, both
fields are absent and `unavailable` gives the reason. A text that cannot be
parsed cannot be masked, so it is never shown.

**`show fleet audit`** gains the keys `actor`, `outcome` and `cursor`, and
`| first <count>` from 1 to 1,000. With no count it answers the newest 1,000.
The answer gains `has-more` and `cursor`. Today it answers every retained entry,
up to 100,000.

**The divergence commands** check the caller's devices. Today `show fleet
divergence` ignores its caller, and its refusal of an unknown name lists every
device that holds. After the change the list and the refusal name visible
devices only, and `revert` and `adopt` refuse a hidden device as unknown.
`adopt` also takes the hub's version ("The divergence card").

The two reads are local-data commands, whose shared handler is given no caller.
The show already has a daemon handler of its own, and the list gets one. Both
work out the scope from the command context and pass it to the shared reader as
a filter on names. The same two reads also run in the operator's own process
on the hub's host, over the store's files. That process has no Ze account, and
whoever may read the files may read them all, so there the answer is not
narrowed.

### The editor of a device

The Config tab shows the hub's copy as a read-only tree, drawn from the masked
text of the current version. **Edit** opens the web editor on that device's file
at `/fleet/edit/<device>/`. It is the graphical YANG editor of today, with the
same templates, diff and commit bar. A mount tells it four things it assumes
today: the prefix of its addresses, its editor manager, the name its permission
strings carry, and the origin of its commits. The general editor is the mount
with an empty prefix and no name.

| Step | Rule |
|------|------|
| Which file | The server builds the name from a declared device (`ClientConfigKey`). No request carries a file name |
| Rights | Each step asks for the permission of the named SSH session: `config enter client-edge-01.conf`, and the same for set, delete, commit, discard and rollback. The device must also be visible to the account. Commit asks for both again |
| Isolation | One editor manager per open device, and one session per account in it. One account has at most 4 devices open: a fifth closes the one it used least recently, after a request in progress there has ended. The pending changes of the closed one stay in the store, and the account finds them when it opens that device again |
| Bound of the hub | At most 64 devices are open at once. A manager with no session used for an hour is closed. When all 64 are in use, one more device is refused with the limit named |
| Frozen or undeclared | Refused with the reason the named SSH session gives (`undeclaredClientSessionRefusal`, and the freeze's own refusal), at opening and again at commit |
| Diff and values | Drawn by the existing editor, which masks secrets |
| Conflict | The editor's own rule: an overlap with a commit made since is shown and must be confirmed |
| Access lists | The commit has the origin of a local session (`LocalCommitOrigin`), as the named SSH session has. A device's `allow-from` protects that device. Today the web editor compares it with the operator's address on the hub, where it means nothing |
| Commit | Writes the version, the active pointer and the file under one storage guard. The hub is not reloaded |
| Who committed | The manager has one commit scope: a function that is given the account and the commit to run. For a device it is the entry point of `fleet-ui-9` package 3a. The entry point marks the device's record with the account, runs the commit, and clears its own mark. The write observer finds the mark, so one commit starts one push task, of that account. The entry point then records one `config.commit` with the account, the surface and the version. A refused commit leaves no mark, no task and no entry |
| Automatic rollback | Absent, see below |
| After it | The browser returns to the Config tab, which shows the new version as Pending, or as waiting for the device when it is offline |
| Hub builds with no SSH | Nothing here imports the SSH session factory. Both call the same check of the storage commands, `UnservedClientConfigRefusal` |

**No commit with automatic rollback.** `commit confirmed` puts back the hub's own
running configuration when nobody accepts it. The hub cannot make a device do
that. So the form "Apply with automatic rollback" and the two buttons of a
pending commit are not drawn for a device. The server refuses the actions
`confirmed`, `accept` and `abort` there. The review and the refusal both say that
the device puts nothing back by itself, and that Roll back is the way.

**A device with no file of its own.** The editor opens with an empty baseline
and writes nothing to the device's file. The page says where the device's
configuration comes from now. When a template serves it, **Start from the
template** loads the rendered text into the operator's candidate, on the server.
The first commit asks for a confirmation that names the effect and the way back:
the device stops following its template, a rollout of its group no longer
includes it, and **Return to template** on the Config tab undoes that. The
commit checks under the storage guard that the file is still absent. If another
operator created it first, the commit is refused, the candidate is kept, and the
page offers to review it against the new file. The first commit records a
version, so the history starts with it. The other direction has the same rule:
when the device returned to its template while an editor was open on its file,
the commit is refused and the candidate is kept.

**Roll back to this version** posts the hash of the version and nothing else. The
server asks for the rollback permission of that device, reads the text from the
store or from the rendering cache of `fleet-2`, checks that it has that hash, and
loads it into the candidate. The text never goes to the page. The operator
reviews the masked difference and commits it. It is not offered for a row whose
text the hub no longer holds.

### The addresses of a mounted editor

Every address of a device's editor starts with the prefix of its mount. The
general `/show/bgp/` is `/fleet/edit/edge-01/show/bgp/` for `edge-01`, and
`/config/set/bgp` is `/fleet/edit/edge-01/config/set/bgp`. The prefix is removed
before a handler runs, so the handlers read paths as they do today.

The prefix is added at one boundary, where an address leaves for the browser:

| Place | Rule |
|-------|------|
| Templates | An attribute that holds an editor address writes it through one function, which reads the mount from the render context. The renderer of each mount sets it. A render with no mount is a defect and fails, so no address is written without one |
| Answers | A redirect, `HX-Redirect` and `HX-Push-Url` go through the mount. A redirect taken from the page address stays in the mount, or goes to its first page |
| `cli.js` | It reads the prefix from an attribute of the page body, and puts it before every address it builds. The body of the general editor has no such attribute, and no attribute means no prefix |

A device's editor draws no Workbench link, no CLI link, no portal menu, and opens
no event stream. It has one link out, back to the device's Config tab. Besides
that link, its pages name only `/assets/` and the login page.

A search on 2026-12-27 for every editor address found them in 25 templates, in
17 Go files and in `cli.js`. "Files to Modify" lists all of them. The templates
of the Workbench, the tools and the web terminal write some too, and no device
page draws them, so their addresses get no prefix. Seven of those templates hold
a plain form that posts to a route of the table. Their address goes through the
same function, for the editor's name that "A device page cannot act on the hub"
defines. A refusal whose fix names an address, such as "Open /config/recover",
names the mount's address too.

**One table of routes.** The web package gets one table of the editor's routes.
It builds the general editor and every mount. Each row says "every mount" or
"hub only", and the table wraps each route in the check of the next section, so
a route cannot be added without it.

| Route of today | On a device | Reason when absent |
|----------------|-------------|--------------------|
| `/show/`, `/config/edit/`, `/fragment/detail` | mounted | |
| `/config/set/`, `/config/form/`, `/config/add/`, `/config/add-form/`, `/config/rename/`, `/config/delete/` | mounted | |
| `/config/action` | mounted, without `confirmed`, `accept` and `abort` | They act on the hub's confirm window |
| `/config/import` | mounted | It loads text into the candidate, which is reviewed and committed |
| `/config/changes`, `/config/diff`, `/config/diff-close`, `/config/commit`, `/config/discard` | mounted | |
| `/config/recover` | mounted | It discards the account's unreadable pending changes of that file |
| `/config/download` | absent | It answers the raw text, with secrets. A raw copy is `show fleet device config`, for an account that may write the file |
| `/config/upload` | absent | It writes and publishes at once, with no candidate and no review |
| `/config/inspect`, `/config/inspect/form` | absent, and their panel is not drawn | They inspect a file the operator supplies, which has nothing to do with the device |
| `/monitor/` | absent | It shows the running state of the hub |
| `/cli` and its children, `/tools/related/run`, `/admin/`, `/events` | absent | They run commands on the hub or show its state |

An absent route answers 404 under the prefix.

### A device page cannot act on the hub

A form that was missed would post to a hub address. So on a hub with device
editors every page names the editor it belongs to, and the table's check refuses
a wrong or missing name on the server, before anything is read or written.

**A ze with one editor has no check.** A default ze, and any ze that registers no
device editor, registers one mount. Then no page and no address carries a name,
no route asks for one, and the pages, addresses and answers are those of today,
for every browser and every script. The device editor registers its mounts from
its own gated package. That one registration serves its routes and turns the
check on, so a device page never exists without the check. The web package names
no fleet word.

**With device editors, each request carries the name of its editor.** The name is
the address of the mount: `/` for the hub's own editor, and
`/fleet/edit/edge-01/` for the editor of `edge-01`.

| Who sends the request | How it carries the name |
|-----------------------|-------------------------|
| An htmx element | The body of the page holds the header `X-Ze-Editor` in `hx-headers:inherited`, and htmx sends it for every element of the page |
| `cli.js` | It reads the name from the page body and sends the same header with its `fetch` and `htmx.ajax` calls |
| A plain form, which can send no header | The name is in the query of the form's address. One template function writes the address and the name together. The check removes the name before the handler runs, because some of these handlers refuse a query or a field they do not know |
| A script | It sends the header itself |

| Request, on a hub with device editors | The check |
|---------------------------------------|-----------|
| It carries a name | The name must be the mount of the route, for every method. Two names that differ are refused |
| It carries no name, and changes something (any method but `GET` and `HEAD`) or asks for `/config/add-form/`, which can create an entry | Refused |
| It carries no name and only reads, such as an operator who follows a link from a device page to a hub page | Allowed |

This fails closed for a form nobody remembered: it either inherits the name of its
own page, which is not the editor it posts to, or it carries no name, and both are
refused.

The refusal of a request with no name says: "This request does not say which
editor it comes from. This hub has an editor for each device, so it cannot tell
whether the change is meant for the hub or for a device. Nothing was changed.
Reload the page and try again. A script must send the header X-Ze-Editor with the
address of the editor, which is / for the hub's own." The refusal of another
editor's name gives both addresses.

The check never reads the address of the page. A browser that hides it works on
every page of every editor. It is the same check in both directions: a hub page
cannot act on a device, and the page of one device cannot act on another. The
hub-only routes have it too. `RequireSameOrigin` stays in front of it, unchanged.

### Return to template

A first commit, and Keep on a device its template serves, give the device a file
of its own. `fleet-2` lands first and gives one way back, with the hub stopped:
`ze data rm`. The running hub can do it safely, because its storage already has
the parts: the writer lock of the file, the removal of the pointer and of the plain
file under that lock, and the stored versions, which stay as history.

`request fleet device name <device> follow-template version <hash>` removes the
device's own configuration on the hub, so that its template serves it again.
`<hash>` is the version of the own configuration that the operator saw. The
Config tab offers **Return to template** in the Source section when the device
has its own file and its group has a template. The dialog names the version the
device will get, and says that its own configuration stays in the history and that
the group's rollouts include the device again. The server checks the confirmation.

| Step | Rule |
|------|------|
| Right | The permission of the command, and the device must be visible to the account |
| Checks, under the writer lock | The device is declared, the hub is not frozen for it, the file still has the version shown, no candidate is staged, and the template gives the device a version now. For a staged group that is the released text. Otherwise the command is refused with the reason, and nothing changes |
| Change | The active pointer goes first, then the plain file. After a crash between the two the hub still serves the same text |
| Telling the device | The write observer of the hub is silent about a removed file. So the command itself marks the change in the registry, tells the device and refreshes its alarm, through the same functions the observer calls, inside the commit entry point. The push is one task of the account |
| Record | One audit entry `config.follow-template` with the account, the surface, the previous version and the new one |
| A device that holds a local edit | It keeps holding, and the difference is then against the template's version. A stored decision to revert is void, because the hub's version changed |
| Hub stopped | Refused with the fix `ze start`, as adopt and revert are. `ze data rm` with the hub stopped keeps working |

`fleet-2` is closed before this command exists, so package 1e makes the later
changes to its files. The template's version is worked out by its resolver in
`internal/component/managed/hub/managed_template.go`, run with a read of the
direct file that answers "absent". The pages say that the way back needs a
stopped hub, and package 1e replaces that sentence in
`docs/architecture/fleet-config.md` and `docs/guide/fleet-config.md` when the
command lands.

### The divergence card

| Case | The page |
|------|----------|
| The device holds a local edit | The banner, with the count and the time of the last edit. A count the hub could not work out reads "The number of changes is not known", with the reason, and never as zero |
| The difference is opened | The masked changes, the hub's value on the left and the device's on the right, at most 1,000 rows, with the number left out |
| No difference can be shown | The hub's reason. Restore is not offered on the page, because the operator has seen nothing. The page names the command that does it |
| Keep the device's changes | A dialog names both versions, and says that the hub's version is replaced and stays in the history. When a template serves the device, it also says that the device gets its own configuration, leaves the template and its group's rollouts, and that **Return to template** is the way back. The server refuses a post without the confirmation. It runs `update fleet divergence ... adopt` with both versions shown |
| Restore the hub's version | Exists only in the answer that shows the difference. The operator types the device's name, which the server checks. It runs `request fleet divergence ... revert` with both hashes shown, so the hub refuses it when either side changed since |

**Adopt checks the hub's version too.** Today `adopt` checks the hash of the held
copy only, so Keep could replace a hub version that somebody committed after the
page was drawn, and that nobody compared. The command becomes
`update fleet divergence name <device> adopt version <hash> hub-version <hash>`,
with both required, on every surface. It reads the served version as `revert`
does, under the same writer lock, and refuses when it is not the one named. When
the hub serves the device no version, the show of the divergence names none, and
the operator writes `hub-version none`. This keeps adopt a repair for a device
whose template does not render. Ze has no released users, so the form without
`hub-version` is not kept.

### The rollout pages

The pages hold no rollout logic. Each control runs one command of `fleet-5`, as
the viewer.

| Control | Command | Rule |
|---------|---------|------|
| Preview | `request fleet rollout prepare group <group> target <set>` | Needs the right to run it. It freezes the group's present template and answers the digest, the connected and offline counts, the unchanged devices, the devices that cannot be rendered with their reason, and the batches |
| Start | `request fleet rollout start` with the digest and the options of the preview | Offered only with a preview. The dialog names the count of devices and batches. The hub refuses it when a member or an answer changed since. It also refuses every start while a commit of the hub's own configuration waits for its confirmation (`fleet-5` AC-46). The control then shows that reason with its two commands, `commit accept` and `commit abort`, and keeps the preview |
| Pause, Resume | `pause id`, `resume id` | Resume asks whether to retry the failed batch or go on to the next one (`batch retry`, `batch skip`) |
| Abort | `abort id` | The operator types the rollout's name. Offered from Pending on |
| Force complete | `force-complete id` | The operator types the rollout's name. The dialog says how many devices were not started, and that they keep their prior version |

The form shows the answer of `prepare` as it is. `fleet-5` package 10 answers
`offline`, `offline-devices` and `batches`, each batch with its number and its
count of devices, for an optional `batch-percent`. The function that partitions
a rollout at `start` makes that list too. The page computes no batch.

A batch is a task of the kind rollout batch. `fleet-5` registers no task kind.
Package 4c registers this one, and writes the task from the worker of `fleet-5`
package 8.

### The audit page

The filter's terms go to the hub under its own names: `event` is `type`, `result`
is `outcome`, `after` is `since`, `before` is `until`, and `actor` and `device`
keep theirs. The values of `event` and `result` are the hub's words, so the
prototype's list of results is replaced by the outcomes the hub records. The
export's `devices` column is 1 for an entry that names a device, and empty for
one that names none. A term the hub has no key for, such as a bare word, is applied by the
page while it reads further hub pages. It stops when the page is full or after
10,000 entries. In that case it says how far back it looked and offers to
continue, so a filter never answers "nothing" for entries it did not read. The
export walks the same way and holds at most 1,000 entries. When more match, or
when the walk stopped early, the page says so beside the links, and the answer
carries the header `X-Ze-Truncated: true`.

The side panel shows the change of a configuration entry through
`show fleet device versions | limit version`, by the version the entry names.
The task link needs the `task` value `fleet-ui-9` adds.

### The administration pages

Each page writes into the viewer's candidate of the hub's own configuration,
through the editor manager the viewer holds, with the permission the web editor
asks for the same change. The pending change bar and the commit are
`fleet-ui-2`'s and the web editor's. A saved filter is written at once.

| Page | Rules this spec adds |
|------|----------------------|
| Devices | Add writes the declaration, its labels and a secret the operator types in a password field. No answer repeats the secret. The join text names the hub's address and port, `source-address`, which Ze requires and the prototype's text lacks, and a placeholder for the secret. Remove asks for the device's name, and says that the stored configuration stays on the hub |
| Labels | A rename or a removal writes one change per visible device that carries it. The dialog names the count, and says when the account may not see every device |
| Templates | The source is edited in the web editor. The page shows, for the viewer's candidate, how many visible connected devices get a new configuration at once, how many wait for a rollout, and which cannot be rendered. Preview renders the candidate for one visible device. Both answers are masked |
| Access | One row per profile of the accepted configuration, and five capabilities. A cell says every device, some devices with the count, or no device, from the same `Profile.Authorize` that judges a command. Console and diagnostics read "Not available" until `fleet-9` lands. The page needs the right to open the configuration editor, and says that an external AAA server's decisions are not in the table |
| History | The storage figures of `show fleet sample storage` |
| Settings | The leaves of `SettingsPart`. Each writes into the candidate |

The preview does not commit, so no command can answer it: the candidate belongs
to one web session. `internal/component/managed/hub/template_preview.go` holds
one function over `fleet-2`'s resolver and reload plan. The tagged hub file
gives it to the page together with the viewer's candidate tree.

When the plan cannot be asked without publishing (A-7), the function renders each
visible member of the changed groups. It then stops after 2 seconds, or after the
4,096 devices a hub can declare. One account runs one count at a time, and a new
one ends the earlier one. A count that stopped early says how many of how many
devices were checked, and is never shown as the whole.

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | A connected device's Config tab | The operator reads the hub's copy, edits it, reviews the diff, commits, and sees the device's result as a task | An operator without the right sees it read-only |
| AC-2 | An authorized operator opens the Config tab for a declared offline client, including one that has never connected | The operator can edit the desired config, review the diff and commit. The tab shows the committed hub version and last-seen time or Never fetched. After a clean reconnect it displays the device's actual result. A returning device with local edits holds and exposes its divergence. | A reader without write access sees the hub copy and history read-only. Until a device reports, its applied version cannot be inferred from the hub commit. |
| AC-3 | A diverged device | The banner, the diff with the hub on the left and the device on the right, and the two resolutions; the destructive one only after the diff was opened | None |
| AC-4 | A new rollout over a target with offline devices | The form states the connected count it will change and the offline count it will skip, and previews the batches | None |
| AC-5 | A rollout that pauses | Its page states why and which devices caused it, and offers Resume and Abort | None |
| AC-6 | The audit page with a filter | Exactly the matching entries, reproducible from the URL, exportable | No entry can be edited or removed from any page |
| AC-7 | Any administration change | It is staged, shown as pending, diffed and committed through the existing path | Saved filters apply at once, because they are per-user state, not configuration |
| AC-8 | Adding a device | The page shows what the device needs to join, and the secret is never shown again once set | None |

### Moved in (owner ruling 2026-11-23)

Thomas ruled (voice-transcribed answer "1 b") that the fleet features of the
first release are reached through commands on every command surface, and that
their web pages and views come after the first release (`ai/META-DECISIONS.md`,
"Goal and scope"). With that ruling the fleet interface's part table moved from
`spec-fleet-1-device-registry` to
`spec-fleet-ui-2-estate-tree-and-device-tables` (closed 2026-12-29; documented in `docs/architecture/fleet-interface.md` and `docs/guide/fleet-interface.md`)
("Moved from fleet-1"), which names this spec as the owner of two parts:

| Part | Why here | Serves |
|------|----------|--------|
| `DivergencePart` | Its owner in `fleet-1`'s table, `spec-fleet-7-config-reconnect-resolution`, closed on 2026-11-19 without registering it; the divergence banner and diff are this spec's Device Config tab family. It reads `show fleet divergence name <name>` through the dispatcher | AC-3, and AC-9 below |
| `AccessPart` | Already this spec's (the access administration page) | The Access administration page |

The Config tab of a device stays here, after the first release, beside
`plan/post-release/features/spec-fleet-2-config-templates.md`, which owns the
`DeviceConfigPart` the tab reads. The first-release alarm Configuration resync
failed (`spec-fleet-10-drift-hash-chain`, closed 2026-11-27; `docs/architecture/fleet-alarms.md`, "Alarm kinds") points at a
command, not at this tab; its web binding to the Config tab is homed by
`fleet-10` in `docs/architecture/fleet-interface.md` (`spec-fleet-ui-9-tasks-notifications-and-alarm-pages`),
with the alarm pages.

| AC ID | From | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|------|-------------------|-------------------|-----------------------------|
| AC-9 | The `DivergencePart` registration (`fleet-1`'s part table, owner `fleet-7` closed) | A real build with the divergence part registered, and a device holding a local edit | The Dashboard and Config tabs show the divergence banner and the diff exactly as `show fleet divergence name <name>` answers them; a device that is not diverged shows no banner; a refused dispatch is an operator error the tab shows | None |

AC-9 writes the command with the spelling of its day. Today it is
`show fleet divergence | limit name <name>`, and the page runs that one.

### Added by the design on 2026-12-27

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-10 | A default ze, built without `ze_fleet_ui` | It has no `/fleet/` route, no device editor and no part of this spec. The general web editor sends the same pages, answers the same addresses and asks for the same permissions as before. A form posted with no page address, or by a script, is accepted as today: nothing asks which editor it comes from | What works without a page: `show fleet device versions`, the new audit keys and pages, `config.commit`, the divergence checks, `follow-template` and the task of a batch. The editor code of every ze can open an absent file, which only the device editor asks for |
| AC-11 | An account that may not see a device runs a divergence command for it, reads its versions, or posts one of its page actions | The refusal is the one an unknown device gets, no refusal or list names a hidden device, and nothing is changed or recorded for it | The two divergence reads run in the operator's own process on the hub's host. It has no Ze account, and the store's file permissions decide |
| AC-12 | The first commit for a declared device with no file, and two operators who both prepared one | The first commit creates the file, its version and its history row. The second is refused, its candidate is kept, and it can be reviewed against the new file | None |
| AC-13 | A first commit for a device its group's template serves | The confirmation says that the device leaves the template and the group's rollouts, and names Return to template as the way back. Without the confirmation nothing is written | None |
| AC-14 | A configuration, a difference, a held copy, a template or a declaration that holds secrets | No secret appears in a page, a fragment, a toast, a refusal, an audit row, an export or the answer of the new command | `show fleet device config`, the raw read `fleet-2` gives to an account that may write the file |
| AC-15 | More than 1,000 audit entries match a filter | The page reaches all of them page by page. The export holds the newest 1,000 and says that it left entries out | None |
| AC-16 | A value the hub does not hold: the account of a version, a device's answer, a count of changes, a part that is not built | The page says so in words. It shows no zero, no empty cell, no success and no "no changes" in its place | None |
| AC-17 | An account loses its right, a device is removed, or the hub freezes managed configuration, between opening the editor and the commit | The commit is refused with the reason and writes nothing | None |
| AC-18 | A template changed in the operator's candidate, and a device chosen for Preview | The masked rendering, and its masked difference against the version the device confirmed. The page counts the visible devices the commit changes at once and those that wait for a rollout. Taking the offer of a rollout adds the group's `rollout` block to the same candidate | When the device confirmed no version, or the hub no longer holds it, the page says so and shows the rendering alone |
| AC-19 | Resume, Abort and Force complete on a rollout | Resume asks retry or skip. Abort and Force complete need the typed name, checked on the server. Force complete says that devices not started keep their prior version | None |
| AC-20 | The Access page, over a profile that allows a command for some devices | The cell says some devices, with the count, and agrees with the decision the command gets | Console and diagnostics read "Not available" on a hub without `fleet-9` |
| AC-21 | Every page, fragment, refusal and redirect of a device's editor; and a request from such a page posted to each editor route of the hub, and to each route of another device | No address leads outside the mount, except the assets, the login page and the one link back to the device's Config tab. Each such request is refused, and the configuration, the candidate and the pending changes of the target are unchanged. A hub page is refused by a device's routes in the same way. On such a hub a request that would change something and names no editor is refused, with the reason and what to do. A page that names its editor works in a browser that hides the page address | Following a link to a hub page is allowed: it changes nothing. A script on such a hub must name the editor it writes to, and works when it does. A ze with one editor has no such check (AC-10) |
| AC-22 | A commit of a device's configuration whose web `allow-from` excludes the operator's address on the hub; and a request for a commit with automatic rollback on a device | The first commits. The second is refused with the reason, and no page of a device offers it | The general editor still refuses an `allow-from` of the hub that locks the operator out |
| AC-23 | Keep, on a device its template serves and on one with its own file; Keep without the confirmation; Keep and the `adopt` command after the hub's version or the held copy changed; the command with no `hub-version` | The dialog says what is replaced, what the device leaves, and the way back. The other cases are refused, and the hub's configuration, the held copy and the audit are unchanged | `hub-version none` is accepted when the hub serves the device no version, and only then |
| AC-24 | Return to template, by the page and by the command, on a running hub | The device is served its template's version and gets one push. Its own versions stay in the history, and one `config.follow-template` entry names the account. It is refused with the reason, and nothing changes, when the version shown is no longer the one stored, a candidate is staged, the template gives the device no version, the hub is frozen for it, the caller may not see the device, or the page's post has no confirmation | With the hub stopped, `ze data rm` removes the file as today |
| AC-25 | Two accounts each commit a device's configuration, and one commit is refused | Each commit starts one push task whose actor is that account, and records one `config.commit` with it. The refused one leaves no task, no entry and no mark | A write by an import or a restore names the hub, as `fleet-ui-9` says |
| AC-26 | One account opens a fifth device; 64 devices are open; Roll back to a version | The fifth opens, and the least recently used one closes with its pending changes kept. A 65th device is refused with the limit named. No answer of Roll back holds the raw text, and a request that carries a text in place of the hash is refused | None |
| AC-27 | Start on a previewed rollout while a commit of the hub's own configuration waits for its confirmation | The page shows the hub's refusal and its commands, starts nothing, and keeps the preview | None |

## Risks & Assumptions

| ID | Assumption | Evidence on 2026-12-27 | If it is false |
|----|------------|------------------------|----------------|
| A-1 | A stored version holds its time and content, and no account | `internal/component/config/storage/history.go`; `Storage.ListVersions` | The actor could be read from the store, and the audit join would shrink |
| A-2 | A reload of the hub is not needed for a client file, and its write observer tells the device | `docs/architecture/fleet-config.md`, "Config Storage (Hub Side)" | The commit would go through the hub's reload |
| A-3 | An editor cannot open an absent file today, and a first write records no version | `NewEditorWithStorage` returns the read error; `publishCommitted` writes the plain file when no version is active | Package 2c would be smaller |
| A-4 | The files that write an editor address are the 25 templates, the 17 Go files and `cli.js` of "Files to Modify" | A search of `internal/component/web` on 2026-12-27 for every route of the editor, every function that builds one, and every address attribute of a template | `TestEveryDeviceMountPageStaysInMount` fails and names the address. Until it is corrected, the check of the routes refuses what that address posts |
| A-5 | Masked configuration text still parses, so a tree can be drawn from it | `RejectMaskedSecretLeaves` exists because a masked text comes back through a form | Package 1c answers the outline of the tree beside the text |
| A-6 | Removing a declaration leaves the client's stored file | No code of the managed component deletes it. Package 6a proves it | The dialog's sentence changes with the behavior |
| A-7 | `fleet-2`'s reload plan can be asked for the affected devices without publishing | Its packages 5 and 7, not built | Package 7a renders each member with the resolver, within the bound of "The administration pages" |
| A-8 | The commit entry point of `fleet-ui-9` package 3a sets the account's mark around a write that the caller gives it as a function, such as the editor's own commit | "Who wrote a configuration" there: the entry point takes the device, the account, the surface and the write itself, which it runs between setting and clearing the mark | Package 1c changes the entry point in `internal/component/managed/hub/managed_serve.go` to that form, with every caller it has then, the adopt command in `internal/component/managed/cmd_divergence.go` among them. In either case package 1c gives the entry point the type of the audit entry, and moves the record of an adoption into it ("Rules that complete the Task") |
| A-9 | A running hub can remove a device's own file under one writer lock, keep its versions, and tell the device | `internal/component/config/storage/restore.go` commits under a guard the caller holds. `observeClientConfigWrite` in `internal/component/managed/hub/managed_serve.go` is three calls the command can make itself, because the observer is silent for a removed configuration key | Package 1e adds the missing part to `internal/component/config/storage/remove_config.go`, where the removal is |
| A-10 | The resolver of `fleet-2` can answer what the template gives a device that still has its own file | "Guarded use" there: the read of the direct file is an input of the resolver, so the command passes one that answers "absent" | Package 1e gives the resolver that input in `internal/component/managed/hub/managed_template.go`, with every caller it has then |

| Risk | Answer |
|------|--------|
| The mount changes the editor every ze ships | Packages 2a to 2h change no address and no permission of the general editor. The web tests of today stay as they are, and one test compares the addresses with those of today. The check of the editor's name exists only beside a device editor, so no test of today meets it |
| The device editors change the hub's own editor on a hub that has them: a page loaded before an upgrade, and a script, send no name | The refusal says to reload the page, or which header to send. Nothing is changed, and the guide names the header (package 2f) |
| A second editor manager per device costs memory | 64 devices, 4 per account, closed after an idle hour. Package 3c measures it |
| The access table judges every profile for every device | One page of 25 profiles at a time. Package 6b measures it for 1,000 devices |

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - a page reads commands through the dispatcher; edits go through the existing editor and commit
- [ ] `docs/architecture/fleet-config.md`, "The baseline and the hold" - the divergence the Config tab shows

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/web/fleetui/source.go`, `internal/component/web/fleetui/source_config.go` - `Source` is the union of six interfaces, `ConfigSource` among them; `fleet-ui-2` splits `ConfigSource` into the device config, config history, divergence, rollout, template, access and settings parts. `Divergence` holds two raw texts and an integer count, and the text of a version is raw
- [ ] `internal/component/web/fleetui/register.go` - `mustRegisterRoute` builds a route over the source and drops `RouteDeps`
- [ ] `internal/component/web/fleetui/handler_config.go` - `divergenceView` compares two raw texts line by line and shows the count as it is; every action answers a toast that changed nothing
- [ ] `internal/component/web/fleetui/handler_rollouts.go` - the form offers saved filters, tree groups and every device, and `rolloutPreview` cuts the batches in the page
- [ ] `internal/component/web/fleetui/handler_audit.go` - the page and the export filter the entries after the cut at 1,000; the change of an entry is found by comparing times
- [ ] `internal/component/web/fleetui/handler_admin.go` - `joinLines` writes no `source-address`, which the hub client requires
- [ ] `internal/component/web/editor.go` - `EditorManager` has one file, and one session per account name; at most 50 sessions, closed after an idle hour when the bound is reached
- [ ] `internal/component/web/webroute.go` - `RouteDeps` carries the renderer, the dispatcher, the one editor manager, the audit recorder and the authorizer
- [ ] `internal/component/web/handler_config.go`, `internal/component/web/rbac.go` - each step asks for a bare permission such as `config set`, with no file name
- [ ] `internal/component/cli/editor.go`, `internal/component/cli/editor_commit.go` - an absent file is a read error; `publishCommitted` records a version only for a file that has one
- [ ] `internal/component/managed/cmd_divergence_show.go` - `handleDivergenceList` and `handleDivergenceShow` work out the caller's devices with `ResolveFleetDeviceScope` (package 1a). `heldClientNames` keeps the visible names, and feeds the list and the refusal
- [ ] `internal/component/managed/cmd_divergence.go` - `handleDivergenceRevert` takes both hashes and records the account; `adoptArgs` and `adoptHeldLocked` take and check the held hash only; both handlers judge the device through `DivergenceTarget.servesVisible`, so a hidden one is refused as undeclared (package 1a)
- [ ] `internal/component/web/editor_commit_window.go` - `runCommitFrom` and `verifyCommitFrom` always build `RemoteCommitOrigin`; a manager with no confirm window refuses the window actions
- [ ] `internal/component/web/component_graphical_actions.templ`, `internal/component/web/component_graphical_import.templ`, `internal/component/web/component_graphical_values.templ`, `internal/component/web/component_graphical_supplied.templ`, `internal/component/web/component_config_recovery.templ` - each editor page draws them, and their forms post to fixed hub addresses
- [ ] `internal/component/web/render.go` - `renderComponent`, `writeComponent` and the two review functions render with an empty context
- [ ] `internal/component/web/handler_tools.go` - `RequireSameOrigin` checks the host of the page and not its path
- [ ] `internal/component/config/storage/restore.go` - `CommitConfigWithGuard` commits under a guard the caller holds, and refuses while a candidate is staged
- [ ] `internal/component/managed/hub/managed_serve.go` - `observeClientConfigWrite` marks the change, tells the device and refreshes its alarm
- [ ] `internal/component/managed/cmd_audit.go`, `internal/component/managed/hub/audit.go` - `FleetAuditQuery` has `Limit`, and no key sets it; the keys are `device`, `type`, `since` and `until`

**Behavior to preserve:**
- The addresses, permissions, templates and commit of the general web editor
- The named SSH session, the import, the restore and the revert of a client file
- The stale-hash refusals of the divergence commands, and their masking
- The confirm window, the lock-out check and the raw download of the hub's own configuration
- The export's columns, field names and formula guard

**Behavior to change:**
- The fleet pages act, over the real parts, where the prototype answers a toast
- `show fleet audit` answers a page and not every entry
- The divergence commands answer for the caller's devices only, and `adopt` requires the hub's version
- A running hub can remove a device's own configuration, by one command that names the version removed
- On a hub with device editors, and only there, a route of the editor refuses a change that comes from the page of another mount or names no editor

## Existing Mechanisms

| Mechanism | Source | Use in this design |
|-----------|--------|--------------------|
| Fleet Config page and admin actions | `internal/component/web/fleetui/handler_config.go`, `configTextFragment`, `offlineBanner`, `manageActionAnswer` | The prototype disables edit when a client is away and returns a toast for a mutation. Bind the real page to the named configuration editor and show the time of last contact independently of edit rights. |
| Declared-client write guard | `cmd/ze/hub/session_factory.go`, `undeclaredClientSessionRefusal` | The SSH-only factory verifies the declaration and refuses absent files. Its guarded existing-file behavior is the reference for authorization and change notification. The fleet web build needs its own authenticated binding and must support the proposed first commit without SSH. |
| Rollout and audit sources | `internal/component/web/fleetui/source_config.go`, `ConfigSource`; `handler_audit.go`, `auditExport.ServeHTTP` | Show the backend's structured rollout state and audit records. Export the filtered rows within the existing `auditExportMax` bound. |
| Divergence resolution | `docs/architecture/fleet-config.md`, “The hub's copy of a hold” | Read the held version and diff through the existing command and use the guarded adopt or revert operation. |
| Target-bound editor | `internal/component/web/editor.go`, `EditorManager.GetOrCreate`, `commitWithOrigin` and `applyCommittedContent` | The existing manager has one configured hub filename and a session per user. The design makes one more manager for each open device, with that device's file; the general web editor retains its current hub target. |
| Route wiring | `internal/component/web/webroute.go`, `RouteDeps`; `internal/component/web/fleetui/register.go`, `mustRegisterRoute` | Today the build drops the supplied dependencies. `fleet-ui-2` package 1e puts the dispatcher, the editor manager and the accepted tree in the viewer. This spec adds the factory of managers by configuration name, and keeps the mutation middleware. |
| Commit origin | `internal/component/web/editor_commit_window.go`, `runCommitFrom`; `cmd/ze/hub/session_factory.go`, `LocalCommitOrigin` for a named file | The mount states the origin. The general editor keeps the remote one, and a device mount takes the local one, as the named SSH session does. |
| Same-origin check | `internal/component/web/handler_tools.go`, `RequireSameOrigin` | It stays, and does not serve here: a device page and a hub page have the same host. The check of the route table compares the name each page sends, and only where device editors are registered. |
| Removal of a configuration under its lock | `internal/component/config/storage/restore.go`, `CommitConfigWithGuard`; the pointer functions of the same package | One function beside it removes the pointer and then the file, under the guard of the caller, and keeps the versions. `ze data rm` stays the tool of a stopped hub. |
| Versions of a file | `internal/component/config/storage/history.go`, `Storage.ListVersions`; `show config history` | Holds the time and content of each version of the hub's store. The new command joins them with the audit, for one device and with secrets masked. `show config history` names a file, checks no device and knows no answer of a device, so it cannot serve the page. |
| Pages of an answer | `internal/component/managed/cmd_alarms.go`, `first` and `cursor` of `show fleet alarm` | The audit command takes the same form. |
| Secret-safe differences | `internal/component/managed/cmd_divergence_show.go`, `divergenceDiff` and `divergenceChanges` | The command’s schema-based renderer masks all secret leaves. The page consumes those structured rows and refusal messages through the dispatcher. Ensure HTML, exports, toast bodies and failure messages expose no unmasked value. |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | One schema, one command registry, every interface | the door every change reads | "A command is declared once and reaches every interface." | agrees | The backend owns the command and structured result across command surfaces. The web UI consumes its result with the same user rights. |
| `docs/architecture/fleet-interface.md` | A source answers facts, the package derives | the // Design: page of internal/component/web/fleetui/handler_config.go | "A source answers facts only" | agrees | Authorization, desired and applied versions, rollout results and audit entries come from the hub. The page formats those facts. |
| `ai/doors/system.md` | One schema, one command registry, every interface | the door every change reads | "Adding a command to one interface by hand is the defect." | agrees | The versions, the audit keys, `hub-version` of `adopt` and `follow-template` are in the command registry first, and every surface has them. The batch list is in the answer of `fleet-5`'s `prepare`. Every action of a page is a registered command or an edit of a candidate. The preview of a template reads the viewer's web candidate, which no other surface holds, so it is no command. |
| `ai/doors/system.md` | The core knows nothing, and everything registers | the door every change reads | "Always-on code MUST NOT import a gated package." | agrees | Always-on code gains a neutral editor mount and a neutral factory by configuration name. The device editor and the parts are behind `ze_fleet_ui`, and `cmd/ze/hub/register_fleet_ui_manage.go` is their only importer (AC-10). |
| `docs/architecture/web-interface.md` | Per-User Editor | anchored to internal/component/web/fleetui/handler_audit.go | "The `EditorManager` creates independent `cli.Editor` instances per authenticated user." | agrees | Reuse independent editor sessions per authenticated user. The general manager still serves its original file. Each registered fleet target manager additionally binds its own validated client and configuration file; it cannot open another user’s or target’s candidate. |
| `docs/architecture/fleet-interface.md` | Design decisions | Fleet interface contract | "The proposed alarm defaults apply together. A missing relay grant stays visible while the device is offline. A measured alarm uses its existing threshold duration after reconnect. Causes match within one device. Thomas selected “Use all three defaults”." | agrees | This design changes no alarm rule. The settings page writes the thresholds the hub already reads. |
| `docs/architecture/fleet-interface.md` | Design decisions | Fleet interface contract | "Thomas chose the following rule for Resource high at reconnect. “End the old occurrence. Show a new alarm only if fresh samples qualify.”" | agrees | This design changes no alarm rule. |
| `docs/architecture/fleet-interface.md` | Design decisions | Fleet interface contract | "When a critical alarm becomes visible again after its cause clears, show its toast to an authorized viewer of the affected device. Thomas selected “Show the critical toast”." | agrees | This design sends no alarm toast. `fleet-ui-9` owns that one. |
| `docs/architecture/fleet-interface.md` | Design decisions | Fleet interface contract | "For Force complete on a staged rollout, Thomas chose “Leave unstarted devices on their prior version”." | agrees | The confirmation tells the operator that unstarted devices keep their previous version. |
| `docs/architecture/fleet-interface.md` | Design decisions | Fleet interface contract | "Thomas chose “Add the device Alarms tab”. The post-release device page offers the same authorized alarm rows as the device filter on the estate or group Alarms tab." | agrees | Configuration and rollout administration use the shared navigation, including the device Alarms tab. |

| `docs/architecture/fleet-config.md` | Config Storage (Hub Side) | The proposed fleet web editor and initial write | "The attached console, the web editor and the API config sessions edit the hub's own configuration only." | departs | Add the post-release fleet device Config tab as a separately authorized named-client editor. Ordinary web, API and attached-console sessions keep their hub scope. Permit the new fleet editor to create the direct client file on its first explicit commit. |
| `docs/architecture/fleet-config.md` | Config Storage (Hub Side) | First configuration on the fleet web surface | "The file must exist first; an import or a restore gives it its first version." | departs | The new fleet route prepares a candidate without writing a file. An authorized, confirmed first commit can create the initial direct version even before first contact. The existing named SSH workflow keeps its documented requirement. |
| `docs/architecture/fleet-config.md` | Config Storage (Hub Side) | Return to template | "so a client config (a configuration key) is still removed with the hub stopped." | departs | `ze data rm` keeps that rule. `follow-template` is one command that names the version it removes, checks it under the writer lock, keeps the versions and tells the device. The page is corrected by package 1e. |
| `docs/architecture/fleet-config.md` | What's New vs. Reused | Return to template | "a running hub refuses the removal of a client config" | departs | The same exception. The row is about `ze data rm`, which is unchanged. |
| `docs/architecture/fleet-config.md` | The baseline and the hold | `adopt` | "makes the copy the configuration the hub serves that client" | departs | It still does. The form printed on the page gains the hub's version, which is checked first. The page is corrected by package 1d. |
| `docs/guide/config-editor.md` | Commit Confirmed | the // Design: page of internal/component/web/editor_commit_window.go | "the configuration automatically reverts to the previous version" | agrees | True for the configuration Ze runs itself. The web editor of a device offers no such commit, because the hub cannot make a device revert. Package 2e adds that sentence to the page. |

| `ai/rules/plugins.md` | Directives | the // Design: page of internal/component/web/webroute.go | "Every RPC carries a YANG registration" | agrees | `show fleet device versions` has its node in the managed module's YANG. The web feature registers routes and declares no RPC. |
| `docs/architecture/appliance/remote-operations.md` | Live configuration upload | anchored to cmd/ze/hub/service_web.go | — | silent | The new browser route does not use the appliance SSH upload subsystem. Each target still requires its appropriate commit permission. |
| `docs/architecture/cli/command-completion.md` | The producers | anchored to cmd/ze/hub/service_web.go | "Every producer asks one predicate what its surface owes a command:" | agrees | The device selector and generic command line still use the caller-visible registered schema. Direct editor routes cannot widen command discovery. |
| `docs/architecture/doctor-and-health-checks.md` | The runtime phase: checks only the daemon runs | anchored to cmd/ze/hub/service_web.go | "A check over such state registers in the `runtime` phase, through the same `diagnostic.RegisterDoctorCheck` every other check uses" | agrees | Runtime doctor continues to see device apply errors reported by the managed service; an offline candidate has no fabricated apply result. |
| `docs/architecture/web-components.md` | Design Principles | anchored to cmd/ze/hub/service_web.go | "Server renders HTML, HTMX handles interaction." | agrees | Render the existing YANG tree and commit bar via templ. Submit authorized, target-bound server mutations under the existing middleware. |
| `ai/rules/repo-maintenance.md` | Directives | the // Design: page of internal/component/managed/register.go | "Update canonical discovery sources in the same change" | agrees | Each package corrects the pages it makes false, listed under "Documentation". |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-12-07 | "Do not build the fleet interface in ze by default" | agrees | The parts, the device editor and the audit export stay behind `ze_fleet_ui`. A default ze gains only what works without a page, listed in AC-10, and a neutral refactor of the editor's addresses. `template_preview.go` is built under `ze_fleet_ui` too, because only the page can use it. |
| `docs/architecture/fleet-interface.md` | Manage | the page this design changes | "Edit answers the prototype toast" | departs | Edit opens the editor of that device. The page describes the prototype, and package 3b corrects it. |
| `docs/architecture/fleet-interface.md` | Manage | the page this design changes | "at most `AuditEntriesMax` entries" | agrees | The export keeps the bound of 1,000 entries, and now says when it left entries out. |
| `docs/architecture/fleet-interface.md` | Actions | the page this design changes | "Nothing in the prototype changes anything." | departs | Over a real part an action runs its command or writes the viewer's candidate. Over the sample it still changes nothing. The page is corrected with the first real action. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "No default: refuse to start Looking Glass unless auth-mode" | agrees | No looking glass file changes. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Login form + session cookie (matching the web UI)" | agrees | The fleet pages use the web login as it is. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Gate the JSON API under the same per-user authentication" | agrees | The export and every new route sit behind the web server's one authentication. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Enforce each authenticated user's RBAC profile" | agrees | Every read and action runs as the request's account, and a request with no account is refused. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The web UI always requires a login, while a looking glass may be served open" | agrees | No route of this design answers without a login. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The shared-secret authentication mode, and the leaf that holds its value" | agrees | No authentication mode is added. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The looking glass is a public service that needs neither TLS nor authentication" | agrees | The looking glass is unchanged. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The RFC 8522 API follows the same rule as the rest of the looking glass" | agrees | That API is unchanged. |
| `docs/architecture/fleet-alarms.md` | Design decisions | decision of 2026-11-25 | "For a declared device that has never connected, Thomas chose “After the configured offline grace period from declaration”." | agrees | Adding a device on the page is a declaration like any other. A first commit for it does not touch that timer. |
| `docs/architecture/resolve.md` | Design decisions | decision of 2026-12-14 | "Ze itself never reads or uses `resolv.conf` at runtime on any platform" | agrees | Nothing here resolves a name. |
| `docs/architecture/resolve.md` | Design decisions | decision of 2026-12-24 | "Ze CLI commands obtain their DNS servers from the local Ze configuration" | agrees | Nothing here resolves a name. |
| `docs/architecture/resolve.md` | Design decisions | decision of 2026-12-24 | "Local CLI DNS configuration lives in the standard `ze.conf`" | agrees | No DNS setting is added. |
| `docs/architecture/aaa-tacacs.md` | Design decisions | decision of 2026-12-22 | "is handled as Nokia SR OS handles it" | agrees | No login method changes. The page's example of an `adopt` line gains `hub-version`. |
| `docs/architecture/cli/command-completion.md` | Design decisions | decision of 2026-12-10 | "completes its value from that declaration" | agrees | The key `outcome` completes from the outcomes its check reads. `actor`, `version` and `cursor` have no registry to list and offer nothing. |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "Configuration restore uses the active saved filter records in an existing backup" | agrees | Roll back stages an old version as a candidate and restores no backup. |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "During a live configuration restore, stage the selected configuration with its filter inputs" | agrees | The hub never applies a client file, so no live restore happens here. |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "Keep the BGP graceful-restart marker beside the database" | agrees | The marker is untouched. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-08-21 | "a command path names the subject and stops" | agrees | `show fleet device versions` names the subject. The device and the version are `limit` keys. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-30 | "It may narrow that answer, extend it, transform it" | agrees | `limit version` narrows the list to one row, and that row carries the text and the changes the list leaves out. The answer is a list of version rows in both cases. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-01 | "reserve storage for its restart marker before it is needed" | agrees | The restart marker is untouched. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "renders its scalar key-value block above" | agrees | The shared renderer draws one version's fields as a block and its changes below. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "are retired into `show bgp`" | agrees | No BGP command changes. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "are declarative through configuration editing and `commit`; no" | agrees | No interface command is added. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "The shell commands `ze interface up`" | agrees | The shell interface commands are untouched. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "Each operational subject owns one rich, logically nested data tree" | agrees | The stored versions of a device are a subject beside its inventory and its health, and a version's text and changes are nested in its row. No `diff` or `detail` subcommand exists. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "are standard pipe commands across subjects" | agrees | Every new narrowing is a `limit` key, and a page of the audit is the standard `first`. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "fits the terminal horizontally" | agrees | The shared renderer draws the answers. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "Every operational answer uses lists of rows carrying identity fields" | agrees | Versions, changes and batches are rows, each with its own `version`, `path` or `batch`. None is a map. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-24 | "Carry both fields with distinct meanings on all five commands" | agrees | No BGP peer row changes. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-17 | "Uniform route payload shape and pipe lookup" | agrees | No route row changes. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 | "One word typed after the command is the value of that selector" | agrees | `show fleet device versions` declares `name` as its one default selector. The audit command keeps `device`. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 | "names a view that command registers" | agrees | No view is registered. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 | "A word left over after a command's declared grammar" | agrees | The dispatcher refuses any further word. No handler reads one. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "The type belongs to the command's key" | agrees | `name`, `version`, `actor`, `outcome` and `cursor` each declare their type, so an outcome that does not exist is refused and never answered with no rows. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "the value is a registered BGP address-family name only" | agrees | No address family key is involved. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-13 | "Before the first release Ze owes no backward compatibility to its own earlier command spellings" | agrees | AC-9 was written with an earlier spelling. The page runs today's, and nothing recognises the earlier one. `adopt` without `hub-version` is not kept either. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "whose name is the name of one of that command's child commands" | agrees | `show fleet device` has no view named `versions`. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-11 | "A configured object whose name is the word of a child command" | agrees | A device named `versions` is reached by `show fleet device \| limit name versions`. The warning is derived from the command registry, so the new child is covered with no edit. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-12 | "is an IP form and only an IP form, as on other routers" | agrees | No RIB command changes. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-12 | "it narrows the command's own data, in the daemon or the plugin, before the command answers" | agrees | The audit store applies `actor` and `outcome` before it cuts a page, which is what makes the filter exact (AC-6). |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "The BGP peers are their own subject" | agrees | No BGP command changes. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "answers the peer rows themselves, a list, not the overview record" | agrees | No BGP peer answer changes. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "answers the BGP summary as the summary command of the other NOSes does" | agrees | No BGP summary changes. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "the state cell of each peer of" | agrees | No BGP state cell changes. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-15 | "A transition row of" | agrees | No BGP history row changes. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-17 | "Every operational JSON key and every displayed CLI table heading is plain English" | agrees | The new keys are plain words in lower case with hyphens, such as `stored-at` and `has-more`. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "When you have a list of peers you index them by peer name" | agrees | The device key is `name`, as on every other `show fleet device` command. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "we also want to be able to filter per the destination ip" | agrees | No BGP peer key changes. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "selects peers in remote AS 65001" | agrees | No BGP peer key changes. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "selects a configured name only" | agrees | No BGP peer key changes. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-21 | "A named commit holds announcements through its own action" | agrees | That is the BGP announcement commit, which is no fleet operation. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "it keeps the line intact and places an inline" | agrees | The implied display is unchanged. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "Everything on the bus is a participant named by its configuration path" | agrees | The pages send nothing on the bus. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "replaces the destinations its messages have by registration" | agrees | No participant or destination is added. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "limits who may address a participant" | agrees | No participant is added. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A send and a receive allow-list of message names" | agrees | No bus message is added. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "compile into one filter per participant" | agrees | No bus filter changes. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "The bus does not arbitrate between participants" | agrees | No bus role is added. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "One display shows every registered default beside what the operator wrote" | agrees | No default is added. The settings page links to the setting it shows. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-24 | "Keep allowing plaintext gNMI on loopback" | agrees | No API listener changes. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-22 | "REST, gRPC and gNMI give no access to a caller that did not log in" | agrees | The new command reaches those surfaces with the caller the transport authenticated. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-04 | "Route distribution that is not normal BGP distribution is controlled on the bus only" | agrees | No route is distributed. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-08 | "An origin NLRI that carries an explicit `path-information`" | agrees | No route is originated. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-08 | "The dissemination role graph is compiled once per input generation" | agrees | The graph is untouched. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-14 | "commits its recorded changes (delta against its starting configuration)" | agrees | The device editor is the web editor, so it commits the operator's own changes and shows an overlap with another commit for confirmation, as the web does. No API session gains a device. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "The short form at the edge of the tree is a screen display only" | agrees | The Config tab's tree is the web config view. The version text a command answers, and every stored version, are in the full block form. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "A list the printer groups into one multi-entry block" | agrees | The printer is unchanged. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A validation hint whose line is the line that opens a context" | agrees | The hint display is unchanged. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A deactivated list entry never shares its key with another entry" | agrees | The editor's own refusal applies to a device's candidate too. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-08 | "refuses a config name the folder's store holds as a stored config" | agrees | The device editor opens stored configurations through the daemon's store only, and never a loose file. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-18 | "of a BGP peer, a group and a dynamic group holds `password` alone" | agrees | No BGP setting changes. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-23 | "an address belongs to the peer or to the group, never to both" | agrees | No BGP setting changes. A device's commit is refused by the same validation. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-25 | "A duplicate watchdog route" | agrees | No route setting changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "hash of the yang we pre-compiled" | agrees | The changed command module makes the cache stale, as the ruling asks. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "A fresh download generates the built-in YANG cache on its first build" | agrees | No generated YANG file is committed. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-02 | "follow shell key conventions" | agrees | No key binding changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-10-12 | "MUST NOT exist in a binary that does not carry X" | agrees | This design adds no configuration leaf. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-11-24 | "Move them together with BGP BFD into BFD's compound-gated augment" | agrees | No BFD leaf changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-11-24 | "Standardize all BFD clients on the BGP form" | agrees | No BFD client changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "offers adoption when it opens" | agrees | That is for SSH and the attached console. The web editor of a device resumes the operator's own web session, as the web editor does today. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "The adoption offer is by identity (account and origin)" | agrees | No adoption is offered on the page. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "Adopting requires the `config set` permission" | agrees | No permission for adoption is added. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "Only the sessions of the same user and the same origin are offered" | agrees | A device editor shows the pending changes of its own account and origin only. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-09 | "The config editor's session verbs are verb first" | agrees | No editor verb is added. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "are checked by the service itself, on the connection or datagram it receives" | agrees | No listener or source list is added. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "WireGuard, whose socket the kernel holds" | agrees | WireGuard is unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "is Ze's one named list of addresses and prefixes" | agrees | Address groups are unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "Refuse the commit: a deny, drop or reject rule that names an empty address group" | agrees | The commit validation is shared and unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "may stand alone in any address list and means nobody" | agrees | Address lists are unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "is accepted and blocks nobody: writing `none` is explicit" | agrees | Address lists are unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "is superseded where it refuses a blocking rule naming a group that holds" | agrees | Address groups are unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Every named definition a config references by `@name` lives under `policy`" | agrees | No named definition is added. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "An address group names each source of its members by the form of its entries" | agrees | Address groups are unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "A list may name a defined empty group alongside other members" | agrees | Address groups are unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Keep `address-group` with `cidr`" | agrees | Policy groups are unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "is refused even beside usable literals or groups" | agrees | Address groups are unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "The longest matching prefix wins across service" | agrees | No source list is added. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Equal-length matches on both service lists deny access" | agrees | No source list is added. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "A management access change that would lock out the committing session" | agrees | A commit of hub configuration goes through the web editor's own confirm window. A client's file cannot lock the operator out of the hub, so a device's commit has the origin of a local session, as the named SSH session has (AC-22). The general editor keeps the check. The review of a device's commit says that the device rolls nothing back by itself. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "root against data-plane pruning at startup" | agrees | Startup is unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Investigate chained set lookups and XFRM marks" | agrees | IPsec is unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "has at most one membership source among" | agrees | Address groups are unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "accepts HTTP and HTTPS without a scheme warning" | agrees | Address groups are unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "modifier for the complement of membership" | agrees | Address groups are unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Refuse inversion on an empty placeholder or explicit" | agrees | Address groups are unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-14 | "The 2026-12-12 row above is narrowed under the Linux" | agrees | Address groups are unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-18 | "2-tuples stay separate from unary" | agrees | Address groups are unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-18 | "as a 6th mutually exclusive firewall-augmented membership source" | agrees | Address groups are unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-20 | "The two 2026-12-18 rows above are superseded" | agrees | Address groups are unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-21 | "factor it into a reusable grouping or typedef" | agrees | No configuration structure is written twice. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-21 | "for the fixed MSS in firewall and policy routing rules" | agrees | Neither setting changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "Every service that contacts a configured server states the source address of its packets" | agrees | The hub contacts nobody for these pages. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "is set on each server, not once for the service" | agrees | No outgoing connection is added. The join configuration names the device's `source-address` with a comment, because the device connects to the hub. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "Ze has no built-in server" | agrees | No server is contacted. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "An IPsec peer that Ze connects to follows the source address rule of a server" | agrees | IPsec is unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "Completion lists the well-known public DNS servers" | agrees | That completion is unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-24 | "On a service that binds its own listeners" | agrees | No listener is added. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-24 | "stands with the earlier-configuration start path" | agrees | Startup is unchanged. |
| `docs/architecture/fleet-config.md` | Design decisions | Decision of 2026-11-23 | "A reload that changes the certificate a serving hub's managed listener presents installs it on the running listener at that reload: the next handshake presents the certificate the configuration names, the listener keeps its socket and no session is closed, as the web and looking glass listeners do. The certificate stays in the configuration's `pki` block. In Thomas's words (voice-transcribed): "Keep the certificate in the configuration." and "In that case on commit we can perform the certificate change on the listener."" | agrees | Client-file commits do not reload the hub or restart its listener. Its serving certificate follows the existing managed reload rule. |
| `docs/architecture/fleet-config.md` | Design decisions | Decision of 2026-11-25 | "Thomas chose “Allow first provisioning and later edits from the device’s web Config tab”. An authorized operator can commit the first or a later version of a declared device’s configuration while it is offline, through the post-release fleet web surface." | agrees | Implement the approved post-release fleet editor extension, including first creation and subsequent offline edits. Ordinary web sessions keep their existing target. |

## Data Flow (MANDATORY)

### Entry Point
- A Config tab, rollout, audit, template or administration page request on the hub's fleet interface.

### Transformation Path
1. The page asks its part through the dispatcher-backed source.
2. A change is staged in the operator's candidate and committed through the existing path.

### Changed-Wire Census

**Search evidence:** Searched the fleet page and templ form writers, route construction, JavaScript, the general web editor, managed divergence commands, managed .ci tests, browser .wb tests and shell/Python carriers for manageActionAnswer, configTextFragment, rolloutPreviewFragment, auditExport, divergenceDiff, hx-post and client-<name>.conf. The current prototype form and the real masked daemon diff confirm both ends before the live wiring. The new device editor is a proposed scoped HTTP binding over present storage semantics.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Fleet device editor | writer | Device Config tab and `internal/component/web/fleetui/page_config.templ` manage form; authenticated browser | The existing form submits the selected action to its server URL. Current prototype actions return a toast. | Carry a validated fleet device identity, an isolated candidate handle and its expected version on mutation. Never accept an arbitrary filename. |
| Fleet device editor | reader | `internal/component/web/fleetui/register.go` mustRegisterRoute, `handler_config.go` manageActionAnswer and the new `fleetui/target` package over `web/editor.go` | The registered route ignores RouteDeps today; the general manager manages the hub’s own file. | The fleet binding checks session, target and action at every call and routes to the guarded client-file candidate. The general manager keeps its existing scope. |
| Managed desired configuration | writer | Target-scoped fleet editor commit; the existing named SSH editor, import, restore and adopt writers described in fleet-config.md | The active client file keys the configuration the next fetch will serve. The existing write observer drives notification. | Add the confirmed first or subsequent device-tab commit. Keep existing version guards, secret masking and delivery semantics. |
| Managed desired configuration | reader | `internal/component/managed/hub/managed_serve.go` (the managed server's configuration fetch), managed registry/version readers, DeviceConfigPart and the named file editor | The hub already serves selected desired bytes and tracks actual replies separately. | Use actual version and fetch/ACK/hold evidence. Editing an offline device cannot produce an applied result. |
| Editor address | writer | The templates and Go files of `internal/component/web` listed under "Files to Modify", and `internal/component/web/assets/cli.js` | Each writes a fixed address such as `/config/action`, `/config/set/` or `/show/`. | The value of the general editor does not change. Under a mount the same writers put the prefix before it. On a hub with device editors a plain form's address also carries the name of its editor. |
| Editor address | reader | The routes of `cmd/ze/hub/service_web.go`, `internal/component/web/register_config_recovery.go`; the browser; the `.wb` tests under `test/web` | The hub registers one route for each address. | One table registers them for every mount, removes the prefix, and where device editors are registered compares the name sent with the route's mount. |
| Name of the editor, `X-Ze-Editor` | writer | The body of `internal/component/web/page_layout.templ` and `internal/component/web/page_workbench.templ`, the address of each plain form, `internal/component/web/assets/cli.js`; a script of an operator | No such name exists today. | Written only where device editors are registered. |
| Name of the editor, `X-Ze-Editor` | reader | The check in `internal/component/web/editor_name.go` | No such reader exists today. | Read and removed before the handler. Where no device editors are registered nothing reads it. Where they are, a wrong name is refused after the last device is removed too. |
| `adopt` command line | writer | An operator; the fix lines of `internal/component/managed/doctor.go` and `internal/component/managed/register_doctor_codes.go`; `adoptThroughDaemon`; the page; the fixtures `internal/test/fixture/misc_fixture_managed_fleet_divergence_adopt.go`, `internal/test/fixture/misc_fixture_managed_fleet_doctor.go`; the template tests of `fleet-2` named under "Files to Modify" | The line names the device and the held hash. | Each writes `hub-version` as well. A fix written on the device, which cannot know it, shows the placeholder that revert shows. |
| `adopt` command line | reader | `internal/component/managed/yang/ze-managed-cmd.yang`, `adoptArgs` | `version` is required. | `hub-version` is required too, and is a version or `none`. The form without it gets the ordinary refusal of a missing word. |
| Held configuration diff and resolution | writer | `internal/component/managed/cmd_divergence_show.go` divergenceDiff and divergenceChanges; the confirmation form for guarded adopt and revert | The daemon produces schema-masked structural rows and the operator’s compared versions. | Use the structured result and retain both compared versions where the resolution command requires them. |
| Held configuration diff and resolution | reader | Fleet DivergencePart and `handler_config.go`; daemon handlers in `internal/component/managed/cmd_divergence.go`; CLI/API recipients | The Config tab displays a diff, and the command owner checks the held version before a change. | Surface permission and stale-version refusals. Browser HTML and exports carry only the masked diff. |
| Rollout and administration actions | writer | `page_rollouts.templ` and `handler_rollouts.go` rolloutControls and rolloutStart; `handler_admin.go` and the manage forms | The forms already identify preview/action subjects and selected targets. | Keep the form and confirmation flow; submit the authenticated command or approved configuration target. |
| Rollout and administration actions | reader | `handler_rollouts.go` rolloutPreviewFragment, `handler_config.go` manageActionAnswer and the corresponding managed command/config owner | Today the preview reads current device views. The mutation path is currently demonstrative. | The preview becomes the hub's `prepare` answer for one group, and Start carries its digest. Every write runs as the viewer. |
| `show fleet audit` answer | writer | `internal/component/managed/cmd_audit.go` handleFleetAudit, over `ManagedAuditStore.Query` in `hub/audit.go` | It answers `entries` with no bound and no cursor. | Rows keep their fields. `has-more` and `cursor` are added beside `entries`, and a page is at most 1,000. |
| `show fleet audit` answer | reader | The fleet audit part, every command surface, and `test/managed/fleet-audit-log.ci` | The test reads rows of a short trail. | It passes unchanged. A script that wants more than 1,000 entries follows the cursor. |
| Audit export | writer | `internal/component/web/fleetui/handler_audit.go` auditExport.ServeHTTP, writeAuditCSV and writeAuditJSON | The handler selects CSV or JSON and serializes entries through its bounded export path. | Apply the same authorized query as the page, mask secrets and preserve documented size and escaping rules. |
| Audit export | reader | Browser download links from auditExports and external CSV/JSON readers | The current structured download is exposed by the export route; callers can consume either representation. | Preserve columns, JSON field spellings and escaping for existing clients while drawing rows from the real audit owner. |

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Web to daemon, reads and actions | The viewer's dispatcher, with the account and the remote address of the request | No |
| Web to storage, a device's file | The editor manager of the device, over the store the web server holds | No |
| Fleet pages to the managed server | `cmd/ze/hub/register_fleet_ui_manage.go`, because `fleetui` imports `web` only and `managed/hub` imports no web package | No |
| Page of one mount to the routes of another | Refused by the check of the route table, by the name the page sends (AC-21) | No |
| Web editor to the commit entry point | The commit scope of the device's manager, filled by `register_fleet_ui_manage.go` | No |

### Integration Points
- `fleet-ui-2` supplies the slots, the viewer and the not-available state. `cmd/ze/hub/register_fleet_ui_manage.go` fills three slots, and withdraws nothing the hub still uses when it stops.
- The device editor needs the store, the schema, the validator and the factories the web server already builds. `RouteDeps` hands them over as one function that makes an editor manager for a configuration name, so no fleet word enters the shared package.
- A device that is removed or declared again closes its open editors at the next request. Its draft stays in the store, and the editor refuses to commit it while the device is not declared.
- A commit records the version the hub wants. Only an answer of the device says that it applied.

### Rules that complete the Task

The approval covers the Task as it is written, so these rules stand here. Each
names the sentence it completes. Where the two differ, the rule here is the one
to build.

**Who wrote a version.** "What the hub answers" says that `actor` and `summary`
come "From the `config.commit` entry". Two other actions decide which version the
hub serves, and each has an entry type of its own. One action records one entry
in the fleet's audit, with the type of the action. The commit entry point (A-8)
writes it, so its caller gives the type with the write.

| Action | Its one entry | Version the entry names |
|--------|---------------|-------------------------|
| A commit in the editor of a device, Roll back and a first commit included | `config.commit` | The version committed |
| `adopt`, and Keep on the page | `divergence.adopt`, as today, with the same metadata | The version adopted |
| `follow-template`, and Return to template on the page | `config.follow-template` | The template's version, and the previous one beside it |

- `actor` and `summary` of a version come from the newest successful entry of
  these three types that names it. So a version never reads "Not recorded" while
  one of these entries names its account.
- `adopt` records no `config.commit`. Its handler calls `RecordAudit` itself
  today. That call goes when the entry point records, or one adoption would have
  two entries.
- `divergence.revert` writes no version. It keeps its own entry and is not read
  for `actor`.
- `config.push`, `config.ack` and `config.reject` give the device's answer and
  never an actor.
- The daemon's own audit log (`show audit`) is another log. It keeps its
  `fleet-divergence-adopt` action.

**When a hub has device editors.** "A device page cannot act on the hub" says that
the device editor "registers its mounts from its own gated package". The tag is
not enough: the mounts exist while the accepted configuration of the hub declares
at least one device. A `ze_fleet_ui` build that declares none is a ze with one
editor. It has no second mount, its pages carry no name, nothing asks for one, and
`/fleet/edit/` answers 404. The managed server cannot be the sign, because it
starts with no device too. The web server starts before it, and a reload can
declare the first device, so the question is asked at each request and not once at
the start. A page that was open when the first device was declared gets the
refusal that says to reload it.

`fleet-ui-2` package 3b lands this question first, for its own AC-20. `fleetui`
holds it as one function, and `cmd/ze/hub/register_fleet_ui_estate.go` answers it
from the accepted configuration. Package 3c here asks that same function before
every request to a device editor, and adds no second check.

**When Push config opens the rollout form.** The bulk action Push config of
`fleet-ui-2` (its AC-21, package 8c) opens the form for one staged group, with the
number of selected devices in the address, as `selected`. The form of this spec
replaces the form of that package and keeps the address and the sentence: "Target:
the whole group edge, 12 devices. You selected 5 of them." The number is for
display only, from 1 to `DevicesMax`, and a value outside that range is left out.
The target stays the whole group. Package 4b builds this.

**Who sees a change control of an administration page.** This completes "The
administration pages". The Config tab asks, before it draws an edit control, for
the permission the server asks when the change is posted. An administration page
asks the same question for the hub's own configuration, which has no file name.

- `changeAction` and `removeAction` of `handler_admin.go` build every such
  control, so they ask the question. The creating action of a section asks it
  too. Package 6a builds this, and the pages of 6b and 7b use it.
- An account without the right reads the page with no add, edit, remove, rename,
  reorder or change control. The address of the add form (`id=add`) answers the
  unauthorized state.
- The server asks again when a change is posted. It refuses the change, and the
  candidate stays as it was.
- A saved filter is the state of the account that saved it. Its actions declare
  that they need no right on the configuration.
- Add device in the header of the estate pages is `fleet-ui-2` package 8b, by the
  same question.

**How many rows an administration page draws.** The Devices and Labels pages draw
one page of rows, with the pagination of the devices table (25, 50 or 100),
because a hub can declare 4,096 devices. Package 6a builds this.

**What a device mount leaves out.** "The addresses of a mounted editor" lists what
a device's editor does not draw. Three more rules belong to it:

| Subject | Rule |
|---------|------|
| Buttons of related tools | `component_list_table.templ` can draw them for a table and for a row, and they post to `/tools/related/run`, which a device does not have. Only the Workbench fills their two lists (`enrichWorkbenchTable`). A device mount never fills them, so no button is drawn |
| The `ze-ui-mode` cookie | The browser sends it to every address of the hub. A device mount does not read it, nor `ze.web.ui-mode`: it always serves the YANG editor |
| "Config changed" banner | A commit of a device's configuration changes nothing in the hub's own. The commit and action handlers of a mount get no event broker, and no `WindowNotices` runs for its manager. So a viewer of the hub's editor sees no banner |

**The addresses `cli.js` reads.** The same section says that `cli.js` puts the
prefix "before every address it builds". It also takes addresses apart, with
patterns that expect `/show/` at the start. In these places it removes the prefix
first:

| Function in `cli.js` | What it reads | What it does with it |
|----------------------|---------------|----------------------|
| `showAddEntryOverlay` | The address in `data-base-url`, against `/^\/show\//` | Removes the prefix, makes the `/config/add-form/` address, and puts the prefix before it. The `/show/` that `initActions` uses when the attribute is absent follows the same way |
| `showRenameOverlay` | The address in `data-url`, against `/^\/show\//` | The same, for `/config/rename/` |
| `deleteEntry` | `window.location.pathname`, against `/^\/show\//` | Removes the prefix and gives the rest to `refreshDetail` as a YANG path. A prefix left in would ask for a path that does not exist |

Without this the first two would ask for a `/show/` page, and the overlay would
not open or the rename would not be saved. The other reads keep the prefix:

- `redirectToLogin` sends the whole page address as `return_to`, so the login
  returns to the device's editor.
- An `HX-Redirect` is followed as the server wrote it, with the prefix in it.
- `redirectedToLogin` compares with `/login`, which has no prefix.
- The reads of `/cli` and of the page's query belong to the command line and the
  terminal, which no device page has.

**What package 1a changed.** "What the hub answers", "Dependencies and readiness"
and "What changes" describe the divergence commands before commit 137609edeb.
Since that commit the list, the show, `revert` and `adopt` act in the daemon only on
the devices the caller may read, and the list has its own daemon handler,
`handleDivergenceList`. `adopt` still checks the held hash only, until package 1d.

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| A diverged device's Config tab on a real build | → | the divergence part over `show fleet divergence \| limit name <name>` | `test/web/fleet-config-divergence-live.wb` |
| A newly declared or previously connected offline device's Config tab | → | the named config session, commit and stored version history | `test/web/fleet-config-offline-edit.wb` |
| `show fleet device versions` on SSH and the API | → | the versions join in `managed_versions.go` | `test/managed/fleet-device-versions.ci` |
| `show fleet audit` with a filter and a cursor | → | `ManagedAuditStore.Query` | `test/managed/fleet-audit-pages.ci` |
| A divergence command from an account restricted to one device | → | `ResolveFleetDeviceScope` in both divergence files | `test/managed/fleet-divergence-scope.ci` |
| The new rollout form on a real build. The test then selects the rollout in the table and loads its address again: the same rollout is selected (AC-2 of the umbrella) | → | `prepare` and `start` through the viewer's dispatcher | `test/web/fleet-rollout-live.wb` |
| The audit page and its export links | → | the hub walk of `handler_audit.go` | `test/web/fleet-audit-live.wb` |
| `request fleet device name edge-01 follow-template version <hash>` on a running hub | → | `cmd_follow_template.go`, the removal in the store, and the push | `test/managed/fleet-follow-template.ci` |
| `update fleet divergence name edge-01 adopt version <hash> hub-version <hash>` | → | `adoptHeldLocked` with both hashes | `test/managed/fleet-divergence-adopt.ci`, changed |
| A request from a device's editor page to `/config/action` of the hub | → | the check of the route table in `editor_routes.go` | `test/web/fleet-config-offline-edit.wb` |
| Add a device, review and commit | → | the hub candidate and `/config/commit` | `test/web/fleet-admin-live.wb` |
| Preview on the page of a template | → | `template_preview.go` over the candidate | `test/web/fleet-template-preview.wb` |

## 🧪 TDD Test Plan

### Unit Tests

A test of a page runs over a scripted dispatcher that records the command, the
account and the address of each call.

| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestDivergencePartReadsDivergenceCommand` | `internal/component/web/fleetui/manage/parts_test.go` | AC-9, including refusal from the dispatcher | |
| `TestDivergenceCommandsHideOtherDevices` | `internal/component/managed/cmd_divergence_test.go` | AC-11: list, show, refusal text, revert, adopt; no record is written | |
| `TestAuditQueryActorOutcomeCursor` | `internal/component/managed/hub/audit_test.go` | AC-6, AC-15: exact matches, no row twice or lost over pages while entries arrive | |
| `TestAuditCommandBounds` | `internal/component/managed/cmd_audit_test.go` | AC-15: the bound with no count, `has-more`, a refused outcome and cursor | |
| `TestDeviceVersionsJoinsStoreAndAudit` | `internal/component/managed/hub/managed_versions_test.go` | AC-1, AC-2, AC-16: no account, no answer, a version only the audit names, one text committed twice | |
| `TestDeviceVersionsMasksEverySecret` | `internal/component/managed/cmd_versions_test.go` | AC-14: text and changes, a text that cannot be parsed, a hidden device (AC-11) | |
| `TestCommitRecordsAccount` | `internal/component/managed/hub/managed_versions_test.go` | `config.commit` holds the account, the surface and the version | |
| `TestVersionActorFromEveryWriter` | `internal/component/managed/hub/managed_versions_test.go` | AC-1, AC-16, AC-25: a version written by a commit, one by an adoption and one put in service by a return to the template each name their account. One text committed by one account and adopted by another names the later one. A failed entry, a revert, a push and an answer give no actor. A version none of the three types names has none | |
| `TestAdoptRecordsOneEntry` | `internal/component/managed/cmd_divergence_adopt_test.go` | AC-23, AC-25: one adoption leaves one `divergence.adopt` with the account and its metadata of today, and no `config.commit`. `show fleet device versions` then names that account. A refused adoption leaves none | |
| `TestDeviceMountDrawsNoRelatedTools` | `internal/component/web/editor_mount_test.go` | AC-21: a list of a test schema that declares a related tool for the table and one for a row, because the shipped schema declares row tools only (`peer-detail` of a BGP peer), on a device mount, with and without the cookie `ze-ui-mode=workbench`: no `/tools/related/run` and no `data-tool-id`. The Workbench of the hub draws both for the same list. It is a case of the page walk, `TestEveryDeviceMountPageStaysInMount` | |
| `TestDeviceMountIgnoresTheWorkbenchCookie` | `internal/component/web/editor_routes_test.go` | AC-21: `/show/` of a device mount answers the YANG editor with the cookie `ze-ui-mode=workbench`, and with `ze.web.ui-mode` set to `workbench` | |
| `TestNoDeviceMountWithoutDevices` | `cmd/ze/hub/register_fleet_ui_manage_test.go` | AC-10, AC-21: a build with `ze_fleet_ui` whose hub declares no device answers 404 under `/fleet/edit/`, its pages hold no editor's name, and a form with no name is accepted. After a reload that declares the first device the mount answers, the pages hold the name, and the form with no name is refused. After the last device is removed the first state is back | |
| `TestDeviceCommitShowsNoHubBanner` | `cmd/ze/hub/register_fleet_ui_manage_test.go` | A viewer connected to `/events` of the hub gets no `config-change` when a device's configuration is committed, by the Commit button and by the commit action. The same viewer gets one when the hub's own is committed | |
| `TestMountedScriptReadsAddresses` | `internal/component/web/editor_mount_test.go` | AC-21: `cli.js` has the three reads of "Rules that complete the Task" and no other pattern or comparison over `/show/`, and each goes through the one function that removes the prefix. `fleet-config-offline-edit.wb` proves the three in a browser | |
| `TestEditorMountGeneralAddressesUnchanged` | `internal/component/web/editor_mount_test.go` | AC-10: with one mount registered, every address and permission of the general editor is the one of today, and no page holds the name of an editor | |
| `TestEditorAcceptsFormWithoutPageAddress` | `internal/component/web/editor_routes_test.go` | AC-10, AC-21: the same change is posted to the hub's editor with no page address, no `Origin` and no editor's name. With one mount registered it is accepted. With a device mount registered as well it is refused with the message, and the candidate is unchanged | |
| `TestEveryDeviceMountPageStaysInMount` | `internal/component/web/editor_mount_test.go` | AC-21: walks every page kind and fragment of a device mount, with an editor and a reader, pending changes, a conflict, a refusal, a history and the recovery page. It collects every address of the markup, the answer headers and the fix lines, and fails on one outside the mount. A render with no mount fails | |
| `TestEditorRoutesRefuseAnotherMountsPage` | `internal/component/web/editor_routes_test.go` | AC-21: for each row of the route table, a request of a device page to the hub, of a hub page to a device, and of one device's page to another, with the name in the header, in the query, in both, in two that differ, and with none. Each is refused and the candidate and the file are unchanged. The right name with no page address passes, in the header and in the query, and the handler sees no trace of it. Every form and htmx element of the hub's own pages carries the name | |
| `TestEditorRouteTableIsComplete` | `cmd/ze/hub/editor_routes_test.go` | AC-21: every route the hub registers under `/config/`, `/show/`, `/fragment/`, `/monitor/`, `/cli`, `/tools/`, `/admin/` and `/events` is a row of the table, and a device answers 404 for each "hub only" row | |
| `TestDeviceCommitUsesTheLocalOrigin` | `internal/component/web/editor_origin_test.go` | AC-22: a device file whose web `allow-from` excludes the operator commits and verifies. The general editor refuses the same change of the hub's file | |
| `TestDeviceMountHasNoAutomaticRollback` | `internal/component/web/editor_origin_test.go` | AC-22: no form, and `confirmed`, `accept` and `abort` are refused while the hub's own window is open and stays as it was | |
| `TestCommitScopeRunsOncePerCommit` | `internal/component/web/editor_origin_test.go` | AC-25: the scope gets the account, the commit runs inside it, and a refused commit is reported to it | |
| `TestAdoptRefusesStaleHubVersion` | `internal/component/managed/cmd_divergence_adopt_test.go` | AC-23: a hub version committed since, `none` when one is served, a version when none is served, and a line without the word. The copy and the file are unchanged, and no entry is written | |
| `TestRemoveConfigKeepsVersions` | `internal/component/config/storage/remove_config_test.go` | AC-24: pointer first and file second, a stop between the two still reads the same text, a staged candidate refuses, the versions stay | |
| `TestTemplateResolvesWithoutDirectFile` | the template resolver test of `fleet-2` | AC-24: for a device that has its own file, a read that answers "absent" gives the template's version, and the released text for a staged group. The normal read still gives the device's own file | |
| `TestFollowTemplate` | `internal/component/managed/cmd_follow_template_test.go` | AC-24: each refusal of that criterion with nothing changed; one notice to the device; the audit entry; a stored revert becomes void | |
| `TestEditorOpensAbsentFile` | `internal/component/cli/editor_absent_test.go` | AC-12: nothing is written before the commit, the first commit records a version, a file created meanwhile refuses it. A file removed meanwhile refuses a later commit and keeps the candidate | |
| `TestTargetEditorChecksEveryStep` | `internal/component/web/fleetui/target/target_test.go` | AC-17: each step asks for its permission with the file's name; visibility, declaration and freeze are read again at commit | |
| `TestTargetEditorIsolatesDevicesAndAccounts` | `internal/component/web/fleetui/target/target_test.go` | AC-1, AC-26: two devices, two accounts, no shared candidate; the fifth device of one account closes its oldest and keeps the draft; the bound of 64 and the idle close | |
| `TestTargetFirstCommitLeavesTemplate` | `internal/component/web/fleetui/target/target_start_test.go` | AC-13: the words, the way back, and the refusal without the confirmation | |
| `TestTargetRollBackKeepsTheTextOnTheServer` | `internal/component/web/fleetui/target/target_start_test.go` | AC-26: only a hash is read, the permission is asked, a text with another hash is refused, and no answer holds a secret or the raw text | |
| `TestDeviceCommitOpensOneTask` | `cmd/ze/hub/register_fleet_ui_manage_test.go` | AC-25: over the real store, observer and entry point: one task, one `config.commit`, each with the account; a refused commit leaves none | |
| `TestKeepNeedsConfirmation` | `internal/component/web/fleetui/config_edit_test.go` | AC-23: the words for a template device and for another, both hashes in the command, the refusal without the confirmation | |
| `TestReturnToTemplateAction` | `internal/component/web/fleetui/config_edit_test.go` | AC-24: shown only with an own file and a template, the version in the command, the refusal without the confirmation | |
| `TestConfigTabReaderSeesNoEditControl` | `internal/component/web/fleetui/config_edit_test.go` | AC-1, AC-2 for a reader; the server refuses the post as well. AC-9 of the umbrella, from package 3f on: Keep, Restore and Return to template are each left out for an account without the right to run that action's command, drawn for one with it, and each post of the first account is refused and changes nothing. An account that may restore and not keep gets Restore alone | |
| `TestRestoreExistsOnlyWithTheDifference` | `internal/component/web/fleetui/config_edit_test.go` | AC-3: both hashes, the typed name on the server, no Restore without a difference | |
| `TestManagePagesSayWhatTheHubDoesNotHold` | `internal/component/web/fleetui/config_edit_test.go` | AC-16, one row per value of that criterion | |
| `TestRolloutFormUsesPrepare` | `internal/component/web/fleetui/rollout_form_test.go` | AC-4: counts and batches are the hub's; Start needs the digest. AC-27: the refusal of a start is shown with its commands, and the preview stays. Opened with `selected`, the form shows the count of the group and the count selected, and `prepare` still gets the whole group. A `selected` of 0, above `DevicesMax` or not a number is left out | |
| `TestRolloutControlsPerState` | `internal/component/web/fleetui/manage_test.go` | AC-5, AC-19. AC-9 of the umbrella: a control the account may not use is not drawn, and its post is refused all the same | |
| `TestRolloutBatchTask` | the rollout worker test of `fleet-5` | One task per batch, and Force complete ends its targets as Skipped. An account that may read one device of the batch sees that device's answer, no other device, and no pause reason that names one | |
| `TestAuditFilterWalksHubPages` | `internal/component/web/fleetui/manage_test.go` | AC-6, AC-15: a bare word, the stop after 10,000 entries and its words, the export's bound and header | |
| `TestAdminWritesTheCandidateOnly` | `internal/component/web/fleetui/admin_edit_test.go` | AC-7: each page's write is pending, and the running configuration is unchanged | |
| `TestAddDeviceNeverRepeatsTheSecret` | `internal/component/web/fleetui/admin_edit_test.go` | AC-8, AC-14; the join text commits on a device | |
| `TestAdminPagesHideChangesWithoutRight` | `internal/component/web/fleetui/admin_edit_test.go` | AC-9 of the umbrella. Walks every page of the administration kind in the page registry, with the side panels its rows and its creating action open, as an account with the right and as one without. For the second, no section has a creating action and no control submits an action that needs the right on the configuration. Each change the first was offered is then posted as the second: it is refused, and the candidate is unchanged. The address of an add form (`id=add`) shows the second the unauthorized state. A control that posts an undeclared action fails the test. A page registered later is judged without a list | |
| `TestAdminDeviceListsArePaged` | `internal/component/web/fleetui/admin_edit_test.go` | AC-6 of the umbrella: with 4,096 devices, the Devices and Labels pages each draw one page of rows, and the pager reaches the rest | |
| `TestAccessTableAgreesWithTheAuthorizer` | `internal/component/web/fleetui/manage/parts_test.go` | AC-20: each cell against the decision of the command itself | |
| `TestTemplatePreviewOfACandidate` | `internal/component/managed/hub/template_preview_test.go` | AC-18, AC-14: a staged group, a device with its own file, a device that cannot be rendered; a count that stops early says so, and a second count of one account ends the first | |
| `TestFleetManageAbsentByDefault` | `cmd/ze/hub/build_tag_fleet_ui_dormant_test.go` | AC-10 | |

### Boundary Tests

| Field | Range | Last valid | Invalid below | Invalid above |
|-------|-------|------------|---------------|---------------|
| `first` of `show fleet audit` | 1 to 1,000 | 1,000 | 0 | 1,001 |
| `hub-version` of `adopt` | 16 hexadecimal digits, or `none` | 16 digits | 15 digits | 17 digits |
| `version` of `follow-template` | 16 hexadecimal digits | 16 digits | 15 digits | 17 digits |
| Open devices of one account | at most 4 | the 4th | - | the 5th closes the least recently used |
| Time of a preview count | at most 2 seconds | a count that ends in time | - | it stops and says how many it checked |
| Rows of a version list | at most 100 | 100, `truncated` false | - | 101 stored, 100 answered, `truncated` true |
| Text of a version | at most 1 MiB | 1 MiB | - | one byte more is not shown, with the reason |
| Open devices | at most 64 | the 64th | - | the 65th is refused |

### Functional Tests
The `.ci` and `.wb` files of the wiring table. The `.wb` files need the
`fleet-hub` server kind of `fleet-ui-2`, package 4.

Package 8 adds the Config and Rollouts tabs and the administration pages to
`TestFleetPagesNarrowAndKeyboard` in
`internal/component/web/testing/fleet_pages_integration_test.go`, the shared
browser check that `fleet-ui-2` package 10a creates. It proves AC-7 (narrow
windows) and AC-8 (the keyboard) of the umbrella on them. These are the last
pages, so package 8 also deletes the open list of that check.

## Files to Modify
- `internal/component/managed/cmd_divergence_show.go`, `internal/component/managed/cmd_divergence.go`, `internal/component/managed/cmd_divergence_test.go` - the caller's devices in the two divergence reads and the two decisions; `adopt` takes and checks the hub's version
- `internal/component/managed/cmd_audit.go`, `internal/component/managed/cmd_audit_test.go`, `internal/component/managed/hub/audit.go`, `internal/component/managed/hub/audit_test.go` - the keys `actor`, `outcome` and `cursor`, pages, and the entry types `config.commit` and `config.follow-template`
- `internal/component/managed/register.go`, `internal/component/managed/yang/ze-managed-cmd.yang` - `show fleet device versions`, the new keys of `show fleet audit`, `hub-version` of `adopt`, and `request fleet device name <device> follow-template`
- `internal/component/managed/limit_keys.go`, `internal/component/managed/register_value_kinds.go`, `internal/component/managed/limit_kinds_test.go`, `internal/component/command/registrywalk/census_kinds_test.go` - the type of each new `limit` key; the outcome type lists the outcomes the hub records
- `internal/component/cli/editor.go`, `internal/component/cli/editor_commit.go` - an editor over a file that does not exist yet, and its first commit
- `internal/component/web/webroute.go` - `RouteDeps` hands a route a factory of editor managers by configuration name, and a route can register the prefix of its mounts
- `internal/component/web/editor_commit_window.go` - the origin and the commit scope come from the mount, in the commit and in verify
- `internal/component/web/rbac.go` - the permission strings carry the name of the mount
- `internal/component/web/render.go`, `internal/component/web/page_layout.templ` - the renderer of a mount puts it in the render context; the page body names the mount where device editors are registered, and a device page has no menus of the hub and no event stream
- `internal/component/web/page_workbench.templ` - its page body names the hub's editor where device editors are registered
- The 7 templates that no device page draws and that hold a plain form posting to a route of the table: `internal/component/web/component_workbench_form.templ`, `internal/component/web/config_command_form.templ`, `internal/component/web/component_command_form.templ`, `internal/component/web/component_tool_ping.templ`, `internal/component/web/component_tool_metrics.templ`, `internal/component/web/component_tool_bgp_decode.templ`, `internal/component/web/component_tool_capture.templ` - the address of the form carries the name of the hub's editor where device editors are registered
- The 17 Go files that write an editor address: `internal/component/web/editor.go`, `internal/component/web/handler_config.go`, `internal/component/web/fragment.go`, `internal/component/web/view.go`, `internal/component/web/view_fragment.go`, `internal/component/web/path_transport.go`, `internal/component/web/handler_config_commit.go`, `internal/component/web/handler_config_entry.go`, `internal/component/web/handler_config_form.go`, `internal/component/web/handler_config_leaf.go`, `internal/component/web/handler_config_walk.go`, `internal/component/web/handler_config_recovery.go`, `internal/component/web/handler_inline_list.go`, `internal/component/web/graphical_actions.go`, `internal/component/web/graphical_import.go`, `internal/component/web/graphical_values.go`, `internal/component/web/handler_graphical_values.go`. An address that leaves in a header or a fix line goes through the mount. `editor.go` also opens an absent file when its factory says so, and `graphical_actions.go` refuses the window actions on a device
- `internal/component/web/register_config_recovery.go` - the recovery routes move into the route table
- The 14 component templates that write one: `internal/component/web/component_add_form_overlay.templ`, `internal/component/web/component_breadcrumb.templ`, `internal/component/web/component_commit_bar.templ`, `internal/component/web/component_config_recovery.templ`, `internal/component/web/component_diff_modal.templ`, `internal/component/web/component_finder.templ`, `internal/component/web/component_graphical_actions.templ`, `internal/component/web/component_graphical_import.templ`, `internal/component/web/component_graphical_supplied.templ`, `internal/component/web/component_graphical_values.templ`, `internal/component/web/component_list_table.templ`, `internal/component/web/component_oob_response.templ`, `internal/component/web/component_oob_save.templ`, `internal/component/web/component_path_bar.templ`
- The 6 view templates: `internal/component/web/config_breadcrumb.templ`, `internal/component/web/config_commit.templ`, `internal/component/web/config_container.templ`, `internal/component/web/config_inline_list.templ`, `internal/component/web/config_list.templ`, `internal/component/web/config_notification.templ`
- The 5 field and notice templates: `internal/component/web/input_bool.templ`, `internal/component/web/input_enum.templ`, `internal/component/web/input_number.templ`, `internal/component/web/input_text.templ`, `internal/component/web/notification_banner.templ`
- `internal/component/web/assets/cli.js` - it puts the prefix before every address it builds, and sends the name in the page body, when there is one, as a header of its `fetch` and `htmx.ajax` calls
- `cmd/ze/hub/service_web.go` - registers the editor's routes from the table, and fills the factory in `RouteDeps`, over the store, the schema and the validator the web server already holds
- `internal/component/managed/cmd_divergence_adopt_test.go`, `internal/component/managed/audit_receipts_test.go`, `internal/component/managed/doctor_test.go`, `internal/component/plugin/server/path_value_place_test.go`, `internal/component/config/infra/authz_match_value_test.go`, `cmd/ze/internal/cmdutil/cmdutil_test.go` - each writes an `adopt` line or calls `adoptHeld`; `hub-version` is added, and no check is taken away
- `internal/component/managed/doctor.go`, `internal/component/managed/register_doctor_codes.go` - the fix lines of `adopt` name `hub-version`
- `internal/test/fixture/misc_fixture_managed_fleet_divergence_adopt.go`, `internal/test/fixture/misc_fixture_managed_fleet_doctor.go`, `test/managed/fleet-divergence-adopt.ci` - the `adopt` line
- `internal/core/audit/action_fleet_divergence.go`, `internal/component/plugin/all/testdata/wire-methods.snapshot` - the audit action and the RPC of `follow-template`
- `cmd/ze/hub/build_tag_fleet_ui_dormant_test.go` - the config history, divergence and access parts, and the device editor, are absent without `ze_fleet_ui`
- `internal/component/web/fleetui/register.go`, `internal/component/web/fleetui/source.go`, `internal/component/web/fleetui/source_config.go` - the editor routes of a device, and the types of the config history, divergence, rollout, template and access parts
- `internal/component/web/fleetui/handler_config.go`, `internal/component/web/fleetui/page_config.templ` - the Config tab, the divergence card, and the actions
- `internal/component/web/fleetui/handler_rollouts.go`, `internal/component/web/fleetui/page_rollouts.templ` - the form for one group, the hub's preview, the controls
- `internal/component/web/fleetui/handler_audit.go` - the query on the hub, the pages, the export
- `internal/component/web/fleetui/handler_admin.go`, `internal/component/web/fleetui/page_admin.templ` - the administration pages over the hub candidate
- `internal/component/web/fleetui/handler_dashboard_cards.go`, `internal/component/web/fleetui/handler_dashboard_device.go` - callers of the audit and divergence reads
- `internal/component/web/fleetui/sample/config.go`, `internal/component/web/fleetui/sample/rollout.go`, `internal/component/web/fleetui/sample/source.go` - the sample answers structured, masked changes in place of two texts
- `internal/component/web/fleetui/manage_test.go`, `internal/component/web/fleetui/rollout_form_test.go`, `internal/component/web/fleetui/golden_manage_test.go`, `internal/component/web/fleetui/sample/estate_test.go`, `internal/component/web/fleetui/sample/source_test.go` - they pin the prototype's answers. Each changed expectation needs a `ze-test-judge` verdict
- `docs/architecture/fleet-interface.md`, `docs/architecture/fleet-config.md`, `docs/architecture/web-interface.md`, `docs/architecture/web-components.md`, `docs/architecture/api/commands.md`, `docs/guide/config-editor.md`, `docs/guide/command-catalogue.md`, `website/use-cases/fleet-management/index.md`, `docs/guide/fleet-config.md`, `docs/guide/web-interface.md`, `docs/guide/authorization.md`, `docs/guide/audit.md`, `docs/guide/command-reference.md`, `docs/features/fleet-management.md`, `docs/guide/fleet-interface.md`, `docs/comparison.md`, `docs/architecture/aaa-tacacs.md`, `docs/architecture/doctor-and-health-checks.md` - see "Documentation"

Some files are created by a spec this one waits for, and changed here. The parts
file of the fleet interface comes from `fleet-ui-2`, the rollout worker file of
the managed component from `fleet-5`, and the entry point that takes the account
of a client file write from `fleet-ui-9` package 3a. Their names are those specs'
to give. The files of `fleet-2` are listed under "Files of `fleet-2` changed
here".

## Files to Create
- `internal/component/managed/cmd_versions.go`, `internal/component/managed/cmd_versions_test.go` - `show fleet device versions`
- `internal/component/cli/editor_absent_test.go` - the first commit of a file that does not exist
- `internal/component/managed/hub/managed_versions.go`, `internal/component/managed/hub/managed_versions_test.go` - the versions of a device, joined with the audit
- `internal/component/managed/hub/template_preview.go`, `internal/component/managed/hub/template_preview_test.go` - a candidate template rendered for one device, and the devices a commit would change
- `internal/component/web/editor_mount.go`, `internal/component/web/editor_mount_test.go` - the prefix, manager, permission name and commit origin of one editor
- `internal/component/web/editor_routes.go`, `internal/component/web/editor_routes_test.go`, `cmd/ze/hub/editor_routes_test.go` - the table of routes, and the check of the editor's name
- `internal/component/web/editor_origin_test.go` - the origin, the commit scope and the absent automatic rollback
- `internal/component/web/fleetui/target/target.go`, `internal/component/web/fleetui/target/target_test.go` - the editor of one declared device
- `internal/component/web/fleetui/target/target_start.go`, `internal/component/web/fleetui/target/target_start_test.go` - the first commit, the start from the template, and Roll back
- `internal/component/config/storage/remove_config.go`, `internal/component/config/storage/remove_config_test.go` - the removal of a configuration under a held guard, its versions kept
- `internal/component/managed/cmd_follow_template.go`, `internal/component/managed/cmd_follow_template_test.go`, `internal/test/fixture/misc_fixture_managed_fleet_follow_template.go` - Return to template
- `internal/component/managed/hub/managed_config_removed.go` - the three calls of the write observer, for a configuration that was removed
- `internal/component/web/fleetui/manage/parts.go`, `internal/component/web/fleetui/manage/parts_test.go` - the config history, divergence and access parts
- `internal/component/web/fleetui/config_edit_test.go`, `internal/component/web/fleetui/admin_edit_test.go` - the pages over a scripted dispatcher and a real candidate
- `cmd/ze/hub/register_fleet_ui_manage.go`, `cmd/ze/hub/register_fleet_ui_manage_test.go` - joins the parts and the editor to the serving hub, under `ze_web && ze_fleet_ui && !ze_fleet_ui_sample`
- `test/managed/fleet-device-versions.ci`, `test/managed/fleet-audit-pages.ci`, `test/managed/fleet-divergence-scope.ci`, `test/managed/fleet-follow-template.ci`
- `test/web/fleet-config-divergence-live.wb` - compare the banner and diff with the device's recorded hold
- `test/web/fleet-config-offline-edit.wb` - edit and commit on the hub, observe a later apply or hold, and preserve read-only access. It adds, renames and deletes a list entry, the three actions for which `cli.js` reads an address, and the page stays under the device each time. It also posts from the device's editor page to the hub's own editor and sees the refusal
- `test/web/fleet-rollout-live.wb`, `test/web/fleet-audit-live.wb`, `test/web/fleet-admin-live.wb`, `test/web/fleet-template-preview.wb`

## Design presentation

### What changes

An operator of a hub gets the last pages of the fleet interface, over real data.
On the **Config** tab of a device the operator reads the configuration the hub
holds, edits it in the web editor Ze already has, commits it, and sees what the
device answered. This works before the device has ever connected. The same tab
resolves a device that was edited locally. The **Rollouts** tab previews and
steers a staged rollout of one group. The **Administration** pages show the audit
and change devices, labels, tree views, templates and settings through the
hub's own candidate and commit.

The pages of a device's editor cannot change the hub's own configuration. Their
addresses all lie under the device, and every request says which editor it comes
from, so the hub's own editor refuses theirs. On such a hub, a script that posts
to the web editor must send the header `X-Ze-Editor`. A Ze without device editors
has none of this: its web editor works as today, for every browser and every
script. A device's editor has no commit with automatic rollback,
no upload, no download of the raw text and no terminal. Its review page says why
there is no automatic rollback.

Five commands change for every surface:

| Command | New |
|---------|-----|
| `show fleet device versions \| limit name edge-01` | New. The versions the hub held for the device, who committed each, and what the device answered. `\| limit version <hash>` adds the text and the changes, with every secret masked |
| `show fleet audit \| limit actor alice \| limit outcome success \| first 50` | The keys `actor`, `outcome` and `cursor`, and pages. A bare command answers the newest 1,000 entries, where it answered all of them |
| `show fleet divergence`, its list, revert and adopt | They answer for the devices the caller may see. Until now any account that could run them saw every device that holds |
| `update fleet divergence name edge-01 adopt version c71e... hub-version a3f9...` | `hub-version` is new and required. Adopt is refused when the hub's version is no longer the one compared. `none` stands for a hub that serves the device no version |
| `request fleet device name edge-01 follow-template version a3f9...` | New. The hub removes the device's own configuration, so its template serves it again |

The hashes above are shortened. A command takes the 16 digits.

How a device joins and gets its first configuration: the operator adds
`edge-01` on the Devices page and types its secret. The page gives the `bus hub
client edge-01` block to put on the device, with `address`, `port`,
`source-address auto` and a place for the secret. The operator commits the
declaration, opens the Config tab of `edge-01`, chooses Edit, and commits the
first configuration. The tab reads "Never fetched" until the device connects,
and then shows its answer.

### Before and after

| Before | After |
|--------|-------|
| Edit is disabled for a device that is away, and answers a toast otherwise | An operator with the right edits any declared device. A reader sees the tree and the history, with secrets masked |
| The first configuration of a device needs an import or a restore | The first commit in the tab creates it, with a version |
| The difference of a diverged device is made from two raw texts | It is the hub's masked list of changes. Restore needs the difference opened and the device's name typed. Keep needs its dialog confirmed |
| Adopting a held configuration can replace a hub version committed after the operator looked | It is refused when either side changed since |
| A device with its own configuration returns to its template only when the hub is stopped | **Return to template**, or its command, does it on the running hub |
| A rollout form offers filters and any group, and cuts the batches itself | It offers the groups that are staged, and shows the batches the hub will use |
| The audit filter runs over the newest 1,000 entries | It runs over all the hub kept, page by page, and says so when it stops early |
| An administration page changes nothing | It writes into the candidate, which is reviewed and committed as any other change |

A first commit on a device that a template serves, and Keep on such a device, both
take it out of its template and out of its group's rollouts. Each confirmation
says so before anything is written, and names **Return to template** as the way
back. The way back keeps every version of the device's own configuration in its
history.

### Alternatives set aside

| Alternative | Why not |
|-------------|---------|
| A second editor made for the fleet pages | Two editors would drift apart. The one editor gets an address, a manager and a permission name in place of three fixed values |
| Edit only while the device is connected | It would prevent first provisioning, which Thomas chose on 2026-11-25 |
| Send a page's edit to the device as a command | It would pass by the hub's history and the resolution of a hold |
| Read the history from the store in the web package | Every other surface would lack it, and the web package would need rules for masking and rights of its own |
| Mask the configuration in the page | The raw text would travel to every reader's request. The hub masks it before it answers |
| Trust the templates alone to keep a device page on its device | One form missed today, or added later, would write into the hub's configuration. The check on the server refuses it |
| Learn the page's editor from the address the browser sends | A browser may hide it. The editor would then refuse its own pages, on a router with no fleet page too |
| Put the editor's name in a hidden field of each form | The import, inspection and recovery handlers refuse a field they do not know, and the check would have to read an upload before its size limit |
| Give each editor route a device parameter in place of a prefix | Every link would need it, and a missing one would mean the hub. With a prefix the same mistake meets the check |
| Return to template with `ze data rm` only | It stops the hub, and with it the service of every device, to change one |
| Compute the rollout's batches in the page | The page cannot know which connected devices already run the version, so its preview would be wrong |

### Documents departed from

| Page | It says | After this design |
|------|---------|-------------------|
| `docs/architecture/fleet-interface.md`, "Manage" | "Edit answers the prototype toast" | Edit opens the editor of that device |
| `docs/architecture/fleet-interface.md`, "Actions" | "Nothing in the prototype changes anything." | True for the sample only. Over a real part an action runs a command or writes the candidate |
| `docs/architecture/fleet-config.md`, "Config Storage (Hub Side)" | Only the named SSH session edits a client's file, and the file must exist | See below. The page already carries the approval |
| `docs/architecture/fleet-config.md`, "Config Storage (Hub Side)" and "What's New vs. Reused" | A client configuration is removed with the hub stopped, because a running hub refuses `ze data rm` for it | `ze data rm` is unchanged. `follow-template` is the one removal a running hub accepts |
| `docs/architecture/fleet-config.md`, "The baseline and the hold" | `adopt version <hash>` names the held copy only | It names the hub's version too |

None of these is a decision of Thomas's. The first two describe the prototype,
and the last two describe how the commands work today.

“Config Storage (Hub Side)” in `docs/architecture/fleet-config.md` limits editing of an existing named client file to the live SSH editor, with import or restore provisioning the first version. Its ordinary web editor edits only the hub. This design adds an authorized fleet device Config tab that can create the first direct version and edit later versions. A user may do so before a declared device first connects. The ordinary hub editor, attached console, API and SSH routes keep their current targets and checks. Thomas approved both first provisioning and later edits from this device tab on 2026-11-25. The two departures describe the change from today’s implementation, now ratified by the new design decision in the same page.

### Choices for Thomas

On 2026-11-25 Thomas chose “Allow first provisioning and later edits from the device’s web Config tab”. AC-2 exercises an authorized first commit and a subsequent edit while the device is offline. Offline configuration editing and connected-only rollout targets were settled in the fleet umbrella on 2026-11-19. The Force complete dialog states that unstarted devices keep their prior version, per the 2026-11-25 fleet-5 decision. It identifies the rollout and how many targets have yet to start before the operator confirms.

No choice is open. Under the delegation of 2026-12-27 this design took these:

| Choice | Taken | Reason |
|--------|-------|--------|
| What a reader of a configuration sees | The masked text of `show fleet device versions` | The raw read of `fleet-2` asks for the right to write the file |
| What a first commit does to a device with a template | It leaves the template, after a confirmation. So does Keep | `fleet-2` gives a device's own file precedence |
| The way back to a template | **Return to template** on the running hub, by the page and by a command | The storage can already remove a file under its lock and keep its versions, so the action is small. Stopping the hub for one device is not |
| Commit with automatic rollback on a device | Absent, and refused with the reason | It would put back the hub's configuration, not the device's |
| Whose address the lock-out check compares on a device | Nobody's, as in the named SSH session | The operator reaches the hub, and the list protects the device |
| Adopt | It requires the hub's version as well | No version that nobody compared is replaced. No released user has the earlier form |
| Open device editors | 4 for one account, 64 for the hub | One account cannot take them all |
| How the server knows which editor a request comes from | Each page sends the name of its editor. The check exists only where device editors are registered | An optional page must not change the editor of a router that does not have it. The name works in a browser that hides the address of its page |
| A request that names no editor, on a hub with device editors | Refused when it would change something, with the reason and what to do | The hub cannot tell a script or a forgotten form of a device page from a page of its own. The cost is one header in a script for such a hub |
| Restore when no difference can be shown | Not offered on the page | The rule is that nothing is overwritten unseen. The command stays |
| The offer to roll a template change out | It adds the group's `rollout` block to the candidate | `fleet-5` makes staging a property of the group |
| The bare audit command | The newest 1,000 entries, with a cursor | An answer of 100,000 rows has no use on any surface, and the export already has this bound |

## Documentation

| Page | Change | Package |
|------|--------|---------|
| `docs/architecture/fleet-config.md` | The versions command, the audit keys and pages, the divergence check, `config.commit`, and the device editor in "Config Storage (Hub Side)"; `hub-version` in "The baseline and the hold"; the removal by a running hub in "Config Storage (Hub Side)" and "What's New vs. Reused", and in the text on the return to a template that `fleet-2` package 8 writes there, whose sentence that the way back needs a stopped hub is replaced | 1a, 1b, 1c, 1d, 1e, 3c |
| `docs/architecture/web-interface.md` | The editor mount, the table of routes and the check of the editor's name, with the case of one editor, in "Per-User Editor" | 2a, 2f |
| `docs/guide/web-interface.md` | On a hub with device editors a script sends `X-Ze-Editor`, with one example. No build has such an editor before 3c | 3c |
| `docs/architecture/web-components.md` | An editor address in a template goes through the mount. A plain form takes its address from the same function | 2d, 2f |
| `docs/guide/config-editor.md` | "Commit Confirmed": the web editor of a device on the hub has none, and Roll back is the way. No build has such an editor before 3c | 3c |
| `docs/architecture/fleet-interface.md` | "Manage", "Actions", "Routes", and the part types | 3a, 3b, 3f, 4b, 5, 6a |
| `docs/architecture/api/commands.md` | "Managed Config RPCs", and the text and example lines of `adopt` | 1c, 1d, 1e |
| `docs/guide/command-reference.md`, `docs/guide/audit.md` | The commands and the two entry types | 1b, 1c, 1d, 1e |
| `docs/guide/command-catalogue.md` | Regenerated, never edited by hand | 1b, 1c, 1d, 1e |
| `docs/guide/fleet-config.md`, `docs/guide/authorization.md` | The first configuration from the web, its permissions, the resolution of a hold, Return to template in place of the sentence that the way back needs a stopped hub, the access table; every `adopt` line | 1d, 1e, 3c, 3g, 6b |
| `docs/architecture/aaa-tacacs.md`, `docs/architecture/doctor-and-health-checks.md` | The `adopt` line as a server reads it, and the fix line of `managed-diverged` | 1d |
| `website/use-cases/fleet-management/index.md` | The `adopt` line | 1d |
| `docs/features/fleet-management.md` | The feature entry | 8 |
| `docs/guide/status.md` | Its fleet row names the fleet interface and the commands that the children of the umbrella add. This package lands last of them | 8 |
| `docs/guide/fleet-interface.md` | Four sections of the guide page that `fleet-ui-2` package 3b creates. "Device configuration": read and history in 3b, Keep, Restore and Return to template in 3f, Edit and commit in 3c, the first configuration and Roll back in 3g. "Rollouts": 4b, with what Push config opens. "Audit trail": 5. "Administration": devices, labels, tree views and saved filters in 6a, settings, history and access in 6b, templates in 7b | 3b, 3c, 3f, 3g, 4b, 5, 6a, 6b, 7b |
| `docs/comparison.md` | The fleet management interface, marked Experimental, beside the other router software. The umbrella asks for it, and this child writes it because it lands last | 8 |

## Implementation Steps

Each package is one agent's work of at most about 60 tool calls, with its tests
first. "Waits for" names a package of this spec, or of another one.

### Work packages

| Package | Content | Criteria | Tests | Waits for |
|---------|---------|----------|-------|-----------|
| 1a | Landed on 2026-12-27 in commit 137609edeb. The caller's devices in the four divergence commands | AC-11 (divergence) | `TestDivergenceCommandsHideOtherDevices`, `fleet-divergence-scope.ci` | nothing |
| 1b | Landed on 2026-12-27 in commit 5e573f6382. `actor`, `outcome`, `cursor`, `first` and the bound of `show fleet audit` | AC-6 and AC-15 (command) | `TestAuditQueryActorOutcomeCursor`, `TestAuditCommandBounds`, `fleet-audit-pages.ci` | nothing. It edits the same function as `fleet-ui-9` package 4c, so the two never run together |
| 1c | `show fleet device versions`, the audit entry at the commit entry point with the type its caller gives, and the record of an adoption moved there | AC-1, AC-2, AC-11, AC-14, AC-16 (command) | `TestDeviceVersionsJoinsStoreAndAudit`, `TestDeviceVersionsMasksEverySecret`, `TestCommitRecordsAccount`, `TestVersionActorFromEveryWriter`, `TestAdoptRecordsOneEntry`, `fleet-device-versions.ci` | 1a, which edits `cmd_divergence.go` too, `fleet-ui-9` package 3a, `fleet-2` packages 5 and 6 |
| 1d | `hub-version` of `adopt`: the command, its fix lines, every caller, test, fixture and page, those of `fleet-2` included | AC-23 (command) | `TestAdoptRefusesStaleHubVersion`, `fleet-divergence-adopt.ci`, and of `fleet-2` `fleet-template-adopt.ci`, `fleet-template-wait.ci` and the three template test files | 1a and 1c, which edit the same file, `fleet-2` package 8 (the served version from the resolver) |
| 1e | Return to template: the removal in the store, the resolver run with the direct file absent, the command, the notice to the device, the audit entry, and the pages that say the way back needs a stopped hub | AC-24 (command) | `TestRemoveConfigKeepsVersions`, `TestTemplateResolvesWithoutDirectFile`, `TestFollowTemplate`, `fleet-follow-template.ci`, and `fleet-template-adopt.ci` unchanged | 1c, 1d, `fleet-2` packages 5 and 8, `fleet-5` package 3 (the released text of a staged group) |
| 2a | Landed on 2026-12-27 in commits d96b5a49cf and 82db06b22c. The editor mount and the table of routes: `editor_mount.go`, `editor_mount_file.go`, `editor_routes.go`, `rbac.go`, and the routes of `service_web.go` moved into the table. A mount other than the general one serves the YANG editor whatever the `ze-ui-mode` cookie says, and its handlers get no event broker | AC-10 (editor), AC-21 (table) | `TestEditorMountGeneralAddressesUnchanged`, `TestEditorRouteTableIsComplete`, `TestDeviceMountIgnoresTheWorkbenchCookie`, and the web tests of today | nothing |
| 2f | Landed on 2026-12-27 in commit c38b319f27. The check of the editor's name on every route of the table, active with a second mount only; the name in the two page bodies and in the address of every plain form | AC-10 (editor), AC-21 (check) | `TestEditorRoutesRefuseAnotherMountsPage`, `TestEditorAcceptsFormWithoutPageAddress`, and the golden files of today unchanged | 2g |
| 2g | Landed on 2026-12-27 in commit a06aa53037. The 17 Go files: redirects, headers and fix lines through the mount; the mount in the render context | AC-21 (answers) | the header and fix rows of `TestEveryDeviceMountPageStaysInMount` | 2a |
| 2d | Landed on 2026-12-27 in commit 3ced5ef9b9. The 14 component templates and the page layout under a mount | AC-10 (editor), AC-21 (pages) | their rows of `TestEveryDeviceMountPageStaysInMount`, `TestDeviceMountDrawsNoRelatedTools`, and the golden files of today unchanged | 2f, which edits some of the same templates |
| 2h | Landed on 2026-12-27 in commit fda12b352f. The 11 view, field and notice templates under a mount | AC-10 (editor), AC-21 (pages) | their rows of the same test, which is whole after this package | 2d |
| 2e | Landed on 2026-12-27 in commit 3ced5ef9b9. The origin, the commit scope, the name of the file in the audit entries of a mount, and no automatic rollback on a mount | AC-22, AC-25 (editor) | the tests of `editor_origin_test.go` | 2a |
| 2b | `cli.js` under a mount: the prefix, in the addresses it builds and in those it reads, and the header, and the manager factory in `RouteDeps` | AC-10 (editor), AC-21 (script) | `TestMountedScriptReadsAddresses`, the script rows of `TestEditorMountGeneralAddressesUnchanged` and `TestEveryDeviceMountPageStaysInMount`, and the `.wb` tests of the editor of today unchanged | 2h, `fleet-ui-2` package 1e |
| 2c | Landed on 2026-12-27 in commit d30a9598b9. An editor over an absent file, and its first commit | AC-12 (storage) | `TestEditorOpensAbsentFile` | nothing |
| 3e | The part types, the sample's answers, and every caller converted to them: the Config tab, the audit page and export, both dashboard cards. The pages keep their content, so this package compiles and passes alone | AC-14 and AC-16 (types) | the changed manage, golden and sample tests | `fleet-ui-2` packages 1a to 1e, 2b, 2c and 2i |
| 3a | The config history and divergence parts over the commands, and their registration in the hub | AC-9, AC-10, AC-14, AC-16 (parts) | `TestDivergencePartReadsDivergenceCommand`, `TestFleetManageAbsentByDefault` | 1a, 1b, 1c, 3e |
| 3b | The Config tab as read: state line, source, tree, history. Starts "Device configuration" in `docs/guide/fleet-interface.md` | AC-1 and AC-2 (reader), AC-16 | `TestConfigTabReaderSeesNoEditControl`, `TestManagePagesSayWhatTheHubDoesNotHold` | 3a, `fleet-2` package 11 |
| 3f | The divergence card with Keep and Restore, and Return to template, each left out for an account without the right to it, and their text in "Device configuration" of the guide page | AC-3, AC-9, AC-23 (page), AC-24 (page); AC-9 of the umbrella | `TestRestoreExistsOnlyWithTheDifference`, `TestKeepNeedsConfirmation`, `TestReturnToTemplateAction`, the three actions in `TestConfigTabReaderSeesNoEditControl` | 3b, 1d, 1e, `fleet-ui-9` package 4a |
| 3c | The device editor: rights, isolation, bounds, the commit through the entry point, and its mounts while the hub declares a device, by the question of `fleet-ui-2` package 3b. The editor's one link back to the device's Config tab. The commit function a scope runs answers the content it wrote, and the scope records that version, never the active one read again later. One commit leaves one `config.commit` entry, from the scope or from the mount's recorder, not both. A manager built with the hub's configuration source is refused as one with its commit hook is. Edit and commit in "Device configuration" of the guide page | AC-1, AC-2, AC-10 (no device declared), AC-17, AC-22, AC-25, AC-26 (bounds) | `TestTargetEditorChecksEveryStep`, `TestTargetEditorIsolatesDevicesAndAccounts`, `TestDeviceCommitOpensOneTask`, `TestNoDeviceMountWithoutDevices`, `TestDeviceCommitShowsNoHubBanner` | 1c, 2b, 2e, 3b, `fleet-ui-2` package 3b |
| 3g | The first commit, the start from the template, Roll back, and their text in "Device configuration" of the guide page. After a refused first commit the page accepts the file as it is now, then draws the review from it. The pending records of a file that does not exist are never listed as configurations (`ArtifactConfigNames`) | AC-12, AC-13, AC-26 (Roll back) | `TestTargetFirstCommitLeavesTemplate`, `TestTargetRollBackKeepsTheTextOnTheServer` | 2c, 3c, 3f, `fleet-2` package 5 |
| 3d | The browser tests of the Config tab | AC-1, AC-2, AC-3, AC-9, AC-21, end to end | `fleet-config-divergence-live.wb`, `fleet-config-offline-edit.wb` | 3g, `fleet-ui-2` packages 4 and 10, `fleet-ui-9` package 12 (the task the operator sees) |
| 4b | The rollout table, page, form and controls. The form that Push config opens shows the count of the group and the count selected. "Rollouts" in the guide page | AC-4, AC-5, AC-19, AC-27 | `TestRolloutFormUsesPrepare`, `TestRolloutControlsPerState`, `fleet-rollout-live.wb` | `fleet-5` packages 10, 13 and 15, `fleet-ui-2` packages 2b, 4 and 8c, 3e |
| 4c | The task of a rollout batch. Its registration says that every reader of a device may see that device's answer, because `show fleet rollout` of `fleet-5` already tells them its result, answer and problem. The answer holds only the device's own facts, never the pause reason or the name of another device, which `fleet-5` hides from a caller who may not see every member | the Start row of "Rollouts tab" | `TestRolloutBatchTask` | `fleet-5` package 8, `fleet-ui-9` packages 3a and 3c |
| 5 | The audit page, the device's audit section, the export, the Recent changes card. "Audit trail" in the guide page | AC-6, AC-14, AC-15 | `TestAuditFilterWalksHubPages`, `fleet-audit-live.wb` | 1b, 3a, `fleet-ui-9` packages 4c and 12, `fleet-ui-2` package 4 |
| 6a | Devices, labels, tree views and saved filters. "Who sees a change control of an administration page", in the builders that every administration page shares, and "How many rows an administration page draws". Starts "Administration" in the guide page | AC-7, AC-8, AC-14; AC-6 and AC-9 of the umbrella | `TestAdminWritesTheCandidateOnly`, `TestAddDeviceNeverRepeatsTheSecret`, `TestAdminPagesHideChangesWithoutRight`, `TestAdminDeviceListsArePaged`, `fleet-admin-live.wb` | 3a, `fleet-ui-2` packages 4, 6a, 7b, 8a and 8b |
| 6b | Settings, history and access, and their text in "Administration" of the guide page. Their change controls ask the question of 6a | AC-7 (settings), AC-20; AC-9 of the umbrella | `TestAccessTableAgreesWithTheAuthorizer`, `TestAdminPagesHideChangesWithoutRight`, and the settings rows of `TestAdminWritesTheCandidateOnly` | 6a, `fleet-ui-9` package 10, the history part of `fleet-ui-3`. Two columns need `fleet-9` WP8 and read "Not available" before it |
| 7a | The preview and the count of a candidate template | AC-18, AC-14 (function) | `TestTemplatePreviewOfACandidate` | `fleet-2` packages 5 and 7, `fleet-5` package 5 |
| 7b | The Templates page, and its text in "Administration" of the guide page. Its Change control asks the question of 6a | AC-18, AC-7 (templates); AC-9 of the umbrella | `fleet-template-preview.wb`, `TestAdminPagesHideChangesWithoutRight` | 7a, 6a, `fleet-2` packages 11, 12 and 16, `fleet-5` package 1 |
| 8 | The registry walk of `fleet-ui-2` over every page of this spec, the feature entry, the fleet management interface in `docs/comparison.md`, the fleet row of `docs/guide/status.md`, and a check that the pages agree with the code. The pages of this spec in the shared browser check, whose open list goes | AC-10, AC-14, AC-16 over the whole | `TestEveryAbsentPartRendersNotAvailable` and `TestFleetPagesNarrowAndKeyboard` of `fleet-ui-2` | 3d, 4b, 4c, 5, 6b, 7b, `fleet-ui-2` packages 2m and 10a, and the last packages of `fleet-ui-3`, `fleet-ui-4` and `fleet-ui-9` that add pages to that check |

Packages 1a and 1b have landed. Packages 2a, 2c, 2d, 2e, 2f, 2g and 2h wait for no
other spec. 2a and 2c may start at once. 2e and 2g edit `editor.go` and `graphical_actions.go`
both, so they never run together.

### Critical Review Checklist

Each package checks the rows its criteria name. Package 8 checks them all.

| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC of the package has an implementation at file and symbol, and its test in "Unit Tests" or "Wiring Test" was seen red before the change |
| No unmasked secret leaves a command or page (AC-14) | Follow each text from the store to its answer: `show fleet device versions` and its `changes`, the divergence part, the template preview, the audit panel and export, the Add device answer. Each passes `config.MaskSecrets` or the masked rows of `divergenceChanges` on the hub. A text that does not parse answers `unavailable` and no text. No refusal quotes a parser error. No part type still has a raw text field (`HubText`, `DeviceText`) |
| A hidden device is refused exactly like an absent one (AC-11) | Every command and page action that takes a device name asks `ResolveFleetDeviceScope` before it reads or writes anything of the device. The two refusals differ in the name typed and in nothing else. No list, count or batch answer names a hidden device. A refused action leaves no write, notice, task or audit entry. A missing caller sees no device |
| The editor-name check fails closed (AC-21) | In `editor_routes.go`, a wrong name, two names that differ, and no name on a change or on `/config/add-form/` are each refused before the handler reads or writes. The check never reads the address of the page. It removes the name before the handler runs. `RequireSameOrigin` is still in front, unchanged |
| The check is absent with one editor (AC-10) | With one mount registered, or a `ze_fleet_ui` build whose hub declares no device, no page or address carries a name, no route asks for one, and `/fleet/edit/` answers 404. The question is asked at each request, through the one function of `fleet-ui-2` package 3b, so a reload that declares the first device turns the check on |
| No route joins the editor table without the check | The table wraps each route itself, so a row cannot opt out. Search `cmd/ze/hub/service_web.go` and `internal/component/web` for an editor route registered beside the table: there is none. `TestEditorRouteTableIsComplete` compares with the routes the hub registers, and not with a second list |
| No address leaves a mount (AC-21) | Every template attribute, redirect, `HX-` header, fix line and `cli.js` address goes through the mount. A render with no mount fails, and never falls back to the hub's address. The one link out is the device's Config tab |
| The web package names no fleet word | Search the non-test files of `internal/component/web`, outside `fleetui`, for `fleet`, `device` and `client-`: the mount, the table, `RouteDeps` and the commit scope add none. Only `cmd/ze/hub/register_fleet_ui_manage.go` joins the parts and the device editor to the hub |
| One commit, one entry, one account (AC-25) | The entry point writes the entry, with the type its caller gives. The direct `RecordAudit` call of `handleDivergenceAdopt` is gone, so an adoption leaves one `divergence.adopt` and no `config.commit`. The mark is cleared on every path out, a refused commit and an error included. The account comes from the request, and is never a default when there is one |
| Rights are asked again on the server | For each control left out of a page for an account without the right, the handler of its post asks for the same permission. Both sides use one function, so they cannot differ. The editor of a device asks for the right, the visibility, the declaration and the freeze again at commit (AC-17). The typed name and each confirmation are checked on the server |
| Nothing is replaced unseen | `adopt` and `follow-template` compare the versions the operator saw under the writer lock, and not before it. `hub-version none` is accepted only when the hub serves no version. Restore exists only in the answer that shows the difference. A first commit checks under the storage guard that the file is still absent |
| Bounds of every list, cache and manager | Each has its limit in one named constant, and a test at the limit and one past it: 4 devices of one account, 64 devices of the hub, the idle hour, 100 versions, 1 MiB of text, 1,000 rows of a difference, 1,000 audit entries of a page and of an export, 10,000 entries of a walk, 2 seconds and 4,096 devices of a preview count. An answer that was cut says so. A manager is closed only after its request in progress ends, and its pending changes stay in the store |
| A value the hub does not hold is said in words (AC-16) | No count, actor, result or part that is absent becomes zero, an empty cell or "no changes". A count that stopped early says how many devices it checked |
| The general editor is unchanged (AC-10) | Its pages, addresses, permissions and golden files are those of before package 2a: the diff changes no golden file and no expectation of a web test of the general editor. The confirm window, the lock-out check and the raw download still serve the hub's own configuration |
| No automatic rollback on a device (AC-22) | `confirmed`, `accept` and `abort` are refused on a mount by the server. The device commit takes the local origin, and the general editor still takes the remote one |
| Data flow | No page computes a batch, a mask or a scope: each comes from the hub's answer. A page reaches the hub through the viewer's dispatcher, or through the viewer's candidate |
| Naming | The new JSON keys are plain words in lower case with hyphens (`stored-at`, `answered-at`, `has-more`). Each new `limit` key declares its type, so a wrong `outcome` is refused and not answered with no rows |
| Operator errors | Every new refusal is an `opererr` error with its fix on the last line, and a fix that names an editor address names the mount's |
| Pages | Each page "Documentation" gives to the package was corrected in the same diff, every `adopt` line included |

### Files of `fleet-2` changed here

`fleet-2` lands first and is closed by then, so these changes are this spec's.
The files do not exist on 2026-12-27. Their names are those `fleet-2` gives.

| File | Change | Package |
|------|--------|---------|
| `test/managed/fleet-template-adopt.ci`, and its fixture in `internal/test/fixture` | The `adopt` line names `hub-version`, the version the template gives the device. The end of the test, where `ze data rm` removes the file with the hub stopped, stays as it is | 1d |
| `test/managed/fleet-template-wait.ci`, and its fixture in `internal/test/fixture` | The template of the device is refused, so its `adopt` line says `hub-version none` | 1d |
| `internal/component/managed/cmd_divergence_template_test.go`, `internal/component/managed/doctor_template_test.go` | Each `adopt` call and fix line names the hub's version. No check is taken away | 1d |
| `internal/component/managed/hub/managed_template_test.go` | The adopt of `TestTemplateEndsTheWait` names the hub's version | 1d |
| `internal/component/managed/hub/managed_template_test.go` | `TestTemplateResolvesWithoutDirectFile` is new | 1e |
| `internal/component/managed/hub/managed_template.go` | The resolver is run with a read of the direct file that answers "absent". The command passes that read, so this file changes only when A-10 is false | 1e |
| `docs/architecture/fleet-config.md`, `docs/guide/fleet-config.md` | The sentence that the way back to the template needs a stopped hub is replaced by `follow-template` | 1e |

Package 1d ends with a search of the tree for `adopt version`, so a line that
`fleet-2` wrote in another file is changed too.

## Checklist

### Goal Gates (MUST pass)
- [ ] AC-1..AC-27 all demonstrated
- [ ] `./le test unit <group>` for each changed package group, and `./le go lint run scope "<package>"`
- [ ] `./le test functional managed`, for the four new `.ci` files and the divergence and audit files of today
- [ ] `./le test functional web`, for the general editor, unchanged
- [ ] The `fleet-web` functional action of `fleet-ui-2` package 10, for the `.wb` files of this spec

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
