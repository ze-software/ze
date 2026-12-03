# Handover: DNS scope under the home-resolver rules (2026-11-19)

Owner rules committed in 76dc8b66bc (ai/META-DECISIONS-SITUATIONAL.md,
"Protocol and RFC scope"):
DNS zone transfer is not required; a DNS requirement that binds only a role
neither the home-connection resolver nor GeoDNS/AS112 fill is out of scope,
its annotation naming that role; Ze may build its own DNS library on
miekg/dns ahead of use, counting a requirement met only once a shipped path
uses it.

## State at 2026-11-20 (session 57690576 hands over here)

Landed on main: the pre-2119 keyword rule and its gate (8cc0a93795, c4b77f99df,
register derived from the extraction's declared `prose` plus no BCP 14 citation);
RFC1035-4.2-1 and RFC2181-5.5-4 annotated as binding the zone-transfer role
(c9117eb99f, 0fe775d8f2); RFC 2308 enrolled (c9117eb99f) and its met rows proven
(8f52d99804); DNS defects fixed (cd9c79b63c: DoT on 53, cleartext on 853, DoH
negative freshness, GeoDNS ECS echo and FORMERR, SRV target); RFC 2181 and RFC 1035
resolver rows proven and the RFC 1035 extraction re-walked (3406b2f346); query
retransmission (3eabbf1443, RFC1035-4.2.1-4 met). 3eabbf1443 committed the two
internal/le/site/testdata goldens whole, which also carried another session's edits;
its body does not say so.

## State at 2026-12-03

- `97c5303ffd` classified the RFC 4035 Zone Signing and AXFR/IXFR rows using
  their own section headings. RFC 4034 stays optional in `fttx-edge` with
  DNSSEC record handling owed under the post-release scope.
- RFC 9582 already lists `route-server` under `Optional use cases`. Its
  sixteen ROA-validation gaps remain in the RFC summary.
- `KeywordRegisterOf` uses the prose register for the sFlow v5 contract.
  The link-local capability draft still uses the uppercase register and
  remains outside the release-profile RFC figures under the draft rule.
- `3fb6292ea3` fixed the stub's typed results and alias TTL. The regression
  reproduced the alias in the A, AAAA and TXT results before the change.
  The resolver, standalone CLI, daemon DNS commands and firewall domain
  tests passed with the race detector after the fix.
- `0b1c9058a0` added the BIND `dig` check of GeoDNS through its UDP
  listener and corrected the two test descriptions with independent
  approval. With only the echo disabled in a private source overlay, the
  tailored answer still arrived and the test failed on the missing option.
  The check passed again against the unchanged producer.
- RFC7871-7.2.1-7 now has both proofs. An ECS-less query gets a tailored
  answer with no ECS option. Queries carrying ECS get an echo. The second
  test failed with the echo disabled, and the independent audit covers both.
- The RFC 7534 empty-zone recommendation is now `SHOULD NOT`. Authoritative
  answering remains required because RFC 7534 defines it as part of the
  AS112 nameserver role. See `standards/rfc/corrections/rfc7534.md`.
- RFC 2308 denial-record retention and replay now belong to the
  [post-release DNSSEC resolver spec](../post-release/features/spec-dns-resolver-dnssec-validation.md).

## Outstanding items

| Item | State |
|------|-------|
| RFC 7871 resolver proof | The RFC7871-7.5-6 audit found that the GeoDNS test proves zero-prefix behavior for an authoritative server. The section's refusal rule concerns the LAN forwarder's role as an Intermediate Nameserver. Test the forwarder directly, with an admitted zero-prefix query and a separately refused query. RFC7871-11.2-1 has proof of the authoritative echo fields alone. Its Intermediate Nameserver response verification is part of the resolver-side ECS work, and the checklist still lacks a negative under that ID. |
| Authoritative DNSSEC negative answers | RFC2308-3-2 is about producing negative answers for a signed authoritative zone. GeoDNS and AS112 serve unsigned zones. Revisit this row against the owner's DNS role rule. |
