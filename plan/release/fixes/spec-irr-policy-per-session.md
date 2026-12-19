# Spec: irr-policy-per-session

| Field | Value |
|-------|-------|
| Status | blocked |
| Scope | plugin |
| Priority | P1 |
| Subsystem | bgp |
| Release reason | IRR import filtering ships in the first release, and it enforces the wrong AS-SET on a session whenever two sessions of one AS name different sets. The filter then accepts prefixes the operator's configuration refuses. |
| RFC gaps | - |
| Depends | - |
| Phase | closure |
| Handoff | - |
| Design tier | development tier |
| Implementation tier | development tier |
| Updated | 2026-12-19 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

`bgp-filter-irr` keeps one AS-SET and one prefix list per remote AS number. An
AS number identifies a neighbor. It does not identify the policy that applies to
a session with that neighbor.

**Symptom, reproduced 2026-12-19.** Two peers of AS 65001 name AS-ONE and
AS-TWO, and both import through the reference of AS 65001. One of the two sets
is enforced on both sessions. The other session then has its own registered
prefix rejected and the first session's prefix accepted. Which set wins changes
from one configure to the next, because the peers are visited in Go map order:
eight configures of one unchanged configuration enforced AS-ONE on both
sessions five times and AS-TWO three times. The reproduction ran the real
configure, stored-list reader and evaluator. Its test is the first unit test of
the plan below.

**Second symptom.** The operator repeats the neighbor's AS number in the filter
reference (`bgp-filter-irr:65001`), an internal index the session already
determines.

**Goal.** Filter selection follows the session. The task Thomas gave on
2026-12-19 states:

1. `filters [ bgp-filter-irr ]` enforces the policy of the session being judged.
   The AS-SET is the peer's `session irr as-set`, else the group's, else the one
   PeeringDB registers for the remote AS, else the prefixes registered to the
   remote AS itself.
2. `filters [ bgp-filter-irr:AS-TEST ]` enforces that AS-SET. It needs no
   session setting and wins over the session setting and discovery for that
   filter reference. Hierarchical names such as `AS64500:AS-CUSTOMERS` work.
3. Sessions of one AS enforce different AS-SETs independently. Sessions of
   different AS numbers share one AS-SET's stored list.
4. An absent registration and a failed discovery stay distinguishable, and a
   failure never widens what is accepted.
5. `bgp-filter-irr:65001` is removed, with no warning and no transition, and
   every use of it in the repository is converted. Thomas, 2026-12-19: "NOT
   release do not need warning and shit - change the repo - be done !"

**Widened scope.** A member of a listen range outlives its sessions. Its AS
number, the prefixes the filter holds for it and the paths Graceful Restart
retains for it belong to one session. Each must have its own lifetime. If the
old AS or its routes carry over to a different AS, the next peer at the address is
refused for an AS no configuration names, or is judged and forwarded with the
routes of the peer before it. This spec therefore also carries the fixes in the
BGP reactor, in Graceful Restart and in the messages those two print that the
work met. AC-41 to AC-68 cover them. A separate-process filter also needs the
engine to accept its startup reply while a state read is still in flight (AC-20).

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/bgp/filter-irr.md` - the filter's design
  → Constraint: the evaluator reads one immutable snapshot, takes no lock and never waits
  → Constraint: a changed AS-SET starts from no list, so no UPDATE is judged by the replaced one
- [ ] `docs/architecture/irr-owner.md` - who fetches, stores and announces
  → Constraint: a consumer names what it enforces in its interest key and reads stored copies; it never fetches
- [ ] `docs/architecture/api/process-protocol.md` - "Filter Declaration", "Filter Insertion"
  → Constraint: a filter receives exactly the fields it declared it reads, session facts included
- [ ] `docs/plugin-development/protocol.md` - "The Route Fields of filter-update"
  → Decision: `peer-name` and `peer-group` are already fields any filter may declare
- [ ] `docs/guide/bgp-policy.md` - "A chain that names a plugin filter"
  → Constraint: the engine cuts a reference at its first colon, so a name may hold colons

**Key insights:**
- The engine already gives a filter the session's identity. The defect is in the plugin, which never asked for it.
- The dataset store is already keyed by AS-SET, and the interest key already carries AS-SETs and AS numbers side by side, so the `irr` plugin needs one small change: a binding made while PeeringDB was silent says so.
- Peer names are unique across the whole `bgp` block, and so are remote addresses, so a peer name identifies a configured session.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/bgp/plugins/filter_irr/filter_irr.go` - `configuredASNStates` keeps the first non-empty AS-SET it meets per AS; `handleFilterUpdate` takes the AS number out of the filter name and looks the list up by it; the peer is read only to hold a rejected prefix
- [ ] `internal/component/bgp/plugins/filter_irr/config.go` - `chainReferencesIRR` enrolls a peer when a chain of its levels names the plugin with a colon; a dynamic group's template is skipped
- [ ] `internal/component/bgp/plugins/filter_irr/stored.go` - the reader reads each AS-SET once per pass and shares the compiled list between the AS numbers of that pass
- [ ] `internal/component/bgp/plugins/filter_irr/readmit.go` - a held prefix records the AS number whose list rejected it
- [ ] `internal/component/bgp/plugins/filter_irr/command.go` - every row is per AS number; `show bgp irr check` answers from the first AS state that lists the peer
- [ ] `internal/component/bgp/plugins/filter_irr/doctor.go` - every finding is per AS number
- [ ] `internal/component/bgp/plugins/filter_irr/live_restore.go` - a restore prepares one state per AS number
- [ ] `internal/component/bgp/plugins/filter_irr/restore_inputs.go` - a restore capture refuses two AS-SETs under one AS
- [ ] `internal/component/bgp/configjson/traverse.go` - `ForEachPeer` ranges over Go maps, so the visit order is random
- [ ] `internal/component/bgp/config/peers.go` - an unqualified chain name must be a policy instance
- [ ] `internal/component/bgp/config/external_filters.go` - a qualified name is judged against the plugin's declaration
- [ ] `internal/component/bgp/config/redistribution.go` - `canonicalizeFilterRefs` rewrites a plain instance name to its dispatch form
- [ ] `internal/component/bgp/config/filter_reference_doctor.go` - reports every plugin filter reference, `bgp-filter-irr:65001` included, as an undefined filter
- [ ] `internal/component/bgp/policyview/session.go` - the session facts, answered from the peer the route came from
- [ ] `internal/component/bgp/policyview/register.go` - `peer-name` and `peer-group` are registered fields with writers
- [ ] `internal/component/bgp/policychain/external.go` - a plugin filter is sent its declared reads and nothing else
- [ ] `internal/plugins/irr/owner.go` - `discoverASN` binds the literal `AS<asn>` both when PeeringDB registers no set and when it did not answer with nothing bound

**Behavior to preserve:**
- A configuration with one AS-SET per AS number, converted to the bare form, enforces the same list as before.
- Fail closed on a missing or empty list, withdrawals kept, rejected prefixes held and asked for again by ROUTE-REFRESH.
- Lists survive a restart, and a start sends no query for a stored set.
- The evaluator's fast-path contract on both transports.
- The output fields of `show bgp irr`, its pipes and `show bgp irr check`: fields are added, none is renamed or removed.
- A peer that states an `as-set` and names no IRR filter has its list fetched, so `show bgp irr check` works as a dry run.

