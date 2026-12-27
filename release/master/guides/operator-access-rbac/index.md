# Operator access with SSH and RBAC

Role-based access control (RBAC) lets you decide which commands each operator
can run. In Ze, you put the rules in a named profile and assign that profile
to a user. For example, the network operations centre (NOC) team can check
the router’s software version without permission to reset counters or change settings.

Start with Ze installed and the configuration store created by `ze init`.
We’ll keep `admin` for recovery, add a read-only account called `noc` and a
separate operator account, and enable Secure Shell (SSH) on local port 2222.

**Check the prompt before you use this profile.** On a Ze build that enforces
`config enter`, the `noc` account stays at `ze>` when it tries `configure`.
If you see `ze#`, the account can browse settings. Stop and check the Ze
version and the account’s other profiles before giving anyone access.

Ze SSH is an application management plane. The daemon terminates SSH itself and
starts a Ze command session. Your profile controls which commands you can run
and whether you can open the configuration editor. Local users, TACACS+, and
RADIUS all map back to Ze authorization profiles, audit, and accounting.

<!-- source: internal/component/authz/yang/ze-authz-conf.yang -- system.authentication.user base fields and system.authorization.profile -->
<!-- source: internal/component/ssh/yang/ze-ssh-conf.yang -- environment.ssh and public-keys augmentation -->
<!-- source: internal/component/authz/authz.go -- built-in profile behavior and fail-closed assignments -->
<!-- source: internal/component/config/password_hash.go -- ApplyPasswordHashing, at commit and at config load -->
<!-- source: docs/guide/tacacs.md -- TACACS+ fallback and profile mapping -->

## 1. Start from the Ubuntu install page

Follow [Build and install Ze on Ubuntu](../ubuntu-build-install/index.md) through `database/` creation. The commands below assume:

| Item | Value |
| --- | --- |
| Ze binary | `/usr/local/bin/ze` |
| Config directory | `/etc/ze` |
| Instance name | `edge-01` |
| Active config | `edge-01.conf` |
| SSH listener | `127.0.0.1:2222` |

If your instance name is different, change every `edge-01.conf` command to match it.

## 2. Decide the profiles

This page uses three local profiles.

| Profile | Run commands | Edit commands | Intended user |
| --- | --- | --- | --- |
| `admin` | allow all | allow all | recovery and senior operators |
| `version-check` | allow exactly `show version` | deny all | NOC operator checking the software version |
| `operator` | allow run commands | allow configuration changes only | operators allowed to change config through the editor |

The custom `version-check` profile denies commands by default in both sections.
Entry 10 uses a regular expression. The `^` and `$` mark the start and end of
the command, so the exception for `show version` does not allow `show health`.
Ze checks `clear` under `edit`, even when you type it at the operational prompt.

The `operator` profile allows the edit entry `config`. Every configuration
change is authorized by a string that starts with `config` (`config set`,
`config commit`, ...), on every surface: the SSH editor, the web editor and
terminal, and the REST and gRPC config sessions. So that one entry allows every
change in configuration mode, while the edit section's `default-action deny`
still refuses `clear`, `request` and the other commands that act on the box.
Ze checks `configure` as `config enter` and `commit` as `config commit`.
[Authorization](../authorization/index.md), "Configuration mode", lists the strings.
<!-- source: internal/component/cli/config_permission.go -- ConfigPermission -->

`request ai prompt` and `request ai chat` also evaluate
under `edit` (so built-in `read-only` denies them before any reverse SSH
channel opens). See [SSH-Forwarded AI Assistant](../ssh-ai-assistant/index.md) for the
reverse channel forwarding mechanics and threat model.
<!-- source: cmd/ze/hub/ssh_monitor_session.go -- admitSSHAILiveView -->

## 3. Build and load a set-format update

Use this block on a fresh lab instance. If these users or profiles already
exist, review their assignments first. Adding a profile does not remove
permissions granted by another one. Give `noc` only the `version-check` profile.

Run this in an interactive terminal. Enter a different password for each
account when prompted. The example binds SSH to loopback for local testing.

The commands below read the current active config from zefs, convert it to set format, append the SSH and RBAC changes, render the import file, validate the result, then load it back into zefs with one `ze config import` command. Unrelated existing config sections stay in the candidate because they came from `ze config cat`.

