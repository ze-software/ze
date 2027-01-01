# Authentication

Ze supports local operator users defined in the daemon configuration, in
addition to the bootstrap super-admin written to the `database/` store by `ze init`.
This guide covers adding configured users, hashing their passwords, and
connecting with the `ze` CLI.

## Two sources of users

| Source | Where stored | Created by | Used for |
|--------|-------------|-----------|----------|
| Bootstrap super-admin | `database/` store (`meta/auth/local/{username,password,authorized-keys}`) | `ze init` or named appliance initialization | Bootstrap and recovery -- the operator who set the box up |
| YANG users | `system.authentication.user <name>` | Config edit | Day-to-day operators, auditors, scripts |

At boot, the daemon resolves both sources and publishes the merged users with
their authorization policy as one accepted generation. SSH, web, REST, gRPC,
gNMI (`auth-mode user`), and looking glass (`auth-mode user`) read that live
generation. During reload, the old generation remains active through every
fallible step; a failed candidate is never published.

When a YANG user has the same name as the zefs super-admin, the YANG entry
takes precedence and the zefs entry is dropped. This lets operators override
the bootstrap password via configuration without a stale zefs hash remaining
as a backdoor.

Named appliances accept SSH public keys in `credentials.ssh-authorized-keys`.
Each value is a complete plain OpenSSH public-key line for the bootstrap username.
Assembly stores them with the local recovery credential, and the daemon reads
them into the same accepted identity as its password. A missing or comment-only
key file leaves password recovery available.
<!-- source: internal/appliance/cmd_init.go -- runInit -->
<!-- source: internal/appliance/cmd_assemble.go -- assembleZeFS -->
<!-- source: cmd/ze/hub/main_servers.go -- usersFromStore -->

Bootstrap keys must have no `authorized_keys` options. Ze refuses malformed
lines, SSH certificates and restrictions such as `from=`, `command=` or `restrict`.
Bootstrap login does not validate certificate expiry, permitted users or critical
options. Generate a dedicated plain public key with
`ssh-keygen -y -f <recovery-private-key>` and supply its complete output.
<!-- source: internal/core/authorizedkeys/authorizedkeys.go -- Parse -->

### Diagnosing bootstrap credentials

`ze doctor` reports `doctor-local-admin-credentials` when the same credential
reader used at boot refuses the local recovery account. An explicitly disabled
account is not a fault. Boot also logs the code and repair command and keeps one
active warning until a successful read or explicit disable clears it.
<!-- source: cmd/ze/hub/bootstrap_credentials.go -- checkLocalAdminCredentials, reportLocalAdminCredentialRead -->
<!-- source: cmd/ze/hub/register_bootstrap_credentials.go -- init -->

Keep console access or another working login while repairing credentials.
Restore the affected `meta/auth/local/` frame from a known backup, then
restart the daemon. Select the device's database explicitly:

```sh
ze data --path <database> write <credential-key> <credential-backup-file>
```

The daemon need not be stopped for the write. While it runs, `ze data write`
sends the frame to it as `update data key <key> content <base64>`, which
writes it through the daemon's own store and records `<redacted>` in place of
the bytes in the audit log and the SSH exec log. That route needs a login the
daemon still accepts, and carries at most 195,840 bytes, far more than a
credential frame holds. With no working login, stop the daemon and run the
same command: it then writes the store directly.
<!-- source: internal/component/config/storage/cli/main.go -- writeKeyThroughDaemon -->

The password frame contains a bcrypt hash, not a plaintext password. Restoring
an unrelated frame does not repair the reported credential. A store that could
not be opened is reported as unchecked rather than as a usable recovery account.
<!-- source: cmd/ze/hub/bootstrap_credentials.go -- localAdminCredentialFailure, checkLocalAdminCredentials -->
<!-- source: internal/component/config/storage/cli/main.go -- cmdWrite -->
<!-- source: cmd/ze/hub/main_servers.go -- usersFromStore, validateLocalAdminCreds -->

### Disabling the super-admin

Setting `meta/instance/admin-disabled` to `"true"` in the `database/` store
(via `admin-enabled: false` in the appliance config) disables the super-admin
on all surfaces: SSH, web, API, and serial console. The serial console
returns "local admin login disabled" and denies access (fail-closed), unlike
the missing-database case which grants access for emergency recovery.

<!-- source: cmd/ze/hub/main_servers.go -- liveLocalUsers candidate assembly -->
<!-- source: cmd/ze/hub/aaa_lifecycle.go -- publishAcceptedLocalIdentity, liveAcceptedLocalUsers -->
<!-- source: cmd/ze/hub/main.go -- runYANGConfig boot publication -->
<!-- source: cmd/ze/hub/main_reload.go -- runReloadContext reload publication -->

## A backend that will not build is dropped, and the others still answer

The table above is about who CAN log in. This is about a backend that never
starts. A RADIUS `source-address` that Ze cannot bind is one case, and any
error while the AAA chain is built is another.

**That backend is dropped and the rest of the chain composes without it.** A
user who exists locally still logs in, against the local backend, and the local
authorization profiles still govern what they run. The daemon logs the drop at
ERROR and keeps running.

Which backend answers is the chain's ordinary rule, and it does not change here:

- The remote backend is asked first, because it sits ahead of local in priority.
- A REJECT stops the chain. A wrong password at a reachable server does not fall
  through to your local hash.
- Any other failure tries the next backend, so an unreachable or unbuildable
  server reaches the local account.
- The local password must be right. The fallback is an ACCOUNT, never an open
  door.

**No user, no login.** Where every backend fails to build there is no chain at
all, so nothing can authenticate. ssh is not started: a listener that
authenticates nobody is a port rather than a service. Every command is refused
for the same reason.

| When | What happens |
|------|--------------|
| `commit now` in the configuration editor, with a chain already running | If the new chain fails to build, Ze refuses the commit and keeps the running chain |
| `commit now` after a boot that built no chain | Ze skips the rebuild. Restart Ze after you correct the configuration |
| Boot | Ze logs and drops the broken backend. The remaining backends handle logins |
<!-- source: cmd/ze/hub/main_reload.go -- runReloadContext -->
<!-- source: internal/component/cli/contract/commit.go -- commitSubcommands -->

So a config error you commit is caught, while the same error already in the file
at boot is not. Keep a local account that works on a box whose logins come from
a central server.

`ze doctor` says so before you find out the hard way:

```
ze doctor config router.conf '|' json
ze show diagnostic doctor-aaa-no-local-fallback
```

It warns where a RADIUS or TACACS+ server is configured and no
`system.authentication.user` is. `docs/architecture/aaa-tacacs.md` carries the
mechanism.

<!-- source: internal/component/aaa/types.go -- backendRegistry.Build -->
<!-- source: cmd/ze/hub/infra_setup.go -- the ssh build condition -->
<!-- source: cmd/ze/hub/main_reload.go -- the reload refusal -->

## Adding a user

### Step 1: hash a password

`ze passwd` takes plaintext on stdin or via interactive prompt and prints
a bcrypt hash to stdout. The hash uses cost 10 (the same as `ze init`).

