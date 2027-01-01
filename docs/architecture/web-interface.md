# Web Interface Architecture

The ze web interface is an HTTPS server that renders YANG-driven configuration views using HTMX components. All UI is server-rendered, from typed Go components the templ generator compiles. HTMX handles navigation, auto-save, and error display via out-of-band swaps. `cli.js` handles browser command entry, completion, content loading and stream controls.

For the component design, template filesystem, and interaction flows, see [web-components.md](web-components.md).

All source files in `internal/component/web/` reference this document via `// Design:` comments.

## Design decisions

The four rows of 2026-11-24 are Thomas's decisions about looking-glass
authentication, in the wording commit `0969ff2894` recorded. The four rows of
2026-11-30 are his answers to choices of the design that implements them,
`spec-login-identity-for-looking-glass-and-gnmi`: how a
browser with no credential is answered, the name of the shared-secret
mode, when the looking glass needs TLS, and that the RFC 8522 API follows the
same TLS rule.

| Decision | It forbids | Source | Date |
|----------|------------|--------|------|
| No default: refuse to start Looking Glass unless auth-mode (open, token, or user) is explicitly configured. | A looking glass that serves when its configuration names no `auth-mode`; a default mode; a mode inferred from another leaf, such as `token` | 0969ff2894 | 2026-11-24 |
| Login form + session cookie (matching the web UI), plus header auth for scripts/programs. | A looking-glass user mode with no browser login form, with a session cookie whose contract differs from the web UI's, or with no header authentication a script can send | 0969ff2894 | 2026-11-24 |
| Gate the JSON API under the same per-user authentication as HTML pages. | A looking-glass JSON API route that answers without credentials, or under another authentication, while the HTML pages require a user | 0969ff2894 | 2026-11-24 |
| Enforce each authenticated user's RBAC profile against the underlying show commands Looking Glass dispatches (instead of admitting all LG users to all LG queries). | Dispatching a looking-glass query without the authenticated user's identity; admitting every authenticated looking-glass user to every query | 0969ff2894 | 2026-11-24 |
| A browser that presents no credential to the web UI, or to a looking glass in `user` mode, is sent to the login page and returned to the page it asked for after login: a 303 to `GET /login` with `return_to`, and `HX-Redirect` for an htmx request. The web UI always requires a login, while a looking glass may be served open. Thomas answered option (a) and gave his reason, as voice-transcribed: "you can not treat both the same way. A looking glass may be open to the internet and require no auth. The UI to control the router MUST be protected." | A 401 for a browser that presented no credential to the web UI or to a `user`-mode looking glass; an unauthenticated mode for the web UI | plan/release/fixes/spec-login-identity-for-looking-glass-and-gnmi.md | 2026-11-30 |
| The shared-secret authentication mode, and the leaf that holds its value, are both named `secret` on every surface with an `auth-mode` leaf: the looking glass, gNMI and MCP, whose `bearer-list` becomes `secret-list`. No alias accepts the old names, and the operator-visible fields and messages of these modes follow, as `show gnmi`'s `token-set` becomes `secret-set`. Thomas's words, as voice-transcribed: "bearer and token are both bad words", "use secret", "rename to be consistent". The HTTP scheme `Bearer` a client sends, and a third-party flag such as gnmic's `--token`, are not Ze's words and stay | `token` or `bearer` as an `auth-mode` value or as the name of the leaf that holds the shared secret; an alias or conversion that accepts the old names; an operator-visible field or message of these modes that calls the value a token | plan/release/fixes/spec-login-identity-for-looking-glass-and-gnmi.md | 2026-11-30 |
| The looking glass is a public service that needs neither TLS nor authentication. In `open` mode it serves over plain HTTP or HTTPS, as the operator chooses, with no authentication. When a password is involved, in `secret` or `user` mode, a listener on a non-loopback address is served over TLS only. Thomas's words, as voice-transcribed: "I TOLD YOU THE LOOKING GLASS IS A PUBLIC NON-PRIVATE SERVICE. IT DOES NOT REQUIRE TLS OR AUTH. IT MAY BUT IT IS NOT REQUIRED." and "it should be open any protocol or with password and need TLS". The ruling of 2026-11-23 in `docs/architecture/pki/tls-listeners.md`, `## Design decisions`, that the RFC 8522 API is not served on a connection that is not TLS, is not changed by it | Requiring TLS or authentication of a looking glass in `open` mode; serving a looking glass in `secret` or `user` mode on a non-loopback address without TLS | plan/release/fixes/spec-login-identity-for-looking-glass-and-gnmi.md | 2026-11-30 |
| The RFC 8522 API follows the same rule as the rest of the looking glass: in `open` mode it answers on every listener the operator configures, HTTP or HTTPS, and the people calling it choose which to use; in `secret` or `user` mode a listener on a non-loopback address is served over TLS only. This replaces the last sentence of the row above, which kept the 2026-11-23 ruling that the API is not served on a connection that is not TLS: Thomas changed that ruling the same day, in the row of 2026-11-30 in `docs/architecture/pki/tls-listeners.md`, `## Design decisions`. His words, as voice-transcribed: "No the API can be HTTP or HTTPS user can decide" and, restated, "No the API can be HTTP or HTTPS people using it can decide" | Refusing the RFC 8522 API on a plain-HTTP listener of a looking glass in `open` mode; a transport rule for the API that differs from the rule for the HTML pages and `/api/looking-glass/` | plan/release/fixes/spec-login-identity-for-looking-glass-and-gnmi.md | 2026-11-30 |
| The daemon's own web editor passes on the audit text of a discard (`TakeDiscardAudit`), so the browser can clear an unreadable shared draft with `discard saved all`, and the audit row of a confirmed discard lists what it took from others. Asked whether the daemon's web editor passes it on, Thomas answered "Yes". The rest of this row is the main session's wording | A web editor of the daemon that hides the audit text of a discard from the browser; a confirmed discard in the daemon's browser editor whose audit row cannot say what others lost | 45f1300f07 | 2026-12-29 |
| `discard session <id>` writes an audit row, forced or not. Asked whether it does, Thomas answered "Yes". The rest of this row is the main session's wording: the row names the session and lists what it lost, in the terminal and in the browser | A `discard session <id>` that leaves no audit row; a row for the forced form alone | 45f1300f07 | 2026-12-29 |

## Source Files

| File | Responsibility |
|------|---------------|
| `server.go` | HTTPS server, TLS config, self-signed cert generation, cert persistence |
| `auth.go` | Session store, auth middleware, login handler, Basic Auth, `GetUsernameFromRequest` |
| `rbac.go` | The authorizer that judges a request, the edit gate, `CallerFromRequest`, the caller identity of a request, and `CallerMayEdit`, the gate's rule for a page outside the editor |
| `register_login_service.go` | Registers the `"web"` login-service name in `internal/component/config/loginservice` at `init()` |
| `handler.go` | URL parsing, content negotiation, route registration |
| `fragment.go` | HTMX fragment handler, `FragmentData`, `FieldMeta`, sidebar builder |
| `error_fragment.go` | What a refused request is answered with: `WriteOOBError`, which writes the error fragment for the request's target and then the out-of-band error item. The fragment itself, and the middleware that renders one from the plain-text body `http.Error` writes, are shared: `errorfragment.Render` and `errorfragment.Middleware` (`internal/core/errorfragment`). The middleware converts a 4xx or 5xx answer only when the request carries `HX-Request` and the body is text/plain, so a JSON client, a plain browser navigation and a handler's own markup each reach the client untouched. `ServerHandler` (`auth.go`) is the one place it wraps the mux |
| `handler_config.go` | Config set/delete/commit/discard handlers, `ConfigViewData`, `HandleConfigView` |
| `handler_config_walk.go` | Schema + tree walking, `buildConfigViewData`, `populateContainerView` |
| `handler_config_leaf.go` | `buildLeafField`, `leafInputType`, `configViewComponent`, breadcrumbs |
| `handler_admin.go` | Admin command tree navigation and execution. `HandleAdminView` takes a per-request tree source (`AdminCommandTree`). The hub's source, `adminCommandTrees` (`cmd/ze/hub/service_web.go`), answers for each request the YANG command tree, which holds every command under its YANG path (builtin, local, local-data, and plugin, since every plugin command is the path of a `ze:command` node), less every streaming-only command (`streamingPathsOff`), and reads no registry entry: each node carries its command's two help texts and its `ze:hidden`, in web-only mode and beside a running daemon alike; the shared tree is never written. A plugin command is offered whether or not its plugin runs: running it while the plugin does not run shows the dispatcher's operator error, which names the plugin and the command that runs it (`docs/architecture/api/commands.md`, "Plugin Command Completion"). The command still runs through the dispatcher with the caller's identity, and the route keeps its edit authorization, so a plugin command is authorized exactly as a builtin is. The finder columns read the tree shape. The command form reads the two help texts of the node it shows: the `ze:help` summary as the lede, the `description` explanation as the body, and one text input for each argument the node declares, each carrying that leaf's two texts. `HandleAdminExecute` takes the same source: it builds the command from the URL path and the posted argument values the node declares (`commandArguments`), through `command.WriteInvocation`, the one declaration of argument placement the MCP tool call shares (`docs/architecture/mcp/overview.md`). A value whose `ArgDef.Anchor()` names a path keyword goes bare after that keyword, inside the path, which is where `anchoredDef` binds a peer selector; every other value is appended after the command as `name value`, in declaration order. Blank optional controls are omitted. A blank mandatory control is retained only when the argument's shared validator accepts an empty value, so zero-byte supplied content survives while an empty numeric control reaches the dispatcher's missing-argument check. When the YANG loader fails at hub startup the tree is nil. The admin nav is then empty, and the failure is logged to stderr, rather than a stale static map taking its place. An empty admin nav tells the operator that the hub did not load its command modules. |
| `cli.go` | Legacy `POST /cli` response adapter and browser CLI completion; the adapter and dedicated CLI page share the terminal executor |
| `cli_editor.go` | Adapts editor commands to the shared CLI model through `EditorManager.ConfigCommand` |
| `editor.go` | Per-user `EditorManager`, working tree isolation, change tracking |
| `editor_candidate.go` | Changing, counting and dropping a user's pending changes from a page outside the editor |
| `editor_routes.go` | The one table of the editor's routes: the pattern, the checks and the handler of each |
| `editor_mount.go` | `EditorMount`: serves the table at one address prefix, with the checks of each row around its handler |
| `editor_mount_file.go` | `NewFileEditorMount`: the mount of one other configuration file, with its prefix, its 404 answers and its permission names |
| `editor_address.go` | The addresses a mount answers with: the prefix on a redirect, a fix or an address in a template, and the page address of a browser held to the mount |
| `editor_name.go` | How a request names its editor once the server has more than one: `OtherEditors`, the check of a mount, and the two functions the templates write the name with |
| `render.go` | `Renderer`: embedded assets, decorators, `OnHubEditor`, and the entry points the hub calls (`RenderLayout`, `RenderLogin`, `RenderWorkbench`, `RenderField`, `RenderDiffModal`) |
| `sse.go` | `EventBroker`, SSE client management (each client under its user), config change broadcast, `SendTo` one user |
| `window_notices.go` | `WindowNotices`: one worker pushing each user the confirm window status, the notices of a forced commit and of a resume that the SSH editor shows, and that the saved draft cannot be read |
| `ui_mode.go` | `UIMode` selector: graphical YANG editor by default, experimental Workbench by explicit selection |
| `handler_workbench.go` | workbench shell handler; reuses fragment data path with workbench chrome. A page that asks for a right of its own reads the authorizer from the request, so the handler puts the live one there when the identity brought none |
| `workbench_sections.go` | Left-nav section taxonomy (Dashboard/Routing/Logs/...) |
| `workbench_enrich.go` | Promotes any named list to a workbench table; attaches per-row tools and pending markers |
| `handler_tools.go` | `POST /tools/related/run`: resolves `ze:related` descriptors, dispatches via `CommandDispatcher`, renders the overlay |
| `related_resolver.go` | Placeholder substitution for `ze:related` command templates against the user's working tree |

<!-- source: internal/component/web/server.go -- WebServer struct -->
<!-- source: internal/component/web/auth.go -- SessionStore, authMiddleware -->
<!-- source: internal/component/web/fragment.go -- HandleFragment, FragmentData -->
<!-- source: internal/component/web/editor.go -- EditorManager -->

## Component Structure

Every page, fragment and editor is a templ component. A component is a Go
function, so the markup and the view model are checked against each other at
build time. The sources sit in the package directory, named by visual concern:

```
internal/component/web/
  page_*.templ        layout, login, workbench
  component_*.templ   breadcrumb, path_bar, sidebar, detail, finder,
                      list_table, log_table, log_live, add_form_overlay,
                      command_form, command_result, cli_bar, commit_bar,
                      error_panel, diff_modal, notification_error,
                      dashboard_*, oob_*, workbench_*, tool_*
  config_*.templ      breadcrumb, command, command_form, commit, container,
                      list, inline_list, freeform, flex, leaf_input,
                      notification
  input_*.templ       wrapper, bool, enum, number, text
  l2tp_*.templ        list, detail
  notification_banner.templ, terminal.templ
```

A name ending in `_*` above is a family: every file carrying that prefix
belongs to the line it sits on. Each other name is one file.

`./le repo update` compiles each `.templ` into a `*_templ.go` beside it, and
`./le doc check templ-output` refuses a source whose generated file is stale.

Each input type is one file. `fieldInputFor` (`field_input.go`) reads the `fieldInputs` registry, which maps a YANG field type onto the component that edits it. A type nobody registered reaches the text editor by a named rule. No if/else chain in the markup.

<!-- source: internal/component/web/render.go -- NewRenderer, Renderer -->
<!-- source: internal/component/web/field_input.go -- fieldInputs, fieldInputFor -->

## URL Scheme

```
/show/<yang-path>           Full page or HTMX fragment (GET; active UI mode)
/config/edit/<yang-path>    Full page or HTMX fragment (GET; active UI mode, emitted by config redirects)
/fragment/detail?path=X     HTMX partial: detail + OOB sidebar/breadcrumb (GET)
/config/set/<path>          Save field value (POST, returns OOB commit bar or error)
/config/diff                Diff modal with changes (GET, returns open modal HTML)
/config/diff-close          Close diff modal (GET, returns closed modal HTML)
/config/commit              Apply pending changes (POST)
/config/discard             Revert pending changes (POST)
/config/recover             Review corrupt change-file recovery (GET), confirm (POST)
/config/import              Stage local file or pasted content in the user's candidate (POST)
/cli                        CLI command execution (POST)
/cli/complete?input=X       Tab/? autocomplete (GET, returns JSON)
/cli/terminal               Terminal mode command (POST, returns JSON)
/cli/stream                 Terminal command, with streamed text for live commands and JSON for other commands (POST)
/cli/view/action            Declared control for an active interactive monitor (POST)
/cli/mode                   Toggle CLI/GUI mode (POST)
/admin/<yang-path>          Admin commands (GET browse, POST execute)
/tools/related/run          workbench: execute a related operator tool (POST)
/login                      Login form (GET, unauthenticated) and authentication (POST)
/assets/                    Static files (CSS, JS)
/                           Redirects to /show/
```

YANG paths use one URL-escaped segment per schema token. A prefix key such as
`192.0.2.0/24` is transported as `192.0.2.0%2F24`; the slash inside the key
never becomes a hierarchy separator. Fragment query parameters and browser CLI
context carry that same escaped path, with the usual query/form escaping around
it. A literal `.` key uses the segment `~.` so browser dot-segment normalization
cannot remove it; an initial `~` in a literal key is doubled. The server decodes
each URI segment once and restores this carrier before schema validation and
candidate editing. Labels and CLI commands continue to show the literal key.

<!-- source: internal/component/web/path_transport.go -- encodeConfigPath, decodeConfigPath -->
<!-- source: internal/component/web/handler.go -- ParseURL, knownPrefixes -->

The fleet interface owns one more prefix, `/fleet/`. Its package registers
its routes through the web route registry, and the server mounts them only in
a build that links the estate part of the fleet data source, so a standard
build answers `/fleet/` as it answers any address no route owns. In a build that
mounts them, every route answers 404 with the reason while the accepted
configuration declares no managed device.

| Pattern | Serves |
|---------|--------|
| `GET /fleet/` | Every fleet page: the estate, a group node, a device, the task list, an administration page |
| `GET /fleet/fragment/` | One region of a page, for htmx |
| `GET /fleet/events` | The live event stream of one page, per connection |
| `GET /fleet/assets/` | The fleet styles and scripts |
| `POST /fleet/action/` | A prototype action named in the path (`/fleet/action/<name>/<page path>`): it changes nothing and answers a toast saying so. Under the mutation wrap |
| `POST /fleet/console/` | One command of a device's Console tab, answered as a terminal line. Under the mutation wrap |
| `GET /fleet/export/audit` | The audit trail the page's filter keeps, as CSV or JSON, at most 1000 entries |
| `POST /fleet/prototype/step`, `POST /fleet/prototype/hold` | Advance the sample estate's script by one event, and stop it from advancing on its own. Mounted only over a source that can be stepped, which no shipped build links |

The routes, the addresses under them and their package are described in
`fleet-interface.md`.
<!-- source: internal/component/web/fleetui/register.go -- init, sourceRegistered, stepperRegistered -->
<!-- source: internal/component/web/fleetui/handler_action.go -- newActionHandler -->
<!-- source: internal/component/web/fleetui/handler_audit.go -- newAuditExportHandler -->
<!-- source: internal/component/web/fleetui/register_device_pages.go -- consolePattern -->

## Offline backup workspace

The registered `/backups/` subtree is an authenticated rendering and streaming
adapter. `config/artifact.Owner` owns the private files, account-bound identities,
quotas, immutable transfer snapshots, cleanup debt and expiry. The config CLI
registers the daemon operations and binds one owner to each actual plugin Server;
its error-returning OnStop hook seals admission, joins the worker and cleans up.
An embedding host may attach a constructed owner with `AttachArtifactOwner`;
the same publication path refuses replacement and registers cleanup before
exposing it. Attachment transfers lifetime only on success, so a refused owner
that was newly constructed remains the caller's cleanup obligation. The same
owner cannot attach to two servers: a refused caller must retain its original
server's ownership instead of closing that shared owner. The registry retains
the binding until Close finishes, including an active operation's final join.
Every cached-owner lookup also checks shared Server.CheckAdmission, which refuses
new work as soon as Stop enters; the owner lock still serializes active work
with final cleanup.
No web listener is needed for command access to an artifact.
<!-- source: internal/component/config/artifact/owner.go -- Owner, Close -->
<!-- source: internal/component/config/cli/artifact_rpc.go -- serverArtifacts, AttachArtifactOwner, attachServerArtifactsLocked, artifactHandler -->

All private artifact operations use the committed `environment/backup/directory`
setting, with `ze.backup.directory` taking priority. An absent setting resolves
through `paths.DefaultDataDir` to its `backups` folder, giving the installed
Linux and appliance their existing distinct persistent-data roots. Only an
unconfigured development layout with no resolved data directory retains the
OS temporary-folder policy. Explicit relative or unusable folders refuse
without selecting another location. The owner creates a missing parent with
mode `0700`, leaves an existing parent unchanged, and creates its random private
child with mode `0700`. Only that child belongs to its cleanup lifetime. The
selected folder changes only after a successful configuration commit. Its
preparation creates a missing parent and performs a real private-file write,
close and removal probe as the daemon account. Failure or outer reload rejection
keeps the old effective folder. The leaf is not copied into the OS environment,
so an earlier configured value cannot masquerade as an inherited override.
The registered native preparation joins the original reload acceptance scope;
stale acceptance cannot replace a newer accepted directory generation.

New allocations use the accepted folder, while existing workspace, upload and
download paths remain valid in their original private roots. Empty retired
roots are pruned; occupied roots remain bounded by the existing inventory
quotas, and failed removal fences further allocation as cleanup debt. Owner
shutdown joins requests and removes every owned root and any outstanding probe
file, preserving user-owned parent directories. Repeated directory commits
without allocations retain no speculative private roots.
Before creating any parent, the shared server binds the actual live store's
directory policy. The owner refuses its tree and reserved names, including a
resolved link into that namespace, while allowing ordinary sibling folders.
<!-- source: internal/component/config/artifact/directory.go -- configuredBackupParent, backupDirectory -->
<!-- source: internal/component/config/artifact/directory.go -- PrepareDirectory, Complete -->
<!-- source: internal/component/config/artifact/directory_roots.go -- pruneRetiredRoots, checkOwnedParent -->
<!-- source: internal/component/config/cli/register_artifact_directory.go -- prepareArtifactDirectory, captureArtifactDirectory -->
<!-- source: internal/component/config/artifact/owner.go -- ensureRoot, Close -->
<!-- source: internal/core/paths/paths.go -- DefaultDataDir -->
<!-- source: internal/component/config/storage/backup_directory.go -- CheckBackupDirectory, resolveBackupDirectory -->

