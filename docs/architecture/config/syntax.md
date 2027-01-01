# Configuration Syntax

## TL;DR (Read This First)

| Concept | Description |
|---------|-------------|
| **Style** | JUNOS-like: `{}` blocks, `;` terminators, `#` comments |
| **Top-Level** | `environment`, `plugin`, `bgp`, `ospf` |
| **BGP Block** | `bgp { group <name> { peer <ip> { ... } } }` - wraps all BGP config |
| **OSPF Block** | `ospf { areas { area <id> { ... } } interfaces { interface <name> { area <id> } } }` - native OSPFv2 config root |
| **Inheritance** | 3 levels: bgp globals, group defaults, peer overrides (deep-merge for containers) |
| **Schema** | YANG-driven: parser dispatches by node type (leaf, container, list, leaf-list) |
| **Migration** | `ze exabgp migrate` converts an ExaBGP config to Ze syntax; `ze config migrate` and the start-time evolution run the conversions of Ze's own older formats, and none is registered before the first stable release |

**When to read full doc:** Config keywords, parsing bugs, new config sections.

---

**Purpose:** Document complete ze configuration file syntax

---

## Overview

Ze configuration uses a JUNOS-like hierarchy of sections, keywords, and values. A value statement can use an explicit semicolon. The tokenizer automatically inserts a semicolon after a value-ending token at a newline, at end of file (EOF), or before `}`.
<!-- source: internal/component/config/tokenizer.go -- tokenizer.scan -->

