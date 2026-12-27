# The reject-asn Filter Plugin

A peer that leaks its transit sends you paths that run through its upstream.
Ze's answer until now was the max-prefix limit, which stops the leak by dropping
the session, so the peer's legitimate routes go with the leaked ones and an
operator has to reset it by hand.

`bgp-filter-path-asn` is the cheaper check RFC 7454 Section 9 recommends. An
operator lists the ASNs that must not be reached through a peer. A route whose
AS_PATH carries one of them is dropped and the session stays up.

<!-- source: internal/component/bgp/plugins/filter_path_asn/filter_path_asn.go -- plugin entry point, configure -->
<!-- source: internal/component/bgp/plugins/filter_path_asn/register.go -- registration and the reject-asn match condition -->
<!-- source: internal/component/bgp/plugins/filter_path_asn/config.go -- position, positionSet, positionsByKey, parseRejectASNLists -->
<!-- source: internal/component/bgp/plugins/filter_path_asn/match.go -- senderASN, matchPositions, matchPattern, pathShape, positionAt -->
<!-- source: internal/component/bgp/plugins/filter_path_asn/yang/ze-filter-path-asn.yang -- the config schema -->
<!-- source: internal/component/bgp/plugins/filter_path_asn/curated.go -- curatedNetwork, curatedTransitFree, curatedLookup -->
<!-- source: internal/component/bgp/plugins/filter_path_asn/register_completion.go -- curatedASNValues, curatedASNHelp -->
<!-- source: internal/component/bgp/plugins/filter_path_asn/command.go -- handleCommand, showRejectASN, limitNameFromPipe, showKnownTransitFree, countAttachments, statementLists -->
<!-- source: internal/component/bgp/plugins/filter_path_asn/register_command.go -- the wire methods, the forwarders and the pipe shapes -->
<!-- source: internal/component/bgp/plugins/filter_path_asn/metrics.go -- rejectCounter, rejectSlot -->
<!-- source: internal/component/bgp/plugins/filter_path_asn/yang/ze-filter-path-asn-cmd.yang -- the command tree -->

The interop proof is the scenario `bgp-path-asn-leak-frr`
(`test/interop/scenarios/bgp-path-asn-leak-frr/`). FRR announces two prefixes on
one session that differ only in their AS_PATH, and ze must drop the one reached
through the listed ASN, install the other, and never re-advertise the dropped
one to BIRD downstream. The second half is what stops the scenario passing
against a ze that rejects everything.

## The config

```text
policy {
    reject-asn NO-TRANSIT {
        indirect [ 174 3356 ];
    }
    statement reject-asn-NO-TRANSIT {
        rule allow-clean {
            when { reject-asn NO-TRANSIT; }
            action continue;
        }
        default deny;
    }
}

bgp {
    router-id 192.0.2.1
    session {
        asn {
            local 65000
        }
    }
    peer peer-a {
        filter {
            import {
                filters [ reject-asn-NO-TRANSIT ];
                final accept;
            }
            export {
                filters [ reject-asn-NO-TRANSIT ];
                final accept;
            }
        }
    }
}
```
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- filter-policy -->

The chain names the statement instance by its bare name, JunOS style, and the
statement rule's `when { reject-asn ...; }` condition names the list. A chain naming the list
itself, as `NAME` or `reject-asn:NAME`, is refused at commit: no BGP filter
serves the reject-asn type.

## The position vocabulary

A token of the flattened path holds a SET of properties, not one label.

Three of them PARTITION the path, so every token holds exactly one:

| Primitive | What occupies it |
|-----------|------------------|
| `direct` | The leading run of tokens that equal the SENDING peer's ASN, prepends collapsed. A run of four prepends is one direct position |
| `origin` | The last token, unless the leading run reaches it |
| `transit` | Every token between the two |

The leading run wins over the origin. A path of one ASN, sent by the peer that
owns it, is therefore direct and not the origin.

