# CLI Verbs and What They Promise

Two sibling pages decide where a command lives. `command-namespacing.md` decides
which object it roots at and which register each token belongs to.
`root-namespace-grammar.md` decides which gate checks it. Neither says what the
first word PROMISES the operator.

This page says that. For each verb it states four things:

- what the operator gets back,
- what changes when they press Enter,
- where the selector goes,
- what a new command under that verb MUST look like.

It is a target the command tree does not fully meet. Three sections name every
place the two disagree: the read-verb list, the tree defects, and the design
positions.

Read this before you add a verb, a command, or a pipe operator.

## The axis: does the command change the system

One question decides the verb, and every rule below refines it.

**Does the command change the system?**

`show`, `monitor` and `resolve` change nothing. An operator runs one of them on
a production router at three in the morning, and stops to check nothing first.
That is the whole value of a read verb. It survives only while every command
under those three words keeps it.

Every other verb changes something. `set`, `delete`, `clear`, `create`, `update`
and `debug` each name a PARTICULAR change. `request` is the general word for a
change that none of them names. Thomas stated it in these words: "request lead
to a change in the system".

`send` sits on the axis in a third place, and that is why it is a verb of its
own. It changes something OUTSIDE the system. The bytes the operator supplies
leave the router, and what they change is a peer's state. So a send is not a
read, and a send is not a request either. L-8 records the decision.

The axis is declared in code rather than here. `verbRole` gives `show`,
`monitor` and `resolve` the role `RoleRead`, `set` and `delete` the role
`RoleMutation`, and every other canonical verb the role `RoleAction`. A token
the registry does not hold answers `RoleUnspecified`, so an unknown first word
never reads as a role.
<!-- source: internal/component/command/verbs.go -- Verbs, verbRole -->

The per-verb table below refines the second half of the split. It does not
replace the split. A verb that changes nothing and a verb that changes something
are two populations. No detail about the second one moves a command into the
first.

## The three questions a command answers

Every operator line answers three questions, and each one has one home.

| Question | Name | Where it lives |
|----------|------|----------------|
| What is this about? | Subject | The command path: the verb, then the object, then the action |
| Which members of the subject? | Narrowing | A target argument for an action, a pipe operator for a view |
| How much of each member? | Shaping | A pipe operator |

Keep the three apart and the grammar stays learnable. Fold two into one token
and the tree grows a slot that accepts both an operator-supplied name and a
fixed keyword. That ambiguity is what every rule below exists to prevent.

## The verb classes

Thirteen verbs are canonical. `send` is the newest: decided by Thomas on
2026-09-05 and declared by `spec-fixit-send-names-its-destination`.
`command.Verbs` is the one statement of the set, and both the grammar gate and
the plugin registration check derive their verb set from it.
<!-- source: internal/component/command/verbs.go -- Verbs, verbRole -->

| Verb | Role | It promises | Side effect on | Repeat is safe | Commands |
|------|------|-------------|----------------|----------------|----------|
| `show` | Read | One snapshot of state, now | Nothing | Yes | 236 |
| `monitor` | Read | The same read, repeated until the operator stops it | Nothing | Yes | 8 |
| `resolve` | Read | An answer fetched from outside the daemon | Nothing | Yes | 11 |
| `set` | Mutation | One config tree node takes a new value | The running config | Yes | 1 |
| `delete` | Mutation | Something that existed stops existing: a config tree node, a live kernel resource, or a runtime-state key of the daemon's store | The running config, the kernel, or the store | Yes | 6 |
| `clear` | Action | Data that exists takes one fixed value, zero or empty | Counters and caches | Yes | 19 |
| `request` | Action | The system changes, and the change is none of create, delete or update | The session, the wire, or the process | No | 33 |
| `create` | Action | Something that did not exist exists after the command, today a live kernel resource | The kernel | Yes | 5 |
| `update` | Action | Data held for something that exists is rewritten | The config draft, a cached set, a store key, or a stored config | Yes | 21 |
| `debug` | Action | Live protocol state is perturbed on purpose | The wire | No | 4 |
| `send` | Action | Bytes the operator supplies leave the router for a destination the operator names | The wire, and the peer that reads it | No | 9 |
| `cache` | Action | Declared, and no command uses it at root | - | - | 0 |
| `commit` | Action | Declared, and no command uses it at root | - | - | 0 |

The three read rows state the rule. The tree breaks it in 18 places, and "Where
a read verb changes the system" lists every one.

The counts come from `./le cli list`, which reads the live handlers and
schemas and reports 364 commands on this checkout. Run it rather than trusting
this column.
<!-- source: internal/le/cli/list/commandlist.go -- Collect, Answer -->

Three roots outside the thirteen carry commands, and each is exempt for a stated
reason:

- `plugin` and `system` are process-boundary directives rather than operator
  commands,
- `help` is the bridge's own word, spelled the same in ExaBGP and in ze, and it
  is the one line the bridge still passes through unchanged.

`peer` and `announce` were on that list until 2026-09-05, as the roots mirroring
the ExaBGP text line protocol. Both are gone: their nine wire methods answer at
`send bgp <selector> <form>` and the bridge TRANSLATES the ExaBGP spellings into
them, so no script reaches a ze spelling and none of the nine needs an exemption.
E1 has one member.

`grammar.ExemptCategory` keys the exemption on the handler wire method, never on
a command name.
<!-- source: internal/component/command/grammar/checker.go -- bridgeSurface, ExemptCategory -->

## Choosing the verb

Ask one question, in this order, and stop at the first Yes.

| # | Question | Verb |
|---|----------|------|
| 1 | Does it change the system? No, it only reports | `show`, or `monitor` for the same read streamed |
| 2 | Does it read an answer that lives outside Ze? | `resolve` |
| 3 | Does it change a node of the config YANG tree, or make a live kernel resource or a store key stop existing? | `set`, or `delete` |
| 4 | Does it return accumulated runtime state to zero? | `clear` |
| 5 | Does it make something exist that did not exist? | `create` |
| 6 | Does it rewrite data held for something that exists? | `update` |
| 7 | Does it perturb live protocol state to test something? | `debug` |
| 8 | Does it put bytes on a destination? | `send` |
| 9 | It changes the system, and no question above answered it | `request` |

Two consequences follow, and neither is negotiable. How diagnostic a command
feels never decides its verb, so an introspection that changes nothing is `show`
however deep it reads. And an operational `add`, `del` or `remove` MUST NOT be
invented for an object the config YANG tree already holds. A change to a tree
node is `set` or `delete` in engine path form.

Question 1 asks about the system, never about the daemon alone. A command that
sends a packet changes the system, because the packet reaches a peer and the
peer answers. A command that writes Ze's own cache changes the system too.
Neither is a read.

### What earns `debug` a word of its own

Under the axis `debug` changes the system, exactly as `request` does. Three
mechanisms key on the word, and no `request` command carries any of them.