**Behavior to change:**
- A reference naming an AS number is refused like any other name the filter does not serve. Tests, configurations, demonstrations and pages move to the bare form. Changed tests keep their assertions and go through `ze-test-judge`.
- Policy selection moves from the AS number to the session and the reference.
- A chain may name the plugin alone, or name an AS-SET. The existing unit case "a bare ref cannot reach this plugin, so it does not enroll" states the old limit and is reversed, judged by `ze-test-judge`.
- Members of a dynamic group can be filtered by their own policy, through the bare form. Today every route of such a member is rejected unless a configured peer has its AS number.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Session facts as filter reads | `docs/plugin-development/protocol.md`, "The Route Fields of filter-update" | Any filter may declare `peer-name`, `peer-group` and the rest, and receives them internal or forked | extends: the IRR filter declares the two it needs. No new message member |
| Filter declarations, exact and by pattern | `internal/component/plugin/registry/filter_declaration.go` `FindDeclaredFilter` | An exact name wins over a pattern | extends: the plugin declares one exact name and one pattern |
| Chain name canonicalization | `internal/component/bgp/config/redistribution.go` `canonicalizeFilterRefs` | Rewrites a plain instance name to its dispatch form | extends: a compiled-in plugin named alone resolves to its filter named `default` unless a policy instance has that name. The suggested replacement for a refused name follows the same rule (AC-13, AC-27) |
| Stored datasets, pointers, bindings, interest | `docs/architecture/irr-owner.md`, "Stored keys and notices" | One dataset per AS-SET, shared by every consumer; interest names sets and AS numbers | extends: one member added to the binding, nothing re-keyed |
| Evaluator snapshot | `internal/component/bgp/plugins/filter_irr/filter_irr.go` `irrSnapshot`, `publishLocked` | One immutable value keyed by AS number | replaces the key: sessions, groups and named references point at shared dataset entries |
| Re-admission | `internal/component/bgp/plugins/filter_irr/readmit.go` `readmitter` | Holds rejected prefixes and asks for them again | extends: a held prefix records its session in place of the AS number |
| Config transaction and live restore | `internal/component/bgp/plugins/filter_irr/config_tx.go`, `live_restore.go` | Verify, apply, rollback, whole-snapshot swap | extends: the same paths carry the new state |
| BGP state events on the bus | `docs/architecture/api/json-format.md`, "State Events" | A plugin that receives `bgp:state` learns name, group, AS and address at up, and the down | does not apply to the IRR filter: `checkFilterOwnerStateRequirements` (`internal/component/bgp/config/bus_requirements.go`) refuses a peer whose chain names a plugin that receives state but whose bus lines withhold it, so declaring the receive would refuse configurations that load today. An up can also follow the first UPDATEs. Extended for the end of a session: a down says `negotiated-only` when its session exchanged its OPENs and never came up (AC-59) |
| Chain name completion and commit check | `internal/component/policy/reference_source.go` `filterReference`, `MustRegisterChainBuiltins` | Offers policy instances and names fixed at start, each accepted by the attachment's own check | extends: an attachment may supply names computed when Tab is pressed, so BGP offers the plugins whose registration holds a filter named `default` |
| Enrollment by `as-set` alone | `internal/component/bgp/plugins/filter_irr/config.go` `parseIRRConfig` | A peer that states an `as-set` and names no IRR filter has its list fetched, for a dry run with `show bgp irr check` | extends: the peer gets a policy with no reference, reported as not enforced |
| Filter insertion | `docs/architecture/api/process-protocol.md`, "Filter Insertion" | A plugin has its member placed where config needs it | does not apply: the operator names the filter, and nothing is auto-inserted |
| Filter variables | `internal/component/bgp/config/templated_chain.go` | `$remote_as` in a dynamic group's chain becomes the member's AS | extends the check before expansion. A plugin can declare that its names take no variables. Ze refuses any variable in its names at the peer, group or root where the chain was written (AC-13) |
| Reading the stored IRR lists | `docs/architecture/bgp/filter-irr.md`, "How the filter reads", `storeReader.run` | A worker reads all the lists and publishes the snapshot. A session can deliver its first UPDATE before the worker finishes | extends the ordinary start callback to wait for publication within its time limit. The worker continues if the wait expires (AC-20) |
| Startup over a socket | `docs/architecture/api/process-protocol.md`, "5-Stage Startup Protocol", `SendRuntimeReadyServing` | The engine serves state requests while it waits for `runtime-ready`. A blocked store can keep it from reading the plugin's answer | extends the existing reader. One worker per connection handles the state read or write. The engine can accept readiness while the worker finishes and still sends the state reply before admitting another request (AC-20) |
| Applied event emission | `docs/architecture/api/process-protocol.md`, "Engine to Plugin (Callbacks)"; `EmitEventApplied`, `OnEventSettlement` | A plugin emits an event and waits until each subscriber applied it. A subscriber with work that runs on answers for that work separately | extends: the engine emits applied events too, through `EmitEngineEventApplied`, with the same capture, waits and timeout |
| Retention cycle of Graceful Restart | `docs/guide/graceful-restart.md`, "Plugin Bindings"; the events `bgp-gr/retention` and `bgp-gr/validation-cleanup` | At each down `bgp-gr` says which families it retains. At the end of a cycle it has the other stores drop their copies with `validation-cleanup` | extends: adds `bgp-gr/retention-ended`, by which the engine ends a cycle early. `bgp-gr` answers it with the `validation-cleanup` those stores already apply (AC-57) |
| Purge of retained paths | `docs/architecture/behavior/peer-lifecycle.md`, "In-place import invalidation (RFC 8212 D-2)"; `purgeRetained`, `request bgp rib purge-stale` | When a commit removes the last import policy that accepts the routes of a peer with no session, `bgp-rib` deletes the stale paths of its address | extends: the end is announced before the purge, and the same two steps run when another AS takes the address (AC-41, AC-57) |
| Idle time of a dynamic member | `docs/architecture/behavior/peer-lifecycle.md`, "How long an idle dynamic member stays"; `scheduleDynamicPeerCleanup` | Each end of a session started a timer of one `connect-retry`, which removed the member unless it was Established at that moment, with the paths retained for it | extends: a member has one timer, from its creation or from the end of its last session. No timer runs while a session is Established, and the end of the idle time waits for the end of a retention (AC-42, AC-52, AC-54) |
| Rollback of dynamic groups | `internal/component/bgp/reactor/reactor_dynamic.go` `reconcileDynamicGroupsJournaled` | A refused commit puts the previous groups back | extends: it also removes the members built from the refused groups, and builds no member again (AC-55) |
| Parked changes and the replay fence | `docs/architecture/forward-congestion-pool.md`, "The replay fence"; `takeOverflowReleased` | Changes that arrive while a neighbor is sent its routes wait in the worker's overflow, and leave in the order they came when the hold ends | extends: the order also holds when the hold ends while the worker takes items out (AC-63) |
| Hidden commands of `bgp-rib` | `docs/architecture/plugin/rib-storage-design.md`; the command table in `internal/component/bgp/plugins/rib/rib_commands.go`, beside `request bgp rib query-selected` | The engine and other plugins ask `bgp-rib` through registered commands that no operator can type | extends: one command more, `request bgp rib query-retained <peer>`. At the end of an idle time the reactor asks how many stale routes `bgp-rib` holds for every owner at that address. `bgp-rib` counts and builds no row (AC-42) |
| Safety timer of `bgp-rib` | `docs/architecture/plugin/rib-storage-design.md`, where it describes the GR state of a peer; the commands that mark routes stale | Marking routes stale for a Restart Time arms a timer of that time plus a margin, which purges the routes when `bgp-gr` never does. The mark of the LLGR period carried no time and armed none | extends: each LLGR mark carries the original expiry of that family. `bgp-rib` can expire that family's stale routes even if `bgp-gr` stops. This leaves each conventional family's safety timer intact. The next connection inherits outstanding deadlines before it receives another stale mark (AC-66 to AC-68) |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `standards/rfc/short/rfc2918.md` | Compliance Checklist | the filter's README | "[RFC2918-4-1] [MUST] A BGP speaker may send a ROUTE-REFRESH message to its peer only if it has received the Route Refresh Capability from its peer. (§4)" | agrees | Re-admission still reads the negotiated capability before it asks, for the session that holds the prefix |
| `standards/rfc/short/rfc4724.md` | Compliance Checklist | the README of the Graceful Restart plugin | "[RFC4724-4.2-12] [MAY] In the event that it determines that its peer's forwarding state is not viable prior to the re-establishment of the session, the speaker MAY delete all the stale routes from the peer that it is retaining. (Section 4.2)" | agrees | Another AS at the address is another router, so nothing says that the departed one still forwards. Its stale paths go before the new session is up (AC-41, AC-57). `TestDepartedPathsPurgedBeforeAnotherASEstablishes`, `gr-dynamic-member-as-change.ci`, interop scenario `bgp-gr-dynamic-member-as-change-frr` |
| `standards/rfc/short/rfc9494.md` | Compliance Checklist | the README of the Graceful Restart plugin | "[RFC9494-4.2-1] [MUST] After the session goes down, and before the session is re- established, the stale routes for an AFI/SAFI MUST be retained. (§4.2)" | agrees | No idle time ends a retention: a member whose paths are retained, or about which `bgp-rib` gives no usable answer, stays (AC-42). `TestRetainedMemberOutlivesItsIdleTime` in the Restart Time and in the LLGR period, `TestUnansweredRetentionKeepsTheMember`, `gr-dynamic-member-idle`. Two changes end a retention early, and neither is an idle time: another AS at the address (RFC4724-4.2-12, above), and a commit after which no import policy accepts the peer's routes (RFC 8212) |
| `standards/rfc/short/rfc9494.md` | Compliance Checklist | the README of the Graceful Restart plugin | "[RFC9494-4.2-3] [MUST] If the timer for the Long-Lived Stale Time for a given AFI/SAFI expires before the session is re-established, the helper MUST delete all stale routes of that AFI/SAFI from the neighbor that it is retaining. (§4.2)" | agrees | The timer of `bgp-gr` deletes the routes, and the reactor has no timer of its own. Two cases leave `bgp-gr` with no timer. A refused end of a retention can have stopped them, so `bgp-rib` purges all the same (AC-58): `TestRetainedPurgeAfterARefusedEndLeavesNoLLGRPath`. And `bgp-gr` can stop or be restarted during the LLGR period, so `bgp-rib` arms its own timer from the deadline for each family in the LLGR mark (AC-66) |
| `standards/rfc/short/rfc9494.md` | Compliance Checklist | the README of the Graceful Restart plugin | "[RFC9494-4.2-7] [MUST NOT] However, in the case of consecutive restarts, the previously marked stale routes MUST NOT be deleted before the timer for the Long-Lived Stale Time expires. (§4.2)" | agrees | A second restart keeps the first deadline for that family. `TestLLGRMarkKeepsOriginalDeadline` (AC-66) |
| `docs/architecture/behavior/peer-lifecycle.md` | How long an idle dynamic member stays | `// Design:` page of the reactor | "re-established or their timers end them, so no idle time ends a retention. The" | agrees | AC-42. The page was corrected in this work: it removed an idle member with the paths retained for it |
| `docs/guide/graceful-restart.md` | When the engine ends a retention | `// Design:` page of the retention event | "When a plugin does not complete its cleanup, step 3 still runs, because `bgp-gr`" | agrees | AC-57 and AC-58. The section was written in this work |
| `docs/architecture/forward-congestion-pool.md` | The replay fence | `// Design:` page of the forward pool | "wait then still stays behind a held one that must be written before it, and the wake" | agrees | AC-63. The sentence was added in this work |
| `docs/architecture/bgp/filter-irr.md` | The decisions | `// Design:` page of the filter | "Fail closed on an empty result or an error." | agrees | A missing session, member, binding or list rejects. The opt-out is the operator's own line, not a failure |
| `docs/architecture/bgp/filter-irr.md` | The decisions | `// Design:` page of the filter | "A changed as-set starts from no list." | agrees | Kept per session: the new set accepts nothing until its list is read. While the commit applies the old list is asked too, and can only add a refusal |
| `docs/architecture/bgp/filter-irr.md` | The decisions | `// Design:` page of the filter | "**While a commit applies, every configuration in play must accept a route.**" | agrees | The page was corrected in this work: it said one configuration judges a route whole, which holds only when no commit is under way |
| `docs/architecture/bgp/filter-irr.md` | The decisions | `// Design:` page of the filter | "It needs no AS number and no variable, because the session decides." | agrees | The page was corrected in this work: it had the operator write `$remote_as`. The variable mechanism stays for other filters |
| `docs/architecture/bgp/filter-irr.md` | The decisions | `// Design:` page of the filter | "A listen range has policies and no peer." | agrees | The page was corrected in this work: it said a listen range contributes no stored reference. The group's own AS-SET is fetched at configure, and a member adds the set of its AS once it sends routes |
| `docs/architecture/bgp/filter-irr.md` | The decisions | `// Design:` page of the filter | "**Its filter names are declared.**" | agrees | The page was corrected in this work: the names are `default` and the AS-SET pattern, in place of the AS number pattern |
| `docs/architecture/bgp/filter-irr.md` | The decisions | `// Design:` page of the filter | "The filter declares the `prefix` and `withdrawn` reads, and the two" | agrees | The page was corrected in this work: it left out `peer-name` and `peer-group`, which name the session |
| `docs/architecture/bgp/filter-irr.md` | The decisions | `// Design:` page of the filter | "A session holds only when a list the filter follows stands behind one of its" | agrees | The page was corrected in this work: it said only an AS the configuration enrolls holds anything. A dynamic member holds too, and a reference with no dataset still holds nothing |
| `docs/architecture/bgp/filter-irr.md` | Facts | `// Design:` page of the filter | "RFC 2622 Section 5 states the form of an AS-SET name. "All as-set names start with prefix "as-"." "A hierarchical set name is a sequence of set names and AS numbers separated by colons ":"." "At least one component of such a name must be an actual set name (i.e. start with one of the prefixes above)." "All the set name components of an hierarchical name has to be of the same type." The example it gives is AS1:AS-CUSTOMERS." | agrees | "Names a reference takes" follows it and names the two Ze additions |
| `docs/architecture/api/process-protocol.md` | Engine to Plugin (Callbacks) | the filter | "Acknowledged whole-reload cleanup for Stage-1 `config-completion` owners" | agrees | The filter already declares it; the window of a commit closes on it |
| `docs/architecture/rib/unified-locrib.md` | Design decisions | the policy component | "external plugin which may need what the RIB need are out of scope ATM." | agrees | No address family is touched |
| `docs/architecture/irr-owner.md` | What a consumer reads | `// Design:` page of the owner | "Every name passes through `store.ASSetName` before a key is formed." | agrees | A set named in a chain passes through the same function as one named in the session |
| `docs/architecture/api/commands.md` | Design decisions | the filter's commands | "The pipe wins: a command path names the subject and stops" | agrees | The filter adds no command, and a row per policy is narrowed with the existing `limit` keys. The one command the work adds, `request bgp rib query-retained <peer>`, is hidden, and Ze refuses it when an operator types it |
| `docs/architecture/api/commands.md` | Design decisions | the filter's commands | "A pipe operation works on the answer of the command before it." | agrees | The declared operations keep their meaning over rows that are now per policy |
| `docs/architecture/api/commands.md` | Design decisions | the filter's commands | "Each operational subject owns one rich, logically nested data tree." | agrees | The session's policy is fields on `show bgp irr`; prefix lists stay lazy |
| `docs/architecture/api/commands.md` | Design decisions | the filter's commands | "are standard pipe commands across subjects. Server-side indexed narrowing uses" | agrees | `limit asn` and `limit peer` stay the two keys |
| `docs/architecture/api/commands.md` | Design decisions | the filter's commands | "Identity-keyed maps no longer exist in `show bgp*` or anywhere in Ze." | agrees | The answer stays a list of rows, each carrying its peers and AS number |
| `docs/architecture/api/commands.md` | Design decisions | the filter's commands | "Every command that has" | agrees | `peer` stays the default selector of `show bgp irr` |
| `docs/architecture/api/commands.md` | Design decisions | the filter's commands | "When the one word typed after a command names a view that command registers" | agrees | No view is added or renamed |
| `docs/architecture/api/commands.md` | Design decisions | the filter's commands | "A word left over after a command's declared grammar" | agrees | The filter's handlers still read no word of their own. The hidden command declares its one argument, the address of the peer, as a leaf |
| `docs/architecture/api/commands.md` | Design decisions | the filter's commands | "Every command declares, for each of its" | agrees | Both keys keep their declared value kinds |
| `docs/architecture/api/commands.md` | Design decisions | the filter's commands | "Before the first release Ze owes no backward compatibility to its own earlier command spellings." | agrees | It governs commands, and none changes spelling. The removed configuration reference follows the same rule by Thomas's order |
| `docs/architecture/api/commands.md` | Design decisions | the filter's commands | "A command may not register a view" | agrees | No view is registered |
| `docs/architecture/api/commands.md` | Design decisions | the filter's commands | "is pre-processing: it narrows the command's own data" | agrees | `limit` still selects policies before the answer is built |
| `docs/architecture/api/commands.md` | Design decisions | the filter's commands | "Every operational JSON key and every displayed CLI table heading is plain English" | agrees | The new keys are `filter`, `selected-by` and `reason`, and `stale-routes` in the answer of the hidden command |
| `docs/architecture/api/commands.md` | Design decisions | the filter's commands | "A configured object whose name is the word of a child command" | agrees | `show bgp irr check` keeps its one child, so no new name is hidden |
| `docs/architecture/api/commands.md` | Design decisions | the filter's commands | "field names across all five `show bgp` peer-row commands" | agrees | `show bgp irr` is not one of the five, and its `peers` list keeps its name |
| `docs/architecture/api/commands.md` | Design decisions | the filter's commands | "a record holding scalar keys beside a nested list renders its scalar key-value block above" | agrees | Rendering is untouched |
| `docs/architecture/api/commands.md` | Design decisions | the filter's commands | "fits the terminal horizontally" | agrees | Rendering is untouched |
| `docs/architecture/api/commands.md` | Design decisions | the filter's commands | "are retired into `show bgp`" | agrees | No peer command is touched |
| `docs/architecture/api/commands.md` | Design decisions | the filter's commands | "The BGP peers are their own subject" | agrees | No peer command is touched. Re-admission keeps reading `show bgp peer` |
| `docs/architecture/api/commands.md` | Design decisions | the filter's commands | "answers the peer rows themselves, a list, not the overview record" | agrees | Re-admission already reads that list |
| `docs/architecture/api/commands.md` | Design decisions | the filter's commands | "answers the BGP summary as the summary command of the other NOSes does" | agrees | The BGP summary is untouched |
| `docs/architecture/api/commands.md` | Design decisions | the filter's commands | "the state cell of each peer of" | agrees | The BGP summary is untouched |
| `docs/architecture/api/commands.md` | Design decisions | the filter's commands | "names the configured peer in `name`, not `peer`, as the peer rows do" | agrees | Peer history is untouched |
| `docs/architecture/api/commands.md` | Design decisions | the filter's commands | "The one word typed after `show bgp rib` is an IP form and only an IP form" | agrees | `show bgp rib` and `show rib` are untouched |
| `docs/architecture/api/commands.md` | Design decisions | the filter's commands | "Uniform route payload shape and pipe lookup" | agrees | No route row is touched |
| `docs/architecture/api/commands.md` | Design decisions | the filter's commands | "key has the BGP address family as its type" | agrees | No family key is touched |
| `docs/architecture/api/commands.md` | Design decisions | the filter's commands | "When BGP graceful restart is enabled, reserve storage for its restart marker" | agrees | The work changes when Ze stops keeping the paths of a neighbor. The marker of Ze's own restart is untouched |
| `docs/architecture/api/commands.md` | Design decisions | the filter's commands | "Interface admin state (`up`/`down`), MTU, MAC address" | agrees | No interface command is touched |
| `docs/architecture/api/commands.md` | Design decisions | the filter's commands | "The shell commands `ze interface up`, `down`, `mtu` and `mac` stay" | agrees | No interface command is touched |
| `docs/architecture/api/commands.md` | Design decisions | the filter's commands | "On `show bgp peer`, the default key is `name`." | agrees | Re-admission and doctor already use `show bgp peer \| limit name <peer>`. `show bgp irr` keeps its `limit peer` key, which is not the peer list |
| `docs/architecture/api/commands.md` | Design decisions | the filter's commands | "filter per the destination ip (ip)" | agrees | No `show bgp peer` limit key is changed by this work |
| `docs/architecture/api/process-protocol.md` | Design decisions | BGP config and the filter | "Every engine operation names the message it carries" | agrees | No engine operation is added, and the filter's declared messages do not change. `bgp-gr` declares that it receives `bgp-gr/retention-ended` |
| `docs/architecture/api/process-protocol.md` | Design decisions | BGP config and the filter | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | The queues are untouched. The engine waits until each subscriber applied `bgp-gr/retention-ended`, and a failure to apply is a refusal, never a dropped event |
| `docs/architecture/api/process-protocol.md` | Design decisions | BGP config and the filter | "At boot, a plugin that only an optional dependency edge loads" | agrees | The filter's dependencies do not change |
| `docs/architecture/api/process-protocol.md` | Design decisions | BGP config and the filter | "Narrow exception to the 2026-11-23 bus-filter profile rule" | agrees | No process grant is touched |
| `docs/architecture/api/process-protocol.md` | 5-Stage Startup Protocol | the plugin server and its socket reader | "the engine accepts its `runtime-ready` receipt while storage is busy" | agrees | The engine still waits for the receipt. A delayed state reply keeps its request ID until the engine sends it. `TestStartupReceiptDuringStateRead` (AC-20) |
| `docs/architecture/core-design.md` | Design decisions | BGP config | "Every automatic filter-chain member Ze inserts" | agrees | Nothing is inserted: the operator names the filter, so there is nothing implied to display |
| `docs/architecture/core-design.md` | Design decisions | BGP config | "Ze always starts." | agrees | It holds for additional services. A peer whose chain names a filter nothing serves is left out and reported, and ze runs the others. Such a chain at the `bgp` root stops the start |
| `docs/architecture/core-design.md` | Design decisions | BGP config | "The two rows of 2026-11-26 above hold for the additional services only." | agrees | The filter stays an essential service. A chain naming a filter it does not serve costs the peer or group that holds it its start, and ze its own only at the `bgp` root |
| `docs/architecture/core-design.md` | Design decisions | BGP config | "Keep existing plugin failure handling." | agrees | Unchanged |
| `docs/architecture/core-design.md` | Design decisions | BGP config | "An incomplete BGP peer definition, an undecodable peer family or a dynamic group" | agrees | Peer definitions are untouched |
| `docs/architecture/core-design.md` | Design decisions | BGP config | "An accepted configuration commit retries every BGP neighbour" | agrees | A changed AS-SET or reference applies live and keeps the session. A rolled back commit ends only the members built from the refused groups, and a member from before it keeps its session (AC-55) |
| `docs/architecture/core-design.md` | Design decisions | BGP config | "Each plugin registers its own implied entry in `plugin { mandatory { } }`." | agrees | Unchanged; the last decision on plugin failure supersedes it |
| `docs/architecture/core-design.md` | Design decisions | BGP config | "When a plugin whose `mandatory` value is `yes` fails at boot" | agrees | Unchanged; the last decision on plugin failure supersedes it |
| `docs/architecture/core-design.md` | Design decisions | BGP config | "A BGP prefix-list entry may name an address group" | agrees | Prefix lists of the policy root are untouched |
| `docs/architecture/core-design.md` | Design decisions | BGP config | "reaches the peers without the reactor lock" | agrees | The work changes the end of a session, the idle time and the removal of a member, and not the subscriber: it still reads the published peer list. The removals go through the functions that replace that list |
| `docs/architecture/core-design.md` | Design decisions | BGP config | "The two reactor commands that write to a peer's session under the reactor lock" | agrees | Re-admission calls the refresh command as it does today |
| `docs/architecture/core-design.md` | Design decisions | BGP config | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | Export chains are untouched |
| `docs/architecture/core-design.md` | Design decisions | BGP config | "Egress export chains configure next-hop rewriting through one underlying" | agrees | Export chains are untouched |
| `docs/architecture/core-design.md` | Design decisions | BGP config | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps" | agrees | The built-in names are judged before a plugin name, as today |
| `docs/architecture/core-design.md` | Design decisions | BGP config | "Within an export chain, explicit next-hop sets" | agrees | Export chains are untouched |
| `docs/architecture/core-design.md` | Design decisions | BGP config | "Explicit next-hop addresses in" | agrees | Policy statements are untouched |
| `docs/architecture/core-design.md` | Design decisions | BGP config | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes" | agrees | Export chains are untouched |
| `docs/architecture/core-design.md` | Design decisions | BGP config | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | The filter programs no data plane |
| `docs/architecture/core-design.md` | Design decisions | BGP config | "A configuration that holds such a mismatch is refused at daemon start" | agrees | The filter programs no data plane |
| `docs/architecture/core-design.md` | Design decisions | BGP config | "The rule of 2026-11-23 above, that a configuration which holds a feature" | agrees | The filter programs no data plane |
| `docs/architecture/core-design.md` | Design decisions | BGP config | "The VPP firewall verifier, not a YANG annotation" | agrees | No firewall code is touched |
| `docs/architecture/core-design.md` | Design decisions | BGP config | "Every data-plane selector names the plane it programs" | agrees | No backend selector is touched |
| `docs/architecture/core-design.md` | Design decisions | BGP config | "A firewall term's `source-address` and `destination-address` are leaf-lists" | agrees | No firewall term is touched |
| `docs/architecture/core-design.md` | Design decisions | BGP config | "Table-0 MPLS ingress pushes flow through" | agrees | MPLS is untouched |
| `docs/architecture/core-design.md` | Design decisions | BGP config | "Ze provides the built-in `admin` and `read-only` authorization profiles" | agrees | Authorization is untouched |
| `docs/architecture/config/syntax.md` | Design decisions | BGP config | "The short form at the edge of the tree is a screen display only." | agrees | Printing is untouched. A chain prints the name the operator wrote |
| `docs/architecture/config/syntax.md` | Design decisions | BGP config | "A list the printer groups into one multi-entry block" | agrees | Printing is untouched |
| `docs/architecture/config/syntax.md` | Design decisions | BGP config | "A validation hint whose line is the line that opens a context" | agrees | Hint placement is untouched |
| `docs/architecture/config/syntax.md` | Design decisions | BGP config | "A deactivated list entry never shares its key with another entry of the same list." | agrees | List keys are untouched |
| `docs/architecture/config/syntax.md` | Design decisions | BGP config | "refuses a config name the folder's store holds as a stored config" | agrees | The editor's file mode is untouched |
| `docs/architecture/config/syntax.md` | Design decisions | BGP config | "`connection md5` of a BGP peer, a group and a dynamic group holds `password` alone." | agrees | Connection settings are untouched |
| `docs/architecture/route-selection.md` | Design decisions | BGP config | "The BGP RIB resolves next hops against directly connected networks" | agrees | Next-hop resolution is untouched |
| `docs/architecture/update-building.md` | Design decisions | BGP config | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission" | agrees | No UPDATE is built |
| `docs/architecture/update-building.md` | Design decisions | BGP config | "A condition-flip rebuild of a direct row" | agrees | No UPDATE is built |
| `docs/architecture/api/architecture.md` | Design decisions | BGP config | "it keeps the line intact and places an inline" | agrees | Nothing is inserted into the operator's list |
| `docs/architecture/api/architecture.md` | Design decisions | BGP config | "Everything on the bus is a participant named by its configuration path." | agrees | The filter's registered messages do not change. `bgp-gr` registers one more message it receives, and `bgp-rib` one more command it answers |
| `docs/architecture/api/architecture.md` | Design decisions | BGP config | "list written on a participant replaces the destinations its messages have by registration" | agrees | Bus rules are untouched |
| `docs/architecture/api/architecture.md` | Design decisions | BGP config | "list limits who may address a participant." | agrees | Bus rules are untouched |
| `docs/architecture/api/architecture.md` | Design decisions | BGP config | "A send and a receive allow-list of message names" | agrees | Bus rules are untouched |
| `docs/architecture/api/architecture.md` | Design decisions | BGP config | "compile into one filter per participant." | agrees | Bus rules are untouched |
| `docs/architecture/api/architecture.md` | Design decisions | BGP config | "The bus does not arbitrate between participants" | agrees | Bus rules are untouched |
| `docs/architecture/api/architecture.md` | Design decisions | BGP config | "One display shows every registered default beside what the operator wrote" | agrees | The display reads registrations, so it shows the message `bgp-gr` now receives |
| `docs/architecture/api/architecture.md` | Design decisions | BGP config | "Keep allowing plaintext gNMI on loopback" | agrees | gNMI is untouched |
| `docs/architecture/api/architecture.md` | Design decisions | BGP config | "Route distribution that is not normal BGP distribution is controlled on the bus only" | agrees | No distribution setting is added |
| `docs/architecture/api/architecture.md` | Design decisions | BGP config | "An origin NLRI that carries an explicit `path-information`" | agrees | Origination is untouched |
| `docs/architecture/api/architecture.md` | Design decisions | BGP config | "The dissemination role graph is compiled once per input generation" | agrees | A change of AS at a member's address publishes the graph again only when the published node of the member holds facts of the departed AS. `TestDepartedASPublishesTheGraphOnlyWhenItHeldIt`. The message `bgp-gr` now receives is one more registered input of the graph, and no session adds one |
| `docs/architecture/api/architecture.md` | Design decisions | BGP config | "An API config session (REST, gRPC, gNMI) commits its recorded changes" | agrees | Config sessions are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | BGP config | "The settings a client gives feature X" | agrees | `session irr` stays defined by the filter's own module, and config load never reads it |
| `docs/architecture/config/yang-config-design.md` | Design decisions | BGP config | "we should use/store the hash of the yang we pre-compiled" | agrees | A description change regenerates the cache as any YANG change does |
| `docs/architecture/config/yang-config-design.md` | Design decisions | BGP config | "A fresh download generates the built-in YANG cache on its first build." | agrees | No generated file is committed |
| `docs/architecture/config/yang-config-design.md` | Design decisions | BGP config | "The interactive CLI and config editor follow shell key conventions" | agrees | Editor keys are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | BGP config | "Move them together with BGP BFD into BFD's compound-gated augment" | agrees | BFD is untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | BGP config | "BFD client grammar across BGP, OSPFv2/OSPFv3, and static routes" | agrees | BFD is untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | BGP config | "A session editor (SSH, attached console) offers adoption when it opens" | agrees | Editor sessions are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | BGP config | "The adoption offer is by identity (account and origin)." | agrees | Editor sessions are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | BGP config | "Adopting requires the `config set` permission" | agrees | Editor sessions are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | BGP config | "Only the sessions of the same user and the same origin are offered for adoption" | agrees | Editor sessions are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | BGP config | "The config editor's session verbs are verb first" | agrees | Editor sessions are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | BGP config | "The allow and deny source lists of a service are checked by the service itself" | agrees | Service source lists are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | BGP config | "WireGuard, whose socket the kernel holds" | agrees | WireGuard is untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | BGP config | "is Ze's one named list of addresses and prefixes." | agrees | An AS-SET is a registry name resolved to a stored list, not an operator's address list |
| `docs/architecture/config/yang-config-design.md` | Design decisions | BGP config | "Refuse the commit: a deny, drop or reject rule that names an empty address group" | agrees | Address groups are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | BGP config | "One keyword, `none`, may stand alone in any address list" | agrees | Address groups are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | BGP config | "A deny, drop or reject rule whose own address list is the literal" | agrees | Address groups are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | BGP config | "is superseded where it refuses a blocking rule naming a group that holds `none`" | agrees | Address groups are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | BGP config | "Every named definition a config references by `@name` lives under `policy`" | agrees | No named definition is added |
| `docs/architecture/config/yang-config-design.md` | Design decisions | BGP config | "An address group names each source of its members by the form of its entries" | agrees | Address groups are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | BGP config | "A list may name a defined empty group alongside other members." | agrees | Address groups are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | BGP config | "Keep `address-group` with `cidr`, `port-group` with `port`" | agrees | Policy groups are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | BGP config | "A nonempty group with no address of the table’s family is refused" | agrees | Address groups are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | BGP config | "The longest matching prefix wins across service" | agrees | Service source lists are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | BGP config | "Equal-length matches on both service lists deny access." | agrees | Service source lists are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | BGP config | "A management access change that would lock out the committing session" | agrees | Management access is untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | BGP config | "Protect the entire `policy` root against data-plane pruning at startup." | agrees | The policy root is untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | BGP config | "Investigate chained set lookups and XFRM marks" | agrees | IPsec is untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | BGP config | "An address group has at most one membership source among" | agrees | Address groups are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | BGP config | "An address group `url` accepts HTTP and HTTPS without a scheme warning." | agrees | Address groups are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | BGP config | "Use the group-level `invert yes` modifier for the complement of membership." | agrees | Address groups are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | BGP config | "Refuse inversion on an empty placeholder or explicit `none`." | agrees | Address groups are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | BGP config | "is narrowed under the Linux `nf_tables` limit" | agrees | Address groups are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | BGP config | "Correlated `(source, destination)` 2-tuples stay separate" | agrees | Address pair groups are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | BGP config | "as a 6th mutually exclusive firewall-augmented membership source" | agrees | Address groups are untouched |
| `docs/architecture/meta/role.md` | Design decisions | BGP config | "Follow the RFC, BIRD and FRR for a private-ASN OTC at the Internet edge" | agrees | The OTC attribute is untouched |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | BGP config | "The RIB owes no order between different prefixes it sends together" | agrees | The new functional tests compare sets of prefixes, never their order. AC-63 keeps the order of one prefix, which the decision still owes |
| `docs/architecture/hub-architecture.md` | Design decisions | BGP config | "Start interfaces first, then configured SSH independently of BGP" | agrees | Start order is untouched |
| `docs/architecture/hub-architecture.md` | Design decisions | BGP config | "Start eligible routing protocols in ascending order of configured" | agrees | Start order is untouched |
| `docs/architecture/hub-architecture.md` | Design decisions | BGP config | "Start configured SSH without waiting for VPP firewall programming." | agrees | Start order is untouched |
| `docs/architecture/hub-architecture.md` | Design decisions | BGP config | "Stagger eligible routing protocol starts by one second" | agrees | Start order is untouched |
| `docs/architecture/hub-architecture.md` | Design decisions | BGP config | "The three ordering decisions of 2026-12-13 govern configuration apply order" | agrees | Apply order is untouched |
| `docs/architecture/hub-architecture.md` | Design decisions | BGP config | "Order BGP in the routing configuration apply sequence by" | agrees | Apply order is untouched |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | BGP config | "With no daemon running, a command that parses a config starts each declared external program in query mode" | agrees | A plugin named alone is resolved from the compiled-in registration, which an offline command holds |
| `docs/guide/graceful-restart.md` | Design decisions | BGP config | "use symmetric `short-lived` and `long-lived` containers" | agrees | The work changes when a retention ends. It adds and changes no configuration |
| `docs/guide/graceful-restart.md` | Design decisions | BGP config | "Preserve LLGR_STALE on every further advertisement" | agrees | The end of a retention withdraws the paths. It advertises none of them again, so no community is removed |
| `docs/guide/graceful-restart.md` | Design decisions | BGP config | "Toward an IBGP neighbour without LLGR" | agrees | The egress filter of Graceful Restart, which adds NO_EXPORT, is untouched |
| `docs/architecture/storage-backends.md` | Design decisions | BGP config | "Configuration restore uses the active saved filter records in an existing backup." | agrees | Every set a session enforces is captured, two sets of one AS included; a missing record still refuses |
| `docs/architecture/storage-backends.md` | Design decisions | BGP config | "During a live configuration restore, stage the selected configuration with its filter inputs." | agrees | The prepared snapshot carries the session policies and swaps whole |
| `docs/architecture/storage-backends.md` | Design decisions | BGP config | "Keep the BGP graceful-restart marker beside the database" | agrees | The marker is untouched |
| `docs/architecture/cli/command-completion.md` | Design decisions | the owner's commands | "key that declares a value check completes its value from that declaration" | agrees | The `limit` keys keep their declarations |
| `docs/architecture/address-group-owner.md` | Design decisions | the shared dataset code | "Replace `firewall domain-group` with an address group" | agrees | Address groups are untouched |
| `docs/architecture/address-group-owner.md` | Design decisions | the shared dataset code | "Move the bounded change log for sourced address groups" | agrees | Address groups are untouched |
| `docs/architecture/resolve.md` | Design decisions | the IRR client | "Ze itself never reads or uses `resolv.conf` on any platform" | agrees | Name resolution is untouched |
| `docs/architecture/le-tooling.md` | Design decisions | the demonstration tool | "For Codex CLI, use the in-process adapter and verified reads." | agrees | Agent hooks are untouched |
| `docs/architecture/testing/interop.md` | Design decisions | the demonstration tool | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires" | agrees | The BGP suite gains one scenario, which declares no kernel capability |
| `docs/architecture/testing/interop.md` | Design decisions | the demonstration tool | "End the historical 4.2 api-flow comparison when the first route has been added back" | agrees | The ExaBGP comparison is untouched |
| `docs/architecture/testing/interop.md` | Design decisions | the demonstration tool | "Repair the scoped VPN helper startup race in spec #4." | agrees | The VPN helper is untouched |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | the reactor | "Record the exact count, latest reason and time for each peer and route refusal class." | agrees | The refusal record is untouched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | the reactor | "answers a route refresh the way ExaBGP does" | agrees | What a refresh sends again is untouched. AC-63 orders the changes parked while it runs |
| `docs/architecture/exabgp-bridge.md` | Design decisions | the reactor | "Use the 5.0 format for API 4 neighbor inspection." | agrees | The bridge is untouched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | the reactor | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper" | agrees | The bridge is untouched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | the reactor | "The routes of a migrated ExaBGP script skip the RIB" | agrees | The `rib` switches are untouched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | the reactor | "ExaBGP wrapper endpoints request `base64`" | agrees | UPDATE delivery is untouched. `negotiated-only` is a member of the JSON state event |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | the reactor | "Ze excludes BGP route-flap dampening (RFC 2439), including opt-in support." | agrees | No dampening is added. The idle time of a member suppresses no route |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | the reactor | "Interface and neighbor change re-advertisement runs the first flip immediately" | agrees | Re-advertisement is untouched |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | the reactor | "The unit of an interface or neighbor change re-advertisement is the candidate family" | agrees | Re-advertisement is untouched |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | the reactor | "A peer's link scope is published by the watch fan-out" | agrees | The link scope is untouched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | the state event format | "An install of Ze that is not a package lives under /usr/local" | agrees | No installed file moves |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | the state event format | "The launcher runs the latest installed version" | agrees | The launcher is untouched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | the state event format | "The systemd unit that ze install systemd writes runs the launcher." | agrees | The service unit is untouched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | the state event format | "Old versions are kept: installing a version removes no other." | agrees | Install and uninstall are untouched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | the state event format | "The version commands take the spelling the CLI grammar requires" | agrees | No version command is touched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | the state event format | "There is no install.sh." | agrees | No release artifact changes |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | the state event format | "Ze does not require root to run." | agrees | Nothing in the work needs another privilege |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | the state event format | "A first-release version directory holds ze alone" | agrees | What a version directory holds is untouched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | the state event format | "On vendor Linux kernels, the generated ze.service unit emits" | agrees | The service unit is untouched, and the work loads no kernel module |
| `docs/architecture/fleet-config.md` | Design decisions | the peer commands, the plugin server | "A reload that changes the certificate a serving hub's managed listener presents" | agrees | The managed listener is untouched |
| `docs/architecture/fleet-config.md` | Design decisions | the peer commands, the plugin server | "An authorized operator can commit the first or a later version" | agrees | Fleet configuration is untouched |
| `docs/architecture/web-interface.md` | Design decisions | the plugin server | "No default: refuse to start Looking Glass unless auth-mode" | agrees | The looking glass is untouched |
| `docs/architecture/web-interface.md` | Design decisions | the plugin server | "Login form + session cookie (matching the web UI)" | agrees | Login is untouched |
| `docs/architecture/web-interface.md` | Design decisions | the plugin server | "Gate the JSON API under the same per-user authentication as HTML pages." | agrees | The looking glass API is untouched |
| `docs/architecture/web-interface.md` | Design decisions | the plugin server | "RBAC profile against the underlying show commands" | agrees | The authorization of a command is untouched |
| `docs/architecture/web-interface.md` | Design decisions | the plugin server | "A browser that presents no credential to the web UI" | agrees | Login is untouched |
| `docs/architecture/web-interface.md` | Design decisions | the plugin server | "The shared-secret authentication mode, and the leaf that holds its value" | agrees | No authentication mode is touched |
| `docs/architecture/web-interface.md` | Design decisions | the plugin server | "The looking glass is a public service that needs neither TLS nor authentication." | agrees | The looking glass is untouched |
| `docs/architecture/web-interface.md` | Design decisions | the plugin server | "The RFC 8522 API follows the same rule as the rest of the looking glass" | agrees | The looking glass API is untouched |
| `docs/features/interfaces.md` | Design decisions | the plugin server | "claims every discovered device by default" | agrees | `ze init` is untouched |
| `docs/features/interfaces.md` | Design decisions | the plugin server | "takes only an explicit answer" | agrees | `ze init` is untouched |
| `docs/features/interfaces.md` | Design decisions | the plugin server | "and interface/IP migration are declarative through configuration editing" | agrees | No interface command is added |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | the plugin server | "The token-position rule for operational commands stays unchanged." | agrees | No command an operator types is added, moved or respelled. The hidden one follows its siblings under `request bgp rib`. The refusals the work words name commands that exist |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | the plugin server | "The BGP Egress Peer Engineering and link-state exporter configuration paths" | agrees | Both paths are untouched |
| `docs/architecture/fleet-alarms.md` | Design decisions | the plugin server | "After the configured offline grace period from declaration" | agrees | Fleet alarms are untouched |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | the plugin server | "The looking glass may serve plain HTTP, because what it publishes is public" | agrees | No listener is touched |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | the plugin server | "use the shared `listenerTLSMaterial` precedence" | agrees | Certificate selection is untouched |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | the plugin server | "A certificate that cannot be presented never stops ze from starting." | agrees | Certificates and the start are untouched |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | the plugin server | "answers on every listener the operator configures, HTTP or HTTPS" | agrees | The looking glass API is untouched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | the plugin server | "Static policy groups hold values without per-entry expiry." | agrees | Policy groups are untouched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | the plugin server | "All firewall tables referencing a dynamic policy group share its learned addresses." | agrees | A dynamic BGP group is not a dynamic policy group, and no firewall table is touched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | the plugin server | "Refresh the shared expiry of a learned address on each successful insertion." | agrees | No learned address of the firewall is touched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | the plugin server | "restrict each `dynamic` address group to at most one firewall table" | agrees | Address groups are untouched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | the plugin server | "group entries and remaining timeouts across unrelated firewall reloads" | agrees | Firewall reloads are untouched |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | the plugin server, the plugin process | "The IPsec engine (the `ike` plugin) runs inside the daemon only" | agrees | Where a plugin may run is untouched |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- Configuration: the `bgp` root's peers, groups, `session irr` and filter chains.
- Stored state: the `irr` plugin's bindings, pointers and datasets.
- A received UPDATE: the filter's declared fields, and the peer address and AS number every `filter-update` already carries.

