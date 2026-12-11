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