The initial page also posts **Create backup of this system** to
`/backups/system-download`. This edit-authorized, same-origin POST requests
`request config artifact system snapshot` and downloads `system-backup.zefs`.
The registered command uses the installed data target's store and the same
guarded full-store backup producer. It retains one immutable account-bound
source transfer in the existing owner, without creating an editor workspace or
requiring a committed configuration. Existing read/abort operations stream and
remove it, including after cancellation or a failed response write. The HTTP
response declares the complete snapshot's byte length so an interrupted read
cannot be mistaken for a complete download. Creating a snapshot never invokes
reload or publishes a live configuration.
<!-- source: internal/component/web/backup_transfer.go -- downloadSystem -->
<!-- source: internal/component/config/cli/artifact_system.go -- artifactSystemSnapshot -->
<!-- source: internal/component/config/artifact/system_snapshot.go -- SnapshotSystem -->
<!-- source: internal/component/config/storage/cli/system_backup.go -- BackupSystemTo -->

The artifact command family also exposes the native stored configuration
inventory, history, resolved comparisons, one-statement set and activation,
replacement, and indexed rollback. `show config artifact diff` selects exactly
one other configuration or one revision. Mutation commands consume a completed
private text transfer; their `dry-run` form returns a masked preview without
publishing. They reuse the local config producers and the same complete-artifact
staging boundary as the full-text form. A store handle supplied to that boundary
belongs only to its callback and closes before the owner accepts the result.
The modeled leaves make the operations available to the browser's existing
administrative forms without a separate list of browser operations.
<!-- source: internal/component/config/cli/artifact_config.go -- artifactConfigs, artifactDiff, artifactHistory, artifactConfigMutation, artifactReplace, artifactRollback -->
<!-- source: internal/component/config/artifact/store.go -- ViewStore, ChangeStore, Text, changeStore -->

`request config artifact import artifact <id> name <name> transfer <token>`
imports complete private source bytes under one configuration basename. It
uses the standalone data import producer: new names retain their raw bytes;
existing configurations gain a native version and active publication. This
does not parse or validate the imported configuration as an editor replacement
does. The complete artifact staging boundary retains unrelated keys and drafts.
<!-- source: internal/component/config/cli/artifact_import.go -- artifactImport -->
<!-- source: internal/component/config/storage/cli/main.go -- ImportConfig -->

`request config artifact restore config artifact <id> [name <source-name>]
[client <client-name>]` reads one checked active configuration and its required
saved filter inputs from the private artifact. It uses the same native source
reader as path-based restore and releases the artifact owner's lock before
entering the live target's candidate, confirmed-commit and reload lifecycle.
The managed target must be a declared client, and the selected configuration
must require no saved filter inputs. A server without an applicable reload
owner refuses its own live restore before staging.
<!-- source: internal/component/config/cli/artifact_restore.go -- artifactRestoreConfig -->
<!-- source: internal/component/config/storage/cli/data_rpc.go -- RestoreSelectedConfigFromSource, restoreDaemonConfig -->

`request config artifact restore full` hands a complete export to the daemon's
outer recovery owner. Acceptance retains independent bytes before the response
can trigger restart. Expiry or removal of the uploaded workspace cannot change
that accepted source. The outer owner still requires successful shutdown and
store closure before importing it; this command never replaces a live store.
<!-- source: internal/component/config/cli/artifact_restore.go -- artifactRestoreFull -->

Every native form and download uses RouteDeps.Dispatch with the authenticated
account and request context. All artifact operations require edit authorization,
including `show`, because full artifacts and raw configuration sources carry
credentials. Mutations also use the existing same-origin guard. The HTTP adapter
holds no workspace inventory or domain worker.
Opening the upload page also asks the shared owner for admission, so a closed
owner refuses the page through the same command result as other operations.
The page checks that native list response's outcome without decoding its
successful array as a form document. Refusals use the forms' shared decoder,
preserving the native account, cancellation and closed-service HTTP status.
Received operator-error text passes through the shared checked wire decoder;
a complete native refusal keeps its original text and correction. Incomplete
wire errors receive an actionable refusal in the same HTTP category, and an
authorization refusal names the sign-in page and the required account access.
An operation joined with an independent transfer-abort failure retains both
causes and reports HTTP 500; a singleton join retains the native refusal.
Source uploads apply this verdict before choosing an input-error category:
malformed base64 remains 400 and an HTTP body-limit refusal remains 413 when
abort succeeds. If abort also fails, the response keeps the input and cleanup
evidence, reports 500, and makes no claim that the source was removed.
The deletion form is `delete config artifact <id>`: its terminal `artifact`
keyword already introduces the identity. Artifact operations refuse undeclared
trailing words before looking up their private owner; ownership always comes
from the authenticated account rather than an input argument.
<!-- source: internal/component/web/backup_workspace.go -- HandleBackupWorkspace, ServeHTTP, serve -->
<!-- source: internal/component/web/backup_command.go -- response, decodeBackupAnswer, backupCommandFailure, backupSingleCommandError -->
<!-- source: internal/component/config/cli/artifact_rpc.go -- artifactHandler -->
<!-- source: internal/plugins/config-cli/yang/ze-config-artifact-cmd.yang -- workspace, delete config artifact -->

`request config artifact upload begin` admits an optional exact total. Omitting
total selects bounded unknown-length streaming for multipart uploads. Append
requires the expected offset and at most 195,840 decoded content bytes. Finish
checks exact declared length when supplied, complete integrity, and the existing
configuration census before exposing an artifact identity. Text transfers use
the same authority with a 4 MiB bound, so full browser edits do not depend on one
SSH command packet. Complete artifact uploads retain the 64 MiB allowance.
Arbitrary binary inputs use `request config artifact bytes begin` and the same
append, finish and abort operations. They share the completed-source inventory,
quota and cleanup owner with text and downloads, with a 64 MiB byte limit;
they are never misclassified as UTF-8 text or a complete ZeFS artifact. Native
raw-key operations read their independent bytes only after transfer completion.
The text allowance remains 4 MiB even when a binary source token is supplied.
<!-- source: internal/component/config/artifact/transfer.go -- Begin, Append, Finish, inspectUpload -->
<!-- source: internal/component/config/artifact/transfer.go -- BeginBytes, Bytes, uploadKind -->

The native page opens committed bytes through ReadActiveConfig. Existing drafts,
per-user changes, pending pointers and unrelated raw keys remain separate.
Validation, review and serialization use the shared CLI Editor. Save checks the
committed digest and reviewed-text digest, stages a complete artifact, and uses
PublishArtifactConfig before replacing the retained artifact. Input validation
and serializer warnings remain visible after a successful save.
<!-- source: internal/component/config/artifact/edit.go -- Edit, prepare, publish -->

Native raw-key operations use the same private artifact authority. Binary
sources begin with `request config artifact bytes begin`; ordinary append,
finish and abort retain arbitrary bytes up to 64 MiB in the existing transfer
inventory. They require neither UTF-8 nor a valid ZeFS container. This lets the
native checker and salvage inspect corrupt inputs without admitting those bytes
as an editable workspace. Raw key reads return immutable chunk transfers;
writes and explicit deletion use the native store methods inside the same
complete-artifact staging transaction. Source bytes never leave the owner
between their read and mutation admission.
<!-- source: internal/component/config/artifact/raw.go -- SnapshotKey, WriteKeyFromSource, ViewSource, ProduceArtifact -->
<!-- source: internal/component/config/cli/artifact_raw.go -- artifactBytesBegin, artifactKeyRead, artifactKeyWrite, artifactCheck, artifactRepair -->

Check and repair call the standalone frame/history producers. A failed check
retains its finding document. Repair writes a separate private salvage and
keeps the complete original source; skipped keys and dropped history remain
warnings, unresolved history remains failure, and the existing 8 MiB report
bound retains an explicit counts-only refusal. Even a salvage with no remaining
configuration stays downloadable. All opened storage handles close before the
owner publishes that artifact.
<!-- source: internal/component/config/storage/cli/artifact_tools.go -- CheckSourceAnswer, RepairSourceToArtifact, ArtifactRepairAnswer -->
<!-- source: internal/component/config/storage/cli/data_rpc_repair.go -- repairAnswerWithFix, repairReportRefusalWithFix -->

The same backup subtree provides browser entry for raw sources. Its file form
and base64 paste form stream through the declared bytes-begin, append and finish
commands; neither form requires a valid ZeFS container. Both retain the native
64 MiB decoded allowance. Multipart completion is checked before source
publication, and canceled, malformed or multi-part input aborts its native
transfer. The HTTP adapter owns no source inventory.

`/backups/sources/<transfer>/` renders native check and salvage responses with
their complete finding document, warning lines and failure verdict. A failed
check remains an HTTP failure with its report visible. A repair response can
retain a separately downloadable artifact even when its status is a warning
or an unresolved failure. Downloading the original source does not consume it;
the source form's explicit close owns its final abort. Ordinary immutable
artifact download transfers still abort after their last read. Source admission,
account isolation, expiry and cleanup all remain with the shared command owner.
Both download routes send the native immutable total as HTTP Content-Length.
If a later chunk read fails, the short body is an incomplete HTTP transfer,
so a browser cannot accept its truncated bytes as a completed download. The
original source remains retained; an artifact download still aborts only its
temporary snapshot after the final read or failure.
<!-- source: internal/component/web/backup_source.go -- uploadSource, source, downloadSource -->
<!-- source: internal/component/web/backup_command.go -- response, read, copyTransfer -->
<!-- source: internal/component/web/component_backup_source.templ -- componentBackupSourceUpload, componentBackupSource -->

Saved-session operations are explicit `request config artifact session`
commands. Each operation reconstructs an isolated native Editor, assigns the
authenticated account with the offline CLI's `local` origin, and calls native
ResumeSession. Persisted draft and change records own the session state; there
is no retained Editor map. Ordinary committed sources never take this path.
Set, activation, load, delete, save, discard and commit use the existing Editor
methods. Native candidate staging, promotion and committed-session cleanup
preserve other accounts and origins. Validation advisories require explicit
`force`, and successful commit warnings remain visible. Editor close and native
store close finish before the complete artifact replaces its prior version.
<!-- source: internal/component/config/cli/artifact_session.go -- artifactSessionOperation, boundedArtifactSession -->

Downloads and raw source reads create immutable private snapshots. Committed
configuration snapshots stay in bounded owner memory so ordinary inspection
remains available while a failed disk cleanup blocks new files. Bounded chunk
reads return total, next offset, completion and byte-preserving Blob content;
callers explicitly abort after the last read, including canceled HTTP transfers.
Chunks cannot mix revisions during a concurrent edit. Transfers expire after two
minutes idle, workspaces after one hour, and the worker checks each minute.
<!-- source: internal/component/config/artifact/transfer.go -- Snapshot, Read, Abort -->
<!-- source: internal/component/config/artifact/owner.go -- cleanupWorker, expire -->

Retained artifacts are bounded to 64 MiB each, 32 in total and eight per account;
configuration text is bounded to 4 MiB. Retained transfers and snapshots count
against the shared 256 MiB byte allowance. Partial cleanup failure retains one
conservative debt charge and seals further allocation until removal succeeds.
An upload blocked by cleanup debt returns unavailable (503); a disk snapshot
that cannot clean its staging area reports a storage failure (500). Both use
the same debt inventory and allowance checks.
Storage failures raise the existing doctor-backup-workspace-storage event without
content, account or filename. Cleanup errors remain observable in daemon StopFailure.
<!-- source: internal/component/config/artifact/owner.go -- capacity, checkCapacity, retryCleanupDebt, removeStage, Close -->
<!-- source: internal/component/config/artifact/diagnostic.go -- ReportStorageFailure -->

## Admin command visibility

Admin command discovery omits schema-hidden nodes and their descendants.
Navigation treats a grouping with only hidden children as having no visible
children. Hidden nodes stay in the execution tree for explicitly typed paths.
<!-- source: internal/component/web/handler_admin.go -- adminChildNames, adminHasChildren -->

## Authentication

Reuses SSH user database (`[]ssh.UserConfig`). Two mechanisms:

| Mechanism | When Used | Session Created |
|-----------|-----------|-----------------|
| Session cookie (`ze-session`) | Browser access | Yes (on login) |
| HTTP Basic Auth | JSON API requests | No |

Unauthenticated and refused requests follow RFC 7235 and browser-prompt rules (C-1 (a)):