```ze-security-passwords-shell
set -euo pipefail

echo 'Choose the admin password'
ADMIN_HASH="$(/usr/local/bin/ze passwd)"
echo 'Choose the noc password'
NOC_HASH="$(/usr/local/bin/ze passwd)"
echo 'Choose the operator password'
OPERATOR_HASH="$(/usr/local/bin/ze passwd)"

umask 077
CONFIG_SET="$(mktemp)"
CONFIG_IMPORT="$(mktemp)"
trap 'rm -f "$CONFIG_SET" "$CONFIG_IMPORT"' EXIT

sudo /usr/local/bin/ze config cat edge-01.conf | /usr/local/bin/ze config migrate -o "$CONFIG_SET" -

cat >>"$CONFIG_SET" <<EOF
set environment ssh enabled enable
set environment ssh server main ip 127.0.0.1
set environment ssh server main port 2222
set environment ssh idle-timeout 600
set environment ssh max-sessions 32

set system authentication user admin password "$ADMIN_HASH"
set system authentication user admin profile admin
set system authentication user noc password "$NOC_HASH"
set system authentication user noc profile version-check
set system authentication user operator password "$OPERATOR_HASH"
set system authentication user operator profile operator

set system authorization profile admin run default-action allow
set system authorization profile admin edit default-action allow

set system authorization profile version-check run default-action deny
set system authorization profile version-check run entry 10 action allow
set system authorization profile version-check run entry 10 match "^show version$"
set system authorization profile version-check run entry 10 regex true
set system authorization profile version-check edit default-action deny

set system authorization profile operator run default-action allow
set system authorization profile operator edit default-action deny
set system authorization profile operator edit entry 10 action allow
set system authorization profile operator edit entry 10 match config
EOF

/usr/local/bin/ze config migrate -o "$CONFIG_IMPORT" format hierarchical "$CONFIG_SET"
/usr/local/bin/ze config validate "$CONFIG_IMPORT"
sudo /usr/local/bin/ze config import --yes --name edge-01.conf "$CONFIG_IMPORT"
sudo systemctl reload ze.service
```

If Ze is not managed by systemd yet, start it after importing:

```bash
sudo /usr/local/bin/ze start
```

## 4. Test each account

Use a separate interactive shell for these checks. Enter the password for
each account when prompted. First confirm that all three logins work.

```bash
export XDG_RUNTIME_DIR=/run/ze
/usr/local/bin/ze cli --user admin -c "help"
/usr/local/bin/ze cli --user operator -c "help"
/usr/local/bin/ze cli --user noc -c "show version"
```

The last command should print the running version. Next try two commands
as the same user. Run these on the lab router only. Resetting counters
would erase traffic measurements if the account had wider permissions.

```bash
/usr/local/bin/ze cli --user noc -c "show health"
/usr/local/bin/ze cli --user noc -c "clear interface counters all"
```

Each must return `error: command restricted by access control`. A login
failure or an unknown command proves nothing about the profile. If either
command succeeds, check the account’s other profiles and the active rules.

Finally, check whether `noc` can open the configuration editor. Start an
interactive session so you can see the prompt after the command.

```bash
/usr/local/bin/ze cli --user noc
```

Type `configure` at `ze>`. Look for the refusal and check that the prompt
still ends in `>`.

```text
ze> configure
command restricted by access control: config enter
ask an administrator for a profile whose edit section allows `config enter`
ze>
```

The `edit` section denies entry, so Ze never displays the configuration.
Typing an editor command such as `set` at `ze>` requires the same permission.
Run `show version` again to check that your session still works, then type
`exit`.

Repeat the interactive check as `operator`. The rule allowing `config` covers
`config enter`, so `configure` opens the editor at `ze#`. Type `exit` to
return to `ze>` without changing any settings.
<!-- source: internal/component/cli/model_commands.go -- dispatchCommandWords -->
<!-- source: cmd/ze/hub/session_factory.go -- buildSessionModelFactory -->

### How authorization decides

Once the configuration defines a `system.authorization` profile, or names one for an account, authorization is in use and it fails closed for a user the profiles do not cover. Naming a built-in profile such as `read-only` counts.