| Mechanism | What it does | Where |
|-----------|--------------|-------|
| Authorization | The read-only profile denies `debug`, entry 40 of the `run` section | `authz.go` `builtinReadOnlyProfile` |
| Runtime enablement | The engine refuses to originate a crafted LSA until an operator enables injection. It is not persisted, so a reboot returns the router to injection off | `debug_enable.go` `debugInjectEnabled` |
| Doctor | A check raises a Warning for as long as injection stays enabled | `doctor_debug.go` `codeOSPFDebugEnabled` |

Both gates fail closed, so a `debug` command refused by either one performs
nothing. The double gate is most of what earns the separate word. The Warning is
the third part. An operator who leaves injection enabled is told on every
`show doctor`.

## The four state-changing verbs

`create`, `delete`, `update` and `request` are one family. The first three each
answer a positive test. `request` is the residual: it is what the family holds
when none of the three tests answers (owner directive, 2026-09-03).

| Verb | The test it answers |
|------|---------------------|
| `create` | Something that did not exist exists after the command |
| `delete` | Something that existed stops existing |
| `update` | Data held for something that exists is rewritten |
| `request` | The system changes, and none of the three tests above answers |

Thomas stated the residual in these words: "request lead to a change in the
system, like create, delete or update but it is when the action is neither of
the three".

Two consequences follow.

**Test the three positive verbs first.** "Choosing the verb" asks `delete` at
question 3, `create` at 5 and `update` at 6. It asks `request` last, at 9. A
command reaches the residual only when all three have failed. A command that
carries `request` therefore states that none of the three describes it. The
residual is only as good as the three tests in front of it.

**A compound of two is neither of them.** An operation that does not cleanly fit
`delete`, `create`, or `update` alone falls through to `request`. Interface
admin state (`up`/`down`), MTU, MAC address, and migration are declarative
through configuration (`delete`, `set`, and `commit`), not imperative `request
interface` commands (`plan/records/ruling-no-request-interface-mutations.md`).

### The boundary case an operator gets wrong

`request peer <sel> teardown` closes a BGP session and leaves the peer in the
running config. The peer exists after the command, and `show bgp peer` still
lists it. Nothing stopped existing, so `delete` does not answer and the command
is the residual. An operator arriving from any of the five reference CLIs
reaches for `delete` or `clear` here, and both are wrong. `delete bgp peer
<sel>` is the command that removes the peer.
<!-- source: internal/component/bgp/plugins/cmd/peer/yang/ze-peer-cmd.yang -- request peer teardown, delete bgp peer -->

The two commands beside it settle the same way, and neither moves under
`request`. `delete bgp peer <sel>` removes the peer from the running config, so
it deletes. `update bgp peer prefix` refetches the max-prefix limits from
PeeringDB and rewrites them, so it updates.

`update bgp config` takes the same verb for the same reason: it brings the
configuration file up to date with the running peer set. It is not a `set`,
because `set` mutates one tree node an operator names in path form, and this
command names none: it takes no selector at all and writes the whole set.
<!-- source: internal/component/bgp/plugins/cmd/peer/yang/ze-peer-cmd.yang -- delete bgp peer, update bgp peer prefix descriptions -->

`update data key <key> content <base64>` writes a runtime-state key of the
daemon's store whether or not the key existed. It takes `update` because the
data a store key holds is rewritten: the key names a slot in a store that
exists, as a config file names one in the draft, and `ze data write`, which it
serves, does the same. A pair of `create data key` and `update data key`, each
refusing the other's case, would make an operator learn which case holds
before writing a value they hold either way.
<!-- source: internal/component/config/storage/yang/ze-data-cmd.yang -- update data key -->

`update data config name <name> content <base64>` takes `update` for the same
reason: the config it names is rewritten as a new version, whether or not a
version existed, and `ze data import`, which it serves, does the same. It is
not a `set`, because it names no tree node: it replaces a whole config, and the
version it commits keeps the previous one as rollback.
<!-- source: internal/component/config/storage/yang/ze-data-cmd.yang -- update data config -->

### Where `clear` sits

`clear` is not a fifth member of the family. It writes one fixed value, zero or
empty, to data that exists. That is the `update` test, with the value named by
the verb rather than typed by the operator. "Choosing the verb" therefore asks
`clear` at question 4 and `update` at 6: the narrower test runs first.

Two facts keep the separate word, and the axis touches neither. All five
reference CLIs carry `clear`, so an operator arrives already holding it. And the
read-only authorization profile denies the word itself, entry 30 of the `run`
section. An operator is therefore refused `clear` by name rather than by path.
<!-- source: internal/component/authz/authz.go -- builtinReadOnlyProfile -->

So the evidence points to keeping `clear` as a root verb, and to policing what
sits under it. The word cannot be derived from the axis, because every command
under `clear` changes the system and so does every `request`. A command that
closes a session returns nothing to zero. Neither does one that removes a named
entry, and neither does one that replays a RIB. Each is `delete` or the
residual, whatever its noun.

The tree fails that test in nine places, and T-21 lists them. The two costs pull
in opposite directions, and the internal one is larger. FRR, Arista, JunOS and
Nokia all reset a BGP session with `clear`, so the rule costs an operator their
first guess on BGP. The nine commands at T-21 make the same guess SUCCEED on
L2TP, OSPF, IS-IS and IPsec.

One word that promises two things across protocols costs more than one word that
disagrees with four vendors. An operator learns the vendor difference once. The
protocol difference is learnable nowhere.

## The send shape

A command that puts bytes on a destination takes one of two forms.

```
send <protocol> <destination> raw <encoding> <data>
send <protocol> <destination> <message> [<field> <value> ...]
```

`send` is a root verb, and the word exists to keep a destination out of a slot
that already holds keywords. The token after `request` is drawn from a closed set
the compiler knows: 17 distinct words over the 33 `request` commands. Nine name a
subsystem (`peer`, `interface`, `cache`, `bgp`, `ospf`, `log`, `l2tp`, `config`,
`as112`). Eight are bare actions (`commit`, `halt`, `quiesce`, `reboot`,
`reload`, `shutdown`, `subscribe`, `unsubscribe`).

A destination is free-form text. So `request <destination> <protocol> ...` puts
an arbitrary string in the slot where `bgp` already names a subsystem, and no
parser can tell the two apart. `send` gives the destination a root of its own,
and the protocol keyword in front of it types the slot. That is the
keyword-before-value rule applied where it is load bearing (`ai/rules/cli.md`).

The protocol comes FIRST because it says how to read the value after it. The
token after `send` is a protocol keyword from a closed set. Completion, the
grammar gate and the authorization profiles each meet a known word rather than a
guess. Each protocol's own package declares its own destination leaf, with its
own type and its own completion.

Four rules follow, and each one decides a command a reader is about to write.

**The token after the destination names WHAT is sent.** It never repeats the act
of sending. Thomas settled it on 2026-09-05, on the example
`send bgp * announce unicast 10.0.0.0/24 next-hop 10.0.0.1`: the word `announce`
"is redundant". `send` is the verb. `announce` was a second verb in the same
command, and to send a route IS to announce it. The BGP set is `unicast`,
`blackhole`, `flowspec`, `raw`, `update`, `cached` and `withdraw`.