```
$ echo "secret" | ze passwd
$2a$10$abcdefghijklmnopqrstuABCDEFGHIJKLMNOPQRSTUVWXYZ012345678
```

Interactive use prompts twice for confirmation.

`ze passwd` writes a warning to stderr when the password is weak, and prints the
hash to stdout anyway with exit code 0:

```
$ echo "secret" | ze passwd
warning: weak password (shorter than 8 characters)
$2a$10$abcdefghijklmnopqrstuABCDEFGHIJKLMNOPQRSTUVWXYZ012345678
```

<!-- source: internal/plugins/passwd/main.go -- runImpl -->

### Step 2: declare the user in YANG

Three ways to set the password:

| Form | When to use |
|------|------------|
| `password "$2a$10$..."` | You already have a hash (from `ze passwd`, fleet automation, or a backup) |
| `password "$6$..."` | You migrate an account from another system and keep its SHA-crypt hash (see below) |
| `plaintext-password "secret"` | You want to type the plaintext and let Ze hash it (Junos style) |

Example using the plaintext form:

```ze
system {
    authentication {
        user alice {
            plaintext-password "secret"
        }
    }
}
```

After `commit` (or `ze config set`), the persisted file contains
only the bcrypt hash; the `plaintext-password` leaf is removed and never
written to disk. This matches Junos's `plain-text-password` behavior.

<!-- source: internal/component/authz/yang/ze-authz-conf.yang -- system.authentication.user -->
<!-- source: internal/component/config/password_hash.go -- ApplyPasswordHashing -->
<!-- source: internal/component/cli/editor_commit.go -- commit path caller -->

### Migrated accounts keep their SHA-crypt hash

An account copied from another system keeps the password its user already
has. Put the system's stored hash on `password` as it is:

```ze-security-sha
system {
    authentication {
        user alice {
            password "$6$rounds=656000$examplesalt$..."
        }
    }
}
```

Ze recognises the format by the hash's prefix:

| Prefix | Format | Ze writes it |
|--------|--------|--------------|
| `$2a$`, `$2b$`, `$2y$` | bcrypt | yes, from `plaintext-password` and `ze passwd` |
| `$6$` | SHA-crypt with SHA-512, the format of a Linux shadow file | no, it only verifies it |
| `$5$` | SHA-crypt with SHA-256 | no, it only verifies it |

A SHA-crypt hash has the form `$6$[rounds=N$]salt$digest`. Without a
`rounds=` field the hash uses 5000 rounds. With one, N is between 1000 and
999999999, the salt holds at most 16 characters, and the digest holds 86
characters for `$6$` and 43 for `$5$`. That is the form crypt(3) writes, so a
hash copied from a shadow file fits it. Ze stores the hash as given and never
hashes it again. `ze config validate` warns about a value that is neither a
bcrypt hash nor a well-formed SHA-crypt hash, and that account cannot log in.

Each login runs all of the hash's rounds. A hash with a very high `rounds=`
value costs that much CPU for every login attempt, wrong passwords included.

The login time of a migrated account also differs from that of a name that
does not exist. Ze hides which names exist by running one bcrypt comparison
for an unknown name, and a SHA-crypt account takes the time of its rounds
instead. Someone who measures login times can tell that such an account
exists, more easily the higher its rounds, until its password is set again.

When the user sets a new password through `plaintext-password`, Ze stores it
as bcrypt and the SHA-crypt hash is gone, and with it the timing difference.
Every `ze:bcrypt` leaf accepts both formats, the telemetry exporter's
`basic-auth/password` included, because the config check and every consumer
of such a leaf use the same verifier.

<!-- source: internal/core/shacrypt/shacrypt.go -- Parse, Hash.Matches -->
<!-- source: internal/core/passhash/passhash.go -- Check, Verify -->
<!-- source: internal/component/authz/auth.go -- CheckPassword -->
<!-- source: internal/component/config/password_hash.go -- CheckBcryptLeaves -->

### Weak passwords are named, never refused

Ze judges the plaintext before it hashes it, and warns when the password is
shorter than 8 characters or is one of eight passwords an attacker tries first:
`password`, `123456`, `12345678`, `qwerty`, `admin`, `letmein`, `root` and
`changeme`. The comparison ignores case and matches the whole value, so
`LetMeIn` warns and `password-of-the-day` does not.

The warning is advisory at every surface. The password is hashed and set, the
commit succeeds, and the exit code stays 0, so a config Ze accepted before this
check existed still commits. Each surface says it where the operator is looking:

| Surface | Where the warning appears |
|---------|---------------------------|
| `ze config set` and `ze config deactivate` | stderr, before the `set ...` line |
| The CLI editor `commit` | the commit status line, as `(warning: ...)` |
| A config file the daemon loads | the daemon log, at WARN |
| REST, gRPC and gNMI config commits | the daemon log, at WARN, with the user name |
| `ze passwd` | stderr, before the hash on stdout |

```
$ ze config set ze.conf system authentication user alice plaintext-password "secret"
warning: system.authentication.user.alice.password: weak password (shorter than 8 characters)
set system authentication user alice plaintext-password /* SECRET-DATA */
```

The warning names the leaf and the rule the password failed. It never carries
the password, so it is safe in a log an operator can read. The `set` line that
follows masks the value too, because `plaintext-password` is a sensitive leaf.

<!-- source: internal/component/config/password_strength.go -- PasswordWeakness, PasswordMinLength; internal/component/config/cli/cmd_set.go -- DisplayValueAtPath -->
<!-- source: internal/component/config/password_hash.go -- HashedPassword, PasswordWeaknessWarnings -->
<!-- test: test/parse/password-weakness-warning.ci -- weak warns and sets, strong is silent -->

### Passwords in a config file

An operator, a template, or a lab tool can also write `plaintext-password` straight
into a config file. Ze hashes that leaf when it loads the file, at daemon start and at
every SIGHUP reload. The running tree then holds the bcrypt hash and no
`plaintext-password` leaf, which is the same tree the editor produces. The user
authenticates with the password as written.
<!-- source: internal/component/config/loader.go -- LoadConfig calls ApplyPasswordHashing -->

**The load path does not rewrite your file.** `LoadConfig` writes nothing, so the secret
stays readable on disk exactly as you typed it. The daemon says so once per load, naming
the file:

```
plaintext password in /etc/ze/ze.conf: ze hashed it at load, and the file still holds the secret
```

The warning names the leaf paths in a log attribute and never the password. Replace the
plaintext with a hash from `ze passwd`, or protect the file, or accept the risk if the
file is a throwaway lab render (see [netlab](../netlab/index.md)).
<!-- source: internal/component/config/loader.go -- warnPlaintextOnDisk -->

A weak password in that file gets its own log line, one for each leaf, and the
load continues:

```
system.authentication.user.alice.password: weak password (shorter than 8 characters)
```
<!-- source: internal/component/config/loader.go -- warnWeakPassword -->

