# The IRR Filter Plugin

Ze had IRR whois and PeeringDB clients and no way to reach the BGP filter chain
with them. An operator ran bgpq4 outside ze, generated config and pasted it in.
`bgp-filter-irr` applies the AS-SET prefix lists the `irr` plugin fetched and
stored as live import filters. It fetches nothing itself: the `irr` plugin
(`docs/architecture/irr-owner.md`) queries the IRR server and PeeringDB on the
schedule `system irr` sets, stores each list, and tells the filter when one
changed.

<!-- source: internal/component/bgp/plugins/filter_irr/filter_irr.go -- plugin entry point, handleFilterUpdate -->
<!-- source: internal/component/bgp/plugins/filter_irr/policy.go -- the policy of each session under each reference -->
<!-- source: internal/component/bgp/plugins/filter_irr/state.go -- handleConfigure, apply -->
<!-- source: internal/component/bgp/plugins/filter_irr/stored.go -- storeReader, the stored-list reader -->
<!-- source: internal/component/bgp/plugins/filter_irr/config.go -- config parsing from OnConfigure JSON -->
<!-- source: internal/component/bgp/plugins/filter_irr/match.go -- prefix matching -->
<!-- source: internal/component/bgp/plugins/filter_irr/readmit.go -- re-evaluating a route rejected for a list reason -->

## The decisions

**A new plugin, not an extension of `filter_prefix`.** Static config-driven
lists and dynamic external data are separate concerns, which is the same split
RPKI and RIB already make.

**The filter reads the `irr` plugin's store; it holds no IRR or PeeringDB
client.** Until 2026-11-15 the filter imported `resolve/irr` and fetched on its
own schedule, from `OnStarted`, every reload and a ticker. Thomas ruled that
data fetched from the internet must survive a restart unchanged and refresh only
at the frequency the configuration sets, with one fetcher for every consumer
(spec-fetched-data-survives-restart; `docs/architecture/irr-owner.md`). The filter now
names what it enforces in its interest key and reads the stored copies through
the shared reader in `internal/component/resolve/irr/store` (`consumer.go`).
It reaches the owner only through stored keys and notices, so it works the same
run internal or forked.

**About 30 lines of prefix matching are duplicated from `filter_prefix`.** Every
`filter_prefix` type is unexported, so sharing would mean exporting them or
extracting a common package, and that couples two independent plugins for a
small saving. Shared matching later means either exporting the types or an
extraction to `filter_common/`.

**Fail closed on an empty result or an error.** Accepting unvalidated routes is
worse than rejecting valid ones for a while. RPKI behaves the same way.

**An UPDATE is judged from its route fields, and only its announcements are
judged.** The filter declares the `prefix` and `withdrawn` reads, and the two
that name the session ("The evaluator reads a snapshot"), so each call
carries the NLRI the UPDATE announces and the NLRI it withdraws, each an
object from family to NLRI list in the UPDATE event's shapes
(`docs/plugin-development/protocol.md`, "The Route Fields of filter-update").
`judge` judges every announced NLRI of a family `family.Family.PlainCIDR`
declares: IPv4 and IPv6 unicast, multicast and mpls-label. The NLRI of every
other family, a FlowSpec rule or an EVPN route, is not a prefix the list can
authorize, and passes unjudged. A withdrawal is never judged, because
withdrawing a route the list never authorized removes nothing it admitted. All
judged prefixes accepted, or none to judge, is accept. A mix is a modify whose
`sets` hold one prefix remove per rejected NLRI, naming it in the shape the
`prefix` field carried it; the engine drops exactly those entries from the
body NLRI and MP_REACH_NLRI, a labeled entry with its label field
(`policychain/external_intents.go`, `applyPrefixIntent`), and keeps the rest of
the UPDATE.

None accepted is a reject only when the UPDATE withdraws nothing. RFC 4271
Section 9 says the withdrawn routes "SHALL be removed from the Adj-RIB-In", and
the filter judges announcements only, so it refuses no withdrawal: an UPDATE
that only withdraws is accepted, even for a session with no list yet, and one
that also announces is a modify removing every rejected prefix, which leaves
the withdrawals. A reject would not lose them, because the engine turns a
rejected UPDATE into the withdrawal of every route it names, its explicit
withdrawals included. It would deny the whole UPDATE, which the Adj-RIB-In of
a route-server client then retains whole as import-filtered, where the modify
denies the rejected announcements alone.
<!-- source: internal/component/bgp/reactor/reactor_notify.go -- enqueueFilteredIngress -->
<!-- source: internal/component/bgp/reactor/filter_library.go -- buildDeniedAnnouncementPayload -->

A `prefix` or `withdrawn` element that names no prefix rejects the whole
UPDATE and holds nothing. A labeled-unicast route under ADD-PATH cannot be
named by a remove yet: the event's labeled shape carries no `path-id`, so the
engine refuses the remove and the filter's `on-error` rejects the UPDATE.
<!-- source: internal/component/bgp/plugins/filter_irr/filter_irr.go -- judgeListed, judgeUnlisted, keepWithdrawals -->
<!-- source: internal/component/bgp/plugins/filter_irr/match.go -- decodeFields, judge, judgedFamily, nlriPrefix, rejectedRemoves -->
<!-- source: internal/core/family/cidr.go -- PlainCIDR -->

