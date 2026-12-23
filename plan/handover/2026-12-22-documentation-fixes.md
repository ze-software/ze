# Documentation claims made true: closed, kept as a record

Thomas asked for every claim the website and the guides make to be checked, and
for each wrong one to be fixed, in the product first. The work has landed on
`main` in local commits. Nothing here is left to implement.

The file stays because three `## Design decisions` rows name it as their source:
`docs/architecture/mcp/overview.md`, `docs/architecture/api/architecture.md` and
`docs/architecture/aaa-tacacs.md`. It can go when those rows name another
record, which is a change only Thomas can approve.

## What Thomas decided

- **Authentication configuration of IS-IS and OSPF.** Ze never accepts an
  invalid one. A commit, a reload, `ze config validate` and a start refuse the
  same faults. A valid configuration still starts when the clock is wrong. The
  one fault an IS-IS start logs instead of refusing is a gap between two send
  lifetimes, because that check reads the clock.
- **MCP without a login:** no access at all. He said (transcribed, 2026-12-22):
  "MCP without a login should be access nothing. It's a security issue." Built.
- **REST, gRPC and gNMI without a login:** no access either. Asked on 2026-12-22
  whether they should also refuse anyone without a login, he answered "yes".
  Built.
- **RADIUS or TACACS+ servers that do not answer:** he said on 2026-12-22 "Okay,
  copy Nokia and document it. Yes, for both radius and T+." Built.
- **Website pages:** he looked at the website and likes it. He gave no order to
  push or publish.

## What other specs own

| Left over | Owner |
|-----------|-------|
| The second performance record, without which `./le perf track --check` fails because it has one run to read. It is taken on a quiet Mac | `plan/release/validation/spec-release-evidence-gate.md` |
| TLS suites, the gNMI metadata limit, long device names, an empty RADIUS attribute, services that listen on every address without a login | `plan/release/fixes/spec-service-listener-one-off-defects.md` |
| TFTP, DHCP and image servers that stay on the old card when only the interface changes | `plan/release/fixes/spec-network-services-one-off-defects.md` |