Two later steps DO rewrite that file, and both replace the plaintext with the hash. A
schema evolution makes `applyEvolutions` serialize the loaded tree back to the config
path, and a rollback makes `RecoverConfig` do the same. `applyEvolutions` archives the
current file first, so the archived version keeps the plaintext.
<!-- source: cmd/ze/hub/main_evolve.go -- applyEvolutions -->
<!-- source: internal/component/config/stamp.go -- RecoverConfig -->

### Step 3: reload

The daemon picks up the new user on the next config reload. A session
already open for a user the reload KEEPS is not interrupted.

Removal is the same reload, in the other direction. A user the reload
deletes stops authenticating at once on every credential surface:

- the web password
- the web session cookie (`ze-session`) the browser still holds
- the looking-glass login form, HTTP Basic Auth, and session cookie (`ze-lg-session`)
- the SSH password
- the SSH public key
- `Bearer <user>:<pass>` over REST and gRPC
- `username`/`password` gRPC metadata on gNMI (`auth-mode user`)

The daemon does not restart. The 24h session TTL is a ceiling, never the
only test. An open SSH session, gRPC stream, or web SSE stream outlives the
removal until it closes; an open gNMI `Subscribe` `STREAM` or looking-glass
`/lg/events` SSE stream for a removed or credential-rotated local user is
terminated promptly without delivering post-reload updates.

<!-- source: cmd/ze/hub/aaa_lifecycle.go -- liveAcceptedLocalUsers -->
<!-- source: internal/component/aaa/httpsession/store.go -- Store.Validate -->
<!-- source: internal/component/web/auth.go -- SessionStore.validateToken -->
<!-- source: internal/component/lg/auth.go -- LGServer.callerSessionStillValid -->
<!-- source: internal/component/gnmi/auth.go -- Server.streamCallerAllowed -->
<!-- source: internal/component/ssh/pubkey.go -- authenticatePublicKeyResult -->

## Login-service authorization

A `login-service` set under `system authorization` limits which doors an account can authenticate through. Ze checks this set at authentication, before command authorization runs. When a set excludes the door, authentication fails with the same response as a wrong credential.

| Surface | Service name | Applies to |
|---------|--------------|------------|
| SSH password and public key | `ssh` | Local users, TACACS+, and RADIUS |
| `ze cli` | `ssh` | Loopback SSH login (`ze cli` is an SSH login, so excluding `ssh` closes `ze cli`) |
| Web login form, HTTP Basic Auth, and session cookie (`ze-session`) | `web` | Local users, TACACS+, and RADIUS |
| Looking glass login form, HTTP Basic Auth, and session cookie (`ze-lg-session`) | `looking-glass` | Local users, TACACS+, and RADIUS in `auth-mode user` (`open` and `secret` carry no named account) |
| REST per-user credentials | `rest` | Local users (the shared token carries no account) |
| gRPC per-user credentials | `grpc` | Local users (the shared token carries no account) |
| gNMI `username`/`password` metadata | `gnmi` | Local users, TACACS+, and RADIUS in `auth-mode user` (`secret` carries no named account) |
| MCP named principals (`secret-list`, `oauth`) | `mcp` | Principals matching a `system authentication user` record (a single `secret` names nobody) |

Each surface registers its own name at startup. A build that compiles out a surface drops that name from config validation and editor completion.
<!-- source: internal/component/config/loginservice/registry.go -- MustRegister, Names, Registered -->
<!-- source: internal/component/gnmi/register_login_service.go -- init registers "gnmi" -->
<!-- source: internal/component/lg/register_login_service.go -- init registers "looking-glass" -->
<!-- source: internal/component/aaa/login_profiles.go -- CheckLoginService, CheckLoginSet -->

Omitting `login-service` on a user, `tacacs-profile`, or `radius` block admits that account on every door. Referencing a `login-service` set with no `service` entries denies every checked door.

```ze-security-password
system {
    authorization {
        login-service api-only {
            service [ rest grpc gnmi ]
        }
        login-service disabled {
        }
    }
    authentication {
        user monitor {
            password "$2a$10$..."
            profile [ read-only ]
            login-service api-only
        }
    }
}
```
<!-- source: internal/component/authz/yang/ze-authz-conf.yang -- system.authorization.login-service, system.authentication.user.login-service -->
<!-- source: internal/component/config/infra/authz.go -- ExtractAuthUsers, ExtractLoginServices -->

Remote accounts follow the same check without local shadow users. Set `login-service` on `system authentication tacacs-profile <level>` for TACACS+ or on `system authentication radius` for RADIUS. A refusal is terminal (`ErrAuthRejected`) and never falls through to the next backend or the web fallback.
<!-- source: internal/component/tacacs/authenticator.go -- tacacsAuthenticator.handlePass -->
<!-- source: internal/component/radius/authenticator.go -- radiusAuthenticator.result -->
<!-- source: cmd/ze/hub/aaa_lifecycle.go -- liveAAABundleAuthenticator.Authenticate -->

The stored recovery account stays exempt from `login-service` checks while no config user takes its name. If a config user uses the recovery username, Ze treats it as an ordinary account and enforces its `login-service` set. The appliance serial console reads no config and stays open for recovery.
<!-- source: internal/component/aaa/login_profiles.go -- CheckLoginService -->
<!-- source: cmd/ze/hub/main_servers.go -- mergeAuthUsers, usersFromStore -->

Editing a `login-service` set or changing an account's `login-service` reference takes effect on reload with no restart. Open SSH sessions, open gRPC streams, and open web SSE streams survive until the connection closes, except a fleet event stream, which ends when its login no longer holds. A web `ze-session` cookie or looking-glass `ze-lg-session` cookie is refused on the next request, an open gNMI `Subscribe` `STREAM` or looking-glass `/lg/events` SSE stream for a newly excluded user is terminated promptly, and the next MCP POST is refused at once.
<!-- source: internal/component/aaa/httpsession/store.go -- Store.Validate -->
<!-- source: internal/component/web/auth.go -- SessionStore.validateToken -->
<!-- source: internal/component/lg/auth.go -- LGServer.callerSessionStillValid -->
<!-- source: internal/component/gnmi/auth.go -- Server.streamCallerAllowed -->
<!-- source: internal/component/mcp/streamable.go -- Streamable.authenticate -->

`ze doctor` reports `doctor-aaa-all-accounts-excluded` when every configured account is excluded from every registered door. Each refused attempt logs the account, service, and reason and increments `ze_aaa_login_service_refused_total{service}` (`ssh`, `web`, `looking-glass`, `rest`, `grpc`, `gnmi`, `mcp`, or `unknown`).
<!-- source: internal/component/aaa/doctor.go -- checkAAAAllAccountsExcluded -->
<!-- source: internal/component/aaa/login_profiles.go -- refuseLoginService, bindAAAMetrics -->

### Refused-login rate limiting