A fourth property CUTS ACROSS that partition. `nth n` says the token sits at
collapsed position n, counted from us and 1-based. In `[P A O]` the second ASN
is both `nth 2` and transit; in `[P A]` it is both `nth 2` and origin. That is
why a token cannot be reduced to one label, and why the matcher tests both
families for each token.

An operator writes one of seven keywords, never a primitive.

| Keyword | Matches where | An operator writes it to say |
|---------|---------------|------------------------------|
| `direct` | direct | The peer itself must not be this ASN |
| `indirect` | transit, origin | The route must not be REACHED through this ASN. The peer being the ASN is fine |
| `transit` | transit | The route must not pass through this ASN on its way |
| `origin` | origin | This ASN must not originate the route |
| `anywhere` | direct, transit, origin | The ASN must not appear anywhere |
| `nth <n>` | collapsed position n | This ASN must not be n hops away from us |
| `regex` | nothing | The values are patterns, not ASNs. See below |

`indirect` is the everyday keyword, because it says the operator's own sentence:
do not give me anything you reached through a transit provider, and peering with
that provider directly is still fine.

`direct` is RELATIONAL and `nth 1` is POSITIONAL, which is why both earn a place.
In `[3356 65001]` learned from AS65001, 3356 is at `nth 1` and is NOT `direct`.

The first five rows are declared once, as `positionsByKey`
(`internal/component/bgp/plugins/filter_path_asn/config.go`), and
`TestPositionKeyExpansion` asserts the table itself. An expansion that changed
silently would change every list in every config at once, and no test of the
matcher would name it. `nth` is not in that table: its position is a NUMBER, so
a fixed bitmask cannot hold it, and `parseOneList` reads it on its own.

## A run collapses, wherever it sits

`nth` counts RUNS rather than tokens. A run of consecutive identical ASNs
advances the count once, anywhere in the path, not only in the leading run.

The reason is the peer. Counting tokens would let AS3491 move itself off your
`nth 2` rule by sending `[65001 65001 3491]`, so the peer would choose which of
your rules fires. Counting runs takes that choice back.

## `direct` is the sender, not index zero

This is the one definition worth reading twice, because the wrong reading passes
almost every test and accepts the exact leak the filter exists to catch.

Take the path `[3356 65001]` and the list `indirect [ 3356 ];`.

| Learned from | 3356 is | The route is |
|--------------|---------|--------------|
| AS3356 | direct, because the sender's own leading run is direct | ACCEPTED. `indirect` excludes it |
| AS65001 | transit, because AS65001 sent it and 3356 is not AS65001 | REJECTED. AS65001 handed us its upstream |

3356 sits at index zero in both rows. The index decides nothing; the sender
does. RFC 7454 Section 9 names the same distinction for a route server, where
the first ASN is a member and the peer is the server.

`pathShape` measures the run and `positionAt` judges each index against it
(`internal/component/bgp/plugins/filter_path_asn/match.go`).

## The path a list judges

A list judges the AS numbers the route traversed, not the AS_PATH attribute as
it arrived on the wire.

A peer that did not negotiate the four-octet AS capability sends an AS_PATH that
holds AS_TRANS (23456) wherever a four-octet AS number belongs, and sends the
real numbers in the AS4_PATH attribute (RFC 6793 Section 4.2.2). The reactor
reconstructs one path from the two before any filter sees the subject
(RFC 6793 Section 4.2.3). So `indirect [ 199524 ]` rejects a route that reached
AS199524 through such a peer, AS_TRANS is not a value an operator lists, and the
format has no second `as4-path` keyword to write a rule against.

<!-- source: internal/component/bgp/policyview/aspath_text.go -- View.ASPathText -->
<!-- source: internal/component/bgp/policyview/readers.go -- View.reconstructedPath, View.requireFourOctet -->
<!-- source: internal/core/bgp/attribute/as4.go -- MergeAS4Path -->

## The `reject-asn` condition

