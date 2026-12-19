# Spec: irr-policy-per-session

| Field | Value |
|-------|-------|
| Status | design |
| Scope | plugin |
| Priority | P1 |
| Subsystem | bgp |
| Release reason | IRR import filtering ships in the first release, and it enforces the wrong AS-SET on a session whenever two sessions of one AS name different sets. The filter then accepts prefixes the operator's configuration refuses. |
| RFC gaps | - |
| Depends | - |
| Phase | - |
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
5. `bgp-filter-irr:65001` keeps working. Its meaning does not change silently.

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
- A configuration with one AS-SET per AS number, written with the numeric reference, enforces the same list as before.
- Fail closed on a missing or empty list, withdrawals kept, rejected prefixes held and asked for again by ROUTE-REFRESH.
- Lists survive a restart, and a start sends no query for a stored set.
- The evaluator's fast-path contract on both transports.
- The output fields of `show bgp irr`, its pipes and `show bgp irr check`: fields are added, none is renamed or removed.
- A peer that states an `as-set` and names no IRR filter has its list fetched, so `show bgp irr check` works as a dry run.
- A numeric reference that rejects everything today keeps rejecting: no existing configuration accepts a route because of this work, except a session of two sets that now gets its own.

**Behavior to change:**
- Policy selection moves from the AS number to the session and the reference.
- A chain may name the plugin alone, or name an AS-SET. The existing unit case "a bare ref cannot reach this plugin, so it does not enroll" states the old limit and is reversed, judged by `ze-test-judge`.
- Members of a dynamic group can be filtered by their own policy, through the bare form. Today every route of such a member is rejected unless a configured peer has its AS number.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Session facts as filter reads | `docs/plugin-development/protocol.md`, "The Route Fields of filter-update" | Any filter may declare `peer-name`, `peer-group` and the rest, and receives them internal or forked | extends: the IRR filter declares the two it needs. No new message member |
| Filter declarations, exact and by pattern | `internal/component/plugin/registry/filter_declaration.go` `FindDeclaredFilter` | An exact name wins over a pattern | extends: the plugin declares one exact name and two patterns |
| Chain name canonicalization | `internal/component/bgp/config/redistribution.go` `canonicalizeFilterRefs` | Rewrites a plain instance name to its dispatch form | extends: a compiled-in plugin named alone is rewritten to its filter named `default` |
| Stored datasets, pointers, bindings, interest | `docs/architecture/irr-owner.md`, "Stored keys and notices" | One dataset per AS-SET, shared by every consumer; interest names sets and AS numbers | extends: one member added to the binding, nothing re-keyed |
| Evaluator snapshot | `internal/component/bgp/plugins/filter_irr/filter_irr.go` `irrSnapshot`, `publishLocked` | One immutable value keyed by AS number | replaces the key: sessions, groups and named references point at shared dataset entries |
| Re-admission | `internal/component/bgp/plugins/filter_irr/readmit.go` `readmitter` | Holds rejected prefixes and asks for them again | extends: a held prefix records the reference and session that rejected it |
| Config transaction and live restore | `internal/component/bgp/plugins/filter_irr/config_tx.go`, `live_restore.go` | Verify, apply, rollback, whole-snapshot swap | extends: the same paths carry the new state |
| BGP state events on the bus | `docs/architecture/api/json-format.md`, "State Events" | A plugin that receives `bgp:state` learns name, group, AS and address at up, and the down | does not apply: `checkFilterOwnerStateRequirements` (`internal/component/bgp/config/bus_requirements.go`) refuses a peer whose chain names a plugin that receives state but whose bus lines withhold it, so declaring the receive would refuse configurations that load today. An up can also follow the first UPDATEs |
| Chain name completion and commit check | `internal/component/policy/reference_source.go` `filterReference`, `MustRegisterChainBuiltins` | Offers policy instances and names fixed at start, each accepted by the attachment's own check | extends: an attachment may supply names computed when Tab is pressed, so BGP offers the plugins whose registration holds a filter named `default` |
| Enrollment by `as-set` alone | `internal/component/bgp/plugins/filter_irr/config.go` `parseIRRConfig` | A peer that states an `as-set` and names no IRR filter has its list fetched, for a dry run with `show bgp irr check` | extends: the peer gets a policy with no reference, reported as not enforced |
| Filter insertion | `docs/architecture/api/process-protocol.md`, "Filter Insertion" | A plugin has its member placed where config needs it | does not apply: the operator names the filter, and nothing is auto-inserted |
| Filter variables | `internal/component/bgp/config/templated_chain.go` | `$remote_as` in a dynamic group's chain becomes the member's AS | does not apply to the derived form; `bgp-filter-irr:$remote_as` keeps resolving |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `standards/rfc/short/rfc2918.md` | Compliance Checklist | the filter's README | "[RFC2918-4-1] [MUST] A BGP speaker may send a ROUTE-REFRESH message to its peer only if it has received the Route Refresh Capability from its peer. (§4)" | agrees | Re-admission still reads the negotiated capability before it asks, for the session that holds the prefix |
| `docs/architecture/bgp/filter-irr.md` | The decisions | `// Design:` page of the filter | "Fail closed on an empty result or an error." | agrees | A missing session, member, binding or list rejects. The opt-out is the operator's own line, not a failure |
| `docs/architecture/bgp/filter-irr.md` | The decisions | `// Design:` page of the filter | "A changed as-set starts from no list." | agrees | Kept per session: the new set accepts nothing until its list is read. While the commit applies the old list is asked too, and can only add a refusal |
| `docs/architecture/bgp/filter-irr.md` | The decisions | `// Design:` page of the filter | "route is therefore judged wholly by one config and one set of lists" | departs | True whenever no commit is under way. While one applies, every configuration in play must accept |
| `docs/architecture/bgp/filter-irr.md` | The decisions | `// Design:` page of the filter | "already resolves through the existing filter variable mechanism" | departs | The operator writes the bare form, which needs no variable. `$remote_as` keeps resolving to the numeric form |
| `docs/architecture/bgp/filter-irr.md` | The decisions | `// Design:` page of the filter | "contributes no stored reference." | departs | A dynamic group with its own AS-SET contributes it at configure, and a member adds the set of its AS once it sends routes |
| `docs/architecture/bgp/filter-irr.md` | The decisions | `// Design:` page of the filter | "**Its filter names are declared.**" | departs | Still declared, as three entries instead of one: `default`, the AS number pattern and the AS-SET pattern |
| `docs/architecture/bgp/filter-irr.md` | The decisions | `// Design:` page of the filter | "The filter declares the `prefix` and `withdrawn` reads" | departs | It also declares `peer-name` and `peer-group`, to know the session |
| `docs/architecture/bgp/filter-irr.md` | The decisions | `// Design:` page of the filter | "Only an ASN the config enrolls holds anything" | departs | A session with a dataset behind it holds, a dynamic member included; a reference with no dataset still holds nothing |
| `docs/architecture/bgp/filter-irr.md` | Facts | `// Design:` page of the filter | "RFC 2622 Section 5 states the form of an AS-SET name. "All as-set names start with prefix "as-"." "A hierarchical set name is a sequence of set names and AS numbers separated by colons ":"." "At least one component of such a name must be an actual set name (i.e. start with one of the prefixes above)." "All the set name components of an hierarchical name has to be of the same type." The example it gives is AS1:AS-CUSTOMERS." | agrees | "Names a reference takes" follows it and names the two Ze additions |
| `docs/architecture/api/process-protocol.md` | Engine to Plugin (Callbacks) | the filter | "Acknowledged whole-reload cleanup for Stage-1 `config-completion` owners" | agrees | The filter already declares it; the window of a commit closes on it |
| `docs/architecture/rib/unified-locrib.md` | Design decisions | the policy component | "external plugin which may need what the RIB need are out of scope ATM." | agrees | No address family is touched |
| `docs/architecture/irr-owner.md` | What a consumer reads | `// Design:` page of the owner | "Every name passes through `store.ASSetName` before a key is formed." | agrees | A set named in a chain passes through the same function as one named in the session |
| `docs/architecture/api/commands.md` | Design decisions | the filter's commands | "The pipe wins: a command path names the subject and stops" | agrees | No command is added. A row per policy is narrowed with the existing `limit` keys |
| `docs/architecture/api/commands.md` | Design decisions | the filter's commands | "A pipe operation works on the answer of the command before it." | agrees | The declared operations keep their meaning over rows that are now per policy |
| `docs/architecture/api/commands.md` | Design decisions | the filter's commands | "Each operational subject owns one rich, logically nested data tree." | agrees | The session's policy is fields on `show bgp irr`; prefix lists stay lazy |
| `docs/architecture/api/commands.md` | Design decisions | the filter's commands | "are standard pipe commands across subjects. Server-side indexed narrowing uses" | agrees | `limit asn` and `limit peer` stay the two keys |
| `docs/architecture/api/commands.md` | Design decisions | the filter's commands | "Identity-keyed maps no longer exist in `show bgp*` or anywhere in Ze." | agrees | The answer stays a list of rows, each carrying its peers and AS number |
| `docs/architecture/api/commands.md` | Design decisions | the filter's commands | "Every command that has" | agrees | `peer` stays the default selector of `show bgp irr` |
| `docs/architecture/api/commands.md` | Design decisions | the filter's commands | "When the one word typed after a command names a view that command registers" | agrees | No view is added or renamed |
| `docs/architecture/api/commands.md` | Design decisions | the filter's commands | "A word left over after a command's declared grammar" | agrees | The handlers still read no word of their own |
| `docs/architecture/api/commands.md` | Design decisions | the filter's commands | "Every command declares, for each of its" | agrees | Both keys keep their declared value kinds |
| `docs/architecture/api/commands.md` | Design decisions | the filter's commands | "Before the first release Ze owes no backward compatibility to its own earlier command spellings." | agrees | It governs commands, and none changes spelling. The numeric configuration reference is choice C-1 |
| `docs/architecture/api/commands.md` | Design decisions | the filter's commands | "A command may not register a view" | agrees | No view is registered |
| `docs/architecture/api/commands.md` | Design decisions | the filter's commands | "is pre-processing: it narrows the command's own data" | agrees | `limit` still selects policies before the answer is built |
| `docs/architecture/api/commands.md` | Design decisions | the filter's commands | "Every operational JSON key and every displayed CLI table heading is plain English" | agrees | The new keys are `filter`, `selected-by` and `reason` |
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
| `docs/architecture/api/commands.md` | Design decisions | the filter's commands | "The one word typed after `show bgp rib` is an IP form and only an IP form" | agrees | RIB commands are untouched |
| `docs/architecture/api/commands.md` | Design decisions | the filter's commands | "Uniform route payload shape and pipe lookup" | agrees | No route row is touched |
| `docs/architecture/api/commands.md` | Design decisions | the filter's commands | "key has the BGP address family as its type" | agrees | No family key is touched |
| `docs/architecture/api/commands.md` | Design decisions | the filter's commands | "When BGP graceful restart is enabled, reserve storage for its restart marker" | agrees | Graceful restart is untouched |
| `docs/architecture/api/commands.md` | Design decisions | the filter's commands | "Interface admin state (`up`/`down`), MTU, MAC address" | agrees | No interface command is touched |
| `docs/architecture/api/commands.md` | Design decisions | the filter's commands | "The shell commands `ze interface up`, `down`, `mtu` and `mac` stay" | agrees | No interface command is touched |
| `docs/architecture/api/process-protocol.md` | Design decisions | BGP config and the filter | "Every engine operation names the message it carries" | agrees | No engine operation is added, and the filter's declared messages do not change |
| `docs/architecture/api/process-protocol.md` | Design decisions | BGP config and the filter | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | Event delivery is untouched |
| `docs/architecture/api/process-protocol.md` | Design decisions | BGP config and the filter | "At boot, a plugin that only an optional dependency edge loads" | agrees | The filter's dependencies do not change |
| `docs/architecture/api/process-protocol.md` | Design decisions | BGP config and the filter | "Narrow exception to the 2026-11-23 bus-filter profile rule" | agrees | No process grant is touched |
| `docs/architecture/core-design.md` | Design decisions | BGP config | "Every automatic filter-chain member Ze inserts" | agrees | Nothing is inserted: the operator names the filter, so there is nothing implied to display |
| `docs/architecture/core-design.md` | Design decisions | BGP config | "Ze always starts." | agrees | A stored configuration whose numeric reference names two policies starts; the session rejects its routes and doctor reports it |
| `docs/architecture/core-design.md` | Design decisions | BGP config | "The two rows of 2026-11-26 above hold for the additional services only." | agrees | The filter stays an essential service. The ambiguous reference fails closed for one session and fails no plugin |
| `docs/architecture/core-design.md` | Design decisions | BGP config | "Keep existing plugin failure handling." | agrees | Unchanged |
| `docs/architecture/core-design.md` | Design decisions | BGP config | "An incomplete BGP peer definition, an undecodable peer family or a dynamic group" | agrees | The ambiguous reference is reported for the affected peer alone |
| `docs/architecture/core-design.md` | Design decisions | BGP config | "An accepted configuration commit retries every BGP neighbour" | agrees | A changed AS-SET or reference applies live and keeps the session |
| `docs/architecture/core-design.md` | Design decisions | BGP config | "Each plugin registers its own implied entry in `plugin { mandatory { } }`." | agrees | Unchanged; the last decision on plugin failure supersedes it |
| `docs/architecture/core-design.md` | Design decisions | BGP config | "When a plugin whose `mandatory` value is `yes` fails at boot" | agrees | Unchanged; the last decision on plugin failure supersedes it |
| `docs/architecture/core-design.md` | Design decisions | BGP config | "A BGP prefix-list entry may name an address group" | agrees | Prefix lists of the policy root are untouched |
| `docs/architecture/core-design.md` | Design decisions | BGP config | "reaches the peers without the reactor lock" | agrees | The reactor is untouched |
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
| `docs/architecture/api/architecture.md` | Design decisions | BGP config | "Everything on the bus is a participant named by its configuration path." | agrees | The filter's registered messages do not change |
| `docs/architecture/api/architecture.md` | Design decisions | BGP config | "list written on a participant replaces the destinations its messages have by registration" | agrees | Bus rules are untouched |
| `docs/architecture/api/architecture.md` | Design decisions | BGP config | "list limits who may address a participant." | agrees | Bus rules are untouched |
| `docs/architecture/api/architecture.md` | Design decisions | BGP config | "A send and a receive allow-list of message names" | agrees | Bus rules are untouched |
| `docs/architecture/api/architecture.md` | Design decisions | BGP config | "compile into one filter per participant." | agrees | Bus rules are untouched |
| `docs/architecture/api/architecture.md` | Design decisions | BGP config | "The bus does not arbitrate between participants" | agrees | Bus rules are untouched |
| `docs/architecture/api/architecture.md` | Design decisions | BGP config | "One display shows every registered default beside what the operator wrote" | agrees | No registered message changes |
| `docs/architecture/api/architecture.md` | Design decisions | BGP config | "Keep allowing plaintext gNMI on loopback" | agrees | gNMI is untouched |
| `docs/architecture/api/architecture.md` | Design decisions | BGP config | "Route distribution that is not normal BGP distribution is controlled on the bus only" | agrees | No distribution setting is added |
| `docs/architecture/api/architecture.md` | Design decisions | BGP config | "An origin NLRI that carries an explicit `path-information`" | agrees | Origination is untouched |
| `docs/architecture/api/architecture.md` | Design decisions | BGP config | "The dissemination role graph is compiled once per input generation" | agrees | No registered message changes, so the graph does not |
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
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | BGP config | "The RIB owes no order between different prefixes it sends together" | agrees | The new functional tests compare sets of prefixes, never their order |
| `docs/architecture/hub-architecture.md` | Design decisions | BGP config | "Start interfaces first, then configured SSH independently of BGP" | agrees | Start order is untouched |
| `docs/architecture/hub-architecture.md` | Design decisions | BGP config | "Start eligible routing protocols in ascending order of configured" | agrees | Start order is untouched |
| `docs/architecture/hub-architecture.md` | Design decisions | BGP config | "Start configured SSH without waiting for VPP firewall programming." | agrees | Start order is untouched |
| `docs/architecture/hub-architecture.md` | Design decisions | BGP config | "Stagger eligible routing protocol starts by one second" | agrees | Start order is untouched |
| `docs/architecture/hub-architecture.md` | Design decisions | BGP config | "The three ordering decisions of 2026-12-13 govern configuration apply order" | agrees | Apply order is untouched |
| `docs/architecture/hub-architecture.md` | Design decisions | BGP config | "Order BGP in the routing configuration apply sequence by" | agrees | Apply order is untouched |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | BGP config | "With no daemon running, a command that parses a config starts each declared external program in query mode" | agrees | A plugin named alone is resolved from the compiled-in registration, which an offline command holds |
| `docs/guide/graceful-restart.md` | Design decisions | BGP config | "use symmetric `short-lived` and `long-lived` containers" | agrees | Graceful restart is untouched |
| `docs/guide/graceful-restart.md` | Design decisions | BGP config | "Preserve LLGR_STALE on every further advertisement" | agrees | Graceful restart is untouched |
| `docs/guide/graceful-restart.md` | Design decisions | BGP config | "Toward an IBGP neighbour without LLGR" | agrees | Graceful restart is untouched |
| `docs/architecture/storage-backends.md` | Design decisions | BGP config | "Configuration restore uses the active saved filter records in an existing backup." | agrees | Every set a session enforces is captured, two sets of one AS included; a missing record still refuses |
| `docs/architecture/storage-backends.md` | Design decisions | BGP config | "During a live configuration restore, stage the selected configuration with its filter inputs." | agrees | The prepared snapshot carries the session policies and swaps whole |
| `docs/architecture/storage-backends.md` | Design decisions | BGP config | "Keep the BGP graceful-restart marker beside the database" | agrees | The marker is untouched |
| `docs/architecture/cli/command-completion.md` | Design decisions | the owner's commands | "key that declares a value check completes its value from that declaration" | agrees | The `limit` keys keep their declarations |
| `docs/architecture/address-group-owner.md` | Design decisions | the shared dataset code | "Replace `firewall domain-group` with an address group" | agrees | Address groups are untouched |
| `docs/architecture/address-group-owner.md` | Design decisions | the shared dataset code | "Move the bounded change log for sourced address groups" | agrees | Address groups are untouched |
| `docs/architecture/resolve.md` | Design decisions | the IRR client | "Ze itself never reads or uses `resolv.conf` on any platform" | agrees | Name resolution is untouched |
| `docs/architecture/le-tooling.md` | Design decisions | the demonstration tool | "For Codex CLI, use the in-process adapter and verified reads." | agrees | Agent hooks are untouched |
| `docs/architecture/testing/interop.md` | Design decisions | the demonstration tool | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires" | agrees | No interop suite is touched |
| `docs/architecture/testing/interop.md` | Design decisions | the demonstration tool | "End the historical 4.2 api-flow comparison when the first route has been added back" | agrees | No interop suite is touched |
| `docs/architecture/testing/interop.md` | Design decisions | the demonstration tool | "Repair the scoped VPN helper startup race in spec #4." | agrees | No interop suite is touched |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- Configuration: the `bgp` root's peers, groups, `session irr` and filter chains.
- Stored state: the `irr` plugin's bindings, pointers and datasets.
- A received UPDATE: the filter's declared fields, and the peer address and AS number every `filter-update` already carries.

