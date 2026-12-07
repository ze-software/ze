# Spec: declared commands take values their command nodes do not declare

| Field | Value |
|-------|-------|
| Status | design |
| Priority | P1 |
| Subsystem | config-cli |
| Release reason | Fourteen shipped commands read an argument their command node does not declare, so the web admin form offers no input for it, MCP, REST and gRPC send it in a form the handler misreads, and the validator judges nothing. |
| Scope | cli |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-07 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

A command's arguments are the leaves its `ze:command` container declares in a
`-cmd` module. `extractArgDefs` reads them into the node's `ArgDefs`, and the
usage line, completion, the validator, the web admin form and the MCP, REST and
gRPC parameters are all derived from `ArgDefs`. A handler that reads a value no
leaf declares is invisible to every one of them.

The inventories of 2026-08-08 (30 paths) and 2026-09-15 (13 commands) were
re-measured against HEAD `df2a90c8d6` on 2026-12-07, by reading each command
container and the handler that serves it. Thirteen commands still carry the
defect, one more defect sits in commands whose model was already repaired, one
command is owned by a sibling spec, and one needs nothing:

| Command | Handler reads | Declared today | Verdict |
|---------|---------------|----------------|---------|
| `show command help` | the command name | nothing on the container; `name` on the rpc input | this spec, through `\| limit name`, because it is a display command |
| `show command complete` | the partial text | nothing; `partial` on the rpc input | this spec |
| `plugin encoding` | `json` or `text` | nothing; the rpc input types it `zt:encoding-mode`, whose values are `text`, `hex`, `b64` | this spec, and the rpc type is wrong |
| `plugin format` | `hex`, `base64`, `parsed`, `full` | nothing; `format` on the rpc input | this spec |
| `plugin ack` | `sync` or `async` | nothing; `mode` on the rpc input | this spec |
| `request peer <sel> refresh` | the family | the inherited `selector` only; the rpc has no input | this spec; the September list missed it because it measured rpc inputs |
| `request peer <sel> borr` | the family | the inherited `selector` only; the rpc input names `peer-selector` and `family` | this spec |
| `request peer <sel> eorr` | the family | as `borr` | this spec |
| `request subscribe` | `[peer <sel> \| plugin <name>] [<namespace>] event <type> [direction <d>]` | nothing; the rpc input is a leaf-list `events` the handler never reads | this spec |
| `request unsubscribe` | the same grammar | nothing, and the rpc has no input | this spec |
| `system dispatch` | every word, joined into one command | nothing; the rpc input is a leaf-list `args` | this spec |
| `resolve irr expand` | the AS-SET name | nothing; `as-set` on the rpc input | this spec |
| `resolve irr prefix` | the AS-SET name | as `expand` | this spec |
| `request commit` | `<action> <name> [args]` | nothing | `plan/release/fixes/spec-yang-command-arguments-by-leaf-name.md` splits it into seven typed commands (its AC-3); not repeated here |
| `request peer <sel> clear soft` | the peer selector only | `selector`, inherited from `request peer` | needs nothing: the rpc input and the inherited leaf agree |

The fourteenth defect: the `resolve` lookups that already declare a leaf (`dns
a`, `dns aaaa`, `dns txt`, `dns ptr`, `cymru asn-name`, `peeringdb max-prefix`,
`peeringdb as-set`) read their value through `requireArg`, which answers the
first token. The web form and MCP send keyword before value, so the handler
reads the keyword as the value. The two `irr` commands use the same reader, so
it is repaired here for all of them.

The goal: each of these commands declares every value its handler reads; the
handler reads the value by its declared name, so the positional form an
operator types and the keyword form the web form, MCP, REST and gRPC send both
reach it; the rpc input that publishes the same command states the same leaves;
and a test over the whole command tree refuses the next command that declares
an argument on its rpc input alone.

## Required Reading

### Architecture Docs
- [ ] `ai/rules/cli.md`, "CLI Grammar: Keywords Before Values"
  → Constraint: a display command stops at its subject and narrows with `| limit <key> <value>`; rule R10 refuses a visible `show` command with a mandatory argument named `name`, so `show command help` cannot take a `name` leaf
  → Constraint: action peer commands address the peer positionally and `selector` is never an operator keyword, so `family` is the one leaf `refresh`, `borr` and `eorr` add
  → Constraint: Ze is unreleased, so a spelling the model refuses is replaced outright, never aliased
- [ ] `docs/architecture/cli/root-namespace-grammar.md`, "Display command selectors (R10)"
  → Decision: a mandatory leaf that is a computation input and is not named `name`, `id`, `type` or `key` passes R10, so `show command complete` keeps `partial` as a leaf
- [ ] `ai/doors/commands-cli.md`, Boundaries and Traps
  → Constraint: the argument is a leaf the model declares, never a positional token the handler reads on its own
- [ ] `ai/patterns/config-option.md`
  → Constraint: every leaf takes its strongest native validation: an enumeration, a `ze-types` type, a length and a pattern
- [ ] `plan/release/fixes/spec-yang-command-arguments-by-leaf-name.md`
  → Decision: that spec makes the `-cmd` leaf the only declaration and deletes the rpc input copy of every argument (its AC-1), and splits `request commit`. This spec declares the missing leaves; whichever lands second follows A-2
- [ ] `plan/journal/command-takes-an-untyped-positional-value.md`, the two rows of 2026-09-15
  → Decision: the `help` and `complete` commands of `ze-system-cmd.yang` are the repaired precedent for an action command: leaf on the container, handler answering both forms, one unit test and one `.wb`

**Key insights:**
- `ValidateArgs` passes every token through when a command declares no leaf, and judges every token once it declares one. Declaring a leaf is also what turns validation on.
- A leaf that shares its name with the last keyword of its command (`plugin encoding`, leaf `encoding`) is bound by the token matcher, and reaches the handler by name with no token left.
- `buildParamMeta` gives MCP, REST and gRPC the rpc input's parameters when the command declares none. `command.WriteInvocation` then writes them as keyword and value, which a handler reading the first token takes as the value.
- `show command help` passes the R10 gate today only because its argument is undeclared. Declaring it honestly means the pipe form `show env get` took on 2026-12-06.
- The web admin form has no pipe input, so a display command narrowed by `| limit` cannot be narrowed from that form. `system command help`, an action command, already gives the web operator the same answer.

## Current Behavior (MANDATORY)

