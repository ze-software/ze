# AAA Chain and TACACS+

Ze delegates authentication, command accounting and command authorization to a
central TACACS+ server (RFC 8907), behind a pluggable AAA chain. Local bcrypt
stays as the fallback backend.

<!-- source: internal/component/aaa/aaa.go -- Authenticator, Authorizer, Accountant, Default registry -->
<!-- source: internal/component/tacacs/client.go -- TACACS+ client -->
<!-- source: internal/component/tacacs/cli/main.go -- ze tacacs show reachability probe -->

## A registry, not a hardcoded chain

Each backend implements `Authenticator`, `Authorizer` or `Accountant` and its
`Build()` reads the YANG tree to return its contributions. The hub composes them
in priority order: RADIUS at 50 (`radius/aaa.go`), TACACS+ at 100
(`tacacs/register.go`), and local bcrypt at 200 (`authz/register.go`).
`internal/component/aaa/all` is a hand-written composition root (`all.go`
blank-imports `authz`, while the gated siblings `all_ze_radius.go` and
`all_ze_tacacs.go` add RADIUS and TACACS+). A later LDAP or OIDC backend is a
new package plus a blank import in `internal/component/aaa/all/`, with no change
to the SSH server, the dispatch hook or the bundle lifecycle.
<!-- source: internal/component/radius/aaa.go -- radiusBackend.Priority -->
<!-- source: internal/component/tacacs/register.go -- tacacsBackend.Priority -->
<!-- source: internal/component/authz/register.go -- localBackend.Priority -->

## Reject and unreachable are different, and the chain owns the difference

`aaa.ErrAuthRejected` stops the chain. Any other error tries the next backend.

Without that distinction, a wrong TACACS+ password falls through to the local
bcrypt hash. That is a security regression wearing the costume of a resilience
feature: the central server said no, and the box says yes.

A RADIUS PAP login whose password is longer than 128 octets, the most RFC 2865
Section 5.2 permits, is a rejection too, made before any server is asked. As an
infrastructure error it would let a long password skip RADIUS.
<!-- source: internal/component/radius/authenticator.go -- radiusAuthenticator.AuthenticateWith -->

So is a RADIUS answer with an attribute whose length its RFC does not allow: an
Access-Accept, for every `auth-method`, and an Access-Challenge of an EAP login.
RFC 2865 Section 5 allows Ze to treat such a packet as an Access-Reject or to
discard it. A discarded one would look like a silent server, and the login would
go to the next backend. Ze judges each attribute type it knows, also one the
operator login does not use, against one table of lengths that the
[subscriber login](l2tp/bng-1-radius-attributes.md) shares. Examples are an empty
Filter-Id, State or EAP-Message, and a Session-Timeout that is not four octets.
The refusal is raised under `doctor-radius-admin-attribute-invalid`. An
Access-Accept refused this way raises no `doctor-radius-admin-eap-mismatch`,
because that event says Ze followed the packet code.
<!-- source: internal/component/radius/attribute_length.go -- attributeLengths, InvalidAttributeLength -->
<!-- source: internal/component/radius/empty_attribute.go -- refusesAttributeLength -->
<!-- test: internal/component/radius/rfc2865_attribute_length_test.go TestAttributeOfAWrongLengthRejectsTheLogin -->
<!-- test: internal/component/radius/rfc2865_empty_attribute_test.go TestEmptyFilterIDRejectsTheLogin -->
<!-- test: internal/component/radius/rfc2865_empty_attribute_test.go TestEmptyStateRejectsTheEAPLogin -->

The ZeFS super-admin uses the separately assigned reserved recovery profile.
On web login, only a successful local result carrying that profile can override
a central rejection. Ordinary configuration users cannot use the web fallback
to bypass it; an unavailable backend still permits local authentication.

After a backend authenticates a credential, `resultAuthorizingAuthenticator`
(`WithProfileAuthorizer`) runs `aaa.CheckLoginService` against the published
accepted login-service sets. A refusal logs once, increments
`ze_aaa_login_service_refused_total{service}`, and returns terminal
`aaa.ErrAuthRejected`. That terminal error stops the chain and stops the web
fallback from admitting a non-recovery account. Only a local result carrying
`ReservedRecoveryProfile` bypasses the login-service check.
<!-- source: internal/component/aaa/login_profiles.go -- resultAuthorizingAuthenticator.Authenticate, CheckLoginService, CheckLoginSet -->
<!-- source: cmd/ze/hub/aaa_lifecycle.go -- liveAAABundleAuthenticator.Authenticate -->

## Server order while a server is silent

A login holds a slot of its client's refused-login limit until the chain answers,
so the wait for a silent server also decides how many logins one address can make
(`docs/architecture/api/architecture.md`, "REST and gRPC authentication flow").