The package also registers the `reject-asn` condition of a `policy { statement }`
rule's `when` block. `policy { statement GUARD { rule allow-clean { when { reject-asn NO-TRANSIT; } action continue; } default deny; } }`
matches a route the `NO-TRANSIT` list rejects on neither arm. It is compiled
from the list's own config, never from the plugin's process, and judges the same
AS-path text with the same two arms; the sender comes from the view's session,
which knows it on import only, as `senderOf` reads the direction. A reject that
refuses the route on a live run is counted in
`ze_filter_path_asn_rejects_total` under its direction and slot, once per
UPDATE for a statement (`MatchRoute.CountRefusal`). A reject in
`show policy test`, a display-only run that refuses no route
(`MatchRoute.Reports`), is not counted. On a multi-prefix UPDATE judged one
prefix at a time (`Chain.RunGrouped`) the reject is held until that pass
decides the UPDATE. When the pass hands the UPDATE back to the whole-UPDATE
run (an external member's raw rewrite), the held reject is dropped and that
run counts what it refuses, as it does for an UPDATE judged whole from the
start.
The `show ... reject-asn` commands are unchanged.

The condition and its counters run in the daemon, including when
`bgp-filter-path-asn` runs as an external command process. The plugin's init
registers its metrics through the deferred `registry.InjectPluginMetrics`
hook, so the daemon exporter counts real refusals without waiting for the
command process to publish anything. The command process does not publish
another copy of these counters. With no metrics registry, filtering still
runs and its counter updates are no-ops.
<!-- source: internal/component/bgp/plugins/filter_path_asn/register.go -- init -->
<!-- source: internal/component/bgp/plugins/filter_path_asn/metrics.go -- setMetricsRegistry, fmetrics, rejectCounter -->

<!-- source: internal/component/bgp/plugins/filter_path_asn/condition.go -- compileBGPCondition -->
<!-- source: internal/component/bgp/policychain/match.go -- MatchRoute -->
<!-- source: internal/component/bgp/policyview/view.go -- Session -->

## The two arms of a list

A list is one reject set with two arms, and a route matching either is rejected.
There is no ordering between them.

| Arm | Subject | Cost |
|-----|---------|------|
| The five position leaf-lists and `nth` | Each token of the path, judged at the properties it holds | Zero allocation, linear in the path |
| The `regex` leaf-list | The whole space-separated path string | RE2, linear in the subject and no backtracking |

The zero-allocation guarantee covers the position arm. A list carrying patterns
pays RE2's cost for them, which is stated rather than hidden.

A pattern sees the same flattened string every other reader of the format sees,
so it reaches an AS_SET member, it reaches a four-octet ASN reconstructed from
AS4_PATH, and no bracket appears in the subject. The subject
is the ASNs separated by single spaces, and it carries no trailing space. So an
anchored pattern that ends in a space, such as `^3356 174 `, misses the path
`[3356 174]`, whose subject is `3356 174`. Write the boundary as an alternation,
`^3356 174( |$)`, to match that path and every longer one that starts with it.

## What the parse refuses

The SCHEMA makes most of the refusals. Every ASN leaf-list is `type uint32`,
`regex` is `type string` and an `nth` index is a `uint8` bounded 1..255, so a
name written where an ASN belongs, an ASN past 4294967295, an index outside the
range and a keyword nobody declared are each refused by
`config.ParseTreeWithYANG` before the plugin sees the config.

Three refusals are left to the plugin's own parse (`parseRejectASNLists`), each
naming the list and what is wrong.

| Config | Refused because |
|--------|-----------------|
| A list that names nothing: every leaf-list absent or empty and no `nth` entry | It rejects nothing while reading like a safety filter, and no schema can see it: an absent leaf-list has no node to walk. An empty leaf-list and an absent one are one state by the time the config is delivered |
| An `nth` entry with no ASN | The same, one level down |
| A pattern that does not compile, or one longer than 512 characters | A broken pattern that reached the hot path would be a rule the operator wrote and Ze never ran |

## The decisions

**The type name states the ACTION.** `as-path-list` and `prefix-list` are
data-shaped names because they hold pure match criteria whose action comes
from the `statement` rule that references them. This condition's list only
ever names ASNs to reject, so it follows `remove-private-as` instead. It names
the ASN rather than the path, because the ASN is what an operator lists and the
leaf-list it is written under already says where in the path it matters.

**A list is an unordered reject SET.** There is no ordering and no
first-match-wins, which is what keeps the type different from `as-path-list`.
Both stay, and neither subsumes the other.

**The position is a KEYWORD, with the ASNs beneath it.** One set of ASNs shares
one position far more often than one ASN needs its own position, so the set is
written once, as an ordinary bracketed leaf-list. Six of the seven keywords are
plain leaf-lists with no wrapper. `nth` alone takes a number, which a leaf-list
name cannot carry, so it alone is a keyed list.

The keyword names also let each one carry its own YANG TYPE, which an earlier
shape could not. The ASN leaf-lists are `uint32` and `regex` is a bounded string,
so the schema refuses a name where an ASN belongs. A single `asn` leaf-list under
a position key had to be a union of both, and a YANG union cannot say which arm
belongs under which key.

**`regex` is a keyword beside the position keywords rather than a modifier on
one.**
Its values are patterns, so no position applies to them. One leaf, one shape: an
operator who needs a shape question writes it in the same list rather than
attaching a second filter type.

**The plugin declares no filters at Stage 1.** `policy.BuildRegistry`
(`internal/component/policy/registry.go`) discovers each reject-asn list from
the `ze:filter` marker on its YANG list. A BGP chain names a `statement`
instance whose rule's `reject-asn` condition reads that list. The compiled
condition runs in the daemon over the route view; it does not call the command
process through `filter-update`.

**A declared RFC 9234 role needs no `reject-asn` list.** The RFC 7454
Section 9 check a role implies is `bgp-role:upstream-asn`, which `bgp-role`
inserts on the role's sessions and evaluates against the upstream ASNs it
derives from config (`docs/guide/bgp-role.md`, "The Upstream Check a Role
Inserts"). A `reject-asn` list stays the operator's own position rule, and
no config rule requires one.
<!-- source: internal/component/bgp/plugins/role/upstream.go -- upstreamInsertions -->

**Ze ships NO ASN set.** Curated data feeds completion and a `show` annotation
column, never a decision. A network that leaves the Tier-1 club would otherwise
keep dropping routes with nothing in the config file to point at.

## The curated table

`curated.go` holds 15 transit-free networks as a Go literal: an ASN, a network
name, and, for one entry, a note. Its header names both sources and carries a
`Curated:` date rather than a `Generated:` date, because no authority publishes
this set in a machine-readable form. There is no refresh verb, and that absence
is a decision rather than unfinished work. `show bgp reject-asn known
transit-free` prints the date, which is the only staleness signal there is.

Three surfaces read the table and no others: the completion on the `asn`
leaf-list, the annotation column of `show bgp reject-asn`, and the pasteable
block `show bgp reject-asn known transit-free` prints. No config path, no filter
path and no commit rule reads it.
`TestCuratedTableDecidesNothing` reads `config.go`, `match.go` and
`filter_path_asn.go` and fails if any of them names it.

**AS174 is recorded as contested, not resolved.** The undated source omits it;
the dated one records it added and removed repeatedly, over a declared
paid-peering arrangement and a gap in its IPv6 peering. The table carries the
disagreement and the completion dropdown prints the word `contested`. Choosing a
side quietly would put an editorial judgement on a surface with no way to show
its working, and the table decides nothing, so there is nothing to decide.

## Completion is a suggestion, never a constraint

Each of the five position leaf-lists, and `nth`'s own `asn` leaf-list, carries
`ze:validate "transit-asn"`.
`register_completion.go` declares that name at `init()` through
`yang.RegisterSuggestion`, passing `curatedASNValues` (which ASNs to offer) and
`curatedASNHelp` (which network each one is). It declares no `ValidateFn`, so
the leaf refuses nothing its `uint32` type already admits: an ASN the table has
never heard of is accepted with no warning, and an operator who ignores the
dropdown loses nothing.

`RegisterSuggestion` exists because `RegisterValidators`
(`internal/component/config/validators_register.go`) is a central list: config
cannot import a plugin to write a row in it, and the plugin cannot reach it. The
validator it declares carries a nil `ValidateFn`, and `applyCustomValidators`
skips such an entry
(`docs/architecture/config/yang-config-design.md`, Completion-Only Validators).

`TestCompletionIsNeverAConstraint` holds the line at three levels: the registry
entry has no `ValidateFn`, the editor's value gate accepts an unlisted ASN, and
the full module walk reports nothing for one.

The seven keywords complete as ordinary children of the `reject-asn` list, each
with the help text its YANG `description` declares, so an operator meets the
vocabulary by pressing Tab inside the list.

## What an operator can ask

Two commands, owned by the plugin so removing it removes them with the
handlers and the config schema. Each answers structured data, so `| json`,
`| yaml` and `| table` all render it.

The command process requests both the `policy` and `bgp` roots at Stage 1.
Its config transaction installs the lists and their peer attachment counts
together, including when the plugin runs as an external process.
<!-- source: internal/component/bgp/plugins/filter_path_asn/filter_path_asn.go -- runFilterPathASN, parseRejectASNConfigByInstance -->

| Command | Answers |
|---------|---------|
| `show bgp reject-asn` | every list: each ASN once, with the effective position set, the curated annotation, and the peers that name the list on import and on export |
| `show bgp reject-asn \| limit name <name>` | the same record for one list, narrowed server-side through the declared `limit` pipe operation |
| `show bgp reject-asn known transit-free` | the curated set as a pasteable `indirect [ ... ];` block that goes directly under `reject-asn NAME { }`, with the sources and the curated date as comments |

**The listing prints the effective set, not the blocks.** An operator who wrote
3356 under `indirect` and under `direct` has ONE rule, and the filter acts on the
union. Printing the blocks back would make the reader compute it.

**An ASN the curated table does not know prints with an empty annotation.** It
is never omitted and never guessed. The operator has a policy decision to make
about that ASN, and an invented network name would be an input to it.

**The peer counts are what tell a working list from an inert one.** A list no
chain names refuses nothing while reading like a safety filter, which is the
failure the parse already refuses for an empty list. The parse cannot see peers,
so `countAttachments` reads the chains at every config level, through all three
spellings of a reference, and the count surfaces it. A chain naming a statement
instance whose `reject-asn` condition names the list counts for the list too
(`statementLists`), and a peer reaching one list both ways counts once.

**`known transit-free` is the only route the well-known set takes into a
config.** Ze acts on no ASN it was not configured with, so the authoring aid is
what closes the gap between "Ze knows these ASNs" and "Ze ships a list that
decides". After the paste the config holds NUMBERS, and a later change to the
curated table cannot alter what that config does.
`TestKnownTransitFreePrintsPasteableBlock` feeds the printed block back through
the config parser, so a rendering change that stops it being pasteable is a red
test rather than an operator's problem.

**Narrowing arrives through the declared `| limit name <name>` pipe operation.**
`registerRejectASNPipeFilters` (`register_command.go`) registers `limit` with
`Keys: []string{"name"}` on `show bgp reject-asn` and an empty filter floor on
`show bgp reject-asn known transit-free`. `partitionPipeChain` validates `<key>
<val>` before dispatch and delivers the declared operation in
`ValidatedArgs.PipeOperations()` / `ExecuteCommandInput.Pipe`. One word typed
after `show bgp reject-asn` is the list name: the command's default selector
(`RegisterDefaultSelector`, the same function) makes the dispatcher rewrite
`show bgp reject-asn NO-TRANSIT` into `show bgp reject-asn | limit name
NO-TRANSIT`, and it refuses two or more words with that pipe form as the fix,
before any handler runs. `forwardShowRejectASN` reads no argument and forwards
to the plugin process, where `showRejectASN` extracts the requested list name
from the pipe list.

## The counter

One metric: `ze_filter_path_asn_rejects_total`, a CounterVec labeled
`direction` (import, export), `position` (direct, transit, origin, nth, regex,
unspecified) and `reason` (listed-asn, the one value: a statement naming an
undefined list is refused at config load, so no fail-closed reject is counted).

A dropped route is otherwise invisible: the reject log sits at Info and says
nothing about rate. The counter answers how many and which rule; the log line
answers which peer and which ASN. Peer identity stays out of the labels, because
a peer address there would grow the series count with the session count.

Every label value is a compile-time constant, so the series count is fixed at
two directions times eight slots, whatever an operator configures. Every child
is resolved once in `buildMetrics` and every series exists at 0 from startup, so
the reject path costs one atomic load and an increment, and an alert on a rate
does not wait for a series to appear.

`rejectSlot` is numerically equal to the `position` constants for its first five
values, `slotUnspecified` through `slotNth`. A hit therefore converts to its slot
with no lookup table. The `unspecified` slot is never a real reject: `positionAt`
answers direct, transit or origin for every index, so a series that moves off
zero says `positionAt` returned the value that is not a place.

A pattern match reads `reason="listed-asn"` beside `position="regex"`. Both arms
of a list are the operator's listing, and the position label is what separates
them.

## Constraints

**Direction lives on the config attachment point, never on the filter.** The
engine supplies the direction string at each chain
(`(*Reactor).runIngressPolicyChainMeta` and `runEgressPolicyChainASN4ForPeer`,
`internal/component/bgp/reactor/filter_ordered.go`), so one list attaches to
import and to export independently.

**`FilterUpdateInput.PeerAS` means the SENDER on import and the DESTINATION on
export.** The leading-run exemption has an input to read on import. On export
nothing is direct, so `indirect` covers the whole path, and that asymmetry is a
consequence of the seam rather than a rule written into the list.

`senderOf` is the one place the direction is read
(`internal/component/bgp/plugins/filter_path_asn/filter_path_asn.go`). It hands
the matcher a sender that is either known or not, and the matcher never sees a
direction. The flag is explicit rather than a zero ASN, because AS0 is a value a
peer can put in a path and a zero that behaved like "no sender" would be a guard
nobody named.

**The as-path subject flattens every segment type.** `View.ASPathText`
(`internal/component/bgp/policyview/aspath_text.go`) writes the ASNs of every
segment of the reconstructed AS path into one space-separated list with no
marker. A listed ASN inside an AS_SET is caught by a flat scan, which is what
this filter wants. A single-ASN path is one token, and a route with no AS path
has the empty subject.

**The export filter runs BEFORE the local AS is prepended**
(`internal/component/bgp/reactor/reactor_api_forward.go`), so the subject carries
the path as stored.

**Export rejection suppresses the advertisement, not the withdrawal.**
`(*Reactor).forwardUpdateCore` converts a policy-rejected announcement into a
withdrawal. `test/plugin/path-asn-filter-export-reject.ci` therefore requires the
subject in withdrawn NLRI, rejects it only in announced NLRI, and then requires
a permitted announcement on the same session. The receiver publishes a
run-local completion marker after checking that fence; `pathASNExportDriver02`
waits for this acknowledgment before requesting shutdown. An `updates-sent`
total alone cannot distinguish the initial EOR plus the subject withdrawal from
delivery of the permitted announcement.

**A leaf TYPE is enforced by the parse; a leaf BOUND is enforced only by the
module walk.** The `uint32` on each ASN leaf, the `uint8` range on an `nth`
index, and the unknown-keyword refusal all fire in `config.ParseTreeWithYANG`, so
an operator meets them at load. The
512-character `length` on `regex` is reported by `ValidateTreeAllModules`, and
`bgp` is deliberately outside the `validatedSections` list that
`ValidateCustomSections` walks
(`internal/component/config/validate_sections.go`). That bound is therefore owed
by the plugin's own config parse, which is the table under "What the parse
refuses" above.
