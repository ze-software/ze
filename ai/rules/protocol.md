# Protocol Implementation

**When:** implementing or changing a protocol, an external API, a wire format, or a backend that applies operator config
**Severity:** blocking
**Related:** rfc-compliance, completion, planning, go-standards, architecture, plugins

## Directives

**Cite upstream references inline** right after `// Design:` and `// Related:` for external APIs (repo URL, spec/endpoints file, consumers), RFCs (`// RFC NNNN Section X.Y -- see standards/rfc/short/rfcNNNN.md`), foreign formats (URL), and vendored libraries (version and source URL). Internal APIs and stdlib usage need none.

**When making something deny by default** (firewall, XFRM catch-all, policy reject, new refusal), find every Ze subsystem that sends its own control traffic or input (UDP route lookups, ICMP probes, keepalives, plugin sessions) from the source — never memory — and exempt or adapt each with a test under the new default.

**Reference layout for new protocols** (advisory; follow BFD when larger than root-package-plus-`yang`): `packet`, `engine`, `session`, `transport`, `auth`, `cmd`, `api`, `yang` (`docs/architecture/protocol-skeleton.md`; `./le rfc skeletons report` is advisory).
<!-- source: internal/component/bfd -- subpackage layout -->