A server that does not answer is therefore marked down, for RADIUS and TACACS+
alike, with nothing to configure. `aaa.ServerMonitor` holds the state, one
monitor for each client, and `aaa.OrderServers` applies it to a request. Every
server starts up, so a reload that replaces the client starts with none down.
<!-- source: internal/component/aaa/server_monitor.go -- ServerMonitor, NewServerMonitor, OrderServers -->

The first request that a server leaves without an answer marks it down. That
request paid the wait: by default 21 seconds for a RADIUS server and 5 seconds
for a TACACS+ server. An answer that denies the login leaves the server up.

| What the server did | RADIUS | TACACS+ |
|---------------------|--------|---------|
| No answer | down | down |
| It refused the connection | not applicable to UDP | down |
| A valid answer, a rejection (including one whose display text is not printable ASCII) or a TACACS+ ERROR included | up | up |
| Only answers with no Message-Authenticator, which Ze discards | down | not applicable |
| Only answers whose attributes do not decode, which Ze discards (or a TACACS+ grant with invalid display text) | down, with a cause that says the answers are malformed | unchanged: the exchange ends at once |
| An answer under another shared secret | down: Ze cannot tell it from a forged one, so it waits for a better one | unchanged: the exchange ends at once |

<!-- source: internal/component/radius/silent_server.go -- Client.noteResult, downCause -->
<!-- source: internal/component/tacacs/server_down.go -- TacacsClient.noteExchange, downCause -->

The monitor ignores a request that got no answer when the server answered
another one after that request started. The server is there, and only that
request was left unanswered.
<!-- source: internal/component/aaa/server_monitor.go -- ServerMonitor.NoteUnanswered -->

For RADIUS, a temporary UDP send failure that leaves the socket ready and
accepts no bytes costs one try. The client waits only if another try remains.
It starts the wait for an answer on the first successful send. Under the same
lock it registers the request so the reader can match a reply. If a later
send fails, the reader can still match a late answer during the retry wait.
<!-- source: internal/component/radius/client_write.go -- Client.sendRequest, transientSendFailure -->
<!-- source: internal/component/radius/client.go -- Client.exchange, Client.publishWaiterLocked, Client.dispatchResponse -->

If the login deadline expires, Ze marks the RADIUS server down only after it
has waited for an answer for the configured `timeout` or 10 seconds, whichever
is shorter. Time spent retrying before the first successful send does not
count. A hostname whose DNS lookup times out still counts as no answer.
<!-- source: internal/component/radius/silent_server.go -- silentWait, Client.requestEnded, Client.lookupFailed -->

**What a request asks.** `ChainAuthenticator` walks the login methods twice, with
the two choices of `aaa.LoginRounds`. The first round asks no server that is
down. The second round goes to the backends that left a server out, and asks
only the servers the first round did not ask, so a login never waits for one
server twice. The two rounds share the RADIUS time budget. The second round runs
only when no method judged the login. A local user list with no user on it is not
another method: its refusal stands only when the servers give nothing. The
super-admin that `ze init` creates is a user on that list.
<!-- source: internal/component/aaa/types.go -- ChainAuthenticator.Authenticate -->
<!-- source: internal/component/aaa/server_choice.go -- LoginRounds, ServerChoice, UserListAuthenticator, judgesLogins -->
<!-- source: cmd/ze/hub/main_servers.go -- liveLocalUsers -->

- A TACACS+ command authorization leaves out the servers that are down, because
  the local profiles can decide. With `strict-fallback true` they cannot, so it
  asks the servers that are down too.
- A RADIUS request that carries a State attribute goes only to the server that
  issued it (RFC 2865 section 5.24), even while that server is down.
- An accounting record is owed whatever the state is. RADIUS accounting follows
  the configured order and changes no state. TACACS+ accounting asks the servers
  that are down last.
- The subscriber client has no other method, so it asks the servers that are up
  first and still asks the others.
- `sendReceive` runs one exchange at a time for each TACACS+ server. A request
  that waited its turn while the server failed the request in front does not ask
  it again, so logins that overlap do not wait one after the other.
<!-- source: internal/component/tacacs/authorizer.go -- TacacsAuthorizer.serverChoice -->
<!-- source: internal/component/radius/silent_server.go -- Client.route -->
<!-- source: internal/component/tacacs/client.go -- TacacsClient.sendToServers, TacacsClient.sendReceive -->

**How a server returns.** One worker for each server checks it when it goes down,
then every 30 seconds until it answers, and does nothing while it is up. The
first check matters when a healthy server leaves one login unanswered, for
example a name whose realm its proxy cannot reach: the server is back after one
round trip. The check is a login as the user `ze-server-check` with a random
password. Any valid answer returns the server to use, a rejection included. An
answer to a real request does the same. A TACACS+ check opens its own connection,
so no login waits for a check. `Close` ends the workers and waits for them.

