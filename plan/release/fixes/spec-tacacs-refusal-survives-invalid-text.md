# Spec: a TACACS+ refusal stays a refusal when its message text is invalid

| Field | Value |
|-------|-------|
| Status | design |
| Scope | protocol |
| Priority | P0 |
| Subsystem | mgmt-security |
| Release reason | A central refusal can become a local login or a local command permission, in a shipped feature. |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-24 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

A TACACS+ server refuses a login or a command, and its reply carries a message
for the user. When that message holds a byte outside printable US-ASCII (a line
feed, or the "é" of "Accès refusé"), Ze throws the whole reply away. It then
treats the server as if it had not answered: it asks the next server, then the
next login method. A user the central server refused can log in with a local
password, and a command the server denied is judged by the local profiles.

Root cause: `validateReplyBody` (`internal/component/tacacs/reply.go`) answers
one error for two different things. A body whose lengths do not add up cannot be
read, and RFC 8907 Section 4.5 says to discard it. A body whose lengths add up
was read, and its status is known; only its display text is invalid.
`TacacsClient.exchange` cannot tell them apart, so the status is lost.

The fix: a reply whose lengths add up is judged by its status first. A refusal
is kept and its invalid text is dropped. An ERROR status stays an ERROR. A
reply that grants something and carries invalid text is still not used.

Thomas approved this fix on 2026-12-24 as the first piece of the work on RFC
requirements that cover a whole class of input.

## Required Reading

- [ ] `ai/doors/system.md` - platform-wide contracts and boundaries
  → Constraint: a message a user sees names the problem, why, and the fix
- [ ] `internal/component/tacacs/README.md` - local subsystem index and reading list
  → Constraint: the package owns the wire client and its replies, `internal/component/aaa` owns the chain and the up and down state of servers
- [ ] `internal/component/aaa/README.md` - the chain that acts on the result
  → Constraint: the chain is not changed by this fix
- [ ] `docs/architecture/aaa-tacacs.md` - "Reject and unreachable are different, and the chain owns the difference"
  → Decision: only `aaa.ErrAuthRejected` stops the chain, so the client must deliver the refusal status for the authenticator to raise it
  → Constraint: "Own the wire code" says invalid display text closes the connection; the connection of such a reply is still never kept
- [ ] `standards/rfc/full/rfc8907.txt` Sections 3.7, 4.4, 4.5, 5.2, 5.4.3, 6.2
  → Constraint: Section 4.5 orders the discard of a body whose lengths do not add up; Section 3.7 says text fields are printable US-ASCII and gives no outcome for a receiver
  → Constraint: Section 4.4 has an ERROR status handled as a server that cannot be reached

## Current Behavior

**Source files read:**
- [ ] `internal/component/tacacs/reply.go` - `validateReplyBody` checks the lengths, then the text of the message (all kinds) and of the data and arguments (authorization and accounting), and returns no status when either check fails
- [ ] `internal/component/tacacs/client.go` - `exchange` returns the text error as a failed exchange; `sendToChosen` then asks the next server; an obfuscation mismatch is already turned into a bare refusal body there
- [ ] `internal/component/tacacs/server_down.go` - `noteExchange` counts only a nil error and `errServerFailure` as an answer; `checkServer` uses the same exchange, so a server that is down and refuses the check login with invalid text never returns to use
- [ ] `internal/component/tacacs/authenticator.go` - FAIL, RESTART and FOLLOW each become `aaa.ErrAuthRejected`; any client error lets the chain go on
- [ ] `internal/component/tacacs/authorizer.go` - `authorize` refuses on every status that is not a grant, and lets the local profiles decide on a client error unless `strict-fallback` is set
- [ ] `internal/component/tacacs/authen.go`, `internal/component/tacacs/author.go` - the decoders call `validateReplyBody` again on the returned body
- [ ] `internal/component/aaa/types.go` - `ChainAuthenticator.Authenticate` stops on `ErrAuthRejected` and tries the next backend on any other error

**Behavior to preserve:**
- a body whose lengths do not add up is discarded, and the server counts as one that gave no usable answer
- no invalid text reaches a caller, a log or a terminal
- a grant (PASS, PASS_ADD, PASS_REPL) or an accounting reply with invalid text is not used
- the connection of a reply with invalid text is closed, never pooled