SSH password logins, the web interface, the gRPC API, MCP (`auth-mode secret` and `secret-list`), gNMI (`auth-mode user` and `secret`), the looking glass (`auth-mode user` and `secret`) and Prometheus HTTP Basic Authentication limit refused logins: 10 per minute for each client, with up to 4,096 clients tracked. An IPv4 client is one address. An IPv6 client is one /64 prefix, because a host chooses its own address inside that prefix; a link-local address counts alone. Clients that share one address, behind NAT for example, share one limit, so one of them can use it up for all.

An IPv4 client that reaches Ze through a NAT64 translator on the standard prefix `64:ff9b::/96` is counted by its IPv4 address. A translator that uses another prefix makes all its clients share the limit of one /64. A client that holds a larger IPv6 block than a /64 can move to another /64 of it and start with a new limit there. To keep such a client out, restrict the service with a [source access list](../source-access-lists/index.md).

SSH, the web interface, gRPC, MCP and Prometheus never limit a loopback client, because every process on the router and every tunnel into it shares that address. gNMI and the looking glass limit loopback like any other address. REST listens on loopback only and has no limit of its own.

**Behind a reverse proxy, limit logins on the proxy.** Ze sees the address of the proxy and not the address of the client behind it, and it does not read `X-Forwarded-For`. All the clients of a proxy on another host therefore share one limit, and refused logins from one of them can lock out all of them until the minute ends. A proxy or a tunnel that ends on the router connects from loopback. SSH, the web interface, gRPC, MCP and Prometheus do not limit the clients behind it, REST has no limit, and gNMI and the looking glass give them one shared limit. In each case, set a limit on refused logins for each client in the proxy, and let only the networks you manage the router from reach the proxy.

A successful login does not count. Once a client reaches the limit, Ze refuses its next attempts without checking the credential, a correct one included, until the minute ends.

A login that is still being checked holds a place in the limit until its check ends, so a client cannot try more passwords by sending them all at once. Its refused logins of the minute and its logins being checked together never pass 10. A login that finds every place held by logins still being checked waits up to 2 seconds for one. Each check that ends well makes room at once for the login that has waited longest. If no place becomes free, Ze refuses the login and asks the client to try again after 1 second instead of after the minute. Ze does the same at once when 64 logins of that client, or 1,024 of all clients, wait already. When refused logins reach the limit, Ze refuses every login of that client that still waits.

Correct logins sent together can therefore be refused too, when there are too many of them or when their checks are slow. A script that sends many requests should log in once and reuse its session: one SSH connection, or the web session cookie. A script that gets a refusal should wait for the time in `Retry-After`, or in the gRPC message, before it tries again.

A login counts when its password or secret was judged wrong. When a RADIUS or TACACS+ server does not answer, Ze asks the local user list. If the local list refuses the password, the login counts like any other refused login. If nothing could judge the password, for example because the local list cannot be read either, the login is refused and does not count.

**When a RADIUS or TACACS+ server stops answering, the first logins wait for it.** With the default settings, the login that finds the server silent waits 21 seconds for a RADIUS server, or 5 seconds for a TACACS+ server. All RADIUS servers together cost it at most 2 minutes. Ze then marks the server down, and later logins skip it. When every server is down, they go straight to the local user list. Ze checks the server at once, then every 30 seconds, and uses it again when it answers. `show aaa servers` lists the state of each one.

A login holds its place in the limit while it waits. Ten logins from one address that arrive before the server is marked down hold every place. The next login from that address to the same interface is refused after 2 seconds, even with a correct local password. The places are free again when those logins end. If Ze has no local user, there is no other method to ask, so every login still waits for the servers. The super-admin that `ze init` creates counts as a local user.

During that first wait, these ways in still work:

- An SSH public key of a local user. Ze asks no server about it.
- SSH and the web interface over loopback, `ze cli` on the router included. The limit does not apply there, but a password still waits for a server that is not marked down yet.
- A login from another client address. It waits for such a server too.

To shorten that first wait, lower `timeout` and `retries` for RADIUS, or `timeout` for TACACS+. These values cost a login 3 seconds for each silent RADIUS server and 2 seconds for each silent TACACS+ server. A server that needs longer than that to answer is then marked down.

```ze
set system authentication radius timeout 1
set system authentication radius retries 2
set system authentication tacacs timeout 2
```

