# CLI structured data trees, Nushell-inspired pipes, depth summaries, and screen-width orientation

Thomas Mangin, 2026-12-07.

During a review of Ze's live command surface (639 visible commands), Thomas reviewed how operational commands place modifiers in subcommands instead of pipes. He also reviewed how nested data renders on terminals and how operators select, filter, search, sort, and inspect sub-parts of command output.

His rulings (voice-transcribed):

> All the commands we are using should have a pipe operator for things like details, summary and other modifiers. Currently it's not the case, many commands do not have those modifiers but carry the modification in the command show bgp has quite a few. ... I would also want to make sure that the command outputs are easy to read by human and therefore can easily be selected, filtered, search, get detail on sub part of the output.

> 1 where is nice accept = and == for comparaison
> 2 yes
> 3 limit <key> <value of key> .. | ..
> 4 show bgp should not have show bgp peer ..

> it is all how we organise information the data must allow filtering so the way it is represented now may not be correct (and may not render correctly)
> we may also have to limit the depth of data shown at level n, unless an "recursive" feature is used for example and instead a summary should be shown for table in table (or json in json)
> status and summary need to be pipe commands
> all rpki subcommand are filters on some of the rpki data the main command need to be richer to be allowed to be filtered

> Yes this is what I wanted from the start. Now, the data presented must fit in the screen (vertically it is easy to scroll) horizontally.
> so we should have command to convert list from column to raw [row]
> in many way taking idea from nushell but simpler
> nushell has select which is very usefull
> but the default behaviour should be what a user should need
> Yes, use select

Accordingly:

- **Default bare behavior serves the user first.** A bare `show <subject>` command prints the clean, screen-fitting overview an operator needs most of the time, with no pipe required.
- **One rich data tree per subject.** Each subject (`show bgp`, `show bgp rpki`, `show bgp rib`, `show host`, `show interface`, and sibling families) owns one structured, logically nested data tree rather than splitting views or sub-tables across separate subcommands. In particular, `show bgp` absorbs `show bgp peer*`, and `show bgp rpki` holds the full RPKI tree (`cache-servers`, `roas`, `aspas`) so every former RPKI subcommand becomes a pipe over it.
- **Depth-limited nested summaries and lazy evaluation.** Default rendering stops at a configured depth and summarizes deeper nested objects and tables (counts and key health facts) instead of printing table-in-table or JSON-in-a-cell output. Heavy collections (such as ROAs) are summarized lazily on the server unless zoomed into or explicitly expanded with `| depth <n>` or `| recursive`.
- **Nushell-inspired, simpler pipe vocabulary.**
  - `| status` and `| summary` are standard pipe commands across subjects.
  - `| get <field>` re-roots a nested object or table to depth `0` so row operators act directly on it (with optional short command aliases such as `| roas` or `| capabilities`).
  - `| select <fields...>` replaces `| display <fields...>` for column projection, paired with `| hide <fields...>` and `| fill`.
  - `| limit <key> <value>` provides uniform server-side indexed narrowing across commands (replacing ad-hoc single-key pipe names and `| detail <prefix>`).
  - `| where <field> <op> <value>` provides generic field-aware row filtering without `$it` or closure syntax. It accepts `=` and `==` for equality, plus `!=`, `~`, `>`, `<`, `>=`, and `<=`.
  - `| match <text>`, `| exclude <text>`, and `| sort <field> [desc]` provide text search and row sorting alongside `| first <n>`, `| last <n>`, and `| count`.
- **Horizontal screen-width fitting and orientation.** In `| text` and `| table`, output fits the terminal width automatically: horizontal columns when they fit, transposed layout (items across the top, fields down the left) or stacked vertical blocks when they overflow. Explicit `| transpose`, `| vertical`, and `| wide` override auto-fit. Structured formats (`| json`, `| yaml`, `| ndjson`, `| raw`) never change shape with screen width.
- **Documented reasoning for agents.** The full design logic, objectives, and structural rules live in `docs/architecture/cli/output-and-pipes.md`. Links from `ai/doors/commands-cli.md`, `ai/patterns/cli-command.md`, and `ai/INDEX.md` keep future agents aligned.

## 2026-12-09: one word after a command is its default selector

While the stray-word refusal of `spec-cli-command-rationalization-families` was designed, Thomas ruled on a word typed after a command (voice-transcribed):

> We could accept that the extra word is used as a default selector for an interface or the default limit we should have to make it easy

The main thread stated this reading back, and he answered "correct":