A reload that replaces the AAA bundle calls `Bundle.Retire` at once, which stops
the checks of the old servers and clears their warnings. The old client still
sends the STOP records it owes, and `Close` follows the last one.
<!-- source: internal/component/aaa/types.go -- Bundle.Retire -->
<!-- source: cmd/ze/hub/aaa_lifecycle.go -- closeRetiredAAABundle -->
<!-- source: internal/component/aaa/server_monitor.go -- ServerCheckInterval, ServerMonitor.watch -->
<!-- source: internal/component/radius/silent_server.go -- Client.checkServer -->
<!-- source: internal/component/tacacs/server_down.go -- TacacsClient.checkServer -->

RFC 2865 section 2.6 says of test requests that show whether a server is alive:
"This practice is strongly discouraged, since it adds to load and harms
scalability without providing any additional useful information." Ze departs from
that advice in one case only: it sends a test request to a server that already
failed to answer. A server that answers never gets one.
<!-- source: standards/rfc/full/rfc2865.txt -- Section 2.6 -->

**What an operator sees.** A server that goes down is a warning in the log, with
its cause, and one that returns is an Info line. `show aaa servers` lists every
server with its state and the cause of the last failure: no answer, a refused
connection, malformed answers, or answers that do not pass verification, with the
shared secret and the Message-Authenticator setting to check. While a server is down, the report
`doctor-aaa-server-down` is active with the same cause.
<!-- source: internal/component/aaa/server_states.go -- ServerStates, CodeAAAServerDown -->
<!-- source: internal/plugins/aaa-cmd/yang/ze-aaa-cmd.yang -- show aaa servers -->
<!-- source: internal/component/aaa/cmd/show.go -- handleShowAAAServers -->

## A backend that will not BUILD is dropped, and the chain carries on

The section above is about a backend that ANSWERS. This one is about a backend
that never starts. A TACACS+ server declared with no shared secret is one case,
and any error out of `Build` is another.

`Build` DROPS such a backend, logs it at ERROR, and composes the chain from what
is left. Individual backends also degrade rather than abort when their own
configuration or client initialization fails (for example, `radiusBackend.Build`
logs the error and returns an empty contribution so TACACS+ and local logins
stay reachable instead of locking operators out of SSH).
<!-- source: internal/component/radius/aaa.go -- radiusBackend.Build -->

It used to return on the first error instead. That took the LOCAL backend down
with the broken one, because local sits at priority 200 and was never reached. A
keyless TACACS+ server left the daemon with no authenticator at all.

So the rule an operator needs is the chain's own, and the section above states
it. A user who exists in both places is asked of the remote backend first. The
local account answers only where the remote one failed to ANSWER. A reject is an
answer.

| What broke | Who authenticates | Who authorizes |
|------------|-------------------|----------------|
| A backend will not build | the backends that did, in priority order | the first authorizer they contributed, which is the local RBAC store where local built |
| Every backend will not build | nobody. There is no bundle, and ssh is not started | nothing, and no session exists to ask |

That second row is what "no user, no login" means. A listener that can
authenticate nobody is a port rather than a service, so `infraSetup` does not
start one. `liveAAABundleAuthorizer` refuses every command for the same reason:
no bundle means no policy was ever installed to consult.

**A reload refuses rather than dropping anything.** `ze config commit` rebuilds
the chain, and `Build` returns the dropped backend's error beside the composed
bundle. The reload path treats that error as a refusal and keeps the running
chain, while boot logs it and runs with what composed. One build, two callers,
two answers.

That refusal holds only while a bundle is already installed. After a boot whose
build dropped every backend the slot is nil, the rebuild is skipped, and a
corrected config needs a restart.

`ze doctor` names the risk before any of this happens. `doctor-aaa-no-local-fallback`
warns when a remote backend is configured and no `system.authentication.user`
is, because the chain's fallback is an ACCOUNT and that config declares none.
`doctor-aaa-all-accounts-excluded` warns when every configured account is
excluded from every login service registered in this build. The warning covers
local users and remote AAA mappings and names a `set` command to restore access.

<!-- source: internal/component/aaa/doctor.go -- checkAAALocalFallback, checkAAAAllAccountsExcluded -->
<!-- source: internal/component/aaa/register_doctor_codes.go -- doctorDiagnosticCodes -->
<!-- source: internal/component/aaa/types.go -- backendRegistry.Build, which drops and composes -->
<!-- source: cmd/ze/hub/infra_setup.go -- the ssh build condition -->
<!-- source: cmd/ze/hub/aaa_lifecycle.go -- liveAAABundleAuthorizer -->
<!-- source: cmd/ze/hub/main_reload.go -- the reload refusal -->

## An unmapped privilege level is a denial

A successful PAP reply is followed by a session authorization request carrying
`service=shell` and an empty `cmd`. Its `priv-lvl` argument selects the configured
`tacacs-profile` entries. Authentication reply data never supplies privileges.
A level with no mapped profiles is denied, including level zero. An absent
`priv-lvl` uses level one; a mandatory malformed or oversized value denies login.

