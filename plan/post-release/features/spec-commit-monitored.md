# Spec: commit-monitored

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | cli |
| Priority | P3 |
| Subsystem | config-cli |
| Release reason | New capability beside `commit confirmed`, which already protects a remote change in the first release |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2027-01-02 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Add `commit monitored <seconds>` to protect an operator from losing a remote router when they change its network configuration. `commit confirmed` needs a second command to keep the change, and it leaves the operator cut off until the whole period ends. A monitored commit needs no second command and rolls back as soon as connectivity is lost.

When the operator runs the command, Ze:

- applies the configuration at once, and keeps the earlier one for the rollback
- exchanges heartbeats with the Ze client of the operator
- has that client open a new SSH connection after the change, to prove that the operator can still log in, and close it once it has worked
- rolls back early when several heartbeats in a row get no answer, or when the new login does not work within as many intervals
- keeps the configuration when the new login worked and the heartbeats were answered until the end

`commit now` and `commit confirmed` keep their behavior, apart from the two defects below. The work reuses the daemon's confirmed-commit window.

The first defect blocked every rollback. When a Ze defect stopped the reload of a commit, the candidate of that commit stayed staged. Each later commit, and each try of the revert, was then refused until Ze restarted, for `commit confirmed` too. Now a commit from `ze cli`, `ze config edit` or `ze ssh` removes its own candidate after such a defect, and a revert removes the one that it staged. `TestMonitoredCommitStoppedInItsReloadIsUndone` proves the first part with a monitored commit, over the code that `commit now` and `commit confirmed` of a session share. `TestStagedReloadRevertCanFollowADefect` proves the second.

Two things stay as they were:

- A commit from the web editor, from an API or from an upload still leaves its candidate staged after such a defect. So does a push of the fleet hub.
- A defect inside the transaction coordinator itself, after some plugins applied. The running configuration is then still the earlier one, so the revert can find no difference and leave what those plugins applied, although the answer says that Ze rolled the commit back. This is read from the code, and no test shows it.

`commit confirmed` still leaves a part-applied change in use until its deadline when a Ze defect stops its apply. `plan/release/fixes/spec-refused-commit-changes-nothing.md` records that case.

The second defect is in the risk warnings. The integration test of this work found it, and this spec fixes it. A plain remote commit that changed the route of the operator's own session got no risk warning. The data plane marks each route that Ze selected with the name of the FIB writer, and not of the protocol that owns it, so the static, OSPF, IS-IS and BGP checks each read the route as another protocol's. Now the daemon reads the owner from its Loc-RIB. This covers the four protocols, a default route, and a session in a network instance. When nobody can tell the owner, each check judges the change as if the route were its own. When the route itself was not found, OSPF and IS-IS judge each active interface, and BGP each peer, because any of them can carry the session.

These cases of the risk warnings stay uncovered:

- When the route lookup fails, a change to the interface that carries the session gives no warning from the interface check.
- A route that is leaked from another network instance has no known owner, so a check in the session's instance still warns. A change in the instance that the route comes from is not judged.
- RSVP-TE has no risk check, so a change that removes an RSVP-TE route of the session gives no warning.
- A change to the route that resolves the next hop of the session's route, such as the OSPF route under an iBGP one, gives no warning.
- When the next hop is the address of a BGP peer that did not give the route, BGP takes that peer for the giver, so a change to the real giver gives no warning.
- Another value for a TCP MD5 password gives no warning, although the session ends when the other side still has the old one. Adding or removing the password gives one.
- A change inside a filter that a BGP peer names, or to the route targets of a network instance, gives no warning.
- A change to a block under `bgp` that a plugin owns, such as a `healthcheck` that withdraws the prefix to which the session's answers come, gives no warning.
- A new BGP peer that later sends a better route gives no warning. Nor does a change to a static route that does not carry the session yet, such as a lower `distance` or a next hop that now works.
- The first static route of a router that had none gives no warning, because the commit starts the static plugin and does not ask it to verify.

Thomas's answers to the design questions, 2027-01-01 (typed):

- Transport: "the ssh connection is used to multiplex heartbeat message".
- Timing: "hearbeat time to be configurable, number of consecutive loss to declare rollback to be configurable, 1 second / 3 times default".
- Two sides of the timing: "The timer should be router specific because effectively a router at the end of what is known to be an unreliable line may want to have worse and longer time", "we should have the same settings on the cli because if we know we are working from a very bad remote location, some of the loss may be caused by our connectivity", and "the final timer should be probably the more lenient value of both because the impact of triggering it is a rollback". Then, during the implementation: "we pick either the router settings or the laptop setting, not a mix, right, whatever is less likely to cause an outage ? longest time for detection".
- Place of the settings: "We have stopped using environment as a place to store data, and its legacy and to be removed", so "it's probably under system you want to have it", and a `system` setting can still be set from the environment by its path.
- Quitting: "Ask offer to run confirm confirm before or just exist accepting it will cause a rollback you will not see". Read as: offer to run `commit accept` before leaving, or leave and accept a rollback that the operator will not see.
- No test before the change: he first asked for a ping before the apply, then removed it: "we can remove if the command works ssh works". Read as: a command that reached the router has already shown that the connection works.
- A new login after the change: "the cli should start a new ssh connection after the commit to make sure it works", and "once it works the new one is closed, it played its role". The rollback logic is the one he gave under Timing, for the new login too.
- Clients: "this feature only work for ze cli and ze ssh", the same in both.
- Display: "the feedback should be in the line above the entry for the text where we give warnning or errors". This replaces his earlier "in the bottom line (where we write configuration/operational)".

## Required Reading

### Architecture Docs
- [ ] `docs/guide/config-editor.md` - "Commit Confirmed", the behavior this feature extends
  → Constraint: the daemon owns the window, never the session. The record is saved before the apply, and the countdown starts when the apply returns.
  → Constraint: a failed revert keeps the window, is tried eight times in all, and leaves `commit abort` and `commit accept` to the owner.
- [ ] `docs/architecture/api/ipc_protocol.md` - "Local-Render CLI Subsystem"
  → Constraint: `ServerSession` answers one request at a time, so a heartbeat carried as a `ze-cli` request would wait behind a long command and read as a loss.
- [ ] `docs/architecture/config/yang-config-design.md` - management commit lockout guard
  → Constraint: a change that the guard says locks out the session needs a confirmed commit. The guard knows before the apply that the new login would fail, so a monitored commit does not satisfy it: applying the change would only cause a rollback.
- [ ] `docs/architecture/config/transaction-protocol.md` - risk warnings
  → Constraint: a plain remote commit with a `risk` warning is refused. `Force` on the commit origin passes this gate alone and never the lockout guard, which is the admission a monitored commit needs.
- [ ] `docs/architecture/ssh/README.md` - session and subsystem ownership
  → Constraint: the SSH connection object is reachable from a session's context, as the AI relay already does (`newReverseAIChannelDialer`).

### RFC Summaries
None to add. `golang.org/x/crypto/ssh` implements RFC 4254, not Ze. The two rules of its Section 4 that this design relies on are facts on `docs/architecture/ssh/README.md`, read from `standards/rfc/full/rfc4254.txt`.
  → Constraint: a receiver answers an unknown global request with a failure, and answers in the order of the requests.
  → Constraint: a request name follows the SSH naming convention, so the names are `ze-heartbeat@ze-software.com` and `ze-client@ze-software.com`, in the form of the AI relay's channel.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/config/confirm/confirm.go` - one window for each daemon, one worker that runs commits, reverts and retries in order. Removing the record is the only point where a window ends.
- [ ] `internal/component/config/confirm/store.go` - the stored record holds the user, the deadline and the earlier configuration.
- [ ] `cmd/ze/hub/confirm_window.go` - starts the window, reverts through the normal reload, and reverts a left-over record before the configuration is read at start.
- [ ] `internal/component/cli/commit_window.go` - `WindowCommit.Run`, the one path that the terminal and web editors share.
- [ ] `internal/component/cli/contract/commit.go` - the commit grammar, its bounds (1 to 3600 seconds) and every shared message.
- [ ] `internal/component/cli/sshclient/answer.go` - `dialDaemonContext`, the one dial of `ze cli`, `ze config edit` and `ze ssh`. It hands the connection's global requests to the library, which answers every one with a failure.
- [ ] `vendor/golang.org/x/crypto/ssh/mux.go` - a global request that wants a reply blocks until the reply arrives or the connection closes, and only one can be outstanding.
- [ ] `internal/component/cli/model_keys.go` - `decideExit` and `askQuestion`, which hold an exit until the operator answers.
- [ ] `internal/component/cli/model_render.go` - `messageLines`, the two lines above the prompt. The first holds a question, an error or a status, in that order, and "Confirm within" is such a status. The second holds hints, and the idle banner when there is none.
- [ ] `internal/component/config/transaction/verify_risk.go` - `shouldGateRiskWarnings`.
- [ ] `internal/core/sourceaccess/commit_guard.go` - `CheckCommitLockout`, which reads `Confirmed` and ignores `Force`.

**Behavior to preserve:**
- The grammar, messages, timing and refusals of `commit now`, `commit confirmed`, `commit accept`, `commit abort` and `commit verify`, apart from the two defects that Task describes.
- The stored record's format, and the revert at start.
- One open window for each daemon, owned by a user and not by a session.
- The SSH idle timeout of a session with no monitored commit.
- A plain OpenSSH client can still log in and use `commit confirmed`.

