# YANG Configuration System

Ze uses YANG (RFC 7950) as the schema language for configuration, CLI commands, and API operations.
YANG schemas drive config parsing, validation, CLI autocomplete, and command dispatch.

<!-- source: internal/component/config/yang/compiler/loader.go -- Loader, Loader.AddModuleFromText -->

> **See also:** [Configuration Syntax](syntax.md) for parser-level schema checks and
> [Config Transaction Protocol](transaction-protocol.md) for how validated configuration changes reach plugins.

---

## 1. Key Principle

**YANG defines format. Extensions declare behavior. Implementation executes behavior.**

Standard YANG tools see valid schemas. Ze additionally executes custom extensions
(`ze:validate`, `ze:command`, `ze:syntax`, etc.) that bridge static schema to runtime Go code.

The schema compiler uses [goyang](https://github.com/openconfig/goyang) for
YANG source parsing and resolution. Runtime validation reads Ze’s linked schema.

A `uses` statement can hold several `augment` statements. Each is applied to
that use's copy of the grouping, before the copy joins its parent. The loader
retries dependent augment targets until no progress is possible, then refuses
an unresolved target. A uses-local augment inside a grouping leaves its
added identifiers unbound until a use outside every grouping instantiates
the grouping. Those identifiers and the grouping's original nodes then take
the instantiating module's namespace (RFC 7950 Section 7.13). An augment outside
a grouping retains its declaring module's namespace (Section 7.17.2). The
declaration's provenance does not pre-bind the copied data nodes.
An empty augment body is refused. A body containing a use of an empty grouping
remains valid: Section 14 requires a data-definition statement, which need
not produce an effective child. `anydata` and `anyxml` are permitted children,
as verified erratum 4916 clarifies.
This correction is retained in the goyang vendor patch
`internal/le/vendorpatch/patches/goyang-uses-augment.patch`.
<!-- source: vendor/github.com/openconfig/goyang/pkg/yang/yang.go -- Uses -->
<!-- source: vendor/github.com/openconfig/goyang/pkg/yang/entry.go -- ToEntry, Augment -->

An `augment` statement (top-level, cross-module, chained, uses-expanded or
uses-local) can target only a `container`, `list`, `choice`, `case`, `input`,
`output` or `notification` node (RFC 7950 Section 7.17). Before `Entry.Augment`
merges nodes into the target, it checks that `target.Dir` is non-nil and that
the target is one of those seven node kinds. Any other target (`leaf`,
`leaf-list`, `anydata`, `anyxml`, `rpc`, `action`) is refused. The error names
the augment location, target path, target node kind and RFC 7950 Section 7.17.
This prevents the nil-map panic in `Entry.merge` on leaf targets and silent
merges into non-augmentable nodes. This guard is retained in
`internal/le/vendorpatch/patches/goyang-z-augment-target-kind.patch`.
<!-- source: vendor/github.com/openconfig/goyang/pkg/yang/entry.go -- Augment, isAugmentTarget, augmentTargetKind -->

`deviate add` refuses a singleton property already on its target, including
one added by an earlier deviation. Explicit statement presence is retained
separately from the value, so `config false`, `mandatory false`, `units ""`,
`min-elements 0` and `max-elements unbounded` each count as present. A child's
inherited config value does not count as its own statement. Adding a missing
property and replacing an existing one remain permitted. `type` is not admitted
by the Section 14 add grammar; a type change uses `deviate replace`.
This correction is retained in
`internal/le/vendorpatch/patches/goyang-deviate-add-presence.patch`. These
checks do not establish complete deviation support; replace-presence and
delete keyword/value matching remain outside their proof.
<!-- source: vendor/github.com/openconfig/goyang/pkg/yang/entry.go -- deviationPresenceFor, checkDeviationAdd, ApplyDeviate -->

---

## 2. YANG Module Architecture

Ze's YANG modules fall into four categories. Understanding the distinction is essential
for knowing where to look and what each module controls.

| Category | Purpose | Contains | Example |
|----------|---------|----------|---------|
| **Type library** | Reusable type definitions | `typedef`, `grouping` | `ze-types.yang` |
| **Extensions** | Custom ze-specific behavior declarations | `extension` | `ze-extensions.yang` |
| **Config schemas** | Configuration tree structure (drives CLI autocomplete) | `container`, `list`, `leaf`, `augment` | `ze-bgp-conf.yang` |
| **API schemas** | RPC/command definitions for CLI and IPC | `rpc`, `notification`, `ze:command` | `ze-bgp-api.yang`, `ze-*-cmd.yang` |

<!-- source: internal/component/config/yang/coreyang/ze-types.yang -- typedef, grouping definitions -->
<!-- source: internal/component/config/yang/coreyang/ze-extensions.yang -- extension declarations -->
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- config tree structure -->
<!-- source: internal/component/bgp/yang/ze-bgp-api.yang -- RPC definitions -->

### Type Library: `ze-types.yang`

Defines reusable types and groupings imported by other modules. Contains no tree nodes
(no containers, lists, or leaves). Think of it as a header file with type definitions
but no variables.

| Kind | Examples |
|------|----------|
| Typedefs | `ipv4-address`, `asn`, `port`, `prefix-ipv4`, `community`, `address-family`, `vlan-id` |
| Groupings | `route-attributes`, `peer-info`, `command-info`, `transaction-result` |

Other modules import it: `import ze-types { prefix zt; }` and reference its types:
`leaf as { type zt:asn; }`.

A typedef carries the operator's message on its own restriction, so every leaf
that uses it refuses in the same words. `zt:vlan-id` is a `uint16` with range
`1..4094` and an `error-message` that says IEEE 802.1Q reserves 0 and 4095. The
interface unit `vlan-id` leaf and the `vid` arguments of the interface commands
and RPCs use it ("Constraint error messages", in section 4).

<!-- source: internal/component/config/yang/coreyang/ze-types.yang -- typedef vlan-id -->
<!-- source: internal/component/config/yang/validator_schema_helpers.go -- LeafConstraintMessages -->
### Extensions: `ze-extensions.yang`

Defines ze-specific YANG extensions (RFC 7950 Section 7.19). These are annotations that
standard YANG tools ignore but ze interprets at runtime.

| Extension | Purpose | Argument |
|-----------|---------|----------|
| `ze:allow-unknown-fields` | Container accepts arbitrary key-value pairs | (none) |
| `ze:backend` | Restricts a node to named backends. Commit validates it and completion filters on it | space-separated backend names |
| `ze:bcrypt` | Leaf holds a one-way bcrypt hash. The commit hook hashes its `plaintext-<name>` sibling into it | (none) |
| `ze:command` | Marks a `config false` container as an executable CLI command | WireMethod string |
| `ze:config-template` | String leaf holds the text of a configuration template, with [placeholders](tokenizer.md#template-placeholders). A template cannot hold such a leaf. No shipped module uses the extension yet | (none) |
| `ze:method` | Declares the wire method of an rpc or notification that no command node points at: the plugin IPC protocol and the event stream | WireMethod string |
| `ze:rpc` | On a `ze:command` node, names the rpc that documents the command's input and output; the rpc is published under the node's wire method | `module:rpc-name` |
| `ze:cumulative` | Leaf-list accumulates values from the bgp, group and peer levels instead of the most specific level replacing them | (none) |
| `ze:decorate` | Attaches a registered display-time decorator to a leaf | decorator name |
| `ze:display-key` | Names the leaf the web interface shows for a keyless list entry | (none) |
| `ze:ensure-exists` | Marks a command container as a resource checkpoint. Each descendant command ensures the resource exists | WireMethod of the rollback handler |
| `ze:ephemeral` | Node is validated and completed but never written to the config file | (none) |
| `ze:filter` | Marks a list under the top-level `policy` root as a named filter type. `policy.BuildRegistry` discovers the filter types from this marker, so a list without it (policy routing's `route`) is never taken for one | (none) |
| `ze:first-pass` | Marks a configuration subtree parsed during the first pass before external plugins start. External modules may augment siblings of a nested first-pass subtree | (none) |
| `ze:flatten` | Serializes a container's children with the container name as a leading keyword | (none) |
| `ze:help` | Declares the one-line SUMMARY of a command node, an rpc, a config node, or an enum value. The `description` statement beside it declares the long explanation | one sentence, one line |
| `ze:hidden` | Hides a node from the annotated and blame views and from the web editor. On a command or grouping, hides that path and its descendants from help and completion while full-path dispatch remains available. The file form (`Serialize`, written by `ze config fmt` and `ze config migrate`) and the set form still print a configured hidden node, so writing a config never deletes it | `true` or `false` |
| `ze:inherit` | Says whether a command takes the leaves its ancestor containers declare | `none` |
| `ze:key-type` | Key type for inline-list nodes | type name |
| `ze:keyword-only` | Marks a command's leaf as given only after its own keyword: a word no keyword introduced is never read as its value, and the usage line writes the keyword in front of the value. The `content` payload leaves carry it (`docs/architecture/api/commands.md`, "Every route validates") | (none) |
| `ze:listener` | Marks a list entry as a network listener endpoint, for port-conflict detection at parse time | (none) |
| `ze:modifier` | Marks a `config false` container as a trailing argument group of its parent command. `one-of` declares no leaf: it wraps sibling groups, the operator types exactly one of them, and the usage line renders them as a required alternation `(a <value>\|b <value>)`. The wrapper's own name is never typed, completed or listed | `once`, `repeat`, `required`, `choice`, `one-of` |
| `ze:no-override` | List that no configuration override can name, as a whole or one entry at a time. The schema records the mark (`ListNode.NoOverride`). An environment variable for the list is ignored with a warning, and an option for it is refused (`docs/architecture/config/environment.md`, "Lists that only the configuration can hold"). No shipped module uses the extension yet | (none) |
| `ze:ordered` | The node is an ordered sequence, not a set. On a leaf-list, duplicates are meaningful (AS_PATH prepends, MPLS label stacks). On a list or a `ze:syntax "flex"` container, an entry written under a key the node already holds is another entry: the list does not refuse it as a duplicate key, and each nameless block of the flex container is an entry of its own (`docs/architecture/config/syntax.md`, "Entries written under one key") | (none) |
| `ze:os` | Restricts a node to one operating system. The schema drops the node elsewhere, and records its name on the parent, so the parser refuses it as a node of that OS (`NodeOfAnotherOSError`, reported by `ze config validate` under the host-verdict code `config-node-other-os`) rather than as an unknown field. The build still converts the pruned node and keeps it on the parent, so `Schema.LookupDeclared` answers what the module declares about it, such as its defaults, on every host; `Lookup` and the parsers never reach it | GOOS value |
| `ze:positional-only` | Marks a required command leaf as one value in a fixed sequence after the command path, in declaration order; leaf names identify fields in structured requests while the CLI consumes only their values | (none) |
| `ze:rest-of-line` | Marks a command's string leaf as taking every word left on the line, with no word in it read as a keyword. At most one leaf per command, declared last. Every command whose handler takes free text, or a line in a grammar of its own, declares it, because the dispatcher refuses a word left past the declared grammar; the handler reads the leaf, never the raw tokens. Where the command names an rpc (`ze:rpc`) whose input declares the same argument, as the help and complete commands of `system command`, `plugin command` and `show command` do, that input leaf carries the rest-of-line leaf's name, so the command parameters REST and MCP publish (`buildParamMeta`, from the command's leaves) and the rpc documentation `ze help ai` and `ze yang doc` print (from the rpc's input) name one parameter (`docs/architecture/api/commands.md`, "Every route validates") | (none) |
| `ze:refinable` | Written inside an `extension` statement: a `refine` may replace that extension on the nodes a `uses` copies. `ze:help`, `ze:validate`, `ze:decorate`, `ze:hidden` and `ze:sensitive` carry it. A refine of any other extension is refused | (none) |
| `ze:related` | workbench: declares an operator tool descriptor on a config node | descriptor string |
| `ze:reference` | Leaf, leaf-list, or typedef names a configured entry that no leafref path can express. The argument names a source a component registers with `yang.RegisterReferenceSource` or `yang.RegisterContextReferenceSource` (which receives `yang.ReferenceContext`: the leaf's extensions, sibling values, key status, and left-out startup definitions); the source answers, as a `yang.ReferenceAnswer`, the names offered at the leaf's position, optionally a `Check` that judges a value, and optionally an `EmptyList` refusal for a present leaf-list with no members. A `ze:reference` declared on a typedef applies to every leaf or union branch deriving from that typedef (including external modules); a leaf carrying one reference while its type carries another is refused at schema build. Editor completion offers those names beside the choices of other union branches (`Validator.ReferenceInstances`). Commit (`Validator.ValidateReferences`) refuses a value the `Check` refuses, with its message, or, with no `Check`, any value not among the names, naming the leaf, the value and the configured choices. A `Check` MUST accept every name offered; it exists for an owner that accepts spellings it does not offer, such as a qualified `prefix-list:NAME` or an external plugin's `<plugin>:<filter>` (the `policy-filter` source, `internal/component/policy/reference_source.go`). A source no component registered refuses every value, so `ze start` refuses a module that names one ("Joining a module that no `init()` registered", below). The owner of the names learns which of them the configuration names from `Validator.ReferenceSourceValues`, which answers each value that selects the source, whichever module declares it, so the owner never lists the modules that refer to it (the `authz-profile` source, `internal/component/authz/profile_reference.go`, whose names include the built-in profiles no configuration defines, and `extractAuthzConfig` in `internal/component/config/infra/authz.go`). Use a standard `leafref` wherever a path fits, and `ze:reference` where the names include entries the configuration does not hold | source name |
| `ze:replace-whole` | Marks a container, list, or leaf-list whose value replaces the inherited value wholesale during config inheritance instead of deep-merging key by key | (none) |
| `ze:required` | Field must hold a value after config inheritance resolves | path |
| `ze:route-attributes` | Node accepts standard BGP route attributes | (none) |
| `ze:row-codec` | A keyed list can declare a compact grammar. Its registered parser maps the words after the key to YANG children. The printer checks that the compact form reads back to the same entry before using it. See [NLRI grammar](syntax.md#nlri-grammar). | Codec name, for example `bgp-nlri` |
| `ze:sensitive` | Leaf holds sensitive data. Display obfuscates it with JunOS-compatible `$9$` encoding, which `ze secret decode` reverses offline (`docs/guide/command-reference.md`, "ze secret"). Every parser (hierarchical, set, set-meta, inline list entries) decodes a `$9$` value and keeps the text it read (`decodeSecretLeaf`, `Tree.SetStoredSecret`). Every printer (`Serialize`, `SerializeSet`, `SerializeSetWithMeta`, so `ze config fmt`, `ze config migrate` and the editor) prints that text back while it decodes to the value held, and encodes a key given in clear once, keeping that encoding as the stored text (`encodedForPrint` in `config/secret_text.go`). `SerializeSetWithMeta` also writes every session entry of such a leaf in the `$9$` form, the `^previous` key included and a value one session set that another deleted (`encodeSecretMeta`), and the set-meta parser decodes both fields back. gNMI Get, Subscribe and the Set echo answer it in the `$9$` form too (`EncodeSecrets`, `SecretValueAtPath`), and `Editor.SetValue` decodes a `$9$` value a client sends and keeps its text. A mask placeholder prints as itself | (none) |
| `ze:suggest` | Field appears in a creation dialog with its inherited default. The entry is created without it | path |
| `ze:syntax` | Config parser syntax mode (flex, freeform, inline-list) | mode name |
| `ze:task-support` | MCP task-support level for a command | `required`, `optional`, `forbidden` |
| `ze:ui-csp` | CSP directive advertised in `_meta.ui.csp` | policy string |
| `ze:ui-permissions` | MCP App permission capabilities advertised in `_meta.ui.permissions` | space-separated capabilities |
| `ze:ui-resource` | Associates an embedded MCP App UI bundle with a command group | path under `internal/component/mcp/ui/` |
| `ze:validate` | References a Go validator function for runtime validation and completion | function name |

The table is complete: it holds every extension the module declares, in name
order. An extension that is absent here is a defect of this page.

The data-plane reference lists backend restrictions for every operating
system. Its generator builds a separate schema that keeps all `ze:os`
nodes, even a restricted child inside a restricted parent. The parser
continues to use the cached schema for the host.
<!-- source: internal/component/config/yang_schema.go -- YANGSchemaForDocumentation, yangToNode, YANGSchema -->
<!-- source: internal/le/doc/yangcontract/dataplane_page.go -- RenderDataPlanePage -->

The loader refuses an extension statement that nothing declares. goyang keeps
any `prefix:keyword` statement it does not know, and Ze's readers match an
extension by its keyword, so a misspelled `ze:comand` or `ze:hepl` would load
and the feature it names would be absent with no error. `Loader.Resolve`
therefore walks every statement of every loaded module and resolves each
prefix through the module's own `prefix` (a submodule's `belongs-to`) and
`import` statements. A prefix that resolves to no loaded module is refused,
and so is a keyword that the module behind the prefix, or a submodule it
includes, does not declare with an `extension` statement. The allowed set is
those declarations, so a module that declares its own extension, as
`ze-traffic-control-conf` does, needs no change here. Each refusal wraps
`ErrUndeclaredExtension` and names the module, the file location and the
statement. The compiler returns this error with the other source failures, so the
daemon, the CLI and the `./le` tools all refuse the same schema. These callers return the error with
its cause and never work from a missing schema: an SSH session and the config
editor refuse to build their completion tree, `ze help ai` and the MCP
`ze_reference` tool fail, `ze yang` fails, interface-name validation fails
rather than accept a reserved CLI keyword, and authorization profile
extraction fails at daemon start and on reload instead of checking match
entries against an empty command set. The API and MCP command metadata
(`commandMetaSource`) caches the error with the metadata and returns it on
every call: REST and gRPC answer an internal error naming the cause, and MCP
`tools/list` and `tools/call` answer a JSON-RPC internal error. The `ze cli` <!-- doc-links: ignore (JSON-RPC method name, not a path) -->
client builds its YANG state on first use, never at package init, and caches
the error with it: every accessor returns it, so `ze` help, usage, the menu,
verb dispatch, shell completion and the command catalog report the cause and
exit 1, and `IsDeclaredCommand` returns it rather than `false`, so the
local-handler lookup refuses the match instead of serving a handler that
shadows a declared command.

The same two callers refuse the structures below, which RFC 7950 forbids and
goyang accepts, and the three built-in types whose values Ze cannot check. Each
refusal names the module, the file location and the fault.

| Structure refused | RFC 7950 | Why goyang misses it | Error |
|-------------------|----------|----------------------|-------|
| A `grouping` that references itself directly or indirectly through `uses` or nested `grouping` statements across modules or submodules. Checked in memory before `Modules.Process` runs via iterative three-color DFS | 7.12 | `ToEntry` writes `entryCache` only on deferred return, so any grouping cycle overflows the goroutine stack | `ErrCyclicGrouping` |
| An `identity` whose `base` chain reaches itself directly or indirectly across modules or submodules. Checked in memory before `Modules.Process` runs via iterative three-color DFS | 7.18.2 | `addChildren` recurses over derived identities and never tracks visited nodes, so any identity cycle overflows the goroutine stack | `ErrCyclicIdentity` |
| An `augment` (top-level, cross-module, chained, uses-expanded or uses-local) whose target is a `leaf`, `leaf-list`, `anydata`, `anyxml`, `rpc` or `action` | 7.17 | `Entry.Augment` calls `target.merge` and never checks `target.Dir` or target kind, panicking on nil `Dir` for leaves and silently merging into other non-augmentable nodes. Guarded by `goyang-z-augment-target-kind.patch` | goyang augment error (`Loader.process`) |
| An `include` of a submodule whose `belongs-to` names a module other than the including module, or other than the module the including submodule belongs to | 7.2.2 | it finds an included submodule by its name alone and never reads its `belongs-to` | `ErrIncludeBelongsTo` |
| A `length` whose parts, in the order written, overlap or descend, with `min` and `max` read as the bounds of the type being restricted | 9.4.4 | it sorts and coalesces the parts before it checks them | `ErrLengthOrder` |
| An enumeration whose values break Section 9.6.4.2: a value outside int32, a value assigned twice, an enum with no value after one holding 2147483647 | 9.6.4.2 | it checks only an enumeration it resolves, and it resolves none in a grouping no schema node uses | `ErrEnumValue` |
| An `enum` in a restricted enumeration that the base type does not assign, or whose `value` differs from the base type's | 9.6.4, 9.6.4.2 | it builds the restricted values afresh and never compares them with the base | `ErrEnumRestriction` |
| A statement under an extension statement that is not a YANG keyword, that the block holding it does not admit, whose argument breaks its Section 14 argument rule, whose substatements break the counts or the alternatives of its rule's block, or that omits a block its rule requires | 7.19 | it keeps an extension statement as raw text | `ErrExtensionSubstatement` |
| A leafref whose path names no node, ends at a node that is not a leaf or leaf-list, puts a predicate on a node that is not a list or on a leaf that is not one of its keys, or whose `current()` expression reaches no leaf; a node name, at a step, a key predicate or a `current()` expression, whose prefix the module the path is written in (for a typedef, the module defining it, not the one using it; for a type a `deviate` gives the leaf, the deviating module) neither declares as its own nor imports, or whose prefix names a module other than the one holding the node. The first step of an absolute path, and of a relative path or `current()` expression that climbs to the root, is looked up at the top level of the module its prefix names, among all loaded modules, so a path may enter an imported module or a node another module augments; a prefixed first step its module's top level does not hold is looked up among every loaded module, so the refusal names the right prefix. An unprefixed first step is looked up at the top level of the module whose namespace the referring node is in, and only there: for a leaf another module augments in, that is the augmenting module, not the module holding the augment target (4.2.8). An unprefixed name, at any step, key predicate or `current()` expression, must name a node of that module (inside a grouping, the module using it). An absolute path through an augmented subtree names the owning module at each path segment. For example, `/sys:system/authz:authorization/authz:profile/authz:name` uses the prefix of `ze-system-conf` for the root and the prefix of `ze-authz-conf` for its subtree. A path read from the top level whose steps name no node, where another loaded module's top level holds them by their local names, is refused naming that prefixed path and every import to add. The accessible tree holds data nodes only, plus the operation the referring leaf is defined in (6.4.1): an rpc or a top-level notification is a child of the root, an action or a nested notification a child of the data node it is defined in (7.15.2), and its children are the parameters of the referring leaf's own input or output, or the notification's nodes. No other rpc, action or notification is reachable, and a step naming one is refused saying it is an rpc, action or notification outside the accessible tree; `../` passes through `input` and `output` as it does through choice and case, so from an action parameter `../` is the action and `../../` its container. Each copy of an rpc or action that a grouping use or a submodule include makes has its own input and output, parented to it, and so does an input or output an augment creates, so an augment or a deviation aimed at the parameters of one use of a grouped action changes that use only (7.17; goyang vendor patch `internal/le/vendorpatch/patches/goyang-entry-dup-rpc.patch`). A prefix refusal names the fix: the written module's own prefix, the prefix it imports the node's module under, the import to add, or, inside a grouping used in the node's module, the name with no prefix | 9.9.2, 6.4, 6.4.1 | it keeps the path as text and resolves nothing | `ErrLeafrefPath` |
| A config leafref with require-instance true whose referred leaf is state (a leaf under an rpc or action input or output, or a notification, is no configuration and may refer to state), and a chain of leafrefs that comes back to a leaf already in it | 9.9 | it never follows a path | `ErrLeafrefPath` |

The grammar under an extension is the RFC's own: `rfc7950.abnf`, embedded in
the package, is the Section 14 code component of `standards/rfc/full/rfc7950.txt`, and
`TestEmbeddedGrammarIsTheRFC7950Grammar` turns red if the two differ.
`parseYANGGrammar` parses every rule of it into an RFC 5234 expression and
reads each `<name>-stmt` rule into a production: its keyword, its argument
rule, whether its block is required (a bare `{`) or may be omitted (`stmtend`,
or `";" / "{" ... "}"`), and the expression its block holds. A keyword with
several rules has several productions: `deviate` four, `augment` two.

Each statement under an extension is resolved to a production chosen among
those its parent's block admits, the one whose argument rule its argument
matches. The parent's rule is the context, so `augment` under `uses` is
`uses-augment-stmt` and takes a descendant path, while `augment` in a
submodule body is `augment-stmt` and takes an absolute one, and each `deviate`
argument selects its own block. Directly under the extension usage the block
is `unknown-statement`'s, `*((yang-stmt / unknown-statement) optsep)`, which
admits every production.

The statement is then checked against its production. Its argument matches
the rule's checker; every argument rule has one, `uri-str` read as an RFC 3986
URI and `path-arg-str` as the Section 14 `path-arg`. Its substatements, read in
any order as the ABNF comment allows, must match the block: each repetition
bounds a count (`[x]` at most one, `*x` any, `1*x` at least one, a bare `x`
exactly one), and the counts together must form one reading of the block, so
`deviate not-supported` cannot sit beside `deviate add`, and a `type` holds
the restrictions of one alternative of `type-body-stmts` only. goyang records
no block for a statement with no substatement, so where an empty block would
match a rule that requires one (`refine-stmt` alone), the text the
statement's module was parsed from is read to tell `refine x;` from
`refine x {}`. The loader binds each text to the modules its parse added,
never to the file name, so two texts loaded under one name each answer for
their own modules. A module goyang read from disk itself, resolving an
import, has no bound text, and the question is refused rather than guessed.

The ABNF does not decide which alternative of `type-body-stmts` a base type
takes: the grammar accepts `type int8 { length "1"; }`, because
`string-restrictions` is one alternative, and binding restrictions to base
types is RFC 7950 Section 9's work, not Section 14's. Nor does it decide the
order of substatements, which its comment frees.

`min` and `max` in a `length` are the first and last bounds of the effective
length of the type being restricted, which goyang resolves through the whole
typedef chain, or 0 and 18446744073709551615 when no type in the chain carries
a length.

An enum's value is Ze's, never goyang's. `parseEnumAssignment`
(`internal/component/config/yang/compiler/enum_assignment.go`) reads the enum
statements of the root `type enumeration`: an enum with no `value` takes 0 when
it is the first, and otherwise one more than the highest value before it,
whatever its `if-feature`. goyang v1.6.3 started its count at 0 after a negative
value, assigning the enum after `enum p { value -5; }` 0 where the RFC assigns
-4, and refused `enum p { value -5; } enum q; enum r { value 0; }` as a conflict on 0.
Ze vendors upstream goyang with the fix proposed in openconfig/goyang#317
applied as a vendor patch (`internal/le/vendorpatch/patches/goyang-enum-negative.patch`,
`docs/contributing/patching-the-standard-library.md`), until a goyang release
holds it. goyang still numbers a restriction's enum statements afresh. A
restriction, however many typedefs down, keeps the root's values. Both checks
above, the schema node's enum list (`EnumNamesDeclared`) and a command
argument's (`argDefFor`) read that one assignment, and the two lists are in
value order. An enumeration in a grouping no schema node uses is still checked
for its values. A restricted enumeration that sits in such a grouping
is never resolved by goyang, restricts nothing, and is not checked. goyang
does resolve the type a `length` restricts in such a grouping, so its `min`
and `max` read the typedef's bounds there too; a `length` over a typedef that
goyang left unresolved and that names `min` or `max` is refused as unresolved
rather than checked against a guessed span.

<!-- source: internal/component/config/yang/compiler/loader.go -- Loader.process, Loader.checkExtensions -->
<!-- source: internal/component/config/yang/compiler/enum_assignment.go -- parseEnumAssignment, assignEnumValues -->
<!-- source: internal/component/config/yang/compiler/loader_structure.go -- checkPreProcess, checkStructure, moduleIncludeErrors, restrictedLengthSpan, resolveProduction, extensionSubstatementError -->
<!-- source: internal/component/config/yang/loader_reference.go -- Resolved.CheckReferences, representsConfig, leafrefTarget, checkPathKeys, checkQualification, topLevel, dataParent, newLinkedPathContext, missingStep -->
<!-- source: internal/component/config/yang/compiler/reference_path.go -- pathDefinition -->
<!-- source: internal/component/config/yang/compiled_reference_diagnostics.go -- prefixFix, rootStepsFix -->
<!-- source: internal/component/config/yang/compiler/loader_abnf.go -- parseYANGGrammar, rfc7950Grammar -->
<!-- source: internal/component/config/yang/compiler/loader_grammar.go -- argumentCheckers, checkURI, checkPathArg -->
<!-- source: internal/component/config/yang/compiler/loader_source.go -- statementHasBlock -->
<!-- source: internal/component/config/yang/compiler/loader.go -- sourcedModules.Parse, sourcedModules.source -->
<!-- source: cmd/ze/hub/command_meta.go -- commandMetaSource -->
<!-- source: internal/component/cli/client/main.go -- loadYANGState, buildYANGState -->
<!-- source: internal/component/cli/client/verb_tree.go -- IsDeclaredCommand -->
<!-- source: internal/component/command/local.go -- LookupLocal -->
<!-- source: cmd/ze/hub/session_factory.go -- buildCommandTree -->
<!-- source: internal/component/config/cli/cmd_edit.go -- buildEditorCommandTree -->
<!-- source: internal/component/aihelp/aihelp.go -- CLISubcommands, Build -->
<!-- source: internal/component/config/yang/cli/tree.go -- addCommandNodes -->
<!-- source: internal/component/config/infra/authz.go -- validateMatchEntries -->
<!-- source: internal/component/iface/validate.go -- loadReservedIfaceNames -->

<!-- source: internal/component/config/yang/coreyang/ze-extensions.yang -- all extension definitions -->

### Config Schemas: `ze-bgp-conf.yang` and siblings

Define the actual configuration tree that users interact with. These are the modules
the CLI completer walks to know what nodes are valid at each position.

Config schemas import `ze-types` for leaf types and `ze-extensions` for behavior annotations.

| Schema | Owns | Location |
|--------|------|----------|
| `ze-bgp-conf` | BGP configuration (peers, families, capabilities) | `component/bgp/yang/` |
| `ze-hub-conf` | Hub/environment settings | `component/hub/yang/` |
| `ze-system-conf` | System-level configuration | `component/config/system/yang/` |
| `ze-plugin-conf` | Plugin configuration | `component/plugin/yang/` |
| `ze-ssh-conf` | SSH listener configuration and user public-key augmentation | `component/ssh/yang/` |
| `ze-authz-conf` | Local user authentication and profile authorization configuration | `component/authz/yang/` |
| `ze-telemetry-conf` | Telemetry configuration | `component/telemetry/yang/` |
| Plugin schemas | Per-plugin config (GR, RPKI, role, hostname, etc.) | `component/bgp/plugins/<name>/yang/` |

**Shared BGP VRF grouping and sub-plugin classification (C-1=(a)).**
`ze-bgp-conf.yang` imports `ze-network-instance-conf` strictly one-way (never
the reverse, preserving `ze_bgp` compile-out under `./le arch tier check`),
factors per-instance BGP configuration into `grouping bgp-instance-config`
(keeping `as-notation`, `drain-on-shutdown`, and top-level `ze:related` on
top-level `container bgp` only, and reusing `grouping peer-fields` untouched),
and augments `/network-instance:network/network-instance:instance` with
`container bgp { uses bgp-instance-config; }`. The 21 BGP sub-plugin YANG
modules augmenting `/bgp:bgp` follow three classes with zero duplicated
declarations (`./le yang duplicates check`):

- **14 purely per-VRF modules** augment both `/bgp:bgp` and
  `/network/instance/*/bgp` via shared groupings: `adj_rib_in` (`grouping
  pre-policy-rib-config`), `filter_community` (`grouping community-sets`,
  `community-filter-fields`), `filter_irr`, `gr`, `hostname`, `llnh`, `role`,
  `softver`, and the 6 NLRI payload modules (`evpn`, `flowspec`, `mup`, `mvpn`,
  `srpolicy`, `vpls`).
- **3 split modules** reuse their per-VRF groupings under
  `/network/instance/*/bgp` while keeping router-global containers top-level
  only: `rib` (`grouping rib-settings` per-VRF; read-only `config false`
  `container rib` top-level only), `rpki` (`grouping rpki-peer-policy` per-VRF;
  `rpki-config` RTR servers top-level only), and `rs`
  (`rs-session-config`/`rs-behavior-config` per-VRF; `container route-server`
  worker knob top-level only).
- **4 router-global modules** stay under top-level `/bgp:bgp` only: `bmp`,
  `ls_export`, `epe`, and `healthcheck`.

`bus > endpoint > network-instance` in `ze-plugin-conf.yang` uses
`zt:network-instance-name` with `ze:reference "network-instance"`. Because `bus`
is parsed under `ze:first-pass` before `network { instance ... }`,
`parseSingleEndpointConfig` validates label syntax and refuses `internal`
pinning during first pass while `ValidateBusConfig` validates declared VRF
references on the full config tree.

<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- grouping bgp-instance-config, container bgp -->
<!-- source: internal/component/plugin/yang/ze-plugin-conf.yang -- leaf network-instance -->
<!-- source: internal/component/config/bus_validate.go -- ValidateBusConfig, parseSingleEndpointConfig -->
<!-- source: internal/component/hub/yang/ze-hub-conf.yang -- Hub/environment config -->

### API Schemas: `ze-bgp-api.yang` and `ze-*-cmd.yang`

Define RPCs (request/response operations) and the CLI command tree. The `-api.yang` modules
define RPC signatures. The `-cmd.yang` modules define the CLI navigation hierarchy using
`config false` containers with `ze:command` extensions. A command node's
`ze:rpc` statement names the rpc that documents its input and output, and the
rpc is published under that node's wire method: the rpc names no method of its
own, and no method is built from a module's file name. An rpc no node reaches
and a notification declare their wire method with `ze:method`. This includes
the plugin IPC protocol in `internal/core/ipc/yang/` and operations registered
by a subsystem, such as BGP source leases. The declaration publishes the exact
method a plugin sends without adding an operator command. An rpc that has
neither declaration is published under no name, and the command contract gate
refuses it.
<!-- source: internal/component/config/yang/rpc_publish.go -- PublishedRPCs -->
<!-- source: internal/core/ipc/yang/ze-plugin-engine.yang -- select-routes, cancel-request -->
<!-- source: internal/component/bgp/yang/ze-bgp-api.yang -- source-lease -->

| Schema | Purpose | Location |
|--------|---------|----------|
| `ze-bgp-api` | BGP peer/route/cache RPCs | `component/bgp/yang/` |
| `ze-rib-api` | RIB query RPCs | `component/bgp/plugins/rib/yang/` |
| `ze-*-cmd` | CLI command tree nodes | Component and plugin `yang/` directories |

---

> **See also:** [Config Transaction Protocol](transaction-protocol.md) for the bus-based
> verify/apply/rollback lifecycle that config changes go through after validation.

---

## 3. Module Loading

`go generate ./internal/component/config/yang` compiles the built-in modules.
The generator resolves imports and includes, runs the source checks, emits
typed declarations, links the full set, and checks the same lowering used by
the daemon. It prepares every output before writing and publishes
`compiled-sources.json` last. The manifest records the generator format and
SHA-256 hashes of the YANG files, including submodules, the compiler inputs,
and the generated Go.

The generated Go and manifest are an ignored local cache. The first
supported build generates them from the checkout. Later builds verify the
hashes and reuse the files while they match. A build regenerates after a
source change. Invalid YANG stops the build before Go compiles the daemon and
leaves the previous files and hashes intact. CI also compares the local cache
with the generator's output.
<!-- source: internal/le/yang/glue/cache.go -- EnsureCompiled -->
<!-- source: internal/le/yang/glue/compiled.go -- WriteCompiled, CheckCompiled -->
<!-- source: internal/le/yang/glue/compiled_manifest.go -- CheckDaemonYANGInputs -->

The native glue commands run the generator from the checkout they read. The
launcher defers these actions while its selected build still uses the older
cache format. The build and runtime share BGP and route-server participant
declarations so the generator checks their `bus` grafts before publishing.
<!-- source: internal/le/yang/glue/generator_process.go -- runCheckoutGenerator -->
<!-- source: internal/le/yang/glue/builtin_participants.go -- builtinBusParticipantTargets -->
<!-- source: internal/core/bgp/busparticipant/declarations.go -- Peers, RouteServer -->

A built-in module's Go package registers its immutable `model.Module` at
initialization. Generated blank imports link the packages holding its YANG
dependencies. The foundation modules `ze-extensions` and `ze-types` come
from `coreyang`. On first use, `DefaultLoader` links the selected built-in
set, adds the bus participant grafts for those modules, and shares the
immutable `Resolved`. `--plugin` selects a built-in plugin to start. Its
registered schema is already in the linked set.

`Resolved.ModuleRoot` returns a cursor over the linked declarations.
Readers use those declarations for definition order, types, completion,
command metadata and validation. Config and validator caches key on the
same `Resolved`. The original module text is available for `ze schema show`
and for compiling an external module whose import closure needs it.
<!-- source: internal/component/config/yang/register.go -- RegisterCompiledModule, RegisteredCompiledModules, ModuleRegistrar -->
<!-- source: internal/component/config/yang/default.go -- DefaultLoader, LinkRegisteredModules -->
<!-- source: internal/component/config/yang/cursor.go -- Resolved.ModuleRoot, Cursor.DefinitionChildren -->
<!-- source: internal/component/config/yang_schema.go -- YANGSchema, YANGValidator, resolvedCache -->

`BenchmarkSchemaBuildStages` measures a fresh registered link, schema
lowering, and validator lookup. It also exposes the source compiler's stages
for comparison with revisions that compiled the built-ins at startup.
<!-- source: internal/component/plugin/all/schema_build_bench_test.go -- BenchmarkSchemaBuildStages -->

### Joining a module that no `init()` registered

An external plugin sends its YANG source in the Stage 1 declaration. Live
boot and offline declare mode compile those declarations through the same
config entry points. The compiler loads the external sources and the
built-in texts needed by their transitive imports and includes. The
extension, pattern and structure checks judge the external modules. The
built-in dependencies already passed those checks during generation.

`yang.Join` links the compiled external modules with the built-in set.
A leafref can reach a node in a module the writer imports, including a
node another module augments. The linked check also sees changes outside
the source closure. An external deviation that removes the target of a
built-in leafref is refused after linking. The same link resolves derived
identities and installs participant grafts before deviations apply.

Boot's `joinDeclaredPlugins` holds each plugin at Stage 1 until config has
compiled and linked the declarations. Config lowers the candidate with the
same rules as the built-in set before publishing it. If any step refuses
the candidate, the shared schema stays in place. With no external
declarations, boot uses the shared built-in schema directly.
<!-- source: cmd/ze/hub/declared_plugins.go -- joinDeclaredPlugins -->
<!-- source: internal/component/config/yang/compiler/external.go -- CompileExternal -->
<!-- source: internal/component/config/yang/join.go -- Join -->
<!-- source: internal/component/config/yang_schema.go -- JoinExternalModules, PublishExternalModules -->

The join refuses each case below, and nothing is dropped in silence:

| Case | The refusal names |
|------|-------------------|
| The text does not parse or resolve | The plugin, the module and the loader's error with its location; of several modules, the first an error belongs to |
| The text holds no module, several modules, or a submodule | The plugin |
| The declared module name or namespace differs from the text | The plugin and both values |
| The module name is held by a compiled-in module, at any revision, or by an earlier external module | The plugin, the module and the holder |
| The namespace is held the same way | The plugin and both modules |
| The module declares definitions no reader of ze takes: its name does not end in `-conf`, it augments nothing, it is not a `-cmd` module whose `config false` nodes carry a `ze:command` or a `ze:help`, it holds no rpc, and no other module of the set imports it. The compiled-in set is held to the same rule (`TestNoShippedModuleAddsNothing`) | The plugin, the module and the naming rule |
| The module declares no statement at all (a header, imports and revisions only) and no other module of the set imports it. The compiled-in set is held to ship none (`EmptyModuleNames`, `TestNoShippedModuleAddsNothing`) | The plugin, the module, and the fix that drops it from the declaration |
| A `ze:command` on a path, or a wire method, another module already declares | The plugin, the module, the path or method, and the holder |
| A `ze:rpc` or wire method `PublishedRPCs` refuses over the joined set and not over the compiled-in one, or a `ze:rpc` naming a module no module is | The plugin and the pointer |
| A top-level node of an external `-conf` module is already defined by a `-conf` module | The plugin, the node, the module that defines it and the `augment` to write |
| The module names a `ze:validate` function or a `ze:reference` source the daemon does not hold | The plugin, the module, the extension, the name and the schema path |

goyang keys a module by name and revision, so it accepts a second revision of
a held name as another module; the join compares names itself.

Each configuration node has one owner. The same ownership check refuses
a duplicate config root in the compiled-in set or when joining an external
module. The refusal names the node, both modules and the declaration that
would extend the owner. To extend a container or list, import its owning
module and use `augment`.

Choice and case nodes share their enclosing container or list's configuration
namespace. If an augment adds a name that already exists there, the linker
reports both modules and the effective parent path.
<!-- source: internal/component/config/yang/link_config_children.go -- pendingGraft.checkEffectiveConfigChildren -->

| Shared config path | Owner | Prefix |
|--------------------|-------|--------|
| `system` | `ze-system-conf` | `sys` |
| `system/authentication` | `ze-authz-conf` | `authz` |
| `environment` | `ze-hub-conf` | `hub` |
| `environment/api-server` | `ze-api-conf` | `api` |
| `interface` | `ze-iface-conf` | `iface` |
| `l2tp` and `l2tp/auth` | `ze-l2tp-conf` | `l2tp` |
| `service` | `ze-service-conf` | `svc` |

<!-- source: internal/component/config/yang/root_ownership.go -- RefuseRedefinedRoots, refuseRedefinedRoots -->
<!-- source: internal/component/config/yang_schema.go -- schemaFromResolved -->
<!-- source: internal/component/config/yang/join.go -- Join -->

The registration check reads each extension's own registry: the
`ValidatorRegistry` for `ze:validate` and the sources `RegisterReferenceSource`
holds for `ze:reference`. It walks the joined entry trees and judges the
entries an external module wrote, so a leaf augmented into a compiled-in
container is judged too. Two registries cannot be reached from `config/yang`
and are not judged by the join: the display decorators of `ze:decorate`
(`internal/component/web`) and the backends of `ze:backend` (each component's
`RegisterBackend`).

The rule for `ze:validate` and `ze:reference` is one rule on both sides: a
name ze does not hold refuses the start. One judge (`unheldName`) reads both
registries. For an external module the join refuses it, naming the plugin. For
a compiled-in module `ze start` refuses before the first pass
(`refuseWronglyBuilt`, `RefuseUnheldCompiledRegistrations`). That refusal
names the module, the extension, the name and the schema path, says this ze
was built wrong and the config is not at fault, and is recorded under
`doctor-build-registration-unheld`. Every Ze package registers its names from
`init()`, and a gated module's names are registered under the same gate, so a
shipped ze holds them all. `TestCompiledModulesNameOnlyHeldRegistrations`
(`plugin/all`) judges the shipped set under the tags of its run. A process
that is not a daemon (a local command, or a test binary that links a module
without the package registering its names) does not refuse when it builds the
value validator. `validatorFromResolved` logs each unheld name under the same
code: a leaf whose function is absent is not validated there, and one whose
source is absent refuses every value.
<!-- source: internal/component/config/yang/registration_held.go -- unheldName, RefuseUnheldCompiledRegistrations -->
<!-- source: cmd/ze/hub/build_registrations.go -- refuseWronglyBuilt -->
<!-- test: internal/component/plugin/all/registrations_held_test.go TestCompiledModulesNameOnlyHeldRegistrations -->

The schema and the validator of a joined set are built by the functions that
build them for the compiled-in set (`schemaFromResolved`,
`validatorFromResolved`), so a range or a pattern of an external module
refuses a value as a compiled-in one does. The same conversion orders every
block's children in YANG definition order, a joined module's augments
included, by the rule `docs/architecture/config/syntax.md` states in "Child
order".
<!-- source: internal/component/config/yang/join.go -- Join, ExternalModule, refuseIdleModules, refuseUnheldRegistrations -->
<!-- source: internal/component/config/yang_schema.go -- JoinExternalModules, newValidatorRegistry, schemaFromResolved, validatorFromResolved -->
<!-- source: internal/component/config/yang/join_test.go -- TestJoinWithNoExternalModuleAnswersTheCompiledSet, TestJoinRefusesModuleNameClash, TestJoinRefusesTopLevelRedefinition -->

### Publishing the joined set to the whole process

The join answers a candidate to its caller. `config.PublishExternalModules`
prepares that candidate by compiling, linking and lowering it. The runtime
publication puts the accepted `Resolved` into the shared cache, so subsequent
readers see the same immutable set.

| Call | What happens |
|------|--------------|
| The join refuses a module | Nothing is published. The join's error comes back unchanged, `DefaultLoader` keeps answering the compiled-in set, and a later publish is still possible |
| No external module | Nothing is joined or resolved, and `DefaultLoader` answers the `Resolved` it answered before. The process's set is recorded as holding no external module |
| A second call with the same modules, in any order | Nothing changes |
| A second call with other modules | Refused with an operator error whose fix is the restart of `ze`, naming each plugin whose declaration differs |

The set is published at most once per process because a plugin, and so its
module, changes only when `ze` restarts. `yang.PublishedExternalModules`
answers the published modules and whether a publish happened, and
`yang.PublishedModule` compares one declaration (plugin, module name,
namespace and text) with the published set: not yet published, published,
changed, or no module of that plugin.

A refused join at boot is logged and raised as `doctor-plugin-schema-refused`
and ends the start (`pluginserver.ReportRefusedSchema`). A declared plugin of
which boot holds no schema is reported as `doctor-plugin-schema-undeclared`
(`docs/architecture/hub-architecture.md`, "What the daemon does at start").

The schema CLI reads the published set and never a plugin. Inside a running
daemon `buildSchemaRegistry` registers each published module beside the
compiled-in ones, so `show schema list` lists an external plugin's module
with the config roots it wants. The daemon serves no `show schema show`: the
text of one module is printed by the local `ze schema show <module>` alone,
which holds compiled-in modules only when no daemon published a set. With no
daemon the published set is empty, and a `--plugin` that names
an external program is not started: `ze schema` answers the compiled-in
modules and says on stderr that the plugin's module is not available with no
running ze, with `ze cli` as the fix: its why names `show schema list` and
`show yang tree config`, typed in that session. The earlier run of the program with
`--yang` is deleted; `--yang` remains a flag of Ze's own plugin CLI
(`ze plugin <name> --yang`), which prints a module compiled into `ze` and
starts no program. `show yang` reads `yang.DefaultLoader`, so inside the daemon
it answers the published set by itself: `show yang tree config` shows the
nodes of an external plugin's module, with their types and descriptions.
`ze cli -c` answers both commands in its own process, so the daemon's answer
is read in a `ze cli` session or over SSH.
<!-- source: internal/component/config/schema/cli/main.go -- buildSchemaRegistry, registerPublishedYANG, externalNotShown, commandLineRegistry -->
<!-- source: internal/test/fixture/ui_fixture_external_yang_session.go -- externalYANGDaemonSchema -->
<!-- source: internal/component/config/schema/cli/external_plugin_test.go -- TestSchemaRegistryStartsNoExternalProgram, TestSchemaRegistryHoldsPublishedExternalModule, TestExternalNotShownNamesThePluginAndTheFix -->

A plugin the daemon starts again, after it ended or by `request plugin
restart`, sends its Stage 1 declaration again, and the `schema-unchanged`
entry of the Stage 1 table compares it with that set (`refuseChangedSchema`).
The same list of modules (config, command and rpc modules alike), or none
where the plugin declared none, lets the restart proceed. A module whose text,
name or namespace differs from the one published under its name, a module the
plugin did not declare when ze started, a published module it no longer
declares, or no module where it declared some refuses the plugin at Stage 1
with an operator error that names the first difference and whose fix is the
restart of `ze`. The refusal is
logged and raised as the warning `doctor-plugin-schema-changed`, the published
set is not written, and the config under the plugin's root stays loaded. The
first Stage 1 of a plugin takes the same check, with the declaration boot
published. A plugin compiled into `ze` is not compared.
<!-- source: internal/component/plugin/stage1/stage1_schema.go -- RefuseChangedSchema, SchemaDifference, ModuleDifference -->
<!-- source: internal/component/plugin/stage1/stage1_checks.go -- stage1Checks -->
<!-- source: internal/component/plugin/stage1/stage1_schema_test.go -- TestStage1RefusesChangedDeclaration, TestStage1AcceptsUnchangedDeclaration -->
<!-- source: internal/component/plugin/server/stage1_live_test.go -- TestOnRegistrationRefusesChangedSchema -->

A `Resolved` is immutable, so a reader that already holds one keeps the set it
took, and a reader that asks after the publish gets the joined set. The swap
runs under the lock `DefaultLoader` reads under: a concurrent caller gets the
set before the publish or the set after it. `config.YANGSchema` and
`config.YANGValidator` are keyed on the `Resolved` (`resolvedCache`), so they
build once more for the joined set and follow the publish by themselves. With
no external module they build nothing twice.

A value built from the module set and kept longer than one call follows the
publish in one of the ways below, and none can answer from the earlier set in
silence:

| Value | How it follows the publish |
|-------|----------------------------|
| `config.YANGSchema`, `config.YANGValidator` | Keyed on the `Resolved` `DefaultLoader` answers |
| The `cli/client` YANG state (`loadYANGState`) and the headless harness's command tree (`headlessCommandTree`) | Keyed on the `Resolved`: `ze` builds the first one to route its own command line, before the daemon publishes |
| The command model: the argument definitions, the declared command paths and the modifier-group claims (`SeedCommandModel`, `commandArgDefs`, `commandDeclared`, `commandModifierClaims`) | Each one already built is built again by the publish, because any route that judges a line may have built it first. The daemon seeds all three together from one command tree (`SeedCommandModel` in `NewServer`), and `ResetPublishedModulesForTest` puts all three back as it found them |
| The completer's value schema (`Completer.valueSchema`) | Built from the `Resolved` the completer took at `NewCompleter`, so a completer always judges with the set it completes from |
| The plugin server's command maps (`pluginserver.NewServer`), the gNMI server's config schema and model list (`gnmi.NewServer`), the reserved interface names (`iface.ValidateIfaceName`) | Built once for the life of the process, after the publish. Each records itself with `yang.KeepsModuleSet` before it reads the set, and a publish that would change the set after one of them is refused, naming it |
| The hub's command metadata (`commandMetaSource`) | Built once, from a plugin server, so it exists only after `NewServer` |

The process therefore publishes before it parses the full config and before it
builds its plugin server. A publish that comes after a recorded value is a Ze
defect in the order of the start, and the refusal says so.
<!-- source: internal/component/config/yang/publish.go -- PublishExternalModules, swapModuleSet, PublishedExternalModules, PublishedModule, ModulePublication, KeepsModuleSet, refuseKeptModuleSet, republishRefusal, rebuildCommandArgDefs, ResetPublishedModulesForTest -->
<!-- source: internal/component/config/yang/command_argdefs.go -- SeedCommandModel, heldCommandModel, installCommandModel, commandArgDefs, commandDeclared, commandModifierClaims -->
<!-- source: internal/component/config/yang/default.go -- DefaultLoader, moduleSetLocked -->
<!-- source: internal/component/config/yang_schema.go -- PublishExternalModules, JoinExternalModules, resolvedCache -->
<!-- source: internal/component/config/yang/publish_test.go -- TestPublishMakesDefaultLoaderAnswerTheJoinedSet, TestPublishSameModulesTwiceChangesNothing, TestPublishOtherModulesIsRefusedNamingTheRestart, TestPublishRefusedModulePublishesNothing, TestPublishNoModuleResolvesNothing, TestPublishRefusesAfterAKeeperReadTheSet, TestPublishRebuildsCommandArgDefs -->
<!-- source: internal/component/config/publish_schema_test.go -- TestPublishedSetReachesSchemaCaches, TestPublishWithNoExternalModuleKeepsTheSharedSet -->
<!-- source: internal/component/cli/client/main.go -- loadYANGState, yangStateMemo -->
<!-- source: internal/component/cli/testing/headless.go -- headlessCommandTree, headlessTreeMemo -->
<!-- source: internal/component/cli/completer_validate.go -- Completer.valueSchema -->
<!-- source: internal/component/plugin/server/server.go -- NewServer, moduleSetKeeperName -->
<!-- source: internal/component/gnmi/server.go -- NewServer, moduleSetKeeperName -->
<!-- source: internal/component/iface/validate.go -- ValidateIfaceName, reservedIfaceNamesKeeper -->
<!-- source: cmd/ze/hub/command_meta.go -- commandMetaSource -->

### Who publishes: boot, and a command with no daemon

The daemon and offline config commands publish external schemas once in
their own processes. Offline config commands read Stage 1 declarations in
query mode. The plugin exits after supplying its declaration.

Both paths supply the explicit `wants-config` requests to
`config.PublishExternalDeclarations`. During the join, Ze records the
declaring endpoint of each external module. When two plugins augment the
same container, the module of the leaf tells Ze which endpoint owns a
failed reference, even if a list stores that leaf only as its key.
Before publication, Ze builds a projection plan for each endpoint with
projected leaves. Omitting the enclosing root from the request refuses
the declaration and names the path and root. The same check runs on
restart. The plans belong to the linked schema, so a reader that keeps
that schema also keeps its plans. A plan's read dependencies grant no
ownership and do not change the declared requests.

Offline validation uses the same candidate for reference checks and for
the host projections on all queried endpoints. For example, a change to
the membership of a referenced group is visible to the projection even
when the plugin's own section is unchanged. No callback runs.
<!-- source: internal/component/config/yang/projection.go -- WithProjections, CheckRoots, ValidateProjections -->
<!-- source: internal/component/config/yang/validator_instance.go -- appendError -->
<!-- source: internal/component/config/validate_sections.go -- validateCustomSectionsSchema -->

| Process | The module set it parses against | Caller |
|---------|----------------------------------|--------|
| The daemon, at `ze start` | The compiled-in set joined to the module of each declared external plugin, read from its live Stage 1 declaration | `joinDeclaredPlugins` in `cmd/ze/hub` |
| A command that parses a config with no daemon | The compiled-in set joined to each external module returned by its declaration query | `config.SchemaWithDeclaredPlugins`, and `config.PublishDeclaredSchemas` for a caller that parses through `ReadConfig` or `ParseTreeForValidation` |

`config.SchemaWithDeclaredPlugins` is the one step every such command calls in
place of `config.YANGSchema`, before it parses. It takes the first pass of each
config it is given and reads the declarations of its external plugins. It
publishes the joined schema and answers it to the parser. Inspection
commands can continue after a declaration query fails.

| Case | What the step does |
|------|--------------------|
| No config declares an external plugin | The schema is the compiled-in one, and the process's set is recorded as holding no external module |
| A declaration query and join succeed | The full parser checks config under the returned roots. |
| A required declaration query or join fails | The command returns the declaration or schema diagnostic. |
| An inspection command cannot read a declaration and the parser refuses an unknown field | The diagnostic names the field and any declared plugins whose schemas are unavailable. |
| A second call in one process | Answers the same as the first |
| The process's module set is already fixed (`yang.ModuleSetFixed`: it published, or it built a value that keeps the set, as a running daemon does) | Publishes nothing. A declared plugin whose module the process holds is not listed, and its section parses. A declared plugin the process holds no module of is named beside the refusal of an unknown name, with the restart of `ze` as the fix, unless the daemon started it with that same declaration and it declared no module: boot records what each started plugin declared (`config.RecordStartedPlugins`, from `startedPlugins` in `cmd/ze/hub`), and a plugin that defines no section explains no refused name. A plugin that gave no declaration at boot, one the daemon did not start, and one declared with another `run` line or leaf are still named |
| A config the first pass refuses | Declares nothing to the step. The caller's full parse refuses the same block |

### `ze config validate` asks the running Ze first

A running Ze holds the schema of the external plugins it started with, so it
can judge a section this process cannot. `ze config validate <file>` therefore
asks it first, for a config that declares an external plugin this process
holds no schema of (`judgeConfig`). It takes the walk the local `ze doctor`
takes (`sshclient.ReachDaemon`: the daemon's address, a probe of its listener,
the stored credential with no prompt) and sends
`show config supplied validation content <base64> name <label>`: the file's
bytes, not its path, and the file's base name as the label the daemon's own
messages use. The label is left out when the daemon would refuse it (standard
input, a name with a control character, a name that starts with a dash), and
the daemon then uses `supplied.conf`. The daemon reads a file a caller names only from its own config
directories (`command.CallerPath`), never from the operator's working
directory, so a path would be refused for the usual case. The daemon's verdict
is drawn by the local renderer, so the text and the exit codes (0 valid, 1
invalid, 2 for a file that cannot be read) are those of a local verdict.

| Config | Ze running | Ze not running |
|--------|------------|----------------|
| Declares an external plugin | Judged in full by the running Ze | Judged here after reading the plugin's Stage 1 declaration in query mode |
| Declares no external plugin | Judged here; no Ze is asked | Judged here |

A config that declares no external plugin is not sent: every schema it needs
is compiled into the binary, so the local verdict is complete, and it does not
depend on which binary the daemon runs or on whether it can be reached. A
process that holds a daemon's module set never asks (`DeclaredSchemas.offline`
is false there), and the daemon serves the command through
`suppliedValidation`, which judges the bytes with the producer of
`show config validation` (`validationBytesAnswerWithContext`) and asks nobody.

A failed ask is never read as a verdict. The answer counts only when it is a
validation result this binary reads (`diagnostic.DecodeValidateResult`) and
its verdict agrees with the status beside it. Otherwise the config is judged
in this process, and the refusal of an unknown name carries the reason and one
fix:

| Why no running Ze answered | Fix |
|----------------------------|-----|
| Nothing listens at Ze's SSH address | `ze start`, then the same command |
| A Ze listens, but this account has no stored credentials, or the login or the ask failed, or the answer is not a validation result | `ze config validate --user <name> <file>` |
| Ze's SSH address could not be read | `ze status`, then the same command |
| The config is larger than one command carries (195,840 bytes, the bound of the `content` leaf) and lies outside the daemon's config directories | `ze config validate <config-dir>/<name>`, after copying the file there |

A config over the bound that already lies inside the daemon's config
directories is sent by path instead, as `show config validation file <path>`.

The noninteractive completion command uses `completerForBytes` for both its
file/stdin adapter and `show config supplied completion`. Schema selection is
the step every config command takes (`SchemaWithDeclaredPlugins`): with no
daemon it runs each declared external program in declare mode, never its run
loop, and refuses when a program gives no declaration; in a daemon it uses the
modules the daemon joined and runs no program. The supplied
operation carries the configuration and literal editing input in one bounded,
masked JSON envelope. Context and ghost selection are modeled arguments. Only
the standalone shell adapter interprets `+` in `--input` as a space.
<!-- source: internal/component/config/cli/cmd_completion.go -- completerForBytes -->
<!-- source: internal/component/config/cli/config_supplied_utilities.go -- suppliedCompletion -->

### `ze config fmt`, `dump`, `diff` and `graph` take the same route

The four commands that read a config and answer about it share the route
(`suppliedQuestion` and `routedAnswer` in `internal/component/config/cli`
`daemon_route.go` and `inspect_route.go`), on the operator's own route only:
`ze config <sub>` and the local `ze show config <sub>`. The daemon serves the
same handlers on its route and asks nobody.

| Command | Line sent | How the answer is drawn |
|---------|-----------|-------------------------|
| `fmt` | `show config supplied fmt content <base64> name <label>`, with no `check` or `diff` leaf | The formatted text comes back. `--check`, `--diff` and `-w` are made from it by `fmtFormattedAnswer`, the step a local format takes, and `-w` writes the operator's file in this process |
| `graph` | `show config supplied graph content <base64> name <label>` | The JSON text is printed |
| `dump` | `show config supplied dump content <base64> name <label> [strip-private]` | The document is the answer of `ze show config dump`; `ze config dump` prints its `bgp` block and its plugin list (`daemonDump`) |
| `diff` | `show config supplied diff content <base64>`, the content a JSON object with `before` and `after` | The three sets are drawn by the local printer (`daemonDiff`). Both sides are read here in every form the command has: two files, a revision and a file, a backup artifact, standard input |

`fmt` sends no `check` or `diff` leaf because a check that found changes exits
1 with a line of text, which the daemon route carries as a failed status, and
a failed status must stay readable as the daemon's refusal.

A refusal the daemon states is drawn, after `error: `, only when this process
refuses the config too. The daemon holds every schema this binary compiles in,
so its refusal of a config this process answers about is not about the config
(a denied account, a daemon that does not serve the command), and the local
answer stands. The table of failed asks above applies, with the command the
operator ran in place of `ze config validate`; each of the four declares
`--user <name>`. A producer of these commands builds its own
`DeclaredSchemas`, so the route records the failed ask for the process
(`config.RecordDaemonUnanswered`) before it answers locally.

Content over the bound goes by path to `show config fmt`, `dump`, `graph` or
`diff` when every file lies inside the daemon's config directories. A
revision, a backup artifact and standard input name no file the daemon could
open, so a comparison over the bound that uses one is not sent.

An external module that adds a node under `plugin` or `environment` is refused
at the join (`refuseFirstPassAddition`, `yang.FirstPassRoots`): Ze reads those
two roots before it starts a plugin, strictly and from the compiled-in schema,
so no config could hold the added name.
`--user <name>` logs in as that account,
with the password from `ze.ssh.password` or a prompt.

Through the daemon, as with no daemon, validation is the parser, the YANG
checks and each registration's in-process verifier: a plugin's live
`OnConfigVerify` is not run.

`show config validation <file>` typed in a `ze cli` session, or sent over SSH,
the web, MCP, REST or gRPC, reaches the daemon's handler too, and reads the
file on the daemon's host from its config directories; those callers send a
config held elsewhere with `show config supplied validation content <base64>`
(`docs/architecture/api/commands.md`, "Caller-supplied configuration
inspection"). `ze cli -c "show config validation <file>"` answers in its own
process (`command.ServeLocal`) and asks no daemon.
<!-- source: internal/component/config/cli/validate_route.go -- judgeConfig, validationQuestion, askDaemonValidation, decodeDaemonValidation -->
<!-- source: internal/component/config/cli/daemon_route.go -- suppliedQuestion.needsDaemon, suppliedQuestion.line, sentLabel, askOverSSH, unreachedOrAsked -->
<!-- source: internal/component/cli/sshclient/reach.go -- ReachDaemon -->
<!-- source: internal/component/config/declared_schemas.go -- DaemonUnanswered, Unanswered -->
<!-- source: internal/component/config/cli/config_supplied.go -- suppliedHandler, suppliedValidation -->
<!-- source: internal/component/config/cli/config_data.go -- dataValidate, validationBytesAnswerWithContext -->
<!-- test: internal/component/config/cli/validate_route_test.go TestValidateRouteDrawsTheDaemonsAcceptance -->
<!-- test: internal/component/config/cli/validate_route_test.go TestValidateRouteFallsBackWhenNoDaemonListens -->
<!-- test: internal/component/config/cli/validate_route_test.go TestValidateRouteDoesNotAskForCompiledInConfig -->

A comparison passes each successfully read input, including stored revision
bytes, before either full parse, so the plugins of both sides are remembered.
File and supplied-content dump and graph readers use the same step and retain
its explanation when a plugin's schema is unavailable.

With no daemon, the program of a plugin declared in a file runs in the
directory of that file, so a relative `run` command means the same thing here
and in `ze start`. The fix of a refusal enters that directory first:
`(cd '<directory>' && ze show plugin conformance run '<command>')`. Content
with no file of its own (supplied content, standard input, a revision or a
backup artifact) has no such directory: its programs run in the working
directory of the command, and the fix is
`ze show plugin conformance run '<command>'`. A file named with no directory
is in the working directory already, and gets the same short form.
<!-- source: internal/component/config/declared_schemas.go -- declaredExternalPlugins, externalWorkDir -->
<!-- source: internal/component/config/cli/cmd_diff.go -- compareDiffInputs, readDiffSource -->
<!-- source: internal/component/config/cli/config_supplied.go -- suppliedDiff -->
<!-- source: internal/component/config/cli/cmd_dump.go -- resolveDumpBytes -->
<!-- source: internal/component/config/cli/cmd_graph.go -- graphBytesAnswer, declaredParseExplanation -->

The callers are the `ze config` commands (`validate`, `fmt`,
`dump`, `diff`, `migrate`, `completion`), `show config graph`, the editor,
`ze doctor`, the support report, the crash-capture readiness read, the TACACS+
probe, `show plugin declarations config` and `ze plugin test`.

Two commands report what a program answered rather than only using its schema.
`ze show plugin conformance run '<command>'` runs the program named on its own
command line. `show plugin declarations config <file>` follows the rule of this
section: with no daemon this step runs each external program in declare mode, and
`readConfiguredPlugins` hands each run to the command, failed runs included. The
command builds the row from that run, so the program is started once. A program
that gave no declaration does not fail the command: its row says why. When the
config holds a section that no known schema defines, the refusal names each
plugin ze got no schema from, with the cause. A running daemon answers the same
command by running each external plugin of the file in declare mode
(`plugin.QueryDeclaration`), from the directory of the config file.
<!-- source: internal/component/config/declared_schemas.go -- SchemaWithDeclaredPlugins, PublishDeclaredSchemas, DeclaredSchemas, publishDeclaredSchemas -->
<!-- source: internal/component/config/yang/publish.go -- ModuleSetFixed -->
<!-- source: internal/component/config/declared_schemas.go -- RecordStartedPlugins, StartedPlugin, SchemaOutcome, startedWithoutSchemaLocked -->
<!-- source: cmd/ze/hub/declared_plugins.go -- startedPlugins, schemaOutcome -->
<!-- source: internal/component/config/declared_schemas_test.go -- TestDeclaredSchemasDoesNotNameAStartedPluginThatDeclaredNoModule, TestDeclaredSchemasNamesThePluginsThatCouldExplain, TestDeclaredSchemasWithoutARecordNamesEveryPlugin -->
<!-- source: internal/component/command/local_data.go -- ServeLocal -->
<!-- source: internal/component/plugin/declarations.go -- QueryDeclaration, configuredDeclarationRow, declarationRowOf -->
<!-- source: internal/component/config/register_plugin_declarations.go -- readConfiguredPlugins -->
<!-- source: internal/component/config/declared_schemas_test.go -- TestDeclaredSchemasStartsNoDeclaredProgram, TestParseRefusalSaysTheSectionIsNotAvailableOffline, TestDeclaredSchemasNoExternalPluginRunsNothing, TestDeclaredSchemasRunsNothingOnceTheSetIsFixed, TestDeclaredSchemasAnswersFromThePublishedSet, TestDeclaredSchemasTakesPluginsOfEverySource -->
<!-- source: internal/component/config/cli/cmd_validate.go -- runValidation -->
<!-- source: internal/component/config/cli/cmd_diff.go -- readDiffSource, parseAndResolve -->

### Decisions for modules compiled at build time

| Date | Decision | Implementation |
|------|----------|----------------|
| 2026-10-16 | Compile built-in YANG during the build | A generator emits the checked declaration for each module as Go. The daemon links those declarations on first use. |
| 2026-11-18 | Generate per module | Declarations live beside their source. The build tags select the packages in the daemon. |
| 2026-11-18 | Allow cross-module leafrefs and preserve definition order | A reference retains the namespace at every step. A block's own children follow source order, followed by grafts in the D-1 order. |
| 2026-12-01 | Detect stale compiled YANG by hash | The build checks the saved SHA-256 hashes against the current sources and generated artifacts. |
| 2026-12-01 | Keep generated YANG local | A fresh checkout generates the Go declarations and manifest before its first build. Git tracks the YANG source and generator. |

### Registration Pattern

```
component/<name>/yang/
    ze-<name>.yang          # Source declaration
    compiled.go             # Generated typed declarations and original source
    register.go             # Generated dependencies and init registration
```

<!-- source: internal/component/config/yang/register.go -- RegisterCompiledModule -->

---

## 4. Validation

Ze validates configuration trees in four layers. The first two are declared in
YANG and reach one value at a time. The other two run over whole subtrees, which
is what a rule needs when its answer depends on two sibling nodes.

The validation command also runs deployment checks registered by the feature
owner. Checks can inspect the target host read-only for a local start under
the caller's privileges. A running daemon answers from its retained startup
state and can report that a different supplied source still needs a host check.
Detached validation has no target host and checks only inputs it already holds.

<!-- source: internal/component/config/target_validators.go -- RegisterTargetValidator, ValidateTarget -->
<!-- source: internal/component/config/cli/cmd_validate.go -- runValidationUnansweredWithContext -->

### Layer 1: Validation of YANG constraints

`ValidateTree` recursively walks the config tree against YANG schema entries,
checking constraints at every level.

| Constraint | YANG Syntax | Example |
|------------|-------------|---------|
| Enumeration | `type enumeration { enum igp; }` | `origin` must be igp/egp/incomplete |
| Range | `type uint16 { range "0 \| 3..65535"; }` | Hold time validation |
| Pattern | `type string { pattern '...'; }` | IPv4 address format |
| Length | `type string { length "1..255"; }` | String bounds |
| Mandatory | `mandatory true;` | Required fields |

Each built-in type checks its value's lexical form (RFC 7950 Section 9):

| Type | Value accepted |
|------|----------------|
| integers, `decimal64`, `boolean`, `string`, `enumeration`, `union` | the Section 9 lexical form, then the type's range, length, pattern or enum set |
| `binary` | base64 with padding (RFC 4648 Section 4), no whitespace; `length` counts the decoded octets |
| `bits` | the names of the set bits separated by one or more space characters, each a defined bit and none twice; the empty string sets no bit |
| `empty` | only the presence value the config tree stores (`true`); the type has no lexical form of its own |
| `leafref` | a value of the type of the leaf the path names (Section 9.9.4); with require-instance true (the default), a value equal to an instance of that leaf in the whole config, or to its default where the default is in use, compared in canonical form: an integer by number (`+17` and `017` equal `17`), a decimal64 by its Section 9.3.2 form (`1.50` equals `1.5`); a path predicate compares a list key with the `current()` value in the key leaf's canonical form too |
| `identityref` | the name of an identity derived from the base, written `name`, `prefix:name` or `module:name` with the defining module's prefix or name; the base itself is refused, and an unprefixed name two modules define is refused naming the qualified forms. Config text carries no XML namespace, so the prefix is the module's, never a local declaration |
| `instance-identifier` | the Section 14 rule, every node name prefixed (9.13.2) with its module's prefix or name, each step a data node, one quoted predicate per key of each keyed list, `[.='v']` on a leaf-list, `[n]` on a keyless list only; with require-instance true, the node must exist in the config or be a leaf whose default is in use, every key and `[.='v']` value compared with the configured or default value in the canonical form of its leaf's type, as for `leafref` |
| any kind goyang adds, and an unresolved type | nothing: the value is refused, never accepted unchecked |

The instance checks of `leafref` and `instance-identifier` read the whole
config at once, because a reference may cross sections:
`Validator.ValidateReferences` runs over `Tree.ToMap()` inside
`config.ValidateCustomSections`, which `ze config validate`, the daemon's load
and the editor's commit share. A union value takes the instance rule of the
first member type that accepts it (Section 9.12). The traffic-control
`default-class` leaf is the first Ze leaf of these types: a leafref to
`../class/name`.

The parsers and the `set` path judge a leaf before the tree is walked, through
`ValidateLeafValue`, and a list key through `ValidateListKey`. There a union
leaf carries its member types, each with its own range, length, pattern and
enum set, and a value is accepted at the first member that accepts it
(Section 9.12). A union list key, such as the prefix of a `prefix-list` entry,
is therefore refused at parse when no member accepts it: the refusal lists the
values the enumeration members accept and names every other member type in
words. A ranged `decimal64` leaf is compared as a decimal of its declared
`fraction-digits` (Section 9.3), so an in-range value is accepted and an
out-of-range one gets the range refusal with the decimal bounds, while a value
that is not a decimal of that form keeps its type refusal.

<!-- source: internal/component/config/leaf_value.go -- ValidateLeafValue, validateUnionValue, ValidateListKey, validateDecimal64Leaf -->
<!-- source: internal/component/config/yang_schema.go -- unionMembersFromType -->
<!-- source: internal/component/config/yang/validator.go -- ValidateTree, walkTree, validateLeafValue -->
<!-- source: internal/component/config/yang/validator_lexical.go -- validateEmpty, validateBinary, validateBits, uncheckedKindError -->
<!-- source: internal/component/config/yang/validator_reference.go -- validateLeafref, validateInstanceIdentifier -->
<!-- source: internal/component/config/yang/compiled_identity_validation.go -- validateIdentityref -->
<!-- source: internal/component/config/yang/validator_instance.go -- ValidateReferences, checkLeafrefInstance, checkInstanceIdentifierInstance, canonicalValue, sameValue, canonicalKey -->
<!-- source: internal/component/config/validate_sections.go -- ValidateCustomSections, referenceFailures -->

#### Constraint error messages

A `range`, `length` or `pattern` restriction may carry an `error-message`
substatement, and Ze speaks it when that restriction refuses a value.

RFC 7950 Section 7.5.4.1: "If the constraint evaluates to "false", the string is passed as <error-message> in the <rpc-error> in NETCONF."

On every path (the tree walk, the parsers, the `set` path and the command
argument refusal) the message is the why line of the value refusal ("Value
refusals" below), in place of the generic `<leaf> accepts ...` line; the
problem line and the fix line stay as they are. The tree walk's `Message`
field also keeps the older text, which `speakConstraintMessage` writes:

| Restriction | The tree walk's `Message` |
|-------------|---------------------------|
| `range` | the out-of-range text, then `: ` and the message |
| `length` | the length text, then `: ` and the message |
| `pattern` | `invalid value "<value>": ` and the message, with no regular expression |

A restriction with no `error-message` keeps its generic why line. The source
compiler reads messages from the leaf's own type, its typedefs and its union
members, then stores them in the compiled type for `LeafConstraintMessages`.
Along a typedef chain a range or length takes the message of the nearest
statement that declares one because a derived restriction replaces its base's.
Each pattern keeps its own message because patterns add up.

All three validators speak it:

| Path | Where the message is read |
|------|---------------------------|
| The tree walk (`ze config validate`, the daemon load, the editor commit) | `validateLeafValue` in `config/yang/validator.go` |
| The parsers and the `set` path, a single leaf and each union member | `LeafNode.Constraint`, filled by `yangToLeaf` and `unionMembersFromType` |
| The parsers and the `set` path, each member of a leaf-list, a multi-value leaf or a bracket leaf-list | the node's `Constraint` (`ValueOrArrayNode`, `MultiLeafNode`, `BracketLeafListNode`), filled in `yangToNodeOfAnyOS`, read through the node's `memberLeaf` by `ValidateLeafValue` |
| Command arguments, through the RPC validator | `ArgOptions.RangeMessage`, `LengthMessage` and `PatternMessages`, filled by `yangTypeToArgDef` |

The restriction and its message travel together. `yangValueLeaf` builds native
type facts once for scalar leaves and all three multi-valued node forms:
numeric ranges, string lengths and patterns, enumeration values, union members,
and a decimal64's fraction digits. `memberLeaf` carries those facts unchanged
into `ValidateLeafValue`, so hierarchical, set and annotated-set parsing and the
editor's value guard refuse the same member before commit. A string length
counts Unicode characters; a decimal range keeps decimal arithmetic and the
declared precision. For example, the shipped
`control-plane-protection bgp protected-port` leaf-list refuses port `0` at
these boundaries while accepting `1` through `65535`.
<!-- source: internal/component/config/yang_schema_leaflist.go -- yangValueLeaf, yangToMultiLeaf, yangToBracketLeafList, yangToValueOrArray -->
<!-- source: internal/component/config/leaf_value.go -- memberLeaf, ValidateNodeValue, ValidateLeafValue -->
<!-- test: internal/component/config/leaflist_native_restrictions_test.go TestYANGLeafListNativeRange -->
<!-- test: internal/component/config/leaflist_native_restrictions_test.go TestYANGLeafListNativeLength -->
<!-- test: internal/component/config/leaflist_native_restrictions_test.go TestYANGLeafListNativeUnion -->
<!-- test: internal/component/config/leaflist_native_restrictions_test.go TestYANGLeafListNativeDecimal -->
<!-- test: internal/component/config/leaflist_native_restrictions_test.go TestCoppProtectedPortNativeRange -->

One input gets one guard. The constraint is the first check on every path, so
its `error-message` is where the operator's message goes. A `ze:validate`
behind it that re-checks the same shape is either never reached, because the
constraint refused first, or speaks a second refusal for the same value. The
IS-IS `system-id` pattern and `zt:vlan-id` are the worked examples.

<!-- source: internal/component/config/yang/constraint_message.go -- ConstraintMessages, WithConstraintMessage -->
<!-- source: internal/component/config/yang/validator_schema_helpers.go -- LeafConstraintMessages -->
<!-- source: internal/component/config/yang/compiler/constraint_message.go -- typeConstraintMessages -->
<!-- source: internal/component/config/yang/validator.go -- validateLeafValue, speakConstraintMessage -->
<!-- source: internal/component/config/schema.go -- LeafNode.Constraint, MultiLeafNode.Constraint, BracketLeafListNode.Constraint, ValueOrArrayNode.Constraint -->
<!-- source: internal/component/config/leaf_value.go -- validateLeafPatterns, validateLengths, MultiLeafNode.memberLeaf -->
<!-- source: internal/component/config/yang_schema.go -- yangToNodeOfAnyOS, yangToLeaf, unionMembersFromType -->
<!-- test: internal/component/config/leaflist_pattern_message_test.go TestLeafListPatternRefusalSpeaksTheMessage -->
<!-- source: internal/component/config/yang/refusal.go -- attachRefusal, refusalFacts.why -->
<!-- source: internal/component/command/argvalue.go -- rangeFault, lengthFault, patternFault -->

#### Value refusals

A value outside an enumeration, a range, a length or a pattern is refused with
one operator error (`ai/rules/user-facing-errors.md`), built from the schema
alone. `configyang.ValidationError` holds it: `Error()` renders it, and
`Unwrap` answers the `*opererr.Error`, so `errors.As` finds both the typed
facts (`Type`, `Expected`, `Got`, the JSON diagnostic's fields) and the
problem, why and fix a web notice reads. Every other kind (missing, type,
reference, cardinality, unknown) holds none and keeps
`<type> error at <path>: <message>`.

| Part | Enum | Range | Length | Pattern |
|------|------|-------|--------|---------|
| problem | `<path>: "<value>" is not an accepted value`, ` (did you mean X?)` when one value is close | `... is outside the accepted range` | `... is outside the accepted length (N characters)` | `... is not in the accepted format` |
| why | `<leaf> accepts only these values:`, then one line per value in declared order with its `ze:help` | `<leaf> accepts a value in <bounds>` | `<leaf> accepts <bounds> characters` | `<leaf> accepts <format>` |
| fix | `set <path> <suggestion>`, else the alternation `<a\|b\|c>` | `set <path> <bounds>` | `set <path> <bounds characters>` | `set <path> <typedef-name>` or `<value>` |

This section is the one description of the refusal; the operator guides and
the other architecture pages link here rather than restate it. What
`ze config validate` prints for a mistyped enum value in a hierarchical file
(`test/parse/enum-refusal-proposes-valid-values.ci`):

```text
line 18: bgp peer peer1 session capability route-refresh: "requre" is not an accepted value (did you mean require?)
route-refresh accepts only these values:
  enable   Advertise the capability; no enforcement
  disable  Do not advertise the capability; no enforcement
  require  Advertise the capability; refuse the session when the peer does not offer it
  refuse   Do not advertise the capability; refuse the session when the peer offers it
fix: route-refresh require;
```

A value close to no accepted value (`banana`) gets no hint, and its fix is the
alternation: `fix: route-refresh <enable|disable|require|refuse>;`. Close
means `suggest.Correction`: within one edit for a value of up to four
characters, within a third of its length beyond. A range, a length and a
pattern read the same way (`test/parse/range-length-pattern-refusal.ci`):

```text
line 11: ospf interfaces interface uplink cost: "0" is outside the accepted range
cost accepts a value in 1..65535
fix: cost <1..65535>;
```

```text
line 3: policy shaper broadband download-rate: "fast" is not in the accepted format
download-rate accepts Traffic rate string (for example 10mbit, 100kbit, 1gbps)
fix: download-rate <rate>;
```
<!-- source: test/editor/validation/range-length-pattern-set.et -->

A union lists the values of its enumeration members, then names its other
member types, and the alternation names them too
(`test/parse/enum-refusal-union.ci`):

```text
line 9: bgp peer peer1 connection local ip: "autoo" is not an accepted value (did you mean auto?)
ip accepts one of these values:
  auto  Let the operating system choose the source address of the connection.
or a value of type ip-address
fix: ip auto;
```

The problem and the why are the same on every surface. Only the head of the
first line and the fix line change, each framed for where the operator types
the correction:

| Surface | Head of the first line | Fix line |
|---------|------------------------|----------|
| `ze config validate` of a hierarchical file | `line N: ` | the file line, `route-refresh require;`; a refused list key `redistribute <connected\|static\|kernel\|bgp\|isis> { ... }` |
| `ze config validate` of a set-format file | `line N: ` | the line with the value replaced, `set ospf interfaces interface uplink cost <1..65535>` |
| `ze start` and a reload of a file | `error: load config: parse config: line N: `, `reload error: reload: parse config: line N: ` | the file line |
| SSH editor and web terminal `set`, `insert`, `rename`, `copy`; commit, `commit verify`, `commit confirmed` | none | `FrameFix`: the command as typed, corrected, at the position it was typed at; `set <full path> ...` from the root; `top set <full path> ...` inside an `edit` context |
| Web forms, the add form, the commit modal | none | `set <full path> ...` from the root |
| REST, gRPC and gNMI commit (`ValidateContent`) | `config validation failed:`, then each refusal as a block indented two spaces; gNMI answers `Aborted` with `commit: ` before it | each block's own `set <full path> ...` from the root |
| gNMI `Set` update whose list key the session refuses | none; the status is `InvalidArgument` and the message is the refusal whole | the refusal's own fix line, unchanged |
| Operational command argument | the command path and the argument | the whole command restated ("YANG-Typed Command Arguments" in `docs/architecture/api/commands.md`) |

Validation collects independent value refusals before it returns, so a session
commit names each invalid setting in its own block. The hierarchical parser
continues only at a scalar statement's terminator. The set parsers continue
at the next complete line. Structural errors stop collection, and any error
returns no usable config tree. Daemon parsing still stops at its first error.
<!-- source: internal/component/config/parser_validation.go -- ParseDiagnostics, collectValueRefusal, ParseSetDiagnostics, collectLineRefusal -->
<!-- source: internal/component/config/cli/cmd_validate.go -- runValidation, ValidateContent -->

`show config validation <file> | json`, the JSON form of `ze config validate`,
carries the refusal as one diagnostic: `code` names the kind
(`config-yang-enum`, `config-yang-range`, `config-yang-length`,
`config-yang-pattern`), `message` is the refusal without its `line N:`, `line`
holds the line, `path` the walk's slash path, `expected` the accepted values
or bounds, `actual` the refused value (absent on a secret leaf), and `fix`
the fix line alone, with no label. A parser refusal and a tree walk refusal of
the same leaf carry the same fields.
<!-- source: internal/component/config/cli/cmd_validate.go -- refusalDiagnostic, refusalFix, walkFormPath, yangErrorCode, ValidateContent, sessionFixRefusal -->
<!-- source: internal/component/cli/fix_frame.go -- FrameFix, FramedSetRefusal -->
<!-- source: internal/component/gnmi/set.go -- applyUpdate, updateRefusal -->

The editor checks a new ancestor list key before a `set`, `insert`, `activate`
or `deactivate` can change the candidate. A refused ancestor leaves its parent
containers untouched, and its fix replaces that key in the complete command.
Section walk refusals carry the same typed fix as parser refusals, so a commit
inside an edit context writes `top set`. A missing `ze:required` field keeps
its path as words, including every ancestor list key, for the same framing.
A key with several leaves expands to its individual address words. A single
key holding spaces stays one quoted argument in the printed set hint and
editor fix. Command quoting protects a key equal to `|` as a literal argument
in both forms. These paths retain the stored key's bytes, including a literal
`#3` ending, so a hint addresses the same entry that needs the field.
A missing `ze:required` field of a BGP peer is a warning while the operator types, since
a peer is written one setting at a time. No commit goes over it, forced or not
(`ConfigValidationError.Missing`), because the daemon refuses the commit
(`refuseIncompletePeers`). `ze config validate` reports it as the error
`config-required-missing`, from the same gaps the daemon reads (`requiredFieldGaps`).
`ze start` tolerates it and leaves the peer down, and so does every later load of a
configuration ze already ran: the rebuild of the peers when BGP is activated, and the
return to an earlier configuration after a refusal or an unconfirmed commit
(`LoadsWhatRan`). A name that a peer and a group share, and a single peer in a dynamic
range, stay refused by each of these loads.
<!-- source: internal/component/cli/editor_commands.go -- walkOrCreate, InsertLeafListValue, ActivateLeafListValue, DeactivateLeafListValue -->
<!-- source: internal/component/cli/validator.go -- sectionErrors, validateWithYANG -->
<!-- source: internal/component/config/required.go -- RequiredViolation, walkRequired, checkListRequired -->
<!-- source: internal/component/bgp/config/resolve.go -- requiredFieldGaps, refuseIncompletePeers -->
<!-- source: internal/component/bgp/config/resolve.go -- refuseUnusablePeers -->
<!-- source: internal/component/bgp/reactor/reload_tree.go -- BeginRunningLoad, LoadsWhatRan -->
<!-- test: internal/component/bgp/config/refuse_incomplete_fix_test.go TestRefusedIncompletePeerHasItsCommand, TestRunningConfigurationKeepsItsIncompletePeerDown -->

Direct API edits can retain an invalid leaf value or leaf-list member until
commit validates the candidate. Session write-through stores that value as
candidate data, and restoring its change file defers the same leaf constraints.
This lets the next edit correct a refused value, including after reopening the
editor, without discarding other pending changes. Schema paths, list keys,
token counts and structural syntax remain checked on restoration. File loading and ordinary
set parsing still validate leaf values; restoring a candidate does not make it
eligible for commit.
<!-- source: internal/component/config/change_file.go -- ParseCandidateChangeFile -->
<!-- source: internal/component/cli/editor_draft.go -- readChangeFile, writeThroughSet, SaveDraft -->

The path is the setting path as an operator types it, words separated by
spaces, list keys included. A declared `error-message` is the why line in
place of the generic one. An enum leaf written with no value says
`<path>: needs a value`. On a `ze:sensitive` or `ze:bcrypt` leaf the value slot
holds `/* SECRET-DATA */`, and neither a suggestion nor a length is computed.

A one-line list entry gives its values by position, so a value one place too
early lands on another leaf. When any leaf of the list holds a secret, that value
can be the secret, and every refusal of a value given by position masks it,
whatever leaf it landed on. `server main 10.0.0.1 1790 <secret>;` under `bus hub`
answers:

```text
line 3: bus hub server main network-instance: /* SECRET-DATA */ is outside the accepted length
network-instance accepts 1..15 characters
fix: network-instance <1..15 characters>;
```

A type miss quotes the value in a text of its own (`invalid uint16: "abc"`). For
a masked value it answers this section's refusal instead, which names the bounds,
the words or the type the leaf accepts. The key of the entry stays visible,
because it names the entry. A value written after its leaf name, and a list with
no secret leaf, keep the quoted value.
<!-- source: internal/component/config/parser_list.go -- positionalLeaf, validateInlineListChildValue, refuseInlineSlot -->
<!-- source: internal/component/config/leaf_value.go -- typeRefusal -->
<!-- test: internal/component/config/parser_list_secret_test.go TestPositionalSecretIsNeverQuoted, TestPositionalSecretMaskedOnEveryLeafKind, TestValueStillQuotedWhereNoSecretCanBe -->

The pattern's format comes from one reader, `LeafValueFormat`: the nearest
typedef's `ze:help`, else the first sentence of its `description`, else the
leaf's own `ze:help`; with none of them the why names the typedef
(`a value of type <name>`), and an inline pattern on a leaf with no help says
`<leaf> does not accept this value`. The regular expression is never shown.

The tree walk attaches the refusal in `validateLeafValue`, where the leaf is
known; the parsers build it with `EnumRefusal`, `MissingEnumValue`,
`RangeRefusal`, `LengthRefusal` and `PatternRefusal`. A surface that frames
its own fix (the file form `route-refresh require;`, a command typed inside an
`edit` context) calls `WithFix` with the line built from `Correction()`, and
the parser names the full path once with `WithPath`; each answers a copy whose
other facts are the original's. The value lines and the alternation are
written by `suggest.ValueLines` and `suggest.Alternation`, which the command
argument refusal shares. The schema nodes keep the facts the parsers build
from: `LeafNode.Enums` in declared order with `EnumHelp`, `Format`, and the
same fields on `MultiLeafNode`, `BracketLeafListNode` and `ValueOrArrayNode`.

`Correction()` carries the replacement value or placeholder as data.
`CorrectionIsPlaceholder()` distinguishes those cases at command boundaries;
`CorrectionText()` writes concrete replacements with the shared byte-preserving
token quoter and leaves declared placeholders raw. An enum value named
`in progress` is therefore corrected as `"in progress"`, while
`<1..4096 characters>` remains a placeholder. Hierarchical statements, set-file
lines and the shared YANG default fix all use this distinction.
<!-- source: internal/component/config/yang/refusal.go -- correctionToken, CorrectionText, CorrectionIsPlaceholder -->
<!-- source: internal/core/configtext/token.go -- QuoteToken, QuoteCommandWord -->

<!-- source: internal/component/config/yang/refusal.go -- RefusedValue, EnumRefusal, MissingEnumValue, RangeRefusal, LengthRefusal, PatternRefusal, WithFix, WithPath, Correction, attachRefusal, pathWords -->
<!-- source: internal/component/config/yang/validator_error.go -- ValidationError, Error, Unwrap -->
<!-- source: internal/component/config/yang/format.go -- ValueFormat, LeafValueFormat, firstSentence -->
<!-- source: internal/component/config/yang/enum.go -- EnumNamesDeclaredOf, EnumValuesOf -->
<!-- source: internal/component/config/yang/sensitive.go -- SecretValuePlaceholder, EntryHoldsSecret -->
<!-- source: internal/core/suggest/valuelist.go -- Value, ValueLines, Alternation -->
<!-- source: internal/component/config/yang_schema.go -- schemaBuilder.enumFacts, yangToLeaf, unionMembersFromType -->
<!-- test: internal/component/config/yang/refusal_test.go TestValidationErrorOperatorError -->

### References on shared types

A leaf can declare `ze:reference` directly. The source then checks every
value. A typedef can also declare it. The compiler records each declaration
on the type that owns it, including declarations in an external module.
At schema load a leaf that names one source directly and another through any
part of its type fails with the leaf path and both names. The registration
check covers every branch, even when the configuration uses none of them.

For each value, follow the first accepting union member at each level in
declaration order (RFC 7950 section 9.12). On that path the first reference
wins, starting at the leaf and checking each type's nearest typedef before
its base. A source refusal ends the check. The walk never retries the
value against another member. For example, in a union of the keyword
`any` followed by `policy:address-member`, the keyword belongs to the first
branch. Tab offers `any` beside the policy source's choices. Neither commit
nor `ReferenceSourceValues` sends `any` to that source.

A source that needs the leaf's own extensions or its other values registers
with `RegisterContextReferenceSource`. The context identifies a key and
supplies the values that selected this source, including the current value.
For a key these are the values of that key across the list. `FirstKey`
identifies the first entry that selected this source, even when two
composite keys contain the same value. `LeafListSize` counts every member
of a leaf-list, including other union branches, and `SiblingCount` holds the
same total count across both leaf-lists and keyed lists. A source with a `Check`
function needs to list names only when `Completion` is set.

During schema construction, `RejectsEmptyLeafList` asks a contextual source
for its `EmptyList` error with `SchemaOnly` set, a nil root and an empty
key at each list in the path. If the source refuses an empty list, keep
the list present after its last member is removed. An absent leaf-list
gets no check. For example, `policy-address-group` refuses a present empty
list at a consumer and accepts one under a group's own `cidr`.
<!-- source: internal/component/config/yang/reference_context.go -- ReferenceContext, RejectsEmptyLeafList -->
<!-- source: internal/component/policy/address_group.go -- addressGroupReference -->
<!-- test: internal/component/config/yang/reference_typedef_test.go TestReferenceEmptyListSchema -->

<!-- source: internal/component/config/yang/compiler/emit_type.go -- emitTypedefChain -->
<!-- source: internal/component/config/yang/reference_typedef.go -- ReferenceForValue, ReferenceSources, ValueDerivesFrom -->
<!-- source: internal/component/config/yang/reference_source.go -- ReferenceSourceValues -->
<!-- test: internal/component/config/yang/reference_typedef_test.go TestTypedefReferenceWalk -->
<!-- test: internal/component/config/yang/reference_typedef_test.go TestTypedefReferenceConflict -->

### Address group membership

The [address group rulings](../../../plan/records/ruling-policy-address-group-everywhere.md)
explain the [decisions](#design-decisions) behind the
[configuration examples](../../guide/configuration.md#address-groups).
A plugin leaf inherits reference handling from its selected YANG type. The
plugin author needs no Go registration.
See [external reference projections](#external-reference-projections).
<!-- source: internal/component/policy/yang/ze-policy-conf.yang -- address-member, address-group -->
<!-- source: internal/component/config/yang/reference_instances.go -- ReferenceInstances, IsReferenceLeaf -->
<!-- source: internal/component/plugin/server/external_address_projection_test.go -- TestExternalModuleLeafNeedsNoRegistration -->
<!-- test: internal/component/plugin/server/external_address_projection_test.go TestExternalModuleLeafNeedsNoRegistration -->

The policy component registers the definition validator and the reference
source together. Protecting the whole `policy` root from pruning still allows
Ze to diagnose an invalid definition individually at startup.
See [plugin failure decisions](../core-design.md#plugin-failure-decisions)
for the difference between an unavailable service and a failed plugin.
Service and protocol consumers that read static CIDR groups through
`policy:address-member` and `ConfigReads: policy` include `anomaly shape
allowlist`, `ddos detect policy rule`, `service geodns source`, `rsvp-te
reservation-policy` (`sender-prefix` and `endpoint-prefix`), and IPsec
`certificate-url-allow`, `vpn ipsec policy`, and `traffic-selector`.
<!-- source: internal/component/policy/register.go -- init -->
<!-- source: internal/component/policy/register_reference.go -- init -->
<!-- source: internal/component/policy/address_holds_boot_test.go -- TestPolicyRegistrationHoldsBoot -->
<!-- source: internal/component/policy/address_pairing_test.go -- TestEveryAddressMemberLeafHasBlock -->
<!-- source: internal/component/config/service_blocks.go -- RegisterDefinitionBlock, excludeInvalidServiceBlocks -->
<!-- source: internal/plugins/anomaly/shape/register.go -- init -->
<!-- source: internal/plugins/ddos/detect/register.go -- init -->
<!-- source: internal/plugins/geodns/register.go -- init -->
<!-- source: internal/plugins/rsvpte/register.go -- registerRSVPTE -->
<!-- source: internal/component/ike/engine/register.go -- init -->
<!-- test: internal/component/policy/address_holds_boot_test.go TestPolicyRegistrationHoldsBoot -->

Check all siblings together. In `[ @lan @standby ]`, a defined empty
`standby` contributes nothing. If every reference is an empty placeholder,
refuse the list. A group containing `none` deliberately matches nobody.
The literal `none` must stand alone. An unknown name is always an error.
<!-- source: internal/component/policy/address_group.go -- validateAddressGroup, addressGroupReference, checkEmptyGroups -->
<!-- source: internal/component/policy/address_group_test.go -- TestEmptyGroupBesideMembers, TestSoleEmptyReferenceRefused, TestNoneStandsAlone -->
<!-- source: internal/core/policygroup/context.go -- CheckLiteral, ValidName -->
<!-- source: internal/core/policygroup/refusal.go -- OnlyEmptyError, UnknownGroupError, NoneBesideMembersError -->
<!-- test: internal/component/policy/address_group_test.go TestEmptyGroupBesideMembers -->
<!-- test: internal/component/policy/address_group_test.go TestSoleEmptyReferenceRefused -->

`Classify` checks host and network literals. `Resolve` keeps each token's
contribution separate by family. A group has at most one member source
(counting static `cidr` and every registered live source such as `url` or
`dns` from `internal/plugins/addressgroup`). Apply `invert yes` to the group's
combined prefixes in each populated family. An IPv4-only group never acquires
IPv6 members through inversion. An empty placeholder or `none` cannot be
inverted.

Consumer leaves that can follow live membership changes without a config commit
declare the `ze:sourced-address-group-reader` YANG extension (currently the
firewall term `source-address` and `destination-address` leaves). During the
reference walk, `ReferenceContext.ReadsSourcedAddressGroups` carries that
declaration to the `policy-address-group` source (`HasSourcedAddressGroupReader`);
any leaf without it refuses a sourced (`url` or `dns`) address group at commit,
reload, and `ze config validate`, naming the group, the leaf, why it cannot
read a live source, and the fix.
<!-- source: internal/core/policygroup/member.go -- Classify, HostBitsError -->
<!-- source: internal/core/policygroup/member_test.go -- TestClassifyMember -->
<!-- source: internal/core/policygroup/source.go -- Source, inspect, RegisterSource, RegisterSourceWithIdentity -->
<!-- source: internal/core/policygroup/resolve.go -- Resolve, resolveList, Contribution.expand -->
<!-- source: internal/core/policygroup/complement.go -- complement -->
<!-- source: internal/component/config/yang/coreyang/ze-extensions.yang -- extension sourced-address-group-reader -->
<!-- source: internal/component/config/yang/metadata_extensions.go -- HasSourcedAddressGroupReader -->
<!-- source: internal/component/config/yang/reference_context.go -- ReadsSourcedAddressGroups -->
<!-- source: internal/component/firewall/yang/ze-firewall-conf.yang -- ze:sourced-address-group-reader on source-address and destination-address -->
<!-- source: internal/core/policygroup/resolve_test.go -- TestResolvePerFamily, TestAddressGroupInversion -->
<!-- test: internal/core/policygroup/resolve_test.go TestAddressGroupInversion -->
<!-- test: internal/component/policy/address_group_test.go TestAddressGroupInvertRequiresMembers -->

The policy root defines four additional typed group lists beside
`address-group`: `port-group` (`port`), `interface-group` (`interface`),
`mark-group` (`mark`), and `mac-group` (`mac`). Their member typedefs
(`port-member`, `interface-member`, `mark-member`, and `mac-member`) mirror
`address-member`'s union pattern with `member-token` so malformed entries
reach the reference walk and startup isolates them per definition block
without aborting YANG lexical parsing. Each kind registers its own
`ze:reference` source (`policy-port-group`, `policy-interface-group`,
`policy-mark-group`, `policy-mac-group`), entry-tree validator, and definition
block. Names are unique within their kind, completion offers only names of the
leaf's kind (never `none`), and literal match-leaf checks allow comma-separated
port lists and trailing `*` interface wildcards that group definitions refuse.
<!-- source: internal/component/policy/yang/ze-policy-conf.yang -- port-member, interface-member, mark-member, mac-member, port-group, interface-group, mark-group, mac-group -->
<!-- source: internal/component/policy/typed_group.go -- portGroupReference, interfaceGroupReference, markGroupReference, macGroupReference, validatePortGroup, validateInterfaceGroup, validateMarkGroup, validateMACGroup -->
<!-- source: internal/core/policygroup/typed.go -- ParsePortEntry, ParsePortMatchLiteral, CoalescePortRanges, CheckInterfaceEntry, CheckInterfaceMatchLiteral, ParseMarkEntry, ParseMACEntry, ValidateTypedGroup, ResolvePort, ResolveInterface, ResolveMarkGroup, ResolveMACGroup -->
<!-- test: internal/component/policy/typed_group_test.go TestTypedPolicyGroups -->
<!-- test: internal/component/policy/typed_group_test.go TestTypedGroupCompletion -->
<!-- test: internal/component/policy/typed_group_test.go TestGroupDefinitionScope -->
<!-- test: internal/component/policy/typed_group_test.go TestPortAndInterfaceGroupGrammarVsMatchLeaf -->

### Service source access lists

All 18 client-facing services apply the [source access decisions](#design-decisions)
through one shared YANG grouping (`policy:source-access`, carrying `allow-from`
and `deny-from` of type `policy:address-member`) and one core leaf
(`internal/core/sourceaccess`). `Members` preserves the difference between an
absent list and a written empty list. `Build` resolves static groups and
inserts deny prefixes last. The longest matching prefix wins across both lists.
On an exact tie the deny replaces the allow. With no match, a written allow
list excludes the source. Service exceptions (AS112 on-box healthcheck
addresses and the plugin hub's forked-plugin loopback addresses) are checked
first, and `Compose` intersects policies where a second constraint applies
(RADIUS CoA configured servers and the DNS resolver's reload window).
<!-- source: internal/component/policy/yang/ze-policy-conf.yang -- source-access -->
<!-- source: internal/core/policygroup/resolve.go -- ResolveStatic -->
<!-- source: internal/core/sourceaccess/policy.go -- Members, Build, Compose, checkLists.lookup -->
<!-- source: internal/core/sourceaccess/policy_test.go -- TestPolicyLongestMatchAndDenyTies, TestBuildOnlyUsesStaticSources, TestComposeIsIntersection -->
<!-- test: internal/core/sourceaccess/policy_test.go TestPolicyLongestMatchAndDenyTies -->

TCP services wrap their `net.Listener` with `sourceaccess.NewListener` so
refused clients are closed at `Accept` before TLS or protocol banners, and
`Listener.SetPolicy` swaps policies atomically on reload without rebinding or
closing established connections. UDP and DNS services ask `Counters.Admit` per
datagram or query and preserve their protocol refusals (`RCODE REFUSED`, HTTP
`403` on DoH, TFTP `ERROR 2`, silent discard on AS112, L2TP, and RADIUS CoA).
Every remote management commit (SSH, web, REST, gRPC, gNMI, MCP) passes its
trusted socket identity through `CheckCommitLockout` and refuses a plain commit
that would exclude the committing session unless `commit confirmed` is used.
A commit that the source lists permit is then judged by each check a component
registered with `RegisterCommitCheck`. Three registered checks guard the
committing session's own access:

1. **Interface move (`iface`):** a plain commit is refused when it newly puts
   an interface of the session in a named network instance. Management services
   can now answer in a named network instance, but moving the interface still
   ends the live session and changes its routing table, so the operator must
   use `commit confirmed` and verify reachability in the new instance before
   keeping the change. The interfaces of a session are:

- the one that holds the address the session is connected to
  (`CommitOrigin.LocalAddr`), which each transport reads from its socket;
- the one by which answers to the session leave. A link-local session names it
  itself, in the zone of its address;
- when that one is a tunnel, the interface of the outer packets, down to one that
  is no tunnel. For WireGuard Ze takes the endpoint of the peer that is allowed
  the address, and for the other tunnels their far end.

2. **Own listener removed or moved (`hub`):** a plain commit is refused when
   the listeners resolved before the commit accept the session's
   `(CommitOrigin.NetworkInstance, CommitOrigin.LocalAddr)` and the listeners
   resolved after the commit do not (including deleting the `server` entry,
   moving it to another address or network instance, setting `enabled false`,
   or replacing `ze.ssh.ephemeral` with an SSH configuration that omits
   `127.0.0.1`). The session's `NetworkInstance` comes from the accepting
   listener (`vrfnet.WrapConnInstance`, `sourceaccess.AddrNetworkInstance`,
   `sourceaccess.HTTPNetworkInstance`), never inferred from `LocalAddr`,
   because two instances can share an IP address. Port-only changes are
   allowed. For surfaces without confirmed commit (REST, gRPC, MCP, web
   upload/terminal), the refusal directs the operator to an SSH or web session,
   or to add a keeping listener / use the local console when neither SSH nor
   web remains enabled.
3. **Session given to an IPsec tunnel (`ike`):** a plain commit is refused when a
   policy-based tunnel newly names the packets from `CommitOrigin.LocalAddr` to
   `CommitOrigin.RemoteAddr`, and no `bypass` in both directions passes them before
   the peer. Ze would send them into the tunnel, or drop them while it is down. The
   refusal names `commit confirmed` and that `bypass`. A client address that Ze does
   not know can be any, so a commit that gives a tunnel new traffic is then refused
   (`refuseTunnelOverSession`,
   [the holds](../ike/ipsec-8-ikev2-child-xfrm.md#the-holds)).

`config.LockoutMap` lowers every root declared in `CommitCheckRoots()`
(including `environment` for the hub's listener check) through `PruneInactive`
and `ToPluginMap`, while `sourceaccess.CheckCommitLockout` continues to read
`allow-from` and `deny-from` identically from that lowered block.

When Ze cannot find these interfaces (no address, a failed route lookup, a
WireGuard peer with no endpoint), it refuses a commit that adds a member. The far
end of an XFRM interface is known to IPsec only, so such a commit from a session
inside one is always refused. A config with no named instance causes no lookup
and loads no interface backend.

The check does not see everything. A transport that cannot tell the local address
leaves it out, and the check then judges by the route alone. A session that
arrives on an interface which neither holds its address nor carries its answers
is not protected. Neither is one inside a tunnel that is a port of a bridge, one
over a PPP or L2TP device, or one whose WireGuard packets a policy rule sends
elsewhere: the check follows the main routes. A reload by signal and `request
reload` are not judged, by this check or by the source lists: they apply a config
file, and carry the origin of no session.

`config.LockoutMap` gives a check its blocks without their inactive parts, so
activating an instance counts as a change.

WireGuard has no Ze socket, so the `firewall-wireguard` plugin augments
`interface wireguard` with `policy:source-access`, lowers the disjoint winning
regions (`BuildRegions`) into the reserved `ze_wireguard_source_access` table,
and holds boot (`HoldsBoot`) so data-plane mismatches refuse startup rather
than leaving WireGuard unfiltered.
<!-- source: internal/core/sourceaccess/listener.go -- NewListener, Listener.Accept, Listener.SetPolicy -->
<!-- source: internal/core/sourceaccess/commit_guard.go -- CheckCommitLockout -->
<!-- source: internal/core/sourceaccess/commit_check.go -- RegisterCommitCheck, CommitCheckRoots -->
<!-- source: internal/core/sourceaccess/commit_local_addr.go -- WithLocalAddr, HTTPLocalAddr -->
<!-- source: internal/core/sourceaccess/commit_instance.go -- WithNetworkInstance, AddrNetworkInstance, HTTPNetworkInstance -->
<!-- source: internal/core/vrfnet/conn_instance.go -- InstanceAddr, WrapConnInstance, TagAddrInstance -->
<!-- source: internal/component/iface/instance_lockout.go -- refuseSessionInterfaceMove, sessionDevice -->
<!-- source: internal/component/iface/instance_lockout_path.go -- sessionPath, tunnelOuter, wireguardEndpoint, deviceHoldsAddress -->
<!-- source: cmd/ze/hub/register_listener_lockout.go -- init -->
<!-- source: cmd/ze/hub/listener_lockout.go -- judgeSessionListenerCommit, findAcceptingListener -->
<!-- source: internal/component/config/commit_lockout.go -- LockoutMap -->
<!-- test: internal/component/config/commit_lockout_test.go TestSourceListsReadTheLoweredEnvironment -->
<!-- test: cmd/ze/hub/listener_lockout_test.go TestCommitKeepsSessionListener -->
<!-- test: cmd/ze/hub/listener_lockout_ssh_test.go TestCommitKeepsSessionListenerDeactivatedEntry -->
<!-- test: internal/component/iface/instance_lockout_test.go TestLockoutChecksInterfaceOfSession, TestLockoutRefusesWhenTheInterfaceIsUnknown, TestLockoutAsksNothingWithoutAChange -->
<!-- test: internal/component/iface/instance_lockout_path_test.go TestLockoutChecksTheLocalAddress, TestLockoutChecksTheOuterInterfaceOfATunnel, TestLockoutRefusesWhenTheOuterInterfaceIsUnknown, TestLockoutLoadsABackendWhenNoneIsLoaded -->
<!-- source: internal/core/sourceaccess/regions.go -- BuildRegions -->
<!-- source: internal/component/firewall/plugins/wireguard/table.go -- tableName, buildTables -->
<!-- source: internal/component/firewall/plugins/wireguard/register.go -- init -->
<!-- source: internal/plugins/dnsresolver/source_access.go -- buildResolverAccess, requireAddress -->
<!-- source: internal/plugins/dnsresolver/server.go -- resolver.admit -->
<!-- test: internal/core/sourceaccess/listener_test.go TestListenerSwapsPolicyWithoutRebind -->
<!-- test: internal/plugins/dnsresolver/reload_window_test.go TestReloadWindowThroughInstall -->

At startup, `LoadConfigForStart` excludes any socket service whose source
access list fails reference or scoped tree validation under its registered
service block (`RegisterServiceBlock` or `RegisterServiceChildren` for shared
containers such as `bus/hub` and `l2tp/auth/radius`), reporting
`doctor-service-not-started` while keeping other services and sibling container
settings running. `ServiceBlockRemoves` and schema tests prove every
`ze:listener` service with endpoint leaves carries `policy:source-access` and
that every socket service's lists sit under a registered block that removes its
listener alongside its lists. See the [operator guide](../../guide/source-access-lists.md).
<!-- source: internal/component/config/service_blocks.go -- RegisterServiceBlock, RegisterServiceChildren, ServiceBlockRemoves -->
<!-- source: internal/component/config/infra/source_access_schema_test.go -- TestEveryListenerServiceCarriesSourceAccess, TestEveryServiceListSitsUnderABlockHoldingItsListener -->
<!-- test: internal/component/config/infra/source_access_schema_test.go TestEveryListenerServiceCarriesSourceAccess -->
<!-- test: internal/component/config/infra/source_access_schema_test.go TestEveryServiceListSitsUnderABlockHoldingItsListener -->

### External reference projections

An external program can use a shared type without a resolver in the program.
The component that owns the reference registers a read and a function with
`RegisterProjectionSource`. For example, the address group source reads
`policy` from the same snapshot as the requested section. It calls
`policygroup.ResolveStatic` once for the selected siblings. Live sources
fail this check.

`NewProjectionPlan` takes one endpoint's module names, explicit requests
and joined schema. It checks all branches before any values exist. A leaf
in an augment belongs to the module that instantiated it, even when its
parent or grouping comes from another module. The endpoint must request
the enclosing root in `wants-config`. For a leaf in the block of a network
instance that root is `network/instance/*/<block>`, and `RootEntry.Resolve`
gives `Project` a tree with one instance for each section. The plan holds its schema and
callbacks for that generation. A read can invalidate an answer. It grants
no ownership and sends no section or diff from the dependency.

`Project` takes the full active configuration in plugin map form. It emits
records in qualified schema path order, then instance order. Each path
includes the module and local name of each data node and the enclosing
list keys in schema order. A key has its own record, even if the entry
holds the key only in its map address. Its position is the entry's
zero-based index among siblings. A leaf-list keeps the original positions
of the selected tokens. For example, if `any` picks a different union
branch in `[ any @noc ]`, the answer for `@noc` has position 1.
An empty array clears all previous answers for a section. A section with
no projection contract has no companion.

<!-- source: internal/component/config/yang/projection.go -- RegisterProjectionSource, NewProjectionPlan, Project -->
<!-- source: internal/component/config/declared_root.go -- RootEntry.Resolve -->
<!-- test: internal/component/config/yang/projection_instance_test.go TestProjectionPlanInNetworkInstance -->
<!-- source: internal/component/config/yang/projection_walk.go -- project, emit -->
<!-- source: internal/component/policy/register_projection.go -- projectAddressGroup -->
<!-- test: internal/component/policy/address_projection_test.go TestAddressProjectionMixed -->
<!-- test: internal/component/policy/address_projection_test.go TestAddressProjectionKeys -->

The section builder omits an absent root on initial delivery. On removal
it sends `{}` for data and `[]` for projected values. The diff builder
compares the active and candidate answers for a single endpoint. It adds
a changed answer once, including when the root also has raw changes.
Swapping the snapshots builds the reverse replacement.
<!-- source: internal/component/config/plugin_verify.go -- BuildEndpointSections, BuildEndpointDiffs -->
<!-- test: internal/component/config/plugin_projection_test.go TestEndpointSectionRemoval -->
<!-- test: internal/component/config/plugin_projection_test.go TestEndpointDiffMerge -->

### Layer 2: Custom Validators (`ze:validate`)

When YANG native constraints are insufficient (runtime-determined valid sets, cross-field
checks), the `ze:validate` extension references a registered Go function.

In YANG:

```yang
leaf name {
    type zt:address-family;
    ze:validate "registered-address-family";
}
```

In Go, each validator registers a `CustomValidator` with three functions and an
optional secret-redaction declaration. The functions are independent, and a
validator carries any subset of them:

| Field | Purpose |
|-------|---------|
| `ValidateFn(path, value) error` | Validates a value at parse/commit time |
| `CompleteFn() []string` | Returns valid values for CLI completion (optional) |
| `DescribeFn(value) string` | Says what one offered value means, for the dropdown (optional) |
| `RedactsSecret bool` | Declares that `ValidateFn`'s refusal messages withhold or redact the input value, so `SectionValidationError.Message` keeps them on a `ze:sensitive` leaf instead of collapsing to `type validation failed (sensitive value redacted)`. Defaults to `false` (fail-closed); `applyCustomValidators` still falls back to redaction if a non-empty string input appears verbatim in the error text |

<!-- source: internal/component/config/yang/validator_registry.go -- CustomValidator, ValidatorRegistry -->
<!-- source: internal/component/config/yang/validator_error.go -- ValidationError.SecretRedacted -->
<!-- source: internal/component/config/validate_sections.go -- SectionValidationError.Message -->

### Completion-Only Validators

**A validator with a nil `ValidateFn` refuses nothing.** It SUGGESTS: every
value the leaf's YANG type admits stays valid, and `applyCustomValidators` skips
it during the walk. Completion and refusal are separate jobs, so offering the
well-known values for a leaf never narrows it.

This is how a plugin completes its own leaf. `RegisterValidators` is a central
list in the config package; config cannot import a plugin to write a row in it,
and the plugin cannot reach the list. So the plugin calls `yang.RegisterSuggestion`
from its own `init()`, passing the values and, optionally, a function that says
what one value means.

Two global registrations exist and they assert different things:

| Call | Asserts | A name config does not declare |
|------|---------|--------------------------------|
| `RegisterCompleteFn(name, values)` | fill the `CompleteFn` slot of a validator config already declared | is left absent, so the startup check still names the leaf |
| `RegisterSuggestion(name, values, describe)` | DECLARE a completion-only validator | is created, with no `ValidateFn` |

The split keeps a forgotten `ValidateFn` loud. If an orphan `CompleteFn` created
a validator, a leaf whose `ze:validate` names a validator nobody wrote would
pass the startup check and lose its validation with no surface saying so.

Neither call overwrites. A name the registry already holds keeps its
`ValidateFn` and gains only the slots it left empty.

`bgp-filter-path-asn` is the worked example: its `asn` leaf-list carries
`ze:validate "transit-asn"`, and the plugin offers the well-known transit-free
ASNs with their network names while accepting every other uint32
(`docs/architecture/bgp/filter-path-asn.md`).

A suggestion may come from another plugin than the leaf's. The AS-SET leaves of
`bgp-filter-irr` and `firewall-irr` carry `ze:validate "irr-as-set"`, which the
irr owner declares, because the owner is the one plugin that knows every AS-SET
in play. Its values are read from the daemon's store, where the editor runs, so
they answer the same when the owner runs forked (`docs/architecture/irr-owner.md`,
"Completion").

<!-- source: internal/component/config/yang/validator_registry.go -- RegisterCompleteFn, RegisterSuggestion, MergeGlobalCompletions -->
<!-- source: internal/component/config/yang/validator.go -- applyCustomValidators -->

### Registered Validators

The table below is a SAMPLE that shows the two kinds of registered validators,
and it is not the complete list: `reg.Register` in `validators_register.go` is
the single source of truth that holds all of them, and a reader who needs the
full set reads that file rather than this page.

| Name | Validates | Provides Completion |
|------|-----------|-------------------|
| `registered-address-family` | Value is a plugin-registered AFI/SAFI | Yes -- queries `registry.FamilyMap()` |
| `registered-protocol` | Value is a protocol some component registered | Yes -- queries `redistevents.ProtocolNames()` |
| `receive-event-type` | Value is a valid BGP event type | Yes -- queries registered event types |
| `send-message-type` | Value is a valid send type (update, refresh, etc.) | Yes -- base types + plugin-registered |
| `nonzero-ipv4` | Valid IPv4, not 0.0.0.0 | No |
| `literal-self` | Literal string "self" | No |
| `community-range` | Community in ASN:value format, both parts uint16 | No |

<!-- source: internal/component/config/validators.go -- validator implementations -->
<!-- source: internal/component/config/validators_register.go -- RegisterValidators -->

### Pipe-Separated Validators

A single `ze:validate` argument can contain multiple validator names separated by `|`.
The value passes if ANY validator accepts it. Completions are the union of all
validators' `CompleteFn` results.

```yang
leaf next-hop { type string; ze:validate "nonzero-ipv4|literal-self"; }
```

This accepts either a valid non-zero IPv4 address or the literal "self".

<!-- source: internal/component/config/yang/validator_registry.go -- SplitValidatorNames -->

### Startup Integrity Check

`CheckAllValidatorsRegistered` walks the entire YANG tree at startup and verifies that every
`ze:validate` reference has a registered implementation. Missing validators abort startup.

<!-- source: internal/component/config/yang/validator_registry.go -- CheckAllValidatorsRegistered -->

### Where a validator actually runs

Declaring a `ze:validate` is not sufficient to make it run. `ValidateCustomSections`
iterates `validatedSections`, a list of top-level section names, and checks only
inside those, so an annotation under any other section never executes. A section
is a top-level container or a top-level list. `sectionData` reads either one, and
`ValidateTreeAllModules` checks each entry of a container or list section, its key included
(for example `table[<name>]` under `routing`).
The validators a component registers with `RegisterTreeValidator` run before this
walk, and the first refusal of one ends the check with no walk. So a named network
instance on a system that is not Linux is refused before its references are read.

<!-- source: internal/component/config/validate_sections.go -- validatedSections, sectionData -->
<!-- source: internal/component/config/yang/validator.go -- ValidateTreeAllModules, walkList -->

A daemon start from the stored configuration runs the walk through
`ReadConfigForStart`, and decides for each failure on its own (`excludeInvalidServiceBlocks`). It leaves out a refused
service or definition block. It keeps a refused closed block in the running
tree. It refuses the start when a failure belongs to no registered block. So a
start can run a configuration that the callers below refuse, and a closed block
that it keeps still breaks its rule.

<!-- source: cmd/ze/hub/main.go -- runYANGConfig -->
<!-- source: internal/component/config/loader.go -- ReadConfigForStart, LoadReloadConfig, LoadConfig -->
<!-- source: internal/component/config/service_blocks.go -- excludeInvalidServiceBlocks -->
<!-- test: internal/component/config/archive/rfc7950_start_path_test.go TestRFC7950StartKeepsARefusedClosedBlock -->

Every other caller refuses the whole configuration, so they reach one verdict on
the same bytes: a daemon reload (`LoadReloadConfig`) and `LoadConfig`, which
share one strict loader, `ze config validate`, and the SSH config editor's
`commit` and `commit verify` through `sectionErrors`. The editor
runs it over a clone pruned of inactive nodes (`activeTree`), as `LoadConfig`
prunes before it walks, and reports every failure as an error that blocks the
commit, bgp global failures excepted because its own bgp pass reports those
already. The editor builds that clone once per check (`validateCore`), and its
own YANG and peer pass and its BGP peer resolution read it too, and so do the
plugin verifiers of `Validate`; the plugin verifiers of `ValidateTransition`
read the previous and the candidate text parsed again
(`pluginVerifyTransitionError`), which `parseTreeWithYANG` prunes the same
way. Either way it is the configuration the daemon loads: a deactivated entry
is not verified, a deactivated peer is not counted against an active one at
the same remote address, and an active entry written beside a deactivated one
under the same key reaches a verifier under that key, never the generated key
the candidate stores it under. An issue is fixed at the editor prompt, where a
typed path reaches such an entry by that generated key, so the issues the
editor builds itself (the peer pass, the `ze:required` warnings, a section
walk refusal) name the entry, and address it in their fix, by the key the
candidate stores it under (`candidateKeys`, recorded on the clone before it is
pruned): the active `peer edge` beside an `inactive: peer edge` is `edge#1`
there, and its warning lands on its own line. A plugin verifier's or the BGP
peer resolution's message is the plugin's own text about the active
configuration, and names the key as written. The secret-placeholder checks
read the whole candidate, because commit writes deactivated blocks to the file
too.

<!-- source: internal/component/cli/validator.go -- Validate, ValidateTransition, validateCore, activeTree, sectionErrors, pluginVerifyTransitionError -->
<!-- source: internal/component/cli/validator_candidate_keys.go -- candidateKeys, candidatePath -->

The check above cannot see that: it asks whether the validator FUNCTION exists,
never whether the walk reaches it, so a dead annotation and a live one are
spelled identically and both pass. Three sections had dead annotations for as
long as they had existed, and the first one found was a DHCP `default-router`
that `ze config validate` accepted as `2001:db8::1`.

`ValidatorSectionCoverage` derives the declaring sections from the resolved
model and subtracts `validatedSections` and `knownUnwalkedValidatorSections`,
which records each deliberate exclusion against its reason.
`TestEveryValidatorSectionIsWalkedOrExcused` fails on anything left over, so a
new plugin that declares a validator under a new section is told rather than
shipping a rule that does nothing.

A section declares a rule only through an annotation that names a validator
with a `ValidateFn`, or one nobody registered (`annotationRefuses`). A
completion-only annotation (Completion-Only Validators above) refuses nothing,
so the walk has nothing to run for it and its section owes neither a walk nor
an excuse. The `firewall` section is that case: its only annotations are the
irr owner's `irr-as-set` suggestion on the firewall-irr AS-SET leaves.

Read the resolved model, never the YANG source: a `ze:validate` written inside a
grouping lands wherever that grouping is used, so the source cannot say which
section owns it. The derivation is also only as complete as the modules the
binary linked, and every plugin sits behind a feature build tag, which is why
the test asserts its recorded exclusions are present before it reads an empty
answer as good news.

<!-- source: internal/component/config/validate_sections.go -- ValidatorSectionCoverage, knownUnwalkedValidatorSections, annotationRefuses -->

Components can also register an original-tree validator with
`RegisterTreeValidator`. `ValidateCustomSections` calls these on the original
tree after inactive subtrees are pruned and before inheritance. Candidate parsing
does not run them: successive `set` commands may build a policy before adding
its final, but validation, commit and daemon load refuse that incomplete policy.
BGP registers its direction policy check here: every explicitly present
import/export container requires its
own `final accept` or `final deny`, including a global layer with no peers.
The peer builder repeats the check for callers that supply a tree directly.
The schema still declares the presence containers and mandatory final enumeration;
the registered boundary supplies the original path and corrective syntax.
`LoadConfig` runs this gate before publishing the candidate's environment.
The registered value validators use supplied values, schema constraints and
registries; plugin completion registrations do not add validation functions.
<!-- source: internal/component/config/tree_validators.go -- RegisterTreeValidator, validateOriginalTree -->
<!-- source: internal/component/config/validate_sections.go -- ValidateCustomSections -->
<!-- source: internal/component/config/loader.go -- LoadConfig -->
<!-- source: internal/component/bgp/config/register.go -- init -->
<!-- source: internal/component/bgp/config/redistribution.go -- validateFilterPolicies -->

At startup, `RegisterScopedTreeValidator` assigns a check to one fixed
block. `RegisterEntryTreeValidator` checks each entry of a list, including
an empty entry, and identifies each failure by its concrete key. For example,
a failure at `policy/address-group[bad]` leaves the other groups in place.
Validation, commit and reload still refuse the whole configuration.
A check of one entry that needs another part of the config uses
`RegisterLocatedTreeValidator`: its callback sees the whole tree and answers
several failures, each with its own block path. A failure without a block path
refuses the start as a whole.
The check of the configuration templates is such a validator. It follows the
`ze:config-template` mark, so it judges the templates of any module and names
none ([where Ze checks a template](tokenizer.md#template-placeholders)).
<!-- source: internal/component/config/register_template_check.go -- refuseTemplateSources -->
<!-- source: internal/component/config/tree_validators.go -- RegisterScopedTreeValidator, RegisterEntryTreeValidator, validateOriginalTreeAll -->
<!-- source: internal/component/config/tree_validators_located.go -- RegisterLocatedTreeValidator, TreeFailure -->
<!-- source: internal/component/config/loader.go -- LoadConfigForStart, LoadConfig -->

`RegisterServiceBlock` identifies a service that can stay down.
`RegisterDefinitionBlock` identifies a named entry that other blocks can
reference. Startup removes the failing blocks from memory and checks the
remaining tree again. The reference source can ask `ReferenceContext.LeftOut`
for a definition's original refusal by data path. When a service names that
definition, its `ExcludedBlock.LeftOut` points to the definition and its fix.
This distinguishes a bad definition from a name the operator never defined.

`RegisterClosedBlock` identifies a block whose reader refuses whatever it
cannot decide, so dropping it would permit more than keeping it. Startup leaves
such a block in the tree, does not judge it again, and records an
`ExcludedBlock` whose `KeptEffect` is the clause the registration gave: what the
block does until it is corrected. The key of a closed list entry is the
operator's text and is read as data, never as a path, so an entry named `a][b`
is kept too. Each authorization profile is a closed block. One that holds an
entry no command can be compared with, such as a pattern that does not compile,
is refused by validation, commit and reload. A start keeps it, its broken deny
entry denies every command that reaches it, and the log and `ze doctor` report
the profile under `doctor-service-not-started`.

The fix of a kept block ends in a commit. A managed device refuses a commit, so
on a managed start the fix names the hub's copy of the configuration instead.
It also names the way through `request fleet disable`, because the kept block
can be the one that keeps the device from its hub. A device corrected that way
holds its own configuration until the hub adopts it, which the fix says too.
<!-- source: internal/component/managed/doctor.go -- KeptBlockFix, fixOnHub -->
<!-- source: internal/component/config/service_blocks.go -- RegisterClosedBlock, matchTreeFailure, keptBlocks -->
<!-- source: internal/component/config/infra/register.go -- init -->
<!-- source: cmd/ze/hub/service_not_started.go -- excludedBlockReport, keptBlockRefusal -->

For a service's own validation failure, startup preserves the public problem,
reason and fix from the validator so `ze doctor` can show them. For a sensitive
leaf, startup keeps only the message that passed through redaction.

The five service and protocol address-group consumers each register a scoped
service block (`anomaly/shape`, `ddos/detect`, `service/geodns`, `rsvp-te`,
and `vpn/ipsec`) and a scoped original-tree validator. Because
`excludeInvalidServiceBlocks` and strict `ValidateCustomSections` run
`validateOriginalTreeAll` before `referenceFailures` on each pass, every scoped
validator defers shared `policygroup.ResolveStatic` member and reference errors
(unknown or broken `@group`, a group whose members come from a source other
than `cidr`, host bits, bare `none` keys, all-empty lists) via
`policy.DeferAddressValidationToReferenceWalk` or `ipsec.ErrPolicyGroupResolve`.
That deferral lets `referenceFailures` isolate an invalid
`policy/address-group[*]` definition block first, preserving
`ExcludedBlock.LeftOut` cause propagation, while still enforcing
consumer-specific invariants (DDoS and GeoDNS collisions, RSVP-TE IPv4-only
checks, IPsec pair ceilings, combination closure, and SPD family compatibility)
once static resolution succeeds.
<!-- source: internal/component/config/service_blocks.go -- RegisterDefinitionBlock, RegisterServiceBlock, excludeInvalidServiceBlocks, ExcludedBlock -->
<!-- source: internal/component/config/validate_sections.go -- referenceFailures -->
<!-- source: internal/component/config/yang/reference_context.go -- ReferenceContext -->
<!-- source: internal/component/policy/validate_statement.go -- DeferAddressValidationToReferenceWalk -->
<!-- source: internal/component/ike/ipsec/policy_group.go -- ErrPolicyGroupResolve -->
<!-- source: internal/plugins/anomaly/shape/config.go -- validateShapeTree -->
<!-- source: internal/plugins/ddos/detect/config.go -- validateDetectTree -->
<!-- source: internal/plugins/geodns/source.go -- validateGeoDNSSources -->
<!-- source: internal/plugins/rsvpte/policy.go -- validateRSVPTEReservationPolicy -->
<!-- source: internal/component/ike/engine/config.go -- validateIPsecConfigTree -->

The policy plugin sets `HoldsBoot` for the whole `policy` root. A data-plane
mismatch that would remove even one policy route stops startup. This check
is separate from the validation that isolates a malformed group.
<!-- source: internal/component/policy/register.go -- init -->
<!-- source: internal/component/config/dataplane_start_exclude.go -- leavesOutBootHolder -->

Two tests walk the linked schema, including augments and unions. For each
`policy:address-member` leaf, the owning plugin must receive `policy` in
`ConfigSectionRoots()`. The leaf must also match a registered block through
`MatchServiceBlock` or fall under a root whose owner sets `HoldsBoot`.
<!-- source: internal/component/plugin/registry/registry.go -- ConfigSectionRoots -->
<!-- source: internal/component/config/service_blocks.go -- MatchServiceBlock -->
<!-- source: internal/component/policy/address_pairing_test.go -- TestAddressMemberLeavesReadPolicy, TestEveryAddressMemberLeafHasBlock -->
<!-- source: internal/component/policy/address_holds_boot_test.go -- TestPolicyRegistrationHoldsBoot -->

The mandatory check (RFC 7950 Section 7.6.5) is not bound by that list.
`mandatoryFailures` walks every other top-level section present in the config,
containers and lists alike (a `routing { rule ... }` entry owes its mandatory leaves),
the set `Validator.Sections` derives from the compiled schema, and keeps only
the missing-mandatory errors, so no custom validator gains reach through it.
`bgpMandatoryFailures` does the same for the whole bgp section, peer and group
entries included. It counts a global value every session inherits as present,
and only a global one: a node missing inside a `peer[...]` or `group[...]`
entry is refused. RFC 7950 Section 7.6.5 makes the list entry that leaf's
closest ancestor, and the entry exists, so the leaf must exist in it.
`ResolveBGPTree` does merge the bgp defaults and the group's fields into each
peer, so a value a group sets reaches its peers at run time, but the check does
not count it: the owner's ruling on inherited values covers the global
router-id and local ASN only. A future mandatory peer-level leaf that only the
group sets is therefore refused, and needs an owner ruling when it lands. A
bgp section with no peer and no group answers as carried for the leaves
`bgpSessionPathOf` names, router-id and the local ASN: the section is accepted
and does nothing, so no session consumes them. The inheritance ruling binds
only once a session exists. Any other global leaf stays required there. A peer `create bgp peer`
builds later is refused by `createdPeerSettings` when it resolves no router-id,
and by the peer parser when it resolves no local AS. An
entry path never counts as carried, because `EverySessionCarries` looks its
`peer[...]` segment up as a session field and no session holds one. A section
absent from the config is not walked, which is the reading libyang's
`LYD_VALIDATE_PRESENT` takes.

<!-- source: internal/component/config/validate_sections.go -- mandatoryFailures -->
<!-- source: internal/component/config/validate_mandatory_bgp.go -- bgpMandatoryFailures, EverySessionCarries -->
<!-- source: internal/component/bgp/config/resolve.go -- ResolveBGPTree -->
<!-- source: internal/component/bgp/reactor/reactor_peers.go -- createdPeerSettings -->
<!-- source: internal/component/config/yang/validator_mandatory.go -- Sections -->

A case of a choice is the closest ancestor of the mandatory nodes it holds,
and RFC 7950 Section 7.6.5 owes them only once any node of that case exists in
the data. A case never appears in the data under its own name: its nodes sit
in the map of the node that holds the choice, while the linked schema keeps them under
choice and case nodes. `walkTree` therefore finds a data key through
`Cursor.DataChild`, which descends through each choice and case, so the data a
case holds is type-checked like any other. `requireMandatoryChildren` checks each
case that has a node present (`requireMandatoryInPresentCases`) and skips the
others. A gre tunnel with no `remote ip` is refused with the path
`interface/tunnel[<name>]/encapsulation/gre/remote/ip` and the `set` command
that adds it. Defaults follow the same case. Ordered cursors yield the data nodes of each case
under the node that holds the choice. The container or list retains a
cursor for each one, whose parent chain names its case and choice. `ApplyDefaults` fills the default of such a
leaf, or creates such a non-presence container, only while
`yang.CaseInEffect` answers that its case is in effect: the case holds data
and no other case does, or no case holds data and it is the choice's default
case (RFC 7950 Sections 7.6.1 and 7.9.3). A presence container or a list that
a case holds is filled only when it already exists, so the case does not
decide for it. The reference walk asks the same predicate.

<!-- source: internal/component/config/yang/validator_mandatory.go -- requireMandatoryChildren, requireMandatoryInPresentCases -->
<!-- source: internal/component/config/schema_defaults.go -- ApplyDefaults, choiceMembers -->
<!-- source: internal/component/config/yang/compiled_case.go -- CaseInEffect -->
<!-- source: internal/component/config/yang/cursor.go -- Cursor.DataChild -->
<!-- source: internal/component/config/yang/validator.go -- walkTree -->

#### Service blocks in shared containers

When two services share a container, the owner can call
`RegisterServiceChildren` with the container path, the service name and
the names of its immediate children. Include the listener alongside the
access lists that guard it. A refusal under any named child removes all
the named children present in memory. Startup records one `ExcludedBlock`
at the container path and keeps the container and its other children.
<!-- source: internal/component/config/service_blocks.go -- RegisterServiceChildren, excludeInvalidServiceBlocks -->
<!-- source: internal/component/config/service_children_test.go -- TestChildrenBlockRemovesItsChildrenOnly -->

The most specific registration still wins. For example, a block covering
`server`, `allow-from` and `deny-from` under `bus/hub` can coexist with
`bus/hub/server[*]`. A bad certificate in one server entry removes just
that entry. If an access list also fails, the listener block absorbs the
server refusal and removes every configured server. A failure in
`bus/hub/client[*]` keeps its own report.
<!-- source: internal/component/config/service_blocks.go -- MatchServiceBlock, groupScopedFailures, excludedAncestor -->
<!-- source: internal/component/config/service_children_test.go -- TestChildrenBlockEntryPrecedence -->

#### One entry of a listener list

Each service with a `ze:listener` list registers two blocks: its own container, and
each entry of the list (`environment/ssh` and `environment/ssh/server[*]`). A start
therefore leaves out the entry that is refused, whatever the reason, and the
service serves its other entries. When every entry is refused, the start leaves
out the whole service and one record carries each cause: an empty list would make
the service listen on its default address, which nobody wrote. A service whose list
sits in a shared container (`RegisterServiceChildren`) keeps one record per entry.
<!-- source: internal/component/config/listener_start_exclusion.go -- settleListenerEntries, excludeWholeService -->
<!-- test: internal/component/config/infra/listener_instance_test.go TestListenerLeafInEveryService, TestListenerRegistrationsNameAService -->

The record of one entry names its service in `ExcludedBlock.ListenerOf`. An
accepted reload clears that record only when the hub moves the listeners of the
service, which `migratedServices` in the hub states. The record of an entry of any
other service stays until a restart, and its fix names one.
<!-- source: cmd/ze/hub/listener_migrate.go -- migratedServices, migratesListenersOf -->
<!-- source: cmd/ze/hub/listener_not_started.go -- listenerFollowsReload -->

### Layer 3: Plugin config verifiers

A plugin declares `InProcessConfigVerifier` on its registration and receives its
own config subtree, before and after, at `VerifyPluginConfig` and
`VerifyPluginConfigContentTransition`. It sees the active config under its root
after the engine removes daemon-only subtrees such as `pki/local-ca`. A rule
comparing two delivered leaves lives here. The verifier has no peer population.
Static validation and config commits use it. Daemon startup uses the
configuration callback for hand-edited files.

<!-- source: internal/component/config/plugin_verify.go -- VerifyPluginConfig, VerifyPluginConfigContentTransition -->
<!-- source: internal/component/config/plugin_config_view.go -- PluginConfigMap -->

### Layer 4: The BGP peer pipeline

`bgp` is deliberately absent from `validatedSections`, because the BGP tree has
a deeper walk of its own: `PeersFromConfigTree` resolves the group and peer
layers, builds each peer's settings and filter chains, and validates the result.
A rule that must see a peer's role AND its filter chains at the same time lives
there, and nowhere else can: the role is one plugin's leaf and the chains are
another's, and only the peer pipeline holds both.

Five doors reach it, so one rule answers on every path an operator takes:
daemon startup and reload through `CreateReactorFromTree`, `ze config validate`
and `ze doctor` through `infra.ValidateBGPPeers`, the SSH config editor's
`commit` through `bgpPeerErrors`, and the web editor's commit through the
pre-commit validator the daemon injects into every editor it hands out
(`newEditorFactory` passes `config/cli.ValidateContent`, which calls the same
seam).

The engine names a peer by its list key in the tree it was handed. A refusal
its peer parser makes of one statically configured peer is an
`infra.BGPPeerRefusal`: it holds the peer's key apart from what is refused, and
for a missing local address the setting that ends the refusal. The SSH editor's
check judges the active configuration, where a peer written beside a
deactivated twin carries the key as written, so it reads that refusal and names
the peer by the key the candidate stores it under (`edge#1`), the one a typed
path reaches. When the refusal names a setting, the issue's fix is the `set` of
that setting under the peer. Every other refusal of the peer pipeline (a filter
chain, a route, the group and peer resolution, a dynamic group's template) is
shown in the engine's words, with the key as written.

The editor door runs the check over the tree the commit is about to WRITE, not
over the draft. `Editor.SaveDraft` validates the committed configuration with
this session's changes, which is what its commit would write, so a colleague's
saved mistake never refuses a save. Another commit can still come between, and a
save leaves out a change that does not fit, so `validateStagedTree` runs at each
of the two commit writes and makes the checked config and the staged config the
same config.

<!-- source: internal/component/bgp/config/peers.go -- peersAndDynamicGroups -->
<!-- source: internal/component/bgp/config/bus_requirements.go -- validatePeerProcessCapsOnGraph -->
<!-- source: internal/component/config/infra/bgp.go -- ValidateBGPPeers -->
<!-- source: internal/component/cli/validator.go -- bgpPeerErrors -->
<!-- source: internal/component/config/infra/bgp.go -- BGPPeerRefusal -->
<!-- source: internal/component/bgp/reactor/config.go -- peerRefusal -->
<!-- source: internal/component/cli/validator.go -- engineRefusalIssue -->
<!-- source: internal/component/cli/editor_commit.go -- validateStagedTree -->
<!-- source: cmd/ze/hub/editor_adapter.go -- newEditorFactory -->

### Claim Completeness Gate

Validation says a config value is well formed. It does not say the value reaches
anything. Delivery is claimed per path: `Server.reloadConfig` selects the plugins
whose `WantsConfigRoots` match the changed paths, and those hold both the roots a
plugin owns (`ConfigRoots`) and the roots it only reads (`ConfigReads`), so a
read root such as `pki` claims its subtree for every reader. The gate also
counts a schema handler path as a claim. Such a claim says that a schema names
the path. It does not prove delivery, because the daemon routes no config by
handler path. A daemon
component can also register a direct claim when it reserves a subtree for its
own consumption. For example, PKI registers `pki/local-ca` even on a build with
no plugins that request the `pki` root. An unmatched path is stored and
delivered nowhere, with one Info log line.

`TestConfigSchemaRootsClaimed` closes that hole at build time. It resolves the
full config schema through the YANG loader, joins plugin paths, schema handler
paths and direct daemon claims, and fails when the union leaves a subtree
unclaimed. `TestConfigRootsPhantomClaims` runs the inverse: a declared config root
that names no schema node never matches, so the plugin that declared it is never
selected. Both inventories are read live, so neither can drift from a list.

A subtree that a component reads straight from the config tree, rather than
through the plugin RPC, is recorded in `allowlist.json` with a reason and the
consuming symbol. The entries are `bus`, `storage`, `telemetry`, and each
`environment` subtree that no plugin claims. `system` is not one: the
container plugin reads it (`system name-server`, through
`RegisterSiblingConfigRead`), so it is claimed. The hub reads the listener blocks (`web`, `ssh`, `mcp`, and the
rest) through their own extractors, and the config loader pushes the other
blocks into the env layer through `ExtractEnvironment`. An entry without a
reason and an owner is a failure, and so is an entry whose path is now claimed.

At run time `ze doctor` judges one config on one build and reports
`doctor-config-root-unclaimed` for a configured subtree this binary delivers to
nobody. That covers what the build-time gate cannot see: a plugin compiled out,
or one that failed to load.

`./le config unread-leaves report` is the advisory companion. It reports YANG leaves
whose kebab name appears in no string literal of the owning package, which is a
candidate for "delivered but never read". The signal is a heuristic, so it exits
0 and sits in no verify stage.

<!-- source: internal/component/config/claims/claims.go -- Audit -->
<!-- source: internal/component/config/schema/cli/claims.go -- ConfigHandlerPaths -->
<!-- source: internal/component/config/plugin_config_view.go -- DaemonConfigSubtreePaths -->
<!-- source: internal/component/plugin/all/config_claims_test.go -- TestConfigSchemaRootsClaimed -->
<!-- source: internal/component/doctor/checks_config_claims.go -- checkConfigClaims -->

### Checking Go values against a YANG enumeration

When Go uses enum values to select handlers or settings, put
`// enumeration: yang <module>/<leaf-path>` directly above the switch, const
block, map, slice, or array that holds the choices. For example,
`// enumeration: yang ze-hub-conf/environment/looking-glass/auth-mode` ties the
looking-glass authentication mode choices to that leaf. The Go package can keep
its own handlers without loading the schema.
<!-- source: internal/component/config/lg_transport.go -- LGAuthModeOpen -->

`./le arch enumeration check` compares those choices with the registered
leaf, including enums with only two values. It reads switch cases, map keys,
slice or array elements, and const values. A choice can be a string literal
or a string constant from the same package. The check reports each value
missing from Go and each extra Go value. It also reports a directive that
names a missing leaf, points to a non-enum node, or has no Go declaration
or switch to check.
<!-- source: internal/le/arch/enumeration/corpus.go -- yangEnumerations -->
<!-- source: internal/le/arch/enumeration/yang_mapping.go -- checkMappings, vocabularyExpressions -->

The compiled YANG files are not judged, because they are the schema the gate
reads its enumerations from. They are left out only after the generator's own
check proved every file against its `.yang` sources. A stale, edited or missing
file refuses the gate, and `./le yang glue update` regenerates it.
<!-- source: internal/le/arch/enumeration/generated.go -- verifiedYANGGlue -->

---

## 5. CLI Completion

The CLI completer walks the **config schema tree** to determine what is valid at each cursor position.
The type library (`ze-types.yang`) is not walked directly; its types are resolved into the config
tree when the module is compiled.

<!-- source: internal/component/cli/completer.go -- Completer, Complete -->

### Node Completion

When the user presses Tab at a position in the config tree, the completer navigates to the current
context path in the YANG tree and offers the valid child nodes (containers, lists, leaves) as
completions. This is how config keyword names appear in autocomplete. The menu is sorted by
name (`getSortedChildren`), where a printed block follows definition order: a menu is what may
be typed, scanned for a name.
<!-- test: internal/component/cli/completer_order_test.go TestCompletionOrderUnchanged -->

After `insert`, a plain leaf is left out, because `insert` places a leaf-list
member or moves a list entry: the menu holds the containers, lists and
leaf-lists of the place, and the key leaves that go on with an entry address.
<!-- source: internal/component/cli/completer_insert.go -- completeInsertPath, insertPathWords -->
<!-- test: internal/component/cli/model_commands_insert_test.go TestInsertCompletionOffersOnlyTargets -->

### Value Completion

When the cursor is at a leaf value position, three sources are checked in priority order:

| Priority | Source | When Used | Example |
|----------|--------|-----------|---------|
| 1 | `ze:validate` `CompleteFn` | Leaf has `ze:validate` with a registered `CompleteFn` | Address families from plugin registry |
| 2 | YANG enum values | Leaf type is `enumeration` | `origin`: igp, egp, incomplete |
| 3 | Type hint | Neither of the above | `<ipv4-address>`, `<0-65535>` |

<!-- source: internal/component/cli/completer.go -- valueCompletions, validateCompletions, TypeHint -->

**Why `ze:validate` takes priority over enum:** If a developer sets `ze:validate` on an enum leaf,
they want dynamic completion from runtime state, not the static enum values. The `CompleteFn`
queries whatever is currently registered (families, event types, send types), reflecting the
plugins that are actually loaded.

Each offered value is labeled `valid value` unless the validator carries a
`DescribeFn`, which returns the meaning of one value. A value that `DescribeFn`
does not know keeps the generic label. A candidate whose `DescribeFn` returned
a non-empty comment is marked `Suggested` on `contract.Completion`. When such
a commented suggestion is the sole remaining candidate, interactive surfaces
(the terminal editor, the web command bar, and the web terminal) show it with
its comment on the first Tab and apply it on the next Tab or Enter; command
words and candidates with no per-value comment still complete at once.

### List Key Completion

The editor reads an entry address immediately after the list name, even
when the list is the first node in the path. A list keyed by an address
member accepts a bare host in `edit`, `activate`, `deactivate` and `delete`.
For example, `192.0.2.7` selects the entry stored as `192.0.2.7/32`.
<!-- source: internal/component/cli/completer.go -- getEntry -->
<!-- source: internal/component/cli/completer_validate.go -- validateTokenPath -->

A list key is not a leaf value, so `listKeyCompletions` answers it rather than
`valueCompletions`. It offers the wildcard `*`, then the keys the config already
holds.

**A list keyed by an `enumeration`, a reference leaf, or a key leaf that
declares `ze:validate` suggestions (`yang.RegisterSuggestion`) also offers the
keys nobody has created yet**, after `*` and existing entries, omitting any key
already present in the configuration:

- An enumeration key offers each unused enum value carrying the `ze:help` its
  `enum` declares.
- A single-leaf reference key (`leafref` or `ze:reference`) offers each
  configured target instance not yet taken (`referenceKeyVocabulary`).
- A single-leaf key carrying `ze:validate` with a `CompleteFn` offers each
  suggested key in declaration order with its `DescribeFn` comment
  (`suggestionKeyVocabulary`). Suggestions refuse nothing: any other value the
  key's YANG type admits remains accepted.

For every other list the set of keys is what the operator created, so there is
nothing more the schema can offer and the placeholder hint `<value>` is shown
instead.

The help text for an enumeration is read off the parse-tree type statements: the resolved
`EnumType` keeps only the name and the value. An enumeration that arrives
through a typedef, in whichever scope the typedef sits and through however many
typedefs, completes with the help the typedef's own `enum` statements declare,
because goyang leaves the typedef's type statement at `YangType.Base` when it
resolves the reference and `yang.EnumValueSummaries` follows that chain. A value
declared with no `ze:help` completes with no help rather than with the wrong
help.

<!-- source: internal/component/cli/completer.go -- listKeyCompletions, enumKeyVocabulary, referenceKeyVocabulary, suggestionKeyVocabulary -->
<!-- source: internal/component/cli/model_keys.go -- isCommentedSuggestion, handleTab -->
<!-- source: internal/component/web/cli.go -- HandleCLICompleteWithSource -->
<!-- source: internal/component/web/assets/cli.js -- isCommentedSuggestion, doComplete, doTermComplete -->

### Ghost Text

The completer also provides ghost text (inline suggestions) for partial input, showing what
would complete the current word.

---

## 6. CLI Mapping

YANG constructs map to CLI syntax as follows:

| YANG Construct | CLI Syntax |
|----------------|------------|
| `container foo` | `foo` (enters context) |
| `list foo { key "name" }` | `foo <name>` |
| `leaf bar` | `bar <value>` |
| `leaf-list baz` | `baz <value>` (repeatable) |
| `presence container` | `foo` (no value, enables), or `foo <word>` where its owner takes a word, such as `graceful-restart disable` |
| `leaf { type empty }` | `foo` (flag, no value). `foo true` is also read, so value-form output round-trips. Any other word is refused, because the flag would be set whatever the word said |

### Leaf-List Editing Semantics

Plain leaf-lists (`leaf-list` without `ze:syntax`, compiled to
`ValueOrArrayNode`) use JunOS-style member operations in every editing mode:

| Command | Effect |
|---------|--------|
| `set <path> <member>` | Adds one member (idempotent; never replaces the list) |
| `delete <path> <member>` | Removes one member |
| `delete <path>` | Removes the whole leaf-list |
| `insert <path> <member> first\|last\|before <ref>\|after <ref>` | Adds at an exact position |
| `deactivate <path> <member>` / `activate <path> <member>` | Toggles one member in place |

A plain leaf-list is a **set**: repeated values are deduplicated on parse
(`Tree.AppendSlice`). A leaf-list that models an ordered **sequence** whose
duplicate values are meaningful (AS_PATH prepends, MPLS label stacks) must carry
the `ze:ordered` extension so the parser preserves duplicates
(`Tree.AppendSequence`). Without it, `as-path [ 65001 65001 65001 ]` collapses to
a single `65001` and silently drops the prepends. Because deactivation is
value-keyed, a repeated member of an ordered leaf-list cannot be deactivated
individually — `DeactivateMultiValue` rejects it rather than blank every copy.
<!-- source: internal/component/config/tree.go -- AppendSlice / AppendSequence -->

**Invariant: leaf-list nodes MUST use the multi-value Tree API
(`AddMultiValueMember`, `RemoveMultiValueMember`, `SetSlice`,
`InsertMultiValue`) in every write and apply path.** Every serializer reads
the multi-value store; a value stored through the scalar `Set` is silently
dropped on the next serialize. The scalar map only carries a joined copy,
synchronized by the multi-value API for `Get()` callers.
<!-- source: internal/component/config/tree.go -- AddMultiValueMember, RemoveMultiValueMember -->
<!-- source: internal/component/config/setparser.go -- walkAndSet ValueOrArrayNode member merge -->

When a leaf-list's reference source returns an `EmptyList` error, writing
`[ ]` or deleting the last member keeps the list present for validation.
Deleting the whole leaf removes it. For example, an absent address restriction
allows all addresses. An empty restriction fails validation. A group's own
`cidr` allows an empty list, so removing its last member leaves an empty
group. Lists whose sources allow an empty list keep the usual behavior of
dropping the leaf when the last member goes.

The schema records that rule through `yang.RejectsEmptyLeafList`. Writers
use `Tree.KeepEmptyList` for those leaves. The scalar mirror and a whole-list
draft assignment spell the empty list `[ ]`, since an empty assignment string
means deletion. `Tree.ToMap` carries the empty list as `[]string{}`. A quoted
empty string in `[ "" ]` remains one member for the source to check.
<!-- source: internal/component/config/tree.go -- KeepEmptyList, syncMultiValueToValueLocked, toMap -->

After a whole-list delete, the next member addition in that session starts
a new list. The draft records the new list as a replacement so replay
cannot bring back the committed members. Deleting the last member of an
address restriction also records a replacement, with the value `[ ]`.
<!-- source: internal/component/cli/editor_leaflist.go -- sessionSetsWholeLeaf, rewriteWholeLeaf -->
<!-- source: internal/component/cli/editor_commands.go -- deleteRewritesWholeLeaf, storeLeaf -->

Other individual member edits use per-member tracking. Each add or remove records one
metadata entry with `MetaEntry.Member` set, so concurrent sessions adding
different members never conflict, and commit applies each member operation
idempotently. Ordered operations (insert position, deactivate, activate) are
recorded as structural ops (`insert-member`, `deactivate-member`,
`activate-member`) so the exact position survives the change-file → draft →
commit chain.

Two sessions can add the same member, and that is no conflict. The draft then
has one `set` line for each of them, or one `nop` line when the member is
inactive, each with the prefix of its session. The list still holds one member,
and a commit or a discard of one session leaves the line of the other. A
`ze:ordered` list can hold copies of a member: further lines of one session are
copies, and the first line of another session is only its ownership.
<!-- source: internal/component/config/serialize_set.go -- writeLeafListMemberLines -->
<!-- source: internal/component/config/setparser_meta.go -- sessionMemberCopies -->
<!-- test: internal/component/config/leaflist_member_test.go TestLeafListMemberKeepsEveryOwner -->
<!-- test: internal/component/cli/editor_leaflist_test.go TestCommitKeepsAMemberAnotherSessionAdded, TestDiscardLeavesAMemberAnotherSessionAdded -->

Per-member deactivation is stored **out-of-band** on the `Tree`
(`inactiveMembers`, sibling to the member slice): the member value itself is
never rewritten, so it stays clean for every reader. Effective-config accessors
(`GetSlice`/`GetMultiValues`/`ToMap`) return active members only; the structural
view (`GetMultiValuesState`) reports every member with its deactivation flag.

Two on-disk input forms deactivate a member, and both are accepted:
- the canonical **statement** form the serializer emits — the member stays bare
  in the leaf/`set` line plus a follow-up `inactive: <leaf> <member>`
  (hierarchical) or `nop <path> <member>` (set-format) line;
- the compact **inline** form `<leaf> [ inactive:MEMBER ... ]`, normalized at the
  parse boundary into the out-of-band marker.

Serialization always emits the statement form (active members as `set`,
deactivated as `nop`) — a raw `inactive:` item is never written to a value.
Trade-off of the inline form: a member value that legitimately begins with
`inactive:` can only be expressed via the statement form.
<!-- source: internal/component/config/tree.go -- Tree.inactiveMembers, GetMultiValuesState -->
<!-- source: internal/component/config/parser_list.go -- stripInactiveMemberPrefix (inline-form normalization) -->
<!-- source: internal/component/config/meta.go -- MetaEntry.Member -->
<!-- source: internal/component/config/change_file.go -- StructuralOpInsertMember -->
<!-- source: internal/component/config/serialize_set.go -- writeLeafListMemberLines, emitValueOrArrayNop -->

### Who may change the candidate

The config editor authorizes each config-mode verb that changes the
candidate, the store or the running configuration, when its surface installs
an authorizer (`Model.SetConfigAuthorizer`). The check runs in
`dispatchCommandWords`, which every config-mode line reaches: `top <command>`
comes back through it with its inner command, the operational-mode shortcut
that enters config mode on `set` dispatches the same line, and a pipe accepts
`show` alone. It runs before the verb's handler, so a refused line leaves the
candidate and the store as they were.

The verb table (`cli.ConfigPermission`) is the one declaration of which verb is
asked about with which string; the web terminal reads it too:

| Verbs | Permission |
|-------|------------|
| `set`, `activate`, `resume` | `config set` |
| `delete`, `deactivate` | `config delete` |
| `commit` | `config commit` |
| `discard` (`discard session` included) | `config discard` |
| `rollback` | `config rollback` |
| `rename` | `config rename` |
| `copy`, `insert` | `config add` |
| `save`, `load` | `config save` |

Every other verb (`edit`, `up`, `top`, `show` and `show sessions`, `option`,
`help`, `exit`) changes nothing and is never asked about. A session on a named stored
configuration asks with the string, a space, then the name (`config commit
client-edge.conf`). A refusal reads `command restricted by access control:
<permission>`, wraps the dispatcher's `ErrUnauthorized` and ends with the fix
line. The SSH session factory installs the authorizer bound to the
connection's login, and plain `ze config edit` opens such an SSH session, so
it is authorized the same way. The attached console and `ze config edit` in
its file mode (`-f`) and backup mode (`--backup`) authenticate nobody and
install none, so every verb runs there.
<!-- source: internal/component/cli/config_permission.go -- ConfigPermission, authorizeConfigVerb, configRefusal -->
<!-- source: internal/component/cli/model_commands.go -- dispatchCommandWords -->
<!-- source: internal/component/cli/model.go -- SetConfigAuthorizer -->

### CLI Help from YANG

A config leaf's `ze:help` summary and its type constraints generate its help text:

```
ze(edit)# hold-time ?
  <0, 3-65535>    Hold time in seconds (RFC 4271: 0 or >= 3)
```

#### A command node declares two help texts

A command node in a `-cmd.yang` module declares its help in two statements, and
each one answers a different question.

| Statement | Holds | Read by |
|-----------|-------|---------|
| `ze:help` | the one-line SUMMARY of the command | every surface that shows a command on one line: a list row, a table cell, and the message line under the interactive completion menu |
| `description` | the LONG explanation of that one command | the help page for that command, and the box that Tab opens in the interactive CLI |
<!-- source: internal/component/cli/model_render.go -- warningText, renderExplanationBox -->

`Resolved.mergeYANGEntry` (`internal/component/config/yang/command.go`) writes them to
`command.Node.ShortHelp` and `command.Node.Description`. Neither field is derived
from the other, and no reader shortens either one. A summary is authored short
because it is a summary.

#### An rpc declares the same two texts

An `rpc` statement carries the same pair, in the same two statements.
`ExtractRPCs` (`internal/component/config/yang/rpc.go`) writes them to
`RPCMeta.ShortHelp` and `RPCMeta.Description`.
<!-- source: internal/component/config/yang/rpc.go -- ExtractRPCs -->

`TestExtractRPCs` in `internal/core/ipc/yang_test.go` uses resolved fixture
modules to compare the extracted names, module names and exact help texts.
It also covers identical RPC names in different modules, either help text
being absent, and a loaded module with data and a notification but no RPCs.
The fixture expectations do not track the installed plugins' RPC inventory.

Both command and RPC readers take the summary from the compiled node’s
`ze:help` extension and the explanation from its `Description`.

`./le doc yang-contract help-shape` checks command and RPC summaries: each is
one sentence of 25 words at most, on one line, with no semicolon and a full stop
at the end. The command reports the population it judges.

Extraction preserves an absent `description` as empty rather than inventing
one. The help-shape gate refuses an operator-visible command or RPC without
that explanation. If such a node reaches the help page, the page prints the
summary alone, and the interactive CLI says that the command declares none.
<!-- source: internal/component/cli/model_keys.go -- revealExplanation -->
<!-- source: internal/le/doc/yangcontract/helpshape.go -- judgePair -->

A command node with no `ze:help`, or a blank one, is refused, so no list
shows a blank cell. A compiled module is refused when ze is built, by
`./le doc yang-contract help-shape`. An external plugin's module is refused at
Stage 1 by the `help-texts` check, which names the plugin, the module and the
node path; a container a module compiled into ze also declares takes its
summary from there.
<!-- source: internal/component/plugin/stage1/stage1_help.go -- RefuseUnsummarizedCommandNodes -->

Two modules can contribute the same command path. `mergeHelpText` decides each
of the two fields on its own, in three cases:

- The module that marks the node executable states both halves of that
  command's help.
- An empty field takes what arrives.
- Two different non-empty values leave the first value in place. The merge logs
  `YANG command help text mismatch` and names the field that collided.

#### A config node declares the same two texts

A container, a list or a leaf in a config module declares the pair in the same
two statements. Each text reaches its own surface of the interactive CLI.

| Statement | Holds | Read by |
|-----------|-------|---------|
| `ze:help` | the one-line SUMMARY of the node | the message row under the completion menu, the tooltip of the web editor form, the node line of the published configuration reference and its `llms.txt` roots, `show yang tree --config \| json` as `short-help`, and every list that names the node |
| `description` | the LONG explanation of that node | the box `?` opens on the highlighted candidate, the block under the input in the web editor form, the paragraph under the node in the configuration reference, and `show yang tree --config \| json` as `description` |
| `ze:help` on an `enum` value | the one-line SUMMARY of that value | the value completion row for the leaf, `show yang tree --config \| json` as `values[].short-help`, and the value list under the leaf in the configuration reference |
<!-- source: internal/component/cli/completer.go -- entryShortHelp, entryDescription, valueCompletions -->
<!-- source: internal/component/cli/model_keys.go -- revealCandidateExplanation -->
<!-- source: internal/component/config/yang/cli/tree.go -- walkYANGEntry, yangEnumValues -->
<!-- source: internal/component/web/handler_config_leaf.go -- buildLeafField -->
<!-- source: internal/le/site/config.go -- writeConfigChildMirror -->

Every carrier fills the pair from the same two calls: `GetHelpExtension` for
the summary and the compiled node’s `Description` for the explanation. An enum
value's summary has one reader too, `EnumValueSummaries`
(`internal/component/config/yang/enum.go`), which reads the value’s own
`ze:help` from the compiled enumeration. The completer resolves it once per
leaf and serves every later keystroke from that cache. A value that declares
no `ze:help` renders an empty summary: nothing stands in for it, and nothing
derives one text from the other on any surface.

`matchChildren` and `matchEditTargets` put both texts on the `contract.Completion`
they build, in `ShortHelp` and `Description`. The reader of the extension is
`GetHelpExtension`, the one a command container and an rpc already use.

A node that declares no `description` declares no explanation. `?` then says
`<path>: no explanation is declared` on the message row. The summary does not
stand in for it: a box repeating the row is the defect this split removes.

##### Help on shared containers

A container or list gets its `ze:help` and `description` from the module that
defines it. An augment adds child nodes, each with its own help. For example,
`ze-iface-conf` supplies the interface and interface-list help. The CoS module
adds the profile bindings by augmenting the interface lists and their unit
lists. Compiling out CoS removes those bindings.

The `?` box displays the highlighted node's description. PgUp and PgDn page
through descriptions that exceed the terminal frame, and the box shows the
current row range when paging is needed.
<!-- source: internal/component/iface/yang/ze-iface-conf.yang -- interface owner -->
<!-- source: internal/plugins/cos/yang/ze-cos-conf.yang -- interface and unit augments -->
<!-- source: internal/component/cli/model_explanation.go -- explanationPage, scrollExplanation -->
<!-- source: internal/component/cli/model_render.go -- renderExplanationBox -->

---

## 7. File Organization

### Foundation Modules

```
internal/component/config/yang/coreyang/
    ze-extensions.yang      # Extension definitions
    ze-types.yang           # Shared typedefs and groupings
```

### Domain Schemas (registered via init())

```
internal/component/bgp/yang/
    ze-bgp-conf.yang        # BGP configuration tree
    ze-bgp-api.yang         # BGP RPCs

internal/component/hub/yang/
    ze-hub-conf.yang        # Hub/environment config

internal/component/config/system/yang/
    ze-system-conf.yang     # System config

internal/component/bgp/plugins/<name>/yang/
    ze-<name>.yang          # Plugin-specific config
    ze-<name>-api.yang      # Plugin RPCs (if any)
    ze-<name>-cmd.yang      # CLI command tree (if any)

internal/component/cmd/<name>/yang/
    ze-cli-<name>-api.yang  # CLI command RPCs
    ze-cli-<name>-cmd.yang  # CLI command tree
```

### Validation and Completion

```
internal/component/config/yang/
    default.go              # DefaultLoader, LinkRegisteredModules
    link.go                 # Linked schema resolution
    register.go             # Module registration (init() pattern)
    validator.go            # ValidateTree (recursive schema validation)
    validator_registry.go   # CustomValidator, ValidatorRegistry

internal/component/config/yang/compiler/
    loader.go               # YANG source parsing and validation (goyang)

internal/component/config/
    validators.go           # Validator implementations
    validators_register.go  # RegisterValidators()

internal/component/cli/
    completer.go            # YANG-driven CLI completion
    completer_command.go    # Command mode completion
```


## 8. Module Identity

| Element | Canonical | Anti-pattern |
|---------|-----------|--------------|
| Module name | `ze-<component>[-<kind>]`, matching the filename | `exabgp` (unprefixed; external-compat only) |
| Namespace | `urn:ze:<component>:<kind>`, where `<kind>` (`conf`, `cmd`, `api`) is always a final colon segment | `urn:ze:ddos-detect-conf` (kind fused with a hyphen), `urn:ze:role` (no kind segment) |
| Prefix | short, lowercase, unquoted, no hyphens, derived from the module | `prefix "bgp-mon-api";` (quoted, hyphens, abbreviated), `prefix updateshowcmd;` |
| `revision` | at least one `revision YYYY-MM-DD { description ...; }` | no revision statement |
| `description` | module-level `description` required | omitted |
| `organization` / `contact` | omitted; not a project convention, and present in only one legacy batch | adding `organization` to a new module |

`<component>` may contain hyphens for a multi-word name (`ddos-detect`,
`firewall-irr`). `internal/plugins/ddos/local/` is the current inconsistency:
its config module declares `urn:ze:ddos-local-conf` while its command module
declares `urn:ze:ddos-local:cmd`.

`zt` (ze-types) and `ze` (ze-extensions) are reserved prefixes.

goyang keys a module that declares a `revision` under TWO names, its bare name
and `<name>@<revision>`. `Resolved.ModuleNames` answers the bare name alone, so a
caller that counts what it walks counts each module once. Reach a module by its
bare name; the revision key is goyang's, not an identity Ze uses.

### Command-module naming is not converged

The `-cmd` (grammar tree) and `-api` (handler) modules for operational verbs
carry several names for the same verb: `ze-cli-monitor-cmd`
(`internal/component/cmd/monitor/yang/`), `ze-monitor-cmd`
(`internal/component/bgp/plugins/cmd/monitor/yang/`) and `ze-command-monitor-cmd`
(`internal/plugins/meta/yang/`) all exist, and `ze-bgp-cmd-log-api` names a
non-BGP command. Converging them is a rename that touches `//go:embed`,
`register.go` and the YANG dispatch keys, so it is tracked separately and is not
done piecemeal. A new command module for a verb takes the majority
`ze-cli-<verb>-cmd` form with a paired `-api`.

## 9. Value Typing

Use the shared typedef. Do not re-express the same constraint a second way.

| Concept | Use | Do not use |
|---------|-----|------------|
| IPv4, IPv6, or either address | `zt:ipv4-address`, `zt:ipv6-address`, `zt:ip-address` | raw `type string`; `type string; ze:validate "ipv4-address"` |
| IPv4, IPv6, or either prefix | `zt:prefix-ipv4`, `zt:prefix-ipv6`, `zt:ip-prefix` | `type string; ze:validate "ip-prefix"` |
| A prefix or a bare host, stored as a prefix | `zt:address` | guessing the type from the leaf name or the shape of a union |
| An address, `none` or an address group | `policy:address-member` from `ze-policy-conf.yang` | a local copy of the union or a check tied to one plugin |
| ASN, port | `zt:asn`, `zt:asn2`, `zt:port`, `zt:listener-port` | an inline `uint32` or `uint16` with a copied range |
| Community, route distinguisher, address family | `zt:community`, `zt:route-distinguisher`, `zt:address-family` | a per-module pattern for the same shape |
| MAC address | `zt:mac-address` | a per-plugin `ze:validate "mac-address"` |
| The name of a network instance | `zt:network-instance-name`, whose `ze:reference` accepts `default` and the instances the config declares | a local string type with a copied length and pattern |
| Duration or other dimensioned value | an unsigned integer leaf with a `units` statement | `type string` for a duration; the unit implied only in the description |

Three leaves that take either family are still strings with a `ze:validate`: the
prefix and the next-hop address of a static route (`ip-prefix`, `ip-address`),
and the next hop of a policy route (`ip-address`). The typedef pattern refuses a
scoped address such as `fe80::1%eth0`, which the static parser accepts as a next
hop, so moving them to the typedefs changes what a config may hold.

<!-- source: internal/component/config/validators.go -- IPPrefixValidator, IPAddressValidator -->
<!-- source: internal/plugins/static/config.go -- parseNextHop -->

`zt:address` accepts `zt:ip-prefix` and `zt:ip-address`. The file parser and
`set` store bare hosts as `/32` or `/128` in leaves, leaf-list members and list
keys. For example, when the key has type `zt:address`, the paths naming
`192.0.2.7` and `192.0.2.7/32` reach the same entry.

At each level of a nested union the first accepting branch wins. If a
`string` branch accepts `192.0.2.7` before the `zt:address` branch, Ze keeps
the spelling `192.0.2.7`. A prefix with host bits set also keeps its spelling
so the validator can report the value the operator wrote.

<!-- source: internal/component/config/setparser.go -- NormalizeLeafNodeValue, NormalizeLeafListMember -->
<!-- source: internal/component/config/list_key.go -- ParseListAddress, canonicalParsedListKey -->
<!-- source: internal/component/config/yang/reference_typedef.go -- ValueDerivesFrom -->

`ze:validate` is for runtime-determined valid sets: registered address families,
plugin names, IRR set references, or a union with a literal keyword
(`nonzero-ipv4|literal-self`). It does not duplicate a constraint that a native
`pattern`, `range` or `enumeration`, or an existing `zt` typedef, already
expresses. That is the contract stated on the `validate` extension in
`ze-extensions.yang`.

<!-- source: internal/component/config/yang/coreyang/ze-types.yang -- the typedef and grouping library -->
<!-- source: internal/component/config/yang/coreyang/ze-extensions.yang -- extension validate -->

## 10. Units

A leaf whose value carries a physical unit states that unit once, through the
YANG `units` statement, and keeps the leaf name unit-free. This supersedes any
unit-suffix-in-the-name guidance.

| Rule | Canonical | Anti-pattern |
|------|-----------|--------------|
| One mechanism | `type uint32; units milliseconds;` | the unit in the leaf name (`min-tx-us`, `spf-delay-ms`, `teardown-grace-seconds`) |
| Full word, unquoted | `units microseconds;`, `units seconds;`, `units bytes/second;` | `units "seconds";` (quoted), `-us`, `-ms`, `-secs` abbreviations |
| Integer, not string | `type uint32; units seconds;` | `type string` for a duration |
| Protocol-sane default | every dimensioned leaf carries a `default` set to the protocol's standard value (OSPF `hello-interval` 10s, `dead-interval` 40s, BFD tx and rx per RFC 5880) | no `default`, so omitting the leaf yields 0 or undefined timing |

```
leaf hello-interval { type uint32; units seconds; default 10; }
```

## 11. Network Endpoints

An endpoint, a place to bind or a remote to connect to, is two structured fields
from a shared grouping. A combined `"host:port"` string is never used.

| Endpoint kind | Grouping | Fields | Port type |
|---------------|----------|--------|-----------|
| Inbound bind (the service listens) | `uses zt:listener` plus the `ze:listener` extension | `ip` (local literal), `port`, `network-instance` (default `default`) | `zt:listener-port` (0 means OS-assigned) |
| Outbound target (the service connects out) | `uses zt:endpoint` | `address` (IP or hostname), `port` | `zt:port` (1..65535) |

`ip` is a local literal address (`zt:ip-address`); `address` is a remote host
that may be a name. The two field names encode that difference on purpose.
`host` is not used, and `ip` is not used for a remote target.

The local address a service sends from is the leaf `source-address`, reached
through `uses zt:source-address`. A service that sends over IPv4 alone uses
`zt:ipv4-source-address`, which declares the same leaf with an IPv4 type,
because a `refine` cannot change a type. A service writes what its own packets
do with the address in a `refine` of `description` and `ze:help`.

`refine` sets the per-service defaults for `ip` and `port`. The daemon, `ze
doctor` and the editor read them from the schema; "Refining a grouping" in
section 12 states what `refine` can change.

| Listener pattern | When |
|------------------|------|
| `container` + `ze:listener` + `uses zt:listener` | Single-endpoint services: web, SSH, MCP, LG, telemetry, BGP global listen |
| `list` + `ze:listener` + `uses zt:listener` | Named multi-instance listeners, such as the plugin hub server |
| `container` + `ze:listener` + a manual ip/port pair | Only when the ip type differs from the standard one. BGP peer-local is the documented exception: a union with an `auto` enum |

Every client-facing inbound service container uses `policy:source-access`
beside its listener list or bind leaves (`allow-from` and `deny-from`, both
inheriting reference validation from `policy:address-member`). A schema check
over `DiscoverListenerServices` (`TestEveryListenerServiceCarriesSourceAccess`)
refuses any `ze:listener` service with endpoint leaves that omits the grouping,
and `TestEveryServiceListSitsUnderABlockHoldingItsListener` verifies through
`ServiceBlockRemoves` that every socket service's lists sit under a registered
startup-exclusion block that removes the service's listener together with its
lists. WireGuard (`interface wireguard`, which carries `listen-port` with no
Ze-owned socket) receives the grouping by augment from `firewall-wireguard`.
See [Service source access lists](../../guide/source-access-lists.md).

<!-- source: internal/component/policy/yang/ze-policy-conf.yang -- source-access, address-member -->
<!-- source: internal/component/config/listener.go -- DiscoverListenerServices -->
<!-- source: internal/component/config/service_blocks.go -- ServiceBlockRemoves -->
<!-- source: internal/component/config/infra/source_access_schema_test.go -- TestEveryListenerServiceCarriesSourceAccess, TestEveryServiceListSitsUnderABlockHoldingItsListener -->

## 12. Structure, Toggles, Defaults and Layout

| Pattern | Use |
|---------|-----|
| `grouping` plus `uses` | Shared structure within or across components |
| `augment` | Only when a plugin extends another component's YANG |

A grouping can use other groupings. For example, `zt:key-lifetimes`
uses `key-window` for both send and accept times. Keep imports acyclic.
When two features can be built separately, put the shared declaration
in a module available to both. Test the resulting schema at each consumer.

`./le yang duplicates check` refuses a declaration written twice in the shipped
modules, and a typedef that only renames another. Copies that must stay apart
need an entry with its reason in `internal/le/yang/duplicates/allowlist.go`.
<!-- source: internal/le/yang/duplicates/duplicates.go -- duplicates -->

### Refining a grouping

A `refine` statement changes one node of the copy its `uses` makes. The grouping
and every other use of it stay as declared. Write one grouping and refine the
default per use, as `dns-tls` and `dns-https` do for the `listen-port` of
`dns-transport`, rather than a second grouping that differs by a default.

The compiler applies every substatement RFC 7950 Section 7.13.2 admits, and
refuses the module for one the target's kind does not take:

| Substatement | Target | Effect |
|--------------|--------|--------|
| `default` | leaf, leaf-list, choice | Replaces the defaults |
| `description`, `reference`, `config` | any node | Replaces it |
| `mandatory` | leaf, anydata, anyxml, choice | Replaces it |
| `presence` | container | Replaces it |
| `min-elements`, `max-elements` | leaf-list, list | Replaces it |
| `must` | leaf, leaf-list, list, container, anydata, anyxml | Adds a condition |
| `if-feature` | any of these, choice or case, except a list key | Adds a condition |
| An extension declared with `ze:refinable` | any node | Replaces the uses of that extension on the target. A refine that carries the extension more than once puts every use on the target, in the order written |

The argument is the path of the target from the grouping's top level, choice and
case names included. A path that names no node of the grouping is refused, even
when an augment put a node of that name beside the copy. When a grouping refines
a grouping it uses, the inner refine applies first and the outer one wins.
Refines apply after the augments and before the deviations, so a deviation reads
the refined property. One `refine` takes one `default`: the parser refuses a
second, so a leaf-list with several refined defaults cannot be written.

Once every refine has applied, a refined `config` is judged against the nodes
above and below its target (RFC 7950 Section 7.21.1), however many refines name
that target. A choice member written without its `case` gives that case no
config, so `config true` refined onto a `config false` member is judged against
the choice.

goyang parses the statement and applies nothing. `Loader.process` therefore holds
the deviations back, lets goyang resolve the uses and augments, applies the
refines to the resolved entries, and then runs goyang's deviation step.

The daemon, `ze doctor` and the listener conflict check all complete a server
entry that omits `ip` or `port` from these defaults, so the check judges the
endpoint the daemon binds. Where the schema declares no address default, an entry
that writes its port alone is checked as `0.0.0.0`, and one that writes neither
`ip` nor `port` is not checked.

An empty `ze:listener` list has no entry for its defaults to complete. A service
that listens then registers that fact with
`config.RegisterListenerWhenListEmpty`, and the port still comes from the schema.
`./le config ports check` refuses a `ze:listener` list whose `ip` or `port`
resolves no usable default, unless a reasoned exemption covers the leaf
([le-tooling.md](../le-tooling.md), "The listener default check").

<!-- source: internal/component/config/yang/coreyang/ze-types.yang -- key-lifetimes, key-window, dns-transport, dns-tls, dns-https -->
<!-- source: internal/component/config/yang/compiler/refine.go -- applyRefines, refinePath, applyDeviations -->
<!-- source: internal/component/config/yang/compiler/refine_property.go -- refineKinds, applyProperties, clearInventedCase, refineExtensions, allowsRefinement, checkRefined -->
<!-- source: internal/component/config/yang/compiler/loader.go -- Loader.process -->
<!-- source: internal/component/config/loader_extract.go -- CompleteServerEndpoint, ExtractServerEntries -->
<!-- source: internal/component/config/listener.go -- parseListenerEntry, RegisterListenerWhenListEmpty -->
<!-- test: internal/component/config/yang/compiler/refine_test.go TestRefineAppliesEverySubstatement -->

An on/off setting has one shape:
`leaf enabled { type boolean; default false; }`.

A leaf with no `default` of its own takes the default of the typedef its type
derives from (RFC 7950 Section 7.3.4). The schema build refuses a default in
five cases: the value is not valid for the type, the leaf is `mandatory true`,
the leaf-list has `min-elements` of one or more, a leaf or typedef narrows the type so that the inherited default is no longer
valid and gives no new default, or the default names an enum or a bit that
carries an `if-feature`. That enum or bit is looked up in the leaf's own type,
in every typedef the type derives from, and, for a union, in the first member
type that accepts the default (RFC 7950 Section 9.12 order).

An integer default may be written in a module in decimal, in hexadecimal
(`0x1f`) or in octal (`017`, since a leading zero means octal there), each with
an optional sign (RFC 7950 Section 9.2.1). The schema build reads the notation,
checks the decimal value against the type, and gives the config tree the
decimal form, so `default 0x10` on a `uint8` leaf is the value `16`. A config
value is always decimal: the notations belong to the module alone. A config
value may still carry leading zeros, and they do not make it octal, so `010` in
a config file is ten (RFC 7950 Section 9.2.1: "integer is always interpreted as
a decimal number, and leading zeros are allowed").

A union default is read the way RFC 7950 Section 9.12 reads any union value:
against each member type in the order the module declares them, until one
accepts it. An integer member reads it in the module notations, so `default
0x10` on a union of `int32` then `string` is the value `16`, while on a union of
`string` then `int32` it stays the string `0x10`. A default no member accepts
stops the schema build.

A refused integer default names its cause: a notation that is none of the
three, a leading `0` followed by an 8 or a 9 (which octal has no digit for), or
a value larger than `uint64` holds. The CLI analysis tree shows the same
canonical default the config tree takes (`yangDefault`).
<!-- source: internal/component/config/yang_schema.go -- validateLeafDefaults, validateTypedefDefault, validateDefaultNotIfFeature, checkModuleDefault, yangToLeaf -->
<!-- source: internal/component/config/yang/module_default.go -- CanonicalModuleDefault, canonicalUnionDefault, parseModuleInteger -->
<!-- source: internal/component/config/yang/cli/tree.go -- yangDefault -->

| Rule | Detail |
|------|--------|
| Positive assertion, one word | `enabled`, not `enable`, `disable` or `disabled` |
| Standard admin-state words are the only exception | `shutdown` (BFD, RFC 5880 section 6.8.16) and interface `disable` (kernel admin-down) are the canonical protocol and kernel terms, so they are allowed. BFD `shutdown` is typed `boolean` with `default false`. Interface `disable` is a `type empty` flag: `disable;` disables the interface, an absent leaf leaves it enabled, and `disable false;` is refused |
| No boolean-as-enum | A two-value on/off is not `enumeration { enum enable; enum disable; }`. A genuine tri-state for config inheritance is justified in the module; it is an exception |
| Bare flag | "This section is on when present" is a `presence` container, not a `type empty` leaf |

<!-- source: internal/component/iface/yang/ze-iface-conf.yang -- leaf disable, type empty -->
<!-- source: internal/component/iface/config.go -- the disable leaf is read by presence -->
<!-- source: internal/component/config/parser.go -- parseLeaf, TypeEmpty -->

| Rule | Canonical | Anti-pattern |
|------|-----------|--------------|
| Boolean default is unquoted | `default false;` | `default "false";` |
| enum `value N` only for wire numbers | assign `value` when the number is protocol-significant (AFI, SAFI, ORIGIN); otherwise omit it | assigning arbitrary values to cosmetic enums |

| Layout rule | Detail |
|-------------|--------|
| Indentation | 4 spaces per level. No tabs, no 2-space modules |
| Compact leaf | A leaf whose body is only `type`, optionally with `default` and `description`, may be one line: `leaf med { type uint32; description "..."; }` |
| Expanded leaf | A leaf with nested constraints (`pattern`, `range`, `enumeration`, `must`, or several sub-statements) is expanded, one statement per line |
| List key | quoted: `key "name";`. Prefer `name` for the operator-assigned key |

## 13. Cross-Protocol Consistency

Equivalent concepts are modelled the same way across BGP, OSPF, IS-IS, BFD, LDP
and RSVP-TE, so an operator who has configured one protocol recognizes the next.

| Concept | Canonical | Do not |
|---------|-----------|--------|
| BFD integration | `container bfd { leaf enabled; [leaf mode;] leaf profile; }` referencing a profile in the top-level `bfd { profile <name> }` list, which is BGP's pattern | redefine BFD timers inline (`min-tx`, `min-rx`, `multiplier`) |
| Authentication | reference a shared `key-chains` list, which is IS-IS's model, through a `leaf key-chain`, and name the auth container the same everywhere | a per-protocol private key store; a container named `md5` in one place and `authentication` in another; a reference leaf named `key-chain` here and `auth-key-chain` there |
| Per-interface protocol config | `container interfaces { list interface { key "name"; ... } }`, as OSPF and IS-IS do | a bare top-level `list interface` (RSVP-TE), or a `leaf-list interfaces` when per-interface settings exist (LDP) |
| Multiplier, interval and timer names | one vocabulary for one concept, dimensioned through a `units` statement | four names for one concept (`detect-multiplier` against `multiplier` for the same BFD field) |
| Toggle | positive `enabled` at every nesting level, sub-features included | `enabled` on the interface and `enable` on its sub-blocks |

A genuine RFC-term difference is the only allowed divergence, and it is
justified in the leaf or container `description`. Two exist: the metric name,
OSPF `cost` against IS-IS `metric`, and the router identity, `router-id` for
BGP, OSPF and RSVP-TE, `lsr-id` for LDP, `system-id` plus `net` for IS-IS.

## 14. How a Config Value Reaches a Plugin

### Every delivered value is a JSON string

The plugin config framework hands every YANG leaf value to a plugin's
`ParseConfig` as a JSON string (`"true"`, `"50000"`, `"3.5"`), never the native
JSON type. A hand-written parser that coerces with a native type assertion fails
that assertion and silently falls back to the leaf's default. There is no error,
no panic and no log line, so a boolean `enabled` gate reading `"true"` leaves the
whole feature off.

A string-tolerant helper is the shape that works:

```go
func cfgBool(v any) (bool, bool) {
	switch b := v.(type) {
	case bool:
		return b, true
	case string:
		if pb, err := strconv.ParseBool(strings.TrimSpace(b)); err == nil {
			return pb, true
		}
	}
	return false, false
}
```

`./le config coercion check`
(`internal/le/config/coercion/configcoercion.go`, wired into
`./le verify current`) parses every `internal/**/config.go` and fails
on a type switch whose cases include a numeric or bool type but not `string`, or
on a direct type assertion to a numeric or bool type.

<!-- source: internal/le/config/coercion/configcoercion.go -- the coercion check -->
<!-- source: internal/plugins/trafficusage/config.go -- cfgBool and the string arms of toInt and toFloat -->

### The shapes a leaf-list and a list arrive in

`Tree.ToMap` does not hand a reader what the YANG node type suggests, and JSON
delivery adds one more shape on top.

| Node | Members | Shape in process | Shape after JSON |
|------|---------|------------------|------------------|
| `leaf-list` | none active | key absent (`[]string{}` when `KeepEmptyList` preserves an explicit empty list for a reference source carrying `EmptyList`) | key absent (`[]any{}` when preserved) |
| `leaf-list` | exactly one | bare `string` | bare `string` |
| `leaf-list` | two or more | `[]string` | `[]any` |
| `list` | any count, one included | `map[string]any` keyed by the list key | `map[string]any` keyed by the list key |

A `list` is never a slice, and its key leaf is the map key rather than a field
inside the entry. A list whose key names several leaves is keyed by the entry's
canonical address instead (`fe80::b interface zbl1`: the first key value, then
`name value` for each other key leaf not at its YANG default), and those other
key leaves are also fields inside the entry. A consumer takes the first key
value as the map key's first space-separated token. The address is stated on
`syntax.md`, "What a reader receives".
<!-- source: internal/component/config/list_key.go -- BuildListKey -->

<!-- source: internal/core/configvalue -- LeafList, ListEntries -->
<!-- source: internal/core/configorder -- Entries, OrderKey -->

### Config text is set commands

The config format is set commands. Duplicate blocks are additive and the parser
merges them, so concatenating two valid config texts produces valid config.

| Manipulation method | When |
|---------------------|------|
| Parsed YANG tree | When a loaded config tree is in memory |
| Set command lines | When building or merging config text |

### Environment plumbing trap (`envPlumbingTable`)

An environment key spelled as a bare string literal in `envPlumbingTable`
(`internal/component/config/apply_env.go`) does not register the key in
`internal/core/env`. Unless the key is registered with `env.MustRegister`, the
first `env.Set` during `ApplyEnvConfig` aborts the daemon with exit code 2.
Always register the key beside its consumer or in
`internal/component/config/environment.go` and reference the registered key.
<!-- source: internal/component/config/apply_env.go -- envPlumbingTable, ApplyEnvConfig -->

## Design decisions

| Decision | It forbids | Source | Date |
|----------|------------|--------|------|
| we should use/store the hash of the yang we pre-compiled and check against it to prevent to use changed yang cache | Using a precompiled schema after any of its YANG inputs changed without a successful regeneration | c232618b64 | 2026-12-01 |
| A fresh download generates the built-in YANG cache on its first build. Git tracks the source and generator. | Checking generated built-in YANG Go files or their cache manifest into Git | e850df41b4 | 2026-12-01 |
| The interactive CLI and config editor follow shell key conventions: Ctrl+C cancels active overlays or confirmation prompts and clears the input line without quitting, and Ctrl+D on an empty line acts like exit (config mode to operational mode, operational mode to quit, guarded by pending changes) while deleting forward when text is present. | Triggering quit confirmation on Ctrl+C, or ignoring Ctrl+D on an empty prompt outside paste mode | docs/guide/cli.md | 2026-12-02 |
| The settings a client gives feature X (the BFD timers or the BFD profile a BGP peer uses) are X's configuration. The YANG node that holds them MUST be defined by X's module, attached to the client's tree by `augment`, and MUST NOT exist in a binary that does not carry X. The client module MUST NOT define X's settings itself. | A client module defining a setting that only has meaning with another feature; such a setting present in a build that does not carry its feature, whether or not a commit or runtime check refuses it there | plan/records/ruling-yang-client-settings-owned-by-feature.md, 2e906bc21b | 2026-10-12 |
| BGP BFD leaves (`strict`, `hold-down`, `hold-time`): Move them together with BGP BFD into BFD's compound-gated augment (`ze_bgp && ze_bfd`). | Keeping `strict`, `hold-down` or `hold-time` in the BGP module, or in any module a build without `ze_bfd` carries; separating them from the rest of BGP's `connection bfd` | plan/records/ruling-bgp-bfd-leaves-in-bfd-augment.md, 8be63d3119 | 2026-11-24 |
| BFD client grammar across BGP, OSPFv2/OSPFv3, and static routes: Standardize all BFD clients on the BGP form `bfd { profile <name>; }`, replacing OSPF's inline timer leaves (`min-tx`, `min-rx`, `multiplier`) and static's `bfd-profile <name>`. | OSPF's inline BFD timer leaves (`min-tx`, `min-rx`, `multiplier`); static's `bfd-profile <name>`; a BFD client that names its profile other than through a `bfd` block holding `profile` | plan/records/ruling-bfd-client-grammar-one-form.md, 8be63d3119 | 2026-11-24 |
| A session editor (SSH, attached console) offers adoption when it opens: it lists the other sessions of the same user@origin that hold pending changes, secrets masked, and the operator takes them over with `resume session <session-id>` or `resume session all`. The offer never blocks on a yes/no prompt. Anything else declines: the changes stay pending and are offered again at the next open. Thomas accepted the four adoption choices as commit e3bdadf591 built them, in his words (voice-transcribed): "accept the four adoption choices". | Adopting the pending changes automatically when a session opens. A yes/no prompt that holds the session until it is answered. Dropping the changes of a session the operator did not adopt | plan/records/ruling-session-adoption-and-file-mode-stored-name.md, e3bdadf591 | 2026-12-08 |
| The adoption offer is by identity (account and origin). It does not check whether the earlier session's connection is still open, so adopting the changes of a session that is still open moves them to the adopting session. In Thomas's words (voice-transcribed): "accept the four adoption choices". | Gating the offer, or `resume session`, on whether the earlier session's connection is still open | plan/records/ruling-session-adoption-and-file-mode-stored-name.md, e3bdadf591 | 2026-12-08 |
| Adopting requires the `config set` permission, the one typing the same changes needs; a user whose profile refuses it is offered nothing. In Thomas's words (voice-transcribed): "accept the four adoption choices". | A separate permission string for adoption | plan/records/ruling-session-adoption-and-file-mode-stored-name.md, e3bdadf591 | 2026-12-08 |
| Only the sessions of the same user and the same origin are offered for adoption or can be adopted. In Thomas's words (voice-transcribed): "accept the four adoption choices". | Offering or adopting a session of another account, or of the same account over another origin | plan/records/ruling-session-adoption-and-file-mode-stored-name.md, e3bdadf591 | 2026-12-08 |
| The config editor's session verbs are verb first: `show sessions` lists the editing sessions that hold pending changes and is never authorization-checked, `discard session <session-id>` drops another session's pending changes under the `config discard` permission, and `resume session <session-id>` or `resume session all` takes them over under the `config set` permission. They replace `who`, `disconnect` and `adopt`, and no alias keeps the old words. The names carry no origin (no `ssh`), because editing sessions come from SSH, web and local origins. In Thomas's words (voice-transcribed), in order: "disconnect is the wrong word, discard ??", "discard session / resume session", "ok verb first. go", "should who be show session ?", "show sessions ?"; he then asked "should it be show ssh session / resume ssh session .. / discard ssh session .. ?", was answered no, and ruled "ok keep it unqualified, go". | An alias or second spelling for `who`, `disconnect` or `adopt`; a session verb qualified by origin (`show ssh session`, `resume ssh session`, `discard ssh session`); a noun-first session command | plan/records/ruling-session-adoption-and-file-mode-stored-name.md | 2026-12-09 |
| The allow and deny source lists of a service are checked by the service itself, on the connection or datagram it receives. In Thomas's words (voice-transcribed): "it is not a firewall, it is when there is a UDP/TCP connection to look at the source IP of the packet and use it against the list." | Enforcing, through a kernel table, a firewall producer or the control-plane-protection plugin, the source list of a service whose socket Ze holds; a matcher or a list parser private to one service | plan/records/ruling-service-source-lists-checked-on-the-socket.md | 2026-12-11 |
| WireGuard, whose socket the kernel holds, offers the same allow and deny source lists, and the firewall enforces them; the lists exist only where the firewall does. In Thomas's words (voice-transcribed): "wireguard should allow this rule and merge it with the firewall if the firewall is compiled, if the firewall is not present, then it should not be provided. it will be a simpler way to configure the firewall" | A WireGuard source list defined by the interface module, or present in a build that carries no firewall; a second packet-filter path for it beside the firewall's own tables, sets and terms; a WireGuard list accepted where no firewall backend can enforce it | plan/records/ruling-service-source-lists-checked-on-the-socket.md | 2026-12-11 |
| `policy { address-group <name> }` is Ze's one named list of addresses and prefixes. Every config leaf where an operator writes addresses or prefixes to match, in every protocol and every other part of the configuration, firewall terms included, accepts a member `@name` that names a group, and gains it by using one shared YANG type that carries the group reference. In Thomas's words (voice-transcribed): "Yes, using a policy statement is a good idea, but it means that we should effectively use it in BGP as well the specification make sure that we are going to reference it from all protocols and other section of the code". The main session stated the reading above back to him and he confirmed it. | A new kind of named address list beside `policy address-group`; an address-matching leaf that cannot name a group; a leaf or a consumer that resolves `@name` with code of its own rather than through the shared type and its reference source | plan/records/ruling-policy-address-group-everywhere.md | 2026-12-11 |
| Refuse the commit: a deny, drop or reject rule that names an empty address group is refused at commit, and the refusal carries the fix. Thomas chose "Refuse the commit" between the two options offered to him, refusing the commit or accepting the rule as a rule that matches nothing. | Accepting a rule that blocks traffic while the address group it names holds nobody, so that the rule silently blocks nothing | plan/records/ruling-policy-address-group-everywhere.md | 2026-12-11 |
| One keyword, `none`, may stand alone in any address list and means nobody: `allow-from [ none ]` admits nobody, and `policy address-group quarantine { address [ none ]; }` is a group deliberately holding nobody. An empty list or an empty group never means anything on its own: Ze refuses it at commit and says to write `none` if nobody is intended. A rule that blocks traffic and names a group holding `none` is refused too, because it would block nobody. An absent list still means no restriction. In Thomas's words (voice-transcribed): "we shoud have an special keyword for the list meaning "nobody" explicitely". The main session stated the reading above back to him and he confirmed it. | An empty address list or an empty address group accepted with any meaning; a second spelling for nobody; `none` written beside another member; a rule that blocks traffic naming a group that holds `none` | plan/records/ruling-policy-address-group-everywhere.md | 2026-12-11 |
| A deny, drop or reject rule whose own address list is the literal `[ none ]` is accepted and blocks nobody: writing `none` is explicit, so the operator said nobody on purpose, for example as a placeholder. Thomas chose "Accept it" between the two options offered to him, refusing the rule at commit or accepting it. | Refusing a blocking rule whose own list is the literal `[ none ]` | plan/records/ruling-policy-address-group-everywhere.md | 2026-12-11 |
| The row above that begins "One keyword, `none`" is superseded where it refuses a blocking rule naming a group that holds `none`: a deny, drop or reject rule that names an address group holding `none` is accepted and blocks nobody, as the literal `[ none ]` is: the group says nobody on purpose. Only a group holding nothing at all is refused in a blocking rule. Shown `from source-address @quarantine; then drop;` with `quarantine` holding `[ none ]`, Thomas wrote (voice-transcribed): "it must be accepted". | Refusing a blocking rule that names a group holding `none` | plan/records/ruling-policy-address-group-everywhere.md | 2026-12-11 |
| Every named definition a config references by `@name` lives under `policy`, and the firewall keeps none of its own: the named sets a firewall table declares today (address, port, interface, mark and MAC sets) become policy groups of their type, referenced by `@name` from any firewall table, service or protocol, and the firewall builds the kernel set itself in each table that references one, choosing the kernel set flags (interval, timeout, dynamic, constant) from what the group holds. In code, one registry in the policy component holds every named definition and each consumer resolves names through it. In Thomas's words (voice-transcribed): "we should also move the definition within the firewall block in the policy block and probably restructure the code to have all definition in policy"; asked which set types move, he chose "All types move". | A `set` list, or any other named definition, inside a firewall table or any other consumer's block; a consumer keeping its own registry or resolver of named definitions; a named definition visible only inside one table | plan/records/ruling-policy-address-group-everywhere.md | 2026-12-12 |
| An address group names each source of its members by the form of its entries: `cidr [ ... ]` holds prefixes and bare host addresses (each host its /32 or /128) or the lone `none`, and `dns [ ... ]` holds host names Ze resolves to their addresses, as in `policy { address-group noc { cidr [ 198.51.100.0/24 192.0.2.7 ]; } address-group partners { dns [ api.partner.example ]; } }`. This replaces the `address` and `domain-names` leaf names in the examples of the earlier rows (the `none` row on this page, and the row on `docs/architecture/firewall/firewall-domain-group.md` that replaces `firewall domain-group`), whose decisions stand. Shown `address` and `domain-names` side by side, Thomas wrote (voice-transcribed): "can you use cidr for address and dns for hostname". | Naming a member source `address`, `member`, `domain-names` or `hostname` | plan/records/ruling-policy-address-group-everywhere.md | 2026-12-12 |
| A list may name a defined empty group alongside other members. With `policy { address-group standby { } }`, `deny-from [ @standby 10.0.0.0/8 ]` blocks 10.0.0.0/8. The operator can later add addresses to `standby` without editing the rule. This qualifies the earlier empty-group refusals. A sole empty reference still fails, an unknown name always fails, and explicit `none` still means nobody. | Rejecting an empty group before checking its uses, or requiring the operator to edit every rule when the group gains members | plan/records/ruling-policy-address-group-everywhere.md | 2026-12-12 |
| Keep `address-group` with `cidr`, `port-group` with `port`, `interface-group` with `interface`, `mark-group` with `mark` and `mac-group` with `mac` under `policy`. | Alternate names for these lists or their literal entries | plan/records/ruling-policy-address-group-everywhere.md | 2026-12-12 |
| A nonempty group with no address of the table’s family is refused even beside usable literals or groups. In an IPv4 table, reject `source-address [ @v6only 10.0.0.0/8 ]`. Mixed-family groups with usable members remain valid. The empty placeholder and explicit `none` rulings stand. | Silently dropping an incompatible group from a mixed match | plan/records/ruling-policy-address-group-everywhere.md | 2026-12-12 |
| The longest matching prefix wins across service `allow-from` and `deny-from`. A host allow overrides a broader deny and a host deny overrides a broader allow. | Giving every deny priority or discarding a more specific entry before comparison | plan/records/ruling-policy-address-group-everywhere.md | 2026-12-12 |
| Equal-length matches on both service lists deny access. This applies to literals and expanded groups alike. | Allowing ties or refusing an otherwise valid configuration because of a tie | plan/records/ruling-policy-address-group-everywhere.md | 2026-12-12 |
| A management access change that would lock out the committing session requires a confirmed commit with automatic rollback. | A plain commit that locks out its own remote operator, even with a warning | plan/records/ruling-policy-address-group-everywhere.md | 2026-12-12 |
| Protect the entire `policy` root against data-plane pruning at startup. Refuse startup if that pruning would change policy. Keep separate handling for invalid group definitions. | Restricting this protection to policy statements alone | plan/records/ruling-policy-address-group-everywhere.md | 2026-12-12 |
| Investigate chained set lookups and XFRM marks before setting any expansion limit on local IPsec bypass or discard policies. Keep the negotiated peer limit separate. Prove equivalent enforcement before adopting a backend. | Assuming an nftables accept implements bypass or imposing a local 64-pair limit without the investigation | plan/records/ruling-policy-address-group-everywhere.md | 2026-12-12 |
| An address group has at most one membership source among `cidr`, `dns`, `url`, `country` and `dynamic`. A placeholder has none. Members of a bracketed match list are alternatives (OR). Different match conditions in one block must all hold (AND). | Mixing source kinds in one group or treating alternatives as simultaneous conditions | plan/records/ruling-policy-address-group-everywhere.md | 2026-12-12 |
| An address group `url` accepts HTTP and HTTPS without a scheme warning. HTTPS verifies the certificate and hostname. | Rejecting HTTP, requiring a separate opt-in, warning solely about HTTP or disabling HTTPS verification | plan/records/ruling-policy-address-group-everywhere.md | 2026-12-12 |
| Use the group-level `invert yes` modifier for the complement of membership. The default is ordinary membership. | A separate `country-except` source or inversion of each individual list entry | plan/records/ruling-policy-address-group-everywhere.md | 2026-12-12 |
| `invert yes` applies to `cidr`, `dns`, `url`, `country` and `dynamic`. Refuse inversion on an empty placeholder or explicit `none`. Empty or unavailable source data must never yield a universal match. | Restricting inversion to country groups or turning missing membership into permission to match everyone | plan/records/ruling-policy-address-group-everywhere.md | 2026-12-12 |
| The 2026-12-12 row above is narrowed under the Linux `nf_tables` limit: refuse `invert yes` on `dynamic` address groups at commit, while keeping `invert yes` on `cidr`, `dns`, `url` and `country`. Linux `NFT_LOOKUP_F_INV` matches every packet on an empty set and has no packet-path check for non-empty sets. | Accepting `invert yes` on a `dynamic` group or letting an empty dynamic set match everyone | plan/records/ruling-policy-address-group-everywhere.md | 2026-12-14 |
| Add `policy { address-pair-group <name> { pair <id> { source <cidr\|host>; destination <cidr\|host>; } } }` beside `address-group`, `port-group`, `interface-group`, `mark-group` and `mac-group`, referenced as `when { source-destination-address @<name>; }` through `policy-address-pair-group`. Correlated `(source, destination)` 2-tuples stay separate from unary `address-group` so BGP prefix-lists and service ACLs never encounter pairs. | Adding a pair source inside unary `policy address-group`, or adding firewall-local pair sets outside `policy`. | plan/records/ruling-policy-address-group-everywhere.md | 2026-12-18 |
| Add `external` as a 6th mutually exclusive firewall-augmented membership source (`external { family ipv4\|ipv6; interval true\|false; size <n>; timeout <sec>; }`) on `policy address-group` and `policy address-pair-group` for sets populated out-of-band via netlink. Follow Linux `nf_tables` limits matching `dynamic`: single-table scoped, `invert yes` refused at commit, prefix-only readers refused, and live elements preserved in place across unrelated reloads and rollbacks. | Combining `external` with any other source or `invert yes`, referencing one `external` group from two firewall tables, defining `external` outside `ze-firewall-conf.yang`, or wiping externally populated elements on unrelated reloads. | plan/records/ruling-policy-address-group-everywhere.md | 2026-12-18 |
| The two 2026-12-18 rows above are superseded where they add `policy address-pair-group`, `source-destination-address`, and `external` on `address-pair-group`: remove `address-pair-group`, `source-destination-address`, PIPAPO concatenated pair lowering/readback, `MatchInSet.Invert`, and `firewall-concat-interval`; firewall rules match unary `policy address-group` definitions via separate `source-address` and `destination-address` terms. Keep `external` unchanged on unary `policy address-group` (`pg4_`/`pg6_`, single-table scoped, `invert yes` refused, in-place reload/rollback preservation). | Keeping `address-pair-group`, `source-destination-address`, `address-pair-member`, `pg2v4_`/`pg2v6_` pair sets, or `firewall-concat-interval` | plan/records/ruling-policy-address-group-everywhere.md | 2026-12-20 |
| When the same YANG structure or type is needed in two places, factor it into a reusable grouping or typedef and reach it through YANG import (uses / type) rather than defining the same YANG twice. Thomas wrote (typed): "make sure we use import if we have to define the same yang in two places"; applying this to shared groupings (such as protocol config reused under top-level and network/instance augments) and shared typedefs (such as network-instance-name) is the main session's reading, not his words. | Duplicating the same YANG container, list, leaf, or typedef definition in two places instead of factoring a shared grouping or typedef and importing it with import / uses. | 5916dd6dc3 | 2026-12-21 |
| Use `tcp-mss` for the fixed MSS in firewall and policy routing rules, and `key-chain` for IS-IS and OSPF key references. Thomas wrote “Use TCP-MSS.” and “use key-chain”. | Alternative spellings for the same operation or reference. | plan/records/ruling-yang-reuse.md | 2026-12-21 |
| Every service that contacts a configured server states the source address of its packets: an IP address, or `auto`, which lets the operating system choose. Ze refuses the configuration when neither is written, and the refusal names the setting. In Thomas's words (voice-transcribed): "same thing for source IP of outgoing packet, it must be setup", then, shown RADIUS with `source-address 192.0.2.1` and with `source-address auto`: "make auto mandatory and explicit for source IP address. So a user must have the IP or auto, so you cannot have it not clear". | A source address that may be left out; a default of `auto` that applies without being written; a warning in place of the refusal | ai/META-DECISIONS.md "Code and dependencies" | 2026-12-22 |
| The source address of the row above is set on each server, not once for the service, and it is required where Ze initiates the connection. Asked whether the source address is set on each server, shown `system authentication tacacs server 192.0.2.10 source-address 192.0.2.1` and `server 2001:db8::10 source-address auto`, Thomas answered: "yes when they INITITATE the connection". | One source address for a list of servers; requiring a source address where Ze only listens or answers | ai/META-DECISIONS.md "Code and dependencies" | 2026-12-22 |
| Ze has no built-in server. It contacts no outside service, a DNS or whois server for example, that the configuration does not name. The known servers of a service are offered by completion and are used only once written. Asked whether Ze refuses to contact its built-in servers until a source address is written, Thomas answered: "We should explicitly configure them but have autocomplete for the known one. By default no DNS servers or no whois server would be contacted without an explicit configuration from the client. So people running the services cannot complain that we are sending traffic to them". | A YANG `default` or a constant in code that names an outside server; falling back to a known server when none is written; a completion that also writes the value | ai/META-DECISIONS.md "Code and dependencies" | 2026-12-22 |
| An IPsec peer that Ze connects to follows the source address rule of a server: its `local-address` is an IP address or `auto`, and Ze refuses the peer when neither is written. Asked exactly that, shown a peer with only `remote-address`, Thomas answered: "Agree. have the same rules, be consistent". | Taking the first address of the IPsec interface, or the system's choice, when `local-address` is absent on a peer Ze connects to | ai/META-DECISIONS.md "Code and dependencies" | 2026-12-22 |
| Completion lists the well-known public DNS servers (Google, Cloudflare and others) and the known whois servers, each with a comment that says what it is. In Thomas's words (voice-transcribed): "For DNS, please make sure we list Google, Cloudflare and things like that and they should have a comment in the autocomplete. For something for the whois", the last sentence read as: the same for whois. | Offering a known server as a bare address or name; a known server that is not offered because it is documented only in a guide | ai/META-DECISIONS.md "Code and dependencies" | 2026-12-22 |
| On a service that binds its own listeners (`service dns-resolver`, `environment mcp`, `l2tp auth radius`), outbound `source-address` also accepts `listener` to send from the listener's binding address without duplicating it, and a companion `source-listener <name>` selects one named listener when the service has several of the same family (mutually exclusive with `source-address`). When `source-address listener` matches zero or two or more non-wildcard listeners of the target family, Ze refuses the configuration and names `source-listener <name>`, `source-address auto`, or an explicit IP. Outbound-only services with no listener keep `<ip \| auto>`. Thomas chose Option A (`source-address listener` plus `source-listener <name>`) to avoid duplicating and mistyping binding IPs: "so better if we express the concept and the logic of us, wanting to use the source IP used by the listener as the outgoing IP" (voice-transcribed), then "Option A (recommended): source-address accepts listener". | Accepting `source-address listener` on a service with no listener; silently picking one listener when two or more non-wildcard listeners match `source-address listener`; resolving `source-address listener` or `source-listener` to a wildcard (`0.0.0.0` or `::`) address; accepting both `source-address` and `source-listener` on the same entry; accepting a `source-listener` name that no listener of that service declares | 1cb2f6f1df | 2026-12-24 |
| The 2026-12-12 `policy` root protection row above stands with the earlier-configuration start path: startup never cuts or prunes `policy`. When data-plane pruning or a post-parse refusal inside a policy route rejects startup configuration text, Ze runs the last configuration that ran on this router instead of exiting 1, and exits 1 only when no earlier accepted version can run. | Pruning `policy` at startup; exiting 1 on a refused `policy` configuration when a valid earlier configuration is recorded on the router. | plan/release/fixes/spec-start-from-an-accepted-configuration.md | 2026-12-24 |
| The shared draft of the session editor keeps the full text of every saved change, and is rebuilt from the committed configuration each time, the same way a commit does it. Shown this as option A, beside a rebuild from numbers only (B) and adjusting the draft in place with a rule per case (C), Thomas answered "A". | Adjusting the saved draft in place; deciding from a name whether a change was already applied to it | 45f1300f07 | 2026-12-27 |
| Pending changes carry no numbers: a change is new when its line is not in the draft yet. This supersedes two answers Thomas gave earlier the same day: "agree" to a marker in the user's pending-change file, and yes to the shared draft listing the operation numbers it holds. Shown the recommendation to drop the numbers, he answered "LGTM". | A number on a pending change; a mark in the pending-change file that says how far the draft has caught up | 45f1300f07 | 2026-12-27 |
| When Ze cannot tell what the operator meant, or a commit would override something a colleague did that the operator has not seen, it stops, says what the problem is, and goes on only if the operator confirms. The question is asked at commit or discard, never at `save`. In Thomas's words: "any ambigous changes should require confirmation"; he confirmed this reading of it with "lgtm". | Guessing what an ambiguous change meant; dropping a change silently; a question at `save` | 45f1300f07 | 2026-12-27 |
| An entry renamed, saved, and renamed again shows as two pending changes. Asked whether it is one or two, Thomas answered "two changes". | Merging a rename into one that is already saved | 45f1300f07 | 2026-12-27 |
| When you delete an entry in which a colleague had saved an edit, their edit stays pending, and you are asked at commit. Shown this recommendation, Thomas answered "LGTM". | A save of a delete that drops a colleague's saved edit | 45f1300f07 | 2026-12-27 |
| `discard saved all` clears a shared draft that Ze cannot read. It names the users who would lose saved settings, and asks first; `discard force saved all` confirms. Thomas answered "LGTM" to the command and "lgtm, all three" to the confirming words. | Clearing an unreadable shared draft under `discard all`, or without asking; confirming by typing the same command again | 45f1300f07 | 2026-12-27 |
| `discard force <path>` confirms a discard that Ze stopped. Thomas answered "LGTM" to it, and was also told that `discard force all` works the same way and that the web shows the same message with a checkbox. `discard force session <id>` confirms discarding a whole session when Ze stops it. He answered "lgtm, all three" to that form. | `force` after the path, where it cannot be told from an entry named `force`; in the editor or the browser, a stopped discard with no way to confirm it | 45f1300f07 | 2026-12-27 |
| Resuming a session that clashes with the current one saves the deletes and renames of both, "in the order they happened". Colleagues see them in the shared draft before the operator types `save`. Told that the alternative was to refuse the resume until one side is discarded, Thomas answered "lgtm, all three". | Refusing a resume because the two sessions touch the same entry | 45f1300f07 | 2026-12-27 |
| `commit monitored <seconds>` exchanges heartbeats over the SSH connection of the session, and works in `ze cli` and `ze ssh` alone. The interval and the number of losses in a row that roll back are settable, 1 second and 3 by default, on the router for its line and on the operator's side for theirs, and the pair of one side applies whole, the one with the longer detection time ("we pick either the router settings or the laptop setting, not a mix, right, whatever is less likely to cause an outage ? longest time for detection"). Quitting while it runs asks first: keep the change with `commit accept`, or leave and have it rolled back unseen. No ping precedes the apply ("we can remove if the command works ssh works"). After the apply the client opens a new SSH connection to prove that a login still works, and closes it once it has worked; the same interval and loss limit decide its rollback. The message line above the prompt, where errors appear, shows the heartbeat. In Thomas's words (typed): "the ssh connection is used to multiplex heartbeat message", "hearbeat time to be configurable, number of consecutive loss to declare rollback to be configurable, 1 second / 3 times default" and "this feature only work for ze cli and ze ssh". On the new login: "the cli should start a new ssh connection after the commit to make sure it works" and "once it works the new one is closed, it played its role". The rest of this row is the main session's wording | A new connection that stays open to carry the heartbeats; a time limit of its own for the new login; a ping that the apply waits for; a fixed interval or loss limit; a mix of the two sides' values; a monitored commit from a client that is not Ze's, or from the web editor; quitting during the period with no question | plan/post-release/features/spec-commit-monitored.md | 2027-01-01 |

The `commit monitored` row is carried by the commit window of the daemon, the SSH server and
client, the editors that draw the state or refuse the command, and the hub that joins them.
<!-- source: cmd/ze/hub/ssh_heartbeat.go -- routerHeartbeat -->
<!-- source: cmd/ze/hub/service_ssh.go -- sshBuildImpl -->
<!-- source: cmd/ze/hub/cli_subsystem.go -- monitoredCommitOpen -->
<!-- source: cmd/ze/hub/cli_subsystem_editor.go -- cliSubsystemEditor.Enter -->
<!-- source: cmd/ze/hub/cli_subsystem_streams.go -- confirmStreamPayload -->
<!-- source: internal/component/config/infra/ssh_heartbeat.go -- ExtractSSHHeartbeat -->
<!-- source: internal/component/config/confirm/confirm.go -- Window, Status -->
<!-- source: internal/component/config/confirm/monitored.go -- Monitor, Window.tryMonitored -->
<!-- source: internal/component/config/confirm/watch.go -- watch -->
<!-- source: internal/component/config/confirm/panic_guard.go -- watch.exchange -->
<!-- source: internal/component/config/confirm/register_doctor_codes.go -- markStuck -->
<!-- source: internal/component/config/confirm/store.go -- StagedReloadRevert -->
<!-- source: internal/component/config/storage/cli/data_rpc_config.go -- daemonConfigImportRefusal -->
<!-- source: internal/component/config/storage/yang/ze-data-cmd.yang -- update data config -->
<!-- source: internal/component/ssh/yang/ze-ssh-conf.yang -- system ssh heartbeat -->
<!-- source: internal/component/ssh/ssh.go -- Config, SessionRequest -->
<!-- source: internal/component/ssh/subsystem.go -- SessionSubsystemContext -->
<!-- source: internal/component/ssh/heartbeat.go -- announcedClient -->
<!-- source: internal/component/ssh/heartbeat_admit.go -- agreeHeartbeat -->
<!-- source: internal/component/ssh/idle_timeout.go -- resolveIdleTimeout -->
<!-- source: internal/component/cli/sshclient/answer.go -- dialDaemonHeartbeat, loginAgain -->
<!-- source: internal/component/cli/sshclient/heartbeat_settings.go -- operatorHeartbeatSettings -->
<!-- source: internal/component/resolve/cli/offline_dns.go -- ResolveOfflineNameServers -->
<!-- source: cmd/ze/ze_core_dispatch.go -- typedVerb -->
<!-- source: cmd/ze/ze_core_start.go -- cmdStart -->
<!-- source: internal/component/cli/sshclient/heartbeat_wire.go -- HeartbeatTiming -->
<!-- source: internal/component/cli/sshclient/heartbeat_client.go -- HeartbeatResponder -->
<!-- source: internal/component/cli/sshclient/subsystem.go -- CLIChannel -->
<!-- source: internal/component/cli/sshclient/terminal.go -- OpenInteractiveTTY -->
<!-- source: internal/component/resolve/cli/local_config.go -- ReadLocalConfig -->
<!-- source: internal/component/cli/contract/commit.go -- CommitSubcommand -->
<!-- source: internal/component/cli/commit_window.go -- WindowCommit.RunMonitored -->
<!-- source: internal/component/cli/model_commit_window.go -- Editor.SetMonitoredSession -->
<!-- source: internal/component/cli/model_monitored.go -- HeartbeatReading -->
<!-- source: internal/component/cli/localclient/local_session.go -- heartbeatReading -->
<!-- source: internal/component/cli/protocol/messages.go -- HelloResponse -->
<!-- source: internal/component/cli/remote_session.go -- RemoteSessionOptions -->
<!-- source: internal/component/cli/remote_views_streams.go -- remoteConfirmState -->
<!-- source: internal/component/cli/warnings.go -- Model.AddLoginWarnings -->
<!-- source: internal/component/web/editor_commit_scope.go -- EditorManager.commitOrigin -->
<!-- source: internal/component/web/editor_commit_window.go -- EditorManager.runCommit -->

End-to-end composition of dual-stack unary `address-group` and `external` sets with TPROXY and policy routing is verified by `TestTProxyInterceptUmbrellaEndToEndNetNS` and `test/firewall/tproxy-intercept-e2e.ci`.