Each `tacacs-profile` entry can also set an optional `login-service` leafref
(`ExtractedConfig.PrivLvlLoginSet`). `tacacsAuthenticator.handlePass` copies
that set name onto `AuthResult.LoginSet` so `aaa.CheckLoginService` enforces
door restrictions locally after the TACACS+ reply with no wire packet changes.
<!-- source: internal/component/tacacs/yang/ze-tacacs-conf.yang -- system.authentication.tacacs-profile.login-service -->
<!-- source: internal/component/tacacs/config.go -- ExtractedConfig.PrivLvlLoginSet -->
<!-- source: internal/component/tacacs/authenticator.go -- tacacsAuthenticator.handlePass -->
<!-- source: internal/component/aaa/types.go -- AuthResult.LoginSet -->

## Own the wire code

The TACACS+ implementation is native. `nwaples/tacplus` is unmaintained and has
known buffer-allocation defects, and `facebookincubator/tacquito` is
server-focused. RFC 8907 is a 12-byte header, an MD5 pseudo-pad XOR and three
message types, so ze owns it and follows ze naming.

<!-- source: internal/component/tacacs/packet.go -- PacketHeader, Encrypt, UnmarshalPacket -->
<!-- source: internal/component/tacacs/authen.go -- authentication exchange -->
<!-- source: internal/component/tacacs/author.go -- authorization exchange -->
<!-- source: internal/component/tacacs/acct.go -- accounting exchange -->

Single-connect (RFC 8907 section 4.3) keeps a per-server connection pool under
a mutex. The first packet on a fresh TCP connection sets the single-connect
flag (0x04). The connection is pooled only when the server echoes the flag on
its reply. A dead pooled connection is evicted on a read or write error and the
caller retries once.

The receive path checks that the decrypted component lengths consume the entire
body before it retains a connection. Trailing bytes, truncated fields and invalid
display text close that connection. Unknown header flag bits are ignored, while
an unexpected unencrypted flag closes the connection and returns a terminal
denial. An ERROR status tries the next configured server; an explicit FAIL,
RESTART or FOLLOW cannot fall through to a backup decision.

When a reply's component lengths consume the decrypted body (RFC 8907 Section
4.5) and only its display text fails the printable US-ASCII check (Section 3.7),
the client judges its status before discarding the text:

- An explicit refusal (authentication FAIL, RESTART or FOLLOW; authorization
  FAIL or FOLLOW) is still delivered as that refusal with its text cleared,
  leaving the server marked up (and returning a down server to use). Ze logs a
  warning under `doctor-tacacs-reply-invalid-text` naming the server, the byte
  position and the fix, without logging the invalid bytes.
- An ERROR status stays an ERROR: the next server is tried and the server counts
  as having answered (Section 4.4).
- An authorization grant (PASS_ADD or PASS_REPL) is checked against the caller's
  argument and privilege-level policy first (Sections 6.1 and 10.5.4). A grant
  Ze could not apply is refused as FAIL with its own warning under
  `doctor-tacacs-reply-invalid-text` (never saying the server refused and never
  logging the invalid bytes), leaving server up/down state unchanged.
- An authentication PASS, an accounting SUCCESS, or an authorization grant whose
  arguments Ze could apply is not used when its text is invalid: the next server
  is asked and server up/down state stays unchanged.
- In every invalid-text case the connection is closed and evicted from the
  single-connect pool so the next request dials again.
<!-- source: internal/component/tacacs/reply.go -- validateReplyBody, replyTextError, isRefusalStatus -->
<!-- source: internal/component/tacacs/client.go -- exchange, sendToChosen, handleInvalidTextReply -->
<!-- source: internal/component/tacacs/server_down.go -- noteExchange, checkServer -->
<!-- source: internal/component/tacacs/register_doctor_codes.go -- codeTACACSReplyInvalidText -->

`trySend` closes and evicts its connection with one deferred call unless the
exchange settled it (kept in the pool, promoted to it, or closed as
non-reusable), so an error return and a panic's unwind both leave no
connection mid-stream in the pool (RFC 8907 section 4.4).
<!-- source: internal/component/tacacs/client.go -- trySend, closeAndEvict -->

A Ze defect met during a request costs that request only. Each request runs on
its caller, so `Authenticate`, `SendAuthorization` and `SendAccounting` each
defer the `tacacs` guard's task `request`. A contained panic is logged, counted in
`ze_task_panics_total{component="tacacs",task="request"}` and crash-recorded,
and the request answers the `*taskguard.Panic` as its error. Every caller
treats an error as an unreachable server, as RFC 8907 section 5.4.3 has a
host in unrecoverable error treated, so the AAA chain moves to its next
backend. The per-server mutex and the wire buffer are released by `defer`.
A server check runs on a worker of `aaa.ServerMonitor`, whose own guard counts a
panic in `ze_task_panics_total{component="aaa",task="server-check"}`. The server
then stays down until a later check.
<!-- source: internal/component/tacacs/panic_guard.go -- requestTask, containRequest, bindTacacsMetrics -->
<!-- source: internal/component/aaa/server_monitor.go -- checkTask, ServerMonitor.check -->

