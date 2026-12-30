# Spec: commit-asks-about-implied-creation

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | cli, config |
| Priority | P2 |
| Subsystem | config-cli |
| Release reason | A commit that answers success can publish an entry that a colleague had only pending: empty, or without the colleague's settings. Nobody is asked. The editor promises that question, and it is a shipped feature |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Design tier | development tier |
| Implementation tier | development tier |
| Updated | 2026-12-30 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

**Provenance.** Found while closing the spec of the shared draft
(`config-draft-replay-marker`, commit 45f1300f07), by reading the code. On 2026-12-30
both cases were run on the unchanged code as session tests, and both are red: the
committed file holds `dummy x` in case 1 and `group fresh` in case 2. Neither case
leaves this spec.

**The problem.** You work in an entry that only a colleague's pending change makes. When
your commit would publish that entry, Ze promises to ask first
(`docs/architecture/config/change-file-structural-ops.md`, "A commit that did not
finish"). In two cases it does not ask.

**Case 1: a copy after a delete.** The entry `x` is not committed.

1. Marie types `set interface dummy x description test`, `set interface dummy x mtu 1400`
   and `save`.
2. You open the editor and see `x` in the shared draft. You type
   `delete interface dummy x mtu`, then `copy interface dummy x to y`.
3. Marie types `discard all`.
4. You type `commit now`.

Today the commit publishes `interface dummy x` and `interface dummy y`, both empty,
without a question. Without the `delete` in step 2, the commit is refused, because the
source of the copy is missing.

**Case 2: a list member inserted and deleted again.** The group `fresh` is not committed.

1. Marie types `set bgp group fresh session asn remote 65010` and `save`.
2. You open the editor. You type
   `insert bgp group fresh session community send standard first`, then
   `delete bgp group fresh session community send standard`.
3. You type `commit now`. Marie has neither committed nor discarded.

Today the commit publishes `bgp group fresh` without her setting, although you have
nothing left in it. It happens when the insert had to make the container of the list,
here `community`.

**The cause.** Ze records a creation by itself before a copy, and before an insert
whose container does not exist (a `create-source` line, `Implied` in the code). Two
things then go wrong:

- `typedChanges` in `internal/component/cli/editor_commit_stale.go` collects the changes
  that a commit asks about. It leaves out these creations, because another change of yours
  is taken to stand beside each one and to bring the question. It also leaves out
  deletions. In case 1 only a deletion stands beside the creation, and in case 2 a deletion
  of the member. So nothing brings the question, and the commit still runs the creation.
- In case 2 the creation has the mark that says the entry was a colleague's. In case 1 it
  has none. `changeBase` judges the entries around a path, and `x` is not around itself, so
  the record of `x` does not say whose `x` was.

**Goal.** No commit publishes an entry of a colleague's pending change, or one that somebody
removed from the configuration, because of a creation that Ze recorded by itself, unless the
operator confirmed it.

## Required Reading

### Architecture Docs
- [x] `docs/architecture/config/change-file-structural-ops.md` - "The shape" for the
  `create-source` line, "A commit that did not finish" for the questions of a commit
  → Constraint: a `create-source` line takes either mark, and the reader accepts a
  `^pending:` list that the entry of the line itself belongs to
- [ ] `docs/architecture/config/yang-config-design.md` - `## Design decisions`, the rows of
  2026-12-27 on the shared draft and on ambiguous changes
  → Constraint: when Ze cannot tell what the operator meant, it asks at commit or discard,
  never at `save`, and it never drops a change silently

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/cli/editor_commit_stale.go` - `typedChanges` skips a line with
  no value and an operation marked `Implied`. `missingAround` looks at the entries around a
  change. `settingsIn` does not list an implied creation
- [ ] `internal/component/cli/editor_commit_pending.go` - `askPending` words the question
  for settings, and has no words for an entry in which nothing is set
- [ ] `internal/component/cli/editor_implicit_create.go` - `creationRecord` gives the
  record the mark of `changeBase`. `sessionChangesUnder` counts a deleted setting as a
  change of the session, so a copy gets a creation record. `dropIdleSources` drops a
  creation that serves nothing, and an assignment or a deletion below it keeps it
- [ ] `internal/component/cli/editor_change_base.go` - `changeBase` judges the entries
  around a path, not the entry that the path names. `entryBase` judges one entry, and
  answers no mark for one that the session makes
- [ ] `internal/component/cli/editor_insert_entry.go` - `moveBase` already judges the
  moved entry itself with `entryBase`
- [ ] `internal/component/cli/editor_take_out.go` - `takeOut` is the only caller of
  `dropIdleSources`. A `delete` does not call it
- [ ] `internal/component/cli/editor_leaflist.go` - `writeThroughMemberOp` records the
  creation of a missing container, with the mark of the entry around it.
  `writeThroughDeleteMember` drops the insert and keeps that creation
- [ ] `internal/component/config/change_base.go` - `refuseOperationBase` judges a creation
  by its parent and its own name, so it accepts the list of the entry itself

**Behavior to preserve:**
- An entry that you made yourself with `set` asks nothing when you rename or copy it
- The questions and texts of a commit that exist today, for an entry in which you set
  something: still one question for one entry, with the same list and the same fix

**Behavior to change:**
- The two cases above

## Existing Mechanisms

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| The question about a missing entry | `internal/component/cli/editor_commit_stale.go` `askMissingEntries`, `typedChanges` | Asks about each entry that somebody else made, that the session set something in, and that is not committed | Extends: an implied creation with a mark is looked at too, after every typed change, so a typed change still words the question |
| The question about a colleague's pending entry | `internal/component/cli/editor_commit_pending.go` `askPending` | Names the colleague and lists the settings | Extends: words for an entry in which the session sets nothing |
| The mark of a creation | `internal/component/cli/editor_implicit_create.go` `creationRecord` | Records the mark of the entries around the created one | Extends: when the created entry itself is only a colleague's pending change, the mark names its list |
| The judgement of one entry | `internal/component/cli/editor_change_base.go` `entryBase`, as `moveBase` uses it | Says whose one entry is | Used as it is for the entry of a creation |
| The drop of an idle creation | `internal/component/cli/editor_implicit_create.go` `dropIdleSources` | A discard drops a creation that serves nothing any more | Used as it is. The `discard <entry>` that the question names takes the creation by its path (`takeOutPath`). This drop is for a narrower discard |
| The notice of a save | `internal/component/cli/editor_save_notice.go` `SaveNotice` | Tells which questions about a pending entry the next commit will ask | Used as it is: the new question is one of these |

## Design documents

Each row on a page of `internal/component/cli` that this fix does not reach says only
what is untouched.

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/config/change-file-structural-ops.md` | The shape | `// Design:` page of `editor_commit_stale.go` | "operator never asked for the entry itself, which decides the two cases below." | agrees | The word still decides both. The question lists no `create-source` line, because nobody typed it |
| `docs/architecture/config/change-file-structural-ops.md` | What a change was typed against | `// Design:` page of `editor_commit_stale.go` | "in an entry that only another session's pending change made" | agrees | The mark keeps this meaning. The creation of such an entry now has it as well, and the page says so in the same work |
| `docs/architecture/config/change-file-structural-ops.md` | A commit that did not finish | `// Design:` page of `editor_commit_stale.go` | "an entry you set something in is only a colleague's pending change (LIVE), or was one and is not committed (STALE)" | agrees | The same question, now also for an entry in which only Ze's own creation is left. The row is extended in the same work |
| `docs/architecture/config/change-file-structural-ops.md` | When the configuration moved under a change | `// Design:` page of `editor_commit_stale.go` | "and that is the only question about it." | agrees | An entry with an insert that does not fit gets no question about Ze's creation until that insert is gone (AC-7) |
| `docs/architecture/web-interface.md` | Design decisions | cli package | "The daemon's own web editor passes on the audit text of a discard" | agrees | No discard changes |
| `docs/architecture/web-interface.md` | Design decisions | cli package | "`discard session <id>` writes an audit row, forced or not" | agrees | No discard changes |
| `docs/architecture/ssh/fixit-bcrypt-hash-credential.md` | Design decisions | cli package | "A configuration that no parser reads is shown with what follows a secret keyword hidden" | agrees | No text is printed that was not printed before |
| `docs/architecture/fleet-interface.md` | Design decisions | cli package | "The proposed alarm defaults apply together." | agrees | Alarms are not touched |
| `docs/architecture/fleet-interface.md` | Design decisions | cli package | "Thomas chose the following rule for Resource high at reconnect." | agrees | Alarms are not touched |
| `docs/architecture/fleet-interface.md` | Design decisions | cli package | "When a critical alarm becomes visible again after its cause clears" | agrees | Alarms are not touched |
| `docs/architecture/fleet-interface.md` | Design decisions | cli package | "For Force complete on a staged rollout" | agrees | Rollouts are not touched |
| `docs/architecture/fleet-interface.md` | Design decisions | cli package | "Add the device Alarms tab" | agrees | No fleet page changes |
| `docs/architecture/fleet-interface.md` | Design decisions | cli package | "Do not build the fleet interface in ze by default" | agrees | No build tag changes |
| `docs/architecture/core-design.md` | Design decisions | cli package | "By default a long-lived stale route is to be withheld from every BGP neighbor that did not advertise LLGR" | agrees | No routing changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | cli package | "store the hash of the yang we pre-compiled" | agrees | No YANG or cache change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | cli package | "A fresh download generates the built-in YANG cache on its first build." | agrees | No generated file |
| `docs/architecture/config/yang-config-design.md` | Design decisions | cli package | "The interactive CLI and config editor follow shell key conventions" | agrees | No key binding changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | cli package | "The client module MUST NOT define X's settings itself." | agrees | No setting is defined |
| `docs/architecture/config/yang-config-design.md` | Design decisions | cli package | "Move them together with BGP BFD into BFD's compound-gated augment" | agrees | BFD leaves are data to the editor |
| `docs/architecture/config/yang-config-design.md` | Design decisions | cli package | "Standardize all BFD clients on the BGP form" | agrees | Grammar unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | cli package | "A session editor (SSH, attached console) offers adoption when it opens" | agrees | The offer is not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | cli package | "The adoption offer is by identity (account and origin)." | agrees | The offer is not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | cli package | "the one typing the same changes needs; a user whose profile refuses it is offered nothing" | agrees | No permission changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | cli package | "Only the sessions of the same user and the same origin are offered for adoption" | agrees | The offer is not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | cli package | "The config editor's session verbs are verb first" | agrees | No verb is added. The fix of the question names `commit now force` and `discard <path>`, which exist |
| `docs/architecture/config/yang-config-design.md` | Design decisions | cli package | "The allow and deny source lists of a service are checked by the service itself" | agrees | Outside the editor |
| `docs/architecture/config/yang-config-design.md` | Design decisions | cli package | "WireGuard, whose socket the kernel holds, offers the same allow and deny source lists" | agrees | Outside the editor |
| `docs/architecture/config/yang-config-design.md` | Design decisions | cli package | "is Ze's one named list of addresses and prefixes" | agrees | Groups are data to the editor |
| `docs/architecture/config/yang-config-design.md` | Design decisions | cli package | "Refuse the commit: a deny, drop or reject rule that names an empty address group" | agrees | Commit validation unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | cli package | "may stand alone in any address list and means nobody" | agrees | No value is interpreted |
| `docs/architecture/config/yang-config-design.md` | Design decisions | cli package | "is accepted and blocks nobody: writing" | agrees | Commit validation unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | cli package | "the group says nobody on purpose" | agrees | Commit validation unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | cli package | "and the firewall keeps none of its own" | agrees | No named set is touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | cli package | "An address group names each source of its members by the form of its entries" | agrees | No leaf name changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | cli package | "A list may name a defined empty group alongside other members." | agrees | Commit validation unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | cli package | "with `cidr`, `port-group` with `port`, `interface-group` with `interface`" | agrees | No list name changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | cli package | "Mixed-family groups with usable members remain valid." | agrees | Commit validation unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | cli package | "The longest matching prefix wins across service" | agrees | No matching rule changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | cli package | "Equal-length matches on both service lists deny access." | agrees | No matching rule changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | cli package | "A management access change that would lock out the committing session requires a confirmed commit" | agrees | The lockout check is not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | cli package | "Protect the entire `policy` root against data-plane pruning at startup." | agrees | Startup is not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | cli package | "Investigate chained set lookups and XFRM marks" | agrees | IPsec is not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | cli package | "An address group has at most one membership source" | agrees | Groups are data to the editor |
| `docs/architecture/config/yang-config-design.md` | Design decisions | cli package | "accepts HTTP and HTTPS without a scheme warning" | agrees | Nothing is fetched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | cli package | "modifier for the complement of membership" | agrees | Groups are data to the editor |
| `docs/architecture/config/yang-config-design.md` | Design decisions | cli package | "Refuse inversion on an empty placeholder" | agrees | Commit validation unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | cli package | "The 2026-12-12 row above is narrowed under the Linux" | agrees | Commit validation unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | cli package | "stay separate from unary `address-group`" | agrees | No group kind is touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | cli package | "as a 6th mutually exclusive firewall-augmented membership source" | agrees | Groups are data to the editor |
| `docs/architecture/config/yang-config-design.md` | Design decisions | cli package | "The two 2026-12-18 rows above are superseded where they add" | agrees | No list is named in code |
| `docs/architecture/config/yang-config-design.md` | Design decisions | cli package | "When the same YANG structure or type is needed in two places" | agrees | No YANG changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | cli package | "for the fixed MSS in firewall and policy routing rules" | agrees | No leaf is named |
| `docs/architecture/config/yang-config-design.md` | Design decisions | cli package | "Every service that contacts a configured server states the source address of its packets" | agrees | No service setting is added |
| `docs/architecture/config/yang-config-design.md` | Design decisions | cli package | "The source address of the row above is set on each server" | agrees | No service setting is added |
| `docs/architecture/config/yang-config-design.md` | Design decisions | cli package | "Ze has no built-in server." | agrees | Nothing is contacted |
| `docs/architecture/config/yang-config-design.md` | Design decisions | cli package | "An IPsec peer that Ze connects to follows the source address rule of a server" | agrees | IPsec is not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | cli package | "Completion lists the well-known public DNS servers" | agrees | No completion changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | cli package | "On a service that binds its own listeners" | agrees | No listener is touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | cli package | "startup never cuts or prunes" | agrees | Startup is not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | cli package | "The shared draft of the session editor keeps the full text of every saved change" | agrees | The draft is stored and rebuilt as before |
| `docs/architecture/config/yang-config-design.md` | Design decisions | cli package | "Pending changes carry no numbers" | agrees | The mark names a list, as it does on other lines, and no number |
| `docs/architecture/config/yang-config-design.md` | Design decisions | cli package | "When Ze cannot tell what the operator meant" | agrees | This is the ruling that the fix applies: the commit stops, names the entry and goes on only with `commit now force`. A save asks nothing, and nothing is dropped in silence |
| `docs/architecture/config/yang-config-design.md` | Design decisions | cli package | "An entry renamed, saved, and renamed again shows as two pending changes." | agrees | No rename changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | cli package | "When you delete an entry in which a colleague had saved an edit" | agrees | The colleague's edit stays pending here too, also after a forced commit |
| `docs/architecture/config/yang-config-design.md` | Design decisions | cli package | "clears a shared draft that Ze cannot read" | agrees | An unreadable draft is not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | cli package | "`discard force <path>` confirms a discard that Ze stopped." | agrees | No discard changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | cli package | "Refusing a resume because the two sessions touch the same entry" | agrees | A resume is not touched |
| `docs/architecture/web-interface.md` | Design decisions | cli package | "No default: refuse to start Looking Glass" | agrees | The looking glass has no editor |
| `docs/architecture/web-interface.md` | Design decisions | cli package | "Login form + session cookie" | agrees | Login unchanged |
| `docs/architecture/web-interface.md` | Design decisions | cli package | "Gate the JSON API under the same per-user authentication as HTML pages." | agrees | No route changes |
| `docs/architecture/web-interface.md` | Design decisions | cli package | "RBAC profile against the underlying show commands" | agrees | No permission changes |
| `docs/architecture/web-interface.md` | Design decisions | cli package | "A browser that presents no credential to the web UI" | agrees | Login unchanged |
| `docs/architecture/web-interface.md` | Design decisions | cli package | "The shared-secret authentication mode, and the leaf that holds its value" | agrees | No mode is named |
| `docs/architecture/web-interface.md` | Design decisions | cli package | "The looking glass is a public service that needs neither TLS nor authentication." | agrees | No listener changes |
| `docs/architecture/web-interface.md` | Design decisions | cli package | "The RFC 8522 API follows the same rule as the rest of the looking glass" | agrees | No listener changes |
| `docs/architecture/api/architecture.md` | Design decisions | cli package | "it keeps the line intact and places an inline" | agrees | Implied display unchanged |
| `docs/architecture/api/architecture.md` | Design decisions | cli package | "Everything on the bus is a participant named by its configuration path." | agrees | The bus is not touched |
| `docs/architecture/api/architecture.md` | Design decisions | cli package | "replaces the destinations its messages have by registration" | agrees | The bus is not touched |
| `docs/architecture/api/architecture.md` | Design decisions | cli package | "list limits who may address a participant" | agrees | The bus is not touched |
| `docs/architecture/api/architecture.md` | Design decisions | cli package | "The bus enforces them when it receives the message" | agrees | The bus is not touched |
| `docs/architecture/api/architecture.md` | Design decisions | cli package | "compile into one filter per participant" | agrees | The bus is not touched |
| `docs/architecture/api/architecture.md` | Design decisions | cli package | "The bus does not arbitrate between participants" | agrees | The bus is not touched |
| `docs/architecture/api/architecture.md` | Design decisions | cli package | "One display shows every registered default beside what the operator wrote" | agrees | The bus is not touched |
| `docs/architecture/api/architecture.md` | Design decisions | cli package | "Keep allowing plaintext gNMI on loopback" | agrees | No listener changes |
| `docs/architecture/api/architecture.md` | Design decisions | cli package | "REST, gRPC and gNMI give no access to a caller that did not log in" | agrees | No access changes |
| `docs/architecture/api/architecture.md` | Design decisions | cli package | "Route distribution that is not normal BGP distribution is controlled on the bus only" | agrees | No routing changes |
| `docs/architecture/api/architecture.md` | Design decisions | cli package | "goes to a destination peer on the direct rail" | agrees | No routing changes |
| `docs/architecture/api/architecture.md` | Design decisions | cli package | "The dissemination role graph is compiled once per input generation" | agrees | The bus is not touched |
| `docs/architecture/api/architecture.md` | Design decisions | cli package | "commits its recorded changes (delta against its starting configuration), never its whole candidate snapshot" | agrees | An API session asks nothing about colleagues, as before |
| `docs/architecture/config/syntax.md` | Design decisions | cli package | "The short form at the edge of the tree is a screen display only." | agrees | Printers unchanged |
| `docs/architecture/config/syntax.md` | Design decisions | cli package | "A list the printer groups into one multi-entry block" | agrees | Printers unchanged |
| `docs/architecture/config/syntax.md` | Design decisions | cli package | "A validation hint whose line is the line that opens a context" | agrees | Hints unchanged |
| `docs/architecture/config/syntax.md` | Design decisions | cli package | "A deactivated list entry never shares its key with another entry of the same list." | agrees | No key is created |
| `docs/architecture/config/syntax.md` | Design decisions | cli package | "refuses a config name the folder's store holds as a stored config" | agrees | Which file opens is unchanged |
| `docs/architecture/config/syntax.md` | Design decisions | cli package | "of a BGP peer, a group and a dynamic group holds" | agrees | No leaf changes |
| `docs/architecture/config/syntax.md` | Design decisions | cli package | "A BGP configuration where the address of a single peer is inside the" | agrees | Commit validation unchanged |
| `docs/architecture/config/syntax.md` | Design decisions | cli package | "A duplicate watchdog route, or a watchdog route of an address family Ze does not know" | agrees | Startup is not touched |
| `docs/architecture/config/environment.md` | Design decisions | cli package | "Every registered environment setting automatically exposes a matching GNU" | agrees | No environment setting |
| `docs/architecture/config/environment.md` | Design decisions | cli package | "Configuration settings remain in their own configuration blocks" | agrees | No setting |
| `docs/architecture/config/environment.md` | Design decisions | cli package | "The precedence order in the first 2026-12-24 row above is superseded" | agrees | No setting |
| `docs/architecture/config/environment.md` | Design decisions | cli package | "An environment-only bootstrap variable" | agrees | Which file opens is unchanged |
| `docs/architecture/config/environment.md` | Design decisions | cli package | "Syslog accepts hostnames as well as addresses" | agrees | Logging is not touched |
| `docs/architecture/config/environment.md` | Design decisions | cli package | "Logging configuration lives under" | agrees | Logging is not touched |
| `docs/architecture/config/environment.md` | Design decisions | cli package | "supports multiple syslog hosts" | agrees | Logging is not touched |
| `docs/architecture/hub-architecture.md` | Design decisions | cli package | "Start interfaces first, then configured SSH independently of BGP" | agrees | Startup is not touched |
| `docs/architecture/hub-architecture.md` | Design decisions | cli package | "Start eligible routing protocols in ascending order of configured" | agrees | Startup is not touched |
| `docs/architecture/hub-architecture.md` | Design decisions | cli package | "Start configured SSH without waiting for VPP firewall programming." | agrees | Startup is not touched |
| `docs/architecture/hub-architecture.md` | Design decisions | cli package | "Stagger eligible routing protocol starts by one second" | agrees | Startup is not touched |
| `docs/architecture/hub-architecture.md` | Design decisions | cli package | "govern configuration apply order on boot, recovery and live commits" | agrees | Apply order is not touched |
| `docs/architecture/hub-architecture.md` | Design decisions | cli package | "Order BGP in the routing configuration apply sequence by" | agrees | Apply order is not touched |
| `docs/architecture/api/commands.md` | Design decisions | cli package | "The pipe wins: a command path names the subject and stops" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | cli package | "A pipe operation works on the answer of the command before it." | agrees | No pipe changes |
| `docs/architecture/api/commands.md` | Design decisions | cli package | "When BGP graceful restart is enabled, reserve storage for its restart marker" | agrees | Another marker, in its own storage |
| `docs/architecture/api/commands.md` | Design decisions | cli package | "a record holding scalar keys beside a nested list renders" | agrees | No answer changes |
| `docs/architecture/api/commands.md` | Design decisions | cli package | "are retired into" | agrees | No show command changes |
| `docs/architecture/api/commands.md` | Design decisions | cli package | "are declarative through configuration editing and" | agrees | No interface command changes |
| `docs/architecture/api/commands.md` | Design decisions | cli package | "they change the machine's state directly, in place of the Unix commands" | agrees | No shell command changes |
| `docs/architecture/api/commands.md` | Design decisions | cli package | "Each operational subject owns one rich, logically nested data tree." | agrees | No show command changes |
| `docs/architecture/api/commands.md` | Design decisions | cli package | "are standard pipe commands across subjects" | agrees | No pipe changes |
| `docs/architecture/api/commands.md` | Design decisions | cli package | "fits the terminal horizontally" | agrees | No rendering changes |
| `docs/architecture/api/commands.md` | Design decisions | cli package | "Identity-keyed maps no longer exist in" | agrees | No answer changes |
| `docs/architecture/api/commands.md` | Design decisions | cli package | "Carry both fields with distinct meanings on all five commands" | agrees | No answer changes |
| `docs/architecture/api/commands.md` | Design decisions | cli package | "Uniform route payload shape and pipe lookup" | agrees | No answer changes |
| `docs/architecture/api/commands.md` | Design decisions | cli package | "keys declares one default selector" | agrees | No selector changes |
| `docs/architecture/api/commands.md` | Design decisions | cli package | "When the one word typed after a command names a view that command registers" | agrees | No dispatch changes |
| `docs/architecture/api/commands.md` | Design decisions | cli package | "is refused by the dispatcher with a problem, a why and a fix" | agrees | No dispatch changes. The question has the same three parts |
| `docs/architecture/api/commands.md` | Design decisions | cli package | "The type belongs to the command's key" | agrees | No selector changes |
| `docs/architecture/api/commands.md` | Design decisions | cli package | "the value is a registered BGP address-family name only" | agrees | No selector changes |
| `docs/architecture/api/commands.md` | Design decisions | cli package | "Before the first release Ze owes no backward compatibility to its own earlier command spellings." | agrees | No spelling is retired |
| `docs/architecture/api/commands.md` | Design decisions | cli package | "A command may not register a view" | agrees | No view is registered |
| `docs/architecture/api/commands.md` | Design decisions | cli package | "A configured object whose name is the word of a child command" | agrees | No command tree changes |
| `docs/architecture/api/commands.md` | Design decisions | cli package | "is an IP form and only an IP form" | agrees | No show command changes |
| `docs/architecture/api/commands.md` | Design decisions | cli package | "it narrows the command's own data, in the daemon or the plugin" | agrees | No pipe changes |
| `docs/architecture/api/commands.md` | Design decisions | cli package | "The BGP peers are their own subject" | agrees | No show command changes |
| `docs/architecture/api/commands.md` | Design decisions | cli package | "answers the peer rows themselves, a list, not the overview record" | agrees | No show command changes |
| `docs/architecture/api/commands.md` | Design decisions | cli package | "answers the BGP summary as the summary command of the other NOSes does" | agrees | No show command changes |
| `docs/architecture/api/commands.md` | Design decisions | cli package | "the state cell of each peer of" | agrees | No show command changes |
| `docs/architecture/api/commands.md` | Design decisions | cli package | "A transition row of" | agrees | No show command changes |
| `docs/architecture/api/commands.md` | Design decisions | cli package | "Every operational JSON key and every displayed CLI table heading is plain English" | agrees | No key or heading is added |
| `docs/architecture/api/commands.md` | Design decisions | cli package | "The key still accepts peer selectors" | agrees | No selector changes |
| `docs/architecture/api/commands.md` | Design decisions | cli package | "matching one remote IPv4 or IPv6 address" | agrees | No selector changes |
| `docs/architecture/api/commands.md` | Design decisions | cli package | "selects peers in remote AS 65001" | agrees | No selector changes |
| `docs/architecture/api/commands.md` | Design decisions | cli package | "selects a configured name only" | agrees | No selector changes |
| `docs/architecture/api/commands.md` | Design decisions | cli package | "A named commit holds announcements through its own action" | agrees | That commit holds routes, not configuration |
| `docs/architecture/storage-backends.md` | Design decisions | cli package | "Configuration restore uses the active saved filter records in an existing backup." | agrees | Restore is not touched |
| `docs/architecture/storage-backends.md` | Design decisions | cli package | "During a live configuration restore, stage the selected configuration with its filter inputs." | agrees | Restore is not touched |
| `docs/architecture/storage-backends.md` | Design decisions | cli package | "Keep the BGP graceful-restart marker beside the database" | agrees | No stored key is added |
| `docs/architecture/core-design.md` | Design decisions | cli package | "or that reads only what the Linux kernel sees of the traffic, while the interfaces run on VPP" | agrees | Commit validation unchanged |
| `docs/architecture/core-design.md` | Design decisions | cli package | "by one verdict that is the same at each" | agrees | Commit validation unchanged |
| `docs/architecture/core-design.md` | Design decisions | cli package | "The VPP firewall verifier, not a YANG annotation, decides whether" | agrees | Commit validation unchanged |
| `docs/architecture/core-design.md` | Design decisions | cli package | "Every data-plane selector names the plane it programs" | agrees | No backend is named |
| `docs/architecture/core-design.md` | Design decisions | cli package | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | No routing changes |
| `docs/architecture/core-design.md` | Design decisions | cli package | "next-hop intent exposed in two authoring forms" | agrees | No routing changes |
| `docs/architecture/core-design.md` | Design decisions | cli package | "are BGP engine steps compiled into" | agrees | No routing changes |
| `docs/architecture/core-design.md` | Design decisions | cli package | "use standard last-write-wins folding" | agrees | No routing changes |
| `docs/architecture/core-design.md` | Design decisions | cli package | "are refused on import chains at config load" | agrees | Commit validation unchanged |
| `docs/architecture/core-design.md` | Design decisions | cli package | "applies only to forwarded routes and preserves the originator-chosen next hop" | agrees | No routing changes |
| `docs/architecture/core-design.md` | Design decisions | cli package | "is published through one queryable implied-filter seam" | agrees | Implied display unchanged |
| `docs/architecture/core-design.md` | Design decisions | cli package | "Ze always starts." | agrees | Startup is not touched |
| `docs/architecture/core-design.md` | Design decisions | cli package | "is superseded for the start: ze starts, that feature stays off" | agrees | Startup is not touched |
| `docs/architecture/core-design.md` | Design decisions | cli package | "hold the boot: when one fails at boot, ze does not start in service" | agrees | Startup is not touched |
| `docs/architecture/core-design.md` | Design decisions | cli package | "Each plugin registers its own implied entry in" | agrees | No plugin is added |
| `docs/architecture/core-design.md` | Design decisions | cli package | "ze keeps only the management plane running" | agrees | Startup is not touched |
| `docs/architecture/core-design.md` | Design decisions | cli package | "Configuration apply order is independent of process startup." | agrees | Apply order is not touched |
| `docs/architecture/core-design.md` | Design decisions | cli package | "reaches the peers without the reactor lock" | agrees | The reactor is not touched |
| `docs/architecture/core-design.md` | Design decisions | cli package | "choose their peers under the lock, release it, and then write" | agrees | The reactor is not touched |
| `docs/architecture/core-design.md` | Design decisions | cli package | "An incomplete BGP peer definition, an undecodable peer family" | agrees | Startup is not touched |
| `docs/architecture/core-design.md` | Design decisions | cli package | "An accepted configuration commit retries every BGP neighbour" | agrees | What follows an accepted commit is unchanged |
| `docs/architecture/core-design.md` | Design decisions | cli package | "are leaf-lists, so the config editor adds, removes and places one member at a time" | agrees | Member edits keep their form |
| `docs/architecture/core-design.md` | Design decisions | cli package | "Table-0 MPLS ingress pushes flow through" | agrees | No routing changes |
| `docs/architecture/core-design.md` | Design decisions | cli package | "authorization profiles that `docs/guide/authorization.md` promises" | agrees | No permission changes |
| `docs/architecture/core-design.md` | Design decisions | cli package | "A BGP prefix-list entry may name an address group" | agrees | Entries are data to the editor |
| `docs/architecture/core-design.md` | Design decisions | cli package | "Ze accepts by default a second BGP session whose neighbor presents a router-id" | agrees | No session changes |
| `docs/architecture/core-design.md` | Design decisions | cli package | "left out because its configuration was refused" | agrees | Startup is not touched |
| `docs/architecture/core-design.md` | Design decisions | cli package | "a service that fails a post-parse check (other than a policy route) is still left out alone" | agrees | Startup is not touched |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | cli package | "starts each declared external program in query mode" | agrees | No program is started |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | cli package | "runs as one VRF-aware process serving all network instances" | agrees | No plugin process changes |
| `docs/architecture/api/process-protocol.md` | Design decisions | cli package | "Every engine operation names the message it carries or" | agrees | No engine operation is added |
| `docs/architecture/api/process-protocol.md` | Design decisions | cli package | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | No event is added |
| `docs/architecture/api/process-protocol.md` | Design decisions | cli package | "At boot, a plugin that only an optional dependency edge loads" | agrees | No plugin loading changes |
| `docs/architecture/api/process-protocol.md` | Design decisions | cli package | "Narrow exception to the 2026-11-23 bus-filter profile rule" | agrees | No grant is added |
| `docs/architecture/cli/command-completion.md` | Design decisions | cli package | "completes its value from that declaration" | agrees | No completion changes |
| `docs/architecture/fleet-config.md` | Design decisions | cli package | "A reload that changes the certificate a serving hub's managed listener presents" | agrees | Certificates are not touched |
| `docs/architecture/fleet-config.md` | Design decisions | cli package | "Allow first provisioning and later edits from the device" | agrees | Provisioning is not touched |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | cli package | "The token-position rule for operational commands stays unchanged." | agrees | No word is added |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | cli package | "The BGP Egress Peer Engineering and link-state exporter configuration paths are" | agrees | No configuration path changes |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- `commit now` in a session of the config editor

### Transformation Path
1. The edits of the session record operations in its change file, a creation that Ze adds
   by itself among them. When the created entry is only a colleague's pending change, the
   line now says so, also for the creations that a list with a moved entry records
   (`recordListCreations`). The entry itself is judged only when the path of the creation
   names a list entry. The creation of a container keeps the mark of the entry around it.
   The web editor shows no colleague's change, so it still records no such mark.
2. The commit collects its questions from those operations and the settings
   (`commitQuestions`). It looks at the typed changes first and then at each creation that
   Ze added. The first change that finds an entry words its question, and an entry has one.
   - For a creation with a `^pending:` mark, `missingAround` judges the created entry too,
     and not only the entries around it. With a digest it does not, because an entry inside
     a committed one can be the session's own.
   - A creation is passed over while an insert in the same entry does not fit
     (`lacksContainer`), because the commit asks about that insert already. When every such
     insert is discarded, the next commit asks about the entry.
3. With nothing to ask, it runs the operations on the committed configuration and
   publishes the result.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Change file to editor | The `create-source` line, whose form exists | Yes: the saved cases of `TestImpliedCreationOfCopySource` and `TestImpliedCreationOfDeletedMember` read it back |

### Changed-Wire Census

**Search evidence:** searched `create-source`, `ChangeFileCreateSourceToken` and
`StructuralOpCreateEntry` in `internal`, `cmd`, `pkg` and `test`. No wire changes its form.
The line takes a `^pending:` mark today (known writer: `writeThroughMemberOp`), and
`refuseOperationBase` in `internal/component/config/change_base.go` judges it by the parent
and the name of the created entry, so it already accepts the list of that entry. Only the
editor writes the line, and only the editor and `internal/component/config/change_file.go`
read it.

### Integration Points
- `creationRecord` in `internal/component/cli/editor_implicit_create.go`
- `typedChanges`, `missingAround` and `settingsQuestion` in `internal/component/cli/editor_commit_stale.go`
- `askPending` in `internal/component/cli/editor_commit_pending.go`

## Risks & Assumptions

| ID | Assumption / Risk | Basis / Early signal | Validation / Mitigation | Status |
|----|-------------------|----------------------|-------------------------|--------|
| A-1 | The creation of an entry that the session made itself gets no `^pending:` mark, so it asks nothing. One shape is marked: you made the entry, a colleague saved a setting in it, and you deleted yours. A `set` typed there gets the same mark today | `entryBase` answers nothing for an entry that the session makes | AC-4, also for a peer that you made in a group that you renamed, and the tests of copies that exist | confirmed |
| A-2 | A question about an entry in which you set something keeps its words. In case 1 with Marie still pending you set nothing, and the question about the copy gains the sentence that `x` is her pending change | The typed changes go first, and an entry is asked about once. `joinMoves` adds the sentence | The tests of commit questions that exist, unchanged | confirmed |
| A-3 | The `discard` that the new question names ends it. The fix of an older question can leave the creation, because the copy still needs it: the next commit then asks about the entry, where it published it in silence before | `takeOutPath`, `dropIdleSources` | AC-3, AC-7 | broken for an entry copied and then renamed: a second discard can be needed (Mistake Log). Confirmed for the rest |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `commit now` after case 1 | → | the questions of a commit | `test/editor/session/implied-creation-copy.et`, seen red on 2026-12-30 |
| `commit now` after case 2 | → | the questions of a commit | `test/editor/session/implied-creation-member.et`, seen red on 2026-12-30 |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Case 1, committed directly and staged, saved and not saved | The commit is refused with one question that names `interface dummy x`, says that it was another user's pending change and is not in the configuration, and gives both ways out. The committed configuration is as it was | Your pending changes, because nothing was committed |
| AC-2 | Case 2, the same forms | The commit is refused with one question that names `bgp group fresh` and Marie, and gives both ways out. The committed configuration is as it was, and Marie's setting is still pending for her | Your pending changes, because nothing was committed |
| AC-3 | The answer to either question | `commit now force` publishes the entry with no settings, and Marie's setting stays pending for her. `discard <entry>` leaves nothing of yours there, and the next commit does not publish the entry | After the force: `x` and `y`, or `fresh`, because you confirmed it |
| AC-7 | Marie saves a member in `bgp group fresh session community send`. You insert another member there and copy `fresh` to `other`. Marie discards | The commit is refused as today: one question for each insert that does not fit, yours in `fresh` and its copy in `other`, and none about Ze's creation of `fresh`. After the two `discard` commands that they name, the next commit is refused with one question about `bgp group fresh`, with both ways out | Your copy, because nothing was committed |
| AC-8 | The group `first` is committed and has no `community`. You insert a member there and delete it again. Somebody removes `first` from the configuration | The commit is refused with one question: `bgp group first` was removed while you were editing. The ways out are those of AC-3, and today the commit publishes the empty group in silence | Your pending changes, because nothing was committed |
| AC-4 | The same edits in an entry that you made yourself and that no colleague changed | The commit asks nothing, and publishes what it publishes today | None |
| AC-5 | You set a description in Marie's `x`, copy `x` to `y`, then delete your description. Marie discards | The commit is refused with one question about `x` | Your pending changes, because nothing was committed |
| AC-6 | Case 1, and you discard your deletion of `mtu` after the copy. Marie discards | The commit is refused with one question about `x` | Your copy, because nothing was committed |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestImpliedCreationOfCopySource` | AC-1, AC-3, AC-4, AC-5, AC-6 | red on the unchanged code, then green |
| `TestImpliedCreationOfDeletedMember` | AC-2, AC-3, AC-4 | red on the unchanged code, then green |
| `TestImpliedCreationBesideUnfittingInsert` | AC-7 | red on the unchanged code, then green |
| `TestImpliedCreationInRemovedGroup` | AC-8 | red on the unchanged code, then green |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `implied-creation-copy` | `test/editor/session/*.et` | Case 1 | red on the unchanged code, then green |
| `implied-creation-member` | `test/editor/session/*.et` | Case 2 | red on the unchanged code, then green |

## Subsystems changed
- `internal/component/cli` - the mark of a creation that Ze records, and the questions of a commit
- `test/editor` - the two session tests

### Documentation Update Checklist
- [x] `docs/architecture/config/change-file-structural-ops.md` - the mark of a
  `create-source` line, and the row and the bullets about a colleague's pending entry
- [x] `docs/guide/config-editor.md` - when a commit asks, and the fix it prints

## Design presentation

### What changes
- A commit now also asks when the only thing you have left in a colleague's uncommitted
  entry is a creation that Ze recorded by itself. For that, the record of such a creation
  says that the entry was a colleague's.

### Before and after
- **Before, case 1:** `commit now` answers success and publishes `interface dummy x` and
  `interface dummy y`, both empty.
- **After, case 1:** `commit now` is stopped: "interface dummy x was another user's pending
  change when you typed, and it is not in the configuration", with the fix "commit now
  force publishes interface dummy x with no settings, or discard interface dummy x drops
  your changes there and your copies of it". The discard of a source takes its copies, so
  the text says so when there is one.
- **Before, case 2:** `commit now` publishes `bgp group fresh` without Marie's setting.
- **After, case 2:** `commit now` is stopped: "bgp group fresh is a pending change of marie,
  and your commit would publish it with no settings, before theirs", with the same two ways
  out.
- **The same cause, in a committed group that somebody removed (AC-8).** Before, `commit
  now` brings the group back empty. After, it is stopped: "bgp group first was removed from
  the configuration while you were editing", with the same two ways out.
- **The same as before:** an entry that you made yourself asks nothing, and an entry in
  which you set something has the question it has today, word for word.

How it fits together:

```
copy, insert -> change file: create-source line, ^pending: mark (now also for the
                             entry itself)
                                |
commit now -> questions: 1. typed changes   2. creations of Ze (new)
                                |
              one question for each entry -> force | discard
```

### Alternatives set aside
- Drop the creation when the member is deleted (case 2). It needs a second rule beside the
  question, it does nothing for case 1, where the copy still needs its source, and it has to
  tell a saved creation from one that is not saved.
- Record no creation when only a deletion is in the entry (case 1). The copy would then be
  refused as one that does not fit. It misses AC-5, where the setting is deleted after the
  copy recorded the creation.
- Let the deletion beside the creation bring the question, because the deletion has the
  mark. It misses AC-6, where the deletion is discarded and the creation stays.

### Documents departed from
none

### Choices for Thomas
none: his ruling of 2026-12-27 on ambiguous changes gives the answer for both cases.

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- write the tests of both cases and run them on
   the unchanged code. A case whose test passes leaves this spec. Done for the session
   tests: both are red, so both cases stay.
2. **Phase: unit tests** -- write the unit tests of the test plan and see them red.
3. **Phase: fix** -- a creation of a colleague's entry has the mark, the commit looks at the
   marked creations, the question has words for an entry with no settings, and both pages
   say so.

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `guard-added-to-one-half-of-a-pair.md` | 2026-12-30 | a commit publishes a colleague's pending entry without asking |

## Known Limitations
- When you also delete the whole source after the copy, and the colleague discards it, the
  commit publishes your copy empty. The copy is an entry of yours, not of the colleague.

## Checklist

### Goal Gates (MUST pass)
- [x] Every AC row demonstrated
- [ ] The targeted tests pass, run in the main checkout by the main thread: `./le test unit pkg path ./internal/component/cli/` and `./le test functional editor`. Not met as written: `## Pre-Commit Verification`, "Test runs", names each red and why it is not of this work

### TDD
- [x] Tests written
- [x] Tests FAIL (`## Pre-Commit Verification`, "Test runs")
- [x] Tests PASS (`## Pre-Commit Verification`, "Test runs")

---

## Implementation Summary

### What Was Implemented
- `pendingEntryBase` in `internal/component/cli/editor_implicit_create.go`: the record of a
  creation that Ze adds by itself says that the entry was a colleague's pending change.
- `typedChanges`, `missingAround` and `askedInside` in
  `internal/component/cli/editor_commit_stale.go`: a commit looks at those creations after
  every typed change, and asks once about each entry.
- `settingsQuestion`, `droppedWith` and `copies` in the same file, and `askPending` in
  `internal/component/cli/editor_commit_pending.go`: words for an entry with no settings, and
  for the copies that a discard takes along.
- `takeContested` in `internal/component/cli/editor_commit_pending.go`: a setting that you
  deleted and the colleague set is part of the question about the entry.
- `deletionsOfLists` in `internal/component/cli/editor_commit.go`: both session commits and
  the API commit (`prepareDeltaCommit` in `editor_delta.go`) keep no record of a list whose
  last member is gone.

### Bugs Found/Fixed
- **What case 2 really did.** The Task section says that the commit published
  `bgp group fresh` without the colleague's setting. With exactly the steps written there it
  did not. `buildCommitMeta` kept a record of the deleted member, which was written as a
  `delete ... send` line. The set-format writer took that line for a child of the group, so
  the group itself was missing from the committed text, while the commit answered success.
  The first red of `implied-creation-member.et` matched `group fresh` inside that delete
  line. Deleting the whole list, its container or `session` instead did publish the group
  empty, so the case is real. Without `deletionsOfLists`, the forced commit would have
  promised a group and lost it. Tests: `TestImpliedCreationForcedPerDeletion`,
  `TestLastMemberDeletedLeavesNoRecord`.
- A setting of the colleague that you deleted gave a second question about the same entry
  (implied-1). Test: `TestImpliedCreationBesideContestedDeletion`.

### Documentation Updates
- `docs/architecture/config/change-file-structural-ops.md`: the mark of a `create-source`
  line (anchor `creationRecord, pendingEntryBase`), the new row of "A commit that did not
  finish", and the bullet "A creation that Ze recorded" (anchor `deletionsOfLists`).
- `docs/guide/config-editor.md`: when a commit asks, and the row of the `fix:` table.
- `./le doc check all`: result under "Documentation Verified".

The spec had no `### Public Pages` table. It is filled here.

| Surface | Page, or `none: <search run>` | What the change made wrong | Done |
|---------|-------------------------------|----------------------------|------|
| Feature declaration | none: `features/configuration.md` says that a commit that would undo a colleague's change asks first, and that stays right | nothing | read |
| User documentation | `docs/guide/config-editor.md` | the list of what a commit asks, and the table of fixes | updated |
| User documentation | none for `docs/guide/web-interface.md`: "Conflict Detection" names examples and sends the reader to the editor guide | nothing | read |
| User documentation | none for `docs/features/configuration.md`: it does not describe what a commit asks | nothing | read |
| Website-only | none: `grep` for "shared draft" and "commit now force" in `website` outside `changes/` finds no page | nothing | searched |
| Comparison | none: `grep` for "shared draft" and "colleague" in `docs/comparison.md`, `website/compare/nos.md` and `website/compare/bgp.md` finds nothing | nothing | searched |
| Wiki | `editor-workflow.md` | the new question is missing | next wiki sync |

### Deviations from Plan
- `deletionsOfLists` was not in the design. AC-3 cannot hold without it. It also corrects a
  commit with no colleague in it, and the API commit.
- A forced commit does take one thing from the colleague: a setting of theirs that you
  deleted. AC-2 and AC-3 have no such setting. The question names it, and the page has the
  exception. The design row about "their edit stays pending" speaks of an entry that you
  delete. Here you deleted the setting itself, and the question about that existed before.
- A-3 is broken for one shape (Mistake Log).

### Deliverables Checklist
The spec was approved without this table and without the security table below. The closing
agent wrote both.

| Deliverable | Verification | Result |
|-------------|--------------|--------|
| The mark on the record of a creation | read `creationRecord` and `pendingEntryBase` | done |
| The question, once for each entry | `TestImpliedCreationOfCopySource`, `TestImpliedCreationOfDeletedMember`, `TestImpliedCreationInRemovedGroup` | green |
| Both ways out do what they say | the force and discard cases of the same tests | green |
| Two tests in which two people type | `ls test/editor/session/implied-creation-*.et`, `et3.log` | both there, 2 of 2 green |
| Both pages | read against the code | done |

### Security Review Checklist

| Concern | Finding |
|---------|---------|
| A secret in a question | The settings are listed through `RenderPendingChanges`, which masks them. The new sentences hold paths and user names only |
| A path that somebody typed | Each one is parsed by `ParseEditPath` or `recordedAddress`, and an error stops the commit |
| A guard that fails open | `pendingEntryBase` answers no mark for a node that it cannot judge, and `changeBase` then judges the entries around it. `askedInside` passes over a creation only when another question refuses the same commit |
| A race between the question and the commit | `commitSession` and `commitSessionCandidate` ask again under the lock they publish with |
| Unbounded work | The new loops run over the operations and questions of one session |
| Permissions | No command, RPC or permission changes |

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| assumption | The Task section says that case 2 publishes the group empty | As written it lost the group from the committed text and answered success | `TestImpliedCreationOfDeletedMember` stayed red after the question was there (`green.log`) | `deletionsOfLists`, and the account above |
| assumption | A-3: the `discard` that the question names ends it | After a rename, a copy made under the former name stays, and the next commit asks about its source | Review run 1 (implied-2) | The page says so. No silent publication follows |
| approach | The question about the entry left out the colleague's setting that you deleted | The commit asked twice about one entry, and the page was wrong about what force takes | Review run 1 (implied-1) | `takeContested` answers both sides, and `askPending` words them |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Case 1 asks | Done | `creationRecord`, `typedChanges` | |
| Case 2 asks | Done | `typedChanges`, `missingAround` | |
| Nothing is published without the operator's confirmation | Done | `askMissingEntries` | The Known Limitation stands: a copy whose whole source you deleted is your own entry |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `TestImpliedCreationOfCopySource/force`, typed and saved, direct and staged; `implied-creation-copy.et` | |
| AC-2 | Done | `TestImpliedCreationOfDeletedMember/force`; `implied-creation-member.et` | |
| AC-3 | Done | the force and discard cases of both tests | |
| AC-4 | Done | the three cases of an own entry in `TestImpliedCreationOfCopySource`; `TestImpliedCreationOfDeletedMember/its_own_group` | |
| AC-5 | Done | `TestImpliedCreationOfCopySource/a_setting_deleted_after_the_copy` | |
| AC-6 | Done | `TestImpliedCreationOfCopySource/the_deletion_discarded_after_the_copy` | |
| AC-7 | Done | `TestImpliedCreationBesideUnfittingInsert` | |
| AC-8 | Done | `TestImpliedCreationInRemovedGroup` | |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| The four planned unit tests | Done | `internal/component/cli/editor_implied_creation_test.go` | Four more were added: `TestImpliedCreationOfMovedEntry`, `TestImpliedCreationBesideContestedDeletion`, `TestImpliedCreationForcedPerDeletion`, `TestLastMemberDeletedLeavesNoRecord` |
| `implied-creation-copy`, `implied-creation-member` | Done | `test/editor/session/` | |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/component/cli` | Done | six files and one new test file |
| `test/editor` | Done | two new tests |

### Audit Summary
- **Total items:** 3 requirements, 8 criteria, 6 planned tests
- **Done:** all
- **Partial:** none
- **Skipped:** none
- **Changed:** see Deviations

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| No commit publishes a colleague's pending entry because of a creation that Ze recorded, unless confirmed | functional test | `implied-creation-copy.et` and `implied-creation-member.et`: two people type, the commit is blocked, and the committed file has neither entry. Red on a build without the change (`et2.log`), green on a build with it (`et3.log`) |
| The same for an entry that somebody removed | unit test through `CommitSession` and the staged commit | `TestImpliedCreationInRemovedGroup`: red on the unchanged code (`red-unit-proof.log`), then green |
| The operator can confirm | unit test | The force cases publish the entry, and the colleague's setting stays pending |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| none | Every criterion is met | - |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/commit-asks-about-implied-creation-ceeb291e-39bb-4708-8ee4-05cc0689e4a0.md` |
| `./le spec review check` | OK: 9 code files, clean, hashes match |
| Rounds | 2 |
| Reviewer lenses used | Run 1, an independent reader: logic and wiring, edge cases, pages. Run 2, the closing agent, who did not write the code: the whole diff again, with logic, guards, removed behaviour, tests, pages, design documents, security and the Go style pass |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| implied-1 | ISSUE | With the colleague still pending, `delete` of their setting and `insert` of another entry of the list gave two questions about one entry, and the page said that all of the colleague's changes stay | `askPending` | `takeContested` answers both sides, `askPending` folds the deletion into the question, the page has the exception, `TestImpliedCreationBesideContestedDeletion` |

### Run 2
0 BLOCKER, 0 ISSUE. The pre-checks `./le repo check` and `./le test weakened check` name only
files of other work.

- implied-1: resolved. `takeContested` takes each such question out of the list and
  `askPending` names every deleted setting, in the problem and in what force takes. With no
  setting of yours, the fix names the entry, which takes the creation too. With two or more
  of yours it names the entry as well. `overlaps` keeps the pairs, so force takes what the
  question lists. Several deletions were read, not run: the test has one.
- implied-2, implied-3: NOTE, accepted. implied-5: resolved, the save notice is asserted.
- implied-4: NOTE, partly open. The comment of `takeContested` still has one long line.
- implied-6, NOTE, older than this work: you have exactly one setting in the entry and also
  deleted one of the colleague's. The fix names the `discard` of your setting only, so the
  next commit asks about the deletion. Nothing is published or lost in between.
- implied-7, NOTE, older than this work: a setting that you deactivated and the colleague set
  is worded "You both set". The list below it is right.
- implied-8, NOTE: no log shows `TestImpliedCreationBesideContestedDeletion` red. The text it
  asserts, "You deleted", is not in the package at HEAD, so it cannot pass there.

## Pre-Commit Verification

### Test runs
All logs are in `tmp/session/2026-12-30-115224/scratch/`. The main thread ran them on a Mac,
the unit tests without the race detector.

| Run | Result |
|-----|--------|
| New unit tests on the unchanged code | `red-unit-proof.log`: five red |
| The two tests about the lost group, before `deletionsOfLists` was complete | `probe.log`, `g2.log`: red |
| The whole `cli` package in four parts | `shard-*-full.log`: two red, `TestChangeViewUnderAPathPlacesTheHint` and `TestRootChangeViewKeepsTheHintOfAFoldedStatement`, which commit 2fac183fe4 lists as known reds of other work |
| `./le test functional editor` | `editor.log`: did not start, because this Mac lacks loopback addresses |
| The two new session tests | `et2.log`: both red on a build without the change. `et3.log`: both green on a build with it |
| `./le test editor --all` | `etall2.log`: 269 of 271. `insert-entry-commit.et` and `insert-entry-draft.et` are red at `expect=dirty:false`. The first fails at the same step on a build without this change, and so does the second (`ins-head.log`). No colleague is in them |
| Lint | `lint.log`: 0 issues, also for Linux |

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/component/cli/editor_implied_creation_test.go` | yes | `ls`: 18K |
| `test/editor/session/implied-creation-copy.et` | yes | `ls`: 1.9K |
| `test/editor/session/implied-creation-member.et` | yes | `ls`: 1.7K |
| `website/changes/fragments/commit-asks-about-implied-creation.md` | yes | written at closure |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1, AC-3, AC-4, AC-5, AC-6 | The source of a copy is asked about once, and an own entry is not | `TestImpliedCreationOfCopySource`, in the part I to R: not among its failures |
| AC-2, AC-3, AC-4 | The group is asked about, and the colleague keeps the setting | `TestImpliedCreationOfDeletedMember`, the same part; `implied-creation-member.et` in `et3.log` |
| AC-7 | An insert that does not fit is asked about first | `TestImpliedCreationBesideUnfittingInsert`, the same part |
| AC-8 | A removed group does not come back in silence | `TestImpliedCreationInRemovedGroup`, the same part |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `commit now` after case 1 | `test/editor/session/implied-creation-copy.et` | read: two sessions type, and the committed file and the question are checked |
| `commit now` after case 2 | `test/editor/session/implied-creation-member.et` | read: the same, and marie's setting is still in the draft |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | `entryBase` asks `sessionMakes` before it answers a pending mark. The three cases of an own entry, the peer in a renamed group among them, commit without a question |
| A-2 | confirmed | No existing test of a commit question was changed, and none of them is among the failures. `TestImpliedCreationOfCopySource/the_colleague_still_has_it` checks the added sentence |
| A-3 | broken | True for AC-3 and AC-7. After a rename, a copy made under the former name needs a second discard. The page says so |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| The mark of a `create-source` line names the list of the entry | `pendingEntryBase` | yes |
| Force leaves the colleague's changes pending, except a setting that you deleted | `askPending`, `takeContested`, `commitQuestions.overlaps` | yes |
| The question waits while another one is asked in the entry | `askedInside` | yes |
| The discard takes the copies made under the present name | `copies`, `droppedWith` | yes |
| `./le doc check all` | exit 1. None of its failures names a file of this change: they are in the generated site and command catalogue, and one `Captured:` line of another journal class | yes |