**Source files read:** (at HEAD `df2a90c8d6`)
- [ ] `internal/component/config/yang/command.go` - `extractArgDefs` builds `ArgDefs` from the leaves of the `ze:command` container alone, in declaration order; `inheritArgDefs` carries a grouping container's leaves down, so `request peer` gives `selector` to `refresh`, `borr`, `eorr` and `clear soft`
- [ ] `internal/component/command/argbind.go` - `ValidateArgs` returns the tokens unjudged when `defs` is empty; with definitions it binds keyword and value, binds a lone spare token to the leaf that accepts it, lets a `ze:rest-of-line` leaf take every word left, and refuses a missing mandatory leaf by name. `ValidatedArgs.Value`, `Keyed` and `PositionalTokens` answer a leaf by name
- [ ] `internal/component/web/handler_admin.go` - `buildAdminFragmentData` renders one input for each `ArgDef`; `commandArguments` posts only declared names, through `command.WriteInvocation`; the form carries no pipe operation
- [ ] `cmd/ze/hub/command_meta.go` - `buildParamMeta` prefers a path's `ArgDefs` and falls back to the rpc input when the path declares none
- [ ] `internal/plugins/meta/yang/ze-command-meta-cmd.yang` - `show command help`, `show command complete`, `plugin encoding`, `plugin format` and `plugin ack` declare no leaf
- [ ] `internal/plugins/meta/cmd/plugin_config.go` - `handleBgpPluginEncoding`, `handleBgpPluginFormat` and `handleBgpPluginAck` lower-case the first token and compare it with a list written in the handler
- [ ] `internal/component/plugin/server/system.go` - `CommandHelpResponse` and the completion sibling answer both forms through `ArgsOrSelector`, and the meta handlers call them; `handleSystemDispatch` joins `validated.Tokens()` into the command it dispatches
- [ ] `internal/component/plugin/server/command.go` - `ArgsOrSelector` drops a leading keyword that equals the leaf name and answers a selector the matcher bound
- [ ] `internal/component/plugin/server/subscribe.go` - `ParseSubscription` reads `[peer <sel> | plugin <name>] [<namespace>] event <type> [direction received|sent|both]` by position; `handleSubscribe` and `handleUnsubscribe` (`internal/component/cmd/subscribe/subscribe.go`) are its only callers
- [ ] `internal/component/bgp/plugins/route_refresh/handler/refresh.go` - `handleRefreshMarker` reads the family as the first token and looks it up with `family.LookupFamily`, an exact-match lookup
- [ ] `internal/component/resolve/cmd/resolve.go` - `requireArg` answers the first token whatever it is; `handleIRRExpand`, `handleIRRPrefix` and the declared lookups all read through it
- [ ] `internal/component/config/yang/coreyang/ze-types.yang` - `address-family` (lower-case `afi/safi` pattern), `wire-format` (`hex`, `base64`, `parsed`, `full`), `ack-mode` (`sync`, `async`), and `encoding-mode` (`text`, `hex`, `b64`), which is not the set `plugin encoding` accepts
- [ ] `internal/core/ipc/yang/ze-system-cmd.yang` - `system command help` and `complete` declare `name` and `partial` on their containers; `system dispatch` declares nothing
- [ ] `internal/plugins/env/env_data.go` - `dataGet` answers `show env get | limit name <name>` from `command.PipeKeyValues`, and refuses the bare command and a positional word with the pipe form as the fix

**Behavior to preserve:**
- Every positional spelling in use on an action command: `plugin encoding json`, `plugin format full`, `plugin ack sync`, `request peer <sel> borr ipv4/unicast`, `request subscribe peer <sel> bgp event update direction sent`, `system dispatch show version`, `resolve irr expand AS-EXAMPLE`, and `show command complete <partial>`.
- The answers of every handler, and the registry checks only a handler can make: a family no plugin registered, an event namespace or type the registry does not hold.
- `request peer <sel> clear soft`, `system command help` and `system command complete`, unchanged.
- `ParseSubscription` and its error texts.

**Behavior to change:**
- The commands of the Task table declare their values, and their handlers read them by name.
- `show command help <name>` becomes `show command help | limit name <name>`; the bare command and a positional word are refused with that line as the fix. Every sender in the tree is converted.
- A value the model refuses is refused by the validator before the handler runs. `plugin encoding JSON` is refused: the three session commands lose their lower-casing.
- The rpc inputs of the repaired commands state what the commands declare.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Command argument extraction | `internal/component/config/yang/command.go` `extractArgDefs`, `inheritArgDefs` | Turns the leaves of a `ze:command` container, and of the grouping containers above it, into `ArgDefs` | extends: the new leaves are read by it unchanged; no producer change |
| Argument validation and binding | `internal/component/command/argbind.go` `ValidateArgs`, `ValidatedArgs.Value`, `Keyed`, `PositionalTokens` | Judges every token against the leaves and answers each by name | extends: every repaired handler reads through these accessors |
| Free text as one leaf | `ze:rest-of-line` (`ze-extensions.yang`), read in `ValidateArgs` | A string leaf takes every word left on the line | extends: `system dispatch` declares its command with it |
| Keyword-only leaf | `ze:keyword-only` (`ze-extensions.yang`) | A leaf never takes a spare positional token | extends: `request subscribe` marks every leaf but `namespace` with it, so the bare namespace word binds to one leaf |
| Own-name binding | the token matcher (`matchCommandTokens`), as `show bgp rib protocol` uses it | A leaf named as its command's last keyword takes the token after that keyword | extends: `plugin encoding` and `plugin format` name their leaf after the command |
| Display narrowing by pipe key | `internal/plugins/env/env_data.go` `dataGet`, `command.PipeKeyValues`, the `Keys` of its registered pipe filter | `show env get` takes its variable through `\| limit name <name>` and refuses anything else with that line | extends: `show command help` takes its command name the same way |
| Both-forms reader | `internal/component/plugin/server/command.go` `CommandContext.ArgsOrSelector` | Lets a handler that reads the first token accept the keyword form | does not apply to the new handlers: it guesses from token position, and `ValidatedArgs` answers by name. It stays where `system command help` and the two completion commands already use it, which is why `show command complete` needs a leaf and no handler change |
| The repaired precedent | `internal/core/ipc/yang/ze-system-cmd.yang` `help`, `complete`; `test/web/admin-command-help-posts-name.wb` | The same defect, fixed for two action commands on 2026-09-15 | extends: the same shape for the action commands here |
| Per-module rpc agreement test | `internal/component/iface/yang/api_rpc_input_test.go` `TestAPIRPCInputMatchesCommandTree` | Compares each `ze-iface` rpc input with the leaves its command paths bind | extends: the same comparison over every module the binary links, as one test in the composition root |
| Parameter publication | `cmd/ze/hub/command_meta.go` `buildParamMeta`; `internal/component/config/yang/rpc_publish.go` `PublishedRPCs` | Publishes a path's `ArgDefs`, or the rpc input when it declares none | does not apply: no change. The fallback stays for a module this repository does not carry; the sibling spec owns `PublishedRPCs` |
| Web admin form and MCP invocation | `internal/component/web/handler_admin.go` `commandArguments`; `command.WriteInvocation` | Render and send one argument for each `ArgDef` | does not apply: no change, they gain the arguments from the model |