**The operator writes
`import { filters [ bgp-filter-irr ]; final accept; }`, or
`bgp-filter-irr:AS-TEST` to enforce one named set. Nothing is auto-injected.**
The plugin named alone is its filter named `default`: each session that runs it
enforces its own set, so one line in a group or at the bgp root serves every
peer. It needs no AS number and no variable, because the session decides.

| Reference | Session | List enforced |
|-----------|---------|---------------|
| `bgp-filter-irr` | states `as-set`, or its group does | That AS-SET, the peer's before the group's |
| `bgp-filter-irr` | states none | The set bound to its remote AS: the one PeeringDB registers, else `AS<asn>` |
| `bgp-filter-irr` | `session irr enabled false` | None: its routes pass to the rest of the chain, unjudged |
| `bgp-filter-irr:AS-TEST` | any | AS-TEST, whatever the session states, its opt-out included |

Chains add up, global then group then peer, and each reference is judged on its
own, so a prefix passes only when the list of every reference holds it.
<!-- source: internal/component/bgp/plugins/filter_irr/policy.go -- irrSettings.policies, importReferences, referenceOf -->

**The filter has no IRR settings of its own.** Where and when a list is
fetched is the `irr` plugin's `system irr { server; source-address;
refresh-interval }` and `system peeringdb { url; source-address }`. Neither
carries a built-in default server. `bgp-filter-irr` registers a consumer-need
callback (`needs.go`, `bgpIRRNeeds`) into `internal/component/resolve/irr` from
`init()`, so validation refuses a configuration with active BGP IRR filters
when `system irr` (or `system peeringdb`, for bare-ASN discovery) is missing
without coupling the `irr` owner to BGP. `ze-filter-irr.yang` no longer
augments the policy root, and `parseIRRConfig` reads the bgp root alone: a peer
names only its `irr { as-set; enabled }` and its import chain. A static member
inherits the group's remote ASN and IRR settings for leaves the peer omits. A
peer that states an `as-set` and names no IRR filter has its list fetched and
enforced nowhere, so `show bgp irr check` is a dry run.
<!-- source: internal/component/bgp/plugins/filter_irr/needs.go -- bgpIRRNeeds -->

A listen range has policies and no peer. The set its group states, or its chain
names, is fetched at configure. With neither, a member's set follows the AS
number in its OPEN, which configuration cannot name.
<!-- source: internal/component/bgp/plugins/filter_irr/config.go -- parseIRRConfig, parsePeerIRR -->

**The filter follows the members of a listen range.** The group and the AS number
of each UPDATE select its list, so a member needs no state to be judged. The
filter records it for two other reasons: its AS number must reach the interest
key so that its list is fetched, and `show bgp irr` and the check must know it.

1. The engine's question about a member records it, before it has a session ("A peer
   starts once its lists are stored"). The first UPDATE of a member the snapshot does
   not hold records it too, under the lock that guards the held prefixes. If no list
   of its AS number is followed, its prefixes are rejected and held. If one is, that
   list judges the UPDATE.
2. The re-admission worker promotes it into `irrPlugin.members` and publishes. The
   AS number enters the interest key, and later UPDATEs of the member take no
   lock to be recorded.
3. A member replaces the one that had its address, whose session ended first. An
   address therefore never has two members, and the first AS number leaves the
   interest key at once.
4. Once a minute the worker reads `show bgp peer` once. It drops each member that no
   established row shows and that the engine has not asked about in the last 10
   minutes (`memberUnusedMax`), with every prefix it held, its place under the cap and
   its AS number in the interest key. Its session ended, or the address has another AS
   number or a configured peer now. A failed read drops nothing.

The sweep judges the member and not its address: the engine refuses a question about
an address that no peer has, and a configured peer can take the address. Only what is
older than the read goes, because a member can come back while the worker has the rows
in hand. Each hold has a sequence number, and the sweep drops those up to the last one
made before it read. Each followed member has a mark, which a verdict sets with no lock
and the sweep clears before it reads: the record of a member met since then stays. A
member that comes back and sends nothing before the drop is followed again from its
first UPDATE, as a new one is.

The rows the worker reads carry no route counts unless the filter's bus profile also
admits `show rib`. The peer command asks the RIB for those counts in the name of its
caller, and for a plugin whose profile does not admit the line it leaves the counts out
and asks nothing, so no refusal is logged against the filter. The worker reads no count.
<!-- source: internal/component/bgp/plugins/cmd/peer/summary.go -- fetchRIBSummary, pluginMayRun -->

A row that the bus hides from the plugin reads as a session that ended. An operator
who narrows the `send > to` of the endpoint `bgp-filter-irr`, or the `receive` of a
group, so that it no longer covers `cli:show bgp peer` for a member, makes the filter
drop that member each minute, and follow it again at its next UPDATE.
<!-- source: internal/component/bgp/plugins/filter_irr/members.go -- memberMark, memberWatch.sweep, dropEndedInInstance -->
<!-- source: internal/component/bgp/plugins/filter_irr/readmit.go -- hold, mark, dropEndedMembers -->
<!-- test: internal/component/bgp/plugins/filter_irr/departed_test.go TestATickReleasesAMemberThatLeft -->

Every member that a policy filters is recorded: one whose group states the set,
one whose AS number has a list already, and one whose group is opted out, shown as
such. The second member of an AS keeps the list when the first one leaves.

A remote peer picks its own AS number, and each new one costs a PeeringDB question
and a fetch, so the filter follows at most `memberMax` members (4096). Past that, a
new member with no list behind it waits, and its reason says so: it starts when a
place is free or its list is stored. A session that is already up and has no list has
every route rejected and none held. The first member past the limit logs a WARN, and
`memberRefused` counts them until there is room. A member whose list is known is
still judged by it: it is only missing from the rows, and it makes room for one that
waits for a list.

A commit that keeps the listen range keeps its members. One that removes the range,
or its IRR reference, drops them when it completes.

**A peer starts once its lists are stored.** The filter declares `PeersWait`, so the
engine asks it about each peer whose import chain names it before that peer opens a
session, and asks again every 10 seconds while the peer waits. It asks once more just
before a session is Established. The answer comes from memory: it reads no store and
asks no server.

| What the filter holds | Answer |
|-----------------------|--------|
| A list for every reference of the peer, in every configuration in play | `ready` |
| A reference with no list | `wait`, with the AS-SET or AS number, what the `irr` plugin last reported about it, and the command that fetches it |
| A listen-range member whose set follows its AS number, and no AS number yet | `needs-as`: the engine asks again when the member's OPEN names it |

An opted-out reference needs no list. A list that is stored and old answers `ready`,
so an IRR server that is down keeps no peer waiting that has a list.

The reason comes from `show irr`, which a worker of its own (`runWaitsCoordinator`) asks
while a peer waits, at most once in 5 seconds (`fetchReportInterval`). The answer
itself never waits for that command. When a list or a configuration was published,
the same worker emits `bgp:peer-readiness-changed` with the waiting peers whose
every list is now there and no other, so the engine asks again at once.

The worker does not remember a peer it answered `ready`. When a commit makes such a
peer need a list that is not stored, the filter sends no notice: the engine's
question just before Established gets `wait`, the session ends, and the peer waits.

The worker remembers a waiting peer for 10 minutes after its last question
(`peerAnswerKept`), at most 16384 peers (`peerWaitsMax`). That is as long as the
filter goes on fetching the list of a listen-range member that left. A later question
with no AS number leaves the member's record as it is. A lost notice costs a waiting
peer at most the 10 seconds to the next question.

A session that is up is never stopped for a missing list. A commit that adds the
filter or names another set, and `clear irr`, leave it running, and its UPDATEs are
rejected and held as below.
<!-- source: internal/component/bgp/plugins/filter_irr/readiness.go -- answerPeerReady, readinessOfInInstance, readyUnder, explainWaitInInstance, explainMissingInInstance -->
<!-- source: internal/component/bgp/plugins/filter_irr/peer_waits.go -- peerWaits.record, peerWaits.forget, peerWaits.settle, peerWaits.announce -->
<!-- source: internal/component/bgp/plugins/filter_irr/instance.go -- runWaitsCoordinator -->
<!-- source: internal/component/bgp/plugins/filter_irr/members.go -- askMemberInInstance, recordMemberInInstance, memberUnusedMax -->
<!-- test: internal/component/bgp/plugins/filter_irr/readiness_test.go TestPeerReadyAnswers -->
<!-- test: internal/component/bgp/plugins/filter_irr/peer_waits_test.go TestPeerReadyWithdrawnByCommit, TestPeerReadyForgetsReadyPeer, TestPeerReadyNoNoticeDuringRestore, TestPeerReadyNoticeAfterPeerLeft, TestPeerReadyNoticeAfterQuestionWithNoASNumber -->
<!-- source: internal/component/bgp/plugins/filter_irr/members.go -- meetSession, queueMember, memberWatch.promote, memberWatch.sweep, keepMembersLocked -->

**A commit reaches the filter through the reload pair, not through
`OnConfigure`.** `OnConfigure` fires once, at boot. A live commit is delivered
to `OnConfigVerify`, which holds the candidate, then to `OnConfigApply`, which
makes it the filter's config through the same `handleConfigure` the boot path
uses; `OnConfigRollback` puts the replaced config back. An apply with no
verified candidate is an error. With `OnConfigure` alone the SDK answered every
apply OK and called nothing, so a changed as-set was accepted and ignored.
`test/reload/bgp-filter-irr-added-live.ci` proves the edit is enforced. The
transaction is the SDK's `ConfigTx`, which keeps the verified candidate and
the replaced configuration. Stage 1 `WantsConfig` requests the `bgp` root, so
the same settings reach the internal and forked evaluator.
<!-- source: internal/component/bgp/plugins/filter_irr/filter_irr.go -- runFilterIRR -->
<!-- source: internal/component/bgp/plugins/filter_irr/config_tx.go -- newIRRConfigTx, irrTransaction -->
<!-- source: pkg/plugin/sdk/config_tx.go -- ConfigTx -->

**While a commit applies, every configuration in play must accept a route.** The
filter applies a commit before BGP does, and a rollback undoes BGP first. With one
configuration at a time, a commit that opts a peer out and adds a stricter filter
to its chain would let every route in between the two applies.

1. The filter keeps the last accepted configuration, and each one applied since
   whose transaction is undecided (`commitWindow`). With no commit under way that
   is one.
2. A reference is judged by each kept configuration in which that session, with
   that AS number, has it. Each of them must accept. An opt-out accepts everything,
   one with no list accepts nothing, and a reference none has rejects.
3. `config-apply` carries no transaction id. The apply opens an entry,
   `config-committed` or `config-rollback` names it, and `config-complete` decides
   it. Accepted drops the older configurations, refused drops that one. Two
   transactions can overlap, so a completion touches nothing of another one, and an
   id the window does not hold changes nothing.
4. The lists, the interest key and the members are those of every kept
   configuration. When a completion drops one, the filter writes its interest again
   and wakes the re-admission worker. `show bgp irr`, the check and doctor read the
   newest configuration applied.

A completion that never arrives leaves the stricter rule in force until a later
transaction is accepted. After `keptConfigMax` (16) commits with no completion, the
filter refuses the next one at verify and names the plugin restart that ends it. It
drops no configuration to make room: a route that one refuses could then pass.

There is one limit. BGP copies a session's import chain before it runs it, and
nothing waits for a running one. An UPDATE that waits on a separate-process filter
of the old chain while the whole commit completes is then judged by the new IRR
configuration alone. It can pass although neither configuration accepts it. That is
at most one UPDATE for each session, and only for a commit that loosens the IRR
policy and tightens the chain together. Every filter that a plugin judges from its
own configuration has this limit.
<!-- source: internal/component/bgp/plugins/filter_irr/window.go -- commitWindow, completeTransaction -->
<!-- source: internal/component/bgp/plugins/filter_irr/snapshot.go -- rulingOf -->
<!-- test: internal/component/bgp/plugins/filter_irr/window_test.go TestCommitWindowAcceptsNeitherHalf -->

**A changed as-set starts from no list.** The filter keeps one state for each
distinct list its policies enforce, under the reference that names it: an
AS-SET in the one spelling every store key uses (`store.ASSetName`, upper case),
or an AS number whose set the `irr` plugin's binding names
(`meta/irr-asn/{asn}`), which PeeringDB chose. `handleConfigure` carries a state
over a reconfigure by that reference, never by the session. A session moved to
another set therefore publishes with no list, so an UPDATE after the edit is
rejected and held until the reader has read the new set's stored copy, never
judged against the old one. Every other session keeps its list, and a session
moved to a set another session already enforces finds that list at once.
Keying the state by remote AS, as the filter did until 2026-12-19, made two
sessions of one AS that name different sets enforce whichever was met first.
<!-- source: internal/component/bgp/plugins/filter_irr/dataset.go -- datasetState, newDatasets -->
<!-- source: internal/component/bgp/plugins/filter_irr/state.go -- handleConfigure -->
**A live restore prepares its configuration and every list it enforces.** The filter
reads the saved bindings, pointers and datasets through its transaction's read view.
After affected BGP evaluations drain, it publishes them in one snapshot and
retains the previous lists and members for compensation. BGP holds its imports over
the cutover, so the restored configuration judges alone from its commit: the ones
under it stay in the window and judge again only if the restore is refused. An
earlier native read for the same ASN and AS-SET loses publication when the restore
advances the generation. The reader resumes from the accepted native store after
completion, and reads there the list of each member's AS number, which no backup
holds.
<!-- source: internal/component/bgp/plugins/filter_irr/live_restore.go -- prepareRestore, enterRestore, leaveRestore, completeRestore -->
<!-- source: internal/component/bgp/plugins/filter_irr/stored.go -- read -->

**The prefix-lists survive a restart.** This reverses the owner decision of
2026-10-17 that kept the lists in memory only. Its recorded reason was a state
write that took the SDK's full 5 s under disk load and expired the
first-resolution wait the filter then had
(`plan/journal/startup-wait-expires-under-load.md`); that wait was replaced by
reject, hold and re-admit, and the filter writes no list at all now. Before and
after, as an operator sees it:

| Situation | Before (until 2026-11-15) | After |
|-----------|---------------------------|-------|
| Router reboots, IRR server reachable | `show bgp irr` shows every ASN pending; announcements are rejected and held until each whois answers; the lists can differ from the ones before the reboot | `show bgp irr` shows the same AS-SETs, counts, generation and `refreshed-at` as before; no query is sent at start; announcements are judged against the stored lists at once |
| Router reboots, IRR server unreachable | Every IRR-filtered peer's announcements stay rejected until the server answers | The stored lists are enforced |
| Reload that changes nothing IRR | Every ASN is resolved again | No query; the pointers are read, and a dataset only when its pointer moved |

**How the filter reads.** One worker, `storeReader.run`, started by
`OnStarted`, does every store read and write, never the configure path and
never under `plug.mu`:

1. `OnStarted` queues a full pass before the worker can take a notice. It waits
   for publication so the first UPDATE can use the stored lists. The wait ends
   after half of `ze.plugin.stage.timeout` (2.5 seconds by default or when
   the engine deadline is disabled), clamped between 1 ms and 30 seconds. If the read
   takes longer, the filter logs `doctor-bgp-irr-list-missing`, raises it on the
   report bus, and startup continues while `ze doctor` reports the missing lists
   as overdue. The worker finishes the read in the background and clears the
   startup timeout state and report-bus warning once it publishes (or when a
   live restore takes ownership, which also unblocks the startup wait
   immediately). A private restore supplies its own lists and skips this wait.
   The pass reads the generation counter
   (`meta/irr-generation`), then for each list the policies enforce
   (`datasetRef`: an AS-SET, or an AS number whose set PeeringDB chooses) the
   binding (an AS number only), the pointer (`meta/irr-set/{as-set}`) and, when
   the pointer names a copy no list holds already, the dataset it names. A copy
   some list holds is shared, not compiled again, in this pass or a later one.
   What it found is installed and published in one swap under
   `plug.mu` (`apply`, then `publishLocked`), and the readmitter is woken.
2. The pass then writes the interest key `meta/irr-interest/bgp-filter-irr`
   (every set a policy names, and the AS numbers whose set PeeringDB chooses,
   those of listen-range members included) and
   emits `irr/interest-changed`, when the interest changed. A set leaves it only
   when no kept configuration and no member names it any more. A refused write is
   retried every minute and reported (`doctor-bgp-irr-interest-unsaved`). The
   write comes after the publish, so a slow store never delays a list. Only the
   capture of the interest takes the restore gate, which every `config-complete`
   needs, so a slow store delays no commit either. The worker is the one writer of
   the key, so two interests are stored in the order they were captured.
3. Each `irr/dataset-stored` notice, subscribed at stage 5 so none is lost
   before the first read, queues its AS-SET and generation. The next pass reads
   the lists of that set and every list whose set PeeringDB chooses, because a
   binding that moved is announced only by the new set's notice. A notice whose
   generation skips one the reader has not seen means a notice was lost: the
   pass reads every pointer again.
4. A reload after the start asks for a full pass, so a newly named set is read
   at once if stored, and the interest notice makes the `irr` plugin fetch it
   if not.

A read answers one of three ways, and `apply` treats each differently: nothing
stored (`store.ErrNotStored`: not fetched yet, or `clear irr` removed it) drops
the list, so the peer's announcements are rejected and held; a stored value
that cannot be used (a failed digest or decode, a store error, a family over
the 500,000-prefix bound) keeps the list enforced before, logs a WARN and reports
`doctor-bgp-irr-stored-copy-unreadable`; a copy read is installed.

A session can be up with no list only after it started: a commit gave it a filter or
another set, or `clear irr` removed the list. Its UPDATE is judged at once, with no
wait: its announcements take the filter's on-error verdict, reject, its
withdrawals still apply (`keepWithdrawals`), and the announced prefixes are
held. The re-admission path below asks the peer for them by ROUTE-REFRESH once
the list is published. A configure that runs before `OnStarted`, inside the
startup handshake, where no state RPC is served, asks the reader for nothing.

**What the filter reports.** A runtime doctor check, `bgp-filter-irr-stored-copies`,
answered by `answerDoctorCheck` in the filter's own process, reports
`doctor-bgp-irr-stored-copy-unreadable` per policy whose stored copy could not be
used, naming the AS number, the set and the peers (`policyRowsLocked`, the rows
of `show bgp irr`), `doctor-bgp-irr-interest-unsaved` while the interest key is unsaved, and
`doctor-bgp-irr-stored-copy-behind` when the generation the `irr` plugin last
raised is above the one the reader applied. `show bgp irr` has rows for the
configured peers and for the listen-range members the filter follows. A listen range
with no followed member has no row, so the doctor check reports the list of each
AS-SET its group or chain names. It reports `doctor-bgp-irr-members-full` while the
filter follows its limit of 4096 members and refuses others. The refresh metrics
(`ze_irr_refresh_outcomes_total`, `ze_irr_data_age_seconds`) are the `irr`
plugin's; the filter registers none.
<!-- source: internal/component/bgp/plugins/filter_irr/doctor.go -- storedCopyCheckDecl, answerDoctorCheck -->

**The evaluator reads a snapshot.** The plugin registers one evaluator with
`sdk.OnFilter` (`evaluate`), called through the typed bridge slot when the
plugin runs internal and once per route of a `filter-update` batch when it
runs forked, concurrently on the engine's goroutines. It takes no lock and
never waits: it reads `irrSnapshot`, one immutable value holding the policies of
every session and listen range, the list behind each (nil while nothing is
stored) and the members the filter follows, swapped whole through an atomic
pointer. `publishLocked` builds it under `plug.mu` wherever a configuration, a list
or a member changes. A route is therefore judged by one set of lists and, with no
commit under way, wholly by one configuration. While one applies, the snapshot holds
every configuration in play. The one lock an accepted UPDATE can take is the
readmitter's, when its session holds a prefix or is a member not yet followed.
`show bgp irr` reads the newest configuration and the lists under `plug.mu`.
`| limit peer` and `show bgp irr check` select an exact enrolled name first, then
an exact configured peer name (including a peer with no IRR policy or no remote
AS, which is refused as not enrolled rather than ambiguous), then an address.
They ignore case only when the name identifies one peer across all enrolled
sessions and configured peer names. The pipe keeps the exact names it resolved
when it selects the rows to show.
<!-- source: internal/component/bgp/plugins/filter_irr/config.go -- parseIRRConfig -->
<!-- source: internal/component/bgp/plugins/filter_irr/rows.go -- sessionSelected, matchedRowsForLocked, showIRRCheck -->

The evaluator finds the policy from the filter name, the `peer-name` and
`peer-group` fields, and the AS number of the UPDATE. It declares those two
fields beside `prefix` and `withdrawn` because the header of `filter-update`
names a peer by address only. A configured session matches only with the AS
number its configuration states. A listen range's policies serve only a name
starting `dyn-`, which configuration reserves for its members, so a configured
peer missing from the snapshot never takes its group's policy. A member's AS
number names its list when the group states no set. Anything else rejects its
announcements and holds nothing.

**Its filter names are declared.** At Stage 1 the plugin declares two filters, on
import, failing closed: `default`, which a chain entry naming the plugin alone
runs, and the AS-SET form of `store.ReferenceASSetPattern`. The config load
judges every reference against them, and the filter's own verifier
(`refuseBadReferences`) judges the import chains of the bgp root, every group and
every peer, and names the level, the value, the accepted forms and the command
that fixes it. An AS number and a name holding a config variable are refused
like any other name: the plugin named alone already follows each session's AS.
The BGP judge of chain references speaks before that verifier at load and at
commit, and it names no plugin, so the filter registers what its pattern takes in
plain words (`filterapi.MustRegisterFilterNameForm`): the refusal shows them in
place of the expression. It offers the plugin alone unless a policy instance has
that name. Then it offers `bgp-filter-irr:default`. The plugin's own verifier sees
only the BGP subtree, so it always spells out `bgp-filter-irr:default` when it
suggests the session filter. The plugin also registers that
its names take no variable (`filterapi.MustRegisterFilterNamesTakeNoVariable`), so
that judge refuses `bgp-filter-irr:$remote_as` too, at the group that holds it, and
any other variable the same way. A start then leaves out that group alone. Both
filters run on import, so on export every name gets one refusal: it says so, and its
fix deletes the entry. Until 2026-12-19 the name passed the judge,
the filter refused it at its Stage 2, and ze did not start. The verifier stays as a
second check.
<!-- source: internal/component/bgp/filterapi/name_form.go -- MustRegisterFilterNameForm, FilterNameForm, MustRegisterFilterNamesTakeNoVariable -->
<!-- source: internal/component/bgp/config/external_filters.go -- undeclaredFilterError, wrongDirectionError, nameChainPath, judgeExternalChainTemplate -->
<!-- source: internal/component/bgp/plugins/filter_irr/filter_irr.go -- evaluate, handleFilterUpdate, filterDecls -->
<!-- source: internal/component/bgp/plugins/filter_irr/snapshot.go -- irrSnapshot, newSession, policies, policyNamed -->
<!-- source: internal/component/bgp/plugins/filter_irr/state.go -- publishLocked -->
<!-- source: internal/component/bgp/plugins/filter_irr/reference.go -- refuseBadReferences, badReferenceError -->

Each family of a stored list is bounded on its own by the store's
`store.DatasetFamilyMax` (500,000), the one declaration of the bound: the `irr`
plugin stores no family longer, and the firewall bounds each family by the same
constant, so a list both consumers name is enforced by both or by neither. The
two families shared one 500,000-entry cap here until 2026-11-15, which refused
a list of 400,000 IPv4 and 200,000 IPv6 prefixes the store held and the
firewall enforced. A list with a family over the bound is refused whole, never
cut: the read fails with an error naming the IPv4 and IPv6 counts and the
bound, and the previous list stays in force. A cut filled the budget with IPv4
first, so every IPv6 route was rejected while the refresh reported success.
<!-- source: internal/component/bgp/plugins/filter_irr/filter_irr.go -- prefixListFromIRR, oversizedListError -->

**A route rejected for a list reason is asked for again, by ROUTE-REFRESH.** The
owner asked for it on 2026-10-17. No RFC obliges it: RFC 2918 Section 1 says
only that "When the inbound routing policy for a peer changes, all prefixes from
that peer must be somehow made available and then re-examined against the new
policy", in an introduction. `handleFilterUpdate` hands every verdict to the
`readmitter`, block by block: a rejected prefix, whether the session had no list
or the list did not hold it, is held under (peer, family, prefix); an accepted or
withdrawn one is dropped. An UPDATE rejected whole holds every prefix it
announced, the ones the list admits too, because the engine dropped them all.
A session holds only when a list the filter follows stands behind one of its
references, in any configuration in play, or when it is a listen-range member just
recorded, whose list will come. Any other hold would never be released, and would
fill the shared limit: a session no configuration knows holds nothing, nor does a
member past the cap, whatever other reference its group has. The held count is an atomic beside the map, so an UPDATE with
nothing to hold and nothing held takes no lock. The reader's `apply` wakes the
worker whenever it publishes a changed list, and the worker sends `request peer <peer>
refresh <family>` for each peer and family with a held prefix that every
reference of the session now admits, then drops those prefixes: the peer sends
them again and the filter holds again any it still rejects. Every reference has
to admit it because the chain runs them all. An opted-out reference admits
everything.
<!-- source: internal/component/bgp/plugins/filter_irr/snapshot.go -- mayAdmit, lists -->

A list can be published while a verdict is still running, after the verdict read
its snapshot and before it held what it refused. The wake of that publish then finds
nothing held. So a verdict that held a prefix wakes the worker itself when another
snapshot replaced the one it read. Without that wake, the prefix would wait for the
worker's timer.
<!-- source: internal/component/bgp/plugins/filter_irr/filter_irr.go -- readmitIfRepublishedInInstance -->
<!-- test: internal/component/bgp/plugins/filter_irr/members_test.go TestAListPublishedDuringTheVerdictStillWakesTheWorker -->

A whole reject is the one verdict that can make that a loop. The admitted
prefixes it holds are due on every pass, the peer resends the same UPDATE, and
the filter rejects it whole again, once a minute (`readmitInterval`) for
as long as the peer keeps announcing it. A refused prefix in an MP_REACH_NLRI
of a CIDR family no longer causes one: the UPDATE is a modify, so only the refused prefix is held, and a
pass asks for nothing until the list admits it. The case that remains is a
refused prefix in a block the engine cannot rewrite, a FlowSpec destination for
one, beside a prefix the list admits.

Replaying from Adj-RIB-In was the alternative that puts nothing on the wire, and
it does not exist: the import chain runs before `bgp-adj-rib-in`, which stores
only the routes the chain accepted, so the rejected route is held by nobody.
ROUTE-REFRESH is the only path. The worker first reads `show bgp peer | limit ip
<address> | recursive`, which answers the peer rows as a list, wrapped as
`{"data": [...], "pipe": [...]}` because `| limit ip` records pipe metadata
(`command.injectPipeMeta`): a peer that is not established has the prefixes it held
before the read dropped, because a session that comes back sends everything again.
So does an absent one. The engine never answers no rows for an address that no peer
has: it refuses with "no BGP peer matches", and the worker knows an absent peer by that
text, which a test compares with the engine's own. A configured peer whose row the bus
hides from the plugin gets the same refusal, so nothing it holds is asked for. An
answer of any other shape,
or a row missing the address, the state or, for an established peer, the
negotiated `capabilities > route-refresh`, is a read that failed. Route Refresh must be negotiated with the peer: ze
advertises it only with `session { capability { route-refresh enable } }`
(`reactor/config_capabilities.go`), and the peer must advertise it too. A peer
without it, or whose refresh the engine refuses with `errSendNotPermitted`
because its binding grants neither `send [ refresh ]` nor `send [ * ]`, gets
one warning, and its admitted prefixes are dropped rather than
asked for forever. The fix in it comes from the configuration of the session
(`readmissionOf`): the peer by its name, under its group when it has one, or the group
of a listen-range member, because the peer list takes no address as its key. When the
configuration has the setting already, or no configuration names the session any more,
the fix is the command that shows the peer. Warnings are remembered for at most 256
peers. A refresh refused with `ErrFamilyNotNegotiated`, because the session no
longer carries the family, drops the prefixes too, with no warning: the next
session that carries it sends every route again. Any other refresh failure, a
timeout for one, holds the
prefixes again for the next pass, except one an UPDATE judged while the
request was in flight. The reactor's refresh command skips a peer without the
capability in silence, which is why the worker asks first, and it answers
success for a peer whose session went down meanwhile, which is why the worker
reads the session again: down or absent drops what the peer holds, and a read
that fails drops nothing. The admitted prefixes are dropped before the request
rather than after, so a prefix the peer's reply is rejected for again stays
held.

**The worker waits out a config transaction.** The engine refuses a plugin the peer
rows while a transaction is in flight ("peer inspection refused for now"), and
`config-complete` is part of the transaction: the refusal ends after the last
participant answered it. So an apply does not wake the worker. The completion does,
and the worker starts its pass 250 ms later. A list can also arrive during a
transaction, one this plugin takes no part in included. A pass the engine refuses
for that reason stops at once, keeps everything held, and is tried again after
250 ms, then after twice that, up to every 2 seconds, 15 times. After that the
worker warns and leaves it to its timer. No other failed read is tried again before
the timer.
<!-- source: internal/component/bgp/plugins/filter_irr/readmit.go -- readmitRetry, notifyCompleted, pass -->
<!-- source: internal/component/plugin/server/read_preview.go -- ConfigUnsettled -->
<!-- source: internal/component/plugin/server/reload_tx.go -- finishWithLock -->

Configure warns once for each enrolled peer, and each listen range, whose binding
lacks the grant, and once for each to which ze does not advertise Route Refresh.
`ze doctor` reports the same (`readmission`). A listen range states both in its
group. The
peer's binding decides the grant when it states a `send` list, and its group's
otherwise, because `send` is not cumulative across levels
(`bgp/config/resolve.go`); the peer's `session > capability > route-refresh`
decides the capability the same way (`configjson.GetCapability`).

The worker is one goroutine for the plugin's life, started in `OnStarted` and
stopped when the plugin returns. Its wake channel has depth one, so a burst of
publishes is one pass. Its timer, `readmitInterval` (one minute), drops what a
peer that went down holds and asks again for what the published lists admit.
It fetches nothing: a failed fetch is retried by the `irr` plugin's schedule,
and the list it then stores reaches the worker through the reader's publish. The held
set is capped at `heldPrefixMax`; a prefix refused by the cap is evaluated again
only when its peer sends it again. A held prefix records its session, by the
peer's address and name, never the reference or the AS number that rejected it.
A commit that moves a session to another reference or another set therefore
keeps what it held, and wakes the worker, because the new list may be here
already. What a session holds is dropped once no configuration in play has an import
chain of it that names the filter, or has its peer: when the commit completes. Each
tick of the timer does the same, because a verdict that read the snapshot before that
completion can hold a prefix just after it. While a restore holds the cutover the tick
leaves this out: a refused restore puts back the configurations under it.
`test/plugin/filter-irr-readmit.ci` proves the path end to end.
<!-- source: internal/component/bgp/plugins/filter_irr/config.go -- grantsRefresh, advertisesRouteRefresh -->
<!-- source: internal/component/bgp/plugins/filter_irr/readmit.go -- readmitter, run, pass, readmit -->
<!-- source: internal/component/bgp/plugins/filter_irr/readmit_engine.go -- dispatchEngine, sessionFromPeerAnswer, peerRowsOf -->

Removing the `filter_irr/` directory removes every IRR filter feature. The
plugin self-containment test proves it.

## Design decisions

| Decision | It forbids | Source | Date |
|----------|------------|--------|------|
| A peer filtered by IRR does not start until its list is downloaded. On a listen range, where the AS number comes from the peer's OPEN, Ze does not reply to that OPEN until the list is there, and after a long delay it acts so that the peer tries to connect again. | Establishing a session whose IRR list is not stored, and relying on reject, hold and ROUTE-REFRESH for its first routes. Ending a long wait in a way that makes the peer stop or damp its retries. | plan/records/ruling-bgp-irr-list-before-session.md | 2026-12-22 |
| Lists refresh at the configured interval. A refresh that fails keeps the stored list, and only raises a warning in `ze doctor` and in the Prometheus metrics. | Dropping a stored list, or stopping, delaying or refusing a session that has one, because a refresh failed or the list is old. A failed refresh that neither `ze doctor` nor the metrics show. | plan/records/ruling-bgp-irr-list-before-session.md | 2026-12-22 |

## Facts

| Fact | Source | Status | Date |
|------|--------|--------|------|
| RFC 2622 Section 5 states the form of an AS-SET name. "All as-set names start with prefix "as-"." "A hierarchical set name is a sequence of set names and AS numbers separated by colons ":"." "At least one component of such a name must be an actual set name (i.e. start with one of the prefixes above)." "All the set name components of an hierarchical name has to be of the same type." The example it gives is AS1:AS-CUSTOMERS. | https://www.rfc-editor.org/rfc/rfc2622.txt Section 5 | verified: The quoted sentences were read in the downloaded text. | 2026-12-19 |

## Constraints

**The per-peer `irr { as-set }` YANG augment must cover three paths**: a
standalone peer, a grouped peer, and the group-level session.

**Every writer of a mutable plugin field holds `plug.mu`**: `config`, `window`,
`members`, `datasets` and each state in it, and `started` is read and
written under the same lock. A writer of the first three calls `followLocked`, which
rebuilds the lists and publishes. The readmitter's lock is taken inside `plug.mu`,
never the other way round. The reader captures under a read lock which lists
to read and the copies held now (`readTargets`), reads with no lock held, and
`apply` looks each list up again under the write lock: one a reload stopped
naming is left out. An outcome is complete by itself, the compiled list
included, so it applies whatever reloads did to the state meanwhile.
<!-- source: internal/component/bgp/plugins/filter_irr/state.go -- handleConfigure, readTargets, apply -->
<!-- test: internal/component/bgp/plugins/filter_irr/stored_test.go TestUnchangedReadLeavesAListReloadsDroppedToTheNextRead -->

**The filter writes one key, its own.** It holds a read-only grant on the
datasets, pointers, bindings and generation, and a write grant on
`meta/irr-interest/bgp-filter-irr` alone (`register.go`,
`statestore.RegisterPluginKeyInstance`). See `docs/architecture/irr-owner.md`
for the keys and `docs/architecture/resolve.md` for the store the owner runs.

**A test feeds the route fields, never the text form.** The evaluator reads
only the fields it declares, so an input carrying the old `update` text and no
fields judges an UPDATE that announces nothing, and its assertion passes
whatever the list holds. An input with no `peer-name` belongs to no session and
is always rejected. The helpers in `route_fields_test.go` write the prefix
fields in the shape the engine sends, and those in `sessions_test.go` add the
session's.
