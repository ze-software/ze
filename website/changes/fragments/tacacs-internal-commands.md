---
change: tacacs-internal-commands
topic: TACACS+
feature: tacacs-aaa
pages: docs/guide/tacacs.md, docs/guide/authorization.md
compare: none: no comparison table covers the commands of Ze's own plugins
---

## Before

With `system authentication tacacs authorization true`, Ze asked the TACACS+ server
also about the commands that its own plugins send to each other. A server without rules
for those commands refused them. A neighbor of a route server or a route reflector then
waited 150 seconds and did not get the routes Ze already held. With about three
neighbors or more, one of these commands did not fit in a TACACS+ request, so Ze refused
it itself, whatever the server allowed. With `accounting true`, the server also got
records of these commands, which nobody had entered.

## After

The TACACS+ server judges and records what operators do, over the CLI, SSH, the web
interface, MCP and the APIs. Nothing about the commands of Ze's own plugins goes to the
server, so it needs no rule for them, and you can remove the rules you wrote for them.
The `send` rules of the `bus` block limit a plugin, also when no server answers and with
`strict-fallback true`. The same is true for an external program that runs as a bus
endpoint.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
