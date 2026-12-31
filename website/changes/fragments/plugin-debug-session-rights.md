---
change: plugin-debug-session-rights
topic: Security
feature: tacacs-aaa
pages: docs/guide/plugins.md, docs/guide/tacacs.md, docs/guide/authorization.md
compare: none: no comparison table covers the plugin debug session
found-by: review
---

## Before

Any user who could log in over SSH could open the plugin debug session that
`ze bgp plugin cli` uses, a user with the `read-only` profile included. The session had
the rights of a plugin, and the client chose those rights itself. Such a user could run
commands their profile denies, such as `request shutdown`, and send route updates to
neighbors. They could also read the configuration, with its shared keys and password
hashes. A TACACS+ server was asked about the commands, but under a name made for the
plugin, which begins with `~ze~r:`, and the records had that name and not the user's.

Such a user could also use up names that a plugin needs. Ze can hold 255 groups of event
names, and a session could take all that were free, until Ze was restarted. A session could
also claim an address family. A plugin for that family, started by a commit while the
session was open, was then refused.

The shell itself could run no command, because Ze refused each line. Its help and the
guide described words that the shell did not read, such as `subscribe-events`.

## After

To open the session, a user needs the right to run `plugin protocol`, a command that
changes state. The built-in `admin` profile has it and `read-only` does not. To give it to
another user, add an entry with `action allow` and `match "plugin protocol"` to the
`edit` section of their profile, or a rule on the TACACS+ server. Each command and each
route update of the session is now judged as the user's own and recorded under their
name. The session can also decode and encode routes. Ze refuses everything else it asks
for: the configuration, events, an address family, and event names of its own. A user who
is refused is told why.

In the shell, you type a Ze command and see the answer that a plugin gets. The shell runs
each command that the user may run, except to subscribe to events. It no longer asks for
address families. To watch events, use `ze cli -c "monitor event"`.

## Corrects

none

## Exposure

Exposed: every router with SSH enabled and at least one user who may not run every
command, with local profiles, RADIUS or TACACS+. That includes an administrator whose
profile or TACACS+ server denies some commands. The user had to log in first.
Not exposed: a router without SSH, or one where every user who can log in may run every
command.

## Upstream

none

## Asked by

none
