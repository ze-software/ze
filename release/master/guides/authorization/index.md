# Authorization

Ze uses profile-based command authorization (RBAC) to control which
commands each user can execute. Profiles are defined in the daemon
configuration alongside user accounts. Each user is assigned one or more
profiles; each profile contains ordered rules that allow or deny
commands.

Authorization is separate from authentication. Authentication (covered
in `authentication.md`) decides *who the user is*. Authorization decides
*what they can do*. Named `login-service` sets under `system authorization`
sit beside `profile` and decide *which login doors* an account can enter.

## Concepts

### Profiles

A profile is a named set of authorization rules. Each profile has two
sections:

| Section | Governs | ReadOnly flag |
|---------|---------|---------------|
| `run` | Operational (read-only) commands: the read verbs `show`, `monitor` and `resolve`, plus the noun-first roots `validate`, `help`, `system`, `plugin` and `rib` | `true` |
| `edit` | Entry into the configuration editor and commands such as `clear`, `set`, `delete`, `request`, `commit`, `update`, `create`, `send`, `debug`, `cache`, and everything else | `false` |

The dispatcher classifies commands automatically by their leading verb.
You do not choose which section a command falls into.

The read verbs are not listed twice. `IsReadOnlyPath` asks
`command.IsReadOnlyVerb`, which reads the verb's role out of `command.Verbs`,
so a verb whose role changes there changes the section its commands land in.
The five noun-first roots predate the verb-first grammar and are the only names
this decision holds of its own.
<!-- source: internal/component/command/verbs.go -- Verbs, verbRole, IsReadOnlyVerb -->
<!-- source: internal/component/plugin/dispatch/command.go -- IsReadOnlyPath, LegacyReadRoots -->

### Entries

Each section contains an ordered list of numbered entries. Each entry
has:

| Field | Type | Description |
|-------|------|-------------|
| `number` | uint32 | Sequence number controlling evaluation order (lowest first) |
| `action` | `allow` or `deny` | What to do when this entry matches |
| `match` | string | The pattern to match against the command |
| `regex` | boolean | If `true`, `match` is a Go regular expression. If absent or `false`, `match` is a prefix. |

### Default action

Each section has a `default-action` (`allow` or `deny`). When no entry
matches the command, the default action applies.

### Evaluation order

1. The dispatcher resolves the command and determines which section
   applies (run or edit).
2. Entries are evaluated in ascending `number` order.
3. The **first matching entry wins**. Its action is the verdict.
4. If no entry matches, `default-action` applies.

When a user has multiple profiles, the profiles are evaluated in
assignment order. The first profile with a matching entry wins. If no
profile has a matching entry, the first profile's `default-action`
applies.

### What happens when a backend will not build

The rules above assume a chain. Where a BACKEND failed to build, it is dropped
and the chain composes from the rest.

These rules then still apply. The first authorizer any surviving backend
contributed decides. Where the local backend survived, that is the local RBAC
store this page describes.

A RADIUS `source-address` that Ze cannot bind puts a daemon in that state. So
does any other error while the chain is built.

Where EVERY backend failed there is no chain, and then **every command is
refused.** Nothing was installed to consult, and no session exists to ask: ssh
is not started either, because nothing can authenticate.

<!-- source: internal/component/aaa/types.go -- backendRegistry.Build -->
<!-- source: cmd/ze/hub/aaa_lifecycle.go -- liveAAABundleAuthorizer -->

## Matching rules

### Prefix matching (default)

When `regex` is absent or `false`, the `match` string is compared as a
**case-insensitive prefix with word-boundary enforcement**.

A match string of `"show rib"` matches:

- `show rib` (exact)
- `show rib rpf family ipv4/unicast address 192.0.2.1` (prefix + space boundary)
- `show rib | limit protocol bgp | limit peer 10.0.0.1` (prefix + pipe arguments)
- `SHOW RIB | status` (case insensitive)

It does **not** match:

- `show ribs` (no word boundary after "rib")
- `show` (match string is longer than the command)
- `show route` ("route" is not "rib" + space)

**The key insight: prefix matching authorizes the command stem, not the
arguments.** When you allow `"show rib"`, all subcommands and pipe
operations that follow (such as `rpf`, `| best`, `| limit protocol bgp`,
`| limit peer <sel>`, or `| status`) are implicitly permitted. This is the
standard network OS approach: authorize the command, not every parameter.

### Regex matching

When `regex` is `true`, the `match` string is a Go regular expression
(the `regexp` package syntax). The regex is tested with `MatchString`,
meaning it matches anywhere in the command unless you anchor it with `^`
and `$`.

A regular expression ignores case, as a prefix does, because the dispatcher
runs a command typed in any case: `"^restart$"` matches `RESTART`. A leading
`(?i)` is accepted and changes nothing. To compare one part with its letters as
typed, such as a name that differs from another only by case, write that part as
`(?-i:Edge-A)`. An allow entry on `Edge-A` without that group therefore also
grants the command on `edge-a`. A character class ignores case too: `[A-Z]`
matches a lower-case letter and `[^A-Z]` matches none.
<!-- source: internal/component/authz/authz.go -- compileEntryRegexp -->

Examples:

| Pattern | Matches | Does not match |
|---------|---------|----------------|
| `"^show bgp (peer\|rpki)( \|$)"` | `show bgp peer`, `show bgp rpki`, `show bgp peer \| limit ip 10.0.0.1` | `show bgp rs`, `show bgp irr` |
| `"peer .* show"` | `peer 10.0.0.1 show`, `peer myrouter show` | `peer 10.0.0.1 list` |
| `"^restart$"` | `restart` | `restart now` |
| `"^clear (bgp\|counters)"` | `clear bgp peer1`, `clear counters all` | `clear l2tp session` |