- Each command may declare one default selector, either a default `| limit` key or a default `| first` count, never both on one command. The plugin declares it where it registers its pipe filters (a registration, no central list).
- When an operator types a single word after a command, the dispatcher treats it as the value of that default selector and rewrites the line into the canonical pipe form in one place: `show interface eth0` runs as `show interface | limit name eth0`, `show firewall group web-servers` as `| limit name web-servers`, `show l2tp session 7` as `| limit id 7`, `show traffic control eth0` as `| limit name eth0`, and `show log recent 50` as `| first 50`. Handlers keep reading only pipes.
- A command that declares no default selector refuses the stray word (`show l2tp listeners eth0`), with a problem, a why and a fix that names the pipe form where the command has `| limit` keys.
- A child command wins over the shorthand: in `show l2tp tunnel history`, `history` is the child, and a tunnel named `history` is reached with `| limit id history`. Only one word is taken: two words are refused with the `| limit` fix. The shorthand and the pipe form give identical output, and help shows both spellings.
- This replaces the per-handler positional refusals the spec added (`show system trace`, `monitor interface rate`, `show traffic control`, `show firewall group`, the l2tp tunnel and session commands, sysctl, `show rib candidates`) wherever those commands get a default selector. It reverses the command reference's statement that a command with no declared argument passes extra words through (`docs/architecture/api/commands.md`, "Every route validates", and the dispatcher comment "zero ArgDefs does not mean takes no arguments").

