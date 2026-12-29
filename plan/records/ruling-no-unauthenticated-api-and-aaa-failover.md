# No unauthenticated API access and Nokia-style RADIUS/TACACS+ failover

Recorded on 2026-12-22 during the documentation-claims verification pass
(originally in `plan/handover/2026-12-22-documentation-fixes.md`, later retired
into git history).

## Rulings (2026-12-22)

1. **MCP without a login: no access at all.** Thomas said (transcribed,
   2026-12-22): `"MCP without a login should be access nothing. It's a security
   issue."` Ending `auth-mode none`, on loopback too, and refusing a listener
   with no credential configured is the main session's reading (`docs/architecture/mcp/overview.md`).
2. **REST, gRPC and gNMI without a login: no access either.** Asked on
   2026-12-22 whether those three should also refuse anyone without a login,
   on loopback too, Thomas answered: `"yes"` (`docs/architecture/api/architecture.md`).
3. **RADIUS and TACACS+ servers that do not answer:** handled as Nokia SR OS
   handles them, with nothing to configure. A server that fails to answer one
   login is marked down and skipped, Ze checks it in the background every
   30 seconds, and a valid answer returns it to use at once. When every server
   is down, a login goes straight to the next login method, and the servers
   are still tried when there is no other method. Ze logs each change, and a
   `show` command lists the servers that are down. Thomas said of that
   proposal (2026-12-22): `"Okay, copy Nokia and document it. Yes, for both
   radius and T+."` (`docs/architecture/aaa-tacacs.md`).
4. **Authentication configuration of IS-IS and OSPF:** Ze never accepts an
   invalid one. A commit, a reload, `ze config validate`, and a start refuse
   the same faults. A valid configuration still starts when the clock is wrong;
   the one fault an IS-IS start logs instead of refusing is a gap between two
   send lifetimes, because that check reads the clock.
