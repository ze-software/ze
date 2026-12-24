# Ruling: CLI DNS Uses Local Ze Configuration, Never Host DNS

- **Date:** 2026-12-24
- **Owner:** Thomas Mangin
- **Subject:** DNS resolution in Ze CLI commands and bootstrapping local CLI DNS configuration from the host.

## Ruling

Clarified on 2026-12-24 (voice-transcribed; "Z" for "Ze"), while reviewing
`plan/release/fixes/spec-names-never-through-resolv-conf.md`:

> Our CLI should rely on our local Z configuration which have the DNS setup and
> not rely on the host DNS. We could effectively have a tool to bootstrap that
> configuration from the host but it should not be using the host when Z is
> running.

## Consequences

1. Ze CLI commands obtain their DNS servers from the local Ze configuration on
   that machine rather than reading or querying the host's DNS (`/etc/resolv.conf`
   or OS resolver).
2. An explicit bootstrap tool or command may import DNS server configuration
   from the host into that local Ze configuration when invoked by the operator,
   but while Ze (including the CLI) is running it never uses the host's DNS.