### Transformation Path
1. One function in BGP config turns a chain entry naming a compiled-in plugin alone into that plugin's filter named `default`, unless a policy instance has that name. It runs before the name is judged, and load, commit check, dynamic templates and the doctor check all call it, so the declared direction and fields of `default` are judged everywhere. An instance always wins, so no existing reference changes its meaning. A plugin that declares no filter named `default` cannot be named alone. A third-party plugin is always named with its filter: it declares at start, after the configuration is judged.
2. At configure the plugin derives, for each session and each dynamic group, one policy per IRR reference in its chains: the reference, how the set was selected, and a dataset reference. A dataset reference is either an AS-SET name or an AS number whose set PeeringDB chooses. A peer with an `as-set` and no IRR reference gets one policy with no reference.
3. The plugin keeps one dataset entry per distinct dataset reference. Entries that resolve to the same stored copy share one compiled list.
4. The interest key names the union of the dataset references. The `irr` plugin fetches, stores and announces as today.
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
not held for a numeric reference no enrolled peer backs, for a session no kept
configuration knows, or for a member past the cap, which is judged again at its
next UPDATE. Nothing would ever release those, and they would fill the shared
limit of 100,000 held prefixes. The worker does not drop the record of a member
whose session is up or still holds prefixes.

### Names a reference takes