File-based dump, validation, formatting, graph and comparison commands also
have caller-supplied forms under `show config supplied`. They receive bounded
base64 input through the normal command dispatcher and use the same native
syntax and byte producers as the file forms. They do not edit the candidate
or publish configuration. Input grammar and bounds are documented in
[Caller-supplied configuration inspection](../api/commands.md#caller-supplied-configuration-inspection).
<!-- source: internal/component/config/cli/config_supplied.go -- suppliedHandler, suppliedDump, suppliedValidation, suppliedFmt, suppliedGraph, suppliedDiff -->

A `[` opens a list, except straight after a `:` inside a word, where it
brackets an address and stays in the word through its `]`. That is how the
IPv6 route-target redirect is written, `extended-community
[redirect:[2001:db8::1]:100]`, the same form ze prints for a received one. A
`[` glued to any other character, such as `0x48[64,24]`, still opens a list.
<!-- source: internal/component/config/tokenizer.go -- tokenizer.readWord -->
<!-- source: internal/core/configtext/token.go -- WordEnd, addressEnd -->

The parser is YANG-driven: each config node's type (leaf, leaf-list, container, list) determines how it is parsed. No custom `ze:syntax` annotations are used in ze-native config.
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- module ze-bgp-conf structure -->

### Retired keywords

A keyword ze once accepted and no longer does parses as an unknown field, and
the field name alone does not tell an operator what to write instead.
`retiredKeywords` maps each one to its replacement, and every unknown-field
refusal in the hierarchical parser, the set parser and the metadata parser
carries that replacement in the message.

The parser accepts ONE spelling, so this table is the message and never a second
grammar. Ze rewrites no file: the operator edits the keyword. Retired keywords
include `plugin` (write `bus { endpoint ... }` or `bus { hub ... }`), `attach`
and `process` (write `bus { receive { ... } send { ... } }` on the participant
or under `bus { participant ... }`), top-level `exabgp` (write a `bus { endpoint ... }`
running `ze exabgp plugin`), and `certificate-fingerprint` (write `ca <pki-ca-name>`,
naming the certificate authority root exported from the hub with
`ze show pki local-ca pem`).
<!-- source: internal/component/config/retired.go -- retiredKeywords, RetiredKeywordHint -->

### Unknown keys

Every unknown-key refusal, from the hierarchical parser at the root, in a
block, in a list entry or at an editor context, and from the set parser, names
the closest key valid at that position: `line 2: unknown field in bgp:
router-idd (did you mean router-id?)`. The line is named once, by the parser
that read it (`LineError`). The distance is the one the CLI uses for a mistyped
command, `suggest.Command`.

A name close to no valid key gets the keys the block accepts, in alphabetical
order: `line 3: unknown field in instance: mpls (valid keys: interface, table)`.
The list holds at most 20 keys. A block with more shows the first 20 and the
total, for example `(first 20 of 43 valid keys: ...)`. The keys come from the schema of the
running build, so the list always matches what that build accepts. A list
entry's own key is not in it, because it is written before the `{`. A key marked
`ze:hidden` is in neither the list nor the total, although the block accepts it.
A name close to a hidden key still gets that key as its closest match, so
`redistribut` answers `did you mean redistribute?`.

A name with an answer of its own gets that answer alone, with no list: a retired
keyword, a block that moved or is not allowed there, and a keyword whose plugin
is compiled out of the build.

A set-format file with several unknown fields names each one, and only the
first carries a hint.

Nodes marked `ze:syntax` `"flex"` (nameless blocks and named blocks) and
`"inline-list"` (block and one-line forms) follow the same unknown-key rule
with `KeywordHint`. Only `ze:syntax` `"freeform"` nodes and containers marked
`ze:allow-unknown-fields` keep their declared exceptions and accept undeclared
names.
<!-- source: internal/component/config/retired.go -- UnknownKeywordHint, validKeysHint -->
<!-- source: internal/component/config/compiled_out_root.go -- KeywordHint -->
<!-- source: internal/component/config/line_error.go -- unknownFieldsError -->
<!-- source: internal/component/config/parser_freeform.go -- (*Parser).parseFlex, (*Parser).parseFlexValue, (*Parser).parseInlineList, (*Parser).parseFreeform -->
<!-- source: internal/component/config/parser.go -- (*Parser).parseContainer, (*Parser).parseUnknownField -->
<!-- test: internal/component/config/unknown_valid_keys_test.go TestUnknownKeyListsValidKeys -->
<!-- source: internal/core/suggest/suggest.go -- Command -->

A bracket list where the schema expects a container names that path and
renders the container's immediate fields instead, including enum choices.
Hierarchical, set and set-meta parsing derive these corrections from schema
nodes rather than a separate list of feature-specific hints.
<!-- source: internal/component/config/parser.go -- parseNode, parseLeaf, parseContainer -->
<!-- source: internal/component/config/parser_diagnostics.go -- prependSyntaxPath, containerValueFix, setSyntaxRefusal -->

### Enumeration values

A value outside a leaf's YANG enumeration, range, length or pattern is refused
with an operator error built from the schema alone. Its first line names the
setting path as the operator types it, words separated by spaces and list keys
included, then the quoted value and what is wrong with it, with ` (did you mean
X?)` when one accepted value is close (`suggest.Correction`: within one edit
for a value of up to four characters, within a third of its length beyond
that, tighter than the bound an unknown key uses because the suggestion becomes
the fix, so `color true;` proposes no `blue`). The lines after it list every accepted value with its `ze:help`, in YANG
declaration order, or give the accepted bounds or format, or the
`error-message` the constraint declares. The last line is the fix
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

The refusal's shape for every kind and every surface, with its JSON form, is
"Value refusals" in [YANG Configuration System](yang-config-design.md#value-refusals).

The hierarchical parser builds the refusal where it reads the value, every
value arm and list-key arm alike, and names the path once, at the parse root,
from the names each caller added on the way back (`namedRefusal`); a snippet
loaded at an editor context names the context first. Its fix is the file line
to write. The set parsers name the path the line consumed, and their fix is the
line with the value replaced, `nop` on a `nop` line. A union value no member
accepts lists the values of the enumeration members, then names the other
member types. A leaf-list member, a multi-word value and a list key are judged
the same way, and a ranged `decimal64` leaf is compared as a decimal of its
`fraction-digits` (RFC 7950 Section 9.3). A type refusal (not a number, not an
address) keeps its own text.

A new list key is judged where the entry is created: `EnsureListEntry`, the one
creator, refuses a first key value its key leaf refuses before it stores
anything, so `set ospf redistribute bogus nssa-propagate true` creates nothing
and its fix keeps `nssa-propagate true`. Only an address the operator typed is
judged. The anonymous entry and a key read back from a session change file are
not, and an entry already stored is returned as it is, so every stored entry stays
reachable.
<!-- source: internal/component/config/leaf_value.go -- ValidateLeafValue, ValidateListKey, validateUnionValue, validateDecimal64Leaf -->
<!-- source: internal/component/config/parser_diagnostics.go -- valueRefusal, namedRefusal -->
<!-- source: internal/component/config/setparser_refusal.go -- framedRefusal, keyLineRefusal -->
<!-- source: internal/component/config/list_key.go -- EnsureListEntry, ListEntryDestination -->
<!-- source: internal/core/suggest/suggest.go -- Correction -->

---

## Basic Syntax Patterns

### Leaf (single value)

```
keyword value;
```

A value is a bare word or a quoted string. A bare word ends at whitespace, a
brace, a bracket, `;`, a quote or `#`, and a word that starts with `(` or `)`
is read as that parenthesis instead (`endsWord`, `scan`, `tokenizer.go`). A `[`
straight after a `:` stays in the word through its `]`, as in
`redirect:[2001:db8::1]:100`. A double-quoted string decodes `\"`, `\\`, `\n`,
`\r` and `\t` (and `\'`); a single-quoted one decodes the same escapes. A quote
with no closing quote before the end of the file is a syntax error naming the
line it opens on: no string runs to the end of the file (`readString`,
`refuseUnterminated` in `parser.go`).

Every printer (`ze config fmt`, `show`, the set writers the editor stores)
writes a value bare only when the tokenizer reads that bare word back as the
same value, and quotes it otherwise (`QuoteIfNeeded`, `list_key.go`). The
decision uses the shared quoter's bare-word check and the same `WordEnd` scanner
the tokenizer uses, so the quoting rule cannot drift from what ends a word.
`x]y(z`, `a[b`, a value holding a newline or a carriage return, and `(open` are
therefore written quoted. The shared quoter preserves invalid UTF-8 bytes too.
<!-- source: internal/core/configtext/token.go -- bareWord, WordEnd, QuoteToken -->
<!-- source: internal/component/config/tokenizer.go -- readWord, readString -->
<!-- source: internal/component/config/list_key.go -- QuoteIfNeeded -->

### Leaf-List (single or multiple values)

A leaf-list accepts either a single value or a bracket list:

```
community 65001:100;                           # single value
community [ 65001:100 65001:200 65001:300 ];   # bracket list
as-path [ 65001 65002 65003 ];                 # bracket list
```

Both forms are equivalent for a single item: `community 65001:100;` and `community [ 65001:100 ];` produce the same result.

The members of a list and its `]` are on one line, because a statement ends at
the end of a line that ends with a value. A list that goes on to the next line
is refused, and the fix is the whole list on one line:

```text
line 2: community: the list has no "]" before the end of the statement
Ze ends a statement at ";" and at the end of a line that ends with a value, so the members of a list and its "]" are on one line
fix: community [ 65001:100 65001:200 ];
```

The fix writes out at most eight members and counts the others. A long list can
also be repeated statements, `community 65001:100;` then `community 65001:200;`,
which add up.
<!-- source: internal/component/config/parser_diagnostics.go -- unclosedList, membersToClose -->
<!-- test: internal/component/config/parser_diagnostics_test.go TestUnclosedListSaysWhatToWrite -->

A container written as two blocks merges into one, and a leaf-list both
blocks set keeps the members of both, as repeated statements in one block do
(RFC 7950 Section 7.7). A set keeps one copy of each member. An ordered
leaf-list (`ze:ordered`) keeps every copy, in order. A member deactivated in
either block stays deactivated:

```
filter { import { filters [ a b ]; inactive: filters b; final accept; } }
filter { import { filters [ b c ]; final accept; } } # filters is [ a b c ], b inactive
```

An ordered leaf-list whose merged members repeat a deactivated member is
refused, because the deactivation marks a value and cannot say which copy it
means. The error names the leaf, the member and the fix:

```
seq: deactivated member "b" is listed 2 times once the repeated blocks are merged;
seq is an ordered list that keeps repeated members, so ze cannot tell which copy
is deactivated. Fix: write the seq list once, in one block, or remove the line
"inactive: seq b;"
```
<!-- source: internal/component/config/tree.go -- mergeFrom, checkMergedRepeatsLocked, keepsRepeats -->

### Container (block)

```
keyword {
    child1 value1;
    child2 value2;
}
```

A non-presence container with one leaf prints inline when that leaf has a
one-line representation (`remote ip 192.0.2.1`).

The short form is for the screen only. It helps an operator who reads the
configuration, so only the screens an operator reads print it: the editor's
`show` (with or without columns), `ze config show`, `show config source`,
`show config running | implied`, and the web config view. On
those screens the printer drops the braces at the edge of the tree, where a
block holds one statement with nothing beneath it. A container whose only
content is one entry of one list, an entry with a key and nothing beneath it,
prints on that entry's line. Every other output prints the full block form:

- `show | compare` and the editor's change view
- every saved or file form: a commit, a backup, an archive, `ze config migrate`,
  and `ze config fmt` with or without `-w`

The parser reads both forms, so an operator can type either one. A route
typed in the short form shows like this on the screen:

```
route 10.0.0.0/8 {
	next hop 192.0.2.1
}
```

`ze config fmt` and the saved file print the same route as full blocks:

```
route 10.0.0.0/8 {
	next {
		hop 192.0.2.1 {
		}
	}
}
```

On the screen, the fold stops at one level. A bare presence flag counts as
one statement. A firewall term with just `accept` under `then` reads
`then accept`. The saved file and the change view keep the `then` block.
If the flag is inactive, carries a comment or takes a value or a block,
the screen keeps the braces too. A container holding another block always
keeps its braces. So does a container holding two statements, or an entry
with a value, such as a hop with a `weight` (the one entry of a grouped list
is the exception, below). The parser reads the inline line through automatic
brace insertion, so it reads back to the same tree as the block. The blame
view (`show | blame`) writes every container as a block. The one statement is
counted by what the block would print. A `ze:ephemeral` child, such as a
write-only `plaintext-password` beside a `username`, is never printed, so it
neither blocks the fold nor appears on the line. A container whose only child
is ephemeral keeps its (empty) block.

The change view (`show | compare`, and the editor's change view) never prints
the short form. It walks full blocks, so a removed statement shows as removed
rows (`-`) inside the full block that held it. Deleting one of two hops shows
the removed `hop 192.0.2.1 {` and `}` rows inside `next`'s block. Dropping a hop's weight shows the removed
`weight 5` row inside the block of `hop 192.0.2.1`.

The validator numbers the lines of the screen's text, short forms included,
so a line number it reports is the one an operator's `show` prints. The
editor's change view at the root is drawn over that same text while its rows
are full blocks, so one screen line can be several rows. One reader matches
rows to lines (`unfolding`):

| Screen line | Rows of the change view | Row that carries the line's hint |
|-------------|-------------------------|----------------------------------|
| `hop 192.0.2.1` | `hop 192.0.2.1 {`, `}` | `hop 192.0.2.1 {` |
| `next hop 192.0.2.1` | `next {`, `hop 192.0.2.1 {`, `}`, `}` | `hop 192.0.2.1 {` |
| `next interface ppp0 2` | `next {`, `interface {`, `ppp0 2`, `}`, `}` | `ppp0 2` |
| `then accept` | `then {`, `accept`, `}` | `accept` |
| `bgp router-id 192.0.2.2`, opened as below | `bgp {`, `router-id 192.0.2.2`, `}` | `router-id 192.0.2.2` |

A validation hint sits on the row of the statement its line ends on. The rows
that open the containers above that statement, the closing rows of an opened
block and the removed rows map to no line, so a hint is drawn once and never
on a statement it does not name. A row the screen prints as it stands maps to
its line one to one. `show | compare` shows only what changed, which is not
the validated text, and places no hint. When one of its sides does not parse,
it prints both whole, in full blocks, and a compare of the candidate then
places its hints through the same reader, at the root and, as the next
paragraph states, under a path.

A view under a path (a `show` after `edit bgp peer edge`, `show bgp peer`, a
path that ends on a leaf) numbers its rows from its own first statement, and
validation numbers its lines from the root. The editor places one against the
other by reading the validated text back with a parser that records the line
of each statement (`Parser.RecordStatements`), then following the view's path
in that tree. That parser stores a value it would refuse for its type or its
YANG restrictions as written (`Parser.KeepRefusedValues`): a candidate can
hold such a value, written by an API client that leaves the check to commit
time, and the validator's hint for it names its statement's line, so the
read-back must hold that statement too. The tree read back only places rows
and is discarded; no other parse keeps a refused value.

| The path ends on | Its rows start on |
|------------------|-------------------|
| A block the parser read statement by statement | The first row of the block's first statement, after the block's head comments, which a view under a path does not print |
| A bare list | The first row of the first entry's statement |
| A leaf | The first row of the leaf's statement |
| A container the screen folds onto its line (`next hop 192.0.2.1`, `bgp router-id 192.0.2.2`), or a leaf of it | That line, which ends with the view's one row |

A statement's first row is its first leading comment, or its own line when it
has none. The path enters a container by its name and a list entry by its
place in the order the printer writes the list, never by its storage key: of
two entries written `peer edge` the candidate can hold the survivor as
`edge#1` while the text read back holds it as `edge` ("Entries written under
one key"). The rows the view would print from the tree read back are then
compared with the validated text at that place, and the same reader as above
matches the view's rows to them, in the screen's short forms or in the full
blocks of the change view.

The view places no hint when one of these steps cannot answer: the validated
text does not parse for a reason other than a value (a broken structure, a
refused list key), the path reaches nothing, the block is one the parser
does not read statement by statement (a freeform or flex body, a row of
positional values), or the lines found are not the view's rows. No hint is
shown rather than one on another statement's row; `top show` draws the root
view with its hints.

A hint on the line that opens the context itself (`peer edge {`, for a
missing mandatory field or a duplicate remote address) is on no row of the
view under that path, which starts after that line ("Design decisions").
`show | errors` names it, and `top show` and the view of the bare list (`show
bgp peer`) draw it.

Two statements the file form prints on one line follow the same rule:

- A container whose one statement is a leaf (`bgp router-id 192.0.2.2`)
  stays one modified row while it loses nothing. When it loses another
  statement, the change view opens it into its block: `bgp {`, the modified
  `router-id 192.0.2.2` row, the removed rows, then `}`. The leaf row maps to
  the screen line `bgp router-id 192.0.2.2`, the last row of the table above.
- A one-line list entry (a positional row in a group, a leaf-list entry, an
  inline entry) that only changed or gained a value is one modified row
  (`~ ppp0 3`). One that lost a value has no line that can show the loss, so
  the change view prints its original row as removed and its working row as
  added (`- ppp0 2`, `+ ppp0`). The added row maps to the working line.
<!-- source: internal/component/cli/diff_tree.go -- diffContainer, diffNothingRemoved, renderDiffLines, diffListEntries -->
<!-- source: internal/component/cli/line_fold.go -- unfolding, unfoldedRest -->
<!-- source: internal/component/cli/model_render.go -- Model.validationLineMapping -->
<!-- source: internal/component/cli/model_commands_show.go -- compareViewUnpruned -->
<!-- source: internal/component/cli/model_render.go -- Model.validationLinePlacer -->
<!-- source: internal/component/cli/validated_span.go -- Editor.validatedSpanAt, readBackTarget.start, readBackWalk.pairedListKey -->
<!-- source: internal/component/config/parser_record.go -- Parser.RecordStatements, Parser.Statements, Parser.KeepRefusedValues -->
<!-- source: internal/component/config/parser_comments.go -- commentScope.end -->
<!-- source: internal/component/cli/editor.go -- Editor.ContentAtPath -->

Repeated Flex values keep the container's block on the screen too, because
each value needs its own statement. Value-or-array leaves retain all their
members. Comments or deactivation markers inside the container also keep the
block, and so does a comment on the folded entry, because the parser would
give a comment on the inline line to the container.

A list the printer groups into one multi-entry block (a list with one key
leaf whose other children are at most two plain leaves, written `interface {
ppp0 2; uplink }`) prints its entry on the list's own line, on the screen, when
it holds exactly one: the row the group would hold, after the list name,
values included, `interface ppp0 2`. A container whose only statement is that
list folds onto the line under the one-level rule, so the screen shows a
static route through one interface as:

```
route 0.0.0.0/0 {
	next interface ppp0 2
}
```

`show | compare`, the editor's change view and every saved or file form print
the group in its full block, as `ze config fmt` does:

```
route 0.0.0.0/0 {
	next {
		interface {
			ppp0 2
		}
	}
}
```

Two entries keep the group, one row each, and the container keeps its block.
The rule holds for every grouped list (an `nlri` with one family line, an
OSPF `redistribute` with one source), not only for static routes. The parser
reads the line with the reader it calls for each row of the group
(`parseListInlineEntry`), so the line and the group read back to the same
tree. A row codec assigns named fields where the list declares one. Other
lists use child order. A key or value holding
a space or a character the tokenizer splits on is quoted on the line as it
is in the group. The entry's comments above the line and after it are the
ones the group carried, and the parser gives them back to the entry. Where
the line would not read back the same, the screen keeps another form:

| Shape | Form kept | Why |
|-------|-----------|-----|
| A list keyed by several leaves | The group | The row's first word is only the first part of the entry's address |
| An entry or a value deactivated | One block per entry, in every form, the saved file and `ze config fmt` included | A row has no place for `inactive:`, and the group printed the entry active (it lost the deactivation before this rule) |
| An entry setting a later child with an earlier one unset | One block per entry | The later value would read back into the earlier child |
| A comment inside an entry | One block per entry | A row has no line for it |
| An entry whose key is one of the list's child names | One block per entry | The parser reads `name { use 000 }` as an anonymous entry setting `use` |
| A comment above or after the entry, inside a container that would fold | The container's block, the entry on its own line | The parser gives a comment on a folded line to the container |

The editor's `show` with or without columns, `ze config show`, `show config
source`, `show config running | implied`, and the web config view print the
same lines. The blame view writes every container as a block, so it prints
`interface ppp0 2` inside `next`'s block. With `show` columns on, or in
`show | blame`, a group of two or more entries still prints one statement per
entry (`name key {` with its block, or the key line alone), as it did before
this rule, except a list with `ze:row-codec` whose entries fold into a grouped
block of compact rows in both views. A
comment read inside the group's braces belongs to the entry, so the line
prints it above. In the change view, the group keeps its full block: deleting
the second of two interfaces shows the removed `uplink 3` row inside the
`interface` block.
<!-- source: internal/component/config/serialize.go -- CanInlineContainer, canInlineListEntry, printedChildrenLocked, writeInlineContainerChild, writeInlineLeaf, writeInlineListEntryKey, ListPrintsOneRow, ListUsesMultiBlock, entriesArePositional, WriteOneRowListEntry, writePositionalRow, Form, FormFile, FormScreen, Form.canInlineContainer, Form.writeListEntry -->
<!-- source: internal/component/config/serialize_annotated.go -- serializeAnnotatedList -->
<!-- source: internal/component/config/serialize_blame.go -- serializeBlameList -->
<!-- source: internal/component/cli/diff_tree.go -- diffContainer, diffListEntries, diffListEntry -->

A bare presence container or a leaf declared `type empty` is a flag. Its
set-format spelling ends at the keyword, for example `set system conntrack
accounting`; no `true` value follows it. Both set readers retain the flag as
present and preserve its authorship in metadata. Both set printers emit the
same value-less spelling, so saving a candidate and replaying it cannot lose
an action or introduce a value the flag refuses. A presence container also takes
one word as its value, in both formats: `graceful-restart disable;` in a file is
`set bgp peer edge session capability graceful-restart disable` in set format. A
word that names a setting of the block opens the block instead. The owner of the
container judges the word, not the parser. A deactivated flag uses `nop`
in set format and `inactive:` in hierarchical format; both preserve the same
out-of-band activation state beside its value. A presence name can carry both
a value and a child block. Their stored activation markers stay separate:
`nop <path>` carries a deactivated value, while `inactive <path>` carries a
deactivated block before its child assignments. Both set printers write a
deactivated block, its `inactive <path>` line and its children, before the
value line, because an `inactive <path>` line read after the value line
deactivates the whole name: the value and the block it holds so far, as a
hand-written `set <path>` followed by `inactive <path>` means. Hierarchical `inactive:` marks
the statement it prefixes, including when the other form was written first.
Neither representation drops the other's value, children or authorship.
<!-- source: internal/component/config/setparser.go -- walkAndSet, presenceValue, walkAndMarkInactive -->
<!-- test: internal/component/config/presence_value_readback_test.go TestPresenceValueReadsBack, TestPresenceValueKeepsItsOwner, TestPresenceRefusalNamesItsLine -->
<!-- source: internal/component/config/setparser_meta.go -- walkAndSetWithMeta -->
<!-- source: internal/component/config/serialize_set.go -- serializeSetChild, serializeSetMetaChild, serializeSetContainer, serializeSetMetaContainer -->
<!-- source: internal/component/config/parser.go -- applyInactive -->
<!-- source: internal/component/config/serialize.go -- serializePresenceContainer -->

### Flex values

A Flex node accepts a value statement, a container or a named list entry.
Repeated value statements in a file keep their written order and duplicates.
Hierarchical parsing records each statement; plain set replay appends each
value line rather than replacing the previous line. Metadata-bearing lines
with the same author, source and session-start time retain that sequence too.
Different identities describe competing assignments of the whole leaf, not
simultaneous occurrences: the tree holds the last assignment and metadata keeps
each owner's value. A metadata printer writes that contested set once, so
reloading or resuming a session cannot multiply its records.

Every printer quotes and escapes each occurrence as one value when needed.
An empty value, a hash, a quote, an embedded newline or a multi-word value
therefore reads back unchanged; quoting never removes duplicates or reorders
the sequence.
The comparison view uses the same token codec, so an escaped newline remains
one displayed statement and validation highlights map to its working line.
<!-- source: internal/component/cli/diff_tree.go -- diffFlexValueText, renderDiffLines -->

An interactive editor `set` replaces the whole Flex value, removing every
previous occurrence while preserving the whole-leaf inactive state and
comments. It is an assignment, not file replay.

<!-- source: internal/component/config/parser_freeform.go -- parseFlexValue -->
<!-- source: internal/component/config/setparser_entries.go -- appendSetFlexValue -->
<!-- source: internal/component/config/setparser_meta.go -- walkAndSetWithMeta -->
<!-- source: internal/component/cli/editor_commands.go -- storeLeaf -->
<!-- source: internal/component/config/serialize.go -- serializeNode -->
<!-- source: internal/component/config/serialize_set.go -- serializeSetFlex, writeFlexLines -->
<!-- source: internal/component/config/list_key.go -- QuoteIfNeeded -->

### Child order

The children of a block print in YANG definition order, never in name order:
the order the modules declare them in. Every printer follows it (the
hierarchical form, the set form, the committed set-meta file, `ze config fmt`,
the editor's `show` and the web editor), because each one lists a block's
children in the order the schema holds them, and the schema takes that order
from the module text when it is built.

| Child's origin | Position it takes |
|----------------|-------------------|
| Declared directly in the block | Its statement's position in the YANG source |
| From a `grouping` through `uses` | The `uses` statement's position, in the grouping's own order; a `uses` inside the grouping the same way |
| A `choice` | The `choice` statement's position; its cases in source order; each case's data nodes in source order |
| Added by another module through `augment` | After the block's own children, ordered by the augmenting module's name, then by the augment's position in that module, then by the augment's own statement order |
| Added to a node of a grouping by an `augment` written inside the `uses` | After that node's own children, augment by augment in source order, each in its own statement order; the node keeps the `uses` statement's position |

The top level follows the same rule: the roots of each `-conf` module in
definition order, the modules in name order. The order is built from module
text alone (module names and statement positions), never from the order
modules were registered or joined, so two builds with different feature tags,
or a start that joins an external plugin's module, print the children they
share in the same relative order. A child the order cannot place refuses the
schema build, naming its path.

Values no schema names, a free-form block's entries and the fields of a block
that accepts unknown fields, still print sorted. Editor completion keeps its
alphabetical menu: it lists what may be typed, and is not a print of the
configuration.
<!-- source: internal/component/config/yang_schema_order.go -- definitionOrder -->
<!-- source: internal/component/config/yang/compiler/definition_order.go -- SchemaChildrenInDefinitionOrder, augmentsInOrder, StatementOrder -->
<!-- source: internal/component/config/yang_schema.go -- schemaFromResolved, yangToContainer, yangToList -->

### List (keyed entries)

```
keyword key1 {
    child1 value1;
}
keyword key2 {
    child1 value2;
}
```

A list entry can also be written on one line, with the key first and the child
values after it. A list with `ze:row-codec` uses its registered grammar to read
those words into named YANG children. For example, in `nlri ipv4/unicast add
192.0.2.0/24`, the family is the key, `add` sets `operation` and the prefix
is one member of `ipv4-prefix`. The printer uses the compact row only when
parsing it reproduces the tree. A partial edit, an inner comment or an
inactive child keeps the block with named fields.
<!-- source: internal/component/config/row_codec.go -- RegisterRowCodec, parseCodecRow, compactRow -->

Other lists assign the values positionally in the list's child order
("Child order" above), so a child a `uses` or an `augment` brings takes the
value at its position there, and the LAST child absorbs every remaining token:

```
nth 2 [ 3491 ]
```

What the last child RECEIVES depends on its node kind, and the schema decides it
rather than the brackets an author happened to write.

| Last child | `keyword key [ a b ];` stores |
|------------|-------------------------------|
| A leaf-list (`ze:syntax "bracket"`, `ze:syntax "value-or-array"`, or a plain YANG leaf-list) | `a` and `b` as two MEMBERS, through the same store the block form uses |
| Any other leaf (a leaf, a multi-word leaf, a flex value, a presence container's value) | the single string `"[ a b ]"`, joined with any other tokens on the line |
| A container, a list, an inline list or a freeform block | nothing: the line is refused, naming the child and the block form to write instead |

So `nth 2 [ 3491 ]` and `nth 2 { asn [ 3491 ]; }` produce one tree. A leaf-list
before the last child takes its one value as a member the same way, and a
value that falls on a container or a list (`peer A "x"` gives `x` to the
peer's first child, the `connection` container) is refused, because no printer
could write it back (`refuseInlineSlot`).

On the screen, an entry with a key and nothing beneath it prints as its key
line alone, `hop 192.0.2.1`, never as `hop 192.0.2.1 { }`. The line is a
one-line entry with no values, and `parseListInlineEntry` stores the same empty
entry the empty block stores, so an operator can type either form. The entry
keeps its block when it is the keyless default entry or a repeat of it, when it
is deactivated (`inactive: hop 192.0.2.1 { }`), or when a comment sits inside
its braces. A comment above the entry or after it stays on its line. The line
writes the entry's key exactly as the block's opening line does, so it reads
back to the same key. The screens write this form for a keyed list: the
editor's `show` with or without columns, `ze config show`, `show config
source`, `show config running | implied`, the web config view and the blame
view. An entry of an inline list (`ze:syntax "inline-list"`)
with nothing beneath it is the one exception, and still prints as an empty
block, `name key {` then `}`, because `WriteInlineListEntry` writes its
one-line form only for an entry that holds a value. `show | compare`, the
editor's change view and every saved or file form (a commit, a backup, an
archive, `ze config migrate`, `ze config fmt`) print the entry's full block,
`hop 192.0.2.1 {` then `}`.

The parser stores a list's anonymous entry, `name { ... }`, under the key
`default`, the same key `name default { ... }` stores. A printer omits that key
only where the word `default` cannot stand as the key: in a keyless list, a list
keyed by several leaves, and a list whose key type refuses `default` (a numeric
key, say). In any other keyed list `default` is the entry's key and prints like
any other: after `set system authentication user alice public-keys default
type ssh-ed25519`, every screen and every file form names the key `default`
exactly where it would name a key `k1`, and an anonymous `interface { weight 2 }` under
a static route's `next` shows as `next interface default 2`. Both read back to
the tree they were printed from.
<!-- source: internal/component/config/serialize.go -- listKeyImplicit -->

"Nothing beneath it" is judged by what the block would print, not by what the
tree holds. An entry whose only content is a `ze:ephemeral` leaf, such as a user
whose `plaintext-password` is not yet hashed, prints on the screen as its key line, because
the printer never writes that leaf. The editor's display does show the pending
password, so it writes `user alice {` with the masked row inside, and
`authentication {` above it where the screen would print `authentication user
alice`. The validated text is the screen's text without that row. The reader
that matches the change view's rows to screen lines ("One reader matches rows
to lines", above) matches this display the same way: the `user alice {` row
carries the hint of the validated line `user alice` or `authentication user
alice`, and the password row, the opening `authentication {` row and the
closing rows carry none.
<!-- source: internal/component/config/serialize.go -- keyOnlyListEntry, WriteListEntry, printedChildrenLocked, childPrints, WriteInlineListEntry -->
<!-- source: internal/component/cli/model_render.go -- Model.validationLineMapping -->
<!-- source: internal/component/cli/line_fold.go -- unfolding, unfoldedRest -->
<!-- source: internal/component/config/serialize_annotated.go -- serializeAnnotatedList -->
<!-- source: internal/component/config/serialize_blame.go -- serializeBlameList -->
<!-- source: internal/component/cli/diff_tree.go -- diffPrintedListEntry -->

The serializer writes the one-line form back for a list whose schema has exactly
ONE child and that child is a leaf-list. Every other list keeps the block form,
because the one-line form drops the child NAME and a reader could not tell which
leaf the members landed in. The exception is a list the printer groups into
positional rows, whose child order already names each value: holding one
entry, it prints that row on its own line (`interface ppp0 2`, "Container
(block)" above). A list with an entry whose key is one of its child
names is written one block per entry, never as `name { key value }`, which
reads back as an anonymous entry setting that child (`entriesArePositional`).
<!-- source: internal/component/config/parser_list.go -- parseListInlineEntry, setInlineLastChild, isInlineLeafListChild, refuseInlineSlot, inlineSlotTakesValue -->
<!-- source: internal/component/config/serialize.go -- entriesArePositional -->
<!-- source: internal/component/config/serialize.go -- inlineLeafListEntry, writeInlineLeafListMembers -->

### Entries written under one key

A list holds one entry per key, and a second entry under a key the list
already holds is refused as a duplicate list key. The parser admits a second
entry in four cases:

| Case | Example |
|------|---------|
| Either entry is deactivated, in any list, in either order | `inactive: hop 192.0.2.1 { }` then `hop 192.0.2.1 { }`, or the reverse |
| A list its schema declares a sequence with `ze:ordered` | two `ipv4/unicast add ...` lines in one `nlri` block or two `route r1 { }` blocks in the `flow` block of an ExaBGP config, which ExaBGP reads as two routes |
| A keyless list with a display key | two `update { }` blocks under one peer |
| An inline list, when the two entries both carry `path-information` and differ in it, or both carry a route distinguisher (`rd`, `route-distinguisher`) and differ in it | two ADD-PATH routes under one prefix, or two VPN routes under one prefix with `rd 65001:1` and `rd 65001:2` |

The tree keeps both entries, in the order written, and keeps two facts about
each apart: the key the operator wrote, and the storage key that addresses the
entry in the tree. The first entry written under a key is stored under that
key. A later one is stored under a generated key, the written key followed by
`#N` with the first free N, and the tree records the key it was written under
(`Tree.ListEntryKey`). The record is beside the list, never in the key's
spelling, so a key the operator wrote with such an ending is that key: `x#1`
beside `x` is two keys, and a repeat of `x` is stored under a key neither of
them holds.

`ze:ordered` is the schema's own declaration that a list is a sequence, so no
parser names such a list. An inline list (`ze:syntax "inline-list"`) takes
the declaration as a list does. The set parser admits the same repeat, and a
container written in two blocks keeps the entries of both when its list is a
sequence, where any other list keeps the second block's entry under a key
both use. An inline list is the one exception to that last rule: when the
second block's entry differs in `path-information` or in its route
distinguisher from the entry the first block stores under the key, the merge
keeps both, as the parser does in one block. A flex container
(`ze:syntax "flex"`) takes the declaration too.
Its named blocks (`vpls site5 { }`) are always entries. A nameless block
(`vpls { }`) merges into one container, the later statement winning, unless
the container is a sequence: then each nameless block is an entry of its own,
stored under the anonymous key `default`. Both `list nlri` in `ze-bgp-conf.yang`
and the ExaBGP migration schema declare sequence lists with `ze:ordered`.
<!-- source: internal/component/config/parser_list.go -- allowsDuplicateParsedListEntries -->
<!-- source: internal/component/config/parser_freeform.go -- (*Parser).parseFlex -->
<!-- source: internal/component/config/tree.go -- keepsRepeatedEntries, (*Tree).mergeFrom -->
<!-- source: internal/component/config/yang_schema.go -- getOrderedExtension -->
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- list nlri -->
<!-- source: internal/exabgp/migration/yang/exabgp.yang -- flow route, l2vpn vpls -->

Every printer of the hierarchical form writes the key as written: the file
form, `ze config fmt`, the editor's `show` with or without columns, the
change view and the blame view. In the file form and in the set form a config
parses, prints and parses back to the same entries, repeats and their order
included. Two entries are the same only when they were written under the same
key: a repeat of `x` and a literal `x#1` are different entries to the change
view.

Three places hold a repeat in a form of their own:

| Place | What it holds for a repeat |
|-------|----------------------------|
| The set form, with or without metadata (`SerializeSet`, `SerializeSetWithMeta`: the editor's working content, a session commit, a draft) | Each line addresses an entry by its storage key, so every line names one entry. A repeat opens with its record line, `set <list> <generated key> !list-key <key as written>`, before any other line of the entry: `set bgp peer "edge#1" !list-key edge`. `!list-key` is the reserved word the lowered map uses, which no YANG node name can be. The set parser files the entry under the generated key with the written key recorded, so a deactivated entry and an active one written under one key read back as two entries. It judges the written key as typed and refuses a storage key that is not the written key, `#` and a number. Once the text is read it refuses a repeat the hierarchical form would refuse: two active entries under one key in a list that admits none. A set line that names the generated key of a repeat the tree holds reaches it, on a list whose key type refuses that spelling too. The set view with columns (`SerializeAnnotatedSet`) addresses every entry the same way, record line included, so two entries written under one key show on two addresses |
| The lowered map (`ToPluginMap`, `ToRunningMap`, `ToMap`) | The repeat under its storage key, such as `ipv4/unicast#1`, because a map holds one entry per key. `ToPluginMap` and `ToRunningMap` put the written key inside that entry under the reserved key `!list-key`, as an array of that one key, which no YANG node name can be; `TreeFromPluginMap` restores it, so a tree rebuilt from a delivered map prints and reads the repeat under its written key, and refuses the reserved key in any other shape. `ToMap` carries no reserved key |
| A path typed in the editor or the web UI, and a change file | The storage key: `hop 192.0.2.1` reaches the first entry written under that key, and the generated key reaches the repeat. The storage key is the entry's identity, and the written key holds its key values: a rename or copy of a repeat in a list keyed by several leaves carries over the key leaves it was written under, never the generated suffix, a rename or copy onto a repeat's generated key is refused naming the key that entry was written under, and `discard` puts a deleted repeat back under the storage key it held. A change file holds only what its session changed, so the entry written first under the key is not in it: a session edit under a repeat files the entry in the change file as that repeat, opened by its record line as in the set form, and the file reads back for the next edit and for the commit. The edit therefore reaches the repeat on a list whose key type refuses the generated key's spelling too (an address, an enumeration, a pattern such as a peer name's) |

The active configuration holds no deactivated entry (`PruneInactive`), so an
active entry written beside a deactivated one is its key's only entry there,
stored and delivered under the key as written.

A reader of a lowered map never parses a storage key. A plugin, or any other
reader that compares an entry's key with a value (the watchdog compares an
`nlri` key with the registered families), reads the key as written with
`configvalue.EntryKey`, which answers the `!list-key` record when the entry
carries one and the map key otherwise, and refuses the reserved field in any
other shape. The delivered shape is described for plugin authors in
`docs/architecture/api/process-protocol.md`, beside the `@<list>` order key.
<!-- source: internal/core/configvalue/configvalue.go -- ListKeyField, ListKeyRecord, EntryKey -->
<!-- source: internal/component/bgp/plugins/watchdog/config.go -- nlriFamilyName -->
<!-- source: internal/component/config/parser_list.go -- addParsedListEntry, allowsDuplicateParsedListEntries -->
<!-- source: internal/component/config/parser_freeform.go -- addParsedInlineListEntry, allowsDuplicateInlineListEntry -->
<!-- source: internal/component/config/tree.go -- (*Tree).AddListEntry, (*Tree).ListEntryKey, (*Tree).promoteListRepeats, (*Tree).ToRunningMap -->
<!-- source: internal/component/config/serialize.go -- WriteListEntry, WritePositionalListEntry, WriteInlineListEntry -->
<!-- source: internal/component/config/list_key.go -- setFormEntry, ListKeyTokens, ListEntryDestination -->
<!-- source: internal/component/config/list_repeat.go -- writeListKeyRecord, (*SetParser).listKeyRecord, (*SetParser).inlineListKeyRecord, (*SetParser).refuseUnadmittedRepeats, addressesRepeat -->
<!-- source: internal/component/config/serialize_set.go -- serializeSetList, serializeSetMetaList -->
<!-- source: internal/component/config/serialize_annotated.go -- serializeAnnotatedSetList, serializeAnnotatedSetInlineList -->
<!-- source: internal/component/config/setparser_refusal.go -- (*SetParser).lineKeyRefusal -->
<!-- source: internal/component/cli/editor_walk.go -- (*Editor).walkOrCreateChange, walkOrCreateTreeLike, repeatIn -->
<!-- source: internal/component/config/tree_restore.go -- (*Tree).RestoreListEntry -->
<!-- source: internal/component/config/running_map.go -- writtenListKeyOf, ActiveConfigMap -->
<!-- source: internal/component/config/plugin_map.go -- TreeFromPluginMap -->
<!-- source: internal/component/config/prune.go -- PruneInactive, pruneListsEqual -->

### What a reader receives

`(*Tree).ToMap` lowers the parsed tree to `map[string]any` for delivery, and the
shape it emits for a leaf-list or a list is not the one the node type suggests.
An in-process component receives that map unchanged. A plugin receives it
marshaled to JSON, which turns a `[]string` into a `[]any`.

| Node | Members | In process | After JSON |
|------|---------|------------|------------|
| leaf | set | `string`, whatever the YANG type | `string`, whatever the YANG type |
| leaf-list | none active | key absent | key absent |
| leaf-list | exactly one | bare `string` | bare `string` |
| leaf-list | two or more | `[]string` | `[]any` |
| list | any count, one included | `map[string]any` keyed by the list key | `map[string]any` keyed by the list key |

Three consequences decide how a reader is written. A plain leaf is a STRING at
both ends, whatever its YANG type says. `Tree.values` is a `map[string]string`
and the lowering copies it through, so a `boolean` leaf arrives as `"true"` and
a `uint16` leaf as `"30"`. A leaf-list is not always a slice, so asserting one
drops the value at exactly one member. A list is never a slice at any count.
Its key leaf is the map key rather than a field inside the entry, so asserting a
slice drops it at every count.

A list whose YANG key names several leaves (`key "peer network-instance interface"`, the
BFD `single-hop-session` list) is keyed by the entry's canonical ADDRESS, not
by its first word: the first key leaf's value, then `name value` for each other
key leaf in YANG key order whose value is not its YANG `default`. A key leaf
with no default is omitted only when absent. So the entries
`single-hop-session fe80::b { interface zbl0; }` and
`single-hop-session fe80::b { interface zbl1; }` are stored, and delivered to
the plugin, under `fe80::b interface zbl0` and `fe80::b interface zbl1`, and
`network-instance default` written or omitted is the same entry. The other key leaves stay
leaves of the entry as written. A key value of such a list that is empty or
holds whitespace is refused at parse, because it would make the address
ambiguous, and two entries with one address are refused as a duplicate list
key. Brace form writes the first value alone on the opening line, because the
body carries the other key leaves. Set form writes the whole address on every
line of the entry (`set bfd single-hop-session fe80::b interface zbl1 profile
fast`), each token quoted on its own, plus one line holding the address alone,
and never a line that sets a key leaf the address carries. The set parser
(with and without meta) reads an address left to right: the first token is the
first key value, then a `name value` pair is consumed while the next token
names another key leaf of the list and a token follows it; a key leaf named
twice is refused. The CLI editor reads every path by the same rule, so
`set bfd single-hop-session fe80::b interface zbl1` creates the entry on
`zbl1` (with its `interface` leaf written), a leaf after the address lands on
that entry only, `delete` of a full address removes one entry, and a set-form
`show` of `fe80::b` matches the address as one segment and prints none of the
link entries' lines. A rename or copy changes only the first key value: the
other key leaves carry over, a destination that changes one is refused with
the delete and set lines that move the entry, and the session change file
writes each key as one quoted token. A rename or copy of an entry of a keyless
list, or of an entry under one, is refused. A list whose key names one leaf
keeps its key exactly as written.

An empty single-key entry is still configuration. For example,
`interface { dummy zetrk1 {} }` saves as `set interface dummy zetrk1`,
and parsing that line recreates the entry. Plain and metadata-bearing set
files preserve it without requiring a description or another placeholder
leaf. A nonempty single-key entry needs no extra address-only line: its
children already recreate it. An inactive empty entry uses `nop` instead
of `set`, preserving its inactive state. Annotated set displays use the same
entry lines with their metadata gutter.
<!-- source: internal/component/config/serialize_set.go -- serializeSetList, serializeSetMetaList -->
<!-- source: internal/component/config/serialize_annotated.go -- serializeAnnotatedSetList -->

The web editor addresses the entry by its address as path segments
(`/show/bfd/single-hop-session/fe80::b/interface/zbl1/`); its list table heads
the key column with the first key leaf and links each row to its own segments,
and its add form posts the other key leaves as fields that complete the
address. Neither the add form nor the rename form changes the case of a key.
gNMI names the keys (`single-hop-session[peer=fe80::b][interface=zbl1]`): a
path must name the first key leaf, `[network-instance=default]` names the same entry as no
`network-instance`, a response path names every key leaf from the schema (an absent one at
its default), and a Set of a key leaf is refused as naming it twice.
<!-- source: internal/component/config/list_key.go -- BuildListKey, ParseListAddress, canonicalParsedListKey, ListKeyOpeningValue, setFormEntry, emitAddressLine, ListPathStep, ListAddressSpan, WalkListEntryPath, ResolveListEntryTarget, ListEntryDestination, splitQuotedTokens -->
<!-- source: internal/component/config/serialize_set.go -- FilterSetByPath, setPathSegments -->
<!-- source: internal/component/cli/model_commands_edit.go -- cmdSet, listEntryMove -->
<!-- source: internal/component/web/handler_config_walk.go -- walkSchema, walkTree, isListEntryPath -->
<!-- source: internal/component/web/fragment.go -- buildListTable, buildContextHeading -->
<!-- source: internal/component/gnmi/path.go -- pathToSegments, segmentsToPath -->
<!-- source: internal/component/config/parser_list.go -- addParsedListEntry -->

Read all three through `internal/core/configvalue` (`Bool`, `Int`, `LeafList`,
`ListEntries`) rather than asserting a type. The obligation is stated in the
configuration rule.

A `.(bool)` or `.(float64)` assertion on a delivered leaf never succeeds, and it
fails the way an absent value fails. The reader keeps its default and nothing is
logged, so the operator's setting is discarded in silence. Three shipped call
sites read that way, in `fib/kernel` and the L2TP pool. One of them delegated
every subscriber a /56 whatever `delegation-length` said. A hand-typed test
fixture hides it, because a fixture carrying `"delegation-length":48` as a JSON
number is a payload the producer never emits.

The public lowering loses node types: a bare string is a plain leaf and a
one-member leaf-list alike. A consumer that needs the fully typed tree takes
the PARSED one (`preparePKIConfig`, `cmd/ze/hub/main_pki.go`), never a guess
from that map. The internal running projection below preserves the member
intent needed by BGP's schema-aware reload compiler; it is not a replacement
for the original parsed tree in other consumers.

A list is delivered as a map, and a map states no order, so the operator's ENTRY
ORDER needs a second key to survive lowering. There are three lowerings.

| Lowering | Reads | Carries the order |
|----------|-------|-------------------|
| `(*Tree).ToMap` | gNMI, `ze config show`, config validation, the CLI editor | no |
| `(*Tree).ToPluginMap` | the map delivered to a plugin, at startup and at reload | yes |
| `(*Tree).ToRunningMap` | the internal candidate, running and compensating configuration | yes, plus inactive leaf-list intent |

`ToPluginMap` emits the order of every list of two or more entries as a sibling
key: the list name with an `@` prefix, holding the entry keys in the operator's
order. A YANG node name never starts with `@`, so the sidecar can never collide
with a declared sibling. A list of one entry carries no sidecar.

`ToMap` carries no sidecar at any count, because its consumers are schema-bound:
gNMI would publish a path no YANG module declares, `ze config show | json` would
show the key to the operator, and whole-config validation would refuse it as an
unknown node.

`ToRunningMap` uses the same walker, but retains inactive leaf-list members
under a private `!inactive-members` array of leaf records. Each record keeps
the complete member order and the unique inactive values; a real map-valued
list entry with that spelling remains ordinary data. `TreeFromPluginMap`
restores this intent after the ordinary active values, refusing disagreement.
This lets a declaration rebuild use the current configuration, including
operator-disabled automatic filters, without retaining boot text or reading a
staged file. The internal diff attributes inactive changes to their real leaf
owners, including beneath a whole added, removed or replaced ancestor.
Private intent is a change, never a public config addition or deletion.

Plugin sections, callback diffs, ConfigProvider roots, saved effective peer
data and `show config running` use the active projection. The private
`!inactive-members` records never cross those boundaries. Ordered-list `@`
keys keep their existing plugin contract, and so does the `!list-key` record
of an entry stored under a generated key ("Entries written under one key"):
the active projection keeps both.
<!-- source: internal/component/config/running_map.go -- ActiveConfigMap, restoreRunningMembers -->
<!-- source: internal/component/config/diff.go -- DiffMaps, diffInactiveSubtree -->

The hub binds the selected running map to each actual process's Configure
lifetime. A normal startup uses current configuration, candidate activation
uses that candidate, and compensation uses its existing `before` map. Internal
protocol constructors resolve this scope through the connection's own bridge,
not a process-name guess, boot text or a fresh storage read. The BGP factory
reconstructs that whole map before the ordinary constructor, so globals,
listeners, templates, peers and infrastructure all use the same authority.
The running-map loader reuses plugin/dependency and directory resolution without
re-publishing environment settings or hashing canonical credentials again.
<!-- source: internal/component/plugin/server/startup_removal.go -- ConfigurationFor, bindConfigureConfig -->
<!-- source: internal/component/config/loader.go -- LoadRunningConfig, finalizeConfigLoad -->

An attachment is published only after its selected map and early cache-consumer
replay are ready. Detach matches the exact attachment and retains its latest
running map, serialized with map reads and publication. A later recreation
therefore cannot inherit stale bootstrap intent or lose an accepted update.
<!-- source: internal/component/plugin/coordinator.go -- AttachReactor, DetachReactor, SetConfigTree -->

A `list` declared `ordered-by user` MUST be read with `configorder.Entries`
(`internal/core/configorder`), which returns the entries in the delivered order
and refuses a list of two or more entries that arrives with none. Read an
unordered list with `configvalue.ListEntries`. The obligation is stated in the
configuration rule.

Every printer writes every list's entries in the order the tree recorded,
including plain, positional multi-block, Flex and InlineList entries. This
applies to hierarchical output (`ze config fmt`, `ze config migrate format
hierarchical`, `show`), set and set-with-metadata files, annotated views and
blame. Entries absent from the record print afterward, sorted by key; removed
or repeated keys in the record do not print twice or lose another entry.
`ListEntryKeys` is the shared ordering producer.
<!-- source: internal/component/config/serialize.go -- ListEntryKeys -->

This display rule does not change how consumers read a list. The schema still
carries `ordered-by user` as `ListNode.UserOrdered`, and the readers above keep
their contracts.

Order in a display is distinct from order in a comparison. Reordering a plain
list is no configuration change, including when the list is nested or uses
Flex or InlineList syntax. `PruneUnchanged` removes that order-only difference
without leaving empty ancestor blocks. Reordering a list declared `ordered-by
user` is a change: pruning retains the list as order context, and `show |
compare` marks moved entries. Comments alone are not changes; inactive state
and intentionally present empty containers still are.
Scalar comparisons use the printer's canonical spelling, so replaying the same
value from hierarchical, set or metadata-bearing set form does not invent a
change. Ephemeral nodes remain omitted; hidden persisted nodes still count.
<!-- source: internal/component/config/prune.go -- PruneUnchanged, SubtreesEqual -->

The visual diff uses the entry writers of the hierarchical printer's file form
(`FormFile`), including grouped positional rows and inline leaf-list entries.
It never writes a key-only entry on its key line or a grouped list's one row
on the list's own line: those are the screen's forms (`FormScreen`, written by
`Form.writeListEntry` and `WriteOneRowListEntry`, and folded onto a
container's line where `Form.canInlineContainer` allows it).
<!-- source: internal/component/config/serialize.go -- Form, FormFile, FormScreen, Form.canInlineContainer, Form.writeListEntry, ListUsesMultiBlock, ListPrintsOneRow, WriteListEntry, WritePositionalListEntry, WriteOneRowListEntry, WriteFlexListEntry, WriteInlineListEntry -->
<!-- source: internal/component/cli/diff_tree.go -- diffListEntries, diffPrintedListEntry -->

`ze config diff` compares every root of the two configurations. The `bgp`
block is compared resolved, after group and bgp-level values are inherited
into each peer, at the paths the resolved block gives (`router-id`,
`peer/<name>/session/asn/remote`), so a value a peer inherits shows on that
peer. Every other root is compared as written, under its root name (for
example, `bus/hub/client/edge-01/address`), one entry per leaf: an added or
removed list entry or container lists each leaf it holds. An added or removed
`bgp` peer is still one entry holding the peer. A root whose name is also a setting
of the resolved `bgp` block would give two values one path, so the comparison
refuses it with an operator error rather than show one of them.

The comparison also compares schema-declared user-ordered lists from the
parsed configuration. It reports their entry-key sequence under the existing
`@<list-name>` metadata convention, at the full configuration path (for
example, `firewall/table/wan/chain/input/@term`). Both text and JSON carry the
old and new sequences. A list's first appearance or disappearance is an
addition or removal; a membership or order change in an existing list is a
changed sequence. The order of a plain list is not a change. Inputs need no BGP
block. Every value under a secret leaf is masked after the comparison, so a
rotated secret is reported as changed with neither value shown.

<!-- source: internal/component/config/infra/diff.go -- NewDiffSide, DiffConfigs, diffListOrders, maskDiffSecrets -->
<!-- source: internal/component/config/cli/cmd_diff.go -- compareDiffInputs, parseAndResolve -->

<!-- source: internal/component/config/tree.go -- (*Tree).ToMap, (*Tree).ToPluginMap -->
<!-- source: internal/core/configvalue/configvalue.go -- Bool, Int, LeafList, ListEntries -->
<!-- source: internal/core/configorder/configorder.go -- Entries, OrderKey -->

### Inactive prefix (deactivate / activate)

Any structural statement may be prefixed with `inactive: ` to mark it
inactive. The node stays in the file and round-trips through save/load,
but is removed by `PruneInactive` before consumers see the tree, so the
runtime treats it as absent.

```
bgp {
    inactive: router-id 10.0.0.1;       # leaf -- value preserved verbatim
    inactive: peer scratch { ... }      # list entry -- whole subtree skipped
    inactive: filter { ... }            # container -- whole subtree skipped
    filter {
        import {
            filters [ no-self-as reject-bogons ];
            inactive: filters no-self-as;    # single leaf-list member
            final accept;
        }
    }
}
```

A single deactivated **leaf-list member** keeps its bare value in the
leaf line and is declared inactive by a follow-up `inactive: <leaf>
<member>` statement (above: `no-self-as` stays listed, marked
inactive). Both kinds of leaf-list write it this way: a plain one
(`name-server 8.8.8.8 1.1.1.1;`) and a bracket one (`address [ ... ];`).
`inactive: <leaf> <member>;` with one bare value is the hierarchical
spelling of the set format's `nop <leaf> <member>` (below), on both kinds:
it deactivates the member, and a member the list does not hold yet is
added, deactivated. `inactive: <leaf> [ ... ];` is the whole leaf, so a
whole inactive leaf-list is written in brackets even when it holds one
member.
The internal
`inactive:<member>` token never appears in serialized output -- it
would fail per-item type validation (e.g. `ip-address`) on reparse.
<!-- source: internal/component/config/parser.go -- parseNodeInactive, parseInactiveValueOrArray, parseInactiveBracketMember -->
<!-- source: internal/component/config/serialize.go -- serializeNode -->

The CLI verbs `ze config deactivate <file> <path>` and `ze config
activate <file> <path>` add and remove the prefix. The TUI accepts the
same `deactivate <path>` / `activate <path>` commands while editing.
The mechanism is engine-level: every YANG node is deactivatable, no
schema annotation is required.

In the **set / single-line format**, `nop` is a `set` line marked
inactive, the Junos way: the keyword replaces `set` on a deactivated
line, where the hierarchical format writes the `inactive:` prefix. So
`nop <leaf-list> <member>` adds the member deactivated, as the `set`
line would add it active. "nop" means "no operation": the config entry
exists in the file but produces no operational effect. Toggling
activation is a 3-byte in-place edit (`set` <-> `nop`):

`set` and `delete` in this format are the canonical CLI verbs in their engine
path form, and the parser takes their spelling from `command.Verbs` rather than
writing the words again, so renaming a verb renames the file keyword with it.
`nop`, `inactive`, `comment` and `replace-members` belong to this format alone
and the verb registry holds none of them.
<!-- source: internal/component/config/setparser.go -- cmdNop, cmdSet, cmdDelete, parseNop, nopBracketMember, setBracketLine, bracketMembers, isMemberLeafList -->
<!-- source: internal/component/config/serialize_set.go -- writeInactiveMemberLines -->
<!-- source: internal/component/command/verbs.go -- VerbSet, VerbDelete -->

```
nop bgp router-id 10.0.0.1
```

For leaf-lists with per-member deactivation, a deactivated member is
written `nop <path> <member>`, for both kinds of leaf-list. A plain
leaf-list gives each member its own line: active members use `set`,
deactivated members use `nop`:

```
set system name-server 8.8.8.8
nop system name-server 1.1.1.1
```

A bracket leaf-list sets the whole list on one line, every member listed,
and follows it with one `nop <path> <member>` line per deactivated member.
A `nop` line that names one value is always one member: written before the
list line, or naming a value the list does not hold yet, it adds the member
deactivated, and a later list line that names the member keeps it
deactivated. A later list line still replaces the members, so it drops a
member it does not name. Only a `nop` line that names a list in brackets
(`nop <path> [ ... ]`) deactivates the whole leaf:

```
set interface ethernet uplink mac match 00:00:5e:00:53:01
set interface ethernet uplink unit 0 ipv4 address [ 192.0.2.1/24 192.0.2.3/30 ]
nop interface ethernet uplink unit 0 ipv4 address 192.0.2.3/30
```

A wholly inactive plain leaf-list also uses the bracket form, including when
it holds one member. Separate member `nop` lines retain independent member
inactivity, so activating the whole leaf later restores only its active members:

```
nop system name-server [ 8.8.8.8 1.1.1.1 ]
nop system name-server 1.1.1.1
```

An unordered plain list's bracket `nop` adds missing members and deduplicates
values, like its `set` form. An ordered list's whole spelling restores the
supplied sequence, including repeated values. Both preserve older independently
inactive members, so activating the whole leaf does not activate those members.
Metadata
that owns session assignments or individual member operations retains those
operations and uses a separate `inactive <path>` marker for whole-leaf state;
that marker changes activation without replacing membership or ownership.
<!-- source: internal/component/config/serialize_set.go -- emitValueOrArrayNop, emitMetaValueOrArrayNop, serializeSetMetaChild, writeValueOrArrayAssignments -->
<!-- source: internal/component/config/setparser.go -- wholeLeafListNop, markNopInactive -->

`delete <path> <member>` removes that one member, of a plain or a bracket
leaf-list alike; `delete <path>` removes the whole leaf.

Container deactivation uses a structural `nop <container-path>` line
before its children. Children retain their own `set`/`nop` state:

```
nop bgp
set bgp router-id 10.0.0.1
set bgp neighbor 192.0.2.1 peer-as 65001
```

**Backward compatibility:** the `inactive <path>` keyword from older
configs is still accepted by the parser, and so is `inactive <path>
<member>` after a bracket leaf-list's list line, the spelling an older
release wrote for a deactivated bracket member. Ordinary configuration output
migrates `inactive` lines to the `nop` form; session metadata keeps the separate
whole-leaf marker described above. An older draft could also
spell a bracket list as one quoted value (`address "192.0.2.1/24
192.0.2.3/30"`): when that value fails as one member but each of its words
is a valid member, the parser reads the words as the members.

Coexists with per-feature `disable` semantics (e.g. a peer's
`admin-state disable` leaf), which are protocol-aware and operationally
distinct from "no such node". Use `inactive:` when you want the node
absent at apply time; use the per-feature disable when you want the
protocol to know about the node but treat it as administratively down.

---

### Comments

Plain and metadata-bearing set files read complete lines without a scanner's
64-KiB token ceiling. Comments and unconstrained string values can exceed that
length, and so can the previous value in the `^` field of a metadata prefix. The
user and the source there are cut at 256 bytes. Both parsers retain line numbers
and accept LF or CRLF endings. Transport body limits and each leaf's YANG
constraints still apply.
<!-- source: internal/component/config/setparser.go -- SetParser.Parse -->
<!-- source: internal/component/config/setparser_meta.go -- SetParser.ParseWithMeta -->

A comment runs from `#` to the end of the line, anywhere whitespace may stand,
and is the only comment form. It changes no value. The parser keeps each one on
the statement it was written beside, and the hierarchical printer
(`config.Serialize`, so `ze config fmt` and `ze config migrate format
hierarchical`) writes it back beside that statement, wherever the canonical
order moves the statement:

| Written | Belongs to | Printed |
|---------|------------|---------|
| On its own line above a statement | That statement (leaf, container, list entry, `inactive:` line) | On its own line directly above it, at its indent |
| After a statement on its line, after `{`, after `}` | That statement, its opening line, its closing brace | After the same line, one space before `#` |
| On its own lines after a block's last statement | The block | Inside the block, last before `}`; at the end of the file for the root |
| A group before a block's first statement, a blank line after it | The block's head | First in the block, then one blank line |
| After `[` in a bracket leaf-list | The leaf | Above the leaf |
| Inside a freeform, flex or inline-list body, or a container written without braces | The enclosing statement | Above that statement |

A statement written twice (a leaf set twice, two blocks of one container)
keeps the comments of both. The last same-line comment stays on the line, and
the earlier ones print above the statement.

A container whose inside carries a comment, or whose entries carry one when it
is `ze:flatten` or, on the screen, when it would fold onto its one entry, prints as a block
rather than on one line, because a one-line spelling has no line for the
comment. The container's own comment above it keeps the one-line spelling.

Blank lines are presentation: fmt keeps only the one after a head group.
A comment never makes `PruneUnchanged` keep an unchanged node. The set and
set-meta printers (`SerializeSet` and `SerializeSetWithMeta`) preserve every
`Tree` comment as a `comment <slot> [<path...>] <text>` statement (and
`comment member-leading` / `comment member-trailing <path...> <member> <text>`
for inactive leaf-list members), using `QuoteIfNeeded` so arbitrary comment
text never collides with `#user`, `@source`, `%time` or `^prev` metadata
prefixes. An unquoted `^sha256:` or `^pending:` is no previous value: it says what
the change was typed against, and a damaged one is refused with its line number
([Change Files](change-file-structural-ops.md), "What a change was typed
against"). A leading root `# ze-schema:` stamp is omitted from `comment head` so
persistence writers that prepend `FormatSchemaStamp()` do not stack stale
stamps. `DetectFormat` recognizes `comment ` lines as part of set/set-meta
files, `SetParser.Parse` and `SetParser.ParseWithMeta` attach them back to
their exact `Tree` slots, `SetParser.SkipUnknownRoots` skips comments targeting
unknown roots, and `FilterSetByPath` keeps comments under the selected path.
An editor with no session writes the hierarchical form and keeps its comments,
its stamp replaced rather than stacked (`SerializeStamped`).

The editor's displays print the operator's comments where the tree carries
them: `show` prints through `config.FormScreen.Serialize`, or
`config.FormScreen.SerializeSubtree` below the root, and set output prints
`comment` lines alongside `set`/`nop` lines. The
editor's change view ignores comments when it compares configuration, so a
comment never marks a line changed. It prints no comment line; its validation
highlight still lands on the statement's line in the working text, below any
comment above it.
<!-- source: internal/component/config/parser_comments.go -- commentScope -->
<!-- source: internal/component/config/serialize_comments.go -- writeBlock, writeCommentsAbove -->
<!-- source: internal/component/config/serialize_set_comments.go -- writeSetRootHeadComments, writeSetBlockBefore, writeSetBlockAfter, writeSetLeafLeading, writeSetLeafTrailing, writeSetMemberLeading, writeSetMemberTrailing -->
<!-- source: internal/component/config/setparser_comments.go -- SetParser.parseComment, commentLinePathTokens -->
<!-- source: internal/component/config/serialize_set.go -- DetectFormat, SerializeSet, SerializeSetWithMeta, FilterSetByPath -->
<!-- source: internal/component/config/serialize.go -- CanInlineContainer -->
<!-- source: internal/component/config/flatten.go -- canFlattenContainer -->
<!-- source: internal/component/config/prune.go -- PruneUnchanged -->
<!-- source: internal/component/cli/editor.go -- Editor.stampedWorkingContent -->
<!-- source: internal/component/cli/model_commands_show.go -- Model.renderTreeAtPath -->
<!-- source: internal/component/cli/diff_tree.go -- computeTreeAnnotatedDiff, renderDiffLines -->

### Schema Stamp

Committed config files carry a schema stamp as the first line, naming the Ze
release that wrote them (`YY.WW.DR`: ISO week-year, ISO week, ISO weekday,
release within that day, where `0` is the day's nightly):

```
# ze-schema: 26.41.31
```

The stamp is a comment (ignored by all parsers). On the first line it is always
the file's head, so `ze config fmt` keeps it on line 1. `FormatSchemaStamp` builds it
from `version.Release()` and every persistence site re-emits it: the editor
commit, schema evolution at startup, and downgrade recovery. It is not stored
in the YANG tree. A writer of the hierarchical form goes through
`SerializeStamped`, which replaces the stamp the parsed tree kept as its head
rather than adding a second one, so a file names one release, the one that
wrote it. `ScanStampRelease` reads it back from the first line, and a
file without a stamp yields an empty release. `version.CompareReleases` sorts
an empty or unparseable release (such as a dev build's `dev` or `dev-YY.WW.D0`)
as older than every release, so an unstamped file is never "newer" than the binary.

<!-- source: internal/component/config/stamp.go -- FormatSchemaStamp, SerializeStamped, ScanStampRelease -->
<!-- source: internal/core/version/version.go -- CompareReleases, IsNewerRelease -->

#### Schema Evolution and Migration

Ze keeps the infrastructure that converts a config written in an older format
of its own syntax, and writes the conversion of one format change only once it
has a stable release. No conversion is registered today, so a file in a form
the schema no longer accepts fails to parse with the line and the unknown
keyword, and the fix is editing the file to the current syntax. The configs in
the repository always use the latest format: a YANG change converts them in
the same work. An ExaBGP configuration is converted by `ze exabgp migrate`.

At start, after the config loads, the hub runs every registered
`migration.Evolution` whose `Release` is newer than the file's stamp
(`applyEvolutions`). Each one's `Detect` decides whether the tree needs it, and
`Apply` changes the tree; when any applied, the result is re-stamped with this
binary's release and saved back. An unstamped or `dev`-stamped file runs every
evolution, except one marked `StampedOnly`, which exists for an evolution that
writes an old default into a file: an unset leaf looks the same under both
defaults, so only a dated stamp says which one the file was written under. The
stamp is the one on the content the config loader parsed
(`LoadConfigResult.StampRelease`), so a rollback recovered after a downgrade
(below) still gets the evolutions it is owed. An evolution that changes how the
router behaves carries a `Notice`, logged at Warn with the config file and
whether the change was saved back, and raised as `doctor-config-evolved`; a
shape-only one is logged at Info.

`ze config migrate` runs the registered `migration.Transformation`s
(`--list` names them, `--dry-run` previews them). A feature package adds its own
with `migration.MustRegisterTransformation`, so `migrate.go` never names it;
registered ones run after the built-in `relocated-blocks` step, in registration
order. A block that moved out of a container to become a top-level root is
registered with `config.MustRegisterRelocatedContainer(parent, root)`: both
parsers refuse the old position with `<root> is no longer inside <parent>`,
then `fix: ze config migrate -o <new-file> <file>`, and `relocated-blocks` moves
the block, refusing a list entry written at both positions. A leaf a schema
change retired is registered with `config.MustRegisterRetiredLeaf(path, name,
node, replacement)`: both parsers answer `<name> is no longer a leaf of <path>:
write <replacement> instead`, adding the migrate fix when `node != nil` (and
omitting the migrate fix and schema graft when `node == nil`). A leaf removed
outright with no replacement is registered with `config.MustRegisterDeletedLeaf(path,
name, reason, fix)`: both parsers answer `<name> is no longer a leaf of <path>:
<reason>` with `fix: <fix>`, and `config.MigrationSchema()` leaves the schema
without it (`node == nil`). Otherwise `config.MigrationSchema()` grafts each
relocated root and non-nil retired leaf back, so the migration can read the old
shape.

<!-- source: internal/component/config/migration/evolution.go -- Evolution, Evolve, applicableEvolutions -->
<!-- source: cmd/ze/hub/main_evolve.go -- applyEvolutions, warnEvolutionNotices -->
<!-- source: internal/component/config/migration/migrate.go -- Migrate, DryRun, transformations -->
<!-- source: internal/component/config/migration/registered.go -- MustRegisterTransformation, allTransformations -->
<!-- source: internal/component/config/relocated.go -- MustRegisterRelocatedContainer, relocatedHint, MigrationSchema, ApplyRelocations -->
<!-- source: internal/component/config/retired_leaf.go -- MustRegisterRetiredLeaf, MustRegisterDeletedLeaf, retiredLeafHint, graftRetiredLeaves -->

#### Downgrade Recovery

Automatic recovery applies at boot when a persistent configuration stamped by
a newer Ze release fails to load. Downgrade recovery runs first and keeps its
rewrite. A `ze:validate` refusal is reported directly, and Ze then runs the
earlier configuration recorded on the router if one exists
(`docs/architecture/hub-architecture.md`, "Starting from an earlier accepted
configuration").
<!-- source: cmd/ze/ze_core_start_recovery.go -- runOwnedDaemonStore -->
Before trying older versions Ze identifies the current `pki local-ca` source
from the issuer already given to early plugins, or by inspecting the active
configuration's selection without generating a CA.

| Step | What happens |
|------|-------------|
| 1 | Check the stamp and identify the current CA without publishing config environment settings |
| 2 | Walk stored history newest first and skip versions stamped by newer releases |
| 3 | Parse each candidate without publishing its environment. Verify that it preserves the current CA by comparing public certificates. A verified pair at another directory can match |
| 4 | With no early fork and an empty persistent source, admit a candidate only if it keeps the same generation destination and the legacy guard permits generation |
| 5 | Back up the failing config after admission, then re-stamp and promote the accepted version. An explicit configuration file is also updated. Publication refuses if the active configuration changed during recovery |
| 6 | Apply the accepted daemon environment after promotion. Any held external plugin keeps its original environment and issuer |

A newer-stamped config that needs an early plugin and has no verified CA pair
stops before the fork or generation. If Ze cannot establish trust continuity,
it reports the source or cause and leaves the active configuration in place.
Restore a matching CA pair, use the newer binary, or start Ze explicitly with a
verified compatible configuration file.

<!-- source: internal/component/config/stamp.go -- RecoverConfig -->
<!-- source: cmd/ze/hub/main.go -- recoverableLoadError, runYANGConfig -->
<!-- source: cmd/ze/hub/local_ca.go -- recoverBootConfig, localCAForEarlyPlugins -->
<!-- source: cmd/ze/hub/config_source.go -- publishRecoveredConfig, promoteConfigCandidate -->

---

## Top-Level Structure

```
# Comment
bus {
    endpoint <name> {
        external {
            run <command>;
        }
    }
}

bgp {
    router-id <ip>;                         # BGP-level global (inherited by all peers)
    session { asn { local <asn>; } }        # BGP-level local AS (inherited by all peers)

    group <name> {
        <peer-fields>                       # Group-level defaults (shared by all peers in group)
        peer <name> {
            <peer-fields>                   # Peer-level overrides
        }
    }

    peer <name> {                           # Standalone peer (no group inheritance)
        <peer-fields>
    }
}
```
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- container bgp, list peer -->

### The first pass: plugin declarations before the full parse

A daemon configuring only another subsystem needs no `bgp` block. Runtime peer
building, candidate attachment resolution and the initial peer rebuild return
an empty BGP population without adding a block to its configuration. The
explicit BGP resolver still refuses a missing block when a caller requests one.
<!-- source: internal/component/bgp/config/peers.go -- peerPopulationsFromTree -->
<!-- source: internal/component/bgp/config/loader_create.go -- reloadPeersFromTree -->
<!-- source: internal/component/bgp/config/dissemination_config.go -- disseminationPeersFromTree -->

An external plugin brings its own YANG module, so the root it adds is unknown
until the plugin has run. `config.FirstPass` reads what is needed to run it
from a config whose other sections the schema cannot judge yet. At startup the
daemon obtains the external plugins’ Stage 1 declarations and joins their YANG
modules before parsing the full configuration.
<!-- source: cmd/ze/hub/main.go -- runYANGConfig -->

The first pass is not a second parser. It runs the `Parser` and the
`SetParser` of the full load, with two differences:

| Difference | What it is |
|------------|------------|
| The schema | `PluginOnlySchema` selects the subtrees the compiled model marks with `ze:first-pass`: `bus`, `environment`, and `pki local-ca`. Complete subtrees share their schema nodes with the full parser. They need no separate module resolution. |
| The mode | `SkipUnknownRoots` skips top-level statements outside that projection. It also skips siblings when a container leads to a reserved subtree, as `pki` leads to `local-ca`. Ordinary file and editor parsing use the full schema. |

In the brace form a skipped statement ends as any statement does. With no block
it ends at its terminator. With a block it ends at the `}` that closes its
first `{`, however deep its blocks nest. Braces are counted on tokens, and a
quoted string is one token, so `description "a } here";` closes nothing. A
block still open at the end of the file is refused, naming the line of its
`{`. In the set form, a line that names a top-level section or sibling outside
the projection is left out. A line that deletes or marks an ancestor of a
reserved subtree inactive still affects that subtree. The two forms answer
the same result for the same config.

An unknown keyword inside `bus`, `environment`, or `pki local-ca` is refused.
An external module can add a sibling under `pki`. It cannot add to the
reserved subtree or deviate its definition. This lets the full parser accept
the plugin's configuration while retaining the local CA input read before
fork.

The first pass answers:

| Field | Content |
|-------|---------|
| `External` | Each declared endpoint that runs as another program: an `external` block with a `run` string inside `bus { endpoint ... }`, or a command line given with `--plugin`. A compiled-in plugin (`internal`), an entry with no `run`, and an `inactive:` entry are absent |
| `Hub` | The `bus hub` listener a forked plugin connects back to |
| `Environment` | The values of the `environment` block, applied to nothing |
| `ConfigDir` | The directory the plugins' work directory resolves against |
| `EarlyConfig()` | The active values in the first-pass projection, including the local CA source, for startup consumers |

`External` is not the list of plugins the daemon runs. The full load answers
that list: it adds the compiled-in plugins, the plugins a section declares
inline, and their dependencies. A plugin declared inline under a root the first
pass skips is not in `External`.

The projection holds a part of the file and drops the comments of what it
skipped. `ReadFirstPassSubtree` reads an individually reserved subtree when a
caller needs it independent of the rest of the first pass. Both answers are
for startup inspection. The load validates and saves the full configuration.
<!-- source: internal/component/config/first_pass.go -- FirstPass, FirstPassResult, ReadFirstPassSubtree, parseFirstPass -->
<!-- source: internal/component/config/yang/join.go -- FirstPassPaths, refuseFirstPassAddition, refuseFirstPassDeviations -->
<!-- source: internal/component/config/yang_schema.go -- PluginOnlySchema -->
<!-- source: internal/component/config/parser.go -- SkipUnknownRoots, parseBody, skipStatement, unfinishedSkip -->
<!-- source: internal/component/config/setparser.go -- SetParser.SkipUnknownRoots, skipsLine -->
<!-- source: internal/component/config/parser_comments.go -- commentScope.drop -->
<!-- source: internal/component/config/loader.go -- configDirOf, ExtractPluginsFromTree, MergeCliPlugins -->

---

## Section Types

### environment

Ze-specific block for setting environment configuration from the config file.
See [environment-block.md](environment-block.md) for full documentation.

```
environment {
    tcp { attempts 3; }
}
```
<!-- source: internal/component/config/environment.go -- ListenEndpoint, ParseCompoundListen, parseOneEndpoint -->

### bus

Container for bus endpoints, central participant filters, and hub TLS listeners.

```
bus {
    endpoint <name> {
        internal <registry-name>;    # compiled-in plugin (mutually exclusive with external)
        process in-daemon;           # in-daemon (default) or separate (with internal only)
        encoding json;               # json (default) or text
        receive { ... }              # optional inbound bus filter
        send { ... }                 # optional outbound bus filter
        rib {                        # optional RIB exchange policy (enable by default)
            to enable;               # enable (default) or disable
            from enable;             # enable (default) or disable
        }
    }
    endpoint <ext-name> {
        network-instance <vrf>;      # optional: pin an external endpoint to a declared VRF (external only)
        external {
            run <command>;           # command to execute
            respawn true;            # restart on exit (within plugin's failure-policy)
            timeout 10s;             # startup stall timeout (default: 5s)
            on-exit withdraw;        # optional override: withdraw or keep (omit to allow runtime exit disposition)
        }
        encoding json;
        receive { ... }
        send { ... }
        rib { to disable; from enable; }
    }
    participant /bgp/group/transit {
        receive { ... }
        send { ... }
        rib { to disable; from enable; }
    }
    hub {
        server <name> { ... }
        client <name> { ... }
    }
}
```

| Keyword | Type | Description |
|---------|------|-------------|
| `internal` | string | Compiled-in plugin registry name. Identity stays the compiled registration under any endpoint alias or `process` mode |
| `network-instance` | `zt:network-instance-name` | Optional VRF pin (`ze:reference "network-instance"`) for `external` endpoints only. Refused on `internal` endpoints (`parseSingleEndpointConfig`) because built-in plugins serve all configured VRFs in one process, and refused for undeclared VRFs (`ValidateBusConfig`). Delivers only `<vrf>` events with `network-instance` omitted and stamps inbound RPCs to `<vrf>` |
| `process` | enum | `in-daemon` (default) or `separate` (forks Ze's own binary over TLS connect-back, valid with `internal` only) |
| `external > run` | string | Command to execute for a foreign program |
| `external > respawn` | bool | Whether to restart when the process exits (subject to Stage 1 `failure-policy`) |
| `external > timeout` | duration | Startup stall timeout (e.g., `5s`, `1m`, `500ms`): how long a startup stage may go with no plugin completing one, not a budget for the stage itself. Default: 5s. 0 = use default. Negative rejected |
| `external > on-exit` | enum | Overrides what happens to routes originated by this endpoint on exit (`withdraw` or `keep`). Omitting `on-exit` lets the process's runtime exit disposition apply (defaulting to `withdraw` when unstated) |
| `encoding` | enum | Wire event encoding: `json` (default) or `text` |
| `rib > to` | enum | Whether what this participant sends enters the RIB: `enable` (default) or `disable`. Valid only under `bus > endpoint` and `bus > participant` |
| `rib > from` | enum | Whether the RIB sends routes to this participant: `enable` (default) or `disable`. Valid only under `bus > endpoint` and `bus > participant` |
| `participant <path>` | list | Central `receive`/`send`/`rib` rules for any bus participant named by its short YANG path (or `/bgp/ip/<address>`) |
| `hub` | container | TLS listener (`server`) and managed-config client (`client`) settings |
<!-- source: internal/component/plugin/yang/ze-plugin-conf.yang -- container bus, list endpoint, leaf network-instance, list participant, container hub, container rib -->
<!-- source: internal/component/config/bus_validate.go -- ValidateBusConfig, parseSingleEndpointConfig -->
<!-- source: internal/component/config/misplaced_block.go -- MustRegisterMisplacedBlock, markMisplacedBlocks -->
<!-- source: internal/component/bgp/config/register.go -- init -->

The `rib` block is allowed only under `bus > endpoint` and `bus > participant`,
never under `bgp`, `bgp > peer`, `bgp > group`, or their augmented `bus` blocks.
Writing `rib` under any BGP node is refused at parse time in both brace and
`set` syntax with a misplaced-block hint pointing to
`bus { participant <path> { rib { to disable; } } }`.

**Timeout semantics:** During startup, all plugins synchronize at each stage. The timeout controls how long this plugin waits for all plugins to complete each stage. With multiple plugins, use the same timeout for all, or set the longest timeout on all plugins to avoid fast plugins timing out while waiting for slow ones.

### Managed device labels

In `bus hub server`, each `client` can carry up to 32 labels. For example,
`set bus hub server central client edge-01 label site value lon` assigns the
site `lon` to `edge-01`. A key starts with a lowercase letter and can
contain up to 63 lowercase letters, digits and hyphens. A value contains
1 to 128 printable characters. Quote a value that contains spaces.
<!-- source: internal/component/plugin/yang/ze-plugin-conf.yang -- bus hub server client label -->
<!-- source: internal/component/config/loader_extract.go -- readClientLabels -->

The hub accepts up to 4,096 distinct client names across all its server
blocks. A client listed under several blocks must have the same label keys
and values in each block.
<!-- source: internal/component/config/loader_extract.go -- readManagedClientLabels, managedClientLabelAgreement -->

### dns-source (resolver source lists)

Every consumer that hands resolver addresses on writes one shared container,
the `dns-source` grouping of `ze-types`: `system dns-source`,
`service dns-resolver forward dns-source`, a DHCP subnet's `dns-source`, a
unit's `ipv6 router-advertisement rdnss dns-source`, and
`l2tp pool ipv4 dns-source` / `l2tp pool named-pool dns-source`.

```
dns-source {
    source [ configured received ];   # classes, in fall-through order
    mode first-usable;                # or merge; required with two or more sources
    received-interface [ uplink ];    # narrows received only
}
```

The classes are `received`, `configured`, `self` and `radius`. Each consumer
refuses the classes it cannot use, naming the path, the reason and the fix,
at `ze config validate`, commit and boot: the router and the LAN resolver's
upstream list refuse `self` and `radius`, and only a pool accepts `radius`.
A container that is absent leaves the consumer's built-in default in force;
once written, only what was written applies. Defaults and the selection
rules: `docs/features/dns-resolver.md`.
<!-- source: internal/core/dnssource/select.go -- NewWrittenList, ModeRequiredError, ClassRefusedError -->

### ospf

Top-level native OSPFv2 configuration. The `ospf` container is a YANG config
root and auto-loads the OSPF edge plugin. Interfaces bind to areas explicitly by
setting `interfaces/interface/area`; Ze does not use FRR-style `network <prefix>
area <id>` matching. `network-type` accepts `broadcast`, `point-to-point`, and
`loopback`; passive and loopback records do not open raw sockets. The NSM
consumes `mtu-ignore`, `retransmit-interval`, `transmit-delay`, and dead timers
from the same interface list.

```
ospf {
    router-id 10.0.0.1
    areas {
        area 0.0.0.0 { area-type normal; }
    }
    interfaces {
        interface uplink {
            area 0.0.0.0
            network-type point-to-point
            mtu-ignore true
        }
        interface lo0 {
            area 0.0.0.0
            network-type loopback
        }
    }
}
```

`router-id` uses `ze:validate "ospf-router-id"`. `area-id` and interface `area`
use `ze:validate "ospf-area-id"` and are checked again by the in-process config
verifier so an interface cannot reference an undeclared area.
<!-- source: internal/plugins/ospf/yang/ze-ospf-conf.yang -- ospf container, area and interface lists -->
<!-- source: internal/plugins/ospf/register.go -- InProcessConfigVerifier -->

### network (network instances)

`network` holds the named network instances (VRFs) of the router. Each router runs
the instance `default` in the kernel main table (254), and no config declares it. An
empty `network { }` block and a config with no `network` block are both accepted.
The user section is [Network instances](../../guide/network-instances.md).

```
network {
    instance <name> {
        table <1000..1999>;
        interface [ <interface> ... ];
        route-distinguisher <rd>;
        route-target {
            import [ <rt> ... ];
            export [ <rt> ... ];
            both [ <rt> ... ];
            allow-ce [ <rt> ... ];
        }
        static {
            route <prefix> { ... }
        }
        isis {
            net [ <net> ];
            ...
        }
        ospf {
            router-id <ipv4>;
            ...
        }
        bgp {
            router-id <ipv4>;
            session { asn { local <asn>; } }
            ...
        }
        redistribute {
            destination <protocol> { import <source>; }
        }
    }
}
```

| Key | Rule |
|-----|------|
| `<name>` | 1 to 15 characters. `default`, `all`, `lo` and the name of a configured interface are refused |
| `table` | Mandatory, 1000 to 1999, and used by one instance only |
| `interface` | Interfaces this config declares. An interface belongs to one instance only |
| `route-distinguisher` | Optional RFC 4364 Route Distinguisher (`<asn>:<n>`, `<asdot>:<n>`, or `<ipv4>:<n>`), augmented by `ze-rib.yang` under `ze_bgp`; unique across instances and required whenever `route-target export` is set |
| `route-target` | Optional `route-target-policy` container (`import`, `export`, ephemeral `both`, `allow-ce`), augmented by `ze-rib.yang` under `ze_bgp`. `both` expands deterministically via `ExpandRouteTargetBoth` into canonical deduplicated `import` and `export` lists on load, `ze config fmt`, and `ze config migrate` (`<asn>:<n>`, `<asdot>:<n>`, `<ipv4>:<n>`, `target:`, `rt:`) |
| `static` | The routes of the instance, as in `static { table default { ... } }` and with no `table` around them. The static plugin owns the block. A `bfd` block opens a single-hop BFD session in the instance; an interface outside the instance (or naming an instance) is refused |
| `isis` | IS-IS (Level 1 and Level 2, IPv4 and IPv6) inside the instance, reusing `grouping isis-instance-config` and `policy:igp-export-filter` (omitting `filter import` and default-only SRv6 locator publication). The `isis` plugin owns the block; interfaces outside the instance and VRF master devices are refused |
| `ospf` | OSPFv2 and OSPFv3 inside the instance, reusing `grouping ospf-config` and `policy:igp-export-filter` (omitting `filter import` and refusing default-only extensions: `segment-routing`, `fast-reroute mode ti-lfa`, `opaque`, `extended-prefix`, `extended-link`, `router-address`, `router-information`, `traffic-engineering`, `ldp-sync`, and OSPFv3 `ipsec`). The `ospf` plugin owns the block; interfaces outside the instance and VRF master devices are refused |
| `bgp` | BGP inside the instance, reusing `grouping bgp-instance-config` with its own mandatory `router-id` (nothing is inherited from top-level `bgp`). Unicast families registered with `SupportsNetworkInstance` (`ipv4/unicast`, `ipv6/unicast`) and VRF-capable plugins (`registry.PluginSupportsNetworkInstance`) or external bus endpoints pinned to the same VRF (`bus endpoint <name> { network-instance <vrf>; }`) are accepted; non-instance families, default-only plugins, and router-global top-level-only keys (`bmp`, `ls-export`, `epe`, `healthcheck`, `as-notation`, `drain-on-shutdown`, `rpki` cache servers, `route-server` worker queue size) are refused by name with the exact `delete` fix |
| `redistribute` | The import rules of the instance, as in the top-level block. The redistribute orchestrator owns the block. Each rule's destination must have its block in the same instance (such as `destination isis`, `destination ospf`, or `destination bgp`), and each imported source must declare `InstanceRoutes: true` (`connected`, `static`, `isis`, `ospf`, `bgp`, `kernel`) ([Redistribute Block](#redistribute-block)). When every import of a destination is refused, the fix deletes the destination (`delete ... destination <proto>`); when only a subset is refused, the fix deletes the individual import (`delete ... import <source>`) |
| `import` | Cross-instance route leaking (`from <instance> { ipv4 { filters [ ... ]; final ...; } ipv6 { ... } }`; top-level `network { import ... }` leaks into `default`). Self-import (`X -> X`) and empty `from` blocks with neither `ipv4` nor `ipv6` are refused; `redistribute` handles EventBus routes (`connected`, `static`, `ospf`, `isis`, `kernel`) while `bgp-rib` projects BGP-to-BGP routes directly with full attributes |

A block that breaks a rule is refused for that rule. A correct one is accepted on
Linux with the kernel data plane. On another system the last check of the block
refuses it with `network instance <name>: network instances need Linux`. The `vpp`
backend is refused too. On a Linux kernel without VRF support, the refusal names
the missing option, `CONFIG_NET_VRF`. Any unrecognized key inside an instance is refused, naming the keys an instance accepts. A router-global BGP key placed inside
`network instance <name> bgp` is diagnosed from the schema at top-level `bgp`,
naming the full path, stating that the key runs in the default instance only,
and giving the `delete` fix.
<!-- source: internal/plugins/static/yang/ze-static-conf.yang -- augment of /network/instance -->
<!-- source: internal/plugins/isis/yang/ze-isis-conf.yang -- augment of /network/instance -->
<!-- source: internal/plugins/ospf/yang/ze-ospf-conf.yang -- augment of /network/instance -->
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- augment of /network/instance -->
<!-- source: internal/component/bgp/plugins/rib/yang/ze-rib.yang -- augment of /network/instance for route-distinguisher and route-target -->
<!-- source: internal/component/config/yang/coreyang/ze-types.yang -- typedef route-target, grouping route-target-policy -->
<!-- source: internal/component/config/route_target_both.go -- ExpandRouteTargetBoth -->
<!-- source: internal/core/networkinstance/l3vpn.go -- ParseL3VPNMap, ParseInstanceL3VPN -->
<!-- source: internal/component/config/bgp_blocks.go -- BGPBlocks, WalkBGPBlocks -->
<!-- source: internal/component/config/parser_default_only.go -- defaultOnlyInstanceKeyRefusal -->
<!-- source: internal/component/bgp/config/instance_validate.go -- validateInstanceBGPBlocks -->

A service or protocol of the default instance cannot use an interface of a named
one. These uses are refused on every system, with the path of the
setting, the interface and its instance:

- A listen address of an enabled service that only interfaces of named instances
  hold, such as `environment web server main ip`. The address passes when an
  interface of the default instance, or the loopback, holds it too. A wildcard
  passes, and so does an address that no interface of the config holds. A start
  leaves out the entry alone. The address of a published container port has no
  entry, so a start refuses the whole text for it.
- An interface or a local address in a setting that its feature registered.
  An interface is found by its configured name and by its device: with
  `ethernet wan { os-name eth0; }` in an instance, the Linux name `eth0`, the pattern `eth0*` and a
  `policy interface-group` that holds `eth0` are refused. A `mac match` selects
  its device on the running router, so no check of a config knows the device.
  Such an interface is found by its configured name alone, and a setting that
  names its device is accepted.

A feature that runs in a named instance is judged the other way round: a BFD
`single-hop-session` with `network-instance red`, or a static route of `red`, is refused on an
interface outside `red`. The same per-instance check applies to outbound management clients
that carry `network-instance` (RADIUS, TACACS+, NTP, syslog, `system name-server`,
`system irr`, `dns-resolver forward`, RPKI `cache-server`, and BMP sender `collector`): when
`network-instance` is omitted or `default`, local `source-address` values and `%<iface>`
link-local zones must belong to `default`; when `network-instance` names a VRF, both
`source-address` (`SourceAddressRegistration.SupportsNetworkInstance`), any `%<iface>`
link-local zone on `system log syslog host`, `environment ntp server`, or
`bgp rpki cache-server`, and (`dns-resolver forward` only) `source-address listener` /
`source-listener` must belong to that instance.
<!-- source: internal/core/networkinstance/interface_use.go -- InterfaceUse.InInstance, ValidateInterfaceUses -->
<!-- source: internal/component/config/source_address.go -- SourceAddressRegistration.SupportsNetworkInstance -->
<!-- source: internal/component/config/register_syslog_zone.go -- syslogZoneUses, syslogZoneInInstanceUses -->
<!-- source: internal/plugins/ntp/register_server_zone.go -- serverZoneUses, serverZoneInInstanceUses -->
<!-- source: internal/component/bgp/plugins/rpki/register_cache_zone.go -- cacheZoneUses, cacheZoneInInstanceUses -->
- An interface that a default-instance server address names after a `%` (when its
  entry has no named `network-instance`), or after `%25` in a URL.

Every entry of a `ze:listener` list that uses `zt:listener` has the leaf
`network-instance`, for example `environment ssh server oob network-instance mgmt`. A
value other than `default` is refused on a disabled service too, and in this order:

- A name the config does not declare. The refusal lists the instances there are. A
  start refuses the whole config text for it, because the operator meant another
  instance than any Ze could choose.
- A service that opens its sockets in the default instance only. The refusal names the
  entry and gives the reason of the service, or a general reason when the service
  registered none (`config.RegisterListenerDefaultInstanceOnly`). A start leaves out
  that entry and no other.
- `interface backend vpp`, unless `vpp lcp enabled` is `true`, `vpp lcp netns` is empty,
  `fib kernel` is configured and the instance owns an interface with a Linux device.
- A loopback address (`127.0.0.0/8` or `::1`), written or the default of the list.
  Linux refuses the bind with "cannot assign requested address", because the
  loopback addresses are in the default instance only. A wildcard passes, and it can
  open in the default instance and in a named one together.
- An address that only another instance holds. The refusal names the entry, the
  interface and its instance. The addresses are those of `ni.AddressesOf`, so the
  virtual address of a VRRP group counts. An address that no interface of the config
  holds passes, because a DHCP lease can bring it.

An entry gets one of these refusals at a time, and a start leaves out that entry
alone for each of the last three. The last one also judges an entry of the default
instance, while its service is enabled.

SSH, the web interface, the looking glass, gRPC, gNMI, MCP and Prometheus open their
listeners in a named instance (`config.RegisterListenerInstances`). The socket is bound
to the VRF device of the instance, and never opens in another instance. When the device does not exist, a
commit that opens the listener is refused, while a start and a return to the earlier
configuration let the listener wait for the device
([A listener follows the VRF device of its instance](../bfd.md#a-listener-follows-the-vrf-device-of-its-instance)).
<!-- source: internal/component/config/listener_instance.go -- RegisterListenerInstances, ServerEndpoint.Endpoint -->
<!-- source: internal/component/ssh/listener_open.go -- openListener -->

Endpoints of two instances never conflict, so no refusal here says that a port is
used twice. All have the code `config-network-instance`.

With this leaf, each such list has at least three leaves (`ip`, `port` and
`network-instance`). The printer writes a list as rows of values only when it has
at most two ([Container (block)](#container-block)), so every form prints each
value of a listener entry after its leaf name, inside the block of the entry, and
never as `server main 127.0.0.1 3443`. The parser still reads such a one-line
entry, where the third value after the name is `network-instance`.
<!-- source: internal/component/config/flatten.go -- usesMultiBlockForm -->
<!-- source: internal/component/config/yang/coreyang/ze-types.yang -- grouping listener -->
<!-- source: internal/component/config/listener_instance_refusal.go -- refuseListenerInstances, RegisterListenerDefaultInstanceOnly, InstanceListeners, ListenerEntries -->
<!-- source: internal/plugins/networkinstance/validate.go -- refuseUnknownListenerInstance, listenAddressUse -->
<!-- source: internal/plugins/networkinstance/listener_address.go -- refuseListenerAddresses, listenerJudge.refuse -->
<!-- test: internal/plugins/networkinstance/listener_address_test.go TestListenAddressJudgedInItsInstance, TestLoopbackRefusedInInstance, TestListenerVPPRefusesInstance -->
<!-- test: internal/component/config/infra/listener_instance_test.go TestMissingInstanceNamedNotConflict, TestStartKeepsRefusedListenerDown, TestListenerRegistrationsNameAService -->

A unit has no setting `vrf`. A config that writes one is refused, and the message
says to write `network instance <name> interface <interface>`.
<!-- source: internal/component/iface/register_unit_vrf.go -- unitVRFLeaf -->

`ze config validate` prints the problem, the reason and the fix of a refused
instance. `show config validation <file> | json` reports it under the code
`config-network-instance`, with the reason in `help` and the correction in
`fix`, and `ze show diagnostic config-network-instance` explains the code. A correct
instance on a system that is not Linux has the code `config-host-backend`, because
that verdict is about the host and not about the file. A
value outside its length, characters or range has the YANG code of
that check (`config-yang-length`, `config-yang-pattern`, `config-yang-range`),
and an unknown field has `config-parse`.
<!-- source: internal/plugins/networkinstance/validate.go -- refusedInstance, systemRefusal, codeConfigNetworkInstance, codeConfigOtherSystem -->
<!-- source: internal/plugins/networkinstance/dataplane.go -- networkInstanceDataPlane -->
<!-- test: internal/component/config/cli/cmd_validate_network_instance_test.go TestValidationNamesTheRefusedNetworkInstance -->
<!-- source: internal/plugins/networkinstance/yang/ze-network-instance-conf.yang -- container network, list instance -->
<!-- source: internal/plugins/networkinstance/validate.go -- validateNetworkInstanceTree, listenAddressUse -->
<!-- source: internal/core/networkinstance/validate.go -- ValidateName, ValidateTableID, ValidateInterfaceCollisions -->
<!-- source: internal/core/networkinstance/interface_use.go -- ValidateInterfaceUses -->
<!-- source: internal/core/networkinstance/server_zone.go -- ServerInterfaceUse -->
<!-- test: internal/component/config/register_syslog_zone_test.go TestInterfaceUsesSyslogServer -->
<!-- source: internal/core/networkinstance/devices.go -- InterfaceDevices -->
<!-- source: internal/plugins/iface/netlink/register_link_requirements_linux.go -- networkInstanceInUse -->

`network { instance <vrf> { bgp { ... } } }` shares `grouping bgp-instance-config`
from `ze-bgp-conf.yang` (plus the 14 purely per-VRF and 3 split BGP sub-plugin
augments: `adj_rib_in`, `filter_community`, `filter_irr`, `gr`, `hostname`,
`llnh`, `rib` `rib-settings`, `role`, `softver`, `rpki` peer policy, `rs` peer
policy, and the 6 NLRI payload modules), while router-global leaves and blocks
(`as-notation`, `drain-on-shutdown`, read-only `container rib`, `rpki` RTR
servers, `rs` `route-server` worker queue, `bmp`, `ls-export`, `epe`, and
`healthcheck`) stay under top-level `bgp` only. The reactor runs unicast BGP
sessions in each instance.
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- grouping bgp-instance-config, augment /network-instance:network/network-instance:instance -->

### filter import (Loc-RIB attachments)

`isis`, `ospf`, `static`, `connected` and `rib` each carry the same
`filter { import { ... } }` block, declared once as the `rib-import-filter`
grouping in `ze-policy-conf`. `filters` is an ordered list of names of filter
instances defined under the top-level `policy {}` root. `final` is mandatory.

```text
policy {
    prefix-list ISIS-IN {
        entry allowed { prefix 10.0.0.0/24; }
    }
    statement ISIS-IN-PREFIXES {
        rule allow-listed {
            when { prefix-list ISIS-IN; }
            action accept;
        }
    }
}
isis {
    filter {
        import {
            filters [ ISIS-IN-PREFIXES ];
            final deny;
        }
    }
}
```

| Keyword | Type | Description |
|---------|------|-------------|
| filters | ordered leaf-list of string | Filter instance names (`statement` or `family-filter`), run in order. A rule's `action accept` or `action deny` ends the chain immediately; `action continue` (or `default continue`) passes the route on |
| final | `accept` or `deny` | Decides a route that continued past every filter. Required, even with no filters |
<!-- source: internal/component/policy/yang/ze-policy-conf.yang -- grouping rib-import-filter -->
<!-- source: internal/component/policy/rib_compile.go -- ribChain.Evaluate -->

The protocol's chain runs first, then the `rib` chain. A rejected route stays
in the Loc-RIB as a hidden path that is never selected. A commit that changes
a chain judges every stored path again. Load refuses these chains
([Route Policy at the Loc-RIB](../../guide/route-policy.md)):

- a chain with no `final`
- a `<plugin>:<filter>` reference
- a name that is not a `policy` instance
- a filter that reads a field the routes do not carry
- a filter type with no Loc-RIB route evaluator
<!-- source: internal/core/rib/policy/policy.go -- Snapshot.Evaluate -->
<!-- source: internal/component/policy/rib_compile.go -- readRIBChain, compileRIBChain, installRIBImports -->

### filter export (IGP export chain)

`isis` carries `filter { import { ... } export { ... } }`, declared as the
`igp-filter` grouping in `ze-policy-conf`. The export chain has the same two
keywords as the import chain and judges every route redistribution hands the
protocol, before it is advertised: a rejected route is not advertised, and a
`modify` instance's `set metric` becomes the advertised metric.

```
isis {
    filter {
        export {
            filters [ loopbacks ];
            final accept;
        }
    }
}
```

Load refuses an export chain with no `final`, a name that is not a `policy`
instance, and a filter that reads a field a redistributed route does not carry,
`level` among them ([Route Filters and Redistribution](../../guide/redistribution.md)).
<!-- source: internal/component/policy/yang/ze-policy-conf.yang -- grouping igp-filter -->
<!-- source: internal/component/policy/export_chain.go -- CompileExportChain, ExportChainPath -->

### Peer Groups

Peers are organized into named groups under `bgp`. Groups provide shared defaults inherited by all member peers.

#### Group Structure

```
bgp {
    group <name> {
        <peer-fields>               # Group-level defaults
        peer <name> {
            <peer-fields>           # Peer-level overrides
        }
    }
}
```

| Element | Type | Purpose |
|---------|------|---------|
| `group` | list (key: name) | Named collection of peers with shared defaults |
| `peer` inside group | list (key: name) | Peer with optional overrides of group defaults |
| `peer` at bgp level | list (key: name) | Standalone peer (no group inheritance) |
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- list group, list peer -->

#### 3-Level Inheritance

| Priority | Source | Scope |
|----------|--------|-------|
| Lowest | `bgp` block globals | `session { asn { local; } }`, `router-id` -- inherited by all peers |
| Middle | Group defaults | All `peer-fields` set on the group |
| Highest | Peer overrides | All `peer-fields` set on the peer |
<!-- source: internal/component/bgp/config/resolve.go -- ResolveBGPTree, deepMergeMaps -->

Containers (like `capability`, `timer`) deep-merge at key level -- both group and peer capabilities are combined. Leaves (like `hold-time` inside `timer`) override -- peer value wins over group value.

#### Example

Every peer below gives `remote` and `local` DIFFERENT addresses, and that is a
property of BGP rather than a style choice: the two ends of one session are two
speakers, so they hold two addresses. A configuration naming one address for both
describes a session that cannot exist, and Ze refuses to advertise a route whose
NEXT_HOP is the peer's own address (RFC 4271 Section 5.1.3), so such a peer
receives nothing while looking established. The refusal is
`originatedNextHopIsPeerOwn` and `egressNextHopIsPeerOwn`, both in
`internal/component/bgp/reactor/forward_next_hop.go`.

```
bgp {
    router-id 1.2.3.4
    session { asn { local 65000; } }

    group rr-clients {
        timer { receive-hold-time 180; }
        session { capability { route-refresh enable; } }

        peer router-east {
            connection {
                remote { ip 10.0.0.1; }
                local { ip 10.0.0.254; }
            }
            session { asn { remote 65001; } }
        }
        peer client-b {
            connection {
                remote { ip 10.0.0.2; }
                local { ip 10.0.0.254; }
            }
            session { asn { remote 65002; } }
            timer { receive-hold-time 90; }    # Overrides group's 180
        }
    }

    group edge-peers {
        timer { receive-hold-time 30; }
        peer edge-gw {
            connection {
                remote { ip 192.168.1.1; }
                local { ip 192.168.1.254; }
            }
            session { asn { remote 64500; } }
        }
    }
}
```
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- peer-fields grouping -->

#### Peer Name Rules

| Rule | Detail |
|------|--------|
| Required | Every peer must have a name (it is the list key) |
| Unique | Peer-name uniqueness is enforced per BGP block (within one network instance): two peers with the same name in the same BGP block produce a config validation error, while distinct network instances (e.g. `red` and `blue`) may each define a peer with the same name |
| First character | ASCII letter, digit, or underscore (`[a-zA-Z0-9_]`) |
| Subsequent characters | ASCII letter, digit, underscore, hyphen, or dot (`[a-zA-Z0-9_.-]`) |
| CLI usage | `peer <name> <command>` selects the peer |
<!-- source: internal/component/bgp/config/resolve.go -- validatePeerName -->
<!-- source: internal/component/bgp/config/instance_validate.go -- checkInstancePeerNameUniqueness -->

#### A single peer and a dynamic group's range

An address belongs to one peer or to one dynamic group. `config.BGPPeersInRanges`
finds every single peer whose address is inside a dynamic group's range, and
every door asks it:

| Door | Answer |
|------|--------|
| `ze config validate`, the editor and the commit check of the web and API writers | Refused. The editor puts the refusal on the peer's line |
| Commit, reload | Refused, and the running configuration stays |
| `ze start` | The build of the peers leaves out the peer and every group whose range holds it, and logs an error with code `doctor-bgp-peer-in-dynamic-range`. The rebuild before the peers start is the strict one a reload uses, so the daemon then exits with the refusal, as it does for a peer and a group that share a name |
| `create bgp peer` | Refused when a running group's range contains the address |
| A commit or reload whose range contains the address of a peer `create bgp peer` added | Refused. The peer keeps its session |
| The same range in a configuration that comes back: the revert or the abort of a confirmed commit, the compensation of a rejected reload, the undo of a commit that failed partway | Accepted, because an earlier configuration always comes back. The reactor removes the created peer with Cease, Peer De-configured, and reports `doctor-bgp-created-peer-removed`. The peer stays removed, also when the return itself fails and is undone; the report gives the command that creates it again |

The check reads the resolved prefixes of the range, so an `@group` and its
`invert yes` count as the addresses they stand for. It compares as the reactor
admits a connection: an IPv4-mapped address as its IPv4 address, and a
link-local address without its zone. A peer with no address (none written, or
`ip dynamic`) is not judged here; it is refused for that. A peer written inside
a dynamic group is judged against that group's own range too.
<!-- source: internal/component/config/bgp_peer_in_range.go -- BGPPeersInRanges, BGPRangeHolding -->
<!-- source: internal/component/bgp/config/resolve_left_out.go -- leftOutOfStart -->
<!-- source: internal/component/bgp/reactor/reload_tree.go -- RebuildRunningPeers -->
<!-- source: internal/component/bgp/reactor/created_peer_in_range.go -- createdPeerInRangeLocked, refuseRangesOverCreatedPeersLocked, yieldCreatedPeersLocked -->

The plugin server says which reload brings an earlier configuration back:
`beginConfigReturn` brackets a reload whose origin is not a commit, and every
compensation. The undo of the reactor's own dynamic step needs no such word: it
restores the group set it recorded.
<!-- source: internal/component/plugin/server/reload_compensation.go -- beginConfigReturn -->
<!-- source: internal/component/bgp/reactor/reactor_dynamic.go -- reconcileDynamicGroupsJournaled -->

### bgp

Container for all BGP-related configuration (peers, groups, global settings).

```
bgp {
    router-id <ip>;           # Global router-id (inherited by all peers)
    session { asn { local <asn>; } }  # Global local AS (inherited by all peers)

    group <name> {
        # Group-level defaults (inherited by all peers in group)
        session { asn { remote <asn>; } }
        timer { receive-hold-time <seconds>; connect-retry <seconds>; }
        session { capability { ... } }
        session { family { ... } }

        peer <name> {
            # Connection (transport-level)
            connection {
                remote { ip <ip>; port <port>; connect <bool>; }
                local { ip <ip>; port <port>; accept <bool>; }
                md5 { password <string>; }
                ttl { max <0-255>; set <0-255>; min <0-255>; }
            }

            # Session (BGP protocol)
            session {
                asn { local <asn>; remote <asn>; }
                router-id <ip>;
                link-local <ipv6>;
                family { ... }
                capability { ... }
            }

            # Behavior (operational knobs)
            behavior {
                group-updates <bool>;
                manual-eor <bool>;
            }

            # Other
            description <string>;
            timer { receive-hold-time <seconds>; send-hold-time <seconds>; connect-retry <seconds>; }
            rib { adj { in <bool>; out <bool>; } out { ... } }
            bus { receive { ... } send { ... } }
            update { ... }
        }
    }
}
```
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- container bgp structure -->

---

## Peer Keywords

Peer configuration is organized into nested containers by concern.
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- peer-fields grouping -->

### connection (transport-level)

| Keyword | Type | Description |
|---------|------|-------------|
| `connection { local { ip; port; accept; } }` | container | Local address (`auto` or IP), listen port, accept inbound connections (default: true) |
| `connection { remote { ip; port; connect; } }` | container | Peer IP address, dial port, initiate outbound connections (default: true) |
| `connection { md5 { password; } }` | container | TCP MD5 authentication (RFC 2385). The password is bound to `remote ip`, so `remote ip` is the address the neighbor connects from |
| `connection { ttl { max; set; min; } }` | container | GTSM max (RFC 5082), outgoing TTL, minimum incoming TTL |

A local TCP address can be IPv6 link-local. Specify its interface zone, for
example `fe80::1%office` on the bridge `office`. Peer admission refuses a link-local local address without
a zone because TCP needs the interface to bind that source. Ze retains the
configured zones of both TCP endpoints. The `auto` value lets the operating
system select the local address.
<!-- source: internal/component/bgp/reactor/config_nexthop_form.go -- applyLocalAddress -->
<!-- source: internal/component/bgp/reactor/config.go -- parsePeerFromTree -->
<!-- source: internal/component/bgp/reactor/reactor_peers.go -- addPeerLocked -->

Before binding starts, interface zones are declarations. Ze retains different
spellings such as `%3` and `%03` even when neither device exists yet: the same
configuration can create two devices with those literal names. Exact duplicate
peer keys and exact self-addresses are still refused during construction. After
the selected interface plugin completes its startup handshake, BGP checks
physical duplicate and self-address aliases against the current kernel interface
table before opening startup resources. With synchronous kernel apply, that
handshake follows device and address creation. It does not settle a deferred
VPP apply. A peer added after the listener pass receives the same physical check
before it is installed.
<!-- source: internal/component/bgp/reactor/transport_scope.go -- validatePeerTransportsLocked, transportAddressKeyOn -->
<!-- source: internal/component/bgp/reactor/reactor.go -- StartWithContext -->
<!-- source: internal/component/bgp/plugin/register.go -- StartAfter -->

Shared listeners retain the incoming peer's interface zone during address
lookup. The same link-local address on another interface does not select that
configured peer. A link-local `remote ip` with no zone is on the interface of
`local ip`: `fe80::1` with the local address `fe80::2%office` gets the connections
of `fe80::1` on `office` alone. The duplicate check of the configuration reads it the
same way, so that peer and one at `fe80::1%office` are refused as a duplicate remote IP,
whatever their remote ports. An interface name and its numeric index identify the same
physical TCP endpoint. Ze compares those aliases without rewriting the configured
peer key; an interface whose name is numeric takes precedence over a numeric
index, as it does when Go opens the socket. Local listener declarations retain
their distinct spellings; runtime binding reuses one physical socket for aliases
with all of its configured claimants. This applies
when a listener starts, gains or loses a claimant, and follows address events.
An unreadable host interface table refuses an alias match and scoped peer
startup or live admission. A stored socket's configured key and observed TCP
endpoint can establish a claim without that lookup. Otherwise, a remaining
claimant differing only in its interface zone leaves ownership unknown. Such
a listener attributes incoming connections by remote address, and removing a
peer retains the socket until no possible claimant remains. Different addresses
or listen ports need no interface lookup. The read failure appears in
`ze doctor` under `doctor-bgp-transport-scope-unknown`; inspect the reported
access failure and run `ze show interface | summary`.
<!-- source: internal/component/bgp/reactor/transport_scope.go -- sameTransportAddress, scopedPeerAddress, peerIsAt, transportZoneIndex, listenerForAddressPort -->
<!-- source: internal/component/bgp/reactor/register_transport_scope.go -- doctorTransportScopes, transportScopeDiagnostic -->
<!-- source: internal/component/bgp/types/port.go -- NeighborAddress -->
<!-- source: internal/component/bgp/config/resolve.go -- checkDuplicateRemoteIPs, scopedRemoteIP -->
<!-- source: internal/component/bgp/reactor/reactor_connection.go -- listenerClaimants, listenerPeerKey -->
<!-- source: internal/component/bgp/reactor/reactor_peers.go -- doRemovePeer -->

When generic TCP translates an IPv4 wildcard bind into an IPv6 wildcard socket,
a declaration matching its observed endpoint can share that socket. Both
declarations remain claimants; removing either preserves the other, and shared
attribution selects the configured remote peer. This applies only to the
verified stored binding, not to arbitrary wildcard address pairs.
The original stored declaration also keeps a canonical replacement group as an
owner when a reload changes an IPv4-mapped spelling. Comparison does not rewrite
the retained listener key or group declaration. The same identity is used when
a peer is added and when its final removal selects the socket, so a canonical
replacement does not try a second bind or leave a historical entry open.
<!-- source: internal/component/bgp/reactor/transport_scope.go -- newListenerBinding, listenerBindingForAddressPortInInstance, withStoredDeclaration -->
<!-- source: internal/component/bgp/reactor/reactor_connection.go -- listenerClaimantsForBindingInInstance, handleConnectionWithContext -->

Dynamic groups first qualify the accepted socket's actual local address and
listen port, then choose the longest matching remote prefix among those groups.
An `auto` local address accepts any local address on the group's listen port.
Explicit wildcard addresses `0.0.0.0` and `::` retain TCP wildcard binding
semantics; the actual receiving port still has to match the group's listen port.
Wildcard eligibility first compares canonical IPv4 identity, so a mapped
`::ffff:0.0.0.0` declaration keeps `0.0.0.0` semantics without rewriting the
template's address.
The member retains the incoming remote zone in its identity. A connection on
an ineligible local address or port cannot create, count or reuse that group's member.
<!-- source: internal/component/bgp/reactor/reactor_connection.go -- handleConnection, handleConnectionWithContext -->
<!-- source: internal/component/bgp/reactor/reactor_dynamic.go -- containsAddr, findDynamicGroupEligible, tryCreateDynamicPeerAt, buildDynamicPeerSettings -->

Export-chain `next-hop:self` (and route-origination `next-hop self`) uses the
connected local endpoint. A link-local-only next hop still requires negotiated
capability 77 and the route's permitted next-hop encoding. Configuring a
link-local TCP endpoint does not change these rules or permit a link-local
address as an explicit global next hop. Egress next-hop rewriting belongs
exclusively in `filter { export { ... } }`; `session { next-hop }` is not a
valid leaf.
<!-- source: internal/component/bgp/reactor/peer.go -- resolveNextHop, linkLocalOnlyNextHopRefused -->
<!-- source: internal/component/bgp/policychain/nexthop.go -- BuiltinNextHopMode, validateExplicitNextHop -->

### session (BGP protocol)

| Keyword | Type | Description |
|---------|------|-------------|
| `session { asn { local; remote; } }` | container | Local and remote AS numbers |
| `session { router-id; }` | IP | BGP router ID override |
| `session { link-local; }` | IPv6 | IPv6 link-local address for MP_REACH_NLRI next-hop (RFC 2545) |
| `session { family { ... } }` | list | Address families with per-family prefix enforcement |
| `session { capability { ... } }` | container | BGP capabilities (see below) |
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- add-path inside capability container -->

### behavior (operational knobs)

| Keyword | Type | Description |
|---------|------|-------------|
| `behavior { group-updates; }` | bool | Group UPDATE messages for efficiency (default: true) |
| `behavior { manual-eor; }` | bool | Manual End-of-RIB control |

### Other peer-level keywords

| Keyword | Type | Description |
|---------|------|-------------|
| `description` | string | Peer description |
| `timer { receive-hold-time; send-hold-time; connect-retry; }` | container | Timer settings (defaults: 90s, 0/auto, 120s). `connect-retry` applies to dynamic peers alone: it is how long Ze keeps a disconnected one. A non-zero `send-hold-time` must be greater than `receive-hold-time` (RFC 9687 Section 4.4) |
| `rib { adj { in; out; } out { ... } }` | container | RIB configuration (adj-rib-in/out, outbound batching) |
| `bus { receive { ... } send { ... } }` | container | Optional bus filter overrides (augmented onto participant nodes by `ze-plugin-conf.yang`) |
| `update { ... }` | container | Route announcements |
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- grouping peer-fields, containers connection, session, behavior -->

### Capability Section

All capabilities support a four-mode vocabulary, declared once as the
`capability-mode` typedef and reused by every mode leaf under `capability`:

| Mode | Advertise? | Enforcement |
|------|------------|-------------|
| `enable` | Yes | None |
| `disable` | No | None |
| `require` | Yes | Reject peer if capability missing |
| `refuse` | No | Reject peer if capability present |
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- typedef capability-mode -->

**Simple capabilities** -- mode is the value:

```
capability {
    asn4 require;                  # Reject peers without 4-byte ASN
    route-refresh enable;          # Advertise, no enforcement
    graceful-restart enable;       # Keep the peer's routes when it restarts
    extended-message require;      # Reject peers without extended message
    software-version disable;      # Don't advertise
}
```

**Removed capabilities** -- these are not supported and will be rejected:
`multi-session`, `operational`, `aigp`. These were ExaBGP-era capabilities with no ze runtime implementation.

**Block capabilities** -- `mode` key inside block (for capabilities with sub-parameters):

```
capability {
    graceful-restart {
        short-lived {
            restart-time 120;
        }
        long-lived {
            family {
                ipv4/unicast 3600;   # RFC 9494 per-family LLGR period (0-16777215 seconds)
            }
        }
    }
}
```

**Nexthop** -- structured inline list keyed by family:

```
capability {
    nexthop {
        ipv4/unicast ipv6;         # IPv4 unicast with IPv6 next-hop (enable)
        ipv4/mpls-vpn ipv6 require; # IPv4 VPN with IPv6 next-hop (require mode)
    }
}
```

Each line is parsed as: `<family> <next-hop-afi> [<mode>]` where family is the list key, `next-hop-afi` is `ipv4` or `ipv6`, and mode defaults to `enable`.

**ADD-PATH** -- unified block with default direction, per-family overrides, and PATHS-LIMIT:

```
capability {
    add-path {
        direction send/receive;           # default for all families
        limit { receive 10; }             # default PATHS-LIMIT
        family {
            ipv4/unicast { mode require; } # per-family mode
        }
    }
}
```

The `direction` and `limit` on the container are inherited by all negotiated families. Per-family entries override direction, limit, or mode.
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- add-path capability container -->

**Defaults:** ASN4 defaults to `enable`. All other capabilities are absent (opt-in) -- they only participate in negotiation when explicitly configured.
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- leaf asn4 default enable -->

**Mode leaves:** `asn4`, `route-refresh` and `extended-message` are
`capability-mode` leaves, written `route-refresh enable` in a file and
`set ... capability route-refresh enable` in the editor. They take the four
modes only: a bare name (`route-refresh;`), a block (`route-refresh { }`) and
the words `true` and `false` are refused, at parse and at commit. A mode word
outside that vocabulary, on any capability, is a config error that names the
word; the reactor never defaults it to `enable`. `link-local-nexthop` is a leaf
too, and takes `enable` or `disable` only, because its plugin enforces neither
`require` nor `refuse`.
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- leaf route-refresh, leaf extended-message -->
<!-- source: internal/component/bgp/reactor/config_capabilities.go -- parseCapMode, capModeLeaf -->
<!-- source: internal/component/bgp/plugins/llnh/yang/ze-link-local-nexthop.yang -- leaf link-local-nexthop -->

### Family Section

```
family {
    ipv4/unicast;
    ipv4/multicast;
    ipv4/nlri-mpls;
    ipv4/mpls-vpn;
    ipv4/mup;
    ipv6/unicast;
    ipv6/multicast;
    ipv6/nlri-mpls;
    ipv6/mpls-vpn;
    ipv6/mup;
    l2vpn/vpls;
    l2vpn/evpn;
}
```

Block syntax is also supported: `ipv4 { unicast; multicast require; }`.
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- list family -->

### ADD-PATH Section

ADD-PATH and PATHS-LIMIT are configured inside `session > capability > add-path`:

```
capability {
    add-path {
        direction send/receive;      # default for all families
        limit { receive 10; }        # default PATHS-LIMIT (inherited)
        family {
            ipv4/unicast {
                direction receive;   # per-family override
                limit { receive 5; } # per-family limit override
                mode require;       # reject peer if missing
            }
            ipv6/unicast             # inherits direction + limit from container
        }
    }
}
```

The `direction` leaf and the `limit` container's `receive` leaf on the add-path container apply to all negotiated families unless overridden per-family. A `receive` limit is advertised only for a family whose direction includes receive, and the old scalar `limit N;` is refused with the replacement line. Per-family `mode` supports `enable` (default), `require`, `refuse`, `disable`.
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- container add-path, list family, leaf direction, container limit, leaf receive, leaf mode -->

### Bus Block

Every participant registers the messages it sends and receives at compile time
or Stage 1; with nothing written, those registered defaults run. The bus module
augments one shared direction-grouped `bus` container onto every registered
participant node (`bgp > group`, `bgp > peer`, `bgp > route-server`, etc.) and
exposes the same fields inside `bus { endpoint <name> }` and
`bus { participant <path> }`:

```
bus {
    receive {
        allow [ bgp:update bgp:state ];       # or allow none; (absent = all declared)
        from [ /bgp/group/customers ];        # or from none;  (absent = everybody)
        message bgp:update {
            from [ /bgp/peer/edge1 ];         # wins over block-level from
            tag direction [ received ];       # inbound tag filter
        }
    }
    send {
        allow [ bgp:update "cli:show bgp" ];  # or allow none; (absent = all declared)
        to [ /bus/endpoint/collector ];       # replaces registered destinations whole; none = nobody
        message bgp:update {
            to [ /bgp/peer/edge1 ];           # wins over block-level to
            tag direction [ sent ];           # outbound tag filter
        }
    }
}
```

#### Semantics and inheritance

- **Registered defaults run with nothing written.** `show config running | implied`
  displays every registered default under `# implied by:` comments, plus what
  any written override replaced.
- **Keyword `none` means present and empty.** Combining `none` with any other
  entry in the same list is refused at commit.
- **`send > to` replaces whole; `receive > from` limits.** Neither has an add
  or deny form.
- **Per-item group inheritance.** A member's `send > to`, `receive > from`,
  `send > allow`, `receive > allow`, or `message <name>` / `tag <t>` line
  replaces its group's line for that same item whole (`none` replaces it with
  nothing); items the member omits continue to come from its group. Dynamic
  peers inherit their group's `bus` block plus any matching
  `bus { participant /bgp/ip/<address> }` entry inside a configured dynamic
  group's accepted range.
- **Two places, one compiled filter.** Writing conflicting values for the same
  field on a participant's own `bus` block and in `bus { endpoint | participant }`
  is refused at commit naming both lines; identical values are accepted.
- **Raw message injection (`bgp:raw`).** `send bgp <selector> raw ...` requires
  `bgp:raw` in the participant's compiled filter (`bgp:update` does not imply
  `bgp:raw`).
- **Feature requirements (replacing derived bindings).** Derived bindings are
  deleted. With nothing written, `bgp-rib` and `redistribute-orchestrator` run
  by their registered defaults. If an operator's `bus` override removes a
  relationship required by a configured feature (`redistribute` importing BGP
  or targeting `destination bgp`, FlowSpec family, explicit `aigp`, a peer's
  filter chain member requiring `bgp:state`, or peer-up replay), commit
  validation refuses it naming the feature, the participant, and the completing
  bus line.
- **Peer-up replay needs its store.** A route server or a route reflector sends a
  client that comes up the routes it reads from `bgp-adj-rib-in`. A filter that
  feeds it a peer's `bgp:update` and keeps `bgp:update` or `bgp:state` of that
  peer from the store is refused, on either side: the peer's `send`, or the
  store's `receive`. With no `bgp:update` a new client is not sent the routes of
  that peer. A route server and a route reflector hold a new client until the
  store has what each source sent
  ([the wait](../bgp/structural-forwarding.md#receive-validation-and-cache-changes)),
  so the client waits two minutes and gets no route at all.
  With no `bgp:state` the store keeps the routes of a session that ended. The fix
  is the editor lines to enter in order, such as
  `set bgp peer edge1 bus send to /bus/endpoint/bgp-adj-rib-in`. A list that
  holds `none` gets a `delete` line first, because `set` adds a member and `none`
  stands alone. A member that is in the list and deactivated gets an `activate`
  line, because `set` leaves it deactivated. The editor takes each of those two
  lines once, so when several peers are refused only the first refusal prints it. The check
  finds the owner by its `bgp-peer-up-replay` claim and the store by the command
  it serves. It covers a store that runs only as a dependency, with no endpoint
  written. The owner declares whose UPDATEs its replay needs
  (`Registration.ReplaySourceScope`): a route server needs those of its clients
  alone, and a route reflector those of every peer that feeds it, external ones
  included. A peer whose UPDATEs no replay needs is not checked.

<!-- source: internal/component/bgp/config/bus_requirement_replay.go -- checkReplayStoreRequirements -->
<!-- test: test/parse/bus-requirement-refusals.ci -->

<!-- source: internal/component/plugin/busgraph/delivery_graph.go -- DeliveryGraph -->
<!-- source: internal/component/plugin/server/delivery_graph.go -- PeerScopedProcs -->
<!-- source: internal/component/bgp/config/bus_requirements.go -- validateBGPBusRequirements -->
<!-- source: internal/component/bgp/reactor/send_permission.go -- Peer.maySend, sendOrigin, filterPermittedPeers -->
<!-- source: internal/component/bgp/config/resolve.go -- ResolveBGPTree -->
<!-- source: internal/component/bgp/reactor/reactor_dynamic.go -- buildDynamicPeerSettings -->

---

## Redistribute Block

`redistribute { destination <proto> { import <source> } }` is read once at load
and again on every SIGHUP reload, and a config it cannot turn into rules
REFUSES the load, and `ze config validate` and a commit refuse it too. Five
shapes fail, each naming what the operator typed: a source no component
registered, a family name that is not a registered address family, a
`destination` that imports nothing, a `destination` no protocol declared (the
refusal lists `redistribute.DestinationNames`, the declared set), and a rule
naming a source or a destination whose protocol has no block in the config (`import bgp` or `destination bgp`
with no `bgp { }` block, and the same for `isis` and `ospf`). The root each
source or destination needs is declared from the protocol's own `init()`
(`RouteSource.ConfigRoot`, `Destination.ConfigRoot`), before any plugin starts,
so the check names no protocol.

The rules are installed by the redistribute orchestrator, the plugin that owns
the `redistribute` root, from its own config section at startup and at each
reload. The block needs no `bgp` block: redistribution between IS-IS, OSPF,
static and connected runs on a router with no BGP.

`network { instance <name> { redistribute { ... } } }` holds the same list. Each
rule states a table: 254 for the top-level block, and the `table` of the instance
for the block of an instance. A route matches only a rule of its own table. The
orchestrator gets one section for each block, and an instance's block alone loads
it. The five shapes above fail in an instance too, with its config path in the
message. Two checks differ there, and the source is judged before the destination:

| Statement | Refused in an instance when |
|-----------|-----------------------------|
| `import <source>` | the source does not state `RouteSource.InstanceRoutes`. `connected` and `static` do |
| `destination <protocol>` | the instance itself has no block named by `Destination.ConfigRoot`. A top-level block does not count, and a destination that declares no `ConfigRoot` is refused, because nothing shows that it runs in the instance |
<!-- source: internal/component/config/loader_redistribute.go -- redistributeBlocks, refuse, refuseSource, refuseDestination -->
<!-- source: internal/component/config/redistribute/yang/ze-redistribute-conf.yang -- augment of /network/instance -->
<!-- source: internal/component/config/redistribute/yang/ze-instance-import-conf.yang -- grouping instance-import, augment of /network and /network/instance -->
<!-- source: internal/plugins/redistribute/config.go -- rulesAndImportsFromSections -->
<!-- source: internal/plugins/redistribute/instance.go -- registerInstanceNeed -->
<!-- test: internal/component/plugin/server/instance_redistribute_test.go TestInstanceRedistributeLoadsOrchestrator -->

The refusal replaced a warning. The warning left the global evaluator nil, which
disabled every redistribution rule in the file rather than the one line that was
wrong, and its only trace was a startup log line. `ze doctor` on a config file
reports either fault through its config-parse diagnostic, because it loads the
config through `LoadConfig` and the load refuses both (`runChecks`).

An empty rule list installs an EMPTY evaluator rather than leaving the previous
one standing, so a reload that removed the last `redistribute` block stops
redistributing.
<!-- source: internal/component/config/loader_redistribute.go -- ExtractRedistributeRules -->
<!-- source: internal/component/config/loader_redistribute.go -- RefuseRedistributeRules -->
<!-- source: internal/component/config/redistribute/destination.go -- Destination, RegisterDestination -->
<!-- source: internal/plugins/redistribute/config.go -- ruleState -->
<!-- source: internal/component/doctor/doctor.go -- runChecks -->

---

## Address groups

Under `policy`, write `address-group <name> { cidr [ <member> ... ]; }`.
Start the name with an ASCII letter or digit. Later characters may also
be hyphens or underscores. A member is a bare host or a network prefix
without a zone. Write `cidr [ none ];` to match nobody. Omit `cidr` to
reserve an empty group. The optional `invert yes;` complements the
addresses within each family present in the group.
<!-- source: internal/component/policy/yang/ze-policy-conf.yang -- list address-group -->
<!-- source: internal/component/policy/address_group.go -- validateAddressGroup -->

A leaf of type `policy:address-member` outside the group may also name
it with `@<name>`. A list may include an empty group only beside an
address or a group with members. The literal `none` must stand alone
and cannot be a list key.
<!-- source: internal/component/policy/address_group.go -- addressGroupReference -->

## Filter Block

Route filtering via named filter instances. Appears in `peer-fields` grouping
(group and peer levels) and the `bgp` container (global level).

```text
filter {
    import { filters [ bgp-filter-community:ingress ]; final accept; }
    export { filters [ PREPEND-OUT ]; final deny; }
}
```

| Keyword | Type | Description |
|---------|------|-------------|
| `import`, `export` | presence container | Configure one direction's policy |
| `filters` | ordered leaf-list of string | Named filter instances (`statement`, `loop-detection`, `family-filter`, `remove-private-as`), built-in `next-hop:*` steps, or `<plugin>:<filter>` references; may be empty |
| `final` | mandatory enumeration | `accept` or `deny`, with no default |

Chains are cumulative across config levels (bgp > group > peer). A member is
the plain instance name of a filter. A BGP chain reaches pure-data match sets
(`prefix-list`, `as-path-list`, `community-match`), `as-path-length`, and
`reject-asn` lists through a `policy { statement }` rule's `when` block
(`statement NO-TRANSIT-IN { rule allow-clean { when { reject-asn NO-TRANSIT; } action continue; } default deny; }`,
then the member `NO-TRANSIT-IN`); a BGP chain naming a pure-data list directly
is refused at commit. A filter type that serves a chain member role of its own
can also be written in the filter-type form `statement:NAME` or a plugin-qualified
`<plugin>:<filter>` form.

The most-specific present direction supplies the final disposition; an absent
child inherits it. Each original bgp, group and peer layer is validated before
inheritance, even when it has no peers. A child cannot repair a parent's missing
final. Dynamic group templates take the cumulative bgp/group filters and the
group's final when present.

Filter accept continues and reject stops. On exhaustion, including an explicitly
empty policy, the final decides. Full payload modifications end filter traversal
but still receive the final decision. With no explicit policy at any inherited
level, EBGP rejects at exhaustion and IBGP accepts. Automatic and inactive
references do not establish explicit policy presence (RFC 8212 Section 3).
<!-- source: internal/component/bgp/filterapi/policy.go -- Policy.AcceptsAtEnd -->
The old `import [ NAME ];` and `export [ NAME ];` forms are refused: write
`import { filters [ NAME ]; final accept; }` or the corresponding export policy.

The plain `MY-LOOP`, type-qualified `loop-detection:MY-LOOP`, and canonical
`loop:MY-LOOP` forms identify the same configured instance. The effective chain
retains the canonical reference, but its execution belongs to the registered
in-process protocol stage, not to a plugin process named after the instance.
The hook runs once at that stage; it is not called again by the per-peer RPC
chain. This also applies to dynamic group templates.
Active named internal references are supported only on import. Config refuses
one on export rather than treating an unexecuted check as acceptance; an
inactive reference remains an explicit no-execution decision.
The refusal identifies the original bgp, group, or peer layer and prints a
`deactivate ... filter export filters <reference>` command using the spelling
written there, with identifiers quoted for the editor. Run the printed `top`,
`deactivate`, and `commit now` commands in the configuration editor. An inherited
reference must be deactivated where it was written, not at the affected peer.
This keeps the inactive member, other references, and the direction's final.
<!-- source: internal/component/bgp/config/peers.go -- validateExportPolicyReferences -->

Two built-in filters are inserted automatically rather than written:

1. **Import head (`loop-detection`)**: `prependDefaultFilters`
   (`internal/component/bgp/config/peers.go`) puts each `loop-detection` entry
   defined under the top-level `policy` block at the head of every peer's import
   chain. An operator suppresses that injection by naming the entry in the
   chain, and deactivating a named member turns the filter off for that peer:

```
filter {
    import {
        filters [ MY-LOOP ];
        inactive: filters MY-LOOP;
        final accept;
    }
}
```

   A deactivated member stays in the chain and never executes. It is how an
   operator records a decision to run a session without a check, and the config
   layer reads it as a decision rather than as an absence: `filterChainContains`
   counts it.

2. **Export tail (`next-hop:auto`)**: `appendDefaultExportFilters`
   (`internal/component/bgp/config/peers.go`) appends the built-in
   `next-hop:auto` step at the tail of every peer and dynamic-group export chain
   unless an unconditional `next-hop:self`, `next-hop:unchanged`, or
   `next-hop:auto` is already present. Using `Policy.Append` keeps
   `Policy.Configured()` false when the operator wrote no export policy, so RFC
   8212 default-deny on eBGP stays intact. To keep received next hops on eBGP,
   write `next-hop:unchanged` explicitly; `inactive:next-hop:auto` is refused at
   config load. Egress-only modes (`next-hop:self`, `next-hop:unchanged`,
   `next-hop:auto`, and `policy { statement }` setting `self`/`unchanged`/`auto`)
   are refused on import chains at config load.

Every auto-inserted member — built-in `loop-detection` on import, trailing
`next-hop:auto` on export, and plugin-declared `FilterInsertions` — is published
through the shared `filterapi.ImpliedFilter` seam (`Policy.Implied`) carrying
direction, position (`head`/`tail`), reference, and `implied-by` reason for
`| implied` (`spec-bus-2`), while `show bgp peer` displays the effective
`export-policy` filter list including `next-hop:auto`.

There is no mandatory filter an operator cannot configure, and no `overrides`
keyword. RFC 9234 Only-To-Customer marking is applied by the `bgp-role` plugin
from the peer's `role` block, not by a filter named in a chain.
Automatic loop and trailing `next-hop:auto` references do not invent an operator
policy or change an explicit final. Config and runtime carry a single validated
policy value so references and disposition belong to the same generation.
<!-- source: internal/component/bgp/config/peers.go -- prependDefaultFilters, appendDefaultExportFilters, validateBuiltinNextHopRef -->
<!-- source: internal/component/bgp/config/statement_checks.go -- checkImportStatementNextHop -->
<!-- source: internal/component/bgp/filterapi/policy.go -- Policy, ImpliedFilter, Policy.Append, Policy.Implied, NewPolicy, InternalPolicy -->

### The upstream check a role inserts

A peer that declares an RFC 9234 role gets the RFC 7454 Section 9 upstream
check as a chain member the `bgp-role` plugin inserts,
`bgp-role:upstream-asn`, with no line in the operator's chain:

| Local role | Remote is | Import chain | Export chain |
|------------|-----------|--------------|--------------|
| `peer` | a settlement-free peer | inserted | inserted |
| `provider` | our customer | inserted | not inserted |
| `customer` | our transit provider | not inserted | not inserted |
| `rs` | a client of the route server we run | inserted | not inserted |
| `rs-client` | the route server we are a client of | not inserted | inserted |
| absent | undeclared | not inserted | not inserted |

RFC 9234 names the LOCAL speaker's position, so `customer` means the remote is
our upstream. The ASNs it rejects are derived from config: the remote ASN of
every `role import customer` peer, plus any `role transit-asns` set
(`docs/guide/bgp-role.md`, "The Upstream Check a Role Inserts"). Naming the
member as `inactive:bgp-role:upstream-asn` in a chain runs that session
without it. A peer or a dynamic group that declares no role is accepted. The
role plugin names them in one warning when it installs or verifies a config,
and `ze doctor` enumerates them under `doctor-bgp-peer-no-role`.
<!-- source: internal/component/bgp/plugins/role/upstream.go -- upstreamImportRoles, upstreamExportRoles, deriveUpstreamSet -->
<!-- source: internal/component/bgp/plugins/role/roleless.go -- rolelessPeers, warnPeersWithoutRole -->

Validation checks local policy filter names against the filter types of the
top-level `policy` root (the lists marked `ze:filter`, `policy.BuildRegistry`),
canonicalizes short filter-type references through the plugin registry, and leaves explicit `<plugin>:<filter>`
references for runtime dispatch. Runtime calls use the `filter-update` callback
on the selected plugin.

An entry that names a compiled-in plugin alone is that plugin's filter declared
under the exact name `default`: `filters [ acme ]` dispatches to `acme:default`.
A policy instance of that name wins, and a plugin declaring no such filter is
refused. One function, `defaultFilterRef`, makes this decision for config load,
the commit check, completion, a dynamic group's resolved chain and the
`doctor-config-reference` check. It reads the plugin's registration, so it needs
no running process and names no plugin. The rewrite is made on the resolved
chain only, so the configuration prints the name the operator wrote.
<!-- source: internal/component/bgp/config/external_filters.go -- defaultFilterRef, judgeKnownChainRef -->
<!-- source: internal/component/bgp/config/redistribution.go -- canonicalizeFilterRefs -->

<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- filter containers -->
<!-- source: internal/component/policy/yang/ze-policy-conf.yang -- policy container -->
<!-- source: internal/component/bgp/config/peers.go -- policyRegistryOf, validateChainNames -->
<!-- source: internal/component/bgp/config/redistribution.go -- redistribution config parsing -->
<!-- source: internal/component/policy/registry.go -- BuildRegistry, ValidateName -->
<!-- source: internal/component/plugin/registry/registry.go -- FilterTypes registry -->

---

## Update Block (Ze-Native Routes)

The `update { attribute {} nlri {} }` block is the ze-native way to announce routes in configuration files. All ze-native route config uses this format.

### Attribute Block

Path attributes shared by all NLRI in the update block.

```
update {
    attribute {
        origin igp;
        next-hop 10.0.0.1;
        local-preference 100;
        med 200;
        as-path [ 65001 65002 ];
        community [ 65001:100 65001:200 ];
        extended-community [ target:65001:100 ];
        large-community [ 65001:100:200 ];
        aggregator 65001:10.0.0.1;
        atomic-aggregate enable;
        originator-id 10.0.0.1;
        cluster-list [ 3.3.3.3 192.168.201.1 ];
        path-information 1.2.3.4;
        label 16000;
        labels [ 100 200 300 ];
        split /25;
        attribute [ 0x04 0x80 0x00000064 ];   # generic hex attributes
    }
    nlri {
        ...
    }
}
```
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- container attribute, leaf origin, leaf next-hop, leaf-list community -->

### NLRI Grammar

```
<nlri-line> := <family> [<qualifiers>] (add | del) [<qualifiers>] <payload> ;
             | <family> [rd <rd>] eor ;
<qualifiers> := rd <rd> | label <label> | rd <rd> label <label>
<payload>    := <prefix> ... | [ <prefix> ... ] | <family-fields>
```

Each row has a family key and a mandatory `operation`. Only `add` originates
static routes. A `del` row must identify the routes being withdrawn. An
`eor` marker carries no routes. A VPN marker can name its RD before `eor`.

A prefix row stores an ordered `ipv4-prefix` or `ipv6-prefix` leaf-list matching
the family. A bare host means /32 or /128. An MPLS VPN prefix can carry an
`rd`, and both MPLS VPN and labeled unicast prefixes can carry a `label`.
Each qualifier can occur once. Repeating the family creates a separate row.
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- list nlri, leaf operation, choice payload -->
<!-- source: internal/component/bgp/nlriconfig/row.go -- Parse, Read, Format -->

### Payload dispatch

| Family Category | Bracket List? | Example |
|----------------|---------------|---------|
| Prefix (unicast, multicast, mpls-label, mpls-vpn) | Yes | `ipv4/unicast add [ 10.0.0.0/24 10.0.1.0/24 ];` |
| FlowSpec (flow, flow-vpn) | No -- one per line | `ipv4/flow add source-ipv4 10.0.0.2/32;` |
| VPLS | No -- one per line | `l2vpn/vpls rd X add ve-id 5 ve-block-offset 1 ...;` |
| EVPN | No -- one per line | `l2vpn/evpn add <route-type-specific>;` |

FlowSpec, VPLS, EVPN, MVPN, MUP and SR Policy plugins each augment the
`payload` choice with their own container at global, group and peer scopes.
The plugin registers how to read and print those fields. The route loader
supplies the encoder with the arguments built from that container.
<!-- source: internal/component/bgp/nlriconfig/fields.go -- Fields, Payload, Set -->
<!-- source: internal/component/bgp/plugins/nlri/evpn/yang/ze-evpn-conf.yang -- grouping route -->
<!-- source: internal/component/bgp/plugins/nlri/flowspec/yang/ze-flowspec-conf.yang -- grouping route -->
<!-- source: internal/component/bgp/plugins/nlri/mup/yang/ze-mup-conf.yang -- grouping route -->
<!-- source: internal/component/bgp/plugins/nlri/mvpn/yang/ze-mvpn-conf.yang -- grouping route -->
<!-- source: internal/component/bgp/plugins/nlri/srpolicy/yang/ze-sr-policy-conf.yang -- grouping route -->
<!-- source: internal/component/bgp/plugins/nlri/vpls/yang/ze-vpls-conf.yang -- grouping route -->

### NLRI Examples

```
update {
    attribute {
        origin igp;
        next-hop 10.0.0.1;
        local-preference 100;
    }
    nlri {
        # Simple unicast
        ipv4/unicast add 10.0.0.0/24;
        ipv4/unicast add [ 10.0.1.0/24 10.0.2.0/24 10.0.3.0/24 ];

        # Withdrawal
        ipv4/unicast del 10.0.99.0/24;

        # End-of-RIB
        ipv4/unicast eor;
    }
}

# VPN with rd and label qualifiers before add
update {
    attribute { origin igp; next-hop 192.168.0.1; }
    nlri {
        ipv4/mpls-vpn rd 100:100 label 20012 add 10.0.0.0/24;
        ipv4/mpls-vpn rd 100:100 label 20012 add [ 10.0.1.0/24 10.0.2.0/24 ];
    }
}

# VPLS
update {
    attribute { origin igp; next-hop 192.168.201.1; }
    nlri {
        l2vpn/vpls rd 192.168.201.1:123 add ve-id 5 ve-block-offset 1
               ve-block-size 8 label-base 10702;
    }
}
```

### FlowSpec

FlowSpec routes (RFC 8955) use the same `update { nlri { } }` syntax. The legacy `flow { route { match {} then {} } }` block is not supported. An ExaBGP config carrying it is converted by `ze exabgp migrate`.

FlowSpec actions are expressed as extended-community attributes. Match criteria are inline after the family and `add` keyword.

```
# Simple discard rule
update {
    attribute {
        extended-community [ rate-limit:0 ];
    }
    nlri {
        ipv4/flow add source-ipv4 10.0.0.1/32;
    }
}

# Complex match with redirect
update {
    attribute {
        extended-community [ redirect:65500:12345 ];
    }
    nlri {
        ipv4/flow add destination-ipv4 192.168.0.1/32 source-ipv4 10.0.0.2/32
               protocol [ =tcp =udp ] destination-port [ >8080&<8088 =3128 ]
               source-port >1024;
    }
}

# FlowSpec VPN (with rd qualifier before add)
update {
    attribute {
        extended-community [ rate-limit:0 ];
    }
    nlri {
        ipv4/flow-vpn rd 65535:65536 add source-ipv4 10.0.0.1/32;
    }
}
```

#### Match Criteria

| Criterion | Description |
|-----------|-------------|
| `source-ipv4` / `source-ipv6` | Source prefix |
| `destination-ipv4` / `destination-ipv6` | Destination prefix |
| `protocol` | IP protocol, a number (0 to 255) or a protocol name, under any match operator: `=tcp`, `!=udp`, `>5`, `[ >=6&<=17 ]`, `>=tcp&<=udp`. Config and update text read it with one grammar (`parseNumericTermsText`), and a malformed value is refused with the value and the fix |
| `port` | Source or destination port, 0 to 65535 |
| `destination-port` | Destination port, 0 to 65535 |
| `source-port` | Source port, 0 to 65535 |
| `next-header` | IPv6 next header, the same component and grammar as `protocol` |
| `tcp-flags` | TCP flags (`syn`, `rst`, `fin`, `ack`, `urg`, `push`) |
| `icmp-type` | ICMP type, 0 to 255 or a type name (`echo-request`, `unreachable`, ...) |
| `icmp-code` | ICMP code, 0 to 255 or a code name (`host-unreachable`, ...) |
| `fragment` | Fragment flags (`dont-fragment`, `is-fragment`, `first-fragment`, `last-fragment` and their short aliases), each optionally led by `!` (not), `=` (match) or `&` (AND with the term before). Config and update text read it with one bitmask grammar (`parseBitmaskValue`) |
| `dscp` | DSCP value, 0 to 63 |
| `packet-length` | Packet length, 0 to 65535 for both families (RFC 8955 Section 4.2.2.10, which RFC 8956 Section 3 applies to IPv6) |
| `traffic-class` | The ExaBGP spelling of `dscp`. RFC 8956 Section 8 registers component type 11 under one name for both families, so the two words build one component |
| `flow-label` | IPv6 flow label, 0 to 1048575 (the 20-bit field of RFC 8956 Section 3.7) |

#### Match Operators

| Operator | Meaning |
|----------|---------|
| `=` | Equal |
| `>` | Greater than |
| `>=` | Greater or equal |
| `<` | Less than |
| `<=` | Less or equal |
| `!=` | Not equal |
| `&` | AND with previous |

Every numeric criterion (`protocol`, `next-header`, the three ports,
`packet-length`, `icmp-type`, `icmp-code`, `dscp`, `traffic-class`,
`flow-label`) takes these operators, in config and in update text, through one
parser (`parseNumericTermsText`) with one width table (`componentMaxValue`) and
one name table (`componentValueNames`). A value wider than its field, such as
`destination-port 65536`, a term with no value after `&`, a leading `&` with no
term before it, and a value that is neither a number nor a known name are each
refused at load with the criterion, the value and the fix. A bare value means
`=`. Successive terms are ORed; `&` inside a token ANDs the next term with the
one before it, so `[ >8080&<8088 =3128 ]` is (>8080 AND <8088) OR =3128.
The bitmask criteria, `tcp-flags` and `fragment`, take one grammar in config
and in update text through one parser (`parseBitmaskTermsText`), ExaBGP 6.0's.
`&` ANDs the next term with the one before it and successive terms are ORed,
as for numeric criteria: `syn&ack` is SYN set AND ACK set, `[ syn ack ]` is SYN
set OR ACK set. `+` names several bits of one operand: `syn+ack` is SYN or ACK
set, and `=syn+ack` both set. A term may lead with `=` (all the operand's bits
set, RFC 8955 Section 4.2.1.2 match bit), `!` (none set) or `!=` (not all set),
and its operand is a flag name or a number from 0 to 255. A leading `&` with no
term before it, an `&` or `+` with nothing after it, and an unknown flag are
refused at load with the criterion and the fix.

#### FlowSpec Actions (Extended Communities)

| Extended Community | Action |
|--------------------|--------|
| `rate-limit:0` | Discard (rate-limit to zero) |
| `rate-limit:<bps>` | Rate limit in bytes per second |
| `rate-limit:<bps>:bytes` | Explicit bytes-per-second form, canonicalized to `rate-limit:<bps>` |
| `rate-limit:<pps>:packets` | Rate limit in packets per second |
| `redirect:<asn>:<value>` | Redirect to the VRF that imports this route-target. A 2-octet AS takes type 0x80 with a 4-octet value; a 4-octet AS takes type 0x82 with a 2-octet value |
| `redirect:<ipv4>:<value>` | The same redirect with an IPv4-address route-target: type 0x81 with a 2-octet value |
| `redirect-to-nexthop <ipv4>` | Redirect to one IPv4 address: the draft-ietf-idr-flowspec-redirect-ip community, type 0x01 sub-type 0x0c, copy bit clear |
| `redirect-to-nexthop <ipv6>` | Redirect to one IPv6 address. This community is 20 octets, so it travels in IPV6_EXTENDED_COMMUNITIES (attribute 25, RFC 5701) instead of attribute 16 |
| `copy-to-nexthop <ipv4>`, `copy-to-nexthop <ipv6>` | Copy the matched traffic to one address: the same community as `redirect-to-nexthop <address>` with the copy ("C") bit of its local administrator set (draft-ietf-idr-flowspec-redirect-ip Section 2) |
| `redirect-to-nexthop-draft` | Redirect to the route's next hop: community 0x0800 (draft-simpson-idr-flowspec-redirect), which carries the target in the MP_REACH_NLRI next hop |
| `copy-to-nexthop` | Copy to the route's next hop: community 0x0800 with its copy bit. Only an address after the word selects the IETF form above |
| `action sample`, `action terminal`, `action sample-terminal`, `action none` | Sampling and terminal action bits. A word outside this set is refused |
| `mark <dscp>` | Set DSCP value, 0 to 63. RFC 8955 Section 7.5 gives the DSCP six bits, so a larger value is refused instead of truncated |

The three redirect encodings are the three RFC 8955 Section 7.4 names: the administrator you write selects the type, and the type fixes how large the value can be. A value too large for its form is refused, because a truncated route-target names a different VRF.

A rate must be a finite number. A negative rate is refused because RFC 8955 Section 7.1 forbids encoding one, and `NaN` and `Inf` are refused because the RFC gives a rate or the zero that means discard, and a decoder reads `NaN` back as that zero.

Legacy ExaBGP 5.0 packet-rate syntax `rate-limit-packets:<pps>` is still accepted during parsing. ExaBGP's explicit byte form `rate-limit:<bps>:bytes` is also accepted and normalized to bare `rate-limit:<bps>`.

### Watchdog

Routes can be tagged with a watchdog group and held until explicitly announced:

```
update {
    attribute { origin igp; next-hop 10.0.0.1; }
    watchdog { name mypool; withdraw true; }
    nlri {
        ipv4/unicast add 10.0.0.0/24;
    }
}
```

Standalone watchdog commands (via API):
```
request bgp watchdog announce <name> [med <N>] [peer <peer>] [if-exists]   # send all routes in pool to peers
request bgp watchdog withdraw <name> [peer <peer>] [if-exists]             # withdraw all routes in pool from peers
```
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- container watchdog, leaf name, leaf withdraw -->

A peer takes the watchdog routes of the `bgp` level, of its group and of its own
`update` blocks. Two copies of one route in one pool, or a route of an address
family Ze does not know, cannot be tracked. `ze config validate`, a commit, and a
reload that changes `bgp` refuse such a configuration. When `ze start` finds one
in the stored configuration, it leaves down only the peers the route reaches and
runs every other peer. A route written at the `bgp` level reaches every
configured peer. The log names each peer that is down and the `update` block to
correct, under `doctor-bgp-watchdog-route-dropped`. The commit that removes the
route starts the peer. Use a plain `commit` for that correction: Ze refuses to go
back to the faulty configuration, so the automatic revert of `commit confirmed`
does not happen.

A plugin declares such peers with `configjson.RegisterPeerHolds`. BGP asks every
registered plugin while it resolves the peers and leaves out the ones they name,
so the BGP configuration code names no plugin. The plugin's own verify refuses
the commit.
<!-- source: internal/component/bgp/configjson/peer_hold.go -- RegisterPeerHolds, PeerHolds -->
<!-- source: internal/component/bgp/config/peer_holds.go -- peersHeldInTree -->
<!-- source: internal/component/bgp/plugins/watchdog/config.go -- readWatchdogConfig, watchdogPeerHolds, reportHeldPeer -->
<!-- source: internal/component/bgp/plugins/watchdog/register.go -- init, which registers the holds -->
<!-- source: internal/component/bgp/plugins/watchdog/config_tx.go -- watchdogConfigTx.configure, watchdogConfigTx.verify -->
<!-- source: internal/component/bgp/plugins/watchdog/doctor.go -- watchdogRouteConfigFindings, peerHeldText -->
<!-- source: internal/component/bgp/plugins/watchdog/register_doctor_codes.go -- codeDoctorBGPWatchdogRouteDropped -->
<!-- source: internal/component/bgp/config/resolve.go -- ResolveBGPTree, CheckRequiredFields -->
<!-- test: internal/component/bgp/config/peer_holds_test.go TestPluginHeldPeerStaysDownAtStart -->
<!-- test: internal/component/bgp/config/peer_holds_test.go TestPluginHeldPeerStartsWhenCorrected -->

---

## Value Types

### IP Address

```
192.168.1.1
2001:db8::1
```

### Prefix

```
10.0.0.0/8
2001:db8::/32
```

### ASN

```
65001           # 2-byte
4200000001      # 4-byte
auto            # Use local-as
```

### Community

```
65001:100       # Standard (AS:value)
0x12345678      # Numeric
no-export
no-advertise
no-export-subconfed
nopeer
```

### Extended Community

```
target:65001:100
origin:65001:100
redirect:65001:100
l2info:19:0:1500:111
0x0002fde800000001      # Raw hex (8 bytes)
```

### Large Community

```
65001:100:200   # ASN:value:value
```

### Route Distinguisher

```
65001:100       # Type 0 (ASN2:value)
192.168.1.1:100 # Type 1 (IP:value)
4200000001:100  # Type 2 (ASN4:value)
```

### Boolean

```
enable          # or true
disable         # or false
```

A boolean leaf takes these four words and nothing else. The parser normalizes
`enable` to `true` and `disable` to `false` before the tree stores the value.
`require` and `refuse` are capability modes, an enumeration of their own
(`capability-mode` above), and a boolean leaf given either is refused with
`invalid bool`.
<!-- source: internal/component/config/schema.go -- ValidateValue, normalizeEnableBool -->

### Origin

```
igp
egp
incomplete
```

---

## Inheritance

### Peer Group Inheritance

```
bgp {
    router-id 1.2.3.4                   # BGP-level global
    session { asn { local 65000; } }     # BGP-level global

    group rr-clients {
        timer { receive-hold-time 90; }  # Group default
        session {
            family { ipv4/unicast { prefix { maximum 1000000; } } }
        }

        peer client-a {
            connection {
                remote { ip 192.168.1.2; }
                local { ip 192.168.1.1; }
            }
            session { asn { remote 65002; } }
        }
    }
}
```

### Key Concepts

| Concept | Description |
|---------|-------------|
| BGP globals | `session { asn { local; } }` and `router-id` at bgp level, inherited by all peers |
| Group defaults | Any `peer-fields` set on the group, inherited by all peers in that group |
| Peer overrides | Any `peer-fields` set on the peer, takes highest precedence |
| Deep merge | Containers (e.g., `session`, `timer`) merge keys from both group and peer |
| Leaf override | Scalar values (e.g., `receive-hold-time` inside `timer`) at peer level replace group values |
<!-- source: internal/component/bgp/config/resolve.go -- ResolveBGPTree, deepMergeMaps -->

### Standalone Peers

Peers directly under `bgp` (not inside a group) inherit only BGP-level globals:

```
bgp {
    router-id 192.0.2.1
    session { asn { local 65000; } }

    peer my-peer {
        connection {
            remote { ip 10.0.0.5; }
            local { ip 10.0.0.1; }
        }
        session { asn { remote 65001; } }
        timer { receive-hold-time 180; }
    }
}
```

---

## YANG Defaults Do Not Reach a Config On Their Own

A `default` statement on a YANG leaf is SCHEMA METADATA. It is not a value in
the parsed config tree, and a component that reads its config section directly
sees the leaf as absent.

`config.ApplyDefaults` (`internal/component/config/schema_defaults.go`) is what
puts a declared default into a tree, and it must be called with the schema node
for the subtree being filled. Two things follow, and both have produced defects:

- A component that never calls it reads every unwritten leaf as missing. If it
  then treats missing as zero, or as "no configuration", the declared default is
  documentation that no code obeys.
- Where a component DOES call it, the pattern is three steps: `config.YANGSchema()`,
  `schema.Lookup("<container path>")`, then `config.ApplyDefaults(subtree, node)`.
  `applyPeerSchemaDefaults` (`internal/component/bgp/config/peers.go`) fills peer
  entries this way, and `parseAdminDistanceConfig`
  (`internal/component/sysrib/sysrib.go`) fills the protocol distance table.

**A failure to load the schema is not a reason to carry on with an empty tree.**
`applyPeerSchemaDefaults` returns silently on both error paths; the distance
parser returns the error instead, because that value decides which route the
kernel installs and a silent empty answer is indistinguishable from a
deliberate one. Which behavior is right depends on what the missing defaults
would cause, and the choice is made deliberately rather than by copying.

## An Absent Config Root Delivers No Section At All

A component that declares a config root is called with that root's section, and
it is NOT called when the operator wrote no block for it.
`BuildPluginConfigSections` (`internal/component/config/plugin_verify.go`) asks
`ExtractConfigSubtree` for each declared root, and skips the root when the answer
is nil, so the configure callback never runs.

<!-- source: internal/component/config/plugin_verify.go -- BuildPluginConfigSections, ExtractConfigSubtree -->

The consequence is the trap: state a component initializes only inside its
configure callback stays at its Go zero value on every config that omits the
block. Where one config in the tree carries the block and the rest do not, every
test passes and the feature is inert almost everywhere. `runSysRIBPlugin`
(`internal/component/sysrib/register.go`) shipped that way on 2026-09-04: the
administrative distance table was resolved in `OnConfigure` alone, so a config
with no `rib` block left every protocol on its producer's constant permanently.

<!-- source: internal/component/sysrib/register.go -- runSysRIBPlugin, publishDistances -->

**Seed the declared state at start, then let a section override it.** The seed
is the same parse over an empty tree, so the schema stays the one declaration:
`parseAdminDistanceConfig("{}")` fills every leaf from its YANG default. The
rollback path needs the same seed, because a callback that never fired leaves no
previous value to restore and an empty map would strip what the seed installed.

The system RIB now seeds two tables this way, through one parse.
`parseRouteViewConfiguration` reads the `rib` section, or `{}` when the
delivery carries none, and fills the FIB permission set
(`parseFIBImportConfig`) beside the distance table, so a `rib { fib-withhold }`
list overrides the seed. The parse of no section is the initial declaration
of the `sdk.ConfigTx` that `runRouteViewPlugin` registers, and both tables take
one route through it: the boot install opens the routing-view client with them,
and every later configure, apply and rollback hands the complete declaration to
`applyConfiguration`, which queues it to the consumer worker. The worker's
`configure` installs the permission set with `applyFIBImport` and flushes the
sweep it owes as one ordered publication, the route every other forwarding
change takes.

<!-- source: internal/component/sysrib/register.go -- runSysRIBPlugin, runRouteViewPlugin -->
<!-- source: internal/component/sysrib/route_view_config.go -- parseRouteViewConfiguration -->
<!-- source: internal/component/sysrib/fibimport.go -- parseFIBImportConfig, applyFIBImport -->
<!-- source: internal/component/sysrib/route_view_worker_operations.go -- applyConfiguration, configure, flush -->

### Conntrack helper modules

Configured helpers under `system conntrack module` are validated against the YANG
enumeration (`CheckConntrackModule`). Kernel module availability for each helper
(`nf_conntrack_<helper>`) is declared via the `conntrack-helper-*` kernel
capability enrolments (`conntrackHelperKernelCapabilities`) rather than an ad-hoc
`modprobe` call in `applyConntrackConfig`: on Ze's `-ze` kernel every helper is
built in, and on vendor kernels `internal/component/kernelcap/loader` loads any
missing helper modules before the capability start gate runs. `LoadedConntrackModules`
continues to inspect `/proc/modules` for `show system conntrack`.

<!-- source: internal/component/config/system/kernelcap_linux.go -- conntrackHelperKernelCapabilities, conntrackHelperCapability -->
<!-- source: internal/component/config/system/conntrack_linux.go -- LoadedConntrackModules -->

## Custom YANG Extensions

Ze defines custom extensions in `ze-extensions.yang` that control config parsing, validation, and UI behavior:

| Extension | Argument | Applied to | Purpose |
|-----------|----------|------------|---------|
| `ze:syntax` | mode | any node | Parser syntax mode (flex, freeform, inline-list, etc.) |
| `ze:key-type` | type | inline-list | Key type for inline lists |
| `ze:sensitive` | -- | leaf | Marks leaf as containing sensitive data |
| `ze:validate` | name | leaf, leaf-list | References a custom validator function |
| `ze:cumulative` | -- | leaf-list | Accumulate values across config inheritance levels |
| `ze:decorate` | name | leaf | Attaches display-time decorator for web UI |
| `ze:required` | path | list | Descendant field must have value after config inheritance resolution. Path argument is mandatory; bare `ze:required;` is rejected at schema load (use `mandatory true` for leaf-level required). Enforced generically for any list at validate, editor, and startup. |
| `ze:suggest` | path | list | Field shown in creation form with inherited defaults |
| `ze:listener` | -- | list | Marks a named `list server { key "name"; }` as a network listener. `CollectListeners` walks every enabled service with this extension at parse time, completes an entry that omits `ip` or `port` from the defaults its list declares, appends endpoints from functions registered with `config.RegisterListenerContributor` (in sorted name order), and feeds `ValidateListenerConflicts`, which rejects overlapping `ip:port` bindings or inclusive `EndPort` ranges with a message naming both services. `::` on a service that did not call `config.RegisterListenerV6Only` is dual-stack and overlaps every IPv4 address of its port and protocol; L2TP and web register, because their IPv6 sockets are IPv6-only. Endpoints of different network instances never overlap, and the message names an instance that is not `default`. The leaf `network-instance` of the shared grouping `zt:listener` names the instance, and `default` is its default value. A service that did not call `config.RegisterListenerInstances` refuses every other value, and only SSH calls it ([the listener of an instance](#network-network-instances)). Covers web, ssh, mcp, looking-glass, prometheus, plugin hub, and api-server rest/grpc. |
<!-- source: internal/component/config/listener.go -- RegisterListenerContributor, conflicts -->
<!-- source: internal/component/config/listener_instance.go -- InstanceName, Device, RegisterListenerInstances -->
| `ze:command` | handler | container | Marks a config-false container as executable CLI command |
| `ze:display-key` | -- | leaf | Display label for keyless list entries in web UI |
| `ze:hidden` | value | leaf | Hidden from config display and web editor |
| `ze:allow-unknown-fields` | -- | container | Container accepts arbitrary key-value pairs |
| `ze:ordered` | -- | list, flex container | Sequence list or flex container that preserves duplicate keys in operator-written order |
| `ze:row-codec` | codec | list | Registered compact-row parser and formatter mapping words after the list key to named YANG children (for example `bgp-nlri`) |
| `ze:route-attributes` | -- | inline-list | Node accepts standard BGP route attributes |
| `ze:config-template` | -- | string leaf | Leaf holds the text of a configuration template, with [placeholders](tokenizer.md#template-placeholders). Every validation of a configuration checks the template. No shipped module uses it yet |
| `ze:no-override` | -- | list | No configuration override can name the list or an entry of it: an environment variable is ignored with a warning, and an option is refused. No shipped module uses it yet |
| `ze:os` | goos | any node | Restricts node to a specific OS (any GOOS value); excluded from schema on other platforms, where the parser refuses its name as a node of that OS, not as an unknown field |

<!-- source: internal/component/config/yang/coreyang/ze-extensions.yang -- all ze: extensions -->

---

## Design decisions

| Decision | It forbids | Source | Date |
|----------|------------|--------|------|
| The short form at the edge of the tree is a screen display only. On a screen an operator reads (the editor's `show`, `show config`, the web config view), the hierarchical printer drops the braces where a block holds one statement with nothing beneath it: a list entry with a key and nothing inside it prints as `hop 192.0.2.1`, and a non-presence container whose only statement is such an entry prints on its line, `next hop 192.0.2.1`. `show \| compare`, the editor's change view and every saved or file form (a commit, a backup, an archive, `ze config migrate`, `ze config fmt` with or without `-w`) print the full YANG block form. The parser accepts both forms. In Thomas's words (voice-transcribed): "we should always remove the {} if there is only one choice .. so next { hop -> next hop", then "at the edge". He then ruled where it applies (voice-transcribed): "Show compare never collapse, Save document in the yang format don't collapse neither, The collapse is to help the operator when you read the screen", and, asked whether `ze config fmt` collapses, "1" (never). | The short form in `show \| compare`, in the editor's change view, or in any saved or formatted file. A parser that refuses either form. On a screen: an empty `{ }` block printed for a key-only list entry, or braces printed around a container's lone key-only entry. A fold of more than one level, or of a block that holds two statements or anything beneath its statement. A printed form that parses back to another tree | docs/architecture/config/syntax.md, c52041836e | 2026-12-04 |
| A list the printer groups into one multi-entry block prints its entry on the list's own line, on a screen an operator reads, values included, when it holds exactly one and the line reads back to the same tree. The container around it folds onto that line under the edge rule: the screen shows a static route through one interface as `next interface ppp0` or `next interface ppp0 2`, and two interfaces keep `next { interface { ppp0 2; eth0 } }`. The rule covers every grouped list in the configuration, not only static routes, and amends the edge rule above for them. Like the edge rule, it is a screen display only: `show \| compare`, the editor's change view and every saved or file form print the group in its block, `next { interface { ppp0 2 } }`. A deactivated entry or value in a grouped list keeps its own block in every form. In Thomas's words (voice-transcribed): "if the configuration only defines one, we should collapse if there is no ambiguity", then, asked about a weighted interface, "why not: next interface ppp0 2 ?". He then ruled where it applies (voice-transcribed): "Show compare never collapse, Save document in the yang format don't collapse neither, The collapse is to help the operator when you read the screen", and, asked whether `ze config fmt` collapses, "1" (never). | The one-line form in `show \| compare`, in the editor's change view, or in any saved or formatted file. A group row that drops an `inactive:` marker, in any form. On a screen: a one-entry group printed as a block of one row. The one-line form for a grouped list holding two entries. A one-line form that would read back to another tree: an entry of a list keyed by several leaves, a deactivated entry or value, a value set after an unset earlier one, a comment inside the entry, and a comment on the entry inside a container that would fold | docs/architecture/config/syntax.md, c52041836e | 2026-12-04 |
| A validation hint whose line is the line that opens a context (`peer edge {`, for a missing mandatory field or a duplicate remote address) is not shown in the view under that context's path, such as a `show` after `edit bgp peer edge`. The view starts after that line; the status line already names `show \| errors`, and `top show` draws the hint on its line. Thomas was asked what the view under a context's path does with a hint on that context's own header line, and option A was that the view does not show it. His answer, voice-transcribed: "ok A" | Drawing the hint of a context's own header line on a row of that context's view: on its first statement, or on a header row added to the view for it | plan/post-release/features/spec-finish-web-cli-ux.md | 2026-12-05 |
| A deactivated list entry never shares its key with another entry of the same list. Every entry is addressed by the key the operator wrote, so a refusal, a fix line and a typed path all name it the same way. The parser refuses a file that writes `inactive: peer edge { }` beside `peer edge { }`, and the editor and every other door refuse the command that would create such a pair, naming both entries and the fix (rename one, or delete the deactivated one). The lists that hold several entries under one key by design keep doing so: a list the schema declares a sequence (`ze:ordered`), a keyless list with a display key, a list whose only child is its `content` leaf, and an inline list whose entries differ in `path-information`. Repeated members of a leaf-list are values, not entries, and keep their own rule. Thomas, shown that two entries under one key need generated addresses (`edge#1`) that no operator wrote, ruled (voice-transcribed): "we should simply forbid to have an inactive peer (or other key) with the same name as an active key", and, on two deactivated entries under one key: "how can you have two inactive peer with the same name if you could not have the active name to make inactive" | A deactivated entry and another entry, active or deactivated, under one key in any other list. A generated storage key (`edge#1`) for such a pair, and any translation of a refusal from one key to another | plan/release/fixes/spec-editor-refusal-names-the-active-entry.md | 2026-12-05 |
| `ze config edit -f` refuses a config name the folder's store holds as a stored config, before the editor opens, and its fix names `ze config edit <name>`, which edits the stored config through the daemon. A loose file, a folder with no store, and a loose file whose history the store keeps stay editable with `-f`. Asked what `-f` does with such a name, whose saves wrote the loose file into the stored config's rollback history, Thomas answered (voice-transcribed): "make -f refuse". | `-f` opening the editor on a name the store holds as a stored config. A loose file's content written into the rollback history of the stored config of the same name | plan/records/ruling-session-adoption-and-file-mode-stored-name.md | 2026-12-08 |
| `connection md5` of a BGP peer, a group and a dynamic group holds `password` alone. The password of a configured peer is always bound to the peer's own address, `remote ip`, so a neighbor that connects from another address is configured with that address as `remote ip`. The leaf `connection md5 ip`, which bound the password to another address, is removed before the first release. The reason is RFC 2385 Section 2.0: the digest covers the addresses of the connection, so a password bound to another address than the neighbor's signs nothing. Asked whether the leaf should stay, with its removal recommended, Thomas answered yes | A setting that binds a TCP-MD5 password to an address the neighbor does not connect from. Code that converts `connection md5 ip`, or answers it in any other way than an unknown key | plan/records/ruling-bgp-md5-password-bound-to-the-peer-address.md | 2026-12-18 |
| A BGP configuration where the address of a single peer is inside the `range` of a dynamic group is refused: an address belongs to the peer or to the group, never to both. Before, the peer kept its own settings inside the range. Thomas ruled (voice-transcribed): "We should never allow a single peer within a peer group", and, shown that reading of his words, its example and its cost (the range is split around the address): "And correct, we should prevent that situation. So we need to have stronger validation to prevent the situation". The reason is that a peer Ze does not run was otherwise admitted by the group, without its own password and filters. The agent's reading: a peer and a group in different network instances do not overlap, and a peer written inside a group without a `range` stays allowed | A single peer whose address is inside a dynamic group's range in the same network instance, from a file, an editor, an API or a command that creates a peer. A warning in place of the refusal | docs/architecture/config/syntax.md | 2026-12-23 |
| A duplicate watchdog route, or a watchdog route of an address family Ze does not know, in the configuration `ze start` reads leaves down only the peers that route reaches, and each one is reported. Ze runs every other peer. A commit that holds such a route is still refused. One exception, for the text of a pushed file: such a route refuses that text whole, as it refuses a commit, and Ze runs the stored configuration (the second row of 2026-12-31 in `docs/architecture/appliance/device-config.md`, `## Design decisions`). | Stopping the start of Ze, or of a peer the route does not reach, for such a route. Starting an affected peer without the route and without a report. | plan/records/ruling-bgp-peer-failures-and-retry.md | 2026-12-25 |

---

## Related

- [ExaBGP Legacy Syntax](exabgp-syntax.md) -- `static`, `announce`, `flow` blocks accepted for migration
- [API Update Syntax](../api/update-syntax.md) -- API command syntax for route injection (not yet implemented)

---

**Last Updated:** 2026-04-02