### Transformation Path
1. One function in BGP config turns a chain entry naming a compiled-in plugin alone into that plugin's filter named `default`, unless a policy instance has that name. It runs before the name is judged, and load, commit check, dynamic templates and the doctor check all call it, so the declared direction and fields of `default` are judged everywhere. An instance always wins, so no existing reference changes its meaning. A plugin that declares no filter named `default` cannot be named alone. A third-party plugin is always named with its filter: it declares at start, after the configuration is judged.
2. At configure the plugin derives, for each session and each dynamic group, one policy per IRR reference in its chains: the reference, how the set was selected, and a dataset reference. A dataset reference is either an AS-SET name or an AS number whose set PeeringDB chooses. A peer with an `as-set` and no IRR reference gets one policy with no reference.
3. The plugin keeps one dataset entry per distinct dataset reference. Entries that resolve to the same stored copy share one compiled list.
4. The interest key names the union of the dataset references. The `irr` plugin fetches, stores and announces as today. At ordinary startup the filter waits for the reader to publish its first full pass. It waits at most half of `ze.plugin.stage.timeout` (2.5 seconds by default or when the configured timeout is zero or negative). A timeout warns and lets the worker finish in the background. The wait covers neither writing the interest key nor preparing a private restore. Over a socket, a state read or write can still be running when the plugin replies to `runtime-ready`. The server accepts that reply and waits for the state reply before it reads the next plugin request. Shutdown joins the worker.
5. The snapshot answers a verdict's policy from the reference, the peer name, the group and the AS number of that UPDATE. A configured session matches only when the AS number is the one its configuration states. The group entry serves only a name starting `dyn-`, which configuration reserves for dynamic members, so a configured peer missing from the snapshot never takes its group's policy. Anything else rejects ("What is held" says which rejections are kept).
6. A dynamic member needs no state of its own to be judged: the group and the AS number of each UPDATE select the dataset, so a later session of another AS from one address is never judged by the earlier one's list. When that dataset is not known yet, the verdict rejects, holds the prefixes, and records the member for the re-admission worker, under the lock that already guards held prefixes and only while the snapshot lacks it.
7. The re-admission worker adds recorded members to the dataset references. Once a minute it reads the peer rows once, and drops each member whose session is gone or has another AS.
8. A rejected prefix is held with its session, never with the reference that rejected it. It is due again when every IRR reference the session has now admits it, so a commit that moves a session from one reference to another keeps what it held. A session with no IRR reference left drops what it held, as today.

### While a commit applies

The filter and BGP apply one commit at different moments, and a rollback undoes
them one after the other. While that lasts, a route must not be accepted unless
one of the configurations in play accepts it whole.

1. The filter keeps the policies and lists of every configuration that may still be running somewhere: the last accepted one, and each one applied since whose transaction is undecided. With no commit under way that is one configuration.
2. A reference is judged by each kept configuration in which that session, with that AS number, has it. Every one that has it must accept. A reference none has rejects.
3. So the old chain with the bare reference accepts only what the old policy accepts, whatever the new one is, and the new chain only what the new policy accepts. Entering or leaving the opt-out, moving to a wider set, and changing the remote AS all follow from the one rule. The old list can only add a refusal.
4. `config-complete` decides one transaction. It reaches the filter after every commit and every rollback: accepted once every participant runs the new configuration, refused once every participant runs the previous one again. Accepted drops the configurations older than that transaction's. Refused drops that transaction's own. Two transactions can overlap, because a second may apply before the first is accepted, so a completion touches nothing of another transaction.
5. `config-apply` carries no transaction id. The filter takes it from `config-committed` or `config-rollback`, which carry one and arrive before the completion. A completion for an id the filter does not know changes nothing.
6. When a configuration is dropped the filter writes its interest and wakes the re-admission worker for what the stricter rule rejected. Until then the interest names the sets of every kept configuration. A completion that never comes leaves the stricter rule in force until a later transaction is accepted, and the engine reports the failed delivery.
7. The kept configurations are one immutable snapshot like any other, so the verdict path gains no lock. The first configure after the plugin starts is the one configuration it keeps, a restart in the middle of a commit included: while the plugin is down its chain entry rejects, and after that it judges by what the engine delivered.

Two things bound the rule, and both are risks below. It relies on the filter
applying before BGP. And it ends with the transaction, so it does not cover an
UPDATE still waiting at that moment on a separate-process filter of the replaced
chain, the IRR filter included.

### What is held

A rejected prefix is held when a list may still admit it: the session has an IRR
reference with a dataset behind it, or is a dynamic member just recorded. It is
not held for a session no kept configuration knows, or for a member past the cap, which is judged again at its
next UPDATE. Nothing would ever release those, and they would fill the shared
limit of 100,000 held prefixes. The worker does not drop the record of a member
whose session is up. A member whose session ended goes with what it held.

### Names a reference takes

After the first colon, a name is judged in this order:

| Form | Rule |
|------|------|
| AS-SET | Passes the registry client's existing name check and the store's key check, and has the form RFC 2622 Section 5 gives: components separated by colons, each an AS number (`AS64500`) or a name starting `AS-`, with at least one name starting `AS-`. Either case is taken: `AS-TEST`, `as-test`, `AS64500:AS-CUSTOMERS` |
| AS-SET, two Ze additions | `AS65001` alone, the name Ze already stores for an AS with no registered set; and one registry source in front, `RIPE::AS-TEST`, which Ze's registry client already sends |
| `default` | The bare form, spelled in full |
| anything else | Refused: `65001`, `CUSTOMERS`, an empty name, `AS64500:CUSTOMERS`, `AS64500:AS64501`, `AS64500:RS-ROUTES` |

The session leaf `as-set` keeps its own looser check.

An import reference with a variable such as `$remote_as` is refused, even on a static peer. The fix uses the session filter. Config validation offers `bgp-filter-irr` unless a policy instance has that name, in which case it offers `bgp-filter-irr:default`. The plugin's verifier sees only the BGP subtree and always spells out `bgp-filter-irr:default` when it suggests the session filter.

Every filter of the plugin runs on import. On an export chain every name is therefore refused for its direction, and the fix deletes the entry: another name would be refused next.

### Resolution rules

| Reference | Session | Dataset enforced |
|-----------|---------|------------------|
| `bgp-filter-irr` | states `as-set`, or its group does | That AS-SET, the peer's before the group's |
| `bgp-filter-irr` | states none | The set bound to the remote AS: the one PeeringDB registers, else `AS<asn>` |
| `bgp-filter-irr` | `session irr enable disable` | None: the filter passes the session's routes, and the rest of the chain decides |
| `bgp-filter-irr:AS-TEST` | any | AS-TEST |

A reference is judged per chain entry. A peer with a global `bgp-filter-irr` and
its own `bgp-filter-irr:AS-TEST` passes a prefix only when both lists hold it.

### What ends with a session

A member of a listen range is one object that outlives its sessions. What it
holds ends at four different moments.

| What the member holds | Ends when |
|-----------------------|-----------|
| The AS number its neighbor's OPEN gave, and the chains resolved for it | Its session leaves Established: the next OPEN is judged by the group again. `show bgp peer` and the retained paths keep the last AS until another AS comes up |
| The prefixes the IRR filter holds for it, its record and its place in the filter's limit | The first minute sweep that finds its session ended |
| The paths Graceful Restart retains | Its neighbor comes back and the retention procedures complete, a timer of the retention expires, another AS comes up at the address, or a commit removes the last import policy that accepts its routes |
| Its place under `max-peers` | The member is removed |

**Another AS connects from the address.**

1. The connection is accepted once the first session ended. While that session is up, another AS is refused.
2. When the new session enters Established, and before anything of it is published, the engine emits `bgp-gr/retention-ended` and waits until each subscriber applied it. `bgp-gr` stops the timers of the cycle, drops it and has the other stores drop their copies.
3. The engine then has `bgp-rib` purge the stale paths of the address, also when a subscriber refused step 2.
4. A refusal of either step closes the new session and raises `doctor-bgp-departed-paths-kept`. Otherwise the member takes the new AS, and the delivery graph is published again only when its node of the member holds facts of the departed AS.

A commit that removes the last accepting import policy of a peer with no session
runs steps 2 and 3 in the same order.

**Nobody connects.**

1. The idle time, one `connect-retry` of the group, starts when the member is created and again when a session that was Established ended. A session that enters Established stops it.
2. When it ends and the member has a connection, or one on its way, the member stays and the idle time starts again.
3. With no connection, the reactor asks `bgp-rib` with `request bgp rib query-retained <peer>`. It holds no lock while it waits. The answer is one count, `stale-routes`, over every owner at the address.
4. A count above zero keeps the member, and the idle time starts again. So does no answer, or an answer with no count, and Ze then raises `doctor-bgp-retention-unanswered`, at most once in ten minutes for one member.
5. A count of zero removes the member, also while `bgp-gr` still has a cycle open for it: only routes are retained, and a cycle can outlive its last route. A ze with no `bgp-rib` removes it too, because nothing else retains paths.
6. A session that comes up during the question keeps the member, whatever the answer is.

The idle timer never purges routes. When a family enters LLGR, `bgp-gr` sends
its expiry to `bgp-rib` with the stale mark. A second restart keeps the same
deadline. `bgp-rib` can delete the stale paths of that family at expiry even
if `bgp-gr` stops. Another AS at the address still ends retention before its session comes up.

A second `retain-routes` preserves the original deadlines even if `bgp-gr`
stops before it can repeat `mark-stale`. The down removes fresh routes of the
lost connection that were never marked. A family with only a conventional
mark keeps its own Restart Time plus the five-second safety margin, even
when Restart Time is zero. An LLGR deadline replaces only that family's
safety deadline. At expiry the RIB removes stale input across the retained
connections before it waits for output, so a blocked writer cannot postpone
another expiry.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Engine → Plugin | The applied event `bgp-gr/retention-ended`, and the member `negotiated-only` of a down | Yes: `TestRetainedPurgeAnnouncesTheEndFirst`, `TestStructuredStateCarriesNegotiatedOnly`, `TestStateCarriesNegotiatedOnly` |
| Engine → `bgp-rib` | The commands `request bgp rib purge-stale` and `request bgp rib query-retained <peer>`, through the dispatcher, so `bgp-rib` can run in its own process | Yes, TestQueryRetainedAnswersWhatAnAddressRetains and TestQueryRetainedIsInternal |
| `bgp-gr` → `bgp-rib` | The LLGR mark gives the RIB each family's deadline through `request bgp rib source mark-stale` | Yes, TestLLGRExpiryWithoutGR, TestLLGRRetainKeepsOriginalDeadline and TestLLGRExpiryBeforeOutputJoin |
| Engine ↔ Plugin | `filter-update` fields `prefix`, `withdrawn`, `peer-name`, `peer-group`, and the header's peer address and AS number, all existing | No |
| Plugin ↔ store | Interest, pointer and dataset keys unchanged; the binding value gains one optional member | No |
| Socket plugin ↔ engine | `runtime-ready` and the nested state request keep their existing messages and IDs. Only the wait for the storage operation changes | `TestStartupReceiptDuringStateRead` exercises the socket protocol with an in-memory connection. Separate-process validation is distinct |
| Plugin → Engine | `show bgp peer`, the command the re-admission worker already sends | No |

### Changed-Wire Census