Two questions stay open and are not decided here: whether a stray word that names a registered pipe or alias of the command (`show bmp peers` for `show bmp | peers`) gets the pipe form as its hint, with a registration for computed replacements; and whether extra words after a command whose declared leaves are all filled are refused, which needs rest-of-line declarations on the free-text commands. (Both were closed later the same day: the first by Thomas, in the next section; the second by the repository's rules, as the 2026-12-09 leftover-word row of `docs/architecture/api/commands.md` `## Design decisions` records.)

The decision is the 2026-12-09 row of the `## Design decisions` table in `docs/architecture/api/commands.md`.

## 2026-12-09: a word that names a view of the command runs the view

The first open question above was put to Thomas: when the single word typed after a command names one of that command's registered views (a pipe operation or a pipe alias of that command, such as `show bmp peers` or `show l2tp statistics`), does Ze run that view, or refuse the word with the pipe form as its fix? He answered (voice-transcribed):

> Choice B: run it as the view

The reading stated to him:

- The word runs the view: `show bmp peers` answers exactly what `show bmp | peers` answers, through the same one-place rewrite into the pipe form, so no second implementation of the view exists.
- The order of checks is a real child command first, then a view of the command, then the value of its default selector. A peer or an interface whose name is a view's name is reached with the full pipe (`show interface | limit name summary`).
- The pipe stays the canonical spelling in help and documentation.
- The answer covers one word that names a registered view of that same command. Other retired spellings, multi-word ones such as `show bgp family ipv4 unicast` included, are not covered by it: they keep the refusal with a hint (a replacement the command's owner declares as data: word patterns whose placeholders are typed by the command's declared `| limit` keys, each matching a word only when that key's declared value check accepts it, with the replacement line each fills in) until he rules otherwise.

The second open question, whether extra words after a command whose declared leaves are all filled are refused, is not an owner question: a word Ze ignores without saying so is a silently wrong value (`ai/rules/principles.md`), and a misbehaviour is fixed rather than put to Thomas (`ai/META-DECISIONS.md`, "Goal and scope"). The main session closed it by those rules: the dispatcher refuses a word left over after the command's declared grammar (its leaves, and the keywords and leaves of its `ze:modifier` groups), and every free-text command declares its text with `ze:rest-of-line`. That is the leftover-word row of 2026-12-09 in `docs/architecture/api/commands.md` `## Design decisions`, whose Source is the principle, not this record.

The decision is the second 2026-12-09 row of the `## Design decisions` table in `docs/architecture/api/commands.md`, which narrows the default-selector row: a word that names a view is not the selector's value.

## 2026-12-10: `| limit family` stays strict, and Tab completes the family

The design of `spec-cli-command-rationalization-families` gave the `| limit family` key a declared `address-family` value check, and as written it applied the shorthand expansion the `show bgp` handler uses today only to word the fix of a retired spelling (`ipv4` to `ipv4/unicast`, `ipv6` to `ipv6/unicast`, `l2vpn` to `l2vpn/evpn`). The consequence was that `show bgp | limit family ipv4`, refused today with the fix `show bgp | limit family ipv4/unicast`, would newly read as `ipv4/unicast`. Thomas was asked whether he wanted that consequence, and answered (voice-transcribed):

> I would say Keep it refused as long as the tab completion offers the autocomplete for the family

His answer settles that `show bgp | limit family ipv4` stays refused and that Tab offers the family. The rest below is the main session's reading, taken with the per-command key types of the section "2026-12-10: every `| limit` key has a type, and every command its default key" below, and is not his words:

- The `| limit family` keys whose type is the BGP address family (those of `show bgp` and `show bgp rib`) take a registered BGP address-family name only, checked by the address-family registry lookup on the lowered value with no shorthand expansion, and `show bgp | limit family ipv4` stays refused with today's problem, why and fix. The `family` keys of `show isis route` and `show neighbor` have their own command's type and are judged by it, never by the BGP address family.
- The short forms stay migration hints only. The retired `show bgp` spellings that use them (`show bgp ipv4`, `show bgp family ipv4`, `show bgp summary ipv4`, and the same for `ipv6` and `l2vpn`) keep their fixes, declared as literal words with fixed replacements in the command's retired-spelling list; a typed family placeholder there matches registered names only, and no second copy of the short forms survives.
- His condition is met by completion: a `| limit` key completes its value from the registry its type's check reads, filtered by what is typed, so `show bgp | limit family <TAB>` offers the registered families (`ipv4/unicast`, `ipv6/unicast`, ...) and never `ipv4`. The completer holds no list and names no command, a compiled-in and an external plugin's key complete through the same path, and a key that declares no value check, or whose type no registry enumerates, offers nothing in value position. Today completion stops once the key is typed, so this is new work of the same spec.

The decision is the 2026-12-10 row on `| limit family` of `show bgp` and `show bgp rib` in the `## Design decisions` table of `docs/architecture/api/commands.md`, and its completion half the 2026-12-10 row of the `## Design decisions` table in `docs/architecture/cli/command-completion.md`.

## 2026-12-10: a retired spelling fills a word into its fix only when the key's check accepts it

Choice C-4 of `spec-cli-command-rationalization-families` asked what happens to the word typed after `show bgp rpki roa`, `show bgp rpki aspa`, `show bgp irr prefix` and `show bgp rib protocol`, which today's handlers copy into the fix whatever it is. Option (a) declared that word an any-word, never copied, with a placeholder fix. Option (b) was explained to Thomas as follows: the `| limit` keys behind those four spellings gain value checks judged by the word's form (an IP prefix, an AS number, a peer selector for `irr prefix`, and one for the RIB's protocol values), so a word the check accepts is filled into the fix (`show bgp rpki roa 192.0.2.0/24` gets the fix `show bgp rpki | roas | limit prefix 192.0.2.0/24`; `show bgp rpki roa 64500` gets `show bgp rpki | roas | limit asn 64500`), and any other word is refused with a placeholder fix and is not copied (`show bgp rpki roa foo` gets `show bgp rpki | roas | limit prefix <pfx>`). He was also told that once a key declares a check, a bad value typed on the pipe itself (`show bgp rpki | roas | limit prefix foo`) is refused with problem, why and fix. He answered (voice-transcribed, quoted as transcribed):

> silent wrong answer are a no no. but what you explained is what I want to see in term of user experience

The reading taken: option (b). It is the 2026-12-09 reading above (retired spellings keep a refusal with a hint whose placeholders are typed by the command's declared `| limit` keys) applied to these four commands. The type of each of the four keys follows from the per-command key types of the section "2026-12-10: every `| limit` key has a type, and every command its default key" below and is not his words: `prefix` of `show bgp rpki` is an IP prefix and `asn` an AS number, `peer` of `show bgp irr` is one peer, named or addressed, because the IRR handler matches nothing else, and `protocol` of `show bgp rib` is a protocol the RIB has registered, judged against that registry. Which package registers each type, and how two typed patterns of one shape are told apart, is the spec's design.

The decision is the first 2026-12-10 row on retired spellings in the `## Design decisions` table of `docs/architecture/api/commands.md`.

## 2026-12-10: a view named like a child command of the same command is refused at registration

Thomas was told that the dispatcher judges one word typed after a command as a registered child command first, then a view of the command, then the default selector's value, and that nothing refused a plugin declaring a view (a pipe operation or a pipe alias of a command) with the name of one of that command's child commands, which leaves the view reachable only through the pipe. He was offered: "If you want that refused when the plugin registers, I'll add it to the spec." He answered (voice-transcribed) "ok", and then confirmed explicitly (voice-transcribed):

> refuse it

The reading taken: the registration that makes such a clash is refused with problem, why and fix (rename the view or the child), for an external plugin at Stage 1 and for a compiled-in owner in the command registry alike, whichever of the two is registered second.

The decision is the 2026-12-10 row on views named like a child command in the `## Design decisions` table of `docs/architecture/api/commands.md`.

## 2026-12-10: every `| limit` key has a type, and every command its default key

Thomas read the records of the two `| limit` sections above, which presented wording written by agents as his decisions, and stated the principle (voice-transcribed):

> You should have a default key for each limit for each command and therefore the type of limit change for each command !

The reading taken, the main session's and not his words: every command declares, for each of its `| limit` keys, the type of the key's value, and has its default key; a word typed after the command is the value of that default key and is judged by that key's type. The type belongs to the command's key, so it changes from command to command: `family` on `show bgp` is a BGP address family and on `show isis route` an IS-IS one, `prefix` on `show bgp rpki` is an IP prefix, and `protocol` on `show bgp rib` is a registered protocol. The strictness of `| limit family` on the keys typed as BGP address families, and the IP prefix, AS number, one-peer and RIB protocol types of Choice C-4(b), follow from it.

The decision is the 2026-12-10 row on per-command `| limit` key types in the `## Design decisions` table of `docs/architecture/api/commands.md`.

## 2026-12-11: a configured object named like a child command is warned about

The main session put to Thomas the case of a word typed after a command that is both the name of a registered child command and a possible value of the command's default `| limit` key, and recommended: the child command wins, as the 2026-12-09 sections above already say, and a configured object whose name is such a child-command word is warned about, the warning naming the pipe form that reaches it (a BGP peer named `rib` is reached with `show bgp | limit peer rib`, because `show bgp rib` runs the RIB command). He chose that option, and said it is the design already put to him. This is the main session's account of his choice; his words are not quoted here.

The reading taken, the main session's and not his words: the warning never refuses the configuration; the names it covers are derived from the command registry, the child-command words of every command whose default key selects that kind of object, and never written as a list beside it; interface names keep the refusal `ValidateIfaceName` (`internal/component/iface/validate.go`) already applies from a set derived the same way. The census of the commands it covers, and the surface that shows the warning, are the design of `plan/post-release/features/spec-cli-name-shadowed-by-child-command.md`, which Thomas asked to be a spec of its own rather than more work in `spec-cli-command-rationalization-families`.

The example of the 2026-12-09 section above, a tunnel named `history` reached with `| limit id history`, does not hold: the `id` key of `show l2tp tunnel` is typed by the `l2tp-id` kind, a decimal number from 1 to 65535, so it refuses `history`. The pages now give `show pki certificate pem`, the child, and a certificate named `pem`, reached with `show pki certificate | limit name pem`.

The decision is the 2026-12-11 row on configured objects named like a child command in the `## Design decisions` table of `docs/architecture/api/commands.md`.

## 2026-12-12: the word after `show bgp rib` is an IP form, and `| limit asn` is a key

Until this day `show bgp rib` declared `prefix`, the RIB's text filter, as its default key, so `show bgp rib member-a` ran as `show bgp rib | limit prefix member-a` and answered no rows. Thomas asked what other vendors do. The main session showed that Cisco, Junos, EOS, FRR and BIRD read the word after the route-table command as an address (a longest-match lookup) or a prefix (an exact lookup), and name the peer through an explicit keyword, and proposed:

| Typed | Runs as |
|-------|---------|
| `show bgp rib 10.1.1.1` | `show bgp rib \| limit covering 10.1.1.1` |
| `show bgp rib 10.0.0.0/8` | `show bgp rib \| limit exact 10.0.0.0/8` |
| `show bgp rib member-a` | refused, fix `show bgp rib \| limit peer member-a` |
| `show bgp rib 10.0.` | refused, fix `show bgp rib \| limit prefix 10.0.` |

`show bgp` keeps `peer` as its default, and no peer-name constraint is added. Thomas answered (voice-transcribed):

> use the IP as default and only the IP and if you want the other field you have to be explicit with | limit

He then refined it (voice-transcribed):

> we can be clever for all form of IP 10.0. or /8 but nothing but IP ..

The reading taken, the main session's and not his words: the word is judged as an address (`| limit covering`), then a prefix (`| limit exact`), then the start of an IPv4 or IPv6 prefix as Ze prints it (`| limit prefix`), so `show bgp rib 10.0.` runs rather than being refused as the table above proposed. A start of a prefix is one to four octets from 0 to 255 joined by dots, the last of which may be empty, or hex groups of one to four digits holding at least one colon, with no leading zero in an octet or a group, at most one `::`, and a mask only after a whole address. A word with no colon is judged as IPv4 only, so `fe80` and `2001` are refused: they would begin an IPv6 prefix, but they are also a peer name or an AS number, and read as prefix text they would answer no rows; typed with its colon (`fe80:`) the word is taken. A refused word's fix names the key it most likely meant: a bare number `| limit asn`, a registered family `| limit family`, a community `| limit community`, any other word a peer selector reads `| limit peer`, and a mistyped IP form (`256.`, `10.0.0.1/8`) no key, its fix the address form.

Asked about the AS, Thomas wrote (voice-transcribed):

> can show bgp rib 65000 be show bgp rib | limit asn 65000 ?? not as as shortcut, can the | limit asn be a feature or not ?

The main session proposed that `| limit asn <N>` select the routes learned from the peers whose remote AS is N (the neighbour's AS, not the origin or the path), and he answered:

> ok I want it then

The reading taken: `asn` is a `| limit` key of `show bgp rib`, typed by the AS-number kind, never its default key, and `show bgp rib 65000` is refused with the fix `show bgp rib | limit asn 65000`. It selects the same peers as `| limit peer as65000`, which until this day answered no rows on `show bgp rib` because the RIB matched an `as<N>` selector by address alone.

A question left for Thomas, from the code and not from his words: `| limit covering` and `| limit exact` read received routes only, and on the default scope of `show bgp rib` (sent and received) the RIB refuses them with the fix `show bgp rib | received | limit covering <address>` (`refuseCoveringScope`, `refuseExactScope`). So `show bgp rib 10.1.1.1`, which runs as `show bgp rib | limit covering 10.1.1.1`, answers that refusal today, where the other vendors answer the best and every candidate path of the covering prefix.

That premise was wrong, found at the producer the same day: with no scope typed, `parsePipelineOperations` (`internal/component/bgp/plugins/rib/rib_pipeline.go`) reads a covering or exact lookup on the received scope, and `refuseCoveringScope` and `refuseExactScope` answer only an explicit `| sent`, `| advertised` or `| sent-received` (`TestCoveringRefusedOnSentScope`). The address form answered, but with every prefix containing the address, each peer's most specific first, where the other vendors answer the longest match alone. Thomas answered the question (voice-transcribed):

> longest match

and then (voice-transcribed):

> match other vendors behaviour

The reading taken, the main session's and not his words: one address typed after `show bgp rib` answers the longest match, as `show ip bgp <address>` does on other routers: the received paths of the most specific prefix containing the address, that prefix taken over every selected peer and never per peer, one per address family, each row marked `best` or not, and no row when no route contains the address. It runs as the new key `show bgp rib | limit longest-match <address>`, which replaces `| limit covering` as the first choice of the default selector; `| limit covering` stays the key listing every prefix containing the address. A prefix typed stays an exact match on the received paths, and the start of a prefix stays the text filter. `bgp-adj-rib-in` answers the same key under `| adj-rib-in`. Of the vendor pages read that day, the Cisco IOS XR BGP command reference states that `show bgp <ip-address>` without a mask displays the longest matching prefix (https://www.cisco.com/c/en/us/td/docs/ios_xr_sw/iosxr_r3-7/routing/command/reference/rr37bgp.html, quoted through a search summary because the page was too long to fetch whole); the FRR guide (https://docs.frrouting.org/en/latest/bgp.html) lists `show ip bgp A.B.C.D` without a description and `longer-prefixes` as the separate more-specifics form; the Junos `show route` reference (https://www.juniper.net/documentation/us/en/software/junos/cli-reference/topics/ref/command/show-route.html) says only "Display active entries for the specified address or range of addresses", with `exact` a separate option. The FRR and Junos behaviour is therefore not verified from their documentation.

The decision is the 2026-12-12 row on the word after `show bgp rib` in the `## Design decisions` table of `docs/architecture/api/commands.md`.

## 2026-12-12: a `| limit` after a view is refused, and `| where` filters the view

The main session asked what happens to an operation that narrows a command's data, such as `| limit family ipv4/unicast`, typed after a view that replaces the answer (`| status`, `| summary`, `| count`, or a view of the command's own name). Rows 1 and 2 of the `## Design decisions` table of `docs/architecture/api/commands.md` forbid refusing a declared pipe and make each operation work on the answer before it. Thomas answered (voice-transcribed):

> I am fine to require order limit first status second

He then refined it (voice-transcribed):

> for show bgp rib | status | limit family ipv4/unicast .. the status output would be passed to limit, if there is a way to apply limit on the keys of the json ok, if not it should have been applied in the other order

and then (voice-transcribed):

> that is why I asked you to have the limit declare the keys it can filter so it can be checked when the pipeline is created

A first reading, that each view declares the `| limit` keys its answer still carries and a declared key narrows the view's answer, was dropped the same day. The main session put to him that `| limit` narrows the command's own data before it answers while `| where` filters any answer, so a `| limit` after a view is always refused with the reordered line, and `| where` filters the view's answer. Thomas answered (voice-transcribed):

> correct it is indeed pre vs post processing

and "yes" to that reading.

The reading taken, the main session's and not his words, which he confirmed: `| limit` is pre-processing, narrowing the command's own data in the daemon or the plugin before the command answers; `| where` is post-processing, filtering any answer. A `| limit` typed after a view that replaces the answer (`| status`, `| summary`, `| count`, or a view of the command's own name) is always refused when the pipeline is built, with a problem, a why and the line reordered as the fix: `show bgp rib | status | limit peer edge1` is refused with the fix `show bgp rib | limit peer edge1 | status`, and `show bgp rib | status | where peer == edge1` filters the status answer. Until this day the RIB folded a `| limit` typed after `| status` into the narrowing before the count (`statusPipeline`, `internal/component/bgp/plugins/rib/rib_pipeline_status.go`), which the reading forbids. The design that builds it is the "Operations after a view" section of `spec-cli-command-rationalization-families`.

The decision is the 2026-12-12 row on `| limit` as pre-processing in the `## Design decisions` table of `docs/architecture/api/commands.md`.

## 2026-12-13: Ze owes no backward compatibility to its own former command spellings

`spec-cli-command-rationalization-families` had built a mechanism that recognises a former spelling of a command and refuses it with a fix naming the spelling that replaced it: the `retired-spellings` member of the Stage 1 per-command declaration in the plugin SDK and protocol, `command.RegisterRetiredSpellings` and `MatchRetiredSpelling` in the dispatcher, a retired-spelling list in many plugins and components, and the `le` tool's own `retiredSpelling` refusals. Thomas said (voice-transcribed):

> You have a no backwards compatibility rule... You do not need to say anything about old commands.

Asked whether to remove that mechanism from the plugins, the dispatcher, the SDK, the docs and the `le` tool, he answered (voice-transcribed):

> So, fix those problems part of the spec. Thank you, go.

The reading taken, the main session's and not his words: before the first release Ze owes no backward compatibility to its own earlier command spellings. The mechanism is removed from the SDK and the protocol, the YANG, the dispatcher, every plugin and component, the `le` tool, the tests and the docs. A word a command does not take gets the ordinary refusal any unknown word gets, and nothing in help, documentation or messages names a former spelling. Default selectors (`show ospf database router` meaning `show ospf database | limit type router`) are current grammar and stay, as do the typed value kinds of `| limit` keys and their completion.

This supersedes the last point of the 2026-12-09 section on a word that names a view (other retired spellings keep a refusal with a hint), the 2026-12-10 section on a retired spelling filling a word into its fix, and the point of the 2026-12-10 `| limit family` section that keeps the short forms as migration hints: the short forms `ipv4`, `ipv6` and `l2vpn` are accepted nowhere and named by no message.

The decision is the 2026-12-13 row on former command spellings in the `## Design decisions` table of `docs/architecture/api/commands.md`, which replaces the 2026-12-10 row on a retired spelling filling a word into its fix, and the 2026-12-10 row on `| limit family` of `show bgp` and `show bgp rib` no longer keeps the short forms as hints.

## 2026-12-14: the BGP peers are their own subject, `show bgp peer`

Until this day `show bgp` carried both its child subjects (`rib`, `rpki`, `rs`, `irr`) and the peers, selected by a word typed after it through its default `peer` key, so a peer name competed with a child command. Asked whether to move the peers off `show bgp`, Thomas asked (typed):

> should we move the peer things under show bgp session to not have a mix of command and peer under show bgp ??

then:

> or sessions ?

then:

> session(s) or peer(s) ?

Offered `show bgp peer`, singular as every command is, he answered (typed):

> ok please move the command and tests

then:

> do not move rib as rib is moving to show rib so let's not do the work twice if possible (unless it complexify the change)

The reading taken, the main session's and not his words: the peers move to the command `show bgp peer`, one word after it is the peer selector, and it carries the peer views and keys `show bgp` carried; the `| peers` view, redundant on a subject that is the peer list, goes; `show bgp rib` is not moved. The view list and the removal of `| peers` are that reading.

The decision is the first 2026-12-14 row, on the BGP peers as their own subject, in the `## Design decisions` table of `docs/architecture/api/commands.md`.

## 2026-12-14: `show bgp peer` answers the peer rows, the configured name is `name`, and bare `show bgp` answers the whole BGP data

The main session had moved the overview record (the speaker figures with the peer rows inside it) to `show bgp peer`. Thomas wrote (typed):

> but the command show bgp peer should be the content of peers not the overall, so slect should work on the data and "peer" is the wrong name it should be "name"

To the main session's stated reading of that sentence he answered (typed):

> 1. my reading

and on what bare `show bgp` answers (typed):

> show bgp can get the whole data ..

The reading taken, the main session's and not his words: `show bgp peer` answers the peer rows themselves, a list, so pipes act on the rows; the field holding the configured peer name is `name` on every peer-row answer of the five commands the 2026-11-24 row on `peer` and `address` names, `address` and the `| limit peer` key unchanged; bare `show bgp` answers the whole BGP data, the speaker figures and the rest of the tree, with no peer word. Where the per-peer views live was left open that day, and is settled by the next section.

The decision is the second 2026-12-14 row, on `show bgp peer` answering the peer rows, in the `## Design decisions` table of `docs/architecture/api/commands.md`.

## 2026-12-14: `show bgp | summary` answers the BGP summary, and the per-peer views are split

The main session asked where the per-peer views (`| capabilities`, `| statistics`, `| history`, `| session-facts`, `| status`, `| summary`, `| extensive`) live. Asked "A (recommended): `show bgp | summary`, as on every other NOS, or B: `show bgp peer | summary`", Thomas answered (typed):

> yes, show bgp | summary like other NOS

Asked whether to cut the compact peer table to the ten or so columns the other NOSes show, he answered (typed):

> more info is good

and confirmed the reading "keep the extra fields" with "yes". Asked "`| capabilities` and `| statistics` become short names for a `| select` over the row; `| history` and `| session-facts` stay real views that work out data for the selected peers; the `| status` health check moves to bare `show bgp`; `| extensive` goes.", he answered (typed):

> yes, that split is fine

The reading taken, the main session's and not his words: `show bgp | summary` answers the speaker header (the router id, the local AS, the table version, the RIB entries, and the peers configured, established and down) above a compact table of every configured peer, which keeps every field it carries and gains the administrative-down marking, the flap count and the last error; BGP's own `| summary` and `| status` views are declared on bare `show bgp` and not on `show bgp peer`; `| capabilities` is `| select name address state capabilities` and `| statistics` is `| select name address remote-as state up-down statistics` over the peer row, with one producer of a peer's capabilities; `| history` and `| session-facts` compute only for the selected peers; `| status` counts over every configured peer, the administratively down peers apart from the failed ones; `| extensive` goes. Placing BGP's declared views refuses no generic operation: the generic `| summary` and `| status`, which work on any answer (the 2026-11-30 row), still answer on `show bgp peer` over its rows as over any command's rows.

The decision is the third 2026-12-14 row, on `show bgp | summary`, in the `## Design decisions` table of `docs/architecture/api/commands.md`.

## 2026-12-14: the state cell of `show bgp | summary` takes the Junos form

Asked whether to match the output of Junos "in term of fields" (voice-transcribed), the main session read it as the state cell and offered three options: "A (recommended): Keep the current compact table. The state cell takes the Junos form: the state name when the session is down, and the active/received/accepted/damped counts when it is up. Damped shows 0. The RIB gains a per-peer active-path count and a received count taken before import policy." / "B: Cut the compact table down to exactly Junos's columns, and its header to Junos's header." / "C: Do A, but only with the fields Ze has today". Thomas answered (typed):

> A

The reading taken, the main session's and not his words: in `| text` and `| table`, the state cell of each peer of `show bgp | summary` is the Junos `State|#Active/Received/Accepted/Damped` cell: the session state name when the session is not established (`Idle`, `Connect`, `Active`, ...), with a reason in parentheses as Junos writes `Idle (<reason>)`; and, when established, the active, received, accepted and damped route counts of that peer, damped always 0 because Ze does no route flap damping. The compact table keeps its other fields (the earlier "more info is good" stands). Structured formats keep the separate fields, and gain the two per-peer counts the RIB must now produce: the routes of that peer that are the best path, and the routes received from it before import policy. The Junos facts are the 2026-12-14 `## Facts` row on `show bgp summary` in `docs/architecture/api/commands.md`.

The Junos page does not say how an administratively disabled peer is shown. Asked, Thomas answered (typed):

> how a disabled peer is shown: disabled

The reading taken: the state cell of an administratively disabled peer reads `disabled`, the word alone.

Asked whether the state names are capitalised as Junos writes them (`Disabled`, `Active`) or lower case as Ze's `state` field writes them (`disabled`, `active`), Thomas answered (typed):

> lower

The reading taken: every state name in the cell is lower case and is the same word the `state` field holds, so `show bgp peer | where state == active` matches what the summary shows.

Asked where Ze counts the routes a peer sent before import policy (the received count), with four mechanisms offered, Thomas answered (typed):

> we should provide both counts pre and post filtering

The reading taken, the main session's and not his words: every peer row of `show bgp peer`, and every compact row of `show bgp | summary`, carries both the count before import policy (`routes-received`) and the count after it (`routes-accepted`). His words choose no mechanism; the main session chose to count the denied routes in the RIB from the import-denial withdrawals the reactor already sends, because the row above has the RIB produce the counts and this costs nothing for an accepted route.

Asked whether the outgoing side also gets the same pair, the routes Ze would send a peer before export policy beside the routes it sent after it (`routes-sent`), with "no, for now" recommended, Thomas answered (typed):

> Do you also want the same pair for routes going out: yes

The reading taken: every peer row of `show bgp peer` and every compact row of `show bgp | summary` also carries the outgoing pair, the count before export policy and `routes-sent` after it, both produced by the RIB. The state cell keeps the four Junos numbers of the incoming side.

Asked where Ze counts the routes it would send a peer before export policy (`routes-offered`), with three options: A, the RIB counts from the answers the reactor already returns for each route it offers, the reactor marking its export refusals on the routes that skip the RIB; B, the RIB listens to the RFC 8671 pre-policy event; C, the reactor counts; and A recommended, Thomas answered (typed):

> A

Shown that counting in the RIB needed marked withdrawals and a new engine-to-RIB message, Thomas answered (typed):

> keep a counter on the peer do not use the rib - too complex

Asked which counts the peer keeps and whether it remembers each route so a re-announcement does not count twice, he answered (typed):

> give only the number pre-filtering

then:

> we will deal with the other number another time

Shown the reading that the peer keeps only the count before import policy, with the count before export policy (`routes-offered`) and the active count left for later, Thomas answered (typed):

> correct and you can report update received

Shown that an exact count of the routes a peer holds must remember each route, so that a re-announcement does not count twice and a withdrawal of a route never sent subtracts nothing; that the engine's maximum-prefix code already keeps such a set for a family configured with `count installed`, at an estimated 10 to 20 bytes per IPv4 route; and asked whether every peer keeps that exact set, Thomas answered (typed), quoting the recommendation:

> I recommend that every peer keeps the exact set, so the cell always shows the true count. It costs about 15 MB per full-table peer and uses code that already exists: ok

The reading taken, the main session's and not his words: this replaces the RIB mechanisms above, his "A", and the outgoing pair. The BGP engine's peer session keeps one new count, `routes-received`: the number of routes the peer holds before import policy, taken as the size of the exact route set the maximum-prefix code keeps, now kept for every family of every peer whatever its `count` setting. The prefix limit's enforcement keeps its configured `count` mode. The count before export policy (`routes-offered`) and the active count wait for later work; until the active count exists the cell shows `-` in its place. The counts after policy stay what Ze already reports, the RIB's `routes-accepted` and `routes-sent`. "You can report update received" is read as leaving the existing count of UPDATE messages received (`updates-received`) reported as it is; it is not the route count.

The decision is the fourth 2026-12-14 row, on the state cell of `show bgp | summary`, in the `## Design decisions` table of `docs/architecture/api/commands.md`.

## 2026-12-15: a `show bgp peer | history` row names the configured peer in `name`

Shown a `show bgp peer | history` example whose transition row named the configured peer under `peer`, Thomas wrote (typed):

> show bgp peer | history | json
> [{"peer": "transit-a", "address": "192.0.2.1", "from": "OPENCONFIRM", "to": "ESTABLISHED", "timestamp": "...", "reason": "..."}]
>
> need to be
>
> show bgp peer | history | json
> [{"name": "transit-a", "address": "192.0.2.1", "from": "OPENCONFIRM", "to": "ESTABLISHED", "timestamp": "...", "reason": "..."}]

The reading taken, the main session's and not his words: every transition row of `show bgp peer | history` names the configured peer in `name`, as the peer rows do under the second 2026-12-14 row, and carries no `peer` field, neither beside `name` nor in its place; a peer with no configured name has no `name` on its rows, and `address` is unchanged.

The decision is the 2026-12-15 row, on the `show bgp peer | history` rows, in the `## Design decisions` table of `docs/architecture/api/commands.md`.

## 2026-12-17: CLI table headings and operational JSON keys use plain English lowercase kebab-case with no display-only override

After running `show bgp | summary` on a router and observing a mix of capitalized, abbreviated, and lowercase kebab-case headings (`Neighbor`, `Remote AS`, `V`, `MsgRcvd`, `PfxRcd`, `InQ (UPDATEs)` alongside `router-id` and `routes-received`), Thomas wrote (typed):

> we should have plain english, lower case, - connected, keys for all our keys so it works well in json and is standard

Shown that `bgpPeerColumnLabels` (`RegisterTableColumnLabels`) was the only shipped display-only column heading override table while the underlying JSON keys were already lowercase kebab-case, and that several offline and custom CLI tables still printed uppercase headers, Thomas wrote (typed):

> In that case fix the single display-only override table to give clear conistent naming (do not use abbreviation if possible)

and:

> fix it everywhere we display in that way

The reading taken, the main session's and not his words: remove `RegisterTableColumnLabels`, `TableCell.Label`, and `bgpPeerColumnLabels` so `| text` and `| table` always display the exact lowercase kebab-case JSON keys directly without a display-only override layer, and lowercase every offline and custom CLI table header across `ze` (`show debug profile`, `ze interface routes`, `ze interface neighbors`, `ze interface show`, `ze sysctl`, `ze env`, and the RFC 8522 BGP text summary header) to match.

The decision is the 2026-12-17 row, on lowercase kebab-case keys and table headings, in the `## Design decisions` table of `docs/architecture/api/commands.md`.

## 2026-12-19 — Select BGP peers by name or destination IP

Thomas clarified the key for the peer list (voice-transcribed).

> When you have a list of peers you index them by peer name not peer peer the word peer is not a key it's a type

He also requested a separate address filter (voice-transcribed).

> we also want to be able to filter per the destination ip (ip)

The main session reads the destination as the remote address of the BGP
session.

Thomas questioned why `limit name` would ever filter by AS number and
approved a separate key (voice-transcribed).

> yes you can add limit asn

The main session reads this as matching a remote AS only under `asn`.
In particular, `show bgp peer | limit name as65001` selects a peer named
`as65001`. The decisions for this date in `docs/architecture/api/commands.md`
describe the keys and how they combine.

After the main session proposed restricting `name` to peer names and moving
address selection to `ip`, Thomas said (voice-transcribed) “when you go to
the docs. start by the name semantics”. The main session reads this as
keeping the two keys distinct and preserving the shorthand for each.
The homepage lab shows both `show bgp peer | limit name Ze2` and
`show bgp peer Ze2`.