## Design documents

The change declares command arguments and reads them by name. Most decision
rows below govern the bus, forwarding, listeners or the config printer, which
it does not touch; each still carries its verdict.

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | One schema, one command registry, every interface | the door every change reads | "A command is declared once and reaches every interface." | agrees | The value is declared on the command, and the form, the usage line, completion and the API parameters are derived from it with no edit to an interface package |
| `ai/doors/commands-cli.md` | Boundaries | the door of the command model | "never a positional token the handler reads on its own" | agrees | This is the rule the commands break and the design restores |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-08-21 | "a command path names the subject and stops" | agrees | `show command help` stops at its subject and takes the command name through `\| limit name`; the other repaired commands are action commands or take a computation input |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-30 | "A pipe operation works on the answer of the command before it" | agrees | `\| limit name` narrows the help answer to one command and changes nothing the command does |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-01 | "reserve storage for its restart marker before it is needed" | agrees | Not touched: no restart or storage path changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "a list holding a single object renders vertically as key-value rows" | agrees | Not touched: no answer or renderer changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "are declared command-owned pipe operations" | agrees | Not touched: no `show bgp` command is changed |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "Interface admin state (`up`/`down`), MTU, MAC address" | agrees | No `request interface` command is added |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-23 | "Every engine operation names the message it carries" | agrees | Not touched: no engine operation is added or changed |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-25 | "never drops events on queue overflow" | agrees | Not touched: a subscription carries the same fields, so delivery is unchanged |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-28 | "a plugin that only an optional dependency edge loads" | agrees | Not touched: no plugin loading changes |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-12-06 | "mints one internal, non-wire boolean grant" | agrees | Not touched: no grant is added |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | Not touched: no config or data-plane code changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "by one verdict that is the same at each" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "The VPP firewall verifier, not a YANG annotation" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every data-plane selector names the plane it programs" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "exposed in two authoring forms" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "are BGP engine steps compiled into `policychain.Chain`" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "use standard last-write-wins folding" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "applies only to forwarded routes and preserves the originator-chosen next hop" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "is published through one queryable implied-filter seam" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "The configuration of one service never makes `ze start` exit or refuse to start" | agrees | Not touched: nothing here runs at start |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "is superseded for the start" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-29 | "hold for the additional services only" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "ze keeps only the management plane running" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "The reactor publishes a read-only peer list" | agrees | Not touched: the refresh handlers call the reactor as they do today |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An incomplete BGP peer definition, an undecodable peer family" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An accepted configuration commit retries every BGP neighbour" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "`source-address` and `destination-address` are leaf-lists" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-28 | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib`" | agrees | Not touched |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "No default: refuse to start Looking Glass unless auth-mode" | agrees | Not touched: no web or looking-glass code changes; the admin form gains inputs from the model |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Login form + session cookie (matching the web UI)" | agrees | Not touched |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Gate the JSON API under the same per-user authentication as HTML pages" | agrees | Not touched |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Enforce each authenticated user's RBAC profile" | agrees | Not touched: no command changes its path, so no profile changes its match |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "is sent to the login page and returned to the page it asked for after login" | agrees | Not touched |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "are both named `secret` on every surface with an `auth-mode` leaf" | agrees | Not touched |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The looking glass is a public service that needs neither TLS nor authentication" | agrees | Not touched |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The RFC 8522 API follows the same rule as the rest of the looking glass" | agrees | Not touched |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-23 | "installs it on the running listener at that reload" | agrees | Not touched |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-25 | "An authorized operator can commit the first or a later version" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "it keeps the line intact and places an inline" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "Everything on the bus is a participant named by its configuration path" | agrees | Not touched: a runtime subscription stays the live override it is today |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "replaces the destinations its messages have by registration" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "limits who may address a participant" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A send and a receive allow-list of message names" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "compile into one filter per participant" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "The bus does not arbitrate between participants" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "One display shows every registered default beside what the operator wrote" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-24 | "Keep allowing plaintext gNMI on loopback" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-04 | "Route distribution that is not normal BGP distribution is controlled on the bus only" | agrees | Not touched |
| `docs/architecture/route-selection.md` | Design decisions | decision of 2026-11-28 | "resolves next hops against directly connected networks" | agrees | Not touched |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision of 2026-12-01 | "starts each declared external program in query mode" | agrees | Not touched: the leaves are in compiled-in modules and add no declaration step |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "The short form at the edge of the tree is a screen display only" | agrees | Not touched: no config printer or parser changes |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "A list the printer groups into one multi-entry block" | agrees | Not touched |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A validation hint whose line is the line that opens a context" | agrees | Not touched |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A deactivated list entry never shares its key with another entry of the same list" | agrees | Not touched |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | decision of 2026-12-04 | "The RIB owes no order between different prefixes it sends together" | agrees | Not touched |
| `docs/features/interfaces.md` | Design decisions | decision of 2026-11-22 | "claims every discovered device by default" | agrees | Not touched |
| `docs/features/interfaces.md` | Design decisions | decision of 2026-11-22 | "takes only an explicit answer" | agrees | Not touched |
| `docs/features/interfaces.md` | Design decisions | decision of 2026-12-06 | "or `MigrateInterface` RPC exists" | agrees | No interface command or rpc is added |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "store the hash of the yang we pre-compiled" | agrees | The changed `.yang` sources are regenerated through the existing glue; no generated file is edited |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "A fresh download generates the built-in YANG cache on its first build" | agrees | Only `.yang` sources change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-02 | "follow shell key conventions" | agrees | Not touched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-04 | "answers a route refresh the way ExaBGP does" | agrees | Not touched: only how the operator types the family of a refresh Ze sends |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-03 | "Use the 5.0 format for API 4 neighbor inspection" | agrees | Not touched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-11-23 | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper" | agrees | Not touched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-05 | "The routes of a migrated ExaBGP script skip the RIB" | agrees | Not touched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-11-27 | "ExaBGP wrapper endpoints request" | agrees | `plugin format` takes `zt:wire-format` as it stands, `base64` included, and no value is added beside it |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | decision of 2026-12-01 | "An operational command token position after a shared prefix accepts fixed keywords or operator-supplied values" | agrees | No repaired command has a child command beside its value: the words after each are its own leaf keywords and values |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | decision of 2026-12-01 | "configuration paths are `bgp epe` and `bgp ls-export`" | agrees | Not touched |
| `docs/architecture/fleet-alarms.md` | Design decisions | decision of 2026-11-25 | "After the configured offline grace period from declaration" | agrees | Not touched |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-23 | "one looking glass serves HTTP and HTTPS at the same time" | agrees | Not touched |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-23 | "use the shared `listenerTLSMaterial` precedence" | agrees | Not touched |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-26 | "A certificate that cannot be presented never stops ze from starting" | agrees | Not touched |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-30 | "answers on every listener the operator configures" | agrees | Not touched |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | decision of 2026-12-01 | "Record the exact count, latest reason and time" | agrees | Not touched |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- A command line: typed at the CLI or SSH, or built by `command.WriteInvocation` from the web admin form, an MCP tool call, a REST or a gRPC request.
- Format: words. The positional form puts the value after the command; the keyword form puts the leaf name before it.

