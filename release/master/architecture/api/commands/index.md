# API Commands

**Source:** ExaBGP `reactor/api/command/`, `reactor/api/dispatch/`
**Purpose:** Document all API commands for compatibility

---

## Design decisions

| Decision | It forbids | Source | Date |
|----------|------------|--------|------|
| The pipe wins: a command path names the subject and stops; scope, presentation and format are pipe operations after it, selector words included | Rewriting the command line to carry a pipe as an argument; refusing a pipe a command declares; a subcommand for scope or presentation | plan/records/audit-command-pipe-vs-subcommand.md, plan/records/audit-presentation-pipes.md | 2026-08-21 |
| A pipe operation works on the answer of the command before it. It may narrow that answer, extend it, transform it, or deliver it somewhere, such as to a file, and it never changes what the command does. Every pipe operation has a generic implementation that works on any answer. A command may replace the generic implementation of any operation that works on its data with its own, provided its answer has the same data format as the generic's. The output format, paging, `save` and `log` only shape or deliver the answer, so a command never replaces them. One stage does more on a command its owner opens to protocol providers (`show rib`): there `\| limit protocol <p>`, typed or written as the one word `show rib <p>`, hands the whole query to the provider the plugin that owns protocol `<p>` registered, and that provider's own `\| limit` keys and views join the command's on that line and no other, so every stage of the line travels to the provider, which answers with the command's data format. Each provider is registered by its own plugin, keyed by the command and the protocol, and the command names no protocol. Thomas approved this design on 2026-12-13 (`show rib <p>` as the shorthand of `show rib \| limit protocol <p>`, one provider registered by each protocol's plugin); this amendment is the main session's wording of that approval, not his words | Describing a pipe as only a filter; a pipe operation that changes what the command does, the provider hand-off of `\| limit protocol <p>` on a command opened to providers excepted; refusing a pipe operation because it adds to the answer or sends it elsewhere; limiting the operations a command may replace to a fixed list of names; a replacement whose answer has another data format than the generic's; a command replacing the output format, paging, `save` or `log`; a provider's keys or views reaching a line that does not select its protocol; a provider answering with another data format than the command's; a command that names the protocols it serves instead of reading the registered providers | 69944ce197, a3e50d5b37, 938a56772d, 2e8d9c853b | 2026-11-30 |
| When BGP graceful restart is enabled, reserve storage for its restart marker before it is needed. If Ze cannot persist the marker, restart, reboot and full-store restore report the error and keep the running daemon and peers. A rejected restore discards its unaccepted snapshot. | A successful acknowledgement or a teardown after marker publication failed | plan/records/ruling-bgp-graceful-restart-marker.md | 2026-12-01 |
| In `\| text` and `\| table` output, a record holding scalar keys beside a nested list renders its scalar key-value block above and each nested list full-width below under its key heading, and a list holding a single object renders vertically as key-value rows instead of horizontal columns; structured formats (`\| json`, `\| yaml`, `\| ndjson`, `\| raw`) keep their data shape unchanged | Nesting a sibling list inside the right-hand value column of a key-value record; rendering a single-object list as horizontal columns in `\| text` or `\| table`; changing structured JSON, YAML, NDJSON, or raw payloads to achieve the layout | plan/records/ruling-cli-table-layout-and-single-row.md | 2026-12-06 |
| `show bgp peer` and `show bgp family` are retired into `show bgp` (`\| limit peer <sel>`, `\| limit family <afi/safi>`, `\| peers`), so BGP peer `capabilities` and `statistics` views live on `show bgp` alone (reachable through `\| capabilities` / `\| get capabilities` and `\| statistics` / `\| get statistics`), while `RegisterChildBoundary` continues to confine `show bgp`'s declared pipes away from sibling `show bgp *` subjects | Subcommands `show bgp peer`, `show bgp family`, `show bgp peer <sel> capabilities`, or `show bgp peer <sel> statistics`; leaking `show bgp`'s declared pipe filters to unrelated `show bgp *` children | plan/records/ruling-cli-table-layout-and-single-row.md, plan/records/ruling-cli-structured-tree-and-pipes.md | 2026-12-08 |
| Interface admin state (`up`/`down`), MTU, MAC address, and interface/IP migration are declarative through configuration editing and `commit`; no `request interface` command (`migrate`, `up`, `down`, `mtu`, `mac`) exists | Adding or restoring `request interface` (`migrate`, `up`, `down`, `mtu`, `mac`), `ze interface migrate`, or any `request interface` mutation command | plan/records/ruling-no-request-interface-mutations.md | 2026-12-06 |
| The shell commands `ze interface up`, `down`, `mtu` and `mac` stay: they change the machine's state directly, in place of the Unix commands. The CLI has no such command: an interface change made from the CLI goes through configuration editing and `commit` | Removing the shell `ze interface up`, `down`, `mtu` or `mac` commands; adding an interface state, MTU or MAC mutation command to the CLI | plan/records/ruling-ze-interface-mutations-follow-config.md | 2026-12-08 |
| Each operational subject owns one rich, logically nested data tree. Its bare default prints what an operator needs with no pipe. Default rendering stops at a bounded depth and summarizes deeper objects or tables, and heavy collections evaluate lazily on the server. `\| depth <n>` and `\| recursive` expand deeper, and `\| get <field>` (plus short command aliases) re-roots a nested branch to depth `0`. | Splitting one subject into separate view or sub-table subcommands (`show bgp peer*`, `show bgp rpki status`/`summary`/`cache`/`roa`/`aspa`, `show host` section leaves). Dumping table-in-table output or unrequested large collections by default. | plan/records/ruling-cli-structured-tree-and-pipes.md | 2026-12-07 |
| `\| status` and `\| summary` are standard pipe commands across subjects. Server-side indexed narrowing uses `\| limit <key> <value>`. Generic row filtering and shaping follow a simpler Nushell-inspired set: `\| where <field> <op> <value>` (accepting `=` and `==`, plus `!=`, `~`, `>`, `<`, `>=`, `<=`), `\| exclude <text>`, `\| sort <field> [desc]`, `\| select <fields...>` (replacing `\| display`), and `\| hide <fields...>`. | Path-baked `status`, `summary`, `brief`, or `detail` subcommands. Ad-hoc single-key pipe names outside `\| limit <key> <value>`. Keeping `\| display` as a duplicate name for `\| select`. | plan/records/ruling-cli-structured-tree-and-pipes.md | 2026-12-07 |
| Human rendering (`\| text` and `\| table`) fits the terminal horizontally. Ze uses horizontal columns when they fit and switches to transposed layout (items across the top, fields down the left) or stacked vertical blocks when columns overflow. Explicit `\| transpose`, `\| vertical`, and `\| wide` override auto-fit. Structured formats (`\| json`, `\| yaml`, `\| ndjson`, `\| raw`) never change shape with screen width. | Wrapping broken horizontal table borders across narrow terminals. Altering structured JSON, YAML, NDJSON, or raw payloads to fit screen width. | plan/records/ruling-cli-structured-tree-and-pipes.md | 2026-12-07 |
| Identity-keyed maps no longer exist in `show bgp*` or anywhere in Ze. Every operational answer uses lists of rows carrying identity fields (`address`, `peer`, `owner`), `\| resolve` and `\| origin` decorate declared `address-fields` uniformly on row arrays, and the `identity-key` Stage 1 member and map-key walk arm are removed | Adding identity-keyed map answers or restoring the removed `identity-key` Stage 1 field and map-key decoration branch | plan/records/ruling-show-bgp-decoration-inside-keyed-rows.md, plan/records/ruling-cli-structured-tree-and-pipes.md | 2026-12-08 |
| `peer` vs `address` field names across all five `show bgp` peer-row commands: Carry both fields with distinct meanings on all five commands (`show bgp`, `show bgp peer statistics`, `show bgp rs peers`, `show bgp peer capabilities`, `show bgp health`): `peer` holds the configured peer name (for example `"edge1"`) and `address` holds the peer's IP address (for example `"192.0.2.1"`). | A peer row holding the peer's IP address under `peer` or its configured name under `address`; a peer row of these answers carrying one of the two facts without the other | plan/records/ruling-show-bgp-peer-and-address-keys.md, 8be63d3119 | 2026-11-24 |
| Uniform route payload shape and pipe lookup: every BGP route row, `\| best` included, is one row (the `show rib` row): the fourteen core keys at the top level and BGP's path attributes under `attributes`, and teach pipe operators (`display`, `where`, `resolve`, `origin`) nested attribute lookup. Amended 2026-12-17 by spec-show-rib-5-bgp-rib C-2, which Thomas approved: BGP's own route facts (`peer`, `direction`, `path-id`, `add-path`, `raw-nlri`, the stale marks, `origin-*`, `best`) moved under `attributes` beside the path attributes, where the 2026-11-24 ruling kept them on the row as route metadata, and the separate `\| best` row is deleted | A route row of one BGP view writing its BGP path attributes or facts in another place than another view's row; a BGP fact beside the core keys at the top level of a row; a pipe operator that cannot reach a field inside `attributes` | plan/records/ruling-show-bgp-rib-attributes-nested.md, 8be63d3119 | 2026-12-17 |
| Every command that has `\| limit` keys declares one default selector: one of its `\| limit` keys, or a default `\| first` count, never both; a command with no `\| limit` key declares none (the 2026-12-10 row on per-command `\| limit` key types). The plugin declares it where it registers its pipe filters. One word typed after the command is the value of that selector, and the dispatcher rewrites the line into the pipe form in one place (`show interface eth0` runs as `show interface \| limit name eth0`, `show firewall group web-servers` as `\| limit name web-servers`, `show l2tp session 7` as `\| limit id 7`, `show traffic control eth0` as `\| limit name eth0`, `show log recent 50` as `\| first 50`), so handlers read only pipes. A command with no `\| limit` key, which declares no default selector, refuses the word, and its fix names the pipe form where the command has `\| limit` keys. A registered child command wins over the word (`show pki certificate pem` is the child; a certificate named `pem` is `show pki certificate \| limit name pem`), two words are refused with the `\| limit` fix, the shorthand and the pipe form give the same answer, and help shows both spellings | A handler that reads a positional word itself, or refuses one itself; a list of default selectors outside the owning plugin's pipe-filter registration; one command declaring both a default `\| limit` key and a default `\| first` count; a command with `\| limit` keys that declares no default selector; two or more words taken as a selector value; the shorthand shadowing a registered child command; a word after a command that declares no argument and no default selector passing through to its handler; the shorthand answering differently from its pipe form | plan/records/ruling-cli-structured-tree-and-pipes.md | 2026-12-09 |
| When the one word typed after a command names a view that command registers (one of its pipe operations or pipe aliases), Ze runs that view: the dispatcher rewrites the line into the pipe form, so `show bmp peers` runs as `show bmp \| peers` and `show l2tp statistics` as `show l2tp \| statistics`, and each gives the same answer as its pipe form. The word is judged in this order: a registered child command first, then a view of the command, then the value of its default selector, so a peer or an interface whose name is a view's name is reached with the full pipe (`show interface \| limit name summary`). The pipe stays the canonical spelling in help and documentation. This narrows the row above: a word that names a view is not the selector's value. Asked whether such a word runs the view or is refused with the pipe form, Thomas answered (voice-transcribed): "Choice B: run it as the view" | Treating a word that names a view of the command as the value of its default selector; refusing such a word, or answering it with the pipe form only as a hint; a second implementation of the view for the one-word spelling instead of the rewrite to the pipe; judging the view before a registered child command; taking a view of another command, or two or more words, as a view; help or documentation that presents the one-word spelling as the canonical one | plan/records/ruling-cli-structured-tree-and-pipes.md | 2026-12-09 |
| A word left over after a command's declared grammar, and after the view-word or default-selector rewrite, is refused by the dispatcher with a problem, a why and a fix. The declared grammar is the command's own leaves and the keywords and leaves of its `ze:modifier` groups: the dispatcher recognises a modifier group's words from the model before the refusal applies, and judges a word as a child command, then a word a keyword claims (a modifier keyword, or a keyword-form leaf), then a view of the command, then an open positional leaf, then a default selector's value, so `show policy test export update <hex>` still reaches the handler that parses its groups. A command that takes free text declares it with a `ze:rest-of-line` leaf, whose value takes every remaining word, so no word of such a line is left over. This is not an owner ruling: a word Ze ignores without saying so makes the command answer a question the operator did not ask, a silently wrong value, and a misbehaviour is fixed rather than put to Thomas | A word typed after a command's declared grammar that the command ignores, or that a handler reads or drops itself; refusing a keyword or value of one of the command's `ze:modifier` groups, or reading it as a bad value; a command that reads free text without declaring it with `ze:rest-of-line`; a refusal that names no fix | ai/rules/principles.md, ai/META-DECISIONS.md "Goal and scope" | 2026-12-09 |
| Every command declares, for each of its `\| limit` keys, the type of the key's value, and has its default key: a word typed after the command is the value of that default key, judged by that key's type. The type belongs to the command's key, so the same key name has a different type on another command: `family` on `show bgp` is a BGP address family and on `show rib` the canonical registered family, narrowed to the selected provider's supported families, `prefix` on `show bgp rpki` is an IP prefix, and `protocol` on `show bgp rib` is a protocol the RIB has registered. A value the key's type refuses is refused with a problem, a why and a fix, never answered with no rows. Thomas said (voice-transcribed): "You should have a default key for each limit for each command and therefore the type of limit change for each command"; this row is the reading taken of that sentence, and its examples are not his words | A `\| limit` key that declares no type; a command with `\| limit` keys and no default key; a key judged by the type another command gives the same key name (the BGP address family for `show neighbor \| limit family`); a type attached to a key name for every command instead of to the command's key | plan/records/ruling-cli-structured-tree-and-pipes.md | 2026-12-10 |
| On `show bgp` and `show bgp rib`, whose `\| limit family` key has the BGP address family as its type (the `address-family` value kind), the value is a registered BGP address-family name only (`ipv4/unicast`): it is judged by that type's check, the address-family registry lookup with no shorthand expansion, so `show bgp \| limit family ipv4` stays refused, its fix naming `show bgp \| limit family ipv4/unicast`, and `show bgp rib \| limit family ipv4`, which today answers no rows, is refused the same way. The short forms `ipv4`, `ipv6` and `l2vpn` are accepted nowhere and named by no message (the 2026-12-13 row on former command spellings). Tab in the value position of such a key offers the registered family names. The `family` key of `show neighbor` has its own command's type and is judged by it, never by the BGP address family, and the `family` key of `show rib` takes the canonical registered family narrowed to the selected provider's supported families. Asked whether `show bgp \| limit family ipv4` should newly read as `ipv4/unicast`, Thomas answered (voice-transcribed): "I would say Keep it refused as long as the tab completion offers the autocomplete for the family". Which keys have the BGP address family as their type follows from the per-command key types of the row above; it is not part of his answer | On a key whose type is the BGP address family: expanding a short form, or accepting a value the address-family registry does not hold; such a key whose value Tab does not complete; judging the `family` key of `show neighbor` by the BGP address family. A list of the BGP family short forms anywhere, `expandFamilyShorthand` included | plan/records/ruling-cli-structured-tree-and-pipes.md | 2026-12-10 |
| Before the first release Ze owes no backward compatibility to its own earlier command spellings. A word or a spelling a command does not take gets the ordinary refusal any unknown word gets (the leftover-word row above), so nothing recognises a former spelling to answer it with the spelling that replaced it, and no help, documentation or message names a former spelling: `show bgp rpki roa 192.0.2.0/24` is refused as words that command does not take. Default selectors and the type of each `\| limit` key stay: the key's type judges the value typed on the pipe (`show bgp rpki \| roas \| limit prefix foo` is refused with a problem, a why and a fix) as it judges the word the default selector takes. Thomas said (voice-transcribed): "You have a no backwards compatibility rule... You do not need to say anything about old commands", and, asked whether to remove the retired-spelling mechanism from the plugins, the dispatcher, the SDK, the docs and the `le` tool: "So, fix those problems part of the spec. Thank you, go."; this row is the main session's reading of those words, and its examples are not his words. The pipe refusal keeps his answer of 2026-12-10: "silent wrong answer are a no no" | A declaration, registry, Stage 1 member, handler or `le` path that recognises a former spelling of a command and answers it with a fix naming its replacement; help, documentation or a message naming a former spelling; a `\| limit` key accepting on the pipe a value its type refuses, or answering it with no rows; a second operator refusal of the same value in the handler beside the key's type | plan/records/ruling-cli-structured-tree-and-pipes.md | 2026-12-13 |
| A command may not register a view (a pipe operation or a pipe alias of that command) whose name is the name of one of that command's child commands, because the dispatcher judges a word typed after the command as a child first and the view would be reachable only through the pipe. The registration that makes the clash is refused with a problem, a why and a fix that names renaming the view or the child, at Stage 1 for an external plugin and in the registry for a compiled-in owner alike. Offered that refusal, Thomas answered (voice-transcribed): "ok", and confirmed: "refuse it" | Registering, on either side of the process boundary, a view of a command named like one of its child commands, or a child command named like a view its parent registers; settling such a clash by registration order or by shadowing instead of refusing it | plan/records/ruling-cli-structured-tree-and-pipes.md | 2026-12-10 |
| A configured object whose name is the word of a child command, below a command that selects that object by its default `\| limit` key, is reached only through the pipe, and Ze warns about it: the warning names the object and the pipe form that reaches it, so a BGP peer named `rib` is told that `show bgp \| limit peer rib` reaches it, because `show bgp rib` runs the RIB command. It is a warning and never a refusal: the configuration keeps the name. The names warned about are derived from the command registry, as the child-command words of every command whose default key selects that kind of object, so a child command registered later is warned about with no other edit. Interface names keep their refusal, from a set `ValidateIfaceName` derives from the same tree. Thomas chose this, the option the main session offered him on 2026-12-11; this row is the reading taken of his choice, and its wording and examples are not his words | A list of reserved names written beside the command registry; a configured object that a child command hides with no warning; a warning that does not name the pipe form reaching the object; refusing a configuration for such a name, interface names excepted | plan/records/ruling-cli-structured-tree-and-pipes.md | 2026-12-11 |
| The one word typed after `show bgp rib` is an IP form and only an IP form, as on other routers, where the word after the route-table command is an address or a prefix and the peer is named by its own keyword: an address runs as `show bgp rib \| limit longest-match <address>`, the longest match as `show ip bgp <address>` answers on other routers: the received paths of the most specific prefix containing the address, that prefix taken over every selected peer, one per address family, each row marked `best` or not, and no row when no route contains the address; a prefix runs as `show bgp rib \| limit exact <prefix>`, the received paths of that prefix alone; and the start of an IPv4 or IPv6 prefix as Ze prints it (`10.0.`, `10`, `2001:db8:`, `10.0.0.0/2`) as `show bgp rib \| limit prefix <text>`, judged in that order. Any other word (a peer name, an AS number, a glob, a family, a community, a word with no colon that only an IPv6 prefix could begin, such as `fe80`) is refused with a problem, a why and the explicit `\| limit` form of the key it most likely meant: `show bgp rib member-a` is fixed by `show bgp rib \| limit peer member-a`, `show bgp rib 65000` by `show bgp rib \| limit asn 65000`. `show bgp rib` gains `\| limit asn <N>`, the routes learned from the peers whose remote AS is N; it is a key, never the default. `show bgp` keeps `peer` as its default key. `show rib` takes the same three IP forms as its default selector, in the same order and with the same fragment grammar, and a 4th choice after them, a protocol the RIB has registered: `show rib bgp` runs as `show rib \| limit protocol bgp`, and a word none of the four accepts (`fe80`, `dead`) is refused. Thomas approved that 4th choice on 2026-12-13 (`show rib <p>` as the shorthand of `show rib \| limit protocol <p>`); this sentence is the main session's wording of that approval, not his words. Thomas answered (voice-transcribed): "use the IP as default and only the IP and if you want the other field you have to be explicit with \| limit", then "we can be clever for all form of IP 10.0. or /8 but nothing but IP ..", and on the AS: "can show bgp rib 65000 be show bgp rib \| limit asn 65000 ?? not as as shortcut, can the \| limit asn be a feature or not ?", then "ok I want it then". Told that `\| limit covering` lists every prefix containing the address, Thomas answered (voice-transcribed): "longest match", and then "match other vendors behaviour". The fragment grammar, the refusal's keys, the meaning of `asn` (the neighbour's AS, not the origin or the path), and the reading of "longest match" and "match other vendors behaviour" (the new key `\| limit longest-match`, the longest prefix taken over the whole selection rather than per peer, the received scope that carries the best mark, `\| limit covering` kept as the key listing every covering prefix, the prefix form an exact match) are the main session's reading, not his words. The vendor behaviour is in the 2026-12-12 rows of `## Facts` on this page. Cisco IOS XR is verified on its `show bgp` command reference page, which says that an address with no mask or prefix length displays the longest matching prefix. FRR is verified from its source: `show_ip_bgp_route` answers `A.B.C.D` through `bgp_node_match`, the longest match. Junos is unverified: its `show route` reference says only "Display active entries for the specified address or range of addresses", and a `show route <address>` run on a Junos router holding a covering /8 and /24, or a Juniper page that defines the behaviour, settles it | A word after `show bgp rib` that is not an IP form taken as the value of any key; a peer name, an AS number or a glob read as prefix text that answers no rows; refusing an address, a prefix or the start of one; a refusal that does not name the explicit `\| limit` form; `\| limit asn` as the default key of `show bgp rib`; a selector that picks its key by a case in the dispatcher naming the RIB instead of a registration (`command.SelectByFirstAccepting`); the address form answering every covering prefix, or a longest match taken per peer; the address or prefix form answering a refusal with no scope typed; changing `\| limit covering` to answer the longest match; on `show rib`, the protocol choice judged before the three IP forms | plan/records/ruling-cli-structured-tree-and-pipes.md | 2026-12-12 |
| `\| limit` is pre-processing: it narrows the command's own data, in the daemon or the plugin, before the command answers. `\| where` is post-processing: it filters any answer. So a `\| limit` typed after a view that replaces the command's answer (`\| status`, `\| summary`, `\| count`, or a view of the command's own name, such as VRRP `\| statistics`) is always refused when the pipeline is built, with a problem, a why and the reordered line as its fix, the `\| limit` before the view: `show bgp rib \| status \| limit peer edge1` is refused with the fix `show bgp rib \| limit peer edge1 \| status`. A view's answer is filtered with `\| where` (`show bgp rib \| status \| where peer == edge1`). The rows "The pipe wins" and "A pipe operation works on the answer of the command before it" hold: the `\| limit` is accepted where it narrows the command's data, and the refusal names that line. Thomas said (voice-transcribed): "I am fine to require order limit first status second", then: "for show bgp rib \| status \| limit family ipv4/unicast .. the status output would be passed to limit, if there is a way to apply limit on the keys of the json ok, if not it should have been applied in the other order", then: "that is why I asked you to have the limit declare the keys it can filter so it can be checked when the pipeline is created", then, told that `\| limit` narrows the command's data and `\| where` filters an answer: "correct it is indeed pre vs post processing", and "yes" to the reading this row states. The examples and the refusal's problem and why are the main session's reading, not his words | Narrowing a view's answer with a `\| limit` typed after the view, or folding that `\| limit` into the command's narrowing as if it were typed before the view; ignoring a `\| limit` typed after a view; refusing it with a fix other than the reordered line | plan/records/ruling-cli-structured-tree-and-pipes.md | 2026-12-12 |
| The BGP peers are their own subject, `show bgp peer`, singular as every command is: one word after it is the peer selector (`show bgp peer edge1` runs as `show bgp peer \| limit peer edge1`), and it carries the peer views and keys `show bgp` carried (`\| capabilities`, `\| statistics`, `\| summary`, `\| status`, `\| limit peer`, `\| limit family`). `show bgp` itself becomes a branch whose words are only its child subjects, so a word typed after it is never a peer and no peer name competes with a child command. This supersedes the 2026-12-08 row's folding of `show bgp peer` into `show bgp` and `show bgp`'s default `peer` key in the 2026-12-09 and 2026-12-12 rows; the `\| peers` view, redundant on a subject that is the peer list, goes. `show bgp rib` is not moved here, because the RIB moves to its own `show rib`. Asked whether to move the peers off `show bgp`, Thomas asked (typed): "should we move the peer things under show bgp session to not have a mix of command and peer under show bgp ??", then "session(s) or peer(s) ?", and, offered `show bgp peer` singular: "ok please move the command and tests", then "do not move rib as rib is moving to show rib so let's not do the work twice if possible (unless it complexify the change)". The view list and the removal of `\| peers` are the main session's reading, not his words | A peer selected by a word typed directly after `show bgp`; peer views or keys declared on `show bgp` beside a child subject; a plural `show bgp peers` command; a `\| peers` view on `show bgp peer`; moving `show bgp rib` under this change | plan/records/ruling-cli-structured-tree-and-pipes.md | 2026-12-14 |
| `show bgp peer` answers the peer rows themselves, a list, not the overview record, so pipes act on the rows (`show bgp peer \| select name state`, `show bgp peer \| where state != established`). The field holding the configured peer name is `name`, not `peer`, on every peer-row answer (the five commands the 2026-11-24 row on `peer` and `address` names); `address` is unchanged, and the `\| limit peer` key keeps its name, because it is a selector, not a field. Bare `show bgp` answers the whole BGP data (the speaker figures and the rest of the tree), with no peer word and no peer view. This supersedes the 2026-11-24 row's field name `peer` for the configured name, and the 2026-12-14 row above only where it makes `show bgp` a branch with no answer of its own: bare `show bgp` now answers data, while a word after it is still never a peer. Thomas wrote (typed): "but the command show bgp peer should be the content of peers not the overall, so slect should work on the data and "peer" is the wrong name it should be "name"", then, to the main session's stated reading, "1. my reading", and "show bgp can get the whole data ..". The examples, the scope of the rename (the five commands, `address` and the `\| limit peer` key unchanged) and what "the whole data" holds are the main session's reading, not his words. Where the per-peer views (`\| capabilities`, `\| statistics`, `\| history`, `\| session-facts`, `\| status`, `\| summary`, `\| extensive`) live is still open with Thomas | `show bgp peer` answering the overview record, or pipes acting on a record that wraps the rows; a peer row naming the configured peer `peer`; renaming `address` or the `\| limit peer` key under this decision; bare `show bgp` refusing, or answering a list of its children in place of its data; a peer word or a peer view on `show bgp` | plan/records/ruling-cli-structured-tree-and-pipes.md | 2026-12-14 |
| `show bgp \| summary` answers the BGP summary as the summary command of the other NOSes does (`show bgp summary` on Junos, IOS XR, EOS, FRR and the others): the speaker header (the router id, the local AS, the table version, the RIB entries, and the peers configured, established and down) above a compact table of every configured peer. The compact table keeps every field it carries, and is not cut to the ten or so columns the other NOSes show; it gains the administrative-down marking, the flap count and the last error. The other per-peer views are split: `\| capabilities` and `\| statistics` become short names for a `\| select` over the peer row; `\| history` and `\| session-facts` stay views of `show bgp peer` that work out their data for the selected peers; the `\| status` health check moves to bare `show bgp`; `\| extensive` goes. This amends the first 2026-12-14 row above, which lists `\| capabilities`, `\| statistics`, `\| summary` and `\| status` among the views of `show bgp peer` and forbids peer views declared on `show bgp`, and the second 2026-12-14 row above, which forbids a peer view on `show bgp` and leaves the place of the per-peer views open: `show bgp` declares `\| summary` and `\| status` and no other peer view, and still takes no peer word and no `\| limit peer`. Asked "A (recommended): `show bgp \| summary`, as on every other NOS, or B: `show bgp peer \| summary`", Thomas answered (typed): "yes, show bgp \| summary like other NOS". Asked whether to cut the compact table to the industry set, he answered (typed): "more info is good", and confirmed the reading "keep the extra fields" with "yes". Asked "`\| capabilities` and `\| statistics` become short names for a `\| select` over the row; `\| history` and `\| session-facts` stay real views that work out data for the selected peers; the `\| status` health check moves to bare `show bgp`; `\| extensive` goes.", he answered (typed): "yes, that split is fine". Everything in this row but his quoted words is the main session's reading, not his words: the vendor list and the header fields; that `\| summary` is declared on `show bgp` and not on `show bgp peer`; that this places BGP's declared views and refuses no generic operation, so the generic `\| summary` and `\| status` of the 2026-11-30 row, which work on any answer, still answer on `show bgp peer` over its rows as they do over any command's rows, with no speaker header and no administrative-down split; that `\| capabilities` is `\| select name address state capabilities` over the row's one capabilities branch, the second producer of a peer's capabilities (`PeerNegotiatedCapabilities`) going so that one source remains, and `\| statistics` is `\| select name address remote-as state up-down statistics`; that `\| history` and `\| session-facts` compute only for the selected peers; that `\| status` on bare `show bgp` counts over every configured peer, the administratively down peers counted apart; that in `\| text` and `\| table` the FSM state, the peer state, the reason and the administrative-down flag render as one human state cell (the prefix count when the session is established, `idle (admin)` style otherwise), while `\| json` and the other structured formats keep them as separate fields; and that every configured peer is listed, the administratively down peers marked and counted apart from the failed ones | A `\| summary` view of BGP's own, the speaker header above the compact peer table, declared on `show bgp peer`; a summary with no speaker header, or one that leaves out a configured peer; cutting the compact table's fields to the set the other NOSes show; a compact table with no administrative-down marking, flap count or last error; counting an administratively down peer as a failed one; folding the state fields into one field in a structured format; a peer word, a `\| limit peer` or a peer view other than `\| summary` and `\| status` on `show bgp`; a `\| status` health view of BGP's own declared on `show bgp peer`, or `\| extensive` on `show bgp peer`; `\| capabilities` or `\| statistics` answering anything but their `\| select` over the peer row; a second producer of a peer's capabilities; `\| history` or `\| session-facts` working out data for peers outside the selection | plan/records/ruling-cli-structured-tree-and-pipes.md | 2026-12-14 |
| In `\| text` and `\| table`, the state cell of each peer of `show bgp \| summary` takes the Junos `State\|#Active/Received/Accepted/Damped` form: the session state name when the session is not established, in lower case as Ze's `state` field writes it (`idle`, `connect`, `active`), with a reason in parentheses (`idle (<reason>)`, the form Junos writes `Idle (<reason>)`); an administratively disabled peer reads `disabled`; when it is established, that peer's active, received, accepted and damped route counts, damped always 0 because Ze does no route flap damping. The compact table keeps its other fields. Structured formats keep the separate state fields. Every peer row of `show bgp peer` and every compact row of `show bgp \| summary` gains one count, `routes-received`: the routes the peer holds before import policy, counted by the BGP engine's peer session as the size of the exact route set its maximum-prefix code keeps, kept for every family of every peer, beside the RIB's `routes-accepted` after import policy. The active count and the count before export policy wait for later work, and until the active count exists the cell shows `-` in its place. Offered A (this), B (cut the table to the Junos columns) or C (A with only the counts Ze has today), Thomas answered (typed): "A". Asked how a disabled peer is shown, which the Junos page does not say, he answered (typed): "how a disabled peer is shown: disabled"; asked whether the names are capitalised as on Junos or lower case as Ze's `state` field, he answered (typed): "lower"; asked where the received count is taken, he answered (typed): "we should provide both counts pre and post filtering", and asked whether the outgoing side gets the same pair: "Do you also want the same pair for routes going out: yes"; asked where the count before export policy is taken, with counting from the reactor's answers to the routes the RIB offers recommended as A, he answered (typed): "A"; shown that counting in the RIB needed marked withdrawals and a new engine-to-RIB message, he answered (typed): "keep a counter on the peer do not use the rib - too complex", "give only the number pre-filtering", "we will deal with the other number another time", then "correct and you can report update received"; asked whether every peer keeps the exact route set, he answered (typed), quoting the recommendation: "I recommend that every peer keeps the exact set, so the cell always shows the true count. It costs about 15 MB per full-table peer and uses code that already exists: ok". The cell's form and the count are the main session's reading, not his words; the Junos facts are the 2026-12-14 `## Facts` row on `show bgp summary` | A state cell in `\| text` or `\| table` that is not the Junos form; a capitalised state name, or one that differs from the `state` field's value; dropping the compact table's other fields to match Junos; a combined state field in a structured format; leaving received out of the established cell; a number in the active position before Ze counts active routes; a received count taken after import policy, or one a re-announcement or a withdrawal of a route never sent can move | plan/records/ruling-cli-structured-tree-and-pipes.md | 2026-12-14 |
| A transition row of `show bgp peer \| history` names the configured peer in `name`, not `peer`, as the peer rows do under the second 2026-12-14 row above. Shown a history example whose row held `"peer": "transit-a"`, Thomas wrote (typed): "show bgp peer \| history \| json [{"peer": "transit-a", "address": "192.0.2.1", "from": "OPENCONFIRM", "to": "ESTABLISHED", "timestamp": "...", "reason": "..."}] need to be show bgp peer \| history \| json [{"name": "transit-a", "address": "192.0.2.1", "from": "OPENCONFIRM", "to": "ESTABLISHED", "timestamp": "...", "reason": "..."}]". The reading taken, the main session's and not his words: the row carries no `peer` field, neither beside `name` nor in its place; a peer with no configured name has no `name` on its rows; `address`, `from`, `to`, `timestamp` and `reason` are unchanged | A `show bgp peer \| history` row carrying a `peer` field, whether in place of `name` or beside it; naming the configured peer of a transition under any key but `name` | plan/records/ruling-cli-structured-tree-and-pipes.md | 2026-12-15 |
| Every operational JSON key and every displayed CLI table heading is plain English, lowercase, hyphen-connected (`kebab-case`) with no abbreviations outside standard protocol acronyms, and human table renderers (`\| text`, `\| table`, and offline CLI tables) print those exact keys rather than renaming or abbreviating them through a display-only column heading override (`RegisterTableColumnLabels` and `TableCell.Label` are removed). Thomas wrote (typed): "we should have plain english, lower case, - connected, keys for all our keys so it works well in json and is standard", then "In that case fix the single display-only override table to give clear conistent naming (do not use abbreviation if possible)" and "fix it everywhere we display in that way". The reading taken, the main session's and not his words: remove `RegisterTableColumnLabels`, `TableCell.Label`, and `bgpPeerColumnLabels` so every `\| text` and `\| table` heading shows its raw lowercase kebab-case JSON key directly, and lowercase every offline/custom CLI table header across `ze` to match | A display-only column heading override registry (`RegisterTableColumnLabels`, `TableCell.Label`) that renames JSON keys on screen; uppercase, Title Case, space-containing, or abbreviated CLI table column headers (`Neighbor`, `Remote AS`, `V`, `MsgRcvd`, `PfxRcd`, `InQ (UPDATEs)`, `MODULE`, `PREFIX`) | plan/records/ruling-cli-structured-tree-and-pipes.md | 2026-12-17 |
| On `show bgp peer`, the default key is `name`. `show bgp peer Check` means `show bgp peer \| limit name Check`. The key still accepts peer selectors, including addresses such as `127.0.0.2`. This supersedes the key spelling in the two 2026-12-14 decisions about peer rows. Thomas said (voice-transcribed) “When you have a list of peers you index them by peer name not peer peer the word peer is not a key it's a type” | Calling the key `peer` on the peer list, including in completion, help and suggested commands | plan/records/ruling-cli-structured-tree-and-pipes.md | 2026-12-19 |
| Thomas said (voice-transcribed) “we also want to be able to filter per the destination ip (ip)”. The main session reads this as `show bgp peer \| limit ip 127.0.0.2`, matching one remote IPv4 or IPv6 address. A peer must match every limit on the line. The default key stays `name`. | Matching the local address, accepting a name or prefix under `ip`, or dropping a preceding limit | plan/records/ruling-cli-structured-tree-and-pipes.md | 2026-12-19 |
| On `show bgp peer`, `\| limit asn 65001` selects peers in remote AS 65001. `\| limit name as65001` and `show bgp peer as65001` select the peer named `as65001`. This clarifies the first decision of this date. Thomas said (voice-transcribed) “yes you can add limit asn” | Reading a configured peer name as an AS number or comparing the local AS | plan/records/ruling-cli-structured-tree-and-pipes.md | 2026-12-19 |
| On `show bgp peer`, `name` selects a configured name only. A remote address, list or address pattern belongs to `ip`. The shorthand `show bgp peer Ze2` means `show bgp peer \| limit name Ze2`, while `show bgp peer 127.0.0.2` means `show bgp peer \| limit ip 127.0.0.2`. This supersedes the address handling in the first two decisions of this date. | Matching an address under `name` or resolving a named configuration row by its address | plan/records/ruling-cli-structured-tree-and-pipes.md | 2026-12-19 |
| A named commit holds announcements through its own action, `request commit announce <name> peer <selector> text <update text>`. `send bgp` stays immediate whether a commit is open or not. The line is checked when it is typed, its sender needs the authorization `send bgp <selector> update text` needs both then and at `end`, and `end` and `eor` release it through the code that command runs. A peer whose session is down gets the route when the session establishes, as with `send bgp`. This is an agent's design, made under Thomas's order to fix the reported defects; he has not reviewed it and no word of it is his | `send bgp` reading an open commit and queueing in place of sending; an announcement leaving before `end` or `eor`; a caller denied `send bgp` announcing through a commit; a commit that holds without a bound; a second parser or a second send path for held announcements | internal/component/bgp/plugins/cmd/commit/announce.go | 2026-12-21 |

<!-- source: internal/component/sysrib/show_rib_pipes.go -- showRIBSelectorChoices, showRIBPipeDecls -->
<!-- source: internal/component/sysrib/register.go -- commandDecls -->
<!-- source: internal/component/command/provider_merge.go -- lineOperations.familyRefusal -->
<!-- source: internal/component/iface/cmd/register_value_kinds.go -- checkNeighborFamily -->
<!-- source: internal/component/bgp/plugins/bmp/show_rib_provider.go -- bmpRIBProvider, forwardBMPRIBProviderQuery -->
<!-- source: internal/component/bgp/plugins/adj_rib_in/rib_commands.go -- queryRoutes -->
<!-- source: internal/component/bgp/plugins/adj_rib_in/pre_policy_view.go -- prePolicyStore.show -->

## Facts

| Fact | Source | Status | Date |
|------|--------|--------|------|
| Junos `show bgp summary` prints a header (`Groups`, `Peers`, `Down peers`) and per-table counts (`Tot Paths`, `Act Paths`, `Suppressed`, `History`, `Damp State`, `Pending`), then one row per peer with the columns `Peer`, `AS`, `InPkt`, `OutPkt`, `OutQ`, `Flaps`, `Last Up/Down` and `State\|#Active/Received/Accepted/Damped`. That last cell holds the state name (`Active`, `Connect`, `Idle`, sometimes with a reason in parentheses such as `Idle (Removal in progress)`) when the session is not established, and the per-table active/received/accepted/damped counts (`8/10/10/2`) when it is. The page does not say how an administratively disabled peer is shown | https://networkingdocs.hpe.com/documentation/us/en/software/junos/cli-reference/topics/ref/command/show-bgp-summary.html 2026-12-14 output-fields | unverified: the page (moved from juniper.net to this HPE address) was read only through a fetch that returned an extracted summary of its "Output Fields" section, and its sample output blocks did not come through; reading the verbatim page and its sample output settles it | 2026-12-14 |
| A daemon with an installed host reboot action accepts `request reboot` even when the plugin server has no BGP reactor. The transport releases that action after delivering the successful response. | internal/component/plugin/server/system.go handleDaemonReboot, cmd/ze/hub/main.go runYANGConfig | verified: handleDaemonReboot checks the installed callback. TestRebootWithoutBGP reproduced the former reactor requirement. | 2026-12-01 |
| `request reboot` answers "reboot not available" unless the plugin server's reboot function is set. Two places set it: `infraSetup`, inside the post-start callback it registers on the BGP reactor, which the BGP config loader reaches through `infra.Run`, and `runYANGConfig`, beside the restart function, for a daemon whose config holds no `bgp` block. On such a daemon the function records the host reboot request and the drain cause `reboot` and stops no session, and `runYANGConfig` calls the host reboot (`rebootHost`) after teardown. A daemon with a `bgp` block refuses `request reboot` until its reactor has started. | internal/component/plugin/server/system.go handleDaemonReboot, cmd/ze/hub/infra_setup.go infraSetup, internal/component/bgp/config/loader_create.go, cmd/ze/hub/main.go runYANGConfig, cmd/ze/hub/drain.go requestRebootStop, cmd/ze/hub/daemon_reboot_reactorless_test.go TestReactorlessDaemonRebootReachesHostReboot | verified: the functions read on 2026-11-29 after the fix to `runYANGConfig`, and a search of the Go under `cmd` and `internal`, tests left out, for `SetRebootFunc(` finds the two calls, in `infraSetup` and `runYANGConfig`; the behaviour through the real boot is what `TestReactorlessDaemonRebootReachesHostReboot` checks, written that day and not yet run when this row was written; no daemon was run | 2026-11-29 |
| Full-store restore captures the daemon's restart action before staging the backup. Once the private snapshot is verified, the storage owner passes its identity to restart preparation. A preparation failure rejects the restore and preserves the running store. | internal/component/config/storage/cli/data_rpc_full_restore.go acceptFullRestore, internal/component/plugin/server/daemon_restart.go CaptureRestoreRestart, internal/component/config/storage/daemon_recovery.go RecoveryAdmission.StageWriter | verified: TestFullRestoreGRMarkerAdmission exercises a refused restore followed by a successful retry | 2026-12-01 |
| Restart and reboot prepare a local BGP marker before returning success when graceful restart is enabled. If durable publication fails, the operator receives the storage error and the current daemon keeps serving. An accepted response releases teardown after the transport writes it. | internal/component/plugin/server/daemon_restart.go Server.acceptStop, internal/component/bgp/config/register.go prepareGRMarker, cmd/ze/hub/infra_setup.go infraSetup | verified: TestRestartGRMarkerAdmission covers preparation failure, retry and response delivery on both requests | 2026-12-01 |
| Before accepting a full-store restore, the admission lock covers construction of its on-disk snapshot and ownership record. Only then is the snapshot assigned to the accepted recovery state. | internal/component/config/storage/daemon_recovery.go RecoveryAdmission.StageWriter, internal/component/config/storage/daemon_recovery_snapshot.go buildRecoverySnapshot | verified: StageWriter assigns recoveryAccepted after buildRecoverySnapshot returns | 2026-12-01 |
| `show rib bgp \| status` returns JSON arrays of rows: `route-counts` rows carry `address` (and `peer` when unique), `route-counts-by-owner` rows carry `owner` (and `address` / `peer` when known), and `gr-state` rows carry `owner` and `address`. The `bgp` provider's hidden command `request bgp rib provider-query` declares `address`, `peer`, and `next-hop` as address fields so `\| resolve` and `\| origin` decorate status, route, and `\| best` rows uniformly. | internal/component/bgp/plugins/rib/rib_commands.go RIBManager.statusWithPrefixCounts, internal/component/bgp/plugins/rib/rib_status_counts.go ribStatusCounts.add, internal/component/bgp/plugins/rib/rib_status_counts.go ribStatusCounts.encodeAddressRows, internal/component/bgp/plugins/rib/rib_status_counts.go ribStatusCounts.encodeOwnerRows, internal/component/bgp/plugins/cmd/rib/rib.go registerProviderAnswer | verified: functions read on 2026-12-17; no daemon was run | 2026-12-17 |
| Cisco IOS XR displays the longest matching prefix for `show bgp <ip-address>` typed with no mask or prefix length. The `show bgp` page of the IOS XR 3.7 BGP command reference says, of its `ip-address` argument: "If the network mask and prefix length is omitted, then the software displays the longest matching prefix for the network address", and in its usage guidelines: "If the mask and prefix length are omitted, the details of the longest matching prefix for the IP address are displayed". | https://www.cisco.com/c/en/us/td/docs/ios_xr_sw/iosxr_r3-7/routing/command/reference/rr37bgp.html as-read-2026-12-12 `show bgp` | verified: the command reference page was downloaded and both sentences read on 2026-12-12; this verifies what the documentation says, and no IOS XR router was run | 2026-12-12 |
| FRR answers `show [ip] bgp A.B.C.D` (an address with no mask) with the longest match: the paths of the most specific prefix in the table that contains the address, in one table, and "% Network not in table" when none does. The `show_ip_bgp_route` handler sets `prefix_check = 0` for `A.B.C.D` and `1` for `A.B.C.D/M`, and calls `bgp_show_route`. `bgp_show_route_in_table` looks the address up with `bgp_node_match`, which is `route_node_match` of `lib/table.c` ("Find matched prefix"), and shows that node's paths unless `prefix_check` asks for an exact length. | https://github.com/FRRouting/frr 4f91a72fd3 bgpd/bgp_route.c show_ip_bgp_route, https://github.com/FRRouting/frr 4f91a72fd3 bgpd/bgp_route.c bgp_show_route, https://github.com/FRRouting/frr 4f91a72fd3 bgpd/bgp_route.c bgp_show_route_in_table, https://github.com/FRRouting/frr 4f91a72fd3 bgpd/bgp_table.h bgp_node_match, https://github.com/FRRouting/frr 4f91a72fd3 lib/table.c route_node_match | verified: the source was read on 2026-12-12 to learn the behaviour (clean room: no code copied). No FRR daemon was run | 2026-12-12 |
| The Junos `show route` reference describes its `destination-prefix` option only as "(Optional) Display active entries for the specified address or range of addresses". It does not say whether an address with no length answers the longest match or every route that contains it. The page defines no `exact` option, and shows `exact` only in an example. | https://www.juniper.net/documentation/us/en/software/junos/cli-reference/topics/ref/command/show-route.html as-read-2026-12-12 `destination-prefix` option (the URL redirected to networkingdocs.hpe.com) | unverified: what Junos answers for an address with no length is not stated. A `show route <address>` run on a Junos router holding a covering /8 and /24, or a Juniper page that defines it, settles it | 2026-12-12 |

---

## Overview

Ze uses verb-first command paths with JSON or text encoding.

### Transport Request Metadata

REST and gRPC remain thin adapters over the shared API engine. `Execute` and
`Stream` pass the caller's `context.Context` together with trusted auth
metadata (`Username`, `RemoteAddr`) into the engine; hub wiring then builds
`pluginserver.CommandContext` for dispatcher/accounting use.

Request bodies and plugin RPC payloads do not carry identity fields. Caller
identity is injected only by trusted transport wiring.

### ExaBGP Differences

| Aspect | ExaBGP | Ze |
|--------|--------|-------|
| Syntax styles | v4 (action-first) and v6 (target-first) | Verb-first only |
| Encoder | json or text (v4), json only (v6) | json or text |
| Peer selectors | `*`, IP, filters (`[local-as ...]`) | `*`, IP, negated (`!IP`) |
| Multi-session filters | Supported (draft) | Not supported |
| Forward command | Not available | `send bgp <selector> cached <id>` for route reflection |

<!-- source: internal/component/plugin/dispatch/command.go -- Dispatcher.Dispatch, IsReadOnlyPath -->

---

## Command Verb Taxonomy

Commands follow a verb-first convention: `<action> <module> [args...]`.
The verb identifies the action, and the module implements it.
<!-- source: internal/component/command/verbs.go -- Verbs -->

`command.Verbs` is the vocabulary, and it gives each verb one of three roles:
`RoleRead` for `show`, `monitor` and `resolve`, `RoleMutation` for `set` and
`delete`, and `RoleAction` for every other verb. A token the map does not hold
answers `RoleUnspecified`, which is what `IsVerb` reads.
<!-- source: internal/component/command/verbs.go -- Verbs, IsVerb -->

The [command verb reference](https://github.com/ze-software/ze/blob/main/docs/architecture/cli/command-verbs.md) describes each verb's
behavior, its selectors, and the requirements for commands that use it.

`IsReadOnlyPath` selects the authorization section for a command. It uses
`command.IsReadOnlyVerb` to identify read verbs and also accepts five legacy
noun-first roots as read-only commands.
<!-- source: internal/component/command/verbs.go -- Verbs, verbRole, IsVerb, IsReadOnlyVerb -->
<!-- source: internal/component/plugin/dispatch/command.go -- IsReadOnlyPath, LegacyReadRoots -->
<!-- source: internal/component/cmd/show/doc.go -- show verb -->
<!-- source: internal/component/cmd/set/doc.go -- set verb -->
<!-- source: internal/component/cmd/delete/doc.go -- delete verb -->
<!-- source: internal/component/cmd/update/doc.go -- update verb -->

**Internal dispatch:** `<action> <module>` is dispatched as the module implementing the action.
For example, `monitor bgp` is handled by the BGP module's monitor implementation.
Legacy noun-first RPCs (`peer list`, `bgp summary`) remain for internal dispatch but
user-facing commands use verb-first syntax.

**Streaming vs polling:** `monitor` commands keep the display active and auto-refresh.
`monitor event` streams live events line-by-line. The bare `monitor bgp` typed in
the interactive CLI polls summary data every second and renders a dashboard; there
a `monitor bgp` line with a pipe operation or a word after it runs the BGP
monitor's own stream with its `| limit` operations, and on every other surface `monitor
bgp` streams BGP events. Both use the `monitor` verb because they
produce continuously-updating output.

## Command Categories

| Category | Commands |
|----------|----------|
| Daemon | shutdown, reload, restart, status |
| Session | ack, sync, reset, ping, bye |
| System | help, version, api version, show system diagnostics, show system trace, request system trace snapshot, request system storage grow, show system kernel, show system reload \| status, show system reload \| history, show system watchdog |
| Peer | list, detail (plus `\| capabilities`, `\| statistics`, `\| session-facts` pipe views), set (add/save), delete, teardown, notify, flush |
| Announce | route, flow, vpls, eor, operational |
| Withdraw | route, flow, vpls, watchdog |
| RIB | routes, best, status, clear |
| System RIB | show rib (every Loc-RIB candidate path as flat rows; `\| best`, `\| hidden`, `\| ecmp`, `\| totals`, `\| histogram`; `\| limit protocol <p>` hands the query to the provider protocol `<p>`'s plugin registered), show rib rpf (reverse-path lookup), show rib nexthop (resolver next hops) |
| FIB Dummy | show fib dummy (table: table, prefix, protocol, route-type, next-hop, interface, paths, programmed=no), show fib dummy \| counters (document: forwarding=none, routes-held, installs, replaces, removals, invalid-changes, label-entries-refused, since) |
| Log | levels, set (runtime log levels) |
| Metrics | values, list (Prometheus metrics) |
| Group | start, end (batching) |
| Monitor | monitor bgp (TUI dashboard), monitor event (live event streaming), monitor system netlink (kernel events) |
| Subscribe | request subscribe, request unsubscribe (event filtering) |
| OSPF | show ospf (`\| status`, `\| summary`), show ospf neighbor, interface, database, route, border-routers, spf (`\| depth <n>` and `\| recursive` on neighbor, interface, database and spf; `\| limit type <type>` on database); for OSPFv3, show ospf ipv6 (`\| status`, `\| summary`), show ospf ipv6 neighbor, interface, database, route, spf, graceful-restart, segment-routing, each answering every running address family and taking `\| limit address-family <af>` to narrow (database also takes `\| limit type <type>` and `\| limit scope <scope>`) |
| Reports | show warnings, show errors (cross-subsystem operational report bus) |
<!-- source: internal/component/plugin/dispatch/command.go -- AllBuiltinRPCs -->
<!-- source: internal/component/cmd/show/diagnostics.go -- handleShowSystemDiagnostics -->
<!-- source: internal/component/cmd/show/trace.go -- handleShowSystemTrace, handleRequestSystemTraceSnapshot -->
<!-- source: internal/component/cmd/show/reload_status.go -- handleShowSystemReload, reloadStatusData -->
<!-- source: internal/plugins/ospf/cmd_pipes.go -- pipeDecls -->
<!-- source: internal/component/cmd/show/reload_history.go -- reloadHistoryData -->
<!-- source: internal/component/cmd/show/watchdog.go -- handleShowSystemWatchdog -->
<!-- source: internal/plugins/host-cmd/cmd/show_system_kernel.go -- handleShowSystemKernel -->
<!-- source: internal/component/sysrib/register.go -- commandDecls, routeViewCommandHandler -->
<!-- source: internal/plugins/fib/dummy/register.go -- commandDecls -->
<!-- source: internal/plugins/fib/dummy/show.go -- routeRow, countersSnapshot -->
<!-- source: internal/plugins/ospf/register.go -- sdk.CommandDecl show ospf commands -->

### Dispatch keys are YANG paths

The daemon registers each built-in handler under its YANG command path, derived
from the tree (`LoadBuiltins`: `d.RegisterWithOptions(wireToPath[wireMethod], ...)`).
The loader receives the command tree alongside the maps derived from that same
schema. It carries hidden ancestors into builtin and local-data metadata, and
binds that tree before plugins declare commands.
Because dispatch uses that path, moving a `ze:command` container renames the
command. Callers that still send the old path will fail, including plugins using
`dispatch-command` or an interactive plugin CLI session. Before migrating a
noun-first command to verb-first syntax, search for its senders and update them
too. See `ai/rules/cli.md`, "Migrating a Built-in Command's Path".
<!-- source: internal/component/plugin/dispatch/command.go -- LoadBuiltins, RegisterWithOptions -->

A dispatch key has one holder. `Dispatcher.RegisterWithOptions` refuses a name
already registered, compared case-insensitively, with `ErrCommandHeld` naming the
holder (a builtin's holder is its wire method), and the holder keeps the name.
The builtin loader also refuses a wire method that two linked builtins carry
(`ErrWireMethodHeld`). `NewServer` returns either refusal, and a refused
registration in the socket wire-method dispatcher, so a collision stops the
daemon at startup. The order in which `init()` runs across packages is not
controlled, so a later registration never replaces an earlier one.
<!-- source: internal/component/plugin/dispatch/command.go -- LoadBuiltins, IsReadOnlyPath, ErrCommandHeld, ErrWireMethodHeld, loadBuiltinsWithAliases, RegisterWithOptions -->
<!-- source: internal/component/plugin/server/server.go -- NewServer -->

Private artifact imports and selected-configuration restores are declared in
the artifact YANG model and registered with ordinary mutation audit metadata.
Import consumes an account-owned completed byte transfer and delegates to the
standalone data import producer inside complete artifact staging. Selected
restore validates the selected configuration and reads its required saved
filter inputs during the native source read. It releases the artifact owner
lock before entering the runtime owner's shared restore publication. Every
transport uses the same modeled command paths and authenticated account to
invoke the shared import, selection and publication logic.
<!-- source: internal/component/config/cli/register_artifact_import_restore.go -- init -->
<!-- source: internal/component/config/storage/cli/main.go -- ImportConfig -->
<!-- source: internal/component/config/storage/cli/data_rpc.go -- RestoreSelectedConfigFromSource -->

A native artifact refusal retains its complete operator error and HTTP category
through the command answer, including a singleton join created when cleanup
succeeds. If the operation and an independent cleanup both fail, the answer
keeps both causes and reports HTTP 500. Selecting the first refusal from that
aggregate would hide the cleanup failure. An operator error that is not an
artifact refusal, such as the one over an unreadable saved draft, is answered as
it is too, with HTTP 500. Only a cause that has no fix of its own gets the
general one, `ze show doctor`.
<!-- source: internal/component/config/cli/artifact_rpc.go -- artifactOperationFailure, artifactSingleCause -->

### A parent command never swallows a registered child

The daemon serves the LONGEST registered key that prefixes the input and hands the
rest to that handler as arguments. A parent registered at a short path would
therefore own the whole subtree below it, children another owner registered
included. Both `show bgp` and `show bgp rpki` are builtin keys. The latter
forwards to the RPKI plugin. An external plugin can also register a longer
path under a builtin, and the shorter match must leave that path to the plugin.

`matchBuiltinTokens` refuses its match when a LONGER prefix of the input is itself a
registered command. It asks all three registries the dispatcher resolves from: the
builtin keys, the plugin registry, and the subsystem handlers. The test is a
registered PATH, never the presence of leftover tokens, because leftovers are how
every argument-taking command works. `show rib rpf family ipv4/unicast address 192.0.2.1`
reaches the registered `show rib rpf` command with its required `family` and
`address` leaves, while BGP family narrowing and per-peer views live as pipe
operations on `show bgp peer` (`| limit name <name>`, `| limit ip <address>`,
`| limit asn <number>`, `| limit family <afi/safi>`, `| capabilities`, `| statistics`).
<!-- source: internal/component/bgp/plugins/cmd/peer/peer.go -- registerBgpPeerPipes -->

A command whose required leaves carry `ze:positional-only` consumes them
in command-model order after the last path keyword. The CLI takes bare values
in those positions. REST, gRPC, MCP and web forms write their named fields
into the same positions through `WriteInvocation`.
<!-- source: internal/component/command/arguments.go -- WriteInvocation; internal/component/command/argbind.go -- bindOrderedArgs -->

Command-model order is the order the module declares. An argument that comes
from a `grouping` takes the position of its `uses` statement, in the grouping's
own order. Usage lines and web forms list arguments in the same order.
<!-- source: internal/component/config/yang/rpc.go -- parameterLeaves; internal/component/web/graphical_supplied_commands.go -- newSuppliedInspectionCommand -->

A command with one required leaf needs no such mark. `request config archive`
declares a mandatory `name`, the archive block that receives the copy, and takes
`request config archive offsite` and `request config archive name offsite`
alike. Its handler reads the leaf with `Value`, which answers both spellings. A
leaf the handler reads and the model does not declare is refused by the
dispatcher as a leftover word, before the handler runs.
<!-- source: internal/plugins/config-archive-cmd/yang/ze-config-archive-cmd.yang -- request config archive name -->
<!-- source: internal/component/config/archive/cmd/archive.go -- handleArchiveTrigger -->

The client-side lookup carries the same rule, and the two are separate because they
read different registries. Neither is derived from the other.
<!-- source: internal/component/plugin/dispatch/command.go -- matchBuiltinTokens, longerCommandPath, isCommandPath -->
<!-- source: internal/component/command/local.go -- LookupLocal -->

### A command that starts work outliving its request

A builtin handler can start work that keeps running after it answers: `update
serve start` opens a listener and serves it from a goroutine. No config
transaction and no plugin process owns that work, so the handler binds it to
the daemon's plugin server with `CommandContext.Server.OnStop(fn)` before it
starts the goroutine. The server's `Stop`, which the daemon's ordered shutdown
calls, cancels the server context and then runs every registered `fn`, and
returns only once each has ended its work, goroutines included. `OnStop`
answers a withdrawal the owner calls when the work ends first (an operator's
`update serve stop`), and it refuses once `Stop` has started, so a command that
arrives while the daemon stops starts nothing.
Each `fn` returns an error when its cleanup fails. `StopFailure` retains every
hook error alongside any fatal plugin error, so the daemon exits with failure
after it has joined all cleanup work.
<!-- source: internal/component/plugin/server/stop_hooks.go -- Server.OnStop, stopHooks.run -->
<!-- source: internal/component/plugin/server/server.go -- Server.Stop, Server.StopFailure -->
<!-- source: internal/plugins/update-cmd/cmd/serve_daemon.go -- updateServeOwner.start, updateServeOwner.endWithDaemon -->

### Bounded operator handler timeouts and `| limit operation <id>`

`Dispatcher.Dispatch` ensures a process-scoped correlation ID (`op-<N>`,
`internal/core/opid`) on `CommandContext.RequestContext` at dispatch entry and
passes it into audit logging and downstream handlers. Following "the pipe wins",
`show log recent` (registered alongside `| limit plugin <name>`,
`| limit state pending`, and `| limit host <address-or-socket>` in one
`command.RegisterPipeFilters` call so all filters compose, returning
`pending-count` and `dropped-count` summary fields for pending syslog entries), `show event recent`,
`show errors`, `show audit`, and `show system reload | history` register a
command-owned `| limit operation <id>` pipe filter to narrow results to a single
`operation-id`. Over MCP, REST, and gRPC, the structured pipe list carries it as
`pipe: [{"name": "limit", "args": ["operation", "<id>"]}]`. Duplicate or blank
`| limit operation` filters return a structured operator error (`opererr`), and so
does an operation ID the command holds no record of: `show errors`, `show event
recent`, `show audit` and `show system reload` refuse it naming the ID, list at
most 16 IDs they hold, and fix with the first of them (the bare command when
they hold none), never answering an empty list.
<!-- source: internal/component/cmd/show/op_pipe.go -- unheldNameRefusal -->
Following
the same pattern, `show system drift` registers `| limit subsystem <name>` and
`show system bad-packets` registers `| limit protocol <name>`.

For operator/external builtin dispatches (`ctx == nil || ctx.Process == nil`),
`Dispatcher` bounds handler execution to a `60s` default timeout (configurable
via `setHandlerTimeout` for tests), tightened if `ctx.RequestContext` already
carries an earlier deadline. Command owners whose work legitimately runs longer
declare a generic `HandlerTimeout func(command.ValidatedArgs) time.Duration`
hook on `RPCRegistration` / `RegisterOptions` — `show system profile` declares
`duration + 15s` — so generic dispatch holds no command-specific names. A
builtin that proxies to a plugin command (`RPCRegistration.PluginCommand`)
carries the plugin's declaration as `Command.ProxyTimeout`
(`proxyHandlerTimeout`). When the bound the plugin declared for that command
(`timeout` in its Stage 1 command declaration) plus 5 seconds passes the
operator default in force, that sum is the budget of an operator dispatch of
the proxy (`operatorHandlerTimeout`), so the plugin call's own deadline ends
first and the declared bound is not cut short. A proxy to a command that
declared no bound, or a shorter one, keeps the operator default. A hook the
registration states binds every dispatch, as for any builtin. A
plugin-originated dispatch of a proxy stays unbounded, like any other below:
`routeToProcess` already bounds the forwarded call by the declared bound.
Plugin-originated internal RPC dispatches (`ctx.Process != nil`, such as RS/RR
source-DOWN departures) are exempt from the `60s` default and stay governed
solely by their plugin lifecycle `RequestContext`.

If a timed handler ignores context cancellation past its deadline and a `100ms`
grace window, `Dispatcher` returns a structured operator error naming the
command, `operation-id`, and `ze show system goroutines | limit mode blocked`,
records a `HungHandlerRecord` in `Server`'s 16-slot leaf-locked ring, raises
`doctor-command-handler-hung` on the report bus, and invokes
`flightrec.CaptureAuto("hung-command", cmdName)`. Cooperative caller
cancellation before the handler timeout returns the cancellation error without
raising `doctor-command-handler-hung`.

When a handler returns generated rows (`plugin.Records`), its context lives
until the consumer has read them or stopped, or until the deadline. A proxy
hands on a plugin's streamed rows, and the plugin can still be writing them when
the proxy returns.
<!-- source: internal/component/plugin/dispatch/command_timeout.go -- cancelAfterWalk -->
<!-- test: internal/component/plugin/dispatch/invocation_watch_test.go TestProxiedStreamedAnswerIsWhole -->

**A handler that panics ends its own command.** The handler call stands under a
panic boundary, with an execution deadline or without one. The caller gets an
operator error, and Ze keeps running:

```
command failed inside Ze: show example (operation-id: op-7)
an internal Ze defect ended the command, and changes it had begun can be partly made. Ze keeps running. This command may have left a lock held: ze show system goroutines | limit mode blocked shows what waits for a lock, and a restart of ze clears it
fix: ze show crashes | limit name <crash record>
```

The answer never holds the panic's own text. Ze cannot know whether the handler
left a lock held, so the text says that it may have. A goroutine that waits for
a lock is in the blocked view in the state `sync.Mutex.Lock`,
`sync.RWMutex.Lock` or `sync.RWMutex.RLock`, with the stack that names its
command. With no crash record, the fix is
`ze show log recent | limit level err`. The panic is counted as
`ze_task_panics_total{component="command",task="handler"}`. A handler that was
already recorded as hung leaves the hung count when it panics, as it does when
it returns. Rows that a handler generates while its answer is read are produced
after the call returned, on the reader's goroutine, so the boundary does not
cover them.
<!-- source: internal/component/plugin/dispatch/panic_guard.go -- commandPanics, handlerPanicRefusal -->

**A caller can learn when the work really ended.** The dispatcher answers 100 ms
after a cancellation or an expired deadline, whether or not the handler
returned. A caller that must know more puts an `InvocationWatch` on its context
with `WithInvocationWatch`. The watch counts what starts under that context,
nested dispatches included:

| Work | Counted until |
|------|---------------|
| A builtin handler, with a deadline or without one | It returned, or its panic was contained |
| A command forwarded to a plugin, a document or a streamed answer | The plugin answered it, or its connection ended |
| A command forwarded to a forked subsystem | The subsystem answered it, or its connection ended |

`Idle` answers a channel that is closed when nothing is running, and `Running`
the count. The caller reads both after its own dispatch returned and it has
finished with a streamed answer. `ExpiredLimit` names the first execution limit
that expired: the command, its duration, and the plugin when the plugin declared
the limit. It is the limit that really ended the work: when the deadline of a
builtin proxy passes while a plugin's rows are read, it is the proxy's and not
the plugin's. The caller's own deadline is not such a limit.

The count of a forwarded command ends early in one case. The connection of an
external plugin gives up on an answer when it cannot read a line of it, or when
the caller stopped taking rows without leaving and the rows that wait for it
fill the answer's queue (`rpc.ErrAnswerQueueFull`). The answer ends there with
an error, and the watch can read idle while the plugin still writes the rest,
which Ze discards.
<!-- source: pkg/plugin/rpc/mux.go -- ErrAnswerQueueFull, MuxConn.routeAnswerLine -->

A command refused before its handler starts is not counted.

With a watch, a forwarded command is no longer called off when its caller
leaves: one goroutine for each call waits for the plugin and discards what it
still sends. A request that was still waiting for room in the plugin's queue is
therefore sent and run after its caller left. With no watch, a forwarded command
starts no goroutine, and the call ends with its caller.
<!-- source: internal/component/plugin/dispatch/invocation_watch.go -- InvocationWatch, WithInvocationWatch, InvocationLimit -->
<!-- source: internal/component/plugin/dispatch/plugin_call_watch.go -- callPlugin, watchedAnswer, callSubsystem -->
<!-- test: internal/component/plugin/dispatch/invocation_watch_test.go TestInvocationWatch -->

<!-- source: internal/core/opid/opid.go -- New, With, Ensure, From -->
<!-- source: internal/component/plugin/dispatch/command.go -- Dispatcher.Dispatch, Dispatcher.dispatchLine, HandlerTimeout -->
<!-- source: internal/component/plugin/dispatch/command_timeout.go -- HungHandlerRecord, HungHandlers, ProxyHandlerTimeout, operatorHandlerTimeout -->
<!-- source: internal/component/cmd/show/profile.go -- profileHandlerTimeout -->
<!-- source: internal/component/cmd/show/op_pipe.go -- operation pipe filter registration and parsing -->
<!-- source: internal/component/cmd/show/drift.go -- subsystemLimitPipeFilter, handleShowSystemDrift -->
<!-- source: internal/component/cmd/show/bad_packets.go -- protocolLimitPipeFilter, handleShowSystemBadPackets -->
<!-- source: internal/plugins/log/cmd/register.go -- RegisterPipeFilters for show log recent -->

### Offline fallback (read-only commands without a daemon)

Some read-only `show` commands are useful when the daemon is unreachable:
`show crashes` helps investigate a stopped daemon, and `show host` provides
hardware inventory before startup. Their owner registers an in-process handler with
`command.MustRegisterOfflineDataFallback(path, handler)` from its `init()`. The CLI serves the command from the
daemon when it is reachable and calls the fallback **only after its ask of the daemon failed**,
so the fallback never shadows the daemon. A daemon that answers and refuses the login is
not such a failure: its SSH server presented a host key the client accepted, so the
dial answers `sshclient.LoginRefused`, and `ze cli` prints that the daemon refused the
login, with the login fix, and never calls the fallback, which stands in only for a
daemon that gave no answer. A fallback answers from this host's own files, so
`ze cli --remote <host:port>` never calls one either: its answer would be this host's,
read as the other's.

**The fallback answers data, through the whole pipe chain.** The handler is a
`command.OfflineDataHandler`. It returns a `command.LocalAnswer` and writes
nothing itself, and `command.ServeOfflineDataWithOptions` serves it as
`command.ServeLocal` serves a local-data command. The whole line goes to it, pipe
chain included: the arguments are judged against the model, the handler receives
the pipe operations its command declares (`ValidatedArgs.PipeOperations`, so
`show crashes | limit name <file>` and `| latest` select one report offline as
on the daemon), and the rest of the chain renders its answer in the same default
format the daemon's answer takes. It is the only offline route. An earlier one
handed a handler the command words alone and dropped the chain, so `show crashes |
limit name <file>` answered the whole listing with no daemon running.

**The fallback is handed why the daemon did not answer.** The handler takes the
judged arguments and a
`command.DaemonUnanswered`, which carries why no daemon answered (`Why`) and the one
command that gets the daemon's answer (`Fix`). The route that asked the daemon builds
it, and a fallback never words a cause of its own, because only the route knows which
failure it met. `ze cli` classifies its failure with the walk every command that asks
a running ze takes (`sshclient.Unreached` and its steps, worded by
`Unreached.Explain`):

| What `ze cli` met | `Why` | `Fix` |
|-------------------|-------|-------|
| The address of the daemon's SSH listener cannot be read | the address of ze's SSH listener could not be read | `ze status` |
| Nothing accepts a connection at the address (the credentials loaded or not) | no ze listens at `<address>` | `ze start` |
| A daemon listens, and the credentials that reach it cannot be loaded | a ze listens at `<address>`, but this account has no credentials to log in to it | `ze cli --user <name> -c "<command>"` |
| Something listens, and the connection to it failed before a login was judged (an untrusted host key, a handshake cut short) | something listens at `<address>`, but the connection to it failed | the failure's own fix when it is an operator error (the host-key repair), `ze status` otherwise |

Credentials that cannot be loaded do not say whether a daemon runs, so the listener is
probed (`sshclient.ProbeDaemon`) before the cause is named, as the local `ze doctor`
probes it.

A fallback is one of two kinds, and the route treats them by what they return.
One that holds the answer in this process (`show host`, `show system kernel`, `show crashes`) answers it
with code 0. `command.ServeOfflineDataWithOptions` then writes a note on stderr with the local source,
the daemon error, and the fix. A local answer is therefore never read as the daemon's. One whose answer only the daemon holds (`show host trend`,
registered because the `show host` fallback would otherwise take it as an inventory
section, and `show system kernel log`, registered because the `show system kernel`
fallback would otherwise take the line) refuses with exit 1 (`command.LocalRefusal`), and its refusal names `Why`
and ends on `Fix`.

`cmdutil.RunCommand` sends a path that has a
registered fallback down the daemon path even when the CLI binary's tree does not hold it,
so the fallback is reachable with no daemon; any other path the tree does not hold takes
the route of the next section. Output is identical to the daemon RPC (both read the same detection library
/ crash files), so online and offline results match. `show crashes` holds that
identity to one call: the daemon handler and the fallback both answer with
`crashes.ShowAnswer`, which builds the rows from `crashlog.CrashListFields` and the
readiness block from `crashes.Readiness`, so the answer cannot vary with the health
of the box being diagnosed. The one difference is the exit code of a selection that
names no stored report: the daemon answers the message as a completed answer, and
the fallback, which has no answer status to carry it, exits 1.
<!-- source: internal/core/crashlog/list.go -- CrashListFields, the one row builder -->
<!-- source: internal/plugins/crashes/readiness.go -- Readiness, the one readiness answer -->
<!-- source: internal/plugins/crashes/crashes.go -- ShowAnswer, the one answer of both routes -->
<!-- source: internal/component/command/local.go -- RegisterOfflineDataFallback, MustRegisterOfflineDataFallback, OfflineFallbackPath, OfflineDataHandler, DaemonUnanswered, ServeOfflineDataWithOptions, offlineAnswerNote -->
<!-- source: cmd/ze/internal/cmdutil/cmdutil.go -- RunCommand offline-fallback routing -->
<!-- source: internal/component/cli/client/main.go -- runOfflineFallback, endFailedAsk (the fallback is run after a failed ask of the local daemon) -->
<!-- source: internal/component/cli/client/daemon_unanswered.go -- unansweredWithoutCredentials, unansweredAfterConnect, unansweredAtStep -->
<!-- source: internal/component/cli/sshclient/reach.go -- UnreachedWithoutCredentials, FixAskAsAccount, Unreached.Explain -->
<!-- source: internal/plugins/host/trend_offline.go -- trendOfflineRefusal, the refusing kind -->
<!-- source: internal/plugins/host/kernel_audit.go -- runShowSystemKernelOffline -->
<!-- source: internal/plugins/host/kernel_log_offline.go -- runShowKernelLogOffline -->
<!-- test: internal/component/cli/client/daemon_unanswered_test.go TestOfflineCauseNoListenerIsAStart, TestOfflineCauseCredentialsUnavailableFollowsTheListener, TestOfflineCauseFailedConnectionToAListenerIsNotAStart, TestFailedAskRefusedLoginRunsNoFallback, TestOfflineFallbackNeverStandsInForARemoteDaemon -->
<!-- test: internal/component/command/offline_fallback_test.go TestOfflineFallbackReceivesTheCause, TestOfflineFallbackAnswerIsMarkedAsThisProcess, TestOfflineFallbackRefusalGetsNoNote -->
<!-- source: internal/component/cli/sshclient/answer.go -- dialDaemon, which answers LoginRefused after an accepted host key -->
<!-- source: internal/component/cli/sshclient/refusal.go -- LoginRefused, LoginRefusal -->

### A path the `ze` binary does not hold (an external plugin's command)

`ze <verb> <path>` resolves the path against the command tree compiled into the
binary. An external plugin brings its commands in its own YANG, which the
daemon joins when `ze start` runs the plugin, so `ze show acme-monitor status`
names a path that tree does not hold even while the running ze serves it.
Before such a path is refused, `cmdutil.RunCommand` asks the running ze:

| What answers | What the operator gets |
|--------------|------------------------|
| A running ze that holds the command | Its answer, as for a compiled-in command: the line goes through the same one-shot route as `ze cli -c` (`cli.RunReached`), so the output, the exit code, a refusal of a value, and the format keyword (`ze show acme-monitor status json`) are the daemon's |
| A running ze that holds no such command either | The daemon's refusal, once, after `error: `: its problem (`unknown command "<path>"`), why no registered command takes the words, and its fix alone on the last line (see "A line no registered command takes"). A daemon text that is not an operator error keeps the refusal of the row below, with that text as a hint when it says more than "unknown command" |
| No running ze, and the stored config (the one a bare `ze start` boots) declares an external plugin | An operator error: the path is not available, may belong to an external plugin, which only a running ze holds, why no ze answered, and one fix: `ze start` when nothing listens, `ze status` when the address cannot be read, `ze cli --user <name> -c "<path>"` when a ze listens and this account cannot log in |
| No running ze, and the stored config declares no external plugin | `error: unknown command: <path>` with its hints, unchanged |

The walk to the daemon is `sshclient.ReachDaemon`, and the wording of each step
it stops at is `sshclient.Unreached.Explain`, shared with the daemon route of
`ze config validate`, `fmt`, `dump`, `diff` and `graph`. Which plugins the
stored config declares is read by the first pass alone (`config.FirstPass`),
which starts no plugin program: with no running ze, nothing could run the
plugin's command. A stored config that cannot be read leaves the
unknown-command refusal in place, with a hint that says the config was not
checked.

`ze <verb> <path> help` still renders from the compiled-in tree, so for an
external plugin's path it prints only the navigation usage line, and shell
completion of `ze <verb>` offers no external plugin's command: both need the
running ze's tree, and `ze cli` (`?`, Tab) has it.
<!-- source: cmd/ze/internal/cmdutil/unheld.go -- unheldRoute.answer, refuseUnknown, refuseNotAvailable, storedConfigExternalPlugins -->
<!-- source: internal/component/cli/client/main.go -- RunReached, runOne -->
<!-- source: internal/component/cli/sshclient/reach.go -- ReachDaemon, Unreached.Explain -->
<!-- source: internal/component/cli/sshclient/answer.go -- Answer.NotUnderstood -->

### Local-data commands (answered in the caller's own process, and by the daemon)

A local-data command needs no daemon. Its handler reads a registry that
`init()` filled in the process running it, so the answer exists before
`main()` does, and the daemon runs the same handler for a remote caller
(below). It registers with `command.MustRegisterLocalData(path, handler, meta,
command.RenderLocalAnswer)` and returns DATA, which is what lets `| json`,
`| yaml` and `| table` be three renderings of one payload. The handler
(`command.LocalDataHandler`) takes the `command.ValidatedArgs` the validator
returned, never a token slice, and reads `Tokens()`, `Positional(leaf)`, or
`Value(leaf)`. The
data-handler and local-handler registries live in package `command` rather than
in `command/registry`, because that package cannot import `command` and so
cannot name the value.

The handler returns a `command.LocalAnswer`: a payload, an exit code and a
diagnostic, and the three are independent. The code carries the verdict, the
payload carries the evidence, and `show config validation` is the command that
needs both: it answers the diagnostics of a configuration it rejects and exits
1. The answer therefore goes to stdout whatever the code is, because a payload
on stderr is a payload no pipe operator can reach.

A completed check can return its verdict in the diagnostic with no structured
payload. `ze config fmt --check` successfully reads and compares the source,
then exits 1 with exactly `<path> needs formatting` on stderr if it needs
changes; stdout stays empty. The nonzero code expresses that negative verdict,
and does not mean Ze was unable to perform the check. It uses `LocalAnswer`
directly because `LocalRefusal` would misstate a completed check as an inability
to answer. A nil payload and a nonzero code alone do not define a refusal.

A handler writes nothing to the process's stdout or stderr, and neither does
any helper it calls. A handler that cannot answer returns a nil payload and
its operator error in the diagnostic (`command.LocalRefusal`): what went wrong,
why it prevented an answer, and the recovery action. A check that cannot run
still takes that refusal path, rather than reporting a negative verdict.
The handler passes a non-nil `*opererr.Error` to `command.LocalRefusal`.
It adds the `error: ` prefix and final newline once. A help request or a
syntax diagnostic uses `command.LocalUsage`, which keeps the usage text
and exit code exactly as the parser supplies them.
Diagnostics are whole lines that each end in a newline.
A diagnostic beside a payload is a warning about the answer, such
as the parse warnings `show config dump` reports for a config it still
resolved. The route that ran the handler decides where the diagnostic goes: the
local routes (`ServeLocal`, the plain `ze <verb>` handler, and `le`'s `Run`)
print it verbatim on stderr before the payload. A handler that wrote its own
refusal put it on whatever stderr the running process had, which for a daemon
route is the daemon's, and the caller got an empty failure. The one local
result stdout never sees is a pipe error, which is a diagnostic about the
operator's own chain rather than an answer to their question.
<!-- source: internal/component/cli/client/main.go -- emitLocalResult -->
<!-- source: internal/component/command/local_data.go -- LocalDataHandler, LocalAnswer, LocalRefusal, LocalUsage, LocalErrorLine, writeLocalDiagnostic, plainLocalData, ServeLocal, RegisterLocalData, LookupLocalData -->
<!-- source: internal/le/le/root/leroot.go -- toolHandler, Run -->

Before the handler runs, `ServeLocal` judges the arguments against the leaves
the command's YANG declares, with `command.ValidateArgs`, the same validator the
daemon dispatcher calls. A refused argument becomes a refusal value printed on
stderr like a handler's own, the route exits 1, and the handler is never
called. The definitions come from the YANG package, which
registers itself as the source (`command.RegisterArgDefSource`); a process with
no source registered refuses every local command rather than skipping the check.
The handler runs on the value `ValidateArgs` returned, never on the raw words.
<!-- source: internal/component/command/local_data.go -- ServeLocal, validateLocalArgs, ValidateModelArgs -->
<!-- source: internal/component/config/yang/command_argdefs.go -- commandArgDefs -->

`ze <verb>` does not pass through `ServeLocal`: it runs the plain local handler
that `command.RegisterLocalData` builds from the same data handler and registers
in the local-handler registry. The judgment happens before that handler runs:
`command.InvokeLocal`, which every `ze <verb>` route calls with the path it
matched, runs `command.ValidateModelArgs` and hands the plain handler the value
it got, which passes it to the data handler, so `ze show env get | limit name <key>` and
`ze cli -c "show env get | limit name <key>"` refuse the same values with the same message.
<!-- source: internal/component/command/local_data.go -- RegisterLocalData, plainLocalData, ValidateModelArgs -->
<!-- source: internal/component/command/local.go -- InvokeLocal -->

A pipe chain reaches a local-data command on the routes that read a line:
`ServeLocal` (`ze cli -c`) and, for every daemon surface, `Dispatch` through
the handler `loadLocalData` registers. Both partition the line the same way, so
an operation the command declares reaches its handler in the same declared
list (`ValidatedArgs.PipeOperations`) and the two answers are equal. `ze
<verb>` reads the chain too: the first argv word that begins with `|` starts
it (`ze show skills '|' json`, or the one word `'| json'`), and
`command.InvokeLocal` reads the command, its arguments and that chain as one
line, the way `ServeLocal` reads it (`judgeLocalLine`), so the declared
operations reach the handler and the residual chain renders its payload
(`plainLocalData`, `renderLocalPayload`, the one renderer both routes share).
A trailing output-format word the client takes as the format on the daemon
route (`ze show skills json`) is the chain `| json` on this route too, unless
the matched local path itself ends in it (`cmdutil.localInvocation`). Only a
handler that answers data the route renders can take a chain: one registered
through `command.RegisterLocalData`, or through `command.RegisterLocalAnswer`,
the `ze <verb>` form alone for a command whose `ze cli -c` form is the
daemon's builtin (`show interface`). A chain typed after a handler that prints
its own answer is refused before it runs (`<command> takes no pipe chain`),
never dropped. `le <tool>` reads its chain through `command.ReadLocalLine`, the
same partition (`docs/architecture/core-design.md`).
<!-- source: internal/component/command/local_data.go -- ServeLocal, RenderLocalAnswer, RegisterLocalAnswer, plainLocalData, renderLocalPayload, ReadLocalLine -->
<!-- source: internal/component/command/local.go -- judgeLocalArgs, localChainAt, judgeLocalLine, unrenderedChainRefusal -->
<!-- source: cmd/ze/internal/cmdutil/cmdutil.go -- localInvocation -->
<!-- test: internal/component/command/local_chain_test.go TestInvokeLocalAppliesTheTypedChain -->
<!-- test: cmd/ze/internal/cmdutil/cmdutil_test.go TestLocalFormatWordBecomesThePipe -->
<!-- test: internal/component/plugin/dispatch/local_data_pipe_parity_test.go TestLocalDataDeclaredOperationsSameOnBothRoutes -->

An `le` tool registers through the same call (`leroot.Register`), and `le`'s
own dispatcher (`leroot.Run`) is a route too: an `le` tool declares no
argument definitions, since its words are its own grammar, so `Run` judges them
against none with `command.ValidateArgs` and runs the registered handler on that
value. The tool's own `leroot.Answer` keeps the token slice and reads the judged
tokens.
<!-- source: internal/le/le/root/leroot.go -- Register, toolHandler, Run -->

#### Text and bytes answers

A command whose answer IS text or bytes (a stored file, a formatted config, a
page of documentation) answers a `command.Blob` and declares the `blob` shape
(`command.ShapeBlob`). `show config cat`, `show config fmt`, `show config graph`,
`show data cat` and `show yang doc` answer this way. The bytes are what the
operator asked for, so the plain `ze <verb>` route prints them unchanged, with
no format applied and no newline added (`RenderLocalAnswer`), and the root
spellings (`ze config cat`, `ze data cat`, `ze yang doc`) print the same answer
through `command.PrintLocalAnswer`. A help page, a refusal, a password warning,
`fmt --check`'s verdict and `fmt --diff`'s hunks travel in the diagnostic and
reach stderr, where they always went.

A route that carries the answer as JSON receives
`{"blob":{"encoding":"utf-8","content":"..."}}`. Content that is not valid
UTF-8 travels as `"encoding":"base64"`, because `json.Marshal` would replace each
invalid byte and the caller could not recover the file; `command.DecodeBlob`
reverses either form and refuses an encoding it does not know. The text
renderer registered under `blob` prints the content, and a chain naming no
format renders a `blob` command as text whatever the configured default is, so
`ze cli -c "show data cat | limit key <key>"` prints the file and `| json` prints the
envelope. The global operators act on a blob as on any answer. Every data
operator is refused by name before the command runs, because bytes have no
rows or fields: `match cannot apply here: this command answers text or bytes,
which hold no rows or fields, and match acts on rows; read it whole with | text,
or as JSON with | json`.
<!-- source: internal/component/command/blob.go -- Blob, MarshalJSON, DecodeBlob, renderBlobText -->
<!-- source: internal/component/command/pipe_catalog.go -- ShapeBlob, AnswerShapeSpellings -->
<!-- source: internal/component/command/pipe.go -- validateDeclaredShape, defaultFormatFor -->
<!-- source: internal/component/command/local_data.go -- RenderLocalAnswer, PrintLocalAnswer -->

#### Served by the daemon too

The daemon dispatcher serves every local-data command whose exact path a YANG
`ze:command` node declares, under that path, through the same handler, so MCP,
REST, gRPC, SSH and the web reach it like any builtin. `LoadBuiltins` and the
alias loader the server calls end with `loadLocalData`, which reads the local
registry and the YANG maps and lists no command: a new local-data command with
a node is served with no further edit, and one with no node is not. A plain
local command (one that prints rather than answering a value) is not served
this way. A path a builtin RPC already holds is refused (`ErrCommandHeld`), as
two builtins on one path are.

A local command at an offline root (`ze doctor`, `ze help command`, `ze help
ai`) cannot have a node at its own path: the root is not a verb, and every
command path in the model starts with one (`ai/rules/cli.md`, R1). Its
registration names the path that answers it on the daemon instead,
`registry.Meta.DaemonPath`, and four readers follow that one field. The local
route validates its arguments against the leaves of the daemon path
(`modelPath`). `loadLocalData` serves the handler under the daemon
path, or leaves it to the builtin that holds it, and refuses to start when no
node declares the path. `command.AnswerSurface` offers the root on shell
completion only, and the daemon path on every daemon surface (the attached
console of `ze start --cli` included). The
`command-contract` gate counts the local handler as served by the daemon
path, reading the field from the registration's source, so its value is a
string literal. A refusal quotes the line as its operator typed it and names a
fix that runs where it was typed, so the two routes refuse the same words in
the same text but for the command itself: `ze thanks extra` is refused as
`thanks` with the fix `thanks`, and `show thanks list extra` on a daemon
surface, where no `thanks` command is served, as `show thanks list` with the
fix `show thanks list`. `TestLocalCommandDaemonMatchesLocal` (`cmd/ze/hub`)
compares the two refusals with that one path rewritten.

| Offline root | Daemon path | Daemon handler |
|--------------|-------------|----------------|
| `doctor` | `show doctor` | the builtin `HandleDoctor`, which adds the plugin checks |
| `help command` | `show command catalog` | the same local-data handler, through the bridge |
| `help ai` | `show command reference` | the same local-data handler, through the bridge |
| `thanks` | `show thanks list` | the same local-data handler, through the bridge |
| `thanks licence` | `show thanks licence` | the same local-data handler, through the bridge; the declared `name` operation reaches it in the declared list on both routes |
<!-- source: internal/plugins/thanks/register.go -- show thanks list, show thanks licence -->

`system command list` is not the daemon form of `help command`: it answers the
commands the running daemon's dispatcher serves, a name and a summary each,
while the catalog walks the YANG tree, the local registry and the plugin
declarations of this binary and gives each command its grammar, arguments,
pipes and mode.

The catalog's `mode` retains a live command's `daemon` or `read-only`
classification and appends `offline` when an exact-path local handler also
serves it. Each command path has one row, even when both routes serve it.
<!-- source: internal/component/command/local.go -- modelPath -->
<!-- source: internal/component/plugin/server/system.go -- handleSystemCommandList, commandListResponse -->
<!-- source: internal/plugins/help/help_command.go -- collectCommands -->

A call passes authorization and accounting first, then the dispatcher's
validator over the node's leaves, then the handler, exactly as a builtin
does. A token that starts with `-` is refused before the handler, because a
`--flag` is offline tooling the daemon never reads. The answer maps onto the
response the way the local route maps it onto the terminal: the payload is
the response data, under the shape the path declares; a non-zero code is a
failed status, and the payload, if any, still beside it. The error is a
`plugin.RefusalError` holding the diagnostic: the response's `error` field
and the error's text are the reason without its final newline and without
the `error: ` it may open with, for a program to read, and a surface that
prints for a person asks `plugin.RefusalLine` and prints the diagnostic as it
stands (SSH exec, the SSH session, the web terminal, the web admin card and an
MCP result), so a usage refusal reads `usage: ...` there as it does locally,
never `error: usage: ...`, and an `error: ` refusal carries its prefix once.
Every other error keeps the surface's own rendering (`error: <text>`, MCP
`Error: <text>`). A refusal with no diagnostic is a plain error naming the
exit code. Nothing is written to the daemon's stdout or stderr.

A required argument missing from an exact local-data command produces the same
help hint on local and daemon routes. `command.ArgumentRefusal` preserves the
typed validation cause; authorization and flag checks still run first on the
daemon. A different child command beneath that path keeps its own refusal.
<!-- source: internal/component/command/local_data.go -- ArgumentRefusal, localRefusal -->
<!-- source: internal/component/plugin/dispatch/command.go -- Dispatcher.Dispatch -->
The SSH exec channel writes a payload that stands beside a refusal on the
session's stdout, before the refusal line on stderr, as the local route does
(`writeExecRefusedAnswer`). The frame's terminator then counts that one
document under the refusal's message, so a client reads the document as real
(`rpc.Verdict` answers `aborted`, not `error`). `ze config validate` reads the
daemon's diagnostics of a config it rejects this way.
<!-- source: internal/component/ssh/answer.go -- writeExecRefusedAnswer, writeExecFailure -->

A diagnostic beside a zero code is a warning about an answer the command still
gave, such as the parse warnings of `show config dump`. It travels in the
response's `warnings` field, one line each, under the `warning` status, and
every surface shows it where the local route prints it, on stderr before the
answer:

| Surface | Where the warning appears |
|---------|---------------------------|
| SSH exec, and `ze cli -c` reading it | On the session's stderr before the answer frame (`writeExecWarnings`); `sshclient.ExecCommandStream` returns it as `Answer.Warnings`, which `ze cli` prints on stderr |
| SSH interactive session | Above the rendered answer (`cli.CommandOutput.Warning`) |
| MCP `tools/call` | A second text item, `Warning: <lines>`, after the answer item | <!-- doc-links: ignore (tools/call is an MCP protocol method, not a repository path) -->
| REST | The `warnings` array of the JSON body |
| gRPC | `CommandResponse.warnings` |
| Web admin | The `warnings` key of a JSON result; above the output in the result card |
| Web CLI terminal | Above the rendered answer |

A plugin that sends a command through the engine (`dispatch-command`) receives
the status, the data and the warning lines: the lines ride the `wrn`
terminator of the answer (`docs/architecture/api/ipc_protocol.md`, "Answer
Protocol").
<!-- source: internal/component/plugin/dispatch.go -- WriteAnswer, answerWarnings -->

Authorization reads the verb (`IsReadOnlyPath`), unless the registration
declares its daemon form does more than read with `registry.Meta.NotReadOnly`.
`show plugin declarations config` declares it, because the daemon answers it
by starting each external plugin's `run` line from the file under its own
identity, so it is judged in the edit
section and the read-only profile, whose edit section denies by default,
refuses it before any process starts. `show data cat` and `show config cat`
declare it too: either reads any store key, the HTTPS private key
(`meta/web/key`) and the bcrypt hashes under `meta/auth` and `meta/ssh`
included, so a secret reaches only a caller the edit section allows.
The daemon-host file forms `show config dump`, `fmt`, `migrate`, `set`,
`activate`, `deactivate` and `replace` also declare `NotReadOnly`. Their
complete answers can carry usable credentials, including reversible `$9$`
values, even though they do not change the source file. The dispatcher requires
edit authorization before resolving or reading the filename. Selecting a
preview or stripped form does not change that command's authorization.
Caller-supplied forms still inspect the caller's own bytes under read
authorization. `show config source` remains a read-authorized view with parsed
secrets masked; it refuses an unparseable host file instead of returning raw
private bytes.
<!-- source: internal/component/config/storage/cli/register.go -- show data cat NotReadOnly -->
<!-- source: internal/component/config/cli/register.go -- show config cat NotReadOnly -->

The handler learns which route called it from `ValidatedArgs.Route()`:
`command.RouteLocal` on `ServeLocal` and the plain `ze <verb>` handler,
`command.RouteRemote` when the daemon runs it (`command.AnswerRemote`).
Only the command package marks a route. `Route.CallerLocal()` is true for
`RouteLocal` alone, so the zero value, `RouteUnspecified`, is refused the
caller-only forms the same way the remote route is. `show bgp decode` and
`show bgp encode` refuse a standard-input form and a decoder program named by
path unless the route is local, and a help page is drawn with colors only on
the local route.

A handler whose work takes time reads `ValidatedArgs.Context()` and stops when
it is done. The dispatcher hands each daemon-route call the request's context
(`ValidatedArgs.WithContext`, set in `localDataHandler`), so a caller that goes
away stops the work. A local route sets none, and `Context()` then answers
`context.Background()`: the work lives as long as the operator's own process.
`request support archive` checks it before each module. `show plugin
declarations config` starts programs in process groups of their own, which a
terminal interrupt does not reach, so on the local route it ends its context on
an interrupt and the running program stops with the command.

A `blob` answer to a caller in another process is bounded by
`command.BlobRemoteOctetsMax` (8 MiB), because the daemon route carries the
whole answer in one response. A command that would answer more refuses with
the size and the local command that reads the bytes on the host holding them:
`show data cat` does so for a large store value, and `request support archive`
refuses to store an archive it could not hand back.

A command that produces a file names it differently on each route, by design:
the local route writes it under a directory its caller names, and the daemon
keeps it in its store under a key `show data cat` reads. Its registration says
so with `registry.Meta.Artifact`: the words that give the local route a
directory (`LocalArgs`), the answer field naming the path locally
(`LocalField`) and the key on the daemon (`DaemonField`), and the fields that
differ between any two runs (`Volatile`). `request support archive` declares
it, and `TestLocalCommandDaemonMatchesLocal` (`cmd/ze/hub`) reads it to
compare the two routes' documents field by field, with no command named in
the test. Both routes answer the same typed manifest (`support.SupportManifest`),
so a pipe reads its fields on either one; the `ze request support archive`
spelling draws it through its registered renderer (`support.Render`) as the
archive's path on one line, or under `--json` as the indented manifest.

A path argument on the daemon route names a file on the daemon's host, read
with the daemon's identity, and the authorizer judges command text with no
notion of a filesystem location. So every handler that reads a file its
caller names asks `command.CallerPath` for the path to read: on the local
route the path comes back unchanged, `-` included, and on every other route
`-` is refused, and a named path is read only when, made absolute and with
every symbolic link resolved, it lies inside one of the directories the daemon
already reads configuration from: the user's `ze` directory under
`XDG_CONFIG_HOME`, else `~/.config/ze`, and the store's directory, which
`internal/component/config/cli` registers with
`command.RegisterCallerPathDirs`. The working directory, which `show config
list` also scans, is not one of them on the daemon route: the daemon's is
wherever it was started, a place no configuration rule names and a remote
caller cannot see, so a file there is refused remotely and read locally,
where the working directory is the operator's own. A relative path is still
made absolute against the daemon's working directory before it is judged.
The filesystem root never counts as one. A path
outside them, a `..` that climbs out, a link that points out and a missing
file are refused alike, so the refusal says nothing about files outside the
directories, and it names the local `ze` command that reads any file. A file
inside them that is one of the configuration store's own entries (the live
tree under `database/`, its lock, a replaced tree or blob, a stage) is refused
too, with the reason: those files carry every stored value, the HTTPS private
key and the password hashes included, and a remote caller reads a stored value
only with `show data cat | limit key <key>`, which is edit-authorized. The registration
names that test (`callerPathWithheld`, which asks
`storage.StoreOwnedPath`), so the command layer still knows no location. The
commands that read through it are `show config dump`, `validation`, `diff`,
`history` (whose store is opened beside the resolved file, so a link placed
outside the directories cannot choose the store), `graph` and `fmt`,
`show plugin declarations config` and `show bgp decode pcap`.
`CallerPath` owns a complete operator refusal for every rejected path. Its
final fix is the local invocation, with each word quoted and private credential
or `content` operands masked before presentation; adapters retain that refusal.
`show config fmt -w` rewrites its file, so it is refused on the daemon route
whatever the path.

The dispatcher refuses a flag-shaped token before any handler runs, because a
flag is read only by the client. When the command also has a local-data
handler, the refusal names the local `ze` command to run instead. A
daemon-only command, one with no local-data handler at its path, takes no
flag anywhere, and the daemon cannot tell which words after the flag were
meant as its value, so it cannot state the line without it truthfully: that
refusal's fix is the command's help, `show command help "<path>"`, which lists
the words and pipe operations the command takes. A flag that
selects what is answered is declared as a YANG leaf so every surface can send
it: `show config dump strip-private` asks for what `--strip-private` asks for.
The same holds for `show config fmt check` and `diff` (`--check`, `--diff`),
`show yang tree commands` and `config`, `show yang completion min-prefix`,
and `show yang doc list` and `command` (`--list`, and the command words). A
keyword given beside the flag that makes the same choice is refused rather
than resolved by a silent winner. The file such a command reads is a leaf
too, typed by position or by name: `show config dump`, `fmt`, `graph` and
`validation` declare `file`, and `show config diff` declares `from` and `to`,
so `show config diff from a.conf to b.conf` compares what `show config diff
a.conf b.conf` compares, and a second file typed after `show config dump` is a
word left over, refused before the handler runs.
<!-- source: internal/component/config/cli/config_data.go -- fileLeafTokens, diffLeafTokens -->
<!-- source: internal/plugins/config-cli/yang/ze-config-cli-cmd.yang -- leaf from -->


A daemon-served command that parses a caller's config file reads it with
`config.ReadConfig` or the bare parser, never `config.LoadConfig`, because
`LoadConfig` publishes the file's `environment { }` block into the process
that runs it: on the daemon route a read would change the daemon's log and env
settings. `show plugin declarations config`, `ze doctor`, the support report
and the crash-capture readiness check read through `ReadConfig`, and the
config commands above go through the parser alone. Ze's config grammar has no
include statement, so the confined file is the only file a parse reads.
<!-- source: internal/component/command/caller_path.go -- CallerPath, RegisterCallerPathDirs, confinedDirs -->
<!-- source: internal/component/config/cli/register.go -- callerPathDirs, callerPathWithheld -->
<!-- source: internal/component/config/storage/backup.go -- StoreOwnedPath, storeOwnedName -->
<!-- source: internal/component/config/cli/cmd_list.go -- configSearchDirs -->
<!-- source: internal/component/config/loader.go -- LoadConfig, ReadConfig, loadConfig -->
<!-- source: internal/component/config/yang/cli/yang_data.go -- dataTree, dataCompletion, dataDoc, leafAndFlagRefusal -->
<!-- source: internal/component/plugin/dispatch/command.go -- flagRefusal -->
<!-- source: internal/component/plugin/dispatch/local_bridge.go -- loadLocalData, localDataHandler, localAnswerResponse -->
<!-- source: internal/component/plugin/types.go -- Response, WarningText -->
<!-- source: internal/component/ssh/answer.go -- writeExecWarnings -->
<!-- source: internal/component/cli/sshclient/answer.go -- ExecCommandStream -->
<!-- source: internal/component/mcp/tools.go -- answerResult -->
<!-- source: internal/component/plugin/dispatch/command.go -- LoadBuiltins, loadBuiltinsWithAliases, IsReadOnlyPath -->
<!-- source: internal/component/command/route.go -- Route, CallerLocal, AnswerRemote, WithContext, Context -->
<!-- source: internal/component/command/blob.go -- BlobRemoteOctetsMax -->
<!-- source: internal/component/command/registry/registry.go -- Meta -->
<!-- source: internal/component/plugin/register.go -- show plugin declarations config registration -->

This differs from the offline fallback above: a fallback is a second answer for
a command the daemon normally serves, tried only after the connection fails. A
local-data command is one handler behind both routes. It registers no RPC on
the wire-method dispatcher, and therefore owes no `wire-methods.snapshot` row.

`internal/component/plugin/register.go` serves one of them, and it is the
template: `show plugin list` answers which plugins this binary carries and what
each plugin's own `init()` recorded about its setup. It is owned by the package
that owns the registry it reads, so removing the plugin host removes the
command with it.
<!-- source: internal/component/plugin/register.go -- dataPlugins, pluginRows -->
<!-- source: internal/component/command/local_data.go -- RenderLocalAnswer -->

`show fleet | status` (`internal/component/managed`) is one handler behind both
routes that still asks the daemon first, as `ze doctor` does. Its answer is
where a managed device stands with its hub. Most of that is in the store, which
any `ze` process reads: the managed flag, the hub the configuration declares,
the baseline (`meta/managed/base-version`) and the hash of the active
configuration. The state of the hub client lives only in a running daemon. So
on the local route (`ValidatedArgs.Route().CallerLocal()`) the handler sends
`show fleet | status` to the daemon over SSH and answers the document the daemon
gave. When no daemon answers, it reads the store and marks the answer
`daemon-answered` false, with `no-daemon` in the client fields. On the daemon
route the same handler reads the store, fills the client fields from the owner
of the daemon's hub client (`managed.FleetTarget`, which the hub installs on a
managed start; with none the client is `not-started`), among them `held-by-hub`
and `revert-offered`, which the client reports from each fetch answer its hub
gave (`managed.ClientConfig.OnHubAnswer`, `not-fetched` before the first), marks the answer
`daemon-answered` true, and asks nobody. That mark is also how the local route recognizes a
daemon's document: a reply of another shape, or one a store alone produced, is
no answer. It registers no RPC, so it holds no `wire-methods.snapshot` row.
<!-- source: internal/component/managed/cmd_fleet.go -- answerFleetStatusWith, storeFleetStatus, askDaemonOverSSH, decodeDaemonFleetStatus, daemonClientReport, FleetTarget -->
<!-- source: internal/component/managed/register.go -- show fleet | status registration -->
<!-- source: internal/component/managed/yang/ze-managed-cmd.yang -- container fleet -->

`show fleet divergence list` and `show fleet divergence | limit name <client>`
(`internal/component/managed`) answer the same way, for the copies a hub keeps
of the configurations its holding clients run
(`meta/config/client-<name>.conf/held`, `pluginserver.ReadHeldRecord`). Every
fact but one is in the store. The one is whether a server block declares the
client, which the running managed server knows (`DivergenceTarget.ServesClient`).
So the local route sends the line to the daemon over SSH and answers the
daemon's document, decoded strictly; when none answers, it reads the store and
the server blocks of the hub's stored configuration (`servedClientNames`, the
rule the hub's `doctor-managed-client-diverged` check uses). The show of one
client answers the whole-tree diff of `infra.DiffConfigs`, secret-masked, and
no configuration text; an entry has `secret-changed` when a secret inside a
template changed and the masked values do not show it. A configuration the hub
cannot parse leaves the diff unavailable with the reason, and the rest of the
answer holds. Both are also
registered as builtins, `ze-managed:fleet-divergence-list` and
`ze-managed:fleet-divergence-show`, over the same readers
(`pluginserver.AnswerLocalData`), as `show doctor` is, and each holds a
`wire-methods.snapshot` row. The builtin is what knows the caller, so the
daemon answers for the devices `ResolveFleetDeviceScope` allows it. The show
declares the `limit` pipe operation (`Keys: []string{"name"}`).
<!-- source: internal/component/managed/cmd_divergence_show.go -- answerDivergenceListWith, answerDivergenceShowWith, divergenceShowLimitName, storeDivergence, storedServedClients, daemonServedClients, decodeDivergence, divergenceChanges, handleDivergenceList, handleDivergenceShow -->
<!-- source: internal/component/managed/register.go -- show fleet divergence list and show fleet divergence registration -->

`update fleet divergence name <client> adopt version <hash>` changes what the
hub serves, so its daemon form is the RPC `ze-managed:fleet-divergence-adopt`
with the audit action `fleet-divergence-adopt`. It acts on the store handle
the daemon owns, reached through the `DivergenceTarget` the hub installs once
its managed server serves; a daemon with none refuses. The local route opens
the store as its writer: while a daemon owns it (`storage.ErrBusy`) the line
goes to that daemon through `daemonroute`, and the answer is decoded and
checked to name the client; with the store free it refuses with `ze start` as
the fix, because the audit action is recorded only by the running hub's
dispatcher. The daemon runs one producer, `adoptHeld`, which holds the writer lock of `client-<name>.conf` across the
hash check, `storage.CommitConfigWithGuard` and the removal of the record.
Adopt and revert judge the client through `DivergenceTarget.servesVisible`, so
a device the caller may not read is refused as an undeclared client.
<!-- source: internal/component/managed/cmd_divergence.go -- handleDivergenceAdopt, adoptLocal, adoptThroughDaemon, adoptDaemonRefusal, adoptHeld -->
<!-- source: internal/component/managed/register.go -- ze-managed:fleet-divergence-adopt registration -->

`request fleet divergence name <client> revert version <hash> hub-version
<hash>` changes what the hub offers a holding client, so its daemon form is the RPC
`ze-managed:fleet-divergence-revert` with the audit action
`fleet-divergence-revert`, over the same `DivergenceTarget`. `revertHeld`
holds the writer lock of `client-<name>.conf` across the device hash check,
the check that the configuration the hub serves the client still hashes to
the `hub-version` given, and the write of the record carrying the decision (`HeldRecord.WithRevert`,
`WriteHeldRecordWithGuard`); the handler then calls
`DivergenceTarget.NotifyConfigChanged`, because the decision writes no
configuration the store's write observer would report. The local route sends
the line to the daemon that owns the store as adopt does; with the store free
it refuses with `ze start` as the fix, because the audit action is recorded
only by the running hub's dispatcher.
<!-- source: internal/component/managed/cmd_divergence.go -- handleDivergenceRevert, revertLocal, revertThroughDaemon, revertDaemonRefusal, revertHeld -->
<!-- source: internal/component/managed/hub/managed_held.go -- RevertDecision, WriteHeldRecordWithGuard -->
<!-- source: internal/component/managed/register.go -- ze-managed:fleet-divergence-revert registration -->

#### Local commands already served by the daemon under the same path

A few local registrations share their path with a daemon RPC the owner
registered itself. The two routes call one producer, so they cannot drift:

| Command | Producer | Local route | Daemon route |
|---------|----------|-------------|--------------|
| `doctor` (daemon path `show doctor`) | `doctor.Answer` | the local-data handler `ze doctor` runs: it asks the running daemon's `show doctor` over SSH and draws that answer, and only when no daemon answers runs the checks in the caller's process, with no plugin check, plus a `doctor-runtime-not-checked` warning (`docs/architecture/doctor-and-health-checks.md`) | `HandleDoctor`, the RPC for `ze-doctor:show-doctor`, adding the runtime-phase checks and the doctor checks of the plugins the daemon runs |
| `show ping` | `pingResults` | `showPingLocal` prints it | `handleShowPing` |
| `show traceroute` | `tracerouteResults` | `showTracerouteLocal` prints it | `handleTraceroute` |
| `show interface` | `iface.ShowInterfaceQuery`: `NewShowInterfaceQuery` judges the pipe operations (`\| limit name`, `\| limit type`, the views `\| summary`, `\| status`, `\| errors`, `\| counters`, and `\| extensive` or `\| recursive`) and `Answer` reads `iface.ListInterfaces` or `iface.GetInterface` and projects the view | `showInterfaceLocal` takes the name from `\| limit name` and the view from its pipe, as the judgment hands them for a word typed after the command (`ze show interface eth0`, `ze show interface errors`); it answers the payload as data (`command.MustRegisterLocalAnswer`), which the route renders through the chain typed after the command (`ze show interface '\|' json`, or `ze show interface json`) and otherwise through `command.RenderLocalAnswer`. A flag the command does not declare is refused by name by the local route before the handler runs (`command.RefuseUndeclaredFlags`), with the command's help as the fix | `handleShowInterface` answers the same payload as data, and first loads the default interface backend when none is loaded, whatever the config says (`ensureShowBackend`), so both routes read the host |
| `show version` | `showVersionPayload` (`internal/component/cmd/show/version.go`): the release line `zeversion.Short` under `version` and, when the declared view `\| extensive` is among the pipe operations, the build details `zeversion.BuildIdentity` as fields under `build` (`release`, `build-date`, `commit`, `modified`, `vcs-time`, `go`, `os`, `arch`, `cgo`, `image`, the keys `show system diagnostics` uses, and `programs`, one line for each separate program its owner registered with `zeversion.RegisterProgram`, such as `vpp`). The text drawing registered for the `{version, build}` answer (`drawShowVersionExtensive`, `command.MustRegisterEnvelopeTextRenderer`) prints the lines `zeversion.DrawExtended` writes for the payload it receives, laid out under the `version` label as before, so `\| text` reads as it did and `\| json` gives the fields | `showVersionLocal` answers that payload as data (`command.MustRegisterLocalAnswerMeta`), rendered through the chain typed after the command (`ze show version '\|' extensive`, or the one-word view `ze show version extensive`) and otherwise through `command.RenderLocalAnswer`. The local route refuses every flag but a help request before the handler runs (`command.RefuseUndeclaredFlags`): `show version` declares none, so a flag is refused with its help as the fix. The roots `ze version [--extended]` and `ze --version` print `zeversion.Answer` through `printVersion`: the same release line, and the build details through the same formatter (`zeversion.Extended` is `DrawExtended` over the running binary's `BuildIdentity`) | `handleShowVersion` answers the same payload; the dispatcher refuses a flag before it runs (`flagRefusal`) |
| `show version list` | `listInstalledVersions` (with appliance/fallback default in `internal/component/cmd/show/version_list.go`) | `showVersionListLocal` renders `plugin.Map{"versions": rows}` through `command.RenderLocalAnswer` (`ShapeTab`, columns `release`, `latest`, `selected`, `daemon-running`, `owner`, `path`) | `handleShowVersionList` (`ze-cmd:show-version-list`) returns the same `plugin.Map{"versions": rows}` payload so `\| json` and `\| table` match across local and daemon surfaces |
| `create agent skill`, `show agent skill`, `delete agent skill` | `agentPlan`, the skills plugin's plan producer: per harness, the stub and, in its local form, the hook item, at the default paths relative to the home directory | `createAgentSkillLocal`, `showAgentSkillLocal`, `deleteAgentSkillLocal` (`localAnswer`): they resolve the caller's own harness directories and write, inspect or remove each item of the local form | `handleCreateAgentSkill`, `handleShowAgentSkill`, `handleDeleteAgentSkill` (`remoteAnswer`), the RPCs for `ze-skills:create-agent-skill` and its siblings: they call no file or environment function and answer the remote form, every row `not-inspected`, with the stub a remote agent places |
| `request fleet disable`, `request fleet enable` | `storeManagedFlag`, the one writer of the managed flag for both commands, and for a rejoin `requireDeclaredHub`, which refuses a configuration that names no hub | `requestFleetDisableLocal`, `requestFleetEnableLocal` (`changeFleetLocal`): with the store free they open it as its writer and store the flag (`disableStopped`, `enableStopped`); while a daemon owns the store they send the same line to that daemon (`daemonroute.Send`) and print its answer | `handleFleetDisable`, `handleFleetEnable`, the RPCs for `ze-managed:fleet-disable` and `ze-managed:fleet-enable`, each recording the `data-key-change` audit action: they store the flag through the daemon's own store handle, then stop or start the daemon's hub client through `managed.FleetTarget` (`disableOnDaemon`, `enableOnDaemon`). A daemon that started unmanaged installs no target and changes the flag alone |
| `show agent context` | `sharedContextFacts`, the skills plugin's context producer | `showAgentContextLocal` adds the bounded dial and the config directory | `handleShowAgentContext`, the RPC for `ze-skills:show-agent-context`, answers the shared facts with no path and no dial |
| `monitor ping`, `monitor traceroute` | `NewPingSession`, `NewTracerouteSession` | the local loop prints each result | the `ze cli` view and the hub's SSH session factory inject the producer itself as the view factory; SSH exec and `ze cli -c` stream from the same producer (`streamMonitorPing`, `streamMonitorTraceroute`), and the one-shot RPC answers a sample of it: `handleMonitorPing` the rows of a bounded run, `handleMonitorTraceroute` one probe round |

The bridge leaves such a path to its builtin: when the YANG node's own RPC is
registered as a builtin, the local-data handler on that path is the command's
no-daemon route (`loadLocalData`). `doctor` is local-data because its answer
is about the host it runs on, whichever host that is. `show ping` and `show
traceroute` stay plain local commands, because `ze cli -c` answers a
local-data command in its own process before it asks the daemon, and a ping
asked through `ze cli` is sent from the router; `show interface` and `show
version` stay plain local for the same reason, since each describes the
daemon's host or binary. An interactive `ze cli` session never answers operational commands in the
client's process: it connects over the `ze-cli` SSH subsystem
(`localclient.RunLocalInteractiveSession`) and dispatches every typed line to the
daemon (`cmd.exec` / `stream.open`), while `ze ssh` opens a server-hosted SSH
PTY (`sshclient.RunInteractiveWithAI`). The agent setup commands are plain local
because a person sets their agent up at a shell, where the handler reaches
their home; `ze cli` is the router's CLI, so every form of it gets the
daemon's answer. The two fleet commands are plain local for the same reason:
`ze cli` asks the daemon, which owns the hub client, and only `ze request
fleet ...` at a shell writes the store itself, when no daemon holds it.
`doctor config <file>` is confined on the
daemon route like every other caller path (`command.CallerPath`).
<!-- source: internal/component/doctor/answer.go -- Answer, answerLocal, renderDoctor -->
<!-- source: internal/core/version/version.go -- Answer, Extended, DrawExtended, BuildIdentity -->
<!-- source: internal/component/cmd/show/version.go -- showVersionPayload, drawShowVersionExtensive -->
<!-- source: internal/component/iface/cli/show_interface_local.go -- showInterfaceLocal -->
<!-- source: internal/component/iface/show_interface.go -- NewShowInterfaceQuery, ShowInterfaceQuery.Answer -->
<!-- source: internal/component/cli/client/main.go -- injectViewFactories -->
<!-- source: internal/component/doctor/cmd/show.go -- HandleDoctor, collectDoctorChecksFrom -->
<!-- source: internal/component/plugin/dispatch/local_bridge.go -- loadLocalData, AnswerLocalData -->
<!-- source: internal/component/ping/cmd/ping.go -- pingResults, handleShowPing -->
<!-- source: internal/component/traceroute/cmd/traceroute.go -- tracerouteResults, handleTraceroute -->
<!-- source: internal/plugins/skills/agent_skill.go -- agentPlan, createAgentSkillLocal, handleCreateAgentSkill -->
<!-- source: internal/plugins/skills/agent_context.go -- showAgentContextLocal, handleShowAgentContext -->
<!-- source: internal/plugins/skills/register.go -- agent setup registrations -->
<!-- source: internal/component/managed/cmd_fleet.go -- changeFleetLocal, changeFleetThroughDaemon, handleFleetDisable, handleFleetEnable, storeManagedFlag -->
<!-- source: internal/component/managed/register.go -- request fleet disable and enable registration -->
<!-- source: internal/component/cli/sshclient/terminal.go -- RunInteractive, RunInteractiveWithAI -->
<!-- source: internal/component/cli/localclient/local_session.go -- RunLocalInteractiveSession -->
<!-- source: internal/component/cli/client/main.go -- runLocalInteractiveSession, runSSHInteractiveSession, execute -->
<!-- source: internal/component/ping/cmd/monitor.go -- handleMonitorPing, streamMonitorPing -->
<!-- source: internal/component/traceroute/cmd/monitor.go -- handleMonitorTraceroute, streamMonitorTraceroute -->

#### Which surfaces offer a command

One predicate, `command.AnswerSurface`, answers for a command and a surface
whether the surface must offer it, must not, or offers it with a qualifier,
and why. It reads only the registration: its kind, and the hidden, streaming,
streaming-only, TUI-only and daemon-path declarations. Each surface producer asks it, and
`TestEveryCommandOnEverySurface` (`cmd/ze/hub`) asks each producer and fails a
gap or an offer the predicate refuses, naming the command, the surface, the
kind and the expected answer.

| Registration | SSH, browser CLI completion, `ze cli` | Shell completion (`ze <verb>`) | Web admin, MCP, REST, gRPC |
|--------------|---------------|--------------------------------|--------------------------------------------|
| Hidden (`ze:hidden true` on the command or an ancestor, for a plugin command as for any other) | Not offered | Not offered | Not offered. It still runs when typed in full, save a protocol provider's hidden command, which an operator is refused ("Per-command declarations: what a command says about itself") |
| Builtin RPC, local, local-data | Offered | Offered | Offered: the daemon serves each through its handler |
| Local or local-data at an offline root, with a declared daemon path | Not offered: the daemon path is, as its own registration (only `ze cli -c` still answers local-data in its own process) | Offered | Not offered: the daemon path is, as its own registration |
| Plugin command (Stage 1 declaration) of an external plugin: the path of a `ze:command` node in a module the plugin brings (Stage 1 refuses a command that is no node path, `commands-are-nodes`), which the shipped schema does not hold. Each command a compiled-in plugin declares is the path of a shipped `ze:command` node (`TestEveryPluginCommandIsItsNodePath`), so its builtin registration classifies it | Offered | Not offered: no plugin runs in the shell's process | Offered |
| Streaming (`RegisterStreamingHandler`) | Offered as a stream | Offered as a stream | By its one-shot declaration: `OneShotSample` offered, `OneShotStreamingOnly` not ("One-shot answer of a streaming command") |
| Interactive (`RegisterInteractiveHandler`) | Offered as a live session (`OfferInteractive`) on SSH and `ze cli` | Runs its derived bounded one-shot form (`OfferMust`) | gRPC holds a live session (`OfferInteractive`); REST, MCP, web admin and web completion run the derived bounded one-shot form (`OfferMust`) |
| A live view with no RPC | Offered as TUI-only, when `cli.RegisterView` declares it | Not offered | Not offered. An undeclared one fails the check. No view is TUI-only today |

The producers that ask it: the SSH and web admin trees, the web terminal
completer, `buildCommandMeta` (the MCP, REST and gRPC list) and the `ze cli`
tree. `command-completion.md` names each one.
<!-- source: internal/component/command/surface.go -- AnswerSurface, answerOfflineRoot, answerView, ListedOnDaemonSurfaces, OffersCommand -->
<!-- source: internal/component/plugin/dispatch/provider_forward.go -- hiddenProviderRefusal -->
<!-- source: cmd/ze/hub/surface_parity_test.go -- TestEveryCommandOnEverySurface -->
<!-- source: internal/component/plugin/server/grammar_audit_test.go -- TestEveryPluginCommandIsItsNodePath -->

---

## Operational Report Bus (ze-cmd:show-warnings, ze-cmd:show-errors)

The report bus is a single in-process place for Ze subsystems to push
operator-visible issues. Any subsystem (BGP, config, interface, plugins)
can call `report.RaiseWarning` / `report.RaiseError` / `report.ClearWarning`,
and operators query the aggregate via two RPCs.

<!-- source: internal/core/report/report.go -- package godoc -->

### Severity contract

| Severity | Lifecycle | Storage | Cleared by |
|----------|-----------|---------|------------|
| `warning` | State-based. Condition is currently problematic. | Deduped map on `(Source, Code, Subject)`. Bounded by `warningCap` (default 1024, max 10000). Oldest-by-Updated evicted at cap. | `ClearWarning(source, code, subject)`, `ClearSource(source)`, or implicit eviction. |
| `error` | Event-based. Something already happened. | Ring buffer of `errorCap` events (default 256, max 10000). Oldest evicted on overflow. | Never; ring buffer aging only. |

Producers MUST pick the right severity. The bus does not auto-promote.
"Did anything actually fail or behave unexpectedly?" Yes -> error.
No, but it might soon -> warning.

<!-- source: internal/core/report/report.go -- Severity, RaiseWarning, RaiseError, ClearWarning, ClearSource -->

### Push API (for subsystems)

Subsystems import `internal/core/report` and call:

| Function | Purpose |
|----------|---------|
| `RaiseWarning(source, code, subject, message string, detail ...map[string]any)` | Add or refresh an active warning. Deduplicated. |
| `ClearWarning(source, code, subject string)` | Remove an active warning. No-op if missing. |
| `ClearSource(source string)` | Remove all active warnings for one source (shutdown cleanup). |
| `RaiseError(source, code, subject, message string, detail ...map[string]any)` | Append an error event to the ring buffer. No dedup. |
| `RaiseWarningFix(source, code, subject, message, fix string, detail ...map[string]any)`, `RaiseErrorFix(...)` | The same, carrying the command that fixes the subject in `Issue.Fix`; a re-raised warning refreshes it. `show doctor` shows it as the event's fix line. |
| `Warnings() []Issue` | Snapshot of all active warnings, most-recently-updated first. Consumed by ze-cmd:show-warnings handler. |
| `Errors(limit int) []Issue` | Recent N error events, newest first. limit 0 or negative returns all retained. Consumed by ze-cmd:show-errors handler. |

Empty or oversized fields (Source/Code > 64 bytes, Subject > 256, Message > 1024,
Detail > 16 keys, Fix > 256 bytes) are rejected at the boundary with a debug
log, protecting the bus from buggy or malicious producers.

<!-- source: internal/core/report/report.go -- validFields, RaiseWarning, RaiseError, RaiseWarningFix, RaiseErrorFix, ClearWarning, ClearSource, Warnings, Errors -->

### Query RPCs

For `ze-bgp:show-policy-test`, `action` describes the external per-peer policy
stage and its final, not the full protocol pipeline. A named in-process check
has a trace entry with `action: "not-evaluated"` and empty `text-after`; no
filter-update RPC was made for it. Selecting such a check as a single-filter
override is refused with instructions to test it on the peer session. A
plugin filter on a policy that compiled no library chain is never called: its
trace entry has `action: "reject"` and an `error` saying the chain is not
compiled, and the route is rejected, as the session fails it closed.
`text-before`, `text-after` and each entry's `text-after` are read from the
wire UPDATE (the pasted one, or the one the chain built) by a display-only
renderer that no filter is sent, and `changed-attrs` names the attributes
whose shown value differs between the two.
<!-- source: internal/component/bgp/reactor/policy_dryrun.go -- traceUncompiledChain, PolicyDryRun -->
<!-- source: internal/component/bgp/reactor/policy_dryrun_display.go -- routeDisplay, displayUpdate, routeDisplay.changed -->

A chain with a library member (an in-process filter instance) runs in the
dry-run as it runs live, through the same chain, display only: no failure is
counted or logged. Its plugin members are reached through the chain, and no
filter-update is sent for a library member. Each member's trace entry has
`action` accept, modify, reject or withdraw, `delta` the sets a passing member asked as
text (`local-preference 200`), `error` why a failed member failed (its
on-error decided the action), and `text-after` the UPDATE as the chain
rewrote it up to that member (after a failed-open member, the earlier
members' changes only), built the way the result's is; a rejecting or
withdrawing member's entry carries none. A plugin member that rewrote the
whole UPDATE body (a raw answer) is a modify with no `delta`, and its
`text-after` is the body it answered, though the policy's final still
decides whether the route keeps it. The result's `text-after`
is the rewritten UPDATE. A single-filter override on such a chain runs that one
member through the chain, display only, under the policy's final; a name
the chain does not hold is
refused as not in the peer's chain. The reported `policy` stays the whole
chain the live session runs.
<!-- source: internal/component/bgp/reactor/policy_dryrun_library.go -- traceLibraryChain, libraryTraceEntry, libraryTraceText, libraryRewriteText, libraryMember -->
<!-- source: internal/component/bgp/policychain/trace.go -- Chain.Trace, Chain.Only, MemberTrace.Apply, Sets.AppendText, TraceRewrite -->

An unresolved remote AS returns `action: "undetermined"` with a `reason` telling
the operator to wait for establishment and repeat `show policy test`. No filter
executes, including a single-filter override. Trace, input and resulting text
are empty, and no changed attributes or wire changes are returned. Once the
remote AS is known, `reason` appears when an explicit role's absent-policy
default applies or the displayed UPDATE has a decoding or rendering limitation.
For example, if a malformed `AS4_PATH` is discarded, `reason` identifies the
discard and says that the display shows the encoded `AS_PATH`.
An absent EBGP direction uses the RFC 8212 rejecting final.
Every result carries `policy`, the simulated class's effective policy in the shape
`show policy chain` uses for one direction (canonical filter strings, `final`,
`final-source`), so the verdict for this UPDATE stays distinct from the final the
session applies. `policy` is omitted only when that simulated class has no
final on IBGP and there are no automatic filters.

The export-only `route-kind learned|local` keyword selects a read-only
simulation; omission means `learned`. Import refuses it, and unknown values
are refused. The result names `simulated-route-kind`; this choice never
authorizes live output. An absent internal ordinary export policy reports
`final: reject` with `final-source: learned-export-policy` for a learned
simulation. A resolved explicit dissemination role retains its existing
default for either class, reported with `role-default: true` when the policy
is absent. Configured policies retain their configured final. External
sessions retain RFC 8212 for both classes.

After resolving one peer, the handler passes its nonzero stable peer owner to
the dry-run interface. The adapter captures that peer's policy, role and facts
under its lock. A removed owner is refused, even if another peer has the same
address; neither zero nor an address lookup substitutes a different peer.
<!-- source: internal/component/bgp/reactor/policy_dryrun.go -- PolicyDryRun -->

| WireMethod | Handler | Response shape |
|------------|---------|----------------|
| `ze-cmd:show-warnings` | `handleShowWarnings` in `internal/component/cmd/show/show.go` | `{"warnings": [Issue, ...], "count": N}` |
| `ze-cmd:show-errors` | `handleShowErrors` in `internal/component/cmd/show/show.go` | `{"errors": [Issue, ...], "count": N}` |
| `ze-traffic:show-traffic` | `handleShowTraffic` in `internal/component/traffic/cmd/traffic.go` | Summary `{"interfaces": [{"interface", "qdisc", "handle", "rate-bps", "class-count", "filter-count", optional flat "bytes"/"packets"/"qlen"/"backlog"/"drops"/"overlimits"/"requeues"}, ...], "count": N}` or single interface detail `{"interface", "qdisc", "handle", "rate-bps", "class-count", "default-class", optional "stats": {...}, "classes": [{"name", "handle", "rate-bps", "ceil-bps", "priority", optional "stats": {...}}, ...]}`. Stats omitted on backends without queue telemetry (VPP). Works on Linux even without `traffic { control { } }` via the read-only `kernel` `QdiscReader` <!-- source: internal/component/traffic/cmd/traffic.go -- handleShowTraffic, buildTrafficDetail, buildTrafficSummaryRow --> |
| `ze-mtu:show-mtu` | `handleShowMTU` in `internal/component/mtu/cmd/mtu.go` | one document: `status`, `measurements` (rows of `target`, `label`, `outcome`, `path-mtu`, `method`, `probes`, `lossy`, `prober`, `peer` (the confirming IKE peer), `exchanges`, `ike-confirmed`, `ike-declined`, `caveats`, `cached-path-mtu`), `tunnels` (IPsec, GRE, GRETap, IP6GRE, IP6GRETap, VXLAN, WireGuard, IPIP, SIT, IP6Tnl, and IPIP6 rows of `kind`, `peer`, `remote`, `interface`, `overhead`, `mode`, `encapsulation`, `outbound-encapsulation`, `transform`, `path-mtu`, `assumed`, `current-mtu`, `ceiling`, `recommended`, `mss`, `verdict`, `octets`, `sized`, `reason`), `commands`, `notes`, `caveats`. Includes `inventory`, `verdict`, `reference` on a default run, `underlay` once read, and `tcp-mtu-probing` once read. Keys and presence rules: `docs/architecture/diagnostics/path-mtu.md` |
| `ze-static:show-rib` | `forwardShowRIBProvider` in `internal/plugins/static/cmd_show.go` | Hidden: the `static` provider of `show rib`, reached only through provider forwarding of `show rib static`; the `show rib` routes envelope of every static route (main table, named tables, network instances, skipped), `table` naming the table or the instance, `\| skipped` keeping the skipped ones (proxy to static plugin) |
| `ze-connected:show-rib` | `forwardShowRIBProvider` in `internal/plugins/connected/register_rpc.go` | Hidden: the `connected` provider of `show rib`, reached only through provider forwarding of `show rib connected`; the `show rib` routes envelope of every connected prefix, one row per covering address (proxy to connected plugin) |
| `ze-networkinstance:show-instance` | `forwardShowNetworkInstance` in `internal/plugins/networkinstance/cmd_show.go` | JSON array of network instances, `{"name", "table-id", "state", "interfaces"}`. `interfaces` is always an array, and for `default` it holds each configured interface that no named instance has. A named instance has one row too: its `interfaces` are the members the kernel has, and `state` is `active`, or `failed` when its device is missing or has another table. The network-instance plugin answers when it runs; a config with no `network` block does not start it, and the handler then answers the row of `default` itself from the running config. When the plugin does not run and the running config names an instance, the command is refused. A daemon that holds no running config refuses. `ze start --web-only` runs no router, so it answers `default` with no interface |
| `ze-policyroute:show-policy-routes` | `forwardShowPolicyRoutes` in `internal/plugins/policyroute/cmd_show.go` | JSON array of PBR policy routes (proxy to policyroute plugin) |
| `ze-bgp:show-policy-chain` | `handleShowPolicyChain` in `internal/component/bgp/plugins/cmd/policy/handler.go` | `{"chains": [{"peer": "...", "name": "...", "import": {"filters": [{"name": "...", "canonical": "..."}], "final": "accept"}, "export": {"filters": null, "final": "reject"}}]}` shows effective policies with the direction's effective `final`: the configured final; `reject` with `"final-source": "rfc8212"` for an EBGP direction with no policy (RFC 8212 Section 3); `undetermined` for an absent direction on a dynamic peer not yet established. An IBGP direction with no policy has no `final`, and is omitted when it has no automatic filters. <!-- source: internal/component/bgp/plugins/cmd/policy/handler.go -- policyChain, handleShowPolicyChain --> <!-- source: internal/component/bgp/reactor/reactor_api.go -- policyInfo --> |
| `ze-bgp:show-policy-test` | `handleShowPolicyTest` in `internal/component/bgp/plugins/cmd/policy/handler.go` | `{"direction": "...", "peer": "...", "action": "accept\|reject\|modify\|undetermined", "trace": [PolicyTraceEntry], "text-before": "...", "text-after": "...", "changed-attrs": [...], "wire-changes": ["AS_PATH set", ...], "policy": {"filters": [...], "final": "reject", "final-source": "rfc8212"}}` reports a read-only policy dry-run. The action includes the effective final decision, including after a raw rewrite. `reason` is present for an unresolved remote AS. <!-- source: internal/component/bgp/reactor/policy_dryrun.go -- PolicyDryRun, traceUncompiledChain --> |
| `ze-bgp:show-bmp` | `forwardShowBMP` in `internal/component/bgp/plugins/bmp/cmd_show.go` | `show bmp` tree: session, peer and collector rows beside their totals; `\| status`, `\| summary`, and the branches `\| sessions`, `\| peers`, `\| collectors` and `\| rib` (proxy to BMP plugin; `\| rib` dispatches to the RIB) |
| `ze-bgp:show-rr-status` | `forwardShowRRStatus` in `internal/component/bgp/plugins/rr/cmd_show.go` | `{"running": true}` (proxy to RR plugin) |
| `ze-bgp:show-rr-peers` | `forwardShowRRPeers` in `internal/component/bgp/plugins/rr/cmd_show.go` | JSON array of RR peer states (proxy to RR plugin) |
| `ze-bgp:show-reject-asn` | `forwardShowRejectASN` in `internal/component/bgp/plugins/filter_path_asn/register_command.go` | `{"lists": [{"name": "...", "import-peers": N, "export-peers": N, "entries": [{"asn": N, "positions": ["transit", "origin"], "network": "..."}], "patterns": ["..."]}]}` (proxy to the reject-asn filter plugin). `network` is written for every ASN and is EMPTY for one the curated table does not hold |
| `ze-bgp:show-reject-asn-known-transit-free` | `forwardShowRejectASNTransitFree` in the same file | `{"curated": "YYYY-MM-DD", "sources": [...], "networks": [{"asn": N, "name": "...", "contested": bool}], "block": ["# ...", "indirect [ ... ];"]}`. `block` is an array of config LINES an operator pastes |
| `ze-cmd:show-system-sockets` | `handleShowSystemSockets` in `sockets_linux.go` | `{"sockets": [...], "count": N}` (Linux only) |
| `ze-host:show-system-kernel` | `handleShowSystemKernel` in `internal/plugins/host-cmd/cmd/show_system_kernel.go` | `KernelAudit` document (`installation-mode`, `runtime`, `provenance`, `verification`, `unavailable`) with `\| status`, `\| summary`, `\| get <branch>`, `\| depth <n>`, `\| recursive`, and aliases `\| runtime`, `\| provenance`, `\| mitigations`, `\| patches`, `\| verification` (Linux only. Offline fallback in `internal/plugins/host/kernel_audit.go` shares `host.EvaluateShowSystemKernel`) <!-- source: internal/plugins/host-cmd/cmd/show_system_kernel.go -- registerShowSystemKernel, handleShowSystemKernel --> <!-- source: internal/component/host/show_system_kernel.go -- EvaluateShowSystemKernel --> |
| `ze-host:show-system-kernel-log` | `handleShowSystemKernelLog` in `show_kernel_log_linux.go` | `{"entries": [...], "count": N}` (Linux only) |
| `ze-host:request-system-storage-grow` | `handleStorageGrow` in `internal/plugins/host-cmd/cmd/storage_grow_linux.go` | `{"changed": bool, "message": "...", "device": "...", "disk-bytes": N, "partition-bytes-before": N, "partition-bytes-after": N, "filesystem-bytes-before": N, "filesystem-bytes-after": N, "duration-ms": N}` on a Ze appliance with an ext4 `/perm` partition on a 512-byte-sector GPT disk; refuses with an operator error elsewhere (`storage_grow_other.go` off Linux) <!-- source: internal/plugins/host-cmd/cmd/storage_grow_linux.go -- handleStorageGrow, storageGrowResult --> <!-- source: internal/plugins/host-cmd/cmd/storage_grow_other.go -- handleStorageGrow --> <!-- source: internal/plugins/host-cmd/yang/ze-host-request-cmd.yang -- request system storage grow --> |
| `ze-cmd:show-system-goroutines` | `handleShowSystemGoroutines` in `goroutines.go` | `{"total": N, "by-state": {...}, "mode": "..."}` |
| `ze-diag:show-tcp-check` | `HandleTCPCheck` in `internal/plugins/diag/cmd/tcp_check.go` | `{"host": "...", "port": N, "result": "...", "latency-ms": N}` |
| `ze-traceroute:show-traceroute` | `handleTraceroute` in `traceroute.go` | `{"target": "...", "hops": [{"hop": N, "addr": "...", "rtt-ms": N, "ttl": N}, ...]}`. Under `do-not-fragment` a hop that refused the probe's size also carries `"next-hop-mtu-reported": bool` and, when true, `"next-hop-mtu": N`, and ends the trace (`docs/architecture/diagnostics/active-probes.md`) |
| `ze-diag:show-capture-interface` | `handleCaptureInterface` in `capture_interface_linux.go` | pcap: `{"format": "pcap", "packets": N, "pcap": "base64...", "snap-len": N}`; text: `{"format": "text", "packets": N, "lines": [...]}` (Linux only) |
| `ze-cmd:show-system-file-descriptors` | `handleShowSystemFD` in `fd_linux.go` | `{"total": N, "by-type": {...}, "soft-limit": N, "hard-limit": N}` (Linux only) |
| `ze-resolve:show-dns-lookup` | `handleDNSLookup` in `internal/component/resolve/cmd/show_dns.go` | `{"name": "...", "type": "...", "records": [...], "query-time-ms": N}` |
| `ze-resolve:show-dns-cache-list` | `handleDNSCacheList` in `internal/component/resolve/cmd/show_dns.go` | `{"entries": [...], "count": N}`; with `\| statistics`, the counters from `getDNSCacheStats`: `{"entries": N, "capacity": N, "hits": N, "misses": N, "hit-rate": N, "miss-rate": N, "evictions": N, "expired": N}` |
| `ze-resolve:show-dns-cache-record` | `handleDNSCacheRecord` in `internal/component/resolve/cmd/show_dns.go` | `{"entries": [...], "count": N, "filter": "name"}` |
| `ze-resolve:clear-dns-cache` | `handleClearDNSCache` in `internal/component/resolve/cmd/dns.go` | `{"action": "clear-all"}` |
| `ze-resolve:clear-dns-cache-stats` | `handleClearDNSCacheStats` in `internal/component/resolve/cmd/dns.go` | `{"action": "reset-stats"}` |
| `ze-resolve:clear-dns-cache-record` | `handleClearDNSCacheRecord` in `internal/component/resolve/cmd/dns.go` | `{"action": "delete-entry", "name": "...", "removed": N}` or `{"action": "delete-entry", "name": "...", "type": "...", "found": bool}` |
| `ze-dnsresolver:show-dns-resolver` | `handleShowDNSResolver` in `internal/plugins/dnsresolver/show.go` | `{"running": true, "enabled": bool, "mode": "forward", "listeners": [{"name": "...", "ip": "...", "port": N}], "allow-from": N, "deny-from": N, "upstreams": ["ip:port", ...], "timeout-seconds": N, "limit-outstanding": N, "limit-per-client-rate": N, "outstanding": N, "cache-max-ttl": N, "cache-max-negative-ttl": N, "cache-answer-entries": N, "cache-negative-entries": N, "cache-hits": N, "cache-misses": N, "cache-hit-rate": N, "queries": N, "coalesced": N, "refused-acl": N, "refused-denied": N, "refused-not-allowed": N, "refused-rd-clear": N, "rate-limited": N, "dropped": N, "upstream-queries": {"answered": N, "timeout": N, "error": N, "failure": N, "truncated": N}}`. `{"running": false}` while the plugin is not running, and `{"running": true, "enabled": false}` before its first config apply <!-- source: internal/plugins/dnsresolver/show.go -- handleShowDNSResolver, resolver.show --> |
| `ze-system-dns:show-system-dns` | `showSystemDNS` in `internal/plugins/system-dns-cmd/cmd/show_dns.go` | `{"records": [...], "consumers": [{"consumer": "system", "selections": [...]}, ...]}`: every learned resolver record, then the router's selection under consumer `system`, then each consumer's published selections (`docs/features/dns-resolver.md`) |
| `ze-dnsresolver:clear-dns-resolver-cache` | `handleClearDNSResolverCache` in `internal/plugins/dnsresolver/show.go` | `{"cleared-answer": N, "cleared-negative": N}`: the entries removed from each cache; the counters are kept. An error naming the config to commit while the plugin is not running. The CLI words are `clear dns resolver cache all`; the bare `clear dns resolver cache` has no handler <!-- source: internal/plugins/dnsresolver/yang/ze-dns-resolver-cmd.yang -- clear dns resolver cache all --> |
| `ze-resolve:show-rir` (args: `<asn>`) | `handleRIRASN` in `internal/component/resolve/cmd/rir.go` | `{"asn": N, "registry": "ARIN", "whois": "whois.arin.net", "range-start": N, "range-end": N}`. Two distinct errors: `AS<n> is in no delegated range` for a table that was read, `RIR delegation table unreadable: ...` for one that was not |
| `ze-resolve:update-rir` (no args) | `handleRIRRefresh` in `internal/component/resolve/cmd/rir.go` | `{"key": "meta/rir/delegation", "ranges": N, "generated": "YYYY-MM-DD"}`. `ranges` is how many ranges the stored table holds and `generated` is the date it stored. All or nothing: a fetch that failed, a parse that refused, a run that read no ASN record, and a write that stored nothing each answer an error and change no stored table |
| `ze-cmd:show-system-profile` | `handleShowSystemProfile` in `profile.go` | `{"type": "...", "format": "pprof-base64", "data": "..."}` |
| `ze-cmd:show-system-drift` | `handleShowSystemDrift` in `internal/component/cmd/show/drift.go` | `{"status": "clean\|drifted\|error", "subsystems": [Report, ...], "count": N, "drifted-count": M}`; supports command-owned pipe filter `\| limit subsystem <name>` (`subsystemLimitPipeFilter`, MCP `pipe: [{"name": "limit", "args": ["subsystem", "<name>"]}]`) <!-- source: internal/component/cmd/show/drift.go -- handleShowSystemDrift, subsystemLimitPipeFilter --> |
| `ze-cmd:show-system-bad-packets` | `handleShowSystemBadPackets` in `internal/component/cmd/show/bad_packets.go` | `{"packets": [PacketRecord, ...], "count": N, "total-recorded": N, "capacity": 16}` (newest-first, optional `\| first <1..16>`); supports command-owned pipe filter `\| limit protocol <name>` (`protocolLimitPipeFilter`, MCP `pipe: [{"name": "limit", "args": ["protocol", "<name>"]}]`) <!-- source: internal/component/cmd/show/bad_packets.go -- handleShowSystemBadPackets, protocolLimitPipeFilter --> |
| `ze-firewall:show-trace` | `handleShowFirewallTrace` in `internal/component/firewall/cmd_trace.go` | `{"table": "...", "family": "...", "chain": "...", "verdict": "...", "steps": [TraceStep, ...], "matched-chain"?: "...", "matched-term"?: "...", "default-policy"?: true, "incomplete"?: true}` (read-only offline trace over `firewall.LastApplied()`, backend-independent across kernel and VPP) <!-- source: internal/component/firewall/cmd_trace.go -- handleShowFirewallTrace, parseTraceQuery --> |
| `ze-cmd:show-system-memory-map` | `handleShowSystemMemoryMap` in `memory_map_linux.go` | `{"vm-rss-kb": N, "vm-size-kb": N, ...}` (Linux only) |
| `ze-update:show-system-update` | `handleShowSystemUpdate` in `internal/plugins/update-cmd/cmd/show.go` | `{"backend": "ze-self-update"\|"gokrazy-ab", "running-version": "...", "remote-version": "...", "update-available": bool, "status": "...", "download-status": "...", "staged-version": "...", "gokrazy-reachable": bool, "gokrazy-features": [...]}` |
| `ze-update:show-system-update-history` | `handleShowSystemUpdateHistory` in `internal/plugins/update-cmd/cmd/show.go` | `{"history": [{"timestamp": "...", "from": "...", "to": "...", "result": "..."}], "count": N}` |
| `ze-update:system-firmware-check` | `handleFirmwareCheck` in `firmware.go` | `{"running-version": "...", "update-available": bool, ...}` or on gokrazy `{"backend":"gokrazy-ab", "status":"unsupported", "message":"updates managed by gokrazy"}` |
| `ze-update:system-firmware-download` | `handleFirmwareDownload` in `firmware.go` | `{"downloaded-version": "...", "status": "complete"}` |
| `ze-update:system-firmware-apply` | `handleFirmwareApply` in `firmware.go` | `{"applied-version": "...", "status": "restarting"}` |
| `ze-update:system-firmware-restart` | `handleFirmwareRestart` in `firmware.go` | `{"status": "restarting"}` |
| `ze-update:system-firmware-rollback` | `handleFirmwareRollback` in `firmware.go` | `{"status": "rolling back"}` |
| `ze-iface:show-interface` (no args) | `handleShowInterface` in `internal/component/iface/cmd/show_interface.go` | JSON array of `InterfaceInfo` (including optional `bond` object and `members` array for bond links, described below). A stray token is refused with the usage text: every subcommand below has its own wire method |
| `ze-iface:show-interface-brief` | `handleShowInterfaceBrief` in `internal/component/iface/cmd/show_interface.go` | `{"interfaces": [{name, state, mtu, address?}], "count": N}` |
| `ze-iface:show-interface-type` (args: `<type>`) | `handleShowInterfaceType` in `internal/component/iface/cmd/show_interface.go` | `{"interfaces": [InterfaceInfo]}` for that type. A type Ze knows that no interface has answers an empty list; a word that is neither a known type nor the link type of a listed interface is refused, and the refusal lists both sets |
| `ze-iface:show-interface-errors` | `handleShowInterfaceErrors` in `internal/component/iface/cmd/show_interface.go` | `{"interfaces": [{name, rx-errors, rx-dropped, tx-errors, tx-dropped}]}`, only the links with a non-zero counter |
| `ze-iface:show-interface-rate` (args: `[<name>]`) | `handleShowInterfaceRateCmd` in `internal/component/iface/cmd/show_interface.go` | JSON array of `InterfaceRate` (all) or single object (named); fields: `name`, `rx-bps`, `tx-bps`, `rx-pps`, `tx-pps`, `stats` |
| `ze-iface:show-interface-pppoe-client` | `handleShowInterfacePPPoEClient` in `internal/component/iface/cmd/show_pppoe_client.go`, forwarded to the iface plugin's `show interface pppoe-client` | JSON array of `PPPoEClientStatus` sorted by name: `name`, `state`, `source-interface`, `ppp-interface`, `session-id`, `local-ip`, `peer-ip`, `uptime`, `dns-servers`, `delegated-prefixes` (`[{prefix, valid-lifetime, preferred-lifetime}]`, seconds remaining, 4294967295 infinite, `[]` when none) |
| `ze-iface:show-interface-delegated-prefix` | `handleShowInterfaceDelegatedPrefix` in `internal/component/iface/cmd/show_delegated_prefix.go`, forwarded to the iface plugin's `show interface delegated-prefix` | JSON array of `DelegatedUnitStatus`, one per delegated-prefix entry of an enabled unit: `interface`, `unit`, `source`, `subnet-id`, `state` (`installed`, `waiting`, `too-small`, `not-installed`); `installed` adds `device`, `address`, `prefix`, `delegated`, `valid-lifetime`, `preferred-lifetime`; the others add `reason`, and `too-small` and `not-installed` add `delegated` |
| `ze-iface:monitor-interface-rate` | `streamInterfaceRate` in `internal/component/iface/cmd/interface_rate.go` | Streaming JSON lines (1/s); optional `<name>` filter |
| `ze-storage:show-smart` | `handleShowStorageSmart` in `internal/component/storage/show.go` | JSON array of per-device objects: `name`, `transport`, `healthy`, `temp-celsius`, `power-on-hours`, `error-count`, `percent-used` (NVMe), `available-spare` (NVMe), `smart-enabled`, `last-checked`, `last-short-test`, `last-long-test`. Returns error if SMART management not configured. |
| `ze-flowexport:show-flow-export` (args: `[<collector>]`) | `handleShowFlowExport` in `internal/plugins/flowexport/cmd_show.go` | No arg: JSON array of per-collector objects. Named: single collector object, or error `collector not found: <name>`. Per-collector fields: `name`, `address`, `port`, `protocol`, `datagrams-sent`, `bytes-sent`, `errors`, `sequence`, `last-export-time` (Unix seconds, omitted before first poll). When unconfigured: `{"status": "not-configured"}`. Backed by `flowexport.Exporter.Status()`. |
| `ze-trafficstat:show-traffic-stat` (args: `[name <interface>]`) | `handleShowTraffic` in `internal/component/trafficstat/cmd/traffic.go` | One-shot aggregated snapshot: `{"at": "RFC3339", "severity": "normal\|caution\|danger", "degraded": bool, "interfaces": [{name, rx-bps, tx-bps, rx-pps, tx-pps}], "top-source-ips": [{address, bps}], "top-dest-ips": [{address, bps}], "top-ports": [{port, service, proto, bps, amplification?}], "protocol-mix": [{proto, name, bps, percent}], "history": [float64]}`. Optional `name <interface>` filters the interfaces array. When no collector data: `"degraded": true` with interface rates only. |
| `ze-trafficstat:monitor-traffic-stat` (args: `[name <interface>]`) | `streamTraffic` in `internal/component/trafficstat/cmd/traffic.go` | Streaming JSON lines (1/s) with the same shape as `ze-trafficstat:show-traffic-stat`. Attaches as a consumer on connect, detaches on disconnect (lazy lifecycle). Also registered as a `MonitorProvider` for full-screen TUI rendering via `createTrafficMonitorSession` in `cmd/render.go`, which the interactive session's monitor factory starts after it admitted the line, handing it the declared `\| limit name` on its context. |
| `ze-trafficfeature:show-traffic-feature` (args: `[name <address>]`) | `handleShowTrafficFeature` in `internal/component/trafficfeature/cmd/traffic_feature.go` | Neutral per-source feature snapshot: `{"degraded": bool, "top-source-ips": [{address, fan-out, out-in-ratio, port-entropy, new-peer, rare-port, beaconing}]}`. `out-in-ratio` is the string `"inf"` when a source has no inbound bytes (else a float). Optional `name <address>` filters to one source. Facts only (no verdict); the anomaly detection family applies judgment. |
| `ze-anomaly:show-anomaly` (no args) | `handleShowAnomaly` in `internal/plugins/anomaly/detect/show.go` | Recent behavioral anomaly incidents (report-only): `{"enabled": bool, "incidents": [{entity, entity-kind, cohort, score, severity, at, fired-features: [{name, z}]}]}`. `entity-kind` is `source`, `dest` or `port`. A source or dest row names its subject in `entity` as a prefix; a port row carries `port` and `proto` as two more fields and renders `entity` as `proto/port`, because a port is not an address. Bounded recent-incident ring; empty until an entity's correlated deviation confirms. `enabled` is false when the detector is not running. The `anomaly/shape` responder consumes the underlying `anomaly-detect` events; this command is the read-only view. |
| `ze-anomaly:show-observe` (no args) | `handleShowAnomalyObserve` in `internal/plugins/anomaly/observe/show.go` | Behavioral anomaly incident LIFECYCLE, newest first: `{"enabled": bool, "active-count": N, "incidents": [{id, interface, entity, cohort, fired-features: [{name, z}], score, severity, start-time, end-time, active}]}`. `end-time` is omitted while `active` is true. It is set when the incident clears, or when the stale timeout finalizes it. A finished incident's duration is readable here and nowhere else. `enabled` is false when the plugin is not running. |
| `ze-anomaly:show-shape` (no args) | `handleShowAnomalyShape` in `internal/plugins/anomaly/shape/show.go` | Shadow-first responder status: `{"enabled": bool, "mode": "shadow"\|"armed", "action": "limit"\|"drop", "kill-switch": bool, "armed-count": N, "armed": [source, ...]}`. `enabled` is false before configuration. In shadow mode (default) nothing is installed; armed sources carry a live per-source firewall action with a timed auto-revert. |
| `ze-trafficusage:show-traffic-usage` (args: `[name <interface>]`) | `handleShowTrafficUsage` in `internal/plugins/trafficusage/show.go` | No arg: JSON array of per-interface objects. `name <interface>`: single interface object. Per-interface fields: `ingress-ports`, `egress-ports`, `map-entries`, and (only when `track-ip` is enabled) `ingress-ips`, `egress-ips`. Bad args: error `usage: show traffic usage [name <interface>]`. When unconfigured: `{"status": "not-configured"}`. |
| `ze-pki:show-certificates` | `handleShowPKICertificates` in `internal/component/pki/show.go` | `{"certificates": [certSummary, ...], "count": N}` |
| `ze-pki:show-certificate` (args: `<name>`) | `handleShowPKICertificate` in `internal/component/pki/show.go` | Full detail map for the named certificate. |
| `ze-pki:show-certificate-pem` (args: `<name>`) | `handleShowPKICertificatePEM` in `internal/component/pki/show.go` | Certificate and intermediates only (`{"pem": "..."}`). No private key and no explicit RBAC guard. |
| `ze-pki:show-certificate-bundle-pem` (args: `<name> confirm`) | `handleShowPKICertificateBundlePEM` in `internal/component/pki/show.go` | `{"pem": "cert+key"}` for device certificates. Requires an explicit RBAC `edit` grant (`RequireExplicitAuthz`), mandatory `confirm`, and records redacted `pki-private-key-export` audit entries. |
| `ze-pki:show-certificate-fingerprint` (args: `<name> [sha256\|sha384\|sha512]`) | `handleShowPKICertificateFingerprint` in `internal/component/pki/show.go` | `{"name": "...", "algorithm": "sha256", "fingerprint": "aa:bb:..."}`. |

Both warnings/errors handlers accept the `| limit source <name>` filter and
errors accepts a `| first <N>` limit and the command-owned `| limit operation <id>` pipe
filter. Return a non-nil empty slice when empty.

<!-- source: internal/component/cmd/show/show.go -- handleShowWarnings, handleShowErrors -->
<!-- source: internal/plugins/static/cmd_show.go -- ForwardToPlugin proxy -->
<!-- source: internal/plugins/policyroute/cmd_show.go -- ForwardToPlugin proxy -->
<!-- source: internal/component/bgp/plugins/bmp/cmd_show.go -- ForwardToPlugin proxy -->
<!-- source: internal/component/bgp/plugins/rr/cmd_show.go -- ForwardToPlugin proxy -->
<!-- source: internal/component/cmd/show/yang/ze-cli-show-cmd.yang -- top-level warnings / errors containers -->

### Bond JSON shape (`show interface`)

When `InterfaceInfo` describes a bond link, it includes an optional `bond`
object (`omitempty`). All keys use lowercase kebab-case matching `BondInfo` and
`BondMemberInfo`.

| Field | JSON type | Notes |
|-------|-----------|-------|
| `bond.mode` | string | Aggregation mode (`802.3ad`, `active-backup`, `balance-xor`, `broadcast`, `balance-rr`) |
| `bond.hash-policy` | string | Transmit hash policy (`omitempty`) |
| `bond.min-links` | uint16 | Minimum active members (`omitempty`) |
| `bond.lacp-rate` | string | `slow` or `fast` (`omitempty`) |
| `bond.lacp-mode` | string | `active` or `passive` (`omitempty`) |
| `bond.system-priority` | uint16 | LACP actor system priority (`omitempty`) |
| `bond.lacp-select` | string | `stable`, `bandwidth`, or `count` (`omitempty`) |
| `bond.primary` | string | Resolved primary member name (`omitempty`) |
| `bond.aggregator-id` | uint16 | Active 802.3ad aggregator ID (`omitempty`) |
| `bond.actor-key` | uint16 | Actor operational key (`omitempty`) |
| `bond.partner-key` | uint16 | Partner operational key (`omitempty`) |
| `bond.partner-mac` | string | Partner system MAC address (`omitempty`) |
| `bond.members` | array | Per-member objects (`omitempty`) |

Each object in `bond.members` carries: `name`, `state`, `mii-status`,
`link-failures`, `permanent-mac-address`, `aggregator-id`, `actor-system-id`,
`partner-system-id`, `actor-key`, `partner-key`, `actor-state`,
`partner-state`, `lacpdu-rx`, and `lacpdu-tx`. The optional `lacpdu-rx` and
`lacpdu-tx` counters are omitted when the backend does not expose per-member
packet counters (for example, Linux rtnetlink).
<!-- source: internal/component/iface/iface.go -- InterfaceInfo.Bond -->
<!-- source: internal/component/iface/bond.go -- BondInfo, BondMemberInfo -->
<!-- source: internal/component/iface/show_interface.go -- showInterfaceEnvelope -->

### Issue JSON shape

| Field | JSON type | Notes |
|-------|-----------|-------|
| `source` | string | Subsystem name (lowercase, short: `bgp`, `config`, `iface`, ...) |
| `code` | string | Kebab-case identifier (`doctor-bgp-prefix-threshold`, `doctor-bgp-notification-sent`, ...) |
| `severity` | string | `"warning"` or `"error"` (MarshalJSON converts the internal uint8 enum to the label) |
| `subject` | string | What the issue is about (peer address, transaction id, file path) |
| `message` | string | Human-readable one-liner |
| `detail` | object | Optional. Omitted via `omitempty` when nil or empty. Keys and values are producer-defined. |
| `fix` | string | Optional. The command that fixes the subject, set by `RaiseWarningFix` / `RaiseErrorFix`. Omitted via `omitempty` when empty. |
| `operation-id` | string | Optional. Operation correlation ID attached via `RaiseErrorContext` / `RaiseWarningContext` or promoted from `detail["operation-id"]`. Omitted via `omitempty` when empty. |
| `raised` | RFC 3339 time | First appearance |
| `updated` | RFC 3339 time | Most recent raise (warnings advance; errors equal raised) |

<!-- source: internal/core/report/report.go -- Issue struct with json tags, Severity.MarshalJSON -->

### Day-one BGP producers

| Severity | Code | Subject | Detail keys | Source function |
|----------|------|---------|-------------|-----------------|
| warning | `doctor-bgp-prefix-threshold` | `<peerAddr>/<afi>/<safi>` | `family`, `count`, `warning`, `maximum` | `raisePrefixThreshold` in `reactor/session_prefix.go`, called from `applyPrefixCheck` |
| warning | `doctor-bgp-prefix-stale` | peer address | `updated` | `RaisePrefixStale` in `reactor/session_prefix.go`, called from `reactor_peers.go` at peer add (and clear at remove) |
| error | `doctor-bgp-notification-sent` | peer address | `code`, `subcode`, `direction=sent` | `raiseNotificationError("sent", ...)` in `reactor/session_prefix.go`, called from `Peer.IncrNotificationSent` |
| error | `doctor-bgp-notification-received` | peer address | `code`, `subcode`, `direction=received` | `raiseNotificationError("received", ...)` in `reactor/session_prefix.go`, called from `Peer.IncrNotificationReceived` |
| error | `doctor-bgp-session-dropped` | peer address | `reason` | `raiseSessionDropped` in `reactor/session_prefix.go`, called from `peer_run.go` FSM Established->Idle branch when no notification was exchanged |
| error | `doctor-bgp-peer-not-reading` | peer address | `budget` | `Session.reportWriteBudgetExpiry` in `reactor/session_write_budget.go`, called from `retireWrite` when a write waited out its budget and that expiry is the session's close reason. Raised with a fix (`report.RaiseErrorFix`) |
| error | `doctor-bgp-write-path-held` | peer address | `notification` or `waited` | `Session.reportWritePathHeld` in `reactor/session_connection.go`, called from the close routine (`closeConnWithin`) when the write path stayed held for the close's wait, or when the NOTIFICATION before it found the path held. Raised with a fix (`report.RaiseErrorFix`) |

The `doctor-bgp-session-dropped` producer is suppressed when a NOTIFICATION was sent
or received during the same session lifecycle, or when Ze refused the session on
its entry to Established, which raised an event of its own: the operator already sees
that event in `show errors` so a duplicate session-dropped would be noise.
Tracking is via `Peer.notificationExchanged atomic.Bool`, reset at the
start of each `runOnce` iteration. It is suppressed the same way when the
session's recorded close reason is a write budget expiry, which the session
raised as `doctor-bgp-peer-not-reading` when it happened, and when a close
of the session met a held write path, which the close routine raised as
`doctor-bgp-write-path-held` (`sessionDroppedOwed` and `leaveCause` in
`reactor/peer_close.go`).
<!-- source: internal/component/bgp/reactor/session_write_budget.go -- recordWriteFailure, reportWriteBudgetExpiry -->
<!-- source: internal/component/bgp/reactor/peer_close.go -- sessionDroppedOwed -->

<!-- source: internal/component/bgp/reactor/session_prefix.go -- reportCode* constants, raise* helpers -->
<!-- source: internal/component/bgp/reactor/peer.go -- Peer.notificationExchanged -->
<!-- source: internal/component/bgp/reactor/peer_run.go -- FSM Established->Idle branch + runOnce reset -->

### Login banner integration

The Ze CLI login banner reads from the same report bus (filtered by
source `bgp`). One active warning displays the detail line; multiple
warnings collapse to a count line pointing at `show warnings`. This
is the single source of truth for "what's wrong right now" across
the connect path and the show command.

<!-- source: internal/component/bgp/config/loader.go -- collectPrefixWarnings -->

### Capacity limits and env vars

| Env var | Default | Maximum | Registered by |
|---------|---------|---------|---------------|
| `ze.report.warnings.max` | 1024 | 10000 | `env.MustRegister` in `internal/core/report/report.go` |
| `ze.report.errors.max` | 256 | 10000 | same |

Operator values exceeding the maximum are clamped and logged at warn level.
Zero or negative values fall back to the default. This prevents an env-var
typo from causing memory exhaustion.

<!-- source: internal/core/report/report.go -- newStore, maxWarningCap, maxErrorCap -->

---

## Target-First Syntax

For value arguments, omission differs from an explicit empty string. The shared
invocation writer quotes an empty value as `""`; the command's model decides
whether that value is valid. REST, gRPC and generated MCP arguments preserve
that distinction, including empty encoded byte content. Optional blank HTML
controls remain omitted at the form boundary, while a required supplied-byte
input can contain zero bytes when its shared argument validator permits an
empty value. A blank required HTML control whose model rejects empty, such as
an integer, remains omitted for the dispatcher's missing-argument check.
Empty flag controls leave the flag unset.
Structured API and MCP boolean flags use `true` for presence and `false` for
omission; ordinary nonflag booleans remain values. REST and gRPC keep command
and parameters separate until one engine metadata generation supplies typed
placement and the original definitions for the shared invocation matcher.
An already supplied raw invocation retains its text and selector values while
extra parameters follow as keywords, written before the first pipe of a line
that holds a chain. Malformed flag values refuse before a
handler runs and name the command's help.

A mandatory `type empty` flag leaf renders as an unbracketed keyword (such as
`confirm`) in generated usage lines. Optional flags keep square brackets
(`[flag]`).
<!-- source: internal/component/api/invocation.go -- prepareCommand, buildInvocation -->
<!-- source: internal/component/command/invocation_match.go -- MatchInvocationPath -->
<!-- source: internal/component/command/invocation_flags.go -- NormalizeInvocationFlags -->
<!-- source: internal/component/command/arguments.go -- WriteInvocation, WriteInvocationValue -->
<!-- source: internal/component/api/requests.go -- ValidateParams -->
<!-- source: internal/component/mcp/tools.go -- generatedCommand -->
<!-- source: internal/component/web/graphical_supplied.go -- suppliedInspectionCommand.invocation -->
<!-- source: internal/component/web/handler_admin.go -- commandArguments -->

### Process Lifecycle Commands

```
request shutdown         # Graceful shutdown: hub config fence, stop drain, then teardown and BGP Cease
request restart          # Graceful daemon restart; silent BGP GR drop, drain kind restart (in-place); host stays running
request reboot           # Graceful reboot: silent BGP GR drop, drain kind restart (reboot), OS reboot (requires root on Linux)
request reload           # Reload configuration
request halt             # Goroutine dump, then graceful shutdown (hub config fence and stop drain included)
show status              # Get process status
```
<!-- source: internal/core/ipc/yang/ze-system-cmd.yang -- request lifecycle commands -->

`request shutdown` (`ze-system-api:daemon-shutdown`) and `request halt`
(`ze-system-api:daemon-quit`) write their accepted reply first (`shutdown
initiated` / `quit initiated`, with `request halt` logging all goroutine stacks
at warning level before stopping) and then route through the hub's shutdown
function rather than stopping the BGP reactor directly. The hub closes its
config reload fence (`commitReloads.close()`), runs the parallel stop drain
(`ze-plugin-callback:drain`, kind `stop`) across every drain-registered plugin
(BGP RFC 8326 `GRACEFUL_SHUTDOWN`, OSPF RFC 6987 `MaxLinkMetric` + raised
external/stub metrics, IS-IS RFC 3787 overload + raised prefix metrics), and
only then enters teardown where BGP sends Cease 6/2.
<!-- source: internal/component/plugin/server/system.go -- handleDaemonShutdown, handleDaemonQuit -->
<!-- source: cmd/ze/hub/drain.go -- runStopDrain -->

`request restart` uses the shared dispatcher, authorization and accounting on
every command surface. When BGP graceful restart is enabled, Ze first saves
the restart marker on this router. If that write fails, the command reports
the storage error and the peers stay up. On success, the transport writes
`restart initiated` and then releases the action that stops the sessions
without sending a shutdown notification.
After teardown the daemon exits 75. The generated systemd unit classifies this
as successful and forces a new start; gokrazy's normal supervision loop also
retries this exit. A foreground invocation exits 75 and its caller must start
the next process. A daemon without BGP uses the same stop notification, with no
BGP marker. The host stays running.
`request reboot` uses the same marker preparation and answers `reboot
initiated` before teardown. A daemon configured with BGP accepts it once its
reactor has started. A daemon without BGP has no session to stop. After
teardown the daemon reboots the host, which
needs root on Linux and is refused on every other system; a refused reboot is
printed as a warning, and the daemon exits as an ordinary stop does, never 75.
Bare interactive `stop` and `restart` require confirmation and dispatch the
canonical `request shutdown` or `request restart` through the session executor.
SSH exec also maps its bare `reboot` to `request reboot`. A missing authenticated
SSH policy refuses the command rather than using a daemon fallback policy.
<!-- source: internal/component/plugin/server/daemon_restart.go -- handleDaemonRestart, SetRestartFunc -->
<!-- source: internal/component/plugin/server/system.go -- handleDaemonReboot, SetRebootFunc -->
<!-- source: cmd/ze/hub/infra_setup.go -- infraSetup -->
<!-- source: cmd/ze/hub/drain.go -- requestRebootStop -->
<!-- source: cmd/ze/hub/main.go -- runYANGConfig, rebootHost -->
<!-- source: internal/core/reboot/reboot_linux.go -- Reboot -->
<!-- source: cmd/ze/hub/session_factory.go -- buildSessionModelFactory -->
<!-- source: cmd/ze/hub/service_ssh.go -- wireSSHServer -->
<!-- source: internal/component/cli/model_keys.go -- handleKeyMsg -->
<!-- source: internal/component/ssh/ssh.go -- execMiddleware -->

A request canceled before acceptance is refused. Once accepted, restart runs
after the response write attempt even if the connection closes during delivery.
Separate accepted requests share one restart action. Restart takes no arguments;
an extra argument is refused before any action is accepted.
gRPC releases an accepted action on its payload write or terminal RPC `End`,
whichever first completes it, so an accepted call that loses its response still
runs the action once. A rejected call installs no lifecycle action.
<!-- source: internal/component/plugin/server/daemon_restart.go -- handleDaemonRestart, SetRestartFunc -->
<!-- source: internal/component/api/grpc/server.go -- transportCompletionStatsHandler.HandleRPC -->

### Session Commands

```
plugin session ready     # Signal plugin init complete
plugin session ping      # Health check
plugin session bye       # Disconnect
```
<!-- source: internal/core/ipc/yang/ze-plugin-api.yang -- session RPCs -->

Peer-specific replay completion is a different command:

```
request peer <addr> plugin session ready session <captured-token>
```

`<captured-token>` is the nonzero decimal `initial-replay` value from the peer-UP
event that started this replay. Empty replays must report it too. The peer
atomically validates the current, non-retired Session and credits only the
sending process. Missing/stale receipts fail without releasing live forwards;
looking up a fresh token to finish old work is forbidden. Explicit operator
readiness is a no-op, not authority to release a named process's replay fence.
Ze's own End-of-RIB waits for the report of a process that declares the replay
fence, and for no other
([peer lifecycle](https://github.com/ze-software/ze/blob/main/docs/architecture/behavior/peer-lifecycle.md#what-the-end-of-rib-marker-orders-and-what-it-does-not)).
<!-- source: internal/component/bgp/reactor/initial_sync_marker.go -- awaitFirstRoutes -->

SDK producers send this complete YANG command with `DispatchCommand`, not
`DispatchCommandArgs`: the latter accepts an exact plugin command registration,
whereas this builtin is registered by its `ze-bgp:plugin-session-peer-ready` wire
method. Completion means that every route the producer owed at the start of the
session was answered, not that each one was delivered: a route the engine
refused is answered too, and the other entries are still attempted. A replay in
which a read failed, or a request got no answer, is not reported. Completion
always retains the original token.
<!-- source: internal/component/bgp/plugins/cmd/peer/session.go -- handlePeerSessionReady -->
<!-- source: internal/component/bgp/reactor/peer.go -- SignalAPIReady, creditAPIReadyContext -->

### BGP Plugin Configuration

```
bgp plugin encoding json     # Set event encoding to JSON (default)
bgp plugin encoding text     # Set event encoding to human-readable text
bgp plugin format hex        # Wire bytes as hex string
bgp plugin format base64     # Positional counted base64 UPDATE lines; JSON for control events
bgp plugin format parsed     # Decoded fields only (default)
bgp plugin format full       # Both parsed AND wire bytes
bgp plugin ack sync          # Wait for wire transmission
bgp plugin ack async         # Return immediately (default)
```
<!-- source: internal/component/bgp/yang/ze-bgp-api.yang -- plugin-encoding, plugin-format, plugin-ack RPCs -->

### Event Subscription Commands

Every participant registers the messages it sends and receives at compile time
or Stage 1; with nothing written, those registered defaults run. A peer-scoped
event is delivered when the sender's and receiver's compiled bus filters
(`DeliveryGraph`) admit the message, direction, peers, and any tag filters.

```
request subscribe [peer <selector> | plugin <name>] [<namespace>] event <type> [direction received|sent|both]
request unsubscribe [peer <selector> | plugin <name>] [<namespace>] event <type> [direction received|sent|both]
```

Both commands declare this grammar as the leaves of one YANG grouping
(`subscription`), and the handler reads those leaves and no other word.
`peer`, `plugin`, `event` and `direction` are given only after their keyword
(`ze:keyword-only`); `event` is mandatory, and `direction` is an enumeration
the model judges. The namespace is the one value typed without a keyword (it
may also follow the keyword `namespace`), and with `peer` it may be left out
and is `bgp`. Refused, each with the grammar as its fix: `peer` together with
`plugin`, a missing namespace without `peer`, a namespace or event type no
plugin registered (the refusal lists the valid ones), and a second word
without a keyword (`request subscribe bgp update event state` names
`update`), which before this grammar was dropped. An unsubscribe names the
subscription with the words it was subscribed with.
<!-- source: internal/component/cmd/subscribe/yang/ze-cli-subscribe-cmd.yang -- grouping subscription -->
<!-- source: internal/component/plugin/server/subscribe.go -- ParseSubscription, subscriptionNamespace -->

**The peer selector.** A subscription matches each event by its peer's
address or configured name, and by nothing else, so `peer` takes `*`, one
peer address or one peer name, each but `*` optionally after `!` to exclude
that peer. An address is kept as Ze prints it, so `peer 2001:DB8:0::1`
matches the events of `2001:db8::1`. The other peer selectors the selector
grammar reads (a list of addresses, `as<N>`, a glob such as `192.0.2.*`) name
peers by what an event's address and name cannot answer: stored, they would
match no event and the subscription would stay silent. Each is refused, with
a subscription per peer and `monitor bgp | limit peer <selector>`, which
selects by them, as the fix. A selector the grammar refuses (`!!192.0.2.1`,
`!`, `!*`) is refused with the subscription grammar as its fix.
<!-- source: internal/component/plugin/server/subscribe.go -- subscriptionPeerSelector, PeerFilter.Matches -->
<!-- source: internal/core/selector/selector.go -- Parse -->

**Precedence.** The compiled bus filter is durable receive authorization and is
rebuilt on every config apply. A `request subscribe` typed at a running daemon
is a live capability override bounded by the participant's registered
receptions and compiled receive filter: it cannot widen the configured receive
filter, and the next config apply discards it. Both commands act on the plugin
process that sends them, and are refused in the plugin debug session of a person
(`ze bgp plugin cli`), which receives no event. The refusal names
`ze cli -c "monitor event"`.
<!-- source: internal/component/plugin/server/operator_session.go -- RefuseOperatorSubscription -->
<!-- source: internal/component/plugin/server/delivery_graph.go -- (*Server).PeerScopedProcs, (*Server).DiscardRuntimeSubscriptions -->

At plugin ready, and again after every apply, ze reports dormant receptions and
filter mismatches. Two lines an operator sees:

```
event delivery: the config grants an event the plugin never declared  peer=... process=... granted=update-received
event delivery: the plugin declared an event the peer does not grant it  peer=... process=... declared=state
```

**Namespaces** (`show event list` names every namespace and type a running
daemon registered):
- `bgp` - BGP protocol events
- `bgp-rib` - RIB events (cache, route changes)

**BGP event types:**

| Event | Has Direction | Description |
|-------|---------------|-------------|
| `update` | ✅ | UPDATE message |
| `open` | ✅ | OPEN message |
| `notification` | ✅ | NOTIFICATION message |
| `keepalive` | ✅ | KEEPALIVE message |
| `refresh` | ✅ | ROUTE-REFRESH message |
| `state` | ❌ | Peer state change (up/down) |
| `negotiated` | ❌ | Capability negotiation complete |
| `rpki` | ❌ | RPKI validation result (from bgp-rpki plugin) |
| `update-rpki` | ✅ | UPDATE merged with RPKI validation (from bgp-rpki-decorator) |

A plugin declares each outgoing message and its tags in `Registration.Sends`. Stage 1 registers new event types and checks tag declarations against existing types.
<!-- source: internal/component/plugin/server/bus_catalog.go -- registerDeclaredBusSends, checkDeclaredSendTagsCompatible -->

**RIB event types** (two of the types `bgp-rib` registers; `show event list`
names the rest):

| Event | Description |
|-------|-------------|
| `cache` | Cache entry events |
| `route` | Route change events |

**Examples:**
```
request subscribe bgp event update                              # All peers, both directions
request subscribe bgp event update direction received           # Received only
request subscribe peer upstream1 event update                    # Specific peer
request subscribe peer * event state                            # All peers, state changes
request subscribe peer !upstream1 event update direction sent      # Exclude one peer
request subscribe bgp-rib event route                           # RIB route events
request subscribe plugin bgp-rpki bgp event rpki                # Events one plugin emits
```
<!-- source: internal/core/bgp/ribevents/ribevents.go -- Namespace -->
<!-- source: internal/component/bgp/plugins/rib/register.go -- events.RegisterNamespace -->

### Monitor Commands

Stream live events or display live dashboards. All monitor commands follow verb-first syntax: `monitor <module>`. A stream is narrowed by pipe operations after the command, never by words in its path ("The pipe wins", Design decisions).

```
monitor event                                                     # All events, all peers (default instance)
monitor event | limit peer <selector>                             # The events of the peers a selector matches
monitor event | limit event <type>,<type>                         # Only the listed event types
monitor event | limit event !<type>,<type>                        # Every type but the listed ones
monitor event | limit direction received                          # Received events only
monitor event | limit event update | limit peer <addr> | limit direction received  # Combined
monitor event update,state                                        # One word: | limit event update,state
monitor bgp                                                       # Bare: live peer dashboard (TUI); BGP event stream elsewhere (default instance)
monitor bgp | limit peer <selector> | limit event <type>,<type>   # The BGP event stream, narrowed; never the dashboard
monitor bgp 192.0.2.1                                             # One word: | limit peer 192.0.2.1
monitor network instance <name> bgp                               # BGP event stream scoped strictly to network instance <name>
monitor network instance <name> event                             # All events scoped strictly to network instance <name>
```

Both `monitor bgp` and `monitor event` declare `Instance: true` (`command.RegisterInstanceCommand`). Bare forms stream default-instance events only; `monitor network instance <name> bgp` and `monitor network instance <name> event` stream only events tagged with `<name>` and append `instance=<name>` to the monitoring header line. For instance-form streams, authorization judges the bare command (`monitor bgp` / `monitor event`), while START/STOP accounting records the full instance-form line.
<!-- source: internal/component/bgp/plugins/cmd/monitor/monitor.go -- StreamMonitorInInstance -->
<!-- source: internal/component/plugin/server/monitor.go -- NewMonitorClientForInstance, (*MonitorClient).wants, (*MonitorManager).DeliverInInstance -->
<!-- source: internal/component/plugin/server/event_monitor.go -- StreamEventMonitor -->

| `\| limit` key | Value kind (`monitor event` / `monitor bgp`) | Default |
|----------------|----------------------------------------------|---------|
| `peer` | `peer-selection`: IP address, peer name, list, glob, `as<N>`, `*`, or any of them after `!` to exclude it; a peer name is at most 255 bytes, the bound config puts on every peer name, and a longer one is refused | all peers |
| `event` | `event-selection` / `bgp-event-selection`: comma-separated event types (of any namespace / of BGP), after a leading `!` to stream every type but those; spaces around the `!` and each type are trimmed, and a `!` anywhere but at the head of the list is refused | all types |
| `direction` | `event-direction`: `received` or `sent` | both directions |

Each key is given at most once. The value is judged by its key's kind before the stream opens, and a refused value names the problem, why and the fix. The monitor parses `peer` once when the stream opens. A list selects the listed addresses, a glob matches IPv4 address fields and `as<N>` selects peers whose remote AS is N. An unknown AS matches no number. A name selects that peer and `!` excludes a match. The default selector, the key one word after the command fills, is `event` on `monitor event` and `peer` on `monitor bgp`. Any other word typed after the command is refused as a word the command does not take.

Event types span all namespaces: BGP (update, open, notification, keepalive, refresh, state, negotiated, eor, congested, resumed, rpki) and RIB (cache, route).
<!-- source: internal/component/bgp/plugins/cmd/monitor/register.go -- registerMonitorLimits -->
<!-- source: internal/component/bgp/plugins/cmd/monitor/register_value_kinds.go -- checkSelection -->
<!-- source: internal/component/plugin/server/event_monitor.go -- ParseMonitorLimits -->
<!-- source: internal/component/plugin/server/monitor.go -- (*MonitorClient).wants -->

Wire method: `ze-meta:event-monitor`. Supports pipe operators: `| json`, `| table`, `| match`.
<!-- source: internal/component/plugin/server/monitor.go -- MonitorManager -->

Compact BGP event lines show `AS<number>` when the peer's AS is known and
`AS unknown` before negotiation. An event with an invalid AS value stays in
its original JSON form.
<!-- source: internal/component/bgp/plugins/cmd/monitor/format.go -- formatMonitorLine -->

#### One-shot answer of a streaming command

A streaming command registers with `RegisterStreamingHandler(prefix, oneShot,
handler)`, and `oneShot` declares what the command answers where no stream can
be shown: MCP, REST, gRPC and the web admin console run a command once.

| Declaration | One-shot surfaces | Commands |
|-------------|-------------------|----------|
| `OneShotSample` | Offered. The one-shot RPC answers one sample from the producer the stream reads | `monitor interface rate` (the rate tracker, as `show interface rate`), `monitor traffic stat` (the trafficstat snapshot, as `show traffic stat`), `monitor ping` (a bounded run of probes), `monitor traceroute` (one probe round) |
| `OneShotStreamingOnly` | Not offered: the stream is a sequence of events, so no single answer holds its data. Typed in full, the command is refused with `StreamingOnlyError`, which names `ze <command>` and SSH, the places it streams | `monitor bgp`, `monitor event`, `monitor system netlink`, `monitor vpn ipsec` |

A stream whose data lives in a plugin process registers with
`RegisterPluginStreamingHandler(prefix, oneShot, pluginCommand, handler)`
instead, naming the plugin command its handler forwards to
(`Dispatcher.ForwardToPlugin`), the way `RPCRegistration.PluginCommand` names
it for a builtin. `StreamingPluginCommand(prefix)` answers it, so a reader of
the registry knows which plugin must run for the stream and its sample to
answer. `monitor interface rate` declares `show interface rate`, which the
iface plugin serves from its own rate tracker. With that plugin absent the
sample is refused (`ratesOf`, `iface.ErrRatePluginAbsent`): the refusal says
the interface plugin is not running, that Ze starts it only for a
configuration holding an `interface` section, and the command that adds one.
The surface parity check starts the plugin that declares the command before it
asks.

The surface predicate (`command.AnswerSurface`) reads the declaration, so the
MCP, REST and gRPC command list and the web admin tree leave a streaming-only
command out. The browser terminal completer offers it because that terminal
has a streaming transport. The surface parity check fails a sample command
whose one-shot answer carries no data.

The refusal is decided once, from the declaration, on both one-shot routes: the
dispatcher (`Dispatcher.Dispatch`, which MCP, REST, gRPC, the web console and a
plugin's `dispatch-command` use) and the wire-method route (`wrapHandler`).
The command's RPC handler is `StreamingOnlyRPC`, which answers an error if a
route ever skipped the refusal, never a reply.
<!-- source: internal/component/plugin/dispatch/handler.go -- OneShot, RegisterStreamingHandler, RegisterPluginStreamingHandler, StreamingPluginCommand, StreamingOneShot -->
<!-- source: internal/component/plugin/dispatch/streaming_only.go -- StreamingOnlyError, streamingOnlyRefusal, StreamingOnlyRPC -->
<!-- source: cmd/ze/hub/streaming_surface.go -- streamingPathsOff -->
<!-- source: internal/component/iface/cmd/interface_rate.go -- ratesOf -->
<!-- source: internal/component/iface/rate_command.go -- ErrRatePluginAbsent -->
<!-- source: cmd/ze/hub/surface_parity_test.go -- TestStreamingOneShotAnswersCarryData -->

#### Where a monitor command streams

Every monitor command streams live on the terminal surfaces below. Each surface
branches on a registry, never on a command name:

Registered rich views also expose an internal request-scoped headless driver,
`cli.RunBrowserView`. The caller supplies an authenticated factory binding and
bounded action/frame channels; view owners declare the controls and retain the
same model state, key handlers and data producers as the terminal. This driver
is a rendering/interaction seam; the browser transport still determines which
route opens it. It does not authorize commands or replace the dispatcher.
Dashboard detail failures appear in the shared view error zone, including a
denied detail request.
<!-- source: internal/component/cli/view_browser.go -- RunBrowserView -->
<!-- source: internal/component/cli/model_dashboard.go -- fetchPeerDetail -->

| Surface | Route |
|---------|-------|
| SSH exec (`ssh router monitor ...`) | `pluginserver.IsStreamingCommand` judges the command part, and `execMiddleware` hands the streaming executor (`sshStreamingExecutorFactory`, `cmd/ze/hub/service_ssh.go`) the line as typed, chain included, with the session's rendering. The executor reads the line with the dispatcher's resolver (`Dispatcher.ReadStreamLine`), accounts and authorizes the line as read, then runs the handler the one lookup answers from that line |
| `ze cli -c "monitor ..."` | The client streams when `pluginserver.IsStreamingCommand` holds (`internal/component/cli/client/main.go`): it sends the typed line with the rendering key set and presents only the presentation suffix (below) |
| SSH interactive and the `ze cli` TUI | The model opens a registered live view first (the dashboard for the bare `monitor bgp` only, `isDashboardCommand` in `internal/component/cli/model_dashboard.go`, and the `monitor ping` and `monitor traceroute` views). The typed line is admitted before the view starts (`openTypedView`, `internal/component/cli/view_admission.go`), through the session's live-view admission (`sshLiveViewAdmission`, `cmd/ze/hub/ssh_monitor_session.go`), which is `admitSSHStream` over the line read as a client that presents it (`StreamRenderingClientPresentation`, because the view presents its own chain, `\| save` included): accounted and authorized as read under the session's identity, and looked up. A refused line shows the refusal and opens no view, so a profile that denies `monitor bgp` but allows `show bgp` gets no dashboard and no poll. The accounting interval stays open while the view runs and closes when it ends, whichever path ends it: the view holds the interval (`viewAccounting`, embedded in every live view), `Model.Update` closes it once a message takes the view off the screen, `openTypedView` closes the interval of a view it replaces, and the session's end closes any left open. The attached console (`ze start --cli`) authenticates nobody and installs no admission. Any other streaming line, a `monitor bgp` line with a pipe operation or a word after it included, goes whole, chain included, to the session's monitor factory (`sshMonitorSessionFactory`, `cmd/ze/hub/ssh_monitor_session.go`). The factory admits it as the SSH exec executor does (`admitSSHStream`: read with the dispatcher's resolver, accounted and authorized as read under the session's identity, looked up once) and runs the handler registered for the typed command, so `monitor bgp \| limit direction received` runs the BGP monitor narrowed to received events and `monitor system netlink` the kernel event monitor. The session states the terminal rendering, as SSH exec does, and each line the handler writes is one line of the scrollback. A command that registers a `MonitorProvider` (`monitor traffic stat`) is drawn full-screen by its provider after the same admission, with the declared operations on its context |
| `ze monitor ...` | A registered local handler runs its live loop in-process (`monitor ping`, `monitor traceroute`), and any other command goes through `ze cli -c` |
| Browser CLI | `/cli/stream` checks the same streaming registry, then runs the judged raw handler through `serverStreamDispatcher`. A consumer negotiating `application/x-ze-cli-view+ndjson` can instead drive the registered shared view. Both use `serverStreamCommand` admission with the browser identity, accepted authorization policy and command accounting; other commands keep the normal terminal response |

### A command that holds a session

A command that attaches an operator to a live interactive program (such as a container shell) registers in the interactive command registry beside the streaming registry. One registry backs every surface:

| Registration helper | When to use |
|---------------------|-------------|
| `RegisterInteractiveHandler(prefix, oneShot, h)` | Built-in or host-owned interactive command served directly by the daemon |
| `RegisterPluginInteractiveHandler(prefix, oneShot, pluginCommand, h)` | Built-in interactive command whose handler forwards to `pluginCommand` in a plugin process |
| `RegisterPluginInteractiveProxy(pluginName, commandPrefix, oneShot)` | Static proxy registered before Stage 1 so `ze cli -c` and surface parity checks see a plugin-served interactive command before the plugin completes startup; Stage 1 restatement from the same plugin is idempotent |
| `(*SessionManager).RegisterDynamicPluginInteractive(pluginName, commandPrefix, oneShot)` | Dynamic Stage 1 registration of an external plugin's interactive command, removed by `UnregisterDynamicPluginInteractive` when the plugin exits |

Every interactive registration requires `oneShot` to be `InteractiveOneShotBounded` (`"bounded"`); empty or unknown forms are refused at registration and at Stage 1 (`validateInteractiveDecls`). Stage 1 also refuses `interactive-one-shot` on a non-interactive command.

<!-- source: internal/component/plugin/dispatch/interactive.go -- InteractiveOneShotForm, InteractiveOneShotBounded, RegisterInteractiveHandler, RegisterPluginInteractiveHandler, validateInteractiveOneShot, SessionManager, SessionManager.Open -->
<!-- source: internal/component/plugin/dispatch/interactive_plugin.go -- RegisterPluginInteractiveProxy, SessionManager.RegisterDynamicPluginInteractive, SessionManager.UnregisterDynamicPluginInteractive, SessionManager.EndPluginSessions -->
<!-- source: internal/component/plugin/stage1/stage1_validators.go -- ValidateInteractiveDecls -->

#### Derived bounded one-shot run

On one-shot surfaces (`SurfaceWebAdmin`, `SurfaceWebCompletion`, `SurfaceMCP`, `SurfaceREST`, `SurfaceShell`, and piped invocations on SSH exec or `ze cli`), `Dispatcher.Dispatch` runs `dispatchInteractiveBounded` through `SessionManager.runBounded`. It opens the session with no terminal (`Terminal: nil`), writes optional `input` text followed by EOF, enforces an optional `timeout` (`1..600` seconds, default `30` seconds via `InteractiveBoundedTimeoutDefault`), caps each output stream at 1 MiB (`InteractiveBoundedStreamLimitBytes`), and returns `InteractiveBoundedResult` with kebab-case fields: `exit-status` (omitted when signaled), `signal` (omitted when exited by status), `stdout`, `stderr`, `truncated`, `timed-out`, and `duration`. A plugin that dies mid-run fails the command with an operator error naming the plugin stop rather than returning partial output as success.

<!-- source: internal/component/plugin/dispatch/interactive_bounded.go -- InteractiveBoundedResult, ParseBoundedTimeout, Dispatcher.dispatchInteractiveBounded, SessionManager.RunBounded -->
<!-- source: internal/component/plugin/dispatch/interactive.go -- InteractiveBoundedTimeoutMinSec, InteractiveBoundedTimeoutMaxSec, InteractiveBoundedTimeoutDefaultSec, InteractiveBoundedStreamLimitBytes -->

#### Session limits, authorization, and lifecycle

`SessionManager.Open` accounts every command entered (RFC 8907 Section 8.3), refuses unquoted pipe chains on live sessions, checks authorization with `readOnly=false` (interactive sessions can change state on the target), validates arguments and terminal dimensions (`1..1000` cols and rows), validates handler-returned `InteractiveLimits`, records `audit.ActionSessionStart` before releasing `startGate` so no output byte leaves ahead of the start audit record, and starts idle and absolute timers. Limits are bounded to:

| Limit | Minimum | Maximum | Default |
|-------|---------|---------|---------|
| Terminal columns / rows | `1` | `1000` | surface default (`80x24` when omitted on CLI) |
| Idle timeout | `30s` | `86400s` (24 h) | `15m` (`InteractiveIdleTimeoutDefault`) |
| Absolute timeout | `60s` | `86400s` (24 h) | `8h` (`InteractiveAbsoluteTimeoutDefault`) |

Input resets the idle timer; output resets the idle timer as well. `SessionManager.Stop` closes all active sessions with `InteractiveEndDaemonStopping` and blocks until every relay, audit record (`audit.ActionSessionEnd`), and accounting interval finishes. Closed end reasons are `exited`, `signaled`, `client-closed`, `idle-timeout`, `absolute-timeout`, `daemon-stopping`, `plugin-stopped`, `operator-closed`, `container-stopped`, and `error`.

<!-- source: internal/component/plugin/dispatch/interactive.go -- InteractiveTerminal, InteractiveLimits, InteractiveEndReason, InteractiveStream, InteractiveSignal, DefaultInteractiveLimits, SessionManager.Stop, InteractiveSession.WriteInput, InteractiveSession.onIdleTimer, InteractiveSession.onAbsoluteTimer, InteractiveSession.finalize -->

#### Where an interactive command runs

`command.AnswerSurface` classifies interactive commands separately from streaming commands: `SurfaceSSH`, `SurfaceCLI`, and `SurfaceGRPC` return `OfferInteractive`, while `SurfaceWebAdmin`, `SurfaceWebCompletion`, `SurfaceMCP`, `SurfaceREST`, and `SurfaceShell` return `OfferMust` (running the derived bounded one-shot form). Declaring a command both interactive and streaming, streaming-only, or TUI-only, or declaring a view interactive, is refused.

| Surface | Route |
|---------|-------|
| SSH exec (`ssh router <cmd>`) | `execMiddleware` checks `!hasExecPipeChain(input) && s.isInteractiveCommand(input)` and hands unpiped lines to `runInteractiveExec`. PTY requests carry `Term`, `Cols`, and `Rows`; piped exec lines stay raw stdin/stdout/stderr with no width-framed answer envelopes. Piped lines containing an unquoted `\|` fall through to one-shot dispatch so the derived bounded record can be formatted |
| SSH interactive and `ze cli` TUI | `wrapSessionModelWithInteractive` installs `cli.Model.SetInteractiveRunner`. When entered without a pipe chain, `startInteractiveSession` hands an `interactiveExecCmd` to Bubble Tea's `tea.Exec` so the terminal is released and restored around the session; because Bubble Tea v2 passes `os.Stderr` to `SetStderr` even over SSH, `interactiveExecCmd.Run` redirects stderr to stdout whenever a released stdout writer is attached. `teaProgramHandler` wraps SSH input in an `os.Pipe` read by a single `pumpSSHInput` goroutine, and `runCLIInteractiveSession` calls `sshSessionInput.DivertInput` to redirect bytes (and EOF) directly to the live session without stealing keystrokes during terminal hand-off |
| gRPC (`ZeService.Session`) | Bidirectional stream `zeServiceImpl.Session` requires an `open` message first, opens the handle via `s.engine.OpenSession`, returns `SessionOpened` with the active idle/absolute limits, relays input/resize/signal/close from `sessionRecvLoop`, streams output chunks, and sends the final `SessionExit` |
| REST, MCP, web terminal, shell | One-shot dispatch through `Dispatcher.Dispatch` runs `dispatchInteractiveBounded` and returns `InteractiveBoundedResult` |

When a session ends for a server-initiated reason (`idle-timeout`, `absolute-timeout`, `operator-closed`, `container-stopped`, `daemon-stopping`, or `plugin-stopped`), both SSH exec (`interactiveEndNotice`) and the interactive CLI (`cliInteractiveEndNotice`) write a plain-text close notice to stderr naming the reason (and the timeout setting to adjust for idle/absolute expiry).

<!-- source: internal/component/command/surface.go -- AnswerSurface, Surface.interactiveTerminal, OfferInteractive -->
<!-- source: internal/component/ssh/ssh.go -- execMiddleware, sshSessionInput, sshSessionInput.DivertInput, pumpSSHInput, teaProgramHandler -->
<!-- source: internal/component/ssh/interactive.go -- hasExecPipeChain, runInteractiveExec, interactiveEndNotice, interactiveExitCode -->
<!-- source: internal/component/cli/model_interactive.go -- interactiveExecCmd, interactiveExecCmd.Run, SetInteractiveRunner, startInteractiveSession -->
<!-- source: cmd/ze/hub/service_ssh.go -- sshInteractiveExecutorFactory, wrapSessionModelWithInteractive, inputDiverter, runCLIInteractiveSession, cliInteractiveEndNotice -->
<!-- source: internal/component/api/grpc/server.go -- zeServiceImpl.Session, zeServiceImpl.sessionRecvLoop -->

#### The stream route partitions in one lookup

Every caller of a streaming handler (the browser's `serverStreamCommand`, the
REST and gRPC streams' `apiStreamSource`, and the SSH exec executor, the
interactive session's monitor factory and its live-view admission, which
share `admitSSHStream`) reads
the typed line, chain included, once, then hands that line to
`pluginserver.GetStreamingHandlerRendered`. A caller that holds the dispatcher
reads it with `Dispatcher.ReadStreamLine`, which is
`command.ReadStreamLineWith` with the resolver `Dispatch` reads a one-shot
line with, so both routes judge the words after the same command. The session model reads no monitor line itself: it
hands the line as typed to its monitor factory.
Either reader goes through the one-shot route's
reader (`readDispatchLine`): one scan under the chain grammar, the tail judgment
("Arguments"), so a view word or a default selector's value becomes its pipe
stage (`monitor interface rate eth0` streams as `monitor interface rate |
limit name eth0`) and a refused word or `| limit` value is refused before the
stream opens, then the alias expansion and the partition of that canonical
line. The handler
receives the operations the monitor declares in `ValidatedArgs`
(`PipeOperations`), never a chain word among its arguments, and the handler
it answers writes every event through the residual chain (`RunStreamPipes`):
each newline event is formatted once, a final unterminated event is flushed
after producer success, and pending event bytes are limited to 4 MiB. A
larger event is refused without truncation. `| save` is refused before a
producer starts, because the daemon never writes a caller's file. Each caller
accounts and authorizes the line as read (`command.StreamLine.Text`), chain
tokens included, as `Dispatch` does: `monitor interface rate eth0` is
accounted and authorized as `monitor interface rate | limit name eth0`. A line for one
network instance is accounted whole and authorized as the bare command ("A line for
one network instance"). Each stream surface (`serverStreamDispatcher`,
`sshStreamingExecutorFactory`, `handlerMonitorSession.run`, and
`apiStreamSource`) places the accepted caller authorizer on the handler's
context via `plugin.WithCallerAuthorizer`. A
line the read refuses is accounted as typed and refused before
authorization, and no stream opens.
`TestEveryPipeSplitGoesThroughThePartition` refuses a reader of the streaming
registry that goes around the lookup.

The same handler holds a monitor's override to its generic's answer shape,
event by event. When the last operation the monitor declares on the line is
an override, each event the producer writes is judged before the residual
chain runs. A stream's rows are its events, so one event is one row:

| Override | Each event is |
|----------|---------------|
| `count` | one object holding an integer `count` |
| every other data operator | one JSON document, which is the row |

The events of `first N` and `last N` are not counted, because the engine
holds no stream whole. An event of another shape is not written: its refusal
stops the stream, names the monitor and the operation, and ends in `show
command help "<the monitor>"`. A blank line is no event and is not judged.
An override followed by another declared operation, and a line that ends in
the monitor's own operation, are not judged. The check runs inside
`StreamLine.Run`, so no stream site carries a copy of it.
<!-- source: internal/component/command/stream_line.go -- StreamLine.Run -->
<!-- source: internal/component/command/pipe_partition.go -- overrideEventJudge, checkCountEvent, checkRowEvent -->

| Rendering (`command.StreamRendering`) | Stated by | The daemon applies |
|----------------------------------------|-----------|--------------------|
| `StreamRenderingEngine` | the browser, REST, gRPC | the whole residual chain, in the default format when the chain names none; a line whose residual chain is empty passes the events unchanged: a line with no chain, and a line whose chain holds only operations the command declares (`monitor bgp \| limit peer 10.0.0.1`, and `monitor bgp 10.0.0.1`, rewritten into it), which the handler consumes, so they do not count as a chain |
| `StreamRenderingTerminal` | SSH exec without the rendering key | as above, and a line whose residual chain is empty is rendered in the default format too |
| `StreamRenderingClientPresentation` | SSH exec with the rendering key; the line-mode monitor of an interactive SSH session and of the `ze cli` TUI, which presents the suffix itself as the `ze cli` monitor does (`presentMonitorSession`, `cmd/ze/hub/ssh_monitor_session.go`), so `monitor event` shows the monitor event formatter's compact lines there too | every operation before the presentation suffix; the events stay data for the client |

**Each event is one row of the stream.** The daemon runs the chain over one
event at a time (`applyStreamEventPipes`), so `| match` keeps or removes a
JSON event whole, by its values, as it judges one row, and never searches
the event for rows of its own: a BGP OPEN event's body is a map of objects
that the one-shot row finder would take for rows keyed by identity. The same
document answered by a one-shot command is the whole answer, matched row by
row, or refused by name when it holds no rows. A rendered event is matched
line by line, as text (`applyEventMatch`).

**The rendering key.** A client in another process holds no
`CallerIdentity`, so it states that it presents a stream through the SSH
session environment: `ZE_CLI_RENDER=client` (`sshclient.EnvCLIRender`,
`CLIRenderClient`), set by `sshclient.StreamPresentedCommand`, which the
`ze cli` monitor uses. `parseSessionRequest` reads it beside
`ZE_CONFIG_NAME` and `ZE_CLI_MODE`, on the exec channel and the interactive
one, and refuses any other value by name before a command runs. It is
honoured on the exec stream route only: a one-shot exec and the interactive
session render as without it. The key is untrusted input and hands over
presentation, never selection. The daemon applies every operation before the
PRESENTATION SUFFIX, the longest trailing run of operators the catalog marks
`Presentation` (the formats, `no-more`, `save`), found on the names as typed
before any alias is expanded, so an alias ends the suffix and the daemon
applies its whole expansion. The client applies the suffix alone
(`command.PresentStreamSuffix`): its format, or the monitor event formatter
when the chain names no format, and `| save`, which writes the operator's own
file. Both sides find the suffix with one function
(`presentationSuffixLength`), and the client reads the catalog alone, so it
never refuses an operation it has not heard of.

**The terminal width key.** `sshclient.ExecCommandStream` and
`sshclient.ExecCommand` send `ZE_CLI_WIDTH` (`sshclient.EnvCLIWidth`) through
`session.Setenv` when a screen shows local stdout: the terminal stdout is
connected to, or, when stdout is a pipe, the terminal the command was typed at
(`cliio.ScreenWidth`). `parseSessionRequest` validates
that key through `execCLIWidth` as an ASCII base-10 integer from `1` to `10000`.
Both exec and interactive routes refuse duplicate or invalid values by name.
When a PTY is attached, `pty.Window.Width` wins over `ZE_CLI_WIDTH`. The SSH
server passes `RenderOptions{Width: width}` into both
`ProcessPipesDefaultFormatCheckedWithOptions` and `RenderRecordsWithOptions`.
<!-- source: internal/component/cli/sshclient/terminal.go -- EnvCLIWidth, sendCLIWidth -->
<!-- source: internal/component/ssh/session.go -- parseSessionRequest, execCLIWidth -->
<!-- source: internal/component/command/pipe.go -- RenderOptions, ProcessPipesDefaultFormatCheckedWithOptions -->
<!-- source: internal/component/command/render_records.go -- RenderRecordsWithOptions -->

| Line, with the key set | The daemon applies | The client applies |
|------------------------|--------------------|--------------------|
| `monitor x \| match up \| save f` | `match` | the default format, `save` |
| `monitor x \| match up \| table \| save f` | `match` | `table`, `save` |
| `monitor x \| json \| match up` | `json`, then `match` | nothing |
| `monitor x \| top-talkers \| save f` (the monitor's own operation) | `top-talkers`, in the handler | the default format, `save` |
| `monitor x \| brief \| save f` (`brief` an alias) | the whole expansion of `brief` | the default format, `save` |
<!-- source: internal/component/plugin/dispatch/handler.go -- GetStreamingHandlerRendered, IsStreamingCommand -->
<!-- source: internal/component/command/stream_line.go -- ReadStreamLine, StreamRendering, presentationSuffixLength, PresentStreamSuffix -->
<!-- source: internal/component/command/pipe_stream.go -- RunStreamPipes, streamPipeWriter.Write -->
<!-- source: internal/component/command/pipe.go -- applyStreamEventPipes, applyEventMatch -->
<!-- source: internal/component/ssh/session.go -- parseSessionRequest -->
<!-- source: internal/component/cli/sshclient/terminal.go -- EnvCLIRender, CLIRenderClient -->
<!-- source: cmd/ze/hub/server_stream.go -- serverStreamCommand -->

Raw browser consumers can request
`Accept: application/x-ze-cli-output+ndjson` on the same route and dispatch.
Data frames carry base64 producer bytes in `data` with `done: false`; dispatch
completion carries `done: true` and an optional actionable `error`. A complete
result requires that final frame without an error, so producer text beginning
with `error:` stays ordinary output and a disconnected or canceled stream stays
incomplete. The producer budget is 4 MiB, chunks are at most 32 KiB, encoded
frames are at most 64 KiB and socket writes have a five-second deadline. A
pre-output authorization refusal remains HTTP 403; unhandled finite commands
keep their JSON response. Unnegotiated raw consumers retain flushed text.
<!-- source: internal/component/web/cli_output.go -- acceptsCLIOutput, cliOutputWriter.Write, cliOutputWriter.finish -->

The streaming handlers of the three commands that also own a live view:

| Command | Streaming handler | Producer | One-shot answer |
|---------|-------------------|----------|-----------------|
| `monitor bgp` | `streamBGPMonitor` (`internal/component/bgp/plugins/cmd/monitor/register.go`) | `StreamMonitor` over the daemon's monitor set: a header, then one line per BGP event | `OneShotStreamingOnly` |
| `monitor ping` | `streamMonitorPing` (`internal/component/ping/cmd/monitor.go`) | `NewPingSession`: one line per probe, the text `ze monitor ping` prints | `OneShotSample`: the rows of a bounded run (the requested count, else 5) |
| `monitor traceroute` | `streamMonitorTraceroute` (`internal/component/traceroute/cmd/monitor.go`) | `NewTracerouteSession`: one block per probe round, with a one-second pause between rounds | `OneShotSample`: one probe round, as `show probe-round` |

`TestEveryMonitorCommandStreams` reads every monitor command from the streaming
prefixes, the live views and the YANG paths under `monitor`, and fails any one
a surface would answer once instead of streaming.
<!-- source: internal/component/bgp/plugins/cmd/monitor/register.go -- streamBGPMonitor -->
<!-- source: internal/component/ping/cmd/monitor.go -- streamMonitorPing, handleMonitorPing, writePingRows -->
<!-- source: internal/component/traceroute/cmd/monitor.go -- streamMonitorTraceroute, writeTracerouteRounds -->
<!-- source: cmd/ze/hub/monitor_streams_test.go -- TestEveryMonitorCommandStreams -->
<!-- source: cmd/ze/hub/server_stream.go -- serverStreamDispatcher -->
<!-- source: internal/component/web/cli_stream.go -- HandleCLITerminalStream -->

#### Netlink Monitor

Stream kernel route, link, and address change events as one JSON line per event. Replaces `ip monitor` on gokrazy appliances.

```
monitor system netlink                   # All netlink groups (route + link + address)
monitor system netlink route             # Route changes only
monitor system netlink link              # Link state changes only
monitor system netlink address           # Address changes only
monitor system netlink all               # Explicit all (same as no argument)
```

Wire method: `ze-iface:monitor-system-netlink`. Linux only; returns "not available on this platform" on other OSes.
<!-- source: internal/component/iface/cmd/monitor_netlink_linux.go -- streamNetlinkMonitor -->
<!-- source: internal/component/cli/model_dashboard.go -- isDashboardCommand -->

### System Commands

```
system help              # Show help (uses dispatcher, includes plugin commands)
system version software  # Show Ze version
system version api       # Show IPC protocol version
show system subsystem list    # List available subsystems with stage, running, command-count, process-mode, and pid (when forked)
system command list      # List all commands (builtin + plugin)
system command list verbose  # List with source (builtin/process name)
system command help name "<name>"    # Show command details; the bare "<name>" is accepted too
system command complete partial "<partial>"  # Complete command names; the bare "<partial>" is accepted too
system command complete args "<cmd>" [<completed>...] ["<partial>"]  # Arg completion; no partial lists every candidate
```
<!-- source: internal/core/ipc/yang/ze-system-api.yang -- system RPCs -->

`show system subsystem list` is answered by one builder
(`SystemSubsystemListResponse`), returning `{"subsystems": [...], "count": N}`.
Each row carries `name`, `stage`, `running`, `command-count` (from the
dispatcher registry), and `process-mode` (`"internal"` for in-daemon plugins or
`"external"` for forked separate-process or external plugins, via
`pluginProcessMode`). Forked processes with a live OS PID also carry `pid`;
in-daemon rows and unstarted forked rows omit `pid`.
<!-- source: internal/component/plugin/server/system.go -- SystemSubsystemListResponse -->
<!-- source: internal/component/plugin/server/runtime_inspect.go -- pluginProcessMode -->
<!-- source: internal/component/cmd/show/system.go -- handleShowSystemSubsystemList -->

A builtin whose argument names runtime state declares an `ArgCompleter` in its
`RPCRegistration`; `system command complete args` answers it from the daemon,
and `system command list` marks the command `completable`, so the
attached console sends that query at Tab. The completer of an SSH session, which
`ze cli` opens too, calls it in the daemon's own process (`docs/architecture/cli/command-completion.md`). A
plugin command that declared itself completable is answered by its plugin.
<!-- source: internal/component/plugin/dispatch/arg_completion.go -- ArgCompleter, BuiltinArgCompletions, WireArgCompletion -->
<!-- source: internal/component/plugin/server/system.go -- handleSystemCommandComplete, handleArgComplete, commandRows -->

A builtin that changes state an operator must be able to trace declares an
`AuditAction` (an `audit.Action*` value) in its `RPCRegistration`. After a
successful run the dispatcher records one audit entry under that action, with
the command line through `config.DisplayCommand` as its detail, so a credential
value and the value after `content` read as the placeholder. A refusal or a
handler error records nothing, and a registration that declares no action is
not audited: the dispatcher never picks the audited commands by their text.
`request reload` declares `daemon-reload`, `delete data key` and
`update data key` declare `data-key-change`, and `update data config` declares
`data-config-import` (`docs/guide/audit.md`). A plugin command has no such
declaration: `pkg/plugin/sdk` carries none, so the audit log records no plugin
command.

A builtin that must also know which lines Ze refused declares `ObserveRefusal`
beside it. Ze calls that observer once for each line that names the command and
that nothing ran: no handler, streaming handler, protocol provider or interactive
session started. A command that started and then failed or timed out is not
reported. The observer gets the registered path, the values typed in the path,
the authenticated caller, the surface, the operation identifier, the time of the
refusal and one of four kinds:

| Kind | The line was refused because |
|------|------------------------------|
| `authorization` | a policy, a scope or a bus permission does not allow it |
| `line` | a word is missing, wrong or left over, or a flag or a pipe is not accepted |
| `endpoint` | the place it was given to cannot run this kind of command, such as a monitor on a surface that answers once |
| `unavailable` | the line has no fault, but Ze cannot run it now, such as when four handlers of the command hang |

It never gets the typed line or a word of the argument. A path value that its leaf
refuses is left out, and a credential reads as the placeholder. A line that names
no builtin is reported to nobody, and Ze does not look it up a second time: that
covers a misspelt word, an open quote and a plugin's command.
<!-- source: internal/component/plugin/dispatch/refusal_observer.go -- RefusalObserver, RefusedCommand, RefusalKind, reportRefusal, refusedPathValues -->
<!-- test: internal/component/plugin/dispatch/refusal_observer_test.go TestCommandRefusalObserver -->

The dispatcher queues the report before it returns the refusal, and a goroutine of
its own calls the observer afterwards. So the observer can neither delay nor change
the answer, and the caller can read the refusal before the observer got the report.
A record takes its time from the report (`RefusedAt`), not from the call. The
observer must return at once, because it gets one report at a time and the others
wait behind it.

Some reports are lost, and the refusal itself never is:

| What is lost | When | What the operator sees |
|--------------|------|------------------------|
| A new report | 256 reports wait, or 64 of the same account. Callers with no account name count as one account | A warning in the log at the first loss, with the command and the account of that report. A second one when the queue is empty, with the number lost. `ze show errors` lists one `doctor-internal-defect` event about `refusal-observer` in a minute at most |
| One report | The observer panics on it | The crash record ([crash capture](https://github.com/ze-software/ze/blob/main/docs/architecture/diagnostics/crash-capture.md#recovered-panics)) |
| Every report that still waits | Ze stops | Nothing |
<!-- source: internal/component/plugin/dispatch/refusal_reporter.go -- refusalReporter, refusalQueueMax, refusalAccountMax, warnReportsLost -->
<!-- source: internal/component/plugin/dispatch/refusal_observer.go -- RefusedCommand -->
<!-- test: internal/component/plugin/dispatch/refusal_observer_test.go TestRefusalObserverNeverHoldsACommand -->
<!-- test: internal/component/plugin/dispatch/refusal_observer_test.go TestRefusalQueueSharesItsRoomAndSaysWhatItDrops -->
<!-- test: internal/component/plugin/dispatch/refusal_observer_test.go TestRefusalCarriesItsOwnTime -->

`Dispatch` and the interactive session manager report what they refuse. A place
that refuses a line before it hands it to either calls
`Dispatcher.ReportRefusedLine`, once: the two forms in which a plugin runs a
command, the wire call, the stream entry points, SSH exec, the interactive SSH
session, the attached console, the AI assistant, the web pages, REST, gRPC, and
MCP all report through the same rule. Every function that
resolves a line to its command has a row in `lineCallers`, which says who reports
for it, and a new one without a row fails `TestEveryLineCallerIsDeclared`.
<!-- source: internal/component/plugin/dispatch/refusal_observer.go -- ReportRefusedLine -->
<!-- source: internal/component/plugin/server/dispatch.go -- dispatchCommandPeerResponseInInstance, dispatchCommandArgsResponseInInstance -->
<!-- source: internal/component/plugin/server/server.go -- wrapHandler -->
<!-- test: internal/component/plugin/dispatch/line_callers_test.go TestEveryLineCallerIsDeclared -->
<!-- test: internal/component/plugin/server/refused_line_observer_test.go TestServerRefusedLineObserver -->

A command that needs bytes held on the caller's side takes them base64-encoded
in an argument named `content`, as `update data key <key> content <base64>`,
`update data config name <name> content <base64>` and the
`show config supplied` commands below do. The two `update data` leaves
declare `ze:keyword-only`, so the bytes are read after the word `content` and
never from a stray word: `update data key <key> <word>` is told `content` is
missing. `show config supplied validation content <base64> name <label>` is how
the local `ze config validate <file>` has the running daemon judge a config
that declares an external plugin: the daemon reads a named file only from its
own config directories (`command.CallerPath`), so the local command sends the
file's bytes, `name` carries the file's base name as a label for the daemon's
messages, and nothing is read on the daemon's host. Its larger-value route is
`show config validation file <path>`, for a file inside those directories
(`docs/architecture/config/yang-config-design.md`,
"`ze config validate` asks the running Ze first"). The local `ze config fmt`,
`dump`, `diff` and `graph` send their own supplied form the same way, and draw
the answer with their local renderer (the same page, "`ze config fmt`, `dump`,
`diff` and `graph` take the same route"). No surface has a
second input channel, so the argument is the same on SSH, REST, gRPC, MCP and
the web. Each leaf declares the bound, 261,120 base64 characters (195,840 bytes
of content), which is what one SSH packet carries with the rest of the
command: an SSH exec request is a single packet of at most 256 KiB, and the
local `ze data write` and `ze data import` reach the daemon that way. Each
leaf's own error message says what to do with a larger value: the offline
`ze data write` for a key, `request data restore path <file> config` for a
config. The value after
`content` is never recorded and never echoed in a refusal
(`redact.Command`, `redact.IsCredentialKeyword`).
<!-- source: internal/component/config/storage/yang/ze-data-cmd.yang -- update data key, leaf content -->
<!-- source: internal/component/config/storage/yang/ze-data-cmd.yang -- update data config, leaf content -->
<!-- source: internal/plugins/config-cli/yang/ze-config-cli-cmd.yang -- supplied-content, leaf content -->
<!-- source: internal/component/config/cli/daemon_route.go -- suppliedQuestion.line, sentLabel -->
<!-- source: internal/component/plugin/dispatch/handler.go -- RPCRegistration.AuditAction -->
<!-- source: internal/component/plugin/dispatch/command.go -- recordCommandAudit, LoadBuiltins, loadBuiltinsWithAliases -->

#### Caller-supplied configuration inspection

The config CLI owner registers `show config supplied dump`, `validation`,
`fmt`, `graph`, `diff`, `migrate`, `fix-plan` and `source`. Each takes a required `content` argument through
the same dispatcher as its file-based counterpart. A single-source command
receives padded base64 of native configuration bytes. Its optional `name`
is a basename used only in diagnostics; the default is `supplied.conf`.

`migrate` returns the set form by default, or nested blocks with `format
hierarchical`, through the converter `ze config migrate` uses. `fix-plan`
returns the diagnostic repair plan `ze config fix --plan` produces, including
the plan of an invalid configuration. `source` returns the unexpanded source
tree with parsed secrets masked; optional `path` contains quoted configuration
path words. A missing subtree refuses rather than returning the whole source.
The exact bytes a caller supplied remain readable when they cannot parse, so
the caller can repair them. The corresponding file forms, `show config
migrate`, `fix-plan` and `source`, take `file` and confine remote host filenames
through `CallerPath`. A remotely read source that cannot parse is refused
because its secret leaves cannot be masked.
<!-- source: internal/component/config/cli/config_supplied_tools.go -- suppliedMigrate, suppliedFixPlan, sourceBytesAnswer, fileToolAnswer -->
<!-- source: internal/component/config/cli/cmd_migrate.go -- configMigrateBytes -->
<!-- source: internal/component/config/cli/cmd_show.go -- sourceEditorAnswer -->

Detached editing uses `show config supplied set`, `activate`, `deactivate` and
`replace`. These operations return configuration text; they do not publish it
into a source file, store or live candidate. Each takes one encoded JSON object
with `before` and `after` strings. For the three editing verbs, `before` is the
source configuration and `after` is exactly one matching editing command, such
as `set bgp router-id 192.0.2.1`. Multiple lines, pipes and a different leading verb
are refused before the operation runs. Assigned values remain inside masked
`content`, rather than a separate value argument that command records might
disclose. For `replace`, both strings are complete configuration sources and
the shared transition validator checks the replacement before serialization.
Its warnings remain in the diagnostics for both serialized output and the
masked diff returned by `dry-run`; serialization warnings follow them. The
file counterparts take a confined
`file` and `content` containing the encoded editing command or replacement
bytes. Both routes use the same Editor operations and Save serializer as the
local file/stdin tools. Only the local adapters choose file publication.
The shared validator's complete value refusal keeps its original problem,
explanation and correction on both routes. The editor's schema mask applies to
each part before it is returned; adapters add no second explanation or fix.
Parse and activation failures are complete operator errors at their owning
Editor calls. Parser line numbers and `load:` context, or the activation verb,
remain in the problem; a native correction remains the final fix. Plain or
joined failures retain their whole cause and receive the operation's recovery
step before either route renders them.
An activation refusal also retains a rejected key's typed schema facts, so an
editor in a context can frame the same correction with its relative invocation.
<!-- source: internal/component/config/cli/config_detached.go -- suppliedMutation, detachedStatement, applyConfigSet, applyConfigActivation, detachedReplaceAnswer, detachedEditorAnswer -->
<!-- source: internal/component/cli/editor_load.go -- ParseLoad, loadParseRefusal -->
<!-- source: internal/component/cli/editor_activation.go -- ApplyActivation, activationRefusal -->
<!-- source: internal/component/config/cli/cmd_set.go -- cmdSetImpl -->
<!-- source: internal/component/config/cli/cmd_deactivate.go -- runDeactivateLike -->

Dump and graph refusals retain the parsing or resolution error and name a
validation command as the next step. Formatting a file that cannot be written
retains any earlier password warnings before the actionable write error.
Formatting `check` still answers its completed check with exit 1 and the
existing `needs formatting` diagnostic when the source needs changes.
The existing file commands retain their confined daemon paths, local stdin
and revision grammar.
<!-- source: internal/component/config/cli/register.go -- registerSuppliedCommands -->
<!-- source: internal/plugins/config-cli/yang/ze-config-cli-cmd.yang -- supplied-content, supplied-source, show config supplied -->

For `diff`, decoded content is one JSON object with required `before` and
`after` string fields, each containing native configuration text. Missing,
duplicate, unknown and nonstring fields, invalid UTF-8 and trailing data are
refused. The combined envelope has the same 195,840-byte limit as a single
input. Both sources remain under the masked `content` keyword in history,
transcripts and accounting. `command.DecodeContent` enforces the common
261,120-character bound before decoding; the existing store-update handlers
use this codec too.
<!-- source: internal/component/config/cli/config_supplied.go -- suppliedPair, suppliedHandler -->
<!-- source: internal/component/command/content.go -- DecodeContent, ContentEncodedMax, ContentOctetsMax -->
<!-- source: internal/component/config/storage/cli/data_rpc.go -- handleDataKeyUpdate -->
<!-- source: internal/component/config/storage/cli/data_rpc_config.go -- handleDataConfigUpdate -->
<!-- source: internal/core/redact/redact.go -- IsCredentialKeyword, Command -->

`show config supplied completion` takes the same bounded JSON envelope with
`configuration` and `input` string fields. The source and editing text stay
together inside masked `content`; editing text can itself contain a secret.
Optional `context` is a slash-separated configuration path. Without `ghost`,
the document contains `completions`, preserving each native candidate's text,
type, short help and description. With `ghost`, the blob contains the native
ghost text followed by a newline. The local file/stdin command and supplied
command share schema selection, parsing and the completion producer. Declared
external programs are never started to answer a completion request.
<!-- source: internal/component/config/cli/cmd_completion.go -- completerForBytes -->
<!-- source: internal/component/config/cli/config_supplied_utilities.go -- suppliedCompletion -->

`show secret encode` and `show secret decode` take padded base64 `content`
containing the caller's literal operand. Their optional `trim-line-ending`
flag applies the standalone stdin rule; the default preserves every operand
byte. Both return a blob with the standalone final newline and use the same
codec and refusals as `ze secret`. These commands disclose the requested
conversion result to the caller, including decoded plaintext, but never read
host secrets. Their modeled sensitive content is masked in history and
accounting, and refusals do not echo the private operand.
<!-- source: internal/component/config/cli/register_supplied_utilities.go -- init -->
<!-- source: internal/component/config/cli/config_supplied_utilities.go -- suppliedCompletion, suppliedSecret -->
<!-- source: internal/plugins/config-cli/yang/ze-config-utilities-cmd.yang -- show config supplied completion, show secret -->

Comparison has the same scope as the local file command: every root of the
two configurations, the `bgp` block as resolved values and every other root as
written, such as a changed `system host`, plus schema-declared ordered-list
ordering, with every secret masked.
<!-- source: internal/component/config/cli/cmd_diff.go -- parseAndResolve -->
<!-- source: internal/component/config/infra/diff.go -- DiffConfigs, diffListOrders -->

File and supplied inputs share their parsing, resolution, validation,
formatting, inactive pruning, comparison and secret-display producers. Dump
retains `strip-private`; fmt retains `check` and `diff` and has no write option.
The supplied route opens no file, store or candidate, applies no environment
block and checks the original caller's cancellation. Shared authorization,
accounting and answer-shape pipe rules remain in force.
<!-- source: internal/component/config/cli/config_supplied.go -- suppliedHandler, suppliedDump, suppliedValidation, suppliedFmt, suppliedGraph, suppliedDiff -->

Input bounds do not bound generated output: conversion to set form can repeat
long source paths. The shared byte-answer boundary refuses a remote Blob larger
than `BlobRemoteOctetsMax` (8 MiB), with no oversized payload and a local command
as recovery. The local converter retains its file/stdout behavior. The same
boundary checks cancellation before and after production for both supplied
bytes and the file counterparts.
<!-- source: internal/component/config/cli/config_supplied.go -- suppliedAnswer -->
<!-- source: internal/component/command/blob.go -- BlobRemoteOctetsMax -->

`show config environment-validation` answers a typed validation verdict over
the answering process's registered environment types and recorded range
failures. `ze config validate --limit environment` shares that authority and
returns exit 1 for invalid values; `-q` keeps the local invocation silent.
Secret values never enter the diagnostics. Configuration list and history
adapters share `configListRows` and `configHistoryRows`; their root text
presentations no longer repeat storage traversal. A configuration list is
returned only after every required store listing and selected loose-file
directory can be read. An absent optional search directory is allowed;
storage failures, an unreadable search directory or an unavailable working
directory refuse the list with its cause and `ze doctor` as the next check.
No partial configuration list is printed or published on those failures.
<!-- source: internal/component/config/cli/config_environment.go -- environmentValidationAnswer -->
<!-- source: internal/component/config/cli/cmd_validate.go -- validateEnvironment -->
<!-- source: internal/component/config/cli/config_inventory.go -- configListRows, configHistoryRows -->

`show config validation file <file> pending` checks the saved `<file>.draft`
source, applied to the committed `<file>`: what is judged is the configuration
that a commit of every saved change would give. A committed file that does not
exist yet counts as empty. The local `ze config validate --pending <file>` shares
that source reader. The daemon confines the actual draft path, including symbolic links,
before reading it; permission to read the committed file does not admit an
outside draft. Standard input has no saved draft. `show config history file
<file>` declares its source explicitly and retains the positional file form.
<!-- source: internal/component/config/cli/config_validation_source.go -- readValidationSource -->
<!-- source: internal/component/config/cli/config_data.go -- dataValidate, dataHistory, fileLeafTokens -->
<!-- source: internal/plugins/config-cli/yang/ze-config-cli-cmd.yang -- show config validation pending, show config history file -->

`request data config rename old <name> new <name>` renames a complete inactive
stored configuration, including versions, pointers and saved editor records.
The storage owner refuses destination collisions and unfinished publication
intents. The daemon also refuses its running configuration identity and a
configured managed client's serving identity. `ze config rename <old-name>
<new-name>` calls the same transaction offline; a busy store sends the request
to its owning daemon and requires an acknowledgment of both requested names.
That route preserves the daemon's refusal and never removes the store lock.
<!-- source: internal/component/config/storage/rename_config.go -- RenameConfig -->
<!-- source: internal/component/config/storage/cli/data_rpc_rename.go -- handleDataConfigRename -->
<!-- source: internal/component/config/cli/cmd_rename.go -- cmdRenameThrough -->
<!-- source: internal/component/config/cli/config_rename_daemon.go -- renameConfigThroughDaemon -->

`request data config rollback name <name> revision <N>` selects the same
one-based history revision as `ze config history`. The storage owner verifies
the selected bytes and publishes a new active version, retaining the previous
active version as rollback. The daemon stages and reloads its running source.
Other stored configurations use the guarded storage transaction. Pending
confirmation, file publication and another staged candidate refuse the write.
<!-- source: internal/component/config/storage/rollback_config.go -- RollbackConfig -->
<!-- source: internal/component/config/storage/cli/data_rpc_rollback.go -- handleDataConfigRollback, rollbackDaemonConfig, configRolledBack -->

The local stored adapter uses that transaction offline and routes a busy store
through its owning daemon. It prints success only after the response matches
the requested name and revision and supplies both version identities and the
selected source time.
<!-- source: internal/component/config/cli/cmd_rollback.go -- cmdRollbackThrough, rollbackStoredConfig -->
<!-- source: internal/component/config/cli/config_rollback_daemon.go -- rollbackConfigThroughDaemon, configRollbackDaemonAnswer.selectedTime -->

Loose-file rollback retains its direct file behavior.
<!-- source: internal/component/config/cli/cmd_rollback.go -- cmdRollbackThrough -->

The primary graphical editor projects these registrations into native
file/paste inspection forms. It joins `registry.Meta.SuppliedInput` to the
actual command-tree argument definitions, composes the input once and dispatches
with the original authenticated identity, policy and cancellation. It does not
add another command list, open a daemon filename, create an editor or write
history. Failed validation retains its diagnostic data beside the original
error through the same operational formatter the browser CLI uses; the failure
remains incomplete.
<!-- source: internal/component/web/graphical_supplied_commands.go -- suppliedInspectionCommands, newSuppliedInspectionCommand -->
<!-- source: internal/component/web/graphical_supplied.go -- HandleSuppliedInspection -->
<!-- source: internal/component/web/cli_terminal.go -- executeTerminalOperationalResult -->
<!-- source: internal/component/config/cli/cmd_dump.go -- resolveDumpBytes -->
<!-- source: internal/component/config/cli/config_data.go -- validationBytesAnswerWithContext, diffAnswer -->
<!-- source: internal/component/config/cli/cmd_fmt.go -- fmtBytesAnswer -->
<!-- source: internal/component/config/cli/cmd_graph.go -- graphBytesAnswer -->
<!-- source: internal/component/config/cli/cmd_diff.go -- parseAndResolve -->
<!-- source: internal/component/config/infra/diff.go -- DiffConfigs -->

An input control discovers these capabilities through
`registry.Meta.SuppliedInput`, joined to the command's YANG arguments. The
descriptor names the content argument, optional label argument and ordered
JSON source fields; an empty field list means one raw input. Bounds, help and
label constraints come from the real argument definitions. A surface keeps no
separate command list, and the generic metadata imports no config domain.
The owner spells registration paths and summaries as literals, so the
source-based command and help contracts read the same declarations as runtime.
<!-- source: internal/component/command/registry/registry.go -- Meta.SuppliedInput, SuppliedInput -->
<!-- source: internal/component/config/cli/register.go -- registerSuppliedCommands -->

### Process Lifecycle Commands

```
request shutdown         # Gracefully shutdown (stop drain, then teardown and BGP Cease)
request restart          # Restart the daemon in place; keep the host running
request reboot           # Gracefully shutdown then reboot the system
show status              # Show process status
request reload           # Reload the configuration
request plugin restart <name>   # Restart a configured plugin, stopping it first if it runs (lifts a respawn-limit disable)
request data backup path <file> [spare <n>] [force]   # Back up the store to a file on the daemon host
request config artifact system snapshot             # Create a private full-store download transfer
request data restore path <file> config [name <n>] [client <c>]  # Restore one configuration from a backup
request data restore path <file> full                # Accept full recovery after clean shutdown and store close
delete data key <key>    # Remove one runtime-state key (meta/ outside meta/config/) through the daemon's store
update data key <key> content <base64>   # Write one runtime-state key from base64 bytes (at most 195,840 bytes) through the daemon's store
update data config name <name> content <base64>   # Import one config as a new version (at most 195,840 bytes), through the reload for the daemon's own config
show system reload | status   # Show how many config reloads have been processed
show system reload | history  # Show the bounded reload transaction journal (last 32)
show system watchdog        # Show daemon liveness watchdog status, hung handlers, and stalls
show config running         # Show the configuration the daemon applied
```

Selected restore returns the source name, destination name and active version,
with the path or artifact token identifying the source. For local restores,
the runtime owner applies the selected configuration together with its
validated saved filter inputs. Missing or invalid required records refuse
before staging. The optional `client` target accepts only configurations that
require no saved filter inputs because the managed protocol carries only text.
<!-- source: internal/component/config/storage/cli/data_rpc.go -- handleDataRestore, restoreSelectedConfigFromSource -->
<!-- source: internal/component/config/cli/artifact_restore.go -- artifactRestoreConfig -->

Standalone web mode binds the same store and full-recovery lifecycle without a
configuration reload owner. Full-store restore can be accepted there, but
applying a running configuration through restore, import or indexed rollback
is refused before a candidate is staged. The accepted full source is applied
only after web requests, command-owned resources and the original store finish
cleanly; a cleanup failure prevents replacement.
<!-- source: cmd/ze/hub/web_only_owner.go -- bindWebOnlyRecovery, shutdownWebOnly, webOnlyExitStatus -->
<!-- source: internal/component/config/storage/cli/data_rpc.go -- restoreDaemonConfig -->
<!-- source: cmd/ze/ze_core_start_recovery.go -- runOwnedDaemonStore -->

`request config artifact system snapshot` requires edit access because its
complete `.zefs` includes credentials and private keys. Its result is the
existing private transfer document (`transfer`, `total`, `next`, `complete`).
Read it with `show config artifact transfer read transfer <id> offset <n>` and
finish with `request config artifact upload abort transfer <id>`, including
after a failed read. A different account cannot read the transfer. Source
history, drafts and pending changes are preserved as raw keys; creation invokes
neither commit nor reload. The daemon must serve a store, and bounded snapshot
admission may refuse before creating output. The browser creation form uses
this command and downloads the resulting bytes directly.
<!-- source: internal/component/config/cli/artifact_system.go -- artifactSystemSnapshot -->
<!-- source: internal/plugins/config-cli/yang/ze-config-artifact-cmd.yang -- system, snapshot -->

#### show system reload | status (the reload fence)

Returns the reload generation counter as JSON:

```json
{"generation": 3, "last-outcome": "applied", "last-reload-at": "2026-07-16T09:12:44Z", "last-operation-id": "op-17"}
```

| Field | Meaning |
|-------|---------|
| `generation` | Reloads PROCESSED since daemon start. Starts at 0. |
| `last-outcome` | `applied`, `failed`, or `none` before the first reload. |
| `last-reload-at` | RFC3339 UTC completion time; empty string before the first reload. |
| `last-operation-id` | Optional correlation ID (`op-<N>`) of the most recent processed reload; omitted before the first reload. |

`generation` advances on **every** processed reload, including one that rejected
a change or changed nothing. That is what makes it a fence rather than a
statistic: a reload that rejects a change (l2tp refusing a listener rebind, for
example) leaves no other observable trace, so an observer wanting to assert "the
reload ran and correctly left this alone" has nothing else to wait on. It reads
`generation`, triggers the reload, polls until the value advances, then asserts.
Waiting on a timer instead makes the assertion pass vacuously against a reload
that had not started.

A reload refused with `ErrReloadInProgress` does not advance the counter: it was
queued, not processed, and the replay advances it.

The counter is observational only; nothing reads it to make a decision, so it
cannot change what a reload accepts or rejects. It reads under the leaf mutex
`reloadGen.mu` and never acquires `Server.txLock`.

<!-- source: internal/component/plugin/server/reload_generation.go -- counter state, outcome vocabulary, ReloadStatusWithOp -->
<!-- source: cmd/ze/hub/main_reload.go -- doReloadContext, the increment site, after engine.Reload -->
<!-- source: internal/component/cmd/show/reload_status.go -- handleShowSystemReload, reloadStatusData -->
<!-- source: internal/plugins/ospf/cmd_pipes.go -- pipeDecls -->

#### show system reload | history

Returns the newest-first bounded reload transaction journal (up to 32 entries,
optional `| first <N>` limit, and command-owned `| limit operation <id>` pipe filter)
under `reloadGen.mu` without ever acquiring `Server.txLock`:

| Field | Meaning |
|-------|---------|
| `entries` | Newest-first array of reload records; each entry carries `generation`, `operation-id`, `trigger`, `outcome`, `started-at`, `finished-at`, `duration-ms`, `changed-roots`, `tx-state` (`committed`, `aborted`, `rolled-back`, `no-op`), per-plugin `plugins` steps (`plugin`, `verify-ms`, `apply-ms`, `rollback-ms`, `status`, `error`), and optional top-level `error`. |
| `count` | Number of entries returned. |

<!-- source: internal/component/plugin/server/reload_history.go -- ReloadRecord, ReloadPluginStep, ReloadTrace -->
<!-- source: internal/component/plugin/server/reload_generation.go -- ReloadHistory -->
<!-- source: internal/component/cmd/show/reload_history.go -- reloadHistoryData -->

#### show system watchdog

Returns live status from the always-on daemon liveness watchdog
(`internal/core/watchdog`) and active/recent hung command handlers under leaf
locks without acquiring `Server.txLock`:

| Field | Meaning |
|-------|---------|
| `running`, `interval-ms`, `stall-threshold-ms`, `ticks`, `stall-count`, `last-tick-at` | Watchdog loop state (`2s` default tick, `5s` scheduler-drift stall threshold). |
| `probes` | Registered subsystem probes (including `config-tx-lock` flagging `txLock` held > `45s` and `command-handlers` flagging active hung handlers). |
| `hung-handlers` | Bounded 16-slot ring of `HungHandlerRecord` entries (`command`, `operation-id`, `started-at`, `timed-out-at`, `elapsed-ms`, `surface`, `actor`). |
| `recent-stalls` | Bounded 8-slot ring of `StallRecord` captures (`id`, `captured-at`, `probe`, `detail`, `stall-ms`, `trace-snapshot-id`, `goroutine-count`, `stacks-truncated`, `stacks` capped at `256 KiB`). |

<!-- source: internal/core/watchdog/watchdog.go -- Start, Stop, RegisterProbe, Status, StallRecord -->
<!-- source: internal/component/plugin/dispatch/command_timeout.go -- HungHandlerRecord, HungHandlers -->
<!-- source: internal/component/cmd/show/watchdog.go -- handleShowSystemWatchdog -->

#### show config running (the applied configuration)

`show config running` answers the configuration the daemon is running, as a
tree. The daemon reads it from its running tree, not from the config file. Only
a reload whose transaction committed replaces that tree, so after a refused
reload this command still shows the configuration in force, while the file
already holds the text the daemon refused.

Every secret leaf (`ze:sensitive` or `ze:bcrypt`) is replaced with
`/* SECRET-DATA */`. So is each secret inside the text of a template
(`ze:config-template`), and the rest of that text stays readable. A text that
does not parse is replaced whole. The answer leaves the daemon over SSH, REST
and gRPC, so it never carries the reversible `$9$` form that `show config dump` writes. A daemon
that holds no running tree yet refuses the command and says so. It never
answers an empty tree.

The JSON answer holds two kinds of reserved key that no config file contains.
A JSON object keeps no order, so a list of two or more entries has a sibling
key, the list name with an `@` prefix, that holds the entry keys in the order
the operator wrote them. A few lists accept a second entry under a key they
already hold, such as two `ipv4/unicast` lines in one `nlri` block. A JSON
object holds one member per key, so the second entry appears under a generated
key such as `ipv4/unicast#1`, and inside it the field `!list-key` holds the key
the operator wrote, as an array of one string. A YANG node name never starts
with `@` or `!`, so neither key can be read as a setting. Plugins receive the
same keys, and `docs/architecture/api/process-protocol.md` gives their full
contract.

```json
{"@nlri":["ipv4/unicast","ipv4/unicast#1"],
 "nlri":{"ipv4/unicast":{"operation":"add","ipv4-prefix":"10.0.0.0/24"},
         "ipv4/unicast#1":{"!list-key":["ipv4/unicast"],
                           "operation":"add","ipv4-prefix":"10.0.1.0/24"}}}
```

<!-- source: internal/component/config/tree.go -- Tree.ToRunningMap, Tree.toMap, the order key and the ListKeyField record -->
<!-- source: internal/component/config/running_map.go -- ActiveConfigMap, which removes only inactive intent -->

`show config dump` is a different command. It is a local-data command: it parses
the file it is given in the caller's own process, so it cannot say what a daemon
applied. Its `file` leaf is mandatory, so a line with no file is refused as a
missing argument, and the reason names `show config running`. REST
`GET /api/v1/config/running` and gRPC `GetRunningConfig` dispatch
`show config running`.

<!-- source: internal/component/config/cli/running_rpc.go -- handleShowConfigRunning, runningConfigView, errNoRunningConfig -->
<!-- source: internal/component/config/cli/register_running_rpc.go -- ze-config:show-config-running registration -->
<!-- source: internal/plugins/config-cli/yang/ze-config-cli-cmd.yang -- show config dump, leaf file -->
<!-- source: internal/component/config/cli/config_data.go -- dataDump, the refusal of a line that holds only an option -->
<!-- source: internal/component/api/rest/server.go -- handleConfigRunning -->
<!-- source: internal/component/api/grpc/server.go -- GetRunningConfig -->

### Peer Commands

```
show bgp                                                      # The whole BGP data: router figures, peer counts, RIB figures, peers[]
show bgp | summary                                            # Speaker header above a compact table of every configured peer
show bgp | status                                             # Health check over every configured peer
show bgp peer                                                 # The peer rows with full detail, a list (also | recursive)
show bgp peer | limit name Ze2                                # Same as show bgp peer Ze2
show bgp peer | limit asn 65001                               # All peers in remote AS 65001
show bgp peer | limit ip 127.0.0.2                            # Peers with this remote IPv4 address
show bgp peer | limit ip 2001:db8::2 | session-facts          # Session facts for this remote IPv6 address
show bgp peer | limit family <afi/safi>                       # Narrow peers to one address family
show bgp peer | limit name <name> | session-facts              # Structured ordered per-session facts (live + configured-only)
show bgp peer | limit name <name> | capabilities               # Short for | select name address state capabilities
show bgp peer | limit name <name> | statistics                 # Short for | select name address remote-as state up-down statistics
show bgp peer | limit name <name> | history                    # Show FSM transition history (omit | limit name for all peers)
show rib bgp | limit peer <sel>                               # Show peer Adj-RIB routes
request peer <selector> teardown <cease-subcode> [<message>]  # Disconnect peer with a Cease
request peer <selector> disable [<message>]                   # Hold the peer administratively down
request peer <selector> notify <code> <subcode> [<text>]      # Disconnect one peer with any NOTIFICATION
request peer <selector> notify <code> <subcode> hex <octets>  # The same, the Data field verbatim in hex
create bgp peer <address> asn <asn> local-address <ip|auto> [...] # Add a peer to the running daemon
delete bgp peer <name>                                        # Stop a peer, configured or created, and remove it from the running set
update bgp config                                             # Write the running peer set to the config file
request peer <sel> flush                                      # Wait for forward pool to drain (barrier)
```
<!-- source: internal/component/bgp/yang/ze-bgp-api.yang -- peer RPCs -->
<!-- source: internal/component/bgp/plugins/cmd/peer/yang/ze-peer-cmd.yang -- show bgp peer -->
<!-- source: internal/component/bgp/plugins/cmd/peer/peer.go -- registerBgpPeerPipes -->

On `show bgp peer`, `name` matches the configured peer name exactly, and a
leading `!` excludes one configured name. `show bgp peer Ze2` is short for
`show bgp peer | limit name Ze2`. A name such as `as65001` stays literal,
including in `!as65001`. `name` rejects commas, globs, whitespace, control
characters, CIDRs, and values longer than `PeerNameLenMax` (255 bytes). A
remote address under `name` gets a correction using `ip`. The `asn` key uses
`as-number` (decimal or dotted `asdot`, never `as<N>`) and compares the remote
AS on live and configured peers. The dispatcher converts dotted numbers to
decimal, so `1.10` and `65546` select the same peers. A peer with an unknown
remote AS matches neither.
<!-- source: internal/core/selector/selector.go -- ParsePeerName, ParsePeerIP, validIPZone, parseMultiIP -->
<!-- source: internal/component/bgp/plugin/register_limit_value_kinds.go -- checkPeerName, checkPeerIP, addressTypedAsName, checkASNumber -->
<!-- source: internal/component/bgp/plugins/cmd/peer/session_facts.go -- peerMatchesSelector, appliedPeerMatchesSelector -->
<!-- source: internal/component/bgp/plugins/cmd/peer/selector_refusal.go -- unmatchedSessionFactSelector -->

The `ip` key takes a remote IPv4 or IPv6 address, a comma-separated list of up
to 4096 addresses, an IPv4 octet pattern such as `192.0.2.*`, or `*`. A leading
`!` excludes a single address or IPv4 pattern (never `*` or a comma list).
`ip` rejects `host:port` so a port never silently widens to every session on
the same address, and rejects oversized or CLI-unsafe IPv6 zone identifiers.
`show bgp peer 127.0.0.2` selects the same peers as
`show bgp peer | limit ip 127.0.0.2`.
The address is the peer row's `address` field. If several sessions use that
address on different ports, each matches. Limits intersect. For example,
`show bgp peer | limit name edge1 | limit ip 192.0.2.1 | limit family ipv4/unicast`
selects only rows that match all three conditions.
<!-- source: internal/component/bgp/plugins/cmd/peer/peer.go -- registerBgpPeerPipes, peerLimitSelectors -->
<!-- source: internal/component/command/command_scope.go -- SelectByFirstAccepting -->
<!-- source: internal/component/bgp/plugins/cmd/peer/session_facts.go -- selectPeerEntries, filterSessionFactPeers, filterAppliedStaticPeers -->

The configuration links for peer details, capabilities and statistics
pass the selected row's key to `| limit name`. This identifies the peer
even when another session shares its remote address.
<!-- source: internal/component/bgp/config/resolve.go -- reservedPeerNames, validatePeerName -->
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- peer-detail, peer-capabilities, peer-statistics -->
<!-- source: internal/component/config/yang/coreyang/ze-extensions.yang -- extension related -->
<!-- source: internal/component/bgp/reactor/peer_stats.go -- incrEORSent -->

Doctor suggestions and the IRR filter use `| limit ip` when they hold a
remote address. The ExaBGP bridge uses the same key to inspect a neighbor.
<!-- source: internal/exabgp/bridge/bridge_event.go -- unsplitOperation, undecodedNLRI -->
<!-- source: internal/exabgp/bridge/bridge_declarations.go -- declaredCommandPrefixes -->
<!-- source: internal/component/bgp/plugins/filter_irr/doctor.go -- irrDiagnosticCodes -->

The IRR filter checks the session before asking the peer to send routes again.
It handles an absent peer separately from a failed query.
<!-- source: internal/component/bgp/plugins/filter_irr/readmit.go -- fixShowBGPPeerDetail -->
<!-- source: internal/component/bgp/plugins/filter_irr/readmit_engine.go -- sessionFromPeerAnswer -->
<!-- source: internal/component/bgp/plugins/gr/doctor.go -- grDoctorDiagnosticCodes -->
<!-- source: internal/component/bgp/plugins/gr/doctor_runtime.go -- fixShowBGPPeerPrefix -->
<!-- source: internal/component/bgp/plugins/rib/doctor_codes.go -- doctorDiagnosticCodes -->
<!-- source: internal/component/bgp/plugins/rib/doctor_runtime.go -- fixShowBGPPeerPrefix -->
<!-- source: internal/component/bgp/plugins/role/doctor_runtime.go -- fixShowBGPPeerPrefix -->
<!-- source: internal/component/bgp/plugins/role/register_doctor_codes.go -- doctorDiagnosticCodes -->
<!-- source: internal/component/bgp/plugins/rr/doctor.go -- peerDetailFix -->
<!-- source: internal/component/bgp/plugins/rs/doctor.go -- peerDetailFix -->
<!-- source: internal/component/bgp/plugins/watchdog/doctor.go -- fixShowBGPPeerPrefix -->
<!-- source: internal/component/bgp/reactor/doctor_codes.go -- doctorDiagnosticCodes -->

The dispatcher checks the form of each value. On every view of `show bgp peer`,
`handleBgpPeers` checks each selector against the peers the caller may see.
A plugin sees only the peers its `cli:show bgp peer` grant admits. A missing
peer and a peer hidden by that grant give the same refusal. It identifies
the unmatched selector and lists up to 16 visible peers, named peers first,
followed by the number of remaining peers. The suggested command selects the
first visible peer (`show bgp peer | limit name <name>`, or
`show bgp peer | limit ip <address>` when the first visible peer has no
configured name), or runs `show bgp peer` when none are visible.
The wildcard `*` and exclusions can return an empty list. So can selectors
that each match a peer but have no matches in common, or a family filter
that excludes every selected peer.
<!-- source: internal/component/bgp/plugins/cmd/peer/selector_refusal.go -- unmatchedPeerSelector, unmatchedSelectorResponse -->
<!-- source: internal/component/bgp/plugins/cmd/peer/summary.go -- handleBgpPeers -->
<!-- source: internal/component/bgp/plugins/cmd/peer/session_facts.go -- selectPeerEntries, admitsBusMessage -->

`show bgp`, its `| summary` and `| status` views, `show bgp peer`, and its
`| capabilities` and `| statistics` short names report two states for each
peer:

| Key | Meaning |
|-----|---------|
| `state` | BGP session state: `idle`, `connect`, `active`, `opensent`, `openconfirm` or `established`. A peer without a session reports `idle`. |
| `peer-state` | Ze peer lifecycle: `stopped`, `connecting`, `passive`, `established` or `idle-hold`. A passive peer waiting for an inbound session can report `state` as `active` and `peer-state` as `passive`. |
| `state-reason` | Reason code for the current state, or `none` when no reason applies. The codes are in `docs/architecture/behavior/peer-lifecycle.md`, "Current state reason". `address-wait` is a peer whose local address no interface has: `reason-detail` then names the address, and the peer starts when it is there. `filter-data-wait` is a peer that an import filter holds back until it has its data: `reason-detail` then gives the reason and the fix. |
| `reason-detail` | Additional reason text, when available. |
| `next-retry` | The next retry deadline as an RFC 3339 timestamp, when available. |

`show bgp peer | history` reports recorded transitions with uppercase names in `from`
and `to` and the recorded transition `reason`.
<!-- source: internal/component/bgp/plugins/cmd/peer/peer.go -- addPeerDetailFields, buildPeerHistoryResponse -->
<!-- source: internal/component/bgp/plugins/cmd/peer/summary.go -- handleBgpOverview, handleBgpPeers -->

`show bgp peer` answers one row per peer, a list, and bare `show bgp` holds the
same rows in its `peers` array. Two of its keys carry
what the operator configured to identify the peer, and each has one source:

| Key | Source | Empty when |
|-----|--------|-----------|
| `description` | The peer's `description` leaf, after the bgp, group and peer levels are merged (`PeerSettings.Description`, then `plugin.PeerInfo.Description`) | The configuration states no description. Nothing is derived from the name or the group |
| `group` | The group the peer is declared in (`PeerSettings.GroupName`, then `plugin.PeerInfo.GroupName`) | The peer stands outside any group |

Both keys are present on every row. The description is delivered to a running
peer by a configuration reload without a session restart, and the handler reads
it from the peer snapshot on each call. Only that snapshot carries it: the peer
object of a BGP event has `group` and no `description`.
<!-- source: internal/component/bgp/plugins/cmd/peer/summary.go -- handleBgpOverview, buildBgpOverviewResponse -->
<!-- source: internal/component/bgp/reactor/config.go -- parsePeerSettings -->
<!-- source: internal/component/bgp/reactor/reactor_api.go -- Peers -->
<!-- source: internal/component/bgp/reactor/peer_settings_apply.go -- hotSwappableSettings -->

`show bgp peer` reports each selected peer's effective `import-policy` and
`export-policy` chains — including built-in
`next-hop:auto`, `next-hop:self`, or `next-hop:unchanged` in `export-policy` —
rather than a separate session `next-hop` field (`session { next-hop }` is
removed). For plugin senders (including the ExaBGP wrapper's `status` query),
`selectPeerEntries` enforces canonical per-peer bus authorization against the
sender's compiled grant (`cli:show bgp peer` for `show bgp peer`, `cli:show bgp`
for bare `show bgp`) and refuses a zero-value sender fail-closed. The bus
message a plugin's line carries is the line as sent, so it is admitted when it
is the command's message or one below it at a word boundary: `show bgp summary`
arrives as `cli:show bgp summary` and `show bgp | status` as
`cli:show bgp | status`, both bare `show bgp`'s own lines (`admitsBusMessage`).
A message that is neither is refused, naming the message the command's peers
are granted on. Operator callers continue to see all matching peers.
<!-- source: internal/component/bgp/plugins/cmd/peer/session_facts.go -- selectPeerEntries, peerInspectionMissingSenderError -->

`show bgp peer | session-facts` returns the selected sessions in a `peers` list sorted by
`(address, configured-port, canonical-path)` rather than an address-keyed map,
preserving multiple peers sharing an IP on different ports and joining live
peers with authorized configured-only static peers. Each row carries neutral
kebab-case session facts (configured vs remote OPEN identities, capabilities,
families, per-direction ADD-PATH, selected-session message counts, and
validated receive-boundary NLRI counts) while excluding authentication
secrets. Live-only plugin queries authorize directly against the active
delivery graph; configured-only static peers authorize through a request-local
read-only preview guarded by the non-blocking `appliedGen` counter without
acquiring `txLock`.

A plugin query made while the applied bus grants can still change is refused
with `peer inspection refused for now: <activity>`. `Server.ConfigUnsettled`
names the activity: a config transaction, the restart or retirement of a named
plugin, a removal recovery, a peer rebuild, or a filter restore. The refusal is
`ErrReloadInProgress` to a caller that retries.
<!-- source: internal/component/bgp/plugins/cmd/peer/session_facts.go -- peerInspectionUnsettledError -->
<!-- source: internal/component/plugin/server/read_preview.go -- Server.ConfigUnsettled -->
<!-- source: internal/component/bgp/plugins/cmd/peer/peer.go -- init, addPeerDetailFields -->
<!-- source: internal/component/bgp/plugins/cmd/peer/session_facts.go -- selectPeerEntries, collectAuthorizedSessionFacts, buildSessionFactsResponse, buildSessionFactsRow, buildConfiguredOnlyFactsRow -->
<!-- source: internal/component/plugin/server/read_preview.go -- CaptureAppliedBusSnapshot, CompileReadOnlyDeliveryPreview, VerifyAppliedBusSnapshot -->

`show bgp peer | history` reads retained FSM transitions through the registered
BGP adapter. It uses the address and port of each selected peer, so sessions
that share an address have separate histories. Each row carries `address`,
`from`, `to` and `timestamp`, plus `name` when configured and `reason` when
recorded. No row has a `peer` field.
<!-- source: internal/component/bgp/reactor/reactor_api.go -- PeerFSMHistory -->
<!-- source: internal/component/bgp/plugins/cmd/peer/peer.go -- buildPeerHistoryResponse, buildPeerHistoryRows -->

`create bgp peer` (`ze-bgp:peer-create`) and `delete bgp peer`
(`ze-bgp:peer-delete`) change the running peer set and never write the
configuration file. `create bgp peer` requires `asn` and `local-address`
(`<ip | auto>`); omitting `local-address` is refused naming both forms, and
`0.0.0.0`, `::`, `::0` and `::ffff:0:0` are refused when `accept` is `false`. A
commit or a reload whose configuration does not declare a
created peer keeps it running: the reload leaves the created peers the
candidate does not name out of the running tree it compares against, so the
diff plans no removal, and carries them into the tree that replaces it.
`create bgp peer` accepts `endpoint <name>[,<name>...]` naming one or more bus
endpoints declared in the running configuration to grant send access to the
newly created peer beside their written `send` rules (in addition to the
creating participant's own endpoint); if any named endpoint is not declared in
the running configuration, the entire command is refused with an operator error
naming the unknown endpoint and no peer is created. When no bus rule matches a
created peer's path, the peer inherits its creating endpoint's `rib` lines.
`update bgp config` (`ze-bgp:peer-save`) takes no selector and makes the file state the whole running set: a created peer is
written in (including a central `bus { participant <path> { rib { ... } } }`
entry when the created peer carries inherited `rib` lines, so the saved config
loads back to the same RIB exchange policy), and a configured peer that was deleted is taken out.
<!-- source: internal/component/bgp/plugins/cmd/peer/create.go -- handleBgpPeerCreate, isDeclaredBusEndpoint -->
<!-- source: internal/component/bgp/plugins/cmd/peer/peer.go -- handleBgpPeerDelete -->
<!-- source: internal/component/bgp/plugins/cmd/peer/save.go -- handleBgpPeerSave, writeCreatedPeerInheritedRIB -->
<!-- source: internal/component/bgp/reactor/reactor_api.go -- reactorAPIAdapter.ReloadRunning, reactorAPIAdapter.AddDynamicPeerWithGrant -->

### Cache Commands (Ze)

> **Design history:** summary 148 was retired on 2026-08-01 and was not carried
> into `plan/learned/DESIGN-HISTORY.md`. That file's header gives the
> git-recovery route. What survives of the cache pattern is in its "BGP engine:
> wire encoding and RIB" > Load-bearing invariants: cache `Ack` and `Retain`
> are independent refcount axes, and engine cache ack is cumulative.

```
send bgp <sel> cached <id>          # Forward cached UPDATE to peers
request cache retain <id>           # Prevent eviction
request cache release <id>          # Allow eviction (reset TTL)
request cache expire <id>           # Remove immediately
show cache                          # List cached message IDs

# Batch variants (comma-separated IDs, max 1000):
send bgp <sel> cached <id1>,<id2>,...,<idN>        # Batch forward
request cache release <id1>,<id2>,...,<idN>        # Batch release
```

The cache commands enable route reflection via API:
1. Received UPDATEs are assigned a unique msg-id (per-UPDATE, not per-NLRI)
2. API outputs UPDATE info with msg-id
3. External process decides routing
4. The `send bgp <sel> cached <id>` command references msg-id (zero-copy when contexts match)
5. Cache entries expire after configurable TTL (default 60s) unless retained
<!-- source: internal/component/bgp/reactor/reactor.go -- cache forward -->

#### Fast-path typed SDK (rs-fastpath-3)

The text-RPC `send bgp <sel> cached <id>` path tokenises, parses, and walks the command registry on every call. Plugins that forward many cached UPDATEs per second (route server, future route reflector) use a typed SDK pair instead:

```go
Plugin.ForwardCached(ctx, input rpc.ForwardCachedInput) error
Plugin.ReleaseCached(ctx, ids []uint64) error
```

Both methods round-trip via `DirectBridge` when the plugin is in-process (zero socket I/O, no tokenisation, no command-registry lookup) and fall back to the `ze-plugin-engine:forward-cached` / `:release-cached` methods over the newline-framed plugin RPC connection when the plugin is out-of-process. The engine handler is `reactorAPIAdapter.ForwardUpdatesDirect` / `ReleaseUpdates`.

An intentional unbound call uses `ForwardCachedInput.Destinations`. A bound
call instead supplies the complete `Targets` set of original destination address,
Peer owner and UP session, with a bounded deadline. The two forms are exclusive.
The bound server joins every admitted target writer before acknowledging the
unique cached IDs once. An exact positive completion receipt proves settlement;
a transport error or generic cancellation receipt leaves the output unknown.
Use `ReleaseCached` to acknowledge an UPDATE without forwarding it.
<!-- source: internal/component/bgp/reactor/reactor_api_forward_batch.go -- ForwardUpdatesDirect, ReleaseUpdates, maxForwardDestinations -->

Per-source ordering, egress filter chains, AS-PATH prepend, next-hop policy, replay-on-new-peer, and every other forwarding invariant are preserved. Only the transport differs from the text-RPC path.
<!-- source: pkg/plugin/sdk/sdk_engine.go -- Plugin.ForwardCached, Plugin.ReleaseCached -->
<!-- source: pkg/plugin/rpc/bridge.go -- DirectBridge.ForwardCached, SetForwardCached -->
<!-- source: internal/component/bgp/reactor/reactor_api_forward_batch.go -- ForwardUpdatesDirect, ReleaseUpdates, maxForwardDestinations -->

### Log Commands (Ze)

```
show log levels                       # Show all registered subsystem log levels and descriptions
show log recent                       # Show recent buffered log records (supports | limit level, component, plugin, operation, state pending, host <addr>)
request log level <logger> <level>    # Change subsystem log level at runtime
```

Levels: `disabled`, `debug`, `info`, `warn`, `err`. Changes take effect immediately via `slog.LevelVar` atomic swap. Subsystems are populated from the self-registering `slogutil` catalog (dot-separated canonical names such as `bgp`, `bgp.peer`, `bgp.session`, `daemon`, `bgp.gr`, `rsvp.te`).
<!-- source: internal/plugins/log/yang/ze-log-cmd.yang -- log command YANG -->
<!-- source: internal/plugins/log/cmd/handlers.go -- handleLogLevels, handleLogRecent, handleLogSet -->

### Metrics Commands (Ze)

```
show metrics values       # Dump Prometheus text format output
show metrics list         # List metric names only (no values)
show metrics pool         # Use of each table of BGP route attributes, and dedup rates
```

`show metrics values` and `show metrics list` require telemetry to be enabled in config (`telemetry { prometheus { ... } }`). They return an error if the metrics registry is not available. `show metrics pool` does not need telemetry.

`show metrics pool` returns one row for each of the 11 tables in which `bgp-rib` stores route
attributes: `aggregator`, `as-path`, `attribute-list`, `cluster-list`, `communities`,
`ext-communities`, `labels` (MPLS label stacks), `large-communities`, `next-hop`, `other-attrs` and
`rib-out` (sent attribute blocks). Each value is stored once, and routes share it. An attribute that
is a number, such as MULTI_EXIT_DISC or LOCAL_PREF, has no table: it is in `attribute-list`.
<!-- source: internal/component/bgp/plugins/rib/pool/reference.go -- AllNamedPools, MakePaths, MakeLists -->
<!-- source: internal/component/bgp/plugins/rib/pool/attributes.go -- the tables of the attributes -->

| Key | Meaning | When to act |
|-----|---------|-------------|
| `live-slots`, `live-bytes` | Values in use | They follow the number of different attributes, not the number of routes |
| `waiting-slots`, `waiting-bytes` | Values that nothing uses any more, not freed yet, because a read can still see them. They are freed when later values are released | Some always wait: up to 256 in a quiet table, and up to 512 in `as-path`. Act when the number grows and does not come down. One read then lasts too long, and after 30 seconds `ze show doctor` reports `doctor-bgp-rib-long-read` |
| `free-slots`, `free-bytes` | Room in memory that Ze holds already, for the next values | No action. It grows when many routes are withdrawn, and new routes use it first |
| `intern`, `hits` | Values stored since the start, and those of them that were there already | None |
| `dedup-rate` | `hits` as a share of `intern` | None |

The answer also has `count` (the number of rows) and a `total-` key for each of the eight numbers.
<!-- source: internal/component/bgp/plugins/rib/poolcmd/pool_stats.go -- handlePoolStats, formatDedup -->
<!-- source: internal/component/bgp/attrtable/section.go -- Figures, queueRest -->
<!-- source: internal/component/bgp/plugins/rib/compaction.go -- reportLongRead -->

<!-- source: internal/component/cmd/metrics/yang/ -- ze-bgp-cmd-metrics-api.yang -->

### Peer Selectors

```
peer *                   # All peers
peer upstream1            # Specific peer by name
peer !upstream1           # All peers EXCEPT this one (for route reflection)
```
<!-- source: internal/core/selector/selector.go -- Selector -->

The `!<ip>` negated selector is useful for route reflection:
```
# Forward update to all peers except the source
send bgp !upstream1 cached 12345
```

> **Note:** Filter selectors (`[local-as ...]`, `[peer-as ...]`) from the ExaBGP
> multi-session draft are unsupported. The draft never became an RFC.

Not every command takes every selector. A command whose handler resolves its
selector through `ResolveSinglePeer` acts on one peer: the selector must resolve
to exactly one, and `*`, an exclusion or a selector matching several peers is
refused. The handlers that call it are the list, so grep for the function rather
than trusting a copy here; the source anchors below name each caller (among them
`teardown`, `notify`, `disable`, `enable`, `pause`, `resume`, `clear soft`,
`delete bgp peer` and `raw`). The YANG `selector` leaf of `ze-peer-cmd.yang` says
which commands act on every peer it matches.
<!-- source: internal/component/plugin/dispatch/command.go -- ResolveSinglePeer -->
<!-- source: internal/component/bgp/plugins/cmd/peer/peer.go -- teardown, remove, peerFlowControl -->
<!-- source: internal/component/bgp/plugins/cmd/peer/admin.go -- disable, enable -->
<!-- source: internal/component/bgp/plugins/cmd/peer/notify.go -- notify -->
<!-- source: internal/component/bgp/plugins/cmd/raw/raw.go -- handleRaw -->
<!-- source: internal/component/bgp/plugins/route_refresh/handler/clear_soft.go -- clear soft -->
<!-- source: internal/component/bgp/plugins/cmd/peer/yang/ze-peer-cmd.yang -- selector -->

### Route Commands (update text)

All route operations use unified `update text` syntax with flat attribute declarations
(no `set` keyword) and keyword aliases (short forms accepted, see Keyword Aliases below):
<!-- source: internal/component/bgp/plugins/cmd/update/update_text.go -- ParseUpdateText -->

```bash
# Announce IPv4 unicast routes (flat attributes, no 'set')
send bgp <selector> update text next <ip> [attributes...] nlri add prefix <prefix>...

# Announce routes of any other family
send bgp <selector> update text next <ip> [attributes...] mp <family> add prefix <prefix>...

# Withdraw routes
send bgp <selector> update text nlri del prefix <prefix>...
send bgp <selector> update text mp <family> del prefix <prefix>...

# End-of-RIB marker (RFC 4724)
send bgp <selector> update text nlri eor
send bgp <selector> update text mp <family> eor

# VPLS (L2VPN/VPLS)
send bgp <selector> update text mp l2vpn/vpls add rd <rd> ve-id <n> ve-block-offset <n> ve-block-size <n> label-base <n>

# EVPN (L2VPN/EVPN)
send bgp <selector> update text mp l2vpn/evpn add mac-ip rd <rd> mac <mac> [ip <ip>] label <n>
send bgp <selector> update text mp l2vpn/evpn add ip-prefix rd <rd> prefix <prefix> label <n>
send bgp <selector> update text mp l2vpn/evpn add multicast rd <rd> ip <ip>
```

The section keyword names the UPDATE section the routes travel in. `nlri`
takes no family: it is IPv4
unicast in the NLRI and Withdrawn Routes fields (RFC 4271 Section 4.3). `mp
<family>` is MP_REACH_NLRI and MP_UNREACH_NLRI (RFC 4760). IPv4 unicast takes
`mp ipv4/unicast add` only with an explicit IPv6 next hop (RFC 8950 Section 3);
its `del`, its `eor` and any other next hop are refused with the `nlri` form to
write. A family typed after `nlri` is a word the section does not take, refused
as any word before `add` or `del` is:

```
expected 'add' or 'del' before prefix: got "ipv6/unicast"
```
<!-- source: internal/component/bgp/plugins/cmd/update/update_text_nlri.go -- parseNLRISection, parseINETSection, checkMPIPv4Unicast -->

#### A withdrawal can be answered with the peers it was withheld from

`send bgp <selector> update text ... mp <family> del ...` (or `nlri del`) names no route to a
peer whose session has advertised nothing, because RFC 4271 Section 4.3
identifies a withdrawn route in the context of the connection it was previously
advertised on. Nothing is written to such a peer
(`docs/architecture/update-building.md`, "A Withdrawal Names a Route This
Connection Advertised"). The command still answers `done`,
and the peers it withheld the routes from are named in the response's
`warnings`:

```
withdraw ipv4/unicast: withdrawal withheld: this session has advertised no route to the peer: ipv4/unicast, peers 192.0.2.10
```

Once the session has carried one UPDATE that makes any destination reachable,
every later withdrawal is written, whether or not the peer holds the route named.
<!-- source: internal/component/bgp/plugins/cmd/update/update_text.go -- handleUpdateText -->
<!-- source: internal/component/bgp/route/route.go -- ErrWithdrawWithheld -->

### Route Commands (update cursor)

An announcement can name an explicit next hop, `next-hop self`, or
`next-hop default <gateway>`. The default form selects the address per peer;
the [UPDATE syntax](https://github.com/ze-software/ze/blob/main/docs/architecture/api/update-syntax.md#path-attributes) defines its internal and
external defaults and export-chain overrides. Cursor mode retains that policy
alongside the candidate gateway until it is replaced or cleared. The candidate
can be an IGP IPv6 link-local gateway; default selection then uses the session's
local address unless the peer's export chain sets `next-hop:unchanged` to
preserve the gateway candidate, while explicit export-chain actions
(`next-hop:self` or `policy { statement { rule { set { next-hop ... } } } }`) apply at
`egressGate`.
<!-- source: internal/component/bgp/plugins/cmd/update/update_text.go -- parseNhopFlat -->
<!-- source: internal/component/bgp/plugins/cmd/update/cursor.go -- clearAttr -->
<!-- source: internal/component/bgp/reactor/peer.go -- defaultOriginationNextHop -->

Stateful cursor mode for efficient replay of stored routes on reconnect. The engine
maintains attribute state per (plugin, peer) pair. Subsequent commands send only
changed attributes (delta encoding), reducing per-call overhead.
<!-- source: internal/component/bgp/plugins/cmd/update/cursor.go -- handleUpdateCursor -->

```bash
# First command: establish full attribute state + announce NLRIs
send bgp <selector> update cursor origin igp as-path [65001] med 100 \
  next-hop 10.0.0.1 nlri add 10.0.0.0/24 10.0.1.0/24

# Delta: only changed attributes, rest inherited from cursor
send bgp <selector> update cursor as-path [65001 65003] \
  nlri add 10.1.0.0/24

# NLRIs only (all attributes inherited)
send bgp <selector> update cursor nlri add 10.2.0.0/24

# Remove an attribute from cursor
send bgp <selector> update cursor del med nlri add 10.3.0.0/24

# Clear cursor state (call after replay completes)
send bgp <selector> update cursor done
```

Cursor mode supports announce-only (`nlri add`, `mp <family> add`). Withdrawals are not
supported because replay re-sends stored routes, never withdrawals.

### Removed Commands (use update text instead)

The following legacy commands have been removed:

| Old Command | Replacement |
|-------------|-------------|
| `announce ipv4/unicast <p> next-hop <nh>` | `update text next <nh> nlri add prefix <p>` |
| `announce ipv6/unicast <p> next-hop <nh>` | `update text next <nh> mp ipv6/unicast add prefix <p>` |
| `announce eor <afi> <safi>` | `update text mp <family> eor` (`update text nlri eor` for IPv4 unicast). A bare `announce eor` is IPv4 unicast, as in ExaBGP. The marker goes out each time it is asked for; a replaying plugin's `replay-eor` marker goes out once per session (`update-syntax.md`, "End-of-RIB") |
| `announce vpls ...` | `update text mp l2vpn/vpls add rd <rd> ve-id <n> ve-block-offset <n> ve-block-size <n> label-base <n>` |
| `announce l2vpn ...` | `update text mp l2vpn/evpn add ...` |
| `withdraw ipv4/unicast <p>` | `update text nlri del prefix <p>` |
| `withdraw ipv6/unicast <p>` | `update text mp ipv6/unicast del prefix <p>` |
| `withdraw vpls ...` | `update text mp l2vpn/vpls del rd <rd> ve-id <n> ve-block-offset <n> ve-block-size <n> label-base <n>` |
| `withdraw l2vpn ...` | `update text mp l2vpn/evpn del ...` |

The ExaBGP bridge still reads ExaBGP's `announce vpls` and `withdraw vpls`
(`docs/architecture/exabgp-bridge.md`); it is ze's own API that no longer has them.

### Commands programs send

An operator does not need these commands, so no page under `docs/guide/` teaches
them. They stay in the registry because a plugin, a script or a client reaches
the daemon through the same dispatcher as the CLI.

| Family | Sent by | Purpose |
|--------|---------|---------|
| `plugin session ping`, `plugin session bye` | A plugin or API client | `ping` answers the daemon's process id. `bye` is acknowledged and frees nothing. See [Session Commands](#session-commands) |
| `plugin help`, `plugin command help`, `plugin command complete` | A plugin or API client | List the `plugin` subcommands, describe one plugin command, complete a partial one |
| `system help`, `system version software`, `system version api`, `system dispatch` | A plugin or API client | Discover the daemon and its protocol version. `system dispatch` runs the command line typed after it. See [System Commands](#system-commands) |
| `system command complete`, `show command complete` | An interactive client, for Tab | One handler answers both |
| `request bgp adj-rib-in enable-validation`, `disable-validation`, `batch-validate` | `bgp-rpki` | Hold received routes until it returns a validation decision |
| `request bgp adj-rib-in accept-routes`, `reject-routes`, `revalidate`, `replay peer` | A validation or route-server plugin | Decide one pending route, list a prefix again, or replay stored routes to one peer. No shipped plugin sends these four by name |
| `request bgp rib release-routes`, `attach-community`, `delete-with-community` | `bgp-gr` | Graceful restart. See [Inter-Plugin RIB Commands](#inter-plugin-rib-commands-grllgr) |
| `request bgp rib withdraw router`, `withdraw protocol` | `bgp-bmp` | Remove the monitored routes of a router or a peer that left |
| `request bgp rib fastpath` | A developer | Switch the zero-copy hand-off to the Loc-RIB consumer, or read its counters. It is off at startup |
| `request bgp watchdog give`, `forget` | The ExaBGP bridge | Give a watchdog the routes of a script, and withdraw them when that script exits |
| `request peer <selector> borr`, `eorr` | A plugin that replays routes | Mark the start and the end of a replay (RFC 7313). `request peer <selector> clear soft` is the operator command |
<!-- source: internal/component/plugin/server/session.go -- handlePluginSessionPing, handlePluginSessionBye -->
<!-- source: internal/component/plugin/server/plugin_rpc.go -- handlePluginHelp -->
<!-- source: internal/component/plugin/server/system.go -- handleSystemDispatch, handleSystemCommandComplete -->
<!-- source: internal/component/bgp/plugins/rpki/register.go -- sends list, request bgp adj-rib-in -->
<!-- source: internal/component/bgp/plugins/cmd/rib/rib.go -- adj-rib-in and rib RPC registrations -->
<!-- source: internal/component/bgp/plugins/bmp/bmp.go -- request bgp rib withdraw router -->
<!-- source: internal/component/bgp/plugins/rib/forward_tracker.go -- request bgp rib fastpath -->
<!-- source: internal/component/bgp/plugins/watchdog/given.go -- parseGivenRequest, handleForget -->
<!-- source: internal/component/bgp/plugins/route_refresh/handler/refresh.go -- handleBoRR, handleEoRR -->

### Watchdog Commands

```
request bgp watchdog announce <name> [med <N>] [peer <peer>] [if-exists]  # Send all routes in pool (optional MED override)
request bgp watchdog withdraw <name> [peer <peer>] [if-exists]            # Withdraw all routes in pool from peers
```

The name and the peer are read bare, in that order, or after the keywords `name`
and `peer`. `med` is keyword-only. The engine judges the words against the YANG
leaves and forwards them as typed, so the plugin binds them with the same model
(`command.ValidateModelArgs`) rather than by position.

A pool no selected peer carries is refused with an operator error that names the
known pools. A pool a config reload removed is refused the same way: the plugin
keeps no memory of it. With `if-exists` the same request is a success that moves
no route, also when a peer the command does not select carries the pool. A pool
with nothing left to move is a success.

`if-exists` exists because a refusal crosses the plugin protocol as text with no
code: a program that accepts an unknown pool asks for that answer and never
matches the text. The ExaBGP bridge sends it on every move, and a healthcheck
probe on the withdraw it sends when it stops, because the reload that stops the
probe can remove the pool too, before or after.

A program types the name last, after its keyword: `if-exists name <name>`,
`med <N> name <name>`. Only there is every name read as a name. `name name
if-exists` gives the first `name` to the open `peer` leaf, and names the pool
`if-exists`.
<!-- source: internal/component/bgp/plugins/watchdog/pool_request.go -- readPoolRequest, answerNoGroup, unknownGroupError -->
<!-- source: internal/component/bgp/plugins/healthcheck/healthcheck.go -- dispatchStateAction, announceArgs -->
<!-- source: internal/exabgp/bridge/bridge_watchdog.go -- watchdogMoveCommand -->

A pool holds the routes the config places under a watchdog
(`watchdog { name <name>; }` in a peer's update block). `update text` and the
wire mode read `watchdog <name>` and refuse the command, because no pool holds
an API route (`docs/architecture/api/update-syntax.md`, "Watchdog Commands").

### RIB Commands

The system RIB owns `show rib`, the routes of every protocol as the Loc-RIB
holds them, and its two children:

```
show rib [<word>] [| limit <key> <value>...] [| view]  # Every Loc-RIB candidate path, every protocol
    envelope: {"routes": [...], "routes-total", "prefixes-total", "routes-selected"},
             the counters taken after every | limit and view, and
             "other-tables-total", how many route tables other than the listed one
             hold a route. The rows are the main table's unless | limit table-id
             or | limit table names another. One flat row per path,
             and one per equal-cost next hop of a path, each carrying the fourteen
             core keys (prefix, family, protocol, selected, next-hop, interface,
             distance, metric, age, table, route-type, hidden, hidden-reason,
             ecmp-paths), null where the path holds no value; a protocol's own
             fields sit under attributes
    limit keys: protocol, family, longest-match, covering, next-hop, exact, longer,
             prefix, table (default, or the name of a network instance or a routing
             table; a name nothing has is refused, and the names are not listed),
             table-id (the number of a route table: 254 is main; a
             number no table has is refused with the numbers that exist). One line
             takes table or table-id, not both. A row of
             a table with no name writes table null and attributes.table-id
    views: best (the selected rows), hidden (the paths an import chain hid, with
             the chain in hidden-reason), ecmp (the selected rows of the prefixes
             that forward over equal-cost paths); totals and histogram replace the
             answer with counters per protocol and family, and prefix counts per
             prefix length
    one word: an address runs as | limit longest-match, a prefix as | limit exact,
             the start of a prefix (10.0., 2001:db8:) as | limit prefix, a registered
             protocol as | limit protocol (the 2026-12-12 decision row); a word
             naming a view runs the view (show rib best); any other word is refused
    provider: | limit protocol <p>, or show rib <p>, hands the query to the
             provider protocol <p>'s plugin registered, whose keys and views join
             show rib's on that line; the stages of that merged set, less the
             selecting one, travel to the provider, and the generic pipes run over
             its answer; a protocol with no provider is answered by the system
             RIB, narrowed to that protocol's rows
show rib rpf family <family> address <address>  # Reverse-path lookup: longest-prefix match in the Loc-RIB
    answer: source, family, found, matched-prefix, next-hop, distance, metric, all
             seven always present; a miss is found false with matched-prefix,
             next-hop, distance and metric null, and a path with no gateway has a
             null next-hop. A family whose routes are not IP prefixes, or an
             address of the other IP version, is refused
show rib nexthop                                # The next hops the system RIB resolver tracks
    answer: {"next-hops": [...]}, one row per next hop and table in address order:
             next-hop, table-id (the table it is looked up in), resolved,
             direct-next-hop and igp-metric, both null when it does not resolve,
             and dependents, the routes that use it, each {"prefix", "table-id"},
             in prefix order
```

Neither child takes the `| limit` keys or views of `show rib`: the system RIB
registers a child boundary on it. Both read the reader of the system RIB's own
next-hop resolver, the Loc-RIB internally and the selected projection forked,
and both refuse, rather than answer an empty table, while the system RIB has
not started, after it failed, and while a forked one rebuilds its selected
table (`docs/architecture/rib/unified-locrib.md`). The daemon serves the three
commands through proxies that forward them to the system RIB plugin, in
process or forked; the `show rib rpf` proxy forwards its two leaves, keyword
before value. `show rib` and `show rib rpf` declare that they answer in a network
instance, and read its table in place of the main one.
<!-- source: internal/component/sysrib/register.go -- init, commandDecls, routeViewCommandHandler -->
<!-- source: internal/component/sysrib/show_rib_pipes.go -- showRIBSelectorChoices, showRIBKeyValues, showRIBPipeDecls -->
<!-- source: internal/component/sysrib/show_rib_children.go -- consumerResolvers, showRIBRPF, rpfLooksUp, nhResolver.showRIBNexthop -->
<!-- source: internal/component/sysrib/cmd_show.go -- forwardShow, forwardShowRIBRPF -->
<!-- source: internal/core/rib/ribrows/row.go -- Core, Row -->

```
show rib bgp [| limit <key> <value>...] [| view] [| terminal]  # Unified BGP route display through show rib's bgp provider
    views: received (default) | advertised | sent-received | candidates | best [| reason] |
           hidden | ecmp | adj-rib-in | pre-policy | status | summary
    limit keys: shared show rib keys (family, prefix, exact, covering, longest-match, longer,
                next-hop, table, table-id, protocol) plus BGP provider keys (peer, asn, path, regexp,
                community, community-list, as-path-list, origin, rpki, stale)
    covering, longest-match, exact: read the received routes (the default scope; refused on
             advertised and sent-received). covering lists every prefix containing the address,
             most specific first per peer; longest-match only the paths of the most specific
             prefix containing it over every selected peer, one per family, each row carrying
             selected; exact the paths of one prefix
    asn: the routes learned from the peers whose remote AS is the number (the
             peers | limit peer as<N> selects); a line takes asn or peer
    origin, rpki, stale: enumerated BGP filters (origin: igp, egp, incomplete;
             rpki: valid, invalid, not-found; stale: gr, llgr)
    one word after show rib: an IP form or registered protocol (SelectByFirstAccepting):
             an address runs as | limit longest-match <address>, a prefix as | limit exact <prefix>,
             the start of a prefix (10.0., 2001:db8:) as | limit prefix <text>, and a registered
             protocol name (bgp, ospf, isis, static, connected, bmp) as | limit protocol <name>;
             a leftover word after show rib bgp is refused with the | limit form BGP's provider
             redirect names
    path pattern: <asn>[,<asn>...] is a run anywhere in the AS path;
             ^ first ties the run to the start of the path, $ last ties it to the end
             (65001$: originated by AS 65001; ^65010,65001$: exactly that path)
    reducers: first <n>, last <n> (the routes stay rows)
    terminals: count, totals (ribrows.Totals: routes, prefixes, selected), histogram
             (ribrows.Histogram: prefix counts per length), graph (AS topology in text),
             and | reason under | best. Each is a view that replaces the routes with its answer
             (ReplacesAnswer, or the catalog's | count), so it is the last operation
             the RIB is handed: an operation of the RIB's own name typed after one
             is refused by the partition with the line that runs it before the
             view (show rib bgp | totals | limit peer edge1 -> show rib bgp | limit
             peer edge1 | totals), a second view typed after one is fixed as the
             later view alone (show rib bgp | totals | histogram -> show rib bgp
             | histogram), and a catalog operation after one runs over its answer.
             Handed an operation after a terminal anyway, the RIB answers an
             internal fault (afterTerminalProblem)
    route rows (every view, | best included): unified show rib envelope ({"routes": [...],
             "routes-total", "prefixes-total", "routes-selected"}) with the fourteen core keys
             at top level and BGP route metadata + path attributes under attributes. age is
             the whole seconds since the route's stored attributes last changed (null when
             unrecorded or on advertised rows); selected is true on the winner and multipath
             siblings (attributes.best marks the winner), ecmp-paths counts equal-cost members
             (>= 2, else null), hidden and hidden-reason mark candidacy exclusions
    provenance: show rib bgp | limit exact <prefix> | recursive (or | limit covering <ip>
             | recursive, or | limit longest-match <ip> | recursive)
    status and summary: count the routes the operations before them select. With no
             narrowing, or | limit family alone (under | best too), they read the
             table sizes; any other | limit key typed before the view, a scope,
             | first, | last or | match walks the selected routes, in both
             directions when no scope is named (| count then counts the received
             ones alone), and answers the same keys over them: per-peer rows and gr-state
             for the peers holding a counted route, without the table facts
             (rib-entries, rib-record-bytes, table-version, selected-output).
             | best | status then counts the selected received routes.
             A | limit typed after the view is refused when the line is built, its
             fix the line with the | limit before the view (show rib bgp | status
             | limit peer edge1 -> show rib bgp | limit peer edge1 | status): | limit
             narrows the RIB's routes before it answers, and the view has replaced
             them (the 2026-12-12 decision row on a | limit after a view). | where
             filters the view's answer (show rib bgp | status | where peer == edge1).
             The partition refuses it (lateOperationRefusal), so the RIB is not
             asked. Another operation after the view runs its generic over the
             counts, in the engine (show rib bgp | status | summary); an operation
             of the RIB's own name there (a scope) is refused by the partition
             with the line that runs it before the view (show rib bgp | received
             | status), and a terminal there with the terminal alone (show rib bgp
             | status | totals -> show rib bgp | totals). The RIB is handed
             nothing after | status or | summary, and no terminal before it:
             handed either, it answers an internal fault (viewNotLastRefusal).
             | adj-rib-in | status counts only the routes every peer, family, prefix,
             exact, covering and longest-match limit selects (show rib bgp | limit exact 10.0.0.0/8 | adj-rib-in | status)
show rib bgp | status                        # RIB status (peer/owner route-count arrays and gr-state)
clear bgp rib in <selector>                  # Clear Adj-RIB-In (* for all peers)
clear bgp rib out <selector> [family <family>] # Resend Adj-RIB-Out (* for all, optional family)
clear bgp rib out-excluding-owner owner <id> [family <family>] # Replay except one exact configured owner
clear bgp rib advertised <selector> [family <family>] # Withdraw Adj-RIB-Out (* for all, optional family)
request bgp rib inject <peer> <family> <prefix> [attrs] # Insert synthetic forwarding candidate (no session needed)
request bgp rib withdraw peer <peer> <family> <prefix>  # Remove matching synthetic forwarding candidate
show rib rpf family <family> address <source-addr>      # RPF lookup (longest-prefix-match in Loc-RIB)
```

Generic pipes apply to the answer the command produced. The operator language has exactly one statement, `pipeCatalog`, and [`docs/features/pipe-operators.generated.md`](https://github.com/ze-software/ze/blob/main/docs/features/pipe-operators.generated.md) is that table published; naming the operators here again is the drift this catalog exists to end. What a given command owes is published per command by `ze help command '|' json`, derived from the shape it declares, and an operator the shape cannot support is refused by name before the command runs.

For a command the daemon serves, the DAEMON runs the chain. `execMiddleware` splits it off an SSH exec command and applies it. It reads the exec line as the client sent it (`RawCommand`), so a double-quoted value stays one word and a `|` inside quotes is not a pipe: `system command help name "show version"` names the command `show version`. `ze cli -c` sends the chain intact and prints what comes back. Only the daemon holds the configuration, so only the daemon can honor `environment cli format default`. A command the client serves in its own process through `RegisterLocalData` is the exception: `ServeLocal` runs the same chain over the local payload, before any daemon is contacted. `| save` is refused on every chain the daemon expands, because the file would be written on the daemon's filesystem with the daemon's privileges.

A chain the answer's shape cannot support is refused AFTER the command has run, and the refusal then arrives as the answer itself, marked with `pipe error: `. `ze cli -c` reads that mark on the first bytes of the stream: the refusal goes to stderr and the client exits 1, so a script that redirects stdout collects no diagnostic and reads no success.
<!-- source: internal/component/command/pipe_catalog.go -- pipeCatalog -->
<!-- source: internal/component/command/pipe.go -- validateDeclaredShape -->
<!-- source: internal/component/command/pipe_save.go -- validateSaveOps -->
The browser's caller-side **Download** action saves an already authorized,
formatted finite result on the caller's computer. It does not send a save path
to the daemon or relax this pipe refusal. Complete results are bounded at
4 MiB; an incomplete, refused or oversized result is not offered as complete.
`ProcessPipesDefaultFormatResult` exposes the shared formatter's actual
application error separately from its output, so a transport can preserve
completion status without interpreting diagnostic-looking result bytes.

<!-- source: internal/component/command/local_data.go -- ServeLocal -->
<!-- source: internal/component/command/pipe_operations.go -- PipeOperations, PipeLayerReached -->
<!-- source: internal/component/ssh/ssh.go -- execMiddleware -->
<!-- source: internal/component/cli/client/main.go -- Execute, commandWithFormat -->
<!-- source: internal/component/cli/client/answer.go -- daemonOutput, newDaemonOutput -->

`clear bgp rib out` and `clear bgp rib advertised` act on the same table in opposite ways. `out` is bgp-rib's replay: it resends what each peer was sent, configured routes included, one family at a time, and brackets each family with a BoRR before and an EoRR after (RFC 7313 Section 4, a locally initiated refresh). The engine sends the two markers only to a peer that advertised Enhanced Route Refresh; a family with nothing in the Adj-RIB-Out gets no bracket. For peers whose compiled bus filter sets `rib from disable`, `bgp-rib` sends nothing; the command front (`forwardRibClearOut`) also asks the reactor (`ResendRIBFromDisabledPeers` / `ResendRIBFromDisabledPeersFamily`) to resend their configured and standing direct routes (bracketed with engine-owned BoRR/EoRR when negotiated) and sums `resent`, `refused`, and `peers` across both responses (returning the reactor's totals directly if `bgp-rib` is not running and matching `rib from disable` peers were resent). Both act in the network instance of the command and read the selector as an address, a name or an AS. A selector that names no peer of that instance is refused, and the refusal names `show bgp peer` for that instance; one that names a peer with nothing to resend is not. `*` is never refused for that: in an instance that has no peer at this moment, such as one whose dynamic groups have no member yet, it answers zero counts. `advertised` is the engine's: it withdraws every route the session's Adj-RIB-Out holds, configured routes included, and forgets the peer's configured set, so a later reload sends it again. The withdrawals take the local withdraw rail, so bgp-rib drops each route from its own copy and a later `out` does not bring it back. A labeled route (RFC 8277, RFC 3107) is withdrawn with the Section 2.4 Compatibility field 0x800000, rebuilt from the table key, which holds no label stack. A family whose key cannot be written back as the withdrawn NLRI is refused by name rather than guessed. A selector that matches no peer is an error.
<!-- source: internal/component/bgp/plugins/cmd/rib/rib.go -- forwardRibClearOut, combineClearOutResults, clearOutNoPeer -->
<!-- source: internal/component/bgp/reactor/reactor_rib_refresh.go -- Reactor.ResendRIBFromDisabledPeersInInstance -->
<!-- source: internal/component/bgp/reactor/reactor_api_advertised.go -- WithdrawAdvertised, adjOutWithdrawalNLRI -->
<!-- source: internal/component/bgp/plugins/cmd/peer/advertised.go -- handleRibClearAdvertised -->

A family whose End-of-RIB Ze has not sent yet on that session cannot start with a
BoRR (RFC 7313 Section 4), so `clear bgp rib out` postpones it. The command
succeeds, and the answer has a `postponed` list beside the counts. Each row holds
the `address`, the `family`, the `reason` and `answered-when`, which says what
ends the wait. Its routes are in neither `resent` nor `refused`. The list is
absent when nothing waits. bgp-rib lists the peers it feeds, and the reactor's
rows for peers with `rib from disable` follow them. The whole refresh leaves once
the End-of-RIB is sent.

bgp-rib also postpones a family when it has not recorded all the routes that Ze sent at
the start of the session. This applies to a peer with Enhanced Route Refresh. An EoRR
would make that peer remove the routes that are missing from the answer. The refresh
starts at once when the routes are recorded. When they are not, the routes that bgp-rib
has leave within about 20 seconds, the wait after the BoRR (below) included. On a session
with graceful restart it never starts before Ze has sent its End-of-RIB.
The same row appears later in a session, when a route left just before the BoRR and bgp-rib
has not recorded it yet. The BoRR is sent then, and the routes and the EoRR follow once it
is recorded. After 10 seconds without it bgp-rib sends the routes that it has and no EoRR,
and logs the failed family with the command that repeats the refresh.
For a peer whose routes bgp-rib selects, the command only queues the refresh, so it has no
`postponed` row. That refresh waits in the same way, and ends without an EoRR in the same case.
`clear bgp rib out-excluding-owner` does not postpone. At the start of a session it fails
such a family, sends nothing of it, and names `clear bgp rib out` for that peer and family as the repair.

bgp-rib also lists a family as postponed when a route of it cannot be sent yet: a
route election has not decided it, or a newer change replaced it. The other routes
of the family are sent and counted. bgp-rib offers that route again every second
and then sends the EoRR. A family that `clear bgp rib out-excluding-owner` is
sending at that moment is postponed until that command ends. A family is postponed
too when another refresh of it started meanwhile and the engine did not say whether
the BoRR of that refresh left: bgp-rib then sends the whole family again.

The command also offers each route that export policy withdrew from the peer earlier
on this session, and sends it if policy now permits it. `resent` counts one that
comes back. One that stays withdrawn is in neither count and does not fail the
refresh: the peer does not hold it.

When an export filter with `on-error reject` gives no answer about a route that the
peer holds, or the engine refuses such a route, no EoRR leaves for that family and
the command answers an error. The same follows when the BoRR or the EoRR did not
leave, when the engine gave no answer in time, and when the recorded export input of
a sent route cannot be read. That last route counts in `refused`. The other destinations and families are served first. The error names each
peer and family with its reason, and the filter where one gave no answer. The command
that repairs it names the network instance of the peer, as the log lines of a failed
refresh do (`bgp.ResendCommand`). The peer
keeps the routes it was not sent again, and Ze does not offer them again by itself.
The peer-group soft reset gives such a peer the result `failed` with the same
reason, and a postponed one the result `postponed`.
<!-- source: internal/component/bgp/plugins/rib/rib_commands.go -- clearOutResult -->
<!-- source: internal/component/bgp/reset_command.go -- ResendCommand -->
<!-- source: internal/component/bgp/plugins/rib/rib_bound_replay.go -- replayBound -->
<!-- source: internal/component/bgp/plugins/rib/rib_commands.go -- resendFamiliesBracketed -->
<!-- source: internal/component/bgp/plugins/cmd/rib/rib.go -- appendPostponedRefreshes -->
<!-- source: internal/core/bgp/ribevents/postponed_refresh.go -- PostponedRefresh -->
<!-- source: internal/component/bgp/plugins/rib/rib_refresh_offers.go -- openExcludedRefresh -->
<!-- test: internal/component/bgp/plugins/cmd/rib/clear_out_postponed_test.go TestClearRibOutListsPostponedRefreshes -->
<!-- test: internal/component/bgp/plugins/rib/rib_selected_refresh_sent_event_test.go TestClearRIBOutWaitsForSentEvent -->

Before `clear bgp rib out` starts replay, bgp-rib applies its queued events.
The replay command then uses the same plugin process and connection.
Both operations share the command deadline. A failed event, stopped owner or
changed connection refuses the replay before the command is sent.

Five of the hidden commands under `request bgp rib source` wait for the queued events
too, because bgp-rib declares it for them (`after-queued-events`):

| Command | Waits | Reason |
|---------|-------|--------|
| `retain-routes` | Yes | It begins the retention, and a route applied after it is not retained |
| `purge-stale`, `release-routes`, `delete-with-community` | Yes | They remove routes that a waiting UPDATE can replace |
| `readvertise` | Yes | A route that Ze sent just before has no row until its event is applied, and would stay unmarked at the client |
| `mark-stale`, `attach-community` | No | They remove nothing |

An event that failed earlier does not refuse them. The 30 seconds of the command and a
stopped bgp-rib do. The commands an operator types, such as
`request bgp rib purge-stale`, do not wait.
<!-- source: internal/component/bgp/plugins/rib/rib_source_commands.go -- sourceCommandDecls -->
<!-- test: internal/component/bgp/reactor/rfc4724_purge_queued_update_test.go TestEndOfRIBPurgeKeepsAQueuedResentRoute, TestPurgeAfterEarlierFailedEvent -->

When bgp-rib has stopped and the reactor resent the routes of the peers with `rib
from disable`, the answer is the reactor's counts and a warning that bgp-rib did
not resend its routes, with the restart that repairs it. The warning is the same
whether or not ze has released the commands of the stopped bgp-rib. When the
reactor failed too, the refusal names both failures and that restart. A daemon
whose configuration runs no bgp-rib gets the reactor's answer alone.
<!-- source: internal/component/bgp/plugins/cmd/rib/rib.go -- forwardRibClearOut, noRIBConfigured, stoppedRIBWarning, clearOutBothFailed -->
<!-- test: internal/component/bgp/plugins/cmd/rib/clear_out_both_failed_test.go TestClearRibOutWarnsOfAStoppedRIB, TestClearRibOutWarnsOnceTheCommandsAreReleased -->
<!-- source: internal/component/plugin/dispatch/command.go -- ForwardToPluginAfterEvents, drainCommandEvents -->

RIB route filters such as `received`, `advertised`, `peer`, `family`, `prefix`, `path`, and `community` are command-specific filters registered by the RIB command and handed to its handler as declared pipe operations (`ValidatedArgs.PipeOperations`), which it applies in the RIB iterator before route output is generated.

Inject attributes: `origin <igp|egp|incomplete>`, `nhop|nexthop <ip>`, `aspath <asn,asn,...>`, `localpref <n>`, `med <n>`. Peer address is a label (valid IP, no session required). Only simple prefix families (IPv4/IPv6 unicast/multicast). IPv4-mapped IPv6 next-hops accepted.
<!-- source: internal/component/bgp/plugins/rib/rib_commands.go -- injectRoute, withdrawRoute -->
<!-- source: internal/component/bgp/plugins/rib/yang/ze-rib-api.yang -- RIB RPCs -->

#### Inter-Plugin RIB Commands (GR/LLGR)

These commands are dispatched between plugins (bgp-gr to bgp-rib) and are not intended for direct user invocation:

```
request bgp rib retain-routes <peer> [on-down] [family ...]  # Retain all or selected families
request bgp rib release-routes <peer>                   # Release retained routes
request bgp rib mark-stale <peer> <restart-time> [level]  # Mark routes stale (level: 1=GR, 2=LLGR)
request bgp rib purge-stale <peer> [family [level]]     # Purge stale routes (optionally per-family, from a stale level up)
request bgp rib attach-community <peer> <family> <hex>  # Attach community to stale routes in family
request bgp rib delete-with-community <peer> <family> <hex>  # Delete routes carrying community in family
```

`attach-community` puts the community on the stale routes and on their sent
copies. Only LLGR_STALE (`ffff0006`) also raises them to stale level 2, where
best path treats them as least preferred (RFC 9494 Section 4.3). Any other
community leaves the stale level as it was.
`request bgp rib source attach-community` follows the same rule.
<!-- source: internal/component/bgp/plugins/rib/rib_commands_community.go -- attachCommunityCommand, isLLGRStaleCommunity -->
<!-- source: internal/component/bgp/plugins/rib/rib_source_commands.go -- attachPhysicalSourceCommunityCommand -->

To mark one connection for Long-Lived Graceful Restart, `bgp-gr` sends
`request bgp rib source mark-stale owner <owner> connection <connection> restart-time 0 stale-level 2 long-lived-remaining <nanoseconds> family <family>`.
The value is the remaining monotonic duration of that family's LLST timer in
nanoseconds, which the RIB anchors to its own monotonic clock so wall-clock
jumps cannot shorten or extend retention. The command accepts 1 through
9223372036854775807, the positive values that fit a signed 64-bit duration.
<!-- source: internal/component/bgp/plugins/gr/gr_consecutive.go -- markLLGRStale -->
<!-- source: internal/component/bgp/plugins/rib/rib_source_commands.go -- markPhysicalSourceCommand -->

When that period starts, `bgp-gr` sends the hidden
`request bgp rib source readvertise owner <owner> connection <connection> family <family>`.
It sends the marked routes of that connection again, once, to each neighbor whose routes
`bgp-rib` does not choose, and no other route. The answer counts them under
`readvertised`. A route that cannot be sent fails alone, and the error names the neighbor.
<!-- source: internal/component/bgp/plugins/rib/rib_source_readvertise.go -- readvertisePhysicalSourceCommand -->

The engine asks `bgp-rib` what these commands left with the hidden
`request bgp rib query-retained <peer>`. It changes nothing and answers
`{"stale-routes": N}`, the number of stale routes at that address. An empty
restart cycle retains no route and does not keep a dynamic member.

When the engine ends a retention, it sends the hidden
`request bgp rib purge-retained <peer> [<family> [<level>]]`. It deletes the same
routes as `purge-stale` and also ends the restart cycle `bgp-gr` opened, which
`purge-stale` leaves to `bgp-gr`. With a family, the cycle goes on for the others.
<!-- source: internal/component/bgp/plugins/rib/rib_purge_retained.go -- purgeRetainedCommand -->
<!-- source: internal/core/bgp/ribevents/replay.go -- QueryRetainedCommand, RetainedAnswer -->

`retain-routes` without `on-down` withdraws advertisements for families removed
by an explicit family list, even while the source remains established. GR uses
`on-down` during its actual session-DOWN transaction: RIB silently prunes the
nonretained sent families and the forwarding DOWN owner sends their withdrawals.
This explicit handoff does not infer lifecycle ownership from peer state.
<!-- source: internal/component/bgp/plugins/gr/gr.go -- retainPeerFamilies -->
<!-- source: internal/component/bgp/plugins/rib/rib_commands.go -- doRegisterBuiltinCommands, retainRoutes -->

### Named Commits (Batching)

A named commit holds announcements and withdrawals, and sends nothing before
`end` or `eor`. There is no `group start` or `group end`: this page published that pair
until 2026-09-05 and no handler ever answered either spelling. An ExaBGP script's
`group start` and `group end` are the ExaBGP bridge's, which applies the block
through ordinary update commands (`docs/architecture/exabgp-bridge.md`, "A group
is applied at its end").

```
request commit start <name>                      # Open a named commit
request commit withdraw <name> route <prefix>    # Queue one withdrawal
request commit announce <name> peer <selector> text <update text>
                                                 # Hold one line of announcements
request commit show <name>                       # What the commit holds
request commit end <name>                        # Send it
request commit eor <name>                        # Send it, then End-of-RIB
request commit rollback <name>                   # Discard it, sending nothing
request commit list                              # The open commit names
```

The grammar is declared as leaves of `request commit`: `action`, an
enumeration (`list`, `start`, `end`, `eor`, `rollback`, `show`, `withdraw`,
`announce`), `name`, and `route`, `peer` and `text`, each given only after its
keyword. `text` takes the rest of the line. The handler reads those
leaves in the order typed: the action, then the name. A first word that is no
action is refused with the actions the grammar takes there. Refused, each with
the spelling the action takes as its fix: a name after `list`, a missing name
after any other action, `route` on any action but `withdraw`, `peer` or `text`
on any action but `announce`, a `withdraw` without `route <prefix>`, an
`announce` without both `peer <selector>` and `text <update text>`, and any
word past the action and the name.
<!-- source: internal/component/bgp/plugins/cmd/commit/yang/ze-cli-commit-cmd.yang -- request commit leaves action, name, route, peer, text -->
<!-- source: internal/component/bgp/plugins/cmd/commit/commit.go -- handleCommit, commitCallOf, commitActionRefusal, commitWordRefusal, commitNameRefusal, commitRouteRefusal, commitAnnounceRefusal, commitGrammarOf, dispatchCommitAction -->

`send bgp <selector> update ...` sends immediately whether a commit is open or
not. `announce` is the one action that holds a route. It takes the update text
`send bgp <selector> update text` takes and refuses it on the same faults when
it is typed: text that does not parse, `watchdog`, an AS_SET, and a selector no
configured peer of the family matches. `del` and `eor` in the text are refused
too, because `withdraw` and `eor` are their own actions.
<!-- source: internal/component/bgp/plugins/cmd/commit/announce.go -- handleNamedCommitAnnounce, refuseNonAnnouncement -->

Holding an announcement or a withdrawal needs the authorization the matching
`send bgp` line needs, and a configured peer that carries the family. Both are
checked when the line is typed, and a line that fails is not held. Both are
checked again at `end` or `eor`, for the caller of that action, with one
`send bgp <selector> update text` line per family of withdrawals. If any held
route is refused there, nothing is sent and the commit stays open. If another
caller adds a route while `end` checks the commit, `end` is refused and nothing
is sent.
<!-- source: internal/component/bgp/plugins/cmd/commit/commit.go -- handleNamedCommitWithdraw -->
<!-- source: internal/component/bgp/plugins/cmd/commit/send.go -- judgeHeld, judgeSends, maySend, withdrawalSends -->
<!-- source: internal/component/bgp/plugins/cmd/commit/announce.go -- endRefusal -->
<!-- source: internal/component/bgp/transaction/commit_manager.go -- EndAt -->

`end` sends the withdrawals, then the held lines in the order they were typed.
`eor` then sends one End-of-RIB per family to the peers the commit named. The
UPDATEs are sent one after another, so a peer can see the first change before
the last. A later line for the same route and selector replaces the earlier
one, and a withdrawal cancels a held announcement of its route. A commit started
for fewer than all peers refuses the withdrawal of a route it announces through
another selector, because the withdrawal would leave before the announcement.
`withdraw` names a prefix and no path identifier, so it is also refused while the
commit announces that prefix with a path identifier. Both refusals name `end` as
the fix, and `rollback` as the way to send nothing.
<!-- source: internal/component/bgp/plugins/cmd/commit/announce.go -- releaseAnnouncements, releaseEOR -->
<!-- source: internal/component/bgp/transaction/announcement.go -- QueueAnnounce, QueueWithdraw -->

A held line is tied to its selector, not to a session. If the session is down
or restarted when `end` runs, the route is queued for the next establishment,
as `send bgp` does, and so is a withdrawal. A
daemon restart loses every open commit. All open commits together hold at most
65536 routes, announcements and withdrawals counted, and 16 MiB of update text,
selectors and attributes.
The line that passes either bound is refused whole. What a line replaces is
released before the line is counted, so a replacement that fits is taken. At
most 1024 commits can be open. `request commit list` names them, and `end` or
`rollback` frees one. `CommitManager` keys open commits by
`commitKey{instance, name}` (`StartInInstance`, `GetInInstance`,
`RollbackInInstance`, `ListInInstance`, `Transaction.NetworkInstance`,
`OpenCommit.NetworkInstance`), and `internal/component/bgp/plugins/cmd/commit` threads `ctx.Instance` into
each action so identically named commits in different network instances stay
isolated while `send bgp` remains immediate. On-demand tracked announcements in
`internal/component/bgp/plugins/cmd/announce` are likewise scoped by `tagEntry.NetworkInstance`
(`AnnounceInInstance` and instance-scoped withdrawals and listings) so
overlapping peer selectors across VRFs do not collide.
<!-- source: internal/component/bgp/transaction/announcement.go -- holdBudget, chargeLocked, heldRoutesMax, heldTextOctetsMax, openCommitsMax -->
<!-- source: internal/component/bgp/transaction/commit_manager.go -- commitKey, CommitManager.StartInInstance, CommitManager.GetInInstance, CommitManager.RollbackInInstance, CommitManager.ListInInstance, Transaction.NetworkInstance, OpenCommit -->
<!-- source: internal/component/bgp/plugins/cmd/commit/commit.go -- handleCommit -->
<!-- source: internal/component/bgp/plugins/cmd/announce/registry.go -- tagEntry, Registry.AnnounceInInstance, Registry.List -->

`show` answers the held lines under `announcements` (each with `peer`,
`families`, `routes` and the `update` text) and the held withdrawals under
`withdrawal-routes`.
<!-- source: internal/component/bgp/plugins/cmd/commit/announce.go -- announcementRow, withdrawalRows -->

`end` and `eor` answer what each peer took:

| Key | What it states |
|-----|----------------|
| `routes-queued`, `withdrawals-queued` | What the commit HELD |
| `routes-announced` | The routes of the held lines that were accepted, a route queued for a down session included |
| `routes-withdrawn`, `updates-sent` | The withdrawals written to the peers and the UPDATEs that carried them, summed over the peer rows. A withdrawal that waits is not counted, and neither is the UPDATE of an announcement. `updates-sent` is absent when the commit held no withdrawal |
| `eor-sent` | The End-of-RIB markers written, or queued behind the routes they close, summed over the peer rows |
| `eor-requested` | The operator asked for an End-of-RIB, which is a different fact from one being sent |
| `withdrawal-results` | One row per family of withdrawals, with `routes`, `routes-withdrawn` and, when they apply, `warnings` and `reasons` |
| `announcements` | One row per held line, with `routes-announced` and, when a route was not accepted, `reasons` |
| `peers` | One row per peer that a withdrawal or an End-of-RIB was for, in address order. Absent when there was neither |

A `peers` row carries `address`, `name` when the peer has one, `state` and
`eor-sent`. When the commit held withdrawals, it also says where they are:

| Key of a `peers` row | What it counts |
|-----|----------------|
| `routes-withdrawn`, `updates-sent` | Withdrawals written to the peer, and the UPDATEs that carried them |
| `withdrawals-waiting` | Queued for the peer, and sent later: the session is down, in its initial sync, or behind earlier changes |
| `withdrawals-decided-by-rib` | Handed to the RIB, which decides what the peer is sent. The command does not know what that was |
| `withdrawals-not-owed` | Not sent, because there is nothing to withdraw: the session has advertised no route to the peer, or the caller announced no such route for it, and then the RIB is not asked |
| `withdrawals-kept-by-rib` | Not sent, because the RIB's own route holds the prefix at the peer |
| `withdrawals-lost` | Neither sent nor queued |

`eor-lost` names the families whose End-of-RIB nothing will send. `reasons` says
why the peer took less than the commit offered it:

| Reason | Meaning |
|--------|---------|
| `not-established`, `initial-sync`, `forwards-pending` | The work waits. `not-established` is a loss when the session ended during the send, and for the End-of-RIB of a `manual-eor` peer, which its next initial sync does not send |
| `rib-decides`, `rib-keeps-route`, `route-kept`, `nothing-to-withdraw`, `family-not-negotiated`, `routes-dropped` | Nothing is lost. `route-kept` says another announcer or the configuration still announces the route. `routes-dropped` says export policy changed what the withdrawal became |
| `withdraw-refused`, `send-failed`, `queue-full`, `send-stopped`, `eor-refused` | The work is lost |

Only a loss makes the command answer `error`. A peer whose session is down is no
failure, because its queue holds the withdrawal. The error names each peer that
lost work, with the reasons of the loss, because an error answer's payload is
dropped in transit and the sentence is all a plugin receives.

An announcement line that was not accepted in full also makes the command answer
`error` naming it, and the lines after it are still sent. The commit is closed by
then, so the error gives the `send bgp <selector> update text` command that sends
the work again. For a lost withdrawal or End-of-RIB, the command names that peer
alone, and the routes it lost. A withdrawal that failed part way can name a route
that did leave: to withdraw it twice changes nothing.

No command is given when a later line of the commit names one of the same
routes, whatever its selector or path identifier, because the command could undo
that line. The error then names the routes and gives
`show rib bgp | advertised`, which shows what the peers were sent. The error
holds at most 8 such entries and counts the rest. An entry names at most 64
routes, and no line of an entry is longer than 1024 characters. Withdrawals past
that length are split into several commands. An announcement past it is named by
its routes, with no command.
<!-- source: internal/component/bgp/plugins/cmd/commit/retry.go -- retryAdvice, announcementRetry, withdrawalRetries, namedAfter -->

The withdrawals of one family leave in as many UPDATE messages as they need, each
within the size the session negotiated. `withdraw-refused` says a route was too
large for a message of its own. The routes before it in the family are sent, and
it and the ones after it are lost.
<!-- source: internal/component/bgp/plugins/cmd/commit/commit.go -- handleNamedCommitEnd, shortfallSentence -->
<!-- source: internal/component/bgp/plugins/cmd/commit/peers.go -- peerRows, peerFailures, addWithdrawalRetries, addEORRetries -->
<!-- source: internal/component/bgp/reactor/reactor_api_batch.go -- withdrawNLRIBatch, writeWithdrawNLRIBatch, withdrawBatchFromPeers -->
<!-- source: internal/component/bgp/reactor/reactor_api_forward.go -- AnnounceEORReport, noteEORNotEstablished -->
<!-- source: internal/component/bgp/types/peer_report.go -- PeerReport -->
<!-- source: internal/component/bgp/types/reactor.go -- EORReportReactor -->
<!-- source: internal/component/bgp/reactor/peer_queued_withdraw.go -- buildWithdrawRun -->
<!-- source: internal/component/bgp/reactor/origin_direct.go -- the route-kept outcome -->
<!-- source: internal/component/bgp/reactor/origin_intake.go -- the rib-decides outcome, and withdrawOriginFromPeer when the RIB is not asked -->
<!-- source: internal/component/bgp/types/types.go -- PeerCommitResult -->
<!-- source: internal/component/bgp/transaction/commit_manager.go -- CommitManager -->

---

## Action-First Syntax (Legacy)

### Show Commands

```
show neighbor [<ip>] [summary|extensive|configuration] [json]   # ExaBGP API 4 script command (translated by ze exabgp plugin)
peer [<selector>] show [summary|extensive|configuration]        # ExaBGP API 6 script command (translated by ze exabgp plugin)
show adj-rib in [<afi> <safi>]
show adj-rib out [<afi> <safi>]
```

The `show neighbor` and `peer show` forms above are ExaBGP process-API commands
answered by the `ze exabgp plugin` bus endpoint wrapper in ExaBGP's 5.0.15 or
6.0 format (`docs/architecture/exabgp-bridge.md`), backed by Ze's native
`show bgp peer | limit ip <address> | session-facts` for a single exact remote
address and `show bgp peer | session-facts` otherwise. On Ze's own CLI, `show neighbor` displays the host kernel
neighbor (ARP/ND) table, while native BGP peer inspection uses
`show bgp peer <selector>` (and `| session-facts`).
<!-- source: internal/exabgp/bridge/bridge_show_neighbor.go -- parseShowNeighbor, ShowNeighborCommand -->
<!-- source: internal/component/bgp/plugins/cmd/peer/session_facts.go -- selectPeerEntries, buildSessionFactsResponse -->

### Announce/Withdraw

All route operations now use `update text` syntax:

```bash
update text next <ip> [attributes...] nlri add prefix <prefix>
update text next <ip> [attributes...] mp <family> add prefix <prefix>
update text nlri del prefix <prefix>
update text mp <family> del prefix <prefix>
update text nlri eor
update text mp <family> eor
```

> **Note:** Legacy `announce`/`withdraw` commands have been removed.
> See "Removed Commands" section above for migration table.

### Control

```
teardown <peer-ip> <code> [<reason>]
shutdown
reload
restart
reset
enable-ack
disable-ack
silence-ack
help
version
```

---

## API Content Configuration (Ze)

### Attribute and Family Selection

An event carries every path attribute and every address family of its
message. Nothing lets a process ask for a subset:

- `subscribe` takes event names only
- a `bus { endpoint <name> { ... } }` entry sets the event `encoding` only
- the ready message carries `format`, `encoding` and `envelope` only

An event's shape is chosen from those three values alone.
<!-- source: internal/component/bgp/yang/ze-bgp-api.yang -- rpc subscribe -->
<!-- source: internal/component/plugin/yang/ze-plugin-conf.yang -- bus endpoint encoding -->
<!-- source: pkg/plugin/rpc/types.go -- ReadyInput -->
<!-- source: internal/component/bgp/types/contentconfig.go -- ContentConfig -->

Selecting a subset of attributes or families needs a selection surface and its
wiring to be designed first.

---

## Route Attributes

Attributes are flat keyword-value pairs (no `set` keyword). Both short and long forms accepted.
API text output uses short forms; config output uses long forms.

```
next <ip>                        # Next-hop IP (required), long form: next-hop
origin igp|egp|incomplete        # Origin attribute
path <asn>,<asn>,...             # AS path, long form: as-path
pref <int>                       # Local preference, long form: local-preference
med <int>                        # Multi-exit discriminator
s-com <comm>,<comm>,...          # Standard communities, long form: community
x-com <ext>,<ext>,...            # Extended communities, long form: extended-community
l-com <lc>,<lc>,...              # Large communities, long form: large-community
originator-id <ip>               # Originator ID
cluster-list <ip>,<ip>,...       # Cluster list
label <label>                    # MPLS label (per-NLRI-section modifier)
rd <rd>                          # Route distinguisher (per-NLRI-section modifier)
info <id>                        # ADD-PATH path ID, decimal or dotted a.b.c.d (per-NLRI-section modifier), long form: path-information
atomic-aggregate                 # Atomic aggregate flag
aggregator <asn> <ip>            # Aggregator
aigp <value>                     # AIGP
split /<len>                     # Ze: prefix expansion (see below)
```
<!-- source: internal/component/bgp/types/types.go -- RouteSpec, FlowSpecRoute -->
<!-- source: internal/component/bgp/types/nexthop.go -- RouteNextHop -->

### Keyword Aliases

| Long (config) | Short (API) | Also accepts |
|----------------|-------------|--------------|
| `next-hop` | `next` | `nhop` (legacy) |
| `local-preference` | `pref` | — |
| `as-path` | `path` | — |
| `community` | `s-com` | `short-community` |
| `large-community` | `l-com` | — |
| `extended-community` | `x-com` | `e-com` |
| `path-information` | `info` | — |
| `route-distinguisher` | `rd` | — |

Lists use commas (no spaces): `path 65001,65002`. Brackets accepted for transition: `as-path [65001 65002]`.
<!-- source: internal/component/bgp/plugins/cmd/update/update_text.go -- keyword alias table -->

---

## Split Keyword (Ze Extension)

The `split` keyword expands a prefix into smaller prefixes. All attributes apply to each generated prefix.

### Syntax

```
split /<target-length>
```

### Example

```
# Announce 2 prefixes with one command
update text next 1.2.3.4 nlri add prefix 10.0.0.0/23 split /24
# → 10.0.0.0/24 next-hop 1.2.3.4
# → 10.0.1.0/24 next-hop 1.2.3.4

# With MPLS label - label applies to each prefix
update text next 1.2.3.4 mp ipv4/nlri-mpls label 100 add prefix 10.0.0.0/22 split /24
# → 10.0.0.0/24 label 100
# → 10.0.1.0/24 label 100
# → 10.0.2.0/24 label 100
# → 10.0.3.0/24 label 100

# With L3VPN - RD and label apply to each prefix
update text next 1.2.3.4 mp ipv4/mpls-vpn rd 100:1 label 200 add prefix 10.0.0.0/23 split /24
# → 10.0.0.0/24 rd 100:1 label 200
# → 10.0.1.0/24 rd 100:1 label 200
```

### Supported Families

| Family | Split Support | Notes |
|--------|---------------|-------|
| IPv4/IPv6 unicast | ✅ | Standard prefix expansion |
| IPv4/IPv6 nlri-mpls | ✅ | Label copied to each prefix |
| IPv4/IPv6 mpls-vpn | ✅ | RD + label copied to each prefix |
| FlowSpec | ❌ | N/A - uses match rules, not prefixes |
| VPLS/EVPN | ❌ | Different NLRI structure |

### Constraints

- Target length must be longer than source prefix (e.g., /23 → /24, not /24 → /23)
- Maximum expansion: implementation-dependent (avoid /8 → /32)

---

## FlowSpec Commands

FlowSpec rules use the unified `update text` syntax. The match components are
the FlowSpec NLRI (`mp ipv4/flow add <components>`); the action is carried as
a FlowSpec extended community declared with the `extended-community` attribute
before the `mp` section (`discard` is sugar for `traffic-rate 0`).

```
# Match TCP traffic to 10.0.0.0/8 port 80 and drop it
update text extended-community discard \
  mp ipv4/flow add \
  destination 10.0.0.0/8 \
  protocol tcp \
  destination-port =80

# Withdraw the same FlowSpec rule (match components identify it)
update text mp ipv4/flow del \
  destination 10.0.0.0/8 \
  protocol tcp \
  destination-port =80
```

### Match Components

| Keyword | Description |
|---------|-------------|
| destination | Destination prefix |
| source | Source prefix |
| destination-port | Destination port |
| source-port | Source port |
| port | Any port |
| protocol | IP protocol |
| next-header | IPv6 next header |
| tcp-flags | TCP flags |
| icmp-type | ICMP type |
| icmp-code | ICMP code |
| fragment | Fragment flags |
| dscp | DSCP value |
| traffic-class | DSCP value, under the ExaBGP spelling |
| packet-length | Packet length |
| flow-label | IPv6 flow label |

### Actions (then)

| Keyword | Description |
|---------|-------------|
| accept | Accept traffic |
| discard | Drop traffic |
| rate-limit <bps> | Rate limit |
| redirect <rt> | Redirect to VRF |
| redirect-next-hop | Redirect to next-hop |
| mark <dscp> | Set DSCP |
| community [...] | Add community |
<!-- source: internal/component/bgp/plugins/cmd/update/update_text_flowspec.go -- FlowSpec NLRI parsing -->
<!-- source: internal/component/bgp/route/route_community.go -- ParseExtendedCommunities (discard, traffic-rate, redirect actions) -->

---

## Filter Callbacks

The engine sends `filter-update` callbacks to external plugin filters during
UPDATE processing. This is a callback RPC (engine to plugin), not a user command.
One exchange carries a batch: the request is `{"routes":[...]}`
(`rpc.FilterUpdateBatchInput`), at most `rpc.FilterUpdateBatchMax` (64) routes
in the order the engine queued them, and the answer is `{"verdicts":[...]}`
(`rpc.FilterUpdateBatchOutput`), one verdict per route in request order, all
within one `rpc.FilterUpdateTimeout` (5 s). A reply with more or fewer verdicts
than routes is malformed: the engine applies none of it, and every route of the
batch takes its filter's on-error. A plugin running internal that registered
with `sdk.OnFilter` is called through its typed filter slot instead, with the
same verdict and no JSON (`PluginConn.CallFilter`).

Each route of `routes`:

| Field | Type | Description |
|-------|------|-------------|
| `filter` | string | Filter name (declared at stage 1, dispatches to the right handler) |
| `direction` | string | `import` or `export` |
| `peer` | string | The peer that SENT the route on import, the DESTINATION peer on export |
| `peer-as` | uint32 | That peer's ASN, with the same meaning as `peer` |
| `fields` | object | The route fields the filter declared in `reads`, keyed by vocabulary field name, in the UPDATE event's attr-map shape. A field the route does not carry is left out, and the key is absent when the filter declared no route field |
| `raw` | bytes (base64) | The UPDATE body after the 19-byte header, sent when the filter declared the `raw` read |

Each verdict of `verdicts`:

| Field | Type | Description |
|-------|------|-------------|
| `action` | string | `accept`, `reject` or `modify` |
| `sets` | list | The route fields the filter changes, on `modify`: each a `field`, an `action` and a `value` |
| `raw` | bytes (base64) | A whole-body replacement, on `modify`, from a filter that declared the `raw` read. It ends the chain |
| `teardown`, `notify-code`, `notify-subcode` | bool, uint8 | Close the session after the import chain. Honored on import only |
| `error` | string | The filter could not judge this route: the engine applies its on-error to this route alone and reads nothing else of the verdict |

<!-- source: pkg/plugin/rpc/types.go -- FilterUpdateBatchInput, FilterUpdateBatchOutput, FilterUpdateInput, FilterUpdateOutput -->
<!-- source: internal/component/bgp/policychain/external.go -- judgeExternal, externalAnswer -->
<!-- source: internal/component/plugin/ipc/filter_slot.go -- CallFilter -->

**`peer` and `peer-as` change meaning with the direction, and the callback says
so only through `direction`.** The import chain passes the sending peer
(`runIngressPolicyChainMeta`) and the export chain passes the destination
(`runEgressPolicyChainASN4ForPeer`), both through the library chain's external
member (`runLibraryChain`). A filter that
reads the ASN as "who sent me this" is wrong on export, where nothing in the
callback names the sender at all.

**A filter's declared `Direction` does not gate dispatch.** `FilterDecl.Direction`
is carried to `plugin.FilterRegistration.Direction` and read by nothing in the
engine, so a filter is called on whichever chain the operator's config names it
in. Direction lives on the config attachment point, and a filter that must act on
one direction only tests `direction` itself.
<!-- source: internal/component/bgp/reactor/filter_ordered.go -- runIngressPolicyChainMeta, runEgressPolicyChainASN4ForPeer -->
<!-- source: internal/component/bgp/reactor/filter_library.go -- runLibraryChain -->
<!-- source: internal/component/plugin/server/startup.go -- the one writer of FilterRegistration.Direction -->

<!-- source: internal/component/plugin/server/server.go -- CallFilterUpdate builds the filter-update request -->
<!-- source: pkg/plugin/sdk/sdk_callbacks.go -- OnFilter, answerFilterBatch handle it plugin-side -->

---

## Response Format

### Success (with serial prefix)

```json
{"type":"response","response":{"serial":"1","status":"done"}}
```

### Error

```json
{"type":"response","response":{"serial":"1","status":"error","data":"description"}}
```
<!-- source: internal/component/plugin/types.go -- Response struct -->

### Rejected rows: `errors` and `data`

A handler can answer with a row generator rather than a built payload. It can
reject a row while the walk continues. A consumer that reads the whole answer as
one string sees the rejected rows under a SIBLING key. A partial result therefore
renders, instead of collapsing into one error string.

| Answer | Rendering |
|--------|-----------|
| rows, no rejected row | `{"peers":[...]}`, or a bare `[...]` when the handler names no envelope. Unchanged |
| rows and rejected rows | `{"peers":[...],"errors":[...]}` |
| rejected rows, no envelope key | `{"data":[...],"errors":[...]}` |
| the handler names its envelope `errors` | refused, on this path and on the record path |
<!-- source: internal/component/plugin/types.go -- Records.MarshalJSON -->
<!-- source: pkg/plugin/rpc/collapse.go -- CollapseRecords, AnswerErrorsKey, AnswerDefaultKey, ErrReservedEnvelopeKey -->

`errors` appears only when a row was rejected. An ordinary answer keeps the shape
it had, and no consumer meets a key it has not seen. `data` is where the rows go
when the handler names no envelope and a row was rejected. A bare array has
nowhere to carry a sibling.

`| count` counts the rows the command produced and never the rejected ones, so
the two collections stay separately countable. A commit that applied 97 leaves
and rejected 3 renders both, rather than the 97 being lost with the error.

Two kinds of handler answer with a generator. `system command list` is the
engine's, and a plugin command handler is the SDK's. Every other command returns
a built payload, and none of these keys appears for it.
<!-- source: internal/component/plugin/server/system.go -- commandRows -->
<!-- source: pkg/plugin/records.go -- Records -->

### A plugin command answers with records

`execute-command` is the callback the engine sends for a command a plugin
registered. Every plugin answers it with a head, its records and a terminator,
and the engine reads that sequence for every plugin.
<!-- source: pkg/plugin/sdk/sdk_dispatch.go -- Plugin.answerExecuteCommand -->
<!-- source: internal/component/plugin/ipc/rpc.go -- PluginConn.SendExecuteCommandAnswer -->

The handler decides what it produces, and the wire decides how it travels.

| The handler returns | On the wire | What `routeToProcess` builds |
|---------------------|-------------|------------------------------|
| a built value | the `doc` item type and one record carrying that value | `plugin.RawJSON`, unchanged |
| a `plugin.Records` walk of 256 rows or fewer | the `doc` item type and one record carrying the collapsed document | `plugin.RawJSON` over that document |
| a `plugin.Records` walk of more than 256 rows, declaring no columns | the `map` item type and one record for each row | `plugin.Records` over the arriving rows |
| a `plugin.Records` walk of more than 256 rows, declaring its columns | the `tab` item type, the names on the head, and one positional record for each row | `plugin.Records` over the arriving rows, carrying the head's names |

The dispatcher branches on the head's item type and never on what the handler
returned. A bounded walk is therefore the document it has always been, and only a
walk that streams reaches an operator as records.

A `tab` answer reaches the operator as the same objects a `map` answer would
have carried. The engine forwards the head's column names beside the rows, and
the rendering zips each positional row against them. A command that declares a
schema and one that does not therefore answer one document for the same data.

A walk can state scalars beside its rows, such as a count of them
(`Records.Scalars`), which it knows once its last row has passed. A bounded walk
carries them in its document. A streamed one carries them on its terminator, and
each reader puts them back beside the rows: the collapse for a surface that takes
the answer whole, and `RenderOptions.Scalars` for the SSH exec channel, where a
streamed `| ndjson` writes them as its last line
(`docs/architecture/api/ipc_protocol.md`, "Lines" and "SSH exec channel").
<!-- source: internal/component/command/pipe.go -- RenderOptions -->
<!-- source: internal/component/ssh/answer.go -- writeExecRecordsWithOptions -->
<!-- source: internal/component/plugin/dispatch/command.go -- streamedPluginResponse -->
<!-- source: internal/component/command/render_records.go -- RenderRecords, answerDocument -->
<!-- source: pkg/plugin/records.go -- Records.WriteAnswer -->
<!-- source: pkg/plugin/rpc/answer_write.go -- WriteRecordAnswer, WriteDocumentAnswer -->
<!-- source: internal/component/plugin/dispatch/command.go -- routeToProcess, pluginAnswerRows -->

The value a built payload carries is unchanged, byte for byte. Only the frame
around it changed, and it changed for every peer. No declaration selects the
frame: `CommandDecl.Shape` states what the ANSWER holds, for the pipe layer to
publish and to refuse against, and the walk length alone decides which frame
carries it. So there is one frame and every reader knows it before the first
line.
<!-- source: pkg/plugin/rpc/types.go -- CommandDecl.Shape -->

The rows are pulled as the operator's rendering writes them, so the engine never
holds the whole collection for a walk that streams. A row wider than one wire
message is rejected and the walk continues. That row reaches the operator under
`errors`, beside the rows that were applied.
<!-- source: internal/component/plugin/server/system.go -- handleSystemCommandList, commandRows -->

### Show BGP peer detail

`GET /api/v1/peers/rs1` dispatches `show bgp peer | limit name rs1` and answers
its result unchanged: the list of peer rows, holding the one row of the selected
peer, which carries every detail field, its configured name under `name`. This
excerpt from `show bgp peer | limit name rs1 | json` shows a peer waiting to
retry after a refused TCP connection.

```json
[
  {
    "name": "rs1",
    "address": "127.0.0.1",
    "state": "idle",
    "peer-state": "connecting",
    "state-reason": "connect-refused",
    "reason-detail": "dial tcp 127.0.0.1:0->127.0.0.1:63459: connect: connection refused",
    "next-retry": "2026-12-03T14:55:04.289040639Z"
  }
]
```
<!-- source: internal/component/api/rest/server.go -- RESTServer.handlePeerByName -->
<!-- source: internal/component/bgp/plugins/cmd/peer/peer.go -- addPeerDetailFields -->

### Show Adj-RIB

```json
{
  "routes": [
    {
      "nlri": "10.0.0.0/8",
      "next-hop": "192.168.1.2",
      "origin": "igp",
      "as-path": [65002]
    }
  ]
}
```

---

## Command Dispatch

### Command Tree Structure

> **Note:** This tree shows the **internal noun-first dispatch structure**, not
> the user-facing grammar. User-facing commands are verb-first
> (`show`/`request`/`clear`/`update`/`monitor` roots, such as `show bgp peer | limit name <name>`,
> `send bgp <sel> cached <id>`, `clear bgp rib in`); the noun-first RPCs below remain
> only for internal dispatch. Nodes such as `peer/<selector>/announce` and
> `peer/<selector>/withdraw` reflect removed verbs (see "Removed Commands").

```
daemon
├── shutdown
├── reload
├── restart
└── status

plugin
└── session
    ├── ready
    ├── ping
    └── bye

bgp
├── help
├── command
│   ├── list
│   ├── help
│   └── complete
├── event
│   └── list
├── log
│   ├── levels            # Show subsystem log levels
│   └── set               # Set subsystem log level at runtime
├── metrics
│   ├── values            # Show Prometheus metrics (text format)
│   ├── list              # List metric names
│   └── pool              # Per-attribute pool occupancy and dedup rates
└── plugin
    ├── encoding
    ├── format
    └── ack

peer
├── list
├── detail [| capabilities|statistics|session-facts]
└── <selector>
    ├── detail [| capabilities|statistics|session-facts]
    ├── teardown
    ├── announce
    ├── withdraw
    └── group

rib
├── routes [| advertised|received|sent-received] [| filter ...] [| count|first|last|histogram|graph]
├── best [| filter ...] [| count|first|last|histogram|graph|reason]
├── status
├── clear [in|out]
├── inject <peer> <family> <prefix> [attrs...]
└── withdraw <peer> <family> <prefix>

group
├── start
└── end

monitor
├── bgp                   # Live peer dashboard (TUI)
└── event                 # Stream live events (keeps session open)
```

---

## Ze Implementation Notes

### Command Dispatcher

```go
type Handler func(ctx *Context, peers []string, remaining string) error

type DispatchTree map[string]interface{}  // Handler or nested DispatchTree

func Dispatch(tree DispatchTree, tokens *Tokenizer, reactor *Reactor) (Handler, []string) {
    // Walk tree consuming tokens
    // Return handler and matched peers
}
```
<!-- source: internal/component/plugin/dispatch/command.go -- Dispatcher, Handler -->

#### The dispatcher takes the line with its pipe chain

`Dispatch` accepts a line with a pipe chain from every caller. It reads the
line once (`command.ReadDispatchLineWith`): the command part and the chain under
the one grammar, the chain's aliases expanded, and the chain partitioned for
the command (`partitionPipeChain`). An unfinished quote anywhere on the line is
refused with its column before anything resolves.

The reader judges the words after the command the dispatcher itself runs
(`Dispatcher.resolveLine`, the `command.CommandResolver` it passes): a builtin
first, so a selector value typed inside the command (`show bgp peer edge1`)
is a word of the command and never of its tail, and that match is
the one `dispatchLine` runs (`lineMatch`), its arguments the words after it
on the line as read, so the line is matched once; else the longest leading
run of words that is a builtin, plugin or subsystem command path, so a child a
plugin registers under a builtin (`show bgp rpki status` under `show bgp`) is
the command, never a word its parent would judge. A plugin may register a
prefix whose model declares a deeper `ze:command` node: an external plugin
that declares `show acme-monitor` at Stage 1 while its module declares `show
acme-monitor target` with a `name` leaf. The resolver then extends the plugin
match to the deepest node the model declares within the line, at most 16
words (`command.LongestDeclaredCommand`), so `show acme-monitor target
probe-b` is judged as `show acme-monitor target`, whose leaf takes `probe-b`;
the route to the plugin (`routeToProcessWithEvents`) validates the words after
that node by its leaves (`ValidateModelArgs`) and still sends the plugin the
name it registered with every word after it. For a builtin, the resolver also
hands the reader the builtin's own leaves (`command.CommandResolution.ArgDefs`,
with `HoldsArgDefs`), the ones `dispatchLine` passes to `ValidateArgs`, so the
words are judged by the declaration that validates them, and names the leaves
a value typed inside the path already fills (`command.CommandResolution.HeadBound`:
`request peer edge1 pause` binds the selector to `edge1`). Such a leaf takes
no word after the command, so `request peer edge1 pause extra` is refused for
`extra`, and the fix of that refusal starts with the command as typed,
selector included (`request peer edge1 pause`); for a plugin or
subsystem command, and on every reader that holds no dispatcher, the leaves
are the ones the model declares for the path (`command.RegisterArgDefSource`).

The reader writes the words that name the command as Ze spells them
(`spellCommandWords`), because the resolver matches them without regard to case:
`REQUEST peer Edge1 PAUSE` is read as `request peer Edge1 pause`. A value typed
among them keeps its letters, and so does every word after the command. A word
typed in quotes with a space inside is never two words of a path, so `show "test
kiosk" detail` does not name `show test kiosk detail` (`pathWordCount`).
Accounting, authorization and audit then see one command whatever letters were
typed, on the one-shot route and on the stream route. The routes that take a
command name without reading a line, typed dispatch between plugins and argument
completion, ask `Dispatcher.commandSpelling` before they authorize. The words
after a plugin's or a subsystem's command are counted off by word
(`wordsAfterCommand`), never by the byte length of its name.
<!-- source: internal/component/command/tail_judgment.go -- spellCommandWords -->
<!-- source: internal/component/plugin/dispatch/command.go -- commandSpelling, wordsAfterCommand, pathWordCount -->
<!-- test: internal/component/command/command_spelling_test.go TestSpellCommandWords -->
<!-- test: internal/component/plugin/server/command_spelling_test.go TestAuthorizerReadsTheCommandAsSpelled -->

A mandatory `selector` leaf has one place on the line, the one its usage shows,
and the binder takes its value in three other spellings. `Dispatch` moves the
value to its place once the line is read, before accounting and authorization
(`placeSelector`):

| Spelling | Typed | Read as |
|----------|-------|---------|
| After its keyword | `clear bgp rib in selector *` | `clear bgp rib in *` |
| After its keyword, for a leaf anchored in the path | `request peer teardown 2 selector edge1` | `request peer edge1 teardown 2` |
| Bare, after another pair | `clear bgp rib out family ipv4/unicast edge1` | `clear bgp rib out edge1 family ipv4/unicast` |
| Bare, after a command it is anchored in | `request peer pause edge1` | `request peer edge1 pause` |
| Between two other words of the path | `clear edge1 bgp rib in` | `clear bgp rib in edge1` |

An authorization entry is compared with the text of the line, so an entry that
names a peer, or the words in front of the selector, covers every spelling. An
entry on the command's words alone covers none of them where the selector stands
among those words: the line reads `request peer edge1 pause` however it was
typed, and an entry `request peer pause` never matches it. The
leaf decides and not `RequiresSelector`: `request bgp rib release-routes` is
registered with no selector guard and its selector is placed too. The handler
reads the same arguments for a selector moved there as for one typed inside the
path.

One line is refused instead, before authorization, and accounted as typed:

| Refused | Typed | Why |
|---------|-------|-----|
| The selector given twice after the command (`refuseSelectorTwice`) | `clear bgp rib in selector edge1 selector edge2`, `request peer disable selector edge1 selector edge2` | Ze does not choose between two peers. A free text (`ze:rest-of-line`) that starts with the keyword counts as the second one when the first value was typed after the command too |

With the selector in its own place, every word of a free text is text, as the
leaf's description says: `request peer edge1 disable selector edge2` disables
edge1 with the message `selector edge2`. Behind the text's own keyword the same
holds for every spelling (`disable selector edge1 message selector edge2`).

The line stays as typed when its words give no selector: the keyword with no
value, a value the leaf refuses, or several bare words. Nothing runs: the
selector guard refuses such a line before authorization, the binder after it. A word a modifier group
claims is the group's, so `send bgp unicast 192.0.2.0/24 tag selector edge1`
gives a tag and no selector. An empty value is refused wherever it is typed, on
a command that requires a selector and on every `zt:peer-selector` leaf (length
1 to 1024), because an empty peer reads as every peer. On a command that requires
a selector, a peer the caller gave out of band (`CommandContext.Peer`) is not
replaced by one typed after the command. One typed inside the command replaces it
(`applyExtractedSelectors`).

The selector is the only leaf a line may fill between two words of the path
without saying which leaf it is (`command.ImplicitInvocationArg`), because it is
the only one whose place the dispatcher finds wherever it is typed. Three kinds of
value are read there:

| Value typed between two words of the path | Example | Read as |
|--------------------------------------------|---------|---------|
| The mandatory `selector` leaf, at any place | `clear edge1 bgp rib in` | Moved to its place |
| A leaf the model anchors to the word in front of it: a container above the command declares it | `create interface name lan address 10.0.0.1/24` | The leaf, where its usage shows it |
| A leaf the word in front of it names | `create interface dummy name lo1 unit 100`, `request config artifact <artifact> download begin` | The leaf, where its usage shows it |
| Any other value | `request bgp-rib plugin restart`, `request edge1 peer ipv4/unicast refresh` | No command |

A line of the last row names no command, so it gets the refusal any unknown
command gets, before authorization, and is accounted as typed. Bound by guess, it
would run `request plugin restart` under a text that an entry on that command does
not match. The `ze <verb>` client splits a value out of a command's words by the same
three cases (`inlineLeaf`).

The longest path that matches is the command, with one exception. A longer path that
matches only because a word of a shorter command is read as a value, and the leaf
refuses that word, loses to the shorter command (`command.TakesPathWord`). `request
config artifact save review <id>` holds the words of `request config artifact
<artifact> review`, and `save` is no artifact, so the line runs `request config artifact
save`. A refused value that no command spells stays a value, and the refusal names it.
The API engine picks the command the same way (`invocationCommandMeta`).
<!-- source: internal/component/command/invocation_match.go -- TakesPathWord -->
<!-- source: internal/component/plugin/dispatch/command.go -- matchBuiltinTokens, takesPathWord -->
<!-- source: internal/component/api/invocation.go -- invocationCommandMeta -->
<!-- test: internal/component/plugin/server/path_word_value_test.go TestACommandWordIsNotReadAsAValueItsLeafRefuses -->

A mandatory leaf of the second and third rows can also be typed after the command.
`Dispatch` moves its value to its place then, as it moves the selector's, before
accounting and authorization (`placePathValues`):

| Typed | Read as |
|-------|---------|
| `update fleet divergence name adopt edge-01 version <v>` | `update fleet divergence name edge-01 adopt version <v>` |
| `request config artifact set artifact <id> name <n> text <t>` | `request config artifact <id> set name <n> text <t>` |
| `create interface name address name lan prefix 10.0.0.1/24` | `create interface name lan address prefix 10.0.0.1/24` |
| `delete container volume name instance web data` | `delete container volume name data instance web` |

An entry that names the value then covers every spelling, and an entry on the
command's words alone covers none of them, as for a selector that stands among those
words. The handler reads the value as it reads one typed in place.

Two lines stay as typed. One gives no one value for the leaf: `create interface
name address lan 10.0.0.1/24` holds two bare words, so the handler finds no name in the
place it reads and refuses it. The other fills an optional leaf: `delete agent skill
agent all` and `delete agent all skill` are two texts, and an entry on one does not
match the other. The optional leaves named by a word inside their command are the
`agent` of `create`, `show` and `delete agent skill`, the `artifact` of `show config
artifact check` and the `session` of `request peer <selector> plugin session ready`.
<!-- source: internal/component/plugin/dispatch/selector_keyword.go -- placeSelector, placeInlineSelector, placePathValues, placeLeafValue, pathValueKey, selectorPathIndex, selectorWordIndex, refuseSelectorTwice -->
<!-- source: internal/component/iface/cmd/manage.go -- usageRefusal, handleAddrAdd, handleUnitAdd -->
<!-- source: internal/component/config/infra/authz_match.go -- commandForm, entryReaches -->
<!-- source: cmd/ze/internal/cmdutil/cmdutil.go -- inlineLeaf, Resolution.keepsInlineSlot -->
<!-- test: internal/component/plugin/server/path_value_place_test.go TestDenyEntryCoversAPathValueWhereverItIsTyped -->
<!-- test: internal/component/plugin/server/path_value_place_test.go TestAnOptionalPathValueStaysWhereItIsTyped -->
<!-- test: internal/component/config/infra/authz_match_value_test.go TestUnknownMatchEntriesReadsAValueInItsPlace -->
<!-- test: cmd/ze/internal/cmdutil/cmdutil_test.go TestOnlyAValueTheDaemonReadsInsideACommandIsSplit -->
<!-- test: internal/component/plugin/server/path_value_authz_test.go TestDenyEntryIsNotPassedByAValueInsideTheCommand -->
<!-- test: internal/component/plugin/server/path_value_authz_test.go TestOnlyTheSelectorIsGuessedInsideACommand -->
<!-- test: internal/component/iface/cmd/manage_named_values_test.go TestCreateInterfaceNameIsReadInItsPlace -->
<!-- source: internal/component/command/argbind.go -- TakeLeafValue -->
<!-- source: internal/component/config/yang/coreyang/ze-types.yang -- peer-selector -->
<!-- source: internal/component/command/dispatch_line.go -- DispatchLine.WithCommandWords -->
<!-- source: internal/component/command/invocation_match.go -- ImplicitInvocationArg -->
<!-- test: internal/component/plugin/dispatch/selector_spellings_test.go TestSelectorSpellingsGetOneVerdict -->
<!-- test: internal/component/plugin/dispatch/selector_spellings_test.go TestEmptySelectorSpellingsAreRefused -->
<!-- test: internal/component/plugin/dispatch/selector_refusals_test.go TestPathValueOfAnotherLeafIsRefused -->
<!-- test: internal/component/plugin/dispatch/selector_refusals_test.go TestSelectorGivenTwiceIsRefused -->

The stream route reads with the
same resolver (`Dispatcher.ReadStreamLine`), and so do the daemon's SSH
formatters: the hub hands the SSH server the dispatcher's resolver
(`Dispatcher.LineResolver`, `zessh.Server.SetLineResolver`), the exec
channel's formatter reads the line with it (`command.RenderOptions.Resolve`,
`command.canonicalLineWith`), and each session model it builds
(`cli.Model.SetLineResolver`) reads both its formatter's line and a monitor
line with it, so a formatter and the dispatcher never read one line as two
commands. The web formatters read with it too: the hub hands the web's editor
manager the dispatcher's resolver (`web.EditorManager.SetLineResolver`), and
the web CLI terminal, the supplied inspection, the tool pages, the
related-tool overlay and each web CLI view's model read their formatter's
line with it. The standalone SSH server, started with no BGP block, gets the
same API server (`sshStandaloneInputs.APIServer`). Its dispatcher supplies
the resolver and admits interactive live views under the session's identity
and authorization policy. This server installs no generic monitor or
streaming executor. A reader that holds no
dispatcher (`command.ReadDispatchLine`, `command.CanonicalLine`,
`command.ReadStreamLine`, and a formatter given no `RenderOptions.Resolve`,
for a client process or the offline editor) resolves the command from the
paths its process recorded and the model declares (`dispatchedCommand`),
which knows literal paths only and no alias.

The reader keeps the stages in the order the operator typed them, with one
exception. On a command its owner opened to protocol providers
(`RegisterProviderCommand`), a `| limit protocol <p>` stage typed after other
`| limit` stages is moved first among the stages, and the moved line is read
again (`protocolFirstLine`): `show rib | limit family ipv4/unicast | limit
protocol bgp` reads as `show rib | limit protocol bgp | limit family
ipv4/unicast`, the line `show rib bgp | limit family ipv4/unicast` rewrites to.
Every `| limit` stage narrows the command's data before any view, so the move
changes no answer; it gives authorization one prefix to match, whatever order
the `| limit` stages were typed in. The stage moves only past `| limit` stages:
one typed after a view or another operation is left for the late-operation
refusal, and a line naming two protocols for the two-protocols refusal. So the
line `CanonicalLine` answers is the line as typed, byte for byte, only when
nothing rewrote or moved it; on a command no owner opened, nothing moves. The
moved line already holds its protocol stage first, so reading it again moves
nothing.
<!-- source: internal/component/command/provider_merge.go -- protocolFirstLine -->
<!-- source: internal/component/command/dispatch_line.go -- ReadDispatchLine, ReadDispatchLineWith, CommandResolver, DispatchLine -->
<!-- source: internal/component/command/pipe_partition.go -- partitionPipeChain -->
<!-- source: internal/component/command/tail_judgment.go -- CanonicalLine, canonicalLineWith, judgeCommandTail, judgeTail, judgeDeclaredLimits, dispatchedCommand -->
<!-- source: internal/component/plugin/dispatch/handler.go -- Dispatcher.LineResolver -->
<!-- source: internal/component/ssh/ssh.go -- Server.SetLineResolver -->
<!-- source: internal/component/cli/model_monitor.go -- Model.SetLineResolver -->
<!-- source: internal/component/web/cli_format.go -- EditorManager.SetLineResolver, EditorManager.LineResolver -->
<!-- source: cmd/ze/hub/service_ssh.go -- wireSSHServer -->
<!-- source: internal/component/command/dispatch_line.go -- readDispatchLine, scanDispatchLine -->
<!-- source: internal/component/plugin/dispatch/command.go -- Dispatcher.resolveLine, Dispatcher.LineCommand, Dispatcher.MatchBuiltinTokens, Dispatcher.isCommandPath, headBoundLeaves, modelJudgedArgs -->
<!-- source: internal/component/command/tail_judgment.go -- LongestDeclaredCommand, leftoverWords, leftoverRefusal -->
<!-- source: internal/component/plugin/dispatch/handler.go -- Dispatcher.ReadStreamLine -->

| Step | What `Dispatch` does with a piped line |
|------|----------------------------------------|
| Arguments | the words after the command the dispatcher runs are judged first, by the line reader every consumer reads through (`ReadDispatchLineWith` with the dispatcher's own resolver here, `command.CanonicalLine` on the other routes), before the chain is checked against the command's operations: a word a keyword of the model claims stays an argument; one word that names a view of the command (one of its pipe operations or pipe aliases) is rewritten into that pipe stage, so `show bmp peers` runs as `show bmp \| peers`; a pipe operation typed inside a longer line is refused, its fix the line in pipe form; and each `\| limit <key> <value>` the command declares, as the partition hands it to the command (one a pipe alias expands into included), whose key declares a value kind is judged by that kind, a refused value answered with the kind's problem, why and fix and an accepted typed one replaced by its canonical spelling. An empty value (`\| limit name ""`), which the partition refuses on every route, is judged by the key's kind too, in the order the operations were typed, so a typed key answers its kind's refusal rather than the partition's sentence; an untyped key, a `\| limit` typed after an operation that acts on the answer, and a kind that accepts the empty value keep the partition's refusal. The line is scanned once; only a line the judgment rewrote is read again. A client's invocation flag (`command.FlagShaped`) is no word of the command's grammar, and neither is its value: the word written after `=` (`--path=<store>`), or the word typed after the flag (`--path <store>`) only when the command path declares that flag as taking a value (`registry.RegisterCommandFlags`, by exact path, a `FlagSpec` whose `ValueHint` is not `FlagValueNone`; `show data list`, `show data cat` and `show data check` declare `--path`). The judgment leaves them out and keeps them on the line where they were typed, so `show data cat --path <store> <key>` keeps `--path <store>` for the daemon's flag refusal and the local route while `<key>` is judged. A flag the path does not declare as taking a value stands alone, and the word typed after it stays a word of the command, judged like any other; but when the line holds a flag the path does not declare at all and the judgment would refuse its other words, the line is kept as typed, so the flag is answered by name where it is read (the daemon's flag refusal, `unexpected flag "--limit"` for `show route --limit 50`, or the local handler that reads it) rather than refused as a line the operator never typed. Every command then has its leftover words (the words no keyword claimed and no open positional leaf took) judged: one word taken as its default selector's value when it declares one and the key's kind accepts it, and anything else refused, whatever the command declares: no word reaches `ValidateArgs` or the handler unless a leaf or a modifier group of the command takes it. The refusal of a command with no default selector names its views (its pipe operations that take no argument and its own pipe aliases, read from their registrations), so `show host bogus` lists `cpu`, `kernel` and the other sections, and its fix uses the `\| limit` form where the command has `\| limit` keys. A view fix keeps the view named by the first leftover word unless that word is a credential. Otherwise it suggests the first view in sorted order |
| Accounting | starts on the line as read, the rewritten pipe form included, chain included, masked by `config.DisplayCommand` (a line the reader refused is accounted as typed); a typed accountant receives its tokens: the command's words, then a `\|` token, the name and the argument words of each operation |
| Authorization | a string authorizer receives the line as read; a typed one the command, its arguments, then the chain tokens, for authorization only. Read-only is the command path's flag, and a chain never changes it. A line for one network instance is judged as the bare command first ("A line for one network instance") |
| Handler | receives the operations the command declares, in the order typed, in `CommandContext.PipeOperations` and `ValidatedArgs.PipeOperations`, and never as arguments. An override's answer is held to its generic's shape (`command.CheckOverrideAnswer`). An answer the handler delivers as a generator of rows is judged without being read: it is rows, which a `count` override never answers, and its rows are not counted |
| Answer | the residual chain runs over the answer through `ApplyPipes`, for every caller that does not render the chain itself. A format that prints text (`table`, `text`, `yaml`, `ndjson`) answers that text, carried as a JSON string: what `ze cli -c` prints for the line. `json` and `raw` answer the JSON document they print |

A caller inside the daemon that renders the chain itself states it with
`plugin.CallerIdentity.RendersResidualChain`; the dispatcher then answers the
handler's data and leaves the residual chain to it. The statement is false
unless a surface sets it, so a plugin's `dispatch-command`, MCP `ze_execute`,
REST execute and gRPC get the chain applied. For them the residual chain is
validated before anything resolves, on the one-shot surface: `| save` is
refused, because the daemon never writes a caller's file.
<!-- source: internal/component/plugin/dispatch/command.go -- Dispatcher.Dispatch, applyAnswerStep, checkOverrideAnswer -->
<!-- source: internal/component/plugin/dispatch.go -- CallerIdentity -->

A plugin process receives the declared list in the request itself:
`routeToProcess` writes it into the `pipe` list of `rpc.ExecuteCommandInput`,
beside the arguments and never inside them, over the forked TLS connection
and over `DirectBridge` alike, and the SDK hands it to the `OnExecuteCommand`
handler as its `pipe` parameter. A subsystem's command receives the same list
in its request (`SubsystemHandler.Handle`), the operations its judgment staged
first (`dispatchSubsystem`), as route R9 sends a plugin. A builtin proxy forwards the
declared list of the line it ran (`Dispatcher.ForwardToPlugin`), or names the
list itself (`Dispatcher.ForwardToPluginWithPipe`) where the plugin command
computes with a narrowing the proxy read from its own line or no line was
dispatched, as for a stream's sample: `show interface rate` and `monitor
interface rate` forward their interface to the iface plugin as
`| limit name <name>` and no word, and the plugin reads it from its `pipe`
parameter (`rateNarrowing`). A word a proxy forwards that route R9 rewrites
into a pipe stage reaches the plugin as that operation, ahead of the list
("Every route validates").
<!-- source: internal/component/plugin/dispatch/command.go -- routeToProcessWithEvents, pluginPipe, dispatchSubsystem, ForwardToPluginWithPipe -->
<!-- source: internal/component/iface/cmd/interface_rate.go -- forwardRates, rateNarrowing -->
<!-- source: internal/component/iface/rate_command.go -- rateNarrowing, rateAnswer -->
<!-- source: pkg/plugin/sdk/sdk_callbacks.go -- ExecuteCommandHandler, executeCommandAnswer -->

The rendering surfaces send the line as typed. The SSH exec channel, the
interactive model (`cli.Model`, on SSH, in the web CLI's views and in `ze start
--cli`), the web CLI terminal and the web tool pages dispatch the whole line
with `RendersResidualChain` set, and build their formatter from the same
partition with `ProcessPipesDefaultFormatChecked` (or its `Local` or `Result`
form), which applies only the residual chain. That formatter reads the line
as the dispatcher does, with the dispatcher's resolver where the surface
holds it (`command.RenderOptions.Resolve`, above), so a view word or a
default-selector value typed after the command shapes the answer as its pipe
stage on both sides, and `ze <verb>` sends the daemon the line in that form
(`cmdutil.RunCommand`). A `zessh.CommandExecutor` and a
`cli.CommandExecutor` are called only by such a renderer, so the daemon's
factories for them set the statement.
<!-- source: internal/component/command/pipe.go -- ProcessPipesDefaultFormatChecked -->
<!-- source: internal/component/ssh/ssh.go -- execMiddleware, CommandExecutor -->
<!-- source: internal/component/cli/model_mode.go -- executeOperationalCommand -->
<!-- source: internal/component/web/cli_terminal.go -- executeTerminalOperationalResult -->

A renderer in another process holds no `CallerIdentity`. The editor's model
over SSH (`ze config edit`) therefore sends `DispatchLine.DeclaredLine`: the
command part and only the operations the command declares, then `| raw`, so
the daemon runs the declared operations in the handler and answers the
handler's JSON with no pipe metadata, and the sender applies the residual
chain once. `ze cli -c` sends the typed line over SSH exec, where the exec
channel renders it. The functional-test engine steps (a plugin's
`dispatch-command`) send the typed line, with the default format stage
appended when the chain names no format (`command.DefaultFormatStage`), and
render nothing: a plugin process holds only the operations the `init()` of its
own binary declared, never those another plugin declares only at Stage 1 (an
external program's own operations), so only the daemon can partition the
chain, and the step reads the answer it
gives a data caller, the text `ze cli -c` prints for a chain rendering text.
<!-- source: internal/component/command/dispatch_line.go -- DeclaredLine -->
<!-- source: internal/component/config/cli/cmd_edit.go -- sshCommandExecutor -->
<!-- source: internal/test/cli/cmd_engine_steps.go -- pipedEngineDispatch -->

No reader splits a piped line on its own. A caller that only asks which
command a line names, or whether a chain follows it (the model's `monitor
ping` and `monitor traceroute` detectors, the subject an explanation is about,
the engine steps' choice of route), reads it with `command.ReadCommandPart`,
under the one grammar, so a quoted `|` stays part of a word. Every reader that
applies a chain goes through the partition. `TestEveryPipeSplitGoesThroughThePartition`
judges both: in the command package, a function that reads a chain must also
partition it, unless it holds no command (`ze pipe`, an alias expansion, the
accounting tokens, a client's presentation suffix); in every file that imports
the package, a `strings` call that cuts at a pipe literal, or a call of
`ParsePipe`, fails it. Its twin in `plugin/server` judges the streaming-handler
lookups.
<!-- source: internal/component/command/pipe.go -- ReadCommandPart -->
<!-- test: internal/component/command/pipe_split_partition_test.go TestEveryPipeSplitGoesThroughThePartition -->
<!-- test: internal/component/plugin/dispatch/streaming_lookup_test.go TestEveryPipeSplitGoesThroughThePartition -->

A REST or gRPC request's structured parameters are written into the command
part, before the first pipe outside quotes, so they reach the handler as
arguments and the chain stays the one the caller typed (`buildInvocation`).
`WriteInvocation` quotes a value holding a pipe or a double quote, so a
parameter never opens an operation.

Every route that takes structured parameters also takes one optional, ordered
`pipe` list: a derived MCP tool, REST `POST /api/v1/execute` and gRPC
`Execute` and `Stream`. Each element is an operation name and its argument
words (`{"name": "match", "args": ["established"]}`). The adapter judges each
name against the command's `pipe-operations` (`PipeOperationsForCommand`, the
list `show command help` answers) and refuses any other name, naming the
valid ones, before anything runs. It then writes the list after the
parameters, and after any chain the caller typed in the line, one
`| name args` stage per element, in order; each argument word goes through
`WriteInvocationValue`, so a word holding a pipe or a quote stays one word and
opens no stage. The dispatcher partitions the result as it partitions a typed
line, so the list answers what `<command> | name args` answers, and the order
is the chain's: a declared operation after a generic one is refused as it is
when typed. The list's JSON Schema is declared once (`PipeListSchema`) and the
MCP tool schema and the OpenAPI document both publish it; its JSON form is
read strictly (`DecodePipeList`), so a misspelt element key is refused rather
than dropped.
<!-- source: internal/component/command/pipe_list.go -- WritePipeList -->
<!-- source: internal/component/command/pipe_list.go -- PipeListSchema -->
<!-- source: internal/component/api/invocation.go -- appendPipeList -->
<!-- source: internal/component/mcp/tools.go -- generatedCommand -->
<!-- test: internal/component/api/invocation_pipe_list_test.go TestPipeListElementCannotOpenAChain -->
<!-- test: internal/component/mcp/tools_pipe_list_test.go TestDerivedToolPipeList -->
<!-- source: internal/component/api/invocation.go -- buildInvocation -->
<!-- source: internal/component/command/arguments.go -- WriteInvocation -->
<!-- source: internal/component/api/engine.go -- APIEngine.Execute -->
<!-- source: cmd/ze/hub/service_ssh.go -- wireSSHServer -->
<!-- source: cmd/ze/hub/view_web.go -- webViewBinding -->

A pipe inside double quotes is an argument value. `ScanInvocation` is shared by
the dispatcher and the pipeline boundary, so neither mistakes that value for
an operator. Inside double quotes, `\"`, `\\`, `\n`, `\r` and `\t` preserve a
literal quote, backslash, newline, carriage return and tab. In the command
part, a backslash outside quotes, or an unknown quoted escape, is refused; the
chain after the first unquoted pipe keeps a backslash outside quotes (below).
`WriteInvocationValue` writes
this same grammar for client values and concrete enum corrections.
An empty value is written as `""` and retained as one empty token. Spaces
inside a quoted value remain part of that value, including its trailing spaces.
The local-data route decodes these words before registry lookup and model
validation, preserving the same quoted values as daemon dispatch.
Execution requires the closing quote. `ScanExecution` refuses an unfinished
value before any handler runs, in the command part or in the chain, and names
the opening quote's one-based character column in the original line. The
refusal does not echo the value, which may contain a credential. Local command
execution and one-shot or streaming pipeline preparation use that same strict
reader before source work or file creation.
<!-- source: internal/component/command/local_data.go -- ServeLocal -->

Completion keeps using the permissive `ScanInvocation` reader while the
operator types an unfinished value. Both readers use one scanner, retaining
source offsets beside decoded tokens; completion does not need a second escape
grammar, and execution does not infer a column from stripped tokens.
Accounting and authorization read the same tokens as for any other line.
`dispatch-command-args` never reaches the tokenizer, so a pipe in its `args`
is data.
<!-- source: internal/component/plugin/dispatch/command.go -- tokenize -->
<!-- source: internal/component/command/invocation_scan.go -- ScanInvocation, ScanExecution, scanInvocation -->
<!-- source: internal/component/command/pipe.go -- parseExecutionPipeChain -->
<!-- source: internal/component/command/arguments.go -- WriteInvocationValue -->
<!-- source: internal/component/plugin/server/dispatch.go -- dispatchCommandArgs -->

#### A line for one network instance

`<verb> network instance <name> <rest>` asks the command `<verb> <rest>` for the answer
of one network instance. The line reader takes the three words out once
(`command.SplitInstance`), so no command declares a second path, and the words, the chain
and the declarations are those of the bare command. The form needs a word after the
name: `show network instance red` stays the command that shows one instance.

| Step | What it reads |
|------|---------------|
| Authorization | The bare command, chain included, decides. Then the user's local profiles are read on the full line and can only refuse (`docs/architecture/aaa-tacacs.md`, "Authorization arguments are enforced") |
| Accounting and audit | The full line |
| Refusals | After authorization, a command that does not declare the form is refused with the bare line as the fix, and so is an unknown name. A caller who can run `show network instance` gets the names of the instances and that command as the fix instead (`mayListInstances`). A stream never lists them, because its lookup does not know the caller. Before all of these, a plugin that the operator pinned to an instance (`bus endpoint <name> network-instance`) is refused every other name, with one text for a name that exists and one that does not (`pinnedInstanceRefusal`) |
| Handler | The name in `CommandContext.Instance`, `ValidatedArgs.Instance` for a stream, or `InteractiveRequest.Instance`. A plugin gets the name and the table number in `execute-command`. For a bare line that a plugin sends, the name is the `network-instance` of its request, or else its pin, when the command declares the form (`RunningInstance`) |

These rules hold on each route: a one-shot line, a stream, an interactive session, a
command one plugin runs on another, argument completion, and an API or MCP call, which
also takes its read-only decision from the bare command. A protocol provider answers in
the instance when its hidden command declares the form, and the line is refused
otherwise.

A line is recognized as operational only when its command declares the form
(`RecognizesCommand`), because the same words can be a configuration path: `delete
network instance red interface lan` stays the editor's.
<!-- source: internal/component/command/instance_line.go -- SplitInstance, WithInstance, BareLine, InstanceLine -->
<!-- source: internal/component/command/dispatch_line.go -- readDispatchLine -->
<!-- source: internal/component/plugin/dispatch/instance_command.go -- deniesInstance, InstanceRefusal, InstanceTableOf -->
<!-- source: internal/component/plugin/dispatch/command.go -- isAuthorized, isAuthorizedExplicit, isAuthorizedCommandArgs, RecognizesCommand -->
<!-- source: internal/component/plugin/dispatch/provider_forward.go -- providerAnswer -->
<!-- source: internal/component/api/invocation.go -- prepareCommand -->
<!-- source: internal/component/mcp/streamable_tools.go -- isCommandReadOnly -->
<!-- test: internal/component/plugin/server/instance_command_test.go TestInstanceCommandUsesBareAuthorizationOnEachRoute -->

#### The pipe chain takes the invocation's quote grammar

The chain after the first unquoted pipe is read under the quote grammar of the
command part, so a quoted value is one argument everywhere on the line
(owner decision, 2026-11-20). The chain has no grammar of its own: `ScanExecution`,
`ParsePipe`, the alias registry and `ze pipe` all read it through `scanChain`.

| Rule | The chain reads it |
|------|--------------------|
| Where an operation ends | at a pipe outside double quotes, joined to a word or not |
| Words of one operation | split at whitespace outside double quotes; a quoted run is one word, its quotes removed |
| Escapes inside quotes | the invocation's own: `\"`, `\\`, `\n`, `\r`, `\t`; any other is refused |
| A backslash outside quotes | a literal character, because `match` patterns and paths rely on it. The one difference from the command part, which refuses it |
| A backslash before a quote, outside quotes (`match a\"b c"`) | no escape exists outside quotes: the backslash is literal and the quote opens a run, so the word is `a\b c` |
| A quote inside a word (`match ab"c d"e`) | the run belongs to that word: `abc de` |
| A single quote | a literal character; only the double quote groups |
| An unfinished quote | refused with the column of its opening quote, as in the command part |
| An operation's argument | the decoded words; a generic operator that takes text reads them joined by one space |
| An alias expansion, and the operators of `ze pipe` | read by the same grammar; an unfinished quote in an expansion refuses the alias when it is registered |

`show log recent | match "error|warn"` therefore hands `match` the ten
characters `error|warn` as one argument. `match` is a case-insensitive
substring, so this is no alternation. A pattern that holds a literal double
quote writes it escaped inside quotes: `| match "\"value\":\"x\""`.

A command's own operation keeps the words the chain decoded: the partition
hands them to the handler in its declared list, never rewritten into the
command line, so `| path "a|b"` reaches it as the one argument word `a|b`,
never re-split.
<!-- source: internal/component/command/invocation_scan.go -- scanChain, quotedEscape, scanExecution -->
<!-- source: internal/component/command/pipe.go -- ParsePipe, parsePipeOps, chainPipeOps -->
<!-- source: internal/component/command/pipe_partition.go -- partitionPipeChain, declaredOperation -->
<!-- source: internal/component/command/alias.go -- checkAlias -->

MCP `ze_execute` and `run`, REST execute and gRPC `Execute` send the whole line
as data callers: the dispatcher applies the residual chain and answers its
result in their envelope.
<!-- source: cmd/ze/hub/main_servers.go -- serverDispatcher -->

### YANG-Typed Command Arguments

Operational commands declare their argument types as YANG leaves inside
`ze:command` containers. The same leaf metadata drives two consumers:

1. **Completer** (`command/completer.go`): enum values become tab-completion
   suggestions; keyword leaf names appear as completable tokens.
2. **Dispatcher** (`plugin/server/command.go`): validates args against ArgDefs
   between tokenize and handler call (two-phase: keyword extraction, then
   positional matching).

#### Every route validates

`command.ValidateArgs` answers a `command.ValidatedArgs`: a copy of the tokens
it judged and the leaf a lone spare positional token filled. Its fields are
private, so only a successful call builds a non-zero value; the zero value means
no tokens and no binding. `Tokens` answers a copy, so neither the route nor the
handler can change what was judged. A call that leaves a mandatory leaf unfilled
is refused with a `*command.ArgumentFaults` containing one
`*command.MissingArgumentError` for each leaf it left unfilled, even when only
one is missing. Its problem names the missing leaf, its explanation carries
the leaf's declared description (or its help summary when no description is
present), and its fix is the complete corrected command. A definition with
neither text explicitly reports that the model makes the argument mandatory
without supplying further explanation; Ze does not infer a purpose from its name.
Each missing cause still reports the lone
binding, because the dispatcher adopts a positional selector before it reports
the missing leaves. The in-process routes (R2, R3, R6, R7) write the refusal to
stderr, and a missing leaf is followed, once, by `hint: run '<command> help' to
see the arguments it takes`, because the refusal names only the leaves the line
left out and the help page names every argument (`ze` prefixes the command on
the `ze <verb>` routes, and `ze cli -c` takes it bare).
<!-- source: internal/component/command/local_data.go -- localRefusal -->

The validator reads the whole line before it refuses it, and names every fault
the line holds: a keyword with no value, a value its leaf refuses, a keyword
typed twice, a token no definition takes, and each missing mandatory leaf,
in declaration order. A leaf whose keyword or value is already at fault is not
also named missing. A line with one fault is refused with that fault alone,
except a value its leaf refuses or a missing mandatory argument, which is a
`*command.ArgumentFaults` of one so every route restates it. A line with more is refused with a
`*command.ArgumentFaults`, an operator error whose problem line counts the
faults, whose next lines name each fault in the order typed, and whose last line
is the fix. A refusal of one value fault is that fault, with no count: its
problem, its why, then the fix. Its `Unwrap` answers the operator
error and each fault, so `errors.As` finds a `*command.MissingArgumentError`
inside it as it does on its own. In the list a missing leaf also names the
words that supply it, written by the usage line's own value form
(`required argument missing: asn, as in 'asn <asn>'`); the cause's own explanation
and fix are kept out of that list entry, so only the refusal's last line is a
fix. A lone missing cause supplies its explanation and complete correction
without a count of faults. A refused value (`*command.ValueArgumentError`) reads as the config value
refusal does: the command path and the argument, the quoted value and its kind
(`is not an accepted value`, with ` (did you mean X?)` when one value is close,
`is not an unsigned integer`, `is outside the accepted range`, `is outside the
accepted length (N characters)`, `is not in the accepted format`), then its why: every accepted
value on a line of its own with its `ze:help`, in the model's order, through the
same renderer as the config refusal (`suggest.ValueLines`), the enum members of
a union then its other member types named, the declared bounds, the format in
words from the nearest typedef (never the regular expression), or the
`error-message` the restriction declares. In a list it is its problem with its
why indented under it, and never a fix line of its own. An unsigned integer leaf
that declares no range names the bounds of its width (`0..4294967295`), both for
a word that is no number and for a number too large for it.
The dispatcher asks for an `*command.ArgumentFaults` first. A list that
holds only missing arguments binds a positional selector as a lone missing
argument does, because each of them carries the same binding; a list with any
other fault binds none. A sole missing selector keeps that same typed refusal
and the selector's declared purpose, with the corrected command placing it
where the dispatcher reads it; its problem line names the command
(`request peer teardown requires a selector`), because the dispatcher restates
the fault (`selectorMissing`) and a refusal of one fault reads as that fault's
own `Problem` and `Why` (`command.StatedFault`), never as the cause it wraps.
Several unbound positional words still receive the selector guard's
explanation that no value could be chosen as the selector, as an operator
error with the same problem line. Its fix is the keyword form (one value as
the selector, the other after the keyword of the command's one other leaf)
only when the values are two, the line does not already type that leaf after
its keyword, and the two read that way in one order only: the leaf's value
check accepts its value and the selector leaf's check accepts the selector
(`selectorKeywordReading`). Neither order is taken by position, so two values
either of which may be the selector (`ipv4/unicast ipv6/unicast`) read no way.
Any other fix writes `<selector>` and no word the operator typed, because a
guessed selector would run the command on a word nobody gave it. The tail judgment leaves such a line to the guard (the
guarded leaf, below), so `announce unicast 10.0.0.0/24` is answered with
`unicast 10.0.0.0/24 are 2 values typed without a keyword, so none is taken as
the selector` and `fix: announce <selector>`, never a leftover refusal whose
fix is `announce unicast`.
That guard reads the validator's captured unplaced positional values, or the
successful validation's positional tokens; named keyword/value pairs do not
become ambiguous values merely because they occupy two words. The missing
cause owns that captured evidence and returns a copy to its caller.
Every route then restates the list through one function,
`ArgumentFaults.RestatedForLine`, so the same line reads the same on all of
them: when every fault is a missing argument or a value typed in the line,
and none was left unlisted, the fix line is the whole command, the operator's
own tokens with each refused value replaced by its correction (the close
value, the one accepted value, or the placeholder: `<hex|b64>`, `<1..4094>`,
`<1..4 characters>`, `<value>`), each missing leaf by its keyword, written
before the words of a rest-of-line leaf the line typed (`send bgp 192.0.2.1 raw
gzip DEADBEEF` answers `fix: send bgp 192.0.2.1 raw <hex|b64> DEADBEEF`); any
other list keeps each fault's line and the general fix. A value fault names the
command path before its argument (`send bgp raw encoding: "gzip" is not an
accepted value`).
A value is never quoted when its argument is a credential keyword
(`redact.IsCredentialKeyword`: the password family, `plaintext-*` and
`content`): the problem and the fix quote `<redacted>` in its place
(`newValueFault`), and the whole-command fix writes `<redacted>` for a valid
value typed after such a keyword (`wholeCommand`), as the recorded command line
holds it.
The shared validator refuses the exact `<redacted>` placeholder for these
credential arguments before dispatch, using the same value-fault path and a
correction that asks for the real value. A noncredential argument may contain
that literal text.
<!-- source: internal/component/command/argvalue.go -- newValueFault -->
<!-- source: internal/component/command/argvalidate.go -- ValidateArgString -->
<!-- source: internal/component/command/argfaults.go -- wholeCommand -->
<!-- source: internal/core/redact/redact.go -- IsCredentialKeyword -->
Concrete corrections retain their literal identity separately from placeholders:
an accepted enum named `a|b` is written as `"a|b"`, while `<hex|b64>` remains
syntax the operator replaces. The same writer preserves every already accepted
operand in the corrected line, including quoted pipes and spaces.
The routes differ only in the head of that line. The dispatcher writes the
path with the selector where it reads it, and names a missing selector by the
guard's own refusal, with the line that supplies it (`fix: create bgp peer
<selector> asn <asn>`). Every route that judges through the model
(`command.ValidateModelArgs`: the plugin process route R9, a subsystem, the RPC
wrapper R4, SSH streaming R8 and the local-data route) writes the path, then
each value it bound out of band by its keyword (`selector 192.0.2.7`); the
`ze <verb>` routes prefix `ze`. A refusal keeps at most 16 faults and says how
many more it did not list.
<!-- source: internal/component/command/argbind.go -- ValidateArgs -->
<!-- source: internal/component/command/argfaults.go -- ArgumentFaults, argumentFaultsMax -->
<!-- source: internal/component/command/argvalue.go -- ValueArgumentError, enumFault, unionFault, numberFault, rangeFault, uintFault, lengthFault, patternFault -->
<!-- source: internal/component/plugin/dispatch/command.go -- adoptablePositional, argFaultOutsideSelector, selectorAwaited -->
<!-- source: internal/component/plugin/dispatch/incomplete.go -- missingSelectorError, selectorKeywordReading -->
<!-- source: internal/component/command/argfaults.go -- RestatedForLine -->
<!-- source: internal/component/command/local_data.go -- validateModelArgsAs, modelLineHead -->
<!-- source: internal/component/plugin/dispatch/arg_faults.go -- restateArgumentFaults -->
<!-- source: internal/component/command/usage.go -- keywordUsage -->

Every route that invokes a handler calls the validator, including for a path
whose model declares no definition. Before it, the words after the command are
judged in one order, on the daemon dispatcher's route (`command.CanonicalLine`)
and on the model route (`validateModelArgsAs`) alike (`judgeTail`): a child
command (the longest known path wins the word); a word a keyword claims (a
keyword-form leaf of the command and the value after it; a `ze:modifier`
group's keyword and the words of the leaves the model declares on that group,
`update <hex>` and `update hex <hex>` alike; a word of a `choice` group), so
`show policy test export update <hex>` still reaches its handler; one word that
names a view of the command, which runs (`show bmp peers` answers as
`show bmp | peers`; on the model route the view reaches the handler in its
declared list); an open positional leaf, which is a leaf a spare word may fill
(a flag and a `ze:keyword-only` leaf take no bare word, so the qualifiers of
`show l2tp session` leave `7` of `show l2tp session 7` to the default
selector); a pipe operation inside a longer line, refused with the pipe form as its fix, even where an open leaf would take the
word; on the daemon dispatcher, for a command that requires a selector given
neither inside its path nor out of band (`selectorAwaited`, read by the
dispatcher's resolver into `CommandResolution.GuardedLeaf`), a line holding
more bare words than the command's open leaves take while the selector leaf is
one of them, which the judgment keeps as typed for the selector guard: the
leaf took its word by position alone, so no refusal here may name it as the
selector (`guardAnswers`), except a line whose words have one reading in which
a bare word is the value of a keyword-only leaf, which is refused below with
that keyword. The guarded leaf takes no word by position, so that value may be
any bare word: a reading holds when one keyword-only leaf takes the word and
the open leaves accept every other bare word in the order typed
(`loneKeywordValue`). `clear bgp rib out * ipv4/unicast` and `clear bgp rib
out ipv4/unicast *` each have one reading; `clear bgp rib out ipv4/unicast
ipv6/unicast` has two, since either word may be the selector, and stays the
guard's; then the default selector's
value, for a command that declares one,
when its key's kind accepts the word (`show interface eth0` runs as
`show interface | limit name eth0`); and else, whatever the command declares,
a refusal whose problem quotes every word of the line as typed (the words an
open leaf took included, so `request bgp rib withdraw protocol bmp 192.0.2.1
extra` is quoted with its `bmp 192.0.2.1`) and then names the words left
over, so the operator reads which of the words typed were refused
(`"show host bogus extra" holds the words bogus extra, which show host does
not take`; a word holding a space is quoted, and a word typed after a
credential keyword is named as `<redacted>`, as the quoted line masks it;
`writeLeftoverWords`), whose why says what a refusing
kind expected, and whose fix is the command with the words its grammar took
(`request bgp rib withdraw protocol bmp 192.0.2.1`), in pipe form where the
command has a view or `| limit` keys. Before any suggested pipe, the generic
fix shows the syntax of each required keyword-only leaf still missing.
For example, `show rib rpf ipv4/unicast 10.10.0.5` is refused with the
fix `show rib rpf family <family> address <address>`. The fix leaves the
values for the operator to supply. A lone leftover word that exactly one
`ze:keyword-only` leaf accepts, whose keyword the line does not hold, on a
command with no default selector, is that leaf's value typed without its
keyword (with the selector guarded, the bare word of the one reading above):
the problem names that value as the word refused, even where position left
the selector's word over (`clear bgp rib out ipv4/unicast *` holds the word
`ipv4/unicast`), the why adds `<word> is a value of <leaf>, typed after its
keyword` and the fix keeps every other word where it was typed and types the value after the
keyword, with no pipe form (`clear bgp rib out * ipv4/unicast` and
`clear bgp rib out ipv4/unicast *` both get the fix
`clear bgp rib out * family ipv4/unicast`; `keywordOnlyTaker`,
`loneKeywordValue`). No word passes through to the validator unjudged: a command that
declares no leaf and no default selector refuses every
word that names none of its views (`show l2tp listeners lan`), on a path
whose model declares no definition as on any other, and
`TestRegistryWalkStrayWord` types two stray words after every registered
command to hold it. For a command with no default selector the refusal's why
names its views, read from its pipe-filter and pipe-alias registrations
(`commandViews`). When the first leftover word names a view, the fix keeps
that view in pipe form (`show bmp peers 192.0.2.1` gets `show bmp | peers`).
A credential value never selects a view. Otherwise the fix uses the first
view in sorted order, so `show host bogus` lists `cpu`, `kernel` and the
other sections and suggests `show host | cpu`. Each
route then invokes the handler only with the tokens of the value it got.
<!-- source: internal/component/command/tail_judgment.go -- judgeTail, leftoverWords, guardAnswers, loneKeywordValue, selectorStage, leftoverRefusal, writeLeftoverWords, keywordOnlyTaker, commandViews -->
<!-- source: internal/component/command/dispatch_line.go -- CommandResolution -->
<!-- source: internal/component/command/modifier_claims.go -- ModifierClaimsOf, ModifierClaims.claimAt -->

A command whose default selector has several choices
(`SelectByFirstAccepting`) refuses a lone word no choice takes with the fix
its owner registered: an ordered leftover-word redirect beside the selector
(`RegisterLeftoverRedirect`, or `PluginCommandDeclaration.LeftoverRedirect`
for a plugin owner), each entry the `| limit` key the word is the value of,
the value kind that recognises it, looked up by name when the word is judged,
and the sentence the why adds. The first entry whose kind takes the word, and
whose key the line's operation set declares with a type that accepts it,
decides the fix (`show rib bgp member-a` gets `show rib bgp | limit peer
member-a`, `show rib bgp 65000` gets `show rib bgp | limit asn 65000`); an
entry naming no key stops the search and the fix shows the selector's forms
(`show rib bgp 256.` gets `show rib bgp | limit longest-match 192.0.2.1`). No
value kind's `Belongs` is read for this fix. On a command open to protocol
providers the redirects are read in one order:

| Line | Read, in order (the first that takes the word decides) | Fix |
|------|--------------------------------------------------------|-----|
| `<command> <word>`, no provider selected | the command's own redirect; then each provider's redirect, protocols sorted | `<command> \| limit <key> <value>`; one provider: `<command> <p> \| limit <key> <value>`; several: the why names each provider's line, protocols sorted, and the one fix is `show command help "<command>"` |
| `<command> <p> <word>`, the first word selected provider `<p>` | a view of the merged set (the command's own or `<p>`'s); the command's own selector choices, the protocol choice excepted; the command's own redirect; `<p>`'s redirect | `<command> <p> \| <view>`, else `<command> <p> \| limit <key> <value>`, else the selector's usage after `<command> <p>` |

A word typed after `<command> <p>` is a second word after the command, so it
is refused and never run, whatever it names: `show rib bgp received` is fixed
as `show rib bgp | received`. Its why gives the reason each of the command's
own selector choices refused the word, then the sentence of the redirect entry
that took it, as on a line that selected no provider: `show rib bgp fe80` is
told that an IPv6 start is written with at least one colon, and that the word
is read as a peer. A word one of the command's selector choices takes gets
the sentence the first redirect entry naming that choice's key states, the
command's own redirect read before the provider's: `show rib bgp 10.1.1.1`
is told that an address selects the longest prefix containing it with
`| limit longest-match`. A provider with no redirect, or whose redirect
takes the word with an entry naming no key, gives no candidate line.
<!-- source: internal/component/command/leftover_redirect.go -- readRedirect, writeRedirectFix, providerRedirects, providerWordRefusal -->
<!-- source: internal/component/command/tail_judgment.go -- writeChoiceFix -->
<!-- source: internal/component/bgp/plugin/register_rib_value_kinds.go -- checkMistypedIPForm -->

<!-- source: internal/component/command/local_data.go -- modelRouteOperations --> A route that holds no definitions of its own judges against the
model through `command.ValidateModelArgs`. The daemon builds those definitions
once at startup, with the modifier-group claims and the declared command paths
the tail judgment reads from the same command tree (`yang.BuildCommandMetadata`),
and seeds all three together (`yang.SeedCommandModel` in `NewServer`), so the
first plugin command is not held up while the model loads a second time; a
process that seeds nothing builds each of them from the model on its first use.
<!-- source: internal/component/config/yang/command_argdefs.go -- SeedCommandModel, commandArgDefs, commandModifierClaims, commandDeclared -->
<!-- source: internal/component/config/yang/command.go -- BuildCommandMetadata -->
<!-- source: internal/component/plugin/server/server.go -- NewServer -->

| Route | Where | Definitions |
|-------|-------|-------------|
| R1 daemon dispatcher | `Dispatcher.Dispatch` | the matched command's `ArgDefs`, inline selectors pre-matched |
| R2 in-process local data (`ze cli -c`) | `command.ServeLocal` | the model, by path |
| R3 the plain handler `RegisterLocalData` builds | the R6 routes that run it | the model, through `command.InvokeLocal` |
| R4 RPC wrapper | `Server.wrapHandler` | the model, the params' selector pre-matched, every flag refused by name first |
| R5 ensure-exists steps | `wrapWithEnsureChain` | the ancestor node's `ArgDefs`, the dispatcher's selectors pre-matched |
| R6 `ze <verb>` local handlers | `cmd/ze` dispatch (`invokeRootLocalHandler`, `dispatchHelp`), `cmdutil.invokeLocalHandler` | the model, through `command.InvokeLocal` |
| R7 offline fallback | `client.runOfflineFallback` | the model, through `command.ServeOfflineDataWithOptions` |
| R8 streaming (`monitor ...`) | `GetStreamingHandlerRendered`, over the line `Dispatcher.ReadStreamLine` read | the model, by the streaming prefix |
| R9 plugin process and forked subsystem | `Dispatcher.routeToProcess`, `Dispatcher.dispatchSubsystem` | the model, by the plugin's command, or by the deepest `ze:command` node the model declares below it (`modelJudgedArgs`), the dispatcher's selectors pre-matched |

The model is the one compiled into the daemon, so an external plugin's command
is judged only at a path that model declares. Every shipped plugin command that
declares an argument is also served by a builtin, which judges first (R1);
`test/ui/cli-argument-refused-plugin-route.ci` reaches R9 alone through a test
plugin serving `show config cat`, which no daemon builtin serves.

R9 judges the forwarded tokens with the selectors the context carries, so a
builtin proxy that puts the selector back into its tokens hands off a context
with none bound. The `clear bgp rib in` and `out` forwarders do this: the
bgp-rib plugin reads the selector first, then `family <name>` on `clear bgp
rib out`, and with the selector also pre-matched R9 would judge the
positional one as the family. The forwarder writes the family after its
keyword because the model declares that leaf keyword-only, and R9 refuses a
bare family as a word the command does not take.
<!-- source: internal/component/bgp/plugins/cmd/rib/rib.go -- boundValuesHandoff, ribClearArgs -->

R9 sends the plugin every result of its judgment, never the kept tokens
alone: a forwarded word the tail judgment turns into a pipe stage (a view
word, or the value of the plugin command's default selector) reaches the
plugin as that operation, first in its `pipe` list and ahead of the declared
list the caller hands on, since the word was written before any chain
(`modelJudgedArgs` answers both). A proxy forwarding `eth0` to `show interface
rate` therefore reaches the iface plugin as `| limit name eth0` with no
argument, rather than as a bare call that answers every interface.
<!-- source: internal/component/plugin/dispatch/command.go -- routeToProcessWithEvents, modelJudgedArgs -->

R4 judges the params' tokens through `command.ValidateModelArgs`, the tail
judgment included, then refuses a flag-shaped word by name before it reports
the argument verdict, as the dispatcher does (`firstFlagToken`,
`flagRefusal`), with the code `invalid-params`: the daemon reads no flag, and
the tail judgment keeps a line that holds a flag the command does not declare
as typed and leaves the flag to the route, so a word typed beside such a flag
(`show host all --bogus-flag`) never reaches the handler. Once the arguments
are judged, only the tokens the validator left positional are read for a
flag, because a keyword's value is data. The operations the judgment staged
(a view word, or the value of the command's default selector) are the call's
declared list: `wrapHandler` sets them as the context's
`PipeOperations()`, as `Dispatch` sets a line's, so a builtin that proxies
to a plugin forwards them rather than a call with no narrowing. No caller
dispatches through R4 today: `NewServer` registers each builtin's wire method
on the RPC dispatcher, and nothing reads a request into it.
<!-- source: internal/component/plugin/server/server.go -- wrapHandler, NewServer -->
<!-- source: internal/component/plugin/dispatch/command.go -- firstFlagToken, flagRefusal -->

R6 runs its handler through `command.InvokeLocal(path, handler, args)`, and R7
through `command.ServeOfflineDataWithOptions(line, format, options, unanswered)`.
Both judge the tokens with `ValidateModelArgs` and run the handler on the value it
returned; a process that registered no definition source refuses both. R7 first
reads the line through `command.CanonicalLine`, as the dispatcher does, and takes
both the tokens and the pipe plan from that one canonical line, so `show host cpu`
offline runs as `show host | cpu` with no positional token. A line the reader
refuses (a word the command's grammar does not take) is answered on R7, and on
`command.ServeLocal`, with the refusal the dispatcher answers for the same line,
written as every local refusal is: `error:` and the problem, why and fix on
stderr, exit 1, never a `pipe error:` answer, which marks a chain refused over
an answer the command gave. R7 also attaches the
pipe operations the command declares and hands the fallback why the daemon did
not answer ("Offline fallback" above).

Every handler type takes the `command.ValidatedArgs` itself: a daemon handler
(`pluginserver.Handler`, which is also the type of an ensure-exists step's
creation and rollback handlers), a streaming handler
(`pluginserver.StreamingHandler`), a data handler (`command.LocalDataHandler`),
a local handler (`command.LocalHandler`) and an offline fallback
(`command.OfflineDataHandler`). No route can
declare or invoke one with a token slice: R1 hands a daemon handler the value
`Dispatch` judged, R4 the value `wrapHandler` judged, R5 hands an ensure step
and its rollback the value judged against the ancestor's definitions, R8 hands
a streaming handler the value `GetStreamingHandlerRendered` answered, R2
hands a data handler the value it judged, R6 hands a local handler, and
through it the plain form of a data handler (R3), the value `InvokeLocal`
judged, R7 hands an offline fallback the value `ServeOfflineDataWithOptions` judged,
and the handler reads `Tokens()`, `Positional(leaf)` or `Value(leaf)`.
`Positional` answers only a leaf the lone spare token filled; `Value` also
answers a leaf typed after its own keyword (`peer name site-b`) or bound by the
token matcher, so a handler reading a leaf by name accepts both spellings the
grammar allows. `Value` answers a leaf of one of the command's `ze:modifier`
groups too, which the command's own definitions do not hold: the validator of
a route that knows the command's path binds the words a group claims to the
group's leaves (`command.ValidateCommandArgs` on the dispatcher's route,
`command.ValidateModelArgs` on the model routes, both through
`ModifierClaims.bindGroups`), so `show policy chain export` answers `direction`
`export` and `show policy test ... filter f1` answers `name` `f1`. A choice
word is bound in the model's spelling, whatever its case; a group's keyword
gives its leaves the words the tail judgment claims for them, a flag leaf its
keyword alone (`Flag`); the words stay in `Tokens` and `PositionalTokens` for
a handler that parses the group itself. A `repeat` group binds no value, since
each occurrence holds its own, and a leaf name two groups declare binds under
neither. A choice group, or a group not declared `repeat`, given a second time
is refused, because its YANG declares it given once and a handler would read
one of the two and drop the other: `show pki certificate fingerprint sha256
sha512` answers `... algorithm: "sha512" is given a second time`, with the line
without the second occurrence as its fix. `command.ValidateArgs`, which holds
no group, binds none.
<!-- source: internal/component/command/modifier_binding.go -- bindGroups, secondGroupFault -->
<!-- source: internal/component/command/argbind.go -- ValidateCommandArgs, ValidatedArgs.Value -->
<!-- source: internal/component/bgp/plugins/cmd/policy/handler.go -- handleShowPolicyChain -->

When a command path ends in a leaf's keyword, a value can repeat that word.
For example, `create container image reference reference` fetches the image
called `reference`. The binder checks the path even when it receives only
the words after the command. If those words start with a keyword-only pair
(`instance web` in `delete container volume name instance web data`), the
path matcher leaves the pair and the volume name for the binder to read
together. The volume can come first or last.
<!-- source: internal/component/command/invocation_match.go -- MatchInvocationPathFields -->
<!-- source: internal/component/command/argbind.go -- keywordIsValueAt, startsKeywordOnlyPair -->
<!-- test: internal/plugins/container/image_forward_test.go TestLeafCommandsReachTheStoreThroughTheForward, TestLeafCommandLinesPassTheForwardJudgment -->

A word spelled like one of the command's keywords is that keyword, with the
word after it as its value, except where it is typed in a value position, when
it is a spare word for the open leaf that accepts it: the keyword typed twice
in a row with a word after the second (`delete container volume name instance
instance web` is the volume `instance` of the container `web`, as the usage
`name <name> instance <instance>` derived from the node writes it), and the
keyword of a leaf already bound typed last (`... name instance web instance`,
the same volume).
Either reading would otherwise leave the line complete with two values
swapped. A flag's keyword is never a value, and a keyword typed twice with a
value after each stays the duplicate-keyword fault. `ValidateArgs` and the
tail judgment's keyword claims read the one predicate (`keywordIsValueAt`), so
they agree on which word is which leaf's value.
<!-- source: internal/component/command/argbind.go -- keywordIsValueAt, openLeafAccepts -->
<!-- source: internal/component/command/tail_judgment.go -- keywordClaims -->

A handler that
passes part of its tokens on (the `update` command hands the words after the
encoding to that encoding's parser) passes a token slice to a helper that is
not a handler type. A test that calls a handler directly builds its value with
`commandtest.Args`, which goes through `ValidateArgs` with no definitions, so
the tokens it is given come back unjudged. Product code calling it would be a
bypass, and the ruleguard rule `commandtestInTestsOnly` refuses a call to
`commandtest.Args` or `commandtest.Must` outside a `_test.go` file.
<!-- source: internal/component/plugin/dispatch/command.go -- Handler -->
<!-- source: internal/component/plugin/dispatch/ensure.go -- EnsureStep, WrapWithEnsureChain -->
<!-- source: internal/component/command/argbind.go -- ValidatedArgs, MissingArgumentError, ValidateArgs -->
<!-- source: internal/component/command/local_data.go -- ValidateModelArgs, RegisterArgDefSource, LocalDataHandler -->
<!-- source: internal/component/command/local.go -- LocalHandler, OfflineDataHandler, InvokeLocal, ServeOfflineDataWithOptions, LookupLocal, OfflineFallbackPath -->
<!-- source: internal/component/command/commandtest/commandtest.go -- Args -->
<!-- source: .golangci/ruleguard/modern.go -- commandtestInTestsOnly -->
<!-- source: internal/component/plugin/dispatch/command.go -- Dispatch, adoptablePositional, routeToProcess, dispatchSubsystem -->
<!-- source: internal/component/plugin/server/server.go -- wrapHandler -->
<!-- source: internal/component/plugin/dispatch/ensure.go -- WrapWithEnsureChain -->
<!-- source: internal/component/plugin/dispatch/handler.go -- StreamingHandler, GetStreamingHandlerRendered -->

A `type empty` leaf is a flag (`ArgFlag`): the keyword alone is the argument,
in any position, and no value follows it. `ValidateArgs` consumes it in
the keyword phase, and it is never an open definition, so a bare `force` never
fills a value leaf beside it (`request data backup path <abs> force` once
was refused as a bad number for `spare`).
Usage renders it `[force]`, the completer offers the keyword, and help and the
catalog name its kind `flag`.
<!-- source: internal/component/command/argvalidate.go -- ValidateArgString -->
<!-- source: internal/component/command/argbind.go -- ValidateArgs, unmatchedDefCount -->

A leaf that carries `ze:keyword-only` is given by its keyword and never by
position. Without it `ValidateArgs` offers every word no keyword introduced to
each leaf still waiting for a value, so a payload leaf could take a word typed
for something else: `update data key <key> <word>` wrote the word as the key's
content when it happened to be base64, and a command with a file leaf and an
optional `content` would judge the second file of `file a b` as the content.
The keyword phase binds and judges the leaf as it does any other. No later step
reads it: `positionalDef` skips it, the count of open definitions that decides
whether a spare word is blamed on a leaf leaves it out (`awaitsPositional`),
and the dispatcher's inline-selector guess never picks it
(`implicitSelectorDef`). The tail judgment (`judgeTail`) reads the same
predicate, so a keyword-only leaf is never an open positional leaf there: the
bare word reaches the default selector
(`leftoverWords`). A spare word beside it therefore goes where it went
before the leaf existed: to another open leaf, or to the handler. A mandatory
one left out is reported missing with its keyword form (`required argument
missing: content`, fix `content <content>`). Usage writes the keyword in front
of the value whether the leaf is mandatory (`update data key <key> content
<content>`) or not (`[content <content>]`), and the completer offers the
keyword and never a bare value. Declare it on a leaf the command itself
declares, whose name repeats no keyword of the command's path.
<!-- source: internal/component/command/argbind.go -- positionalDef, awaitsPositional -->
<!-- source: internal/component/command/usage.go -- appendLeafTokens -->
<!-- source: internal/component/plugin/dispatch/command.go -- implicitSelectorDef -->
<!-- source: internal/component/config/yang/command.go -- hasKeywordOnlyExtension -->

Command arguments, modifier groups and RPC fields from a YANG `uses` keep their place
among the surrounding declarations. This includes nested and imported
groupings. For example, `notify` keeps `code` and `subcode` ahead of `hex`
and the final `text` argument. An augment from another module adds its
arguments after the command's own arguments and its modifier groups before
the command's own groups, each in name order.
<!-- source: internal/component/config/yang/command.go -- extractArgDefs, declaredContainerOrder -->
<!-- source: internal/component/config/yang/rpc.go -- parameterLeaves, operationLeaves -->
<!-- source: internal/component/command/usage.go -- modifierChildren -->
<!-- test: internal/component/config/yang/command_test.go TestCommandOrderAcrossNestedUses -->

A string leaf that carries `ze:rest-of-line` takes every word left on the line,
joined by one space, and no word it takes is read as a keyword. Without it the
keyword phase reads every word that names a leaf as that leaf's keyword, so
`request peer <sel> notify 6 2 the code is wrong` was refused with `invalid
value "is"` against `code`. `ValidateArgs` places the leaf before the keyword
phase (`restStart`): it starts at its own keyword (`text the code is wrong`, the
form `command.WriteInvocation` writes for MCP and the web form), or at the
first word typed once every mandatory leaf is filled, and the phases see only
the tokens in front of it. A leaf that is `ze:keyword-only` too starts at its
keyword alone, so `request commit show <name>` keeps its name. `ValidatedArgs.Keyed` answers it, as it answers
every value typed after its keyword, and `ValidatedArgs.PositionalTokens`
answers the tokens no keyword consumed and the leaf did not take, in the order
typed, for a command whose leaves have a fixed order (`notify <code>
<subcode>`). At most one leaf of a command carries the extension, only a string
leaf, and it is declared last, because `WriteInvocation` writes arguments in
declaration order and every word after the leaf's keyword is the leaf's.
`ValidateArgs` refuses the other shapes with `ErrArgDef`.
<!-- source: internal/component/command/argbind.go -- ValidateArgs, restStart, ValidatedArgs.Keyed, ValidatedArgs.PositionalTokens -->

Every command whose handler takes free text, or a line in a grammar of its
own, declares that text as its rest-of-line leaf, because the dispatcher
refuses a word left past the declared grammar. Free text is prose an operator
types (the Shutdown Communication of `request peer <sel> teardown` and
`disable`, the `text` of `notify`); a line of its own is one no flat leaf list
states (the update of `send bgp <sel> update`, the line `system dispatch`
runs, the command name or partial line of `system command help` and
`complete`, `plugin command help` and `complete`, and `show command help` and
`complete`). Grep `ze:rest-of-line` for every declaring leaf. The handler reads
the leaf (`ValidatedArgs.Keyed`, or `Value` beside a leaf that may come bare),
never `Tokens()`, so the bare form and the keyword form `WriteInvocation`
writes give one value, and a word of the text that names a leaf stays text.
The help and complete handlers shared by `system command`, `plugin command`
and `show command` read the leaf too (`boundLeaf`: `Value`, else the
value the dispatcher pre-matched as a selector of the same name), `name` for
`system command help` and `plugin command help`, `path` for `show command
help`, `partial` for the completions, so an unquoted text of several words is
looked up whole and a line that bound no leaf is refused with its usage. The
input of the rpc each command points at (`ze:rpc`) names the same leaf, so
`ze-bgp-api:command-help` takes `path` as `show command help` does. Only
the argument completion of `system command complete args` reads `Tokens()`,
because its command and its completed words are separate words.
<!-- source: internal/component/plugin/server/system.go -- CommandHelpResponse, CommandCompleteResponse, boundLeaf -->
<!-- source: internal/component/bgp/yang/ze-bgp-api.yang -- rpc command-help, leaf path -->
<!-- source: internal/component/plugin/server/plugin_rpc.go -- handlePluginCommandHelp, handlePluginCommandComplete -->
A handler whose argument parses into structured words a flat leaf list can
state declares those leaves instead, never one rest-of-line leaf for them.
`request subscribe` and `request unsubscribe` declare the `subscription`
grouping ("Event Subscription Commands"), `request commit` its `action`,
`name`, `route` and `peer` leaves beside the `text` leaf that holds update text
("Named Commits (Batching)"), `show capture raw` its
`action`, `protocol` and `format` enumerations, and `set debug module` and
`delete debug module` their `module-name`, `level` and `flag` leaves beside
the `scope` modifier group. Each handler reads what the model bound:
`ValidatedArgs.Keyed` or `Value` for a declared leaf, and `PositionalTokens`
for the words no keyword took, which it places by the declared order or by the
enumeration that holds the word. A word none of them takes is refused naming
it, never dropped. The
leaf of `show command help` is `path`, not `name`: a display command carries
no `name` leaf (grammar rules R10 and P2), and a leaf named after a word of
its own path (`command`) is written bare after that word.
<!-- source: internal/component/plugin/server/subscribe.go -- ParseSubscription, subscriptionNamespace -->
<!-- source: internal/component/bgp/plugins/cmd/commit/commit.go -- handleCommit, commitCallOf -->
<!-- source: internal/plugins/diag/cmd/capture_raw.go -- captureRawLeaves -->
<!-- source: internal/plugins/debug/debug.go -- moduleArgsOf -->
<!-- source: internal/component/bgp/plugins/cmd/peer/peer.go -- handleTeardown -->
<!-- source: internal/component/bgp/plugins/cmd/peer/admin.go -- shutdownMessage, handlePeerDisable -->
<!-- source: internal/component/bgp/plugins/cmd/update/update_text.go -- handleUpdate -->
<!-- source: internal/plugins/meta/yang/ze-command-meta-cmd.yang -- show command help path, show command complete partial -->
<!-- source: internal/component/command/grammar/checker.go -- checkDisplaySelector -->
<!-- source: internal/component/plugin/server/system.go -- CommandHelpResponse, CommandCompleteResponse -->
<!-- source: internal/component/plugin/server/plugin_rpc.go -- handlePluginCommandHelp, handlePluginCommandComplete -->

A command carries more grammar than its ArgDefs hold. A modifier group states a
keyword and a value the HANDLER parses (and the validator binds to the group's
leaves for `Value`, above), so the dispatcher meets tokens that belong to no
definition of its own, and it MUST NOT read one of them as a bad value. `ValidateArgs` counts the tokens it could not place against the
definitions still open. As many tokens as open definitions, or fewer: each token
can be attributed to a definition, so the first one is refused by that
definition's own refusal (`show route lookup ip: "not-an-ip" is not in the
accepted format`). More tokens than open definitions: at least one token is a value for
nothing, so a missing mandatory argument is reported instead
(`show policy test update <hex> | limit peer test-peer` answers `required argument
missing: direction`, and not a complaint about the `update` keyword the handler
reads).

A `ze:modifier "one-of"` container declares no leaf of its own: it wraps sibling
modifier groups, and the operator types exactly one of them. The usage line
renders it as a required alternation, `(community <value>|rate-limit
<bytes-per-second>|discard)` on `send bgp <selector> flowspec`, so the obligation
reads from the line. The wrapper's name is never typed: the completer offers the
members' keywords and never the wrapper (`oneOfSuggestions`), and help lists the
members rather than the container. The handler still refuses a word the options
region does not claim (`announce flowspec ... discard rate-limit 500` answers
`unexpected token rate-limit`), because the grammar states the obligation and the
handler enforces it.
<!-- source: internal/component/command/usage.go -- ModifierOneOf, usageOneOfToken, writeOneOfMembers -->
<!-- source: internal/component/command/completer.go -- oneOfSuggestions -->
<!-- source: internal/component/bgp/plugins/cmd/announce/announce.go -- parseTrailingOpts, errTrailingOptUnclaimed -->

A leaf's own `ze:help` and `description` travel with the argument. `argDefFor`
(`config/yang/command.go`) reads the leaf's `type` and its `mandatory`
statement, then fills `ShortHelp` from `GetHelpExtension` over the leaf's
`ze:help` and `Description` from the entry's `Description`, the same two readers
every carrier uses. Neither text is derived from the other, and a leaf that
declares one leaves the other empty. A merged command node keeps the
definitions of the first module that declared them, the first-wins case of
`mergeHelpText`. Four readers print the pair: `ze help command '|' json` (`args`
entries carry `short-help` and `description`, each when declared), the site
command catalog and the wiki catalog (`args` entries carry the same two keys,
and their pages print the summary and the explanation beside each argument),
and the web admin command form (the summary beside each input, the
explanation under it).

`command.ArgDef` (`argdef.go`) has private fields, and only its per-kind
constructors build one. Each validates and returns an error rather than a
value:

| Constructor | Kind | Refuses |
|-------------|------|---------|
| `NewStringArg(name, lengths, patterns, opts)` | `ArgString` | an empty name, a nil pattern, length parts that descend, overlap or are not ascending |
| `NewUintArg(name, bits, ranges, opts)` | `ArgUint` | an empty name, a width outside {8, 16, 32, 64}, a range above the width, range parts that descend, overlap or are not ascending |
| `NewEnumArg(name, values, opts)` | `ArgEnum` | an empty name, no value, an empty value |
| `NewUnionArg(name, members, opts)` | `ArgUnion` | an empty name, a member no constructor built. Its enum values are its enum members' names, flattened in member order |
| `NewFlagArg(name, opts)` | `ArgFlag` | an empty name |

The part-order checks are RFC 7950 Sections 9.2.4 and 9.4.4: "If multiple
values or ranges are given, they all MUST be disjoint and MUST be in ascending
order." Every refusal wraps `command.ErrArgDef`. `ArgOptions` carries what
every kind shares: `Mandatory`, `ShortHelp` (the leaf's `ze:help` summary),
`Description` (its `description`), `Anchor` (an explicitly declared ancestor
path keyword), and `TypeName` (the source YANG type or typedef name, without
changing the constructor's validation kind). Without an explicit anchor, a
nonflag leaf whose own name occurs in the selected path follows that keyword
bare; every other leaf follows the command as a keyword argument. The
constructors copy their input slices. The accessors (`Name`, `Kind`,
`Mandatory`, `UintBits`, `ShortHelp`, `Description`, `Anchor`, `TypeName`)
return scalars, and `EnumValues`, `Ranges`,
`Lengths`, `Patterns` (the pattern source text) and `UnionDefs` return
iterators, so no reader can write into a validated definition.
`WithAnchor` returns an anchored copy. Tests outside the package build
definitions through `commandtest.Must`.

The zero value `ArgDef{}` still compiles, and it is not a definition:
`ValidateArgs` and `ValidateArgString` refuse it with an error wrapping
`ErrArgDef`, rather than reading it as an unrestricted string.
<!-- source: internal/component/command/argdef.go -- ArgDef, NewStringArg, NewUintArg, NewEnumArg, NewUnionArg, NewFlagArg, ErrArgDef -->
<!-- source: internal/component/command/argbind.go -- ValidateArgs -->


ArgDefs are extracted from YANG by `BuildCommandTree` (`config/yang/command.go`)
and stored on `command.Node.ArgDefs`. The dispatcher receives them via
`RegisterOptions.ArgDefs` populated by `PathToArgDefs`.

A `boolean` command leaf carries either `false` or `true`. The lowerer uses
the enum validator for those two lexical values while retaining the source
YANG type name in metadata. `empty` leaves use the presence-only flag
constructor. Supplied `false` remains an argument value through validation
and invocation writing.
<!-- source: internal/component/config/yang/command.go -- argDefFor, yangTypeToArgDef -->

`yangTypeToArgDef` builds every definition through these constructors and
assigns the internal `ArgKind`; raw argument strings never choose it. A
constructor refusal there is a BUG: goyang's type resolution sorts, coalesces
and bounds every range and length part before lowering reads it, and an
enumeration with no enum has no argument. `ValidateArgString` and `Constraint` treat an unknown internal kind
as a BUG, not successful validation or an unconstrained argument. Invalid
operator-supplied values still return their type's existing validation errors.
<!-- source: internal/component/config/yang/command.go -- yangTypeToArgDef -->
<!-- source: internal/component/command/argvalidate.go -- ValidateArgString, Constraint -->

A string argument carries every restriction its YANG type chain declares.
goyang resolves the typedef chain before `yangTypeToArgDef` reads it, so
the lengths are the most restricted `length` along the chain and the patterns
are every `pattern` of every type in it. `validateString` refuses a value whose
character count falls outside every length range (RFC 7950 Section 9.4.4
counts Unicode characters, not bytes), naming the bound (`"x" is outside the
accepted length (1 characters)`, why `<leaf> accepts 2..4 characters`, or
`1..8 | 16..32` for a disjoint length), and a value that fails any one pattern
(`is not in the accepted format`, why the format in words). A union member is judged by the same
definition, so its own length and patterns apply to it.

A pattern is translated by `compilePattern` (`config/yang/pattern.go`), the
same XSD translation the config validator uses, and anchored to the whole
value: `up|down` matches `up` and `down` only. The YANG compiler refuses a
pattern it cannot compile, wrapping `ErrUncompilablePattern`. It checks built-ins
during generation and external modules during admission. The error names the
module, the leaf, leaf-list, typedef or deviation the pattern restricts,
the source location, and the reason, which quotes the pattern.
<!-- source: internal/component/config/yang/command.go -- yangTypeToArgDef -->
<!-- source: internal/component/command/argvalidate.go -- validateString -->
<!-- source: internal/component/config/yang/compiler/loader.go -- checkPatterns, modulePatternErrors -->

A container that names an object declares the value the operator types after
its keyword, once, and every command under it takes that value:
`request peer <selector> pause`, `<selector> resume`, and `<selector> flush`
share one `selector` leaf on the `peer` container. `inheritArgDefs`
(`config/yang/command.go`) carries such a leaf down to each command after every
module is merged, anchored to the container's name (`WithAnchor`), and the renderer
places the value right after that keyword. The command under such a container
that acts on no single member of the set can state `ze:inherit "none"` (no in-tree
command currently uses it, since display commands such as `show bgp peer` carry no path
selector leaf). The dispatcher binds the bare token after the anchor
keyword to the leaf anchored there (`anchoredDef`, `plugin/server/command.go`),
and a surface that builds a command from a name-to-value map writes the value
at that same place through `command.WriteInvocation` (`arguments.go`), which
the web admin form, the MCP tool call and the engine under REST and gRPC share.
A leaf the command itself declares has no anchor, so its value follows the
command after its keyword: the selector of `clear bgp rib in` is written
`selector *`, and the dispatcher moves it to its place. `WriteInvocation` reads only a name, an
anchor and whether the argument is a flag (`command.InvocationArg`): the web
form projects the node's definitions with `command.InvocationArgs`, and the MCP
server builds the input from its lister, which carries no type. A positional token after the
command still goes to the definition whose type constrains it most
(`positionalDef`).

In-process hints (the environment variable keys, `EnvValueHints`) remain
`ValueHints` callbacks. An address family is not one of them: it is completed
only in the value position of a `| limit family` key, from the key's value
kind (`completePipeKeyValue`, `docs/architecture/cli/command-completion.md`),
and never as a positional word after the command. Caller-bound runtime argument queries use `ArgumentHints`, which
receives the completed values and current partial and returns candidates or an
error. Static hints (log levels, FD limit "max") are YANG-declared and served
through ArgDefs. Static candidates win duplicate live names for the first
argument; subsequent arguments use the argument-aware producer alone.
<!-- source: internal/component/command/node.go -- Node.ArgDefs, Node.ArgumentHints -->
<!-- source: internal/component/command/valuehints.go -- WireValueHints, EnvValueHints -->
<!-- source: internal/component/command/completer.go -- completePipeKeyValue -->
<!-- source: internal/component/command/arguments.go -- WriteInvocation -->
<!-- source: internal/component/config/yang/command.go -- extractArgDefs -->

### Plugin Command Completion

Every plugin command is the path of a `ze:command` node: Stage 1 refuses an
external plugin's command that is not (`refuseNodelessCommands`), and
`TestEveryPluginCommandIsItsNodePath` holds the compiled-in plugins to it. An
external plugin's modules are published before the daemon builds its command
trees. So every daemon command tree (SSH, the web terminal, the web admin
console) already holds each plugin command's node, whether or not its plugin
runs, and the registry adds no node to it.

Nor does the registry add help to them. The node is the one
declaration of a plugin command's summary (`ze:help`), its explanation
(`description`) and its hidden flag (`ze:hidden` on it or an ancestor), so the
tree alone answers all three. The registry reads the same node: `Register`
takes a command's two texts from the node of its path in the tree bound to
the registry (`FindNode`) and its hidden flag from `HiddenAtPath` over that
tree, and holds no text the plugin declared.
<!-- source: internal/component/plugin/dispatch/command_registry.go -- Register, RegisteredCommand -->

`command.OverlayCommandPaths` copies the node of each path it is given and
shares every other subtree with the base tree, which it never writes. It reads
each entry's path alone and fills no text: the copy carries the base node's
own texts. Its one caller is `WithArgCompletion`, which hangs one request's
argument producers on the copy. A path the tree does not hold adds nothing, so
a streaming-only command a one-shot surface removed (`WithoutCommandPaths`)
stays removed.
<!-- source: internal/component/command/node.go -- OverlayCommandPaths, CommandEntry -->
<!-- source: internal/component/plugin/dispatch/arg_completion.go -- WithArgCompletion -->

`command.MergeCommandPaths` is the grafting form, for a tree built from what
one process holds: the attached console's tree, built from the compiled RPC
list, lacks the nodes of an external plugin's modules, so it inserts the
missing path from the daemon's `system command list` rows, whose texts are the
ones the daemon read from the node. The merge is non-destructive: an existing
node keeps its `WireMethod` and its help, and the leaf it creates is marked as
a command even without a `WireMethod`, so its terminal arguments stay attached
to it.
<!-- source: internal/component/command/node.go -- MergeCommandPaths -->

- **SSH** keeps the YANG tree per session, less the streaming-only commands,
  and answers each completion or explanation from it
  (`pluginAwareCommandCompleter`). Its argument queries use the authenticated
  executor with the session's context and authorization generation.
- **Web** answers each `/cli/complete` request from the shared YANG tree the
  same way (`web_completer.go` `pluginAwareCommandCompleter`), with the
  argument producers on a request-owned copy. The shared tree stays immutable.

A plugin command is therefore offered while its plugin does not run (stopped,
failed, still starting, or not configured). Running it answers an operator
error that names the plugin and the fix, wrapping `ErrUnknownCommand`. For a
compiled-in plugin, the builtin under the node forwards to the plugin
(`ForwardToPlugin`), and `forwardRefusal` names the plugin that serves the
command (`registry.UniqueSelectableCommandProvider`): the fix is `ze request
plugin restart <endpoint>` when the configuration runs it under an endpoint,
and `set bus endpoint <plugin> internal <plugin>` when the process manager
confirms that no endpoint runs it. Without a process manager the daemon
cannot look up the endpoint, so the fix uses the implementation name in
`ze request plugin restart <plugin>`.

For an external plugin, a line no registered command reaches but that reaches a node
of the plugin's module answers the same refusal with the restart of that
plugin (`externalCommandRefusal`). A command no single compiled-in plugin
serves names `ze show system subsystem list`, which says which plugins run.
`ze show plugin list` does not: it lists the plugins compiled into the binary.

When ze knows that the configuration runs the plugin, the refusal wraps
`ErrConfiguredPluginNotRunning`, which itself wraps `ErrUnknownCommand`. A caller
that does less without the plugin reads it to tell a plugin that is down from a
daemon that runs no such plugin (`clear bgp rib out` warns on the first alone).
<!-- source: internal/component/plugin/dispatch/plugin_command_absence.go -- ErrConfiguredPluginNotRunning, forwardRefusal, externalCommandRefusal -->
<!-- test: internal/component/plugin/server/plugin_command_absence_test.go TestForwardToUnregisteredPluginNamesThePluginAndTheFix -->

#### A registered plugin command that gets no answer

A plugin can register a command and then not answer it. The route to the plugin
(`routeToProcessWithEvents`) answers each failure with an operator error that
names the command, the plugin and one fix:

| What happened | The caller gets | Fix |
|---------------|-----------------|-----|
| The plugin's process does not run | an error that wraps `ErrPluginProcessNotRunning` | `ze request plugin restart <endpoint>`, or `ze show system subsystem list` when the registration names no process |
| Ze holds no connection to the plugin | an error that wraps `ErrPluginConnectionClosed` | `ze request plugin restart <endpoint>` |
| The call failed before the answer opened: the connection ended, or the plugin's callback loop failed | an error answer | `ze request plugin restart <endpoint>` |
| The command's deadline passed or its caller left | an error answer | `ze show system subsystem list`: the plugin may still be running the command, so it is not restarted |
| The events queued for the plugin were not applied, so the command was not sent | an error that wraps the cause. A plugin that stopped or lost its connection meanwhile gets the row above that says so | `ze show errors` |
| The plugin registered the command and set no handler for commands (`rpc.CodeNoHandler`) | an error answer | the maintainer of the plugin: a restart changes nothing |
| The answer breaks the format every plugin answers in | an error answer, or an error when the break is in the answer's counts; the cause is raised as `doctor-plugin-answer-undelivered` | `ze show errors` |

```
the command "show bmp" was not run: plugin "bgp-bmp" serves it and is not running
only the running plugin answers a command it registered: plugin process not running
fix: ze request plugin restart bgp-bmp
```

The restart is a fix only for a plugin the configuration starts. A plugin session
that connected by itself (`HandleAdHocPluginSession`, named `cli-debug-<hex>`) is
not one, so `ze request plugin restart` refuses its name and `ze show system
subsystem list` does not list it. For such a session the fix in place of the
restart is to start its program again, and the fix in place of the list is
`ze cli -c "system command list verbose"` (`startedByConfiguration`,
`pluginRepair`).

A refusal the plugin's own handler returned is none of these. Its text is the
answer, byte for byte, whether the plugin runs in this process or is forked
(`pluginOwnRefusal`). A forked plugin's refusal arrives as an error line. In this
process the SDK marks the handler's error (`rpc.CommandHandlerError`), because a
handler whose own call into ze failed returns the same Go error a failed bridge
answers, and only the mark tells the two apart.

A handler that puts its own words over such an error keeps the error's fix and
prints no second one: the Adj-RIB-In views (`forwardToAdjRIBIn`), `clear bgp
rib out` when the reactor fails as well (`clearOutBothFailed`), `show system
ntp` (`ntpCommandReadRefusal`) and the purge of a peer's retained paths
(`retainedPurgeRefusal`).
<!-- source: internal/component/plugin/dispatch/plugin_command_failure.go -- stoppedPluginRefusal, closedConnectionRefusal, undrainedCommandRefusal, unansweredCommandResponse, pluginOwnRefusal, unreadableAnswerRefusal, startedByConfiguration, pluginRepair -->
<!-- source: pkg/plugin/rpc/command_handler_error.go -- CodeNoHandler, CommandHandlerError -->
<!-- source: pkg/plugin/sdk/sdk_callbacks.go -- executeCommandValue, errNoCommandHandler -->
<!-- source: internal/component/plugin/dispatch/command_answer.go -- documentPluginResponse -->
<!-- source: internal/component/bgp/plugins/cmd/rib/rib.go -- forwardToAdjRIBIn, clearOutBothFailed -->
<!-- source: internal/plugins/ntp/register.go -- ntpCommandReadRefusal -->
<!-- source: internal/component/bgp/reactor/source_policy_reload.go -- retainedPurgeRefusal -->
<!-- test: internal/component/plugin/dispatch/plugin_command_failure_test.go TestPluginCommandNotSentNamesTheFix, TestPluginOwnRefusalPassesThrough, TestPluginCallFailureNamesTheFix, TestPluginCommandFailureOfAnOwnSessionNamesNoRestart, TestPluginWithNoCommandHandlerNamesTheMaintainer, TestUndrainedPluginCommandNamesTheFix, TestUnreadablePluginAnswerNamesTheFix -->
<!-- test: pkg/plugin/sdk/command_handler_error_test.go TestBridgedCommandHandlerErrorIsMarked, TestCommandWithNoHandlerAnswersItsCode -->

#### A line no registered command takes

A line that matches no registered command, is no strict prefix of a visible
command (`IncompleteCommandError`) and reaches no external plugin's node is
refused last by `dispatchPlugin` with an operator error that wraps
`ErrUnknownCommand`, so every caller that branches on it keeps doing so and
the plugin-to-engine route keeps the code `command-not-available`:

```
unknown command "show nosuch thing"
no registered command takes these words: "show" takes no word "nosuch": unknown command
fix: show command help "show"
```

The problem echoes the words typed and the why names the nearest registered
prefix, the longest run of leading words that is a visible command or a
strict prefix of visible commands, and the first word nothing below it takes.
Both pass through `config.DisplayCommand`, so a mistyped secret is masked. The
prefix is read from the commands completion and help offer
(`discoveredCommands`, hidden ones left out), so no hidden command is named and
a command registered later is found with no edit. The fix is the help of that
prefix; when no leading word starts a command it is `show command catalog`. It
names no near-miss spelling, so it never respells a former spelling of a
command (the 2026-12-13 row of `## Design decisions`). `show command help`
(and `system command help`, one producer) answers such a prefix with the
visible commands below it under `commands`, so the fix answers when typed. A
plugin that matches the text across the process boundary (`bgp-rs`'s
soft-dependency check) still finds `unknown command` in the first line.
<!-- source: internal/component/plugin/dispatch/unknown_command.go -- unknownCommandRefusal, nearestCommandPrefix, visibleCommandNames -->
<!-- source: internal/component/plugin/server/system.go -- lookupCommandHelp, commandPrefixHelp -->
<!-- test: internal/component/plugin/server/plugin_command_absence_test.go TestUnknownCommandRefusalNamesTheNearestPrefixHelp, TestUnknownCommandRefusalMasksASecret, TestUnknownCommandRefusalNamesNoHiddenCommand -->

The `ze` binary's own refusal of a first word no verb or command of the
binary takes (`zeDispatch`) has the same three parts: `unknown command:
<word>`, why no verb or command is named that (with the nearest one
`suggest.Command` finds), and the fix `ze help`.
<!-- source: cmd/ze/ze_core_dispatch.go -- unknownRootWord -->

A plugin that sends the same command to the engine over its RPC connection
gets the same refusal, word for word, under the code `command-not-available`:
the route answers the operator error the handler returned as it stands, and a
bare `ErrUnknownCommand` with the refusal the CLI route gives the command
(`absentCommandRefusal`).
<!-- source: internal/component/plugin/dispatch/plugin_command_absence.go -- forwardRefusal, externalCommandRefusal, absentCommandRefusal -->
<!-- source: internal/component/plugin/server/server.go -- wrapHandler -->
<!-- source: internal/component/plugin/dispatch/command.go -- ForwardToPlugin, dispatchPlugin -->

SSH, web and the attached console share `command.ArgumentSuggestions`, the
query writer and decoder for `system command complete args`. The daemon checks
the target command's policy before reading runtime values. Plugin completion
inherits the caller's deadline and cancellation; denied, canceled and failed
queries remain failures rather than empty successful inventories.
- **Shell completion** (`ze completion words`) runs in a standalone CLI process
  with no daemon, so it stays YANG-only. The daemon's `system command complete`
  RPC matches the typed prefix against visible paths from `discoveredCommands`.
  A builtin proxy and its registered provider contribute one candidate with
  the builtin's summary and the live provider's instance name.
- **The attached console** of `ze start --cli` asks the daemon for
  `system command list` at attach time. It filters the compiled RPC list against
  that answer, then injects each non-hidden plugin command
  (`runtimeTreeFromDispatch`, `injectPluginCommands`). Both help texts
  travel on that answer, so the tree carries the summary and the explanation. A
  plugin a later reload adds is absent until the operator attaches again.

Hidden commands still dispatch when typed in full, save a protocol provider's
hidden command: an operator's line naming it is refused with the line that
selects the provider as the fix, and a plugin's own dispatch still reaches it
("Per-command declarations: what a command says about itself"). A YANG command tree carries
`ze:hidden true` on a command or ancestor through merged branches and copied
nodes, and the node is the only source of the flag: a plugin declaration
neither hides a command nor shows a hidden one. A grouping that is no command
of its own and every child of which is hidden, at any depth, leads only to
hidden commands, so it is no word an operator can type: help and Tab leave it
out as they leave out a hidden node (`Node.concealed`), and the dispatcher
refuses it as an unknown command, because the incomplete-command refusal lists
no hidden command, builtin or plugin. A protocol provider's grouping is that
case when the provider's hidden command (`show <protocol> rib`) is all it
holds: the grouping is refused as any unknown command and offered nowhere. The
rule reads the tree and the registrations, never a named path.
Hidden commands never appear in
completion, in help, in the MCP `tools/list` result, or in the API command list. <!-- doc-links: ignore (JSON-RPC method name, not a path) -->
`buildCommandMeta` is the one producer of the last two surfaces, and it skips
every hidden builtin or plugin command. Daemon command-list rows retain the
hidden flag so attached clients apply the same rule. The help catalog also
checks schema visibility before publishing builtin, local or plugin paths.

<!-- source: internal/component/plugin/dispatch/command_registry.go -- Complete, Hidden -->
<!-- source: internal/component/plugin/dispatch/provider_forward.go -- hiddenProviderRefusal -->
<!-- source: internal/component/config/yang/command.go -- BuildCommandTree, inheritCommandHidden -->
<!-- source: internal/component/command/help.go -- HiddenAtPath, HelpEntries, listedChildren, concealed -->
<!-- source: internal/component/plugin/dispatch/incomplete.go -- incompleteCommand -->
<!-- test: internal/component/command/concealed_test.go TestHelpLeavesOutAGroupingOfHiddenCommands, TestTabLeavesOutAGroupingOfHiddenCommands -->
<!-- test: internal/component/plugin/dispatch/incomplete_test.go TestDispatcherRefusesAPrefixOfHiddenBuiltinsAsUnknown -->
<!-- source: cmd/ze/hub/command_meta.go -- buildCommandMeta -->
<!-- source: internal/component/plugin/server/system.go -- commandRows -->
<!-- source: internal/plugins/help/help_command.go -- collectCommands, appendPluginCommands -->
<!-- source: internal/component/command/node.go -- MergeCommandPaths, CommandEntry -->
<!-- source: internal/component/cli/client/main.go -- newAttachedModel, BuildRuntimeTreeFromDispatch -->
<!-- source: cmd/ze/hub/web_completer.go -- pluginAwareCommandCompleter (SSH and web, the YANG tree alone) -->
<!-- source: cmd/ze/hub/main.go -- runYANGConfig -->
<!-- source: internal/component/plugin/server/startup.go -- signalStartupComplete, WaitForStartupComplete -->

### Quiesce Barrier (test synchronization)

`request quiesce` (`ze-plugin:system-quiesce`) waits for every registered
subsystem to drain its pending asynchronous work before replying. Tests use
this barrier in place of a fixed `time.sleep`. It is the general form of
`ze-bgp:peer-flush`: the control plane is already synchronous (a command reply
lands after its handler runs), but downstream effects (routes flushed to peer
sockets, and later FIB/tc/listeners) complete after the reply, so a test does
`send(change); request quiesce; assert on-wire` with no sleep.
<!-- source: internal/component/plugin/server/quiesce.go -- handleQuiesce -->

Subsystems register a `Quiescer` at runtime (they need a live reference such as
the reactor), and the handler discovers them through the registry, with no
per-subsystem switch. The BGP reactor auto-registers TWO quiescers when it
attaches to the server (`registerReactorQuiescer`): `bgp-forward-pool` (the
reactor's `FlushForwardPool`, draining post-establishment forwarded routes) and
`bgp-peer-sync` (`DrainPeerSync`, draining each peer's initial-sync opQueue,
which goes DIRECT to the session, and outstanding route decisions and writes
that can outlive the forward pool). Each drain is bounded by a per-subsystem
timeout, so a wedged subsystem yields an error naming it instead of hanging
the daemon.
<!-- source: internal/component/plugin/server/quiesce.go -- registerReactorQuiescer, quiesceAll -->
<!-- source: internal/component/bgp/reactor/peer_sync_owed.go -- syncOwed, routeDecisionOwed -->

The `plugin-event-delivery` quiescer joins prior event application and each
observer's declared deferred work. In the RIB this includes queued and in-flight
selected output and pending final source releases. In `bgp-rr` it includes the
output that it already handed to the engine, and no peer-up replay: a replay that it
owes again starts when its settlement ends, and the barrier does not wait for it. It
waits five seconds at most for validation changes that are queued for a client. A
stopped observer is skipped;
a live observer that cannot settle fails the barrier with its cause. Other
observers continue on their own completion paths.
<!-- source: internal/component/plugin/server/quiesce.go -- registerPluginEventQuiescer -->
<!-- source: internal/component/plugin/process/manager.go -- DrainEventDelivery -->
<!-- source: internal/component/bgp/plugins/rib/rib_event_settlement.go -- settleEvents -->
<!-- source: internal/component/bgp/plugins/rr/source_cleanup.go -- settleEvents -->

Invocation note: `request quiesce` and `request peer <sel> flush` are api-yang
RPCs reached through **dispatch-command**, not as direct wire methods. A plugin
calls `api.dispatch("request quiesce")` (the test SDK's `ze_api.quiesce()` and
`ze_api.wait_for_ack()` both do this); a raw `_call_engine("ze-plugin:system-quiesce")`
returns "unknown method" because `dispatchPluginRPC` routes only
`ze-plugin-engine:*` engine ops plus codec RPCs.

Extension point: Layer 2/3 subsystems (a kernel-FIB quiescer, a tc/qdisc
quiescer) register into the same registry and `request quiesce` drains them with
no change to the barrier. `wait_for_ack` is a thin, sleepless wrapper over
this barrier. The two BGP quiescers together cover the forward pool and the
per-peer initial-sync and route-decision drain. The wrapper therefore also
waits for cold recovery and a pending replacement flush.
<!-- source: internal/component/bgp/reactor/peer_sync_owed.go -- syncOwed, routeDecisionOwed -->

**What `bgp-peer-sync` waits for.** A peer is settled only when it owes none
of the following work:

- Routes queued before its session came up.
- Its initial sync and End-of-RIB.
- A peer-up replay that has not reported done.
- A policy change that still re-sends its routes.
- Forwarded items its worker has not written yet.
- The current session's owed route decisions or pending destination-table writes.
<!-- source: internal/component/bgp/reactor/peer_sync_owed.go -- syncOwed, routeDecisionOwed -->

The route-decision check waits for cold recovery even when no forward item is
queued. A local takeover can remove an owed record before it flushes its useful
replacement, so the pending write keeps the barrier closed too. The recovery
worker's stop alone does not settle a live session's owed key. A decision or
destination-table reset settles that key. A reset or rebound table contributes
no route-decision debt for the captured session. Queued forwards still have
their separate drain.
<!-- source: internal/component/bgp/reactor/peer_sync_owed.go -- routeDecisionOwed -->

While a route server's, reflector's or RIB's peer-up replay is passing, the peer
owes that replay and its End-of-RIB, which follows it. The answer names the replay
first, because the marker waits for it. The replay fence covers the replay: it is up
on an Established peer until every process that declared it (`FencesLiveForwards`:
bgp-rs, bgp-rr, bgp-rib) has sent `plugin session ready` for the session. The peer's forward
queue (its overflow and its worker channel) covers what the replay, a live
forward or a requested End-of-RIB enqueued: `bgp-forward-pool` runs beside
`bgp-peer-sync` and can settle before the replay has enqueued anything, so the
peer-level answer reads the same per-peer counts the forward rails read. A fence
owner that never reports keeps the peer pending until the fence falls, 150 seconds
after the last progress. A quiesce whose drain ends before that fails with an answer
that names the peer, what it owes, and the process a replay waits for:

```
quiesce failed for: bgp-peer-sync
a subsystem still had work pending when its drain ended, so stopping the daemon or reading the result now would miss that work: bgp-peer-sync: peer 192.0.2.1: a peer-up replay to it has not reported done (waiting for bgp-rs): context deadline exceeded
fix: ze request quiesce
```

After a start, Ze can hold the initial routes of every session until its neighbors
sent their End-of-RIB ([the startup convergence hold](https://github.com/ze-software/ze/blob/main/docs/architecture/behavior/peer-lifecycle.md#the-startup-convergence-hold)).
A quiesce fails during that hold too, because each held peer still owes its whole
initial update. The answer then says that Ze waits on purpose, and shows the command
that reports the hold, once for each network instance:

```
peer 192.0.2.1: its initial routes wait for the startup delay (ze show bgp update-delay shows it); peer 192.0.2.2: its initial routes wait for the startup delay
```

A peer of a named network instance is shown with its instance, as in `peer 192.0.2.1
of network instance blue`.
<!-- source: internal/component/bgp/reactor/peer_sync_owed.go -- peerSyncOwedError, peerSyncOwedStartupHold -->
<!-- source: internal/component/bgp/reactor/update_delay.go -- initialRoutesHeld -->
<!-- test: internal/component/bgp/reactor/replay_progress_test.go TestQuiesceNamesTheStartupDelay -->

The answer has one fix. When a subsystem refuses with an operator error of its
own, its problem and its reason stay in the answer, and its fix lines are left out.
<!-- test: internal/component/plugin/server/quiesce_test.go TestQuiesceAnswerHoldsOneFix -->

**What the barrier does NOT cover.** A peer with no session, and a peer whose
TCP connect has not completed, are both reported settled: neither has a
counterparty, and a peer nobody is listening for waits in that state for the life
of the process, so counting it would hang every quiesce behind it. A peer holding
a LIVE handshake (OpenSent or OpenConfirm) is waited on, because the socket is up
and the far end answered, so its whole initial routing update is owed. That arm
was absent until 2026-09-19, and until then a caller could quiesce, be told
"done", and shut the daemon down between the OPEN exchange and the End-of-RIB.

<!-- source: internal/component/plugin/server/quiesce.go -- Quiescer, QuiescerRegistry, quiesceAll, handleQuiesce, registerReactorQuiescer -->
<!-- source: internal/component/bgp/reactor/reactor_api.go -- DrainPeerSync, peersSynced; peer.go pendingSync, handshakeInFlight -->
<!-- source: internal/component/bgp/reactor/peer_sync_owed.go -- peerSyncOwed, syncOwed, routeDecisionOwed, replayFenceUnreported, peerSyncOwedError -->
<!-- source: internal/core/ipc/yang/ze-system-cmd.yang -- request/quiesce -> ze-plugin:system-quiesce -->

### Peer Selector Parsing

```go
type Selector struct {
    All       bool
    IP        netip.Addr
    Filters   map[string]string  // local-as, peer-as, local-ip, id, family
}

func ParseSelector(s string) (*Selector, error) {
    if s == "*" {
        return &Selector{All: true}, nil
    }
    if strings.HasPrefix(s, "[") {
        return parseFilteredSelector(s)
    }
    ip, err := netip.ParseAddr(s)
    return &Selector{IP: ip}, err
}
```

### Command Registry

```go
var Commands = []CommandInfo{
    {"daemon shutdown", false, nil},
    {"send bgp * update text", true, []string{"next", "origin", ...}},
    // ...
}
```
<!-- source: internal/component/plugin/dispatch/rpc_register.go -- registeredRPCs -->

### A command's two help texts

A command node carries two help texts, and each is declared by its own YANG
statement. An RPC, a plugin command and an offline local command each carry the
same pair, in the declaration form their own registration uses.

| Field | Declared by | Holds |
|-------|-------------|-------|
| `command.Node.ShortHelp` | the `ze:help` extension | the one-line SUMMARY |
| `command.Node.Description` | the `description` statement | the LONG explanation of that one command |

Neither is derived from the other, and no reader shortens either one to guess
at the other. The summary is authored short because it is a summary. No reader
cuts it: every surface prints the summary whole.

`mergeYANGEntry` (`internal/component/config/yang/command.go`) writes both, and
`mergeHelpText` decides each field on its own when several modules contribute
one command path. A collision leaves the first value in place and logs
`YANG command help text mismatch` naming the field that collided.

An empty `Description` is a command nobody has written an explanation for, and
the help page prints its summary alone. An empty `ShortHelp` is refused, and
the refusal names the node. A module compiled into ze is refused when ze is
built: `./le doc yang-contract help-shape` names each command node with no
summary (`ruleMissingSummary`). An external plugin is refused at Stage 1: the
`help-texts` entry of the Stage 1 table names the plugin, the module and the
path of each ze:command node its `-cmd` modules write with no `ze:help`, or a
blank one, and of each container on the way to one that no module compiled
into ze also declares, and it holds the node texts to the bounds of the Stage 1
texts (`refuseUnsummarizedCommandNodes`). `ze show plugin conformance run`
reports the same verdict in its `help-texts` row.
<!-- source: internal/component/plugin/stage1/stage1_help.go -- RefuseUnsummarizedCommandNodes -->
<!-- source: internal/component/config/yang/join_command.go -- CommandHelpNodes -->
<!-- source: internal/le/doc/yangcontract/helpshape.go -- ruleMissingSummary -->

An RPC carries the same two texts, in the same two YANG statements.
`ExtractRPCs` (`internal/component/config/yang/rpc.go`) writes them to
`RPCMeta.ShortHelp` and `RPCMeta.Description`, and each input, output and
notification leaf carries the same pair on `LeafMeta.ShortHelp` and
`LeafMeta.Description` (`extractEntryLeaves`). The hub copies the leaf pair to
`api.ParamMeta` and `mcp.ParamInfo`; `api.CommandSchema` and the MCP tool
`inputSchema` write the summary as the property's JSON Schema `title` and the
explanation as its `description`, each only when the leaf declares it; the
gRPC `ParamInfo` message carries `short_help` and `description`; and
`ze help ai '|' json` lists each rpc's `input` and `output` leaves and each
notification's `leaves` with both keys. `GetHelpExtension` is the ONE reader
of the extension for both carriers. A command container reaches it through
`Entry.Exts`, and an rpc through `gyang.RPC.Exts()`.
`./le doc yang-contract help-shape` holds the two corpora to one shape.

An RPC's pair reaches an agent through the machine-readable reference.
`SchemaRegistry.RegisterRPCs` copies both to `RegisteredRPC.ShortHelp` and
`RegisteredRPC.Description`. `aihelp.Build` then publishes them under `short-help`
and `description`, the two keys `ze help command '|' json` uses for a command.
`ze help ai '|' json` and the MCP `ze_reference` tool read that one projection.
Build sorts the RPCs and the notifications by wire method, so the reference is
the same bytes on every run rather than the schema registry's map order.
The `show schema methods` and `ze schema methods` tables print one line for each
RPC. Both read the summary alone, as every other one-line surface does.

A PLUGIN command carries the same two texts, in the same two statements: the
`ze:help` and `description` of its `ze:command` node, in the plugin's `-cmd`
module, as a compiled-in command declares them. The plugin's Stage 1 entry is
no source of either text. `CommandRegistry.Register` reads both from the node
of the command's path in the tree bound to the registry, and
`Complete`, `command help` and `system command list` answer them from there. No tree is filled from the registry: a daemon tree already holds
the node, and `MergeCommandPaths` grafts a missing node onto the `ze cli`
client's tree with the texts the daemon's rows carry, which are the node's.
The plugin server spells them `ShortHelp` and `Description` too, on
`Completion` and on the dispatcher's builtin `Command`. The bounds Stage 1
holds an external plugin's node texts to are in
`docs/architecture/api/process-protocol.md`.
<!-- source: internal/component/plugin/dispatch/command_registry.go -- Register, Complete -->
<!-- source: internal/component/command/node.go -- MergeCommandPaths -->
<!-- source: internal/component/plugin/stage1/stage1_help.go -- RefuseUnsummarizedCommandNodes -->

For builtins and plugin commands, `command help "<name>"` returns the
summary under `short-help` and the explanation under `description`.
The `usage` string replaces the `args` key. It gives the full invocation
line, including the command path and the arguments from the node.
<!-- source: internal/component/plugin/server/system.go -- BuildCommandHelp, lookupCommandHelp -->
<!-- source: internal/component/command/usage.go -- Usage, UsageLine -->

`system command list` carries both texts on every row too. The `short-help` key
holds the summary, and `description` holds the explanation. That answer is the only
place the ATTACHED console of `ze start --cli` reads either text from. An
explanation that does not travel here is one its `?` key cannot print.
`commandRows` fills the pair for a builtin and for a registered plugin command
alike. A command that declares no explanation yields a row with no `description`
key.

On the client, `applyCommandText` writes the pair onto the node the row names,
in ONE walk. `injectPluginCommands` carries the pair into a node the tree does
not yet hold.

An OFFLINE LOCAL command carries the same two texts in a `registry.Meta`,
declared beside its handler in Go rather than in a YANG module. `ShortHelp` is
the summary and `Description` is the explanation, and the same empty-is-unwritten
rule holds for both. `collectCommands` (`internal/plugins/help/help_command.go`) merges these
registrations into `ze help command '|' json` after the tree, and skips one whose
path the tree already holds, so the catalog publishes the node's texts for such
a path and the registration's for every other. `./le doc yang-contract help-shape` holds
this third corpus to the same seven rules, reading the registrations this binary
links from the registry and the four `cmd/ze` declares in `package main` from
its source, which is the only way to read a package Go forbids importing.

#### Which surface renders which field

Every surface that shows a command on ONE line reads the summary, and every one
of them prints it whole. Only a surface that shows ONE command reads the long
explanation: the help page in the terminal, and the two published detail
surfaces.

| Surface | Producer | Reads |
|---------|----------|-------|
| The per-command help page | `commandHelpPage`, rendered by `helpfmt.(*Page).WriteTo` | `ShortHelp` on the header line, then `Description` in the body block, then the child rows. A node states its own two texts whether or not it has children |
| A help page's child rows | `command.HelpEntries` | `ShortHelp` |
| A completion candidate | `command.TreeCompleter.matchChildren`, `choiceSuggestions` | `ShortHelp`, copied to the candidate's `Suggestion.Description` |
| The interactive completion pane | `internal/component/cli` `Model.renderDropdownBox` | nothing. A menu row is the command name alone, and a name wider than the box is clamped to the frame |
| The interactive message line | `internal/component/cli` `Model.warningText`, `Model.handleKeyMsg` (the `?` key), `Model.updateCompletions` | `ShortHelp`, whole, for the candidate the menu has selected |
| The interactive explanation box, which the `?` key opens | `internal/component/cli` `Model.renderExplanationBox`, answered by `command.TreeCompleter.Explain` | `Description`, whole. The attached console reads it from the `description` key of `system command list` |
| A shell-completion record | `internal/plugins/completion` `writeCompletionRecord` | `ShortHelp`, read from the candidate's `Suggestion.Description` |
| The `ze help command` table row | `printCommandTable` | `ShortHelp` |
| `ze help command --verbose` | `printCommandVerbose` | `ShortHelp`, then `Description` |
| `ze help command '\|' json` | `commandEntry` | `short-help`, and `description` |
| The web admin command form | `buildAdminFragmentData`, rendered by the `commandForm` template | `ShortHelp` as the lede, `Description` as the body |
| The web completion dropdown | `HandleCLICompleteWithCommandCompleter` | `ShortHelp`, in the JSON `description` key |
| An MCP tool's action enum | `buildToolDef` | `ShortHelp`, one line for each action |
| An MCP tool's own description | `buildToolDef`, `commandText` | `ShortHelp`, then a blank line, then `Description` |
| The OpenAPI command schema, the `POST /api/v1/execute` body that runs the command | `OpenAPISchema`, `commandRequestSchema` | `ShortHelp` as `title`, `Description` as `description` |
| The published wiki catalog | `clicatalog.Render` | `ShortHelp` in the summary table column, `Description` in the `###` detail block |
| The published CLI reference row | `internal/le/site` `writeCommandRow`, `commandMirrorDescription` | `ShortHelp` |
| The published per-command detail page | `internal/le/site` `equivalentZeCard`, `equivalentDetailMirror` | `ShortHelp` as the lede, `Description` as the Description body |
| The `llms.txt` command line | `internal/le/site` `writeLLMSCommands` | `ShortHelp`, whole and with no character budget |
| An offline local command in any of the rows above | `command.ListLocal`, merged by `collectCommands` and by `clicatalog.Collect` | `Meta.ShortHelp` and `Meta.Description`, in place of the node's two texts |

The machine surfaces carry the same pair. `commandMeta`
(`cmd/ze/hub/command_meta.go`) holds both halves for the API and MCP listers.
Both come from the command's node: a plugin command the dispatcher also lists
keeps the dispatcher's entry, which read the same node, and a command only a
plugin serves takes the two texts the registry read from its node. JSON Schema already names the two roles, so the
mapping is one to one: `title` is short and `description` is long. A command
that declares no explanation carries NO `description` key, never an empty one.

The shell-completion record is `name`, tab, `description`, newline. A summary
carrying a tab or a newline is FOLDED to single spaces there, never cut.
Folding answers the format's one-line constraint and loses no word.

NO surface cuts a summary. The TUI completion pane held the last cut in Ze, and
it went with the description column that sized it. A menu row is the command
name alone. The selected candidate's summary is on message line 2, whole
(`docs/architecture/cli/error-surface.md`).

<!-- source: internal/component/command/help.go -- HelpEntries, describeChildren -->
<!-- source: internal/component/plugin/stage1/schema.go -- RegisteredRPC, RegisterRPCs -->
<!-- source: internal/component/aihelp/aihelp.go -- RPC, Build -->
<!-- source: internal/core/helpfmt/helpfmt.go -- Page, (*Page).WriteTo -->
<!-- source: internal/plugins/help/help_command.go -- commandEntry, catalogAnswer, drawCatalog, printCommandTable, printCommandVerbose -->
<!-- source: internal/plugins/help/register.go -- render, renderTo -->
<!-- source: internal/component/command/registry/registry.go -- Meta -->
<!-- source: internal/component/command/local.go -- ListLocal -->
<!-- source: cmd/ze/command_help_page.go -- commandHelpPage -->
<!-- source: internal/plugins/completion/words.go -- writeCompletionRecord -->
<!-- source: internal/plugins/completion/script/script.go -- WriteRecord -->
<!-- source: internal/component/cli/model_render.go -- (Model).renderDropdownBox, (Model).warningText -->
<!-- source: internal/component/web/handler_admin.go -- buildAdminFragmentData, CommandFormData -->
<!-- source: internal/component/web/cli.go -- HandleCLICompleteWithCommandCompleter -->
<!-- source: internal/component/mcp/tools.go -- CommandInfo, buildToolDef, commandText -->
<!-- source: internal/component/api/schema.go -- OpenAPISchema, commandRequestSchema -->
<!-- source: cmd/ze/hub/command_meta.go -- commandMeta, buildCommandMeta -->

<!-- source: internal/component/config/yang/command.go -- mergeYANGEntry, mergeHelpText, GetHelpExtension, BuildCommandMetadata -->
<!-- source: internal/component/command/node.go -- Node, CommandEntry -->
<!-- source: internal/component/plugin/dispatch/command_registry.go -- RegisteredCommand -->
<!-- source: internal/plugins/meta/cmd/help.go -- commandHelp, commandHelpText -->

### Per-command declarations: what a command says about itself

Seven registries let a command say something about itself to the CLI. Each one is
keyed by command path. The first five resolve a command to the declaration
registered on the longest path that is a prefix of it: a child command picks up
a declaration on its parent unless the child registers one of its own or the
parent installs `RegisterChildBoundary`, and a command that must NOT inherit
registers an EMPTY declaration (absent and empty are different answers). The
sixth (`RegisterFailures`) and seventh (`RegisterExamples`) resolve by exact
normalized command path alone (`commandRegistry[T].get`). Operational failure
modes and canonical examples belong to one command and never inherit.

| Registry | Declares | Read by |
|----------|----------|---------|
| `RegisterShape` | whether the answer holds rows (`tab`, `map`) or one document (`doc`) | `validateDeclaredShape`, before the command runs, and `ze help command '\|' json` |
| `RegisterColumns` | the order the table and text renderers put this command's columns in | `tableStyle.orderKeys`, through the four `ProcessPipes*` wrappers, and the four catalog readers as `column-orders` |
| `RegisterAddressFields` | that a field of the answer holds an IP address | `validateDeclaredShape`, which admits `\| resolve` and `\| origin` only where a field is declared |
| `RegisterPipeFilters` | the pipe operations this command runs in its own handler. Each states `PipeFilter.Argument` (none, optional, text, count, fields, or path) and optional `PipeFilter.Keys` (`ArgText` on non-overrides, for `\| limit <key> <val>`). An operation of the command's own name that is a view replacing its answer states `PipeFilter.ReplacesAnswer`, refused on an override and on `limit`; the partition hands the command nothing of its own name after such a view. A generic name is an override for any data operator (`status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`, `sort`, `count`, `first`, `last`, `select`, `hide`, `fill`, `resolve`, `origin`). Formats, `transpose`, `vertical`, `wide`, `no-more`, `save`, and `log` cannot be overridden. Each override keeps the generic's argument kind (no `Keys`) and answer shape: an integer `count` object for `count`, one JSON object for `status`/`summary` (`overrideDocument`), any JSON value for `get`/`depth`/`recursive` (`overrideStructured`), at most N rows for `first`/`last`, and rows for the rest. On a monitor, each event is checked instead ("The stream route partitions in one lookup"). | `partitionPipeChain` validates declared arguments (keyed arity, key membership, value length) and saves `renderDepth` and `answerReplaced` before it strips overrides. It hands declared operations to the handler in `ValidatedArgs.PipeOperations` (read with `PipeDepth`, `PipeGetPaths`, `HasPipeOperation`, `PipeKeyValues`). The line reader (`CanonicalLine`) runs a declared word typed alone after the command as its view and refuses one typed inside a longer line, and judges a `\| limit` value by its key's kind (`PipeFilter.KeyKinds`), a missing or empty value the partition refused included (`valueless`), so a typed key's kind words that refusal: `\| limit <key>` typed with no value is refused as `missing <noun> in \| limit <key>`, its why what the kind takes and its fix the whole line with the key followed by the kind's example (`show metrics \| limit name name1`), and an untyped key's why says what it takes and its fix is the command's help (`judgeMissingKeyValue`). `CheckOverrideAnswer`, `StreamLine.Run`, and the completer also read this registry. |
| `RegisterAliases` | a name an operator types in the operator slot, standing for a chain (see "Pipe aliases" below) | `lookupAlias` |
| `RegisterFailures` | optional operational failure modes (`message`, optional `why`, `fix` without a leading `fix: ` prefix), matched by exact normalized command path with no prefix inheritance | `FailuresForCommand` (for daemon `show command help`, `system command help`, and `plugin command help` as `failures`) and `DeclaredForCommand` (for `ze <verb> ... --help`, `ze help command '\|' json` and `--verbose`, `./le cli list`, `./le cli catalog`, and `./le site`) |
| `RegisterExamples` | optional canonical example invocations (`command` without a leading `ze ` prefix, starting with the owning command path, and single-line `summary`), matched by exact normalized command path with no prefix inheritance | `ExamplesForCommand` (for daemon `show command help`, `system command help`, and `plugin command help` as `examples`) and `DeclaredForCommand` / `ReadDeclarations().AllExamples()` (for `ze <verb> ... --help`, `ze help command '\|' json` and `--verbose`, `./le cli catalog`, `./le site`, and `./le cli dispatch check`) |

Five more registries hold what the dispatcher reads to judge the words typed
after a command, each by exact path, never inherited:

| Registry | Declares | Read by |
|----------|----------|---------|
| `RegisterDefaultSelector` | what one word after the command stands for: `SelectByKey(<key>)`, the value of one of its `\| limit` keys, `SelectByFirstAccepting(<choices>...)`, the value of the first of two or more keys whose kind (the choice's own kind, else the key's) accepts the word, a word no choice accepts refused, or `SelectFirst()`, the count of `\| first <n>`. A second, different selector for one command panics | `DefaultSelectorForCommand` |
| `RegisterValueKind` | a value kind: its check (accepted with a canonical value, unknown, malformed, and with a refusal the reason its producer gave, or none: a number past its range, a prefix whose host bits are set and the network that holds it, an end anchor out of place; a reason for a malformed value never holds the value as typed), noun, plural, example, form sentence, optional enumeration, and an optional `Belongs` that names, for a refused value, another key of the same operation the value is a value of (a direction typed as a monitor's `\| limit event`), or no key and a sentence that explains the refusal better than the kind's own why (`both` typed as a monitor's `\| limit event`), and an optional `Nearest` that names, for a value of the kind's form the check does not hold, the accepted value the operator most likely meant (the address-family kind answers `ipv6/unicast` for `ipv6` and `ipv6-unicast`, from the family registry, never a list of short forms). `PipeFilter.KeyKinds` (and a plugin's `key-values`) names a key's kind. This package registers `name`, `unsigned-id`, `ip-address`, `ip-address-no-zone`, `prefix-or-address` and `boolean`; every other kind is registered by its owner | `JudgeKeyValue` for `\| <op> <key> <value>`, and the default selector's word (`KindRefusal.Why`, which the leftover-word refusal reads). A refusal reads `unknown <noun> <value>` or `invalid <noun> in \| <op> <key>` (the second for an empty value too, which leaves nothing to echo), its why the reason the check gave when it gave one (`show rib bgp \| limit exact 10.0.0.1/8` is told its host bits are set and that 10.0.0.0/8 holds it), else the sorted enumeration (`KindWhy`) or the form sentence (a kind that declares both gives the form sentence for a malformed value and the enumeration for an unknown one, so `monitor event \| limit event "update, !keepalive"` is told the form an event selection takes), its fix the command, the pipe typed before, the key and a value the kind accepts: the one `Nearest` names for an unknown value, when the check accepts it and the protocol provider the line selects answers it (`refusedValueFix`), so `show rib ospf \| limit family ipv6` stays refused and is fixed as `show rib ospf \| limit family ipv6/unicast`; else the example (`KindExample`), as for a malformed value, which is never echoed, so no fix is derived from it. When `Belongs` names a key the operation declares and that key's kind accepts the value, the why is the sentence `Belongs` gives and the fix types the value for that key (`monitor event \| limit event sent` is fixed as `monitor event \| limit direction sent`). When `Belongs` names no key and gives a sentence, the why is that sentence and the fix is the command and the pipe typed before alone (`monitor bgp \| limit event both` is told that a stream with no `\| limit direction` already carries both directions, and fixed as `monitor bgp`). A key naming a kind no package registered refuses its value, naming the kind; a key naming no kind is not judged until every owner types its keys |
| `RegisterLeftoverRedirect` | a command's ordered leftover-word redirect, beside its default selector: `RedirectEntry` values, each the `\| limit` key a word left over after the command is the value of (or none, for a mistyped form of the selector's own choices), the value kind that recognises the word (or none, the key's own type), and the sentence the refusal's why gives. `ValidateLeftoverRedirect` judges its shape on its own (each entry a key or a kind, keys and kinds lowercase tokens, no key named twice), for a compiled-in owner (a BUG panic) and a plugin owner alike; a plugin owner declares it in `PluginCommandDeclaration.LeftoverRedirect`, recorded under its name by `RegisterPluginCommandDeclarations` and withdrawn by `UnregisterPluginCommandDeclarations`. Whether each key is one of the command's `\| limit` keys and each kind is registered is judged by the registry walk (`TestProtocolProvidersWellFormed`) | `LeftoverRedirectForCommand` |
| `RegisterProviderCommand`, `RegisterProtocolProvider` | the first opens a command to protocol providers, from its owner's `init()`; the second registers one protocol's provider on such a command, keyed by `(command, protocol)`: its hidden command, the `\| limit` keys (each with its value kind) and views it adds, the address families it answers, and its leftover-word redirect. The provider's keys and views are never written into the command's own operation set. `ValidateProtocolProvider` judges a declaration on its own (paths named, a protocol of 1 to 64 bytes as a lowercase token, keys, kinds and views a command may declare, nothing named twice, the redirect's shape); the registry then refuses a second provider of one `(command, protocol)` (the first keeps it), and a protocol or view named like a child command or a view of the command, a view shadowing a pipe alias, a key the command's own `\| limit` declares, each as an operator error, a BUG panic in-tree. `RegisterPluginProtocolProviders` is the plugin-owner entry: it also refuses a command not open to providers, records nothing of a refused batch, and `UnregisterPluginProtocolProviders` withdraws the owner's providers. A child command recorded after a provider and named like its protocol or a view is refused by the view-named-like-a-child check. What `init()` order hides from a compiled-in registration (a command not open, a clash with what registers later), a protocol `redistevents` does not name, a hidden command that is no recorded command path, an unregistered kind, a redirect key neither the command nor the provider declares, and a supported family the kind of the command's `\| limit family` key refuses are judged by the registry walk (`TestProtocolProvidersWellFormed`) | `ProtocolProviderFor`, `ProtocolProviders`, `IsProviderCommand`, `ProviderCommands` |
| `RegisterProviderAnswerFinisher` | the finisher of a command its owner opened to providers, registered by that owner from `init()` after `RegisterProviderCommand`: it completes each provider's answer with what the command's envelope derives from the rows, as `show rib`'s does its counters. `FinishDocument` completes an answer built whole, `FinishRows` a streamed one, whose rows it reads as they pass and never holds, and either leaves alone an answer that is not the command's envelope. The dispatcher applies it to every provider's answer, on the engine-side and on the plugin route, before any caller or pipe operation reads it, and states nothing for a walk that did not run to its end. A path not open to providers and a second finisher of one command are BUG panics | `ProviderAnswerFinisherFor` |
| `RegisterInstanceCommand` | that the command answers in a network instance ("A line for one network instance"). A builtin, a stream or an interactive command calls it from `init()`; a plugin sends `commands[].instance`, which Ze withdraws with its other declarations when the plugin stops. A command below a declared one does not inherit it | `AnswersInInstance` |

A plugin declares the first through `commands[].default-selector` (one
key or `first`) or `commands[].default-selector-choices` (the choices form,
which `declaredSelector` turns into `SelectByFirstAccepting`), the kinds of its keys through
`pipes[].key-values` (`process-protocol.md`, "Default Selector Declaration"),
and the third through `commands[].leftover-redirect`, which
`RedirectEntriesFromDecls` turns into one `RedirectEntry` for each declared
entry, in the order declared; a command that declares none converts to no
redirect, and none is recorded for it. An external plugin declares a protocol
provider through the Stage 1 `protocol-providers` member, which the server
converts into a `ProtocolProvider` and registers under the plugin's name with
`RegisterPluginProtocolProviders` (`process-protocol.md`, "Protocol Provider
Declaration (Stage 1)").
<!-- source: internal/component/command/command_scope.go -- declaredSelector, SelectByFirstAccepting, RedirectEntriesFromDecls, PluginCommandDeclarationsFromDecls -->
<!-- source: internal/component/command/instance_line.go -- RegisterInstanceCommand, AnswersInInstance -->
<!-- source: internal/component/plugin/stage1/stage1_providers.go -- ProtocolProviderFromDecl, RegisterPluginProtocolProviders -->
<!-- source: pkg/plugin/rpc/types.go -- CommandDecl.DefaultSelectorChoices -->

The flags typed after a command are declared in the one flag registry, the
same one offline completion reads (`plugin-modes.md`, "Offline flag
completion"): `registry.RegisterCommandFlags(path, []FlagSpec)`, by the exact
path the operator types after `ze` and never inherited by a child. Each
`FlagSpec` names the flag, its help line and its `ValueHint`, and
`FlagSpec.TakesValue` (every hint but `FlagValueNone`) is the one answer to
whether the flag takes the word after it. A compiled-in owner declares them
from `init()`; Stage 1 carries no field for them. The tail judgment
(`tailArguments`) reads it through `registry.CommandFlag` and pairs only a
value-taking flag with the word after it, and `RefuseUndeclaredFlags` names a
flag the path does not declare, with the path's help as the fix. A rendering
flag exists on no command (`ai/rules/cli.md`), and no flag is recognised by
name to be answered with a pipe in its place. Every local route asks it of
the words typed after the command before it judges them or runs a handler
(`judgeLocalArgs` for the `ze <verb>` routes, `ServeLocalWithOptions`,
`ServeOfflineDataWithOptions`), so a flag no handler reads is named rather
than dropped in silence and no handler refuses one itself. The daemon refuses every
flag itself (`flagRefusal`), on the dispatcher and on the RPC wrapper route
R4 alike. Two kinds of word are not judged: a help request
(`--help`, `-h`, `helpFlags`), which reaches the handler's help page, and the
words a `ze:rest-of-line` leaf of the path takes, placed as the binder places
them (`restOfLineAt`), which are that leaf's text. On a path that declares
flags the leaf is placed among the words that are no flag, because its
handler reads its flags ahead of its text, so `ze bgp decode --json <hex>`
still refuses `--json` by name; on a path that declares none, every word from
the leaf's first one on is text (`show command help path --x`). Two
roots that parse their own flag set ask it themselves for a flag that set
does not hold: the `ze interface` root (`refuseUndefinedFlag`) and
`ze bgp decode` (`cmdDecode`). `help command` declares `--verbose` and `-v`, and `request support archive`
its collection flags (`--module`, `--exclude`, `--since`, `--reason`,
`--output`, `--sensitive`, `--list-modules`). A local route that renders
through a typed chain keeps the exit code its own drawing gave: `ze doctor
'|' json` exits 1 on a box that is not ready, as `ze doctor` does. One
outcome overrides that code: when the answer cannot be written to stdout,
because the pipe is closed or the disk under `> file` is full, the command
writes `error: command output could not be completed: <cause>` on stderr and
exits 1. This holds on the `ze <verb>` route with or without a typed chain,
and on the local route of `ze cli -c`, whose daemon route also exits 1 when
its output cannot be completed. A broken pipe on descriptor 1 itself ends the process
with SIGPIPE before that exit is reached, because the one-shot CLI leaves Go's
default signal handling in place.
<!-- source: internal/component/command/local_data.go -- WriteAnswer, reportAnswerWriteFailure, printChainAnswer, RenderLocalAnswer -->
<!-- source: internal/component/cli/client/main.go -- emitLocalResult, runOne -->

A tool reached under both spellings declares its flags under both paths,
because the registry matches the exact path and a `show` spelling is a path
of its own: `bgp decode` and `show bgp decode`, `bgp encode` and `show bgp
encode` (the message and family flags), `yang tree`, `yang completion` and
`yang doc` with their `show yang` spellings, `config fmt` and `show config
fmt`, `config graph` and `show config graph`. `show config dump` declares
`--strip-private` alone, and `update serve` declares `--listen` and
`--archive`. A command whose behaviour moved to a declared view declares no
flag for it: `show version` declares none, its build details are the
`| extensive` view on both routes, and every local route refuses a flag
typed after it with the command's help as the fix.
<!-- source: internal/component/doctor/answer.go -- readDoctorRequest, exitNotReady -->
<!-- source: internal/component/bgp/cli/register.go -- decodeFlags, encodeFlags -->
<!-- source: internal/component/config/yang/cli/register_flags.go -- init -->
<!-- source: internal/component/config/cli/register_inspection_flags.go -- init -->
<!-- source: internal/plugins/update-cmd/cmd/register.go -- init -->
<!-- source: internal/component/cmd/show/version.go -- registerShowVersion, showVersionLocal -->
<!-- source: internal/plugins/skills/register.go -- init -->
<!-- source: internal/component/command/local.go -- judgeLocalArgs, ServeOfflineDataWithOptions -->
<!-- source: internal/component/command/local_data.go -- ServeLocalWithOptions -->
<!-- source: internal/component/iface/cli/main.go -- refuseUndefinedFlag -->
<!-- source: internal/component/bgp/cli/decode_answer.go -- cmdDecode -->
<!-- source: internal/plugins/help/register.go -- flagsHelpCommand -->
<!-- source: internal/plugins/support/register.go -- init -->
<!-- source: internal/component/command/command_scope.go -- RegisterDefaultSelector, DefaultSelectorForCommand -->
<!-- source: internal/component/command/leftover_redirect.go -- RedirectEntry, RegisterLeftoverRedirect, LeftoverRedirectForCommand, ValidateLeftoverRedirect -->
<!-- source: internal/component/command/protocol_provider.go -- ProtocolProvider, RegisterProviderCommand, RegisterProtocolProvider, RegisterPluginProtocolProviders, UnregisterPluginProtocolProviders, ValidateProtocolProvider, ProtocolProviderFor, ProtocolProviders -->
<!-- source: internal/component/command/provider_finisher.go -- ProviderAnswerFinisher, RegisterProviderAnswerFinisher, ProviderAnswerFinisherFor -->
<!-- source: internal/component/plugin/dispatch/provider_finish.go -- finishProviderAnswer -->
<!-- source: internal/component/command/value_kind.go -- ValueCheck, RegisterValueKind, LookupValueKind, JudgeKeyValue, lineOperations.refusedValueFix, nearestAccepted, KindExample, KindWhy, KindRefusal -->
<!-- source: internal/component/command/registry/flags.go -- FlagSpec, FlagSpec.TakesValue, RegisterCommandFlags, CommandFlag -->
<!-- source: internal/component/command/invocation_flags.go -- declaredFlag, RefuseUndeclaredFlags, helpFlags, firstUndeclaredFlag, restOfLineAt -->
<!-- source: internal/component/command/tail_judgment.go -- tailArguments -->
<!-- source: internal/component/command/value_kind_generic.go -- checkName, checkUnsignedID, checkIPAddress, checkIPAddressNoZone, checkPrefixOrAddress, checkBoolean -->

A line of a command open to providers reads one operation set: the command's
own, merged with the keys (and their kinds) and the views of the provider the
line selects, by `| limit protocol <p>` typed or by the one word the default
selector rewrites to it (`show rib bgp`). The partition, the `| limit` value
judgment, the refusal of an operation typed as an argument, Tab and `show
command help` all read that one answer, so none of them reads the command's
set by its path where a provider can apply; a command no owner opened reads
its own set exactly as before. So `show rib bgp best status`, whose `status`
is a view of the `bgp` provider and not of `show rib`, is refused as a pipe
operation typed as an argument and fixed as `show rib bgp | best | status`.
That refusal names the provider's line as the owner of the operation, never
the command alone, whose own set may not hold it (`best is a pipe operation
of show rib bgp, not an argument`), and its why says only that the line's
operations are typed after a pipe: one word typed after `show rib bgp` is a
second word after the command, refused and never run as a view, so the why
of the same refusal on a line that selects no provider, that one word alone
runs as its view, is not given (`providerOperationRefusal`).
Every fix of a refused `| limit` value on such a line types the provider's
line, `show rib <p>` where the default selector takes the protocol's name,
whichever spelling selected it (`lineOperations.fixLineHead`): `show rib bgp |
limit exact 10.0.0.1/8`, read as `show rib | limit protocol bgp | limit exact
10.0.0.1/8`, is fixed as `show rib bgp | limit exact 192.0.2.0/24`. On a line that
selects no provider, or another one, a key or view only some provider declares
is refused naming its owner: with one owner the fix is the operator's line with
that protocol selected (`show rib | limit peer edge1` -> `show rib bgp | limit
peer edge1`); with several, the why names each owner's line, protocols sorted,
and the one fix is `show command help "<command>"`. A line naming two protocols,
one of which a provider answers for, is refused the same way, since one
provider answers a line. A provider that declares supported families narrows
`| limit family` to them: a family the key's own kind accepts but the provider
does not answer is refused, and Tab offers only the supported families. The
partition names the selected provider and its hidden command
(`DispatchLine.Provider`) for the dispatcher to forward to, and that hidden
command's declarations (shape, column orders, table cells,
address fields) render, bind and admit the line's answer, never the command's
(`pipePartition.renderCommand`). Help lists, after
the command's own operations, each provider's `| limit` keys and views under
its protocol (`PipeOperationEntry.Protocol`, source `provider`).
<!-- source: internal/component/command/provider_merge.go -- operationsForProtocol, readLineOperations, lineProtocols, typedProtocol, twoProtocolsRefusal, lineOperations.ownerRefusal, lineOperations.familyRefusal, lineOperations.fixLineHead, providerOperationEntries -->
<!-- source: internal/component/command/tail_judgment.go -- providerOperationWordRefusal, providerOperationRefusal, operationTypedAt -->

The daemon dispatcher forwards such a line after it has authorized the line as
read, on the builtin route and on the plugin-command route alike, and the
command's own handler does not run. The provider's hidden command is resolved
as a typed line resolves a command: an engine-side RPC handler first
(`Dispatcher.Lookup`), called with its arguments validated against its own
leaves, then a plugin command, reached through `ForwardToPluginWithPipe` in
process or forked; a name neither holds answers `forwardRefusal`'s operator
error. Either receives the line's declared operations in typed order, less the
`| limit protocol <p>` stage that selected it, on its context and in its
validated arguments, so `show rib bgp | limit family ipv4/unicast | received`
reaches the `bgp` provider with `| limit family ipv4/unicast | received`. The
forwarding never calls `Dispatch`: the line is not read, authorized or
provider-selected a second time, so a profile is judged on the canonical line
(`show rib | limit protocol <p> ...`) alone, and the hidden command's path
needs no entry of its own. An operator who types a provider's hidden command
is refused after authorization and before any handler runs, with the line
that selects the provider as the fix (`show rib | limit protocol <p>`); a
plugin's own dispatch of it, whose sender names a process, still reaches it.
<!-- source: internal/component/plugin/dispatch/provider_forward.go -- forwardToProvider, withoutProviderSelection, hiddenProviderRefusal, providerOfHiddenCommand -->
<!-- source: internal/component/plugin/dispatch/command.go -- dispatchLine -->

One implementation resolves all five prefix-inheriting registries:
`commandRegistry[T]` in `column_order.go`. The sixth (`failureRegistry`, on
`declarationRegistry[[]CommandFailure]`) and seventh (`exampleRegistry`, on
`declarationRegistry[[]CommandExample]`) call exact-path `get` on that
implementation. A child command never inherits its parent's failures or
examples. Runtime lookup reads the shared execution
grammar and matches each registered path segment to one decoded word. Quoting
one keyword preserves its identity; one quoted value containing spaces cannot
stand for several path keywords.

<!-- source: internal/component/command/failure.go -- CommandFailure, failureRegistry, RegisterFailures, FailuresForCommand, ValidateCommandFailures, PluginFailuresFromDecls, RegisterPluginFailures, UnregisterPluginFailures -->
<!-- source: internal/component/command/example.go -- CommandExample, exampleRegistry, RegisterExamples, ExamplesForCommand, ValidateCommandExamples, PluginExamplesFromDecls, RegisterPluginExamples, UnregisterPluginExamples -->
<!-- source: internal/component/command/declared.go -- Declared, DeclaredForCommand, Declarations.AllExamples, failuresIncludingPlugins, examplesIncludingPlugins -->
<!-- source: internal/component/plugin/server/system.go -- BuildCommandHelp -->

A command whose model declares a value inside its path is typed with that
value between two keywords: the peer selector of `request peer edge1 flush` or
`send bgp edge1 raw hex FF`. The positional match would never reach `request peer flush`,
so for a path the model gives definitions to, lookup matches the typed words the way the
dispatcher matches the command (`MatchInvocationPath`, over the definitions
the YANG package registers with `RegisterArgDefSource`). The selector is
skipped exactly where dispatch binds it, so a command-declared pipe operation
resolves cleanly on both the dispatcher and every surface's own partition. A word
the model places nowhere inside the path still does not reach the declaration.
An operation word typed alone after its command runs as that view:
`show rib best` answers what `show rib | best` answers. Typed
inside a longer line, it is refused, naming the registered path, with its fix
written from the command as typed, for example
`fix: show rib bgp | received | count`. A word counts as an operation wherever
it is typed, whether or not the model declares arguments, when the words typed
before it resolve to a declaration that holds it, the lookup the partition
makes for the fix line (`pipeOperationWordAt`). Past a child boundary those
words name another subject, which declares nothing of the parent's, so the
word is no operation there and the leftover-word refusal answers the line
before any handler runs.

An override keeps its generic's meaning as well as its answer shape, and the
shape check cannot see meaning. For `match` the meaning has one definition,
`rowHoldsText`: a row is kept when its values, lowercased and written one
after the other in the sorted order of their field names, hold the pattern.
The generic reads it over the rows of an answer (`matchRows`) and over one
event of a stream (`applyEventMatch`). A command that overrides `match` to
select its rows before its answer exists calls `command.RowHoldsText` over the
row it would answer, so it keeps exactly the rows the generic keeps over the
bare answer. The RIB does this for every route answer of its hidden command
`request bgp rib query-routes` (including `| limit protocol` and `| best`),
over the one BGP row every view writes (`showRow`), so `| match received`
keeps a `| best` row as it keeps a received one: both show the direction under
`attributes`. An override that searched a field list of its own is a second
definition, and it differs from the row the day a field is added to it.
`TestRIBOverridesKeepGenericMeaning` and
`TestRIBBestOverridesKeepGenericMeaning` compare each RIB override with the
generic over the same rows.

<!-- source: internal/component/command/pipe.go -- RowHoldsText, rowHoldsText, matchRows, applyEventMatch -->
<!-- source: internal/component/bgp/plugins/rib/rib_pipeline_row.go -- showRow, showRowJSON -->
<!-- source: internal/component/bgp/plugins/rib/rib_pipeline.go -- matchFilter -->
<!-- source: internal/component/command/answer_shape.go -- RegisterShape, ShapeForCommand, RegisterAddressFields, AddressFieldsForCommand -->
<!-- source: internal/component/command/column_order.go -- commandRegistry, lookup -->
<!-- source: internal/component/command/invocation_path.go -- invocationReachesCommandPath -->
<!-- source: internal/component/command/tail_judgment.go -- operationWordRefusal, pipeOperationWordAt, isViewOf -->
<!-- source: internal/component/plugin/dispatch/command.go -- typedCommandHead -->

An owner can confine its shape, columns, address fields, aliases and pipe
filters to a parent with `RegisterChildBoundary`. Lookup derives an empty floor
from the first typed keyword after that parent. An equal or longer explicit
declaration wins, and removing a runtime value exposes the floor again. This is
an inheritance rule, not a command inventory: it also masks unknown typed paths,
whose dispatch still requires registration.

A first word that one of the parent's `ze:modifier` groups claims, a group's
keyword or a choice group's word as the model declares them, is no child
branch: it opens the parent's own grammar, so the line keeps the parent's
declarations. The claims are the ones the tail judgment reads
(`ModifierClaims`, through the source the YANG package registers with
`RegisterModifierClaimSource`), matched without regard to case. `show metrics
label peer edge1` and `show metrics label a b label c d` resolve to the shape,
columns and `| limit name` filter of `show metrics`, and no declaration names
the group, because a group is not a command. With no model source, or a model
that cannot answer, no word is claimed and every first word meets the floor.
The source runs under the registry's read lock, so it must not call the
declaration registries.
<!-- source: internal/component/command/column_order.go -- RegisterChildBoundary, lookupPathWords, claimedByParentGroup -->
<!-- source: internal/component/command/modifier_claims.go -- ModifierClaims.claimsWord, RegisterModifierClaimSource -->

Every other word typed after the parent meets the child floor, a one-word tail
included, so no argument keeps the parent's metadata. A quoted word with spaces
stays one word, and its virtual floor path preserves it with the shared
invocation writer's quoting. An explicit declaration on that word's path still
wins. A boundary takes no argument predicate: the dispatcher judges every word
typed after a command by that command's own declarations before the pipe chain
is checked, and rewrites the word into the pipe form or refuses it, so no tail
reaches the handler.
<!-- source: internal/component/command/column_order.go -- RegisterChildBoundary, lookupPath -->
<!-- source: internal/component/command/tail_judgment.go -- judgeCommandTail -->
<!-- source: internal/component/bgp/plugins/cmd/peer/peer.go -- init -->

#### Two packages, one path: empty is a floor and a disagreement is a defect

Every registry but the alias one is a `declarationRegistry[T]`, which adds one
rule to that lookup. `declare` reads what the path already holds:

| The value | The path holds | Result |
|-----------|----------------|--------|
| anything | nothing | the value is stored |
| EMPTY | anything | what the path holds stays |
| non-empty | an EMPTY declaration | the value replaces it |
| non-empty | an equal value | no change |
| non-empty | a DIFFERENT non-empty value | `panic("BUG:")`, naming the registry, the path and both values |

An empty declaration is a FLOOR and never a claim. It stops a shorter path being
inherited, and it says nothing about what the answer holds. `show rib rpf` is the
case this rule serves. The system RIB confines parent metadata on `show rib` with
`RegisterChildBoundary`, and `show rib rpf` declares `doc` for itself. Under the
earlier last-writer-wins rule, package initialization order decided which of the
two the path answered.

Every in-tree caller declares from `init()`, so two different non-empty values
are a state only a Ze defect reaches. The panic reports it before the daemon
serves anything (`docs/contributing/ze-go-style.md`).

A plugin declares from a socket instead, and a bad declaration there is an
operating error rather than a Ze defect. So these registries carry a second
write, `declareFor`, which answers an error where `declare` panics.
`RegisterPluginShapes` calls it, and nothing a plugin sends reaches `declare`.

`declareFor` records who declared what: each path keeps the declaration of every
owner, and holds the one that states a value, or the first floor while none
does. A plugin's stop (`withdraw`) takes back that plugin's declarations alone,
so the value another plugin declared since stays, whichever of the two stops
first, and `ownerOf` names the owner of what the path holds now. A value equal to
the one a compiled-in package declared is the plugin restating its own `init()`,
so it is accepted and recorded under no plugin. A value equal to the one ANOTHER
plugin of the same server declared is refused like a different one, with the path, the value and
that plugin in the message: the second plugin restates nothing of its own.

##### Two servers in one process

The registries are process-wide, and a process can run more than one plugin
server: `le chaos fuzz --workers 2` runs a whole daemon for each worker. So an
owner is a plugin OF A SERVER. `NewServer` takes a `command.DeclarationScope`,
and `Server.declarationOwner` answers the owner that every write and every
withdrawal of a declaration names. Two rules follow, for the declaration
registries, the aliases, the protocol providers and the command paths:

- Inside one server, a second plugin on one path is refused, as above.
- Across servers, an EQUAL declaration is recorded beside the first, and each
  server takes back its own. A DIFFERENT one is refused.

The readers (the line reader, completion, help, the renderers) ask by command
path and name no server. They answer the union of what the servers of the
process declare, which is why two different declarations of one path are
refused. A plugin that runs in one server alone is therefore read by the other
too. Shipped `ze` runs one server, so it meets neither case.

<!-- source: internal/component/command/declaration_owner.go -- DeclarationScope, NewDeclarationScope, Owner -->
<!-- source: internal/component/plugin/server/startup.go -- declarationOwner -->
<!-- test: internal/component/plugin/server/two_servers_declarations_test.go -- TestTwoServersHoldTheSamePluginDeclarations -->

The ALIAS registry keeps `register`.
`RegisterPluginAliases` stores `mergedAliases(path, ...)`, which differs from
what the path holds each time it runs, so the rule would fire on the ordinary
case.

<!-- source: internal/component/command/column_order.go -- declarationRegistry, newDeclarationRegistry, declare, declareFor, record, withdraw, ownerOf -->
<!-- source: internal/component/command/answer_shape.go -- RegisterPluginShapes -->
<!-- source: internal/component/command/alias.go -- aliasRegistry, mergedAliases -->

#### The declared shape refuses an operator before the command runs

`validateDeclaredShape` reads the declared shape and refuses an operator that
shape cannot support, by name, before dispatch. A command declaring `doc`
answers `count cannot apply here: this command answers one document, and count
acts on rows; to act on the rendered lines instead, use | text | count`. The fix
holds for `match`, `count`, `first` and `last`, the operators that act on
rendered lines after `| text`, and it carries the operator's own argument. The
answer's own shape refuses as well, at apply time, and that half covers every
command including the ones that declare nothing. The declaration is what makes
the published catalog true, because `ze help command '|' json` lists a declared
command's operators from its shape.

A command whose answer is one record carrying a list needs the declaration,
because the answer alone reads as that list's rows. `system command help` and
`show command help` declare `doc`: their record carries `pipe-operations` (and
`column-orders`, `address-fields`, `failures`, or `examples` when the command
asked about has them), and without the declaration `| count` counted the pipe
operations.

An answer holds rows as a JSON array of row objects, each carrying its own
identity field (such as `address`, `peer`, or `owner`). A map whose values all
share one record shape can still be read as rows by `rowSet`, while a map that
mixes an object with a list under different keys is one document because its
keys are field names rather than identities. In `show rib bgp | adj-rib-in`,
each route row carries `address` (peer IP), `peer` (configured name when
present), `filtered` (`bool`), and, when denied on ingress for an `rs-client`
peer, `filter-step` (the denying ingress step name). `show rib bgp | adj-rib-in
| status` reports `filtered-routes` and `validation-decisions-dropped` beside
`total-routes` and a `peers` array of per-peer count rows.
<!-- source: internal/component/command/answer_shape.go -- rowSet, identityValuesShareOneShape, selectRows -->

Both halves of that message are derived, because one operator needs more than
rows. `| fill` brings back the columns a command declared. So it acts on `tab`
alone, and it means nothing over a `map` answer whose rows carry their own keys.
`shapeDescription` therefore calls `map` "rows that describe themselves". It
calls `tab` "rows read against a declared column order", and `operatorNeeds`
reads the operator's own shape set. Calling both "rows" gave a refusal that
contradicted itself, in front of an operator whose answer HAS rows.

A finite JSON answer bounds `first` and `last` storage by the rows already
present. A requested count above the result size keeps every row without
reserving memory for that count.
<!-- source: internal/component/command/pipe.go -- applyTake -->

A declared address-field list is an ADMISSION gate AND a selector. It decides
whether `| resolve` and `| origin` run at all, and it decides what they
decorate. `bindAddressFields` copies the declaration onto each address operator
when the chain is parsed, so a later registry withdrawal cannot change an
in-flight chain, and `resolveJSON` and `originJSON` decorate a key only when
`addressFieldSelected` finds it in that list.

Standalone stdin is the one path that decorates every key.
`ProcessStandalonePipesChecked` sets `allAddressFields` on each address
operator, because stdin has no command path and therefore no declaration to
read. There `addressFieldSelected` returns true for every key whose value parses
as an address.
<!-- source: internal/component/command/pipe.go -- bindAddressFields, ProcessStandalonePipesChecked -->
<!-- source: internal/component/command/pipe_resolve.go -- resolveJSON, addressFieldSelected -->
<!-- source: internal/component/command/pipe_origin.go -- originJSON -->

Every `show bgp` command declares a shape, and two channels write them. Go
compiled into the daemon declares the eight builtin and shim-backed paths
(`show bgp peer`, `show bgp update-delay`, `show bgp irr`, `show bgp irr check`,
`show bgp reject-asn`, `show bgp reject-asn known transit-free`, `show bgp decode`,
and `show bgp encode`). `show bgp irr` is served by a plugin process, and an
in-core shim declares for it; BGP's RIB provider declares its shape, column
orders, table cells, and address fields on its hidden command
`request bgp rib provider-query` (`show rib bgp`, including its `| adj-rib-in`
and `| pre-policy` forwarding to `bgp-adj-rib-in`). Scope is therefore the
registration site rather than the process boundary.

The plugins for `show bgp rpki`, `show bgp rs` and `show bgp healthcheck`
register their shapes at initialization with `command.RegisterDeclaredShapes`.
Stage 1 repeats the same declarations. The shapes remain available while the
plugins are stopped. See "A plugin declares its own answer shape" below.

A SELECTOR spelling on an action path declares nothing of its own. Display
commands narrow through their registered keys. Use `| limit name <name>`, `| limit asn <number>` or
`| limit ip <address>` on `show bgp peer` and `| limit peer <sel>` on `show rib bgp`, `show bgp rs` and
`show bgp irr`. The declared shape sits directly on the registered command
path and applies before dispatch.

<!-- source: internal/component/command/pipe.go -- validateDeclaredShape, shapeDescription, operatorNeeds -->
<!-- source: internal/component/command/pipe_resolve.go -- resolveJSON -->
<!-- source: internal/component/command/pipe_origin.go -- originJSON -->
<!-- source: internal/component/bgp/plugins/cmd/peer/peer.go -- init, registerShapes -->
<!-- source: internal/component/command/column_order.go -- RegisterChildBoundary, lookupPath -->
<!-- source: internal/component/bgp/plugins/rpki/rpki.go -- commandDecls -->
<!-- source: internal/component/bgp/plugins/rs/server.go -- commandDecls -->
<!-- source: internal/component/bgp/plugins/adj_rib_in/rib.go -- commandDecls -->
<!-- source: internal/component/bgp/plugins/healthcheck/healthcheck.go -- commandDecls -->

A column order never enters the payload. It is captured when the formatter is
built, from the command string the wrapper already holds, and it reaches
`| table` and `| text` only. `| json`, `| ndjson` and `| yaml` keep their
alphabetical keys, because a program reads those three and key order carries no
meaning for a program.

A command can also declare table cells, with `RegisterTableCells`: in
`| text` and `| table` alone, one column of its rows (the anchor, a real JSON
key the row emits) renders as text a formatter builds from one or more fields
of the row, and further columns the cell replaces are hidden where it renders.
A cell carries its anchor (`Column`), the view it applies to (`View`: empty for
every invocation, or one declared answer-replacing view such as `summary`, so
`show bgp | summary` and its shorthand `show bgp summary` draw it and bare
`show bgp` and `show bgp | status` do not), the keys it replaces (`Replaces`),
the keys its formatter reads (`Inputs`, empty meaning the anchor alone) and the
formatter (`Render`), which reads one row through `TableRow` and appends the
cell's text to a reused buffer, declining a row it does not draw (the speaker
header of `show bgp | summary`, which has no `state`). `TableRow` answers
whether each key held a value of the kind read, and its number text keeps the
digits the pipe decoder kept, so a count no producer answered never reads as
`0`. The registry inherits and floors as the column orders do, and
`RegisterChildBoundary` confines it. Registration refuses, with a `BUG:` panic
at `init()`, an empty path, an empty anchor, no formatter, an anchor among its
own replaced keys, and two cells whose views overlap and that share an anchor,
share a replaced key, or where one's anchor is the other's replaced key, so the
cells of one invocation are disjoint. The chain partition records the declared
view the chain ran (`pipePartition.view`), and every place that builds the
table style keeps the cells registered for that view (`tableStyle.forView`).

One row projection (`projectTableRow`) serves three consumers: the multi-row
table in every orientation, where a replaced key leaves only when at least one
row drew the cell and every row carrying that key drew it; the one-row card and
every record, where a record no cell draws renders untouched; and `| match` and
`| exclude` before the format on a chain that renders `| text` or `| table`
(explicit or the default, the counted-document route included), which search
the cell's text in place of its anchor's value with the replaced keys left out,
so `show bgp | summary | match disabled` keeps the peer whose cell reads
`disabled`. A chain ending in `| json`, `| yaml`, `| ndjson` or `| raw` searches
the raw values, and the row itself is never changed, so `| where`, `| sort` and
every structured format read the separate fields. A `| hide` naming the anchor
or an input, a `| select` without `| fill` leaving out an input, and a
`| select` naming a replaced key suppress the cell, judged over the operations
before the step that draws or searches, so the raw fields render rather than a
cell drawn from a partial row. `ChildFieldCell` builds the cell that shows one
child of an object-valued column: BGP route tables display each path
attribute's `value` in one cell, drawn by the generic cell formatter, while
the structured formats keep the attribute flags; a row whose column holds no
such child shows the raw object. On a human chain `| match` searches that
shown value, and the flags are searched on a structured chain.

Table and text headings always display the exact lowercase kebab-case JSON key
of each column (`address`, `name`, `remote-as`, `bgp-version`, `state`,
`messages-received`, `accepted-prefixes`, `routes-received`, and so on). There
is no display-only column heading override: what an operator reads on screen is
the exact key they pass to `| select`, `| hide`, `| where`, and `| sort`, and
the exact key a script reads in `| json`, `| ndjson`, and `| yaml`.

In `| text` and `| table`, a record holding scalar keys beside one or more
nested lists renders its scalar key-value block above and places each nested
list full-width below under a `<key>:` heading. A list holding a single object
renders vertically as key-value rows instead of horizontal columns. Multi-row
tables default to nesting depth `1` and single records default to depth `2`.
Deeper objects and arrays print compact summaries unless the operator adds
`| depth <n>` or `| recursive`. When `RenderOptions.Width` supplies a terminal
width, multi-row tables auto-fit horizontally. They auto-transpose when
horizontal columns overflow, and fall back to stacked vertical blocks when both
overflow. Explicit `| transpose` (banded across the screen), `| vertical`, and
`| wide` override auto-fit. Structured formats (`| json`, `| yaml`, `| ndjson`,
`| raw`) keep their data shape unchanged across all widths and depths.
<!-- source: internal/component/command/column_order.go -- RegisterColumns, RegisterChildBoundary -->
<!-- source: internal/component/command/table_cell.go -- TableCell, TableRow, RegisterTableCells, ChildFieldCell, tableCellSuppressed, projectTableRow -->
<!-- source: internal/component/command/pipe_partition.go -- pipePartition.view -->
<!-- source: internal/component/bgp/plugins/cmd/peer/state_cell.go -- registerTableCells, renderSummaryStateCell -->
<!-- source: internal/component/command/pipe_table.go -- tableStyle.renderRecord, tableStyle.renderList -->
<!-- source: internal/component/command/pipe_table_layout.go -- tableStyle.renderTableMatrix, tableStyle.renderAutoFitMatrix, tableStyle.renderTransposedMatrix, tableStyle.renderVerticalBlocks, summarizeMap, summarizeSlice -->
<!-- source: internal/component/iface/cli/neighbors.go -- cmdNeighbors -->
<!-- source: internal/component/iface/cli/routes.go -- writeRouteTable -->
<!-- source: internal/component/iface/cli/show.go -- showAll -->
<!-- source: internal/component/sysctl/cli/main.go -- cmdList, cmdListProfiles -->
<!-- source: internal/component/plugin/server/last_stop.go -- LastStopEntry -->
<!-- source: internal/plugins/debug/show.go -- drawDebugModules -->
<!-- source: internal/plugins/env/env.go -- showAll -->
<!-- source: internal/component/bgp/plugins/cmd/rib/rib.go -- registerProviderAnswer -->

A command declares one order per record shape. `show bgp peer` renders an
outer record and a list of peer rows. Both carry an `uptime` key in a different
position. So the renderer applies the declaration that names the most of the
keys in the record it has in hand (`bestColumnOrder`). An equal count goes to
the tighter order, the one with fewer of its names absent from the record, and
only when that is equal too to the order declared first, so the order a record
renders in does not depend on the order a package declares its orders in: the
compact rows of `show bgp | summary` tie the overview order of bare `show bgp`
on hits and render in the summary order, which names fewer keys they lack, and
the `| status` health rows render in an order of their own for the same
reason.

### `| select`, `| hide`, and `| fill`: the operator's own answer

An operator controls column selection and order with three generic pipe
operators. `| select <field>...` names the fields the answer keeps. `| hide <field>...` drops named
fields and keeps the rest in declared column order.
`| fill [alpha] [reverse]` says whether the fields `| select` did not name come
back at all, and in what sequence. Each takes ONE type of argument, so no token
is a field name in one position and a keyword in another.

`| fill` on its own orders the remaining fields by the command's own
declaration. `alpha` orders them by field name instead. `reverse` flips
whichever way is in force. Neither way measures a column: each decides the
sequence from the key set and a declaration.

A third way was removed on 2026-08-19. `| fill overall` ordered columns by the
width they render at, and that width is known only after every cell of the whole
answer has been rendered. It made the first row unwritable until the last row
had been read, which is the one thing a streamed answer cannot do. `overall` is
now refused by name, and `| fill` itself is untouched.

The two halves of the request travel by different routes, and the split is what
makes them work under every format:

| Half | Where it is applied | Reaches |
|------|--------------------|---------|
| Selection: which fields | `applySelect` and `applyHide`, over the payload, at the operator's position in the chain | every format, `\| json`, `\| ndjson`, `\| yaml` and `\| raw` included |
| Sequence: in what order | `columnRequest` carried on `tableStyle` | `\| table` and `\| text` only |

Selection is a data question the operator asked out loud, so a program gets the
answer. Sequence is presentation, so it stops at the two renderers.

`selectFields` walks the same shapes `tableStyle.renderValue` walks. When the
operator names a container field, that explicitly chooses its containing record.
The container's value is narrowed if it holds another requested field, and is
otherwise kept whole. Thus `select peers` keeps the peer rows, while
`select peers state` keeps their state fields. A record kept whole was not
the one the operator chose columns for, so the command's declared order still
sequences it: the rows `select peers` keeps lead with the peer's address, as
they do in `show bgp peer | text`.

Without an explicit container, the record holding the most requested fields
wins. This distinguishes the peer rows' `uptime` from the outer record's
`uptime`. `select address remote-as state uptime` selects the peer rows.
`select router-id local-as uptime` selects the outer record. The chosen record
keeps only the requested fields it holds, and unknown field names do not create
columns. Both `select` and `hide` also support dot paths such as
`attributes.local-pref`. Selection runs on the data before formatting, so JSON
and text retain the same fields.

An equal match at different record locations is ambiguous and is refused by
field name, without either record's values. `select uptime` over an answer
holding both ages cannot silently choose one. The refusal's fix is one `select`
that names a container holding a tied record, taken from the refused answer:
`select peers uptime`, or `select namespaces count` for
`show event namespaces | select count`. Naming the container is an explicit
choice, so nothing is dropped in silence. It does not keep one age alone: the
answer carries the outer record's `uptime` and, under `peers`, each peer row's
`uptime`, so every value stays under the record it belongs to. When the tie is
between two sibling containers, the named one alone is kept. A tied container
whose own record selected cleanly is named first. When the tied container is
itself ambiguous inside, the fix names the path down to the record its own
refusal named, `select router peers uptime`, so each record on the way is
chosen explicitly. To keep one record alone, add a field only that record
holds, so it matches more requested fields: `select address uptime` selects
the peer rows, and `select router-id uptime` selects the outer record.

The fix is never a chain of two `select` stages with disjoint fields. The second
`| select` narrows the first (`narrowSelect`), so `select peers | select uptime`
names nothing in common, and `validateSelectNarrowing` refuses it before the
command runs. Row sequences remain selected one record at a time, and an empty
row sequence stays a valid empty answer.

`applySelect` decodes the payload through `decodePipeJSON`, the decoder
every JSON-reading operator shares. It keeps each number as written and refuses
a payload with trailing data. A uint64 wider than a float64 therefore reaches
the rendering with its digits intact.

### Structured-tree and row operators: `| get`, `| where`, `| exclude`, `| sort`, `| status`, `| summary`, `| depth`, and `| recursive`

Five `ClassData` operators (`status`, `summary`, `get`, `depth`, and `recursive`)
apply to `structuredShapes` (`doc`, `map`, `tab`) and are refused on `blob`.
Once `| get <field[.sub]>` appears in a chain (or a command runs a declared
`get` override, or a declared view that ends its data, and the partition sets
`pipePartition.answerReplaced`), `validateDeclaredShape` clears the parent
command's declared shape so downstream row operators validate against the
answer they are handed at runtime. On a multi-list document, `rowOperatorRefusal`
names the list keys and suggests `| get <list-key> | <op>`.

`| where <field> <op> <value>` evaluates `=`, `==`, `!=`, `~`, `>`, `<`, `>=`,
and `<=`. The `~` operator runs a case-insensitive RE2 regex capped at 256
bytes. Comparisons are numeric-aware and duration-aware over nested dot paths
and BGP route `attributes`. The parser refuses `$it` and closure syntax.
`| exclude <text>` is the exact negation of `| match <text>`.
`| sort <field> [asc|desc]` runs a stable numeric, duration, or string sort
and places missing values last.

`partitionPipeChain` records `renderDepth` from `| depth <n>` (`1..64`) or
`| recursive` (mutually exclusive), and `answerReplaced` from a declared
`| get` or a declared view that ends the command's data. It reads the depth
before it strips command-owned operations, so lazy server handlers and human
renderers stay aligned. Handlers read declared zoom and depth operations
through `command.PipeDepth(ops)` and `command.PipeGetPaths(ops)`.

**An operation the command does not declare stays in the chain.**
`partitionPipeChain` takes out only the operations the command's set declares,
and only while no residual operation precedes them and no view that ends the
command's data was taken before them. Such a view replaces the command's
answer (`endsCommandData`): an override of a catalog operator whose answer is
one count or one document (`| count`, `| status`, `| summary`), or an
operation of the command's own name declared with `ReplacesAnswer`
(`replaces-answer` at Stage 1), such as a counters view. The view is the
last operation the command is handed. After the first residual operation or
that view, a generic name the command also declares runs as the generic over
the answer in hand, so `show rib bgp | status | summary` runs the generic
`| summary` over the status answer, and `| where` filters the view's answer.
A name only the command declares is refused when the line is built
(`lateOperationRefusal`), with an operator error whose fix is the line fixed:
an operation that works on the command's data (a scope such as `| received`,
any `| limit`) moves before the operation it was typed after, since the
command applies it before its answer exists (`show rib bgp | status | limit
peer edge1` is fixed as `show rib bgp | limit peer edge1 | status`, the
2026-12-12 decision row on `| limit` as pre-processing). A second view of the
command's own name marked `ReplacesAnswer`, typed after a view, replaces it,
since the command answers one view: where `| statistics` carries the mark,
`show vrrp | status | statistics` is fixed
as `show vrrp | statistics`. Nothing else the operator typed leaves the fixed
line. `ReplacesAnswer` is refused at registration on a generic operator's
override, whose catalog entry decides, and on `| limit`
(`replacesAnswerRefusal`). Every other kind stays in the chain `ApplyPipes`
runs over the answer. Both sides run
in the daemon. Without that rule a kind named nowhere reached neither side, for every command that registers
filters of its own, and nothing reported the loss.
`TestColumnOpsSurviveFoldFiltersOnFilteredCommand`,
`TestAliasSurvivesFoldFiltersOnFilteredCommand` and
`test/ui/display-fill-filtered-command.ci` are what hold that.

**An operation that is neither declared nor generic is refused when the line
is built.** An operation the command does not declare runs its generic when
the catalog holds one (the 2026-11-30 decision row), so `show bgp peer |
summary` answers the generic summary over the peer rows. An operation with no
generic and no declaration has nothing to run, and `partitionPipeChain`
refuses it as an operator error. On a command that declares pipe operations
the problem is `unknown pipe filter for <command>: <name> (valid: ...)`, the
list being the command's declared set (`unknownFilterError`). On one that
declares none it is `unknown pipe operator: <name>` (`unknownOperatorError`).
The why says that the command declares no pipe operation of that name and that
no generic one has it. The fix, alone on the last line, is
`show command help "<command>"`, which lists every pipe operation the command
takes, generic and declared:

```
unknown pipe filter for show bgp peer: extensive (valid: ...)
show bgp peer declares no pipe operation named extensive, and no generic pipe operation has that name
fix: show command help "show bgp peer"
```

The command named in the why and the fix is the longest recorded command path
that leads the line's words (`RegisterCommandPath`, which the dispatcher calls
for every command it registers), so a selector typed inside the line
(`show bgp peer edge1`) is not handed to `show command help`, which looks up
exact paths. A command part no recorded path leads is named as typed, masked
by `redact.Command`, as is the command in the problem. The fix names no
operation, so no refusal answers a near miss of what was typed (the
2026-12-13 decision row). A chain no command owns, the standalone `ze pipe`
chain or one typed with no command part, has no command to name: it is
refused by `validatePipeLanguage` with the same problem, the why that the pipe
language has no operation of that name, and the fix `ze pipe help`
(`pipeLanguageUnknownOperation`). `test/ui/unknown-pipe-operation-refusal.ci`
holds both, and runs each fix line.

<!-- source: internal/component/command/column_order.go -- RegisterColumns, ColumnsForCommand, commandRegistry -->
<!-- source: internal/component/command/pipe_filter.go -- RegisterPipeFilters, lookupPipeFilters, PipeDepth, PipeGetPaths, replacesAnswerRefusal -->
<!-- source: internal/component/command/pipe_partition.go -- partitionPipeChain, renderDepthInOps, endsCommandData, lateOperationRefusal, unknownFilterError, unknownOperatorError, pipeRefusalCommand, pipeLanguageUnknownOperation -->
<!-- source: internal/component/command/pipe_columns.go -- parseSelect, parseHide, parseFill, columnsInChain, narrowSelect, applySelect, applyHide, selectFields, selectRecord, selectAmbiguousError -->
<!-- source: internal/component/command/pipe.go -- validateSelectNarrowing, validateDeclaredShape, rowOperatorRefusal -->
<!-- source: internal/component/command/pipe_tree_ops.go -- applyGet, applyStatus, applySummary -->
<!-- source: internal/component/command/pipe_where_sort.go -- applyWhere, applyExcludeShown, applySort -->
<!-- source: internal/component/command/pipe_table.go -- tableStyle.orderKeys, fillKeys, bestColumnOrder -->

### A drawing for an answer: the registered text renderer

Some data reads only as a drawing. `show rib bgp ... graph` answers the AS
topology as data, `{"graph":{"nodes":[{"asn":..,"name":..,"layer":..}],"edges":[{"from":..,"to":..}]}}`,
and an operator wants the box diagram, not a table of nodes. The answer stays
data, so `| json`, `| yaml` and every program read the structure, and its owner
registers the drawing under the answer's envelope key with
`command.MustRegisterTextRenderer` from its own `register.go` (`bgp-rib`
registers `graph`). The `text` format, the default one or an explicit `| text`,
draws an answer whose one envelope key has a renderer with it; the pipe
metadata key beside the answer does not count. An answer of several top-level
keys registers its drawing on their exact set with
`command.MustRegisterEnvelopeTextRenderer`: `{config, implied}` draws the
written configuration with its implied lines, and the config comparison
`{added, removed, changed}` draws the `ze config diff` lines, each change with
its values. Every other answer is the generic text table. A renderer that cannot draw what it was given answers an
error, and the operator reads it as a pipe error naming the key, never an empty
screen. A topology past 100 ASes is refused by the command itself, with the
filter that narrows it.

A document can be such a drawing too. `ze help ai` answers the agent reference
as data under `command-reference` (the reference the MCP `ze_reference` tool
returns, narrowed to the fields a section word's part of the page draws, with
the section names under `sections`), declares the `doc` shape, and the help
plugin registers the Markdown page as its drawing. `ze help ai` and
`show command reference` print the page, and `ze help ai '|' json` prints the
reference: every fact the page shows is a field of the answer, so the drawing
reads the answer alone.

<!-- source: internal/component/command/text_renderer.go -- TextRenderer, RegisterTextRenderer, RegisterEnvelopeTextRenderer, applyRegisteredText -->
<!-- source: internal/plugins/help/help_ai.go -- referenceAnswer, drawReference, drawReferencePage, narrowReference -->
<!-- source: internal/component/config/cli/config_data.go -- renderConfigDiffText -->
<!-- source: internal/component/command/pipe.go -- ApplyPipes pipeText -->
<!-- source: internal/component/bgp/plugins/rib/rib_topology.go -- graphAnswer, renderGraphText, errGraphTooManyNodes -->

### Pipe aliases: a name for an operator chain

An alias is a name an operator types in the operator slot, standing for a chain
they would otherwise retype. `show host | cpu` says what
`show host | get cpu` says.

Two callers declare one, and both write the same registry.

| Registration | Table | Resolved |
|--------------|-------|----------|
| `RegisterAliases([]string{"show host"}, ...)`, from Go compiled into the daemon | `aliasRegistry`, the same `commandRegistry[T]` the two registries above use | by the longest command path that is a prefix of the command |
| `RegisterAliases(nil, ...)`, from the same Go | `globalAliases`, a table of its own | for every command, when the per-command lookup carries no alias of that name |
| `RegisterPluginAliases(owner, commands, declared)`, from a plugin's Stage 1 message | `aliasRegistry`, on the command paths that plugin declared | the same longest-prefix rule. A plugin reaches no global table |

The global table is separate rather than a registration on the empty command
path. `commandRegistry.register` skips an empty path, and
`commandMatchesPrefix` refuses an empty prefix against every non-empty command,
so such a registration would match nothing and report nothing.

`expandAliases` runs between `ParsePipe` and `partitionPipeChain`, so classification
only ever sees operators the parser already knows. It is ONE pass, and four
properties are what make one pass enough. `checkAlias` is the one reading of all
four, so the two callers can never disagree about which declarations are sound:

- An alias MUST NOT name another alias. Its expansion parses to pipe operators
  alone.
- An alias MUST NOT carry the name of a pipe operator, which `ParsePipe` would
  read first.
- An alias MUST NOT carry the name of a pipe filter of an overlapping command
  path. A command's own filter resolves before anything generic, so the filter
  would win at use time and nothing would say why. `RegisterPipeFilters` refuses
  the same pair from its side, because package init order decides which of the
  two registrations runs second.
- An alias takes no argument. A word after the name is refused when the chain
  runs, rather than dropped.

The two callers differ in the ANSWER, not in the checks. `checkedAlias` turns a
refusal into `panic("BUG:")`. Only Go in this repository reaches
`RegisterAliases`, so a bad registration there is a Ze defect the compiler
cannot see. `RegisterPluginAliases` returns the refusal as an error, because the
strings it reads arrived over a socket.

An alias never enters the payload. `expandAliases` replaces the name with the
operators before the chain runs, so a command handler cannot tell an alias from
the chain it stands for. The chain is expanded in the process that PARSES it,
and for a plugin's alias that process MUST be the daemon. Read "Where an alias
resolves, and where it does not" below.

Bare `show bgp` (wire method `ze-bgp:overview`) answers the whole BGP data:
the router id, the local AS, the uptime, the peer counts over every configured
peer (`peers-configured`, `peers-established`, `peers-not-established`,
`peers-admin-down`), the RIB figures, and every configured peer's full row
under `peers`. It declares `summary`, `status`, `get`, `depth` and `recursive`,
and no `limit` key, so it has no default selector. `show bgp peer` (wire
method `ze-bgp:peers`) answers the peer rows themselves, a JSON array, each
naming the configured peer under `name` beside its `address`; a configured
static peer with no live session is a row in state `idle` whose
`reason-detail` says no session runs for it. It declares keyed `limit`
(`name`, `ip`, `asn`, `family`, shorthand by `name` or `ip`), `history`, `session-facts`, `get`,
`depth` and `recursive`, and two aliases.

| Command | Pipe | Kind | Fields returned |
|---------|------|------|-----------------|
| `show bgp` | `summary` | declared override (`ArgNone`) | The speaker header (`router-id`, `local-as`, `uptime`, `table-version`, `rib-entries`, `peers-configured`, `peers-established`, `peers-down`, `peers-admin-down`) above a compact row for every configured peer: `name`, `address`, `state`, `peer-state`, `state-reason`, establishment time and `up-down`, wire counters, queue depths, prefix counts, `administrative-down`, `flap-count`, `last-error` and `description`, each a field of its own. The free-text `reason-detail` stays on the full row of `show bgp` and `show bgp peer`. |
| `show bgp` | `status` | declared override (`ArgNone`) | The same peer counts and `healthy` (no configured peer down for a reason other than an operator's shutdown), and one health row per configured peer with `up-down`, `administrative-down`, `last-error` and `description`. |
| `show bgp peer` | `capabilities` | alias (`select name address state capabilities`) | Each selected peer's capabilities branch. |
| `show bgp peer` | `statistics` | alias (`select name address remote-as state up-down statistics`) | Each selected peer's message statistics and rates. |
| `show bgp peer` | `history`, `session-facts` | declared views (`ReplacesAnswer`) | The FSM transitions, or the session facts, worked out for the selected peers alone. |

The generic `| summary` and `| status` of the catalog still answer on
`show bgp peer`, over its rows, as over any command's rows. In `| text` and
`| table` of `show bgp | summary`, `registerTableCells` draws the one `state`
cell described by the third and fourth 2026-12-14 rows while structured formats
keep the separate state fields.

The BGP RPKI plugin declares `status`, `summary`, `get`, `depth`, `recursive`,
and keyed `limit` (`prefix`, `asn`) as pipe operations plus `cache`, `roas`,
and `aspas` as aliases (`get cache-servers`, `get roas`, `get aspas`) on
`show bgp rpki` over the Stage 1 channel. `show bgp rpki | summary` returns its
seven scalar counters directly and skips `cache-servers` serialization.

<!-- source: internal/component/command/alias.go -- RegisterAliases, RegisterPluginAliases, checkAlias, checkedAlias, lookupAlias, AliasesForCommand -->
<!-- source: internal/component/command/pipe.go -- parsePipeChain, expandAliases, parsePipeOps -->
<!-- source: internal/component/bgp/plugins/cmd/peer/peer.go -- init, registerBgpPipes, registerBgpPeerPipes -->
<!-- source: internal/component/bgp/plugins/cmd/peer/summary.go -- handleBgpOverview, projectSummaryPeerRow -->
<!-- source: internal/component/bgp/plugins/rpki/rpki.go -- pipeDecls, handleCommandWithPipes -->

### A plugin declares a pipe alias in its Stage 1 message

`DeclareRegistrationInput.Pipes` is a list of `PipeDecl`, beside the lists that
carry families, commands, filters, doctor checks and enrichers. The SDK
re-exports the type, so an external author imports one package. An alias entry
carries four strings, and the engine parses the expansion once, at registration.

| Field | Meaning |
|-------|---------|
| `command` | The command path the alias sits on. It MUST be one of the commands this plugin declares in the same message |
| `name` | The word an operator types after the pipe character. Lowercase kebab-case, one word |
| `description` | The line completion and `command help` show beside the name |
| `expansion` | The operator chain the name stands for, written the way an operator would type it |

`validatePipeDecls` reads the shape and the ownership, in the position where
Stage 1 already validates doctor checks and enrichers, before it converts
anything. `registerPluginPipes` then writes the accepted set under
`startupRegistrationMu`, between the registry row and the runtime families. Each
later failure unwinds what the steps above it wrote.

### A plugin declares a pipe operation the same way

An entry that states `argument` in place of `expansion` is a pipe OPERATION
the plugin's handler runs, the plugin's counterpart of `RegisterPipeFilters`.
The value is the catalog's closed argument vocabulary (`none`, `optional`,
`text`, `count`, `fields`, `path`), the one a compiled-in `PipeFilter` states
in its `Argument` field, so the partition validates a builtin's and a plugin's
operation by one rule.

When `argument` is `text`, the entry CAN also declare `keys` for keyed
operations such as `| limit <key> <value>`. Stage 1 allows 1 to 16 unique
lowercase ASCII `[a-z][a-z0-9-]*` keys of 1 to 64 bytes. `registerPluginPipes`
forwards `keys` into `PipeFilter.Keys` for Tab completion and key validation.
An entry states exactly one of `expansion` and `argument`. `validatePipeDecls`
refuses both, neither ("expands to nothing"), or `keys` on a non-`text` entry
by name.

`registerPluginPipes` hands the operations to `RegisterPluginPipeFilters`,
which records them into `pipeFilterRegistry` under the plugin's name, before
the aliases. It returns an error where `RegisterPipeFilters` panics, and it
refuses the whole list, recording nothing, on any of these:

| Collision | Refusal names |
|-----------|---------------|
| a generic operator's name the catalog does not let a command override (a format, `transpose`, `vertical`, `wide`, `no-more`, `save`, or `log`: every generic that is not a data operator), or an override stating another argument kind than the generic's | the operation and the generic |
| a name an alias carries on an overlapping command path, in-tree or another plugin's | the operation and the alias's path |
| a global alias's name | the operation and the global alias |
| a command path that already holds a non-empty operation set, in-tree or another plugin's, except a set equal to the one a compiled-in declaration holds on the path, which is the plugin's restatement of what its `init()` recorded and is accepted with no record under its name (see "The pipe operations and the default selector are declared the same way"), and except the equal set a plugin of another server in the process holds (see "Two servers in one process") | the path, its operations and their owner |
| one name twice on one path in one message | the path and the name |

The empty barrier that stops a declared set reaching the plugin's own command
below it is derived from the plugin's command list, as for aliases
(`inheritanceBarriers`). An alias of the same message refused after the
operations were recorded withdraws them. `UnregisterPluginPipeFilters` takes
the operations back on the three paths the aliases leave by (the two rollback
arms of the Stage 1 write and `releasePluginRegistrations`), and each path keeps
what every other owner declared on it, an in-tree barrier included. At run time the
partition hands the operations the line typed to `routeToProcess`, which sends
them in the `pipe` list of `execute-command` (`process-protocol.md`,
"Command Execution"); a subsystem's command receives the same list.

<!-- source: internal/component/command/pipe_filter_plugin.go -- RegisterPluginPipeFilters, UnregisterPluginPipeFilters, pluginPipeFilterCollision -->
<!-- source: internal/component/command/pipe_catalog.go -- PipeArgKindNamed -->
<!-- source: internal/component/plugin/dispatch/command.go -- routeToProcessWithEvents, pluginPipe -->

A plugin names only a path it declared itself, and it reaches no global table.
A path another PLUGIN declared is refused a step earlier: `PluginRegistry.Register`
runs before the alias write and rejects a command name another plugin holds, so
the second plugin fails on the COMMAND and never reaches its alias.

What the check confirms is that the plugin DECLARED the path, not that the
daemon routes that path to it. A plugin that declares a name the daemon serves
itself, `show bgp peer` for one, passes here. The dispatcher's own registry rejects
that command entry later as a builtin conflict, and the plugin keeps running, so
its alias sits on a command path the daemon answers. It can only ADD a name
there, never take one: the exact-path check refuses a name the path already
carries, `mergedAliases` keeps what the path held, and the name leaves with the
plugin. Declaring a name a builtin already serves is a plugin defect, and the
daemon logs it as `command registration rejected ... conflicts with builtin`.

<!-- source: pkg/plugin/rpc/types.go -- PipeDecl, DeclareRegistrationInput -->
<!-- source: internal/component/plugin/registration.go -- PluginRegistry.Register -->
<!-- source: internal/component/plugin/dispatch/command_registry.go -- CommandRegistry.Register, AddBuiltin -->
<!-- source: pkg/plugin/sdk/sdk_types.go -- PipeDecl -->
<!-- source: internal/component/plugin/stage1/stage1_validators.go -- ValidatePipeDecls, CommandPathKey -->
<!-- source: internal/component/plugin/server/startup.go -- registerPluginPipes -->

#### Collision has two populations, because there are two resolution rules

Reading collision as "any overlapping path" refuses a child command declaring an
alias name that an ancestor also declares. For example, if a parent path
declares an alias named `brief`, every child path under it overlaps the parent.

| Pair | Collides when | Why |
|------|---------------|-----|
| Alias against alias | the two sit on the SAME normalized command path | `lookupAlias` reads the set on the longest registered prefix and never falls back to a shorter one. A longer path SHADOWS a shorter one, so a child command can declare its own alias under the same name |
| Alias against pipe filter | their command paths OVERLAP | `partitionPipeChain` resolves a command's own filter for the whole subtree the filter covers, so an overlapping filter makes the alias unreachable |
| Alias against a built-in operator name | always | `ParsePipe` reads the built-in name first, so the alias is never reached |
| View (alias or pipe operation) against a child command | the view sits on the child's parent path, one word above it, and carries the child's last word | The dispatcher judges a word typed after a command as a child command first, so the view would answer only through the pipe. Refused whichever is registered second, in the registry for a compiled-in owner (`RegisterPipeFilters`, `RegisterAliases`, `RegisterCommandPath`, which the dispatcher calls for each command it registers) and at Stage 1 for a plugin; a grandchild is not compared, so alias shadowing is untouched |

`aliasOnPath` is the exact-path reading and `filterShadowing` is the overlapping
one. A declaration is also refused when one name appears twice on one path in
one message. A declaration naming a command path the plugin did not declare is
refused too.

A refusal fails the whole Stage 1 registration, and the plugin does not start.
Nothing is registered when any one declaration is refused, so a plugin never has
to undo a partial registration. The message names the plugin, the command path
and the alias name. The daemon log is where an operator reads it, because the
engine stops a refused plugin before it can report anything itself.

<!-- source: internal/component/command/alias.go -- aliasOnPath, filterShadowing, RegisterPluginAliases -->

#### A declaration ADDS to a path. It never replaces what the path holds

`commandRegistry.register` stores one value for each path, so writing a declared
set straight into the registry drops every alias that path already answered to.
An in-tree package or another plugin can already declare aliases on that path.
`mergedAliases` adds the declared names to what the path holds. Every declared
name is checked against that same set first, so nothing merged this way replaces
anything. The `show bgp peer` boundary supplies an empty lookup floor without
occupying the child's registration slot.

Removal is by ENTRY for the same reason. `UnregisterPluginAliases` takes back the
names one owner registered, and leaves the in-tree names and other owners' names
in place. A path the owner created from nothing goes once its last entry is gone.
Without removal a plugin that stops cannot start again, because the exact-path
check then refuses it its own name.

Two call sites remove it, and they are the two that remove the registry row and
the runtime families. `rollbackStartupProcess` is both the failed-startup path
and the config-reload stop path. The other is the family-conflict unwind inside
`onRegistration`.

<!-- source: internal/component/command/alias.go -- mergedAliases, UnregisterPluginAliases, pluginAliasPath -->
<!-- source: internal/component/command/column_order.go -- RegisterChildBoundary, lookupPath -->
<!-- source: internal/component/plugin/server/startup.go -- rollbackStartupProcess, engineStartupSink -->

#### The engine derives the barrier that stops an alias below its command

An alias on a parent plugin command would otherwise be inherited by any child
command that the same plugin declares below it, because lookup resolves the
longest registered prefix. That would offer the name on a child whose answer
cannot carry it.

`aliasBarriers` derives the answer from the plugin's own command list. It reads
every command the plugin declared that sits strictly below a path carrying one
of its aliases. Each such command that declares no alias itself gets an empty
declaration. The in-tree BGP owner instead registers one parent boundary in
`peer.go`. Its virtual floor covers every typed child branch, including newly
registered commands and selector spellings, without a child list or schema
cache. A child's own alias set still wins. A plugin author writes nothing and
does not have to know the resolution rule.

<!-- source: internal/component/command/alias.go -- aliasBarriers -->
<!-- source: internal/component/bgp/plugins/cmd/peer/peer.go -- init -->
<!-- source: internal/component/command/column_order.go -- RegisterChildBoundary, lookupPath -->

#### The pipe layer selects and re-sequences. It cannot compute

This is the obligation every command that wants an alias owes, and it is a
property of the PAYLOAD rather than of the pipe layer.

`select` keeps the named keys and drops the rest. `hide` drops named keys and
keeps the rest. `fill` re-sequences what `select` did not name. `count` replaces
the answer with a number.

`first` and `last` cut the item list. `match` and `exclude` filter rows by
text, `where` filters by field predicates, and `sort` orders rows. The format
operators render one payload a different way.

None of them renames a key or computes new aggregates that the handler did not
emit. A command whose second view is a pipe alias MUST EMIT the fields that the
alias selects as siblings at one level.
When a view names a standard catalog operator such as `summary`, or skips heavy
work on the server, declare an override instead. `show bgp rpki | summary`
declares a `summary` override (`pipeDecls`, `Argument: "none"`).
`handleCommandWithPipes` routes it directly to `summaryCommand`, which writes
the seven `summaryFieldNames` and skips `cache-servers`.

Four of the seven RPKI aggregate fields are computed. `vrp-count` sums the two
family counts, and `sessions-established` counts the sessions in one state.
A `| limit` narrows `vrp-count`, the two family counts and `aspa-records` to
the data it selects, in the bare answer beside its narrowed rows and before
`| summary` or `| status` (`countsOf`, `rpki_command.go`), since `| limit` is
pre-processing.
`sessions-total` counts every configured RTR cache session.
`validation-enabled` reads whether an unexpired payload set is available.

Two questions decide whether a view stays a pipe alias or becomes a declared
pipe operation (or a separate computation command). Would the operator have to
supply a value? An alias takes no argument, so narrowing takes a keyed pipe
operation (`show bgp rpki | roas | limit prefix 192.0.2.0/24`). Does the answer
need lazy data that the bare payload skips? `show bgp rpki | cache` expands to
`get cache-servers`, whose rows carry `preference`, `session-id`, `serial`, and
three RTR intervals alongside the summary fields. `preference` is the cache the
router connects to FIRST rather than a label: RFC 8210 Section 10 loads from
the most preferred cache that answers, and the next one is contacted only when
it does not, so the row says which cache the records in hand came from.

<!-- source: internal/component/bgp/plugins/rpki/rpki.go -- pipeDecls, handleCommandWithPipes, summaryCommand -->
<!-- source: internal/component/bgp/plugins/rpki/rpki_command.go -- showRPKICommand, overviewCommand -->

#### Where an alias resolves, and where it does not

The chain is resolved in the process that parses it, and a plugin's alias lives
in the daemon's registry alone.

| Surface | Parses the chain | A plugin's alias works |
|---------|------------------|------------------------|
| `ze cli -c "<command>"`, and any SSH exec channel | the daemon, in `execMiddleware` | Yes |
| The TUI a plain ssh client with a pty reaches, and `ze cli` with no command argument, which opens that pty | the daemon, which hosts the Bubble Tea model | Yes |
| An operational command typed in `ze config edit` | the CLIENT process: `sshCommandExecutor` reads the line with `ReadDispatchLine`, sends `DeclaredLine`, and the editor's model applies the residual chain | No |
| `cliClient.StreamMonitor`, for a streaming monitor command | the daemon; the client reads only the presentation suffix, where no alias is ever part of it | Yes |

On the client-side row the operator reads
`pipe error: unknown pipe operator: <name>`, and Tab offers the name nowhere.
The aliases compiled into the client resolve there, which is what hid the gap.
The repair is a wire surface that carries the daemon's alias table to the
client at session start, and it is NOT built.

<!-- source: internal/component/ssh/ssh.go -- execMiddleware -->
<!-- source: internal/component/cli/sshclient/terminal.go -- RunInteractive -->
<!-- source: internal/component/config/cli/cmd_edit.go -- sshCommandExecutor -->
<!-- source: internal/component/cli/model_mode.go -- executeOperationalCommand -->

A surface missing from the table parses no chain of its own. A plugin's
`dispatch-command`, MCP `ze_execute`, REST execute and gRPC hand the line to the
dispatcher whole, and `Dispatch` resolves its aliases from the daemon's
registries, a plugin's included ("The dispatcher takes the line with its pipe
chain").
<!-- source: internal/component/plugin/dispatch/command.go -- Dispatcher.Dispatch -->
<!-- source: internal/component/command/dispatch_line.go -- ReadDispatchLine -->

#### Discovery: what each catalog reader can see

When a builtin forwards to a plugin registered on the same path,
`show command help` and `system command help` report the plugin instance as
`source` and include its `timeout`. For example, when the endpoint named
`rpki` runs `bgp-rpki`, help for `show bgp rpki` reports `source` as `rpki`.
The command list, help overview and completion each offer the path once. The verbose list
and the completion name the same instance. The list retains the proxy's
argument completer. Once the plugin unregisters, the proxy still supplies
help with `source` set to `builtin` and no plugin timeout.
The proxy's own argument completer takes precedence. If it has none, only
a plugin registered on that exact path may provide suggestions: another
plugin's command cannot supply its arguments under the proxy's authorization.
<!-- source: internal/component/plugin/server/system.go -- lookupCommandHelp, commandRows, CommandCompleteResponse, HelpResponse -->
<!-- source: internal/component/plugin/dispatch/command.go -- DiscoveredCommands -->

`system command list` streams a `commands` collection. Each row names the path
in `value`, with the summary in `short-help` and the explanation in
`description` when present. Only `verbose` adds `source`. A true `hidden`
keeps the path out of completion. A true `completable` tells the client it can
ask the daemon for argument suggestions. Both flags are omitted when false.
For the argument grammar, ask `system command help` for the path's `usage`.
<!-- source: internal/component/plugin/dispatch/command_registry.go -- Completion -->
<!-- source: internal/core/ipc/yang/ze-system-api.yang -- command-list -->
<!-- source: internal/component/config/yang/coreyang/ze-types.yang -- grouping command-info -->

The `ze-system-api` RPC `command-help` describes the help document directly.
Its `pipe-operations`, `failures` and `examples` are lists of records. Each
entry of `column-orders` is itself an ordered array of column names, one
array per row shape. The schema uses `anyxml` for this field because the
wire format has no object or key around each inner array. The
`command-complete` RPC returns `completions` as a list of objects with a
`value`, an optional `short-help` and the plugin `source` when present.
<!-- source: internal/core/ipc/yang/ze-system-api.yang -- command-help, command-complete -->
<!-- source: internal/component/plugin/server/system.go -- handleArgComplete, BuildCommandHelp, CommandCompleteResponse -->

A declaration a plugin makes travels TWO channels, and both carry the same
slice. The Stage 1 registration message reaches a running daemon. The plugin's
`registry.Registration` reaches anything that links the composition root, which
is how a catalog generator reads a declaration without starting an engine.
`Commands` carries the answer shape, the column order and the address fields;
`Pipes` carries the aliases the plugin puts on its own commands and the
operations its handler runs (an entry with an `argument` and no expansion).
Until 2026-09-07 the alias had no second channel, so no reader outside a daemon
could report one.

Every surface below answers what a command takes after a pipe as ONE list,
`pipe-operations`, from one function (`command.PublishedPipeOperations`, which
an offline catalog passes the declaration it resolved; the daemon view is
`command.PipeOperationsForCommand`). Each entry carries `name`, `source`
(`generic`, `override`, `command`, `alias` or `provider`), `argument`,
`available` (`always`, `with-rows` or `when-streaming`) and `description`; a
keyed command operation also carries `keys` (its registered YANG key names,
omitted when not keyed), a generic and an override carry `class`, a generic
`overridable` and `local-only`, an alias `expansion`, and a provider entry
`protocol`. An override sits in its generic's place with the command's own
description, so the RIB's `count` appears once among the command's own
entries. On a command opened to protocol providers (`show rib`), the
command's own entries are followed by each provider's, grouped under its
protocol, protocols sorted: the `| limit` keys it adds as one `limit` entry,
then each of its views. A line reaches those only by selecting the protocol,
so an entry is identified by its protocol and its name, and `limit` appears
once for the command and once per provider. Tab completion after `|` offers
the operations of the line typed (the command's own, merged with the selected
provider's), and for a keyed command operation Tab after the operation name
offers its registered `keys`.

| Surface | Reads | Alias | Shape, column order, address fields | Failures | Examples |
|---------|-------|-------|-------------------------------------|----------|----------|
| `show command help "<name>"` | the running daemon's registries | Yes, as entries of the `pipe-operations` list, `source` `alias` | Yes, as `answer-shape`, `column-orders` and `address-fields` | Yes, as `failures`. Omitted when empty. Answers hidden commands on exact lookup | Yes, as `examples`. Omitted when empty. Answers hidden commands on exact lookup |
| Tab completion in the daemon-hosted TUI | the running daemon's registries | Yes | Yes | No | No |
| `./le cli list` | the compiled tree and `registry.All()` | Yes | Yes | Yes, as `failures` (visible and hidden commands) | No |
| `ze help command '\|' json` | the compiled tree and `registry.All()` | Yes | Yes | Yes, as `failures` for visible commands. Hidden commands stay omitted | Yes, as `examples` for visible commands. Hidden commands stay omitted |
| the wiki catalog (`clicatalog.Collect`) | the compiled tree and `registry.All()` | Yes | Yes | Yes, as `**Failures:**` tables (visible commands, plus `## Hidden commands` via `CollectHiddenFailures` when any hidden command declares failures) | Yes, as `**Examples:**` entries (visible commands) |

The wiki catalog's `mode` column names the routes that run a command, read from
its registrations. A YANG path a daemon RPC serves is `daemon`, or `read-only`
when `IsReadOnlyPath` says so. When a local handler is registered at the same
path too (a local-data command, or a local command the daemon also serves, such
as `show version`), the command also runs in the caller's own process with no
daemon, and the mode carries both routes: `daemon, offline` or
`read-only, offline`, never the daemon's alone. A command with only a local
handler is `offline`, or the mode its `registry.Meta` declares.
<!-- source: internal/le/cli/catalog/catalog.go -- Collect, withLocalRoute, labelLocalRoute -->
<!-- source: internal/component/command/pipe_operations.go -- PublishedPipeOperations, PipeOperationsForCommand -->

An EXTERNAL plugin is the one case the last three rows still cannot answer for.
It registers nothing in the composition root, so its declaration exists on the
Stage 1 message alone and a running daemon is the only reader of it.

`show command help` lists an in-tree alias and a declared one the same way, and
it listed neither before 2026-08. It reports the expansion beside the
description. An alias takes no argument and names no other alias, so the chain
it stands for is the whole of what the name does.

`command.DeclaredForCommand` is the ONE reader of both channels, and the last
three rows call it. So the three catalogs agree by derivation, not because a
check reconciles them.

It weighs the two channels by PATH LENGTH together, and not one after the other.
In the daemon, `registerPluginShapes` writes each Stage 1 shape declaration
into the same registries as `RegisterDeclaredShapes`. Each lookup resolves
to the longest declared path that is a prefix of the command. A reader
that asked the registries first and the plugin second gave an ancestor's
declaration to a child command that declared its own. That mismatch published a
parent's route columns and offered `| resolve` on a child answer holding no
address.

Two rules follow from reproducing what a daemon holds. A plugin declaration that
names no column and no address field is a BARRIER and not an absence, so a
command whose answer has no columns says so and inherits nothing. And a
declaration that states no answer shape is passed over entirely, because
`registerPluginShapes` writes nothing for one.

`AliasesForCommand` is deliberately NOT changed to read the registration. It is
what a running daemon reads, and a daemon has already written each STARTED
plugin's aliases into the registry, so adding a registration's aliases there
would offer an operator a name no running command answers to.

The alias channel is weighed by PATH LENGTH beside the registry, as the three
above are. `lookupAlias` reads the set on the longest registered prefix and
never falls back to a shorter one, so a plugin's alias on a longer path SHADOWS
an in-tree ancestor's rather than joining it, and the two merge only where they
sit on ONE path. The barrier holds on the read side for the same reason: the
daemon writes an empty declaration on any child command a plugin declares below
an aliased parent path, so no parent alias leaks downward. The global aliases
sit under both, as they sit under every registered set.

`./le plugin declarations check` gates BOTH channels. It compares what a
plugin's runner passes to `p.Run` against what its `registry.Registration`
carries, identifying a command by its name and a pipe alias by the pair its
registry keys it on, the command path and the name. A field both literals write
as a call to one parameterless function is compared by that function's identity
rather than by reading its body, because one function answers one slice.

Anything else is compared in BOTH directions and over every field an entry
states. The published catalog is generated from the registration, so a command
the registration carries and the runner never declares is a phantom on the
website, and a `Shape` or a `Columns` the two spell differently is a catalog
describing an answer the daemon does not give. Whether a command is hidden is
no field of either literal the catalog reads: it reads the `ze:hidden` of the
command's node or an ancestor (`HiddenAtPath`).

The gate pairs ONE runner literal to ONE registration literal in a package, and
it refuses a package that builds two of either rather than pooling both sides.
Pooled, two plugins wired to each other's declaration functions agree as a
package and disagree one by one: dropping either plugin takes the surviving
one's catalog entries with it while the daemon still serves them.

The wiki catalog is NOT built from `ze help command '|' json`. Both join the
registries in their own process, because an `internal` package cannot import
`cmd/ze`'s main package. `compareWikiCatalogProducer`
(`internal/le/doc/yangcontract/command_surfaces.go`) holds what is left of that split to
one answer: the four main-package commands `clicatalog.Collect` carries as
literal entries, and the `le ` paths it drops.

All three readers also walk the plugin registrations for paths they have
not yet listed. Each plugin command has a YANG node, even when the plugin
alone serves it. The registration gives the readers the command's answer
shape, column order and address fields.
<!-- source: internal/le/cli/list/commandlist.go -- Collect -->
<!-- source: internal/le/cli/catalog/catalog.go -- appendPluginCommands -->
<!-- source: internal/plugins/help/help_command.go -- appendPluginCommands -->

Two rules govern what such an entry carries.

- A command whose node, or an ancestor, carries `ze:hidden` is skipped by the
  two published catalogs (`HiddenAtPath`), because the daemon already keeps
  one out of completion and out of every command list. `./le cli list` keeps
  it, because that inventory answers what ze REGISTERS. The plugin-to-plugin
  plumbing is hidden this way, by `ze:hidden` on its nodes, for example
  `request bgp adj-rib-in claim-replay`, `request bgp adj-rib-in replay routes`,
  `request bgp rib refeed-local`, and `request bgp rib refresh-selected`;
  `./le cli list` names every one. `request bgp adj-rib-in replay routes`
  accepts its legacy sequence-paged forms (`<peer> <from-index> [<max-msg-id>]`),
  the independent source-progress projection (`<peer> 0 source-progress <json>`),
  and optional trailing `family <afi/safi>` on route-page forms
  (`<peer> 0|<msg-id>:<store-sequence> [<max-msg-id>] family <afi/safi>`),
  validating `<afi/safi>` through `family.LookupFamily` and returning
  `(MsgID, store sequence)`-ordered pages with an echoed `family` and separate
  `last-cursor` tuple. The hidden RIB commands `recovery`, `reconcile-export-local`,
  `refeed-local`, `refresh-selected`, `query-retained` and `purge-retained`, the RIB commands `inject`,
  `withdraw peer`, `mark-stale`, `purge-stale`, `attach-community` and
  `delete-with-community`, and the hidden Adj-RIB-In commands
  `replay routes` and `replay path` retain the interface zone of a link-local
  IPv6 peer, such as `fe80::2%sp`. This also applies to the source peer in
  `replay path`. The zone distinguishes peers with the same address on different links.
  <!-- source: internal/component/bgp/plugins/rib/yang/ze-rib-api.yang -- scoped-peer-address -->
  <!-- test: internal/component/bgp/plugins/cmd/rib/scoped_replay_test.go TestReplayPreservesScopedPeers, TestRIBCommandsTakeAScopedPeer, TestReplayPeerAddressForms, TestReplayRejectsInvalidScopedPeers -->
  <!-- test: internal/component/bgp/plugins/rib/rib_scoped_peer_test.go TestStaleCommandsActOnOneZone, TestInjectedRouteIsFiledUnderItsZone -->
  `request bgp rib refeed-local` and
  `request bgp rib refresh-selected` are each hidden by `ze:hidden` on their
  nodes in the `bgp-rib` command module, and each declare `Shape: shapeMap`
  with the strict grammar
  `<peer> owner <peer-owner> session <destination-session> family <afi/safi>`.
  Only `refresh-selected` takes an optional `prefix <key> [<key> ...]` after the family.
  `refeed-local` rebuilds direct local rows (`LocalOrigin && !ConfigStatic && !Selected`)
  unbracketed as bound Expected non-replay writes preserving `nhop set self`,
  while `refresh-selected` queues a family refresh on the ordinary selected
  dispatcher and answers only after that destination settles.
- Both catalogs read the summary, explanation and argument definitions
  from the command's YANG node. The `usage` line shows the command path
  and how to type its arguments. The `grammar` tokens distinguish literal
  keywords from values. Stage 1 refuses a plugin command that has no node.
<!-- source: internal/component/command/usage.go -- Usage, UsageLine -->
<!-- source: internal/component/plugin/stage1/stage1_commands.go -- RefuseNodelessCommands -->

<!-- source: internal/component/command/declared.go -- DeclaredForCommand -->
<!-- source: internal/component/plugin/registry/registry.go -- Registration.Commands -->
<!-- source: internal/le/plugin/declarations/plugindeclarations.go -- Check -->

<!-- source: internal/plugins/meta/cmd/help.go -- commandHelp, handleBgpCommandHelp -->
<!-- source: internal/le/cli/list/commandlist.go -- Collect, Answer -->
<!-- source: internal/le/cli/catalog/catalog.go -- Collect, appendPluginCommands, appendPluginHiddenFailures -->
<!-- source: internal/plugins/help/help_command.go -- collectCommands, appendPluginCommands, pipeOperationsFor -->

#### A plugin declares its own answer shape

Each `CommandDecl` in the Stage 1 message carries three optional fields:
`shape`, `columns` and `address-fields`. An absent field is an undeclared field,
so a plugin written before this channel existed keeps its old behavior.

| Field | Holds |
|-------|-------|
| `shape` | `doc`, `map` or `tab`, the three words the answer head uses on the wire, or `blob` for text or bytes read as they are (a `blob` answer travels in a `doc` head) |
| `columns` | the answer's keys, in the order a person reads them. It needs a shape with rows |
| `address-fields` | the keys whose value holds an address. It needs a shape |

`validateShapeDecls` reads the three fields where `validatePipeDecls` reads the
aliases. It refuses four declarations by name:

- a spelling that is not one of the four words.
- a column or address-field list with no shape.
- a declaration on a blank command path.
- a list or a name past its bound.

The bounds are 64 columns and 16 address fields for one command, with each name
1 to 64 bytes. A refused declaration fails the plugin's startup and writes
nothing.

`registerPluginShapes` then writes under `startupRegistrationMu`, between the
pipe aliases and the runtime families, and joins the same unwind.
`UnregisterPluginShapes` takes the whole declaration back when the plugin stops.
The conversion from a `CommandDecl` to what the registries hold is one function,
`command.PluginShapesFromDecls`. A test that renders a plugin's answers under the
plugin's own declarations calls it too, so it registers the same shapes as Stage 1.

**A command the daemon serves through a builtin proxy declares in-core too.** A
compiled-in plugin that registers an `RPCRegistration` naming its command as the
`PluginCommand` calls `command.RegisterDeclaredShapes(commandDecls())` from its
own `init()`: the same declaration list it sends at Stage 1, converted by the
same function and normalized the same way, written through `declare`. The
command then has its shape where no Stage 1 message arrives: a unit-test binary,
a client reading the registries, a daemon whose plugin is not running. The
Stage 1 restatement is the equal value `declareFor` accepts with no record under
the plugin's name, so `UnregisterPluginShapes` on plugin stop leaves it in
place. `commandtest.RequireDeclaredShapesInCore` is the test each such package
runs over its own `commandDecls()`. A container sibling's command, which
`container.RegisterSiblingCommand` adds to the container plugin's declarations
after that plugin's `init()` ran, is declared in-core by the registration
itself, from the one declaration it adds.

**The pipe operations and the default selector are declared the same way.**
A compiled-in plugin whose line must read the command's own operations before
the plugin runs records its `pipeDecls()` and `commandDecls()` from `init()`
too: `command.RegisterDeclaredPipes` records the pipe operations and the empty
barrier below each declared path, and `command.RegisterDeclaredCommandDeclarations`
records the default selector and the leftover-word redirect. Both convert with
the functions Stage 1 uses (`command.PluginPipesFromDecls`,
`command.PluginCommandDeclarationsFromDecls`) and write through `declare`, so
the plugin's Stage 1 restatement is the equal value: `RegisterPluginPipeFilters`
accepts a set equal to the one a compiled-in declaration holds on the path,
`declareFor` accepts the equal selector, neither records it under the plugin's
name, and the plugin's stop or rollback leaves the init declarations in place.
A different set on that path is still refused. The registry walk counts the
selector the same way (`TestRegistryWalkDefaultSelector`): the one plugin
selector equal to the one the registry holds on the path is that restatement
and is not counted again, while a different selector, or a second plugin
restating the same one, is a declaration of its own. A pipe alias is not recorded
this way, because the alias registry keeps no record of which compiled-in
package wrote a name, so its Stage 1 restatement would be refused as already
registered. `show rib` is the case that needs it: its owner, the system RIB,
starts after `bgp-rib`, and a provider line (`show rib | limit protocol bgp`,
`show rib bgp`) selects its provider only on `show rib`'s own operation set
and default selector. Recorded at Stage 1 alone, that line reached the proxy
of a plugin not yet running during every startup, and `show bgp` lost its RIB
counts until the system RIB had started.

**A plugin can never panic the daemon with a declaration.** The three registries
keep the panic on `declare`, which only Go compiled into the daemon reaches. The
plugin route is `declareFor`, which answers an error where `declare` panics
("Two packages, one path"). Two in-tree packages that disagree are still a Ze defect
and still panic.

Every declaration writes all THREE registries. A command that declares a shape
and no column writes an EMPTY column declaration. That empty declaration is the
barrier that stops the command inheriting its parent's order. Removal restores
the empty declaration a shim left behind, rather than deleting the path.

The declaration lives in the daemon's registry. So `| select <partial>` (and
`| hide`, `| get`, `| where`, `| sort`) offers a plugin command's field names in
the daemon-hosted session, and offers none in `ze cli` with no command argument,
unless the plugin also declares in-core, as a command served through a builtin
proxy does (above).
That is the same client-side gap the alias table above records, for the same
reason.

<!-- source: pkg/plugin/rpc/types.go -- CommandDecl -->
<!-- source: internal/component/plugin/stage1/stage1_validators.go -- ValidateShapeDecls, validateDeclaredFieldName -->
<!-- source: internal/component/plugin/server/startup.go -- registerPluginShapes -->
<!-- source: internal/component/command/answer_shape.go -- PluginShapesFromDecls, RegisterPluginShapes, RegisterDeclaredShapes, UnregisterPluginShapes -->
<!-- source: internal/component/command/pipe_filter_plugin.go -- PluginPipesFromDecls, RegisterDeclaredPipes, RegisterPluginPipeFilters, pluginPipeFilterCollision -->
<!-- source: internal/component/command/command_scope.go -- RegisterDeclaredCommandDeclarations, RegisterPluginCommandDeclarations -->
<!-- source: internal/component/sysrib/register.go -- init -->
<!-- source: internal/plugins/container/sibling.go -- RegisterSiblingCommand, addCommand -->
<!-- source: internal/component/command/column_order.go -- declarationRegistry, declare, declareFor, withdraw -->
<!-- source: internal/component/command/completer.go -- completeCommandFields, completePipeForCommand, completePipeArg -->
<!-- source: internal/component/bgp/plugins/cmd/rib/rib.go -- registerProviderAnswer -->
<!-- source: internal/component/bgp/plugins/filter_irr/cmd_irr.go -- registerIRRShapes -->

### The chain over a row generator

A handler that answers with a row generator runs the same chain, one record at a
time. `applyPipesRecords` is the record half of `ApplyPipes`. `| match`,
`| exclude`, `| where`, `| count`, `| first`, `| last`, `| select`, `| hide`,
`| resolve`, and `| origin` act on the row stream (`| count` holds nothing and
`| last 8` holds eight records).
<!-- source: internal/component/command/pipe_records.go -- applyPipesRecords, applyRecordOp, recordsCounted, recordsLast -->

A format operator changes no record. `RenderRecords` and
`RenderRecordsWithOptions` render what the chain produced (honoring
`RenderOptions.Width`, `MaxDepth`, `Orientation`, `Resolve`, and
`part.renderDepth`), canonicalizing the line first so a shorthand such as
`show rib bgp | ndjson` and its pipe form `show rib | limit protocol bgp | ndjson`
follow the same path. They write per record for one chain alone: `| ndjson`,
over an answer that declares no column schema, whose chain folded no
row-selection metadata (`hasRowSelectionMeta`). Declared command-owned
operations (`| limit ...`, views) stream under `| ndjson` and leave the
envelope without a `pipe` key so `| ndjson` prints one shape at every answer
size, streamed and collapsed alike: one canonical JSON line per row (and per
collapsed rejected row), followed by one last canonical JSON line carrying
every other key of the envelope (alphabetical key order, `<`, `>`, `&`
unescaped), or that last line alone when there are zero rows. A line transform
after `| ndjson` (`| ndjson | count`, `| ndjson | last 1`, `| ndjson | match`)
reads the rows alone and omits the trailing scalars line. A residual
row-selection chain such as `| first 5 | ndjson` folds its `pipe` metadata into
the envelope and stays one document at every size. Every other format needs a
document, because column widths need every row and document metadata rides in
the envelope.
<!-- source: internal/component/command/render_records.go -- RenderRecords, RenderRecordsWithOptions, streamsPerRecord, writeDocument, writeScalarsLine -->
<!-- source: internal/component/command/pipe.go -- applyNDJSONForChain, ndjsonEnvelope, hasRowSelectionMeta, injectsMetaBeforeFormat -->

`| table` and `| text` therefore collect. That cost is paid once, in the
renderer, and the record stage forwards the records untouched.

A chain that answers a document of its own is not filed under the command's
envelope. `| count` is the one operator that does: it answers `{"count":N}`
whatever it counted, and the whole-payload path replaces the payload for the
same reason. `system command list | count` therefore answers `{"count":N}`, the
same document every other command's `| count` answers, and not
`{"commands":[{"count":N}]}`.
<!-- source: internal/component/command/render_records.go -- chainAnswersItsOwnDocument, answerDocument -->
<!-- source: internal/component/command/pipe.go -- applyCount -->
<!-- rfc: none -- this is Ze's own command surface -->
<!-- since: 2026-08-20 -->

Authorization is decided once, at dispatch, and the rows are produced after that
decision. That is what a built payload has always done, and a generator changes
only how long the gap is. There is no per-row authorization, so a handler MUST
NOT yield a row the caller was not already authorized to receive when the
command was accepted.
<!-- source: internal/component/plugin/server/dispatch.go -- dispatchCommandArgsResponseInInstance -->
<!-- source: internal/component/plugin/server/system.go -- commandRows -->

A chain the validator refuses answers one rejected row and pulls nothing, so an
unreadable chain never reads as an empty answer.
<!-- source: internal/component/command/pipe_records.go -- faultRecords -->
<!-- source: internal/component/command/pipe.go -- ValidatePipes -->

---

## Managed Config RPCs

The hub exposes eleven built-in RPCs for the device registry, fleet reports,
metric history, alarms and audit. The registry and report commands use these
RPCs on every command surface.

| Command | RPC | Shape |
|---------|-----|-------|
| `show fleet devices` | `ze-managed:fleet-devices` | table |
| `show fleet device \| limit name <name>` | `ze-managed:fleet-device` | document |
| `show fleet device inventory`, or one device with `\| limit name <name>` | `ze-managed:fleet-device-inventory` | table |
| `show fleet device health`, or one device with `\| limit name <name>` | `ze-managed:fleet-device-health` | table |
| `show fleet health` | `ze-managed:fleet-health` | document |

The three per-device commands offer `name` on Tab after `| limit `. A lone
device name supplies that key, so `show fleet device edge-01` runs as
`show fleet device | limit name edge-01`. The child commands `inventory`
and `health` take precedence. The device table accepts
`show fleet devices | limit label site=lon` or `show fleet devices site=lon`.
Repeat `| limit label <key=value>` to require every pair.

`show fleet device inventory` and `show fleet device health` each answer a list
with one row for each device the caller may read, in the order of
`show fleet devices`. A device the hub only remembers is listed with `removed`
true. `| limit name <name>` narrows the list to the one row of that device, and
the answer stays a list: in JSON the bare command answers the array itself, and
the narrowed line answers an object that holds the array under `data` beside
`pipe`. `show fleet device` needs the name.
<!-- source: internal/component/managed/cmd_reports.go -- selectFleetDevices, handleFleetDeviceInventory, handleFleetDeviceHealth -->

Each row of `show fleet devices`, and the document of `show fleet device`, carries
`relay-grant` (`granted`, `not-granted` or `not-known`) and `relay-profile` (the
name of the profile, `none` or `not-known`). They hold what the device last stated
that its hub may run on it.
<!-- source: internal/component/managed/cmd_devices.go -- fleetDeviceRow, relayColumns -->

The per-device inventory and health commands return explicit `reported`,
`status` (`reported` or `not-reported`, or the device's health status),
`connected`, and `received-at` fields, preserving the last accepted snapshot
after disconnect. `show fleet health` aggregates declared devices into `total`,
`healthy`, `degraded`, `down`, and `unreported` counts alongside the degraded or
down `devices` list. The published column orders supply table headings and field
completion for generic pipe operations. All registry and report commands report
a read error when the registry or required device data is unavailable, and the
per-device commands refuse unknown device names with `show fleet devices` as the
fix.

The table for the remaining RPCs lists each
command's registered pipe operations after the pipe character. Each keyed
filter takes its own `| limit` stage. For example,
`show fleet audit edge-01 | limit type config.fetch` uses the default
`device` key for `edge-01`. The same shorthand applies to sample latest,
sample series and open alarms. Alarm history uses `name` instead. The
sample commands declare no positional arguments or YANG input leaves.

| Command and RPC name | Shape | Command-specific pipes | Notes |
|---------|-------|------------------------|-------|
| `show fleet sample latest` (`ze-managed:show-fleet-sample-latest`) | table | `limit device <name>`, `limit label <key=value>`, `limit figure <name>`, `limit rank <figure>`, `reduce` | Authorized device scope is projected locally before filtering, ranking, or reducing. `limit rank` drops rows missing the named figure and sorts descending then by device name (combine with generic `first N` for top-N). Apply `limit device`, `limit label` and `limit rank` before `reduce`. |
| `show fleet sample series` (`ze-managed:show-fleet-sample-series`) | table | `limit declared <true\|false>`, `limit device <name>`, `limit label <key=value>`, `limit label-absent <key>`, `limit version <version>`, `limit figure <name>`, `limit from <RFC3339>`, `limit until <RFC3339>`, `reduce`, `points <1..2112>` | Half-open UTC range `[from, until)` crossing 1m fine (1d) and 15m coarse (up to 7d) resolutions with explicit gaps (`gap: true`) and aligned peaks (omitted on reduced set periods where any active minute lacks a contributor). Reduced set rows carry `whole-period` (present in at least `S-1` of `S` period sampling slots, including empty slots) and `part-period` counts alongside `contributors` and `missing`; `points` acts as a ceiling across whole sampling slots. Bounded to 4,096 rows and 4 MiB serialized output per answer, and subject to set-query concurrency limits. |
| `show fleet sample storage` (`ze-managed:show-fleet-sample-storage`) | document | (generic pipes only) | Gives the totals, the hub budget and the checkpoint health of the whole hub only to a caller authorized for the exact storage path that may also read every device, and says so in `whole-hub`; for any other caller the size and the oldest sample are of the devices it may read, and the hub's own figures are withheld. Filters per-device `devices` rows through the caller's local device scope. |
| `show fleet alarm` (`ze-managed:show-fleet-alarm`) | tab (`ShapeTab`) | `limit severity <level>`, `limit kind <kind>`, `limit device <name>`, `limit hidden <true\|false>`, `limit cursor <token>`, `first <1..1024>` | Authorizes caller device scope before deriving same-device `hidden-behind` causes, filtering, counting, sorting, or issuing a snapshot-bound continuation cursor. Unfiltered returns all open alarms with `hidden-behind` on hidden rows (omitted on shown rows); `limit hidden true` selects hidden rows, `limit hidden false` selects shown rows, and other values are refused. Returns bounded pages (up to 1,024 rows) plus complete authorized `total` and severity/visibility `counts` (`visible`, `hidden`) across all pages. |
| `show fleet alarm history` (`ze-managed:show-fleet-alarm-history`) | tab (`ShapeTab`) | `limit name <name>`, `limit cursor <token>`, `first <1..512>` | Returns newest-first bounded pages (up to 512 events) of one authorized device's open and closed alarm episodes with derived cause-overlap fields (`hidden`, `hidden-behind`, `hidden-unknown`), `retained-since`, `truncated`, and snapshot-bound continuation cursor; refuses unauthorized or unknown devices uniformly. |
| `show fleet audit` (`ze-managed:show-fleet-audit`) | named envelope (`ShapeTab`) | `limit device <name>`, `limit type <event-type>`, `limit actor <name>`, `limit outcome <success\|error\|denied\|holding\|rejected>`, `limit since <RFC3339>`, `limit until <RFC3339>`, `limit task <task-id>`, `limit cursor <cursor>`, `first <1..1000>`, `count` | The `entries` array holds matching rows from one pinned published hub audit generation, newest first (`seq` descending). The hub authorizes each device through the caller's per-device scope (`show fleet device \| limit name <device>`) first, then applies exact `device`/`type`/`actor`/`outcome` and inclusive `since`/`until` selectors. One answer holds at most 1,000 rows. `has-more` is always present, and `cursor`, the `seq` of the last row, is present while older rows match. `limit cursor` answers the rows below it, with the filters repeated beside it. `count` answers every match, not the rows of one page. <!-- source: internal/component/managed/cmd_audit.go -- registerAuditCommands, handleFleetAudit, pageFleetAudit, countFleetAudit --> |
| `show fleet task` (`ze-managed:show-fleet-task`) | tab (`ShapeTab`) | `limit id <task-id>`, `limit state <state>`, `limit kind <kind>`, `limit device <name>`, `limit actor <name>`, `limit cursor <token>` | Answers the `tasks` list, newest first, without results. With `limit id`, the default selector, it answers one task and its `results`, 128 devices a page. `limit cursor` needs `limit id`. The hub projects each task onto the devices the caller may read before it derives the state and the counts, and a task with no such device is refused as an unknown one. For a relay task, a caller without the relay read right on a device gets a note in `answer-note` in the place of its answer and failure reason, and a caller with that right on none of the devices of a `relayed-command` task gets a note in `command-note` and `summary` in the place of the command line. |
| `request fleet task id <id> cancel` (`ze-managed:fleet-task-cancel`) | document | none | Cancels the pending and running targets the caller may read. The work on the other targets goes on. A `config-push` or `divergence-resolution` task is refused. |
| `request fleet task id <id> retry` (`ze-managed:fleet-task-retry`) | document | none | Opens a task over the failed and unknown targets, after a check of the caller's right to the original action on each device. Answers `id`, `retry-of`, `devices`, `left-out` and `covered-by`. For `diagnostic-run` and unmasked/untruncated `relayed-command` tasks, retry re-runs the 6 start checks and dispatches the relay batch over the retried devices. |
| `request fleet tool id <id> run <devices>` (`ze-managed:fleet-tool-run`) | document | none | Discovers qualifying `ze:related` tools (`inspect`/`diagnose`, no `${...}` placeholders), accepts one device name or a quoted space-separated list (`"<dev1> <dev2>"`) of 1–200 unique devices, enforces 6 ordered checks before sending (tool exists, 1–200 unique devices, declared & visible devices with uniform refusal wording, per-device `read` relay class, per-device `IsAuthorized` with no extra accounting and context cancellation checks, and active-task bounds), records whole-start/device audit refusals, and runs a cancellable `diagnostic-run` task across runnable devices (8 concurrent, 4 MiB group budget, 5m deadline). |

On managed devices, each feature that contributes metric readings registers a
hidden read-only command under `show fleet source <owner>` (`host`, `iface`,
`bgp-peer`, `bgp-rib`, `l2tp`, `pppoe`), hidden by the `ze:hidden true` of its
YANG node alone, a forkable plugin's (`iface`, `bgp-rib`) included: its Stage 1
`CommandDecl` is no source of the flag. Hidden omits these source commands from operator discovery and
completion across all surfaces while allowing the managed session's
`FleetSampleCollector` to enumerate live owners from the full command registry
and dispatch each read-only snapshot across either an in-process handler or a
forked plugin's `PluginConn`.
<!-- source: internal/component/managed/register.go -- init -->
<!-- source: internal/component/managed/cmd_devices.go -- handleFleetDevices, handleFleetDevice, requireFleetDeviceLimit -->
<!-- source: internal/component/managed/cmd_reports.go -- handleFleetDeviceInventory, handleFleetDeviceHealth, handleFleetHealth -->
<!-- source: internal/component/managed/cmd_history.go -- registerHistoryCommands, handleFleetSampleLatest, handleFleetSampleSeries, handleFleetSampleStorage -->
<!-- source: internal/component/managed/cmd_alarms.go -- registerAlarmCommands, handleFleetAlarm, handleFleetAlarmHistory -->
<!-- source: internal/component/managed/cmd_tasks.go -- registerTaskCommands, handleFleetTask -->
<!-- source: internal/component/managed/cmd_tasks_actions.go -- registerTaskActionCommands, handleFleetTaskCancel, handleFleetTaskRetry -->
<!-- source: internal/component/managed/cmd_tool.go -- registerToolCommands, DeviceWideTools, handleFleetToolRun, startRelayTaskExecution -->
<!-- source: internal/component/managed/hub/managed_history.go -- ManagedHistoryLatest, ManagedHistorySeries, ManagedHistoryStorage, ReduceLatestRows, RankLatestRows -->
<!-- source: internal/component/managed/hub/managed_alarms.go -- ManagedAlarmStore, QueryOpen, QueryHistory -->
<!-- source: internal/component/managed/hub/fleet_sample_sources.go -- FleetSampleSourcePrefix, FleetSampleCollector -->

RPCs for hub-client managed configuration and device reporting. These operate
over MuxConn after auth, separate from the plugin 5-stage protocol.

| Verb | Direction | Payload | Response |
|------|-----------|---------|----------|
| `config-fetch` | Client to hub | `{"version":"<hash-or-empty>","relay":{...}}` (`relay` optional) | `{"version":"<hash>","config":"<base64>","sample-interval-seconds":<N>}` or `{"status":"current","sample-interval-seconds":<N>}` (`sample-interval-seconds` omitted when disabled) |
| `config-changed` | Hub to client | `{"version":"<hash>"}` | `{}` |
| `config-ack` | Client to hub | `{"version":"<hash>","ok":true}` or `{"version":"<hash>","ok":false,"error":"..."}` | `{}` |
| `config-held` | Client to hub | `{"version":"<hash>","config":"<base64>","edited-at":"<RFC 3339 time>"}` | `{}` |
| `inventory-report` | Client to hub | Compact JSON `InventoryReport` (max 64 KiB, no SMART or drive serials) | `{}` |
| `health-report` | Client to hub | Compact JSON `HealthReport` (max 64 KiB, matching `/health` JSON shape) | `{}` |
| `sample-report` | Client to hub | Compact JSON `SampleReport` (max 8 KiB, `schema-version: 1`, up to 16 registered finite readings) | `{}` |
| `ping` | Either direction | `{}`, or `{"relay":{...}}` from a client | `{}` |
| `relay-command` | Hub to client | `RelayCommandRequest`: identifier, kind, class, hub user, command line and time left | The records of the command, completion candidates, help rows, or the text of a failure or refusal, as an answer of several lines. A client serves `run`, `complete`, `help`, and `monitor`; the hub sends it for `request fleet command` and `monitor fleet command` |
| `relay-cancel` | Hub to client | `{"id":<N>}` | `ok`, also for a command that already ended; sent when a finite command, completion, or monitor ends early or is cancelled |
| `relay-event` | Client to hub | `RelayEvent`: a piece of the output of a monitor, or its end | `{}` after handing each chunk or terminal end event to the hub monitor reader |

Version hash is truncated SHA-256 (16 hex characters) of config bytes. The `relay`
field is what the client states of the command relay: its version, whether it
grants the hub commands, and the profile. A client answers a verb it does not
serve with `unknown method: <verb>`. The
[fleet configuration page](https://github.com/ze-software/ze/blob/main/docs/architecture/fleet-config.md#rpcs) gives every field.
<!-- source: pkg/fleet/relay.go -- RelayAdvertisement, RelayCommandRequest, RelayCancelRequest, RelayEvent -->
<!-- source: internal/component/managed/client.go -- refuseUnknownMethod -->
<!-- source: internal/component/managed/relay.go -- startRelaySession, execute, executeComplete, executeHelp -->
<!-- source: internal/component/managed/relay_stream.go -- runMonitor -->
<!-- source: internal/component/managed/hub/managed_relay.go -- ManagedServer.RelayExecute -->
<!-- source: internal/component/managed/hub/managed_relay_monitor.go -- ManagedServer.RelayMonitor, handleInboundRelayEvent -->

<!-- source: pkg/fleet/envelope.go -- RPC payload types -->
<!-- source: pkg/fleet/report.go -- InventoryReport, HealthReport, ReportBodyMax -->
<!-- source: pkg/fleet/sample.go -- SampleReport, SampleReportBodyMax, SourceSnapshot -->
<!-- source: internal/component/managed/hub/managed.go -- hub-side handlers -->
<!-- source: internal/component/managed/hub/fleet_report.go -- handleReport -->
<!-- source: internal/component/managed/client.go -- client-side handlers -->
<!-- source: internal/component/managed/report.go -- startSessionReporter -->
<!-- source: internal/component/managed/sample.go -- sessionSampler -->

---

## MCP Methods

The MCP Streamable HTTP transport (revision `2026-07-28`) is stateless and
strictly client-to-server. Every message is its own HTTP POST, and the server
never sends an independent JSON-RPC request on any stream. These methods are
distinct from ze's own dispatcher commands (above). They are part of the MCP
protocol contract, and each request carries the version and capabilities it
speaks in its own `params._meta`.

| Method | Direction | Purpose |
|--------|-----------|---------|
| `server/discover` | Client -> server | Advertise `supportedVersions`, `capabilities` (including `extensions["io.modelcontextprotocol/ui"]` for MCP Apps and `extensions["io.modelcontextprotocol/tasks"]` for background tasks), and `instructions`. Mandatory for a server to implement, and optional for a client to call |
| `tools/list` | Client -> server | The tool inventory, derived from the command registry at call time, in a deterministic order. A descriptor carries `_meta.ui` only when the request declared the `io.modelcontextprotocol/ui` extension compatibly | <!-- doc-links: ignore (JSON-RPC method name, not a path) -->
| `tools/call` | Client -> server | Run a tool. Answers `resultType: "task"` when the command's `ze:task-support` annotation is `required` and the request declared the tasks extension. Answers `resultType: "input_required"` when the tool needs a value the call did not supply | <!-- doc-links: ignore (JSON-RPC method name, not a path) -->

<!-- source: internal/component/mcp/streamable_tools.go -- runMethod dispatch switch -->
<!-- source: internal/component/mcp/discover.go -- serverDiscover -->
<!-- source: internal/component/mcp/mrtr.go -- newInputRequiredResult, permitsInputRequired -->

There are no server-initiated methods. `notifications/tasks/status` existed
under the earlier revision and was removed with the session and the GET stream it
required.

`elicitation/create` survives, but no longer as a method. `elicitation/create`
is now a **value** inside the `inputRequests` map of an `InputRequiredResult`. A
server RETURNS that result from `tools/call` (or `resources/read`), and the <!-- doc-links: ignore (JSON-RPC method name, not a path) -->
server does not send it. The client then retries the original request with
`inputResponses`. See [MCP Elicitation](../../../guides/mcp/elicitation/index.md) for the
full round trip.

See [MCP Architecture Overview](https://github.com/ze-software/ze/blob/main/docs/architecture/mcp/overview.md#capability-negotiation)
for how capabilities are declared per request.

## MCP Task Methods

These are the `io.modelcontextprotocol/tasks` extension, not core protocol. A
`tools/call` on a command annotated `ze:task-support required` creates a <!-- doc-links: ignore (JSON-RPC method name, not a path) -->
background worker and returns a `CreateTaskResult` immediately. The client then
polls for status, and the server pushes nothing.

| Method | Direction | Purpose |
|--------|-----------|---------|
| `tasks/get` | Client -> server | Current state of a task by `taskId`. A terminal task carries its outcome here: `result` when completed, `error` when failed |
| `tasks/update` | Client -> server | Answer a task's outstanding input requests. Ze raises none, so it verifies ownership and acknowledges with an empty result, ignoring unknown `inputResponses` keys |
| `tasks/cancel` | Client -> server | Request cancellation of a working task |

`tasks/list` and `tasks/result` were REMOVED this revision and are now unknown
methods, answered HTTP 404 with `-32601`. A poll of `tasks/get` replaced the
blocking `tasks/result`. That change is why a terminal state carries its
payload. `tasks/list` was dropped outright. No method enumerates tasks now, so a
client tracks the ids it was given.

All three surviving methods require the request's
`_meta["io.modelcontextprotocol/clientCapabilities"]` to declare
`io.modelcontextprotocol/tasks` under `extensions`. The bare `tasks` member that
the earlier revision used is no longer accepted. A request without the
declaration is refused with `-32021` (`MissingRequiredClientCapability`) and
HTTP 400, carrying `data.requiredCapabilities` in the extension shape.

<!-- source: internal/component/mcp/tasks.go -- task registry -->
<!-- source: internal/component/mcp/streamable_tools.go -- tasksGet, tasksUpdate, tasksCancel, failMissingTasksCapability -->
<!-- source: internal/component/mcp/meta.go -- parseClientCapabilities -->

Task creation is server-directed. There is no `task` member on `tools/call` <!-- doc-links: ignore (JSON-RPC method name, not a path) -->
params. The server decides per tool from the YANG `ze:task-support` annotation:
`required` always, `forbidden` never, and `optional` synchronous. A client that
did not declare the extension gets the ordinary synchronous result, not an
error.

<!-- source: internal/component/mcp/streamable_tools.go -- callTool, createTask -->
<!-- source: internal/component/mcp/tools.go -- groupTaskSupport -->

## MCP Resource Methods

<!-- source: internal/component/mcp/resources.go -- resources/list, resources/read -->

| Method | Direction | Description |
|--------|-----------|-------------|
| `resources/list` | Client -> server | List all available UI resources. The response comes from an embedded FS walk |
| `resources/read` | Client -> server | Read a single resource by `ui://` URI. Returns content as text or base64 blob |

Both results carry cache hints (see MCP Result and Error Envelope below).

Neither method is gated on a client capability. `resources` is a member of
`ServerCapabilities`, not of `ClientCapabilities` (whose members are
`experimental`, `roots`, `sampling`, `elicitation` and `extensions`). No
conformant client can therefore declare `resources`. A server that advertises
the capability in `server/discover` serves it.

<!-- source: internal/component/mcp/resources.go -- resourcesList, resourcesRead -->
<!-- source: internal/component/mcp/meta.go -- clientCapabilities -->

## MCP Result and Error Envelope

Every successful MCP result carries a `resultType` and
`_meta["io.modelcontextprotocol/serverInfo"]`, stamped from one shared helper so
no method can omit them. `resultType` is `complete` for a finished result.
`resultType` is `input_required` for the MRTR interim result a handler produces
when it needs a value the request did not supply. The shared helper preserves
`input_required` and does not overwrite it. And a guard on the single path out
of dispatch refuses to emit `input_required` on any method other than
`prompts/get`, `resources/read` and `tools/call`. <!-- doc-links: ignore (JSON-RPC method name, not a path) -->

<!-- source: internal/component/mcp/streamable_tools.go -- ok, resultMeta, runMethod -->
<!-- source: internal/component/mcp/mrtr.go -- guardInputRequired, permitsInputRequired -->

Four methods additionally carry the `CacheableResult` fields, `ttlMs` and
`cacheScope`. Both are non-optional on those results.

| Method | `ttlMs` | `cacheScope` |
|--------|---------|--------------|
| `server/discover` | `60000` | `private` |
| `tools/list` | `60000` | `private` | <!-- doc-links: ignore (JSON-RPC method name, not a path) -->
| `resources/list` | `3600000` | `private` |
| `resources/read` | `3600000` | `private` |

`tools/call` and every `tasks/*` method carry neither field, in either result <!-- doc-links: ignore (JSON-RPC method name, not a path) -->
shape. Three reasons make that correct. `tools/call` is absent from the <!-- doc-links: ignore (JSON-RPC method name, not a path) -->
specification's cacheable-operation list. Interim `input_required` results are
explicitly not cacheable. And a result produced by an MRTR retry must not be
cached at all.

Ze therefore applies the hints from a per-method table on the way out of
dispatch. The shared `ok()` responder does not apply them, because `tools/call` <!-- doc-links: ignore (JSON-RPC method name, not a path) -->
also uses it.

`cacheScope` is `private` on every cacheable result, which forbids a shared
gateway or caching proxy from serving one authorization context's response to
another. It is defence in depth, not the access control: per-request
authentication remains the gate.

<!-- source: internal/component/mcp/caching.go -- cacheTTLByMethod, stampCacheHints -->

| Code | HTTP | Meaning |
|------|------|---------|
| `-32020` | 400 | `HeaderMismatch`: a required standard header is missing or disagrees with the body |
| `-32021` | 400 | `MissingRequiredClientCapability`: `data.requiredCapabilities` names what the client must declare |
| `-32022` | 400 | `UnsupportedProtocolVersion`: `data.supported` lists the server's versions, `data.requested` echoes the client's |
| `-32602` | 400 for a malformed `params._meta`, 200 otherwise | Invalid params |
| `-32601` | 404 | Unknown method, including `initialize` |
| — | 405 | GET or DELETE to the MCP endpoint |

<!-- source: internal/component/mcp/streamable.go -- handlePOST, httpStatusForDispatch -->
<!-- source: internal/component/mcp/headers.go -- validateStandardHeaders -->
<!-- source: internal/component/mcp/streamable_tools.go -- failUnsupportedVersion -->

Three HTTP request headers are mandatory on every POST, and each one must agree
with the body:

- `MCP-Protocol-Version` mirrors the `_meta` protocol version.
- `Mcp-Method` mirrors `method`.
- `Mcp-Name` mirrors `params.name` for `tools/call` and `prompts/get`, and it <!-- doc-links: ignore (JSON-RPC method name, not a path) -->
  mirrors `params.uri` for `resources/read`.

Ze decodes the `=?base64?...?=` sentinel in `Mcp-Name` first, then compares the
decoded value with the body.

<!-- source: internal/component/mcp/headers.go — mcpNameSource -->

Tool descriptors in `tools/list` carry `_meta.ui.resourceUri` when the command <!-- doc-links: ignore (JSON-RPC method name, not a path) -->
group has a `ze:ui-resource` YANG extension. The `_meta.ui` block is emitted
unconditionally, and the `ui://` asset it points at is readable by every caller.

---

**Last Updated:** 2026-07-29
