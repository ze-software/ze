# Ruling: `system { log { ... } }` Block and Operator-Facing Logging Subsystem Names

- **Date:** 2026-12-24
- **Owner:** Thomas Mangin
- **Subject:** Placing logging under `system { log { ... } }` with output-type sub-blocks and `subsystem` overrides, dropping ExaBGP env backward-compatibility constraints on Ze subsystem names, and removing internal implementation words like `reactor` from operator-facing subsystem names.

## Ruling

Stated on 2026-12-24 (voice-transcribed), while reviewing logging placement and subsystem names:

> System syslog
> If we have something, it should be system log and something like the type under
> log. Can you propose a configuration section which is complete so I can see it?

After reviewing the proposed `system { log { ... } }` configuration with `subsystem`:

> In that case I will accept it. The name of the subsystem We may have to review
> them. Can you do holistic review keeping in mind the backward compatibility with
> eXABGP?
> But I will not mind to break backwards compatibility with the eNV, it doesn't
> have to be.

After reviewing the existing subsystem names:

> I don't think we need the word reactor.
> bgp.reactor.session -> bgp.session

## Consequences

1. Logging configuration lives under `system { log { ... } }` (outside
   `environment { ... }`), organized by output type (`stderr`, `stdout`,
   `kmsg`, `syslog`), with per-subsystem overrides grouped under `subsystem`
   and a configurable `buffer`.
2. Ze logging subsystem names do not preserve backward compatibility with
   ExaBGP's old environment variable names; `ze exabgp migrate` translates
   ExaBGP log topics onto Ze's canonical subsystem names.
3. Operator-facing logging subsystem names use operator/protocol terms and
   omit internal implementation words such as `reactor`
   (`bgp.reactor.session` → `bgp.session`, `bgp.reactor.peer` → `bgp.peer`,
   `bgp.reactor.cache` → `bgp.cache`, `bgp.reactor.forward` → `bgp.forward`).