**Behavior to change:**
- a refusal with invalid text is delivered as that refusal
- an ERROR status with invalid text is reported as an ERROR status

## Existing Mechanisms

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Bare refusal body | `internal/component/tacacs/client.go` + `sendToChosen` | On an obfuscation mismatch it clears the reply to its fixed part and writes a FAIL status | extends: the same shape, a fixed part that holds only a status, carries a refusal whose text was dropped |
| Status judgement | `internal/component/tacacs/client.go` + `validateReplyStatus` | Turns an ERROR status into `errServerFailure` | extends: it now also judges a reply whose text is invalid |
| Reject against unreachable | `internal/component/aaa/types.go` + `ChainAuthenticator.Authenticate` | Stops on a rejection, goes on after any other error | does not apply: it is right once the client delivers the refusal |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/aaa-tacacs.md` | Design decisions | `// Design:` header | "A server that fails to answer one login is marked down and skipped" | agrees | A refusal with invalid text is an answer, so it leaves the server up and returns a server that was down to use |
| `docs/architecture/aaa-tacacs.md` | Reject and unreachable are different, and the chain owns the difference | the design relies on it | "`aaa.ErrAuthRejected` stops the chain. Any other error tries the next backend." | agrees | The fix makes the refusal reach that rule |
| `docs/architecture/aaa-tacacs.md` | Own the wire code | the design changes the sentence beside it | "An ERROR status tries the next configured server; an explicit FAIL," | agrees | The page already says that an explicit FAIL, RESTART or FOLLOW cannot fall through to a backup decision; the fix makes it true for one with invalid text, and the page gains that sentence |
| `standards/rfc/full/rfc8907.txt` | 4.4 | the RFC the client follows | "MUST behave as if the server could not be connected to" | agrees | An ERROR status keeps that outcome, whatever its text holds |
| `docs/architecture/api/architecture.md` | Design decisions | anchor | "it keeps the line intact and places an inline" | agrees | Not touched: no config display |
| `docs/architecture/api/architecture.md` | Design decisions | anchor | "Everything on the bus is a participant named by its configuration path" | agrees | Not touched: no bus message |
| `docs/architecture/api/architecture.md` | Design decisions | anchor | "list written on a participant replaces the destinations its messages have by registration" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | anchor | "list limits who may address a participant" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | anchor | "A send and a receive allow-list of message names" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | anchor | "section compile into one filter per participant" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | anchor | "The bus does not arbitrate between participants" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | anchor | "One display shows every registered default beside what the operator wrote" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | anchor | "Keep allowing plaintext gNMI on loopback" | agrees | Not touched: no listener |
| `docs/architecture/api/architecture.md` | Design decisions | anchor | "REST, gRPC and gNMI give no access to a caller that did not log in" | agrees | A refused login stays refused on these surfaces too, which is what this row asks for |
| `docs/architecture/api/architecture.md` | Design decisions | anchor | "Route distribution that is not normal BGP distribution is controlled on the bus only" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | anchor | "goes to a destination peer on the direct rail" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | anchor | "The dissemination role graph is compiled once per input generation" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | anchor | "commits its recorded changes (delta against its starting configuration)" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` header | "The pipe wins: a command path names the subject and stops" | agrees | Not touched: the fix adds and changes no command, which holds for every row of this page below |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` header | "A pipe operation works on the answer of the command before it." | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` header | "When BGP graceful restart is enabled, reserve storage for its restart marker" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` header | "a record holding scalar keys beside a nested list renders its scalar key-value block above" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` header | "`show bgp peer` and `show bgp family` are retired into `show bgp`" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` header | "are declarative through configuration editing and `commit`" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` header | "The shell commands `ze interface up`, `down`, `mtu` and `mac` stay" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` header | "Each operational subject owns one rich, logically nested data tree." | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` header | "are standard pipe commands across subjects" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` header | "fits the terminal horizontally" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` header | "Identity-keyed maps no longer exist in `show bgp*` or anywhere in Ze." | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` header | "Carry both fields with distinct meanings on all five commands" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` header | "Uniform route payload shape and pipe lookup" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` header | "keys declares one default selector" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` header | "When the one word typed after a command names a view that command registers" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` header | "A word left over after a command's declared grammar" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` header | "the type of the key's value, and has its default key" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` header | "the value is a registered BGP address-family name only" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` header | "Before the first release Ze owes no backward compatibility to its own earlier command spellings." | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` header | "A command may not register a view" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` header | "A configured object whose name is the word of a child command" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` header | "The one word typed after `show bgp rib` is an IP form and only an IP form" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` header | "is pre-processing: it narrows the command's own data" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` header | "The BGP peers are their own subject, `show bgp peer`, singular as every command is" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` header | "`show bgp peer` answers the peer rows themselves, a list, not the overview record" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` header | "answers the BGP summary as the summary command of the other NOSes does" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` header | "the session state name when the session is not established, in lower case" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` header | "names the configured peer in `name`, not `peer`, as the peer rows do" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` header | "Every operational JSON key and every displayed CLI table heading is plain English" | agrees | Not touched: no operational answer changes |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` header | "On `show bgp peer`, the default key is `name`." | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` header | "we also want to be able to filter per the destination ip (ip)" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` header | "selects peers in remote AS 65001" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` header | "`name` selects a configured name only" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` header | "A named commit holds announcements through its own action" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | anchor | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | Not touched: no data plane, which holds for every VPP and firewall row of this page |
| `docs/architecture/core-design.md` | Design decisions | anchor | "A configuration that holds such a mismatch is refused at daemon start as well as at commit" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | anchor | "The VPP firewall verifier, not a YANG annotation, decides" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | anchor | "Every data-plane selector names the plane it programs" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | anchor | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | Not touched: no BGP, which holds for every BGP row of this page |
| `docs/architecture/core-design.md` | Design decisions | anchor | "Egress export chains configure next-hop rewriting through one underlying" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | anchor | "are BGP engine steps compiled into `policychain.Chain`" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | anchor | "use standard last-write-wins folding" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | anchor | "support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | anchor | "applies only to forwarded routes and preserves the originator-chosen next hop" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | anchor | "is published through one queryable implied-filter seam" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | anchor | "Ze always starts. The configuration of one service never makes `ze start` exit" | agrees | Not touched: the fix acts on a reply, never on the configuration or the start |
| `docs/architecture/core-design.md` | Design decisions | anchor | "is superseded for the start: ze starts, that feature stays off" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | anchor | "hold for the additional services only" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | anchor | "Each plugin registers its own implied entry in" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | anchor | "fails at boot, ze keeps only the management plane running" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | anchor | "Keep existing plugin failure handling." | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | anchor | "reaches the peers without the reactor lock" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | anchor | "The two reactor commands that write to a peer's session under the reactor lock" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | anchor | "An incomplete BGP peer definition, an undecodable peer family" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | anchor | "An accepted configuration commit retries every BGP neighbour" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | anchor | "are leaf-lists, so the config editor adds, removes and places one member at a time" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | anchor | "Table-0 MPLS ingress pushes flow through" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | anchor | "authorization profiles that `docs/guide/authorization.md` promises" | agrees | The profiles are unchanged; they decide a command only when no server gave a verdict |
| `docs/architecture/core-design.md` | Design decisions | anchor | "A BGP prefix-list entry may name an address group" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | anchor | "a second BGP session whose neighbor presents a router-id" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | anchor | "Ze never starts with a policy route" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | anchor | "stand with the earlier-configuration start path: a service that fails a post-parse check" | agrees | Not touched |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | `// Design:` header | "The token-position rule for operational commands stays unchanged." | agrees | Not touched: no command |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | `// Design:` header | "The BGP Egress Peer Engineering and link-state exporter configuration paths" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `// Design:` header | "we should use/store the hash of the yang we pre-compiled" | agrees | Not touched: the fix adds and changes no YANG node, which holds for every row of this page below |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `// Design:` header | "A fresh download generates the built-in YANG cache on its first build." | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `// Design:` header | "The interactive CLI and config editor follow shell key conventions" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `// Design:` header | "The settings a client gives feature X" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `// Design:` header | "Move them together with BGP BFD into BFD's compound-gated augment" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `// Design:` header | "BFD client grammar across BGP, OSPFv2/OSPFv3, and static routes" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `// Design:` header | "offers adoption when it opens" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `// Design:` header | "The adoption offer is by identity (account and origin)." | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `// Design:` header | "Adopting requires the `config set` permission" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `// Design:` header | "Only the sessions of the same user and the same origin are offered for adoption" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `// Design:` header | "The config editor's session verbs are verb first" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `// Design:` header | "The allow and deny source lists of a service are checked by the service itself" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `// Design:` header | "WireGuard, whose socket the kernel holds" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `// Design:` header | "is Ze's one named list of addresses and prefixes" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `// Design:` header | "Refuse the commit: a deny, drop or reject rule that names an empty address group" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `// Design:` header | "may stand alone in any address list and means nobody" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `// Design:` header | "A deny, drop or reject rule whose own address list is the literal" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `// Design:` header | "is superseded where it refuses a blocking rule naming a group that holds" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `// Design:` header | "Every named definition a config references by `@name` lives under `policy`" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `// Design:` header | "An address group names each source of its members by the form of its entries" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `// Design:` header | "A list may name a defined empty group alongside other members." | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `// Design:` header | "Keep `address-group` with `cidr`, `port-group` with `port`" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `// Design:` header | "A nonempty group with no address of the table’s family is refused" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `// Design:` header | "The longest matching prefix wins across service `allow-from` and `deny-from`." | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `// Design:` header | "Equal-length matches on both service lists deny access." | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `// Design:` header | "A management access change that would lock out the committing session" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `// Design:` header | "Protect the entire `policy` root against data-plane pruning at startup." | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `// Design:` header | "Investigate chained set lookups and XFRM marks" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `// Design:` header | "An address group has at most one membership source among" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `// Design:` header | "accepts HTTP and HTTPS without a scheme warning" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `// Design:` header | "modifier for the complement of membership" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `// Design:` header | "Refuse inversion on an empty placeholder or explicit `none`." | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `// Design:` header | "is narrowed under the Linux `nf_tables` limit" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `// Design:` header | "stay separate from unary `address-group` so BGP prefix-lists" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `// Design:` header | "as a 6th mutually exclusive firewall-augmented membership source" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `// Design:` header | "The two 2026-12-18 rows above are superseded where they add" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `// Design:` header | "When the same YANG structure or type is needed in two places" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `// Design:` header | "for the fixed MSS in firewall and policy routing rules" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `// Design:` header | "Every service that contacts a configured server states the source address of its packets" | agrees | Not touched: `spec-outbound-source-address-explicit.md` does it for TACACS+, in other functions of the same file |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `// Design:` header | "The source address of the row above is set on each server, not once for the service" | agrees | Not touched, as the row above |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `// Design:` header | "Ze has no built-in server." | agrees | Only configured servers are asked |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `// Design:` header | "An IPsec peer that Ze connects to follows the source address rule of a server" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `// Design:` header | "Completion lists the well-known public DNS servers" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `// Design:` header | "On a service that binds its own listeners" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `// Design:` header | "root protection row above stands with the earlier-configuration start path" | agrees | Not touched |