### Transformation Path
1. Schema load: `extractArgDefs` reads the new leaves into each command node's `ArgDefs`.
2. Surfaces: the web form renders one input for each, the usage line and completion state them, `buildParamMeta` publishes them.
3. Dispatch: the token matcher binds an own-name leaf; `ValidateArgs` binds the rest, and refuses a value the leaf's type refuses or a missing mandatory leaf.
4. Handler: reads each value by leaf name from `ValidatedArgs`, or the pipe key for `show command help`, then does what it does today.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| YANG schema ↔ command registry | `command.ArgDef` | No |
| Command line ↔ handler | `command.ValidatedArgs` | No |
| A plugin process ↔ the daemon | the text commands `plugin encoding`, `plugin format`, `plugin ack`, `request subscribe`, `show command help` | No |

### Changed-Wire Census

**Search evidence:** scope `test/`, `internal/`, `pkg/`, `cmd/`, `docs/`, file kinds `.ci`, `.wb`, `.et`, `.go`, `.py`, `.md`. Terms: `plugin (encoding|format|ack) <word>`, `request (subscribe|unsubscribe)`, `system dispatch`, `request peer <sel> (borr|eorr|refresh)`, `resolve irr (expand|prefix)`, `show command (help|complete)`, `ParseSubscription(`, `ArgsOrSelector(`, `PublishedRPCs`, `buildParamMeta`. Positive control: the search finds `test/web/admin-command-help-posts-name.wb`, the known sender of the repaired `system command help`. Every value found after `plugin encoding`, `plugin format` and `plugin ack` in a sender is lower-case and in the declared set; the two capitalised hits are prose. `show command help` is sent by six files under `test/plugin/`. No `.py` sender was found. The search was by pattern, so a command line a program assembles from parts is not proven absent: A-3.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Command text of the repaired action commands | writer | An operator, a `.ci` or `.et` line (`test/plugin/attach-process-runtime-subscribe.ci`, `test/reload/bus-list-reload.ci` among the hits) | positional spellings, lower-case values | preserve: every positional spelling stays valid |
| Command text of the repaired action commands | writer | `command.WriteInvocation`, called by `commandArguments` (web) and the MCP, REST and gRPC adapters | writes keyword and value for each published parameter | change: it now writes the declared leaves; no code change, the model feeds it |
| Command text of the repaired action commands | writer | A plugin process, in any language, sending `plugin encoding`, `plugin format`, `plugin ack`, `request subscribe` | `docs/architecture/api/process-protocol.md`, `docs/plugin-development/protocol.md` document the positional lower-case form | preserve the documented form; an upper-case value is refused, stated in both pages |
| Command text of the repaired action commands | writer | The ExaBGP bridge, `internal/exabgp/bridge/bridge_route_forms.go` | a search hit on the refresh commands, in the positional form | preserve |
| Command text of the repaired action commands | reader | `ValidateArgs`, then the handlers of the Task table | read by position today | change: read by leaf name |
| Command text `show command help <name>` | writer | `test/plugin/command-help-pipe-operations.ci`, `command-catalog-plugin-shape.ci`, `plugin-pipe-alias-help.ci`, `plugin-pipe-operation.ci`, `rib-peer-pipe-scope.ci`, `command-failure-declarations.ci`; a plugin outside the repository | the census search | change: each becomes `show command help \| limit name <name>`; `docs/plugin-development/commands.md` states the new form |
| Command text `show command help <name>` | reader | `handleBgpCommandHelp` (`internal/plugins/meta/cmd/help.go`) | calls `CommandHelpResponse` on the tokens | change: reads the `name` key of the `limit` operation |
| Published rpc input of the repaired commands | writer | `ze-bgp-api.yang` (`command-help`, `command-complete`, `plugin-encoding`, `plugin-format`, `plugin-ack`, `peer-borr`, `peer-eorr`, `subscribe`, `unsubscribe`), `ze-route-refresh-api.yang` (`peer-refresh`), `ze-system-api.yang` (`dispatch`), `ze-resolve-api.yang` (`irr-expand`, `irr-prefix`) | each read in this design | change: states what the command declares, per A-2; `command-help` of `ze-bgp-api` states no input |
| Published rpc input of the repaired commands | reader | `PublishedRPCs`, then `ze help ai --json`, MCP `ze_reference`, `ze yang doc`, `ze schema`; `buildParamMeta`'s fallback | `rpc_publish.go`, `command_meta.go` | preserve the readers; what they publish becomes true |
| Published rpc input of the repaired commands | reader | An API client outside the repository | the MCP tool and OpenAPI parameters are generated from it | change on purpose: `args` becomes `command`, `events` becomes the subscription leaves, `peer-selector` becomes `selector`; the old names never reached a handler correctly |

### Integration Points
- `ValidatedArgs` accessors - every repaired action handler reads through them.
- `command.PipeKeyValues` and a registered pipe filter with key `name` - `show command help`.
- `pluginserver.ParseSubscription` - the subscribe handlers hand it the values in its own order, so the parser and its messages are untouched.
- `family.LookupFamily`, `events.IsValidNamespace` - the registry checks stay in the handlers.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | No | |
| No unintended coupling (components stay isolated) | No | |
| No duplicated functionality (extends existing, does not recreate) | No | |
| Zero-copy preserved where applicable (refs, not copies) | No | |
| Registration over hardcoding, outbound | No | |
| Registration over hardcoding, inbound | No | |

