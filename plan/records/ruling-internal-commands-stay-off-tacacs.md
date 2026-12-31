# Commands of Ze's own plugins never go to TACACS+

On 31 December 2026 Thomas was asked: "Shall I change Ze so that it no longer
asks the TACACS+ server about commands sent by its own plugins?" The proposal
put to him kept sending the accounting records of those commands to the server.

He answered: "yes, nothing should go to tacacs in that case, it is for human
and AI operator commands (cli, ssh, web, ..) not for internal route commands"

So neither an authorization request nor an accounting record leaves Ze for a
command that no operator gave. The part of the proposal that kept the records
is dropped.

## Why the question came up

With TACACS+ authorization on, Ze asked the server about each command that one
of its plugins sent to another. A server without rules for those names refused
them, and a neighbor of a route server or route reflector then waited 150
seconds and got no stored routes. With about three neighbors or more, the
request did not fit one TACACS+ argument of 255 bytes, so Ze refused it itself.

## How the line is drawn

| Who gives the command | Where it is judged | TACACS+ accounting |
|-----------------------|--------------------|--------------------|
| A person or an AI: CLI, SSH, web, MCP, REST, gRPC, gNMI | the TACACS+ server, as before | as before |
| A fleet hub that relays an operator's command to this device | the local profile that the device grants the hub, as before | as before |
| A plugin, named by its endpoint in the `bus` block, and the internal caller of Ze | Ze, by what the bus rules let that plugin send | none |

A program attached to the bus is a plugin by this rule, also when somebody else
wrote it: its endpoint has the same bus rules.