- A user who authenticates but resolves **no applicable profile** is **denied every command**, not granted access. Assign every account a profile. A profile reaches a local account through `system.authentication.user <name> profile ...`. It reaches a remote user through the TACACS+ privilege-level mapping (`tacacs-profile`), or through the Filter-Id in the RADIUS answer and the RADIUS `default-profile`.
- A box that neither defines nor names a profile allows every command to an account with no profile, except the [explicit-grant commands](../authorization/index.md#explicit-grant-commands-default-deny). That includes commands that change the router.
<!-- source: internal/component/config/infra/authz.go -- extractAuthzConfig, namedProfiles -->
<!-- source: internal/component/authz/register.go -- authorizeWithNilStore -->

There is a third state, and it is the one to plan for.

- When a backend cannot be BUILT, it is dropped and the chain composes without it. A RADIUS `source-address` that Ze cannot bind does this. The local backend then answers the login. The profiles above govern the command, so a box with local profiles keeps working to its own rules.
- When EVERY backend fails to build there is no chain. Nothing authenticates, ssh is not started, and every command is refused.

So local profiles are what carry a box through a broken central server. A box that leaves authorization to TACACS+ or RADIUS and declares none of its own has nothing to fall back to. That is the reason this guide has you define them.

`docs/architecture/aaa-tacacs.md` carries the mechanism.

The daemon log states which rule decided, so you can tell "denied by profile" from "denied because no profile applied":

```bash
journalctl -u ze.service -n 100 --no-pager | grep -i authorize
```

### The recovery account

The `admin` account created by `ze init` is the break-glass identity. It always keeps a path to the box, **even on a box that has authorization profiles configured but no `admin` user of its own** (for example one where the profiles were staged before the operator accounts, or a TACACS+/RADIUS-only box). Two independent recovery paths exist:

- The `ze init` bootstrap admin carries an internal, reserved recovery profile, so it is never locked out by a strict authorization default.
- Defining `set system authentication user admin profile admin` (as this guide does) makes `admin` a normal config account with an explicit profile.

A logged-in recovery session keeps the recovery profile while the `admin` account's own record stays the same. Changing the `admin` password, its profiles or its SSH keys, or removing the account, ends that authority at once; changing, adding or removing any other user does not. The check is the one web sessions use: each local user carries a generation that advances only when that user's own record changes (`stampLocalIdentityGeneration` in `cmd/ze/hub/aaa_lifecycle.go`, `AuthorizerForResult` in `internal/component/aaa/login_profiles.go`).

If you never want the bootstrap admin to authenticate, disable it explicitly with `meta/instance/admin-disabled`; accept that you then depend entirely on your configured accounts for access.

### Demo: Test a read-only account

We’ll use role-based access control (RBAC) to allow only show version. Watch what happens when noc types configure. If you see ze#, the recording predates the editor entry check. That build lets noc read settings.

[Download the asciicast recording](../../../../assets/demos/rbac.cast?v=97e73b65da) · [Plain-text transcript](../../../../assets/demos/rbac.txt?v=abd08aaeb3)

Recorded with Ze a16790b4c3 on macOS and Linux using Ze recorder. Duration: 3 minutes 2 seconds.

```console
$ ze config show rbac.conf system authorization profile version-check
run {
    default-action deny
    entry 10 {
        action allow
        match "^show version$"
        regex enable
    }
}
edit default-action deny

$ ze config show rbac.conf system authentication user noc | grep '^profile '
profile version-check

$ ze cli --user noc -c 'show version'
The response shows the running Ze version.

$ ze cli --user noc -c 'show health'
error: command restricted by access control

$ ze cli --user noc -c 'clear interface counters all'
error: command restricted by access control

$ ze cli --user noc
ze> configure
ze# set system host check-only
command restricted by access control: config set

The account can enter the editor and browse the configuration. It cannot change the hostname. Use this profile only for someone who may read the configuration.
```


## 5. Add SSH public keys

Each public key has a local name, a key type, and the base64 body of the SSH public key. The key value is the middle field of a line from `~/.ssh/id_ed25519.pub`.

```ze-security-key-shell
set -euo pipefail

ALICE_KEY="$(cut -d' ' -f2 /home/alice/.ssh/id_ed25519.pub)"

umask 077
CONFIG_SET="$(mktemp)"
CONFIG_IMPORT="$(mktemp)"
trap 'rm -f "$CONFIG_SET" "$CONFIG_IMPORT"' EXIT

sudo /usr/local/bin/ze config cat edge-01.conf | /usr/local/bin/ze config migrate -o "$CONFIG_SET" -

cat >>"$CONFIG_SET" <<EOF
set system authentication user operator public-keys alice-laptop type ssh-ed25519
set system authentication user operator public-keys alice-laptop key "$ALICE_KEY"
EOF

/usr/local/bin/ze config migrate -o "$CONFIG_IMPORT" format hierarchical "$CONFIG_SET"
/usr/local/bin/ze config validate "$CONFIG_IMPORT"
sudo /usr/local/bin/ze config import --yes --name edge-01.conf "$CONFIG_IMPORT"
sudo systemctl reload ze.service
```

## 6. Add TACACS+ later

Keep local accounts for emergency access. This example maps TACACS+ privilege
level 15 to `admin` and level 1 to a profile that permits only `show version`.
Replace `SHARED_SECRET` with the server key. Each server needs a
`source-address`, the address Ze connects from; `auto` lets the operating
system choose it. If you already configured
`version-check` with these permissions, omit the first five lines when
appending the settings to your configuration.

```ze
set system authorization profile version-check run default-action deny
set system authorization profile version-check run entry 10 action allow
set system authorization profile version-check run entry 10 match "^show version$"
set system authorization profile version-check run entry 10 regex true
set system authorization profile version-check edit default-action deny
set system authentication tacacs server 10.0.0.1 port 49
set system authentication tacacs server 10.0.0.1 key SHARED_SECRET
set system authentication tacacs server 10.0.0.1 source-address auto
set system authentication tacacs timeout 5
set system authentication tacacs authorization enable
set system authentication tacacs accounting enable
set system authentication tacacs-profile 15 profile admin
set system authentication tacacs-profile 1 profile version-check
```

TACACS+ authentication is tried before local bcrypt. A server rejection stops the chain. A server outage falls back to local authentication, so break-glass local users can still log in. `strict-fallback true` does not block that login; it makes command *authorization* fail closed (deny) during a TACACS outage instead of falling back to the local RBAC profiles.

## 7. Operational checks

```bash
export XDG_RUNTIME_DIR=/run/ze
/usr/local/bin/ze show audit
/usr/local/bin/ze show aaa accounting
/usr/local/bin/ze show warnings
```

Use `admin` to recover from a broken profile, then correct the config in zefs, validate it, and reload.

To also restrict management access by client source IP or shared
`policy address-group`, configure `allow-from` and `deny-from` on
`environment ssh` (and the web, REST, gRPC, gNMI, and MCP containers). Source
access lists run before login and never replace RBAC or authentication; plain
commits that would lock out your own session are refused unless confirmed with
`commit confirmed`. See [Service source access lists](../source-access-lists/index.md).
<!-- source: internal/component/ssh/yang/ze-ssh-conf.yang -- uses policy:source-access -->
<!-- source: internal/core/sourceaccess/commit_guard.go -- CheckCommitLockout -->

## 8. Remove an operator

Delete the user from `system.authentication.user` and reload. The removal takes
effect at once on every credential surface: the web password, the web session
cookie the browser still holds, the SSH password, the SSH public key,
`Bearer <user>:<pass>` over REST and gRPC, and the user logins of gNMI and the
looking glass in `auth-mode user`. The daemon does not restart, and the
24-hour web session TTL is a ceiling rather than the only test.

Removal governs NEW connections. A session that is already open outlives it until
the connection closes, because an operator may be editing their own account. A
session a TACACS+ or RADIUS backend granted is not revoked by the local user
list, which never authenticated it.

Two streams are the exception. Ze ends an open gNMI `Subscribe` `STREAM` and an
open looking-glass event stream when their local user is removed, changes
credentials or loses the login door.
<!-- source: internal/component/gnmi/auth.go -- Server.streamCallerAllowed -->
<!-- source: internal/component/lg/auth.go -- LGServer.callerSessionStillValid -->

Withdrawing a login door obeys the same rules. Edit a `system authorization login-service`
set or change an account's `login-service` leaf and reload. Open SSH sessions,
open gRPC streams, and open web SSE streams survive until the connection closes.
A web `ze-session` cookie is refused at once with HTTP 401 on the next request.
This applies to both local sessions and remote sessions that carry a
`login-service` set.
The next MCP POST from a named principal whose set excludes `mcp` is refused at
once with HTTP 401.
<!-- source: cmd/ze/hub/aaa_lifecycle.go -- liveAcceptedLocalUsers, publishAcceptedLocalIdentity, checkAcceptedLocalLoginService -->
<!-- source: internal/component/web/auth.go -- SessionStore.validateToken, webSession -->
<!-- source: internal/component/ssh/pubkey.go -- authenticatePublicKeyResult -->
<!-- source: internal/component/mcp/streamable.go -- Streamable.authenticate -->


## Related tasks

- [Configure login](https://ze-software.net/release/master/guides/authentication/) — Set up a local account or SSH key.
- [Define access profiles](https://ze-software.net/release/master/guides/authorization/#defining-profiles) — Choose which commands a user may run.
- [Review audit records](https://ze-software.net/release/master/guides/audit/) — Find login failures and configuration changes.


## Feature overview

- [Operator Access](https://ze-software.net/release/master/features/#feature-operator-access) — Limit access to router commands by operator role.


## Implementation evidence

- [CLI Commands](https://ze-software.net/release/master/reference/feature-status/#feature-cli-commands) — This status and test coverage apply to the whole feature.
- [Login-Service Authorization](https://ze-software.net/release/master/reference/feature-status/#feature-login-service-authorization) — This status and test coverage apply to the whole feature.


## Browse

- [All guides](https://ze-software.net/release/master/guides/)