Usernames use the RFC 8265 UsernameCasePreserved profile: width mapping and NFC
normalization preserve case, and disallowed Unicode or invalid bidirectional
text is refused. Other text fields, including PAP passwords, use printable
US-ASCII. Authentication reply data remains binary. Reply fields own their
storage, and the client clears wire scratch before returning it to the pool.

Synthetic dispatch actors stay in AAA's NUL-prefixed local namespace. Two of them
carry the command of an operator and reach the server: the shared-API actor, for
authorization and accounting, and the fleet-relay actor, whose command the granted
local profile judges and which is accounted. The wire codec represents them as
`~ze~r:<base64url(raw identity bytes)>`, without padding. Human usernames first
undergo PRECIS preparation; a resulting name beginning `~ze~` becomes
`~ze~u:<base64url(prepared username bytes)>` in PAP, AUTHOR and ACCT. These
disjoint encodings prevent a printable lookalike, including a width-mapped one,
from becoming a synthetic actor. No wire value grants local reserved authority.
Unknown reserved names and NUL-prefixed authentication inputs remain invalid.
The encoded username must fit 255 bytes: at most 186 input bytes fit either
encoded branch. Longer identities are refused, never hashed or shortened.
Local authorization and unreachable-server fallback still receive the original
local identity.
<!-- source: internal/component/tacacs/text.go -- prepareWireUsername -->

The other synthetic actors have no operator behind them: each bus participant
(`aaa.ReservedInternalPluginPrefix`, one with an empty endpoint name included) and
the internal RPC caller (`aaa.ReservedInternalRPCIdentity`), under which the route
updates of a plugin run. `aaa.IsInternalCaller` names them, and nothing about their
commands goes to a server. `tacacsAuthorizer.authorize`, the one road of the three
entry points, answers with the local authorizer, whatever `strict-fallback` says and
whether a server is up or down. The local authorizer is always there: the hub gives
`liveLocalAuthorizer` to each bundle. It judges a plugin by the command profile that
its bus rules compile to, also on a router with no operator policy, and refuses an
empty endpoint name.

A plugin session that a person opened over SSH (`ze bgp plugin cli`) is no such actor.
Its commands and route updates carry the login name, so the server judges and records
them like any other command of that person
(`docs/architecture/api/process-protocol.md`, "Whose rights an ad-hoc session has").
The line that opens it, `plugin protocol`, is a stream: its START is sent before the
judgment and its STOP when the session ends. An operation that such a session may not use
is refused with no request to the server, and leaves a START and a STOP for `plugin
protocol <operation>`.
<!-- source: internal/component/plugin/server/operator_session.go -- identifyCommand, accountAdHocSession, accountRefusedRequest -->
<!-- source: internal/component/aaa/reserved.go -- IsInternalCaller -->
<!-- source: internal/component/tacacs/authorizer.go -- tacacsAuthorizer.authorize -->
<!-- source: internal/component/authz/authz.go -- authorizePluginIdentity -->
<!-- source: cmd/ze/hub/infra_setup.go -- buildAAABundle -->
<!-- test: internal/component/tacacs/internal_caller_test.go TestInternalCallerIsJudgedLocallyAlone, TestOperatorCallersAreStillJudgedByTheServer -->

## Authorization arguments are enforced

Command authorization uses `service=shell`, `cmd` and ordered `cmd-arg` values.
PASS_ADD retains the request arguments and applies the response; PASS_REPL
replaces them. The dispatcher executes the original command, so a response
that removes, reorders or changes that command's arguments is denied.

A line typed with a pipe chain is authorized as the dispatcher reads it: after
the command's own arguments, the `cmd-arg` values carry each operation of the
chain as a `|` value, the operation's name and its argument words, so a
per-command policy on the server sees `show rib bgp | received | count`, not
`show rib bgp`. The tokens come from the dispatcher's scan of the line, so a
backslash in the chain (`| match a\b`) stays one literal word. They are for
authorization only: the handler's arguments never hold a chain token, and the
local fallback judges the same tokens.
<!-- source: internal/component/plugin/dispatch/command.go -- isAuthorized -->