## The declarations

Each leaf carries a `description` and a `ze:help`, as every command leaf does.
"Both forms" means the positional and the keyword spelling.

| Command | Leaf | Type | Mandatory | Notes |
|---------|------|------|-----------|-------|
| `show command help` | none | - | - | a pipe filter with the key `name`: `show command help \| limit name <name>`. The bare command and a positional word are refused with that line. Its rpc states no input |
| `show command complete` | `partial` | string | yes | the declaration `system command complete` carries; a computation input, so R10 passes; no handler change |
| `plugin encoding` | `encoding` | enumeration `json`, `text` | yes | own-name binding. The rpc input stops using `zt:encoding-mode`, which names other values |
| `plugin format` | `format` | `zt:wire-format` | yes | own-name binding |
| `plugin ack` | `mode` | `zt:ack-mode` | yes | both forms |
| `request peer <sel> refresh`, `borr`, `eorr` | `family` | `zt:address-family` | yes | both forms; the handler keeps the registered-family lookup |
| `request subscribe`, `request unsubscribe` | `peer` | `zt:peer-selector` | no | keyword-only |
| | `plugin` | string, length 1 to 255 | no | keyword-only; the handler refuses it beside `peer`, naming both |
| | `namespace` | string, lower-case name pattern | no | the one leaf a bare word binds to; absent with `peer`, it is `bgp`, as today |
| | `event` | string, lower-case name pattern | yes | keyword-only |
| | `direction` | enumeration `received`, `sent`, `both` | no | keyword-only |
| `system dispatch` | `command` | string, `ze:rest-of-line` | yes | takes every word; `system dispatch command <words>` is the keyword form |
| `resolve irr expand`, `resolve irr prefix` | `as-set` | string, length 1 to 255, the pattern `update irr as-set` uses | yes | both forms |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | The Task table is the whole residue among commands that publish an rpc input or appear in the dated inventories | each container and handler read at HEAD on 2026-12-07 | a command is missed | `TestNoArgumentDeclaredOnRPCInputAlone` is red for exactly the rpc-input cases of the Task table before the change | unvalidated |
| A-2 | `spec-yang-command-arguments-by-leaf-name` has not landed when this is implemented | its Status is `design` on 2026-12-07 | the rpc input copy this spec corrects is refused by that spec's `TestArgDeclaredOnce` | at implementation, look for `TestArgDeclaredOnce`. Absent: correct each rpc input to the command's leaves, as the 2026-09-15 `ze-iface` repair did. Present: delete those input leaves instead, since `PublishedRPCs` then derives them from the command | unvalidated |
| A-3 | No sender in the repository spells a value the new types refuse | the census search | a `.ci` or a fixture goes red | the scoped functional suites of the Checklist | unvalidated |
| A-4 | A handler reading `Value` for a lone positional leaf, `Keyed` for an own-name or rest-of-line leaf, sees the value in every form | the doc comments of `ValidatedArgs` in `argbind.go` | a form reaches the handler empty | the both-forms unit tests of the TDD plan | unvalidated |
| A-5 | The inferred misreading on MCP, REST and gRPC (keyword taken as value) is real | `buildParamMeta` and `WriteInvocation` read, not run | the Release reason overstates those surfaces; the web form defect is observed in the 2026-09-15 row either way | the keyword-form unit tests are red before the change | unvalidated |
| A-6 | A mandatory `partial` leaf on `show command complete`, and a pipe key on `show command help`, pass `./le cli grammar` | `root-namespace-grammar.md`, R10, read; the gate was not run | the gate names the node and the design of that command is corrected here | `./le cli grammar` | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A new leaf refuses a spelling an operator or a plugin uses today (`plugin encoding JSON`) | a `.ci` goes red; a third-party plugin fails its session setup | the refusal names the accepted values; the two protocol pages state the exact spelling. Ze is unreleased, so no alias is kept |
| R-2 | A dispatched command that itself starts with the word `command` is read as the keyword form | `system dispatch command list` dispatches `list` | no root verb is `command`; the leaf's description states that a line starting with that word is written after the keyword |
| R-3 | A bare word in `request subscribe` binds to the wrong leaf | `request subscribe bgp event update` is refused | every leaf but `namespace` is keyword-only; `TestSubscribeReadsLeavesByName` drives each documented spelling |
| R-4 | `request commit` keeps the gate red until the sibling spec lands | the gate fails on `ze-bgp:commit` | one exemption in the gate names that wire method and the sibling spec; an exemption that matches no command fails the test, so it cannot outlive the split |
| R-5 | A plugin outside the repository sends `show command help <name>` | it receives the refusal | the refusal carries the pipe form as its fix; `docs/plugin-development/commands.md` states it |
| R-6 | The session commands answer a web or API caller that has no plugin session | the form succeeds and changes nothing | unchanged from today, and outside this defect: the handler's own answer stands |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | One of the repaired commands refuses a line it accepted, or reads the wrong word; a plugin that sets its session encoding at start fails to |
| How is it reverted? | A revert of the commit of the affected command's module and handler; nothing is persisted |
| Who else touches this path? | `plan/release/fixes/spec-yang-command-arguments-by-leaf-name.md` (the rpc input copies, `request commit`), `plan/post-release/features/spec-plugin-command-named-arguments.md` |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| An operator opens `/admin/resolve/irr/expand`, types an AS-SET and presses Execute | → | `buildAdminFragmentData`, `commandArguments`, `handleIRRExpand` | `test/web/admin-resolve-irr-expand-posts-as-set.wb` |
| An operator opens `/admin/system/dispatch`, types a command and presses Execute | → | `commandArguments`, `handleSystemDispatch` | `test/web/admin-system-dispatch-posts-command.wb` |
| `ze help` on each repaired command | → | `extractArgDefs`, the generated usage line | `test/ui/test-residual-commands-state-their-arguments.ci` |
| `request peer <sel> borr family ipv4/unicast` through the daemon | → | `ValidateArgs`, `handleBoRR` | `test/plugin/api-refresh-family-keyword.ci` |
| `show command help \| limit name <name>` through the daemon | → | `handleBgpCommandHelp` | `test/plugin/command-help-limit-name.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | The help page, the usage line and the web admin form of each command in "The declarations" that takes a leaf | Each states every leaf of the table with its help text, and the form renders one input for each | `request commit` shows none until the sibling spec splits it; `show command help` shows none because its value is a pipe key, and the form has no pipe input |
| AC-2 | Each repaired action command, typed in its positional form with a valid value | The handler answers as it does today | `show command help <name>`, which becomes the pipe form (AC-9) because it is a display command |
| AC-3 | Each repaired action command in its keyword form, as the web form and MCP write it (`plugin ack mode sync`, `request peer <sel> borr family ipv4/unicast`, `resolve irr expand as-set AS-EXAMPLE`, `system dispatch command show version`) | The handler receives the value and answers as for the positional form; the keyword is never taken as the value | `plugin encoding` and `plugin format` have one spelling, because the leaf is the command's own last word |
| AC-4 | A value the leaf's type refuses (`plugin encoding JSON`, `plugin ack maybe`, `request peer <sel> borr IPv4`, `request subscribe event update direction up`) | The validator refuses the line before the handler runs, naming the leaf and the accepted values or form | A family or an event name of valid form that no registry holds is still refused by the handler, with the handler's message, because the set is registered at run time |
| AC-5 | A repaired action command with its mandatory leaf missing | The refusal names the missing leaf and the complete command to type | None: each mandatory leaf of the table is required |
| AC-6 | `request subscribe` and `request unsubscribe` in every spelling `ParseSubscription` documents, and with every leaf in keyword form in any order | The subscription added or removed carries the same peer or plugin filter, namespace, event and direction; `peer` beside `plugin` is refused naming both | The bare namespace word stays, because every existing sender writes it |
| AC-7 | `system dispatch` followed by a command of several words, bare or after `command` | The dispatcher runs those words as one command and its answer is returned | A dispatched line that starts with the word `command` must follow the keyword, because the leaf carries that name |
| AC-8 | Each declared `resolve` lookup in keyword form (`resolve dns a hostname example.net`, `resolve cymru asn-name asn 64496`) | The lookup runs on the value, as for the positional form | None |
| AC-9 | `show command help \| limit name <name>`; the bare command; `show command help <name>` | The first answers the help of that one command, as `show command help <name>` does today. The other two are refused, and the refusal's fix is the first line | `system command help <name>` and `system command help name <name>` stay, because `system` is an action root and its leaf is already declared |
| AC-10 | The rpc that publishes each repaired command, read through `ze help ai --json` and `ze schema` | It states what "The declarations" states, under the same names and types, and `plugin-encoding` states `json` and `text` | The rpc inputs the sibling spec deletes, once it has landed, because the same leaves are then derived from the command |
| AC-11 | A command in any module the binary links whose rpc input declares a leaf its command path does not | `TestNoArgumentDeclaredOnRPCInputAlone` fails, naming the command path, the rpc and the leaf | `ze-bgp:commit`, by one named exemption that fails the test once it matches nothing |
| AC-12 | The open row of 2026-09-15, "web admin form for thirteen more commands" | It reads `fixed:` with the tests of this spec, and names `request commit` as the sibling spec's | None |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Expands an AS-SET from the web admin page | form input `as-set` → `commandArguments` → dispatcher → `handleIRRExpand` | `test/web/admin-resolve-irr-expand-posts-as-set.wb` |
| 2 | Starts an enhanced route refresh from an MCP tool call | parameter `family` → `WriteInvocation` → `ValidateArgs` → `handleBoRR` | `test/plugin/api-refresh-family-keyword.ci` |
| 3 | A plugin sets its session encoding at start | `plugin encoding json` → token matcher → `handleBgpPluginEncoding` | `TestPluginSessionSettingsAnswerBothForms` |
| 4 | Reads the help of one command at the CLI | `show command help \| limit name <name>` → pipe key → `handleBgpCommandHelp` | `test/plugin/command-help-limit-name.ci` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestNoArgumentDeclaredOnRPCInputAlone` (`internal/component/plugin/all`) | AC-11: over the linked schema, every leaf of a linked rpc input is an effective argument of each command path that names the rpc; red before the change on the rpc-input cases of the Task table | |
| `TestExemptionThatMatchesNothingFails` (`internal/component/plugin/all`) | AC-11: the gate refuses a stale exemption | |
| `TestMetaCommandsDeclareTheirArguments` (`internal/plugins/meta`) | AC-1: the four meta commands that take a leaf carry it | |
| `TestPluginSessionSettingsAnswerBothForms` (`internal/plugins/meta/cmd`) | AC-2, AC-3, AC-4: through the real dispatcher, each valid value in each form, and each refused value | |
| `TestShowCommandHelpNarrowsThroughLimit` (`internal/plugins/meta/cmd`) | AC-9: the pipe form answers; the bare and positional forms are refused with the fix | |
| `TestRefreshFamilyAnswersBothForms` (`internal/component/bgp/plugins/route_refresh/handler`) | AC-2 to AC-5 for `refresh`, `borr`, `eorr` | |
| `TestSubscribeReadsLeavesByName` (`internal/component/cmd/subscribe`) | AC-6 | |
| `TestSystemDispatchReadsRestOfLine` (`internal/component/plugin/server`) | AC-7 | |
| `TestResolveLookupsAnswerTheKeywordForm` (`internal/component/resolve/cmd`) | AC-3, AC-8 | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| `as-set`, `plugin` length | 1 to 255 | 255 characters | empty | 256 characters |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `admin-resolve-irr-expand-posts-as-set` | `test/web/admin-resolve-irr-expand-posts-as-set.wb` | The form shows the AS-SET input and the typed value reaches the handler, whose answer the card carries | |
| `admin-system-dispatch-posts-command` | `test/web/admin-system-dispatch-posts-command.wb` | The form shows the command input and the typed command is dispatched | |
| `test-residual-commands-state-their-arguments` | `test/ui/test-residual-commands-state-their-arguments.ci` | Each repaired command's help page states its arguments | |
| `api-refresh-family-keyword` | `test/plugin/api-refresh-family-keyword.ci` | A BoRR sent with `family ipv4/unicast` reaches the peer as the positional form does | |
| `command-help-limit-name` | `test/plugin/command-help-limit-name.ci` | A plugin reads one command's help through the pipe form, and the old form is refused with it | |

