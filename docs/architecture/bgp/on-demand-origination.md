# On-Demand Route Origination

Operators announce BGP routes at the CLI for DDoS mitigation and for
maintenance. The runtime announce path was fire-and-forget: nothing recorded
what had been announced, so nothing could withdraw it by reference.

<!-- source: internal/component/bgp/plugins/cmd/announce/registry.go -- Registry, tagEntry -->
<!-- source: internal/component/bgp/plugins/cmd/announce/announce.go -- announceRegistry, getOrInitRegistry -->

## The decisions

**Announce uses the existing local build, export and socket path.** It does
not install a forwarding route or program the kernel FIB. A destination with no
ordinary deciding provider keeps direct origination, as does an explicit RS/RR
destination. An ordinary provider that registers origin intake instead receives
the exact scoped original and owns retention and candidate election before
output. Its retained receipt can describe a selected loser with `Announced`
zero. That records accepted retention rather than a socket announcement.

The transport and issuer do not by themselves install an in-tree provider.


Every other rail that reaches a peer works the same way.
`(*BGPConsumer).InjectRoute` formats `update text ... nlri add <prefix>` (`mp <family> add` for any other family, and for IPv4 unicast with an IPv6 next hop)
and dispatches it, so a redistributed static or OSPF route re-enters through this
same announce rail. Export policy still applies: `egressGate` runs the
destination peer's export chain at the session write gate for every originated
route. An announce that reached no peer comes back as zero routes added with no
error; `InjectRoute` logs that at Warn under `bgp.redistribute`, naming the
prefix and `ze show bgp peer`, because the route is then not announced.
An absent EBGP export policy rejects originated routes under RFC 8212 Section 3,
including before the forwarding snapshot exists. IBGP retains its accepting
default. A conditional default's named filter runs as a one-member library
chain over the default route's UPDATE, compiled under the destination's policy
final (or, with no export policy configured, the session's RFC 8212 end), so
the filter accepting is not enough toward an EBGP peer with no policy; a
filter that fails under its on-error refuses the default. The filter only
gates: its sets change nothing, and emission still passes through the full
export gate.
<!-- source: internal/component/bgp/reactor/egress_inject_filter.go -- egressGate -->
<!-- source: internal/component/bgp/reactor/peer_initial_sync.go -- defaultOriginateFilterAccepts -->

**Every form names its destination, and every form states
`RequiresSelector`.** `send bgp <selector> unicast <prefix>` reaches the peers
the selector matches, and `send bgp * unicast <prefix>` is how an operator
reaches every peer. A form typed with no selector is refused by the dispatcher.

A bare announce reached every peer until this grammar landed, because
`selector.ParseDefault` reads an empty selector as `All()`. A caller cannot
tell "the operator asked for every peer" from "nothing bound", so the wildcard
is now typed rather than defaulted.

`announce` carried a selector leaf of its own until 2026-08-30. Each form then
became its own command, and the leaf went with the split. The flag stayed. For
that day every form refused every invocation with
`announce <form> requires a selector`. The error named a token the model gave
the operator no way to type.

**The protocol keyword comes before the destination, and the destination comes
before the form.** The forms are one `grouping`, instantiated once under
`send > bgp`. There is no second path to restate.

The selector is declared on the `bgp` container under `send`. `appendAnchored`
then anchors it to that keyword, which is the word the operator types it after.
`anchoredDef` binds it at dispatch. The command carries two mandatory
pattern-less strings, selector and prefix, so `implicitSelectorDef` sees two
candidates and answers nil.

<!-- source: internal/component/bgp/plugins/cmd/announce/announce.go -- the RPCRegistration block -->
<!-- source: internal/core/selector/selector.go -- ParseDefault -->
<!-- source: internal/component/bgp/reactor/egress_inject_filter.go -- egressGate -->
<!-- source: internal/component/bgp/redistribute/consumer.go -- formatAnnounce, InjectRoute -->

**The BLACKHOLE agreement is the one of the command's own network instance.**
RFC 7999 Section 3.1 requires the two networks to agree before the community is
advertised. A command that runs in `red` reads it from the `bgp` block of `red`,
because a peer of another instance can have the same address or name.
<!-- source: internal/component/bgp/plugins/cmd/announce/blackhole_agreement.go -- agreedSelector, bgpConfigOf -->
<!-- test: internal/component/bgp/plugins/cmd/announce/blackhole_agreement_instance_test.go TestBlackholeAgreementIsOfTheCommandInstance -->

**The verb covers every BGP family, not FlowSpec only.** `AnnounceNLRIBatch` is
family-agnostic, so a FlowSpec-only CLI verb would have been an artificial
limit. `blackhole` is sugar for `unicast ... community blackhole`. It is not a
separate mechanism.

**Tracking is a generic `tag <key> <value>` annotation.** `track <name>` and
`label <name>` were rejected. The plugin API already carries `Meta map[string]any`
end to end, so a `tag.` prefix inside `Meta` gives cross-path tracking with no
new RPC field. `config-static` is no longer a `Meta` key: configured origin,
next-hop-self intent, and the per-path selected marker travel as typed scalar
fields of the sent receipt (`ConfigStatic`, `NextHopSelf`, `Selected` on
`wireu.SentOrigin` and `types.RawMessage`), and the full JSON formatter emits
their reserved `route-meta` keys (`config-static`, `next-hop-self`, `selected`)
from those typed fields while skipping same-named entries in `Meta`. None of
those keys begins with `tag.`, so the prefix cannot collide with them.

**The registry owns in-memory tag and lifetime tracking around the announce
call.** The reactor's separate current-origin issuer owns only admitted native
data, provenance and exact receipt authority. It has no tag catalog or candidate
election. The registry remains the shared tracking path for the CLI and plugin
API (`tag.` meta). Its removal callback carries the successful result's captured
Peer and generation, authenticated sender and, for a named producer, exact
Process token. Operator entries need no Process.

The engine preserves accepted lineage across its own reoffers. A new same-key
input starts another lineage.
Expiry or tag removal retires only that accepted original, including parked
data while its provider is unavailable. Remote cleanup failure remains explicit.
Provider restart cannot resurrect expired data or erase a newer replacement.

An entry accepted on a direct rail has no ordinary candidate receipt. If the
destination later adopts ordinary selection, that old entry can still retire
current direct output. Its cleanup cannot withdraw a selected replacement,
including a selected local route. The final writer checks the actual selected
owner when the withdrawal reaches the socket. Queueing it earlier grants no
right over a later selection. This includes an entry held in a down peer's
operation queue and drained after Established publication.

Explicit manual withdrawals keep their existing semantics.
<!-- source: internal/component/bgp/reactor/session_ownership.go -- allow -->


**Every withdraw starts with a keyword, and each keyword is its own command.**
The three forms are `withdraw tag <key> [value <value>]`, `withdraw id <id>`
and `withdraw all`, each typed after `send bgp <selector>`. Bare positional
arguments were rejected for clarity.

The tag key, the tag value and the announced prefix are each read typed bare or
after their own keyword. MCP, REST, gRPC and the web form write every named
parameter after its keyword, so `withdraw tag key maint` withdraws the key
`maint`, and `unicast prefix 192.0.2.0/24` announces that prefix.
<!-- source: internal/component/bgp/plugins/cmd/announce/announce.go -- withdrawTagWords, handleAnnounceUnicastCmd, handleAnnounceBlackholeCmd -->
<!-- test: internal/component/bgp/plugins/cmd/announce/named_parameters_test.go TestWithdrawTagReadsANamedKey -->

They were one command until 2026-08-29, with the three forms behind a keyword
switch on `args[0]`. That put the grammar in a handler and in a description,
where no completion could offer it and no generated usage line could render it.
Splitting it moved the grammar into the model, and the switch was deleted rather
than kept beside the three (`ai/rules/no-layering.md`). The handler functions did
not change: each already took the tail after its keyword.

**The tag value is OPTIONAL.** It was true in the code and false in the prose
that documented it. An absent value withdraws every value of the key.

**One destination prefix scopes every withdraw form, and no form states a scope
of its own (owner directive, 2026-08-31).** `withdraw all` carried a
`selector <pattern>` leaf until then. One form of three took a scope and the
other two took none. `send bgp <selector> withdraw all` replaces it, and the
same prefix narrows `withdraw tag` and `withdraw id`.

The value is compared against the selector each announcement was MADE with,
rather than resolved against the peer table. An entry records the fan-out it went
to, so naming a peer asks for the announcements sent to that fan-out. An operator
who names a peer that received nothing withdraws nothing.

`withdraw tag *` and `withdraw all` walk one set rather than two, and
`withdrawAll` answers both.

A TAG is not what puts an announcement in the registry; needing to be tracked
is. An announcement enters it for a tag or for a lifetime, because the expiry
timer lives on the entry, and one given a lifetime and no tag would otherwise
be announced forever while the command answered exactly as it does for a
lifetime that was armed. Such an entry is reached by the id in the answer, or
by `withdraw all`, and never by a tag: the tag predicates refuse an empty key,
because an empty key compares equal to every untagged entry and one tag
withdrawal would otherwise sweep the whole untagged set.

An `UpdateRoute` call that carries no `tag.` meta stays fire-and-forget.

## Constraints the code does not state

**The dispatcher strips the tokens it matched, so `ze:command` decides what
`args[0]` is.** `matchCommandTokens`
(`internal/component/plugin/dispatch/command.go`) returns the tokens after the
command's own path. A `ze:command` on `announce > unicast` means the handler
never receives the family keyword, which is what each form's handler wants: it
read `args[1:]` behind the switch and now reads `args`.

Both verbs carry a command on every sub-container. Put the command where the
grammar divides, and the model states the division rather than the handler.

`announce` kept its command on the parent until 2026-08-30 and switched on
`args[0]` itself. The cost fell on the model rather than on the code. One node
states one grammar and the three forms take three, so the generated usage line
named a first token no operator types and spelled the rest as `<args>`.

**The vocabulary a command borrows is declared by the plugin that owns it.**
`send bgp <selector> flowspec` takes seventeen match components, and they belong to the
FlowSpec codec: `flowspec.KeywordComponentType`
(`internal/core/bgp/nlri/flowspec/vocabulary.go`) is their single producer,
which the codec's `isComponentKeyword` and `parseComponentText`
(`internal/component/bgp/plugins/nlri/flowspec/plugin_encode_text.go`) read, and
`handleAnnounceFlowspec` never reads them. So the flowspec
plugin declares them itself, through an `augment` onto the announce module's
`flowspec` container, and the announce module never restates another plugin's
words. Two things follow that a reader will otherwise meet as a silent
behaviour. An augmented container states `config false` itself, because
`mergeYANGEntry` (`internal/component/config/yang/command.go`) drops a child
whose own `Config` is not false and goyang never propagates it from a parent.
And `declaredContainerOrder` counts the PARENT's own container statements, so
an augmented container's `ModifierOrder` is 0: augmented groups sort by name and
land ahead of every locally declared one, which is why the components print
before the action and the options.

**The action is an extended community, not an alternation.** RFC 8955 Section 7
says so, and `handleAnnounceFlowspec` already agreed before it was modeled: it
synthesizes `traffic-rate` arguments for `rate-limit` and a rate of zero for
`discard`, then hands both to `route.ParseExtendedCommunities`. Those two are
spellings of one thing rather than two branches of a choice, so the model states
`community <value>` as the general case and keeps them as sugar. Reading them as
a mandatory choice where one branch carries a value is what made this command
look inexpressible, and it is why it kept an authored sentence until 2026-08-30.

The model states the obligation the handler enforces. The three spellings sit in
an `action` container carrying `ze:modifier "one-of"`, so the usage line renders
them as a required alternation, `(community <value>|rate-limit
<bytes-per-second>|discard)`, rather than as three bracketed options that read
as though the command runs with none. The container's name is never typed: the
completer offers its three members in its place and help lists them without it.
`splitFlowspecArgs` still answers `errFlowspecRequiresAction` for a tail that
names no action, and `handleAnnounceFlowspec` answers
`errMissingFlowspecComponents` for a tail with no component, so the line and the
error now say the same thing. Until 2026-09-01 the line bracketed all three and
the operator read the obligation only from the error.

**A word no keyword claims stops the command.** `parseTrailingOpts` reads the
`tag <key> <value>` and `for <duration>` options every form ends with, and each
caller hands it only that region: the slice starts at `tag`, starts at `for`, or
is empty. So a word neither keyword claims is always a mistake, and the handler
answers `errTrailingOptUnclaimed` naming that word. Until 2026-08-31 it ended
the parse and announced what it had read, which is why `send bgp *
flowspec destination-ipv4 1.1.1.1/32 discard rate-limit 500` put a plain
discard on the wire and said nothing about the rate limit the operator asked for.

<!-- source: internal/component/bgp/plugins/cmd/announce/announce.go -- splitFlowspecArgs -->
<!-- source: internal/component/bgp/plugins/cmd/announce/announce.go -- parseTrailingOpts -->
<!-- source: internal/component/command/usage.go -- modifierChildren, usageOneOfToken -->
<!-- source: internal/component/command/completer.go -- TreeCompleter.matchChildrenForBound -->
<!-- test: test/ui/test-announce-forms-are-separate-commands.ci -->
<!-- test: test/plugin/api-announce-flowspec-extra-token.ci -->
<!-- source: internal/component/bgp/plugins/nlri/flowspec/yang/ze-flowspec-cmd.yang -- augment -->
<!-- source: internal/component/config/yang/command.go -- declaredContainerOrder -->
<!-- source: internal/component/config/yang/command.go -- mergeYANGEntry -->

**A leaf whose name equals its container arrives as a SELECTOR, not in args.**
`withdraw > id` declares `leaf id`, so `matchCommandTokens` matches the keyword
against the leaf of the same name and lifts the value out of the argument list.
`handleWithdrawID` reads `ctx.Selector("id")`, which is the route
`request l2tp outgoing-call remote <remote> called <called>` already takes.

**`Registry.List` returns pointers to live entries.** Every caller treats them
as read-only.

**`globalRegistry` is guarded by a mutex, not by a lazy nil check.** Handler
goroutines run concurrently and race on first access without it.


### Original redistributed preference

Accepted redistribution reaches BGP with its original protocol, instance,
table, pre-transform preference metric and explicit distance override. The
BGP-facing consumer retains those facts before formatting its wire request;
MED remains an independently accepted transform. The reactor uses an opaque
record ID on the authenticated accepting connection to recover these facts
and distinguish redistributed input from an explicit local BGP origin.
Source instance and table together name the contribution. Replacing accepted
data fences the old build, while removing one source cannot remove another
source's route with the same prefix. See the process protocol's accepted
redistribution input contract for lookup, lifetime and full-result behavior.