The server also reads a line without its network instance, and the words of the
command in Ze's own letters. Both are described below. Beside these two, the line as
read differs from the line as typed in these ways. On a command
whose usage shows a mandatory `<selector>`, the selector arrives in that place
with no keyword, however it was typed: `clear bgp rib in selector 192.0.2.9` and
`clear 192.0.2.9 bgp rib in` both arrive as `clear bgp rib in 192.0.2.9`, and
`request peer pause 192.0.2.9` as `request peer 192.0.2.9 pause`. Any other mandatory
value that a word of the command names arrives behind that word: `update fleet
divergence name adopt edge-01 version <v>` arrives as `update fleet divergence name
edge-01 adopt version <v>`. The value of a declared `| limit` key arrives in the
canonical spelling of its kind. A word that the
command's default selector takes arrives as its pipe stage (`show l2tp session
7` as `show l2tp session | limit id 7`). On a command open to protocol
providers, the word that selects a protocol arrives as `| limit protocol <p>`,
and that stage comes first among the `| limit` stages, so `show rib bgp |
limit family ipv4/unicast` and `show rib | limit family ipv4/unicast | limit
protocol bgp` reach the server as the same sequence. The line is then
forwarded to the provider's hidden command, which is not authorized again, and
an operator who types that hidden command is refused.
<!-- source: internal/component/command/dispatch_line.go -- readDispatchLine, DispatchLine.TypedTokens -->
<!-- source: internal/component/plugin/dispatch/provider_forward.go -- forwardToProvider, hiddenProviderRefusal -->
<!-- source: internal/component/plugin/dispatch/selector_keyword.go -- placeSelector, placePathValues -->
<!-- source: internal/component/command/tail_judgment.go -- judgeDeclaredLimits -->
<!-- source: internal/component/tacacs/authorizer.go -- AuthorizeCommandArgs, fallbackArgs -->

A builtin registration that marks its `ze:rest-of-line` leaf as an inner
operational command line (`ArgumentCommandLine`) sends the inner words and pipe
stages to the authorizer in the same list whether the operator wrote them in
quotes or unquoted, on both a run and a Tab completion. An unparseable inner
line on a run is refused with the invocation grammar's error before any
authorizer is asked. On a Tab, completed inner words and complete stages before
the unfinished word are authorized in the same way, refusing the request before
the completer runs while leaving the handler's arguments, accounting, and audit
records in the typed form.
<!-- source: internal/component/plugin/dispatch/command.go -- ExpandCommandLineAuthzWords, IsAuthorized, IsAuthorizedCommandArgs, IsAuthorizedExplicit -->
<!-- source: internal/component/command/dispatch_line.go -- ScanInvocationAuthzTokens, IncompleteInvocationWord -->
<!-- source: internal/component/plugin/server/system.go -- handleArgComplete -->

The words that name the command arrive as Ze spells them, whatever letters the
operator typed. Ze runs `REQUEST peer Edge1 PAUSE` as it runs the lower-case
line, and the server receives `request peer Edge1 pause` for both, so a rule that
compares letters exactly sees one command. RFC 8907 Section 8.2 says of `cmd`:
"This indicates the command name of the command that is to be run." Every route
keeps this: a one-shot line, a monitor stream and argument completion. The local
authorizer reads a command that one plugin runs on another in the same way.

A line for one network instance is judged twice. The server, and every other
authorizer, first judges the bare command: `show network instance red rib` reaches the
server as `show rib`, once. That answer decides the right. The authorizer that allowed
it is then asked for a second look at the full line (`aaa.FullLineDenier`), which reads
the user's local profiles alone and can only refuse. So with TACACS+ authorization on,
the local profiles are more than the fallback for this form. A `deny` entry that also
matches the bare command is skipped, because the first look judged it. An `allow` entry
for the full line ends the look, and a profile default is not read. A login with no local
profile has no second look. An authorizer that does not implement `FullLineDenier`
refuses the form, so a new wrapper cannot drop an entry without a sign.
The class limit on the commands a hub runs on a device is such a wrapper: it judges
the bare command and hands the second look to the granted profile
([fleet-config.md](fleet-config.md#what-a-device-lets-its-hub-run)).
<!-- source: internal/component/managed/relay_authorizer.go -- relayAuthorizer.DeniesFullLine -->
<!-- source: internal/component/aaa/full_line.go -- FullLineDenier, DeniesFullLine -->
<!-- source: internal/component/tacacs/full_line.go -- tacacsAuthorizer.DeniesFullLine -->
<!-- source: cmd/ze/hub/aaa_full_line.go -- the second look of each live authorizer -->
<!-- test: cmd/ze/hub/aaa_full_line_test.go TestInstanceDenyThroughEachAuthorizer -->

Accounting differs from authorization here: the START and STOP records, and the audit
log, have the full line with the instance, because that is the command entered.

Every other word arrives in the letters typed. That is right for a value, such as
the peer name `Edge1`. It also holds for the keyword of an argument (`FAMILY` in
`clear bgp rib out * FAMILY ipv4/unicast`) and for the name and the key of a pipe
operation the command declares (`| LIMIT FAMILY`), which Ze reads without regard
to case. A server rule on such a word must match every case of it. The local
fallback ignores case.
<!-- source: internal/component/command/tail_judgment.go -- spellCommandWords -->
<!-- source: internal/component/plugin/dispatch/command.go -- commandSpelling -->
<!-- test: internal/component/plugin/server/command_spelling_test.go TestAuthorizerReadsTheCommandAsSpelled -->

Command values use Go quoted-string escapes without surrounding quotes:
`café` becomes `caf\u00e9`, and literal backslashes are doubled. Ordinary
printable text without quotes or backslashes is unchanged. The encoding is
lossless; execution and local fallback use the original arguments. An
authorization request that cannot fit the wire limits is denied, never shortened.
The server's command policy must interpret this display encoding consistently.
<!-- source: internal/component/tacacs/command_text.go -- asciiCommandValue -->

Ze rejects mandatory attributes it cannot enforce, including session timeouts,
ACL assignment and privilege changes on an individual command. Unsupported
optional attributes may be ignored. Session authorization additionally supports
decimal `priv-lvl` values from zero through fifteen. Servers must use this
dictionary consistently; a PASS status alone cannot grant an unsupported policy.

## Accounting hangs off one dispatch point

Every dispatched command, from SSH exec, the interactive TUI, the local CLI and
the API, is accounted before lookup and authorization. Denied and unknown
commands therefore produce records as well. Streaming entry points use the
same accounting hook and retain the STOP callback until the stream finishes.
Accounting failures are logged and never refuse command execution; a full queue
waits for capacity instead of discarding commands.

The dispatcher reports every command to the accountant, and `TacacsAccountant` leaves
out those of an `aaa.IsInternalCaller`. RFC 8907 Section 8.3 asks for a record "for
every command entered", and nobody entered a command that one plugin sends to another.
Such a command is not counted in `dropped-records`. Likewise, internal per-device
`Dispatcher.IsAuthorized` checks made by `request fleet tool id <tool> run` and
its retry path (`authorizeLineForRetry`) do not call `BeginAccounting`, because
only the top-level tool or retry command was entered by the operator. The tool command caps targets at 200 unique devices (passed as one argument or a
quoted space-separated list) so per-device `request fleet command device <dev> run "<cmd>"`
checks complete within `DefaultHandlerTimeout` (60s = 300ms per device budget)
while fitting TACACS+ RFC 8907's 255-argument wire budget.
<!-- source: internal/component/tacacs/accounting.go -- TacacsAccountant.commandStart, TacacsAccountant.commandStop -->
<!-- test: internal/component/tacacs/internal_caller_test.go TestInternalCallerLeavesNoAccountingRecord -->

Accounting receives the redacted display tokens from dispatch: the line as
read (the line as typed when the dispatcher refused it while reading it), pipe
chain included, because the chain is part of the command entered
(RFC 8907 Section 8.3). It is the line that authorization judged, except for a
line for one network instance: the records keep the instance, and the server judged
the bare command ("Authorization arguments are enforced", above). Each operation of the chain follows the command as a
`|` token, its name and its argument words. After ASCII
escaping, each AV is at most 255 bytes and each request has at most 255 AVs.
An oversized display carries `ze-command-truncated=1` and
`ze-command-sha256=<hex digest>` before the service/command arguments. The
digest covers the complete redacted AV sequence, each preceded by its unsigned
64-bit big-endian byte length. Long fields end with `...` at an escape boundary;
excess arguments are omitted. This is explicitly a bounded display, not a
reconstructable full command, and its digest never includes the redacted secrets.
Both START and STOP use the same task ID and display digest. The original command
still reaches execution; this accounting-only bound never approves lossy policy.
<!-- source: internal/component/tacacs/command_text.go -- accountingArguments -->
<!-- source: internal/component/plugin/dispatch/command.go -- Dispatch -->

<!-- source: internal/component/plugin/dispatch/command.go -- accountant hook in Dispatcher -->

Boot builds the AAA bundle once. A later BGP infrastructure hook reuses the same
bundle, so an open session and its accounting pair keep live backends. Daemon
shutdown closes the bundle and drains accepted accounting records.

A config reload builds a replacement and swaps it in. It has to: the local
backend re-reads the accepted credentials on every login. And a RADIUS or
TACACS+ client holds the address, the shared secret and the timeout it was
constructed with. The replacement is built while the reload can still fail, and
it is installed at the same acceptance point that publishes the new credentials.
A reload that fails after that build closes the replacement, so its socket and
its accounting worker do not leak. Outstanding commands retain their original
accountant through STOP; retirement closes that bundle after its last command
finishes. Task identifiers remain unique across configuration generations.

Every management surface reads the installed bundle on each call. SSH password
results bind their login-resolved profile names to `liveAAABundleAuthorizer`,
so an existing session's next command uses the newly configured TACACS+ server.
New logins use `liveAAABundleAuthenticator` and the replacement shared secret.
<!-- source: cmd/ze/hub/infra_setup.go -- boot-owned AAA bundle reuse -->
<!-- source: cmd/ze/hub/main_reload.go -- candidate bundle build and acceptance-point swap -->
<!-- source: cmd/ze/hub/aaa_lifecycle.go -- claimAAABundleBoot, swapAAABundle, closeAAABundle -->

## System schema ownership

`ze-system-conf` defines the shared `system` container. `ze-authz-conf` adds
`authentication` and `authorization` under it. The TACACS+ and RADIUS modules
add their settings under `/sys:system/authz:authentication`. Their absolute
references to authorization entries use the `sys` prefix for `system` and the
`authz` prefix for the authorization subtree.
<!-- source: internal/component/config/system/yang/ze-system-conf.yang -- system -->
<!-- source: internal/component/authz/yang/ze-authz-conf.yang -- system augment -->
<!-- source: internal/component/tacacs/yang/ze-tacacs-conf.yang -- authentication augment and authorization leafrefs -->
<!-- source: internal/component/radius/yang/ze-radius-conf.yang -- authentication augment and login-service leafref -->

## The schema merge defect this work uncovered

The original schema loader merged the top level only. When two modules
declared `system.authentication`, TACACS+ could lose its nested settings.
Recursive merging preserved those settings until the modules moved to
augments. The schema now gives each node one owner and refuses a second
root definition during assembly or an external plugin join.

<!-- source: internal/component/config/yang/root_ownership.go -- RefuseRedefinedRoots, refuseRedefinedRoots -->
<!-- source: internal/component/config/schema.go -- Define -->

## Assert on the SSH log, not the component log

The daemon log level defaults to WARN, and the TACACS+ authenticator logs its
success at Info in the `daemon.startup` subsystem. The SSH-side line
`SSH auth success ... source=tacacs profiles=[...]` is in the `ssh` subsystem
and is on by default, so it is the robust wiring assertion for a functional
test and it carries the mapped profiles as proof of the priv-lvl mapping.

<!-- source: internal/component/ssh/ssh.go -- SSH auth success log -->

## Config surface constraints

- The leaves are `type boolean default false`, not presence-only `type empty`.
  The ze config parser expects a value for a leaf, so a presence leaf would
  need a parser change to ship this feature. The boolean form also keeps the
  verb explicit: `set ... accounting true`.
- The probe carries no rendering flag (`ai/rules/cli.md`). `ze tacacs show
  <config>` prints the rows in the configured default format and adds the
  reachability verdict as its exit code. No daemon is needed: the probe reads
  the config file and dials from the operator's own process.
- Active duplicate server addresses are rejected by the configuration parser.
  Each address is the YANG list key.

Shared-secret fields are redacted in diagnostic rendering, structured logs and
JSON output. The configuration's `$9$` representation is reversible obfuscation,
so the configuration file needs the same access protection as credentials.
`ze doctor` warns about keys shorter than sixteen characters. Keys of at least
thirty-two characters are supported without truncation.

RFC 8907 section 10.5 requires a deployment with transport privacy, integrity and
separation from other traffic. MD5 body obfuscation supplies none of those
guarantees; a reachable server or configured source address does not establish
that the deployment meets them.

## Design decisions

| Decision | It forbids | Source | Date |
|----------|------------|--------|------|
| A RADIUS or TACACS+ server that stops answering is handled as Nokia SR OS handles it, with nothing to configure. A server that fails to answer one login is marked down and skipped, Ze checks it in the background every 30 seconds, and a valid answer returns it to use at once. When every server is down, a login goes straight to the next login method, and the servers are still tried when there is no other method. Ze logs each change, and a `show` command lists the servers that are down. Thomas said of that proposal: "Okay, copy Nokia and document it. Yes, for both radius and T+." | Asking a server known to be down before each login; a setting that must be turned on to get this; a memory of silent servers for one protocol only; a login that waits for servers known to be down while another method can judge it | plan/records/ruling-no-unauthenticated-api-and-aaa-failover.md | 2026-12-22 |
| Nothing goes to a TACACS+ server for a command that no operator gave: neither an authorization request nor an accounting record. Ze judges the commands of its own plugins and of its internal caller by the bus rules. Asked "Shall I change Ze so that it no longer asks the TACACS+ server about commands sent by its own plugins?", Thomas answered: "yes, nothing should go to tacacs in that case, it is for human and AI operator commands (cli, ssh, web, ..) not for internal route commands" | An authorization request or an accounting record for a bus participant or the internal RPC caller, with strict fallback on or off; a server policy that a router needs for Ze's own plugins; keeping the commands of the shared API caller or the fleet relay from the server by the same rule | plan/records/ruling-internal-commands-stay-off-tacacs.md | 2026-12-31 |