After the first colon, a name is judged in this order:

| Form | Rule |
|------|------|
| AS number | All digits, 1 to 4294967295, no leading zero, as today. Any other all-digit name is refused |
| AS-SET | Passes the registry client's existing name check and the store's key check, and has the form RFC 2622 Section 5 gives: components separated by colons, each an AS number (`AS64500`) or a name starting `AS-`, with at least one name starting `AS-`. Either case is taken: `AS-TEST`, `as-test`, `AS64500:AS-CUSTOMERS` |
| AS-SET, two Ze additions | `AS65001` alone, the name Ze already stores for an AS with no registered set; and one registry source in front, `RIPE::AS-TEST`, which Ze's registry client already sends |
| `default` | The bare form, spelled in full |
| anything else | Refused: `CUSTOMERS`, `0`, `4294967296`, an empty name, `AS64500:CUSTOMERS`, `AS64500:AS64501`, `AS64500:RS-ROUTES` |

The session leaf `as-set` keeps its own looser check.

A dynamic group's chain may build a name from a variable. A name that is one variable and nothing else, such as `bgp-filter-irr:$remote_as`, keeps resolving to the numeric form. A name that mixes a variable with other text, such as `AS$remote_as:AS-CUSTOMERS`, is refused at commit, with the bare form as its fix: no member has ever been admitted through one, because the declared names were numbers alone.