## Data Flow

### Entry Point
- The de-obfuscated body of a TACACS+ reply, in the client's pooled buffer

### Transformation Path
1. `TacacsClient.exchange` reads and de-obfuscates the body
2. `validateReplyBody` checks the lengths, reads the status, then checks the text
3. An ERROR status is answered as an ERROR; a refusal with invalid text is cut to a body that holds only its status; any other reply with invalid text is refused as today
4. The decoder reads that body, and the authenticator or the authorizer acts on the status

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Client to AAA chain | the reply status, then `aaa.ErrAuthRejected` | No |

### Changed-Wire Census

**Search evidence:** the bytes Ze sends do not change, and the format of a reply
does not change. The fix changes what the one reader does after it read a reply.
A search of `internal/component/tacacs` for `validateReplyBody` finds that reader
(`exchange`) and the three decoders that check the body again.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| TACACS+ reply body | writer | an operator's TACACS+ server; `le mock tacacs` in the functional tests | RFC 8907 Sections 5.2, 6.2 and 7.2 give the layout | preserved: the format is the RFC's |
| TACACS+ reply body | reader | `internal/component/tacacs/client.go` + `exchange` | calls `validateReplyBody`, then `validateReplyStatus` | changed: the status is judged before the text |
| TACACS+ reply body | reader | `internal/component/tacacs/authen.go` + `UnmarshalAuthenReply`, `internal/component/tacacs/author.go` + `UnmarshalAuthorResponse`, `internal/component/tacacs/acct.go` + `UnmarshalAcctReply` | each calls `validateReplyBody` on the body the client returned | preserved: a body cut to its status is valid for them |

