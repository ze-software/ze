# Ruling: a firewall term's address match is a leaf-list

- **Date:** 2026-12-04
- **Owner:** Thomas Mangin
- **Context:** A firewall term's `source-address` and `destination-address` had been given inline lists written as comma text (`10.0.0.0/8,192.0.2.1`), the form the port leaves use. Comma text is one value, so the config editor has no way to add or remove one entry of it: the operator retypes the whole list. A YANG leaf-list holds each prefix as a member, which `set`, `delete` and `insert` address one at a time.

## Decision

Thomas's words, as voice-transcribed, after he learned that comma text gives the editor no way to add or remove one entry:

> "I agree list of value is the right way"

The main session read it as: both address leaves become `ordered-by user` leaf-lists of the `ip-prefix` type, written `source-address [ 82.219.212.0/24 192.168.1.0/24 10.0.0.1/32 ];` and, for one member, bare as before; the comma form is removed.

## What this requires

1. `source-address` and `destination-address` are leaf-lists: `set` adds one member, `delete` removes one, and `insert` places one.
2. A single bare value still loads as a one-member list, so no existing config changes.
3. The refusals the comma form carried stay where a leaf-list can still express them (128 members, `@name` only as the sole member, one address family, host bits, a member covered by another), and each fix names the editor commands for a member.