### Resolution rules

| Reference | Session | Dataset enforced |
|-----------|---------|------------------|
| `bgp-filter-irr` | states `as-set`, or its group does | That AS-SET, the peer's before the group's |
| `bgp-filter-irr` | states none | The set bound to the remote AS: the one PeeringDB registers, else `AS<asn>` |
| `bgp-filter-irr` | `session irr enable disable` | None: the filter passes the session's routes, and the rest of the chain decides |
| `bgp-filter-irr:AS-TEST` | any | AS-TEST |
| `bgp-filter-irr:65001` | an enrolled peer of AS 65001 that has an `as-set` | Its own AS-SET |
| `bgp-filter-irr:65001` | any other | As today: the one AS-SET the enrolled peers of AS 65001 have, else the set bound to AS 65001 |
| `bgp-filter-irr:65001` | any, and no enrolled peer has AS 65001 | None, as today: every route is rejected. A warning names the bare form |
| `bgp-filter-irr:65001` | no `as-set` of its own, and enrolled peers of AS 65001 have two sets | No list, so its routes are rejected. Commit, reload and `ze config validate` refuse the configuration, naming both peers and the bare form that fixes it |

An enrolled peer is a configured peer that names the filter in a chain or states
an `as-set`, and does not opt out, as today. An opted-out peer on the numeric
form is therefore judged by the two "any" rows, and never by its own set. A
dynamic member resolving `$remote_as` is judged by them too.

A reference is judged per chain entry. A peer with a global `bgp-filter-irr` and
its own `bgp-filter-irr:AS-TEST` passes a prefix only when both lists hold it.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Engine ↔ Plugin | `filter-update` fields `prefix`, `withdrawn`, `peer-name`, `peer-group`, and the header's peer address and AS number, all existing | No |
| Plugin ↔ store | Interest, pointer and dataset keys unchanged; the binding value gains one optional member | No |
| Plugin → Engine | `show bgp peer`, the command the re-admission worker already sends | No |

### Changed-Wire Census