An entry whose regular expression does not compile, or whose `match` is empty,
cannot be compared with a command. A `deny` entry then denies every command that
reaches it, and an `allow` entry grants nothing. The entries before it keep
deciding. You meet this only when Ze starts on such a configuration: it starts,
and the log and `ze doctor` name the entry and the command that corrects it.
`ze config validate`, a commit and a reload refuse the configuration.

The same holds for a prefix that is not written as a command line is. The line has
one space between two words and none at its ends, and it quotes a word only when
the word is empty or holds white space, a quote or a backslash:

| Meant for | `match` that begins no line | `match` to write |
|-----------|-----------------------------|------------------|
| every peer | `"request peer "` | `"request peer"` |
| the peer `edge1` | `"request peer \"edge1\""` | `"request peer edge1"` |

A name that holds a space needs its quotes: the peer `edge 1` is written `match
"request peer \"edge 1\""`. Without them Ze reads two words, and accepts the entry.
<!-- source: internal/component/authz/authz.go -- LinePrefix, writtenAsLine -->
<!-- source: internal/component/aaa/command_args.go -- CanonicalCommand -->

When the broken `deny` entry is in the `edit` section of your own profile, it can
also refuse the correction, because `config set` and `config commit` reach it.
Log in with [the recovery account](../operator-access-rbac/index.md#the-recovery-account)
and type the correction there, or correct the configuration file and reload Ze.
<!-- source: internal/component/authz/authz.go -- Entry.matches -->
<!-- source: internal/component/config/infra/register.go -- init -->

**Use prefix matching when you can.** It is simpler, faster, and covers
most real-world policies. Use regex only when you need to restrict which
sub-commands are allowed under a common prefix, or when the command
structure requires non-prefix patterns.

## What string gets matched

The authorization check receives the **line as the dispatcher reads it**:
the words typed, every argument and pipe operation included, with a few
rewrites. On a command whose usage shows a mandatory `<selector>`, the selector
is written in that place, however it was typed:

| Typed | Matched as |
|-------|------------|
| `clear bgp rib in selector 192.0.2.9` (the form MCP, REST, gRPC and the web admin form can send) | `clear bgp rib in 192.0.2.9` |
| `clear bgp rib out family ipv4/unicast 192.0.2.9` | `clear bgp rib out 192.0.2.9 family ipv4/unicast` |
| `clear 192.0.2.9 bgp rib in` | `clear bgp rib in 192.0.2.9` |
| `request peer pause 192.0.2.9` | `request peer 192.0.2.9 pause` |

Any other mandatory value that a command shows between its words is written in its
place too, as described below the next table.

A word that a command's default selector takes is written in its
pipe form, so `show l2tp session 7` is matched as `show l2tp session | limit
id 7`. On a command its owner opens to protocol providers (`show rib` is the
command built for this), the one word that selects a protocol is written as
`| limit protocol <p>`, and that stage moves first among the `| limit`
stages: `show rib bgp | limit family ipv4/unicast` and `show rib | limit
family ipv4/unicast | limit protocol bgp` are both matched as `show rib |
limit protocol bgp | limit family ipv4/unicast`. An entry that matches `show
rib | limit protocol bgp` therefore governs every spelling of that line.

**An entry on the words after the selector matches no line.** The last row above
is why: with the selector written in its place, no line begins with `request
peer pause`. An entry whose `match` is `request peer pause`, allow or deny,
therefore never applies, and neither does `send bgp withdraw` or `update bgp
peer prefix`. Write the selector's place into it:

| Intended for | Entry that applies |
|--------------|--------------------|
| allow `request peer pause` on every peer | `regex true`, `match "^request peer [^ \"]+ pause( \|$)"` |
| deny `request peer pause` on every peer | `regex true`, `match "^request peer .+ pause( \|$)"` |
| `request peer pause` with the selector 192.0.2.9 | `match "request peer 192.0.2.9 pause"` |
| every `request peer` command with the selector 192.0.2.9 | `match "request peer 192.0.2.9"` |

The dispatcher runs a command typed in any case, and Ze writes the words that name
the command in its own letters before it compares an entry: `REQUEST peer Edge1
PAUSE` is matched as `request peer Edge1 pause`. The value of a `| limit` stage is
written as Ze prints it: an address typed as `2001:DB8:0::1` is matched as
`2001:db8::1`, so write it that way in an entry. Every other word, such as the peer
name `Edge1`, keeps the letters typed, and both kinds of entry ignore case.
<!-- source: internal/component/command/tail_judgment.go -- judgeDeclaredLimits -->
<!-- source: internal/component/command/tail_judgment.go -- spellCommandWords -->

The two regular expressions differ because a selector that holds a space is
written in quotes in the line. The deny form covers such a selector. The allow
form matches no quote, so it leaves every quoted selector to the default action.
The deny form also refuses another command whose text holds the word, such as
`request peer edge1 disable will pause soon`.

A line that types any other value between the words of a command names no command,
and is refused before authorization: `request bgp-rib plugin restart` does not run
`request plugin restart`. The same holds for a second value typed there beside the
selector (`request 192.0.2.9 peer ipv4/unicast refresh`). A line that gives the
selector twice is refused before authorization too.

Some commands show a value between their words that is not a selector, and an entry
is written with the value in that place. `create interface name <name> address <prefix>`
is covered by `match "create interface name uplink"` for one interface. The `dummy name`,
`bridge name` and `veth name` forms are other commands, with entries of their own,
such as `match "create interface dummy name anycast"`.

Such a value can also be typed after the command, and Ze writes a mandatory one in its
place before it compares an entry: `update fleet divergence name adopt edge-01
version <v>` is matched as `update fleet divergence name edge-01 adopt version <v>`.
An entry that names the value therefore covers both lines, and an entry that leaves it
out, such as `create interface name address` or `update fleet divergence name adopt`, never
applies. To cover every value, write a regular expression with `regex true`, as for the
peer above: `match "^request config artifact .+ set( |$)"` for a deny entry, `match
"^request config artifact [^ \"]+ set( |$)"` for an allow entry. An entry that ends in
front of the value, such as `match "request config artifact"`, covers every command
that begins with those words.

An optional value is compared where it is typed: `delete agent skill agent all` and
`delete agent all skill` need an entry each.

A value that follows the command is compared as typed: `request plugin restart
bgp-rib` and `request plugin restart name bgp-rib` run the same command, and MCP, REST,
gRPC and the web admin form send the second. Cover both with `regex true`, `match
"^request plugin restart (name )?bgp-rib( |$)"`.

**An entry compares the text of the selector and never works out which peers it
names.** An entry that denies `clear bgp rib out 192.0.2.9` does not match the
same command typed with `*`, with the pattern `192.0.2.*`, with a list such as
`192.0.2.7,192.0.2.9`, with the exclusion `!192.0.2.7`, with that peer's name,
with its port (`192.0.2.9:179`), or with a space inside quotes (`" 192.0.2.9"`),
and each of those also acts on 192.0.2.9. To confine a user to some peers,
set `default-action deny` in the `edit` section and write one `allow` entry for
each selector the user may type. A `deny` entry on one peer in a section that
allows everything else does not confine anybody.

The provider that answers such a line is reached through its hidden command,
which is not authorized again, so it needs no entry of its own. An operator
who types the hidden command is refused, with the line that selects the
provider as the fix. A line the dispatcher refuses while it reads it, such
as a `| limit` value of the wrong type, is refused before authorization.
<!-- source: internal/component/command/dispatch_line.go -- readDispatchLine, DispatchLine.TypedTokens -->
<!-- source: internal/component/plugin/dispatch/provider_forward.go -- forwardToProvider, hiddenProviderRefusal -->
<!-- source: internal/component/plugin/dispatch/command.go -- Dispatch -->
<!-- source: internal/component/plugin/dispatch/selector_keyword.go -- placeSelector, placePathValues -->

For peer-scoped commands dispatched through the typed command system,
the canonical authorization string prepends `"peer"` to the command
tokens (but not the peer selector value itself). For example, if a
plugin dispatches command `"show routes"` scoped to peer `"10.0.0.1"`,
the authorization string is `"peer show routes"`, not
`"peer 10.0.0.1 show routes"`.

For operational commands entered at the CLI (the common case), the
authorization string is that line as read: `show bgp peer`,
`clear counters`, etc. Configuration mode is different, and the next section
covers it.
<!-- source: internal/component/plugin/dispatch/command.go -- isAuthorized -->

**Every command now starts with its verb, so profile entries must too.** The bare
forms that once worked without a verb (`bgp summary`, `system memory`, `daemon
reload`) were removed from the command tree. Prefix matching is anchored at the
start of the typed string, so an entry whose `match` is `bgp` no longer covers
`show bgp`. Review any denylist entry keyed on a bare form: it silently
stops covering the command it was written for. Write `show bgp`, `show system`,
and `request reload` instead.
<!-- source: internal/component/cli/client/verb_tree.go -- BuildVerbCommandTree, verbContextPath -->
<!-- source: internal/plugins/signal/main.go -- Commands table ExecCommand column -->

### Commands for one network instance

`show network instance red rib` runs `show rib` in the
[network instance](../network-instances/index.md) `red`. Ze compares two lines with your
entries:

1. The command without the instance, `show rib`, decides the right, as if you had
   typed it. An entry that allows or denies `show rib` therefore covers every
   instance, and needs no change when you add one.
2. The full line can then only refuse. Ze reads the entries again, in order. A `deny`
   entry that matches the full line and not `show rib` refuses the command. An `allow`
   entry that matches the full line ends the check. `default-action` is not used.

To refuse one instance, put a `deny` entry on it beside the entry that allows the
command:

| Intended for | Entry |
|--------------|-------|
| deny every `show` command in `red` | `match "show network instance red"` |
| deny `show rib` in `red` only | `match "show network instance red rib"` |
| deny every command in `red` | `regex true`, `match "^[a-z]+ network instance red( \|$)"` |

An `allow` entry for the full line grants nothing on its own, because the first
comparison never reads it. To give a user one instance only, allow the command, allow
the full line for that instance, and then deny the others:

| Order | Action | `match` |
|-------|--------|---------|
| 10 | `allow` | `"show network instance red rib"` |
| 20 | `deny` | `"show network instance"` |
| 30 | `allow` | `"show rib"` |

This user can still type `show rib`, which answers for the default instance. The
entry at 20 also refuses the list of instances, `show network instance`. The names of
instances keep the letters typed, and both kinds of entry ignore case.

For a user who cannot run `show network instance`, Tab offers no instance name, the refusal
of an unknown name lists none, and the [Routes page](../web-interface/index.md#workbench-routes-page)
of the web interface offers none. That page offers an instance only to a user who can also
run `show route` and has no `deny` entry for `show network instance <name> route`.

The answers of other commands can still hold a name: `show rib` in the column `table`,
`show ddos | incidents` in `network-instance`, and the archive of `request support archive`.
Deny these commands too if the user must not see the names.

The support archive also holds the routes of every instance, whoever collects it. A `deny`
entry for `show network instance red` does not take the routes of `red` out of it. So
allow `request support archive` only for a user who may see every instance.
<!-- source: internal/component/web/page_ip_routes.go -- readableInstances -->
<!-- source: internal/plugins/ddos/observe/store.go -- incident -->
<!-- source: internal/component/support/support.go -- collectRoutes -->
<!-- source: internal/component/plugin/dispatch/instance_command.go -- deniesInstance -->
<!-- source: internal/component/authz/full_line.go -- Store.DeniesFullLine, Section.judgeFullLine -->
<!-- test: cmd/ze/hub/aaa_full_line_test.go TestInstanceDenyThroughEachAuthorizer -->

### Configuration mode

Ze checks entry into the interactive editor separately from each change. Each
change is authorized by a permission string from a fixed table, judged in the
`edit` section. The SSH session editor, the web editor, the web terminal and
the REST and gRPC config sessions use the same strings, so one profile entry
governs a change on every surface.

| Editor verb | Permission string |
|-------------|-------------------|
| `configure`, direct editor login or automatic entry in the terminal | `config enter` |
| `set`, `activate`, `resume` | `config set` |
| `delete`, `deactivate` | `config delete` |
| `commit` | `config commit` |
| `discard` (`discard session` included) | `config discard` |
| `rollback` | `config rollback` |
| `rename` | `config rename` |
| `copy`, `insert` | `config add` |
| `save`, `load` | `config save` |
<!-- source: internal/component/cli/config_permission.go -- ConfigPermission -->

The SSH and web terminals check `config enter` in the profile’s `edit`
section before opening the editor. The same check applies when you type
`set` at `ze>` or request the editor with `ze config edit` over SSH. For a
named configuration the permission includes the name, for example
`config enter branch.conf`. The daemon’s own configuration uses `config enter`.

**Review existing profiles before upgrading.** A prefix rule for `config`
already includes entry. If your profile denies by default and grants only
specific changes such as `config set`, add `config enter` to keep interactive
access. To keep a user out of the editor, leave entry denied and check their
other profiles for broader grants. Review operational commands separately
in the `run` section.

Entry lets the user browse settings with `show`, `edit`, `up` and `top`.
Each change still needs its own permission. For example, `top set ...`
needs `config set`. Ze checks `run <command>` as the operational command it runs.

When the profiles load, Ze logs a warning for each prefix entry that matches neither a
command nor one of these permission strings, and `ze doctor` reports the same entry
under `doctor-authz-match-unknown-command`. Both say what the entry does not do, why,
and what to write:

```
authorization entry 10 of profile ops refuses nothing: no command line begins with "request config artifact set"
the command is written request config artifact <artifact> set, and Ze compares an entry with the value in that place
fix: match "^request config artifact .+ set( |$)" with regex true, or one entry for each value
```

An allow entry `grants nothing` in place of `refuses nothing`. For an entry that names
no command, such as a misspelled `confg set`, the reason is `Ze knows no command that
begins with these words`, and the fix is the command that lists the ones it knows.
An entry that is empty or not written as a command line is gets no such warning: the
start reports it with its profile, as described under "Regex matching".

The check covers the words of the command and a value between them, so `request peer
192.0.2.9 pause` is known, and `request peer pause` and `create interface name address`,
which leave out the value, are reported. It does not judge the words after the
command, so an entry `show rib bgp` is not reported although no line begins with it.
Neither is `delete container volume name instance web`, which matches no line because Ze
writes the volume behind `name`, in front of the instance. An entry `config`, `config
commit` or `config commit client-edge.conf` is known.
<!-- source: internal/component/config/infra/authz.go -- unknownMatchEntries, matchesConfigPermission -->
<!-- source: internal/component/config/infra/authz_match.go -- commandForms, entryReaches, unknownMatchEntry.refusal, matchFix -->
<!-- source: internal/component/config/infra/authz_match_doctor.go -- checkAuthzMatch -->
<!-- test: internal/component/config/infra/authz_match_refusal_test.go TestUnknownMatchEntrySaysWhatToWrite -->

An SSH session that edits another stored configuration than the daemon's own,
such as a hub editing a client's configuration with `ze config edit
client-edge.conf`, adds the configuration's name to the string:
`config commit client-edge.conf`. Prefix matching keeps an entry `config` or
`config commit` covering it, and an entry that names the file restricts that
file alone. This profile lets its user change the daemon's configuration and
edit `client-edge.conf`, but refuses a commit of `client-edge.conf`:

```ze-security-profile
edit {
    default-action allow
    entry 10 {
        action deny
        match "config commit client-edge.conf"
    }
}
```
<!-- source: cmd/ze/hub/session_factory.go -- buildSessionModelFactory -->

Ze adds the name as it is, with no quotes around it. A prefix cannot name a
configuration whose name holds a quote, a backslash, a tab, a space at its end or
two spaces in a row: validation refuses the entry. Write it with `regex true`, as
in `match "^config commit my  router[.]conf$"`.
<!-- source: internal/component/cli/config_permission.go -- authorizeConfigVerb -->

A refused change prints `command restricted by access control:` followed by
the permission string, then `ask an administrator for a profile whose edit
section allows <permission>`. Nothing changes:
not the candidate, not the stored configuration, not the running one.

An SSH session with no authorizer refuses editor entry and every change. A daemon with no
`system.authorization` stays permissive (see "Fail-closed behaviour" below).
The console of `ze start --cli`, and `ze config edit` in file mode (`-f`) or
backup mode (`--backup`), authenticate nobody and keep every verb.
`ze config edit` in session mode connects to the daemon over SSH, so it is
authorized like any SSH session.
<!-- source: cmd/ze/hub/service_ssh.go -- sshSessionPolicy -->
<!-- source: internal/component/config/cli/cmd_edit.go -- runStoredEditor, runBackupModel -->

### The plugin debug session

`ze bgp plugin cli` opens a session that speaks the plugin protocol over SSH. A user
needs the permission string `plugin protocol` in the `edit` section to open it. No
command has that name, so `system command list` does not show it. Each command given in
the session is judged by the same profile as the user's other commands. The permission
gives no command, no route, no event and no part of the configuration by itself. See
[plugins.md](../plugins/index.md#who-may-open-it-and-what-it-may-do).
<!-- source: internal/component/plugin/server/operator_session.go -- admitAdHocSession, identifyCommand -->
<!-- source: internal/component/config/infra/authz.go -- matchesConfigPermission -->

### Web pages that a command grants

Some web pages act on the device without running a command. They are
judged by the Ze command that does the same thing, in the section that
command lands in. The gokrazy management UI at `/gokrazy/` is one: its update
handlers need `update system firmware apply` and its reboot handler
`request reboot`, both judged in `edit`. The table of every page is in
[appliance.md](../appliance/index.md), "The gokrazy management UI".
<!-- source: internal/component/gokrazy/gate.go -- forwardedPages -->

## Configuration

### Defining profiles

Profiles are defined under `system > authorization`:

```ze
system {
    authorization {
        profile admin {
            run {
                default-action allow
            }
            edit {
                default-action allow
            }
        }
        profile noc {
            run {
                default-action allow
                entry 10 {
                    action deny
                    match "show audit"
                }
            }
            edit {
                default-action deny
                entry 10 {
                    action allow
                    match "clear interface counters all"
                }
            }
        }
        profile monitoring {
            run {
                default-action deny
                entry 10 {
                    action allow
                    match "show bgp"
                }
                entry 20 {
                    action allow
                    match "show interface"
                }
            }
            edit {
                default-action deny
            }
        }
    }
}
```

Here `noc` can run every read command except `show audit`, and one command that
changes state: `clear interface counters all`. A `clear`, `request` or other
command that changes state is judged in `edit`, so an entry for it under `run`
decides nothing.
<!-- source: internal/component/plugin/dispatch/command.go -- IsReadOnlyPath -->

### Assigning profiles to users

Profiles are assigned in the `system > authentication > user` block.
Each user has a `profile` leaf that takes a list of profile names:

```ze-security-users
system {
    authentication {
        user alice {
            password "$2a$10$..."
            profile [ admin ]
        }
        user bob {
            password "$2a$10$..."
            profile [ noc ]
        }
        user grafana {
            password "$2a$10$..."
            profile [ monitoring ]
        }
    }
}
```

Each name is a profile defined under `system authorization` or one of the
[built-in profiles](#built-in-profiles), `admin` and `read-only`, which need no
definition. Commit and `ze config validate` refuse any other name.

### TACACS+ profile mapping

For TACACS+ authenticated users, profiles are assigned by privilege
level using `tacacs-profile`:

```ze
system {
    authentication {
        tacacs-profile 15 { profile [ admin ]; }
        tacacs-profile 1  { profile [ read-only ]; }
    }
}
```

See `tacacs.md` for full TACACS+ configuration.

### Login-service sets

Define named login-service sets under `system authorization login-service` beside `profile`. Each set lists the registered login doors (`ssh`, `web`, `rest`, `grpc`, `mcp`, `gnmi`, `looking-glass`) that an account can authenticate through. The RADIUS server in this example needs a `source-address`, the address Ze sends from; `auto` lets the operating system choose it.

```ze-security-login
system {
    authorization {
        login-service ops-ssh-web {
            service [ ssh web ]
        }
        login-service api-only {
            service [ rest grpc ]
        }
        login-service no-login {
        }
    }
    authentication {
        user alice {
            password "$2a$10$..."
            profile [ admin ]
            login-service ops-ssh-web
        }
        user grafana {
            password "$2a$10$..."
            profile [ monitoring ]
            login-service api-only
        }
        tacacs-profile 15 {
            profile [ admin ]
            login-service ops-ssh-web
        }
        radius {
            server 10.0.0.1 {
                port 1812
                key "$9$encrypted-key"
                source-address auto
            }
            default-profile [ read-only ]
            login-service ops-ssh-web
        }
    }
}
```
<!-- source: internal/component/authz/yang/ze-authz-conf.yang -- system.authorization.login-service, system.authentication.user.login-service -->
<!-- source: internal/component/tacacs/yang/ze-tacacs-conf.yang -- system.authentication.tacacs-profile.login-service -->
<!-- source: internal/component/radius/yang/ze-radius-conf.yang -- system.authentication.radius.login-service -->

The `login-service` leaf on `user`, `tacacs-profile`, and `radius` is a YANG leafref to `system authorization login-service` with `require-instance true`. Commit and `ze config validate` reject any reference to an undefined set and list the defined sets. Each `service` value is validated against the login services registered in this build.
<!-- source: internal/component/config/validators.go -- LoginServiceValidator -->
<!-- source: internal/component/config/loginservice/registry.go -- Names, Registered -->

Omitting `login-service` on an account or remote mapping admits that account on every door. Assigning a `login-service` set with an empty `service` list (`no-login` above) denies every checked door. Refer to [Authentication](../authentication/index.md#login-service-authorization) for surface coverage, reload behavior, and the recovery account rule.
<!-- source: internal/component/aaa/login_profiles.go -- CheckLoginService, CheckLoginSet -->

## Built-in profiles

Ze provides two built-in profiles that can be referenced without
defining them in the configuration: a user's `profile`, a `tacacs-profile`'s
`profile` and the RADIUS `default-profile` may name them, and a RADIUS
server may send their names. If you define a profile with the same name,
your definition replaces the built-in one.

Authorization is in use once the configuration defines a profile or names
one, a built-in one included. From then on every built-in profile you did not
redefine is in force beside your own, and [fail-closed
behaviour](#fail-closed-behaviour) applies.
<!-- source: internal/component/authz/authz.go -- builtinProfiles, Store.InstallBuiltinProfiles -->
<!-- source: internal/component/config/infra/authz.go -- extractAuthzConfig, namedProfiles -->

### `admin`

Allows everything. Both `run` and `edit` default to `allow` with no
entries.

### `read-only`

Allows operational reads, including `show data check`. The profile denies
`config enter`, so `configure` leaves you at the operational prompt. It also
denies configuration changes and commands such as `restart`, `kill`, `clear`,
`debug`, `delete data key`, `update data key`, `update data config` and
`request data repair`. Use a narrower profile if the user needs only
[`show version`](../operator-access-rbac/index.md).
<!-- source: internal/component/plugin/dispatch/command.go -- IsReadOnlyPath -->
<!-- source: internal/test/fixture/storage_live_authz_fixture.go -- storageLiveAuthzReadOnly -->

| Section | Default | Entries |
|---------|---------|--------|
| `run` | `allow` | 10: deny `restart`, 20: deny `kill`, 30: deny `clear`, 40: deny `debug` |
| `edit` | `deny` | (none) |

## Common patterns

### Allow specific commands only (allowlist)

Set `default-action deny` and add `allow` entries for each permitted
command:

```ze-security-authorization
profile monitoring {
    run {
        default-action deny
        entry 10 {
            action allow
            match "show rib | limit protocol bgp"
        }
        entry 20 {
            action allow
            match "show bgp rpki"
        }
    }
    edit {
        default-action deny
    }
}
```

This user can run `show rib bgp` (authorized on its canonical line
`show rib | limit protocol bgp`, with or without pipe operations such as
`| limit peer 10.0.0.1`) and `show bgp rpki`, but nothing else.

### Deny dangerous commands (denylist)

Set `default-action allow` and add `deny` entries for commands to block.
Commands that change state are judged in `edit`, so deny them there:

```ze-security-authorization
profile noc {
    run {
        default-action allow
    }
    edit {
        default-action allow
        entry 10 {
            action deny
            match "request reboot"
        }
        entry 20 {
            action deny
            match "clear"
        }
    }
}
```

This user can also open the configuration editor and commit, because the `edit`
default is `allow`. To refuse that, add a `deny` entry that matches `config`.

### Allow a command family but deny a specific sub-command

Use entry ordering. Lower-numbered entries are evaluated first:

```ze-security-profile
run {
    default-action deny
    entry 10 {
        action deny
        match "show rib rpf"
    }
    entry 20 {
        action allow
        match "show rib"
    }
}
```

Entry 10 blocks `show rib rpf` (and anything starting with
that prefix). Entry 20 allows all other `show rib` commands. Order
matters: if entry 20 came first, it would match `show rib rpf`
before entry 10 could deny it.

### Restrict sub-commands with regex

When prefix matching is too broad, use regex to allow only specific
sub-commands:

```ze-security-profile
run {
    default-action deny
    entry 10 {
        action allow
        match "^show bgp (peer|rpki)( |$)"
        regex true
    }
}
```

This allows `show bgp peer` and `show bgp rpki` (with or
without trailing arguments or pipes) but denies `show bgp rs` or
`show bgp irr`.

### Multiple profiles

A user can be assigned multiple profiles. They are evaluated in list
order; the first profile with a matching entry wins:

```ze-security-password
system {
    authentication {
        user ops {
            password "$2a$10$..."
            profile [ restricted ops-extra ]
        }
    }
    authorization {
        profile restricted {
            run {
                default-action deny
                entry 10 {
                    action allow
                    match "show bgp"
                }
            }
            edit { default-action deny; }
        }
        profile ops-extra {
            run {
                default-action deny
                entry 10 {
                    action allow
                    match "show interface"
                }
            }
            edit { default-action deny; }
        }
    }
}
```

For user `ops`, the command `show bgp peer` matches entry 10 in
`restricted` (allow). The command `show interface` matches no entry in
`restricted`, and matches entry 10 in `ops-extra` (allow). An unmatched
command like `show health` falls to the first profile's default (deny).

## Fail-closed behaviour

Authorization is in use once the configuration defines a profile under
`system authorization`, or names one in a user's `profile`, a
`tacacs-profile`'s `profile` or the RADIUS `default-profile`, a built-in
profile included. From then on every user with no applicable profile is
**denied all commands**: a local user with no `profile` list, and a remote
login whose profile names match no profile Ze holds. This prevents an
unassigned user from silently becoming admin-equivalent.

When the configuration neither defines nor names a profile, authorization is
not in use and every command is allowed to a session whose login named no
profile, except the explicit-grant commands below, which no user is granted
then.

A login that names profiles is judged by them even then. A RADIUS server's
Filter-Id is read at login, so a RADIUS-only box with no `system
authorization` block still receives profile names: the built-in `admin` and
`read-only` profiles judge them exactly as they would on a box that
configures authorization, and any other name grants nothing. A RADIUS user
sent `Filter-Id = read-only` is refused `clear interface counters all`, and a
user sent a name Ze does not hold is refused every command. Each such name is
logged as a warning and raised in `ze show errors` under
`doctor-authz-profile-unknown`, at most once a minute per name, with the
command that defines it:

```console
set system authorization profile <name> run default-action allow
```

| State | Empty username | Known user, no profile | Known user, profile assigned | Login named profiles (RADIUS Filter-Id) |
|-------|----------------|----------------------|------------------------------|-----------------------------------------|
| No profile defined or named | Allow all | Allow all | N/A | Evaluate built-in profiles; unknown names grant nothing |
| A profile defined or named | Deny | Deny | Evaluate profiles | Evaluate profiles; unknown names grant nothing |
<!-- source: internal/component/config/infra/authz.go -- extractAuthzConfig: nil store when no profile is defined or named -->
<!-- source: internal/component/authz/authz.go -- Store.authorize: empty identity and no applicable profile deny -->
<!-- source: internal/component/authz/register.go -- authorizeWithNilStore, StoreAuthorizer.BindProfiles, StoreAuthorizer.AuthorizeExplicit -->
<!-- source: internal/component/authz/login_profiles.go -- SessionStore, builtinStore, loginProfilesHeld, reportUnknownProfile -->
<!-- source: cmd/ze/hub/aaa_lifecycle.go -- liveLocalProfileAuthorizer, acceptedLocalGenerationProfileFallback, liveAAABundleProfileAuthorizer -->

### Explicit-grant commands (default-deny)

Sensitive commands that expose secret material register `RequireExplicitAuthz`
and `NotReadOnly`. Today `show pki certificate bundle pem confirm | limit name <name>`
uses this gate.

### Fleet command relay

Before a hub relays a command to a managed device, `AuthorizeFleetRelayClass`
checks both that the caller may see the device (`AuthorizeFleetDevice`) and that
the caller's hub profile grants the requested relay class. Every class check
projects a canonical state-changing line evaluated against the **`edit`** section
(never `run`):

| Class | Projected line for device `edge-01` | Admits |
|-------|-------------------------------------|--------|
| `read` | `request fleet command device edge-01 run` | Read-only commands, monitors, completion, and help |
| `operate` | `request fleet command device edge-01 operate` | Any command the device's own `relay-profile` allows |
| `console` | `request fleet command device edge-01 console` | Opening a per-device console session |

- **Read-only commands vs. class checks:** `request fleet command device ...`
  starts with `request`, so both `run` and `operate` are classified in the
  `edit` section at the dispatcher as well as in `AuthorizeFleetRelayClass`.
  `monitor fleet command ...` starts with `monitor` (read-only at stream
  admission), and is then checked against the `read` projection in `edit`
  before anything reaches the device.
- **Built-in profiles:** The built-in `read-only` profile grants none of the
  three relay classes (because `edit` defaults to deny), while `admin` grants
  all three. An authorizer that does not implement `aaa.LocalScopeAuthorizer`
  fails closed.
- **Hub vs. device authorization:** A hub profile gates which devices and relay
  classes a hub operator may target; the device's own `relay-profile`
  independently bounds which commands actually execute on that device. For relay
  commands, the hub authorizer receives the words of the inner command line as
  typed (both quoted and unquoted, both on execution and on Tab completion),
  so a hub-side `match` entry compares typed words literally (for example `show bgp`
  does not match `show network instance red bgp`, and TACACS+ receives the typed
  case), whereas the device's `relay-profile` evaluates the resolved command.
- **Fleet diagnostic tools & relay task answers/retries:** Starting
  `request fleet tool id <tool> run <devices>` checks the caller's device scope,
  requires `read` relay class (`request fleet command device <dev> run`) per
  target (marking targets without `read` as Failed if at least one runnable target
  remains, or refusing the whole start if none do), and evaluates
  `Dispatcher.IsAuthorized` for `request fleet command device <dev> run "<cmd>"`
  on every runnable target (including remote TACACS+ policy) without writing extra
  accounting records. Both `diagnostic-run` and `relayed-command` tasks declare
  `TaskAnswerVisibilityRelayRead`: reading a target's stored answer in
  `show fleet task` or the web UI requires `read` relay class on that device, and
  reading a `relayed-command` task's typed command line requires `read` relay class
  on at least one visible target. `request fleet task id <id> retry` re-checks
  those per-device rights and preconditions at retry time.

```ze
system {
    authorization {
        profile fleet-operator {
            run {
                default-action deny
                entry 10 { action allow; match "show fleet device | limit name edge-01" }
            }
            edit {
                default-action deny
                entry 10 { action allow; match "request fleet command device edge-01 run" }
                entry 20 { action allow; match "request fleet command device edge-01 console" }
            }
        }
    }
}
```
<!-- source: internal/component/aaa/command_args.go -- FleetRelayCommandBase, FleetRelayClassTokens -->
<!-- source: internal/component/managed/hub/fleet_visibility.go -- FleetDeviceScope.AllowsRelayClass, AuthorizeFleetRelayClass -->

An explicit-grant command always defaults to deny. It refuses unconfigured
RBAC, `default-action allow` (including `admin`), `read-only`, and the recovery
account. It also refuses shared or unauthenticated API callers, internal RPC,
and plugin endpoints without an explicit compiled bus grant. Broad prefixes
(such as `show` or `show pki`) and wildcard regexes (such as `.*`) do not grant
access.

To allow private-key bundle export, add an explicit `allow` entry in the
profile's `edit` section. Write either the canonical command path (for all
certificates) or the certificate-scoped form (for one certificate):

```ze
system {
    authorization {
        profile pki-exporter {
            run {
                default-action allow
            }
            edit {
                default-action deny
                entry 10 {
                    action allow
                    match "show pki certificate bundle pem"
                }
            }
        }
        profile pki-dev1-only {
            run {
                default-action allow
            }
            edit {
                default-action deny
                entry 10 {
                    action allow
                    match "show pki certificate bundle pem confirm | limit name dev-1"
                }
            }
        }
    }
}
```

A `deny` entry with a lower sequence number overrides a later `allow` entry.
When TACACS+ command authorization is enabled, Ze sends the command tokens of an
operator over RFC 8907. If the server is unreachable and strict fallback is off, Ze falls back
only to local explicit-grant evaluation.

## Validation

`ze config validate` checks that:

- Every profile has a non-empty name
- Every entry has a non-empty `match` string
- Every prefix is written as a command line is: no space at either end, no two in
  a row outside quotes, and no quotes around a word that needs none
- No two entries of a section have the same number (`10` and `010` are one
  number). A start on such a section asks the `deny` entry first
- Regex entries compile without errors
- Every profile a user's `profile`, a `tacacs-profile`'s `profile` or the
  RADIUS `default-profile` names is defined under `system authorization` or
  built in (`admin`, `read-only`)

```
$ ze config validate myconfig.conf
configuration valid
```

A commit and a reload run the same checks. An invalid regex pattern is refused
with the entry, the reason and the correction:

```
authorization profile "test", run entry 10: "[broken" is not a regular expression Ze can read (missing closing ])
no command can be compared with it, so the entry cannot decide anything; Ze names one such entry at a time
fix: set system authorization profile test run entry 10 match "<a regular expression>"
```

`show config validation <file> | json` reports it under the code
`config-authz-profile`, with the reason in `help` and the correction in `fix`.
<!-- source: internal/component/config/infra/authz.go -- validateAuthorizationProfile, uncomparableEntry -->

## Things that do NOT work

| Attempt | Why it fails | Use this instead |
|---------|-------------|------------------|
| Matching on IP addresses with prefix mode | Prefix matches the command stem, not individual tokens in the middle | Use `regex true` with a pattern like `"^show bgp peer [\|] limit ip 10\\.0\\.0\\.1$"` |
| Using `match "show"` to allow all show commands and denying specific ones with higher entry numbers | The first match wins; entry 10 `allow "show"` matches before entry 20 `deny "show bgp secret"` | Put the more specific `deny` entry at a lower number than the broader `allow` |
| Expecting regex to be anchored by default | Go regex `MatchString` matches anywhere in the string; `"restart"` matches `"show restart status"` | Anchor explicitly: `"^restart( \|$)"` |
| Referencing a profile name that does not exist | Commit and `ze config validate` refuse it with `no profile "<name>" is configured: name one of "<names>"` (`default-profile` for RADIUS), listing the defined profiles and the built-in `admin` and `read-only`, which are always accepted. A user's `profile`, a `tacacs-profile`'s `profile` and the RADIUS `default-profile` declare the `authz-profile` reference source | Define the profile in the same commit, or name one that exists |
| Referencing an undefined `login-service` set or unregistered service name | Commit and `ze config validate` refuse undefined set references through the leafref. They also reject unregistered or compiled-out service names and list offered services | Define the set under `system authorization login-service` and use only services offered by this build |

## Reference

| Symbol | Location |
|--------|----------|
| YANG schema | `internal/component/authz/yang/ze-authz-conf.yang` |
| Profile evaluation | `internal/component/authz/authz.go` |
| Store (thread-safe registry) | `internal/component/authz/authz.go` |
| StoreAuthorizer adapter | `internal/component/authz/register.go` |
| Canonical command builder | `internal/component/aaa/command_args.go` (`CanonicalCommand`, `ExplicitAuthorizer`, `AuthorizeExplicit`) |
| Read-only verb classification | `internal/component/plugin/dispatch/command.go` (`IsReadOnlyPath`) |
| Dispatcher authorization check | `internal/component/plugin/dispatch/command.go` (`isAuthorized`, `isAuthorizedExplicit`, `isAuthorizedCommandArgs`) |
| Configuration-mode permission table | `internal/component/cli/config_permission.go` (`ConfigPermission`) |
| SSH editor authorizer binding | `cmd/ze/hub/session_factory.go` (`buildSessionModelFactory`) |
| Built-in admin profile | `internal/component/authz/authz.go` (`builtinAdminProfile`) |
| Built-in read-only profile | `internal/component/authz/authz.go` (`builtinReadOnlyProfile`) |
| Built-in profile list, installed in every store | `internal/component/authz/authz.go` (`builtinProfiles`, `builtinProfileNames`, `Store.InstallBuiltinProfiles`) |
| Profile name reference source (`authz-profile`) | `internal/component/authz/profile_reference.go` (`ProfileReferenceSource`, `profileReference`), registered in `internal/component/authz/register.go` |
| Store built when a profile is defined or named | `internal/component/config/infra/authz.go` (`extractAuthzConfig`, `namedProfiles`) |
| Values of every leaf naming a reference source | `internal/component/config/yang/reference_source.go` (`Validator.ReferenceSourceValues`) |
| Login-service registry | `internal/component/config/loginservice/registry.go` (`Register`, `MustRegister`, `Names`, `Registered`, `Lookup`) |
| Login-service validator | `internal/component/config/validators.go` (`LoginServiceValidator`) |
| Login-service gate | `internal/component/aaa/login_profiles.go` (`CheckLoginService`, `CheckLoginSet`, `SetAcceptedLoginSets`) |

<!-- source: internal/component/authz/authz.go -- Entry.matches, Section.evaluate, Store.AuthorizeExplicit -->
<!-- source: internal/component/authz/register.go -- StoreAuthorizer -->
<!-- source: internal/component/aaa/command_args.go -- CanonicalCommand, ExplicitAuthorizer, AuthorizeExplicit -->
<!-- source: internal/component/plugin/dispatch/command.go -- IsReadOnlyPath, isAuthorized, isAuthorizedExplicit -->


## Feature overviews

- [Web Workbench](https://ze-software.net/release/master/features/#feature-web-workbench)
- [Audit Trail](https://ze-software.net/release/master/features/#feature-audit-trail)
- [Operator Access](https://ze-software.net/release/master/features/#feature-operator-access)
- [TACACS+ AAA](https://ze-software.net/release/master/features/#feature-tacacs)
- [Operator Authentication](https://ze-software.net/release/master/features/#feature-authentication)
- [RADIUS Login](https://ze-software.net/release/master/features/#feature-radius)


## Main guides

- [Web Workbench guide](https://ze-software.net/release/master/guides/web-interface/)
- [Audit Trail guide](https://ze-software.net/release/master/guides/audit/)
- [Operator Access guide](https://ze-software.net/release/master/guides/operator-access-rbac/)
- [TACACS+ AAA guide](https://ze-software.net/release/master/guides/tacacs/)
- [Operator Authentication guide](https://ze-software.net/release/master/guides/authentication/)
- [RADIUS Login guide](https://ze-software.net/release/master/guides/radius/)


## Browse

- [All guides](https://ze-software.net/release/master/guides/)