**Behavior to change:**
- The commit grammar gains `monitored <seconds> [force]`.
- The window gains a monitored mode, which ends by keeping the change.
- The Ze client announces itself once at login, and answers one named global request with a success. Today it announces nothing and fails every request.
- `system` gains an `ssh` block that holds `heartbeat`. The other SSH settings stay in `environment ssh` until the work that retires `environment` moves them here.
- A plain remote commit gets a risk warning, and is refused, for a change to the static, OSPF, IS-IS or BGP route of its session, and for a change that could affect that route when its owner or the route itself is unknown (AC-32, AC-33). Before commit 2519e62cd6, which holds this part of the work, it got none for a route that Ze selected.
- `show route lookup` keeps its fields and changes three values. On Linux `prefix`, `protocol` and `metric` are those of the route that matches. Before the same commit `prefix` was the address asked about, and the protocol of an IPv4 route was `unspec`. On VPP a route that Ze selected has the protocol `ze-fib`, as on Linux.
- After a Ze defect in a reload, the next commit and the next try of a revert can stage their configuration. Before, both were refused with "candidate config already staged" until a restart. Task names the commits that this does not cover.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Confirmed-commit window | `internal/component/config/confirm/confirm.go` `Window` | Applies, records, counts down, reverts, retries | Extends: a monitored mode of the same window. A second window could revert over the first |
| Crash recovery | `internal/component/config/confirm/store.go` `StoreRecorder`, `cmd/ze/hub/confirm_window.go` `recoverConfirmWindow` | Reverts a left-over record before the start reads the configuration | Extends with no change: a monitored window writes the same record, and a restart always reverts it |
| Shared commit path | `internal/component/cli/commit_window.go` `WindowCommit.Run` | One path for the terminal and web editors | Extends with the new action, and refuses it where no heartbeat exists |
| Commit grammar | `internal/component/cli/contract/commit.go` `commitSubcommands` | One table for parsing, help and completion | Extends with one row |
| Connection-level SSH traffic | `internal/component/ssh/ai_forward.go` `newReverseAIChannelDialer` | The daemon opens a channel to the Ze client on the session's connection | Extends the approach: the daemon sends a named global request on the same connection |
| `ping` of the `ze-cli` protocol | `internal/component/cli/protocol/server.go` `handlePing` | Answers a client probe, in turn with other requests | Does not apply: it waits behind a running command, and `ze ssh` does not speak this protocol |
| Window status stream | `cmd/ze/hub/cli_subsystem_streams.go` `confirmWindowView` | Pushes the daemon's status line, the countdown, and how the window ended | Extends: one field says that the window is monitored, because the owner's client writes its own countdown line |
| Lockout guard | `internal/core/sourceaccess/commit_guard.go` `CheckCommitLockout` | Refuses a commit that would refuse its own session, unless it is confirmed | Applies unchanged to a monitored commit |
| Risk gate | `internal/component/config/transaction/verify_risk.go` `shouldGateRiskWarnings` | Refuses a plain remote commit that can cut the session's path | Extends its use: a monitored commit passes through the existing `Force` of the commit origin |
| Exit question | `internal/component/cli/model_keys.go` `decideExit`, `askQuestion` | Asks before leaving with pending changes | Extends with one question of three answers |
| SSH idle timeout | `internal/component/ssh/idle_timeout.go` `resolveIdleTimeout`, and `updateDeadline` in `vendor/charm.land/ssh/conn.go` | Closes a connection when this long passes after the start of its last read or write | Applies unchanged. Each heartbeat renews it. During an outage nothing does, so the loss time must be shorter than the timeout (AC-25) |
| Settings from a configuration path | `internal/component/config/config_path_override.go` `LookupCLIConfigFlag`, `ApplyConfigPathOverrides` | Derives an option and a variable from each path, and answers a finding for a value it refuses | Extends its use: the client applies it to the operator's settings, and shows the finding |
| The client's own `ze.conf` | `internal/component/resolve/cli/offline_dns.go` `readLocalConfigBytes` | Finds and reads the local configuration for the client's DNS servers, and says nothing when it cannot | Extends: the search becomes shared, and answers why it found nothing. The DNS behavior stays |
| Revert of a commit | `internal/component/config/confirm/store.go` `StagedReloadRevert`, and `internal/component/cli/model_commands_commit.go` `runCommitSession` for the candidate of the commit itself | Each stages a candidate and reloads, and removes the candidate when the reload answers an error | Extends: each also removes it when a Ze defect stops the reload |
| Panic boundary of the window's worker | `internal/component/config/confirm/panic_guard.go` `Window.write`, and `confirm.go` `applyArmed` | A defect ends one write, and the window of a confirmed commit still opens, with its deadline | Extends: a monitored commit has a boundary of its own, which reverts it at once, and each heartbeat has one. `commit confirmed` keeps its deadline |
| Route of a commit's session | `internal/component/iface/verify_risk.go` `ResolveSessionRoute` | Before 2519e62cd6: looked up the route to the operator's address in the default instance, and named as its protocol the one that the data plane gives | Extends (AC-32): it takes the network instance that accepted the session, and reads the owner from the Loc-RIB |
| What a plugin learns about the commit | `pkg/plugin/rpc/types.go` `VerifyOrigin`, `SessionRoute` | Hands the session's addresses and route to each verify handler | Extends with no new field (AC-33): an absent owner means unknown, and `SessionRouteFor` in `pkg/plugin/rpc/session_route.go` is the one rule that says which route a check judges |
| Risk checks of four protocols | `internal/plugins/static/verify_risk.go` `checkStaticRiskWarnings`, `internal/plugins/ospf/verify_risk.go` `ospfSessionRiskWarnings`, `internal/plugins/isis/verify_risk.go` `isisSessionRiskWarnings`, `internal/component/bgp/plugin/verify_risk.go` `checkBGPInstanceRiskWarnings` | Before 2519e62cd6: each warned about a change to the session's route only when the data plane gave its own name as the protocol, which it never does for a route that Ze selected | Extends (AC-32, AC-33): each uses the shared rule and judges the session's network instance. OSPF and IS-IS judge each interface, and BGP each peer, when the route is unknown |
| Route lookup of the data plane | `RouteLookup` in `internal/plugins/iface/netlink/route_linux.go` and in `internal/plugins/iface/vpp/fib.go` | Before 2519e62cd6: answered the next hop and the interface of an address, for `show route lookup` and for the session's route. On Linux its prefix, protocol and metric were those of the kernel's answer for that one address, and not of the route that matches | Extends: they are those of the route that matches, and VPP marks a route that Ze selected as Linux does |
| Loc-RIB read | `locrib.DefaultTables`, read by `internal/component/iface/verify_risk.go` `selectedRouteOwner` | The tables hold the selected path of each prefix with its source protocol. Before 2519e62cd6 the risk checks did not read them | Extends their use: a read in the daemon. Nothing is written |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/ssh/README.md` | Facts | the heartbeat | "An SSH receiver that does not know a global request answers it with a failure, and it answers global requests in the order they came." | agrees | An older daemon answers a failure to the client's announcement, and the client goes on. The daemon sends one heartbeat at a time |
| `docs/architecture/ssh/README.md` | Facts | the heartbeat | "The name of an SSH global request follows the DNS extensibility naming convention of the SSH architecture document." | agrees | `ze-heartbeat@ze-software.com` has the form of Ze's existing `ze-ai-forward@ze-software.com` channel |
| `docs/architecture/hub-architecture.md` | Design decisions | derivation | "A Ze that runs as root on its own store" | agrees | The user that Ze runs as is unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derivation | "A management access change" | agrees | The guard still refuses a monitored commit, and its fix names `commit confirmed` |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derivation | "`commit monitored <seconds>` exchanges heartbeats" | agrees | This spec builds what that row decides. `ze config edit <name>` is allowed too, which is the agent's reading: it is the same Ze client as `ze cli`, over the same kind of connection |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derivation | "The interactive CLI and" | agrees | Ctrl+D still acts as `exit`, and the new question guards it as pending changes do. Ctrl+C is unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derivation | "When Ze cannot tell" | agrees | Conflicts keep their question and `force`. A heartbeat never answers them |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derivation | "we should use/store the" | agrees | The SSH schema change regenerates the cache in the normal way |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derivation | "A fresh download generates" | agrees | No generated schema file enters Git |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derivation | "The settings a client" | agrees | The heartbeat settings are in the SSH module, which owns the connection |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derivation | "When the same YANG" | agrees | The `heartbeat` block is defined once |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derivation | "BGP BFD leaves (`strict`," | agrees | No BGP setting changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derivation | "BFD client grammar across" | agrees | No BFD setting changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derivation | "A session editor (SSH," | agrees | Session adoption is unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derivation | "The adoption offer is" | agrees | Session adoption is unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derivation | "Adopting requires the `config set` permission" | agrees | No permission changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derivation | "Only the sessions of" | agrees | Session adoption is unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derivation | "The config editor's session" | agrees | The session verbs are unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derivation | "The allow and deny" | agrees | The source lists still judge connections |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derivation | "WireGuard, whose socket the" | agrees | No WireGuard change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derivation | "is Ze's one named list of addresses and prefixes" | agrees | No address list is added |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derivation | "Refuse the commit: a" | agrees | Validation is unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derivation | "One keyword, `none`, may" | agrees | No address list is added |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derivation | "A deny, drop or" | agrees | Validation is unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derivation | "The row above that" | agrees | Validation is unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derivation | "Every named definition a" | agrees | No named definition is added |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derivation | "An address group names" | agrees | No group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derivation | "A list may name" | agrees | No group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derivation | "Keep `address-group` with `cidr`," | agrees | No group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derivation | "A nonempty group with" | agrees | No group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derivation | "The longest matching prefix" | agrees | Source list matching is unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derivation | "Equal-length matches on both" | agrees | Source list matching is unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derivation | "Protect the entire `policy`" | agrees | No start-time pruning change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derivation | "Investigate chained set lookups" | agrees | No IPsec or firewall change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derivation | "An address group has" | agrees | No group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derivation | "An address group `url`" | agrees | No group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derivation | "Use the group-level `invert yes` modifier" | agrees | No group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derivation | "`invert yes` applies to" | agrees | No group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derivation | "The 2026-12-12 row above" | agrees | No group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derivation | "stay separate from unary `address-group`" | agrees | No group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derivation | "Add `external` as a" | agrees | No group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derivation | "The two 2026-12-18 rows" | agrees | No group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derivation | "Use `tcp-mss` for the" | agrees | Neither word is used here |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derivation | "Every service that contacts" | agrees | The heartbeat opens no connection |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derivation | "The source address of" | agrees | The heartbeat opens no connection |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derivation | "Ze has no built-in" | agrees | No outside server is contacted |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derivation | "An IPsec peer that" | agrees | No IPsec change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derivation | "Completion lists the well-known" | agrees | No server completion change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derivation | "On a service that" | agrees | No outgoing source address is added |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derivation | "The 2026-12-12 `policy` root" | agrees | The start path is unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derivation | "The shared draft of" | agrees | The draft is unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derivation | "Pending changes carry no" | agrees | The draft is unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derivation | "An entry renamed, saved," | agrees | The draft is unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derivation | "When you delete an" | agrees | The draft is unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derivation | "`discard saved all` clears" | agrees | `discard` is unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derivation | "`discard force <path>` confirms" | agrees | `discard` is unchanged. `force` stays the last word of a commit |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derivation | "Resuming a session that" | agrees | `resume` is unchanged |
| `docs/architecture/web-interface.md` | Design decisions | derivation | "No default: refuse to" | agrees | No looking glass change |
| `docs/architecture/web-interface.md` | Design decisions | derivation | "Login form + session" | agrees | No login change |
| `docs/architecture/web-interface.md` | Design decisions | derivation | "Gate the JSON API" | agrees | No API change |
| `docs/architecture/web-interface.md` | Design decisions | derivation | "Enforce each authenticated user's" | agrees | No authorization change |
| `docs/architecture/web-interface.md` | Design decisions | derivation | "A browser that presents" | agrees | No login change |
| `docs/architecture/web-interface.md` | Design decisions | derivation | "The shared-secret authentication mode," | agrees | No authentication mode changes |
| `docs/architecture/web-interface.md` | Design decisions | derivation | "The looking glass is" | agrees | No looking glass change |
| `docs/architecture/web-interface.md` | Design decisions | derivation | "The RFC 8522 API" | agrees | No looking glass change |
| `docs/architecture/web-interface.md` | Design decisions | derivation | "The daemon's own web" | agrees | Discard audit is unchanged |
| `docs/architecture/web-interface.md` | Design decisions | derivation | "`discard session <id>` writes" | agrees | Discard audit is unchanged |
| `docs/architecture/hub-architecture.md` | Design decisions | derivation | "Start interfaces first, then" | agrees | The start order is unchanged |
| `docs/architecture/hub-architecture.md` | Design decisions | derivation | "Start eligible routing protocols" | agrees | The start order is unchanged |
| `docs/architecture/hub-architecture.md` | Design decisions | derivation | "Start configured SSH without" | agrees | The start order is unchanged |
| `docs/architecture/hub-architecture.md` | Design decisions | derivation | "Stagger eligible routing protocol" | agrees | The stagger is unchanged, and no loss is counted before the apply returns |
| `docs/architecture/hub-architecture.md` | Design decisions | derivation | "The three ordering decisions" | agrees | The commit and the revert use the normal apply order |
| `docs/architecture/hub-architecture.md` | Design decisions | derivation | "Order BGP in the" | agrees | The apply order is unchanged |
| `docs/architecture/core-design.md` | Design decisions | derivation | "A commit fails when" | agrees | Commit validation is unchanged |
| `docs/architecture/core-design.md` | Design decisions | derivation | "A configuration that holds" | agrees | Commit validation is unchanged |
| `docs/architecture/core-design.md` | Design decisions | derivation | "The VPP firewall verifier," | agrees | No firewall change |
| `docs/architecture/core-design.md` | Design decisions | derivation | "Every data-plane selector names" | agrees | No data-plane selector is added |
| `docs/architecture/core-design.md` | Design decisions | derivation | "BGP egress next-hop rewriting" | agrees | No BGP change |
| `docs/architecture/core-design.md` | Design decisions | derivation | "Egress export chains configure" | agrees | No BGP change |
| `docs/architecture/core-design.md` | Design decisions | derivation | "Built-in `next-hop:auto`, `next-hop:self`, and" | agrees | No BGP change |
| `docs/architecture/core-design.md` | Design decisions | derivation | "Within an export chain," | agrees | No BGP change |
| `docs/architecture/core-design.md` | Design decisions | derivation | "Explicit next-hop addresses in" | agrees | No BGP change |
| `docs/architecture/core-design.md` | Design decisions | derivation | "Auto-appended trailing `next-hop:auto` applies" | agrees | No BGP change |
| `docs/architecture/core-design.md` | Design decisions | derivation | "Every automatic filter-chain member" | agrees | No BGP change |
| `docs/architecture/core-design.md` | Design decisions | derivation | "Ze always starts. The" | agrees | A start with a left-over record reverts and goes on, as today |
| `docs/architecture/core-design.md` | Design decisions | derivation | "The rule of 2026-11-23" | agrees | The start path is unchanged |
| `docs/architecture/core-design.md` | Design decisions | derivation | "The two rows of" | agrees | The start path is unchanged |
| `docs/architecture/core-design.md` | Design decisions | derivation | "Each plugin registers its" | agrees | No plugin is added |
| `docs/architecture/core-design.md` | Design decisions | derivation | "When a plugin whose" | agrees | The start path is unchanged |
| `docs/architecture/core-design.md` | Design decisions | derivation | "Keep existing plugin failure" | agrees | Plugin failure handling is unchanged |
| `docs/architecture/core-design.md` | Design decisions | derivation | "The reactor's subscriber of" | agrees | No BGP change |
| `docs/architecture/core-design.md` | Design decisions | derivation | "The two reactor commands" | agrees | No BGP change |
| `docs/architecture/core-design.md` | Design decisions | derivation | "An incomplete BGP peer" | agrees | No BGP change |
| `docs/architecture/core-design.md` | Design decisions | derivation | "An accepted configuration commit" | agrees | A monitored commit is a normal accepted reload |
| `docs/architecture/core-design.md` | Design decisions | derivation | "A firewall term's `source-address`" | agrees | No firewall change |
| `docs/architecture/core-design.md` | Design decisions | derivation | "Table-0 MPLS ingress pushes" | agrees | No MPLS change |
| `docs/architecture/core-design.md` | Design decisions | derivation | "Ze provides the built-in" | agrees | No authorization change |
| `docs/architecture/core-design.md` | Design decisions | derivation | "A BGP prefix-list entry" | agrees | No BGP change |
| `docs/architecture/core-design.md` | Design decisions | derivation | "Ze accepts by default" | agrees | No BGP change |
| `docs/architecture/core-design.md` | Design decisions | derivation | "Ze never starts with" | agrees | The start path is unchanged |
| `docs/architecture/core-design.md` | Design decisions | derivation | "The two 2026-11-26 and" | agrees | The rescue gate refuses a monitored commit as it refuses a confirmed one |
| `docs/architecture/core-design.md` | Design decisions | derivation | "By default a long-lived" | agrees | No BGP change |
| `docs/architecture/core-design.md` | Design decisions | derivation | "Traffic that the configuration sends through a tunnel" | agrees | The commit and the rollback are normal reloads, which carry this rule. The heartbeat adds no route and no exception to it |
| `docs/architecture/storage-backends.md` | Design decisions | derivation | "Configuration restore uses the" | agrees | Restore is unchanged, and refused while the window is open |
| `docs/architecture/storage-backends.md` | Design decisions | derivation | "During a live configuration" | agrees | Restore is unchanged |
| `docs/architecture/storage-backends.md` | Design decisions | derivation | "Keep the BGP graceful-restart" | agrees | No marker change |
| `docs/architecture/resolve.md` | Design decisions | derivation | "Ze itself never reads" | agrees | No name lookup is added |
| `docs/architecture/resolve.md` | Design decisions | derivation | "Ze CLI commands obtain" | agrees | No name lookup is added |
| `docs/architecture/resolve.md` | Design decisions | derivation | "Local CLI DNS configuration" | agrees | No name lookup is added |
| `docs/architecture/config/syntax.md` | Design decisions | derivation | "The short form at" | agrees | The new block prints by the same rule |
| `docs/architecture/config/syntax.md` | Design decisions | derivation | "A list the printer" | agrees | No list is added |
| `docs/architecture/config/syntax.md` | Design decisions | derivation | "A validation hint whose" | agrees | Hints are unchanged |
| `docs/architecture/config/syntax.md` | Design decisions | derivation | "A deactivated list entry" | agrees | No list is added |
| `docs/architecture/config/syntax.md` | Design decisions | derivation | "`ze config edit -f`" | agrees | File mode keeps its refusal, and refuses a monitored commit |
| `docs/architecture/config/syntax.md` | Design decisions | derivation | "`connection md5` of a" | agrees | No BGP change |
| `docs/architecture/config/syntax.md` | Design decisions | derivation | "A BGP configuration where" | agrees | No BGP change |
| `docs/architecture/config/syntax.md` | Design decisions | derivation | "A duplicate watchdog route," | agrees | No BGP change |
| `docs/architecture/appliance/device-config.md` | Design decisions | derivation | "A valid pushed file" | agrees | The monitor watches a commit that an operator typed, never a pushed file |
| `docs/architecture/appliance/device-config.md` | Design decisions | derivation | "Ze runs with a" | agrees | Pushed files are unchanged |
| `docs/architecture/api/commands.md` | Design decisions | derivation | "The pipe wins: a" | agrees | An editor action, with no pipe |
| `docs/architecture/api/commands.md` | Design decisions | derivation | "A pipe operation works on the answer of the command before it." | agrees | No pipe is added |
| `docs/architecture/api/commands.md` | Design decisions | derivation | "When BGP graceful restart" | agrees | No restart change |
| `docs/architecture/api/commands.md` | Design decisions | derivation | "In `\| text` and `\| table` output," | agrees | No table output |
| `docs/architecture/api/commands.md` | Design decisions | derivation | "`show bgp peer` and `show bgp family` are retired" | agrees | Of the `show` commands, only values of `show route lookup` change |
| `docs/architecture/api/commands.md` | Design decisions | derivation | "Interface admin state (`up`/`down`)," | agrees | Interface changes stay in the configuration and its commit |
| `docs/architecture/api/commands.md` | Design decisions | derivation | "The shell commands `ze interface up`" | agrees | No shell command changes |
| `docs/architecture/api/commands.md` | Design decisions | derivation | "Each operational subject owns" | agrees | Of the `show` commands, only values of `show route lookup` change |
| `docs/architecture/api/commands.md` | Design decisions | derivation | "are standard pipe commands across subjects" | agrees | No pipe is added |
| `docs/architecture/api/commands.md` | Design decisions | derivation | "Human rendering (`\| text`" | agrees | No table output |
| `docs/architecture/api/commands.md` | Design decisions | derivation | "Identity-keyed maps no longer" | agrees | The one operational answer that changes is `show route lookup`. It stays one object with the same fields, and no map keyed by an identity is added |
| `docs/architecture/api/commands.md` | Design decisions | derivation | "`peer` vs `address` field" | agrees | No answer with a BGP peer row changes. `show route lookup` has no peer |
| `docs/architecture/api/commands.md` | Design decisions | derivation | "Uniform route payload shape" | agrees | No BGP route row changes. `show route lookup` answers the route of the data plane, with new values in the fields that it has |
| `docs/architecture/api/commands.md` | Design decisions | derivation | "Every command that has" | agrees | No `limit` key is added |
| `docs/architecture/api/commands.md` | Design decisions | derivation | "When the one word" | agrees | No view is added |
| `docs/architecture/api/commands.md` | Design decisions | derivation | "A word left over" | agrees | The commit grammar refuses a leftover word and names the fix |
| `docs/architecture/api/commands.md` | Design decisions | derivation | "Every command declares, for" | agrees | No `limit` key is added |
| `docs/architecture/api/commands.md` | Design decisions | derivation | "On `show bgp` and" | agrees | Of the `show` commands, only values of `show route lookup` change |
| `docs/architecture/api/commands.md` | Design decisions | derivation | "Before the first release" | agrees | No spelling is replaced |
| `docs/architecture/api/commands.md` | Design decisions | derivation | "A command may not" | agrees | No view is added |
| `docs/architecture/api/commands.md` | Design decisions | derivation | "A configured object whose" | agrees | No command path is added |
| `docs/architecture/api/commands.md` | Design decisions | derivation | "The one word typed" | agrees | Of the `show` commands, only values of `show route lookup` change |
| `docs/architecture/api/commands.md` | Design decisions | derivation | "`\| limit` is pre-processing:" | agrees | No pipe is added |
| `docs/architecture/api/commands.md` | Design decisions | derivation | "The BGP peers are" | agrees | Of the `show` commands, only values of `show route lookup` change |
| `docs/architecture/api/commands.md` | Design decisions | derivation | "`show bgp peer` answers" | agrees | Of the `show` commands, only values of `show route lookup` change |
| `docs/architecture/api/commands.md` | Design decisions | derivation | "`show bgp \| summary` answers" | agrees | Of the `show` commands, only values of `show route lookup` change |
| `docs/architecture/api/commands.md` | Design decisions | derivation | "In `\| text` and `\| table`," | agrees | No table output |
| `docs/architecture/api/commands.md` | Design decisions | derivation | "A transition row of" | agrees | Of the `show` commands, only values of `show route lookup` change |
| `docs/architecture/api/commands.md` | Design decisions | derivation | "Every operational JSON key" | agrees | The new stream field is plain kebab-case, and `show route lookup` keeps its keys |
| `docs/architecture/api/commands.md` | Design decisions | derivation | "On `show bgp peer`, the" | agrees | Of the `show` commands, only values of `show route lookup` change |
| `docs/architecture/api/commands.md` | Design decisions | derivation | "Thomas said (voice-transcribed) “we" | agrees | Of the `show` commands, only values of `show route lookup` change |
| `docs/architecture/api/commands.md` | Design decisions | derivation | "selects peers in remote AS 65001" | agrees | Of the `show` commands, only values of `show route lookup` change |
| `docs/architecture/api/commands.md` | Design decisions | derivation | "On `show bgp peer`, `name`" | agrees | Of the `show` commands, only values of `show route lookup` change |
| `docs/architecture/api/commands.md` | Design decisions | derivation | "A named commit holds" | agrees | That is the BGP announcement commit, not the configuration commit |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | derivation | "With no daemon running," | agrees | A monitored commit needs the running daemon |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | derivation | "Every Ze routing plugin" | agrees | The risk checks of static, OSPF, IS-IS and BGP change. Each stays in the one process that serves every network instance, and judges the configuration of the session's instance. No copy of a plugin is started for an instance |
| `docs/architecture/api/architecture.md` | Design decisions | derivation | "When `\| implied` modifies" | agrees | No display of implied lines changes |
| `docs/architecture/api/architecture.md` | Design decisions | derivation | "Everything on the bus" | agrees | No bus participant is added |
| `docs/architecture/api/architecture.md` | Design decisions | derivation | "A `send > to`" | agrees | No bus change |
| `docs/architecture/api/architecture.md` | Design decisions | derivation | "A `receive > from`" | agrees | No bus change |
| `docs/architecture/api/architecture.md` | Design decisions | derivation | "A send and a" | agrees | No bus change |
| `docs/architecture/api/architecture.md` | Design decisions | derivation | "What is written on" | agrees | No bus change |
| `docs/architecture/api/architecture.md` | Design decisions | derivation | "The bus does not" | agrees | No bus change |
| `docs/architecture/api/architecture.md` | Design decisions | derivation | "One display shows every" | agrees | No bus change |
| `docs/architecture/api/architecture.md` | Design decisions | derivation | "Keep allowing plaintext gNMI" | agrees | No gNMI change |
| `docs/architecture/api/architecture.md` | Design decisions | derivation | "REST, gRPC and gNMI" | agrees | No API login change |
| `docs/architecture/api/architecture.md` | Design decisions | derivation | "Route distribution that is" | agrees | No route distribution change |
| `docs/architecture/api/architecture.md` | Design decisions | derivation | "An origin NLRI that" | agrees | No BGP change |
| `docs/architecture/api/architecture.md` | Design decisions | derivation | "The dissemination role graph" | agrees | No bus change |
| `docs/architecture/api/architecture.md` | Design decisions | derivation | "An API config session" | agrees | API commits keep their merge, and are refused while the window is open |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | derivation | "The token-position rule for" | agrees | `monitored` is a keyword before its value |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | derivation | "The BGP Egress Peer" | agrees | No BGP path changes |
| `docs/architecture/address-group-owner.md` | Design decisions | derivation | "Replace `firewall domain-group` with" | agrees | No group change |
| `docs/architecture/address-group-owner.md` | Design decisions | derivation | "Move the bounded change" | agrees | No group change |
| `docs/architecture/config/environment.md` | Design decisions | derivation | "Whenever a setting has" | agrees | The two settings get their variables and options from their names |
| `docs/architecture/config/environment.md` | Design decisions | derivation | "Configuration settings remain in their own configuration blocks" | agrees | The settings are under `system ssh` and take their environment names from that path |
| `docs/architecture/config/transaction-protocol.md` | Design decisions | derivation | "A commit or a reload that fails leaves everything as it was, so everything is checked before anything is changed. Thomas said (typed): "Yes, we should always have things left as they were if the commits fail. So we should check things beforehand to ensure that it's fine. I believe the protocol we have allows us to do multiple passes of checks if required". The rest of this row is the main session's reading, not his words: the rule holds for the kernel, VPP and every plugin, a plugin that the commit starts included; a check has no side effect, so a further pass is added where one pass cannot see everything; and a failure during the apply is undone to the same state" | agrees | Every refusal comes before the apply, and an apply that answers an error is undone by the transaction. When a Ze defect stops the apply part-way, the window reverts at once, to the state before the window, and no command keeps the part that applied (AC-18). That revert is a normal reload, so it does not reach what a defect inside the transaction coordinator leaves behind. Task names this as a defect that stays, and no part of this design relies on it. A rollback after a loss undoes a commit that succeeded |
| `docs/architecture/config/transaction-protocol.md` | Design decisions | derivation | "Plugins apply a configuration change in the order" | agrees | The commit and the rollback are normal reloads, and take the order of the reload. This spec adds no order and no exception |
| `docs/architecture/config/environment.md` | Design decisions | derivation | "`environment { ... }` is legacy" | agrees | Nothing is added to `environment` |
| `docs/architecture/config/environment.md` | Design decisions | derivation | "The precedence order in" | agrees | Command line, then environment, then configuration |
| `docs/architecture/config/environment.md` | Design decisions | derivation | "An environment-only bootstrap variable" | agrees | No bootstrap variable is added |
| `docs/architecture/config/environment.md` | Design decisions | derivation | "Syslog accepts hostnames as" | agrees | No syslog change |
| `docs/architecture/config/environment.md` | Design decisions | derivation | "Logging configuration lives under" | agrees | The log lines use the existing `config.confirm` name |
| `docs/architecture/config/environment.md` | Design decisions | derivation | "supports multiple syslog hosts" | agrees | No syslog change |
| `docs/architecture/cli/command-completion.md` | Design decisions | derivation | "A keyed `\| limit`" | agrees | No `limit` key is added |
| `docs/architecture/api/process-protocol.md` | Design decisions | derivation | "Every engine operation names" | agrees | No engine operation is added |
| `docs/architecture/api/process-protocol.md` | Design decisions | derivation | "Engine-to-plugin event delivery never" | agrees | The end-of-window event is unchanged |
| `docs/architecture/api/process-protocol.md` | Design decisions | derivation | "At boot, a plugin" | agrees | The start path is unchanged |
| `docs/architecture/api/process-protocol.md` | Design decisions | derivation | "Narrow exception to the" | agrees | No grant is added |
| `docs/architecture/fleet-config.md` | Design decisions | derivation | "A reload that changes" | agrees | Certificates follow the normal reload |
| `docs/architecture/fleet-config.md` | Design decisions | derivation | "Thomas chose “Allow first" | agrees | A device configuration is not the running one, so it cannot be monitored |
| `docs/architecture/fleet-interface.md` | Design decisions | derivation | "The proposed alarm defaults" | agrees | No fleet change |
| `docs/architecture/fleet-interface.md` | Design decisions | derivation | "Thomas chose the following" | agrees | No fleet change |
| `docs/architecture/fleet-interface.md` | Design decisions | derivation | "When a critical alarm" | agrees | No fleet change |
| `docs/architecture/fleet-interface.md` | Design decisions | derivation | "For Force complete on" | agrees | No fleet change |
| `docs/architecture/fleet-interface.md` | Design decisions | derivation | "Thomas chose “Add the" | agrees | No fleet change |
| `docs/architecture/fleet-interface.md` | Design decisions | derivation | "Do not build the" | agrees | No fleet change |
| `docs/architecture/ssh/fixit-bcrypt-hash-credential.md` | Design decisions | derivation | "A configuration that no" | agrees | No secret is shown or sent |
| `docs/architecture/aaa-tacacs.md` | Design decisions | derivation | "A RADIUS or TACACS+" | agrees | The heartbeat makes no login. The new login after the apply is an ordinary SSH password login, so it goes to the servers that the first login went to, under the same rules, and nothing there changes |
| `docs/architecture/aaa-tacacs.md` | Design decisions | derivation | "Nothing goes to a" | agrees | The automatic end is no operator command and sends nothing to a server |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derivation | "The looking glass may" | agrees | No TLS change |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derivation | "The web and looking" | agrees | No TLS change |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derivation | "A certificate that cannot" | agrees | No TLS change |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derivation | "In `open` mode the" | agrees | No TLS change |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | derivation | "Proactive dataplane drift sweep" | agrees | No drift change |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | derivation | "`fib-kernel` `AF_MPLS` and `fib-vpp`" | agrees | No drift change |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | derivation | "Dataplane drift checks use" | agrees | No drift change |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | derivation | "Drift is checked periodically," | agrees | No drift change |
| `docs/architecture/mcp/overview.md` | Design decisions | derivation | "MCP gives no access" | agrees | No MCP change |
| `docs/architecture/plugin/component-boundaries.md` | Design decisions | derivation | "the code should only" | agrees | The window receives a function and imports no SSH code |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | derivation | "`ze_exabgp` is a dependent" | agrees | No gate changes |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | derivation | "Every shipped optional feature" | agrees | The heartbeat is in the SSH code, which already compiles out with `ze_ssh` |
| `docs/architecture/appliance/ota-push.md` | Design decisions | derivation | "An appliance that has" | agrees | No update change |
| `docs/architecture/vpp-direct-start.md` | Design decisions | derivation | "Ze starts VPP directly" | agrees | No VPP change |
| `docs/architecture/vpp-direct-start.md` | Design decisions | derivation | "A preloaded wrapper answers" | agrees | No VPP change |
| `docs/architecture/vpp-direct-start.md` | Design decisions | derivation | "A build of Ze" | agrees | No build change |
| `docs/architecture/vpp-direct-start.md` | Design decisions | derivation | "VPP stops when Ze" | agrees | No VPP change |
| `docs/architecture/vpp-direct-start.md` | Design decisions | derivation | "One program is on" | agrees | No program is added |
| `docs/architecture/config/system-update.md` | Design decisions | derivation | "A Ze release is" | agrees | No release name change |
| `docs/architecture/config/system-update.md` | Design decisions | derivation | "R in YY.WW.DR is" | agrees | No release name change |
| `docs/architecture/policyroute/policy-routing.md` | Design decisions | derivation | "Every `policy route` rule" | agrees | No policy route change |
| `docs/architecture/policyroute/policy-routing.md` | Design decisions | derivation | "then remove order" | agrees | No policy route change |
| `docs/architecture/provisioning/image-server.md` | Design decisions | derivation | "An enabled image server" | agrees | No image server change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derivation | "An install of Ze that is not a package lives under /usr/local" | agrees | No install change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derivation | "The launcher runs the latest installed version" | agrees | No install change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derivation | "The systemd unit that ze install systemd writes" | agrees | No unit change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derivation | "Old versions are kept: installing a version removes no other" | agrees | No install change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derivation | "The version commands take the spelling" | agrees | No version command changes |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derivation | "There is no install.sh" | agrees | No install change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derivation | "Ze does not require root to run" | agrees | The user that Ze runs as is unchanged |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derivation | "A first-release version directory holds ze alone: the VPP folder" | agrees | No package change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derivation | "On vendor Linux kernels, the generated ze.service unit" | agrees | No unit change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derivation | "VPP is supported in the first release alongside" | agrees | The owner of the session's route is found on VPP as on the kernel |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | derivation | "run on a disk that already holds a finished Ze install" | agrees | No installer change |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | derivation | "The ext4 format of the persistent partition" | agrees | No disk format change |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | derivation | "installs the A/B layout: a boot partition" | agrees | No installer change |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | derivation | "An installer never reformats the persistent partition" | agrees | No installer change |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | derivation | "The partition table of an appliance disk" | agrees | No disk format change |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | derivation | "is formatted at image build on the build host" | agrees | No image change |
| `docs/architecture/le-tooling.md` | Design decisions | derivation | "Publish development documentation under" | agrees | No page location changes |
| `docs/architecture/le-tooling.md` | Design decisions | derivation | "Use the feature catalogue for discovery" | agrees | The feature page links the guide, which holds the instructions |
| `docs/architecture/le-tooling.md` | Design decisions | derivation | "Validate rendered examples using" | agrees | No example check changes |
| `docs/architecture/le-tooling.md` | Design decisions | derivation | "use the in-process adapter and verified reads" | agrees | No hook change |
| `docs/architecture/le-tooling.md` | Design decisions | derivation | "are separate programs, and `le` contains no tool that loads Ze" | agrees | The test clients reach Ze over SSH, or start the `ze` program |
| `docs/architecture/le-tooling.md` | Design decisions | derivation | "hands the building of an appliance image" | agrees | No image builder change |
| `docs/architecture/le-tooling.md` | Design decisions | derivation | "a page corrected in a commit of its own umbrella" | agrees | This spec has no umbrella |
| `docs/features/interfaces.md` | Design decisions | derivation | "claims every discovered device by default" | agrees | No `ze init` change |
| `docs/features/interfaces.md` | Design decisions | derivation | "takes only an explicit answer" | agrees | No `ze init` change |
| `docs/features/interfaces.md` | Design decisions | derivation | "are declarative through configuration editing" | agrees | Interface changes stay in the configuration and its commit |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | derivation | "Ze excludes BGP route-flap dampening" | agrees | No dampening is added |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | derivation | "runs the first flip immediately" | agrees | No re-advertisement change |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | derivation | "The unit of an interface or neighbor change" | agrees | No re-advertisement change |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | derivation | "link scope is published by the watch fan-out" | agrees | No link scope change |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | derivation | "A commit that removes an address BGP uses is refused" | agrees | That refusal is judged as for `commit now`, and a heartbeat does not pass it |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | derivation | "The loss of its local address does not stop" | agrees | No BGP session change |
| `docs/architecture/iface/logical-name-resolution.md` | Design decisions | derivation | "The factory MAC address identifies a network card" | agrees | No card is identified here |
| `docs/architecture/iface/logical-name-resolution.md` | Design decisions | derivation | "A protocol names an interface that the configuration declares" | agrees | A risk check starts from the configured name, and finds the device of that interface to compare it with the session's route |
| `docs/plugin-development/metrics.md` | Design decisions | derivation | "An object that exists has every metric of its kind" | agrees | No metric is added. The new series of `ze_task_panics_total`, with `task="heartbeat"`, is declared as the `write` one is, so it exists at 0 before the first defect |
| `docs/plugin-development/metrics.md` | Design decisions | derivation | "own has one form" | agrees | No metric is added |
| `docs/plugin-development/metrics.md` | Design decisions | derivation | "The Netdata-compatible metrics keep the names" | agrees | No metric changes |
| `docs/plugin-development/metrics.md` | Design decisions | derivation | "The first row above is narrowed for a feature" | agrees | No metric changes |
| `docs/plugin-development/metrics.md` | Design decisions | derivation | "says which BGP peer a metric is about" | agrees | No metric changes |
| `docs/plugin-development/metrics.md` | Design decisions | derivation | "A label holds only values that Ze" | agrees | One value is added to an existing label, `task="heartbeat"`, and the code of Ze holds it |
| `docs/plugin-development/metrics.md` | Design decisions | derivation | "beside a total, because Prometheus works it out" | agrees | No metric is added |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derivation | "Ze refuses to run VPP unmanaged" | agrees | The life of VPP is unchanged |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derivation | "Ze knows how to manage and restart an external VPP" | agrees | The life of VPP is unchanged |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derivation | "After a failure, when the VPP process is alive, forwarding continued" | agrees | VPP recovery is unchanged |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derivation | "stopped forwarding, Ze reflects it in its own model" | agrees | VPP recovery is unchanged |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derivation | "One timer: the alive test" | agrees | VPP recovery is unchanged |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derivation | "As soon as a loss is declared, Ze makes sure" | agrees | VPP recovery is unchanged |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derivation | "Inside the single timer Ze reconnects" | agrees | VPP recovery is unchanged |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derivation | "Blackholing during the restart is accepted. Routes" | agrees | VPP recovery is unchanged |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derivation | "systemd configuration: Ze cannot be sure" | agrees | No unit change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derivation | "Two limits. The alive test" | agrees | VPP recovery is unchanged |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derivation | "adopts on the presence of data" | agrees | VPP recovery is unchanged |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derivation | "A recovery deadline and a crash-loop limit (N restarts" | agrees | VPP recovery is unchanged |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derivation | "After a withdrawal Ze keeps retrying recovery" | agrees | VPP recovery is unchanged |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derivation | "The VPP loss itself triggers no withdrawal" | agrees | VPP recovery is unchanged |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derivation | "(proven via `/run/ze-vpp/start-record`)" | agrees | VPP identity is unchanged |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derivation | "own VPP build is always shipped with Ze" | agrees | No package change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derivation | "Ze starts only its own VPP" | agrees | The start of VPP is unchanged |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derivation | "Every Ze patch is ported to VPP version 26" | agrees | No VPP patch |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derivation | "test images included, by one path and with no setting that leaves it out. In Thomas's words" | agrees | No image change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derivation | "nFPM stays the tool that assembles the package" | agrees | No package change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derivation | "VPP is post-release. The first release ships" | agrees | Superseded, as the page says above its table. Nothing here relies on it |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derivation | "Ze starts VPP only in a way that it controls" | agrees | The start of VPP is unchanged |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derivation | "Who starts VPP and which VPP runs" | agrees | The start of VPP is unchanged |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derivation | "and the hashes of its files, so one file is deployed" | agrees | No package change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derivation | "own VPP, Ze refuses to run the VPP backend" | agrees | The VPP backend's admission is unchanged |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derivation | "A DEB, an RPM and every other package" | agrees | No package change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derivation | "Ze does not work with a VPP that is not its own" | agrees | VPP identity is unchanged |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derivation | "The time between two tries to start VPP doubles" | agrees | The start of VPP is unchanged |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derivation | "After a withdrawal for repeated crashes" | agrees | VPP recovery is unchanged |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derivation | "Ze detects how to start VPP" | agrees | The start of VPP is unchanged |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derivation | "When a new Ze finds the VPP that an older Ze" | agrees | No upgrade change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derivation | "VPP unless its appliance.json says" | agrees | No image change |
| `docs/architecture/update-building.md` | Design decisions | derivation | "Gate draft-simpson 0x0800 FlowSpec" | agrees | No BGP message changes |
| `docs/architecture/update-building.md` | Design decisions | derivation | "A condition-flip rebuild of a direct row" | agrees | No BGP message changes |
| `docs/architecture/update-building.md` | Design decisions | derivation | "Preserve LLGR_STALE on every further advertisement" | agrees | No BGP message changes |
| `docs/architecture/update-building.md` | Design decisions | derivation | "Toward an IBGP neighbour without LLGR" | agrees | No BGP message changes |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | derivation | "D-1, a VPP API loss with the process alive, is resolved" | agrees | No PPPoE change |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | derivation | "When Ze adopts the VPP, retained owners" | agrees | No PPPoE change |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | derivation | "Adoption happens only inside the single VPP loss timer: a reconnect" | agrees | No PPPoE change |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | derivation | "D-1 (a VPP API loss with the process alive) resolves" | agrees | No PPPoE change |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | derivation | "E-1 (unknown-outcome PPPoE session creation" | agrees | No PPPoE change |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | derivation | "C-1 (configured subscriber rate for PPPoE" | agrees | No PPPoE change |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derivation | "Static policy groups hold values" | agrees | No firewall change |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derivation | "All firewall tables referencing a dynamic policy group" | agrees | No firewall change |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derivation | "Refresh the shared expiry of a learned address" | agrees | No firewall change |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derivation | "The 2026-12-13 cross-table row above is narrowed" | agrees | No firewall change |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derivation | "group entries and remaining timeouts across unrelated firewall reloads" | agrees | The commit and the rollback are normal reloads, which carry this rule |
| `docs/architecture/testing/interop.md` | Design decisions | derivation | "Each Docker interop suite and scenario checks only" | agrees | No Docker interop test |
| `docs/architecture/testing/interop.md` | Design decisions | derivation | "End the historical 4.2 api-flow comparison" | agrees | No ExaBGP test changes |
| `docs/architecture/testing/interop.md` | Design decisions | derivation | "Repair the scoped VPN helper startup race" | agrees | No VPN test changes |
| `docs/architecture/rib/unified-locrib.md` | Design decisions | derivation | "The RIB code the reactor code are based on the same commit" | agrees | The daemon reads its own Loc-RIB, and no forked plugin has to decode anything new |
| `docs/architecture/ospf/ospf-ext-6-ti-lfa.md` | Design decisions | derivation | "When a primary link fails, fib-kernel itself rewrites" | agrees | No backup route changes |
| `docs/architecture/ospf/ospf-ext-6-ti-lfa.md` | Design decisions | derivation | "Fast-reroute metrics are split by layer" | agrees | No metric changes |
| `docs/architecture/behavior/peer-lifecycle.md` | Design decisions | derivation | "we should treat process creating routes like peers" | agrees | No End-of-RIB change |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | derivation | "The RIB owes no order between different prefixes" | agrees | No test here asserts an order of routes |
| `docs/architecture/route-selection.md` | Design decisions | derivation | "The BGP RIB resolves next hops against directly connected" | agrees | No route selection change |
| `docs/guide/graceful-restart.md` | Design decisions | derivation | "Graceful Restart and Long-Lived Graceful Restart use symmetric" | agrees | No graceful restart change |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | derivation | "Record the exact count, latest reason and time" | agrees | No BGP forwarding change |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | derivation | "When next-hop self resolves to an IPv6 address for" | agrees | No BGP message changes |
| `docs/architecture/bgp/filter-irr.md` | Design decisions | derivation | "A peer filtered by IRR does not start" | agrees | No IRR change |
| `docs/architecture/bgp/filter-irr.md` | Design decisions | derivation | "Lists refresh at the configured interval" | agrees | No IRR change |
| `docs/architecture/fleet-alarms.md` | Design decisions | derivation | "For a declared device that has never connected" | agrees | No fleet change |
| `docs/contributing/rfc-conformance-gates.md` | Design decisions | derivation | "A requirement the kernel or a library meets" | agrees | No RFC requirement is claimed. `golang.org/x/crypto/ssh` implements RFC 4254 |
| `docs/contributing/rfc-conformance-gates.md` | Design decisions | derivation | "A commit whose shipped Go code starts to follow" | agrees | No RFC enters the code of Ze |
| `docs/architecture/vpp-host-tuning.md` | Design decisions | derivation | "When Ze does not believe the host has enough" | agrees | No VPP resource check changes |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derivation | "answers a route refresh the way ExaBGP does" | agrees | No ExaBGP change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derivation | "Use the 5.0 format for API 4" | agrees | No ExaBGP change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derivation | "An ExaBGP script is an ordinary bus endpoint" | agrees | No ExaBGP change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derivation | "The routes of a migrated ExaBGP script skip" | agrees | No ExaBGP change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derivation | "ExaBGP wrapper endpoints request" | agrees | No ExaBGP change |
| `docs/architecture/meta/role.md` | Design decisions | derivation | "Follow the RFC, BIRD and FRR for a private-ASN OTC" | agrees | No BGP change |
| `docs/architecture/pool-architecture.md` | Design decisions | derivation | "Each path attribute has a table of its own" | agrees | No BGP storage change |
| `docs/architecture/pool-architecture.md` | Design decisions | derivation | "A released value is not freed at once" | agrees | No BGP storage change |
| `docs/architecture/pool-architecture.md` | Design decisions | derivation | "A node of the AS path tree holds two" | agrees | No BGP storage change |
| `docs/architecture/diagnostics/procfs-diagnostics.md` | Design decisions | derivation | "The kernel log is `show system kernel log`" | agrees | Of the `show` commands, only values of `show route lookup` change |
| `docs/architecture/l2tp/bng-1-radius-attributes.md` | Design decisions | derivation | "RADIUS Access-Accept and CoA select a named" | agrees | No RADIUS change |
| `docs/architecture/container/image-store.md` | Design decisions | derivation | "warns when a container's writable layer" | agrees | No container change |
| `docs/architecture/container/image-store.md` | Design decisions | derivation | "proposes a larger cap first" | agrees | No container change |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | derivation | "runs inside the daemon only, for now" | agrees | No IPsec change |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | derivation | "The traffic of a configured tunnel goes through" | agrees | The commit and the rollback are normal reloads, which carry this rule |
| `docs/research/l2tpv2-ze-integration.md` | Design decisions | derivation | "The rate of a subscriber has one setting" | agrees | No subscriber change |
| `docs/research/l2tpv2-ze-integration.md` | Design decisions | derivation | "Subscriber shaping is configured as named policies" | agrees | No subscriber change |
| `docs/contributing/running-commands.md` | Design decisions | derivation | "Every Go command le starts, a test run included" | agrees | No temporary directory changes |
| `docs/contributing/running-commands.md` | Design decisions | derivation | "The age floor below which the store trim" | agrees | No build cache change |
| `docs/contributing/running-commands.md` | Design decisions | derivation | "The Go build cache budget" | agrees | No build cache change |
| `docs/architecture/appliance/self-update.md` | Design decisions | derivation | "The automatic update is for Linux only" | agrees | No update change |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- The operator types `commit monitored 60` in a configuration session of `ze cli`, `ze config edit <name>` on the running configuration, or `ze ssh`.

### Transformation Path
1. `contract.ParseCommit` answers the action, the seconds and `force`.
2. The session's daemon-side editor checks that it can be monitored: the configuration is the running one, and the peer is not this router. The peer is this router when its address is a loopback address, or an address of an interface in the network instance that accepted the session.
3. At login, before it opens its session, `ze cli`, `ze config edit` or `ze ssh` announces itself once on the connection: that it answers heartbeats, and the operator's interval and loss limit when they are set. The daemon keeps this with the connection. A session with no announcement is refused here. Nothing is sent or awaited before the apply, because the command that arrived has shown that the connection works. The daemon takes the pair with the longer loss time, the router's or the operator's, and refuses the commit when the seconds are not longer than the loss time that results, or when that loss time is not shorter than the SSH idle timeout of this connection, which was fixed when the SSH server started. A refusal applies nothing.
4. The window saves its record, applies the commit and arms the monitored mode, all on its worker, as for a confirmed commit.
5. One monitor for the window sends a heartbeat each interval on the open session. It reports an answer, a loss or a closed connection to the window. The first one goes out as soon as the apply returns. It and those after it carry the number of that apply, which is new for each one.
6. When the client sees a new number, it opens a new SSH connection with the login it already holds. It dials the address that its open session reached, so a name is not looked up again, and checks the host key under the name that the operator typed, because the trust file holds the key under that name. Once that login has worked it closes the connection. Its next heartbeat answer, on the open session, says that the login for that number worked.
7. The window keeps the configuration, or reverts it through the reload that a confirmed commit uses.
8. Each editor shows the state and the outcome through the status it already polls or receives.

### Heartbeat rules

| Subject | Rule |
|---------|------|
| Direction | The daemon sends, and the client answers on the same SSH connection. The answer proves that both directions carry data. The daemon alone decides, so a cut-off client never has to act |
| Separate from commands | The client answers from its connection handler, never from the screen or a command. A long command or an open question does not delay an answer |
| Router setting | `system ssh heartbeat { interval; loss-limit; }` in the router's configuration, for a router behind a line that is known to be bad. 1 second and 3 by default |
| Operator setting | The same two settings on the operator's machine, for an operator who works from a bad connection: `ze --system-ssh-heartbeat-interval 2 --system-ssh-heartbeat-loss-limit 10 cli`, then `ze.system.ssh.heartbeat.interval` and `ze.system.ssh.heartbeat.loss-limit` in the environment, then `system ssh heartbeat` in the operator's own `ze.conf`. This is the order and the file that the client already uses for its DNS servers. All three serve `ze ssh` too. A `ze.conf` that is absent sets nothing. A `ze.conf` that cannot be read or parsed, or a value there or in the environment that Ze refuses, sets nothing either, and the session opens with a warning that names the file or the variable and says that Ze does not use it. AC-24 names the one failure that gives no warning. In place of a refused variable, a valid value in `ze.conf` is used, and the warning says so. The warning does not say which pair will apply, because the client does not know the router's values. The answer to the command names the values in force. The session still opens, because a broken local file must not keep an operator out of a router. An option with a bad value is refused before the connection, as every such option is. The client sends the values when it announces itself at login. A client with neither sends none, and the router's values apply |
| The value that applies | One side's pair, whole and never mixed: the pair whose interval times loss limit is longer. The loss time that Ze counts is then never shorter than either side asked for. A value that the operator did not set counts as its default, 1 or 3, in their pair. An operator who set neither has no pair, and the router's applies. When both times are equal the router's pair applies. A connection that closes ends it early, and a loss time that the SSH idle timeout would cut is refused when the command is typed. A router at 1 and 10, which is 10 seconds, with an operator at 5 and 3, which is 15 seconds, gives 5 and 3. Neither side can shorten the time that the other asked for, because a wrong rollback is the cost |
| Interval | The time between two heartbeats |
| Loss | An interval that ends with the heartbeat still unanswered is one loss. As many losses in a row as the loss limit mean that connectivity is lost |
| One outstanding | SSH runs over TCP, so a lost packet is sent again and the answer arrives late. The daemon waits for the outstanding answer and sends no second heartbeat. A late answer sets the count back to zero |
| New login | It uses the same interval and loss limit, with its own count. The count starts at the first answered heartbeat that carried the number of this apply, because the client starts its login then. From there a heartbeat goes out at the end of each interval, and its answer says whether the new login worked. An answer that says "not yet" is one login loss, and as many as the loss limit revert the change. A yes proves the login and ends this count |
| One verdict for each heartbeat | A heartbeat with no answer is a heartbeat loss and leaves the login count as it is. An answer that says "not yet" is a login loss and sets the heartbeat count back to zero. So one heartbeat never counts twice, and the two limits are never reached together. With the defaults and the first answer at 0 seconds, the heartbeats of 1, 2 and 3 seconds carry the verdicts: a login that works at 2.5 seconds is reported at 3 and keeps the change, and a third "not yet" at 3 reverts it. With a loss limit of 1 the heartbeat of 1 second decides |
| Login attempts | An attempt that is still running goes on, and one that could not connect is tried again when the next heartbeat arrives. The client has no timer of its own for this, so it stops trying when the heartbeats stop. The router refuses every login from an address after 10 refused ones in a minute, so the client stops after 3 refused logins for one apply, and the loss limit then decides as usual. An attempt that still runs is stopped when no heartbeat has come for one loss time. The client starts only when a heartbeat carries a new number. It then stops an earlier attempt and forgets its result, so a forced commit inside the window needs a new login of its own. The daemon takes an answer that names an earlier number as a sign that the connection works, and never as a word about the new login. Once the period is over, such an answer counts as "not yet", so a client that never names this apply cannot hold the window open. The client asks the operator nothing: it uses the password that it holds, accepts only the host key it already trusts, and opens no session, so it takes none of `max-sessions` |
| After the new login | The client closes that connection, and its end is no loss. The heartbeats go on over the open session until the end of the period |
| Transient failure | An outage that heals before the limit leaves the window open and unchanged. TCP waits longer before each new try, so an outage of half the loss time can already reach the limit |
| Start | Monitoring starts when the apply returns. The time of the apply is not taken from the period and counts no loss |
| End of the period | The daemon sends one last heartbeat. Its answer keeps the configuration. Without an answer the losses count as before, so the verdict can come up to one loss time after the period. A period that ends while the new login is still undecided waits for that verdict first |
| Closed connection | No heartbeat can be answered again, so the window reverts at once |
| A failure as the answer | The client has announced that it answers heartbeats, so a failure is no answer and counts as a loss |
| Values in force | The interval and the limit are agreed when the command is typed and stay fixed for that window. The answer to the command and the log line name them. The commit under test cannot change how it is judged |
| Decision is final | After a loss is declared the revert runs to its end. A heartbeat answered later never keeps the configuration |

### Window states

| From | Event | To |
|------|-------|----|
| no window | the checks pass, the commit applies | monitored |
| monitored | the new login works | monitored: the login is proven for this window, and its losses stop counting |
| monitored | as many answers as the loss limit say that the new login has not worked | reverting |
| monitored | the new login worked, and the last heartbeat is answered | kept, record removed |
| monitored | the same, and the record cannot be removed | keeping: heartbeats stop, and the removal is tried again. Connectivity was proven, so a later loss changes nothing |
| keeping | the record is removed | kept |
| keeping | every try fails | the owner's `commit accept` or `commit abort` |
| keeping | owner's `commit monitored <seconds> force` or `commit confirmed <seconds> force` | monitored or confirmed, as AC-14 says: the tries to remove the record stop, and the first rollback is kept, because it is the one the record still holds. If the store refuses the new record, or the new change fails to apply, the window stays in keeping and the tries go on |
| monitored | loss limit reached, or connection closed | reverting |
| monitored | owner's `commit accept` | kept |
| monitored | owner's `commit abort` | reverting |
| monitored | owner's `commit confirmed <seconds> force` | confirmed, first rollback kept |
| confirmed | owner's `commit monitored <seconds> force` | monitored, first rollback kept |
| no window, monitored or confirmed | a Ze defect stops the apply of a monitored commit | reverting, to the first rollback. A part-applied change is never kept |
| reverting | the revert succeeds | no window, earlier configuration runs |
| reverting | the revert fails | the existing retries, then the owner's `commit abort` or `commit accept` |
| reverting, after a Ze defect stopped the apply | the revert fails | the existing retries, then the owner's `commit abort` alone |
| any open window | the daemon stops or crashes | the next start reverts it |

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Daemon ↔ Ze client | SSH global request on the open connection, with a reply. The new connection is a plain login that carries no message | No |
| Session ↔ window | The session hands the window a function that sends one heartbeat and waits. The window package imports no SSH code | No |
| Window ↔ plugins | The existing reload, and the existing end-of-window event | No |

### Changed-Wire Census

**Search evidence:** Scope `internal`, `cmd`, `pkg`, `test`, `scripts`, `tools`, in Go, Python and shell. Terms for the heartbeat: `SendRequest(`, `keepalive@openssh`, `NewClientConn`, `ContextKeyConn`, `handleGlobalRequests`, `ze-ai-forward@ze-software.com`. Terms for the status stream: `StreamKindConfirm`, `confirmStreamPayload`, `remoteConfirmStreamPayload`, `revert-failed`, `confirm-pending`, `confirm-deadline-unix`, `confirm-remaining`. SSH clients were found with `ssh.NewClientConn(` and `ssh.Dial(`. Positive control: the AI relay, whose writer is `internal/component/ssh/ai_forward.go` and whose reader is `internal/component/cli/sshclient/ai_relay.go`. No daemon code sends an SSH global request today, and no client code handles one. The stored window record and the plugin `VerifyOrigin` message keep their fields.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| SSH global request `ze-heartbeat@ze-software.com` | writer | `internal/component/ssh`, a new sender over the connection that `ai_forward.go` `newReverseAIChannelDialer` already reads from the session context | No sender exists | New. It wants a reply. Its content is the interval and the loss limit in force, for the client's display, and the number of the apply. The daemon reads from each answer that number and whether the new login worked |
| SSH global request `ze-client@ze-software.com` | writer | `internal/component/cli/sshclient`, sent once after the login by the two ways to open an operator's terminal: `OpenCLISubsystem` and `RunInteractiveWithAI` | No sender exists | New. It wants a reply, so that the daemon has it before the session opens, which costs one round trip at login. Its content is the operator's interval and loss limit when they are set. One-shot commands do not send it |
| SSH global request `ze-client@ze-software.com` | reader | `internal/component/ssh`, a handler in the `RequestHandlers` of the SSH server (`vendor/charm.land/ssh/server.go` `handleRequests`) | The server registers no handler, so it answers a failure | New: it keeps the announcement with the connection and answers a success. An older daemon answers a failure, and the client goes on |
| SSH global request `ze-heartbeat@ze-software.com` | reader | `internal/component/cli/sshclient/answer.go` `dialDaemonContext`, which passes the request channel to `ssh.NewClient` | The library answers a failure to each request | New: a success for this name, with the number that the heartbeat carried and whether the new login for it worked, and the library's failure for every other name |
| SSH global request `ze-heartbeat@ze-software.com` | reader | Outside the repository: OpenSSH, an older Ze client and any other SSH client | An unknown request gets a failure (RFC 4254 Section 4) | Preserve: it never announced itself, so the commit is refused and it never receives a heartbeat |
| SSH global request `ze-heartbeat@ze-software.com` | reader | `internal/appliance/cmd_config_push.go`, which opens its own connection for a file transfer | It never runs an editor command | Preserve |
| SSH global request `ze-heartbeat@ze-software.com` | reader | Development tools with their own connection: `internal/le/test/deployment/composessh.go`, and in `internal/le/test/qemu` `install_config_push_ssh.go`, `install_boot.go`, `install_ota.go`, `install_storage_grow.go`, `container_store.go` | They run commands or copy files, and the library answers a failure | Preserve |
| SSH global request `ze-heartbeat@ze-software.com` | reader | Test clients: `internal/test/containerprobe/shell_client.go`, and in `internal/test/fixture` `dataplane_door_fixtures.go`, `deployment_remote_trust.go`, `login_service_helpers.go`, `misc_fixture_managed_fleet_command_relay.go`, `plugin_shell_extra_3.go`, `register_login_limit_remote.go`, `ssh_exec_line.go`; the `_test.go` clients of `cmd/ze/hub`, `internal/component/ssh` and `internal/component/cli/sshclient`; `internal/plugins/rsvpte/producer_integration_linux_test.go`; and `internal/le/test/qemu/install_config_push_protocol_test.go` | The library answers a failure. One of them can stand for a client with no heartbeat | Preserve |
| Window state in the `ze-cli` `hello` answer | writer | `cmd/ze/hub/cli_subsystem.go` `Hello` | `confirm-pending`, `confirm-remaining-sec` | One new field that says the window is monitored |
| Window state in the `ze-cli` `hello` answer | reader | `internal/component/cli/remote_session.go` `NewRemoteModelSession` | Writes "Confirm within" when the stream has not answered yet | Reads the new field, so that it does not tell the owner to confirm |
| Window state in the `config.enter` answer | writer | `cmd/ze/hub/cli_subsystem_editor.go` `buildEnterResponseLocked` | `confirm-pending`, `confirm-deadline-unix` | Preserve: it only makes the client open the stream |
| Window state in the `config.enter` answer | reader | `internal/component/cli/remote_editor.go` `enterLocked` | Opens the `confirm` stream | Preserve |
| Window state in the `editor` stream | writer | `cmd/ze/hub/cli_subsystem_editor_stream.go` `editorStreamWorker.look` | `confirm-pending` | Preserve: it only makes the client open the stream |
| Window state in the `editor` stream | reader | `internal/component/cli/model_shared_news.go` `remoteEditorWatch` | Opens the `confirm` stream | Preserve |
| `confirm` stream payload of `ze-cli` | writer | `cmd/ze/hub/cli_subsystem_streams.go` `confirmWindowView.snapshotJSON` | Encodes `confirmStreamPayload` | One new field that says the window is monitored |
| `confirm` stream payload of `ze-cli` | reader | `internal/component/cli/remote_views_streams.go` `remoteConfirmTracker.applyPayloadLocked` | Decodes `remoteConfirmStreamPayload`, and writes the owner's countdown itself | Reads the new field, so that it does not tell the owner to confirm |

### Integration Points
- `Window` gains a monitored entry beside `Confirmed` and shares its save, apply, arm and restore steps.
- `WindowCommit.Run` gains the action. Its heartbeat is absent for the web editor, and absent means refused.
- `cmd/ze/hub/session_factory.go` (for `ze ssh`) and `cmd/ze/hub/cli_subsystem_editor.go` (for `ze cli` and `ze config edit`) give the editor the heartbeat of their connection.
- `messageLines` draws the heartbeat state for both clients, where "Confirm within" is drawn today. `modeRule` does not change.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Apply and revert use the window's worker and the normal reload |
| No unintended coupling (components stay isolated) | Yes | The window receives a function. It does not import `ssh`, which compiles out with `ze_ssh` |
| No duplicated functionality (extends existing, does not recreate) | Yes | One window, one record, one commit path |
| Zero-copy preserved where applicable (refs, not copies) | N-A | No packet path |
| Registration over hardcoding, outbound | Yes | The word is one row of the commit grammar table |
| Registration over hardcoding, inbound | Yes | Completion and help read `CommitSubcommands`. The switches over `CommitAction` in the terminal, web and remote editors are typed, and each gains the action |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | The Ze client can answer one named global request and leave the others to the library | `ssh.NewClientConn` returns the request channel before `ssh.NewClient` takes it | The heartbeat needs its own SSH channel, as the AI relay has | `TestClientAnswersHeartbeatOnly` against a real SSH server, passed | confirmed |
| A-2 | No other daemon code waits on a global request of the same connection, so an unanswered heartbeat blocks nobody else | Search in the census | Another sender would stall behind a lost heartbeat | Search repeated in phase 2: `internal/component/ssh/heartbeat.go` is the only daemon code that sends a global request and waits. No test can show this | confirmed |
| A-3 | After the revert, TCP recovers the open session by itself | TCP sends again with growing waits | The operator must log in again. The router is still restored | `commit-monitored-route-loss.ci`, passed in QEMU: the same session shows the rollback and answers a command | confirmed |
| A-5 | The client can log in again with what it holds, with no question to the operator | `dialDaemonContext` logs in with the password in `Credentials`, which stays in memory | The new login would need a prompt | `TestClientLogsInAgain`, and `commit-monitored-kept.ci` in QEMU, both passed | confirmed |
| A-4 | `Force` on the commit origin changes the risk gate alone | `verify_risk.go`, `commit_guard.go`; a search found no plugin that reads it | A monitored commit would override something it must not | A search found `shouldGateRiskWarnings` as its only reader. `commit-monitored-risk.ci` (the risk gate is passed) and `commit-monitored-refused.ci` (the lockout is not) passed in QEMU. `TestMonitoredOriginPassesRiskNotLockout` is the unit test | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | New logins stop working later in the period, after the one that was checked | The heartbeats are answered, and a later login fails | Accepted: the new login is checked once, after the apply, which is when a change takes effect. The guide says so |
| R-10 | A good change is rolled back because the new login cannot work twice or is slow: a one-time password, a change of the operator's own password, or an authentication server or a line that needs more than 3 seconds | "The new login did not work" after a change that was correct | The guide tells users of one-time passwords, and those who change their own password, to use `commit confirmed`, and the others to raise `loss-limit` |
| R-11 | Refused new logins use up the router's limit of 10 refused logins a minute, so the operator and others behind the same address cannot log in until the minute ends | "Too many" refusals after a rollback | The client stops after 3 refused logins for one apply |
| R-2 | With the defaults, a good change that needs more than about 3 seconds to converge is rolled back | "Connectivity lost" after a change that was correct | The operator raises `loss-limit`, on the router for its line or on their own machine for theirs. The guide gives values for spanning tree and for an IGP |
| R-3 | A large command output fills a slow link, and the heartbeat waits behind it | Losses while output scrolls | The guide names it. `loss-limit` covers it |
| R-4 | The daemon is busy or paused and counts losses that the network did not cause | A revert at a moment of high load | The revert restores a configuration that worked. The log line gives the number of losses and the interval |
| R-5 | The revert fails | The existing error line and status | The existing retries, then `commit abort`, `commit accept` or a restart. Never an automatic keep |
| R-6 | The window ends well, but its record cannot be removed from the store | An error from the store | The window stays open and says so. The daemon tries again as it does for a revert. A restart in that state reverts, which is safe |
| R-7 | The answer of the blocked request arrives after the window ended | A heartbeat worker that outlives its window | The worker ends with the answer or with the connection. Its late report names a window that is gone and is ignored |
| R-8 | With the SSH idle timeout turned off, a very long loss time can outlast the time after which the operating system gives up on a TCP connection | The connection closes before the loss limit | The window reverts at once, which is the safe side. The guide says so |
| R-9 | After a crash, an offline write is refused with "a confirmed commit by", because the stored record does not say that the window was monitored | The words do not match what the operator typed | Accepted: the record keeps its format, and the fix that the message names is right for both |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | A router can keep a configuration that cut its operator off, or roll back a good one. `commit confirmed` shares the worker, so its tests guard this work |
| How is it reverted? | A single revert of the commits. No stored format changes |
| Who else touches this path? | `spec-daemon-runtime-one-off-defects-4-hub-runtime` (revert of a confirmed commit), `spec-fleet-5-staged-rollout` (reads the window rules) |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `commit monitored 60` in `ze cli`, and the route to the operator breaks | → | heartbeat sender, `Window` loss, revert | `test/plugin/commit-monitored-route-loss.ci` |
| `commit monitored 6` in `ze cli` with a harmless change | → | new login, last heartbeat, automatic keep | `test/plugin/commit-monitored-kept.ci` |
| `commit monitored 60` in `ze cli`, and a firewall rule drops new SSH connections | → | the client's new login, login losses, revert | `test/plugin/commit-monitored-new-login-blocked.ci` |
| `commit monitored 6` in `ze ssh` | → | the same sender over a server terminal | `test/plugin/commit-monitored-ze-ssh.ci` |
| `commit monitored 60` from an SSH client that is not Ze's, and from the web editor | → | `WindowCommit.Run` refusal | `test/plugin/commit-monitored-refused.ci`, `test/web/commit-monitored-refused.wb` |
| `commit now` in `ze cli` for a change to the session's own route | → | the route owner from the Loc-RIB, the static risk check, the risk gate | `test/plugin/commit-monitored-risk.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | `commit monitored 60` from `ze cli`, the new login works, and each heartbeat is answered | The change applies at once. At the end of the period it becomes permanent with no command, the record is removed, and the session reads "Connectivity held for 60s: the configuration is saved permanently." | The change stays: connectivity was proven to the end |
| AC-2 | The change stops all traffic to the operator, with interval 1 and loss limit 3 | The daemon starts the revert at the third loss in a row, at most 5 seconds after the break, and not at the end of the period. The earlier configuration runs again, and the log names the user, the losses and the interval | What the guide already lists for the revert of a confirmed commit, because the revert is the same one |
| AC-3 | Two losses, then an answer, with loss limit 3 | The window stays open, its end does not move, and the count is zero again. A later single loss does not revert | The change and the window stay: the limit counts losses in a row |
| AC-4 | The last heartbeat of the period gets no answer | The daemon decides after the remaining losses: an answer keeps the change, the limit reverts it | The window can outlast the period by at most one loss time, because silence is not proof of connectivity |
| AC-5 | The peer is OpenSSH, an older Ze client, the web editor or `ze config edit -f`, or the configuration is not the one the daemon runs | The commit is refused before the store or the running configuration changes. The message says that this session has no heartbeat, and names `ze cli` and the commit that works in this session | The candidate stays as typed, so the operator can commit it another way |
| AC-6 | The session reaches the daemon from a loopback address or from an address of this router | Refused before anything applies. The message says that such a session stays up when the router is unreachable, and names `commit confirmed <seconds>` | The candidate stays as typed, for the same reason |
| AC-7 | `<seconds>` is not a whole number from 1 to 3600, or is not longer than interval times loss limit | Refused, naming the accepted range. With the defaults the lowest accepted value is 4 | The candidate stays as typed, for the same reason |
| AC-8 | `system ssh heartbeat { interval 2; loss-limit 10; }` is committed, then a monitored commit runs | The next monitored commit sends a heartbeat each 2 seconds and reverts after 10 losses in a row, with no restart of the daemon. A monitored commit that changes these values is judged by the earlier ones | An open window keeps its values, so a change cannot alter its own test |
| AC-9 | A monitored commit is open | In `ze cli` and in `ze ssh`, the message line above the prompt, where errors and "Confirm within" appear, shows the heartbeat: the seconds left with answered or the losses so far. Losses wear the warning color. When a question, an error or a command's answer holds that line, the state takes the line below it, in place of the idle banner or a validation hint. The line that ends with the mode name does not change. Once `ze cli` has heard one heartbeat of this commit, it counts the losses itself, so it shows them while it is cut off | An error and a command's answer stay on screen, because their fix must stay readable. A completion hint hides the state while it is open. A `ze cli` that is cut off before the first heartbeat of this commit shows nothing new until the connection carries data again, because it does not know yet that the change applied. Then it shows how the commit ended. `ze ssh` keeps its last screen while it is cut off, because the daemon draws it |
| AC-10 | The operator quits the session that started the open monitored commit | The CLI asks. One key runs `commit accept` and quits. One key quits and lets Ze roll back, and the question says that the result will not be seen. Every other key, Escape included, stays. Leaving configuration mode for operational mode asks nothing | A failed `commit accept` keeps the session open and shows the error, so the operator does not leave on a wrong belief |
| AC-11 | The client is killed, its terminal closes, or the connection is reset | The daemon reverts at once to the earlier configuration | What the guide already lists for a revert. The change itself goes, because no heartbeat can be answered again |
| AC-12 | The owner runs `commit accept` or `commit abort`, in any of their sessions | The window ends at once as it does for a confirmed commit, and the heartbeats stop | The change stays after `commit accept`: a person decided |
| AC-13 | Another user commits, or an API, a fleet hub, a restore or a rollback writes, while the window is open | Refused with the existing refusals, which say "monitored commit" for this window | Editing and saving a candidate stays possible, because it changes nothing that runs |
| AC-14 | Inside their own window the owner runs `commit monitored <seconds> force` or `commit confirmed <seconds> force` | The new change applies, the period starts again, the last command decides how the window ends, and a revert goes back to before the first commit. Without `force` the commit is refused as today. If the new change fails to apply, the earlier window goes on in its own mode with a loss count of zero, and a new login that it had already proven stays proven | The first rollback stays, because everything since then is unproven |
| AC-15 | The daemon stops, crashes or restarts while the window is open | The next start reverts to the earlier configuration before it reads the configuration, as for a confirmed commit | A change that was already kept stays, because its record was removed when its window ended |
| AC-16 | The revert after a loss fails | The existing retries, refusals, status and choices of a failed revert apply. Heartbeats answered meanwhile do not keep the change | The change runs until a retry succeeds or the owner decides, because Ze has no other configuration to run |
| AC-17 | The period ends well and the store refuses to remove the record | The window stays open, the status names the store's error, and the daemon tries again with the waits of a failed revert. After the last try the owner can run `commit accept` or `commit abort` | The change runs meanwhile, because connectivity was proven |
| AC-18 | The apply of a monitored commit meets a Ze defect, which stops it before it is complete | Ze reverts the change at once, in the same request, and not at the end of the period. Inside an earlier window it goes back to before the first commit. The answer comes after the revert: it says that Ze rolled the commit back, and its fix is the command that shows the crash record. Another session that saw the window reads the same reason. When the revert fails, the answer and the status line give the error, and Ze tries again as in AC-16. Until a revert works, `commit accept` and each new commit, with `force` too, are refused, and the messages name `commit abort` alone. A daemon that stops before that reverts at its next start | The part that applied runs while every revert fails, because Ze has no other configuration to run. It can also stay after a defect in the transaction coordinator itself, which Task names as not covered. The candidate stays as typed, for the same reason as in AC-5 |
| AC-19 | The change raises a `risk` warning, or the lockout guard says that it excludes the session | With a risk warning the monitored commit goes ahead. With a lockout it is refused, and the fix names `commit confirmed <seconds>` | Validation errors and conflicts are judged as for `commit now`, because a heartbeat proves nothing about them |
| AC-20 | `commit now`, `commit confirmed`, `commit accept`, `commit abort` and `commit verify` run with no monitored commit involved | Each gives the answer, the timing and the stored record it gives today. The existing tests pass unchanged. Two things differ, and Task describes both: the risk warning of AC-32 and AC-33, and the candidate that no longer stays staged after a Ze defect | All of them stay, because the request was to leave them alone. Only the three tests that list the whole commit grammar gain the new word |
| AC-21 | A command that runs longer than the loss time is typed in the monitored session | Its answer arrives, and the window counts no loss | The command and the window both go on: heartbeats do not wait for commands |
| AC-22 | The apply takes longer than the period | The period starts when the apply has returned, and the count of losses starts there too | The full period stays available for the test of the change |
| AC-23 | The router has interval 1 and loss limit 10, and the operator starts `ze cli` or `ze ssh` with interval 5 and loss limit 3 | The window runs with interval 5 and loss limit 3, the operator's pair, because 15 seconds is longer than the router's 10. The answer to the command names both values. With the pairs swapped between the two sides the values are the same | The router's own configuration keeps its values, because the operator's apply to their session alone |
| AC-24 | The operator's value is not from 1 to 60, or their `ze.conf` cannot be read or parsed | A bad option is refused before the connection, naming the range. A bad value in the environment or in `ze.conf`, or a file that cannot be read, opens the session with a warning that names it, gives the cause and a command that works for that failure, and says that Ze does not use it, or that Ze uses the value in `ze.conf` in place of a refused variable. When a folder stands where the file should be, the command moves it away only if the folder itself is called `ze.conf`. For any other folder, which can be the configuration folder of the router, the command names the `ze.conf` inside it instead. One failure gives no warning: the operator named no file or folder, and their account has no right to read the default one. On a router that is the router's own configuration, so they have nothing to repair. A file or a folder that they named always gives the warning when it cannot be read. A value out of range that reaches the daemon refuses the commit, and nothing is applied | The session stays in the last two cases, because an operator must still reach the router, and the candidate stays so that they can commit it another way |
| AC-25 | The loss time that results is not shorter than the SSH idle timeout of the session's own connection, which was fixed when the SSH server started | Refused before anything applies, whatever idle timeout was committed since. The message names both times and both fixes: lower the interval or the loss limit on the side that set it, or raise the idle timeout, which applies after Ze restarts. With the idle timeout turned off there is no such bound | The candidate stays as typed, for the same reason. A loss time below the timeout is accepted, because each heartbeat renews it |
| AC-26 | A client that announced itself never answers a heartbeat, although its connection works | The change applies, and is rolled back at the loss limit as for any loss. The session shows that the heartbeats got no answer | What the guide already lists for a revert. The session stays open, so the operator can use `commit confirmed` |
| AC-27 | The change leaves the open session working and blocks new logins, for example a firewall rule that drops new connections to the SSH port, with interval 1 and loss limit 3 | The daemon starts the revert at the third answer that says that the new login has not worked, 3 seconds after the first answer that followed the apply, although every heartbeat is answered. The open session shows that the new login did not work and that the configuration was rolled back. A new login then works | What the guide already lists for the revert of a confirmed commit |
| AC-28 | The new login works within the loss limit, at the first try or a later one | The daemon accepts it once, the client closes that connection at once, and the window goes on with the heartbeats of the open session until the end of the period. The operator is asked nothing | The open session and the change stay: the closed connection has done its work, so its end is no loss |
| AC-30 | The router answers the new login and refuses it each time, with a loss limit of 20 | The client tries 3 times and then no more. The change is rolled back at the loss limit, and the operator can log in right after the rollback with a login that the restored configuration accepts | The open session stays. Three refused logins count toward the router's limit for that address, because they were refused |
| AC-31 | The first heartbeat after the apply is answered late, by less than the loss limit, and the new login then works within the loss limit | The change is kept: the login count starts at that answer, not at the apply | The window, which can outlast a short period until the login is decided |
| AC-29 | The owner runs a forced monitored commit inside a window whose new login had already worked | The client logs in again after the second apply, and the window needs that login as it needed the first | The first rollback stays, as AC-14 says. The earlier login proves nothing about the second change |
| AC-32 | A remote operator runs `commit now` for a change to the route that carries their session, and static, OSPF, IS-IS or BGP owns that route, or adds a static route that would take the session over from any protocol. The route can be the default one, and the session can be in a network instance | The commit is refused before it applies, with a management-path risk warning that names `commit confirmed <seconds>` and `commit now force`. `commit monitored <seconds>` applies the same change | The candidate stays as typed, for the same reason. For BGP, the change can be to the peer that gave the route, top-level or grouped, to its group, to the bgp level, or to a VPN peer of the default instance when the session's instance imported the route. Any setting of BGP itself counts unless it is known to be harmless, such as a description or a new `update` block. The blocks under `bgp` that a plugin owns do not count. A change to a route that another protocol owns gives no warning from this protocol, except a new static route that covers the address of the session and is at least as specific as its route. Task lists the changes that give no warning |
| AC-33 | The same commit, and nobody can tell which protocol owns the route: the lookup fails, an earlier run of Ze left the route, or it is leaked from another network instance | Each of the four checks judges the change as if the route were its own, so a change that could affect the session gives the warning of AC-32. When the lookup failed, OSPF and IS-IS judge each interface that is enabled and not passive, and BGP each peer and dynamic group, in the session's instance, and each VPN peer of the default instance for a session in another one. Static judges each new route that covers the address of the session. The warning about an interface or a peer says that it may carry the session, and a changed OSPF area gives one warning for all of its interfaces. An interface that keeps its adjacency, or a BGP change that is known to be harmless, gives none | The warning can be needless, because an operator can answer it with `force`, and a missing one cuts them off. A loopback session gets none, because no protocol gives it a route |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Points the route to their own network at a dead next hop with `commit monitored 60` | grammar → apply → route gone → losses → revert → route back → same session and a new login answer | `commit-monitored-route-loss.ci` |
| 2 | Makes a harmless change and waits | grammar → apply → new login works and is closed → heartbeats → last heartbeat → record removed → message | `commit-monitored-kept.ci` |
| 3 | Does the same from `ze ssh` | server terminal → the same heartbeat on its connection | `commit-monitored-ze-ssh.ci` |
| 4 | Quits during the period | exit → question → `commit accept`, or leave and revert | `commit-monitored-quit.ci` |
| 5 | Raises the loss limit for a slow network | `set system ssh heartbeat loss-limit 20` → commit → next monitored commit | `commit-monitored-settings.ci` |
| 6 | Works from a bad connection to a router with the default settings | `ze --system-ssh-heartbeat-loss-limit 20 cli` → announced at login → the operator's pair, which is longer → an outage of 5 seconds does not roll back | `commit-monitored-operator-settings.ci` |
| 7 | Adds a firewall rule that blocks new SSH logins with `commit monitored 60` | grammar → apply → heartbeats answered, new login dropped → revert → a new login works | `commit-monitored-new-login-blocked.ci` |
| 8 | Moves the route to their own network to another working next hop with `commit now`, reads the risk warning, and uses `commit monitored 6` | owner of the route → risk check → refusal → `commit monitored` → heartbeats → kept | `commit-monitored-risk.ci` |
| 9 | Loses the daemon during the period | daemon killed → next start → earlier configuration runs | `commit-monitored-crash.ci` |
| 10 | Runs a long command during the period | command and heartbeats on one connection → no loss | `commit-monitored-long-command.ci` |
| 11 | Accepts or aborts from another session, while another user tries to commit | the owner's command ends the window, the other user is refused | `commit-monitored-other-session.ci` |
| 12 | Types `commit monitored` where it cannot work | refusal → the commit that the message names | `commit-monitored-refused.ci`, `commit-monitored-refused.wb` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestParseCommitMonitored` | AC-7 grammar, `force`, messages and completion row | |
| `TestMonitoredWindowKeepsAtEnd` | AC-1, with a fake heartbeat that always answers | |
| `TestMonitoredWindowRevertsAtLossLimit` | AC-2: the revert comes before the end | |
| `TestMonitoredWindowAnswerResetsLosses` | AC-3 | |
| `TestMonitoredWindowSilentAtEnd` | AC-4, both outcomes | |
| `TestMonitoredWindowConnectionClosed` | AC-11 | |
| `TestMonitoredWindowNesting` | AC-14, both directions and the failed apply | |
| `TestMonitoredWindowRevertFailureIgnoresAnswers` | AC-16 | |
| `TestMonitoredWindowKeepFailureRetries` | AC-17, and AC-14 from the keeping state: the new change applies, the store refuses it, and it fails to apply | |
| `TestMonitoredCommitStoppedByADefectIsUndoneAtOnce` | AC-18: the answer, the first configuration, no record, the reason, and the next commit works | |
| `TestNestedMonitoredCommitStoppedByADefectIsUndoneToTheFirstConfiguration` | AC-18 inside a monitored and inside a confirmed window | |
| `TestMonitoredCommitStoppedByADefectIsNeverKept` | AC-18 while the revert fails: `commit accept`, a plain and a forced commit are refused, and no message offers `commit accept` | |
| `TestMonitoredCommitStoppedByADefectIsRevertedByARetry` | AC-18: a revert that meets a defect too is tried again | |
| `TestMonitoredCommitStoppedByADefectRevertsAtTheNextStart` | AC-18: the daemon stops before a revert worked | |
| `TestMonitoredCommitStoppedInItsReloadIsUndone`, `TestStagedReloadRevertCanFollowADefect` | AC-18 over a real store, and the first defect that Task describes: neither the candidate of the commit nor that of a stopped revert blocks the next revert or commit | |
| `TestMonitoredWindowHeartbeatPanicReverts` | AC-11 for a Ze defect in a heartbeat: the change goes back, and `ze_task_panics_total` counts it with `task="heartbeat"` | |
| `TestMonitoredWindowCountsNothingDuringApply` | AC-22 | |
| `TestMonitoredWindowSilentClient` | AC-26: silence and a failure each revert at the loss limit | |
| `TestClientAnnouncesItself` | AC-5, AC-23: with and without the two values, before the session opens, a one-shot command that sends nothing, and an older daemon that answers a failure | |
| `TestMonitoredWindowNeedsNewLogin` | AC-27 and AC-28: no login reverts at the limit with every heartbeat answered, and a login reported by the last heartbeat that counts does not, with loss limits 1 and 3 | |
| `TestMonitoredWindowCountsEachHeartbeatOnce` | AC-31: a late first answer, answers mixed with losses, and a period that ends before the login is decided | |
| `TestClientStopsAfterRefusedLogins` | AC-30: 3 refused logins and no fourth, and a failed connection still tried again | |
| `TestClientLogsInAgain` | AC-28, A-5: the second connection uses the held login, asks nothing, opens no session, is closed after the success and is stopped when the window ends. The trust file holds the key under a name alone, and a wrong key is refused | |
| `TestForcedCommitNeedsItsOwnLogin` | AC-29: an earlier result is forgotten, on the client and in the window | |
| `TestClientAnswersHeartbeatOnly` | A-1: a success for the heartbeat, a failure for another name, over a real SSH connection | |
| `TestHeartbeatTakesPairWithLongerDetection` | AC-23 and AC-24: router only, each side longer, equal times, one operator value set, and a value out of range | |
| `TestOperatorHeartbeatSettings` | AC-24: option, environment, `ze.conf`, no file, and a file that cannot be read or parsed | |
| `TestUnreadableConfigWarning`, `TestUnusableStoredConfigWarning` in `internal/component/cli/sshclient/heartbeat_warning_test.go` | AC-24: no warning for a default folder that the account may not read, a warning with its cause and a fix that works for each other failure, and a stored `ze.conf` that does not parse | |
| `TestLocalConfigKind` in `internal/component/resolve/cli/local_config_kind_test.go` | AC-24: whether the store or a file refused, whether the operator named the place, and whether the account has no right to read it | |
| `TestSettingsLoginWarningsSayTheCause` in `internal/component/cli/localclient/local_session_warnings_test.go` | AC-24: `ze cli` shows the cause of the warning, and the fix on the next line | |
| `TestLossTimeBelowIdleTimeout` | AC-25: below, equal, above, the timeout turned off, and a running server whose configured timeout changed after the start. The server takes its timeout when it is made, and a reload gives a running one a source access policy and listeners alone, so the test makes those two calls. It does not run a commit: no call hands a timeout to a running server, and the sessions of a hub test come from loopback, which AC-6 refuses first | |
| `TestMonitoredOriginPassesRiskNotLockout` | AC-19, A-4 | |
| `TestMessageLineShowsHeartbeat` | AC-9: answered and losses, beside an error, a command's answer and a question, at full and at narrow width, with the mode line unchanged | |
| `TestWindowOutcomeOverAnEarlierError`, `TestWindowOutcomeOverAnEarlierErrorInLocalClient` in `internal/component/cli/model_window_outcome_test.go` | AC-2 and AC-9 in `ze ssh` and in `ze cli`: how the window ended takes the first message line, and an older or a newer error the second | |
| `TestKeepThatFailedOverAnEarlierError`, `TestKeepThatFailedInLocalClient` in the same file | AC-9 and AC-10: what failed and what to type are on the first line when the store refuses to make the change permanent | |
| `TestOwnAcceptReplacesTheOutcome`, `TestMonitoredCommitReplacesTheCountdown` in the same file | AC-9: the answer of `commit accept` or `commit abort` takes the line from the earlier outcome, and the heartbeat takes it from "Confirm within" | |
| `TestConfirmStreamTellsThatTheKeepFailed`, `TestEditorStreamTellsTheEndOfAWindow` in `cmd/ze/hub/cli_subsystem_window_end_test.go` | AC-9 and AC-2 at the daemon: the two streams carry a keep that failed, and how a window ended | |
| `TestQuitQuestionDuringMonitoredCommit` | AC-10, each key | |
| `TestQuitQuestionInLocalClient` | AC-10 in `ze cli` | |
| `TestMonitoredWindowAcceptAndAbort` | AC-12 | |
| `TestMonitoredWindowRefusesOthers` | AC-13: another user, and a write from outside | |
| `TestDaemonImportNamesTheOpenCommit` | AC-13: the refusal of an import, for a confirmed and for a monitored commit | |
| `TestMonitoredWindowLateAnswerIsNotTheLast` | AC-4: a late answer does not stand for the last heartbeat | |
| `TestMonitoredWindowStopLeavesTheRecord` | AC-15, the window's half | |
| `TestMonitoredSessionFromRouterRefused` | AC-6 | |
| `TestMonitoredPeriodLongerThanLossTime` | AC-7, against the values in force | |
| `TestRouterHeartbeatFollowsReload` | AC-8 | |
| `TestMonitoredCommitReachesTheSSHSession` | The hub gives the editor of a session its heartbeat | |
| `TestWebRefusesMonitoredCommit`, `TestWebCompletionLeavesOutMonitoredCommit` | AC-5 in the web editor | |
| `TestSessionRouteNamesOwningProtocol` in `internal/component/iface/verify_risk_owner_test.go` | AC-32 and AC-33: the owner for a static and an IPv6 route, a default route, a route of an instance, a leaked route, and one that the Loc-RIB does not hold | |
| `TestSessionRouteIsThatOfTheSessionInstance`, `TestSessionRouteOfLoopbackNeedsNoLookup` in the same file | AC-32 in a network instance, and the loopback half of AC-33 | |
| `TestStaticRiskFollowsRouteOwner`, `TestOSPFRiskFollowsRouteOwner`, `TestISISRiskFollowsRouteOwner`, `TestBGPRiskFollowsRouteOwner`, each in the `verify_risk_owner_test.go` of its package | AC-32 and AC-33: a warning for its own route and for an unknown owner, and none for another protocol's | |
| `TestStaticRiskJudgesTheSessionInstance`, `TestOSPFRiskJudgesTheSessionInstance`, `TestISISRiskJudgesTheSessionInstance`, `TestBGPRiskJudgesTheSessionInstance` in the same files | AC-32 in a network instance. The static one covers a failed lookup too | |
| `TestOSPFRiskWithoutEgressJudgesEachInterface`, `TestISISRiskWithoutEgressJudgesEachCircuit`, `TestBGPRiskWithoutRouteJudgesEachPeer` in the same files | AC-33 when the lookup failed, in the default instance and in a named one: changes that must warn, and changes that must not | |
| `TestOSPFRiskNamesTheKnownEgress`, `TestISISRiskNamesTheKnownEgress` in the same files | AC-32: the words of the warning when the egress interface is known | |
| `TestBGPRiskJudgesEachLevelOfThePeer` in `internal/component/bgp/plugin/verify_risk_test.go` | AC-32: a change to the peer, top-level or grouped, to its group, to a dynamic group and to the bgp level, and the changes that give no warning | |
| `TestBGPRiskJudgesTheGiverOfAnImportedRoute` in `internal/component/bgp/plugin/verify_risk_owner_test.go` | AC-32 and AC-33: a VPN peer of the default instance, for a route that the session's instance imported | |
| `TestStaticRiskWarnsOfANewRouteThatTakesOver` in `internal/plugins/static/verify_risk_owner_test.go` | AC-32 and AC-33: a new static route that takes the session over, whatever protocol owns its route | |
| `TestHubResolvesRouteInSessionInstance` | AC-32: the hub asks for the instance that accepted the session | |
| `TestSessionRouteForJudgesUnknownOwner` | AC-33, the shared rule | |
| `TestLookupAnswersMatchedRouteNetNS`, `TestVPPRouteLookupMarksSelectedRoute` | AC-32: what the kernel and VPP answer for the route | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| `<seconds>` | interval × loss-limit + 1 to 3600 | 3600 | 3 with the defaults | 3601 |
| `heartbeat interval`, on each side | 1 to 60 | 60 | 0 | 61 |
| `heartbeat loss-limit`, on each side | 1 to 60 | 60 | 0 | 61 |
| loss time in seconds, with an idle timeout of 600 | 1 to 599 | 599 | N/A | 600 |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `commit-monitored-route-loss` | `test/plugin/commit-monitored-route-loss.ci` | The required integration test, described below | |
| `commit-monitored-new-login-blocked` | `test/plugin/commit-monitored-new-login-blocked.ci` | AC-27, in the namespaces of the route test: a firewall rule keeps the open session and drops new connections to the SSH port | |
| `commit-monitored-kept` | `test/plugin/commit-monitored-kept.ci` | A harmless change is permanent after the period and after a restart | |
| `commit-monitored-ze-ssh` | `test/plugin/commit-monitored-ze-ssh.ci` | The same from `ze ssh`, with the state on the message line | |
| `commit-monitored-quit` | `test/plugin/commit-monitored-quit.ci` | Each answer to the question, and a killed client. The daemon logs that the connection closed, and never that it counted losses | |
| `commit-monitored-settings` | `test/plugin/commit-monitored-settings.ci` | AC-8: an outage longer than the default loss time survives a higher limit | |
| `commit-monitored-operator-settings` | `test/plugin/commit-monitored-operator-settings.ci` | AC-23: the operator's higher limit survives an outage that the router's own limit would not | |
| `commit-monitored-crash` | `test/plugin/commit-monitored-crash.ci` | AC-15: the daemon is killed, and the next start runs the earlier configuration | |
| `commit-monitored-long-command` | `test/plugin/commit-monitored-long-command.ci` | AC-21: a ping that gets no reply, so it lasts longer than the loss time | |
| `commit-monitored-other-session` | `test/plugin/commit-monitored-other-session.ci` | AC-12 and AC-13: another session of the owner accepts, and another user is refused | |
| `commit-monitored-refused` | `test/plugin/commit-monitored-refused.ci` | The refusals of AC-5, AC-6, AC-19 and AC-25 leave the running configuration unchanged. The client that is not Ze's is a Go SSH client in the fixture, which announces nothing. It connects from the operator's namespace, so that it meets the refusal of AC-5 and not the loopback refusal: the test asserts the words of AC-5, then a later command on the same connection. The loopback case is a second session, which asserts the words of AC-6. OpenSSH itself was not run | |
| `commit-monitored-risk` | `test/plugin/commit-monitored-risk.ci` | AC-32 for a static route in the default instance, and the risk half of AC-19: `commit now` is refused with a risk warning, then `commit monitored 6` applies and keeps the same change | |
| `commit-monitored-refused` | `test/web/commit-monitored-refused.wb` | The web terminal refuses and names the fix | |

### The integration test: a routing change that cuts off the operator

It follows `test/plugin/vrf-mgmt-move-confirmed.ci`: real SSH over veth links between network namespaces, in the QEMU guest (`./le test qemu ci test test/plugin/commit-monitored-route-loss.ci`). Every test that needs a heartbeat to be sent uses the same namespaces, because AC-6 refuses a loopback session before the first one.

| Part | Setup |
|------|-------|
| Router | The daemon, with one interface at 192.0.2.1/24 and a static route to 203.0.113.0/24 through 192.0.2.2 |
| Gateway | A namespace that forwards between 192.0.2.2 and 203.0.113.1 |
| Operator | A namespace at 203.0.113.2, which reaches the router only through the gateway. It runs the real `ze cli` in a terminal |

| Step | Check |
|------|-------|
| 1. A login from the operator works | The setup is valid before the change |
| 2. The operator changes the next hop to 192.0.2.99, where nobody answers, and runs `commit monitored 60` | The router's kernel route shows 192.0.2.99 |
| 3. Connectivity is broken | A new connection from the operator fails while that route is present |
| 4. The router rolls back early | The kernel route shows 192.0.2.2 again less than 30 seconds after the commit, so the end of the period cannot be the cause |
| 5. The open session comes back | The same `ze cli` shows "Connectivity lost" and answers a command |
| 6. Remote access is restored | A new login from the operator works, and the running and stored configurations hold 192.0.2.2 |
| 7. The router restarts | It still runs the earlier configuration, no window is open, and the log does not say that the start reverted an unconfirmed commit |

The test waits on state, never on a fixed time. Step 3 and step 4 race with a fast revert, so the test sets `loss-limit 10` to keep the broken state visible for about 10 seconds. To prove that the test can fail, the decision on heartbeat losses is disabled once: step 4 must then fail, because the route stays wrong past 30 seconds. The login count cannot revert it instead, because it moves only on an answer and the broken route lets none through. In the same way the decision on login losses is disabled once for `commit-monitored-new-login-blocked.ci`, where every heartbeat is answered.

### Interop Tests
Not applicable: no routing protocol changes. `commit-monitored-refused.ci` runs a client that is not Ze's, a Go SSH client in the fixture, which must be refused and stay connected. It uses the same SSH library as the daemon, so it proves nothing about another implementation. OpenSSH itself was not run, because the test guest has no `ssh` program. So AC-5 is not proven for OpenSSH. The refusal depends only on a client that announces nothing, and a refused session never receives a heartbeat.

## Subsystems changed
- `internal/component/config/confirm` - the window's monitored mode: losses, automatic keep, and the words of its status and refusals
- `internal/component/config/infra` - reads the heartbeat settings with the other SSH settings
- `internal/component/config/storage/cli` - the refusal of an import names the kind of commit whose window is open
- `internal/component/cli` - grammar and messages (`contract`), the shared commit path, the quit question, the message line, and the client's answer to a heartbeat (`sshclient`)
- `internal/component/resolve/cli` - the search for the client's own `ze.conf` becomes shared and says why it found nothing
- `internal/component/ssh` - sends a heartbeat on a session's connection, and the `heartbeat` block under `system ssh`
- `internal/component/web` - refuses the action, leaves it out of completion, and shows the other users' notice
- `cmd/ze/hub` - gives each terminal session its heartbeat and the running settings, and looks up the session's route in the network instance that accepted it
- `cmd/ze` - the fix of a refused option names the verb that was typed
- `internal/component/iface` - the owner of the session's route comes from the Loc-RIB of its table
- `internal/plugins/iface/netlink` - a route lookup names the prefix and the protocol of the route it matched
- `internal/plugins/iface/vpp` - a route that Ze selected carries the same mark as on the kernel
- `internal/plugins/static` - its risk check judges the session's route by its owner
- `internal/plugins/ospf` - the same, in the network instance of the session
- `internal/plugins/isis` - the same, in the network instance of the session
- `internal/component/bgp/plugin` - the same, in the network instance of the session
- `pkg/plugin/rpc` - the one rule that says which route a risk check judges
- `internal/test/fixture` - the script steps and the clients that the functional tests drive
- `internal/test/sessionroute` - gives a risk test the session route that the daemon resolves

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | `internal/component/ssh/yang/ze-ssh-conf.yang`: an augment of `system` with `ssh heartbeat { interval; loss-limit; }`, so that a build without `ze_ssh` has no such setting |
| YANG validation constraints | Yes | Both leaves `uint8` with `range "1..60"` and a default (1 and 3) |
| YANG custom validators | No | The ranges are enough. The seconds of the command are checked against the product when it is typed |
| CLI commands/flags | Yes | One row of `commitSubcommands`. The options `--system-ssh-heartbeat-interval` and `--system-ssh-heartbeat-loss-limit` come from the configuration path, and are typed before the verb as every such option is |
| CLI grammar (keyword before value) | Yes | `commit monitored <seconds> [force]`, the form of `commit confirmed` |
| Editor autocomplete | Yes | From `CommitSubcommands`. The web editor leaves it out, because it always refuses it |
| Functional test for new RPC/API | Yes | The functional tests above |
| Pipe completeness | N-A | An editor action, with no data to pipe |
| Env var registration | No | `ze.system.ssh.heartbeat.interval` and `ze.system.ssh.heartbeat.loss-limit` come from the configuration path, as `ze.system.diagnostics.drift-interval` does. In the daemon they override the router's configuration. In a client they are the operator's values. The client has no loaded configuration, so it applies the existing path override to the operator's `ze.conf`, or to an empty configuration when there is none. A client built without `ze_ssh` has no such setting: it refuses the option as unknown, still answers heartbeats, and the router's values apply |
| Doctor check for runtime dependencies | No | No new file, socket, port, module or program |
| Doctor code per problem class | Yes | An environment value out of range reuses `doctor-env-invalid-value`, as the idle timeout does. A revert or a keep that fails is a state the operator must end: its error line carries a code that `internal/component/config/confirm` registers, and a runtime check reports the open window with `commit abort` and `commit accept` as its fix. A rollback after a loss is a normal outcome, logged at information level with no code |
| Prometheus counters/metrics | Yes | No metric is added. `ze_task_panics_total{component="config-confirm"}` gains the value `task="heartbeat"`, for a Ze defect in one heartbeat. The log line carries the outcome of a commit |
| BGP family surface (new SAFI / capability / attribute) | N-A | No BGP change |

Discovery: the confirmed commit row of `ai/INDEX.md` gains "monitored commit". The typed `CommitAction` switches and `TestCommitSubcommandsListsTheGrammar` stop a surface from missing the new action.

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/configuration.md` |
| 2 | Config syntax changed? | Yes | `docs/guide/configuration.md`, `docs/guide/cli.md`, `docs/guide/config-reload.md` ("What Requires Restart" says that every other SSH setting waits for a restart, and `heartbeat` does not), `docs/architecture/config/environment.md` (the client applies the path overrides to the operator's `ze.conf`) |
| 3 | CLI command added/changed? | Yes | `docs/guide/config-editor.md`, `docs/features/cli-commands.md`, and `docs/guide/command-reference.md` for the values of `show route lookup` |
| 4 | API/RPC added/changed? | Yes | The commit grammar is not an RPC. The answer of `show route lookup` keeps its fields and changes three values: `docs/guide/command-reference.md` |
| 5 | Plugin added/changed? | Yes | No plugin is added. The risk checks of static, OSPF, IS-IS and BGP change: `docs/architecture/config/transaction-protocol.md`, `docs/guide/config-editor.md`, `docs/guide/operations.md` |
| 6 | Has a user guide page? | Yes | `docs/guide/config-editor.md`, a "Commit Monitored" section after "Commit Confirmed". `docs/guide/web-interface.md` (the web editor refuses the command) and `docs/guide/monitoring.md` (row 14) |
| 7 | Wire format changed? | Yes | `docs/architecture/api/ipc_protocol.md` and `docs/architecture/ssh/README.md`: the client's announcement at login, the SSH heartbeat request and the new stream field |
| 8 | Plugin SDK/protocol changed? | Yes | `docs/plugin-development/protocol.md`: `VerifyOrigin` keeps its fields, `route-protocol` names the owner of the route, and an absent one means that the owner is unknown |
| 9 | RFC behavior implemented, changed, or newly proven? | No | See RFC Summaries |
| 10 | Test infrastructure changed? | Yes | `docs/functional-tests.md` (the new script steps and clients) and `internal/test/README.md` (`sessionroute`) |
| 11 | Adds, completes or removes something a comparison with other router software lists? | Yes | `website/compare/nos/management.md` |
| 12 | Internal architecture changed? | Yes | `docs/architecture/cli/README.md` (the client's heartbeat), `docs/architecture/config/transaction-protocol.md` (the risk gate), `docs/architecture/diagnostics/active-probes.md` (the two questions of a route lookup), `docs/architecture/web-interface.md` (the refusal and the completion), `docs/architecture/hub-architecture.md` (the refusal of an import names both kinds of commit), `docs/architecture/doctor-and-health-checks.md` (the check `commit-window-stuck`), `docs/architecture/resolve.md` (the shared search for the local `ze.conf`) |
| 13 | Route metadata keys added/changed? | No | None |
| 14 | Prometheus counters added/changed? | Yes | `docs/guide/monitoring.md`: `ze_task_panics_total{component="config-confirm"}` gains `task="heartbeat"`. No metric is added |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | The end-of-window event is unchanged |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Run `./le spec citation anchors spec plan/post-release/features/spec-commit-monitored.md` at implementation |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | The lists of commit subcommands in the pages of rows 3 and 6 |

### Public Pages (BLOCKING when an operator sees the change)
| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `features/configuration.md` | No mention of a commit that watches connectivity | 5 |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/config-editor.md`, `docs/guide/cli.md`, `docs/guide/configuration.md`, `docs/guide/config-reload.md`, `docs/features/cli-commands.md` | The command, its limits (R-1 to R-3 and R-10), the settings, which of them apply with no restart, and the message line | 2, 3, 4, 5 |
| User documentation, the pages that name `commit confirmed` | `docs/guide/operations.md`, `docs/guide/firewall.md`, `docs/guide/policy-routing.md`, `docs/guide/logging.md`, `docs/guide/command-catalogue.md` | They name `commit confirmed` alone. `operations.md` also says which changes give a risk warning | 5 |
| User documentation, the route lookup | `docs/guide/command-reference.md`, `docs/architecture/diagnostics/active-probes.md` | The prefix, the protocol and the metric that `show route lookup` answers, and the protocol `ze-fib` on VPP | 4 |
| User documentation, the other pages | `docs/guide/web-interface.md`, `docs/guide/monitoring.md` | That the web editor refuses the command and shows the notice of another user's monitored commit. The contained panics of a heartbeat, and that a monitored commit which a defect stops is rolled back at once | 4, 5 |
| Architecture pages | `docs/architecture/web-interface.md`, `docs/architecture/hub-architecture.md`, `docs/architecture/doctor-and-health-checks.md`, `docs/architecture/config/environment.md`, `docs/architecture/resolve.md` | The refusal in the web editor, the words of a refused import, the check `commit-window-stuck`, the heartbeat settings that the client reads, and where it looks for them | 2, 3, 4 |
| Plugin documentation | `docs/plugin-development/protocol.md` | What `route-protocol` names, and what a check does with an absent field | 4 |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | `website/use-cases/appliance-lifecycle/index.md`, `website/use-cases/fttp-cpe/index.md`, `website/guides/index.md` | They name `commit confirmed` alone | 5 |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | `website/compare/nos/management.md` | Its commit-confirm row | 5 |
| Wiki (`grep -il "commit confirmed" ../wiki/*.md`) | `editor-workflow.md`, `cli.md`, `cli-tour.md`, `glossary.md`, `comparison.md` | Follow the pages above | wiki sync |

## Design presentation

### What changes

An operator who works over `ze cli` or `ze ssh` can type `commit monitored 60`. Ze applies the change. The client then opens a new SSH connection, to prove that the operator can still log in, and closes it once it has worked. Meanwhile Ze sends a heartbeat to the operator's Ze client each second, on the SSH connection that is already open. Three heartbeats in a row with no answer, or three intervals with no successful new login, mean that the change cut the operator off, and the router goes back to the earlier configuration within seconds. If the new login worked and the heartbeats are answered for the 60 seconds, the change is permanent and nobody has to type anything.

The router decides alone, so the rollback needs nothing from an operator who is cut off.

Two commands that exist already also change. `commit now` from a remote session warns, and is refused, when the change affects the static, OSPF, IS-IS or BGP route of that session, or could affect it when its owner is unknown. `commit now force`, `commit confirmed` and `commit monitored` go ahead. `show route lookup` answers the prefix, the protocol and the metric of the route that matches, and on VPP the protocol `ze-fib` for a route that Ze selected.

Diagram: the operator's `ze cli` or `ze ssh` ↔ one SSH connection, which carries the session and the heartbeats ↔ the daemon's SSH server → the daemon's commit window → the normal configuration reload.

Both sides can ask for more patience. Ze uses one side's pair of values, never a mix: the one that waits longer before a rollback.

On the router, for a bad line to that router (the defaults are 1 and 3):

`system { ssh { heartbeat { interval 2; loss-limit 10; } } }`

On the operator's machine, for an operator on a bad connection, once or for every session from there:

`ze --system-ssh-heartbeat-loss-limit 20 cli`

`system { ssh { heartbeat { loss-limit 20; } } }` in the operator's own `ze.conf`

The router's pair is 2 seconds and 10 losses, which is 20 seconds. The operator's is 1 second, the default, and 20 losses, which is 20 seconds too, so the router's applies. With `loss-limit 30` on the operator's side their pair applies, and Ze rolls back after about 30 seconds of silence.

### Before and after

1. A route change that cuts the operator off. Before: `commit confirmed 300` restores access after 5 minutes. After: `commit monitored 300` starts the rollback 3 to 5 seconds after the route breaks. The session comes back and reads "Connectivity lost: 3 heartbeats in a row got no answer. Configuration automatically rolled back."
2. A change that works. Before: the operator must type `commit accept`, and a forgotten one rolls back a good change. After: the session reads "Connectivity held for 60s: the configuration is saved permanently."
3. The message line above the prompt, where errors appear. Before: `commit confirmed` shows "Confirm within 42s or auto-revert" there. After: `commit monitored` shows "Monitored commit: 42s left, heartbeat ok" there, and while answers are missing "Monitored commit: 40s left, heartbeat lost 2 of 3". `ze cli` counts the losses itself once it has heard one heartbeat of this commit. A change that cuts it off before that leaves its screen as it was until the router has rolled back and the connection carries data again.
4. Quitting during the period. Before: no such state. After: "A monitored commit has 42s left. Press a to keep the change and quit, y to quit and let Ze roll it back (you will not see the result), any other key to stay."
5. From OpenSSH: "this session has no heartbeat, so Ze cannot monitor the commit. Nothing was applied. Use 'ze cli' to run commit monitored, or 'commit confirmed <seconds>' here."
6. A change that removes the operator's address from the SSH allow list. Before and after: a plain commit is refused. `commit monitored` is refused too, and names `commit confirmed <seconds>`.
7. A firewall rule that blocks new SSH logins and leaves the open session working. Before: nobody notices until the next login fails. After: the change is rolled back after 3 seconds, and the session reads "A new login did not work within 3s. Configuration automatically rolled back."
8. `commit now` for a change to the static route that carries the operator's own session. Before: it applies with no warning. After: it is refused, and names `commit confirmed <seconds>` and `commit now force`.
9. `show route lookup 203.0.113.2` on Linux, with a static route to 203.0.113.0/24. Before: the prefix is the address asked about, and the protocol is `unspec`. After: the prefix is 203.0.113.0/24, and the protocol is `ze-fib`.
10. A Ze defect stops a change part-way. `commit confirmed`, before and after: the part that applied stays until the deadline or `commit abort`. `commit monitored`: Ze rolls it back at once, and the answer says so and names the command that shows the crash record.
11. The rollback of a commit whose reload met a Ze defect. Before: "candidate config already staged", until Ze restarts. After: the rollback works, in `ze cli` and `ze ssh`.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| The heartbeats move to the new connection, which stays open | Thomas ruled that the new connection is closed once it has worked |
| A ping on the open session before the apply | Thomas removed it: a command that reached the router has shown that the connection works |
| A separate time limit for the new login | Thomas ruled that the interval and the loss limit decide every rollback |
| Heartbeats on the open session alone | They cannot see a change that blocks only new logins |
| The `ping` of the `ze-cli` protocol | It waits behind a running command, and `ze ssh` does not speak that protocol |
| A separate SSH channel for heartbeats | It works, but one end must open it and both must manage it. A request with a reply is already part of SSH |
| The client sends, and the daemon waits | The daemon would know only that the client's packets arrive, not that its own packets do |
| SSH keepalives, so that OpenSSH works too | Thomas limited the feature to `ze cli` and `ze ssh` |
| A second window for monitored commits | Two windows could each revert over the other |

### Documents departed from

None.

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | What proves connectivity | (a) a new login; (b) the open SSH connection | Both, Thomas, 2027-01-01: a new login after the apply that is closed once it works, and the heartbeats of the open session. That the heartbeats go on over the open session until the end is the agent's reading |
| C-2 | Interval and loss limit | (a) fixed; (b) settable | (b), 1 second and 3 losses by default, Thomas, 2027-01-01 |
| C-3 | Quitting during the period | (a) roll back; (b) keep | Ask: run `commit accept` first, or leave and have it rolled back unseen, Thomas, 2027-01-01 |
| C-4 | Other clients | (a) refuse; (b) SSH keepalives | (a): `ze cli` and `ze ssh` alone, Thomas, 2027-01-01 |
| C-5 | Where the two settings live | (a) the router's configuration; (b) the operator's side | Both, and the pair with the longer detection time applies whole, never a mix, Thomas, 2027-01-01. Under `system`, never `environment`, Thomas, the same day. The router's pair on equal times, and the default for a value that the operator did not set, are the agent's reading |
| C-6 | A Ze client that runs on the router itself, or reaches it through a loopback port forward | (a) refuse, because the heartbeat would never cross the network under test; (b) accept, and protect nothing there | (a), Thomas, 2027-01-01 |
| C-7 | A ping before the apply | (a) send one, and refuse without an answer; (b) none | (b), Thomas, 2027-01-01. That the client announces itself at login, so that other clients are still refused before the apply, is the agent's reading |
| C-8 | Where the heartbeat shows | (a) the line that names the mode; (b) the message line above the prompt | (b), Thomas, 2027-01-01. The line below it, while an error or an answer holds that line, is the agent's reading |

C-4 allows `ze config edit <name>` too. That is the agent's reading: it is the same Ze client as `ze cli`, over the same kind of connection.

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- the grammar row, the action in each typed switch, and a refusal in every editor
   - Tests: `TestParseCommitMonitored`, `commit-monitored-refused.ci`, and a failing `commit-monitored-route-loss.ci`
   - Verify: the word reaches `WindowCommit.Run` from each editor. The route test fails because no heartbeat exists
2. **Phase: Heartbeat on the SSH connection** -- the client's announcement and answer, the daemon's sender, and the settings
   - Tests: `TestClientAnnouncesItself`, `TestClientLogsInAgain`, `TestClientStopsAfterRefusedLogins`, `TestForcedCommitNeedsItsOwnLogin`, `TestClientAnswersHeartbeatOnly`, `TestHeartbeatTakesPairWithLongerDetection`, `TestOperatorHeartbeatSettings`, `TestLossTimeBelowIdleTimeout`, boundary tests of the settings
   - Docs: `docs/architecture/api/ipc_protocol.md`, `docs/architecture/ssh/README.md`, `docs/architecture/cli/README.md`, `docs/guide/configuration.md`, `docs/guide/cli.md`, `docs/guide/config-reload.md`
   - Verify: a client that is not Ze's, a Go SSH client in the fixture, is refused and stays connected. OpenSSH itself was not run
3. **Phase: Monitored window** -- losses, early revert, automatic keep, nesting, failures, and the risk and lockout rules
   - Tests: the `TestMonitoredWindow*` tests, the `TestMonitoredCommitStopped*` tests, `TestNestedMonitoredCommitStoppedByADefectIsUndoneToTheFirstConfiguration`, `TestStagedReloadRevertCanFollowADefect`, `TestMonitoredOriginPassesRiskNotLockout`, `commit-monitored-route-loss.ci`, `-new-login-blocked.ci`, `-kept.ci`, `-crash.ci`, `-settings.ci`, `-operator-settings.ci`, `-long-command.ci`, `-other-session.ci`
   - Docs: `docs/guide/config-editor.md`, `docs/architecture/config/transaction-protocol.md`
   - Verify: the tests of `commit confirmed` pass with no edit
4. **Phase: What the operator sees** -- the message line, the quit question, the outcome messages, the notices for other users
   - Tests: `TestMessageLineShowsHeartbeat`, `TestQuitQuestionDuringMonitoredCommit`, `commit-monitored-ze-ssh.ci`, `commit-monitored-quit.ci`, `commit-monitored-refused.wb`
   - Docs: the same guide section
   - Added during the work: the owner of the session's route, for AC-32 and AC-33
   - Tests: `commit-monitored-risk.ci`, the `verify_risk_owner_test.go` files and the lookup tests of the Unit Tests table
   - Docs: `docs/architecture/config/transaction-protocol.md`, `docs/architecture/diagnostics/active-probes.md`, `docs/guide/command-reference.md`, `docs/guide/config-editor.md`, `docs/plugin-development/protocol.md`
5. **Phase: Public pages** -- the feature declaration, the command list, the website pages and `ai/INDEX.md`

### Critical Review Checklist

| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC has an implementation at file:line |
| Feature completeness | Each user story works from `ze cli` and, where it applies, from `ze ssh` |
| Correctness | No path keeps a change without both a new login that worked and an answered last heartbeat, or a person's `commit accept`: the end of the period, a failed revert, a part-applied change, a nested commit |
| Worker | The window's worker never waits for a heartbeat. A lost answer must not block `commit abort` |
| Lifetime | The monitor ends with its window, and a blocked request ends with its connection |
| Naming | `heartbeat`, `interval` and `loss-limit` in YANG, environment variables and messages |
| Operator errors and doctor codes | Each refusal says that nothing was applied and ends with a command that works in that session |
| Login attempts | Each attempt belongs to one apply. One that started for an earlier change and ends after a forced commit never counts for the new change, and `TestForcedCommitNeedsItsOwnLogin` covers an attempt that is still running |
| Length of the window | The guide promises no exact bound after the period. A late answer just after its end gives the last heartbeat a full loss time of its own, so the window can outlast the period by nearly two loss times, and a login that is still undecided can add more |
| The AC-25 message | When the value to lower is the operator's, it says to start the client again, because the client reads it at its start. When `ZE_SSH_IDLE_TIMEOUT` is set on the router, it names that variable, because it overrides the configured idle timeout |
| Rule: `ai/rules/goroutine-lifecycle.md` | One worker for each monitored window, never one for each heartbeat |

### Deliverables Checklist

| Deliverable | Verification |
|-------------|--------------|
| The word in the grammar, help and completion | `go test ./internal/component/cli/contract ./internal/component/cli` |
| The monitored window | `go test -race ./internal/component/config/confirm` |
| The heartbeat on both ends | `go test -race -tags ze_ssh ./internal/component/ssh ./internal/component/cli/sshclient` |
| The integration test, with its recorded failure | `./le test qemu ci test test/plugin/commit-monitored-route-loss.ci` |
| The blocked new login, with its recorded failure | `./le test qemu ci test test/plugin/commit-monitored-new-login-blocked.ci` |
| `commit confirmed` unchanged | The `session-editor-commit-confirmed-*.ci` tests pass, and `git diff` shows no edit to them |

### Security Review Checklist

| Check | What to verify |
|-------|----------------|
| Who can answer | Only the authenticated connection that ran the commit carries its heartbeats. That connection also reports the new login, so no other login of the same account counts |
| The held password | The new login uses what the client already holds in memory. Nothing new is stored, logged or sent to the daemon before the host key is checked |
| Client input | The daemon reads two numbers from the announcement, accepts 1 to 60 alone, keeps the first announcement of a connection, and reads the number of the apply and one yes or no about the new login from each answer. A client that lies can only keep or lengthen its own commit, which its user may do with `commit accept` anyway. The client bounds the two numbers it receives before it shows them |
| Permission | `commit monitored` needs the permission of a commit. Quitting with "keep" runs the normal `commit accept` |
| Idle timeout | Heartbeats stop with the window, so they hold an unattended session open for at most one hour and one loss time |
| Lockout guard | A monitored commit does not pass it |

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] An `standards/rfc/short/` summary exists for every RFC referenced
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Subsystems changed names the directories of the feature code, not only test trees, and no file
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints
- [ ] Integration Checklist marks "CLI grammar" when a command is added, "Doctor check" when a runtime dependency is

### Goal Gates (MUST pass)
- [ ] AC-1..AC-33 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread: the scoped package tests, the component groups and functional suites `./le repo changed scope print both` reaches. No agent runs any `./le verify` command
- [ ] Feature code integrated (`internal/*`, `cmd/*`), not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Critical Review passes, and `ai/rules/quality.md` is satisfied
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own, named here, in its own bucket

### TDD
- [ ] Tests written
- [ ] Tests FAIL (output pasted)
- [ ] Tests PASS (output pasted)
- [ ] Boundary tests for all numeric inputs
- [ ] Functional tests for the end-to-end behavior

## Implementation Summary

### What Was Implemented
- `2519e62cd6`: a risk check judges the route of the operator's own session by its owner in the Loc-RIB, and `show route lookup` names the route that matches.
- `8b491298c6`: the record that the `environment` block is legacy.
- `ad4957671d`: `commit monitored`, the heartbeat on both ends, its settings, and what the operator sees.
- `b48e9b665d`, the closure: two fixes of the window, which Run 1 of the review found (code-1 and code-2), and stricter checks in three network tests after Run 2 (ev-1, note-4 and note-5).
- `45cfadfea8`, the repairs of Run 3 in the risk checks of BGP and static (b-1, b-2 and b-4, and the limit of b-3).
- `ee31af7495`, the repairs of Run 3 in the editor and in the warning about `ze.conf` (a-1, a-2 and c-1).

### Bugs Found/Fixed
- A candidate that stayed staged after a Ze defect: `TestStagedReloadRevertCanFollowADefect`, `TestMonitoredCommitStoppedInItsReloadIsUndone`.
- No risk warning for the route of the session: the `verify_risk_owner_test.go` files, `commit-monitored-risk.ci`.
- code-1, a client that never names the apply held the window open for ever: `TestMonitoredWindowEndsWhenNoAnswerNamesItsApply`.
- code-2, a closed connection was noticed only at the next heartbeat: `TestMonitoredWindowConnectionClosedBetweenHeartbeats`.

### Documentation Updates
- The rows of `### Public Pages` were updated by `ad4957671d`, and those on the route lookup by `2519e62cd6` too.
- The closure, in `b48e9b665d`: `docs/architecture/ssh/README.md` ("The router's end", what a closed connection does), and a pinned link to `ad4957671d` in `website/data/comparisons/nos.json` and `website/compare/nos/management.md`.
- `./le doc check all`, 2027-01-02: red for one reason that is not this work, the wiki text of `show metrics pool`.
- Read against the change and still right, so named under `checked` in the fragment: `docs/features/configuration.md`, `website/faq/faq.md`, `website/compare/bgp/projects.md`, `website/use-cases/fleet-management/index.md`, `website/zeledon/index.html`.
- Wiki pages behind until the next sync: `editor-workflow.md`, `cli.md`, `cli-tour.md`, `glossary.md`, `comparison.md`, and other pages that name `commit confirmed` alone, such as `firewall.md` and `command-reference.md`.

### Deviations from Plan
- **No stress run.** Step 6 of `ze-test` asks for repeated runs of each new network test under load. It was not done. The tests need Linux and root, and the runner of the Mac runs each test once in a guest and cannot repeat it. So nothing shows how they behave on a loaded machine.
- **OpenSSH was not run.** The guest has no `ssh` program. A Go client that announces nothing stands for it.
- AC-32 for OSPF, IS-IS, BGP, a default route and a network instance is proven by unit tests alone. `commit-monitored-risk.ci` covers a static route in the default instance.
- The closure changed one rule of "Login attempts": once the period is over, an answer that names another apply counts as "not yet".

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | The window ignored every answer that named another apply, with no limit in time | A client that always names another one kept the window open for ever, and every other user was refused | Run 1 of the closure review | code-1 |
| approach | The spec said that a closed connection reverts at once, and the code looked only when it sent a heartbeat | With an interval of 60 the change stayed for up to a minute | Run 1 of the closure review | code-2 |
| escalation | The run `q7-risk` was reported green | Its log ends in a panic of the test runner at its start, from uncommitted work on IPsec, and no test ran. `lab-exit 0` is the exit of the virtual machine. `command-exit 2` is that of the test | The closure read the log | The test ran again after the fixes: `job-q9-risk`, 1/1 PASS |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Apply at once, and keep the earlier configuration | Done | `internal/component/config/confirm/confirm.go` `Window.open`, `applyArmed` | |
| Heartbeats with the Ze client | Done | `internal/component/ssh/heartbeat.go` `heartbeatSender`, `internal/component/cli/sshclient/heartbeat_client.go` `HeartbeatResponder` | |
| A new login after the change, closed once it worked | Done | `internal/component/cli/sshclient/answer.go` `loginAgain` | |
| Early rollback | Done | `internal/component/config/confirm/watch.go` `answered`, `intervalEnded`, and `Window.lose` | |
| Keep at the end | Done | `internal/component/config/confirm/monitored.go` `Window.keep` | |
| First defect, the staged candidate | Done | `internal/component/config/confirm/store.go` `StagedReloadRevert`, `internal/component/cli/model_commands_commit.go` `reloadStagedCommit` | The other writers are in Work Not Done |
| Second defect, the risk warnings | Done | `internal/component/iface/verify_risk.go` `selectedRouteOwner`, and the risk check of each of the four protocols | |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 to AC-33 | Done | The table "AC Verified" below, one row for each | AC-5 is not proven for OpenSSH itself |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| The tests of the Unit Tests table | Done | Found by name on 2027-01-02, each in the package that its row implies | The packages that were repaired after Run 3 of the review ran again, green: see "AC Verified" |
| The 12 network tests | Done | `test/plugin/commit-monitored-*.ci` | Run again after the fixes, 1/1 PASS each: `job-q9-risk`, `job-q9-new-login-blocked`, `job-q9-kept`. Final runs of the three that Run 2 changed: `job-q11-quit`, `job-q10-route-loss`, `job-q10-long-command`, 1/1 PASS each |
| `commit-monitored-refused.wb` | Done | `test/web/commit-monitored-refused.wb` | |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| The directories of "Subsystems changed" | Done | `git show --stat` of the two feature commits names files in them |

### Audit Summary
- **Total items:** 33 criteria, 12 stories, 7 requirements
- **Done:** all
- **Partial:** none
- **Skipped:** none
- **Changed:** the Deviations above

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| A change that cuts the operator off is rolled back within seconds, not at the end | functional, in a Linux guest | `commit-monitored-route-loss.ci`, green in `job-q10-route-loss`. With the decision on losses switched off it fails at the step that waits for the earlier route (`job-red-intervals`) |
| A change that blocks only new logins is rolled back | functional | `commit-monitored-new-login-blocked.ci`, green in `job-q9-new-login-blocked`, and red in `job-red-logins` with the decision on logins switched off |
| A good change is kept with no second command | functional | `commit-monitored-kept.ci`, `job-q9-kept` |
| It works from `ze ssh` too | functional | `commit-monitored-ze-ssh.ci`, `job-q3-ze-ssh` |
| `commit confirmed` is unchanged | functional | The `session-editor-commit*` tests in `job-u1-grammar`. `git show ad4957671d` edits the grammar test alone |
| A plain commit warns before it cuts the operator's own route | functional and unit | `commit-monitored-risk.ci`, green in `job-q15-risk`. The owner tests of the four protocols, green in `job-u13-static`, `job-u15-bgp`, `job-u6-ospf` and `job-u6-isis` |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| A panic inside the transaction coordinator can leave a part applied, and the answer says that Ze rolled back | It is a defect of the reload that every commit shares | `plan/release/fixes/spec-commit-stopped-by-a-defect-is-undone.md` |
| `commit confirmed` keeps a part-applied change until its deadline | This spec leaves `commit confirmed` alone | `plan/release/fixes/spec-commit-stopped-by-a-defect-is-undone.md` |
| The candidate of a commit from the web editor, an API, an upload or the fleet hub stays staged after a Ze defect | Only the commits of an SSH session were in scope | `plan/release/fixes/spec-commit-stopped-by-a-defect-is-undone.md` |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/commit-monitored-de9a1fef-90c5-4747-b6fb-8caded19dfff.md`, recorded again over all files of the work |
| `./le spec review check` | OK |
| Rounds | 3 |
| Reviewer lenses used | logic and wiring; security, a hostile client and lifetimes; messages, pages and evidence |

### Run 1 (2027-01-02, the closing agent, over the three commits)
| # | Severity | Finding | Location | Status |
|---|----------|---------|----------|--------|
| code-1 | ISSUE | A client that answers each heartbeat and always names another apply is never judged. No loss counts, the login never counts, and the end of the period sends nothing. The window stays open for ever, every other user is refused, and the heartbeats hold the SSH session open | `watch.loginFailed`, `internal/component/config/confirm/watch.go` | fixed, settled by Run 2 |
| code-2 | ISSUE | A connection that closes between two heartbeats is noticed at the next one. With an interval of 60 the change stays for up to a minute. AC-11 and the guide say "at once" | `watch.exchangeHeartbeats`, `internal/component/config/confirm/watch.go` | fixed, settled by Run 2 |
| proof-1 | ISSUE | `job-q7-risk` holds no test run. The OSPF and IS-IS checks changed after the last green run, and the final build was never run against `commit-monitored-risk.ci` | `job-q7-risk-4906cfb5.log` | settled: `job-q9-risk-4906cfb5.log`, 1/1 PASS |
| note-1 | NOTE | The comment of `SessionRoute` does not say that an absent owner is unknown. `docs/plugin-development/protocol.md` does | `pkg/plugin/rpc/types.go` | recorded |
| note-2 | NOTE | A client can lie about its new login. It can only keep a change that its user may keep with `commit accept` | `monitoredHeartbeat.Exchange`, `internal/component/ssh/heartbeat.go` | recorded |

Style pass: done on the changed Go files that Run 1 read. The one new `panic` near a socket is in `keepAnnouncement` (`internal/component/ssh/heartbeat.go`). The SSH library stores the connection before it serves a request (`Server.handleConn`, `vendor/charm.land/ssh/server.go`), so a peer cannot reach it.

Checked and sound: the window's worker never waits for an answer. The goroutine of a watch ends with the watch, and the sender ends with its connection. Each refusal of `monitoredSession.Admit` comes before the record is saved. A daemon that stops ends the window before the SSH server (`fenceCommitReloads`, `cmd/ze/hub/main_reload.go`), so a stop is no lost connection.

### Run 2 (2027-01-02, an independent reviewer, `af123a84585fdf981`)
code-1 and code-2 are settled. Run 2 found 0 BLOCKER and 1 ISSUE.

| # | Severity | Finding | Location | Status |
|---|----------|---------|----------|--------|
| ev-1 | ISSUE | The test of a closed connection could also pass when the daemon rolls back by counting losses, so it did not prove AC-11 | `test/plugin/commit-monitored-quit.ci` | fixed: `job-q11-quit`, 1/1 PASS |
| note-3 | NOTE | Comments of the watch no longer matched the code after the fixes of code-1 and code-2 | `internal/component/config/confirm/watch.go` | corrected |
| note-4 | NOTE | The route test did not check that the restart had no open window to revert | `test/plugin/commit-monitored-route-loss.ci` | it now rejects "reverted an unconfirmed commit" |
| note-5 | NOTE | The long-command test did not check that the ping got no reply, which is what makes it outlast the loss time | `test/plugin/commit-monitored-long-command.ci` | it now waits for `"received":0` |
| note-6 | NOTE | A hostile client can prolong its own window by a few loss times after the period. It could already do so with `force` | `watch.loginFailed`, `internal/component/config/confirm/watch.go` | recorded |

### Run 3 (2027-01-02, two more readers, over the files that Run 1 and Run 2 had not read)
Reader A (`a76d1d3d1e4b6f48d`) found 2 ISSUE, and reader B (`a12fb0af9612d4dd8`) found 4. Two other agents repaired five of them, and one is stated as a limit. A third reader (`a5e2dd5f43ff0f243`) judged the repairs. It first found 1 ISSUE (c-1) and wrote 5 notes, of which notes 2 to 4 became limits on the pages and in Task. After a second look its verdict is clean. A test judge (`ace90cbacce83aaf8`) approved the 6 changed tests, none weaker.

| # | Severity | Finding | Location | Status |
|---|----------|---------|----------|--------|
| a-1 | ISSUE | The message line kept the error of an earlier command, so it hid how the window ended | `internal/component/cli/model_render.go` | repaired, settled |
| a-2 | ISSUE | The warning about an unusable `ze.conf` named `ze config validate <path>`, which cannot work on a folder or on a configuration in the store, and it left out the cause | `unusableConfigWarning`, `internal/component/cli/sshclient/heartbeat_settings.go` | repaired, settled |
| b-1 | ISSUE | The BGP risk check read keys that the schema does not have and skipped grouped peers, so real configurations got no warning | `checkBGPRiskWarnings`, `internal/component/bgp/plugin/verify_risk.go` | repaired, settled |
| b-2 | ISSUE | A session in a network instance that uses an imported L3VPN route got no warning | `checkBGPInstanceRiskWarnings`, the same file | repaired, settled |
| b-3 | ISSUE | A change to the route that resolves the next hop of the session's route gives no warning, and no text said so | Task, `docs/architecture/config/transaction-protocol.md`, `docs/guide/config-editor.md` | stated as a limit, settled |
| b-4 | ISSUE | A new static route that takes the session over got no warning | `checkStaticRiskWarnings`, `internal/plugins/static/verify_risk.go` | repaired, settled |
| c-1 | ISSUE | The repair of a-2 gave `mv` as the fix for any folder in place of the file. An operator who named the router's configuration folder as the file would have moved that folder away | `unreadableConfigFix`, `internal/component/cli/sshclient/heartbeat_settings.go` | fixed, settled |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| code-1 | ISSUE | The window that never ends | `watch.loginFailed` | Once the period is over, an answer that does not name this apply counts as "not yet", so the loss limit ends the window. `TestMonitoredWindowEndsWhenNoAnswerNamesItsApply` |
| code-2 | ISSUE | The late notice of a closed connection | `watch.exchangeHeartbeats`, `monitoredSession.admitClient` | `Monitor.Closed` carries the end of the connection to the watch. `TestMonitoredWindowConnectionClosedBetweenHeartbeats`, `TestHeartbeatOnClosedConnection` |
| ev-1 | ISSUE | The test that could pass by counting losses | `test/plugin/commit-monitored-quit.ci` | The daemon must log "the connection of the session closed", and never "heartbeats in a row got no answer". `job-q10-quit` then failed for a fault of the test: the terminal joined Escape to the next letter. The fixture has a new key step, `enter`, and the script presses it between the two |
| a-1 | ISSUE | The hidden outcome | `showWindowOutcome`, `internal/component/cli/model_commit_window.go` | The outcome takes the first message line and the error the second, until the next line is entered. `TestWindowOutcomeOverAnEarlierError`, `TestWindowOutcomeOverAnEarlierErrorInLocalClient` |
| a-2 | ISSUE | The fix that cannot work | `unreadableConfigFix`, `unusableConfigWarning` | Each kind of failure has its own fix, and the cause is shown. `TestUnreadableConfigWarning`, `TestUnusableStoredConfigWarning`, `TestSettingsLoginWarningsSayTheCause` |
| b-1 | ISSUE | The BGP changes that were missed | `collectBGPRouteSources`, `bgpRiskLayerChanged` | Every setting of the bgp level, the group and the peer counts, except those known to be harmless. `TestBGPRiskJudgesEachLevelOfThePeer` |
| b-2 | ISSUE | The imported route | `bgpRouteMayBeImported` | The VPN peers of the default instance are judged. `TestBGPRiskJudgesTheGiverOfAnImportedRoute` |
| b-3 | ISSUE | The limit that was not stated | Task | Task and the two pages name it |
| b-4 | ISSUE | The new static route | `newStaticRouteRiskWarnings` | A new route that covers the address of the session and is at least as specific as its route gives a warning. `TestStaticRiskWarnsOfANewRouteThatTakesOver` |
| c-1 | ISSUE | The `mv` of a configuration folder | `unreadableConfigFix` | `mv` is given only for a folder that is itself called `ze.conf`. For any other folder the fix names the `ze.conf` inside it. `TestUnreadableConfigWarning` |

### Final status
- [x] `/ze-review` returned only NOTEs (or nothing)

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `test/plugin/commit-monitored-*.ci` | Yes, 12 files | `ls`, 2027-01-02: crash, kept, long-command, new-login-blocked, operator-settings, other-session, quit, refused, risk, route-loss, settings, ze-ssh |
| `test/web/commit-monitored-refused.wb` | Yes | `ls`, 1.6K |
| The new Go files of `internal/component/config/confirm`, `internal/component/ssh` and `internal/component/cli/sshclient` | Yes | Read on 2027-01-02 |
| `plan/release/fixes/spec-commit-stopped-by-a-defect-is-undone.md` | Yes | Written by this closure |

### AC Verified (grep/test)
The logs are in `tmp/session/2027-01-01-124540/scratch`. Green after code-1 and code-2: `job-u9-confirm`, `job-u9-ssh`, `job-u9-cli`, `job-u9-hub`, and the lint runs `job-l9-internal-component-config-confirm` and `job-l9-internal-component-ssh`. With its fix taken out, each test of the two fixes fails: `TestMonitoredWindowConnectionClosedBetweenHeartbeats` in `job-red2-closed`, `TestMonitoredWindowEndsWhenNoAnswerNamesItsApply` in `job-red2-named`, and `TestHeartbeatOnClosedConnection` in `job-red2-field`. The fixes are back in place, and `job-u10-confirm` and `job-l10-confirm` are green after that. Run 2 then changed three network tests, and their final runs are `job-q11-quit`, `job-q10-route-loss` and `job-q10-long-command`. Green after the repairs of Run 3: `job-u13-bgp`, `job-u13-static`, `job-u15-bgp`, `job-u16-sshclient`, `-localclient`, `-resolve`, `-storage`, `-web`, `-hub` and `-cli`, `job-u18-sshclient` after c-1, `job-q15-risk` (1/1 PASS), and the `job-l15` and `job-l16` lint runs. With a part of the BGP repair taken out, its tests fail in `job-red3-shutdown`, `job-red3-ignored` and `job-red3-imported`.

| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | Kept with no command | `job-q9-kept` PASS; `TestMonitoredWindowKeepsAtEnd` |
| AC-2 | Rolled back at the loss limit | `job-q10-route-loss` PASS; `TestMonitoredWindowRevertsAtLossLimit` |
| AC-3 | An answer sets the count to zero | `TestMonitoredWindowAnswerResetsLosses`; `job-q3-settings` PASS |
| AC-4 | The last heartbeat decides | `TestMonitoredWindowSilentAtEnd`, `TestMonitoredWindowLateAnswerIsNotTheLast` |
| AC-5 | Refused with no heartbeat | `job-q4-refused` PASS, `job-u1-web-draft` PASS. Not OpenSSH itself |
| AC-6 | Refused from the router itself | `job-q4-refused` PASS; `TestMonitoredSessionFromRouterRefused` |
| AC-7 | The range of the seconds | `TestParseCommitMonitored`, `TestMonitoredPeriodLongerThanLossTime` |
| AC-8 | The router's settings with no restart | `job-q3-settings` PASS; `TestRouterHeartbeatFollowsReload` |
| AC-9 | The message line | `TestMessageLineShowsHeartbeat`; `job-q3-ze-ssh` PASS. The tests of `model_window_outcome_test.go` in `job-u16-cli`, and those of `cli_subsystem_window_end_test.go` in `job-u16-hub` |
| AC-10 | The question at quit | `job-q11-quit` PASS; `TestQuitQuestionDuringMonitoredCommit`, `TestQuitQuestionInLocalClient` |
| AC-11 | A killed client reverts at once | `job-q11-quit` PASS, which since ev-1 checks the reason of the rollback. Between two heartbeats: `TestMonitoredWindowConnectionClosedBetweenHeartbeats` in `job-u9-confirm` |
| AC-12 | Accept and abort from any session | `job-q7-other-session` PASS; `TestMonitoredWindowAcceptAndAbort` |
| AC-13 | Other writers are refused | `job-q7-other-session` PASS; `TestMonitoredWindowRefusesOthers`, `TestDaemonImportNamesTheOpenCommit` |
| AC-14 | A forced commit inside the window | `TestMonitoredWindowNesting` |
| AC-15 | A restart reverts | `job-q7-crash` PASS; `TestMonitoredWindowStopLeavesTheRecord` |
| AC-16 | A failed revert is never a keep | `TestMonitoredWindowRevertFailureIgnoresAnswers` |
| AC-17 | A record that cannot be removed | `TestMonitoredWindowKeepFailureRetries` |
| AC-18 | A Ze defect in the apply | `TestMonitoredCommitStoppedByADefectIsUndoneAtOnce` and the four tests beside it; `job-u7-cli` for the real store |
| AC-19 | Passes the risk gate, not the lockout | `job-q9-risk` and `job-q4-refused` PASS; `TestMonitoredOriginPassesRiskNotLockout` |
| AC-20 | The other commits are unchanged | `job-u1-grammar`, `job-u9-confirm` |
| AC-21 | A long command costs no loss | `job-q10-long-command` PASS, with a loss limit of 1 |
| AC-22 | Nothing counts during the apply | `TestMonitoredWindowCountsNothingDuringApply` |
| AC-23 | The pair that waits longer applies | `job-q3-operator-settings` PASS; `TestHeartbeatTakesPairWithLongerDetection` |
| AC-24 | A bad value on the operator's side | `TestOperatorHeartbeatSettings`, `TestAnnouncementOutOfRangeRefusesCommit`; `TestUnreadableConfigWarning`, `TestUnusableStoredConfigWarning` in `job-u18-sshclient`, `TestLocalConfigKind` in `job-u16-resolve`, `TestSettingsLoginWarningsSayTheCause` in `job-u16-localclient` |
| AC-25 | The idle timeout bounds the loss time | `job-q4-refused` PASS; `TestLossTimeBelowIdleTimeout` |
| AC-26 | A client that never answers | `TestMonitoredWindowSilentClient`, `TestHeartbeatAnswersThatAreNone` |
| AC-27 | A new login that is blocked | `job-q9-new-login-blocked` PASS; `TestMonitoredWindowNeedsNewLogin` |
| AC-28 | The new login, once, then closed | `TestClientLogsInAgain`; `job-q9-kept` PASS |
| AC-29 | A forced commit needs its own login | `TestForcedCommitNeedsItsOwnLogin` |
| AC-30 | 3 refused logins and no more | `TestClientStopsAfterRefusedLogins` |
| AC-31 | A late first answer | `TestMonitoredWindowCountsEachHeartbeatOnce` |
| AC-32 | The risk warning names the real owner | `job-u13-static`, `job-u15-bgp`, `job-u6-ospf`, `job-u6-isis`, `job-u5-iface`; `job-q15-risk` PASS; `job-nl-guest` PASS; `job-v1-vpp-fib-route-lookup` |
| AC-33 | An unknown owner warns | The same unit logs, and `TestSessionRouteForJudgesUnknownOwner` in `job-r1-pkg-plugin-rpc` |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `ze cli`, the route breaks | `test/plugin/commit-monitored-route-loss.ci` | Yes, `job-q10-route-loss`, and red in `job-red-intervals` |
| `ze cli`, a harmless change | `test/plugin/commit-monitored-kept.ci` | Yes, `job-q9-kept` |
| `ze cli`, new logins are dropped | `test/plugin/commit-monitored-new-login-blocked.ci` | Yes, `job-q9-new-login-blocked`, and red in `job-red-logins` |
| `ze ssh` | `test/plugin/commit-monitored-ze-ssh.ci` | Yes, `job-q3-ze-ssh` |
| A client that is not Ze's, and the web editor | `test/plugin/commit-monitored-refused.ci`, `test/web/commit-monitored-refused.wb` | Yes, `job-q4-refused` and `job-u1-web-draft` |
| `commit now` on the session's own route | `test/plugin/commit-monitored-risk.ci` | Yes, `job-q15-risk` |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | `TestClientAnswersHeartbeatOnly` |
| A-2 | confirmed | The one daemon caller that waits for a global request is `heartbeatSender.send` |
| A-3 | confirmed | `job-q10-route-loss`: the same session answers after the rollback |
| A-4 | confirmed | `job-q9-risk`, `job-q4-refused` |
| A-5 | confirmed | `TestClientLogsInAgain`, `job-q9-kept` |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| `docs/guide/config-editor.md`, "Commit Monitored" | `Window.judge`, `watch.answered`, `refusePeriod`, `refuseLossTime`, `MonitoredFor` and the other lines of the contract | Yes. "At once" for a closed connection is true with code-2 |
| `docs/architecture/ssh/README.md`, the order of the checks | `monitoredSession.Admit`, `admitClient` | Yes |
| `docs/architecture/config/transaction-protocol.md`, the limit of the coordinator | `reloadConfig`, `internal/component/plugin/server/reload.go` | Yes, read: the compensation and the running tree come after the coordinator |
| RFC behavior: No | No RFC row. `golang.org/x/crypto/ssh` implements RFC 4254 | Yes |
| Doctor check | `checkCommitStuck`, `internal/component/config/confirm/register_doctor_codes.go` | Yes. No runtime dependency is added |
