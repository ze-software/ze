# Protocol Implementation

**When:** implementing or changing a protocol, an external API, a wire format, or a backend that applies operator config
**Severity:** blocking
**Related:** rfc-compliance, completion, planning, go-standards, architecture, plugins

## Directives

**Code that implements an external API, follows an RFC, matches another project's format, or uses a vendored library MUST carry the upstream reference inline, at the top of the file after the `// Design:` and `// Related:` lines.** An external API names the upstream repository URL, the spec or endpoints file, and the consuming projects. RFC code carries `// RFC NNNN Section X.Y -- see standards/rfc/short/rfcNNNN.md` beside the relevant code. A foreign format names the URL of the format definition, and a vendored library names its version and source URL. An internal ze-to-ze API, standard library usage, and a well-known protocol whose RFC number already sits in a comment need none.

**A change that makes something deny by default (a firewall default, an XFRM catch-all, a policy default reject, a new refusal) MUST, in the same work, find every Ze subsystem that sends or receives its own traffic or input under it, and exempt or adapt each one.** Ze's own control traffic crosses the same policy as the operator's: a UDP connect used as a route lookup, an ICMP probe, a keepalive, a plugin's own session. Each one then fails with a permission error that reads as a defect of that subsystem, far from the change that caused it. Find the subsystems from the code that opens sockets or consumes the input, never from memory, and give each one a test that runs under the new default.

**A new protocol SHOULD follow the subpackage skeleton, and BFD SHOULD be treated as the reference layout:** `packet`, `engine`, `session`, `transport`, `auth`, `cmd`, `api`, `yang`. A protocol at root-package-plus-`yang` size needs none of it. The skeleton is advisory for existing code: no moves, no renames, no gate, and `./le rfc skeletons report` always exits 0. The modules and how each existing protocol maps to them are in `docs/architecture/protocol-skeleton.md`.
<!-- source: internal/component/bfd -- subpackage layout -->