## Subsystems changed
- `internal/plugins/meta` - the leaves of `show command complete`, `plugin encoding`, `plugin format`, `plugin ack`; the pipe key of `show command help`; the three session handlers read by leaf name and lose their own value lists
- `internal/component/bgp/plugins/route_refresh` - the `family` leaf on `refresh`, `borr`, `eorr`, read by name; the `peer-refresh` rpc input
- `internal/component/cmd/subscribe` - the five subscription leaves on `subscribe` and `unsubscribe`, read by name and handed to the parser in its order
- `internal/component/plugin/server` - `handleSystemDispatch` reads the `command` leaf; the help lookup `show command help` shares with `system command help` takes a name
- `internal/core/ipc/yang` - the `command` leaf of `system dispatch`, and the `dispatch` rpc input
- `internal/plugins/resolve-cmd` - the `as-set` leaf of `resolve irr expand` and `prefix`
- `internal/component/resolve` - every lookup reads its value by leaf name; the `irr-expand` and `irr-prefix` rpc inputs
- `internal/component/bgp/yang` - the rpc inputs of `ze-bgp-api` listed in the census

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | new leaves in the `-cmd` modules of the Subsystems changed; no new rpc |
| YANG validation constraints | Yes | the types of "The declarations" |
| YANG custom validators | No | the registered sets (family, event) stay handler checks: a typedef's `ze:validate` does not reach a command leaf (`ai/doors/config-yang.md`, Traps) |
| CLI commands/flags | No | no new command or flag |
| CLI grammar (keyword before value) | Yes | every new leaf answers its keyword; `show command help` moves to the pipe form; `./le cli grammar` |
| Editor autocomplete | Yes | automatic for the enumerations and typed leaves |
| Functional test for new RPC/API | N-A | no new rpc; the five functional tests cover the changed arguments |
| Pipe completeness | Yes | `show command help` registers its `limit` key, as `show env get` does |
| Env var registration | N-A | none |
| Doctor check for runtime dependencies | N-A | no runtime dependency |
| Doctor code per problem class | N-A | the only new refusals answer a line the caller just typed |
| Prometheus counters/metrics | N-A | none |
| BGP family surface | N-A | none |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or scope changed? | No | a repair of existing commands |
| 2 | Config syntax changed? | No | |
| 3 | CLI command added/changed? | Yes | `docs/guide/command-reference.md`, `docs/guide/command-catalogue.md`, `docs/guide/cli.md`, in the phase that changes each command |
| 4 | API/RPC added/changed? | Yes | `docs/architecture/api/commands.md` where it shows these commands; `docs/guide/api.md` |
| 5 | Plugin added/changed? | No | |
| 6 | Has a user guide page? | Yes | `docs/guide/bgp-resilience.md` where it shows `borr` and `eorr` |
| 7 | Wire format changed? | No | |
| 8 | Plugin SDK/protocol changed? | Yes | `docs/architecture/api/process-protocol.md`, `docs/architecture/api/ipc_protocol.md`, `docs/plugin-development/protocol.md`, `docs/plugin-development/commands.md`: the exact spelling of the session commands, the subscription leaves and the help form |
| 9 | RFC behavior changed? | No | RFC 2918 and RFC 7313 behavior is untouched; only how the family is typed |
| 10 | Test infrastructure changed? | No | |
| 11 | Affects daemon comparison? | No | |
| 12 | Internal architecture changed? | No | |
| 13 | Route metadata keys? | No | |
| 14 | Prometheus counters? | No | |
| 15 | Registered command inventory changed? | No | no command is added or renamed |
| 16 | Changed source referenced by doc anchors? | Yes | `./le spec citation anchors spec plan/release/fixes/spec-declared-commands-without-leaves.md`, run at implementation |
| 17 | Existing docs show examples for this area? | Yes | the pages of rows 3, 4, 6 and 8, and `docs/features/introspection.md`, checked against the new model |