- **Refused or malformed `Authorization` header (Basic Auth)**: HTTP `401 Unauthorized` with `WWW-Authenticate: Basic realm="ze web"`.
- **Browser navigation with no `Authorization` header and no valid `ze-session` cookie**: HTTP `303 See Other` with `Location: /login?return_to=<sanitized>`.
- **HTMX partial request (`HX-Request: true`) with no credential or valid cookie**: HTTP `200 OK` with `HX-Redirect: /login?return_to=<sanitized>`, where `return_to` comes from the path and query of `HX-Current-URL` (never the fragment URL itself), falling back to `/`.
- **`GET /login` (mounted outside `authWrap`)**: HTTP `200 OK` with the sign-in form, hidden sanitized `return_to` (absolute URLs, `//host`, a backslash, malformed percent-escape, or an ASCII control byte anywhere in the value, empty values, and `/login` normalize to `/`; a browser reads `\` as `/` and drops tab, CR and LF, so `/\host`, `/<tab>/host` and `/./\host`, which `http.Redirect` cleans to `/\host`, would each reach another site), no `Location` or `Set-Cookie`, and one fixed notice when `failed=1`. Answers the same with or without a valid cookie.
- **Refused `POST /login`**: HTTP `303 See Other` to `/login?return_to=<sanitized>&failed=1` (or `200 OK` with `HX-Redirect` for HTMX), no `ze-session` cookie, and the same `auth-fail` audit record.
- **`POST /logout` (under `mutationWrap`)**: ends the request's `ze-session` cookie session in `SessionStore`, clears the `ze-session` cookie (`MaxAge=-1`), and redirects to `/login` (303 See Other, or `HX-Redirect` for HTMX). Requests using Basic Auth or `--insecure-web` carry no cookie session, end nothing, and do not draw the **Sign out** control.
- **Refused-login limit**: 10 refused logins per minute for each client, form and Basic Auth together, logins still being checked included (`internal/core/authlimit`; loopback clients are never limited). Past it, HTTP `429` with `Retry-After` and `Cache-Control: no-store`, and no credential is checked: the sign-in page with a notice on `POST /login`, an operator error on Basic Auth. Valid cookies and requests with no credential are not affected. A login that only logins still being checked hold up waits up to 2 seconds for a place. Limit refusals are logged under `doctor-login-limited`, one line a minute for each client, and write no audit record.
- **Per-handler `401` safety net**: `serverHandler` wraps the mux in `challenge401` so any handler that writes a bare `401` still emits `WWW-Authenticate: Basic realm="ze web"`.

<!-- source: internal/component/web/auth.go -- authMiddleware, LoginPageHandler, loginHandler, LogoutHandler, RequestHasSession, ContextHasSession, writeLoginLimited, challenge401 -->
<!-- source: internal/component/aaa/httpsession/store.go -- ParseBasicAuth, Store.Validate -->
<!-- source: internal/component/aaa/httpsession/return_to.go -- SanitizeReturnTo, PathFromCurrentURL -->

Session tokens: 32 bytes from `crypto/rand`, hex-encoded. Cookie: `Secure`, `HttpOnly`, `SameSite=Strict`. One session per user, 24h TTL.

A session also ends when the running configuration stops declaring its user or
changes that user's own credentials. The session records both which backend
authenticated it (`AuthResult.Source`) and the accepted generation of its own
user's record (`AuthResult.UserGeneration`), and `validateToken` (delegating to
`aaa/httpsession.Store.Validate`) re-checks a session the LOCAL backend granted
against the live local user list and that user's current `UserGeneration` on
every request. The hub advances a user's generation only when that user's
password hash, profiles or SSH keys change (`stampLocalIdentityGeneration`,
`cmd/ze/hub/aaa_lifecycle.go`). An operator who is removed, or whose password or
profiles a reload changes, loses an open browser tab at once, with no restart
and no wait for the TTL. A reload that changes only other users (a new user,
another user's password or SSH key) or nothing local at all keeps the session
valid, so the admin whose commit adds a user is not logged out by it.
<!-- source: internal/component/web/auth.go -- SessionStore.validateToken -->
<!-- source: internal/component/aaa/httpsession/store.go -- localUserSessionStatus, Store.Validate -->
<!-- source: cmd/ze/hub/aaa_lifecycle.go -- stampLocalIdentityGeneration, localUserGenerationFor --> A session a remote backend
granted (RADIUS, TACACS+) is not checked against the local list, because that
list never granted it.

Each `webSession` also stores `LoginSet` (copied from `AuthResult.LoginSet`) and
`IsRecovery` (true only for `SourceLocal` results carrying
`ReservedRecoveryProfile`). `UserCredential.LoginSet` joins
`stampLocalIdentityGeneration`, so changing a local user's `login-service` leaf
advances `UserGeneration` and invalidates the cookie at once. On every request,
`(*SessionStore).validateToken` re-checks `aaa.CheckLoginSet` for `"web"` unless
`IsRecovery` is true. This covers both local sessions and remote sessions that carry a `LoginSet`.
Remote sessions are never checked against the local user list. Editing a
`login-service` set definition and reloading revokes affected cookies on the
next request.
<!-- source: internal/component/web/auth.go -- SessionStore.validateToken, webSession -->
<!-- source: internal/component/web/register_login_service.go -- loginServiceWeb -->
<!-- source: internal/component/aaa/login_profiles.go -- CheckLoginSet -->
<!-- source: cmd/ze/hub/main_servers.go -- liveLocalUsers, liveConfigUsers -->

An SSE stream that is already open on the web UI survives a user removal or a withdrawn `"web"` door until the client disconnects: it authenticates at connect and then blocks for the life of the connection, so no later request exists to refuse. Every mutation route is a fresh request and is refused. By contrast, the looking glass's `/lg/events` SSE stream in `auth-mode user` periodically re-verifies `UserGeneration` and `aaa.CheckLoginSet(..., "looking-glass")` (`callerSessionStillValid`) and closes when a local user is removed or edited or `"looking-glass"` is withdrawn from its login-service set.

## Per-User Editor

The `EditorManager` creates independent `cli.Editor` instances per authenticated user.
Before opening or reusing an editor, it validates the account name through the
same `cli.ValidateUser` boundary as SSH and the console. Unsupported names are
refused before either factory runs, so configuration metadata never invents a
different owner by stripping punctuation or path segments.

<!-- source: internal/component/web/editor.go -- EditorManager, GetOrCreate -->

### The editor mount and its routes

`editorRoutes` is the one table of the editor's routes. It also holds the
routes that run commands on the hub or show its state, which its scope column
marks as served by the hub alone. A route under `/config/`, `/show`,
`/fragment/`, `/monitor`, `/cli`, `/tools/`, `/admin/` or `/events` is a row of
that table and is registered nowhere else.

An `EditorMount` serves the table at one address prefix. The general mount is
the hub's own editor, and its prefix is empty. It is the only mount the hub
registers now. A row states its access and wraps nothing itself. The mount
applies the checks, and a request meets them in this order: authentication, the
removal of the prefix, the mount in the request's context, the edit permission,
the origin, the name of the editor it comes from, the handler. A row that states
no access stops the server at start.

The table marks the page addresses as catch-all rows. The general mount does
not register them: the hub's `/` passes them to `EditorMount.CatchAll`. A
registered `/show/` would make Go's `ServeMux` redirect `/show`, which answers
a page. A catch-all row takes the checks of its own access, as a registered row
does. The row with the longest matching pattern answers. The row `/` answers
every address no other row takes, with the YANG editor.

`NewFileEditorMount` builds the mount of one other stored configuration file,
below an address prefix. It differs from the general mount in these ways:

- It serves the rows of every mount and none that the hub alone serves. Any
  other address below the prefix answers 404. The prefix itself redirects to
  its own `/show/`.
- It has a `ServeMux` of its own, which sees addresses without the prefix.
  `ServeMux` would redirect `/config/set` to `/config/set/` and lose the
  prefix, so the mount answers such an address with 404.
- The prefix is compared one segment at a time, after decoding, so a segment
  may hold an encoded character. The encoding of the rest of the address is
  kept. An address with an empty, `.` or `..` segment, encoded or not, answers
  404.
- It always serves the YANG editor. The switch cookie, the startup mode and
  `?ui=workbench` have no effect.
- It has no event broker, so a commit there shows no banner on the hub's pages.
- It reads and changes its file through its own `EditorManager` alone, and never
  shows the hub's committed tree.
- Every permission it asks for ends with the name of its file, which it takes
  from that manager. Where the general mount asks for `config commit`, it asks
  for `config commit other.conf`. A refusal names the missing permission.
- Its commits and its verify have the origin of a local session. This server
  does not run that file, so an `allow-from` in it that leaves the operator out
  cannot lock the operator out of this server. The general mount keeps the
  address of the request, and its lockout check.
- It has no commit with automatic rollback, because nothing puts that file back.
  The server refuses `confirmed`, `accept` and `abort` with the reason, and the
  page does not draw them. The confirmed-commit window holds the hub's own
  configuration, so the mount neither uses it nor shows it. The review of
  pending changes says that nothing puts the file back, and how to go back
  (`diffModalOpen`). The same window does not say it when it reports a commit
  that failed, met a conflict or had nothing to commit, because no commit
  applied.
- Its pages have no menu of the hub and no event stream: no switch to the
  Workbench, no link to the CLI, no portal menu and no `sse-client.js`
  (`drawsHubPage`). They draw no related tool, because only the Workbench adds
  one to a list.
- Every commit runs in the commit scope of its manager (`SetCommitScope`): a
  function that gets the account of the request and the commit to run. A manager
  with no scope stops the server when the mount is built. The scope runs the
  commit once. The commit answers the content it wrote or its error, so the scope
  records who committed which version and never reads the file again. The outcome
  of the commit stands whatever the scope answers. An error of the scope after a
  commit that applied is a warning on that commit.
- An error of a commit there means that the file is not known to have changed. A
  store that fails after it wrote the file answers an error too.
- Its manager has no commit hook, no live verify hook and no confirm window. They
  act on the hub's own configuration, so building the mount with one stops the
  server.
- The detail of each audit entry starts with `configuration file` and the name of
  its file. The entries of the general mount name no file.

A profile entry matches the words a permission begins with, as it does for an
SSH session on a named configuration. An entry `config commit` therefore covers
every file. An entry `config commit other.conf` covers that file alone: it
grants nothing on the hub's own configuration.

A handler writes every address of the editor without the prefix, and the answer
carries it:

- `mountedAddress` adds the prefix of the mount the request reached. Every
  redirect, `HX-Redirect`, `HX-Push-Url` and fix written in a handler goes
  through it.
- A refusal the editor manager builds has no request, so each mount, the hub's
  own included, claims its manager with its prefix (`claim`). A second mount at
  another address over the same manager is a defect of Ze and panics. The same
  address twice is allowed.
- The `cli` package writes `/show/` and `/config/recover` in the fix of three
  refusals. `mountedRefusal` adds the prefix where the error of `ResumeSession`,
  `PendingDiscardChanges`, `InspectCorruptChangeFile` or `Discard` enters the
  web package.
- Discard and a saved form go back to the page the browser names in
  `HX-Current-URL` or `Referer`. The mount uses that page only when it serves
  it. Any other page, and an address with a dot segment, gives the mount's
  `/show/`.
- Each mount draws with its own copy of the renderer, which puts the mount in the
  context of every component. A template reads it with `editorMountFrom`.
  `SetDecorators` MUST therefore be called before a mount is built.
- The renderer that `NewRenderer` answers holds no mount. The hub's CLI page,
  its admin console, its inspection and tool answers and the feature routes
  draw with the one that `OnHubEditor` answers, which holds the hub's own
  address and name. A template that needs an address MUST fail when it finds no
  mount, and MUST NOT write the hub's address instead. It therefore takes every
  address of the editor from `pageAddress`, `data-url` and `data-base-url`
  included, and the action of a plain form that posts from `formAddress`. Both
  answer an error when they find no mount. The data a handler gives a template
  holds the addresses without the prefix.
- A banner of the hub's event stream is about the hub's configuration and no
  renderer draws it. It gets the hub's mount from `hubBannerContext`.
- A whole page with no mount fails too: `RenderLayout` and `RenderWorkbench` answer an error and write
  nothing (`writePage`), because the attributes of the body that hold the name
  of the editor cannot answer one.

A component that fails to render inside a page leaves a notice in its place,
which says that this part could not be drawn. The cause goes to the server log.

The login page and `/assets/` belong to no editor and get no prefix. On the
hub's own editor the prefix is empty.

On a file mount, `editorNameAttributes` also sets `data-editor-prefix` on the
page body alongside `hx-headers:inherited`. `assets/cli.js` prefixes every
editor request (`/config/*`, `/fragment/detail`, fallback `/show/`) through
`editorAddress`, strips any active prefix via `stripEditorPrefix` before
rewriting `/show/` paths for add/rename/delete actions, and forwards
`X-Ze-Editor` via `editorHeaders` on all `fetch` and `htmx.ajax` calls.
`RouteDeps` supplies the shared `Schema`, `Authenticate`, `Insecure`, and
`NewFileEditorManager` factory (`newFileEditorFactory`, backed by
`cli.NewIsolatedCreatingEditor` without hub confirm-window hooks) so feature
packages can mount file editors without importing hub storage internals.
<!-- source: internal/component/web/editor_name.go -- editorNameAttributes -->
<!-- source: internal/component/web/assets/cli.js -- editorPrefix, editorAddress, stripEditorPrefix, editorHeaders -->
<!-- source: internal/component/web/webroute.go -- RouteDeps -->
<!-- source: cmd/ze/hub/editor_adapter.go -- newFileEditorFactory -->
<!-- source: cmd/ze/hub/service_web.go -- startWebServer -->

#### A request names its editor

With two editors on one server, a page of one must not change the configuration
of the other. An address that lost its prefix would do that, because it reaches
the hub's own editor. So every request says which editor its page belongs to,
and the mount compares that name with its own.

The name of an editor is the address of its mount: `/` for the hub's own, the
prefix and a final slash for another. It travels in one of two ways:

| Request | Where the name is | Who writes it |
|---------|-------------------|---------------|
| Sent by htmx | The header `X-Ze-Editor`, from `hx-headers:inherited` on the page body | `editorNameAttributes` |
| Sent by a plain form that posts | The key `X-Ze-Editor` in the query of its address | `formAddress` |

While the server has another editor, the mount checks the name after the origin
and before the handler:

- A name that is not the mount's own is refused, for every method. A request may
  hold more than one name, and each must be right. A name is decoded and
  compared one segment at a time, as the prefix of an address is. An empty name
  is a wrong one.
- A request with no name is accepted when its method is GET or HEAD, so a
  bookmark, a new tab, a reload, the back button and the return from the login
  page all work. Any other method is refused. `GET /config/add-form/` is refused
  too (`editorRouteEditForm`). It only reads, but a page puts the form it answers
  in itself. A form of another editor would show the values of another
  configuration, and post to it.
- The check never reads the address of the page. A browser may hide it, and
  `RequireSameOrigin` accepts a request that states none.
- The handler sees no trace of the name: neither the header nor the key.

A refusal is a 403 that states the problem, the reason and the fix. The handler
does not run, so nothing changes.

`OtherEditors` turns the check on. The hub makes one and gives it to its own
editor, to `OnHubEditor` and to the feature routes. The feature that serves
another editor calls `Register` while the routes are built, before the server
serves, with a function that answers whether it has an editor now. The function
is asked while requests are served and pages are drawn, so a reload that adds the
first other editor starts the full check at once. The hub's editor is in one of
three states:

| State | A wrong name | No name | New pages hold a name |
|-------|--------------|---------|-----------------------|
| Nobody registered | Not looked at. The request reaches the handler as it was sent | Accepted | No |
| Registered, and the answer is no | Refused | Accepted | No |
| Registered, and the answer is yes | Refused | Refused for a change and for `GET /config/add-form/` | Yes |

The second state exists because a page stays open in a browser after its editor
is gone. An address on that page that lost its prefix reaches the hub, and the
name is all that shows it was meant for another configuration. A page of the hub
drawn while there was another editor sends the right name, which the mount
removes, so that page still works.

The mount of another file always asks for the name, and `NewFileEditorMount`
panics when nobody registered.

The hub registers no such mount yet, because two things are missing:

- The addresses that `cli.js` builds carry no prefix, and the requests it makes
  itself send no name. Every template that a page of such a mount draws takes its
  addresses from `pageAddress` or `formAddress`.
- The mount does not check the right to read. An account that logged in can read
  its pages with no `config enter other.conf` permission.

<!-- source: internal/component/web/editor_commit_scope.go -- CommitScope, SetCommitScope, commitOrigin, rollbackRefusal -->
<!-- source: internal/component/web/handler_config_commit.go -- auditDetail -->
<!-- source: internal/component/web/editor_mount_file.go -- NewFileEditorMount, fileMux, belowPrefix, permission -->
<!-- source: internal/component/web/editor_address.go -- mountedAddress, pageAddress, drawsHubPage, pagePath, parentPage, claim, mountedRefusal -->
<!-- source: internal/component/web/editor_name.go -- OtherEditors, requireName, editorNameAttributes, formAddress -->
<!-- source: internal/component/web/render.go -- Renderer.onMount, Renderer.OnHubEditor, Renderer.context, Renderer.renderComponent, Renderer.writePage -->
<!-- source: internal/component/web/rbac.go -- mountPermission, refusedOnFileMount -->
<!-- source: internal/component/web/ui_mode.go -- workbenchAsked -->
<!-- source: internal/component/web/editor_routes.go -- editorRoutes, EditorRoutePatterns -->
<!-- source: internal/component/web/editor_mount.go -- EditorMount, NewGeneralEditorMount, protect, CatchAll -->
<!-- source: cmd/ze/hub/service_web.go -- startWebServer -->

### Isolation and pending changes

The factory uses `NewIsolatedEditorWithStorage` explicitly. Ordinary stored CLI
editors keep their shared draft view; isolation is a constructor choice, not an
origin-name test. Saving and rebuilding the web candidate preserve that choice.
<!-- source: internal/component/cli/editor.go -- NewIsolatedEditorWithStorage -->
<!-- source: internal/component/cli/editor_view.go -- workingViewMetadata, showPending -->

Each session has an isolated working tree, change tracking, and serialized access via per-user mutex. Operations: `SetValue`, `DeleteValue`, `ApplyFormEdits`, `Commit`, `Discard`, `Diff`, `ChangeCount`, `ReadTree`. Tree reads either run inside `ReadTree` while holding the per-user mutex or receive an isolated deep clone (`viewTree`, `snapshotTree`); `EditorManager` never returns an unlocked live `*config.Tree` pointer.

A newly opened editor resumes this account's pending web intent before it enters
the manager's cache. Recovery includes saved metadata and unsaved assignments
and structural operations. The visible candidate is rebuilt from committed
configuration and only the resumed web session's intent, its saved entries in
their saved order. Other users and this account's SSH
sessions keep their own values and ownership. Candidate text excludes their
pending metadata values, including when a leaf is contested.
<!-- source: internal/component/cli/editor_resume.go -- ResumeSession -->
<!-- source: internal/component/web/editor.go -- GetOrCreate -->

A saved draft that nobody can read does not keep the editor closed. It opens on
the committed configuration with what the user has not saved, records edits, and
refuses a save and a commit with the command that clears the draft.
`WindowNotices` tells the user so at every pass. Each `GetOrCreate` and each pass
compares the digest of the draft with that of the text that was refused
(`resumeAgain`). While they are equal, nothing is parsed or written, and the view
stays as it is. Another text is tried once, and the saved changes are taken in
when it can be read. Every other error of a resume still refuses to open the
editor.

The recovery of a damaged change file at `/config/recover` ends the same way over
such a draft: the file is removed, and an open editor stays open on the committed
configuration. Nothing saved can be put back into the file then, and the form and
the audit record say so. The notices show no text of the draft or of the change file, only
the number of the line, because the line can hold a secret.
<!-- source: internal/component/web/editor.go -- resumeAgain -->
<!-- source: internal/component/web/window_notices.go -- draftNotice -->
<!-- source: internal/component/web/handler_config_recovery.go -- recoverCorruptChangeFile -->
<!-- source: internal/component/cli/editor_unread_text.go -- DraftStillUnreadable, unreadText -->
<!-- test: internal/component/web/editor_unreadable_draft_test.go TestEditorOverUnreadableDraft -->
<!-- test: internal/component/web/editor_unread_text_test.go TestUnreadableDraftIsParsedOnce, TestUnreadableDraftBannerShowsNoText, TestRecoveryOverUnreadableDraft -->

The committed baseline uses the editor constructor's existing parse policy.
Known fields in set or metadata-set text remain inspectable when another field
is obsolete. This does not make that source valid for commit: publication keeps
its strict reader. In a session a commit over it, and a save of something new, are
refused with a text that names each such line, and force does not pass it. The review
and a discard read it as the view does, so both still work. The draft and change-file parsers keep their existing
refusals; the committed-view retry never applies to pending intent.
<!-- source: internal/component/cli/editor_parse.go -- parseEditingConfig -->
<!-- source: internal/component/cli/editor_unknown_lines.go -- sessionLinesRefusal -->

A resume holds one storage guard but consists of separate writes, and an error can
leave one file with the new session and the other with the old one. The next
attempt finishes it, also under the same session ID: nothing is lost and nothing
applies twice (`docs/architecture/config/change-file-structural-ops.md`, "A
resume"). A refused write, replay or final guard release never caches an editor
or changes committed configuration.
<!-- source: internal/component/cli/editor_resume.go -- ResumeSession, resume -->

Explicit discard-all also removes this user's persisted intent from an older
browser session. Browser discard preserves separate SSH edits under the same
account: the shared session discard producer consumes only the resumed browser
session's assignments and structural operations, and retains other owners in
the per-account change file. The shared draft is built again from the committed
configuration and what is still saved, and is removed when nobody has anything
saved (`docs/architecture/config/change-file-structural-ops.md`, "How a change is
taken out"). Another account's saved value at the same leaf remains pending; reopening
the discarding account starts from its committed value. The draft is written
before the change file, so a storage failure remains retryable.
Its audit detail selects the exact account and `web` origin from metadata and uses the
same masked change renderer as the review; it does not infer ownership from a
formatted session identifier or claim SSH or another user's changes were dropped.
The discard snapshot reads through a private editor even when the user's cache
entry was evicted. It never assigns a session identity, resumes custody or
caches that reader: inspecting the audit detail leaves the stored bytes intact.
One storage guard covers committed parsing and the saved draft and per-user
change-file metadata. The unsaved changes are added to the saved ones as a save
adds them, so a saved setting is named at the entry's present name. No other
account's change file is listed or read. An open, read, parse or final
guard-release failure returns an error, and every discard transport stops
before mutation or audit recording.
An exact owner with no stored intent may return an empty detail. When an active
editor is cached, the snapshot takes its user lock after releasing the manager
lock, so it also serializes with that user's edits.

Every discard of the browser runs `EditorManager.DiscardPending`. A discard that
would take the changes of others answers a `contract.DiscardQuestion`, changes
nothing and writes no audit row. The request with `Force` set confirms it.

| Surface | The question | The confirmation |
|---------|--------------|------------------|
| Discard button | `discardQuestion` in `#diff-modal`, status 200, with `HX-Retarget` and `HX-Reswap` | the same POST with `force=true`, from the checkbox |
| Graphical actions `discard`, `discard-path`, `discard-session` | the same overlay, with the form of the action in hidden fields. The page address does not change | the same POST with `force=true`. The answer also closes the overlay out of band, because it sits outside `#content-area` |
| Terminal and `POST /cli` | text, whose fix is the exact command for the operator's position (`cli.FrameFix`): `top discard force <path>` below the root | that command |
| The button without htmx | status 409 with the text and the command | the same POST with `force=true` |

`webDiscardRequest` reads the keywords (`all`, `saved`, `session`, `force`)
before it puts the position in front of a path. A discard that happened can
leave a warning. The button shows it in the overlay (`discardWarning`) and
`POST /cli` shows it in its pane, because their usual redirect would lose it.

`discard saved all` removes a draft that nobody can read, so no diff of it
exists, and `discardDiff` is not called. The row holds what `TakeDiscardAudit`
answers, taken under the user's lock. After any other confirmed discard the same
method answers what others lost, masked, and the row adds it to the user's own
diff (`WithDiscardAudit`). The method is not in `contract.Editor`. An editor
without it is refused before the draft goes, and the row of its other confirmed
discards says that what others lost could not be listed (`takenNotListed`).
The row of `discard session <id>` holds the session and what it lost, from the same
method.
<!-- source: internal/component/web/editor.go -- DiscardPending, discardSaved, discardAuditEditor, takenByDiscard -->
<!-- source: internal/component/web/cli_terminal.go -- executeTerminalDiscard, webDiscardRequest, terminalAuditDetail -->
<!-- source: internal/component/web/handler_config_commit.go -- writeDiscardQuestion, writeDiscardWarning, writeDiscardOverlay -->
<!-- source: internal/component/web/component_discard_question.templ -- discardQuestion, discardWarning, discardModalClosed -->
<!-- test: internal/component/web/discard_question_test.go TestWebDiscardAsksInModal, TestWebDiscardPrintsWhatToType, TestWebDiscardClearsUnreadableDraft, TestWebDiscardShowsItsWarning, TestWebDiscardSaysWhatItCannotList, TestWebDiscardOtherSessionTyped -->
<!-- source: internal/component/cli/editor_pending_snapshot.go -- PendingDiscardChanges, readPendingDiscardChanges -->
<!-- source: internal/component/web/editor.go -- discardDiff -->
<!-- source: internal/component/cli/editor_pending_diff.go -- RenderPendingChanges -->
<!-- source: internal/component/web/handler_config_commit.go -- HandleConfigDiscardWithAuthorizerAndAudit -->
<!-- source: internal/component/config/change_file.go -- PendingChangeFromSessionEntry, StructuralOp.PendingChange -->

An unreadable per-account change file has a separate recovery form at
`/config/recover`. The form opens without creating an editor. Both viewing it
and confirming recovery require configuration-discard authorization; the POST
also requires the normal same-origin check. Confirmation discards every unsaved
change of the authenticated account, SSH and console intent included, because
its ownership cannot be parsed. What the account saved stays: the file is written
again from the saved draft, with the saved structural instructions and the lines
that say over which configuration the changes were made, and it is removed when
there is nothing to write (`docs/architecture/config/change-file-structural-ops.md`,
"Clearing a change file that nobody can read"). The separate
saved draft file, other accounts and committed configuration are kept.
The recovery producer checks the file's content fingerprint under the storage
guard before clearing it, so a stale confirmation cannot delete replacement
changes. A form that promised to keep the saved changes is refused with 409 when
the saved draft can no longer be read at the confirmation. Readable candidates, including invalid leaf values that remain
editable, are refused. The page and audit record never include raw file contents.
The editor's recovery notice names only the authenticated account's retained
change-file basename, without displaying the host path or the parser error.
<!-- source: internal/component/cli/editor_change_recovery.go -- InspectCorruptChangeFile, CorruptChangeFile.Discard -->
<!-- source: internal/component/cli/editor_draft.go -- SaveDraft -->
<!-- source: internal/component/web/handler_config_recovery.go -- recovery form and confirmation, writeConfigRecoveryError -->

Recovery refuses while the account has an active editor request. If the result is
uncertain or cached candidate reconstruction fails, already-admitted requests receive
an unavailable editor that cannot expose or mutate the old candidate. A later
request opens a fresh editor and retries stored recovery. Storage failures
distinguish a kept file, a removed one, one that was written again and an
uncertain result. A removal and a rewrite remain audited even when final cleanup
reports an error, and the record says which of the two happened.
<!-- source: internal/component/web/recovery_blocked_editor.go -- blockedRecoveryEditor -->
<!-- source: internal/component/web/handler_config_recovery.go -- recoverCorruptChangeFile -->
<!-- source: internal/component/cli/editor_change_recovery.go -- ChangeRecoveryOutcome -->
<!-- test: internal/component/web/handler_config_recovery_saved_test.go TestConfigRecoveryKeepsSavedRename, TestConfigRecoveryRewrittenThenRefreshFails, TestConfigRecoveryOverUnreadableDraftSaysSo -->

Authenticated Finder and Workbench requests open the user's current editor and
read a tree snapshot under its session lock, including the first request and
the first request after discard. They refuse a configuration-read failure rather
than displaying the older startup tree. Explicit discard removes the user's
persisted browser changes through the shared session discard producer before ending the
cached editor. Idle eviction preserves those persisted changes.

The review (`Diff`, behind `/config/diff`, the commit page, the commit audit
detail and the terminal) and the commit bar route (`/config/changes`) open the
user's editor the same way when none is cached. A page held open across a
daemon restart or an idle eviction therefore reviews and counts the stored
changes the next commit applies, and an editor that cannot open is refused
rather than answered as an empty review or a zero count. `ChangeCount` itself
reads a cached editor only: its callers run after a request that opened one.
<!-- source: internal/component/web/editor.go -- viewTree, Discard, evictInactive, Diff, ChangeCount -->
<!-- source: internal/component/web/handler_config_commit.go -- HandleConfigChanges -->
<!-- source: internal/component/web/fragment.go -- HandleFragment -->
<!-- source: internal/component/web/handler_workbench.go -- HandleWorkbench -->

A page outside the editor changes a candidate with three methods of the manager.
The fleet pages are the only such page. Each method opens the user's editor, and
the page asks `CallerMayEdit` first, the rule of the editor's own gate.

| Method | What it does |
|--------|--------------|
| `EditCandidate` | Hands a function of the page the committed configuration, the candidate and the pending changes, then applies the edits it answers under the same hold of the user's lock. An editor with nothing pending first takes in what others committed. All values are judged before the first edit. The edits are applied all or nothing, with one write of the change file (`Editor.ApplyEdits`) |
| `PendingCount` | Counts the pending changes. An editor that cannot open and a saved draft that cannot be read are errors, never a count |
| `DropPending` | Hands a function of the page the same three, then discards the paths it answers, as `discard <path>` does, under the same hold |

The committed configuration a page gets here holds the deactivated entries, which
the running configuration lacks. When it cannot be read, nothing is changed or
dropped, and the error says so.
<!-- source: internal/component/web/editor_candidate.go -- EditCandidate, PendingCount, DropPending, candidateView -->
<!-- source: internal/component/cli/editor_edits.go -- ApplyEdits -->
<!-- source: internal/component/web/editor_candidate_test.go -- TestPendingCountRefusesUnreadableDraft, TestDropPendingRefusesUnreadableDraft, TestEditCandidateRefusedLaterEditStagesNothing -->
<!-- source: internal/component/web/rbac.go -- CallerMayEdit -->

A workbench form save (`/config/form/`) is one edit: `ApplyFormEdits` holds the per-user mutex across every field the form posts, so the review diff and a commit see the whole save or none of it, and two overlapping saves never leave one save's value beside the other's. The fields apply in path order (`parseConfigFormFields` sorts them). A field the editor refuses stops the save there, and the fields sorted before it stay applied, because the editor holds no rollback.

Graphical pending review and default session `show | compare` share the editor's
path-qualified renderer, including structural kinds and schema-based masking.
The editor snapshots current committed values and only its own session's intent
under one storage guard. Review leaves candidate content and the original stale
conflict metadata unchanged. A snapshot failure is a refusal; commit and discard
audit preparation stop before acting. Explicit comparison targets, sources and
formats continue through the parsed-tree comparison owner.
The shared renderer returns an error for an invalid pending record, including
an unknown change kind or an unresolved address. The browser manager's `Diff`
returns an actionable operator error separately from review text. A direct
native refusal keeps its original parts; other failures retain every joined
cause. An unreadable saved change file uses the private recovery notice and
names `/config/recover`, without exposing parser evidence. A failed review
never becomes an empty review or a successful audit detail.
The active session's pending count and review collect the same typed records:
in-memory metadata plus that account's saved change-file metadata and structural
operations, selected by session identity and deduplicated before sorting.
Counting one's own intent reads its known change file directly; it does not
depend on listing other accounts' files. The inventory API remains best effort
when a pending file cannot be read, whereas review reports that failure and
stops commit audit preparation. The count is a logical change count: replacing
one scalar has two review lines but counts once, and an empty-entry creation
also counts once.
<!-- source: internal/component/cli/editor_pending_diff.go -- PendingReview, RenderPendingChanges -->
<!-- source: internal/component/cli/editor.go -- pendingChanges, pendingSessionChanges -->
<!-- source: internal/component/web/editor.go -- Diff, reviewRefusal, discardDiff -->

<!-- source: internal/component/web/editor.go -- ApplyFormEdits -->
<!-- source: internal/component/web/handler_config_form.go -- HandleConfigFormWithAuthorizer, parseConfigFormFields -->

**Nothing a request reads is stored on an object other users share.** The
server answers every logged-in user from one process, so one value built at
start and shared by every request (the config completer the hub creates once)
holds only what never changes per user: the schema and the validator registry.
Each request passes its own input into the call. Browser CLI completion
(`/cli/complete`) reads the user's candidate tree through `ReadTree`, which runs
the completion under that user's session mutex, and hands the tree to
`Completer.Complete` as an argument; the completer keeps no tree between calls.
Two users completing at once therefore each see only their own uncommitted
entries.

Each browser command input owns its completion cache and selected candidate.
The shared menu renderer does not hold that state. Enter accepts the visibly
highlighted candidate without executing it; a later Enter submits the command.

<!-- source: internal/component/web/cli.go -- completeCLIInput -->
<!-- source: internal/component/web/editor.go -- ReadTree -->
<!-- source: internal/component/cli/completer.go -- Completer, Complete, completion -->

`Commit` detects conflicts when two users modify the same leaf and returns `CommitResult` with conflict details. Limits: 50 concurrent sessions, 1 hour idle timeout.

The manager separately owns at most 50 per-user command-history owners, using
the same idle timeout. Editor discard and eviction leave recall intact. An idle
history owner is retired only when no call holds it; its username and capacity
remain reserved until publication drains, so an old writer cannot overwrite a
new owner's snapshot. All owners share the existing history keys and the
manager's borrowed store. `Close` seals history admission and drains accepted
writes without discarding candidate intent; the service MUST join HTTP handlers
before calling it, and MUST finish it before releasing the store.
<!-- source: internal/component/web/editor_history.go -- HistorySnapshot, RecordHistory, Close -->

Authenticated `GET /cli?history=1&mode=config|operational` returns a bounded,
masked `entries` array with private/no-store caching. Invalid mode and failed
reads are explicit errors, rather than empty successful recall. The three CLI
POST routes record the command text once before execution. An optional opaque
`submission` id has a bounded per-user receipt window, allowing a file/paste
continuation to reuse its initial receipt even when another command intervened.
The receipt stores no command or uploaded content. Stream fallback carries the
same in-request receipt. Recall failures do not prevent execution: they travel
in `X-Ze-History-Warning`, and terminal JSON also carries `history-warning`.
<!-- source: internal/component/web/cli_history.go -- recordCLIHistory -->

Failed submission recording, including an invalid receipt, raises
`doctor-web-history-unavailable`. An actual JSON delivery failure raises
`doctor-web-history-response`. Each class raises once per minute from
`web-history`, without commands, usernames or raw errors. Both tell the
operator to open `/cli` and reconnect. Shared storage failures retain their
own read and write codes.
<!-- source: internal/component/web/register_cli_history_diagnostic.go -- reportBrowserHistoryUnavailable, reportBrowserHistoryResponseFailure -->

A failed history snapshot owns a browser recall refusal while retaining the
entire storage error as its cause. If both modes failed, both diagnostics and
both `errors.Is` causes remain available; the final recovery action follows
all of that evidence.
<!-- source: internal/component/web/editor_history.go -- historySnapshotFailure -->
The effective mode and control-command eligibility come from the shared CLI
history policy, including automatic entry into configuration mode.
<!-- source: internal/component/web/editor_history.go -- HistorySnapshot, RecordHistory, Close -->
<!-- source: internal/component/web/cli_history.go -- recordCLIHistory, writeCLIHistory -->

Both browser command inputs fetch this projection when they open, after a
submission, and on the first Up press. Each input keeps separate navigation
positions and unfinished drafts for configuration and operational mode. A newer
request, input change, or mode change prevents a late recall response from
replacing the current input. Completion menus keep priority over recall arrows.
The browser never adds submitted commands to its recall projection or saves
recall in localStorage.
<!-- source: internal/component/web/assets/cli.js -- commandRecall, init, initTerminal -->

Each Enter creates one opaque submission receipt. A bar-to-terminal load handoff
and its content continuation reuse that receipt. The terminal marks only its
automatic opening `show` with `history=0`. Streams refresh recall when their
headers arrive, so an ongoing monitor does not delay recall. Recall warnings
remain visible beside execution feedback while commands continue to run.
<!-- source: internal/component/web/assets/cli.js -- newSubmission, init, submitTermCommand -->

Editors with a reload hook commit transactionally: `CommitSessionCandidate` stages a candidate version, the hook (`reloadAfterCommit`) reloads the daemons and promotes the candidate. Editors without a hook commit through the shared configuration store. The web editor manager, SSH session factory and `ze start --cli` console borrow the daemon's one owning store handle.
An explicit-file daemon keeps that file authoritative: publication checks for external changes, updates the file and records stored history. Bare `ze start` uses the stored active configuration.
<!-- source: cmd/ze/hub/session_editor.go -- newSessionEditor reload notifier wiring, attachedConsoleEditorWithHooks -->
<!-- source: cmd/ze/hub/main.go -- sessionReloadHolder late binding -->

The hook can answer an error after it made the candidate active. The manager gives
the error to `SettleFailedCommit` and does not clear the candidate itself. When
the configuration is published, the commit is a success with the error as a warning,
nothing stays pending, and the published text goes on to the archive as after any
commit. Otherwise the error is the answer, and the changes stay pending.
<!-- source: internal/component/web/editor.go -- commitWithOrigin -->
<!-- source: internal/component/cli/editor_publishing_note.go -- SettleFailedCommit -->

When Ze cannot tell whether a commit of the user was applied, the notification bar
says so and names `commit now force` and `discard all`. The commit command and an
edit give the same text as a refusal. The states are in
[Change Files](config/change-file-structural-ops.md), "A commit that did not finish".

The bar shows one banner at a time. When the notice of a forced commit or of a
resume is due while such a text stands, or while a confirm window is open, one
banner carries both texts. The notice stays in it for a minute, because the bar
gets the other text again every second.
<!-- source: internal/component/web/window_notices.go -- WindowNotices.push, pushDiscardNotice, joinTexts -->
<!-- source: internal/component/web/sse.go -- EventBroker.SendNotice -->
<!-- test: internal/component/web/window_notices_overridden_test.go TestDiscardNoticeSharesTheBannerOfAnUnfinishedCommit, TestDiscardNoticeSharesTheBannerOfAnOpenWindow, TestFailedAcknowledgementKeepsBothTexts -->
<!-- source: internal/component/web/window_notices.go -- draftNotice -->
<!-- source: internal/component/cli/editor_settle.go -- UnfinishedCommitNotice -->

Configuration downloads read the daemon's selected source, including external edits to an explicit file. Uploads use the same daemon-owned publication callback and report conflict or reload failures without replacing the committed configuration. Standalone managers stage uploads as candidates and promote them only after acceptance.

The graphical candidate import is a separate authenticated, same-origin POST
at `/config/import`. Native file and paste forms choose root or selected scope,
and merge or replace. The whole form is bounded at 4 MiB before decoding.
The adapter validates choices with the shared load grammar, preserves path
tokens and filename quoting, and supplies the bytes to the normal per-user
configuration command executor. That executor owns typed parsing and atomic
candidate staging. The response refreshes the selected view and OOB commit
status; a removed selected entry returns to its surviving parent collection.
No import publishes configuration before a separate shared commit. Read-only
accounts cannot submit an import; a refused import preserves their candidate
and the submitted form for correction. `GraphicalImportError` supplies the
visible refusal to both this response and the offline corpus's declared-error
check; the corpus must observe a real refusal before accepting its declaration.
<!-- source: internal/component/web/graphical_import.go -- HandleGraphicalImport, readGraphicalImport, GraphicalImportError -->
<!-- source: internal/component/web/editor.go -- SetConfigSource, committedConfig, applyCommittedContent -->

The terminal and the legacy `POST /cli` adapter parse `commit` with the grammar every editor
shares (`contract.ParseCommit`). `commit now`, `commit confirmed`,
`commit accept` and `commit abort` run through `cli.WindowCommit`, the code the
SSH session editor runs, against the daemon's confirmed-commit window that the
hub hands the manager (`SetConfirmWindow`). `commit verify` applies nothing. It
runs the checks of `commit now` and gives the same refusal: the questions, the
validation, warnings included, and the lockout check. When the daemon and the lockout
check both refuse, it answers the daemon's reason and `commit now` the lockout. It judges the text
that the commit would publish (`CommitCandidate`), never the user's view, which can be
older than the commit of a colleague. The live verify of the daemon gets the same text.
Two refusals of `commit now` are not checked, in the terminal and over the API either:
the one beside an open confirmed commit, and the one of a first commit that would
publish an empty configuration.
With no daemon window (`--web-only`),
`commit now` applies directly and the window subcommands are refused.
A browser has no heartbeat, so `commit monitored` is refused in every web editor before
anything is written (`contract.NoHeartbeat`), and completion leaves it out
(`withoutHeartbeatCommits`).
<!-- source: internal/component/web/cli.go -- withoutHeartbeatCommits -->
<!-- test: internal/component/web/commit_monitored_test.go -- TestWebRefusesMonitoredCommit, TestWebCompletionLeavesOutMonitoredCommit -->
<!-- test: internal/component/web/commit_verify_colleague_test.go TestWebVerifyAnswersWhatCommitNowAnswers, TestWebVerifyGivesTheDaemonWhatACommitPublishes, TestWebVerifyRefusesALockout -->
<!-- source: internal/component/web/editor_commit_window.go -- SetConfirmWindow, runCommit, verifyCommitFrom -->
<!-- source: cmd/ze/hub/service_web.go -- SetConfirmWindow -->

The graphical **Confirm Commit** request also uses `runCommit`. An applied
commit keeps its success outcome when session cleanup reports a warning. The
HTMX response closes the review modal, clears the commit bar and displays the
complete success and advisory text in the existing informational notification
bar. A later configuration-change event retains that answer and replaces only
the previous change banner, so repeated events leave at most one banner beside
the advisory. A normal browser request with a warning renders the same text in
the successful page's content, where later notification-bar updates cannot
erase it; clean normal requests keep their redirect to `/`. Neither feedback
path runs the commit again or repeats its success audit and change event.
<!-- source: internal/component/web/handler_config_commit.go -- handleCommitPost -->
<!-- source: internal/component/web/assets/sse-client.js -- connect -->

The dedicated CLI page and the legacy `POST /cli` adapter execute through
`executeTerminalCommand`. The page layout renders no integrated command bar.
The retained adapter answers HTMX requests, while the CLI page reads a JSON
envelope and offers the browser content picker when a load needs local input. Configuration commands other than
commit and discard call `Editor.ExecuteConfigCommand`, which uses the existing
CLI model's command producers. This includes `show` sources and pipes, `insert` of
an ordered leaf-list member and of a list entry before or after another, list-aware
navigation, display options, session visibility and rollback. Commit and every form of discard, `discard session <id>` included,
run through the web manager, which owns daemon publication, confirmed-commit
coordination and the audit row. Operational commands use the authenticated
caller's daemon dispatcher; no SSH connection is opened.

Display and session controls follow the CLI model's Enter behavior. `clear`
restores the current candidate view in configuration mode and empties the
operational output; neither form dispatches a daemon command or drops changes.
Only the exact `configure` control enters configuration mode from operational
mode. Trailing words or pipes retain normal command refusal, and configuration
mode refuses `configure` without changing its candidate.
`top clear` and configuration-mode `run clear` retain the current position.
Configuration `exit` switches to operational mode; operational `exit` and
`quit` return to `/show/`. A pending candidate produces a JSON `confirmation`
prompt before leaving; only a repeat submission with `confirm=true` proceeds,
and the candidate remains intact. JSON `navigate` carries the graphical
destination. Both modes render help from `cli.EditorHelpEntries`.
The terminal renders a page-local Confirm/Cancel form and repeats the same
submission receipt with `confirm=true` only after Confirm; Cancel leaves the
output, mode and candidate intact. No native browser dialog is involved.

Bare `stop` and `restart`, including their configuration-mode `top` forms, use
the same form before daemon execution. `contract.LifecycleCommand` is the one
exact-word mapping to `request shutdown` and `request restart`. After Confirm,
the normal authenticated dispatcher owns authorization and accounting, and its
transport-completion action runs after the accepted JSON answer is written.
Confirmation grants no authority. These controls and display `clear` bypass
stream discovery, while an operational command beginning with `clear` retains
normal dispatch. A restart remains the daemon's registered restart operation;
it does not request a host reboot.

<!-- source: internal/component/web/cli_controls.go -- executeTerminalControl, terminalEditorHelp -->
<!-- source: internal/component/cli/contract/lifecycle.go -- LifecycleCommand -->
<!-- source: internal/component/web/cli_stream.go -- cliStreamInput -->

The graphical YANG editor's selected-item delete and discard buttons call those
same candidate producers. Discarding the selected path preserves pending changes
elsewhere; its audit detail contains only the dropped subset. A removed entry
returns to its parent collection. The controls are absent for read-only users,
and forged mutation requests still pass the existing authorization gate.

<!-- source: internal/component/web/graphical_actions.go -- HandleGraphicalAction, graphicalActionCommand, graphicalSurvivingPath -->

Registered operational commands take precedence over automatic entry into the
configuration editor. For example, operational `delete agent skill` reaches
the daemon, while an unregistered operational `delete` of a configuration path
enters config mode. In config mode, `delete` remains an editor operation and
`run` selects an operational command. The shared CLI mode predicate makes the
same decision for mutation authorization and stream routing; daemon dispatch
still applies the authenticated caller's policy.

The web terminal checks `config enter` before switching to the editor or
accepting a request that claims configuration mode. The same permission
covers implicit entry, configuration history and configuration completion.

The terminal authorizes a config-mode line with the permission string the
editor's own verb table gives its verb (`cli.ConfigPermission`), with `top
<command>` judged as its command. The SSH session editor gates its dispatch
with the same table, so the two surfaces cannot judge a verb two ways. The
strings themselves (`config set`, `config add`, `config delete`, `config
rename`, `config commit`, `config discard`, `config rollback`, `config save`)
are declared once in `internal/component/plugin/types.go` beside `config
edit`, and the web editor's handlers authorize with the same constants. A refusal
is a 403 that names the missing permission, as the SSH editor's does, so a user
who may not move a list entry reads `command restricted by access control: config
add`.

<!-- source: internal/component/web/handler_config.go -- authorizeWebConfigMutation -->
<!-- test: internal/component/web/cli_insert_entry_test.go TestInsertEntryPermission, TestWebTerminalInsertListEntry -->
<!-- source: internal/component/web/cli_terminal.go -- terminalAuthCommand -->
<!-- source: internal/component/cli/config_permission.go -- ConfigPermission, configPermissions -->
<!-- source: internal/component/plugin/types.go -- ConfigAuthSet, ConfigAuthAdd, ConfigAuthSave -->

Operational completion reads the command tree's own help: the tree already
holds every plugin command's node, and the node carries the command's two help
texts. Live builtin and plugin argument values come from
`Server.WithArgCompletion`, which copies the paths it hangs argument producers
on for each request, leaving the shared tree immutable. `GET /cli/complete` accepts `input`,
`path` and `mode`; its normal response is the completion array. With
`explain=true`, it returns `{ "explanation": "...", "found": true }` from the
shared command completer's `Explain`. Unknown input and commands without a long
explanation return an empty explanation and `found=false`. Authentication,
input bounds and path validation apply to both forms.

The operational source is bound after authentication to the request context,
username, remote address and accepted policy generation. It asks the same
system argument-completion RPC as SSH and the attached console. Permission
denial returns HTTP 403, cancellation 408 and a query failure 502 (504 for a
deadline), preserving the failure rather than claiming no runtime values exist.
Unregistered editor conveniences use `ShouldEnterConfigMode` for completion as
they do for Enter.

Completion preserves an actionable producer refusal, including its recovery
action. A plain transport failure gains browser context and a recovery action;
its existing permission, cancellation or timeout HTTP status is preserved.
Invalid submitted modes, stream paths, unauthenticated history reads and web
request admission failures also return the problem, its effect and a final
browser recovery action, with their existing HTTP statuses.

In configuration mode, completion and explanation share the CLI's `LineBehindTop`
selector. Repeated `top` prefixes select the root without changing the raw
argument tail. Root-selected schema completion clears the current path before
reading the same user's candidate tree. `top run` retains the request-bound
operational source used by ordinary `run`.
<!-- source: internal/component/cli/model_commands.go -- LineBehindTop -->
<!-- source: internal/component/web/cli.go -- completeCLIInput, explainCLIInput -->

The terminal checks HTTP status before decoding candidates. A failed query shows
the returned correction in its feedback area. `GET /cli/complete` refuses inputs
longer than 1,024 bytes (`maxAutocompleteInput`) for both completion and
explanation without querying any completer, so a `before` prefix never cuts what
the operator typed. For command-line argument and path-value candidates (where
`CompleteCheckedResult` supplies a `TailBytes` offset and `InsertText`), each
returned item carries `before` (preserving any leading `run ` or `top run `
prefix) and `insert` together; ordinary items omit both. Both the bar and
terminal scripts resolve every replacement, filtering, and `?` explanation
subject through the shared `completionSpan` helper (using `before` and `insert`
when present, and matching live typing against `before` plus either `text` or
`insert`). Inside an open quote, `?` is typed literally rather than requesting
help. `?` asks the shared explanation endpoint for `before + insert` of a
selected candidate, or the completed current input; Tab also reveals that
explanation after completions are exhausted.
Explanation queries do not edit or execute the command. Escape dismisses an
explanation before its underlying menu. Ctrl-U deletes text before the cursor
and closes any open completion menu or explanation in both browser command
inputs, matching readline and the SSH editor without triggering the browser
view-source shortcut. Input, path, mode and a request sequence
prevent a late completion or explanation response from replacing newer state.
Long help and multiline corrections preserve their line breaks; the help region
is bounded and scrollable.

<!-- source: internal/component/web/cli.go -- HandleCLICompleteWithSource, completeCLIInput -->
<!-- source: internal/component/web/assets/cli.js -- completionSpan, filterCachedItems, deleteBeforeCursor, completionResponse, init, initTerminal -->
<!-- source: internal/component/web/component_cli_terminal.templ -- cliConfirmPanel -->

<!-- source: internal/component/cli/model_mode.go -- ShouldEnterConfigMode, IsConfigureCommand -->
<!-- source: internal/component/plugin/dispatch/command.go -- RecognizesCommand -->
<!-- source: cmd/ze/hub/web_completer.go -- Complete, Explain -->
<!-- source: internal/component/plugin/dispatch/arg_completion.go -- WithArgCompletion -->
<!-- source: internal/component/web/cli.go -- HandleCLICompleteWithCommandCompleter -->

The operational `set cli format` command and its completion are produced by
the same CLI functions as SSH. Its completion is offered only while the browser
is in operational mode, including prefixes that also select schema completion.
Configuration mode offers the shared editor's candidates at the current path,
so `set` remains a sole command match before `?` reveals that path's children.
The browser stores only the validated override
in the authenticated user's existing editor session, under its session lock.
An empty override inherits the configured default; reading or changing a
session preference never writes the process environment. Finite operational
answers, including config-mode `run`, pass the override into the existing pipe
processor, where an explicit format pipe takes precedence. Raw streaming
handlers keep their existing text and pipe policy.

The primary CLI projects the caller-local pipe catalog into native controls.
The supported `save` binding offers **Download** for the current successful
finite result. Its `output-complete` field follows the shared editor error,
dispatcher response and pipe-application outcome; the browser never guesses
success from output text. A successful document beginning with `error:` is
still a successful document. Confirmation, content selection, navigation and
refusals do not offer an export. A new request immediately invalidates the
previous result, and downloading never dispatches a second command.

The finite JSON answer keeps display text separate from export bytes.
`output-byte-count` measures only the final selected format before JSON encoding.
Operational warnings remain above the displayed answer and do not enter the
export bytes or consume its size budget. The terminal, tool pages and related
tools show `Warning` when the command's status or completed record outcome
states a warning without diagnostic lines. This label gives no cause or fix
that the command did not supply. Explicit warning lines remain unchanged, and
an authorization refusal hides attached warnings.
<!-- source: internal/component/web/cli_terminal.go -- operationalWarningOutput, executeTerminalOperationalResult -->

A complete result of at most 4 MiB
also carries `output-bytes`, using the command owner's Blob document with `utf-8` or `base64`
encoding. A successful empty answer has a zero count and a complete empty Blob.
The terminal response stores that owner-encoded document as raw JSON,
so Go callers can decode the response without treating the Blob object as a
byte slice. If encoding fails, the endpoint returns HTTP 500 with the cause and
states that the command already ran; the operator must inspect current router
state before deciding whether to repeat it. No successful complete-result
answer is emitted. The browser checks the count, encoding and decoded length before
offering Download; a missing or malformed carrier never falls back to display
text. An oversized result has an explicit refusal, and no silent prefix can be
downloaded. Each replacement and page exit revokes the previous object URL.
The browser negotiates the byte-exact raw-output frames below and retains at
most 4 MiB of original producer bytes separately from its visible tail. It offers
Download only after a successful terminal frame and clean EOF; producer error,
Stop, missing completion, malformed framing or a limit refusal leaves no complete
artifact. Binary output is saved without a decode/re-encode round trip.
An interactive monitor instead offers a **Current frame snapshot**, containing
only the latest displayed frame. Each replacement frame revokes its previous
download URL; a snapshot never claims to contain the monitor's complete history.
Legacy plaintext responses remain visible without a complete-result download.

<!-- source: internal/component/web/cli_download.go -- cliLocalOutputControls -->
<!-- source: internal/component/web/assets/cli.js -- initTerminal -->

<!-- source: internal/component/cli/session_format.go -- ExecuteSessionFormat, SessionFormatCompletions -->
<!-- source: internal/component/web/cli_format.go -- sessionFormatCommand, executeTerminalOperationalForUser -->

<!-- source: internal/component/web/cli.go -- dispatchCLICommand -->
<!-- source: internal/component/web/cli_terminal.go -- executeTerminalCommand, executeTerminalConfigMode, executeTerminalOperational -->
<!-- source: internal/component/web/cli_editor.go -- executeTerminalEditorCommand -->
<!-- source: internal/component/cli/editor_transport.go -- ExecuteConfigCommand -->

`load terminal absolute|relative merge|replace` opens a paste editor. A `load
file` command opens a browser file chooser: the filename is a label, never
permission to read a file on the daemon. The selected or pasted bytes are posted
as `content`; parsing and candidate merge/replace use `Model.applyLoad` and the
editor's atomic load implementation. Loading changes the candidate and still
requires commit. Content is limited to 4 MiB. Display preferences stay with the
authenticated user's editor. The browser queues commands so each line uses the
position returned by the previous line, and a quoted `?` stays part of its value.

<!-- source: internal/component/cli/editor_transport.go -- ExecuteConfigCommand -->
<!-- source: internal/component/cli/model_load.go -- applyLoad -->
<!-- source: internal/component/web/editor.go -- ConfigCommand -->

Supplied-file operations are separate from candidate loading. Operation owners
register `registry.Meta.SuppliedInput` metadata and YANG-bounded `content`
arguments. The primary Finder's **Inspect or edit local files** disclosure
derives its choices, input count and multi-source composition from those
descriptors, and its help, selections and limits from the actual command tree.
It sits outside **Edit**, so a read-only account can inspect when its command
policy allows the selected operation. `GET /config/inspect/form` updates the
native input controls; authenticated, same-origin `POST /config/inspect`
dispatches exactly one currently offered registered command.

Each source accepts a native file selection or pasted text. The adapter refuses
duplicate or unknown fields, conflicting file/paste input and invalid UTF-8 in
multi-source text before JSON composition. Files stay in memory within the
4 MiB form-body limit. The single encoded command has the owner's smaller
shared input bound, including all sources and their JSON framing.
An uploaded filename becomes a basename diagnostic label, never a daemon path.
Neither endpoint records CLI history or opens an editing session. The current
display preference is read without creating a candidate.

Single-source inputs preserve binary and whitespace bytes. Empty bytes reach
operations whose native content model permits them, such as `show data encode`.
Configuration owners retain their own input refusals. Multiple text inputs form
one UTF-8 JSON object. An operation can use these fields for a before/after
comparison, an editing statement or a complete replacement.
Completion uses the same composition for its configuration and literal editing
input, with modeled context and ghost controls. Secret encode/decode uses one
raw operand input and a modeled option to drop one trailing line ending. Their
owner registrations supply these choices without browser command switches or
browser codecs. Completion input and secret operands remain inside the masked
content argument; the result is returned to the requesting caller.
<!-- source: internal/component/web/graphical_supplied.go -- invocation, readSource -->
<!-- source: internal/plugins/config-storage/yang/ze-storage-cli-cmd.yang -- show data encode -->
<!-- source: internal/component/config/cli/config_detached.go -- suppliedMutation, suppliedReplace -->
<!-- source: internal/component/config/cli/register_supplied_utilities.go -- init -->

Answers use the browser CLI's existing operational formatter with the original
request context and accepted authorizer. A failed validation retains its typed
diagnostic payload beside the original error; displaying that payload does not
mark the result successful or complete. Authorization failures withhold payload
data. The file/paste `load` controls above retain their own candidate staging
behavior and larger input budget.
<!-- source: internal/component/config/cli/register.go -- registerSuppliedCommands -->
<!-- source: internal/component/command/registry/registry.go -- SuppliedInput -->
<!-- source: internal/component/config/cli/config_supplied.go -- suppliedHandler -->
<!-- source: internal/component/web/graphical_supplied_commands.go -- suppliedInspectionCommands, newSuppliedInspectionCommand -->
<!-- source: internal/component/web/graphical_supplied.go -- HandleSuppliedInspectionForm, HandleSuppliedInspection, readSource -->
<!-- source: internal/component/web/cli_format.go -- currentCLIFormat -->
<!-- source: internal/component/web/cli_terminal.go -- executeTerminalOperationalResult -->

The dedicated browser CLI submits through `/cli/stream`. A registered monitor
streams flushed text from the daemon's existing streaming handler; ordinary
commands retain the terminal's JSON response. Authentication, the accepted
authorization policy and command accounting carry through to the producer.
Stop, Ctrl+C, a new submitted command or a disconnected browser cancel the
request and release the monitor subscription. A daemon stop cancels it too.
The server bounds producer output to 4 MiB per stream. The browser retains a
visible tail of at most 524,288 UTF-16 code units and marks removed older output.
A failed producer reports its reason. Live pipes use the shared remote stream
validator and event formatter; invalid chains and remote pathname saves are
refused before the producer starts.
The complete download buffer counts original bytes separately from this tail.

<!-- source: internal/component/web/cli_stream.go -- HandleCLITerminalStream, cliStreamWriter.Write -->
<!-- source: cmd/ze/hub/server_stream.go -- serverStreamDispatcher -->

A raw-output consumer opts in with
`Accept: application/x-ze-cli-output+ndjson`. Each newline-delimited JSON data
frame carries base64 `data` and `done: false`, preserving the original bytes
even when a producer write splits UTF-8. After dispatch returns, a final frame
carries `done: true` and an actionable `error` if production failed. Only a final
frame without an error establishes a complete result; cancellation or EOF
without that frame leaves the result incomplete. Producer text is never parsed
for an error prefix. A refusal before output retains its HTTP error status,
including 403 for denied authorization. A command the streaming dispatcher does
not handle retains its finite JSON response.

Raw frames contain at most 32 KiB of producer bytes and 64 KiB of encoded JSON;
the 4 MiB budget counts producer bytes before base64 encoding. Each frame write
has a five-second socket deadline. Write, flush and deadline failures cancel
production and prevent a successful terminal frame. The request retains no
server transcript or output queue. Clients that do not request this media type
retain the flushed plaintext response and its visible error trailer.

<!-- source: internal/component/web/cli_output.go -- acceptsCLIOutput, cliOutputWriter.Write, cliOutputWriter.finish, cliOutputWriter.frame -->

An interactive consumer opts in with
`Accept: application/x-ze-cli-view+ndjson`. A matching registered CLI view uses
the same owner selector and `RunBrowserView` model as the terminal. Each
newline-delimited JSON frame carries an opaque `handle`, increasing `sequence`,
plain `text`, owner-declared `controls` (`id` and `label`) and `done`. A failed
request that already wrote frames adds an actionable `error` in a final frame.
The dedicated browser CLI offers this media type on every command request; the
server's registered view selector decides whether it applies. Ordinary commands
retain JSON, and other live consumers retain flushed text. The browser displays
only the latest rich frame and clones the button markup from a templ template,
setting owner labels and frame text with `textContent`. Controls post only their
own handle and declared action to `/cli/view/action`, await the response and
show a producer refusal in the feedback area. Stop stays usable while another
action is pending. No protocol-specific selection or sorting lives in JavaScript.

The browser checks the request generation, handle and increasing sequence before
projecting a frame. It decodes split UTF-8 chunks incrementally and limits each
decoded line to the transport's 64 KiB frame budget. End, Stop, abort, a new
command or page removal clears all controls and releases the response reader.
A final structured producer error remains visible when updates end.

Raw and interactive streams share `serverStreamCommand` admission: registry and
schema checks, remote pipe validation, original command authorization and START/STOP
accounting happen before a view factory or handle opens. For instance-form streams
such as `monitor network instance <name> bgp`, authorization judges the bare
command (`monitor bgp`) so existing profiles grant or deny by command rather than
repeating every VRF name, while START/STOP accounting records the full
instance-form line typed by the operator. The hub binds the same
factory composition used by SSH. Dashboard polls and detail requests use the
original accepted caller, policy and request context through the dispatcher;
the web adapter reads no protocol state. Direct probe factories retain their
existing context-cancellation contract.

Raw piped streams use `command.RunStreamPipes`, the same newline event adapter
as SSH exec. It formats each complete event once, retains split events up to
4 MiB and refuses a larger event without truncation. Unpiped raw streams retain
the producer's original bytes. Rich views retain the full command and apply
their registered model's stream pipes.
<!-- source: internal/component/command/pipe_stream.go -- RunStreamPipes, streamPipeWriter.Write -->
<!-- source: cmd/ze/hub/server_stream.go -- serverStreamCommand -->

The authenticated, same-origin `/cli/view/action` form accepts exactly one
`handle` and one `action`. Only a currently declared control belonging to that
user is admitted. Unknown or ended handles return 410, another user's handle
returns 403, malformed or undeclared actions return 400, and a full queue returns
429. A new action request cannot supply a command, config path or replacement
policy. Two tabs receive distinct handles. Stop cancels at admission even when
the queue or a detail RPC is busy.

The server holds at most 64 active handles, eight pending actions per request
and one latest frame per runner. Each encoded frame is limited to 64 KiB,
action forms to 1 KiB and each socket write to five seconds. Disconnect, write
failure, Stop and daemon shutdown cancel the runner; its owned workers join
before the stream removes its handle. No monitor history or durable view
manager is added.

<!-- source: internal/component/web/cli_view.go -- CLIViewTransport, Action, stream, run, write -->
<!-- source: cmd/ze/hub/server_stream.go -- serverStreamAdmission, serverStreamCommand -->
<!-- source: cmd/ze/hub/view_factory.go -- injectViewFactories, dashboardFactoryFromExecutor -->
<!-- source: cmd/ze/hub/view_web.go -- webViewBinding -->
<!-- source: internal/component/web/assets/cli.js -- initTerminal -->

## YANG Schema Integration

The YANG schema drives the entire UI. No hardcoded field lists.

| Schema element | UI rendering |
|---------------|-------------|
| `ContainerNode` | Sidebar heading (clickable, navigable) |
| `ListNode` | Sidebar heading + entry list + add form |
| `LeafNode` type `TypeBool` | Toggle button (on/off) |
| `LeafNode` type `TypeUint16/32` | Number input with min/max |
| `LeafNode` type `TypeUint64` | Text input with no min/max, because a browser number input cannot hold every 64-bit value exactly |
| `LeafNode` type `TypeIP/IPv4/IPv6` | Text input with pattern validation |
| `LeafNode` type `TypeString` with `Enums` | Select dropdown |
| `LeafNode` type `TypeString` | Text input |
| `MultiLeafNode`, `BracketLeafListNode`, `ValueOrArrayNode` | Member rows with text inputs or schema enum selectors; add, remove, reorder, save and clear actions |
| `FreeformNode` | Entry name and value rows with add, remove, save and clear actions |
| `InlineListNode` | Keyed entry navigation, a typed add form and the entry's schema-backed fields |
| `LeafNode.ShortHelp` | Three renderings of one string. The (i) tooltip on hover, on the field label and the sidebar heading. The `title=` attribute of the label and the input. The placeholder of an input whose leaf is unset and has no default (`fieldPlaceholder`, `view.go`). On the workbench editor it is also the editor's `aria-describedby` target, which is the tooltip element itself (`fieldDescriptionID`, `view.go`) |
| `ContainerNode.ShortHelp` | (i) tooltip on sidebar heading |
| `ListNode.ShortHelp` | (i) tooltip on sidebar heading |
| `LeafNode.Description` | The long explanation, as a block under the editor: `<p class="config-help">` in the config view (`leafInput`) and `<p class="ze-field-help">` in the workbench editor (`fieldWrapper`). A leaf that declares none renders no block. The tooltip keeps the summary, so a multi-line explanation never lands in a `title=` attribute |
| `ContainerNode.Description`, `ListNode.Description` | The long explanation, as a `<p class="config-help">` block in the config view: at the top of the container view (`configContainer`, before the child list) and under the `Entries` heading of the list view (`configList`). `buildConfigViewData` (`handler_config_walk.go`) copies it into `ConfigViewData.Description`. A node that declares none renders no block. The sidebar heading keeps the summary |

<!-- source: internal/component/config/schema.go -- LeafNode, ContainerNode, ListNode, TypeUint64 -->
<!-- source: internal/component/web/fragment.go -- valueTypeToFieldType -->

A union leaf's `LeafNode` also lists its member types in `Union`, in declared
order. A value the editor submits is judged against each member in turn and is
accepted at the first that takes it (RFC 7950 Section 9.12); a value no member
takes is refused. For enum members, the refusal lists their accepted values
and help; other member types are named in words.
<!-- source: internal/component/config/schema.go -- UnionMember -->
<!-- source: internal/component/config/leaf_value.go -- validateUnionValue -->
<!-- source: internal/component/web/fragment.go -- buildFieldMeta, nodeDescription -->
<!-- source: internal/component/web/handler_config_leaf.go -- buildLeafField -->
<!-- source: internal/component/web/handler_config_walk.go -- buildConfigViewData -->
<!-- source: internal/component/web/view.go -- fieldPlaceholder -->

The live Finder detail path handles every node above, including a direct leaf
URL, which reads its current candidate value. Collection saves use the shared
editor's atomic load replacement under the user's session lock. Invalid enum,
range, length or pattern values refuse the save; repeated members are accepted
only for a multi-word value or a schema-declared sequence. Leaf-list inactive
member markers follow the rows when reordered. A multi-word leaf supports only
whole-setting activation through Configuration actions. Stored secret scalar
values still pass through `maskSecretLeaf` before reaching an input.
<!-- source: internal/component/web/fragment.go -- buildFragmentData, populateFragmentFields -->
<!-- source: internal/component/web/handler_graphical_values.go -- validateGraphicalValues, replaceGraphicalValues -->

## TLS

Self-signed ECDSA P-384 certificate, valid 365 days (existing stored P-256 certificates continue to load unchanged on upgrade). `WebCertHosts` is the one declaration of the SAN set for the default network instance: localhost, the two loopback addresses, the listen address, and any extra name the caller gives. When listening on `0.0.0.0` in the default network instance, all non-loopback interface IPs of the default network instance are added so the cert is valid regardless of which IP the client connects to; addresses of named instances are left out of the default certificate, and a list that cannot be read is logged at WARN. For a wildcard listener in a named network instance `<name>`, `WebCertHostsInInstance` builds an isolated SAN set containing only the non-loopback interface IPs of `<name>` (plus the listen address when non-wildcard and any extra names, never default-instance addresses), and `LoadOrGenerateCertInInstance` persists one self-signed certificate per instance under `KeyWebInstanceCert` / `KeyWebInstanceKey` (`meta/web/instances/<name>/cert`, `meta/web/instances/<name>/key`). `WebServer.getCertificate` selects the certificate for the accepting connection's network instance via `vrfnet.AddrNetworkInstance` when no named PKI certificate is configured (a named PKI certificate is served in all instances). The appliance build host takes the default list and has its certificate authority issue the leaf instead (`architecture/appliance/builder.md`). `NewTLSConfig` sets `DefaultCurvePreferences()` (`SecP384r1MLKEM1024`, `X25519MLKEM768`, `CurveP384`, `CurveP521`, `X25519`, `CurveP256`).

Default-instance certificates are persisted in the configuration store (`meta/web/cert`, `meta/web/key`) via the `CertStore` interface, and named-instance certificates under `meta/web/instances/<name>/{cert,key}`. On restart, the existing cert is loaded instead of regenerated, so browsers don't need to re-accept.

TLS handshake errors from browsers rejecting self-signed certs are suppressed in the server error log.

<!-- source: internal/core/selfcert/selfcert.go -- GenerateWebCertWithAddr, LoadOrGenerateCert, LoadOrGenerateCertInInstance, WebCertHosts, WebCertHostsInInstance, CertStore -->
<!-- source: pkg/zefs/keys.go -- KeyWebInstanceCert, KeyWebInstanceKey -->
<!-- source: internal/component/web/server.go -- WebServer.getCertificate -->

## Security Headers

```
Content-Security-Policy: default-src 'self'; script-src 'self'; style-src 'self'
X-Frame-Options: DENY
X-Content-Type-Options: nosniff
Strict-Transport-Security: max-age=63072000; includeSubDomains
Cache-Control: no-store
X-Ze-Version: ze/26.14.71 (ac8f5391; go1.26; linux/amd64)
```

No `unsafe-eval`. All scripts are external files. No inline `<script>` blocks.

`setSecurityHeaders` applies CSP, `X-Frame-Options`, `X-Content-Type-Options`,
and HSTS to every response. `addSecurityHeaders` adds `Cache-Control: no-store`
and `X-Ze-Version` (unless hidden) to an authenticated response, to every
account-wrapped response under `--insecure-web` (`InsecureMiddleware`), and to
`/login`. Static assets under `/assets/` skip `addSecurityHeaders` so browsers
can cache them.

`X-Ze-Version` is the one header an operator can turn off. `environment {
hide-version true; }` sets `ze.hide-version`, and both HTTP servers read it
through `version.HTTPHeaderHidden` before they write the banner. Every other
header above is unchanged by it, and Ze sends no `Server` header.

<!-- source: internal/component/web/auth.go -- setSecurityHeaders, addSecurityHeaders, InsecureMiddleware -->
<!-- source: internal/component/lg/server.go -- securityHeaders -->
<!-- source: internal/core/version/version.go -- HTTPHeaderHidden -->

## Starting the Web Server

| Method | Command |
|--------|---------|
| CLI flag | `ze start --web <port>` |
| Config | `environment { web { enabled true; server main { ip 0.0.0.0; port 3443; } } }` |
| Env vars | `ze.web.listen=ip:port`, `ze.web.enabled=true`, `ze.web.insecure=true`, `ze.web.ui-mode=workbench` (explicit experimental Workbench selection) |

Configured and web-only startup call `startWebServer` in
`cmd/ze/hub/service_web.go`. Web-only mode constructs the native command server
and dispatcher without starting plugins, a protocol engine or a loaded
configuration. Supplied-input tools and the backup workspace therefore use
their normal registered producers and account-bound owners. Event pages read
the command server's own event ring. A command that needs an absent daemon
provider still reports that it cannot run.
<!-- source: cmd/ze/hub/service_web.go -- runWebOnly, webOnlyDispatcher, startWebServer -->

The BGP decode tool also reaches the native command dispatcher. Its registered
local-data producer returns the same `bgp-decode` envelope on the CLI and web,
including the input form and decoded messages. The web layer validates the
form's hexadecimal input but owns no decoder or decode-command bypass.
<!-- source: internal/component/web/page_tools.go -- handleBGPDecodeSubmit -->
<!-- source: internal/component/bgp/cli/register.go -- init -->
<!-- source: internal/component/bgp/cli/decode_answer.go -- dataDecode, decodeAnswer -->

With no config path, `startWebServer` takes the config name from `resolve.DefaultConfig`. When that call errors (the instance name exists but cannot be read), the server is not started: it prints `warning: web server disabled:` and the error to stderr and returns no server, rather than serving `ze.conf`.

Web-only mode stops in two steps. The first Ctrl+C (SIGINT or SIGTERM) prints
"Shutting down (Ctrl+C again to force)...", closes the listener and gives open
connections up to 3 s to finish, then exits 0. A second Ctrl+C during that wait
stops waiting: the process drains its stderr relay (`crashlog.Flush`, at most
500 ms, and at once when no child process holds the stderr pipe), prints
"forced exit" and exits 1. The daemon's own stop has more phases
(`docs/guide/operations.md`); web-only mode has no drain, so it has only these two.
`test/ui/web-only-interrupt-graceful.ci` and `test/ui/web-only-interrupt-force.ci`
drive both steps through `ze start --web-only`. Their driver holds a connection
inside a request handler, so the shutdown has something to wait for, and the
graceful test times the stop against the 3 s deadline.

After the network grace period, shutdown cancels request contexts and closes
remaining connections, including POST streams, then joins admitted handlers.
Expiration of this network allowance alone is not a cleanup failure: a
successful forced close and completed joins fulfill it. Only the exact
deadline error from the supplied context's own expiration takes this path;
earlier cancellation, a transport deadline error before that context expires,
and forced-close failures remain errors.
Only after that join does the server close its owned route resources, then the
service drains command history. After a separate
teardown allowance, a stuck handler or storage call produces an ERROR diagnostic
while the service continues joining. The caller cannot release the borrowed
store before cleanup finishes, including a second queued mode whose write has
not acquired a storage guard yet. A second stop signal or the service-manager
timeout may force process exit. An overdue cleanup never becomes successful
drain merely because its diagnostic timer expired.
The allowance also raises `doctor-web-cleanup-overdue` on the existing report
bus, once per minute across concurrent shutdown callers. Its fixed subject is
web shutdown; it holds no command, username or uploaded content. The daemon's
doctor recent-events check reports it with
`ze show log recent | limit level err | limit component web.server` as the next diagnostic
command. Shared history read and publication failures use
`doctor-cli-history-read` and `doctor-cli-history-write`, including a write that
recovers before a browser polls its status. These events do not replace the
HTTP warning or the strict cleanup join.
<!-- source: cmd/ze/hub/service_web.go -- webService.Shutdown -->

A network shutdown failure separately raises `doctor-web-network-cleanup`
before history cleanup starts. Its fixed subject is `web-network-cleanup`,
and its next command is `ze show log recent | limit level err | limit component web.server`.
It uses the same minute bound. The returned shutdown error still includes
both network and history failures. Startup cleanup relies on each failure's
producer. Web-only shutdown returns failure if web cleanup or command-owned
cleanup fails.
Owned-route cleanup failures propagate in the same shutdown result, but
`ShutdownNetworkError` selects only the original transport cause for this
network diagnostic. A route-only failure is not reported as a network failure.
<!-- source: cmd/ze/hub/register_web_history_diagnostic.go -- reportWebNetworkCleanupFailure -->
<!-- source: cmd/ze/hub/service_web.go -- webService.Shutdown, runWebOnly, startWebServer -->
<!-- source: internal/component/web/server_cleanup.go -- ShutdownNetworkError -->

The same owner handles startup failure and normal/web-only shutdown.
<!-- source: internal/component/web/server_lifetime.go -- requestOwners, serveRequest -->
<!-- source: cmd/ze/hub/service_web.go -- webService.Shutdown -->
<!-- source: cmd/ze/hub/service_web.go -- runWebOnly, forceExitOnSignal -->
<!-- source: internal/test/fixture/web_interrupt_fixture.go -- webInterrupt, webInterruptHold -->

Web-only cleanup joins web requests and command-history writes before stopping
its command server. That stop seals account-bound artifact admission and joins
the artifact owner's cleanup. Startup failures follow the same ownership order.
The borrowed configuration store remains owned until both finish; an error
returns exit status 1 and retains its cleanup cause.
<!-- source: cmd/ze/hub/web_only_owner.go -- shutdownWebOnly -->
<!-- source: cmd/ze/hub/service_web.go -- runWebOnly -->

The web-only command server binds the same outer recovery owner as configured
startup. It publishes a store-only data target and installs the native
response-bound restart action before opening its listener. An accepted full
restore requests the existing stop loop only after its response completes.
Clean cleanup returns restart status 75; a cleanup failure returns 1, so the
outer owner discards the accepted source instead of applying it. The data
target is withdrawn after web requests finish. Live-config restore, import and
rollback refuse before staging when no reload owner is installed.
<!-- source: cmd/ze/hub/web_only_owner.go -- bindWebOnlyRecovery, webOnlyExitStatus, shutdownWebOnly -->
<!-- source: internal/component/config/storage/cli/data_rpc.go -- restoreDaemonConfig -->

The existing second-signal worker ignores command-requested stops. After web
requests and their response callbacks finish, cleanup stops OS signal delivery,
closes the channel and joins that worker before returning the store.
<!-- source: cmd/ze/hub/service_web.go -- runWebOnly, forceExitOnSignal -->
<!-- source: cmd/ze/hub/drain.go -- releaseForceSignals -->

## Web modes

The graphical YANG editor is the default UI, internally named `finder`. It
provides schema navigation and graphical configuration controls. The top bar
offers **YANG editor**, **CLI** and **Workbench (experimental)**. CLI opens the
authenticated browser terminal at `/cli`, without requiring SSH access.

The unfinished RouterOS-style Workbench is an explicit alternative. Select it
in the top bar or set `ze.web.ui-mode=workbench` before startup. Set
`ze.web.ui-mode=finder` to select the YANG editor explicitly. An empty or unknown
mode selects the YANG editor. The current `ze-ui-mode` switch cookie preserves
an operator's explicit selection; the retired `ze-ui` cookie is ignored.

### Portal services

The Services menu is in the top bar of the hub's YANG editor, Workbench, CLI and
admin pages. It lists the services that registered with
`RegisterPortalService`. An entry opens at `/portal/<key>`, in a
frame, or at its own address when the service is `Direct`
([Web components](web-components.md)).

A service can say that it is not available. Its `Available` function is asked
each time a page or a fragment is drawn, and no answer is kept, so an entry
leaves the menus and comes back without a restart. A service with no such
function is always listed. This is the rule of `Available`, and it differs from
`WebRoute.Enabled`, which the hub asks once, when the web server starts.

`PortalServices` is the one reader of the registry. It leaves out every service
that answers no, and each menu and `/portal/` go through it. It copies the
registry first and asks the services after it released the lock, because an
answer can read the running configuration.

While a service is not available:

- `/portal/<key>` answers 404, the answer for a key nobody registered.
- A page that is already open keeps the menu and the frame it drew. Nothing is
  pushed to it, and its next request gets the new answer.
- The service's own address is not refused by this. The handler of that route
  must refuse the request itself.

`Fleet` is such a service (`Mode: true`): it is listed in both the Services menu and every hub shell's topbar mode switch only while the hub declares a managed device, and its routes ask the same question (`fleet-interface.md`, "Routes").

<!-- source: internal/component/web/handler_portal.go -- PortalService.Available, PortalService.Mode, PortalServices, portalTarget, HandlePortal -->
<!-- source: internal/component/web/component_breadcrumb.templ -- topbarActions -->
<!-- test: internal/component/web/handler_portal_test.go TestUnavailablePortalServiceLeftOut, TestUnavailablePortalServiceNotOpened, TestModeSwitchListsRegisteredMode, TestPortalServiceAskedWithoutTheLock -->
<!-- test: internal/component/web/auth_test.go TestSignOutEndsSession, TestSignOutHiddenWhenInsecure -->

### Experimental Workbench layout

| Region | Source |
|--------|--------|
| Top bar (identity, breadcrumb, actions) | `component_workbench_topbar.templ` |
| Left nav (Dashboard / Routing / Logs / ...) | `component_workbench_nav.templ` driven by `workbench_sections.go` |
| Workspace (table + detail) | reuses the existing `detail` fragment so list tables and fields render unchanged inside the new chrome |
| Tool overlay container `#tool-overlays` | `component_tool_overlay.templ`. HTMX `hx-swap="beforeend"` appends each instance as a sibling, so several overlays can pin |
| Commit bar / diff modal / error panel | reused unchanged from Finder; CLI bar removed (available as `/cli` tab) |

### Related-tool execution

`POST /tools/related/run` accepts only `tool_id` and `context_path` (plus an optional `confirm=true` for destructive tools). Raw command text is never trusted from the form. The handler:

1. Walks the schema to the context node and looks up the descriptor by id.
2. Returns a confirmation overlay if the descriptor declares `confirm=...` and the operator has not confirmed.
3. Resolves placeholder substitutions against the user's working tree via `related_resolver.go` (rejects unsafe values, caps depth at 16 segments, caps resolved command at 4096 chars).
4. Dispatches via the standard `CommandDispatcher(command, username, remoteAddr)` so authz, accounting, and peer-selector extraction live in one place.
5. ANSI-strips and 4-MiB-truncates output, splits the first 128 KiB inline and the rest into a `<details>` "Show full output" disclosure, HTML-escapes every leg.

`internal/component/config/system/yang/ze-system-conf.yang` declares `system-version` (`show version`) and `system-health` (`show health`) with `placement=global; presentation=modal; class=inspect` on `container system`. `splitRelatedByPlacement` excludes `placement=global` tools from row and table toolbars in the config workbench so they do not clutter per-node views, while `POST /tools/related/run` accepts them under `context_path=system` and Fleet device-wide tool discovery exposes them alongside qualifying placeholder-free BGP tools (`bgp-health`, `bgp-warnings`, `bgp-errors`).

See `spec-web-2-operator-workbench.md` (Argument Wire Format, Resolved-Value Validation, Day-One BGP Related Tools) for the full descriptor grammar and the BGP YANG annotations that ship with the experiment.

Failed commands retain both their failure explanation and any completed or
rejected records. The terminal uses the dispatcher's retained rendering instead
of walking a consumed record answer again. Tool pages show separate failure and
output fields; related-tool overlays retain the failure state and show the
formatted progress with its explanation. Warning lines remain beside the
answer. These tool outputs retain their existing normalization and size caps,
and an authorization refusal does not expose attached diagnostic data.
<!-- source: internal/component/web/cli_terminal.go -- executeTerminalOperationalResult, operationalDiagnosticPayload -->
<!-- source: internal/component/web/page_tools.go -- dispatchToolCommand -->
<!-- source: internal/component/web/handler_tools.go -- HandleRelatedToolRun -->


## Looking Glass

The looking glass is a separate HTTP server (`internal/component/lg/`) that provides read-only access to BGP state under an explicitly configured authentication mode (`open` for public access, `secret` for shared-secret access, or `user` for per-user AAA login). It runs on its own port (default 8443), independent from the authenticated web UI.

The engine answers 8 looking glass queries at a time, and a query waits up to 10 seconds for its turn: a looking glass can be open to anybody, and one query can read a full table.
<!-- source: internal/component/lg/query_limit.go -- beginQuery -->

All source files in `internal/component/lg/` reference this document via `// Design:` comments.

### LG Source Files

| File | Responsibility |
|------|---------------|
| `server.go` | HTTP server lifecycle, mux setup, TLS, CommandDispatcher. `NewLGServer` builds the one handler chain: `securityHeaders` over `errorfragment.Middleware` over `authMiddleware` over `routeRFC8522` over the mux |
| `handler_api.go` | Birdwatcher-compatible REST API (JSON, snake_case), input validation |
| `handler_ui.go` | HTMX pages (peers, lookup, search), SSE events, asset serving |
| `handler_graph.go` | AS path topology SVG endpoint |
| `graph.go` | Graph data model (nodes/edges from AS paths), prepending dedup |
| `graph_trace.go` | Trace: each router's chain of BGP next hops to its exit, then the exit route's AS path, with its text form |
| `layout.go` | Layered layout algorithm, SVG rendering |
| `render.go` | templ component rendering, page vs fragment detection |
| `view.go` | One named view-model struct per page, which the components take |
| `*.templ` | The markup (`login.templ`, peers, search, help, route tables), compiled into `*_templ.go` by `./le repo update` |
| `embed.go` | Embedded assets (CSS, HTMX, SSE) via go:embed |
| `auth.go` | Unified mode gate (`open`, `secret`, `user`) over the whole mux, `GET`/`POST /lg/login` and `POST /lg/logout` handlers, shared `internal/component/aaa/httpsession` (`ze-lg-session` cookie + HTTP Basic Auth), `authlimit` refused-login rate limiting, `audit.LookingGlass`, and SSE session re-check (`callerSessionStillValid`) |
| `register_login_service.go` | Registers the `"looking-glass"` login-service name in `internal/component/config/loginservice` at `init()` |

<!-- source: internal/component/lg/server.go -- LGServer, NewLGServer -->
<!-- source: internal/component/lg/handler_api.go -- API handlers, birdwatcher transform -->
<!-- source: internal/component/lg/handler_ui.go -- UI handlers, SSE -->
<!-- source: internal/component/lg/graph.go -- buildGraph, extractASPath -->
<!-- source: internal/component/lg/layout.go -- computeLayout, renderGraphSVG -->

### LG TLS

For self-signed TLS, the hub reads existing certificate and key material from
the daemon's store through `LoadOrGenerateCert`. For `ze start <file>`, that
store belongs beside the explicit config file. A `ze init` store in another
directory does not supply that listener's certificate.
<!-- source: cmd/ze/hub/service_lg.go -- buildLGService -->
<!-- source: cmd/ze/hub/cert_store.go -- blobCertStore -->
<!-- source: internal/core/resolve/resolve.go -- StoreDir, StorageFor -->
<!-- source: internal/core/selfcert/selfcert.go -- LoadOrGenerateCert -->

`NewLGServer` takes the PEM material from its caller: a self-signed certificate,
or a leaf-then-intermediates chain from the PKI store. It puts the parsed pair
behind `tls.Config.GetCertificate` and clears `Certificates`, so `crypto/tls`
reads the certificate once for each handshake instead of once for each listener.

`UpdateTLSCertificate` replaces that pair on a running server. A bound listener
is untouched, so an open connection survives the rotation and the next handshake
serves the new chain. Material that does not parse is refused and the previous
certificate keeps serving. The contract every PKI-serving listener follows is
`docs/architecture/pki/tls-listeners.md`.

<!-- source: internal/component/lg/server.go -- getCertificate, UpdateTLSCertificate -->

### LG Named Next-Hop Ranges

An operator names ranges of next-hop addresses in
`environment looking-glass next-hop-range`. The names are the only source of a
next hop's name: nothing is derived from DNS, a peer or the address.

| Step | Where | What it does |
|------|-------|--------------|
| Read | `zeconfig.ExtractLGNextHopRanges` | Answers the list as `map[netip.Prefix]string`, expanding `@<address-group>` keys (including complemented prefixes from `invert yes`) through `policygroup.ResolveStatic` and attaching each entry's `name` to every prefix expanded from that key. Bare host keys normalize to `/32` or `/128`. Literal keys with host bits set (such as `198.51.100.1/24`) are refused with a `rename` repair command that keeps the entry's child `name`. It takes no `enabled` answer, so the names cannot be gated on that leaf. It enforces the 256 limit independently on written entries and expanded ranges (`LGNextHopRangesMax`), refuses literal `none` keys, refuses an entry with no name, refuses live-source or unknown groups and all-empty-group lists, and refuses two distinct entries whose expanded ranges share one canonical prefix (naming both keys). An entry naming a group that holds `cidr [ none ]` or an empty complement contributes no label. It also refuses a literal or expanded range written as an IPv4-mapped IPv6 prefix, such as `::ffff:198.51.100.0/120`: the looking glass reads an IPv4-mapped next hop as its IPv4 address, so only the IPv4 range holds it, and the refusal names that range (`198.51.100.0/24` here, from `lgMappedRangeAsIPv4`). `newNextHopRanges` refuses the same range at the server |
| Validate | `validateNextHopRanges`, registered as the tree validator `lg-next-hop-range` | Calls `zeconfig.ValidateLGNextHopRanges`, leaving missing/wrong-kind/broken/live-source `@group`, host-bit, literal `none`, and all-empty-group refusals to the whole-tree reference walk (`referenceFailures`) while enforcing the 256 written/expanded bounds, IPv4-mapped refusal, required names, and duplicate expanded ranges across distinct keys at commit, `ze config validate`, start, and reload. The 256 bounds are enforced here because the schema walk does not reach `environment` |
| Start | `runYANGConfig`, `serviceDeps.LGNextHopRanges`, `buildLGService` | Hands the map to `lg.LGConfig.NextHopRanges` |
| Hold | `LGServer.nextHopRanges`, an atomic pointer to an immutable list sorted longest prefix first | `nameOf` scans it linearly, bounded by 256, and the first range that holds the address is the most specific one |
| Reload | `listenerMigrator.updateLGNextHopRanges` through the `nextHopRangesUpdatable` interface | Calls `LGServer.UpdateNextHopRanges`, which builds a new list and swaps the pointer, including on policy-only reloads when `environment` itself did not change. No listener is rebound. Always-on hub code names no `lg` type: the map is a standard-library type. The call answers a `restore` function that puts back the list it replaced. `runReloadContext` runs it for every reload that does not end applied, so a reload that is rolled back after the names changed leaves the names of the configuration that stays in force |
| Render | `routeRowsWithNextHopNames` for the route tables and the route detail, `nameNextHopNodes` for the next-hop graph | The templ component `nextHopText` writes the name beside the address, escaped by templ. The SVG label and tooltip are escaped by `renderNextHopGraphSVG`, and the text form carries `name=` |

The peers page reads two keys of the summary row apart: `description`, the
peer's own label, and `group`. The description is a column, and the group is
the tooltip of that cell and an entry of the peer header.

<!-- source: internal/component/config/lg_next_hop_ranges.go -- ExtractLGNextHopRanges, ValidateLGNextHopRanges, LGNextHopRangesMax, lgMappedRangeAsIPv4 -->
<!-- source: internal/component/lg/nexthop_ranges.go -- newNextHopRanges, nameOf, UpdateNextHopRanges, routeRowsWithNextHopNames, nameNextHopNodes, validateNextHopRanges -->
<!-- source: cmd/ze/hub/listener_migrate.go -- nextHopRangesUpdatable, updateLGNextHopRanges -->
<!-- source: cmd/ze/hub/main_reload.go -- runReloadContext, restoreLGNextHopRanges -->

### LG Refused Requests

A handler refuses with `http.Error`, which writes a bare status line. The chain
in `NewLGServer` carries `errorfragment.Middleware`
(`internal/core/errorfragment`), so a request carrying `HX-Request` receives the
same error fragment the web UI answers with, and htmx can swap it into the
element the request named. Everything else is untouched: the JSON API refuses
through `writeJSONError`, and a plain browser or a script still reads the status
line. `.error-fragment` in `assets/style.css` is what an operator sees.

### LG Authentication

An enabled looking glass requires an explicit `auth-mode` (`open`, `secret`, or
`user`) with no default (D-1); `authMiddleware` wraps the entire mux inside
`securityHeaders` and `errorfragment.Middleware` so every route is gated by
construction, and an empty or unrecognized mode fails closed with HTTP `401`.

| `auth-mode` | Credential mechanism | Unauthenticated / refused response | Non-loopback TLS |
|-------------|----------------------|------------------------------------|------------------|
| `open` | None | Not applicable (read-only shared identity) | Optional per `server` entry `tls` leaf (HTML, `/api/looking-glass/*`, and `/.well-known/looking-glass/*` all follow the listener's protocol) |
| `secret` | `Authorization: Bearer <secret>` (case-insensitive `Bearer` scheme per RFC 7235 Section 2.1; case-sensitive secret compared via `subtle.ConstantTimeCompare` over SHA-256 digests) | `401 Unauthorized` with `WWW-Authenticate: Bearer realm="looking glass"` (JSON on `/api/looking-glass/*`, JSend on `/.well-known/looking-glass/*`, plain text / HTMX error fragment on `/lg/*`) | Required (`config-lg-invalid` refuses non-loopback plaintext) |
| `user` | Browser login form (`GET`/`POST /lg/login`) issuing `ze-lg-session` cookie via shared `internal/component/aaa/httpsession` (`serviceName: "looking-glass"`), plus HTTP Basic Auth (`Authorization: Basic ...`, per-request AAA without creating a cookie) across HTML, `/api/looking-glass/*`, and `/.well-known/looking-glass/*` (D-2, D-3) | On `/lg/*`: browser navigation with no credential redirects `303 See Other` to `/lg/login?return_to=<sanitized>` (`200 OK` with `HX-Redirect` for HTMX); refused `POST /lg/login` redirects `303` with `failed=1` (fixed notice); refused Basic credentials answer `401` with `WWW-Authenticate: Basic realm="looking glass"`. On `/api/looking-glass/*` and `/.well-known/looking-glass/*`: JSON/JSend `401` with `WWW-Authenticate: Basic realm="looking glass"` and no browser redirects | Required (`config-lg-invalid` refuses non-loopback plaintext) |

In `user` mode, `GET /lg/login`, `POST /lg/login`, `POST /lg/logout`, and
`/lg/assets/` bypass the session requirement; in `open` and `secret` modes,
`/lg/login` and `/lg/logout` return `404`. `ze-lg-session` shares the
`aaa/httpsession.Store` validation contract with the web UI's `ze-session`
cookie: local sessions re-check live `LocalUsers`, `UserGeneration`, and
`aaa.CheckLoginSet(..., "looking-glass")` (exempting local recovery profiles),
while remote sessions carrying a `LoginSet` re-check `aaa.CheckLoginSet` without
consulting `LocalUsers`. Open `/lg/events` SSE streams also run
`callerSessionStillValid` periodically and close when a local user is removed or
edited or `"looking-glass"` is withdrawn from its login-service set.

Both `secret` and `user` modes enforce refused-login rate limiting for each
client (`internal/core/authlimit`, default 10 failures per minute, attempts in
flight included), returning HTTP `429`
with `Retry-After` (delay-seconds) and `Cache-Control: no-store`, incrementing
`ze_lg_login_refused_total{reason}` (`reason` in `{"credential", "limit"}`), and
recording `auth-fail` audit entries under `audit.LookingGlass` (never logging
passwords or secrets). A request that offers no credential is not counted. A
refusal at the limit writes no audit entry and is logged under
`doctor-login-limited`, one line a minute for each client.

<!-- source: internal/component/lg/auth.go -- authMiddleware, serveSecretAuth, serveUserAuth, handleUILoginPage, handleUILoginPost, handleUILogout, callerSessionStillValid, bearerTokenMatches -->
<!-- source: internal/component/aaa/httpsession/store.go -- Store.Create, Store.Validate, ParseBasicAuth -->
<!-- source: internal/component/lg/register_login_service.go -- loginServiceLG -->

### LG URL Scheme

```
/api/looking-glass/status              Router status (JSON, birdwatcher format)
/api/looking-glass/protocols/bgp       Peer list (JSON)
/api/looking-glass/routes/protocol/X   Routes peer X sent Ze (JSON)
/api/looking-glass/routes/export/X     Routes Ze sent peer X (JSON)
/api/looking-glass/routes/table/X      Best routes by family (JSON)
/api/looking-glass/routes/filtered/X   Filtered routes per peer (JSON)
/api/looking-glass/routes/search?prefix=X  Exact prefix lookup, or every route covering an address (JSON)
/.well-known/looking-glass/v1/...      RFC 8522 Looking Glass Command Set API (JSend JSON)
/lg/login                              Browser sign-in form (GET, unauthenticated) and login (POST) in auth-mode user
/lg/logout                             Session sign-out (POST) in auth-mode user
/lg/peers                              Peer dashboard (HTML)
/lg/lookup                             Route lookup form (HTML)
/lg/search                             Unified search: prefix, AS path, community (HTML)
/lg/peer/{address}                     Routes the peer sent Ze, with the received and sent counts side by side (HTML)
/lg/route/detail                       Route detail fragment (HTMX)
/lg/graph?prefix=X                     AS path topology (SVG)
/lg/graph?prefix=X&mode=nexthop        Next-hop forwarding topology (SVG)
/lg/graph?prefix=X&mode=trace         Trace: routers of the AS, then the AS path (SVG)
/lg/graph?prefix=X&mode=M&format=text  The same graph as deterministic text, for tests
/lg/events                             SSE peer state stream
/lg/assets/                            Static CSS/JS
```

### LG Next-Hop Graph

The next-hop graph draws a router of the AS by its address and a peer outside
the AS by its AS only. `handleNextHopGraph` takes the rows of the one RIB
query `handleGraph` made and asks the peer summary (`show bgp`), as the trace
does, so the mode adds no RIB query and no command.

`nextHopOutsideFrom` reads the peers outside the AS from the summary: the
rows whose `peer-type` is `external`, each with its session address and its
`remote-as`. `buildNextHopGraph` then draws each address of a row
(`peer-address`, `next-hop`) as one of three things:

| The address is | Node | Mark |
|----------------|------|------|
| The session address of an `external` peer | `AS<n>`, in the configured notation. Every external peer of one AS is this one node, and the edges to any of them merge on it. Always layer 0 | `outside` |
| The session address of an `internal` peer | The address, with the name of its `next-hop-range` | `egress` when a row's peer address equals its next hop |
| No peer of the summary (a next hop with no session, a row of a peer with no session) | The address, as for a router. Nothing is derived for it | `egress` on the same condition |

`egress` is a statement about a router of the AS, so an `outside` node never
carries it. `nameNextHopNodes` names an address from the named ranges and an
`outside` node from the AS name the AS path graph shows (`asNames.name`,
"LG AS names" below).

The text form, `renderNextHopGraphText`, writes the nodes by layer, highest
first, then by node, then the edges sorted:

```
mode nexthop
node 198.51.100.3 layer=1
node 198.51.100.1 layer=0 egress name=core
node AS65101 layer=0 outside
edge 198.51.100.3 -> 198.51.100.1
```

A node line is `node <address> layer=N [egress] [name=<name>]` for an address
and `node AS<n> layer=N outside` for an AS outside.

In the drawing an `outside` node carries the class `node outside`
(`outsideNodeClass`), a dashed box. The AS path graph gives an AS the plain
class `node`, which is also a router's here, so the outside takes a class of
its own. Its style block (`outsideNodeStyle`) is written after
`routerGraphStyle` only when the drawing holds an `outside` node: a drawing
of addresses alone keeps the bytes it had before the rule.

| Request | Answer |
|---------|--------|
| The RIB query or the summary failed | `engineRefusal`, with the failure's status |
| The summary does not say which peers are outside the AS (a row with no `peer-type` or another value, an `external` row with no readable address, an `external` row whose `remote-as` is present but unreadable) | 503 with `nextHopSummaryRefusal`, which names `ze show bgp`. The graph is never drawn with every node as an address instead: that would show a neighbour as if it were a router of the AS |
| An `external` row with no `remote-as` at all: a dynamic peer whose OPEN has not arrived, which `setRemoteAS` writes without the field | No refusal. Its AS is not yet known and it has sent no route, so `nextHopOutsideFrom` leaves it out of the outside set; an address a row names that is no known outside peer stays an address, as for any address of no peer |

<!-- source: internal/component/lg/graph_nexthop.go -- nextHopOutsideFrom, buildNextHopGraph, renderNextHopGraphText -->
<!-- source: internal/component/lg/handler_graph.go -- handleNextHopGraph, nextHopSummaryRefusal -->
<!-- source: internal/component/lg/layout_nexthop.go -- outsideNodeClass, outsideNodeStyle, renderNextHopGraphSVG -->
<!-- source: internal/component/lg/nexthop_ranges.go -- nameNextHopNodes -->

### LG Trace Graph

The trace answers one question the two other graphs leave to the
reader: which routers of the AS a prefix crosses, where it leaves, and what
it crosses outside. It is built from two answers the looking glass already
reads and from nothing else: the rows of the one `received` query for the
prefix, and the peer summary.

`traceRoutersFrom` reads the routers of the AS from the summary: the peers
whose row says `peer-type` `internal`, each known by its session address with
Ze. The engine derives `peer-type` from the local AS of the peer's own
session. The summary's top-level `local-as` is the global local AS, which is
0 when the configuration states the local AS on each peer, so the looking
glass never compares with it. A summary that cannot say so (a row with no
`peer-type`, or with a value that is neither `internal` nor `external`) is
refused, because the walk would read a router as an external neighbour.

`buildTraceGraph` starts one walk at each router that sent a row, for each
prefix the answer holds. A router's row for a prefix is its chosen route,
because a router sends the collector its one best path. Each step reads that
route's next hop, and every walk ends with one stated end:

| The last router's route | End | What is drawn |
|-------------------------|-----|---------------|
| Next hop is another router of the AS, not yet crossed | The walk moves to it | An edge between the two routers |
| Next hop is its own address | `exit-own-address` | An edge from that router to the first AS of its path, then the AS chain |
| Next hop is no router's address | `exit-external-address` | An edge from that router to the first AS of its path, the AS the traffic is handed to, then the AS chain. The address is outside the AS, so it is no node: it stays in the walk's `next-hop=` field and in its statement. The neighbour needs no session with Ze |
| Either exit, with an empty AS path | `origin-inside` | No AS: the prefix originates inside the AS at that router. A next hop that is no router's address is drawn as a `neighbor` node by its address, with the edge to it: the path is empty, so there is no AS to draw it as |
| Next hop is a router the walk already crossed | `loop` | The edge that closes the loop |
| The router was named as next hop and sent no row for the prefix | `no-route` | The router, and nothing after it |
| The router sent rows for the prefix that differ (ADD-PATH) | `several-routes` | The router, and nothing after it: a received row carries no mark of the router's own best path, so the walk picks none. Its line says "ends at <router>: Ze holds several routes from it for the prefix and no row says which one it chose" |
| The row carries a next hop or an AS path that the walk cannot read | `route-unreadable` | The router, and nothing after it. Its line says "ends at <router>: Ze holds a route from it, and its next hop or its AS path cannot be read" |

The crossed-router check bounds a walk by the number of routers of the AS, so
there is no hop limit. A router is matched to a next hop by its session
address: a router that writes another of its addresses as next hop is read as
an external address. The trace follows BGP next hops only. The IGP's hops
between two consecutive next hops are not in any row, and `traceNote`
is the one sentence the page and its help show about it.

`traceGraph.undrawn` applies the node cap of the other graphs
(`maxGraphNodes`) to routers, ASes and the next hops of prefixes that
originate inside the AS, together.
`renderTraceGraphText` writes the nodes, the edges, then one `trace` line per
walk, each group sorted, so two requests on the same state give the same text:

```
trace ipv4/unicast 198.18.0.0/24 198.51.100.4 routers=198.51.100.4,198.51.100.3,198.51.100.1 end=exit-own-address next-hop=198.51.100.1 as-path=65101,64500 says: leaves the AS at 198.51.100.1, which announces its own address as next hop
```

The node cap does not bound the walks. A lookup by a bare address answers
every covering prefix, and each one is walked from every router that sent it,
so a graph under the cap can hold thousands of walks. The text form lists the
first 100 (`traceWalksListedMax`), in the graph's own order, and then states
how many it left out, in one last line:

```
unlisted traces=140 says: 140 more traces are not listed: the list stops at 100 lines. Ask for one prefix with its length to see its traces.
```

Every walk still gives its nodes and edges to the graph, listed or not. A
graph of 100 walks or fewer writes no such line.

<!-- source: internal/component/lg/graph_trace.go -- traceRoutersFrom, buildTraceGraph, traceWalkFrom, traceWalk.statement, traceGraph.undrawn, traceGraph.listedWalks, traceUnlistedSentence, renderTraceGraphText, traceNote -->

`handleGraph` serves it as the third value of `mode`: `/lg/graph?prefix=X&mode=trace`.
`handleTraceGraph` takes the rows of the one RIB query `handleGraph` made for
every mode and asks the peer summary (`show bgp`), so the mode adds no RIB
query and no command. Its answers:

| Request | Answer |
|---------|--------|
| `format=text` | `renderTraceGraphText`, with a `name=` on a router or next hop inside a named range and on an AS the resolve component names (`LGServer.traceNames`, "LG AS names" below) |
| `format=svg`, the default | `renderTraceGraphSVG` over `computeTraceLayout` |
| No router of the AS sent a route, or more than `maxGraphNodes` nodes | The message of `traceGraph.undrawn`, in the format asked for, as the other modes answer. With no walk, the message (`traceCounts.noTrace`) starts "No trace: " and says which fact left nothing to draw: "this looking glass has a session with no router of the AS (a peer with an internal session)", "the query answered no route for this prefix", or "no route the query answered came from a router of the AS (a peer with an internal session)". It ends with the three counts, as ". Peers: 11, routers of the AS: 0, routes answered: 9." It names no command, because the page is public and its reader cannot run one |
| The RIB query or the summary failed | `engineRefusal`, with the failure's status (502 or 503), as the other modes answer |
| The summary does not say which peers are routers of the AS | 503 with `traceSummaryRefusal`: a trace drawn from it would state a wrong exit. The visitor reads the whole reason: the first line is `show bgp: ` and the error of `traceRoutersFrom`, the second says "the trace tells a router of the AS from an external neighbour by each peer's peer-type and address, so without them it would state a wrong exit", and the fix names `ze show bgp`, the command whose answer the trace could not read. The log line is at `Info`, never `Warn`: it records a refused request whose reader was told everything, and it is no problem site of its own |
| A `mode` that is none of the three | `graphModeRefusal`, an operator error |

`computeTraceLayout` places the nodes in columns in the direction of the
walk. A router sits in the column of the furthest place any walk reaches it
at, so the starting routers are on the left and the exit on the right of the
routers. The next hops of prefixes that originate inside the AS follow in one
column, when there are any, then each AS in the
column of its furthest place in an exit route's path, the origin AS last. The
drawing is written with the next-hop graph's writers and style
(`writeRouterGraphOpen`, `writeRouterGraphEdge`, `writeRouterGraphNode`,
`routerGraphStyle` in `layout_nexthop.go`), which escape every label, and an
exit router carries the `egress` class the next-hop graph gives an egress.
Under the nodes the drawing writes one line per walk, with the sentence of its
end (`traceWalk.statement`), then `traceNote`: the drawing shows where
a walk went, and only its line says why it ended, so no walk ends silently.
The drawing lists the same first 100 walks as the text form
(`traceGraph.listedWalks`). When it left walks out, the line after them is the
sentence of the text form's `unlisted traces=` line (`traceUnlistedSentence`):
"140 more traces are not listed: the list stops at 100 lines. Ask for one
prefix with its length to see its traces."

The search result panel offers the mode as the third button of
`graph-controls` (`route_table.templ`, **Trace**), and the help page carries
`traceNote` in the panel of its **Trace Graph** card (`help.templ`).

<!-- source: internal/component/lg/handler_graph.go -- handleGraph, handleTraceGraph, traceSummaryRefusal, LGServer.traceNames -->
<!-- source: internal/component/lg/layout_trace.go -- computeTraceLayout, renderTraceGraphSVG, traceEndLines -->
<!-- source: internal/component/lg/layout_nexthop.go -- writeRouterGraphOpen, writeRouterGraphEdge, writeRouterGraphNode, routerGraphStyle -->

### LG Data Access

All BGP data is queried via `CommandDispatcher` (`askCtx`/`queryCtx` calling `CommandDispatcher.JSON` with `r.Context()` and the request's authenticated `plugin.CallerIdentity`, always `ReadOnly: true`). The LG never imports RIB or peer plugin packages. The dispatcher routes commands to the engine and evaluates the caller's RBAC authorization profile (D-4), preserving plugin isolation. When a caller's profile denies a command (`PermissionDenied()`), the looking glass answers HTTP `403 Forbidden` across HTML, HTMX, JSON (`/api/looking-glass/*`), JSend (`/.well-known/looking-glass/*`), and SSE (`/lg/events`).
<!-- source: internal/component/lg/server.go -- askCtx, queryCtx, isPermissionDenied, engineRefusal -->

Both BGP protocol APIs read `show bgp` through the dispatcher. Their `info`
field contains the lowercase session state and reason code separated by one
space. The full BGP response also copies the summary's `last-error` text into
`last_error`.
<!-- source: internal/component/lg/handler_api.go -- handleAPIProtocols, handleAPIProtocolsShort, bgpProtocolInfo -->

#### LG AS names

The name of an AS, on the peer tables, a peer's detail and the
three graphs, comes from the resolve component's command
`resolve cymru asn-name <asn>` (wire method `ze-resolve:cymru-asn-name`),
asked through the same dispatcher as every other fact. The looking glass
holds no resolver and imports no resolve package; the command is answered
from the hub's Team Cymru client, which caches each name for an hour
(`docs/architecture/resolve.md`, "Consumers").

- **One budget per page part.** A graph, a peer table or a peer's detail
  shares one deadline of 2 seconds (`asNameBudget`) across its lookups. The
  deadline reaches the DNS exchange (`dns.Resolver.ResolveTXTWithin`), and a
  lookup asked after it is not sent, so a graph of 100 AS numbers that are
  not cached yet waits at most that long. Within the part each AS number is
  asked once, in decimal whatever the configured notation; nothing is kept
  after the part is drawn.
- **On mouse-over only.** Wherever the looking glass shows an AS, the visible
  text is the number: `AS<n>` in a graph and in a peer's detail, and the bare
  number of the Remote AS column in the peer tables. A name is never drawn
  as text, so it never widens a node (`computeLayout` sizes the AS path nodes
  over the nodes with their names left out, and `formatNextHopNodeLabel` and
  `traceASLabel` write no name). In a drawing the name is the node's
  `<title>`, `AS<n> - <name>` (`asNodeTooltip`, escaped by the writer); in a
  page it is the `title` attribute of the element that shows the AS, escaped
  by templ. An AS with no name has no `<title>` and no `title`, never an empty
  one. The text forms (`format=text`) are read by scripts and keep the name
  as they wrote it before: the AS path graph's node line carries it after the
  number, `node AS<n> <name> layer=N`, the trace adds `name=<name>` to an AS
  line, and the next-hop graph writes an AS outside as `node AS<n> layer=N
  outside`, with no name. The birdwatcher API answers no name.
- **Four answers (including no configured lookup and graceful RBAC degradation).**
  A name is shown on mouse-over when `system asn-lookup zone` is configured.
  `(unknown)`, the command's answer for an AS the configured zone names nothing
  for (every private and documentation AS number), shows the number alone, with
  no tooltip. When no `system asn-lookup zone` is configured
  (`ASNameNotConfigured`), or when the caller's RBAC profile denies
  `resolve cymru asn-name` (`PermissionDenied()`), `asNames.ask` degrades
  gracefully to bare AS numbers without failing the page, sending DNS queries,
  or raising a `doctor-dns-resolver` warning (and when unconfigured, skips
  remaining AS lookups for that page part). Any other failure (the name servers
  did not answer, the budget was spent, the answer was unreadable) also shows
  the number alone, and is reported once per page part: one WARN line under the
  doctor code `doctor-dns-resolver`, and one warning on the report bus
  (`show warnings`, source `lg`, subject `as-names`) whose fix is the command
  for the first AS that failed. The next part that names an AS with no failure
  clears the warning.
<!-- source: internal/component/lg/as_names.go -- asNames, asNameCommand, asNameBudget, ASNameNotConfigured, asNames.ask, asNames.done -->
<!-- source: internal/component/lg/layout.go -- computeLayout, formatNodeLabel, asNodeTooltip -->
<!-- source: internal/component/lg/peers.templ -- peersTableBody, bmpPeersContent: the AS name as title -->

The prefix value of the search page, `/lg/graph`, `routes/prefix` and
`routes/search` goes through one parser, `parsePrefixLookup`. A prefix with
its length has its host bits cleared and is sent as bgp-rib's `exact`
selector, which lists the routes of exactly that prefix. The text filter
`prefix` is never sent: it matches the start of the prefix text, so
`prefix 192.0.0.0/2` would also list 192.0.0.0/24. A bare address is sent as
the `covering` selector and lists every route whose prefix contains it, the
most specific first within each peer. The route detail reads its prefix
through `parseExactPrefixLookup`, the same rule with a bare address refused,
because a detail shows one prefix. Only the text `net/netip` writes for the
parsed value reaches the command line. The contract is Section 3.3 of
`docs/architecture/api/birdwatcher-compat.md`.
<!-- source: internal/component/lg/prefix_lookup.go -- parsePrefixLookup, parseExactPrefixLookup, prefixLookup.appendTo -->

The AS path field of the search page goes through `parseASPathPattern`. It
takes AS numbers separated by spaces, commas or both, in any of the three
RFC 5396 spellings `asn.Parse` reads, with one optional leading `^` and one
optional `$` directly after the last AS number. It sends them after bgp-rib's
`path` filter in the engine's one grammar, `[^] <asn>[,<asn>...] [$]`: asplain
numbers joined by commas, matched as a contiguous run anywhere in the path,
anchored at its start by the `^` and at its end by the `$`, so `65001$` asks
for the routes 65001 originates and `^65010 65001$` is sent as
`^65010,65001$`, the path that is exactly those two numbers. The page reads
the `$` where the engine's `aspathmatch.ParsePattern` reads it and nowhere else: a
`$` in any other place (`65001$$`, `$65001`, `65001 $`) stays part of its
token, which is then no AS number. Every other character (`|`, brackets,
`*`, `+`, `?`, `_`, `-`) and a field with no AS number, `^$` included, are
refused at the page
with an operator error naming the value and the form. The dispatcher's
tokenizer keeps a double-quoted value as one token, but the engine's
`aspathmatch.ParsePattern` reads commas only, so a spaced value would be refused
even quoted: the page writes the comma form.
<!-- source: internal/component/lg/aspath_pattern.go -- parseASPathPattern -->

For BGP peers, the peers page and peer route header display the lowercase
session FSM from `show bgp`. `stateClass` applies the up class to `established`
and the down class to `idle`, `connect`, `active`, `opensent` and `openconfirm`.
<!-- source: internal/component/lg/render.go -- stateClass -->

The peers page shows session history from three keys `show bgp` already
answers for each peer: `state-changed`, `connections-dropped` and `last-error`.
`extractPeers` copies them into `peerRow`, and `peerInfoFrom` into the peer
header above a peer's routes. The table has a column for the first two, with
the cell classes `state-changed` and `connections-dropped`, and the header of
`/lg/peer/{address}` shows all three: the last error has no column because
its text is long. `handleUIEvents` pushes the same rows (`peerStreamBody`), so
the columns of an open page follow the sessions.

The looking glass computes nothing from these values, and it keeps an absent
value apart from a zero. The drop count is a `connectionsDropped`, whose zero value
is "the engine sent no count" and renders an empty cell, and only
`connectionsDroppedFrom` builds a known count. A hand-written `0` for a row whose
key is missing would read as "never dropped". The header of the table is one
list, `peersColumns`, and the row the stream sends when the engine cannot
answer spans its length, so a new column cannot leave that row short.
<!-- source: internal/component/lg/handler_ui.go -- extractPeers, peerInfoFrom, connectionsDroppedFrom, peerStreamBody -->
<!-- source: internal/component/lg/view.go -- peerRow, connectionsDropped, peersColumns -->

A route's age follows the same rule. `bgp-rib` writes the `age` core key on
every route row (`showRow`): whole seconds since it last stored a change to the
route on a received row whose change time it holds, and JSON `null` on a sent
row, a `| best` row, or any row whose change time is unrecorded (`writeRouteAge`
leaves `age` at `null` when unknown). `routeAgeFrom` is the one reader of that
member, treating JSON `null` (or a missing or non-whole-number value) as
unavailable: `routeRows` calls it for the route tables and the route detail, and
`transformRoutes` for the API, so the page and the API agree on which rows have
an age. Its result is a `routeAge`, whose zero value is "the engine sent no
age". A known age renders as `<td class="route-age" data-seconds="192">3m 12s</td>`,
the last cell of a route row: the text comes from `formatElapsed`, which also
words the Uptime column, and `data-seconds` holds the exact value. An unknown
age renders an empty cell with no `data-seconds`, and no Age entry in the route
detail. The API keeps its mandatory `age` member and adds `age_available`
(`docs/architecture/api/birdwatcher-compat.md`, Section 6.2). The looking glass
reads no clock for this: an age is the engine's answer at the moment of the
query.
<!-- source: internal/component/bgp/plugins/rib/rib_pipeline_row.go -- showRow -->
<!-- source: internal/component/bgp/plugins/rib/rib_route_age.go -- writeRouteAge -->
<!-- source: internal/component/lg/handler_ui.go -- routeAgeFrom, wholeNumber, routeRows -->
<!-- source: internal/component/lg/view.go -- routeRow, routeAge -->
<!-- source: internal/component/lg/render.go -- formatElapsed -->
<!-- source: internal/component/lg/handler_api.go -- transformRoutes -->

### LG JSON Convention Exception

The birdwatcher API uses `snake_case` JSON keys (`router_id`, `neighbor_address`, `routes_received`) instead of Ze's standard `kebab-case`. This is intentional for compatibility with Alice-LG and other birdwatcher consumers.

### Starting the Looking Glass

| Method | Config |
|--------|--------|
| Config | `environment { looking-glass { enabled true; auth-mode open; server main { ip 0.0.0.0; port 8443; } } }`. `auth-mode` (`open`, `secret`, or `user`) is required with no default (D-1). Each `server` entry carries its own `tls` leaf (default true); non-loopback addresses in `secret` or `user` mode require TLS |
| Env vars | `ze.looking-glass.listen=ip:port`, `ze.looking-glass.enabled=true`, `ze.looking-glass.auth-mode=open\|secret\|user`, `ze.looking-glass.secret=<secret>`. No variable switches TLS: only the `tls` leaf of a server entry does |

When the looking glass is enabled without an explicit `auth-mode`, `ze config
validate`, commit, and reload refuse it with `config-lg-invalid`, while `ze
start` keeps the looking glass unstarted under `doctor-service-not-started` so
the rest of Ze keeps running. Changing a running looking glass's `auth-mode` or
`secret` on reload is refused before candidate PKI installation and plugin
apply, naming the changed leaf and `privilege.RestartRemedy()`.

The hub builds the looking-glass service with `buildLGService` and starts its
server with `serveLG` in `cmd/ze/hub/service_lg.go`.

<!-- source: cmd/ze/hub/service_lg.go -- buildLGService, serveLG -->

## Facts

What the programs the web UI and the looking glass meet do with a response or a
request. The first four rows are the htmx the web UI bundles, read in the
bundled file at the version named; the looking glass bundles a byte-identical
copy (`internal/component/lg/assets/htmx.min.js`). The fifth is a browser, as
the Fetch standard specifies it. The sixth and seventh are Alice-LG and the Go
HTTP client it sends its requests with. A fact in those seven rows is what that
program does, never what Ze does, and none of them was observed in a browser or
against a running Alice-LG. The last three rows are what three HTTP documents
define, the 429 status code, the `Retry-After` field and the `no-store` cache
directive, quoted from the RFC texts kept under `standards/rfc/full/`. RFC 6585 has a
summary, `standards/rfc/short/rfc6585.md`, and its row names the requirement rows of that
summary that carry its sentences. RFC 9110 and RFC 9111 have summaries,
`standards/rfc/short/rfc9110.md` and `standards/rfc/short/rfc9111.md`, kept as out-of-scope
references that bind Ze to none of their rows: HTTP comes from Go's standard library. Their
rows here record the sentences, name the reference row that carries a sentence when one
does, and say so when none does.

| Fact | Source | Status | Date |
|------|--------|--------|------|
| The web UI bundles htmx 4.0.0. Its default `config.noSwap` is `[204,304]`, and its status check cancels a swap only for a status that list names: before swapping it compares the status, its `NNx` family and its `Nxx` class with `noSwap` and sets the swap style to `none` on a match, and otherwise applies an `hx-status:` attribute of the source element that names the status, its family or its class, when one is present. With neither, and with no `HX-Reswap` header and no `htmx:before:swap` listener that cancels, a response of any other status, 401 included, is swapped into the request's target as a 200 is. A page changes `noSwap` only through an `htmx-config` meta element. | internal/component/web/assets/htmx.min.js htmx 4.0.0 config.noSwap and the status check before swap | verified: read in the minified source at that version (the constructor sets `this.version` to `4.0.0` and `noSwap` to `[204,304]`); a search of `internal/component/web`, `internal/component/lg` and `cmd/ze/hub` found no `htmx-config` meta element and no `hx-status:` attribute outside the bundles, and the one `htmx:before:swap` listener of the web assets (`log-live.js`) cancels nothing; not observed in a browser | 2026-11-29 |
| htmx 4.0.0 dispatches `htmx:response:error` for every response whose status is 400 or above, after reading the body and before it acts on any `HX-` response header. It does not read the event's result, so a listener cannot cancel the swap through it. | internal/component/web/assets/htmx.min.js htmx 4.0.0 the response branch that dispatches htmx:response:error | verified: read in the minified source at that version; not observed in a browser | 2026-11-29 |
| htmx 4.0.0 copies every response header whose name starts with `HX-` onto the request, keyed by the rest of the name in lower case without hyphens. When `HX-Refresh` is `true`, or `HX-Redirect` or `HX-Location` is set, it reloads the page, assigns the location or issues a new GET, and ends the request without a swap. Otherwise, whatever the status, 400 and above included, it takes `HX-Retarget` as the swap target and `HX-Reswap` as the swap style, and then applies the `noSwap` check of the first row. | internal/component/web/assets/htmx.min.js htmx 4.0.0 the response-header copy and the retarget and reswap step before swap | verified: read in the minified source at that version; not observed in a browser | 2026-11-29 |
| htmx 4.0.0 sets four headers on every request it issues: `HX-Request: true`, `HX-Source` (the tag name of the source element, with `#` and its id when it has one), `HX-Current-URL` and `Accept: text/html`. `HX-Current-URL` is `location.href`, the whole address of the page the browser shows, scheme and host included, and not the address the request is sent to. A boosted element adds `HX-Boosted: true`, a request with a target adds `HX-Target`, and an `hx-headers` attribute can add or replace any of them. | internal/component/web/assets/htmx.min.js htmx 4.0.0 the function that builds the request headers | verified: read in the minified source at that version; a search of `internal/component/web`, `internal/component/lg` and `cmd/ze/hub` outside the bundles found no `hx-headers` attribute that replaces `HX-Current-URL`; not observed in a browser | 2026-11-29 |
| The Fetch standard gives a user agent one credential step, and only for a response of status 401: when the request's response tainting is not `cors`, credentials are included and the request has a traversable navigable for user prompts, the user agent prompts the end user for a username and a password in that navigable and fetches again with them. Credentials are included when the request's credentials mode is `include`, or is `same-origin` with response tainting `basic`. Response tainting is `basic` for a request whose mode is `navigate` and for a request whose URL is same origin with the origin that made it; every other request that is not `no-cors` is tainted `cors`. A request made from a window is given that window's traversable, and a navigation the navigable's top-level traversable. The step therefore applies to a page load and to a same-origin `fetch()` whose credentials mode is `same-origin` or `include`, which is what the bundled htmx 4.0.0 sets on its requests and what every `fetch` call of `cli.js` that names a mode sets; it does not apply to a `fetch()` with credentials mode `omit`, nor to a cross-origin one in `cors` mode. The step does not read `WWW-Authenticate`: the standard marks multiple, missing and unparsable challenges "Needs testing". It therefore does not say that a 401 with no challenge raises no prompt, and it does not say what the user agent shows when the end user dismisses the prompt. MDN says of a 401 with a challenge that "usually a client will present a password prompt to the user". | https://fetch.spec.whatwg.org/ 2026-11-20 HTTP-network-or-cache fetch, https://fetch.spec.whatwg.org/ 2026-11-20 main fetch, https://html.spec.whatwg.org/multipage/browsing-the-web.html 2026-11-29 create navigation params by fetching, https://developer.mozilla.org/en-US/docs/Web/HTTP/Guides/Authentication 2026-09-17 The general HTTP authentication framework, internal/component/web/assets/htmx.min.js, internal/component/web/assets/cli.js | verified: read in the Fetch Living Standard last updated 2026-11-20 (the 401 step of HTTP-network-or-cache fetch and its includeCredentials rule, the tainting branches of main fetch, the step that resolves a `client` traversable from a window), in the HTML Living Standard as served on 2026-11-29 (the `navigate` mode and the top-level traversable of a navigation request; the credentials mode line of that request was not read), in the MDN page last modified 2026-09-17, and in the two bundled files (`credentials:"same-origin"` in the htmx request, `credentials: 'same-origin'` in `cli.js`); not observed in a browser, so which dialog a given browser opens, and what it does with a 401 that carries no challenge, rest on no observation | 2026-11-29 |
| Alice-LG's birdwatcher source has no setting for a credential, a token, a request header or TLS: its configuration holds the API base address (`api`) and table, protocol-name and time-format settings only. Its client forms each request address by appending the endpoint to that base, unparsed apart from a trailing slash removed, sends a GET with no request header set, and never reads the HTTP status: it decodes the body as JSON whatever the status, so a JSON error body of a 401 or a 403 is returned to its caller as a result, and a body that is not JSON is a decoding error. It can therefore send neither `Authorization: Bearer` nor a login form, and the one way it can present a credential is the user and password part of the `api` address, through the Go client of the next row. | https://github.com/alice-lg/alice-lg 6.2.0 pkg/sources/birdwatcher/client.go GetEndpoint, https://github.com/alice-lg/alice-lg 6.2.0 pkg/sources/birdwatcher/source.go NewBirdwatcher, https://github.com/alice-lg/alice-lg main pkg/sources/birdwatcher/config.go Config | verified: read in source at tag 6.2.0 (`client.go`, `source.go`) and on `main` as served on 2026-11-29 (`client.go`, whose last commit there is `cda6e949f10f`, and `config.go`, which was not read at 6.2.0); not observed against a running Alice-LG, and no Alice-LG was pointed at a Ze looking glass that asks for a credential | 2026-11-29 |
| Go's `net/http` client adds `Authorization: Basic` built from the user and password of the request URL when the URL carries them and the request has no `Authorization` header of its own. It adds no other scheme. | https://go.googlesource.com/go go1.27.2 src/net/http/client.go send | verified: read in the go1.27.2 source installed on the development machine; the Go release Alice-LG 6.2.0 is built with was not read, and the header was not observed on the wire | 2026-11-29 |
| RFC 6585 defines the status code 429 (Too Many Requests) for rate limiting. Its Section 4 says: "The 429 status code indicates that the user has sent too many requests in a given amount of time ("rate limiting")." and "The response representations SHOULD include details explaining the condition, and MAY include a Retry-After header indicating how long to wait before making a new request." Its Section 7.2 says a server is not obliged to use the code: "Therefore, servers are not required to use the 429 status code; when limiting resource usage, it may be more appropriate to just drop connections, or take other steps." | `standards/rfc/full/rfc6585.txt` | verified: read in the RFC text kept in the repository. `standards/rfc/short/rfc6585.md` carries the two Section 4 sentences as requirement rows: `RFC6585-4-2` (SHOULD, details explaining the condition; met in code by the bodies of the 429s Ze sends, unproven) and `RFC6585-4-3` (MAY, `Retry-After`; set on every 429 that refuses a login, by `authlimit.SetRefusalHeaders`, and not on the 429 of the web monitor queue). No tagged test carries either. The section's one MUST-level sentence, "Responses with the 429 status code MUST NOT be stored by a cache.", is `RFC6585-4-1`, which tagged tests prove on the origin-server side through `Cache-Control: no-store`. The Section 7.2 sentence holds no keyword and is no row | 2026-12-22 |
| RFC 9110 Section 10.2.3 defines the value of the `Retry-After` header field as a date or a whole number of seconds: "The Retry-After field value can be either an HTTP-date or a number of seconds to delay after receiving the response.", with the grammar `Retry-After = HTTP-date / delay-seconds` and `delay-seconds = 1*DIGIT`, and "A delay-seconds value is a non-negative decimal integer, representing time in seconds." | `standards/rfc/full/rfc9110.txt`, `standards/rfc/short/rfc9110.md` | verified: read in the RFC text kept in the repository. None of these sentences holds a requirement keyword, so `standards/rfc/short/rfc9110.md`, an out-of-scope reference, carries no row for them | 2026-12-11 |
| RFC 9111 Section 5.2.2.5 defines the `no-store` directive of a response's `Cache-Control` field: "The no-store response directive indicates that a cache MUST NOT store any part of either the immediate request or the response and MUST NOT use the response to satisfy any other request." and "This directive applies to both private and shared caches." The same section says a cache may still not obey it: "In particular, malicious or compromised caches might not recognize or obey this directive, and communications networks might be vulnerable to eavesdropping." | `standards/rfc/full/rfc9111.txt`, `standards/rfc/short/rfc9111.md` | verified: read in the RFC text, fetched from https://www.rfc-editor.org/rfc/rfc9111.txt on 2026-11-29 and kept in the repository. `standards/rfc/short/rfc9111.md`, an out-of-scope reference that binds Ze to none of its rows, carries the first sentence as `RFC9111-5.2.2.5-1` and `RFC9111-5.2.2.5-2`, one row per MUST NOT. The other two sentences hold no requirement keyword and are no row | 2026-12-11 |