### Integration Points
- `tacacsAuthenticator.AuthenticateWith` and `tacacsAuthorizer.authorize` act on the status they already know

## Risks & Assumptions

| ID | Assumption / Risk | Basis / Early signal | Validation / Mitigation | Status |
|----|-------------------|----------------------|-------------------------|--------|
| A-1 | A body whose lengths add up was de-obfuscated with the right secret | The sum check of RFC 8907 Section 4.5 is the RFC's own test for the secret | `TestRFC8907TrailingReplyBytesRejected` and the shared-secret case of `TestTacPlusNGInterop` stay green | unvalidated |
| R-1 | A corrupt reply that passes the sum check now refuses a login instead of trying the next server | a user refused with the new warning in the log | Refusing is the safe side, and an unknown status is still an error | open |
| R-2 | The user or the operator loses the server's message | the login fails with no reason shown | A warning names the server and says that the reply refused the request and that its message was dropped, with the byte position and never the text | open |

## Wiring Test

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| An SSH login against a server that refuses it with invalid text, with a local user of the same name and password | → | `TacacsClient.exchange` | `test/plugin/tacacs-refusal-invalid-text.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | An authentication reply with status FAIL, RESTART or FOLLOW whose message holds a control character, DEL or a non-ASCII byte | The login ends with `aaa.ErrAuthRejected`; no second server is asked and no other login method decides | A login refused by a clean reply ends the same way, and the ZeFS recovery account keeps its own path |
| AC-2 | An authorization reply with status FAIL or FOLLOW whose message, data or argument text is invalid | The command, or the session, is refused, also when the local profiles would permit it | A server that cannot be reached still lets the local profiles decide, because it gave no verdict |
| AC-3 | A reply with status ERROR and invalid text | It is handled as an ERROR status: the next server is asked, and the server counts as one that answers | The next login method still decides when every server answers ERROR (RFC 8907 Section 4.4) |
| AC-4 | A PASS, PASS_ADD, PASS_REPL or accounting SUCCESS reply with invalid text | It is not used, as today: the next server is asked | A grant with valid text is used, so logins work as before |
| AC-5 | A server that is down answers the background check with FAIL and invalid text | The server returns to use | A server whose reply does not decode with the configured key stays down |
| AC-6 | A refusal whose text was dropped | A warning names the server, says that it refused the request and that its message was dropped because it is not printable ASCII, and gives the fix; the message bytes appear nowhere | A refusal with valid text logs what it logs today |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestRefusalWithInvalidTextStaysARefusal` | AC-1 and AC-2 on the wire: each refusing status, each field that holds text, each kind of invalid byte, with a second server that would answer PASS and is never asked | |
| `TestErrorStatusWithInvalidTextUsesTheNextServer` | AC-3 | |
| `TestGrantWithInvalidTextIsNotUsed` | AC-4, for each granting status and for accounting | |
| `TestServerCheckAcceptsRefusalWithInvalidText` | AC-5 | |
| `TestDroppedRefusalTextIsLoggedWithoutItsBytes` | AC-6 | |