The [RADIUS](../radius/index.md#server-order) and [TACACS+](../tacacs/index.md#when-the-servers-are-silent) guides say which requests still ask a server that is down.
<!-- source: internal/component/aaa/server_monitor.go -- ServerMonitor, ServerCheckInterval -->
<!-- source: internal/component/aaa/types.go -- ChainAuthenticator.Authenticate -->
<!-- source: internal/component/radius/client.go -- Client.exchange, Client.sendToServers -->
<!-- source: internal/component/radius/authenticator.go -- authBudget -->
<!-- source: internal/component/radius/config.go -- defaultTimeout, defaultRetries -->
<!-- source: internal/component/tacacs/client.go -- TacacsClient.sendToServers, TacacsClient.sendReceive, TacacsClient.dialContext -->
<!-- source: internal/component/ssh/pubkey.go -- authenticatePublicKeyResult -->

When all 4,096 places are held by clients whose logins are being checked at that moment, Ze also asks a new client to try again after 1 second.

Each interface keeps its own limit, and answers past it as follows:

- **SSH** refuses the password. SSH has no message for the time left, so the client sees the same refusal as for a wrong password. Public keys are never counted or limited, so an SSH agent that offers several keys before the right one logs in, and so does a key from an address whose passwords are refused.
- **gRPC** answers `ResourceExhausted` with the time to wait. A call with no `authorization` metadata is not counted.
- **Web interface** answers HTTP `429 Too Many Requests` with `Retry-After` and `Cache-Control: no-store`. The sign-in form and Basic Auth share one count, and the form shows a notice to wait a minute, or a second when other logins are still being checked. An open session keeps working, and a browser that sends no credential still gets the sign-in page.
- **MCP** answers HTTP `429` with the same two headers. A request with no bearer token is not counted, and neither is a refused OAuth token.
- **Prometheus** answers HTTP `429` with the same two headers. A request with no credential is not counted.
- **gNMI** answers gRPC `ResourceExhausted` and increments `ze_gnmi_login_refused_total{reason="limit"}` (invalid credentials increment `reason="credential"`). A request that offers no credential is refused but not counted.
- **Looking glass** answers HTTP `429 Too Many Requests` with `Retry-After` and `Cache-Control: no-store` (on `/lg/login`, `/api/looking-glass/*`, and `/.well-known/looking-glass/*`) and increments `ze_lg_login_refused_total{reason="limit"}` (invalid credentials increment `reason="credential"`). A request that offers no credential is refused but not counted.

Every interface in this list logs the logins it refuses this way with the code `doctor-login-limited`, the client, the time left, and the username when the login names one. Each writes at most one line a minute for each client. The next line for that client gives the number of refusals since the last line that were not logged, as `suppressed`. Clients that found no place among the 4,096 share one line. `show errors` lists the same code, at most once a minute for each interface.

The refused logins that used up the limit are in the [audit log](../audit/index.md), except those of Prometheus, which keeps no audit record. A login refused at the limit has no audit entry of its own on any interface.

<!-- source: internal/core/authlimit/limiter.go -- Limiter.Begin, Attempt.Fail, Attempt.Release, InFlightWait, NewRemoteOnly, extractClientKey, nat64Prefix -->
<!-- source: internal/core/authlimit/wait.go -- slotWait, maxClientWaiters, maxWaiters -->
<!-- source: internal/component/aaa/types.go -- ChainAuthenticator.Authenticate -->
<!-- source: internal/core/authlimit/report.go -- LogRefusal, LogUnauditedRefusal -->
<!-- source: internal/component/aaa/aaa.go -- Refused -->
<!-- source: internal/component/ssh/passwordauth.go -- authenticatePasswordResult -->
<!-- source: internal/component/web/auth.go -- checkLogin, writeLoginLimited -->
<!-- source: internal/component/api/grpc/server.go -- checkAuth, grpcRateLimitRefusal -->
<!-- source: internal/component/api/rest/server.go -- NewRESTServer -->
<!-- source: internal/component/mcp/streamable.go -- limitsLogin, authenticateLimited, writeLoginLimited -->
<!-- source: internal/component/telemetry/exporter/server.go -- basicAuthMiddleware, checkBasicAuth -->
<!-- source: internal/component/gnmi/auth.go -- checkUserAuth, checkSecretAuth -->
<!-- source: internal/component/lg/auth.go -- checkSecret, authenticateUser, writeRateLimited -->

## Logging in as a YANG user

Any `ze` CLI tool accepts a `--user`/`-u` flag to override the zefs
super-admin username. The password is read from `ze.ssh.password` (env
var) or, if stdin is a terminal, prompted interactively.

```
# As super-admin (default)
ze cli

# As alice, password from env (CI / scripts)
ZE_SSH_PASSWORD=secret ze cli --user alice

# As alice, password prompted (interactive)
ze cli -u alice

# Single command, then exit
ze cli -u alice -c "show version"
```

<!-- source: internal/component/cli/sshclient/client.go -- ReadCredentialsWithFlags -->

The same flag works on `ze bgp plugin cli`, `ze signal`, `ze config set`,
`ze config edit`, and `ze interface migrate`.

### The stored hash is a credential only over a local connection

Over a local SSH connection, Ze accepts the stored password hash itself as the
password. This is by design: the on-box `ze` CLI logs in this way with the hash
that `ze init` stored. It applies to **every local user**, the super-admin and
each `system authentication user` alike, whether the stored value is a bcrypt or
a SHA-crypt hash.

A connection is local when its peer is a loopback TCP address (`127.0.0.1` or
`::1`, the default `ze` dial) or a unix socket. Every other login refuses the
hash: SSH from another address, all web logins, and the REST and gRPC bearer
path. Those need the real password, which works from anywhere.

<!-- source: internal/component/ssh/passwordauth.go -- isLocalTransport, authenticatePasswordResult -->
<!-- source: internal/component/authz/auth.go -- LocalAuthenticator.Authenticate, CheckPassword -->

The consequence is that a stored hash is a working credential on the router
itself. Anyone who can read the hashes and open a connection to the SSH port
from the router can log in as any local user. A tunnel or proxy that ends on
the router's loopback address counts as local too. A copied hash alone is not a
login from another machine.

These measures protect the hashes:

- Ze writes the configuration and the `database/` store with mode 0600, so
  other accounts on the host cannot read them. A configuration file you create
  yourself keeps the mode you gave it, so set it to 0600.
- Read-only displays show `/* SECRET-DATA */` in place of the hash. An account
  permitted to edit the configuration can read it, and so can a gNMI caller
  permitted to `Get` the user's configuration.
- Backups and exported copies carry the hashes. Store them as you store
  passwords, and change the passwords if a copy leaks.

<!-- source: internal/component/config/mask.go -- MaskBcrypt -->
<!-- source: pkg/zefs/check_tree_unix.go -- checkFrameNode -->

### Copy or compare a login password in configuration mode

In a session with permission to commit the configuration, enter
`configure` and run `show system authentication user lab`. The `password`
line contains the full stored verifier, including its algorithm, cost and salt.
Ze generates bcrypt for a new login password and preserves an imported
SHA-crypt verifier verbatim.

To restore the login, copy the entire `password` line into the user's
configuration on the destination and commit it. The original password then
works there. You can compare that line across the source and the restored
configuration byte for byte. Independently setting the same plaintext password
on two machines can produce different hashes because each uses a fresh salt.

Read-only displays mask the verifier as `/* SECRET-DATA */`. Ze rejects this
marker if pasted into a configuration. The edit-authorized raw configuration
download is also available at `GET /config/download`.

<!-- source: internal/component/config/mask.go -- MaskBcrypt, RejectMaskedSecretLeaves -->
<!-- source: internal/component/web/editor_routes.go -- editorRoutes, GET /config/download -->

### Remote management listener guard

MCP, REST, gRPC and gNMI give no access to a caller that did not log in, on
loopback too, reads included. Ze starts MCP, REST and gRPC only when they have a
credential to check. gNMI in `auth-mode user` starts without a local user,
because the login server may be remote, and refuses every call until a login
succeeds. Two services can still answer without a login: the web interface in
insecure mode, on loopback only, and the looking glass in `auth-mode open`.

Off loopback, Ze also refuses to start gNMI, MCP or gRPC without TLS. REST has no
TLS and stays on loopback. The guard runs before any covered listener binds:

| Service | What permits a remote listener |
|---------|--------------------------------|
| Web in insecure mode | Disable insecure mode and configure users |
| MCP | Configure `auth-mode` (`secret` with `secret`, `secret-list` with `identity`, or `oauth`) and TLS (`environment mcp tls cert` and `key`). A secret alone permits a loopback listener only, whether it comes from the config, `--mcp-secret`, or `ze.mcp.secret` |
| gNMI | Configure `auth-mode` (`user`, the default, or `secret` with `environment gnmi secret` / `ze.gnmi.secret`) and TLS (`ze.gnmi.tls.cert`/`key` or `environment gnmi tls`). Authentication alone without TLS does not permit a remote listener |
| Looking glass | Configure an explicit `auth-mode` (`open`, `secret` with `secret`, or `user`; no default). In `secret` or `user` mode, every non-loopback endpoint requires TLS (both `tls false` and storeless HTTP fallback are refused off loopback) |
| REST API | None. REST carries credentials in clear text, so it listens on loopback only, with or without a token. For remote access, use a TLS reverse proxy or a tunnel on the router. REST does not limit refused logins, so [limit them on the proxy](#refused-login-rate-limiting) |
| gRPC API | Configure an API token, run `ze init`, or configure a `system.authentication.user`, and configure TLS (`environment api-server grpc tls-cert` and `tls-key`). Authentication alone does not permit a remote listener |

Literal addresses in `127.0.0.0/8` and `::1` count as loopback. Wildcard
addresses (`0.0.0.0`, `::`, or `:port`), empty addresses, DNS names, and even
the name `localhost` are treated as non-loopback because the guard fails closed
when it cannot prove an address is local.

Per-service [source access lists](../source-access-lists/index.md) (`allow-from` and
`deny-from`) are an additional transport gate checked at `Accept` before TLS
or login, never a replacement for authentication or TLS. Adding `allow-from` to
a non-loopback management listener never relaxes the exposure guard above; the
same authentication and TLS rules still apply.
<!-- source: internal/core/network/exposure.go -- Exposure.Plan -->
<!-- source: internal/core/sourceaccess/listener.go -- Listener.Accept -->

An unsafe web, MCP, REST, or gRPC listener migration on reload is rejected
before any listener changes; the service keeps its previous addresses. The
Looking Glass requires an explicit `auth-mode`: `auth-mode open` is an
intentionally public read-only service whose listeners may migrate to public
addresses, whereas `secret` and `user` modes require TLS on every non-loopback
endpoint. Its deployment guidance is in [Looking Glass](../looking-glass/index.md) and
[Public looking glass](../public-looking-glass/index.md).

`ze doctor '|' json` and `ze config validate` report the same exposure offline,
so you find it before you deploy. They apply the same rule as the boot guard
and print the same problem and reason. A non-loopback gNMI listener without TLS
gives `config-gnmi-invalid`, a looking-glass
config with missing/inconsistent `auth-mode` or non-loopback plaintext in
`secret`/`user` mode gives `config-lg-invalid`, and an MCP block with no
credential, or with a remote bind and no TLS, gives
`config-mcp-invalid`. A REST or gRPC server with no credential gives
`config-api-credential`. `ze doctor` also judges the gNMI listener as the daemon
resolves it, environment variables included, and reports an exposure that only
the environment creates under `doctor-gnmi-tls-material`.

A check that runs outside the daemon reads its own environment, not the
daemon's, so a listener published only in the daemon's environment is caught at
startup. It also cannot see `--mcp-secret`. For an MCP block with no credential
it prints this reason:

```
this check cannot see --mcp-secret, so the secret has to be in the configuration or in ZE_MCP_SECRET
```

A running daemon counts its own `--mcp-secret`. `ze doctor` asks the daemon first
and checks by itself only when no daemon answers. `ze config validate` asks the
daemon only about a config that declares an external plugin.

A configuration that enables REST or gRPC with no token and no user is reported
under `config-api-credential`. A user that `ze init` stored is a credential too,
but only the daemon can see it, so the answer depends on where the check runs:

| Check | Answer |
|-------|--------|
| A running daemon, for each commit and for `ze doctor` | Refused, unless the daemon has a stored user |
| `ze config validate` and `ze doctor`, outside the daemon | A warning. Ignore it if the router has a stored user |
| A commit in an editor that runs outside the daemon | Accepted with no warning. Check the file with `ze config validate` |

An MCP block with no credential is refused by every check in this table.
<!-- source: internal/component/doctor/local_route.go -- answerLocalWith, askDaemonDoctor -->
<!-- source: internal/component/config/cli/validate_route.go -- judgeConfigWithContext -->
<!-- source: internal/component/config/api_credential.go -- ValidateAPICredential, SetDaemonStoredUser -->
<!-- source: internal/component/config/mcp_target.go -- ValidateMCP -->
<!-- source: internal/component/cli/validator.go -- ConfigValidator.credentialErrors -->

<!-- source: internal/component/config/validate_semantic.go -- ValidateSemantics gNMI and MCP entries -->
<!-- source: internal/component/config/mcp_target.go -- MCPListenConfig.ExposureRefusals -->
<!-- source: internal/component/config/loader_extract.go -- GNMIListenConfig.Refusals, GNMIExposure, ResolveGNMIListener, MCPExposure -->
<!-- source: internal/component/gnmi/doctor.go -- gnmiExposureFindings -->

<!-- source: cmd/ze/hub/mgmt_guard.go -- filterMgmtListener, filterAPIConfig, mcpMgmtListener --> <!-- source: internal/core/network/exposure.go -- ListenAddrIsLoopback, Exposure.Plan, Exposure.Refusals -->
<!-- source: cmd/ze/hub/main.go -- management listener declarations and remedies -->
<!-- source: cmd/ze/hub/listener_migrate.go -- reload refusal -->

#### Upgrading from a release without the guard

The guard leaves exposed management listeners down at start while ze keeps
running, so a listener that served unauthenticated yesterday will not bind
today. Four changes affect an upgrade. Read them before you upgrade.

**A management listener with no credential to check is not started.** For MCP,
REST and gRPC, that includes a listener on `127.0.0.1` or `::1`. ze starts
normally so networking stays reachable, leaves only the refused listener down,
and logs and prints one block of three lines per breach under
`doctor-service-not-started`: the problem with the service and the address, the
reason, and the fix. Other listeners and services keep running. For example,
`ze start --mcp 9718` with no MCP credential prints:

```
refusing to start MCP on listener "127.0.0.1:9718" without authentication
a management listener serves nobody who did not log in, on 127.0.0.1 and ::1 too, and this one has no credential to check
fix: set environment mcp auth-mode secret and set environment mcp secret <secret>, or start ze with --mcp-secret <secret> or ZE_MCP_SECRET=<secret>, then restart ze: no single command restarts an unsupervised ze: run ze signal stop, then start ze again the way it was started (ze start, or ze start <config-file>)
```

When systemd runs Ze, the fix ends with `then restart ze: sudo systemctl restart
ze` instead.
<!-- source: internal/core/privilege/membership.go -- ThenRestart, RestartRemedy -->
<!-- source: cmd/ze/hub/mgmt_guard.go -- reportMgmtRefusals, withRestart -->

Apply the fix, then give the credential to each client. For REST and gRPC, set
`environment api-server token` or create a user with `ze init`. The setting
`auth-mode none` no longer exists for MCP or gNMI. `ze config validate` refuses a
config that uses it, as it refuses any unknown value: choose another mode.

**A remote MCP listener without TLS is not started.** A non-loopback MCP
listener with a shared `secret`, a `secret-list` or `oauth`, and no TLS stays down
at start while ze keeps running, reported under `doctor-service-not-started`
with the same block (`refusing to start MCP on non-loopback listener ...
without TLS`) and the fix `set environment mcp tls cert <cert.pem> and set
environment mcp tls key <key.pem>`. `ze config validate` and `ze doctor` print
the same block for the same config, and a live reload refuses the migration.

**The looking glass serves TLS by default.** A `looking-glass` server entry
with no `tls` leaf now serves `https://`, so a plaintext client fails the
handshake. Write `tls false` on each `server` entry that should keep
plaintext. One case still serves plaintext on its own: a box with no blob
storage that only inherited the default gets a warning naming `ze init` instead
of a failure, because a hardening default must not remove a working looking
glass. An explicit `tls true` on such a box is an error.

**A listener an env var starts now binds the address its block names.** An
`environment` block without `enabled true` supplies the address, the token and
the TLS settings of a service that `ze.web.enabled`, `ze.gnmi.enabled`,
`ze.looking-glass.enabled`, or `ze.api-server.rest.enabled` starts. Such a
listener bound `0.0.0.0` yesterday and binds the address the block names today,
so a service you reached from off-box through the wildcard default now answers
only where the block says. Name the address you want in the `server` entry to
publish the web, gNMI or looking-glass service off-box again. REST answers on
loopback only, whatever address the block names.

`environment.web insecure` is the one exclusion, because it removes
authentication. The block decides web authentication only when the block also
starts the server and names the listen address. In every other case the daemon
keeps authentication on and logs a WARN that names the leaf. Set
`ze.web.insecure=1` to remove web authentication from the environment.

Run `ze config validate` or `ze doctor '|' json` over the config first. Both
report the same exposure offline. Offline, neither reads the daemon's environment, so
check `ze.gnmi.listen`, `ze.mcp.listen`, and `ze.web.insecure` by hand.

<!-- source: cmd/ze/hub/mgmt_guard.go -- filterMgmtListener refusal message -->
<!-- source: cmd/ze/hub/api_infra.go -- resolveAPIListeners settings/listener split -->
<!-- source: cmd/ze/hub/service_lg.go -- buildLGService TLS default, explicit-vs-inherited fallback -->
<!-- source: cmd/ze/hub/main.go -- ExtractWebSettings branch, insecure exclusion and its WARN -->

### Authentication on reload

A config reload rebuilds the credentials of the running REST and gRPC servers.
Add a token, rotate it, remove it, or edit the user list, and the change takes
effect on the next reload. The daemon does not restart and the listeners do not
rebind, so open connections keep working.

The web, MCP, gNMI, and looking-glass servers choose their authentication
settings once, when they are built. A reload that changes web or MCP
authentication mode, a running gNMI server's `auth-mode`, `secret`, `tls.cert`,
`tls.key`, or config-driven `enabled` state, or a running looking glass's
`auth-mode` or `secret`, fails the whole commit before anything is applied and
names the restart remedy:

```
<service> cannot change its authentication while running: it is serving
<mode> and the config asks for <mode>; restart ze to apply it
```

The reload is refused before anything is applied. No listener moves and no
credential changes. Restart ze to apply that edit. An unchanged `open`-mode
looking glass can still migrate its listen addresses live, and live user,
profile, and `login-service` edits apply on reload to every surface without
restarting.

A reload that removes the last MCP credential is refused too, but its fix is not
a restart, because Ze would then not start MCP again. The fix keeps the
credential MCP checks now. For a shared secret it is:

```
fix: keep the secret MCP checks now: set environment mcp auth-mode secret and set environment mcp secret <secret>
```

For `secret-list` the fix names an identity, and for `oauth` the authorization
server. When MCP uses a shared secret from `--mcp-secret` or `ZE_MCP_SECRET`,
removing the configured secret changes nothing, and the reload is accepted.
<!-- source: cmd/ze/hub/mgmt_auth_reload.go -- mcpAuthReloader -->
<!-- source: internal/component/config/mcp_target.go -- MCPListenConfig.LacksCredential, MCPListenConfig.KeepCredentialFix -->

The MCP `enabled` leaf applies live on commit: setting `enabled false` or
removing the `environment mcp` block closes the running MCP listeners while
retaining the fixed boot credentials for a later re-enable. When `--mcp`,
`ze.mcp.listen`, or `ze.mcp.enabled` started MCP, that flag or environment
variable keeps MCP active even when the config block omits `enabled true`. A
reload that opens a listener without authentication or on a non-loopback address
without TLS is still judged by the listener guard below, while a service closing
all of its listeners (zero listeners) is never refused for missing login.
<!-- source: cmd/ze/hub/mgmt_auth_reload.go -- mcpAuthReloader -->
<!-- source: cmd/ze/hub/listener_migrate.go -- checkServiceExposure, (*listenerMigrator).buildChanges -->

A transport the config does not enable is never built, and a server that does
not run cannot refuse a reload. An `api-server` block that enables REST alone
reloads on the REST server, and says nothing about gRPC.

The listener guard runs again over the pair each service holds once the reload
applies, and it reads the rebuilt authentication rather than the mode the server
started with. A reload that would leave a running REST, gRPC or MCP server with
no credential is refused for that reason, on loopback too. The refusal restores the
credentials the reload had already installed, so the daemon keeps serving the
config it rolled back to.

<!-- source: cmd/ze/hub/mgmt_auth_reload.go -- markMgmtAuth, registerMgmtAuthReloaders -->
<!-- source: cmd/ze/hub/listener_migrate.go -- (*ListenerMigrator).checkAuthRebuildable, (*ListenerMigrator).applyAuthIntents, (*ListenerMigrator).checkReloadExposure -->
<!-- source: internal/component/api/rest/auth.go -- RESTServer.Authenticated -->
<!-- source: internal/component/api/grpc/server.go -- GRPCServer.Authenticated -->

### Tab completion (`ze completion`)

Tab completion runs silently in the shell and does not accept flags. To
have completions resolve as a non-super-admin user, set the env vars in
your shell profile:

```
export ZE_SSH_USERNAME=alice
export ZE_SSH_PASSWORD=...
```

Set **both**, or neither. Completion never prompts for a password: it runs while
you are typing, so a prompt would block the shell instead of asking a question
you could answer. With a username but no password there is no usable credential,
so completion stays silent and returns no peer completions. Other completion
still works; only dynamic peer names are missing.

If you would rather not keep a password in the environment, leave both unset and
completion resolves as the zefs super-admin, which needs no password.
<!-- source: internal/component/cli/sshclient/client.go -- LoadCredentialsNoPrompt -->

## SSH public key authentication

Users can authenticate to the SSH server with public keys instead of (or in
addition to) passwords. Each user can have multiple named keys.

### Adding a public key

Extract the base64 key data from an existing SSH public key file. Given a
key file like:

```
ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIGtK... alice@laptop
```

The three parts are: type, base64 data, comment. Configure the type and
base64 data in the user's `public-keys` block:

```ze-security-keys
system {
    authentication {
        user alice {
            password "$2a$10$..."
            profile admin
            public-keys laptop {
                type ssh-ed25519
                key AAAAC3NzaC1lZDI1NTE5AAAAIGtK...
            }
            public-keys workstation {
                type ssh-rsa
                key AAAAB3NzaC1yc2EAAAADAQABAAAB...
            }
        }
    }
    authorization {
        profile admin {
            run { default-action allow }
            edit { default-action allow }
        }
    }
}
```

The key name (`laptop`, `workstation`) is an identifier only. It appears in
no protocol exchange but helps distinguish multiple keys for the same user.

The user's `profile` must name a profile defined under `system authorization`;
`admin` is not an implicit allow-all profile. Key authentication and permission
to run a command are separate checks.

### Supported key types

| Type | Algorithm |
|------|-----------|
| `ssh-ed25519` | Ed25519 (recommended) |
| `ssh-rsa` | RSA |
| `ecdsa-sha2-nistp256` | ECDSA P-256 |
| `ecdsa-sha2-nistp384` | ECDSA P-384 |
| `ecdsa-sha2-nistp521` | ECDSA P-521 |
| `ssh-mldsa-44` | ML-DSA-44 (post-quantum) |
| `ssh-mldsa-65` | ML-DSA-65 (post-quantum) |
| `ssh-mldsa-87` | ML-DSA-87 (post-quantum) |

<!-- source: internal/component/ssh/yang/ze-ssh-conf.yang -- public-keys type -->

### Connecting with a key

Standard SSH clients work directly:

```
ssh -i ~/.ssh/id_ed25519 -p 2222 alice@router
```

### Password and key coexistence

A user can have both a password and public keys. The SSH server tries public
key authentication first; if no key matches, it falls back to password
authentication. The web UI uses passwords only; public keys are
SSH-specific.

### Scope

The `public-keys` list applies to users in the configuration only. The
super-admin created by `ze init` logs in with its password, or with a bootstrap
public key if one is stored under `meta/auth/local/authorized-keys`.

<!-- source: cmd/ze/hub/main_servers.go -- usersFromStore -->

<!-- source: internal/component/ssh/pubkey.go -- matchPublicKey -->
<!-- source: internal/component/ssh/ssh.go -- wish.WithPublicKeyAuth -->

## Why two leaves instead of auto-detecting the format

The canonical `password` leaf is marked `ze:bcrypt` -- the parser stores
the value verbatim and never tries to apply the `$9$` reversible
obfuscation used for other sensitive fields. A password hash is one-way;
mixing it with `$9$` would let an operator recover the password from the file.

If you write a literal plaintext directly on `password`:

```text
user alice {
    password "secret"     # WRONG -- not a password hash
}
```

then `ze config validate` emits a warning, the daemon logs a warning at
load, and the user cannot authenticate (the value is neither a bcrypt hash
nor a SHA-crypt hash, so no comparison can match). Use
`plaintext-password` (auto-hashed) or `ze passwd` (manual) instead.

<!-- source: internal/component/config/password_hash.go -- CheckBcryptLeaves -->

## Notes on plaintext lifetime

While an interactive `ze config edit` session is open, the plaintext value
of `plaintext-password` is held in-memory by the editor and persisted to a
zefs draft blob (mode 0o600) by `SaveDraft`. The plaintext is converted to
the bcrypt hash and the ephemeral leaf is removed at commit; the draft is
deleted afterward. Plaintext never appears in the canonical config file
nor in commit metadata, but does briefly live in the local `database/` store
during the editing session.

A config file you write yourself is the other path. Ze hashes it at load and leaves
your file as you wrote it, so the plaintext stays on disk until you replace it. Refer
to [Passwords in a config file](#passwords-in-a-config-file).
<!-- source: internal/component/config/loader.go -- LoadConfig, warnPlaintextOnDisk -->

bcrypt takes 72 bytes at most. The vendored library refuses a longer input with
`ErrPasswordTooLong` and hashes nothing, so no path stores a hash that matches
only a prefix. Every path reports the refusal as an error, and none of them warns
and continues.

| Path | What an oversize password does |
|------|--------------------------------|
| `ze passwd` | Prints `error: password too long (<n> bytes; bcrypt limit is 72)` and exits 1 |
| `ze config edit`, at commit | `hashPlaintextSibling` returns `<leaf>: password too long (<n> bytes; bcrypt limit is 72)`. The commit wraps it as `hash password: ...` and fails. The config file is not rewritten |
| `plaintext-password` in a config file | `LoadConfig` wraps the same error as `hash password: ...`. If the config stamp is newer than the binary, `RecoverConfig` tries a compatible rollback version first. Otherwise, if an earlier configuration has run on this router and validates, Ze runs that earlier configuration under `doctor-config-rescue`; it exits 1 only when none can run. A SIGHUP reload fails with `reload: parse config: hash password: ...` and the running configuration stays in place |

<!-- source: internal/component/config/password_hash.go -- hashPlaintextSibling -->
<!-- source: internal/component/config/loader.go -- LoadConfig -->
<!-- source: internal/component/cli/editor_commit.go -- CommitSession, ApplyPasswordHashing -->
<!-- source: internal/plugins/passwd/main.go -- runImpl -->
<!-- source: cmd/ze/hub/main_reload.go -- runReloadContext -->

## Things that do NOT work

| Attempt | Why it fails | Use this instead |
|---------|-------------|------------------|
| `ze cli --user alice` from a non-TTY script with no `ZE_SSH_PASSWORD` | No password source, error message names the env var | Set `ZE_SSH_PASSWORD` in CI |
| `--password` flag on `ze cli` | Not implemented -- passwords in argv leak to `ps` and shell history | Env var or interactive prompt |
| Passing a stored password hash as `ZE_SSH_PASSWORD` from another machine | Ze accepts a hash only over [a local connection](#the-stored-hash-is-a-credential-only-over-a-local-connection), where it works for every local user | Use the plaintext password |
| Forgetting to add the user, then trying to log in as them | Daemon authenticator has no entry, returns `SSH auth failure source=local` | Add user, reload config |

## Reference

| Symbol | Location |
|--------|----------|
| Base user and authorization YANG | `internal/component/authz/yang/ze-authz-conf.yang` |
| SSH listener and public-key augmentation YANG | `internal/component/ssh/yang/ze-ssh-conf.yang` |
| Public key matching | `internal/component/ssh/pubkey.go` |
| Commit-time hashing helper | `internal/component/config/password_hash.go` |
| Validator | `internal/component/cli/validator.go` |
| SSH server password handler | `internal/component/ssh/ssh.go` |
| Local authenticator | `internal/component/authz/auth.go` |
| Login-service registry | `internal/component/config/loginservice/registry.go` |
| Login-service gate and refusal counter | `internal/component/aaa/login_profiles.go` |
| Client credential resolver | `internal/component/cli/sshclient/client.go` |
| `ze passwd` | `internal/plugins/passwd/main.go` |


## Related tasks

- [Set up SSH keys](https://ze-software.net/release/master/guides/authentication/#ssh-public-key-authentication) — Add a key and connect with it.
- [Define access profiles](https://ze-software.net/release/master/guides/authorization/#defining-profiles) — Choose which commands a user may run.
- [Review audit records](https://ze-software.net/release/master/guides/audit/) — Find login failures and configuration changes.


## Feature overview

- [Operator Authentication](https://ze-software.net/release/master/features/#feature-authentication) — Manage local accounts and control which services each user can access.


## Implementation evidence

- [Login-Service Authorization](https://ze-software.net/release/master/reference/feature-status/#feature-login-service-authorization) — This status and test coverage apply to the whole feature.
- [Live Credential Revocation](https://ze-software.net/release/master/reference/feature-status/#feature-live-credential-revocation) — Check support, known limits and tests.
- [Password Weakness Warning](https://ze-software.net/release/master/reference/feature-status/#feature-password-weakness-warning) — Check support, known limits and tests.


## Browse

- [All guides](https://ze-software.net/release/master/guides/)
