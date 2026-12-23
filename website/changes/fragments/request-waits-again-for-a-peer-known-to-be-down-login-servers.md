---
journal: request-waits-again-for-a-peer-known-to-be-down 2026-12-22
topic: AAA
---

## Before

When every RADIUS or TACACS+ server had stopped answering, an operator's login
waited for them before Ze tried the local password. With the default settings
that wait is 21 seconds for one RADIUS server and 5 seconds for one TACACS+
server.

A login that waits counts towards the limit on refused logins from its address.
Several logins at once from one address could reach that limit, and the next one
was refused even with the right local password.

## After

The first login that a server leaves unanswered marks that server down, and
later logins skip it. When every server is down, a login goes straight to the
next login method, normally the local password. If there is no other method, Ze
still asks the servers.

Ze checks a server at once when it goes down, then every 30 seconds, and uses it
again as soon as it answers. The check is a login as the user `ze-server-check`
with a random password, so expect that name in the server's log.

`show aaa servers` lists each server with its state and why it is down. The log
carries a warning, and the report `doctor-aaa-server-down` stays active until
the server answers. There is nothing to configure.

A server that answers and refuses a login is not down: that refusal still ends
the login.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