**Search evidence:** searched `internal`, `pkg`, `cmd` and `test` for `EncodeBinding`, `DecodeBinding`, `BindingKey`, `peeringdb-url` and `irr-asn`. Positive control: `writeBinding` in the `irr` plugin writes the value and `ReadBinding` reads it. For the messages about the end of a session, searched `internal`, `pkg` and `test` for `negotiated-only`, `NegotiatedOnly`, `EndedEventType`, `EncodeEnded`, `DecodeEnded`, `QueryRetainedCommand`, `RetainedAnswer` and `query-retained`. Positive control: `announceRetentionEnded` in the reactor writes the event and `onRetentionEnded` in `bgp-gr` reads it. Searched `internal`, `pkg`, `cmd` and `test` for `request bgp rib source mark-stale`. `markLLGRStale` sends it and `markPhysicalSourceCommand` handles it. The socket startup change preserves the wire format. Searches for `MethodRuntimeReady`, `MethodStateGet` and `MethodStatePut` in `pkg/plugin`, `internal/component/plugin/ipc` and `internal/component/plugin/server` traced the callbacks and state operations below.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Stored AS number binding | writer | `internal/plugins/irr/datasets.go` `writeBinding`, through `store.EncodeBinding` | `bindTo` calls it after discovery | adds an optional member saying PeeringDB did not answer; absent reads as answered, so a stored binding stays valid |
| Stored AS number binding | writer | `internal/component/resolve/irr/store/restore.go` `restoreBinding`, through `store.EncodeBinding` | converts a legacy record | unchanged: the member stays absent |
| Stored AS number binding | reader | `internal/component/resolve/irr/store/consumer.go` `ReadBinding`, through `store.DecodeBinding` | called by `filter_irr/stored.go` and `firewall/plugins/irr/stored.go` | the BGP filter reads the member for `selected-by`; the firewall ignores it |
| Stored AS number binding | reader | `internal/plugins/irr/datasets.go` `readBindings`, through `store.DecodeBinding` | the owner's first pass | reads the member, so a later answer replaces it |
| Member `negotiated-only` of the state event | writer | `internal/component/bgp/format/text_json.go` `appendStateChangeJSON` for the JSON event; `internal/component/bgp/server/events.go`, which fills `StructuredEvent.NegotiatedOnly`, for the typed one | both copy the fact the reactor states in `PeerInfo.NegotiatedOnly` when `endNegotiatedSession` ends the session | a new optional member, written on a down alone and only when true. The native text event does not carry it |
| Member `negotiated-only` of the state event | reader | `internal/component/bgp/plugins/gr/gr.go` `handleStateEvent` for the JSON event, `handleStructuredEvent` for the typed one | both call `handleNegotiatedOnlyDown` | absent reads as a session that came up, the meaning every down had before. No other plugin reads it |
| Event `bgp-gr/retention-ended` | writer | `internal/component/bgp/reactor/source_policy_reload.go` `announceRetentionEnded`, with the payload of `retention.EncodeEnded` | `runRetainedPurge` calls it before the purge | a new event with two members, `peer-owner` (a decimal string) and `peer-address`. With no subscriber the engine goes on at once |
| Event `bgp-gr/retention-ended` | reader | `internal/component/bgp/plugins/gr/retention_ended.go` `onRetentionEnded`, through `retention.DecodeEnded` | `bgp-gr` registers the message it receives | the only subscriber. An event that names no owner or no address is refused |
| Command `request bgp rib query-retained <peer>` | writer of the question, reader of the answer | `internal/component/bgp/reactor/dynamic_peer_retained.go` `retainsPaths` | `removeIdleDynamicPeer` calls it at the end of an idle time | a new hidden command. An answer with no `stale-routes` is no usable answer |
| Command `request bgp rib query-retained <peer>` | reader of the question, writer of the answer | `internal/component/bgp/plugins/rib/rib_query_retained.go` `queryRetainedCommand` | the command table of `bgp-rib`; the node in `ze-rib-cmd.yang`, whose wire method `ze-bgp:rib-query-retained` adds one line to the snapshot of wire methods | always writes the count. An address it does not know answers 0, and a stopping RIB refuses |
| Command `request bgp rib source mark-stale` | writer | `internal/component/bgp/plugins/gr/gr_consecutive.go` `markLLGRStale` and `gr.go` | Sent at entry to LLGR and again on consecutive restarts | LLGR adds `long-lived-remaining`, the remaining monotonic duration of that family in nanoseconds. The conventional GR mark still sends `restart-time` alone for its timer |
| Command `request bgp rib source mark-stale` | reader | `internal/component/bgp/plugins/rib/rib_source_commands.go` `markPhysicalSourceCommand` | `plugins/cmd/rib` forwards the arguments declared in `ze-rib-cmd.yang` | The monotonic remaining duration keeps wall-clock jumps from shortening or extending a family's LLGR period. Conventional GR keeps the existing Restart Time timer |
| Startup callback `runtime-ready` | writer | `internal/component/plugin/ipc/runtime_ready.go` `SendRuntimeReadyServing` | The engine calls `MethodRuntimeReady` | The callback can now complete while a state reply is pending |
| Startup callback `runtime-ready` | reader | `pkg/plugin/sdk/sdk_callbacks.go` `MethodRuntimeReady` | The SDK handles the callback in its existing queue | The method, payload and request ID stay unchanged |
| Nested state requests | writer | `pkg/plugin/sdk/sdk_state.go` `stateCall` | The SDK sends `MethodStateGet` and `MethodStatePut` during initialization | Same methods, payloads and IDs |
| Nested state requests | reader | `internal/component/plugin/server/startup_wire.go` `joinStartupInitialization` | The server handles all five state operations through the existing engine-op registrations | Grants stay unchanged. Connection-scoped startup request and worker tracking (`startupRequestTracker`) lets `runtime-ready` and concurrent RPCs proceed without head-of-line blocking, with bounded queueing (`startupStateQueueMax = 16`) and receive-order write admission |

