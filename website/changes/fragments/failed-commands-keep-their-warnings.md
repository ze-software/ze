---
change: failed-commands-keep-their-warnings
topic: CLI
found-by: review
---

## Before

A command that failed over REST or gRPC returned its error alone, without the
data and warnings the command had given beside it. The config editor did not
show the warnings of an operational command, and an answer that was cut short
could pass as complete.

`ze config validate` reported `config-validator-unavailable` both when a check
could not run and when it ran and refused the configuration. When several BGP
peers lacked a grant a plugin needs, the refusal named only the first.

The completion hint for the next hop of a policy route showed an IPv6 example,
which policy routing refuses.

## After

REST and gRPC return the data and warnings of a failed command with its error. A
caller without permission still gets the refusal alone. The editor shows the
warnings, and reports an answer that was cut short as an error.

`ze config validate` reports `config-plugin-verify` for a check that ran and
refused, and keeps `config-validator-unavailable` for a check that could not
run. A missing-grant refusal names every peer to correct, and gives each fix
once.

The next hop of a policy route is typed as an IPv4 address.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