### Functional Tests (when operator-facing)
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `tacacs-refusal-invalid-text` | `test/plugin/tacacs-refusal-invalid-text.ci` | A user the server refuses with "Accès refusé" cannot log in with the local password of the same name | |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| `TestTacPlusNGInterop`, new case "refusal with a non-ASCII message" | `internal/component/tacacs` (build tag `docker`), server in `test/interop-tacacs` | tac_plus-ng | A command the server denies with a non-ASCII message is refused while the local fallback permits everything | |

## Subsystems changed
- `internal/component/tacacs` - the client judges the status of a reply before its text, and keeps a refusal whose text is invalid

The functional test also needs the TACACS+ mock server to send a chosen message
with a refusal, and a fixture that drives the login. Both are test code.

### Integration Checklist
- [ ] YANG, CLI grammar, completion, environment variables, metrics: N-A, the fix adds no configuration and no command
- [ ] Doctor: N-A for a new check, because the fix adds no runtime dependency and the condition is a property of one reply; the warning of AC-6 carries its own fix line

### Documentation Update Checklist
- [ ] `docs/architecture/aaa-tacacs.md`, "Own the wire code": what happens to a refusal with invalid text
- [ ] `docs/guide/tacacs.md`, "Replies that end the login": the same for an operator
- [ ] `standards/rfc/audit/rfc8907/RFC8907-3.7-2.json`: re-judged by an independent agent when a tagged unit changes