**Search evidence:** searched `internal`, `pkg`, `cmd` and `test` for `EncodeBinding`, `DecodeBinding`, `BindingKey`, `peeringdb-url` and `irr-asn`. Positive control: `writeBinding` in the `irr` plugin writes the value and `ReadBinding` reads it.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Stored AS number binding | writer | `internal/plugins/irr/datasets.go` `writeBinding`, through `store.EncodeBinding` | `bindTo` calls it after discovery | adds an optional member saying PeeringDB did not answer; absent reads as answered, so a stored binding stays valid |
| Stored AS number binding | writer | `internal/component/resolve/irr/store/restore.go` `restoreBinding`, through `store.EncodeBinding` | converts a legacy record | unchanged: the member stays absent |
| Stored AS number binding | reader | `internal/component/resolve/irr/store/consumer.go` `ReadBinding`, through `store.DecodeBinding` | called by `filter_irr/stored.go` and `firewall/plugins/irr/stored.go` | the BGP filter reads the member for `selected-by`; the firewall ignores it |
| Stored AS number binding | reader | `internal/plugins/irr/datasets.go` `readBindings`, through `store.DecodeBinding` | the owner's first pass | reads the member, so a later answer replaces it |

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
| A-1 | `peer-name` reaches the filter on every import rail, internal and forked | `policyview/session.go` `ImportSession`; the protocol page says it is never left out once the peer is known | A session would not be found, and its routes rejected | `filter-irr-two-sets-one-as.ci` and its `-forked` twin, where a missing name cannot give the right list | unvalidated |
| A-2 | Peer names and remote addresses are unique across the `bgp` block, and `dyn-` starts no configured name | `bgp/config/resolve.go` refusals | Two sessions would share a policy | existing config tests | validated by source |
| A-3 | The AS number of a `filter-update` is the one the judged session runs with | `reactor/filter_ordered.go` reads it from the peer's settings, which a dynamic member's OPEN fills | A member would be judged by another AS's set | `filter-irr-dynamic-member.ci`, reconnect case | unvalidated |
| A-5 | A commit applies the filter's section before BGP adds or modifies a peer, and a rollback undoes BGP first. BGP removes peers earlier, which runs no new chain | `internal/component/config/transaction/solver.go` `placeZone3Nodes`, `sectionNodePosition`; `transaction-protocol.md`, "Rollback" | The new chain would be judged by the old policy alone before the filter applies | `irr-opt-out-commit-window.ci`, and a planner unit case holding the order | validated by source |
| A-4 | A registration's filter declarations are readable at config load, offline included | `registry.Registration.Filters`, used by `servesNoFilter` | `ze config validate` would refuse the bare form | `TestPluginNamedAloneIsItsDefaultFilter` and an offline parse test | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A remote peer in a listen range picks its own AS, so each new AS costs a PeeringDB question and a fetch | `show irr` lists sets no configured peer names | Members are recorded at their first UPDATE, dropped within a minute of the session ending, and capped; past the cap a member stays rejected and the filter warns once |
| R-2 | The peer rows cannot be read, so ended members are not dropped | The member count grows toward the cap | A failed read drops nothing, as for held prefixes; the cap bounds it and doctor reports it |
| R-6 | BGP copies a session's import chain before it runs it, and nothing waits for a running one. An UPDATE waiting on a separate-process filter of the old chain, the IRR filter included, while the whole commit completes is then answered by the new IRR policy alone, so it can pass with neither the old policy nor a filter the commit added | None: the route is in Adj-RIB-In | At most one UPDATE per session, and only for a commit that loosens the IRR policy and tightens the chain together. The wait is bounded by that filter's queue: 256 routes, in exchanges of at most 64 that end after 5 seconds each, so tens of seconds at worst when the filter answers nothing. Every filter a plugin judges from its own configuration has this gap today; a policy statement does not, because it is compiled into the chain. Choice C-2 |
| R-5 | A policy statement named `bgp-filter-irr` runs as a statement, but the plugin sees only the `bgp` root and takes the name for its own | `show bgp irr` lists peers no IRR filter judges | Accepted: the list is fetched and enforced nowhere. The guide says not to give a statement a plugin's name |
| R-3 | Two sessions share a set, and one drops it | The other's list vanishes | A dataset entry lives while any policy references it; tested |
| R-4 | Other sessions edit the IRR demonstration at the same time | Changed files in the checkout | Edit in place and keep their changes |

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
| AC-13 | A reference whose name is neither an AS number nor a valid AS-SET name | `ze config validate` and commit refuse it, naming the peer, the value, the accepted forms and the fixing command | None: the config is not applied, and the running one stays |
| AC-14 | Bare reference, peer sets `enable disable` | The filter passes that peer's routes to the rest of the chain, and `show bgp irr` reports the peer as opted out | Every route the rest of the chain accepts: the operator opted out |
| AC-15 | `bgp-filter-irr:65001`, one AS-SET configured for AS 65001 | The same list as before this work, and one warning at commit naming the bare form | Prefixes of that set |
| AC-16 | `bgp-filter-irr:65001` on a session with no set of its own, while two peers of AS 65001 name different sets | Commit, reload and `ze config validate` refuse it, naming both peers and the bare reference. A start on a stored configuration that holds it starts, rejects that session's routes, and reports the same text through `ze doctor` | At start, every other session's routes: only this reference names two policies |
| AC-17 | One session's AS-SET changes while a second session of the same AS keeps its own | The second session's list, held prefixes and verdicts are unchanged throughout; the first rejects and holds until its new list is read, then asks its peer again. A route the first session had already accepted stays until its peer sends it again, as for every import-policy edit today, and the guide says so | The second session's prefixes |
| AC-18 | The last reference to a set is removed while another session still uses a second set | The interest key keeps the second set and drops the first; the firewall's own interest is untouched | The second set's prefixes |
| AC-19 | Verify accepts a candidate and another plugin fails the apply | The previous policies, lists and interest are in force again | Prefixes of the previous sets |
| AC-20 | Restart, IRR server unreachable | Every session enforces its stored list at once, and the query log of the IRR server does not grow at start | Prefixes of the stored lists |
| AC-21 | A backup holding two sets under one AS is restored | Both datasets are captured and each session enforces its own | Prefixes of each session's set |
| AC-22 | A listen range with the bare reference, group `as-set` or none | Each member is filtered by the group's set, or by the set of the AS in its OPEN. Its first routes are rejected, held, and asked for again once the list is read | Prefixes of the member's set |
| AC-23 | `show bgp irr`, `\| limit peer`, `\| limit asn`, `\| prefixes`, `\| status` with two sessions of one AS on two sets, and a named set on peers of two AS numbers | One row per distinct AS number, reference, AS-SET and way of selecting it, each with its peers, state and times. `total-asns` counts distinct AS numbers, and a new `total-policies` counts rows | Every existing field keeps its name, and its value wherever each AS number has one policy |
| AC-24 | `show bgp irr check <peer> <prefix>` | The answer is that peer's own: accepted or not, the AS-SET, how it was selected, the matching entry, and the reason for a refusal (not in list, no list yet, list unreadable). With several references it is accepted when every one accepts, and the fields describe the first that refuses, else the first | Every existing field keeps its name |
| AC-25 | `ze doctor` over a configuration holding one reference a compiled-in plugin serves, one reference of a third-party plugin and one name nothing defines | The report names the undefined reference alone. The third-party reference is judged when its plugin starts, as at load | The two plugin references |
| AC-26 | Tab on a BGP import chain | `bgp-filter-irr` is offered beside the policy statements | Every name offered before |
| AC-27 | A policy statement named `bgp-filter-irr` exists and a chain names it | The statement runs, as today | The statement's verdict |
| AC-28 | Evaluator benchmark on one accepted prefix, before and after, with 1 and 1000 sessions, ten runs each | At most two more allocations per UPDATE than before, the two decoded names; median time at most 10% above the old median; the 1000-session median at most 10% above the 1-session one. An accepted UPDATE with nothing held takes no lock | Not applicable: a cost criterion |
| AC-29 | `bgp-filter-irr` in an export chain | Load, commit and `ze config validate` refuse it, saying the filter runs on import only | None: the config is not applied |
| AC-30 | A peer states an `as-set` and names no IRR filter | Its list is fetched, `show bgp irr check` answers from it, and `show bgp irr` reports the policy as not enforced | Every route the chain accepts: no IRR filter is in it |
| AC-31 | A numeric reference no enrolled peer backs: an AS nobody has, an opted-out peer alone in its AS, a dynamic member of an AS no configured peer has | Every route is rejected, as before this work, and one warning names the bare form | None, as today: no list stands behind the reference |
| AC-32 | A dynamic member ends its session, and another session of another AS connects from the same address | The second session is judged by its own AS's set from its first UPDATE, and the first AS's member record is dropped within two worker passes | Prefixes of the second AS's set |
| AC-33 | A commit changes a configured peer's remote AS while its set comes from discovery | While the commit applies, a session still running with the old AS is judged by the old policy and one running with the new AS by the new policy. An AS number neither configuration states for that peer rejects. After the commit the new AS's set is enforced | Prefixes of the new AS's set |
| AC-34 | `update irr as-set`, `update irr asn`, `update irr all` and `clear irr as-set` on a set two sessions share | Both sessions move to the refreshed list together; after a clear both reject and hold until the next update, and the clear names the BGP filter as a consumer | Sessions on other sets keep their lists and verdicts |
| AC-36 | One commit sets `enable disable` on a peer and adds a stricter filter to its chain, and the reverse commit; routes arrive between the filter's apply and BGP's | A route judged before the commit completes is accepted only when the old configuration or the new one accepts it whole. After the commit completes, the new configuration alone decides | Routes the IRR policy of every configuration in play accepts. R-6 names the one UPDATE this does not cover |
| AC-40 | A second transaction applies and is refused before the first is accepted, and the first is then accepted, or refused | Each completion drops only what its own transaction decided, and the rule of AC-36 holds over all three configurations until then | Routes every configuration in play accepts |
| AC-37 | The same commits, refused by a later participant | The window lasts until every participant runs the previous configuration again, and the previous policy alone decides after that | Routes the previous configuration accepts |
| AC-38 | A commit moves an established session from `bgp-filter-irr:65001` to `bgp-filter-irr`, or from the bare form to `bgp-filter-irr:AS-TEST`, while prefixes are held | What the session held stays held, and each prefix the new reference admits is asked for again, with no session reset | Prefixes of the new reference's set |
| AC-39 | A numeric reference no enrolled peer backs receives many prefixes | Every one is rejected, and the number of held prefixes does not move | None: no list can admit them |
| AC-35 | The IRR demonstration is recorded | It configures the bare form, says in its own text how Ze finds the AS-SET, shows one named-set reference, and keeps its chapters, contents screen, terminal size and a `show \| compare` after every load | The other demonstrations are unchanged |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Two transit customers share one AS and use different AS-SETs; writes one group import policy | config → session policy → interest → fetch → reader → verdict on each session's UPDATE | `test/plugin/filter-irr-two-sets-one-as.ci` |
| 2 | Moves one customer to another AS-SET on a running router | commit → that session starts from no list → fetch → ROUTE-REFRESH | `test/reload/irr-one-session-changes-set.ci` |
| 3 | Asks why a prefix was refused | `show bgp irr check` → that session's policy | `test/plugin/filter-irr-two-sets-one-as.ci` |
| 4 | Runs a route server with a listen range | first UPDATE held → member recorded → fetch → ROUTE-REFRESH → verdict | `test/plugin/filter-irr-dynamic-member.ci` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestSessionsOfOneASNEnforceTheirOwnSets` | AC-1. Two configured peers, the fake store holding both sets, eight configures, each session judged on each set's prefix | red on 2026-12-19: 16 wrong verdicts of 32 |
| `TestPolicySelectionOrder` | AC-3 to AC-7, AC-10, AC-11, AC-14, each row of the resolution table | |
| `TestNumericReferenceKeepsItsList` | AC-15, AC-31: each numeric row, compared with what the old selection gave | |
| `TestNumericReferenceRefusesTwoSets` | AC-16. Verify refuses, and a start installs the configuration with that session rejecting: the two entry points stop sharing one parser for this check | |
| `TestReferenceNameForms` | AC-13, each form of "Names a reference takes", and the declared patterns agreeing with the canonical name functions | |
| `TestUnmatchedSessionRejects` | AC-33: each AS number judged by the configuration that states it, any other rejected; and a configured peer missing from the snapshot never served by its group | |
| `TestAsSetAloneKeepsTheDryRun` | AC-30 | |
| `TestCommitWindowAcceptsNeitherHalf` | AC-36, AC-37, AC-40: every pair of policies in the resolution table, with each chain calling the filter during the window, accepted and refused; overlapping transactions in each order of completion; an unknown and a repeated transaction id | |
| `TestHeldPrefixesFollowTheSession` | AC-38, AC-39 | |
| `TestNamedSetSpellingsShareOneDataset` | AC-2, AC-12 | |
| `TestOneSessionChangesSetOthersUntouched` | AC-17, AC-18, held prefixes included | |
| `TestRollbackRestoresPolicies` | AC-19 | |
| `TestRestoreCapturesEverySetOfOneASN` | AC-21 | |
| `TestDynamicMemberLearnedAndForgotten` | AC-22, AC-32, the cap included | |
| `TestShowRowsPerPolicy`, `TestCheckAnswersThePeersPolicy` | AC-23, AC-24 | |
| `TestUnconfirmedBindingIsReported` | AC-8, AC-9, in the `irr` plugin and the filter | |
| `TestPluginNamedAloneIsItsDefaultFilter` | AC-26, AC-27, AC-29 and the refusal of a plugin with no default filter, at load, commit check and dynamic template | |
| `TestFilterReferenceDoctorAcceptsPluginFilters` | AC-25 | |
| `BenchmarkEvaluate` | AC-28 | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| AS number in a reference | 1-4294967295 | 4294967295 | 0 | 4294967296 |
| Learned dynamic members | 0-4096 | 4096 | N/A | 4097th stays rejected, one warning |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `filter-irr-two-sets-one-as` | `test/plugin/` | Two BGP sessions of one AS, two sets: routes admitted and refused per session in Adj-RIB-In, show and check per session | |
| `filter-irr-two-sets-one-as-forked` | `test/plugin/` | The same with the filter in its own process | |
| `filter-irr-named-set` | `test/plugin/` | Named set with no session setting, a second peer of another AS on the same set, one fetch in the mock's query log; then `update irr` and `clear irr` on the shared set (AC-34) | |
| `filter-irr-hierarchical-set` | `test/plugin/` | A set name holding colons, written in two cases by two peers, admits its routes | |
| `filter-irr-group-policy` | `test/plugin/` | One group chain, an inherited set, an overriding set, an opted-out peer | |
| `filter-irr-dynamic-member` | `test/plugin/` | A listen-range member filtered by the AS in its OPEN, then a session of another AS from the same address | |
| `filter-irr-reference-refused` | `test/parse/` | `ze config validate` refuses a malformed name, an export use and a numeric reference naming two sets, each with its fix (AC-13, AC-16, AC-29) | |
| `filter-irr-ambiguous-at-start` | `test/plugin/` | A stored configuration with the ambiguous numeric reference starts, and `ze show doctor` names it | |
| `doctor-plugin-filter-reference` | `test/parse/` | `ze doctor` names only the undefined reference (AC-25) | |
| `irr-one-session-changes-set` | `test/reload/` | One session's set changes live while the other keeps passing routes | |
| `irr-policy-rollback` | `test/reload/` | A failed commit leaves both policies in force | |
| `irr-opt-out-commit-window` | `test/reload/` | Opt-out and a stricter chain in one commit, under a steady stream of UPDATEs, then the reverse: no route outside both configurations reaches Adj-RIB-In | |
| `irr-reference-change-readmits` | `test/reload/` | Numeric to bare on a live session, with prefixes held, and the routes arrive | |
| the existing numeric `.ci` files, unchanged | `test/plugin/`, `test/reload/` | AC-15, AC-20: existing configurations keep working | |
| `filter-wire-irr-two-transports` | `test/plugin/` | Unchanged verdicts internal and forked | |

Interop: no wire behavior changes. The filter decides which received routes are kept, and the `.ci` sessions carry real UPDATEs.

## Subsystems changed
- `internal/component/bgp/plugins/filter_irr` - policies per session, the two reference forms, show, check, doctor, restore
- `internal/component/bgp/config` - a chain entry naming a compiled-in plugin alone, its completion, and the filter-reference doctor check
- `internal/component/policy` - a chain attachment may supply names computed at completion
- `internal/plugins/irr` - a binding made while PeeringDB was silent says so
- `internal/component/resolve/irr` - the AS-SET name form a filter declaration can name, and the binding member
- `internal/le/site/terminaldemo` - the IRR cards' text

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | Description text of the filter's `irr` container; no new leaf |
| YANG validation constraints | N-A | No new leaf |
| YANG custom validators | Yes | Chain references are checked by the plugin's config verifier |
| CLI commands/flags | N-A | No new command |
| CLI grammar (keyword before value) | N-A | No grammar change |
| Editor autocomplete | Yes | The chain offers a plugin's default filter |
| Functional test for new RPC/API | Yes | Functional Tests above |
| Pipe completeness | Yes | `show bgp irr` pipes answer per policy |
| Env var registration | N-A | None |
| Doctor check for runtime dependencies | Yes | No new dependency; existing findings name the session |
| Doctor code per problem class | Yes | New codes: numeric reference in use, numeric reference naming two sets, member cap reached |
| Prometheus counters/metrics | N-A | The refresh metrics are the owner's and stay per set |
| BGP family surface (new SAFI / capability / attribute) | N-A | None |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | the IRR feature record |
| 2 | Config syntax changed? | Yes | `docs/guide/configuration.md`, `docs/guide/bgp-policy.md`, `docs/architecture/config/syntax.md` |
| 3 | CLI command added/changed? | Yes | `docs/guide/command-reference.md` |
| 4 | API/RPC added/changed? | Yes | `docs/architecture/api/commands.md` where it describes `show bgp irr` |
| 5 | Plugin added/changed? | Yes | `docs/guide/plugins.md` |
| 6 | Has a user guide page? | Yes | `docs/guide/irr-filtering.md` |
| 7 | Wire format changed? | No | |
| 8 | Plugin SDK/protocol changed? | Yes | `docs/architecture/api/process-protocol.md`: the filter name `default` |
| 9 | RFC behavior implemented, changed, or newly proven? | No | |
| 10 | Test infrastructure changed? | No | the mock already serves two sets |
| 11 | Affects daemon comparison? | No | |
| 12 | Internal architecture changed? | Yes | `docs/architecture/bgp/filter-irr.md`, `docs/architecture/irr-owner.md` |
| 13 | Route metadata keys added/changed? | No | |
| 14 | Prometheus counters added/changed? | No | |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | Yes | the plugin's declared filters; its bus messages do not change |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | derived at implementation |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | every `bgp-filter-irr:65001` example in `docs/` and the IRR demonstration |

## Design presentation

### What changes

An IRR import filter follows the session. The operator writes `bgp-filter-irr`
once, in a peer, a group or globally, and each session enforces its own AS-SET.
A chain may also name an AS-SET directly. Two sessions with one neighbor AS no
longer share a list by accident.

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
   After, the bare form passes the peer's routes to the rest of the chain. The
   numeric form keeps today's result, so no existing configuration accepts an
   unfiltered route because of this work.

7. **A numeric reference with two answers.** Peers `london` and `paris` of AS
   65001 have different sets, and a third peer `oslo` of the same AS has none
   and imports through `bgp-filter-irr:65001`. Before, `oslo` gets either set.
   After, the commit is refused and the message tells the operator to write
   `bgp-filter-irr` for `oslo`. A router that already stores this configuration
   starts, rejects `oslo`'s routes, and `ze doctor` says why. Its next commit
   has to include that correction.

8. **One commit, two parts.** A commit opts a peer out of IRR filtering and adds
   the filter `STRICT` to its chain. The IRR filter applies before BGP does.
   While the commit applies, the old chain still gets the old IRR answer, so no
   route slips in with neither filter. The same holds if the commit is rolled
   back.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Keep the AS index and make the suffix optional | The two sessions would still share one list |
| Have config load rewrite the bare form to the session's AS-SET | Config load would read an IRR leaf, which a generic component must not know, and discovery has no answer at load |
| Add session identity to the `filter-update` message | The protocol already offers `peer-name` and `peer-group` to any filter that asks |
| Add a "default" flag to the filter declaration | A declaration named `default` says the same with no protocol change |
| Learn dynamic members from BGP state events | Config load refuses a peer whose bus lines withhold state from a filter that asks for it, so configurations that load today would be refused. An up can arrive after the first UPDATEs, and a late down could remove a newer session's policy |
| Delay only the opt-out until the commit completes | A wider set, a new reference and a changed AS open the same gap. One rule over both configurations closes all of them |
| Make the numeric form discover a set when no enrolled peer has that AS | A configuration that rejects everything today would start accepting routes. The bare form does this on request |

### Documents departed from

`docs/architecture/bgp/filter-irr.md`, "The decisions", in six places:

- **What the operator writes.** The page says `bgp-filter-irr:$remote_as`. After this work it says `bgp-filter-irr`, or `bgp-filter-irr:AS-TEST` for a named set.
- **Listen ranges.** The page says a listen-range template contributes no stored reference. After this work the group's own AS-SET is fetched at configure, and a member's AS adds its set once the member sends routes.
- **Declared names.** The page says the plugin declares one AS number pattern. After this work it declares `default`, the AS number pattern and the AS-SET pattern.
- **Fields read.** The page says the filter reads the announced and withdrawn prefixes. After this work it also reads the peer's name and group.
- **Who holds prefixes.** The page says only an AS the configuration enrolls holds anything. After this work a session holds when a list stands behind its reference, members of listen ranges included.
- **One configuration per route.** The page says a route is judged wholly by one configuration. After this work that holds except while a commit applies, when the old and the new one must both accept.

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | The numeric reference after this work | (a) recommended: keep it in this work with a commit warning, and remove it in a separate change before the first release; (b) remove it now, and a configuration using it is refused with the bare form in the message; (c) keep it for good | |
| C-2 | One UPDATE can cross a commit inside a slow, separate-process filter and pass although neither configuration accepts it (R-6). Every filter a plugin judges from its own configuration has this gap today | (a) recommended: accept it here, document it, and fix it for all those filters in a spec of its own, written before this one closes; (b) make BGP wait, in this work, for import evaluations that began on a replaced chain before a commit completes | |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- the failing unit test and the failing `.ci` tests; a chain may name a compiled-in plugin alone
   - Tests: the Wiring Test table, `TestPluginNamedAloneIsItsDefaultFilter`
   - Verify: the bare form loads and reaches the plugin, and the session tests still fail
2. **Phase: Policy identity** -- dataset references, session and group policies, snapshot, interest, reader, re-admission
   - Tests: AC-1 to AC-7, AC-10 to AC-18, AC-29 to AC-31, AC-33
3. **Phase: Lifecycle** -- rollback, restore, dynamic members, the unconfirmed binding
   - Tests: AC-8, AC-9, AC-19 to AC-22, AC-32, AC-34, AC-36 to AC-40
4. **Phase: Operator surfaces** -- show, check, doctor, completion
   - Tests: AC-23 to AC-27
5. **Phase: Cost** -- benchmark before and after
   - Tests: AC-28
6. **Phase: Documentation and demonstration** -- the pages above, and the IRR demonstration on the bare form with its chapters, contents screen, terminal size and `show | compare` after every load kept
   - Tests: AC-35

### Critical Review Checklist

| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N has an implementation at file:line |
| Feature completeness | Every user story has a working path, no broken links |
| Correctness | No verdict, held prefix, row or finding is selected by an AS number alone outside the numeric reference |
| Naming | JSON keys kebab-case; `selected-by` values documented |
| Data flow | Config load names no plugin; the filter fetches nothing |
| Operator errors and doctor codes | Every refusal names the peer, the value and the fixing command |
| Rule: fail closed | A missing session, group, member or list rejects; only the opt-out passes |

## Checklist

### Goal Gates (MUST pass)
- [ ] AC-1..AC-40 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests pass in the main checkout: `./le test unit pkg path ./internal/component/bgp/plugins/filter_irr/`, `./le test unit pkg path ./internal/component/bgp/config/`, `./le test unit pkg path ./internal/plugins/irr/`, `./le test unit pkg path ./internal/component/resolve/irr/...`, `./le test unit pkg path ./internal/le/site/terminaldemo/`, and the named IRR files of `./le test functional plugin` and `./le test functional reload`
- [ ] Feature code integrated (`internal/*`, `cmd/*`), not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Critical Review passes, and `ai/rules/quality.md` is satisfied
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own, named here, in its own bucket

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features: N-A, no wire behavior changes

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove plan/release/fixes/spec-irr-policy-per-session.md` only, in the same `./le commit create` script