## Design presentation

### What changes

Thirteen commands gain a declaration of the value their handlers already read,
and the `resolve` lookups read theirs by name. An operator sees each argument
in `ze help`, in completion and as an input on the web admin page; an MCP, REST
or gRPC caller sees it as a typed parameter and its value reaches the handler.
What an operator types on an action command today keeps working. A value
outside the declared type is refused by name before the command runs, and the
three plugin session commands stop accepting an upper-case value. `show command
help`, a display command, takes its command name after the pipe. A test over the
whole command tree refuses the next command that publishes an argument its
command line does not declare.

### Before and after

1. Web admin, `/admin/resolve/irr/expand`. Before: no input, and Execute posts
   `resolve irr expand`, which answers `usage: resolve ... <as-set>`. After: one
   input, and Execute posts `resolve irr expand as-set <value>`.
2. MCP, enhanced route refresh. Before: the tool offers `peer-selector` and
   `family`, sends `... borr family ipv4/unicast`, and the answer is `invalid
   family: family`. After: the tool offers `selector` and `family`, and the BoRR
   is sent.
3. CLI, `plugin encoding JSON`. Before: accepted, the session is set to `json`.
   After: refused, naming `encoding` and the values `json` and `text`.
4. CLI, `show command help show version`. Before: the help of `show version`.
   After: refused, with the fix `show command help | limit name "show version"`,
   which answers that help.
5. CLI, `ze help request subscribe`. Before: the bare path. After: the usage
   line states `peer`, `plugin`, `namespace`, `event` and `direction`.
6. `ze schema`, rpc `plugin-encoding`. Before: `encoding` is `text`, `hex` or
   `b64`. After: `json` or `text`, which is what the command takes.

Example 2's "before" is inferred from `buildParamMeta` and `WriteInvocation`,
not run (A-5).

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| A mandatory `name` leaf on `show command help`, as on `system command help` | Rule R10 refuses it on a display command, and the pipe decision of `docs/architecture/api/commands.md` says the path stops at the subject |
| Leave the handlers on the first token and wrap each in `ArgsOrSelector` | It guesses the form from token position and cannot serve a command with several leaves (`request subscribe`). It is kept only where shared code already uses it |
| Read the rpc input as the command's arguments when the container declares none | Two declarations of one fact, and the rpc inputs are wrong today (`events`, `args`, `peer-selector`, `zt:encoding-mode`); the sibling spec removes that copy |
| Refuse every token on a command that declares no leaf | The root cause closed in one place, but plugin commands legitimately take undeclared words until `spec-plugin-command-named-arguments`, and the population it would turn red is unmeasured |
| Split `request subscribe` into one command for each filter | A wire method and a path change for every sender, for a grammar five leaves state |
| Make this spec depend on the sibling spec | The web form and API defect needs none of that spec's machinery, and the owner split the pieces to land independently |

### Documents departed from