`withdraw` stays, and the asymmetry is correct. A withdraw is the opposite act,
not the same act named twice. A withdrawal is also a thing an operator sends.
RFC 4271 carries it in the UPDATE's withdrawn-routes field. It is the word BGP
and ExaBGP both use. So an operator meets one spelling on each side
of the bridge.

**`raw` is not a BGP verb.** It is the escape hatch every protocol has, and it
sits beside that protocol's structured messages. `send bgp <destination> raw hex
<data>` and `send bgp <destination> update <field> <value>` are the same shape
with a different last part.

**The slot holds a DESTINATION, not a selector.** A configured peer name and a
bare address are both destinations, and the resolver decides which one arrived.
The command therefore never rules on whether the token names a configured
object, which is the ambiguity L-2 and T-3 record on the peer selector.

**The protocol is a PARAMETER, not a root.** `peer` stops needing to be a verb
root once the protocol moves into the command, which is what T-4 asks for.

## Read verbs and their guarantee

A read verb promises that the router behaves the same after the command as
before it. That promise is what lets a read-only operator run it, so the
promise is a security boundary and not a convenience.

`IsReadOnlyPath` reads the first word of the path and picks the authorization
section. A read gets the `run` section, and everything else gets the `edit`
section, which the read-only profile denies by default. A command rooted at a
read verb is therefore reachable by every operator holding read-only access.

The verb half of that answer is `command.IsReadOnlyVerb`, which reads the role
out of `Verbs`. Giving a verb a new role there moves the authorization section
every command under it lands in, and no second list has to be edited. The five
noun-first roots that predate the verb-first grammar (`validate`, `help`,
`system`, `plugin`, `rib`) are the rest of the answer, and `legacyReadRoots`
holds them where a test refuses any canonical verb among them. `ze help ai`
publishes each root's mode from the same predicate, so the mode an agent reads
and the section a command lands in cannot disagree.
<!-- source: internal/component/plugin/dispatch/command.go -- IsReadOnlyPath, LegacyReadRoots -->
<!-- source: internal/component/command/verbs.go -- Verbs, verbRole, IsReadOnlyVerb -->
<!-- source: internal/component/aihelp/aihelp.go -- CLISubcommands -->
<!-- source: internal/component/authz/authz.go -- Profile.Authorize, Section, builtinReadOnlyProfile -->

One rule governs the whole `show`, `monitor` and `resolve` subtree, and it has
no exception: **a command under a read verb MUST NOT change state.** A
command that starts a capture, discards a buffer, sends a packet, or writes a
file belongs under an action verb, whatever it prints.

## Action verbs and their selector

An action names its target in the command. When a container declares the
target argument, the operator types it after that container's keyword and
before an action beneath it:

```
<verb> <noun> <selector-kind> <selector-value> <action> [<args>]
```

A peer teardown uses this order and omits the selector kind:

```
request peer <selector> teardown <cease-subcode>
```

A peer selector is an address, a peer name, an AS pattern such as `as65001`, a
glob, a comma-separated list, or `*`.
<!-- source: internal/component/config/yang/coreyang/ze-types.yang -- peer-selector -->

An action that requires a peer identifies its target in two places.

| Declaration | What it does | Where |
|-------------|--------------|-------|
| `leaf selector { mandatory true; }` | Typed validation, completion, and the published grammar | The YANG container the operator types the selector after |
| `RequiresSelector: true` | The dispatcher refuses the command when no selector arrives | The handler's `RPCRegistration` |
<!-- source: internal/component/plugin/dispatch/command.go -- SelectorLeaf, RequiresSelector, Dispatch -->

The flag keeps a handler from treating an omitted peer as a wildcard.
A command can inherit the leaf from its parent, as `request peer teardown`
inherits it from `request peer`. Each action command sets the flag according to
whether it requires a peer. Display commands (`show`, `monitor`) carry no
mandatory selector leaf in the path (`R10`); they narrow after the pipe with
`| limit <key> <val>`.
<!-- source: internal/component/config/yang/command.go -- inheritArgDefs -->

`RequiresSelector` is the guard of the leaf named `selector` and of no other:
it is satisfied only by a value the dispatcher bound to that leaf, or by a peer
the caller supplied out of band. A command that addresses one member of a set
by a typed keyword (`name`, `id`, ...) does not set it. Its mandatory leaf is
its guard: `command.ValidateArgs` binds the lone value typed after the action,
or the keyword and value pair, and refuses a line with neither as
`required argument missing: <leaf>` before the handler runs. The next line
explains the argument's purpose from its declared description or help summary,
and the `fix:` line supplies the whole command with the missing keyword and
value form inserted. A model that declares no purpose is identified as such.
`request plugin restart <name>` and `system command help <name>` are declared
that way.

At startup the dispatcher checks every CLI path of a builtin that sets
`RequiresSelector`, including each alias. If the resolved path has no leaf
named `selector`, Ze refuses to start and identifies the path and its wire
method. The maintainer can remove the peer guard on a typed-member command
or declare or inherit the selector on the affected peer path. The operator
needs a corrected build.
<!-- source: internal/component/plugin/dispatch/command.go -- RegisterWithOptions, Dispatch, adoptablePositional, SelectorLeaf -->
<!-- source: internal/component/command/argbind.go -- ValidateArgs, MissingArgumentError -->

When the guard refuses, the refusal is an operator error. Its problem names
the command (`request peer teardown requires a selector`), its why says what
the selector leaf's model text says the value is (its description, or its
`ze:help` when it has none), and its fix is the line that supplies a
selector. `<selector>` sits where the dispatcher reads it: after the key token
the selector leaf is anchored to, and after the whole path when that token is
the last one or the leaf has no anchor. So `request peer teardown` alone
answers with:

```
request peer teardown requires a selector
This command needs selector: The value is an IP address, a peer name, ...
fix: request peer <selector> teardown
```

and `clear bgp rib out` alone ends with `fix: clear bgp rib out <selector>`.
A fix for a missing peer keeps arguments the model already bound. For example,
`send bgp withdraw id 1` needs a peer, so the suggested line is
`send bgp <selector> withdraw id 1`.
A line whose values carry no keyword says first why none was taken as the
selector, and its fix types the keyword form when the two values have one
reading: the first is the selector, and the second follows the keyword of the
command's one other leaf. A leaf declared `ze:keyword-only` never takes a bare
value, so a bare value meant for it is left over and the dispatcher's leftover
refusal answers first: `clear bgp rib out * ipv4/unicast` is refused as a line
holding the word `ipv4/unicast`, which `clear bgp rib out` does not take, and
its fix types the `family` after its keyword (`clear bgp rib out * family ipv4/unicast`). In a list of faults
the missing selector keeps one line,
`request peer teardown requires a selector: request peer <selector> teardown (* for every peer, ...)`.
<!-- source: internal/component/plugin/dispatch/incomplete.go -- missingSelectorError, writeSelectedPath, selectorAnchorIndex -->
<!-- source: internal/component/plugin/dispatch/arg_faults.go -- selectorMissing, restateArgumentFaults, writeMissingSelectorHead -->
<!-- source: internal/component/command/tail_judgment.go -- leftoverWords, leftoverRefusal -->

### Everything is a selector the operator types

A command that acts on a set never reads a missing selector as "all of them".
The everything form is a word the operator types: `all`, or `*` where the
family already uses a wildcard (`request peer * teardown`). The bare prefix is
refused, and the refusal names the explicit forms. `clear dns cache` alone does
nothing and answers with `clear dns cache all`. A typo, an early Enter or a tab
completion that stops at the prefix therefore cannot empty a cache or reset
every session. The owner's words and the rule are in `ai/rules/cli.md`.

One command is an exception by the owner's decision: `delete agent skill` with
no `agent` acts on every agent harness found, and `agent all` spells the same
thing. It removes only the stub skill and the session-start hook Ze installed
in the caller's own home, and `create agent skill` puts them back. No other
command takes this exception from it.
<!-- source: internal/plugins/skills/agent_skill.go -- selectedAgent -->

The refusal lists only commands that completion and help also show, builtin or
plugin, so a prefix whose only commands below it are hidden stays an unknown
command, as a protocol provider's grouping that holds only the provider's
hidden command does. A command that
is whole still runs when longer commands extend it: `show peer` runs although
`show peer detail` exists. The dead-command gate (`./le cli dispatch check`)
counts a bare prefix in Go code as dead, because the dispatcher refuses it.
<!-- source: internal/component/plugin/dispatch/incomplete.go -- incompleteCommand, IncompleteCommandError -->
<!-- source: internal/le/cli/dispatch/resolver.go -- Surface.Resolves -->

### Bulk BGP resets

`request bgp reset all` requests an Administrative Reset of every established
session. `request bgp reset external <afi> <safi>` selects external peers
configured for that family. `request bgp reset peer-group hard <group> <afi>
<safi>` selects the named group's members for that family. A hard reset closes
the whole selected session. The family selects peers.

Use `request bgp reset peer-group soft in`, `soft out`, or `soft both` with
the same group, AFI and SAFI. Inbound refresh requests re-advertisement from a
peer that negotiated Route Refresh. Outbound refresh delegates the captured
session and family to the RIB replay worker. A configured peer with no
established session or without the family negotiated has a skipped result.
Each action reports its own result. A queued action has been accepted for
later processing. An outbound refresh is `postponed`, with its reason, when Ze
has not sent its End-of-RIB for the family on that session: nothing is sent yet,
and the RIB sends the whole refresh after the End-of-RIB. It is `postponed` too
when the RIB has not recorded all the routes that Ze sent at the start of the
session, or when it cannot send a route of the family yet
([reasons](../api/commands.md)). A refresh request leaves route convergence to the
session.
Reconnects create new sessions that an earlier reset cannot target.
<!-- source: internal/component/bgp/plugins/cmd/peer/reset.go -- resetCommand.handle, resetOnePeer -->
<!-- source: internal/component/bgp/plugins/rib/rib_bound_replay.go -- RIBManager.replayBound -->

**Every argument a handler reads MUST be declared in the schema.** An undeclared
argument reaches the handler and reaches nothing else. Completion cannot offer
it, help cannot print it, and typed validation cannot refuse a bad value.

## Narrowing and shaping: the pipe layer

Ze reads a command's answer the way Unix, nushell and PowerShell read a
pipeline. One difference decides everything else: the pipe carries RECORDS
rather than text. `| json`, `| yaml` and `| table` are three renderings of one
payload, so a handler that answers with finished text has chosen the reader's
format for them.
<!-- source: internal/component/plugin/types.go -- ResponseData, Records -->
<!-- source: internal/component/command/pipe_catalog.go -- pipeCatalog, PipeClass -->

**A pipe works on an answer.** It may narrow the answer, extend it, transform
it, or deliver it somewhere, such as saving it to a file. An action identifies
its target in the command before it runs. Its answer can still be piped:
`request plugin restart name example | json` renders the restart result as
JSON.

Three operator classes exist, and the class decides which commands owe the
operator.

| Class | Acts on | Owed by |
|-------|---------|---------|
| `ClassGlobal` | The answer, whatever it holds: the formats, paging, saving | Every command that produces output |
| `ClassData` | Rows and fields | Every command whose answer shape carries rows |
| `ClassStream` | A sequence of answers | The `monitor` commands alone |

A command that cannot support an operator MUST refuse it BY NAME. Silence tells
the operator their intent was honored.

A command can also own operations of its own. An owned operation runs in the
handler rather than over the answer: `show rib bgp | limit peer 10.0.0.1`
reaches the `bgp` provider on `show rib` with the declared operation
`limit peer 10.0.0.1`, and the line is never rewritten. A command takes an owned
operation only while no generic one precedes it, and declares a generic's name
only where the catalog lets it override that operator: every data operator, and
never a format, paging, `save` or `log`, which are the answer's data format or
its display. An override keeps the generic's argument contract and answer shape;
an operation that means something else takes a name of its own. The daemon does
the selecting, and only the matching rows cross the wire. What a command takes
after the pipe, generic, override, own operation or alias, is one derivation
(`PipeOperationsForCommand`): `show command help`, `ze help command '|' json` and
Tab completion after `|` all read it, and a word it holds is refused when typed
as an argument.
<!-- source: internal/component/command/pipe_partition.go -- partitionPipeChain, CheckOverrideAnswer -->
<!-- source: internal/component/command/pipe_filter.go -- PipeFilter, RegisterPipeFilters -->
<!-- source: internal/component/command/pipe_operations.go -- PipeOperationsForCommand -->

**Display narrowing uses the uniform keyed operator `| limit <key> <val>`, and
full detail uses server-side `| extensive` where a subject declares it.** Bare
display commands (`show bgp peer`, `show interface`, `show l2tp session`) stop at
the subject and enumerate all items, with no item selector before the pipe
(`R10`).
Each narrowing command declares `limit` with its registered YANG key names
(`PipeFilter.Keys`, offered on Tab after `| limit `), so single-item and
keyed selection takes one shape everywhere: `show bgp peer | limit name edge1`,
`show rib bgp | limit peer 10.0.0.1`, `show interface | limit name eth0`,
`show interface | limit type bridge`, `show l2tp session | limit id 42`. Where
a subject offers a richer detail view, the command declares `| extensive`
(`ArgNone`) so the daemon gathers full fields only when asked
(`show interface | limit name eth0 | extensive`) rather than using a `detail`
subcommand. `show bgp peer` declares no `| extensive`: its rows always carry
the detail fields, and its views are `| history` and `| session-facts`. RIB attribute filters (`family`,
`prefix`, `exact`, `covering`, `path`, `regexp`, `community`, `community-list`,
`as-path-list`, `protocol`) also live under `| limit <key> <value>` on
`show rib bgp`.

**`show rib` and its `bgp` provider own the unified RIB pipe set.** `show rib`
declares the shared keys (`family`, `prefix`, `exact`, `covering`, `longest-match`,
`longer`, `next-hop`, `table`, `table-id`, `protocol`) and shared views (`best`, `hidden`,
`ecmp`, `totals`, `histogram`), while BGP's provider adds BGP's scope words
(`received`, `advertised`, `sent-received`, `candidates`), views (`reason`,
`adj-rib-in`, `pre-policy`, `status`, `summary`, `graph`), and extra `| limit`
keys (`peer`, `asn`, `path`, `regexp`, `community`, `community-list`,
`as-path-list`, `origin`, `rpki`, `stale`). BMP's provider (`show rib bmp`)
holds received routes only, so `show rib bmp | advertised` is refused.
`show rib bgp | best` refuses scopes and `| limit covering`/`longest-match`/
`exact`, and accepts `| reason`. `RegisterChildBoundary` isolates `show rib rpf`
and `show rib nexthop` so they never inherit route pipe filters.
<!-- source: internal/component/sysrib/show_rib_pipes.go -- showRIBPipeDecls -->
<!-- source: internal/component/bgp/plugins/cmd/rib/show_rib_provider.go -- ribProvider, ribProviderKeys, ribProviderViews -->

## Idempotency: what the model records

The model records idempotency for a PIPE OPERATOR and for nothing else.
`PipeRepeat` answers one question: what does a second occurrence of this
operator in one chain mean? It has three values. `RepeatCompose` narrows
further, `RepeatIdempotent` changes nothing, and `RepeatRefuse` is an error
because no answer to "which one wins" is honest.
<!-- source: internal/component/command/pipe_catalog.go -- PipeRepeat -->

**No command carries an idempotency field.** `RPCRegistration` holds four
fields, and none of them is it. The column in the class table above is therefore
a property of the verb's CONTRACT, stated here. No gate can read it or check
it.
<!-- source: internal/component/plugin/dispatch/handler.go -- RPCRegistration -->

One narrow obligation exists, and it is enforced at runtime rather than
declared. A creation handler reachable from a `ze:ensure-exists` path MUST be
idempotent. It proves it by answering `Data["created"]`, `true` when it created
the resource and `false` when the resource already existed. `wasCreated` refuses
a handler that answers neither, because reading a missing key as "not created"
would delete a resource the operator owns.
<!-- source: internal/component/plugin/dispatch/ensure.go -- EnsureStep, wasCreated -->

`create interface dummy name d0` therefore succeeds twice. The second run
reports `created: false` and changes nothing, and only a type conflict is an
error.
<!-- source: internal/component/iface/cmd/manage.go -- handleCreateTyped -->

## Adding a command

Answer these in order. Each one has a single correct answer from this page.

1. Pick the verb from "Choosing the verb". Stop at the first Yes.
2. Root the command at the object, which is the component or plugin that owns
   it (`command-namespacing.md`).
3. Decide whether the command is a view or an action. A view (`show`, `monitor`)
   stops at the subject with no item selector in the path (`R10`), enumerates
   all items bare in lightweight form, and declares `| limit <key> <val>` (with
   registered `PipeFilter.Keys`) and optional `| extensive` via
   `command.RegisterPipeFilters`. An action names its target in the command
   itself, where the model declares that argument.
4. For an action that requires a peer, register the handler with
   `RequiresSelector: true`. Declare the mandatory `selector` leaf where the
   operator types the peer, so every path and alias declares or inherits it.
   For an action on a member identified by `name`, `id` or another typed
   keyword, make that leaf mandatory and leave the peer guard off. Never declare
   `limit` or `extensive` on an action command.
5. Declare every argument the handler reads as a YANG leaf.
6. Answer with structured data satisfying `ResponseData`, never with formatted
   text, and refuse by name every operator the shape cannot support.
7. Prefer bare `show <noun>` to enumerate all members of a subject in
   lightweight form (never a `list` or `detail` subcommand beside an item
   selector). Only where sibling verbs genuinely require an explicit enumeration
   subcommand (`show env list`, `show data list`, `show fleet divergence list`),
   spell that action `list`, and place it where no operator-supplied value can
   occupy the same slot (`R11`).
8. Run `./le cli grammar`. Seven feeders (R1-R11) check the result.

## Least surprise: what an operator already knows

Ze's operators arrive from Cisco IOS, JunOS, Nokia SR OS, Arista EOS, FRR and
BIRD. A verb that matches what they know costs them nothing. A verb that does
not costs them a lookup on every use, so the divergence has to buy something.

| Ze verb | What they expect | Ze matches | Verdict |
|---------|------------------|------------|---------|
| `show` | Universal. FRR roots 56 distinct objects under `show`, and BIRD declares 25 `SHOW` commands, among them `SHOW ROUTE`, `SHOW PROTOCOLS` and `SHOW STATUS` | Yes | Matched |
| `monitor` | VyOS and JunOS both stream with it: `monitor traffic interface <i>`, `monitor interface <i>` | Yes | Matched |
| `request` | JunOS shape: `request system reboot`, `request system halt`, `request system software add` | Yes | Earned. It names one class, where Nokia uses `admin` and Arista uses `reload` and `install` |
| `send` | Cisco IOS spells `send <line> <message>`, which writes a message to a terminal line. No reference CLI puts protocol bytes on a destination with it | Partly | Earned. `inject` implies forcing bytes into an EXISTING session, which is wrong for an arbitrary destination, and Ze's own raw path uses that word today. `transmit` and `emit` have no operator precedent, and `to` is a preposition in a verb slot. The Cisco collision is a different domain. Ze holds no Cisco checkout, so this row cites the published EXEC command rather than source |
| `clear` | Every one of the five resets a BGP session with it: FRR and Arista `clear ip bgp <n>`, JunOS `clear bgp neighbor <n>`, Nokia `clear router bgp neighbor <n>`, VyOS `reset ip bgp <n>` | Partly | Earned as a rule, and broken in the tree. The rule keeps `clear` for a value returned to zero, because `delete` acts on config, `clear` on counters, and `remove` on a route. A session reset is not a counter, so the rule spells it `request peer <sel> teardown`. Nine commands break the rule, and T-21 lists them |
| `set` and `delete` | Config mode in FRR and Cisco, `set` and `delete` in VyOS and JunOS | Yes | Matched |
| `create` | Neither FRR nor BIRD has it. VyOS and JunOS create through config | No | Earned. It names a LIVE kernel resource, which config-mode verbs cannot express |
| `debug` | FRR declares `debug` commands, BIRD declares `CF_CLI(DEBUG, ...)` | Partly | Earned. Both use `debug` for log verbosity, Ze uses it for a deliberate perturbation, and Ze's is the narrower promise |
| `resolve` | Nobody. VyOS spells it `force dns update`, JunOS `request dns resolve` | No | See divergence L-1 |
| `update` | Nobody uses it as a root verb | No | Merely different, and unresolved. `update irr as-set` refetches an external set, which JunOS would spell `request` |
<!-- source: /Users/thomas/Code/github.com/FRRouting/frr -- bgpd/bgp_vty.c clear command strings, `show` command strings -->
<!-- source: /Users/thomas/Code/gitlab.nic.cz/labs/bird -- nest/config.Y CF_CLI declarations -->
<!-- source: docs/guide/command-catalogue.md -- the VyOS, JunOS, Nokia and Arista columns -->

The selector's POSITION matches FRR and diverges from BIRD. FRR takes the peer
selector before the action modifier, `clear [ip] bgp <*|A.B.C.D|WORD|ASNUM|
external|peer-group PGNAME> [soft [in|out]]`, which is Ze's order. BIRD takes it
after the verb, `reload in <pattern>`. Ze follows FRR, and FRR's selector
vocabulary is close to Ze's own.
<!-- source: /Users/thomas/Code/github.com/FRRouting/frr -- bgpd/bgp_vty.c, the clear_ip_bgp command string -->

## Where a read verb changes the system

Each row is a defect, and this is the list a reader acts on first. Every command
here is reachable by an operator holding read-only access, because
`IsReadOnlyPath` returns true for its first word. The Owes column names the verb
the axis forces, never a new word. T-33 holds views whose side effect belongs in
no verb, so its column names the code change instead.

The 14 rows below hold the 21 commands under `show`, `monitor` and `resolve`
that change the system (`show capture raw` is one command). Every other command
there keeps the promise, and `./le cli list` prints them all.

| # | Command | What it changes | Owes | Evidence |
|---|---------|-----------------|------|----------|
| T-1 | `show vpp trace clear` | It discards the dataplane trace buffer. The buffer is gone after the command returns | `request` | `cmd_show.go` `handleVPPTraceClear` calls `vppcomp.TraceClear` |
| T-2 | `show vpp trace start` | It starts packet tracing in the dataplane, which costs per-packet work. Tracing stays on after the command returns | `request` | `cmd_show.go` `handleVPPTraceStart` calls `vppcomp.TraceStart` |
| T-22 | `show capture raw start`, `show capture raw stop` | They enable and disable raw frame capture on the BGP reactor, the BFD plugin and L2TP. The setting outlives the command | `request` | `capture_raw.go` `captureRawStart` calls `EnableRawCapture`, and `captureRawStop` calls `DisableRawCapture` |
| T-23 | `show capture interface` | It opens an AF_PACKET socket on the named interface and attaches a compiled BPF filter. It also holds an exclusivity flag, so a second capture on that interface is refused | `request` | `capture_interface_linux.go` `handleCaptureInterface` calls `packet.Listen`, `conn.SetBPF`, and `activeCaptures.LoadOrStore` |
| T-24 | `show dns lookup` | It sends a DNS query and writes the answer into Ze's own cache. `clear dns cache` exists to undo it | `request` | `resolver.go` `Resolver.ResolveWithTTL` calls `r.query` then `r.cache.put` |
| T-25 | `show ping` | It sends ICMP echo requests from the router | `request` | `ping.go` `handleShowPing` calls `doPing` |
| T-26 | `show traceroute` | It sends probes with a rising TTL and reads the ICMP errors they provoke | `request` | `traceroute.go` `handleTraceroute` calls `doTraceroute` |
| T-27 | `show probe-round` | It sends one parallel round of probes | `request` | `probe_round.go` `handleProbeRound` calls `doProbeRound` |
| T-28 | `show tcp-check` | It opens a TCP connection to a remote host, which creates state on that host | `request` | `tcp_check.go` `HandleTCPCheck` calls `dialer.DialContext` |
| T-29 | `show system profile cpu` | It starts the runtime CPU profiler for up to 60 seconds and takes a process-wide lock, so a second profile is refused while it runs | `request` | `profile.go` `profileCPU` calls `pprof.StartCPUProfile` under `cpuProfileMu` |
| T-30 | `monitor ping`, `monitor traceroute` | They send ICMP echo requests and probes until the operator stops them | `request` | `stream.go` `NewPingSession` starts `streamPing`, which opens an ICMP socket and sends |
| T-31 | `resolve dns a`, `resolve dns aaaa`, `resolve dns ptr`, `resolve dns txt` | Each one sends a DNS query and writes the answer into Ze's own cache. A read-only operator therefore fills that cache | `request` | `resolve.go` `handleDNSA` calls `Resolver.ResolveA`, which calls `r.cache.put` |
| T-32 | `resolve ping`, `resolve traceroute` | They emit packets. L-1 already records them as undefended, and the axis settles the read half of that question | `request` | The same producers as T-25 and T-26 |
| T-33 | `show interface`, `show interface scan`, `show mtu` | On a daemon with no interface backend loaded, they load the default one, and it stays loaded. A route whose next hop names an interface can then resolve. `show mtu` also sends path MTU probes, as `show ping` sends echo requests (T-25) | No other verb for the load: read through a backend of their own (`iface.OpenBackend`) and close it. `request` for the probes of `show mtu` | `show_interface.go` `ensureShowBackend`, and `run.go` `routeInterfaceOf` and `listTunnelSnapshot`, call `iface.EnsureBackend`. `run.go` `openLiveProber` opens the socket the probes leave by |

Three commands look like changers and are not. `show bgp irr check` reads the
stored IRR state and refetching is `update irr asn`. `show system update`
reads a stored status and the fetch is `update system firmware check`. `show
policy test` runs the peer's filter chain (selected via `| limit peer <sel>`)
over an operator-supplied UPDATE and installs nothing.
<!-- source: internal/component/bgp/plugins/filter_irr/rows.go -- showIRRCheck, showIRRCheckInInstance -->
<!-- source: internal/plugins/update-cmd/cmd/show.go -- handleShowSystemUpdate -->
<!-- source: internal/component/bgp/reactor/policy_dryrun.go -- PolicyDryRun -->

## Where the tree diverges from this page

Each row is a defect. The page states the rule and the tree does not meet it.
The read-verb rows are in the section above.

| # | Command or symbol | The rule it breaks | Evidence |
|---|-------------------|--------------------|----------|
| T-3 | `show bgp peer list` (closed) | Resolved: `show bgp peer` now answers the peer rows with no `leaf selector`, no `list`/`detail` subcommands, and zero `ze:inherit "none"` nodes in the merged YANG tree. Use `\| limit name <name>` to select a configured peer and `\| limit ip <address>` to select by remote address. Every row carries full detail with no `\| extensive`, and `R10`/`R11` enforce the rule across all display commands | `internal/component/bgp/plugins/cmd/peer/yang/ze-peer-cmd.yang`, `internal/component/command/grammar/checker.go` (`R10`), `internal/component/command/grammar/positions.go` (`R11`) |
| T-4 | `peer raw`, `peer update`, `peer announce`, `peer withdraw` | One object has one action root. These four sit at the top-level `peer` root while every other peer action sits under `request peer` | `internal/component/bgp/plugins/cmd/raw/yang/ze-raw-cmd.yang`. Fix: the same spec moves all four to `request peer <sel> <verb>` |
| T-5 | `peer raw` arguments | Every argument a handler reads MUST be declared. The schema declares `selector` alone, and the handler reads a message type, an encoding and the data | `internal/component/bgp/plugins/cmd/raw/raw.go` `handleRaw` |
| T-6 | `request peer <sel> clear soft` | One concept carries one name. It sends ROUTE-REFRESH for every negotiated family. `request peer <sel> refresh <family>` sends it for one. The word `clear` is also a root verb, used here as a leaf word | `internal/component/bgp/plugins/route_refresh/handler/clear_soft.go` `handleBgpPeerClearSoft`, beside `refresh.go` `handleRefresh` |
| T-10 | `cache` and `commit` | A verb is declared because commands use it. Both are canonical root verbs that no command uses, and both live under `request` instead | `verbs.go` `Verbs`, against `./le cli list` |
| T-11 | `request quiesce` | Ze writes the plain verb rather than the specialist one, and `docs/contributing/writing-style.md` names this exact pair | `./le cli list`, `ze-plugin:system-quiesce` |
| T-12 | `ai/patterns/cli-command.md` | A page MUST match the tree. Its Full Command Inventory publishes `cache list`, `commit start <name>`, `command list`, `log set` and `subscribe <type>`, which are the pre-verb-first spellings | The live paths are `request cache retain`, `request commit`, `system command list`, `request log level` and `request subscribe` |
| T-13 | `set system file-descriptors` | `set` is `RoleMutation`, which `verbs.go` defines as mutating the config YANG tree in engine path form. The one shipped `set` command calls `setrlimit` on the process and touches no config node | `internal/plugins/host-cmd/cmd/set_fd_linux.go` `handleSetSystemFD`, against `verbs.go` `RoleMutation` |
| T-14 | `docs/guide/command-catalogue.md` | The same rule. Its Naming convention section states "domain-first, verb-second" and reserves a `generate` root verb, and it prints `bgp monitor` | `verbs.go` `Verbs` holds no `generate`, and the live path is `monitor bgp` |
| T-15 | `request subscribe`, `request config archive`, `request l2tp outgoing-call`, `request bgp rib inject` | `create` answers before the residual is reached. Each one brings something into existence | `subscribe.go` `handleSubscribe` calls `Subscriptions().Add`. `archive.go` `handleArchiveTrigger` writes a named archive entry. `outgoing_call.go` `handleOutgoingCall` calls `PlaceOutgoingCall`. `rib_commands.go` injects into the Adj-RIB-In |
| T-16 | `request unsubscribe`, `request cache expire`, `request bgp rib withdraw peer` | `delete` answers first. Each one removes something that existed | `subscribe.go` `handleUnsubscribe` calls `Subscriptions().Remove`. `ze-cli-cache-cmd.yang` `expire` removes a cached message at once. `rib_commands.go` withdraw removes the route. `withdraw` is also RFC 4271's word for the operation, which is the one defense on this row |
| T-17 | `request log level`, `request cache retain` | `update` answers first. Each one rewrites a value held for something that exists (`request interface <n> mtu` and `mac` were removed on 2026-12-06 per `plan/records/ruling-no-request-interface-mutations.md`: MTU and MAC are changed by editing configuration and committing) | `handlers.go` `setLevel` calls `slogutil.SetLevel`. `ze-cli-cache-cmd.yang` `retain` sets the no-evict flag. `request cache release` undoes that flag for an API caller and acknowledges a message for a cache consumer, so one command carries both verbs |
| T-18 | `request as112 healthcheck` | The family's premise is a change to the system, and this command changes nothing. It sends one DNS SOA query and answers `healthy`, so question 1 answers it: `show` | `health.go` `handleAS112Health`. It emits a packet, so L-1 governs the same choice for it |
| T-19 | `request peer <sel> flush`, `request quiesce` | Neither changes the system nor reports state. Each blocks until queued work drains, and "Choosing the verb" has no question that answers a barrier | `ze-peer-cmd.yang` `flush` waits until every queued update for a peer is sent. `ze-system-cmd.yang` `quiesce` blocks until every subsystem has drained its pending async work |
| T-20 | `update system firmware restart` | It fetches nothing and rewrites no data. It restarts the daemon into the staged binary, which is the residual: `request` | `selfupdate.go` `manualRestart` |
| T-21 | `clear l2tp session all\|id\|user\|address`, `clear l2tp tunnel all\|id`, `clear ospf neighbor all`, `clear ospf process all`, `clear isis adjacency all`, `clear vpn ipsec sa all`, `clear bgp rib out *\|<selector>` | `clear` returns data to zero, and L-4 states that Ze never resets a session with it. The first eight close live sessions instead, and `clear bgp rib out` replays the Adj-RIB-Out, which returns nothing to zero | `ze-ospf-cmd.yang` `neighbor` and `process`, `ze-isis-cmd.yang` `adjacency`. `l2tp.go` `handleSessionTeardown`. `ipsec.go` `handleClearIPsecSAAll` calls `engine.TerminateAllSAs`. `ze-rib-cmd.yang` `out` declares a mandatory `selector` leaf, `*` for every peer, and re-advertises every route to the peers it matches |

## Where this page diverges from what an operator expects

Each row is a design position rather than a defect. It has to be defended or
changed, and it is not a bug list.

| # | Position | The surprise | Defense |
|---|----------|--------------|---------|
| L-1 | `resolve ping` and `resolve traceroute` | Every reference CLI has `ping` bare or under a diagnostics verb. No CLI uses `resolve` as a root verb, and `docs/guide/command-catalogue.md` states that Ze keeps universal diagnostics bare | Undefended, and half of it is now settled. Both commands emit packets, so the axis rules them out of a read verb and T-32 records that. What stays open is the ROOT they take: a bare diagnostic root matches every reference CLI, and `request` is what the residual test gives them |
| L-2 | The action peer selector carries no kind keyword | Every other Ze action noun types its selector: `clear interface name <n> counters`, `request plugin restart name <n>` | Earned. The bare form is the ExaBGP order an operator already types, and it is the order FRR publishes. The action commands `request peer <sel> teardown`, `delete bgp peer <sel>` and `send bgp <sel> ...` require a peer. On the display command, `show bgp peer Ze2` means `show bgp peer \| limit name Ze2`. The address in `show bgp peer 127.0.0.2` selects `\| limit ip 127.0.0.2`. <!-- source: internal/component/bgp/plugins/cmd/peer/peer.go -- registerBgpPeerPipes --> |
| L-3 | `delete` carries three roles | It removes a config tree node, a live kernel resource, AND a runtime-state key of the daemon's store (`delete data key`), so one word means three things | Earned, and stated in `verbs.go`. `create` has no config sense, so pairing it with a second deletion verb would add a word to carry no new meaning. The store key passes the same test: it existed and stops existing, so it takes `delete` before the residual `request` |
| L-4 | `clear` never resets a session | All five reference CLIs reset a BGP session with `clear` or `reset` | Earned AS A RULE and NOT TRUE TODAY, and the two must not be read together. The rule keeps one meaning for `clear`. The cost is that an operator's first guess fails, and the error message has to carry them to `request peer <sel> teardown`. The tree breaks it in nine places, listed at T-21. So the first guess currently SUCCEEDS everywhere except BGP. That is worse than either answer alone, because the word means one thing in one protocol and another everywhere else. Until T-21 is closed this row states a target, not behavior |
| L-5 | Rendering has no flag | Operators arriving from any of the five reach for a flag or a per-command keyword | Earned. Rendering belongs to the pipe layer on every command, so one operator set serves 363 commands and only the operator composes (`command-namespacing.md`) |
| L-6 | The narrowing operator is `\| limit <key> <val>` (settled 2026-11-24) | Replaces field-named `\| peer <sel>` on `show rib bgp` and path selectors across all Class S and Class K display commands with one uniform keyed operator `\| limit <key> <val>` naming the registered YANG key (`PipeFilter.Keys`, autocompleted on Tab after `\| limit `) | Settled by Thomas on 2026-11-24 (Q2, Q3, Q4) and 2026-12-06 (Q11): display commands stop at the subject, enumerate bare, narrow via `\| limit <key> <val>`, and request full detail via `\| extensive`; fleet-alarm page sizing uses `\| first <N>` so `limit` has one uniform meaning across every command |
| L-7 | `request interface <name> up` and `down` (settled 2026-12-06) | The admin flag was ambiguous between `update` and `request` | Settled by Thomas on 2026-12-06 (`plan/records/ruling-no-request-interface-mutations.md`): interface admin state (`up`/`down`), MTU, MAC, and migration MUST be changed by editing configuration and committing, never via `request interface` commands. All five `request interface` commands are removed |
| L-8 | `send` is a root verb | It is a thirteenth canonical verb, where every other change class sits under one of twelve | Settled by Thomas on 2026-09-05, in two words: "send bgp". The axis decides it. `request` changes the system, and `send` puts a message outside it, so a send is not a request. The price is one entry in `command.Verbs` and one row in its golden test. Authorization costs nothing. `IsReadOnlyPath` allowlists the read verbs and answers false for every verb it does not name, so a new root verb counts as writing by default. A profile then denies it through its `Edit` section default. That default is the ZERO value, because `Deny` is `Action = iota`. So a profile that declares a `run` block and no `edit` block refuses `send`, with no entry naming it. `builtinReadOnlyProfile` is not the mechanism, because it has no non-test caller: the one shipped path that builds a profile reads operator config YANG. `ping` and `traceroute` are root verbs in every reference CLI, and `send` sits beside them |

## Facts

| Fact | Source | Status | Date |
|------|--------|--------|------|
| Both builtin loaders pass the wire method, the registration’s RequiresSelector flag and each selected CLI path’s own ArgDefs to Dispatcher.RegisterWithOptions. NewServer builds those maps from one resolved model, calls the all-alias loader and returns a nil server on its first error, before registering socket RPCs. The daemon and standalone web startup both return status 1 when NewServer refuses. | internal/component/plugin/dispatch/command.go LoadBuiltins and loadBuiltinsWithAliases, internal/component/plugin/server/server.go NewServer, cmd/ze/hub/main.go runYANGConfig, cmd/ze/hub/service_web.go runWebOnly | verified: read both loops, model construction and the two callers’ refusal branches | 2026-11-30 |
| BuildCommandTree merges the linked command modules before it inherits container arguments. PathToArgDefs reads the resulting leaves by CLI path. In the 2026-11-30 source census the 28 flagged BGP registrations in eight Go files had 28 expanded CLI paths. Five declared selector directly. Of the 23 others, eleven inherited it from request peer, nine from send bgp, two from show bgp peer and one from update bgp peer. | internal/component/config/yang/command.go BuildCommandTree and PathToArgDefs, internal/component/plugin/all/all_ze_bgp.go, internal/component/bgp/plugins/cmd, internal/component/bgp/plugins/route_refresh | verified: matched production RPC literals to ze:command declarations, expanded the announce and withdraw groupings and followed merged container paths to their leaf; source census, not a runtime observation | 2026-11-30 |
| Dispatch uses the leaf named selector or an out-of-band peer for its peer guard. ValidateArgs independently checks the model’s arguments, and a separate argument fault can take precedence over a missing-selector message. The restart registration carries no peer guard: its mandatory name accepts both a lone name and the name keyword with a value. Commit ce86ac4a64 removed the peer guard after it had refused the doctor’s named restart. | internal/component/plugin/dispatch/command.go Dispatch and adoptablePositional, internal/component/plugin/server/dispatch.go, internal/component/plugin/dispatch/incomplete.go selectorDef, internal/component/command/argbind.go ValidateArgs, internal/component/plugin/server/register_plugin_restart.go, internal/component/plugin/server/plugin_restart_dispatch_test.go, ce86ac4a64 | verified: read dispatch and the restart model, regression and historical repair | 2026-11-30 |
| At the 2026-11-30 census the benchmark wrapper used by five benchmarks passed nil argument definitions to LoadBuiltins. TestLoadersCarryTheDeclaredAuditAction did so on its single-path route as well. Both setups already resolved the linked schema, and the server’s external tests link the plugin composition root. | internal/component/plugin/server/benchmark_test.go, internal/component/plugin/server/benchmark_support_test.go internalBuildTestWireToPath, internal/component/plugin/dispatch/command.go registerDefaultHandlers, internal/component/plugin/server/command_audit_test.go, internal/component/plugin/server/all_import_test.go | verified: read both nil-argument call sites, counted their callers and checked the test import | 2026-11-30 |
| Before this repair runYANGConfig prints the NewServer error with the prefix `error: create plugin server:`, then logStartupFailure mirrors its stage and the full error to the configured slog backend without a doctor code. With the default CLI stderr backend this can print the error twice. On gokrazy the supervisor captures stderr and the kmsg mirror reaches the serial console. Standalone runWebOnly instead wraps the failure with a web-specific problem and impact and ends its human diagnostic with `fix: ze show doctor`. An opererr wrapper includes the full cause before its own fix. | c13c4af99b, cmd/ze/hub/main.go runYANGConfig and logStartupFailure, cmd/ze/hub/service_web.go runWebOnly, internal/core/opererr/opererr.go Error.Error and Wrap, internal/core/slogutil/slogutil.go, cmd/ze/hub/startup_gate_test.go TestTheRefusalReachesTheLogAndNotOnlyStderr | verified: read both startup owners, the logger/writer selection, the kmsg rationale and the existing mirror test | 2026-11-30 |
| The existing doctor-internal-defect code explicitly covers a registration failing when the binary starts and documents raising an error event on the report bus. The separate doctor-build-registration-unheld code covers compiled YANG ze:validate and ze:reference bindings missing from this build, with a persisted last-stop record. | internal/core/diagnostic/codes_plugin_infra.go pluginInfraCodes, internal/component/plugin/server/build_registration_report.go ReportUnheldRegistration and RecordUnheldRegistrationStop | verified: checked the two registered code descriptions and the missing-validator producer | 2026-11-30 |

## See also

- `command-namespacing.md` for where a command roots and which register a token
  belongs to.
- `root-namespace-grammar.md` for the seven feeders and what each checks.
- `ai/rules/cli.md` for the blocking directives this page explains.
- `docs/guide/command-catalogue.md` for the cross-vendor command mapping.