### Public Pages
| Surface | Page, or `none: <search run>` | What the fix makes wrong or missing |
|---------|-------------------------------|-------------------------------------|
| Feature declaration (`features/`) | `features/tacacs-aaa.md` | The new functional test joins the "Real-path tests" row |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/tacacs.md` | "Replies that end the login" does not say what a message in another character set does |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | none: no website page describes the text of a TACACS+ reply | - |
| Comparison (`docs/comparison.md`, `website/compare/`) | none: no comparison row covers it | - |
| Wiki, updated by the wiki sync (`grep -il "<subject>" ../wiki/*.md`) | the page that follows `docs/guide/tacacs.md` | follows the guide |

## Design presentation

### What changes
- A TACACS+ server that says no is obeyed even when its message holds characters that TACACS+ does not allow. Ze drops the message, keeps the refusal and writes a warning.

### Before and after
- **Before:** the server refuses `alice` with the message "Accès refusé". Ze logs `TACACS+ server unreachable`, asks the next server, then checks the local user list. If a local `alice` has that password, the login succeeds. A command denied with such a message runs if the local profile permits it.
- **After:** the same reply ends the login, and the command is refused. The log says that the server refused the request and that its message was dropped because it is not printable ASCII. Nothing changes in the configuration.

### Alternatives set aside
- Show the message with the invalid bytes replaced: RFC 8907 Section 3.7 says such text must exclude control characters, and Ze has no need of the text to obey the refusal.
- Accept a PASS whose message is invalid: it would grant access on a reply Ze refuses today, which this fix has no need to do.
- Change the AAA chain so that a malformed reply stops it: the chain could then lock every operator out when one server sends broken replies.

### Documents departed from
none

### Choices for Thomas
none

## Implementation Steps

1. **Phase: Fix and prove** -- write the failing unit tests and the failing functional test, change the client, add the interop case, update the two pages, then run the scoped tests and lint.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## RFC Documentation (Scope: protocol)

| RFC / section | Default configuration and required behavior | Explicit options / extensions to preserve | Tests of default behavior | Tests preserving options / extensions |
|---------------|---------------------------------------------|-------------------------------------------|---------------------------|---------------------------------------|
| RFC 8907 Section 3.7 | Any `tacacs server`: text that is not printable US-ASCII reaches no user; the section gives a receiver no outcome for the rest of the reply | none: no option changes it | `TestRFC8907NonPrintableTextRejected`, `TestRefusalWithInvalidTextStaysARefusal` | none |
| RFC 8907 Section 4.5 | Any `tacacs server`: a body whose lengths do not add up is discarded | none | `TestRFC8907TrailingReplyBytesRejected` | none |
| RFC 8907 Section 4.4 | Any `tacacs server`: ERROR is handled as a server that cannot be reached | `strict-fallback true` still refuses a command when no server gives a verdict | `TestErrorStatusWithInvalidTextUsesTheNextServer` | the existing `strict-fallback` tests |

## Checklist

- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Scoped verification run by main thread: `./le test unit pkg path internal/component/tacacs` and `./le go lint run scope "internal/component/tacacs"`
- [ ] Closure: append `plan/templates/TEMPLATE-CLOSURE.md`, complete `/ze-review` gate, land Commit A + Commit B (`remove plan/release/fixes/spec-tacacs-refusal-survives-invalid-text.md`)