none

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | The leaf name of `system dispatch` | (a) `command`, recommended: it is the word the usage line already prints, at the cost that a dispatched line starting with `command` must be written `system dispatch command command ...`; (b) `line`, which collides with no command word but reads worse: `system dispatch line show version` | |
| C-2 | Upper-case values on the plugin session commands | (a) refuse `plugin encoding JSON`, recommended: the enumeration is the one list of values and Ze has no release; (b) keep lower-casing in the handler, which needs a string leaf and the hand-written list this spec deletes | |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- write `TestNoArgumentDeclaredOnRPCInputAlone` with its `ze-bgp:commit` exemption, and the five functional tests
   - Tests: the Wiring Test table, AC-11
   - Verify: the gate is red on the rpc-input cases of the Task table and on nothing else; a difference is a correction to the Task table before any leaf is written
2. **Phase: meta** -- the four leaves and the pipe key; the three session handlers read by name; the six `test/plugin` senders of `show command help` take the pipe form
   - Tests: `TestMetaCommandsDeclareTheirArguments`, `TestPluginSessionSettingsAnswerBothForms`, `TestShowCommandHelpNarrowsThroughLimit`, `command-help-limit-name`
3. **Phase: route refresh** -- the `family` leaf and its three handlers
   - Tests: `TestRefreshFamilyAnswersBothForms`, `api-refresh-family-keyword`
4. **Phase: subscribe** -- the five leaves and the two handlers
   - Tests: `TestSubscribeReadsLeavesByName`; the existing subscribe `.ci` stay green
5. **Phase: system dispatch** -- the `command` leaf and its handler
   - Tests: `TestSystemDispatchReadsRestOfLine`, the dispatch `.wb`
6. **Phase: resolve** -- the `as-set` leaf, and every lookup reads by name
   - Tests: `TestResolveLookupsAnswerTheKeywordForm`, the `irr` `.wb`
7. **Phase: rpc inputs and pages** -- apply A-2 to each rpc input; each page of the Documentation checklist that the earlier phases did not already change; flip the journal row
   - Tests: the gate is green; `test-residual-commands-state-their-arguments`

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | every row of "The declarations" is in the model, and its handler holds no read of a token by index |
| Both forms | each handler was driven through the real dispatcher in both forms, never called with a hand-built `ValidatedArgs` alone |
| Naming | each leaf name equals the rpc input name it publishes |
| No second list | no handler keeps a list of values its leaf's enumeration states |
| Operator errors | each refusal a handler still makes (`peer` beside `plugin`, an unregistered family, the bare `show command help`) names the problem and the command that fixes it |
| Senders | the census search was re-run, and no sender in the tree is left on a refused spelling |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| No linked command declares an argument on its rpc input alone | `./le test unit pkg path internal/component/plugin/all/ run TestNoArgumentDeclaredOnRPCInputAlone` |
| The command grammar holds | `./le cli grammar`, `./le cli dispatch check`, `./le doc yang-contract command-contract` |
| The web form posts each argument | `./le test functional web` for the two `.wb` |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Input validation | every new leaf is bounded: enumerations, patterns, a length on each free string; `system dispatch` runs its command through the same dispatcher and authorization as a typed line, as today |
| Authorization | no command changes its path or wire method, so no authorization rule changes its match |

### Failure Routing
| Failure | Route To |
|---------|----------|
| The gate is red on a command the Task table does not list | Correct the Task table and "The declarations", then design that command's leaf here |
| A positional spelling in a `.ci` is refused | The leaf's type is too narrow for a value in use: widen the type, never the test |
| A form reaches a handler empty | Re-read `ValidatedArgs` in `argbind.go`; A-4 is broken |
| `./le cli grammar` refuses a new leaf | A-6 is broken: the command is a display command and takes the pipe form |

## Owned journal rows

Moved here on 2026-11-14 from `plan/release/fixes/spec-yang-single-source-of-truth.md`. This spec declares the leaves a command lacks; `spec-yang-command-arguments-by-leaf-name` moves the BGP handlers onto the `ValidatedArgs` accessors and refuses a leaf declared twice.

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `command-takes-an-untyped-positional-value.md` | 2026-09-15 | thirteen commands declare args on rpc input only; web form renders none |

## Known Limitations
- The gate reads rpc inputs. A command with no rpc whose handler reads an undeclared word is not found by it; `request peer refresh` was such a case and was found by reading the handler. No such command is known to remain, and none was searched for beyond the two inventories.
- `request commit` is repaired by `plan/release/fixes/spec-yang-command-arguments-by-leaf-name.md`.
- The web admin form carries no pipe operation, so `show command help` cannot be narrowed from it. The same holds for every display command narrowed by `| limit`; `system command help` gives the web operator the same answer.

## Disposition

| Field | Value |
|-------|-------|
| Date | 2026-12-07 |
| Checked at | `df2a90c8d6` |
| Verdict | REWORK |
| Evidence | `ze-command-meta-cmd.yang`, `ze-refresh-cmd.yang`, `ze-cli-subscribe-cmd.yang`, `ze-system-cmd.yang` (`dispatch`) and `ze-resolve-cmd.yang` (`irr`) still declare no leaf for the value their handlers read |
| Evidence | `spec-yang-command-arguments-by-leaf-name.md` (design, 2026-11-26) took `request commit` and the rpc input copies |
| Evidence | `request peer clear soft` inherits `selector` through `inheritArgDefs` and reads nothing else |
| Evidence | `requireArg` (`internal/component/resolve/cmd/resolve.go`) reads the first token for lookups whose leaf was declared on 2026-08-29 |

The defect still occurs at the producer, so the goal holds. The skeleton's
design did not fit `main`: it carried no inventory, listed files, and predated
both the sibling spec that took one command and the rpc copies, and the
2026-12-06 move of display narrowing to the pipe. It was redesigned in this
pass against the commands as they stand, with the population re-measured.

## Checklist

- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Scoped verification run by main thread: `./le test unit pkg path internal/component/plugin/all/`, the same for `internal/plugins/meta/...`, `internal/component/bgp/plugins/route_refresh/...`, `internal/component/cmd/subscribe/`, `internal/component/plugin/server/`, `internal/component/resolve/...`, then `./le test functional web`, `./le test functional ui`, `./le test functional plugin`
- [ ] AC-1..AC-12 all demonstrated
- [ ] Closure: append `plan/templates/TEMPLATE-CLOSURE.md`, complete the `/ze-review` gate, land Commit A and Commit B (`remove <spec-path>`)
