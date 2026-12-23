# A request waits again for a peer known to be down

A peer stops answering. The caller learns that from one request, and the next
request still waits the whole timeout for the same peer, because the state is
not kept or runs out by itself.

| Date | Spec | Surface | Symptom | Fix |
|------|------|---------|---------|-----|
| 2026-12-22 | - | RADIUS and TACACS+ operator logins (`internal/component/radius`, `internal/component/tacacs`) | With every server silent, a login waited for them before the local password was tried: 21 seconds for a RADIUS server and 5 for a TACACS+ server, by default. A login that waits holds a slot of its address's refused-login limit, so more logins from there were refused with the right local password | fixed: `aaa.ServerMonitor` marks a silent server down, logins skip it, and a background check returns it to use |
