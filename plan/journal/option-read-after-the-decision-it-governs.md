# Option read after the decision it governs

An argument loop reads the positional value, acts on it, and only then walks the
keyword options. Every option that was meant to CONSTRAIN that action arrives
too late to do it. Nothing is dropped and nothing is unvalidated, so no guard
and no test sees a problem: the option is parsed, stored, and used for the
smaller job it also has. The operator gets an answer that ignored what they
asked for, and the failure surfaces one layer down, where the two values meet
and disagree, naming neither of them.

The tell is a handler whose first statement already reaches the network, a
socket, or the disk, with the option loop under it.

| Date | Spec | Surface | Symptom | Fix |
|------|------|---------|---------|-----|
| 2026-12-22 | - (VyOS T9336 comparison) | package-level `slogutil.Logger(...)` variables in authz, web, selfcert, api rest and grpc, config confirm and artifact, lg, mcp, `cli/editor_draft.go` | Read, not run: these loggers are built at package init, before `slogutil.ApplyLogConfig` reads `environment log`. It sets environment values only, so the configured level, backend and destination do not reach them. With `backend syslog`, authorization and web login lines stay on stderr | open: build these loggers at first use, or make a built logger follow the applied configuration |
| 2026-09-05 | traceroute-source-af | `resolve ping`, `handleResolvePing` (`internal/component/ping/cmd/resolve.go`) | The handler resolves the target with `probe.ResolveTarget` before its argument loop reads `source`, so a source address cannot constrain the family the target name resolves in. An IPv6 source against a dual-stack name reaches an IPv4 destination, and the conflict surfaces at `net.ListenPacket("ip4:icmp", "<v6 source>")` as a bind failure that names the socket and neither argument. This is the same defect `handleResolveTraceroute` carried, in the sibling command | open: not fixed. `spec-traceroute-source-af` scoped its fix to the traceroute path and left ping for a user decision; that spec is closed and removed, so the scope decision is restated here rather than cited. The seam it needs is already built: `probe.ResolveTarget` takes a `probe.Family` and `probe.FamilyOf` derives one from a source address, so the fix is the same reorder plus one call |
