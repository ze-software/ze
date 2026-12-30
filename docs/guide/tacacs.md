# TACACS+ AAA

Ze authenticates SSH and web logins, and `auth-mode user` logins on gNMI and the
looking glass, against TACACS+ servers (RFC 8907) when the
`system.authentication.tacacs` block is present. Local bcrypt users are the
fallback when no server answers. A server that does not answer is [marked down
and skipped](#when-the-servers-are-silent).

## What it does

TACACS+ AAA is experimental.

| Function | Behaviour |
|----------|-----------|
| Authentication | PAP login followed by shell-session authorization for profile assignment (RFC 8907 sections 5 and 9). |
| Accounting | `accounting true` enables START and STOP records for every entered command, including denied and unknown commands. |
| Authorization | `authorization true` enables per-command authorization. ERROR tries configured backups before local fallback. With `strict-fallback true`, Ze denies authorization when all servers are unavailable. |

<!-- source: internal/component/tacacs/authenticator.go -- TacacsAuthenticator.Authenticate -->
<!-- source: internal/component/tacacs/accounting.go -- TacacsAccountant.CommandStart/Stop -->
<!-- source: internal/component/tacacs/authorizer.go -- TacacsAuthorizer.Authorize -->

## Minimal config

```ze
system {
    authentication {
        tacacs {
            server 10.0.0.1 { port 49; key "unique-secret-for-the-first-server"; source-address 192.0.2.1; }
            server 10.0.0.2 { port 49; key "unique-secret-for-the-backup-server"; source-address auto; }
            timeout 5
        }
        tacacs-profile 15 { profile [ admin ]; }
        tacacs-profile 1  { profile [ read-only ]; }
    }
    authorization {
        profile admin     { run { default-action allow; } edit { default-action allow; } }
        profile read-only { run { default-action allow; } edit { default-action deny;  } }
    }
}
```

| Leaf | Type | Default | Notes |
|------|------|---------|-------|
| `tacacs.server <ip>` | list, ordered-by-user | - | Tried in declaration order on connection failure or ERROR. A server that is down is [skipped](#when-the-servers-are-silent) |
| `tacacs.server <ip>.port` | uint16 | 49 | TCP |
| `tacacs.server <ip>.key` | string (`ze:sensitive`) | required | Shared secret. A configuration with a server that has no key is refused |
| `tacacs.server <ip>.source-address` | ip-address \| `auto` | required | Local source IP for outbound TACACS+ TCP to this server, or `auto` to let the kernel choose. `0.0.0.0` and `::` are refused; use `auto` instead. At `ze start`, a server without a usable source stays in the config and is never contacted |
| `tacacs.server <ip>.network-instance` | string | `default` | Network instance whose VRF device connects to this server (`SO_BINDTODEVICE` without falling back to `default`). Determines which instance owns `source-address` |
| `tacacs.timeout` | uint16 (1-300) | 5 | Per-server connection timeout in seconds |
| `tacacs.authorization` | boolean | false | Enable per-command TACACS+ authorization |
| `tacacs.strict-fallback` | boolean | false | Deny authorization when TACACS+ is unavailable instead of falling back to local RBAC |
| `tacacs.accounting` | boolean | false | Enable START/STOP accounting records |
| `tacacs-profile <N>.profile` | leaf-list | required | Maps priv-lvl `N` (0-15) to one or more local authz profiles |
| `tacacs-profile <N>.login-service` | leafref | none | Optional `system authorization login-service` set restricting which doors this privilege level can use |

<!-- source: internal/component/tacacs/yang/ze-tacacs-conf.yang -- system.authentication.tacacs -->
<!-- source: internal/component/tacacs/config.go -- ExtractConfig, normalizeNetworkInstance -->
<!-- source: internal/component/tacacs/register_interface_use.go -- init -->

Enabling authorization or accounting requires at least one server. A selected
capability with no destination is refused at build, rather than silently omitted.
A TACACS+ server written as a hostname resolves strictly through Ze's own DNS
client (never `/etc/resolv.conf`) and dials only addresses matching its
`source-address` family; configure `system name-server` (with an explicit
`source-address`) or a learned DNS server whenever a server is named.
<!-- source: internal/component/tacacs/client.go -- TacacsClient -->
<!-- source: internal/core/network/source/lookup.go -- LookupHost -->

The key is not optional. RFC 8907 Section 4.5 builds the obfuscation pad from
the shared secret. Section 10.5.2 says "TACACS+ clients MUST NOT set
TAC_PLUS_UNENCRYPTED_FLAG", which is the only honest wire form for an
unobfuscated body. A client with no secret therefore has no conformant packet to
send.

The leaf is therefore mandatory. `ze config validate`, a commit and a reload
refuse a `server` with no `key`, and Ze does not start on a configuration that
holds one. The error names the missing field. Run `ze config validate` before a
reboot when you edited the file by hand.
<!-- source: internal/component/tacacs/yang/ze-tacacs-conf.yang -- tacacs/server/key, mandatory -->
<!-- test: test/parse/tacacs-key-required.ci -->

The `ze:sensitive` marking hides the key from `show` and from the web editor.
When the editor saves or commits, Ze writes the key in its `$9$` form, whether
you typed the key itself or a `$9$` value. A key you write in clear in a
configuration file stays in clear on disk until Ze next rewrites that file.

<!-- source: internal/component/config/secret_text.go -- encodeSecrets -->
<!-- source: internal/component/cli/editor_commit.go -- CommitSession -->

`$9$` is reversible obfuscation, not encryption: anyone who can read the file can
recover the key, so configuration storage needs credential-grade access
protection. Diagnostic strings, structured logs and JSON configuration
rendering redact the extracted shared key. `ze doctor` warns when a key has fewer
than sixteen characters; keys of thirty-two characters or longer are supported.

<!-- source: internal/component/tacacs/register.go -- tacacsBackend.Build -->
<!-- source: cmd/ze/hub/main_reload.go -- the reload refusal -->
<!-- source: cmd/ze/hub/infra_setup.go -- the boot error for a dropped backend, and ssh left down with no chain: startHubManagement -->
<!-- source: internal/component/ssh/ssh.go -- the LocalAuthenticator fallback -->
<!-- source: internal/component/tacacs/packet.go -- MarshalInto, ErrNoSharedSecret -->

## Authentication flow

1. An SSH client, or a web login (form or HTTP Basic auth), supplies a
   username and password.
2. Daemon's AAA chain calls `TacacsAuthenticator` first (priority 100; local
   bcrypt is priority 200).
3. The client opens TCP to the first configured server and sends a PAP
   AUTHEN START. The MD5 pseudo-pad obfuscates the body using the shared secret.
   Its `port` field carries the registered login-service name (RFC 8907
   Section 5.1). It sends `ssh` for SSH or `ze cli` logins and `web` for web
   logins (login form and HTTP Basic Auth). A login whose caller names no
   channel reports `ssh`, and step 4 sends the same `port` value.
4. **PASS** -- Ze requests shell-session authorization with `service=shell` and
   an empty `cmd`. The server returns a decimal `priv-lvl` argument, which maps
   through `tacacs-profile <priv-lvl>.profile`. Missing privilege uses level one.
   Unmapped levels and mandatory policy that Ze cannot enforce reject the login.
   Authentication reply data never supplies a privilege level.

   If the matched `tacacs-profile` names a `login-service` set, Ze checks the
   door locally after the reply and changes no TACACS+ wire packet. An excluded
   door fails terminally with `ErrAuthRejected` and never falls through to local
   accounts.
5. **FAIL** -- explicit rejection. The chain stops here. Local bcrypt is
   NOT tried. This prevents a wrong password against TACACS+ from
   succeeding via a stale local hash.
6. **Connection error / ERROR status** -- the next server in the list is
   tried. When every server is unreachable (or all return ERROR) the
   chain falls through to the local bcrypt authenticator.

### When the servers are silent

The first login that a server does not answer waits the whole `timeout`, 5
seconds by default. A server that refuses the connection costs no wait. In both
cases Ze marks the server down, and the next logins skip it. There is nothing to
configure.

- While another TACACS+ server is up, logins go to that server.
- When every TACACS+ server is down, a login goes straight to the next login
  method, normally the local user list.
- When there is no other method, for example because Ze has no local user, each
  login still asks the servers that are down, each one once. The super-admin that
  `ze init` creates counts as a local user.
- A command that TACACS+ must authorize uses the local profiles at once. With
  `strict-fallback true` they cannot decide, so each command asks the servers
  that are down and waits for them.
<!-- source: internal/component/aaa/types.go -- ChainAuthenticator.Authenticate -->
<!-- source: internal/component/tacacs/authorizer.go -- TacacsAuthorizer.serverChoice -->

Logins sent together while the server is not marked down yet wait for it, and use
up the refused-login limit of their address. See
[refused-login rate limiting](authentication.md#refused-login-rate-limiting) for
the ways in that still work.
<!-- source: internal/component/tacacs/client.go -- TacacsClient.sendToServers, TacacsClient.sendReceive -->

Ze checks a server as soon as it is marked down, then every 30 seconds, and uses
it again when it answers. The check is a login as the user `ze-server-check` with
a random password, so the log of the server shows a refused login for that user.
Do not create this user on the server.
<!-- source: internal/component/aaa/server_monitor.go -- ServerMonitor, ServerCheckInterval, ServerCheckUser -->
<!-- source: internal/component/tacacs/server_down.go -- TacacsClient.checkServer -->

A server that answers "no" still ends the login, whatever the state of the other
servers. A wrong shared secret does not mark a server down: the answer arrives at
once, so it costs no wait.
<!-- source: internal/component/tacacs/server_down.go -- TacacsClient.noteExchange -->

To see the servers, their state and why one is down:

```
ze show aaa servers
```

Ze writes the warning `AAA server is down` to the log when a server goes down,
with its cause. When the server returns, it writes `AAA server is up: it
answered, so Ze uses it again` at the info level. The
[command reference](command-reference.md#ze-show-aaa-servers) describes the
columns.
<!-- source: internal/component/aaa/cmd/show.go -- handleShowAAAServers -->
<!-- source: internal/component/aaa/server_states.go -- ServerStates -->

### Replies that end the login

RESTART, FOLLOW and a reply whose unencrypted flag disagrees with the configured
shared secret are terminal denials. A backup server or local password cannot
override them.

A refusal whose message, data or argument text contains bytes outside printable
US-ASCII (for example a control character or an accented message such as
"Accès refusé") still ends the login or denies the command. Ze drops the invalid
text, closes the connection and logs a warning naming the server, the byte
position and the fix (`doctor-tacacs-reply-invalid-text`) without writing the
invalid bytes to the log. The same holds for an authorization grant with invalid
text whose arguments or privilege level Ze cannot apply: Ze refuses the request
and logs its own warning explaining that the server permitted it with arguments
Ze cannot apply. An ERROR status with invalid text still tries the next server,
and an otherwise applicable grant with invalid text is not used.
<!-- source: internal/component/tacacs/reply.go -- validateReplyBody, replyTextError -->
<!-- source: internal/component/tacacs/client.go -- handleInvalidTextReply -->

A shared secret that differs from the server's is not a denial. The reply's
lengths do not add up once de-obfuscated, which RFC 8907 Section 4.5 makes an
ERROR, so Ze treats that server as unreachable (step 6): the next server is
tried, then the local accounts. The log line `TACACS+ server unreachable` names
the cause as `bad secret: body length mismatch after decryption`.

When every server fails, the error names each server in the order tried, with
its cause, and the fix for the first server's cause:

| Cause | The error says | Fix line |
|-------|----------------|----------|
| Nothing listens on the port | `<address> refused the connection` | `set system authentication tacacs server <ip> port <the port the server listens on>` |
| No answer within `timeout` | `<address> did not answer in time` | `show ping <ip>` |
| Wrong shared secret | `<address> sent a reply that does not decode with the configured key` | `set system authentication tacacs server <ip> key <the server's shared secret>` |
| Marked down, and another method can decide | `<address> is down, so Ze did not ask it` | `show aaa servers`, whose `cause` column says why |
| Any other error | `<address> failed (<the error>)` | `ze doctor` |

The error never shows either secret. For example, with one server whose key
differs from the server's:

```
no TACACS+ server answered the authentication request
Ze tried each configured server in order, and each one failed: 192.0.2.1:49 sent a reply that does not decode with the configured key
fix: set system authentication tacacs server 192.0.2.1 key <the server's shared secret>
```

`TestTacPlusNGInterop` (`internal/component/tacacs`, build tag `docker`, run by
`./le test integration docker-peers`) checks these outcomes against
tac_plus-ng: a PAP login and its priv-lvl mapping, a wrong password, a wrong
shared secret, command authorization in both directions, and an accounting
START.
<!-- source: internal/component/tacacs/tacplusng_docker_test.go -- TestTacPlusNGInterop -->
<!-- source: internal/component/tacacs/reply.go -- validateReplyBody, ErrBadSecret -->
<!-- source: internal/component/tacacs/client.go -- sendToServers, allServersFailed, serverFailure -->

The web login fallback follows the same terminal-rejection rule for ordinary
local accounts. The separate ZeFS super-admin remains a recovery path through
its reserved local profile; assigning a normal `admin` profile does not grant
that exception.

Usernames are width-mapped and NFC-normalized without case folding under the
RFC 8265 UsernameCasePreserved profile. PAP passwords and other text fields use
printable US-ASCII; invalid fields are refused without sending them.

Internal plugin/RPC and shared-token API callers keep their trusted local
identities, but use printable wire usernames of the form
`~ze~r:<base64url identity bytes>` without padding. Human usernames beginning
`~ze~` after normalization use the separate form
`~ze~u:<base64url username bytes>` in authentication, authorization and accounting.
Configure server policy for these wire names (a router that runs BGP needs
[these commands](#commands-of-zes-own-plugins)); a human lookalike cannot acquire
the internal caller's identity. The wire username limit is 255 bytes, so either
encoded form accepts at most 186 input bytes. Longer names are refused rather
than hashed or truncated.
<!-- source: internal/component/tacacs/text.go -- prepareWireUsername -->

<!-- source: internal/component/aaa/aaa.go -- ChainAuthenticator, ErrAuthRejected -->
<!-- source: internal/component/tacacs/authenticator.go -- handlePass, AuthenStatusFail handling -->

### Commands of Ze's own plugins

With `authorization true`, Ze asks the server also about the commands that its own
plugins send. On a router that runs BGP, the server must allow these:

| Plugin | Command | When |
|--------|---------|------|
| `bgp-rib`, `bgp-adj-rib-in`, `bgp-watchdog` | `request peer <address> plugin session ready session <number>` | A neighbor comes up |
| `bgp-rs`, `bgp-rr` | `request bgp adj-rib-in claim-replay` | Ze starts |
| `bgp-rs`, `bgp-rr` | `request bgp adj-rib-in replay routes <address> ...`, then `request peer <address> plugin session ready session <number>` | A route-server client (`bgp-rs`) or an IBGP neighbor (`bgp-rr`) comes up |
| `bgp-rpki`, when a cache server is configured | `request bgp adj-rib-in enable-validation refresh timeout <seconds>` | Ze starts |

The session number changes, so allow any number there. Ze sends each word of the
command as its own argument.
<!-- source: internal/component/bgp/plugins/rib/rib_selected_runtime.go -- signalSelectedReady -->
<!-- source: internal/component/bgp/plugins/rib/rib_replay.go -- signalReplayReadyContext -->
<!-- source: internal/component/bgp/plugins/adj_rib_in/rib.go -- signalSessionReady -->
<!-- source: internal/component/bgp/plugins/watchdog/watchdog.go -- runWatchdogPluginObserved -->
<!-- source: internal/component/bgp/plugins/rs/server_handlers.go -- claimReplayOwnership, replayForPeer, signalSessionReady -->
<!-- source: internal/component/bgp/plugins/rr/rr.go -- claimReplayOwnership, dispatchSessionReady -->
<!-- source: internal/component/bgp/plugins/rpki/rpki_reload.go -- changeConfig, validationTimeoutArgs -->

The user name of a plugin is made from the name of its endpoint in the `bus` block,
or from the name in the table when you declared no endpoint. For `bgp-rib` it is
`~ze~r:AHplOmludGVybmFsOnBsdWdpbjpiZ3Atcmli`. To get the name of another one, put its
endpoint name in place of `bgp-rib` in this shell command:

```
printf '~ze~r:%s\n' "$(printf '\000ze:internal:plugin:bgp-rib' | base64 | tr '+/' '-_' | tr -d '=\n')"
```
<!-- source: internal/component/plugin/server/dispatch.go -- internalPluginIdentity -->
<!-- source: internal/component/tacacs/text.go -- encodeWireUsername -->
<!-- test: internal/test/mock/tacacs/tacacs_test.go TestAuthorizationPrefixGrant -->

`bgp-rs` and `bgp-rr` also send an End-of-RIB as a command, before they report the
session. Ze asks about it under the name of its internal caller,
`~ze~r:AHplOmludGVybmFsOnJwYw`. Allow this name `send bgp <address> update ...`.
<!-- source: internal/component/plugin/server/dispatch_registry.go -- handleUpdateRoute -->
<!-- source: internal/component/bgp/plugins/rs/server_handlers.go -- sendEOR -->
<!-- source: internal/component/bgp/plugins/rr/rr.go -- sendEOR -->

What happens when the server refuses one of these commands:

- The report of `bgp-rib`: each neighbor gets the End-of-RIB, and later route
  changes, only after 150 seconds. The same is true for the neighbors that `bgp-rs`
  or `bgp-rr` serves when one of their commands at the start of a session is refused.
- The report of `bgp-adj-rib-in` or `bgp-watchdog`: Ze logs a warning, and nothing
  waits.
- `claim-replay`: a neighbor can get the same routes twice.
- `enable-validation`: `bgp-rpki` does not connect to the cache servers.

For a refused report, Ze logs `doctor-plugin-request-refused` with the plugin and the
command. The plugin also reports `doctor-bgp-session-ready-failed`, or, for `bgp-rib`,
`doctor-bgp-selected-output` in `ze show warnings`. When the 150 seconds end, Ze logs
`doctor-bgp-replay-fence-released`.
<!-- source: internal/component/bgp/reactor/replay_progress.go -- defaultReplayFenceTimeout -->
<!-- source: internal/component/bgp/reactor/peer.go -- expireReplayFence -->
<!-- source: internal/component/plugin/server/dispatch.go -- dispatchCommandPeerResponseInInstance -->
<!-- source: internal/component/bgp/plugins/rib/rib_selected_diagnostic.go -- reportSelectedDestinations -->

One command can be too long for TACACS+. Before a replay, `bgp-rs` and `bgp-rr` send
one argument that lists the neighbors whose routes they replay. TACACS+ allows 255
bytes for an argument, which is too short for three neighbors. Ze then refuses the
command itself, whatever the server allows.
<!-- source: internal/core/bgp/ribevents/replay_sources.go -- askReplaySourceBatch -->
<!-- source: internal/component/tacacs/author.go -- AuthorRequest.MarshalBinaryInto -->
<!-- source: internal/component/tacacs/authorizer.go -- authorize -->

## Privilege level mapping

TACACS+ servers return numeric `priv-lvl` values from zero through fifteen in the
shell-session AUTHOR response. Ze maps each value to local profiles: a
`system.authorization.profile` entry, or one of the built-in profiles `admin`
and `read-only`, which need no local definition
([Authorization](authorization.md#built-in-profiles)). Commit refuses a
`tacacs-profile` that names any other profile, naming the profiles it may
name. The parser checks numeric length before conversion; an oversized
mandatory value denies login.
<!-- source: internal/component/tacacs/yang/ze-tacacs-conf.yang -- tacacs-profile profile, ze:reference "authz-profile" -->

| priv-lvl | Common convention | Example mapping |
|----------|-------------------|-----------------|
| 15 | full administrator | `profile [ admin ]` |
| 5  | site operator | `profile [ operator ]` |
| 1  | read-only / NOC | `profile [ read-only ]` |
| 0  | minimal access | rarely used; map only if the upstream server returns it |
| 2-14 | site-defined | only map the levels your TACACS+ server actually returns |

Levels not present in `tacacs-profile`, and levels mapped to an empty profile
list, reject the login. Look for `TACACS+ unmapped privilege level` in the daemon
log when extending the upstream config. A TACACS+ user therefore always reaches
authorization with at least one resolved profile, or does not authenticate at
all: there is no path where an authenticated TACACS+ user has no profile.

Even so, authorization fails closed at the second layer: if a session ever reaches
authorization resolving no applicable profile, every command is denied rather than
allowed. A session whose profile names match no profile Ze holds resolves
nothing and is denied, not granted admin; commit already refuses a mapping that
names such a profile. Local break-glass accounts
(the `ze init` bootstrap admin, or any `system.authentication.user` you keep) are
the way back into a box whose mapping is wrong.

### What the mapped profiles govern

The mapped profiles decide every command the session may run after login
succeeds. Ze resolves them once at authentication and authorizes each command
against them, so `tacacs-profile 1 { profile [ read-only ]; }` gives that
session exactly what the local `read-only` profile allows and refuses the rest
with `command restricted by access control`.

Only the profile *names* are fixed at login. Each command is evaluated against
the profile as it is defined at that moment, so editing `read-only` and
committing applies to sessions already open, without a reconnect.
With per-command TACACS+ authorization enabled, an existing SSH password
session also uses the current server configuration on its next command.

A local `system.authentication.user` block with the same username takes
precedence over the mapped profiles: an explicit local assignment is a stated
intent for that name, so it is not widened or narrowed by how the user logged in.

Verify the mapping with a command the profile denies, not with one Ze does not
have. A command that does not exist reports `unknown command` and exits non-zero
for everyone, so it passes whatever the mapping says and proves nothing.

<!-- source: internal/component/aaa/login_profiles.go -- login-resolved profiles reaching authorization -->
<!-- source: internal/component/authz/authz.go -- Store.Authorize, config assignment precedence -->
<!-- source: test/plugin/tacacs-readonly.ci -- priv-lvl 1 allowed a read, refused a write -->
<!-- source: test/plugin/tacacs-author.ci -- per-command AUTHOR REQUEST, FAIL blocks the command -->
<!-- source: internal/component/tacacs/authorizer.go -- per-command authorization when `authorization true` -->

Setting `authorization true` moves the per-command decision to the TACACS+ server
itself: Ze sends an AUTHOR REQUEST per command, and the profiles above apply only
as the fallback when the server is unreachable, unless `strict-fallback true`
makes that case deny.

A command typed for one [network instance](network-instances.md) is the exception. For
`show network instance red rib` the server gets one request, about `show rib`, so your
server policy covers every instance and never sees the name. When the server permits the
command, Ze also reads the mapped profiles for a `deny` entry on that instance, and
refuses the command when it finds one. See
[Commands for one network instance](authorization.md#commands-for-one-network-instance).
The accounting record has the full line.
<!-- source: internal/component/tacacs/full_line.go -- tacacsAuthorizer.DeniesFullLine -->
<!-- test: internal/component/tacacs/full_line_test.go TestTacacsJudgesTheBareCommandOfAnInstanceLine -->

PASS_ADD retains the requested command arguments and applies response attributes.
PASS_REPL uses only the response attributes. The complete effective `service`,
`cmd` and ordered `cmd-arg` values must still describe the command Ze will execute.
A server cannot approve one command while replacing its arguments with another.
Unknown mandatory attributes, session ACLs or timers Ze cannot enforce, and
per-command privilege changes deny authorization. Unsupported optional attributes
may be ignored.

<!-- source: internal/component/tacacs/authenticator.go -- handlePass priv-lvl lookup -->

### Restricting login doors per privilege level

Each `tacacs-profile` entry accepts an optional `login-service` leafref pointing
at a `system authorization login-service` set. This lets you restrict remote
TACACS+ sessions by door without local shadow accounts:

```ze
system {
    authorization {
        login-service ssh-only {
            service [ ssh ]
        }
    }
    authentication {
        tacacs-profile 15 {
            profile [ admin ]
            login-service ssh-only
        }
    }
}
```

Omitting `login-service` admits all doors. Referencing a set with no `service`
entries denies every checked door. The check runs locally after the TACACS+
reply arrives and adds no fields to TACACS+ packets.
<!-- source: internal/component/tacacs/yang/ze-tacacs-conf.yang -- system.authentication.tacacs-profile.login-service -->
<!-- source: internal/component/tacacs/config.go -- ExtractedConfig.PrivLvlLoginSet -->
<!-- source: internal/component/tacacs/authenticator.go -- tacacsAuthenticator.handlePass -->
<!-- source: internal/component/aaa/login_profiles.go -- CheckLoginService -->

## Accounting

When `accounting true` is set, each command entering dispatch or the API/SSH
streaming path emits a paired record set:

| Flag | When | Args |
|------|------|------|
| START (0x02) | Before lookup or authorization | `task_id`, `start_time`, `service=shell`, `cmd`, ordered `cmd-arg` values |
| STOP (0x04) | After refusal, handler return or stream completion | Matching `task_id`, `stop_time`, the same service and command arguments |

Command values use reversible Go string escapes without surrounding quotes.
For example, `café` is sent as `caf\u00e9`; an actual backslash is doubled.
The command handler still receives the original argument. TACACS+ command
authorization uses this same lossless representation and denies a request that
cannot fit the protocol's field/count limits.

Accounting alone bounds oversized displays to 255 bytes per argument and 255
arguments per packet. Such a record explicitly includes `ze-command-truncated=1`
and `ze-command-sha256=<digest>` before `service` and `cmd`. Long fields end in
`...`, and excess arguments are omitted. The digest identifies the complete
redacted argument sequence, not the secret values; it and the task ID match
between START and STOP. This preserves evidence that the command was entered
without silently losing the record or altering execution.
<!-- source: internal/component/tacacs/command_text.go -- accountingArguments -->

Records pass through a bounded queue to one background worker. A full queue waits
for capacity, and shutdown drains accepted records. Network failures are logged
and never refuse command execution. Requests after the accountant has stopped
are refused and counted; queue saturation no longer discards records.

A configuration reload keeps each active command's original accountant and
server configuration alive until STOP. Only then can the retired bundle close.
Task identifiers remain unique across those overlapping generations.

Use `ze show aaa accounting` to inspect the counter:

```
ze show aaa accounting
```

The response includes `dropped-records`, the count of records refused after
shutdown. Delivery failures at the network or server are logged separately.

<!-- source: internal/component/plugin/dispatch/command.go -- Dispatcher accountant hook -->
<!-- source: internal/component/tacacs/accounting.go -- worker, processOne, enqueue -->

## Verification

The `.ci` tests in `test/plugin/` cover the main behaviours:

| Test | Asserts |
|------|---------|
| `tacacs-auth.ci` | TACACS+ PASS + priv-lvl 15 -> admin profile, no local fallback consulted |
| `tacacs-author.ci` | TACACS+ command authorization PASS/FAIL with local fallback |
| `tacacs-fallback.ci` | Server unreachable -> local bcrypt accepted, log shows `source=local` |
| `tacacs-server-down.ci` | A silent server is asked by the first login only, and `show aaa servers` lists it as down |
| `tacacs-local-only.ci` | No `tacacs` block -> existing local-only auth path unchanged |
| `tacacs-readonly.ci` | Read-only profile restricts write commands |
| `tacacs-refusal-invalid-text.ci` | A TACACS+ refusal with non-ASCII message text still blocks local fallback and logs the warning without the invalid bytes |
| `tacacs-acct.ci` | `accounting true` -> mock receives ACCT START followed by STOP |
| `tacacs-singleconnect.ci` | Single-connect mode TCP reuse |
| `tacacs-show.ci` | `ze tacacs show` reachability probe, in its table and `| json` renderings |
| `login-service-tacacs.ci` | `tacacs-profile <N> login-service` admits included doors and refuses excluded doors terminally with `ErrAuthRejected` |

These tests run against `le mock tacacs`, which prints one stderr line per
packet it answers. An AUTHOR line names the command it judged
(`AUTHOR cmd="show bgp peer" reply=PASS_ADD ...`), and an ACCT line names the
command the record carries, its `cmd` and `cmd-arg` arguments joined by
spaces (`ACCT START seq=1 total=3 cmd="show rib bgp | count"`), so a test
asserts what Ze authorized and what it accounted.

Strict fallback is covered by `TestExtractConfigStrictFallback` and
`TestTacacsAuthorizerStrictFallbackDeniesUnreachable` in the TACACS+ unit tests.

For ad-hoc verification, point the daemon at a real TACACS+ server and
run any command via `ze cli -c "show bgp peer"` -- the daemon log tags the
satisfying backend on every login, e.g.:

```
INFO SSH auth success subsystem=ssh username=alice remote=10.0.0.1:51408 source=tacacs
```

`source=tacacs` confirms the chain consulted TACACS+ and returned PASS.
`source=local` means TACACS+ was unreachable (or unconfigured) and the
local bcrypt user accepted the credentials.

<!-- source: internal/test/mock/tacacs/tacacs.go -- le mock tacacs for .ci tests -->

## Operational notes

- **Shared secrets** are sensitive data. A committed configuration holds them as
  `$9$` values, which are obfuscated, not encrypted.
  `ze config dump --strip-private` replaces secrets with `/* SECRET-DATA */`.
- **VRF**: Both SSH listeners and TACACS+ servers support `network-instance` (default
  `"default"`). A TACACS+ server entry with a named `network-instance` binds its
  TCP socket to that VRF's device via `SO_BINDTODEVICE` without falling back to
  `default`; when the VRF device is absent, that server counts as unreachable and
  fails over to the next configured server, including servers in other network
  instances. `source-address` is validated against that server's
  `network-instance`.
  <!-- source: internal/component/tacacs/client.go -- TacacsClient.dialContext -->
- **Single-connect mode** (RFC 8907 section 4.3) is tested via `tacacs-singleconnect.ci`.
- **Operational tooling**: `ze tacacs show <config>` probes every TACACS+ server the config names from that server's configured `source-address` and reports whether it answers, with no daemon running. Runtime `ze show aaa accounting` counts the accounting records Ze refused because the accountant had already stopped. A full queue drops nothing: the command waits for space.
  <!-- source: internal/component/tacacs/accounting.go -- enqueue, DropCount -->
- **Transport security**: RFC 8907 section 10.5 requires privacy, integrity and
  separation from other traffic. The MD5 pseudo-pad does not provide these.
  A successful reachability probe does not establish a secure deployment.
- **Authentication methods**: the supported method is PAP. ASCII interaction,
  CHAP, MS-CHAP and ENABLE workflows are outside the selected product scope.

## RFC reference

- RFC 8907 -- The TACACS+ Protocol (formalises the original Cisco draft).
  Local summary: `standards/rfc/short/rfc8907.md`.