### Integration Points
- Config load's chain validation and canonicalization - accept and rewrite a plugin named alone, from the plugin's own registration.
- `store.PublishInterest` and the shared consumer reader - unchanged callers.
- The SDK's filter callback - one evaluator, more declared reads.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | The plugin reads config, stored keys and filter fields, as before |
| No unintended coupling (components stay isolated) | Yes | Config load reads a registration; it names no plugin |
| No duplicated functionality (extends existing, does not recreate) | Yes | Existing Mechanisms table |
| Zero-copy preserved where applicable (refs, not copies) | Yes | Compiled lists are shared by reference |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | Yes | The rewrite looks for an exact declaration named `default` in any compiled-in plugin's registration |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | Yes | Chain validation, canonicalization, the filter-reference doctor check and chain completion all read the plugin registry |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | `peer-name` reaches the filter on every import rail, internal and forked | `policyview/session.go` `ImportSession`; the protocol page says it is never left out once the peer is known | A session would not be found, and its routes rejected | `filter-irr-two-sets-one-as.ci` and its `-forked` twin, where a missing name cannot give the right list | confirmed by those two tests |
| A-2 | Peer names and remote addresses are unique across the `bgp` block, and `dyn-` starts no configured name | `bgp/config/resolve.go` refusals | Two sessions would share a policy | existing config tests | confirmed by source |
| A-3 | The AS number of a `filter-update` is the one the judged session runs with | `reactor/filter_ordered.go` reads it from the peer's settings, which a dynamic member's OPEN fills | A member would be judged by another AS's set | `filter-irr-dynamic-member.ci`, reconnect case | confirmed by that test, green ten times on 2026-12-19 |
| A-5 | A commit applies the filter's section before BGP adds or modifies a peer, and a rollback undoes BGP first. BGP removes peers earlier, which runs no new chain | `internal/component/config/transaction/solver.go` `placeZone3Nodes`, `sectionNodePosition`; `transaction-protocol.md`, "Rollback" | The new chain would be judged by the old policy alone before the filter applies | `irr-opt-out-commit-window.ci`. The apply order: `TestTopologicalSortOrdersThePhasesTheEdgesLeaveFree`, the last case of `TestTopologicalSortPlacesSectionNodeBetweenAddressingAndBinders`, and `TestSolverPhase5aAnd5bRoutingDistanceOrder`. The rollback order: `TestOperationRollbackRestoresInfrastructureBeforeService`, commit case, and `TestOperationRollbackRestoresSectionsAfterUndo` | confirmed by source |
| A-4 | A registration's filter declarations are readable at config load, offline included | `registry.Registration.Filters`, used by `servesNoFilter` | `ze config validate` would refuse the bare form | `TestPluginNamedAloneIsItsDefaultFilter`, and `filter-irr-reference-refused.ci` offline | confirmed by those two tests |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A remote peer in a listen range picks its own AS, so each new AS costs a PeeringDB question and a fetch | `show irr` lists sets no configured peer names | Members are recorded at their first UPDATE, dropped within a minute of the session ending, and capped; past the cap a member stays rejected and the filter warns once |
| R-2 | The peer rows cannot be read, so ended members are not dropped | The member count grows toward the cap | A failed read drops nothing, as for held prefixes; the cap bounds it and doctor reports it |
| R-6 | BGP copies a session's import chain before it runs it, and nothing waits for a running one. An UPDATE waiting on a separate-process filter of the old chain, the IRR filter included, while the whole commit completes is then answered by the new IRR policy alone, so it can pass with neither the old policy nor a filter the commit added | None: the route is in Adj-RIB-In | At most one UPDATE per session, and only for a commit that loosens the IRR policy and tightens the chain together. The wait is bounded by that filter's queue: 256 routes, in exchanges of at most 64 that end after 5 seconds each, so tens of seconds at worst when the filter answers nothing. Every filter a plugin judges from its own configuration has this gap today; a policy statement does not, because it is compiled into the chain. For the other filters the gap is wider than one UPDATE: the chain does not have to change, and a filter that answers from its new configuration at `config-apply` has the gap during the whole apply. `plan/release/fixes/spec-irr-policy-per-session-evaluation-crosses-commit.md` owns the fix. Choice C-2 |
| R-5 | A policy statement named `bgp-filter-irr` runs as a statement, but the plugin sees only the `bgp` root and takes the name for its own | `show bgp irr` lists peers no IRR filter judges | Accepted: the list is fetched and enforced nowhere. The guide says not to give a statement a plugin's name |
| R-3 | Two sessions share a set, and one drops it | The other's list vanishes | A dataset entry lives while any policy references it; tested |
| R-4 | Other sessions edit the IRR demonstration at the same time | Changed files in the checkout | Edit in place and keep their changes |
| R-7 | A member whose neighbor does not come back keeps its place under `max-peers` for the Restart Time plus the Long-Lived Stale Time of that neighbor, so departed neighbors can fill a group | `show bgp peer` lists members with no session past their `connect-retry` | RFC 9494 Section 4.2 requires the retention. The guide tells the operator to leave room under `max-peers` |
| R-8 | `bgp-rib` visits each route of the owners at the address at every end of an idle time, which can be one second, and holds its peer lock for reading meanwhile | CPU use of `bgp-rib` while a neighbor with many routes is retained | It counts and builds no row, and it is asked once for each idle time of each idle member |
| R-9 | The store blocks at startup | `doctor-bgp-irr-list-missing` before a list is published | Limit the wait to half the startup stage timeout and accept the socket receipt independently of storage. Keep refusing announcements that need the missing list and let the worker finish (AC-20) |
| R-10 | Stopping `bgp-gr` loses its LLGR timers | A member still has stale routes after its last family expires | `bgp-rib` keeps the deadline of each family independently (AC-66) |
| R-11 | The helper stops mid-restart, or a writer blocks on withdrawals | Stale families expire together or remain after their deadlines | Transfer deadlines at retention and expire stale inputs before waiting for output (AC-67, AC-68) |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | A session accepts or rejects routes by another session's AS-SET, the defect being fixed |
| How is it reverted? | One series of commits. The extra binding member is ignored by older code |
| Who else touches this path? | `spec-irr-filtering-both-directions` (export side), `spec-blackhole-authorization-from-irr` and `spec-doctor-coverage-7-bgp-plugins` read the same state |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `filters [ bgp-filter-irr ]` on two peers of one AS | → | session policy lookup in the evaluator | `test/plugin/filter-irr-two-sets-one-as.ci` |
| `filters [ bgp-filter-irr:AS-TEST ]` with no session setting | → | named reference lookup | `test/plugin/filter-irr-named-set.ci` |
| A peer of a listen range | → | member recorded by the verdict path | `test/plugin/filter-irr-dynamic-member.ci` |
| Tab on an import chain | → | the attachment's computed names | `TestPluginNamedAloneIsItsDefaultFilter`, through the editor's completer |
| `commit` changing one peer's AS-SET | → | configure, interest, reader | `test/reload/irr-one-session-changes-set.ci` |
| A peer of another AS connects from a member's address | → | the end of the retention, then the purge | `test/plugin/gr-dynamic-member-as-change.ci` |
| A member's neighbor stays away past `connect-retry` | → | the question to `bgp-rib` at the end of the idle time | `test/plugin/gr-dynamic-member-idle.ci` |
| A plugin answers `runtime-ready` while its storage read is blocked | → | the socket reader accepts readiness and keeps the pending reply ahead of the next request | `TestStartupReceiptDuringStateRead` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Two peers of AS 65001 name AS-TEST and AS-V4ONLY; each announces one prefix of each set | Each session accepts its own set's prefix and rejects the other's, on every configure | The own prefix survives: its set registers it |
| AC-2 | Peers of two AS numbers both resolve to AS-TEST | Both accept its prefixes; the IRR server receives one fetch of the set; both sessions read one compiled list | AS-TEST prefixes, registered for both |
| AC-3 | Bare reference, peer states `as-set` | The peer's AS-SET is enforced and `show bgp irr` reports it selected by the peer | Prefixes of the set |
| AC-4 | Bare reference, only the group states `as-set`; one member states its own | The member with its own set enforces it, the others enforce the group's | Prefixes of each member's set |
| AC-5 | Bare reference in the global or the group chain, peers each state a set | Every peer derives its own policy from the shared chain | Prefixes of each peer's set |
| AC-6 | Bare reference, no `as-set`, PeeringDB registers one | The registered set is enforced, reported as selected by PeeringDB | Prefixes of the registered set |
| AC-7 | Bare reference, no `as-set`, PeeringDB answers that it has none | The prefixes registered to `AS<asn>` are enforced, reported as the AS's own registration | Prefixes registered to the AS |
| AC-8 | As AC-7, but PeeringDB does not answer and nothing is bound | The same list is enforced and reported as unconfirmed; `ze show doctor` reports the failed question; a later answer replaces both | Prefixes registered to the AS |
| AC-9 | PeeringDB stops answering while a set is bound | The bound set's stored list stays enforced | Prefixes of the stored list |
| AC-10 | `bgp-filter-irr:AS-TEST`, no session setting | AS-TEST is fetched, stored and enforced | Prefixes of AS-TEST |
| AC-11 | `bgp-filter-irr:AS-TEST` on a peer whose session names AS-V4ONLY, or opts out with `enable disable` | AS-TEST is enforced by that reference, and AS-V4ONLY is not fetched for it | Prefixes of AS-TEST |
| AC-12 | `bgp-filter-irr:AS64500:AS-CUSTOMERS`, also written in lower case | One dataset is fetched and enforced for every spelling | Prefixes of the set |
| AC-13 | A reference whose name is not a valid AS-SET name: a bare AS number such as `65001`, a name holding a variable, a misspelled set | `ze config validate` and commit refuse it, naming the peer, the value, the accepted forms and the fixing command. At start, a peer or group whose chain holds it is left out and reported, and ze runs the others. When the chain of the `bgp` root holds it, ze does not start. A name holding any variable gets the same refusal, on a static peer too. On a chain of the direction in which no filter of the plugin runs, the refusal says so, and its fix deletes the entry. When recommending the session filter on import, the fix uses `bgp-filter-irr:default` if the bare name would select a policy statement or the verifier cannot see that namespace. `TestUndeclaredFilterRefusalAvoidsShadowedName`, `TestReferenceNameForms`, `TestPluginTakingNoVariableRefusesEveryVariable`, `TestUndeclaredFilterRefusalOffersTheDirection` | None: a refused commit is not applied, and the running configuration stays |
| AC-14 | Bare reference, peer sets `enable disable` | The filter passes that peer's routes to the rest of the chain, and `show bgp irr` reports the peer as opted out | Every route the rest of the chain accepts: the operator opted out |
| AC-15 | Every configuration, test, demonstration and page in the repository that filters by AS number, converted to the bare form | Each converted test passes with the assertions it had, and a search of the tree finds the number form and the `$remote_as` form only where a test or the refusal proves they are refused, and in history records | Not applicable: a conversion |
| AC-17 | One session's AS-SET changes while a second session of the same AS keeps its own | The second session's list, held prefixes and verdicts are unchanged throughout; the first rejects and holds until its new list is read, then asks its peer again. A route the first session had already accepted stays until its peer sends it again, as for every import-policy edit today, and the guide says so | The second session's prefixes |
| AC-18 | The last reference to a set is removed while another session still uses a second set | The interest key keeps the second set and drops the first; the firewall's own interest is untouched | The second set's prefixes |
| AC-19 | Verify accepts a candidate and another plugin fails the apply | The previous policies, lists and interest are in force again | Prefixes of the previous sets |
| AC-20 | Restart with stored lists and an unreachable IRR server | With the stored lists available, each session uses its own list from the first UPDATE. Ordinary startup waits for the first full publication for at most half of a positive `ze.plugin.stage.timeout` (2.5 seconds by default or with a nonpositive value). If the store blocks, Ze warns, starts and continues reading. Over a socket the engine accepts the startup receipt while a state read is blocked, returns its eventual answer and admits the next request in order. `TestStartupReceiptDuringStateRead`. No IRR query is sent at start. `irr-restart-two-sets-one-as`, `irr-restart-keeps-bgp-list`, `TestIRRStartupWaitsForStoredLists`, `TestIRRStartupBoundsBlockedRead` | Withdrawals pass throughout. Announcements that need a missing list stay rejected until it is published. Then its permitted prefixes pass |
| AC-21 | A backup holding two sets under one AS is restored | Both datasets are captured and each session enforces its own | Prefixes of each session's set |
| AC-22 | A listen range with the bare reference, group `as-set` or none | Each member is filtered by the group's set, or by the set of the AS in its OPEN. Its first routes are rejected, held, and asked for again once the list is read | Prefixes of the member's set |
| AC-23 | `show bgp irr`, `\| limit peer`, `\| limit asn`, `\| prefixes`, `\| status` with two sessions of one AS on two sets, and a named set on peers of two AS numbers | One row per distinct AS number, reference, AS-SET and way of selecting it, each with its peers, state and times. `total-asns` counts distinct AS numbers, and a new `total-policies` counts rows | Every existing field keeps its name, and its value wherever each AS number has one policy |
| AC-24 | `show bgp irr check <peer> <prefix>` | The answer is that peer's own: accepted or not, the AS-SET, how it was selected, the matching entry, and the reason for a refusal (not in list, no list yet, list unreadable). With several references it is accepted when every one accepts, and the fields describe the first that refuses, else the first | Every existing field keeps its name |
| AC-25 | `ze doctor` over a configuration holding one reference a compiled-in plugin serves, one reference of a third-party plugin and one name nothing defines | The report names the undefined reference alone. The third-party reference is judged when its plugin starts, as at load | The two plugin references |
| AC-26 | Tab on a BGP import chain | `bgp-filter-irr` is offered beside the policy statements | Every name offered before |
| AC-27 | A policy statement named `bgp-filter-irr` exists | The bare name still runs the statement. Applying the fix for a refused import reference such as `bgp-filter-irr:$remote_as` selects the plugin through `bgp-filter-irr:default`. `TestUndeclaredFilterRefusalAvoidsShadowedName` | An explicitly named policy statement still supplies its own verdict because instance names take precedence |
| AC-28 | Evaluator benchmark on one accepted prefix, before and after, with 1 and 1000 sessions, ten runs each | At most two more allocations per UPDATE than before, the two decoded names; median time at most 10% above the old median; the 1000-session median at most 10% above the 1-session one. An accepted UPDATE with nothing held takes no lock | Not applicable: a cost criterion |
| AC-29 | `bgp-filter-irr` in an export chain, whatever name follows it | Load, commit and `ze config validate` refuse it, saying the filter runs on import only. Commit and `ze config validate` give the command that deletes the entry. `TestIRRReferenceOnExportLeavesTheChain` | None: the config is not applied |
| AC-30 | A peer states an `as-set` and names no IRR filter | Its list is fetched, `show bgp irr check` answers from it, and `show bgp irr` reports the policy as not enforced | Every route the chain accepts: no IRR filter is in it |
| AC-32 | A dynamic member ends its session, and another session of another AS connects from the same address | The second session is judged by its own AS's set from its first UPDATE, and the first AS's member record is dropped at the next minute sweep after its row is gone | Prefixes of the second AS's set |
| AC-33 | A commit changes a configured peer's remote AS while its set comes from discovery | While the commit applies, a session still running with the old AS is judged by the old policy and one running with the new AS by the new policy. An AS number neither configuration states for that peer rejects. After the commit the new AS's set is enforced | Prefixes of the new AS's set |
| AC-34 | `update irr as-set`, `update irr asn`, `update irr all` and `clear irr as-set` on a set two sessions share | Both sessions move to the refreshed list together; after a clear both reject and hold until the next update, and the clear names the BGP filter as a consumer | Sessions on other sets keep their lists and verdicts |
| AC-36 | One commit sets `enable disable` on a peer and adds a stricter filter to its chain, and the reverse commit; routes arrive between the filter's apply and BGP's | A route judged before the commit completes is accepted only when the old configuration or the new one accepts it whole. After the commit completes, the new configuration alone decides | Routes the IRR policy of every configuration in play accepts. R-6 names the one UPDATE this does not cover |
| AC-40 | A second transaction applies and is refused before the first is accepted, and the first is then accepted, or refused | Each completion drops only what its own transaction decided, and the rule of AC-36 holds over all three configurations until then | Routes every configuration in play accepts |
| AC-37 | The same commits, refused by a later participant | The window lasts until every participant runs the previous configuration again, and the previous policy alone decides after that | Routes the previous configuration accepts |
| AC-38 | A commit moves an established session from the bare form to `bgp-filter-irr:AS-TEST`, or back, while prefixes are held | What the session held stays held, and each prefix the new reference admits is asked for again, with no session reset | Prefixes of the new reference's set |
| AC-39 | A member past the member cap announces many prefixes | Every one is rejected, and the number of held prefixes does not move | None until the member is recorded: no list stands behind it |
| AC-35 | The IRR demonstration is recorded | It configures the bare form, says in its own text how Ze finds the AS-SET, shows one named-set reference, and keeps its chapters, contents screen, terminal size and a `show \| compare` after every load | The other demonstrations are unchanged |
| AC-41 | A dynamic member's session ended, and a peer of another AS connects from the same address | The connection is accepted. The paths Graceful Restart kept for the departed AS are withdrawn before the new session is up. While the first session is up, another AS is still refused. A purge that fails closes the new session and raises `doctor-bgp-departed-paths-kept` with its fix. `TestDynamicMemberReturnsWithAnotherAS`, `TestDepartedPathsPurgedBeforeAnotherASEstablishes`, `TestSecondASRefusedWhileFirstSessionIsUp`, `TestRefusedPurgeClosesTheSessionOfAnotherAS`, `TestRefusedPurgeRaisesOneEvent`, `gr-dynamic-member-as-change.ci`, interop scenario `bgp-gr-dynamic-member-as-change-frr`. The same holds for a member at an IPv6 link-local address: the purge names the address with its interface zone, `request bgp rib purge-stale` accepts it, and the paths of a peer with the same address on another link stay. `TestRetentionCommandsNameALinkLocalPeerWithItsZone`, `TestStaleCommandsActOnOneZone` | The retained paths of a peer that returns with the same AS, until its routing updates replace them |
| AC-42 | A dynamic member has no session | It is removed at the first `connect-retry` of its group that ends, after the end of its last session or after its creation, with no connection and with nothing retained for its address in `bgp-rib`, also when the retention's own timer ended it. Retained means routes: an open cycle of Graceful Restart with no retained route does not keep a member. While `bgp-rib` retains its paths, or gives no usable answer, it stays and keeps its place under `max-peers`. With no RIB loaded it is removed. `TestDynamicIdleTimeCountsFromTheLastSession`, `TestMemberThatNeverEstablishedIsRemoved`, `TestRetainedMemberOutlivesItsIdleTime`, `TestRetentionThatRanOutLetsTheMemberGo`, `TestLLGRExpiryLetsTheMemberGo`, `TestNotificationDuringLLGRLetsTheMemberGo`, `TestPurgeStaleEndsEmptyCycle`, `TestIdleTimeAsksTheRIBAboutTheMember`, `TestUnansweredRetentionKeepsTheMember`, `TestIdleMemberLeavesWithNoRIB`, `gr-dynamic-member-idle` | A member with a connection (AC-54), one whose paths are retained, or one awaiting a usable answer because a failed query cannot prove the paths are gone |
| AC-43 | A dynamic member enters Established | Its AS number and its resolved chains are known before Established is published, so the replay fence of an iBGP member names `bgp-rr`. `TestMemberASIsKnownWhenEstablishedIsPublished` | Not applicable: an order |
| AC-44 | A listen-range member that a policy filters sends its first UPDATE | The member is recorded, and `show bgp irr` lists it, also when its group states the set, when a list of its AS is already here, and when its group is opted out. `TestEveryFilteredMemberIsFollowed`, `TestShowRowsHoldListenRangeMembers` | A member past the cap that a list judges is missing from the rows alone |
| AC-45 | The filter keeps 16 configurations whose end ze never reported to it | The next commit is refused, with `ze request plugin restart bgp-filter-irr` as its fix. `TestAFullWindowRefusesTheCommit` | The running configuration stays |
| AC-46 | A session holds a prefix after the minute sweep read the sessions, and the rows of that read show it down or absent | What it holds since the read stays, and so does the record of a member that came back. `TestAMemberThatCameBackDuringTheSweepStays`, `TestAPeerThatCameBackDuringTheReadKeepsItsHolds` | Holds made after the read |
| AC-47 | The minute sweep finds that a member's session ended | The member goes at that sweep, with every prefix it held, its place under the limit of 4096 and its AS number in the interest key. One that comes back is followed again from its next UPDATE. `TestATickReleasesAMemberThatLeft`, `TestAVerdictOnAMemberJustDroppedRecordsIt` | A failed read drops nothing |
| AC-48 | A commit leaves a session with no IRR filter in its chains | What the session held is dropped when the commit is accepted, and at the next sweep for a hold made meanwhile. It stays when the commit is refused. `TestACompletionDropsWhatNoConfigurationFilters`, `TestATickDropsAHoldTheCompletionMissed` | What sessions that are still filtered hold |
| AC-49 | Ze cannot ask a session for its routes again, because Route Refresh or the bus grant is missing | The warning names a command of that session's own configuration: the peer by its name, under its group when it has one, or the group of a member. `TestRefreshWarningsNameTheSessionsOwnCommand` | Not applicable: a message |
| AC-50 | The store is slow while the filter writes its interest key | `config-complete` ends without waiting for that write. `TestAnInterestWriteHoldsNoCompletion` | Not applicable: a wait |
| AC-51 | A session is torn down, its idle time ends or a reload runs while another goroutine writes to it | Each finishes. A wait for the writer holds no session lock, so the reactor lock is released too. `TestWaitForTheWritePathHoldsNoSessionLock`, `TestWriterCallbackWantingTheReactorLockFinishes`, `TestTeardownWaitsForTheWriterWithNoSessionLock`, `TestTeardownDuringHeldRunDeliversCease`, `TestTeardownClosesBehindStuckWriter` | Not applicable: a wait |
| AC-52 | A dynamic member is Established for longer than its idle time, or its session is ending | No idle timer runs, so the member stays through its own down and keeps the paths Graceful Restart retains in it. `TestEstablishedMemberHasNoIdleTime`, `TestIdleTimeDoesNotEndDuringTheDown`. A session that comes up while the end of an idle time waits for `bgp-rib` keeps the member, whatever the answer. `TestSessionDuringTheRetentionQuestionKeepsTheMember` | The paths retained in that down |
| AC-53 | Ze refuses a session after its OPENs and before its up is announced | No peer observer hears a down, and no `doctor-bgp-session-dropped` is raised beside the refusal's own event. A state subscriber, which heard the session negotiate, hears one down that says `negotiated-only`. `TestRefusedSessionIsNotAnnouncedDown`, `TestSessionRefusedASourceReceiptSaysNegotiatedOnly` | A session whose up `update-delay` still holds back is announced down: `plan/release/fixes/spec-bgp-rs-replay-reaches-the-cut.md`, AC-15, owns it |
| AC-54 | A dynamic member's idle time ends while a connection is on its way into its session, or waits for a collision decision | The member stays, and the session takes the connection. `TestConnectionOnItsWayIntoASessionKeepsTheMember`, `TestUndecidedConnectionKeepsTheMember` | The member |
| AC-55 | A commit that changes the dynamic groups, or puts a configured peer at a member's address, is rolled back | The rollback builds no member again, and removes one that was built from the refused groups. Its place under `max-peers` is free, and the neighbor's next connection gets a member of the restored group. `TestRolledBackReplacementLeavesTheMemberToItsGroup`, `TestRolledBackLoadRemovesTheMembersItBuilt`, `TestRolledBackLoadKeepsTheMembersOfAcceptedLoads` | A member from before the commit keeps its session |
| AC-56 | A reload removes a peer | What the peer registered with the forward pool goes with it. `TestReloadReleasesTheForwardingOfADroppedPeer` | What the other peers registered |
| AC-57 | A peer of another AS comes up at the address of retained paths, or a commit removes the last import policy that accepts a down peer's routes | The engine announces `bgp-gr/retention-ended` and waits until each subscriber applied it, and `bgp-rib` purges after that. `bgp-gr` drops its cycle and has the other stores drop their copies, so a peer that comes up later is not sent them. `TestRetainedPurgeAnnouncesTheEndFirst`, `TestImportRemovalAnnouncesTheEndBeforeThePurge`, `TestRetentionEndedDropsTheCycle`, `gr-dynamic-member-as-change.ci`, `gr-dynamic-member-as-change-late-peer.ci`, interop scenario `bgp-gr-dynamic-member-as-change-frr` | The paths of the peer that is up now |
| AC-58 | As AC-57, and a subscriber refuses the announcement | `bgp-rib` purges all the same, because `bgp-gr` can have stopped the timers that end the retention (RFC 9494 Section 4.2). `TestRetainedPurgeRunsAfterARefusedEnd`, `TestRetainedPurgeAfterARefusedEndLeavesNoLLGRPath` | None |
| AC-59 | A session negotiates and ends before it came up | Its down says `negotiated-only`, on the typed event and as a JSON member. `bgp-gr` retains nothing for it, and leaves what it retained from the session before alone. `TestNegotiatedSessionEndSaysNegotiatedOnly`, `TestStructuredStateCarriesNegotiatedOnly`, `TestStateCarriesNegotiatedOnly`, `TestNegotiatedOnlyDownRetainsNothing`, `TestNegotiatedOnlyDownKeepsTheRetainedCycle` | The paths retained from the session before |
| AC-60 | The end of a retention is refused | The refusal names the peers and has one fix line, whatever the refusals inside it hold. `TestRetentionEndedRefusalNamesThePeers`, `TestRetainedPurgeRefusalPrintsOneFix`, `TestRetainedPurgeRefusalCarriesOneFix` | Not applicable: a message |
| AC-61 | An engine operation a plugin asked for fails with an operator error whose cause is another plugin's RPC error | The calling plugin gets the problem, the why and the fix, over the socket and over the direct path. `TestOperatorErrorKeepsItsFixOverAnRPCCause` | Any other error that carries an RPC error still sends its bare detail |
| AC-62 | Ze refuses the inspection of a peer | The refusal names `ze show event delivery`. `TestInspectionRefusalsNameTheDeliveryCommand` | Not applicable: a message |
| AC-63 | Changes to a prefix are parked while a neighbor is sent its routes again, and the hold ends while the parked changes are being released | They leave in the order they came: a withdrawal never follows the announcement made after it. `TestHoldThatEndsDuringTheScanKeepsTheOrder`, `TestPolicyFinalReplayPreservesPreAdmittedBatchOrder` | The last change of each prefix |
| AC-64 | `ze request quiesce` fails | The answer has one fix line, whatever the refusals of its subsystems hold. `TestQuiesceAnswerHoldsOneFix` | Not applicable: a message |
| AC-65 | Ze panics while a session leaves Established | The session's down goes on, so the goroutine of the peer does not wait for good. The transitions queued behind a callback that panics still run. `TestPanicInTheLeaveArmReleasesTheDown`, `TestCallbackPanicStillRunsTheQueuedTransition` | Not applicable: a wait |
| AC-66 | `bgp-gr` stops or restarts while a peer has LLGR routes in two families with different deadlines | `bgp-rib` deletes the stale routes of each family at its own Long-Lived Stale Time expiry. A consecutive restart neither shortens nor renews that time. After the last stale route goes the next idle check can free the member. The deadline must be positive Unix nanoseconds, with a family, stale level 2 and zero Restart Time. A malformed deadline leaves the previous cycle and route untouched. `TestLLGRDeadlineRefusals`, `TestLLGRExpiryWithoutGR`, `TestLLGRMarkKeepsOriginalDeadline`, `TestLLGRExpiryLetsTheMemberGo` | Fresh routes survive because they are no longer stale. A family with a later deadline keeps its routes until then (RFC 9494 Section 4.2) |
| AC-67 | `bgp-gr` stops between a second retention and the stale mark, or marks one family for LLGR while another still has only a conventional mark | Already stale routes keep the first deadline across the second retention. At down the lost connection's unmarked fresh routes go. A family with only a conventional mark expires at its own Restart Time plus five seconds, including a Restart Time of zero. `TestLLGRRetainKeepsOriginalDeadline`, `TestLLGRIncompleteFirstMark`, `TestLLGRDoesNotExtendConventionalSafetyTimer` | A sibling with an LLGR mark keeps its routes until its own deadline because its negotiated time is independent |
| AC-68 | A withdrawal from one retained connection cannot finish as a family's LLGR time expires | `bgp-rib` removes that family's stale input across retained connections at expiry. Other families still expire on schedule while output is blocked. `TestLLGRExpiryBeforeOutputJoin` | A later family remains until its own deadline. The pending withdrawal still has to finish |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Two transit customers share one AS and use different AS-SETs; writes one group import policy | config → session policy → interest → fetch → reader → verdict on each session's UPDATE | `test/plugin/filter-irr-two-sets-one-as.ci` |
| 2 | Moves one customer to another AS-SET on a running router | commit → that session starts from no list → fetch → ROUTE-REFRESH | `test/reload/irr-one-session-changes-set.ci` |
| 3 | Asks why a prefix was refused | `show bgp irr check` → that session's policy | `test/plugin/filter-irr-two-sets-one-as.ci` |
| 4 | Runs a route server with a listen range | first UPDATE held → member recorded → fetch → ROUTE-REFRESH → verdict | `test/plugin/filter-irr-dynamic-member.ci` |
| 5 | Gives the address of a departed neighbor on an exchange to a neighbor of another AS | OPEN of another AS accepted → retention ended and announced → purge → the new session is up | `test/plugin/gr-dynamic-member-as-change.ci` |
| 6 | Runs a listen range whose neighbors restart for longer than `connect-retry` | idle time ends → question to `bgp-rib` → the member and its routes stay → the retention ends → the member is removed | `test/plugin/gr-dynamic-member-idle.ci` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestSessionsOfOneASNEnforceTheirOwnSets` | AC-1. Two configured peers, the fake store holding both sets, eight configures, each session judged on each set's prefix | green; seen red on 2026-12-19: 16 wrong verdicts of 32 |
| `TestPolicySelectionOrder`, `TestOptedOutSessionPassesUnjudged` | AC-3 to AC-7, AC-10, AC-11, AC-14, each row of the resolution table | green |
| `TestReferenceNameForms` | AC-13, each form of "Names a reference takes", and the declared pattern agreeing with the canonical name functions. The plugin's suggested session filter uses the qualified default | green with the revised refusal |
| `TestUndeclaredFilterRefusalAvoidsShadowedName` | AC-13, AC-27. Applying the suggested replacement reaches the plugin with or without a policy statement of that name | green on 2026-12-19 |
| `TestUnmatchedSessionRejects`, `TestCommitWindowFollowsARemoteASChange` | AC-33: each AS number judged by the configuration that states it, any other rejected; and a configured peer missing from the snapshot never served by its group | green |
| `TestAsSetAloneKeepsTheDryRun` | AC-30 | green |
| `TestCommitWindowAcceptsNeitherHalf`, `TestOverlappingCommitsCompleteSeparately`, `TestRefusedCommitLeavesOneConfiguration` | AC-36, AC-37, AC-40: every pair of policies in the resolution table, with each chain calling the filter during the window, accepted and refused; overlapping transactions in each order of completion; an unknown and a repeated transaction id | green; seen red |
| `TestHeldPrefixesFollowTheSession`, `TestMemberCapRejectsAndHoldsNothing` | AC-38, AC-39 | green; the second seen red |
| `TestNamedSetSpellingsShareOneDataset` | AC-2, AC-12 | green |
| `TestOneSessionChangesSetOthersUntouched` | AC-17, AC-18, held prefixes included | green |
| `TestRollbackRestoresPolicies` | AC-19 | green |
| `TestRestoreCapturesEverySetOfOneASN` | AC-21 | green |
| `TestDynamicMemberLearnedAndForgotten` | AC-22, AC-32 | green; seen red |
| `TestShowRowsPerPolicy`, `TestCheckAnswersThePeersPolicy` | AC-23, AC-24 | green; seen red |
| `TestUnconfirmedBindingIsReported`, `TestLaterAnswerReplacesUnconfirmedBinding`, `TestSilentPeeringDBKeepsBoundSet` | AC-8, AC-9, in the `irr` plugin | green |
| `TestPluginNamedAloneIsItsDefaultFilter` | AC-26, AC-27, AC-29 and the refusal of a plugin with no default filter, at load, commit check and dynamic template | green |
| `TestFilterReferenceDoctorAcceptsPluginFilters` | AC-25 | green |
| `BenchmarkEvaluate` | AC-28 | 1531 ns against 1483 ns with 1 session and 1513 ns against 1478 ns with 1000, medians of ten runs; 18 allocations against 21 |
| `TestUnconfirmedBindingIsShownUntilPeeringDBAnswers` | AC-8, filter side: `show bgp irr` and the check say `unconfirmed` until PeeringDB answers | green on 2026-12-19 |
| The tests that AC-41 to AC-63 name, apart from those listed separately below | Each the row that names it | green; each behavior has one seen red |
| `TestRetainedMemberOutlivesItsIdleTime`, `TestRetentionThatRanOutLetsTheMemberGo`, `TestIdleTimeAsksTheRIBAboutTheMember`, `TestUnansweredRetentionKeepsTheMember`, `TestIdleMemberLeavesWithNoRIB`, `TestSessionDuringTheRetentionQuestionKeepsTheMember` | AC-42, AC-52 | green on 2026-12-19 |
| `TestRefusedPurgeRaisesOneEvent`, `TestTeardownWaitsForTheWriterWithNoSessionLock`, `TestImportRemovalAnnouncesTheEndBeforeThePurge` | AC-41, AC-51, AC-57 | green on 2026-12-19 |
| `TestQueryRetainedAnswersWhatAnAddressRetains`, `TestQueryRetainedRefusesWhatItCannotAnswer`, `TestQueryRetainedIsInternal` | AC-42, in `bgp-rib`: the stale route count over every owner at an address, the refusals, and the refusal of an operator who types the command | green on 2026-12-19 |
| `TestPluginTakingNoVariableRefusesEveryVariable`, `TestUndeclaredFilterRefusalOffersTheDirection`, `TestIRRReferenceOnExportLeavesTheChain` | AC-13 and AC-29. A refused reference names a fix that the chain accepts | green on 2026-12-19 |
| `TestIRRStartupWaitsForStoredLists`, `TestIRRStartupBoundsBlockedRead`, `TestIRRStartupSkipsPrivateRestore` | AC-20. Startup waits for publication and can finish if the store blocks. Private restore never starts an ordinary read | green on 2026-12-19 |
| `TestStartupReceiptDuringStateRead` | AC-20. Readiness arrives before storage unblocks, the state reply carries the requested value, then the next request runs | green on 2026-12-19 |
| `TestLLGRExpiryLetsTheMemberGo`, `TestNotificationDuringLLGRLetsTheMemberGo`, `TestPurgeStaleEndsEmptyCycle` | AC-42. Expiry or a non-retaining down frees the member. A full purge ends an empty cycle even without an Adj-RIB-In | green on 2026-12-19 |
| `TestLLGRExpiryWithoutGR`, `TestLLGRMarkKeepsOriginalDeadline` | AC-66. Stale routes expire independently of the GR plugin, at the original deadline | green on 2026-12-19 |
| `TestLLGRDeadlineRefusals` | AC-66. An invalid deadline is refused before the previous timer or stale level changes | green on 2026-12-19 |
| `TestLLGRRetainKeepsOriginalDeadline`, `TestLLGRIncompleteFirstMark`, `TestLLGRDoesNotExtendConventionalSafetyTimer` | AC-67. An interrupted mark or mixed restart periods preserve independent deadlines | green on 2026-12-19 |
| `TestLLGRExpiryBeforeOutputJoin` | AC-68. A delayed withdrawal cannot hold stale input past expiry | green on 2026-12-19 |
| `TestDepartedASPublishesTheGraphOnlyWhenItHeldIt` | AC-41: the delivery graph is published again only when the member's node holds facts of the departed AS | green on 2026-12-19 |
| `TestRetentionCommandsNameALinkLocalPeerWithItsZone`, `TestStaleCommandsActOnOneZone`, `TestRIBCommandsTakeAScopedPeer`, `TestInjectedRouteIsFiledUnderItsZone` | AC-41 at an IPv6 link-local address: the reactor names the zone, the six commands take it, and each acts on the peer of that zone alone | green on 2026-12-19 |
| `TestQuiesceAnswerHoldsOneFix`, `TestPanicInTheLeaveArmReleasesTheDown`, `TestCallbackPanicStillRunsTheQueuedTransition` | AC-64, AC-65 | green; each seen red |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| AS number in a set name (`AS65001`) | 1-4294967295 | `AS4294967295` | `AS0` | `AS4294967296` |
| Learned dynamic members | 0-4096 | 4096 | N/A | 4097th stays rejected, one warning |
| First read wait | Half of a positive stage timeout, clamped to [1 ms, 30 s] | 800 ms gives 400 ms; 1 ms gives 1 ms; 60 s gives 30 s | 0 and −1 s each give 2.5 s; sub-2 ms clamps to 1 ms | Above 60 s clamps to 30 s |
| LLGR expiry | Per family | One nanosecond before expiry the stale route remains | N/A | From expiry the stale route is gone. A later family's deadline stays in force |
| `long-lived-remaining` | Positive signed 64-bit nanoseconds | 9223372036854775807 | 0 and −1 are refused | 9223372036854775808 is out of range |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `filter-irr-two-sets-one-as` | `test/plugin/` | Two BGP sessions of one AS, two sets: routes admitted and refused per session in Adj-RIB-In, show and check per session | exists; green ten times |
| `filter-irr-two-sets-one-as-forked` | `test/plugin/` | The same with the filter in its own process | exists; green ten times |
| `filter-irr-named-set` | `test/plugin/` | Named set with no session setting, a second peer of another AS on the same set, one fetch in the mock's query log; then `update irr` and `clear irr` on the shared set (AC-34) | exists; green ten times |
| `filter-irr-hierarchical-set` | `test/plugin/` | A set name holding colons, written in two cases by two peers, admits its routes | exists; green ten times |
| `filter-irr-group-policy` | `test/plugin/` | One group chain, an inherited set, an overriding set, an opted-out peer | exists; green ten times |
| `filter-irr-dynamic-member` | `test/plugin/` | A listen-range member filtered by the AS in its OPEN, then a session of another AS from the same address | exists; green ten times |
| `gr-dynamic-member-as-change` | `test/plugin/` | A peer of another AS takes the address of a member whose paths Graceful Restart retained: those paths are gone when its session is up (AC-41, AC-57) | exists; green ten times, seen red |
| `gr-dynamic-member-as-change-late-peer` | `test/plugin/` | A third peer that comes up after that is not sent the paths of the departed AS (AC-57) | exists; green ten times, seen red |
| `filter-irr-reference-refused` | `test/parse/` | `ze config validate` refuses an AS number, a variable and a malformed name, each with its level and its fix (AC-13) | green including levels and fixes |
| `filter-irr-export-refused` | `test/parse/` | `ze config validate` refuses the filter in an export chain, in both forms, and says it runs on import (AC-29) | exists; green |
| `filter-wire-irr-name-refused` | `test/plugin/` | A started ze leaves out the peer whose chain names an AS number, reports it, and runs the other peer (AC-13) | exists; green ten times |
| `filter-wire-irr-variable-refused` | `test/plugin/` | A started ze leaves out the dynamic group whose chain names the filter through a variable, reports it, and runs the configured peer (AC-13, group) | green, 80 stress runs without a failure, promoted in cb8d908e9c |
| `filter-wire-irr-root-refused` | `test/plugin/` | Ze does not start when the chain of the `bgp` root names something the filter does not serve, and says which chain, value and fix (AC-13, `bgp` root) | green, 80 stress runs without a failure, promoted in cb8d908e9c |
| `filter-irr-shared-set-commands` | `test/plugin/` | `update irr` and `clear irr as-set` on a set two sessions share act on both, and leave a session on another set alone (AC-34) | green, 80 stress runs without a failure, promoted in cb8d908e9c |
| `irr-restart-two-sets-one-as` | `test/plugin/` | After a restart with no IRR server, two sessions of one AS each enforce the stored list of their own set (AC-20) | green, 80 stress runs without a failure, promoted in cb8d908e9c |
| `value-bgp-filter-plugin` | `test/editor/completion/` | Tab on an import chain offers `bgp-filter-irr` beside the policy statements, and on an export chain it does not (AC-26) | green, 80 stress runs without a failure, promoted in cb8d908e9c |
| `gr-dynamic-member-idle` | `test/plugin/` | A member with `connect-retry 1` and a Restart Time of 120 seconds keeps its routes at a third peer past two idle times, and is removed once the retention ended (AC-42) | green, 80 stress runs without a failure, promoted in cb8d908e9c |
| `doctor-plugin-filter-reference` | `test/parse/` | `ze doctor` names only the undefined reference (AC-25) | exists; green |
| `irr-one-session-changes-set` | `test/reload/` | One session's set changes live while the other keeps passing routes | exists; green ten times |
| `irr-policy-rollback` | `test/reload/` | A failed commit leaves both policies in force | exists; green ten times |
| `irr-opt-out-commit-window` | `test/reload/` | Opt-out and a stricter chain in one commit, under a steady stream of UPDATEs, then the reverse: no route outside both configurations reaches Adj-RIB-In | exists; green ten times |
| `irr-reference-change-readmits` | `test/reload/` | Bare to named on a live session, with prefixes held, and the routes arrive | exists; green ten times |
| `filter-wire-irr-two-transports` | `test/plugin/` | Unchanged verdicts internal and forked | exists; green |
| the existing IRR `.ci` files, converted to the bare form, assertions kept | `test/plugin/`, `test/reload/`, the plugin's smoke file | AC-15, AC-20 | converted; green |

Three tests have the number form itself as their subject, so they cannot keep
their assertions: `TestExtractASNFromFilter` is now `TestUndeclaredFilterNamesReject`, and
`TestExternalIRRTemplateStage1AndResolution` and `filter-wire-irr-name-refused.ci`
are rewritten to prove the refusal. `ze-test-judge` judges each. The conversion
also covers the live spec `spec-irr-filtering-both-directions`, and the wiki and
website pages that show the number form when they are next published.

### Interop Tests
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| `bgp-gr-dynamic-member-as-change-frr` | `test/interop/scenarios/` | FRR, BIRD | AC-41, AC-57, RFC 4724 Section 4.2. One FRR container in a listen range is two routers in turn, and BIRD is the observer. FRR is killed: Ze retains the route of the first router, stale, and BIRD still holds it. FRR starts again at the same address with another AS, with the Forwarding State bit set and no End-of-RIB: BIRD and Ze hold the route of the second router and not that of the first. No idle time and no Restart Time ended the retention | green against FRR 10.7.1 and BIRD 3.4.0; seen red without the engine's purge |

The filter itself changes no wire behavior. It decides which received routes are
kept, and the `.ci` sessions carry real UPDATEs.

## Subsystems changed
- `internal/component/bgp/plugins/filter_irr` - policies per session, the two reference forms, show, check, doctor, restore
- `internal/component/bgp/config` - a chain entry naming a compiled-in plugin alone, its completion, and the filter-reference doctor check
- `internal/component/policy` - a chain attachment may supply names computed at completion
- `internal/plugins/irr` - a binding made while PeeringDB was silent says so
- `internal/component/resolve/irr` - the AS-SET name form a filter declaration can name, and the binding member
- `internal/component/resolve/peeringdb` - an AS number PeeringDB does not hold is an answer, told apart from no answer
- `internal/component/bgp/filterapi` - a plugin registers what its filter names take in plain words, and that they take no variable, for the refusal of a chain name
- `internal/component/bgp/reactor` - the AS a dynamic member learned, its idle time, the end of its session and of its retained paths, and the order of parked changes
- `internal/component/bgp/retention` - the event that ends the retention of a peer
- `internal/component/bgp/plugins/gr` - the LLGR deadline, that event and the down of a session that never came up
- `internal/component/bgp/fsm` - the transitions queued behind a callback that panics still run
- `internal/component/bgp/format` - the member `negotiated-only` of the JSON state event
- `internal/component/bgp/server` - the same fact on the typed state event
- `internal/component/bgp/plugins/cmd/peer` - the refusal of an inspection names `ze show event delivery`
- `internal/component/bgp/plugins/cmd/rib` - the node and the argument of the hidden command `request bgp rib query-retained <peer>`, and the interface zone in the `peer` argument of six commands under `request bgp rib`, plus the deadline argument of `source mark-stale`
- `internal/component/bgp/plugins/rib` - the count of stale routes at one address, cleanup of an empty cycle and expiry by family when the GR plugin stops
- `internal/core/bgp/ribevents` - the query command and the one count the reactor and `bgp-rib` share
- `internal/component/plugin/server` - the startup reader gives state calls to a worker, a refusal keeps its fix on the way to a plugin, the answer of `ze request quiesce` has one fix line, and the engine emits an event and waits until each subscriber applied it
- `internal/component/plugin/ipc` - a socket can receive the startup receipt before a state reply finishes, with the next request still waiting for that reply
- `internal/component/plugin/process` - a subscriber that failed to apply an event is told apart from one that did not finish in time
- `internal/component/plugin` - the facts of a peer say that its session only negotiated
- `internal/core/opererr` - the text of a refusal without the fix lines inside it
- `pkg/zefs` - what two IRR state keys hold, in their descriptions
- `pkg/plugin/rpc` - the typed state event says that a session only negotiated
- `internal/le/site/terminaldemo` - the IRR cards' text

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | Description text of the filter's `irr` container, with no new config leaf; the LLGR deadline of `source mark-stale` and the node of the hidden command `request bgp rib query-retained <peer>` in `internal/component/bgp/plugins/cmd/rib` |
| YANG validation constraints | Yes | The type `scoped-peer-address` takes a peer address, with its interface zone when it is IPv6 link-local. The argument of the hidden command has it, and the `peer` leaf of six commands under `request bgp rib` now has it in place of the type with no zone: `inject`, `withdraw peer`, `mark-stale`, `purge-stale`, `attach-community` and `delete-with-community` |
| YANG custom validators | Yes | Chain references are checked by the plugin's config verifier |
| CLI commands/flags | Yes | One hidden command, which `bgp-rib` answers (`internal/component/bgp/plugins/rib`) and whose name and answer are in `internal/core/bgp/ribevents`. An operator who types it is refused, with `show rib bgp` and its received paths as the fix |
| CLI grammar (keyword before value) | Yes | The hidden command `request bgp rib source mark-stale` takes `long-lived-remaining` before the remaining duration in nanoseconds. Operator grammar stays the same |
| Editor autocomplete | Yes | The chain offers a plugin's default filter |
| Functional test for new RPC/API | Yes | Functional Tests above |
| Pipe completeness | Yes | `show bgp irr` pipes answer per policy |
| Env var registration | N-A | None |
| Doctor check for runtime dependencies | Yes | No new dependency; existing findings name the session |
| Doctor code per problem class | Yes | Startup uses `doctor-bgp-irr-list-missing` when the first read takes too long. New codes include `doctor-bgp-irr-members-full`, the member cap reached, `doctor-bgp-departed-paths-kept`, the paths of a departed AS that could not be purged, and `doctor-bgp-retention-unanswered`, an idle member that stays because `bgp-rib` did not say whether it retains its paths (`docs/architecture/doctor-and-health-checks.md`) |
| Plugin event (new event or event member) | Yes | `bgp-gr/retention-ended`, which the engine emits and `bgp-gr` applies, and the member `negotiated-only` of the state event |
| Prometheus counters/metrics | N-A | The refresh metrics are the owner's and stay per set |
| BGP family surface (new SAFI / capability / attribute) | N-A | None |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | the IRR feature record |
| 2 | Config syntax changed? | Yes | `docs/guide/configuration.md`, `docs/guide/bgp-policy.md`, `docs/architecture/config/syntax.md` |
| 3 | CLI command added/changed? | Yes | `docs/guide/command-reference.md` |
| 4 | API/RPC added/changed? | Yes | `docs/architecture/api/commands.md` where it describes `show bgp irr`, and the hidden command `request bgp rib query-retained <peer>` |
| 5 | Plugin added/changed? | Yes | `docs/guide/plugins.md` |
| 6 | Has a user guide page? | Yes | `docs/guide/irr-filtering.md` |
| 7 | Wire format changed? | No | |
| 8 | Plugin SDK/protocol changed? | Yes | `docs/architecture/api/process-protocol.md`: startup receipts during a pending state call, the filter name `default`, and how a plugin applies `bgp-gr/retention-ended`; `docs/architecture/api/json-format.md` and `docs/architecture/api/ipc_protocol.md` for `negotiated-only` |
| 9 | RFC behavior implemented, changed, or newly proven? | Yes | `docs/guide/graceful-restart.md` tells the operator when a retention ends, and that no idle time ends one (RFC 4724 Section 4.2, RFC 9494 Section 4.2); `docs/guide/bgp-peering.md` says how long a member with no session stays; `docs/architecture/testing/interop.md` has the new scenario and two facts about FRR |
| 10 | Test infrastructure changed? | Yes | `docs/architecture/testing/interop.md` lists the new scenario. The mock IRR server also serves the hierarchical set `AS64500:AS-CUSTOMERS`, and the prefixes registered to AS65004 itself |
| 11 | Affects daemon comparison? | No | |
| 12 | Internal architecture changed? | Yes | `docs/architecture/bgp/filter-irr.md`, `docs/architecture/irr-owner.md`, `docs/architecture/behavior/peer-lifecycle.md`, `docs/architecture/behavior/fsm.md`, `docs/architecture/forward-congestion-pool.md`, `docs/architecture/plugin/rib-storage-design.md` |
| 13 | Route metadata keys added/changed? | No | |
| 14 | Prometheus counters added/changed? | No | |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | Yes | the filter's declared filters, with its bus messages unchanged; `bgp-gr` receives `bgp-gr/retention-ended` (`docs/architecture/plugin/plugin-relationships.md`); the hidden command of `bgp-rib`; the event codes `doctor-bgp-departed-paths-kept` and `doctor-bgp-retention-unanswered` (`docs/architecture/doctor-and-health-checks.md`) |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | see Documentation Verified for the changed claims and their producers |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | every `bgp-filter-irr:65001` example in `docs/` and the IRR demonstration |

## Design presentation

### What changes

An IRR import filter follows the session. The operator writes `bgp-filter-irr`
once, in a peer, a group or globally, and each session enforces its own AS-SET.
A chain may also name an AS-SET directly. Two sessions with one neighbor AS no
longer share a list by accident.

In a listen range, what belongs to a session ends with it. The next peer at an
address is judged by its own AS, and gets none of the routes or the holds of the
peer before it. The routes Graceful Restart retains are the exception: they last
as long as the retention does, and no idle time of the group ends them.

### Before and after

1. **Two sessions of one AS.** Peer `london` names AS-LON and peer `paris` names
   AS-PAR, both AS 65001. Before: both enforce whichever set the last configure
   met first. After: `london` accepts AS-LON's prefixes, `paris` accepts
   AS-PAR's, always.

2. **The reference.** Before:

   ```
   import { filters [ bgp-filter-irr:65001 ]; final accept; }
   ```

   After:

   ```
   import { filters [ bgp-filter-irr ]; final accept; }
   ```

3. **A named set.** New. No `session irr` block is needed:

   ```
   import { filters [ bgp-filter-irr:AS-TEST ]; final accept; }
   ```

4. **`show bgp irr`.** Before, one row for AS 65001 listing both peers and one
   set. After, one row for `london` with AS-LON and one for `paris` with
   AS-PAR, each saying the set came from the peer's configuration.

5. **A listen range.** Before, `bgp-filter-irr:$remote_as` rejects every route of
   a member whose AS no configured peer has. After, the bare form filters each
   member by its group's set, or by the set of the AS it connected with.

6. **The opt-out.** `session irr enable disable` is documented as taking the
   peer out of IRR filtering. Before, a chain that names the filter still
   rejects every route of such a peer, or judges it by another peer's list.
   After, the bare form passes the peer's routes to the rest of the chain.

7. **The number form is gone.** `bgp-filter-irr:65001` and
   `bgp-filter-irr:$remote_as` are refused like any name the filter does not
   serve, and the message gives the forms it takes. A commit that holds one is
   refused. At start ze leaves out the peer that holds one, reports it and runs
   the others; at the `bgp` root it does not start. Every configuration, test,
   demonstration and page in the repository is converted in this work.
   If a policy statement is called `bgp-filter-irr`, the bare name still runs
   that statement. The fix offers `bgp-filter-irr:default` so it runs the filter.

8. **One commit, two parts.** A commit opts a peer out of IRR filtering and adds
   the filter `STRICT` to its chain. The IRR filter applies before BGP does.
   While the commit applies, the old chain still gets the old IRR answer, so no
   route slips in with neither filter, except the one case in choice C-2. The
   same holds if the commit is rolled back.

9. **A neighbor of a listen range that restarts.** The group `ix` accepts its
   neighbors from a range, with `bgp-gr` and `bgp-rib` loaded:

   ```
   group ix {
       connection {
           remote { ip dynamic; connect false; range [ 192.0.2.0/24 ]; max-peers 200; }
           local { ip 192.0.2.1; accept true; }
       }
       session {
           asn { local 65000; }
           family { ipv4/unicast { prefix { maximum 10000; } } }
           capability { graceful-restart { short-lived { restart-time 120; } } }
       }
       timer { connect-retry 30; }
       filter {
           import { filters [ bgp-filter-irr ]; final accept; }
           export { final accept; }
       }
   }
   ```

   The neighbor at 192.0.2.7 announces a Restart Time of 120 seconds and loses
   its connection. Before: 30 seconds later ze removes the member `dyn-192.0.2.7`
   and withdraws its routes, 90 seconds before the Restart Time ends. After: the
   member and its routes stay until the neighbor is back or its retention is over,
   the Long-Lived Stale Time included when it negotiated one. The first
   `connect-retry` that ends after that removes the member.

10. **Another AS at the same address.** The neighbor of item 9 was AS 65003 and
    leaves for good, and a router of AS 65004 takes 192.0.2.7. Before: ze refuses
    it with Bad Peer AS until the member is gone, although no configuration names
    AS 65003. After: ze accepts it, withdraws the routes it retained for AS 65003
    before the new session is up, and filters the new one by the set of AS 65004.

11. **What the operator sees.** `show bgp peer` lists `dyn-192.0.2.7` with no
    session while its routes are retained, and the member counts toward
    `max-peers 200`, so the group needs room for neighbors that restart. When
    `bgp-rib` does not say whether it retains the routes, the member stays and
    `show errors` has `doctor-bgp-retention-unanswered` with the command to run.
    When the routes of AS 65003 cannot be purged, ze closes the session of AS 65004
    and `show errors` has `doctor-bgp-departed-paths-kept` with its fix.

12. **A slow local store.** Previously the first UPDATE could reach the filter
    before it loaded a stored list. Ze now waits up to 2.5 seconds by default
    for publication. If that wait expires, Ze warns and continues to reject
    announcements that need the missing list until the reader publishes it.
    A filter running in its own process can now report that it has started
    even if the engine is still reading the list.

13. **The GR plugin stops.** Previously the neighbor's stale routes could stay
    indefinitely. With 30 seconds of LLGR left for IPv4 and 90 for IPv6,
    `bgp-rib` expires IPv4 after 30 seconds and IPv6 after 90.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Keep the AS index and make the suffix optional | The two sessions would still share one list |
| Have config load rewrite the bare form to the session's AS-SET | Config load would read an IRR leaf, which a generic component must not know, and discovery has no answer at load |
| Add session identity to the `filter-update` message | The protocol already offers `peer-name` and `peer-group` to any filter that asks |
| Add a "default" flag to the filter declaration | A declaration named `default` says the same with no protocol change |
| Learn dynamic members from BGP state events | Config load refuses a peer whose bus lines withhold state from a filter that asks for it, so configurations that load today would be refused. An up can arrive after the first UPDATEs, and a late down could remove a newer session's policy |
| Delay only the opt-out until the commit completes | A wider set, a new reference and a changed AS open the same gap. One rule over both configurations closes all of them |
| Let the idle time of a member end its retention | RFC 9494 Section 4.2 says that the stale routes MUST be retained until the session is back or their time is over |
| Keep a copy of the retention, or a second timer, in the reactor | `bgp-rib` alone knows what is retained, and a copy could disagree with it. The reactor asks when it needs the answer |
| Wait for the store before reading a separate process's startup reply | A slow local read would consume the whole startup timeout even when the filter already answered. The reply can finish first because it has its own request ID |
| Use one deadline for all families | The earlier family's stale routes would survive too long or the later family's would be lost early. Each family keeps its own deadline |
| Keep the number form beside the bare one | Thomas ruled it out: nothing is released, so the repository changes and the form goes |

### Documents departed from

`docs/architecture/bgp/filter-irr.md`, "The decisions", in six places. The page
was corrected in this work and says now what follows "After this work".

- **What the operator writes.** The page said `bgp-filter-irr:$remote_as`. After this work it says `bgp-filter-irr`, or `bgp-filter-irr:AS-TEST` for a named set.
- **Listen ranges.** The page said a listen-range template contributes no stored reference. After this work the group's own AS-SET is fetched at configure, and a member's AS adds its set once the member sends routes.
- **Declared names.** The page said the plugin declares one AS number pattern. After this work it declares `default` and the AS-SET pattern.
- **Fields read.** The page said the filter reads the announced and withdrawn prefixes. After this work it also reads the peer's name and group.
- **Who holds prefixes.** The page said only an AS the configuration enrolls holds anything. After this work a session holds when a list stands behind its reference, members of listen ranges included.
- **One configuration per route.** The page said a route is judged wholly by one configuration. After this work that holds except while a commit applies, when every configuration in play that has the reference must accept.

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | The numeric reference after this work | (a) keep it with a commit warning, and remove it later; (b) remove it now and convert the repository; (c) keep it for good | (b). Thomas, 2026-12-19: "NOT release do not need warning and shit - change the repo - be done !" |
| C-2 | One UPDATE can cross a commit inside a slow, separate-process filter and pass although neither configuration accepts it (R-6). Every filter a plugin judges from its own configuration has this gap today | (a) recommended: accept it here, document it, and fix it for all those filters in a spec of its own, written before this one closes; (b) make BGP wait, in this work, for import evaluations that began on a replaced chain before a commit completes | (a). Thomas, 2026-12-19: "approved, number form removed now, C-2 option a" |

The spec that option (a) of C-2 asks for is
`plan/release/fixes/spec-irr-policy-per-session-evaluation-crosses-commit.md`.
R-6 says what its research found beyond the one UPDATE of C-2.

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- the failing unit test and the failing `.ci` tests; a chain may name a compiled-in plugin alone
   - Tests: the Wiring Test table, `TestPluginNamedAloneIsItsDefaultFilter`
   - Verify: the bare form loads and reaches the plugin, and the session tests still fail
2. **Phase: Policy identity** -- dataset references, session and group policies, snapshot, interest, reader, re-admission
   - Tests: AC-1 to AC-7, AC-10 to AC-18, AC-29, AC-30, AC-33
3. **Phase: Lifecycle** -- rollback, restore, dynamic members, the unconfirmed binding
   - Tests: AC-8, AC-9, AC-19 to AC-22, AC-32, AC-34, AC-36 to AC-40
4. **Phase: Operator surfaces** -- show, check, doctor, completion
   - Tests: AC-23 to AC-27
5. **Phase: Cost** -- benchmark before and after
   - Tests: AC-28
6. **Phase: Documentation and demonstration** -- the pages above, and the IRR demonstration on the bare form with its chapters, contents screen, terminal size and `show | compare` after every load kept
   - Tests: AC-35
7. **Phase: What ends with a session** -- the AS, the idle time and the retained paths of a listen-range member, the end of a retention, the down of a session that never came up, and the refusals this work met
   - Tests: AC-41 to AC-68

### Critical Review Checklist

| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N has an implementation at file:line |
| Feature completeness | Every user story has a working path, no broken links |
| Correctness | No verdict, held prefix, row or finding is selected by an AS number alone, except the dataset PeeringDB binds to it |
| Naming | JSON keys kebab-case; `selected-by` values documented |
| Data flow | Config load names no plugin; the filter fetches nothing |
| Operator errors and doctor codes | Every refusal names the peer, the value and the fixing command |
| Rule: fail closed | A missing session, group, member or list rejects; only the opt-out passes |

### Deliverables Checklist

| Deliverable | Verification method |
|-------------|---------------------|
| Import refusals suggest the plugin even when a statement uses its name | `./le test unit pkg path ./internal/component/bgp/config/ run TestUndeclaredFilterRefusalAvoidsShadowedName` applies the fix and checks which filter runs |
| Sessions of one AS enforce separate lists and explain their verdicts | `./le --name session test bgp plugin --pattern filter-irr-two-sets-one-as` checks received routes, show and check with the filter internal and forked |
| Changes to a shared list reach only its users | `./le --name session test bgp plugin --pattern filter-irr-shared-set-commands` exercises update and clear |
| Stored lists survive a restart without an IRR server | `./le --name session test bgp plugin --pattern irr-restart-two-sets-one-as` checks both sessions after restart |
| A slow state read leaves startup responsive | `./le test unit pkg path ./internal/component/plugin/server/ run TestStartupReceiptDuringStateRead` checks the startup receipt and the order of state replies |
| Listen-range members use the current session's AS | `./le --name session test bgp plugin --pattern filter-irr-dynamic-member` replaces the neighbor at the same address |
| The idle timer preserves retained routes and releases the member after retention | `./le --name session test bgp plugin --pattern gr-dynamic-member-idle` checks the route at a third peer and the eventual removal |
| LLGR routes expire by family even if the helper stops or a withdrawal blocks | `./le test unit pkg path ./internal/component/bgp/plugins/gr/ run TestLLGRExpiryWithoutGR` and `./le test unit pkg path ./internal/component/bgp/plugins/rib/ run TestLLGRExpiryBeforeOutputJoin` check both deadlines |
| A replacement AS cannot inherit the previous AS's routes | `env INTEROP_SCENARIO=bgp-gr-dynamic-member-as-change-frr ./le test integration interop` uses FRR as the neighbor and BIRD as the observer |
| The guide and recorded lesson show session and named-set references | `rg -n 'bgp-filter-irr' docs/guide/irr-filtering.md demos/terminal/topics/irr` checks the examples. `node --test --test-name-pattern irr-filter website/tools/lab-player.test.mjs` checks the recorded chapters and output order |

### Security Review Checklist

| Check | What to look for |
|-------|-----------------|
| Input validation | `TestReferenceNameForms` checks the declared and accepted AS-SET spellings. Numeric suffixes, variables and invalid components must be refused before they select a stored key. A fix must preserve import direction and avoid selecting a same-named statement |
| Session isolation | `TestUnmatchedSessionRejects` and `TestCommitWindowAcceptsNeitherHalf` check that an unknown session cannot borrow another peer's list and that every applicable policy must accept during a commit. Check the separate in-flight evaluation case in R-6 |
| Missing data | `TestIRRStartupBoundsBlockedRead` checks rejection until publication. Withdrawals still pass. `TestUnconfirmedBindingIsShownUntilPeeringDBAnswers` checks that a failed lookup cannot appear as confirmed registration |
| Resource limits | `TestMemberCapRejectsAndHoldsNothing` checks that excess members add no held prefixes. Confirm that repeated idle queries count stale paths without building route rows and that warnings are limited per member |
| Authorization and disclosure | `TestQueryRetainedIsInternal` checks that operators cannot call the hidden query. The socket startup worker must use the existing state grants and return each answer only to the request that owns its ID |
| Retained path ownership | `TestStaleCommandsActOnOneZone` checks isolation across links. `TestLLGRDeadlineRefusals` checks that malformed deadlines cannot replace the existing timer or change a route. A failed purge must close the new session before it can advertise the departed AS's paths |

## Checklist

### Goal Gates (MUST pass)
- [x] Every AC in the table demonstrated
- [x] Every user story has a working path and a passing test
- [x] Wiring Test table complete: every row a concrete test name, none deferred
- [x] The targeted tests pass in the main checkout: `./le test unit pkg path ./internal/component/bgp/plugins/filter_irr/`, `./le test unit pkg path ./internal/component/bgp/config/`, `./le test unit pkg path ./internal/plugins/irr/`, `./le test unit pkg path ./internal/component/resolve/irr/...`, `./le test unit pkg path ./internal/le/site/terminaldemo/`, and the named IRR files of `./le test functional plugin` and `./le test functional reload`
- [x] Feature code integrated (`internal/*`, `cmd/*`), not library-only
- [x] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [x] Architectural Verification table filled, including registration over hardcoding
- [x] Critical Review passes, and `ai/rules/quality.md` is satisfied
- [x] Every A-N confirmed or broken, none `unvalidated`
- [x] Every item this spec did not do is a spec of its own, named here, in its own bucket

### TDD
- [x] Tests written
- [x] Tests FAIL (paste output)
- [x] Tests PASS (paste output)
- [x] Boundary tests for all numeric inputs
- [x] Functional `.ci` tests for end-to-end behavior
- [x] Interop tests for protocol features: the scenario `bgp-gr-dynamic-member-as-change-frr`

### Closure
- [x] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [x] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [x] Any lesson routed to its governing surface under `ai/rules/planning.md`
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove plan/release/fixes/spec-irr-policy-per-session.md` only, in the same `./le commit create` script

## Implementation Summary

### What Was Implemented

The evaluator selects policy by the session's name and remote AS. A named
reference fixes the set for that reference. The owner shares stored data by
set, tracks when PeeringDB could not confirm a binding and keeps a previously
bound set on failure. Commands, doctor, refresh, restoration and rollback
follow the same interests. The socket reader can acknowledge startup while
the first state request waits.

A listen-range member keeps its place while it has retained paths. A new AS
at its address waits for the old retention to end and the purge to succeed.
The RIB owns each family's original expiry even after the helper stops.

**Risks & observations.** R-1 and R-2 cap the number of members and keep
them on a failed sweep. R-5 still allows an unnecessary fetch when a policy
statement shadows the plugin name. R-6 has a separate owner below. A retained
member occupies a slot, and each idle check counts that address's stale
paths under a read lock (R-7, R-8). A blocked store leaves announcements
that require missing data rejected (R-9). The family timers cover R-10
and R-11, though a blocked writer can still delay withdrawal on the wire.

### Bugs Found/Fixed

- The original evaluator gave 16 wrong verdicts in 32 in
  `TestSessionsOfOneASNEnforceTheirOwnSets`. Session lookup now distinguishes
  both lists on every configure.
- `TestUndeclaredFilterRefusalAvoidsShadowedName` applies the suggested fix
  even with a same-named policy statement. `TestStartupReceiptDuringStateRead`
  covers readiness while a state reply waits.
- An idle member used to lose retained paths. The idle and AS replacement
  scenarios exercise opposite decisions. `TestLLGRExpiryBeforeOutputJoin`
  checks that a blocked withdrawal cannot keep stale input.
- `rows.go sessionSelected` and `config.go parseIRRConfig` were hardened in `a68c5630c8` (code-1 and code-2) to preserve all configured peer names and match exact enrolled names, exact configured names, exact IP addresses, then unambiguous case-folded names, verified by `TestIRRPeerSelectorUsesTheExactSession` and `test/plugin/filter-irr-peer-case.ci`.

### Documentation Updates

The verification table below maps the Documentation Update Checklist to
the source functions and commits. The approved changes to the six decisions
in `docs/architecture/bgp/filter-irr.md` are in the policy, lifecycle and
startup edits. No additional file, network service, privilege or binary
is required by the daemon. The existing store and resolver checks still apply.

### Deviations from Plan

Thomas chose C-2(a) for an evaluation spanning an entire commit. The
separate spec below owns that change. The widening to startup, dynamic peers
and family expiry is included in the acceptance criteria.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|-----------------------|----------------|--------|
| Coverage | The planned deliverables and security checks were missing from the document | The work spans both policy and retention | Checklist review | Added both tables and checked their rows below |
| Lookup | A command matched the first peer ignoring case | The resolver permits peers distinct only in case | Review code-1 | Exercise check and limit with conflicting names |

## Implementation Audit

### Requirements from Task

| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Session reference and inheritance | Done | `policy.go policies` | AC-3 to AC-9 |
| Named reference | Done | `policy.go referenceOf` | AC-10 to AC-12 |
| Independent enforcement and shared data | Done | `snapshot.go rulingOf`, `stored.go read` | AC-1, AC-2 |
| Keep failed discovery distinct | Done | `owner.go discoverASN` | AC-7 to AC-9 |
| Remove numeric suffixes | Done | `filter_irr.go filterDecls` | AC-13, AC-15 |
| Startup and session lifetime | Done | `startup_wire.go joinStartupInitialization`, `dynamic_peer_as.go dropDepartedAS`, `rib_source_mutation.go expirePhysicalFamily` | AC-20, AC-41 to AC-68 |

### Acceptance Criteria

| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `snapshot.go rulingOf` | Separate lists per AS session |
| AC-2 | Done | `stored.go read` | Reuse a stored list |
| AC-3 | Done | `config.go parsePeerIRR` | Peer selects list |
| AC-4 | Done | `policy.go policies` | Group inheritance |
| AC-5 | Done | `policy.go importReferences` | Shared import chain |
| AC-6 | Done | `owner.go discoverASN` | PeeringDB registration |
| AC-7 | Done | `resolver.go discover` | No registration |
| AC-8 | Done | `datasets.go writeBinding` | Unanswered lookup |
| AC-9 | Done | `owner.go discoverASN` | Keep prior binding |
| AC-10 | Done | `policy.go referenceOf` | Explicit AS-SET |
| AC-11 | Done | `policy.go policies` | Named overrides disable |
| AC-12 | Done | `pointer.go ReferenceASSet` | Hierarchical spelling |
| AC-13 | Done | `external_filters.go judgeKnownChainRef` | Refuse obsolete forms |
| AC-14 | Done | `snapshot.go rulingOf` | Session opt-out |
| AC-15 | Done | `filter_irr.go filterDecls` | Convert users |
| AC-17 | Done | `state.go followLocked` | Replace one policy |
| AC-18 | Done | `state.go interest` | Drop unused interest |
| AC-19 | Done | `config_tx.go rollback` | Restore after rollback |
| AC-20 | Done | `stored.go start and startup_wire.go joinStartupInitialization` | Bound first publication |
| AC-21 | Done | `live_restore.go prepareRestore` | Restore both lists |
| AC-22 | Done | `members.go meetSession` | Follow dynamic AS |
| AC-23 | Done | `rows.go renderIRRStatus` | Count distinct policies |
| AC-24 | Done | `rows.go showIRRCheck` | Explain the peer's answer (`a68c5630c8`) |
| AC-25 | Done | `filter_reference_doctor.go checkServedMember` | Check served references |
| AC-26 | Done | `reference_source.go filterReference` | Import completion |
| AC-27 | Done | `external_filters.go defaultFilterRef` | Policy wins collisions |
| AC-28 | Done | `filter_irr.go evaluate` | Accepted UPDATE cost |
| AC-29 | Done | `external_filters.go runsAt` | Reject export |
| AC-30 | Done | `policy.go policies` | Unenforced list |
| AC-32 | Done | `members.go promote` | Address reused |
| AC-33 | Done | `snapshot.go policies` | AS changes at commit |
| AC-34 | Done | `stored.go read` | Refresh and clear |
| AC-35 | Done | `scenarios_routing.go requireIRRNamedSet` | Recorded examples |
| AC-36 | Done | `snapshot.go rulingOf` | Opt-out during commit |
| AC-37 | Done | `window.go complete` | Rejected commit |
| AC-38 | Done | `readmit.go retain` | Keep holds on edit |
| AC-39 | Done | `members.go room` | Cap new members |
| AC-40 | Done | `window.go complete` | Overlapping transactions |
| AC-41 | Done | `dynamic_peer_as.go dropDepartedAS` | Purge before new AS |
| AC-42 | Done | `dynamic_peer_idle.go removeIdleDynamicPeer` | Remove only after expiry |
| AC-43 | Done | `reactor_dynamic.go publishDynamicResolution` | Publish learned AS |
| AC-44 | Done | `members.go meetSession` | Member visibility |
| AC-45 | Done | `window.go refuseFullWindow` | Bound kept configs |
| AC-46 | Done | `members.go dropEnded` | Reconnect during sweep |
| AC-47 | Done | `members.go sweep` | Release member slot |
| AC-48 | Done | `readmit.go keepLocked` | Release orphan holds |
| AC-49 | Done | `readmission.go readmissionOf` | Session refresh remedy |
| AC-50 | Done | `stored.go writeInterest` | No store wait at completion |
| AC-51 | Done | `session_connection.go connectionEstablished` | Release lock before write wait |
| AC-52 | Done | `dynamic_peer_idle.go stopIdleTime` | Stop idle check during session |
| AC-53 | Done | `peer_session_end.go endNegotiatedSession` | Unannounced refusal |
| AC-54 | Done | `dynamic_peer_idle.go holdsConnection` | Keep pending socket |
| AC-55 | Done | `reactor_dynamic.go removeRefusedMembersLocked` | Undo rejected groups |
| AC-56 | Done | `reactor_peers.go releasePeerForwardingLocked` | Release forwarding |
| AC-57 | Done | `source_policy_reload.go runRetainedPurge` | End retention first |
| AC-58 | Done | `source_policy_reload.go runRetainedPurge` | Purge despite refusal |
| AC-59 | Done | `gr.go handleNegotiatedOnlyDown` | Negotiated only |
| AC-60 | Done | `source_policy_reload.go retainedPurgeError` | One actionable fix |
| AC-61 | Done | `dispatch_registry.go carriedCallError` | Preserve nested cause |
| AC-62 | Done | `session_facts.go peerInspectionPreviewError` | Inspection remedy |
| AC-63 | Done | `forward_pool.go overflowItemFollows` | Replay ordering |
| AC-64 | Done | `quiesce.go quiesceAll` | Quiesce remedy |
| AC-65 | Done | `fsm.go drainPending` | Drain after panic |
| AC-66 | Done | `rib_source_mutation.go armPhysicalExpiryLocked` | Family-specific deadlines |
| AC-67 | Done | `rib_source_mutation.go retainPhysicalStateLocked` | Transfer earlier deadlines |
| AC-68 | Done | `rib_source_mutation.go expirePhysicalFamily` | Expire before joining writers |

### Tests from TDD Plan

| Test | Status | Location | Notes |
|------|--------|----------|-------|
| Policy, commands, config and storage | Green | Unit Tests above, `plugins/filter_irr`, `bgp/config`, `plugins/irr`, `resolve/irr` | Includes offline loads, unconfirmed bindings and stored replies |
| Session, expiry, command errors and wire events | Green | Unit Tests above, `bgp/reactor`, `plugins/gr`, `plugins/rib`, `plugins/cmd/rib`, `plugin/server`, `plugin/ipc` and `ribevents` | Scoped runs under the race detector |
| Functional Tests above | Green | `test/parse`, `test/editor/completion`, `test/plugin`, `test/reload` | Seven promoted cases including `filter-irr-peer-case.ci` each passed 80 stress-repro invocations with any failure fatal |
| FRR and BIRD | Green | `test/interop/scenarios/bgp-gr-dynamic-member-as-change-frr` | Positive rerun at cb8d908e9c in 1m45 |
| BenchmarkEvaluate | Meets AC-28 | Filter benchmark | Ten runs each, one prefix, medians of 1483 to 1531 ns and 1477.5 to 1513 ns for 1 and 1000 sessions. Allocations fell from 21 to 18 in both cases |

On 2026-12-19 the main session saw all 33 unit and nine functional negative
controls fail. Examples include `--- FAIL: TestLLGRDeadlineRefusals` with
`An error is expected but got nil.` when the family default was admitted,
and the editor failing step 6 without `bgp-filter-irr` on import. Disabling
`runRetainedPurge` in `dropDepartedAS` failed interop assertion 11. BIRD
kept 10.89.1.0/24 beside 10.89.2.0/24. The scenario passed with the purge.

The additional whole reactor package run had two failures outside these
scenarios. `TestStopEndsTheWaitOfAnInboundConnection` passed 12 repeats.
`TestRFC2545SelectedRefreshOnFlip` reproduced the next-hop signature
mismatch four times. The same failure predates this work in
`plan/handover/2026-12-09-reachability-audit-fixes.md`.

### Files from Plan

| File | Status | Notes |
|------|--------|-------|
| BGP config, filter, owner, resolve, editor | Present | Files Exist and AC rows give the new files and the existing functions changed |
| Reactor, GR, RIB, plugin server and IPC | Present | Covers retained paths, startup, ordering and errors |
| Guides, design pages, tests, fixtures and demonstration | Present | Documentation Verified, Files Exist and Goal Validation |

### Audit Summary

- **Total items:** 66 acceptance criteria in the approved table
- **Done:** 66
- **Open:** 0
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 0 after approval

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Bare reference | Functional | `filter-irr-group-policy` and `filter-irr-dynamic-member` select inherited and discovered sets |
| Named reference | Functional | `filter-irr-named-set` and `filter-irr-hierarchical-set` enforce the stated set |
| Isolate sessions and share data | Functional | `filter-irr-two-sets-one-as`, its forked twin, and `filter-irr-peer-case` check accepted/rejected prefixes and exact case-sensitive peer selectors. `filter-irr-shared-set-commands` checks the impact of update and clear |
| Handle failed discovery | Unit | `TestSilentPeeringDBKeepsBoundSet` keeps the previous set. `TestUnconfirmedBindingIsShownUntilPeeringDBAnswers` checks the visible reason |
| Remove numeric references | Parser and editor | `filter-irr-reference-refused` rejects the former spelling. `value-bgp-filter-plugin` offers the import reference |
| Recover across restart and a blocked read | Functional and unit | `irr-restart-two-sets-one-as` uses both lists offline. `TestStartupReceiptDuringStateRead` checks non-blocking `runtime-ready`, concurrent state RPC admission, and ordered worker drain |
| Keep retained routes only for their owner | Interop and unit | FRR changed AS at one address. BIRD kept only the new route. `TestLLGRExpiryWithoutGR` and `TestLLGRExpiryBeforeOutputJoin` cover monotonic `long-lived-remaining` expiry without the helper and under a blocked writer |
| Teach both forms | Recorded demonstration | 12-card `irr-filter` recording (`dbb7b55ee0` in `../gh-pages`) rendered at 96 by 26, 1638 events over 415.1 seconds (`irr-filter:named` chapter 10 before `Review`). `node --test website/tools/lab-player.test.mjs` passed 26/26. `TestIRRWalkthrough` validates all 12 cards and zero visible commands after `Review` |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| Keep a running evaluation on its original policy across a full commit | Owner decision C-2(a), R-6 | `plan/release/fixes/spec-irr-policy-per-session-evaluation-crosses-commit.md` |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/irr-policy-per-session-541c144b-ebf6-4d07-a4e4-e797f89ea842.md` |
| `./le spec review check` | CLEAN |
| Rounds | 3 |
| Reviewer lenses used | Logic, security, lifecycle and ordering, style, wiring, scope and documentation |

### Run 1

Scope was the changes for this spec from 6349e09b1b through the lint
corrections. The evaluator and reporting paths were traced separately.
The style pass included changed Go files and the socket reachability of
panic sites. The new invariant checks guard internal construction. No
peer input path to a new panic was identified. The decision pages match
the approved departures.

The security checks covered the reference grammar, missing lists, session
isolation, runtime grants and retention. `members.go room` bounds members
at 4096. `window.go refuseFullWindow` bounds configurations at 16.
`rulingOf` rejects an unknown session and missing required data, with the
separate R-6 limit above. Startup keeps the existing grants, request IDs
and ordered replies. `queryRetainedCommand` is internal and
`retainedAtAddress` counts paths without constructing route rows. Deadline
validation and link-local zones are exercised by `TestLLGRDeadlineRefusals`
and `TestStaleCommandsActOnOneZone`. No additional command execution,
file handling, credential, cryptography or privilege surface was found.

- ISSUE code-1. With two configured names `EDGE` and `edge`,
  `rows.go sessionSelected` used the first case-insensitive match even
  when the operator supplied an exact spelling. `show bgp irr check`
  and `limit peer` could report another session's policy. Restricting
  peer configuration to avoid these names would reject valid sessions.
  The selector must respect the names the configuration permits.

The global prechecks reported unrelated fixture allowance counts in
`netfilter_nft_check_fixture.go` and `privilege_drop_process.go` and
a changed `test/plugin/adj-rib-in-replay-rfc2545-next-hop.ci`.
`./le doc check all` reported stale discovery indexes in
`ai/DOCS-TO-CODE.md` and `ai/CODE-TO-DOCS.md`. The source, command,
drift and digest checks passed. Refresh the generated indexes with
`./le doc index update` after the guide edit and rerun the check.

### Fixes applied

The first selector change prefers enrolled exact names, then addresses
and an unambiguous folded match. `TestIRRPeerSelectorUsesTheExactSession`
exercises the command handlers. The new guide text explains the selector.

### Run 2

Independent review of the selector change found two remaining issues.

- ISSUE code-1 remains open. With enrolled `EDGE` and `edge`, and
  unenrolled `Edge`, `sessionSelected` can report ambiguity before seeing
  the exact unenrolled name. `config.go parseIRRConfig` also drops a
  configured peer with no remote AS during partial startup, which can let
  `EDGE` answer for an incomplete `edge`. Preserve configured spellings
  independently of enrollment. Check exact names before folded candidates.
- ISSUE code-2. `irr_session_policy_fixture.go` checks peers by address.
  Add a daemon regression for check, limit peer and status using names
  that differ only in case. Exercise both unenrolled cases in the unit test.

### Run 3

Independent closing review over `ca3e002955`, `13947723a6`, `1bdd5c38fb`, `a68c5630c8`, and the complete `spec-irr-policy-per-session` change set (plus uncommitted `irrPeerASTest`/`irrPeerASV4Only` constant cleanups in `irr_live_policy_fixture.go` and `irr_shared_set_fixture.go`): **CLEAN (0 BLOCKER, 0 ISSUE, 0 NOTE)**.

- `code-1` **resolved** in `a68c5630c8`: `parseIRRConfig` (`internal/component/bgp/plugins/filter_irr/config.go`) preserves all configured peer names (including incomplete peers without `remote-as`) sorted in `irrConfig.PeerNames`. `sessionSelected` (`internal/component/bgp/plugins/filter_irr/rows.go`) returns sentinel `errIRRPeerNotFound` and resolves strictly in order: exact enrolled name -> exact configured peer name (`slices.BinarySearch`, refusing as not found rather than borrowing another peer or reporting false ambiguity) -> exact IP address -> unambiguous case-folded match across enrolled sessions and all configured `PeerNames`. Verified across `showIRRCheck`, `checkExample`, `unenrolledPeerRefusal`, and `matchedRowsLocked`.
- `code-2` **resolved** in `a68c5630c8`: `TestIRRPeerSelectorUsesTheExactSession` (`rows_test.go`) exercises enrolled `EDGE`/`edge`, unenrolled `Edge`, incomplete `south` (no `remote-as`), unenrolled `north`, unique `West`/`west` + IPv6 canonicalization, `showIRRCheck`, `| limit peer`, `| status`, and folded ambiguity `eDgE`/`North`/`South`. Promoted `test/plugin/filter-irr-peer-case.ci` + `irrPeerCase` (`internal/test/fixture/irr_session_policy_fixture.go`) exercises the live daemon path (80/80 stress-repro pass).
- `ca3e002955`, `13947723a6`, and `1bdd5c38fb` verified at source: monotonic `long-lived-remaining` in GR/RIB/YANG, omitted-GR immediate-LLGR split and `maxFamilyExpiry`, `physicalRemovalEffect` enum and `stopGRExpiryLocked` re-arm guard, `retainsPaths` `ErrConfiguredPluginNotRunning` distinction and `r.ctx` cancel, `signalStop` idle timer stop, `acceptConnection`/`tryCreateDynamicPeerEligible` handoff guards, `DeliveryGraph.HoldsNode` nil guards, connection-scoped `startupRequestTracker` with bounded `startupStateQueueMax = 16` and receive-order `admitStartupStateWrite`, `storeReader.start` `[1ms, 30s]` clamp with `plug.issues` alert and `doctor.go` overdue finding, `filter_reference_doctor.go` dynamic flag and exact chain-scoped fixes, staged `pendingExternalCollector`, and 12-card `irr-filter` demo (`dbb7b55ee0` in `../gh-pages`, `lab-player.test.mjs` 26/26).
- Style pass (`docs/contributing/ze-go-style.md`): `./le go style check` passed on all 37 changed Go files; `gopls check` passed with zero diagnostics; 0 new `panic()` calls introduced across the four commits and no peer-socket path reaches any `BUG:` panic.
- Pre-checks: `./le repo check` (4 unrelated pre-existing findings, 0 in spec scope), `./le test weakened check base origin/main` (1 unrelated dirty `.ci` file, 0 unexplained findings in spec scope), `./le spec citation` (0 citers of `spec-irr-policy-per-session.md` outside the spec itself; `spec-irr-policy-per-session-evaluation-crosses-commit.md` updated in working tree), `website/changes/fragments/irr-policy-per-session.md` matches `website/changes/fragments/README.md`, and `## Design documents` passes `./le spec design check` after adding the two 2026-12-19 `show bgp peer` `docs/architecture/api/commands.md` decision rows.

### Findings fixed

| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| code-1 | ISSUE | Wrong session in operator output | `config.go parseIRRConfig`, `rows.go sessionSelected` | Resolved in `a68c5630c8`; verified in Run 3 |
| code-2 | ISSUE | Command coverage misses name collisions | `rows_test.go TestIRRPeerSelectorUsesTheExactSession`, `irr_session_policy_fixture.go irrPeerCase`, `test/plugin/filter-irr-peer-case.ci` | Resolved in `a68c5630c8`; verified in Run 3 |

## Pre-Commit Verification

### Files Exist (ls)

The additions and changed functional cases below were present in the main
checkout. The directories group the names returned by `ls -1`.

| File | Exists | Evidence |
|------|--------|----------|
| `demos/terminal/topics/irr/` | Yes | `5-named-set.conf` |
| `internal/component/bgp/config/` | Yes | `plugin_alone_test.go` |
| `internal/component/bgp/filterapi/` | Yes | `name_form.go` |
| `internal/component/bgp/plugins/filter_irr/` | Yes | `dataset.go`, `departed_test.go`, `evaluate_bench_test.go`, `members.go`, `members_test.go`, `policy.go`, `readmission.go`, `readmit_retry_test.go`, `reference.go`, `rows.go`, `rows_test.go`, `session_policy_test.go`, `sessions_test.go`, `snapshot.go`, `startup_test.go`, `state.go`, `window.go`, `window_test.go` |
| `internal/component/bgp/plugins/filter_irr/testdata/` | Yes | `smoke.ci` |
| `internal/component/bgp/plugins/gr/` | Yes | `gr_llgr_deadline_test.go`, `negotiated_only_test.go`, `retention_ended.go`, `retention_ended_test.go` |
| `internal/component/bgp/plugins/rib/` | Yes | `rib_query_retained.go`, `rib_query_retained_test.go`, `rib_scoped_peer_test.go` |
| `internal/component/bgp/reactor/` | Yes | `dynamic_peer_as.go`, `dynamic_peer_as_test.go`, `dynamic_peer_idle.go`, `dynamic_peer_idle_test.go`, `dynamic_peer_retained.go`, `dynamic_peer_retained_test.go`, `dynamic_refused_groups_test.go`, `retained_purge_announce_test.go`, `session_lock_order_test.go` |
| `internal/component/bgp/retention/` | Yes | `ended.go`, `ended_test.go` |
| `internal/component/plugin/server/` | Yes | `emit_engine_event_applied_test.go`, `startup_state_test.go` |
| `internal/component/resolve/irr/store/` | Yes | `binding_test.go`, `reference_test.go` |
| `internal/le/interoplab/bgp/` | Yes | `check_gr_member_as_change_frr.go`, `check_gr_member_as_change_frr_predicate.go`, `check_gr_member_as_change_frr_test.go`, `prepare_gr_member_as_change_frr.go`, `register_gr_member_as_change_frr.go` |
| `internal/plugins/irr/` | Yes | `unconfirmed_test.go` |
| `internal/test/fixture/` | Yes | `gr_member_as_change_fixture.go`, `gr_member_as_change_late_fixture.go`, `gr_member_idle_fixture.go`, `irr_commit_gate_fixture.go`, `irr_live_policy_fixture.go`, `irr_session_policy_fixture.go`, `irr_shared_set_fixture.go`, `register_gr_member_as_change.go`, `register_irr_live_policy.go`, `register_irr_session_policy.go` |
| `test/editor/completion/` | Yes | `value-bgp-filter-plugin.et` |
| `test/interop/scenarios/bgp-gr-dynamic-member-as-change-frr/` | Yes | `bird.conf`, `frr-after.conf`, `frr.conf`, `ze.conf` |
| `test/parse/` | Yes | `doctor-plugin-filter-reference.ci`, `filter-irr-export-refused.ci`, `filter-irr-reference-refused.ci` |
| `test/plugin/` | Yes | `bgp-subsubjects-structured-tree.ci`, `clear-irr-cache-external.ci`, `clear-irr-cache.ci`, `filter-irr-dynamic-member.ci`, `filter-irr-fail.ci`, `filter-irr-group-policy.ci`, `filter-irr-hierarchical-set.ci`, `filter-irr-modify-mp.ci`, `filter-irr-named-set.ci`, `filter-irr-peer-case.ci`, `filter-irr-readmit.ci`, `filter-irr-shared-set-commands.ci`, `filter-irr-two-sets-one-as-forked.ci`, `filter-irr-two-sets-one-as.ci`, `filter-irr-update.ci`, `filter-irr.ci`, `filter-wire-irr-name-refused.ci`, `filter-wire-irr-root-refused.ci`, `filter-wire-irr-two-transports.ci`, `filter-wire-irr-unresolved.ci`, `filter-wire-irr-variable-refused.ci`, `gr-dynamic-member-as-change-late-peer.ci`, `gr-dynamic-member-as-change.ci`, `gr-dynamic-member-idle.ci`, `irr-as-set-completion.ci`, `irr-cold-start-stores.ci`, `irr-restart-keeps-bgp-list.ci`, `irr-restart-two-sets-one-as.ci`, `irr-shared-dataset.ci` |
| `test/reload/` | Yes | `bgp-filter-irr-added-live.ci`, `bgp-filter-irr-first-add-live.ci`, `bgp-filter-irr-loaded-over-ssh.ci`, `irr-bgp-commit-new-set.ci`, `irr-one-session-changes-set.ci`, `irr-opt-out-commit-window.ci`, `irr-policy-rollback.ci`, `irr-reference-change-readmits.ci` |

### AC Verified (grep/test)

| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | Separate lists per AS session | `TestSessionsOfOneASNEnforceTheirOwnSets` |
| AC-2 | Reuse a stored list | `TestNamedSetSpellingsShareOneDataset` |
| AC-3 | Peer selects list | `TestPolicySelectionOrder` |
| AC-4 | Group inheritance | `filter-irr-group-policy` |
| AC-5 | Shared import chain | `filter-irr-two-sets-one-as` |
| AC-6 | PeeringDB registration | `filter-irr-dynamic-member` |
| AC-7 | No registration | `TestStoreResolverDiscoverUnregistered` |
| AC-8 | Unanswered lookup | `TestLaterAnswerReplacesUnconfirmedBinding` |
| AC-9 | Keep prior binding | `TestSilentPeeringDBKeepsBoundSet` |
| AC-10 | Explicit AS-SET | `filter-irr-named-set` |
| AC-11 | Named overrides disable | `TestPolicySelectionOrder` |
| AC-12 | Hierarchical spelling | `filter-irr-hierarchical-set` |
| AC-13 | Refuse obsolete forms | `TestUndeclaredFilterRefusalAvoidsShadowedName` |
| AC-14 | Session opt-out | `TestOptedOutSessionPassesUnjudged` |
| AC-15 | Convert users | `filter-wire-irr-name-refused` |
| AC-17 | Replace one policy | `irr-one-session-changes-set` |
| AC-18 | Drop unused interest | `TestOneSessionChangesSetOthersUntouched` |
| AC-19 | Restore after rollback | `irr-policy-rollback` |
| AC-20 | Bound first publication | `TestStartupReceiptDuringStateRead` |
| AC-21 | Restore both lists | `TestRestoreCapturesEverySetOfOneASN` |
| AC-22 | Follow dynamic AS | `filter-irr-dynamic-member` |
| AC-23 | Count distinct policies | `TestShowRowsPerPolicy` |
| AC-24 | Explain the peer's answer | `TestCheckAnswersThePeersPolicy`, `TestIRRPeerSelectorUsesTheExactSession`, `filter-irr-peer-case.ci` |
| AC-25 | Check served references | `doctor-plugin-filter-reference` |
| AC-26 | Import completion | `value-bgp-filter-plugin` |
| AC-27 | Policy wins collisions | `TestPluginNamedAloneIsItsDefaultFilter` |
| AC-28 | Accepted UPDATE cost | `BenchmarkEvaluate` |
| AC-29 | Reject export | `filter-irr-export-refused` |
| AC-30 | Unenforced list | `TestAsSetAloneKeepsTheDryRun` |
| AC-32 | Address reused | `TestDynamicMemberLearnedAndForgotten` |
| AC-33 | AS changes at commit | `TestCommitWindowFollowsARemoteASChange` |
| AC-34 | Refresh and clear | `filter-irr-shared-set-commands` |
| AC-35 | Recorded examples | `TestIRRWalkthrough` |
| AC-36 | Opt-out during commit | `irr-opt-out-commit-window` |
| AC-37 | Rejected commit | `TestRefusedCommitLeavesOneConfiguration` |
| AC-38 | Keep holds on edit | `irr-reference-change-readmits` |
| AC-39 | Cap new members | `TestMemberCapRejectsAndHoldsNothing` |
| AC-40 | Overlapping transactions | `TestOverlappingCommitsCompleteSeparately` |
| AC-41 | Purge before new AS | `TestDepartedPathsPurgedBeforeAnotherASEstablishes` |
| AC-42 | Remove only after expiry | `TestRetentionThatRanOutLetsTheMemberGo` |
| AC-43 | Publish learned AS | `TestMemberASIsKnownWhenEstablishedIsPublished` |
| AC-44 | Member visibility | `TestEveryFilteredMemberIsFollowed` |
| AC-45 | Bound kept configs | `TestAFullWindowRefusesTheCommit` |
| AC-46 | Reconnect during sweep | `TestAMemberThatCameBackDuringTheSweepStays` |
| AC-47 | Release member slot | `TestATickReleasesAMemberThatLeft` |
| AC-48 | Release orphan holds | `TestATickDropsAHoldTheCompletionMissed` |
| AC-49 | Session refresh remedy | `TestRefreshWarningsNameTheSessionsOwnCommand` |
| AC-50 | No store wait at completion | `TestAnInterestWriteHoldsNoCompletion` |
| AC-51 | Release lock before write wait | `TestWaitForTheWritePathHoldsNoSessionLock` |
| AC-52 | Stop idle check during session | `TestSessionDuringTheRetentionQuestionKeepsTheMember` |
| AC-53 | Unannounced refusal | `TestRefusedSessionIsNotAnnouncedDown` |
| AC-54 | Keep pending socket | `TestUndecidedConnectionKeepsTheMember` |
| AC-55 | Undo rejected groups | `TestRolledBackLoadRemovesTheMembersItBuilt` |
| AC-56 | Release forwarding | `TestReloadReleasesTheForwardingOfADroppedPeer` |
| AC-57 | End retention first | `TestRetainedPurgeAnnouncesTheEndFirst` |
| AC-58 | Purge despite refusal | `TestRetainedPurgeAfterARefusedEndLeavesNoLLGRPath` |
| AC-59 | Negotiated only | `TestNegotiatedOnlyDownKeepsTheRetainedCycle` |
| AC-60 | One actionable fix | `TestRetainedPurgeRefusalCarriesOneFix` |
| AC-61 | Preserve nested cause | `TestOperatorErrorKeepsItsFixOverAnRPCCause` |
| AC-62 | Inspection remedy | `TestInspectionRefusalsNameTheDeliveryCommand` |
| AC-63 | Replay ordering | `TestHoldThatEndsDuringTheScanKeepsTheOrder` |
| AC-64 | Quiesce remedy | `TestQuiesceAnswerHoldsOneFix` |
| AC-65 | Drain after panic | `TestCallbackPanicStillRunsTheQueuedTransition` |
| AC-66 | Family-specific deadlines | `TestLLGRExpiryWithoutGR` |
| AC-67 | Transfer earlier deadlines | `TestLLGRRetainKeepsOriginalDeadline` |
| AC-68 | Expire before joining writers | `TestLLGRExpiryBeforeOutputJoin` |

### Wiring Verified (end-to-end)

| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| Session on both transports | `filter-irr-two-sets-one-as.ci` and `filter-irr-two-sets-one-as-forked.ci` | Yes, each peer's own routes and explanation |
| Named set | `filter-irr-named-set.ci` | Yes, independent of the session setting |
| Listen range | `filter-irr-dynamic-member.ci` | Yes, new AS at the same address |
| Editor | `value-bgp-filter-plugin.et` | Yes, import offer only |
| Change one session | `irr-one-session-changes-set.ci` | Yes, the other keeps its list |
| End old retention | `gr-dynamic-member-as-change.ci` and `gr-dynamic-member-as-change-late-peer.ci` | Yes, old path absent at the observer |
| Idle member | `gr-dynamic-member-idle.ci` | Yes, path retained through idle checks and member released after expiry |
| Startup | `irr-restart-two-sets-one-as.ci` | Yes, both lists restored. The separate socket test `TestStartupReceiptDuringStateRead` blocks the read |

### Assumptions Resolved

| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | `session.go ImportSession` and the two transports in Wiring Verified |
| A-2 | confirmed | `bgp/config/resolve.go` refuses duplicate names, duplicate addresses and reserved dynamic names. Name uniqueness is case sensitive |
| A-3 | confirmed | `filter-irr-dynamic-member.ci` reconnects as another AS. `publishDynamicResolution` runs before establishment |
| A-4 | confirmed | `external_filters.go defaultFilterRef` consults the registration during offline validation. `filter-irr-reference-refused.ci` checks the error and fix |
| A-5 | confirmed | `solver.go placeZone3Nodes` and `sectionNodePosition` order the section and peer changes. `irr-opt-out-commit-window.ci` and `irr-policy-rollback.ci` cover applying and undoing them |

### Documentation Verified

| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| 1. IRR import scope and evidence | `features/irr-bgp-import-filtering.md`, dfcd57de0d and e8197a85b5, session filter and dynamic member fixtures | Yes, complete for the declared scope with stub-backed tests |
| 2. Import references and inheritance | `docs/guide/configuration.md`, `docs/guide/bgp-policy.md`, `docs/architecture/config/syntax.md` in f044d06c60, dfcd57de0d and 6ddb1265a2 match `defaultFilterRef` and `judgeKnownChainRef` | Yes, parse refusals include level and remedy |
| 3. Status and check by peer | `docs/guide/command-reference.md`, `docs/guide/command-catalogue.md`, `docs/architecture/bgp/filter-irr.md`, `docs/guide/irr-filtering.md`, dfcd57de0d, 25988b98cd, and a68c5630c8, `renderIRRStatus`, `sessionSelected`, and `showIRRCheck` | Yes |
| 4. RPC and internal stale path count | `docs/architecture/api/commands.md`, e8e85f18ff and 486126b899, `queryRetainedCommand` and `retainedAtAddress` | Yes, glue check passed |
| 5 and 6. Plugin and operator guides | `docs/guide/plugins.md` and `docs/guide/irr-filtering.md`, dfcd57de0d, 7c20df2ba9 and 6ddb1265a2, `policies` and `rulingOf` | Yes |
| 7. BGP wire format | The filter receives decoded fields, retention acts on existing paths. No changed codec, family, capability or attribute | No format change |
| 8. IPC and registration | `docs/architecture/api/process-protocol.md`, `ipc_protocol.md` and `json-format.md`, f044d06c60, e8e85f18ff, 6ddb1265a2 and cb8d908e9c, `filterDecls`, `joinStartupInitialization`, `onRetentionEnded` | Yes |
| 9. GR and LLGR | `docs/guide/graceful-restart.md` and `docs/guide/bgp-peering.md`, 486126b899, `removeIdleDynamicPeer` and `expirePhysicalFamily` | Yes, records for RFC9494-4.2-1 and RFC9494-4.2-2 passed and failed under their controls |
| 10. Interop | `docs/architecture/testing/interop.md`, 46be40ac91 and a5117901c1, `dropDepartedAS` | Yes, FRR 10.7.1 and BIRD 3.4.0 |
| 11. Comparison | Policy selection and retention lifetime change within existing capabilities | No new comparison claim |
| 12. Policy, lifecycle, forwarding and storage | `docs/architecture/bgp/filter-irr.md`, `irr-owner.md`, `behavior/peer-lifecycle.md`, `behavior/fsm.md`, `forward-congestion-pool.md` and `plugin/rib-storage-design.md`, e1bb8f9d77, dfcd57de0d, e8e85f18ff, cbbea57dd3, 0580ca5a0a and 486126b899 | Yes, `discoverASN`, `rulingOf`, `drainPending`, `overflowItemFollows` and `expirePhysicalFamily` |
| 13 and 14. Metadata and counters | Session fields already registered. The owner refreshes by AS-SET as before | No new key or metric |
| 15. Inventory | `docs/architecture/plugin/plugin-relationships.md` and `docs/architecture/doctor-and-health-checks.md`, e8e85f18ff, dfcd57de0d and 486126b899, `onRetentionEnded` and `removeIdleDynamicPeer` | Yes, handler validation covered all 576 commands |
| 16. Source anchors | `./le doc check all` checked 7218 paths and 1000 packages | All references valid |
| 17. Working examples | `docs/guide/irr-filtering.md` and `demos/terminal/topics/irr/5-named-set.conf` in 6ddb1265a2 and 71da9e846f match `referenceOf` | Yes, real recording and player test |
