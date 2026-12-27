# VPP `linux-cp` Plugin -- Vendored Reference Source

**This is FOREIGN code. It is not ze. It is not built, linted, or tested here.**
Nothing in this directory compiles into any ze binary. It exists to be *read*.

Upstream: [FD.io VPP](https://github.com/FDio/vpp), Apache-2.0 (see `LICENSE`).
Copyright Cisco and/or its affiliates and the VPP contributors, not Exa Networks.

---

## Drift warning -- READ THIS BEFORE YOU TRUST A LINE OF IT

**This copy is frozen at VPP v26.06. The VPP an operator actually runs is a
different program.** VPP is a moving target, and the line numbers cited below
move between releases even when the code does not. The netns fallback in
`lcp_itf_pair_create` is byte-identical in `stable/2306`, `stable/2402`,
`v25.10` and `v26.06`, yet it sits at line 820, 829, 854 and 860 respectively.
**Cite this tree by function name, not by line number**, unless you also say
which version you mean. A line number quoted without a version has already been
wrong here more than once.

This tree is a reference for reading *semantics*, and it is **NOT the authority
for any given deployment.**

If you are chasing a production bug, or an operator reports behaviour that
contradicts this source, **this file does not settle it.** Check the VPP version
that operator is running, then check that version's source. This copy tells you
what VPP v26.06 does. It cannot tell you what VPP 24.06, or the VPP in a distro
package, or the VPP on the box in front of you does.

The semantics documented below were checked identical across `stable/2306`,
`stable/2402`, `v25.10`, and `v26.06`, which is why they are worth writing down.
That is evidence of stability so far. It is not a promise about the next release,
and it says nothing about releases older than 2306, which nobody checked.

---

## Why this exists

Ze talks to VPP's `linux-cp` plugin through generated Go bindings
(`vendor/go.fd.io/govpp/binapi/lcp/lcp.ba.go`). **A generated binding stub tells
you a field exists. It cannot tell you what the foreign system does with it.**
Reading the stub and inferring VPP's behaviour is fabrication, banned by
`ai/rules/evidence.md`.

This is not a hypothetical. Twice in one day (2026-07-16) and across three
earlier sessions, agents read `lcp.ba.go` and inferred VPP's netns semantics from
it. Every one of them was wrong. The stub declares a per-pair `Netns` field and
even carries the upstream comment
`netns - optional tap netns; netns[0] == 0 if none`. That comment is exactly as
far as the stub goes: it says "if none" and never says what *none resolves to*,
nor what a netns string even is. Both answers live only in the C:

| Question the stub cannot answer | The C that answers it |
|---|---|
| What does VPP do when a pair's netns is empty? | `src/lcp_interface.c:860-861` -- `lcp_itf_pair_create` falls back to the **global default**: `if (ns == 0 \|\| ns[0] == 0) ns = lcp_get_default_ns ();` |
| What *is* a netns value to VPP? | `src/lcp.c:66` -- `lcp_set_default_ns` formats `/var/run/netns/%s`, proving it is a literal namespace **name**, resolved as a path. `host` and `root` are not special; they ask for namespaces literally called `host` and `root`. |
| What does "no default netns" mean? | `src/lcp.c:21-30` -- `lcp_get_default_ns` returns `NULL` when unset or empty, i.e. VPP's own OS default, not "the host namespace by name". |

Those facts falsified, at once: a code comment in
`internal/plugins/iface/vpp/lcp.go`, a section of the operator guide
(`docs/guide/vpp.md`, corrected in `c49d36524` against this C), and the
remediation text `ze doctor` prints for `doctor-vpp-lcp-netns`. All three had
told operators to set the netns to `host` or `root`. Per the C above, that asks
VPP for a namespace that normally does not exist.

That is the cost this directory is meant to prevent. **Read the C. Cite the C.**

## What is here, and what is deliberately not

Vendored: the files that answer the questions ze actually asks of `linux-cp`
(how a netns is named, resolved, and defaulted; what the binary API accepts).

| File | Why it is here |
|------|----------------|
| `src/lcp.c` / `src/lcp.h` | Global default netns state: `lcp_set_default_ns` / `lcp_get_default_ns`, and the `/var/run/netns/%s` resolution. |
| `src/lcp_interface.c` / `src/lcp_interface.h` | The keystone file. `lcp_itf_pair_create`: the per-pair netns fallback to the global default, and TAP pair lifecycle. Also `lcp_itf_pair_config` (`VLIB_EARLY_CONFIG_FUNCTION (..., "linux-cp")`), which parses the `startup.conf` stanza ze generates. |
| `src/lcp_api.c` | The binary API handlers, i.e. what actually happens when ze calls `lcp_itf_pair_add_del` over GoVPP. |
| `src/lcp.api` | The API definition `lcp.ba.go` is **generated from**. Useful to see what survived generation and what did not. |
| `src/lcp_cli.c` | The `vppctl` surface (`lcp create ... netns ...`, `lcp default netns ...`), for comparing operator-facing behaviour with the API path. |
| `src/lcp.rst` | Upstream's own plugin documentation. |

Deliberately NOT vendored, to keep this a purposeful reference rather than a
fork of VPP: `lcp_nl.c/h` and `lcp_router.c` (netlink listener and route sync;
ze programs the FIB itself via `fib-vpp`), `lcp_node.c` (packet graph nodes),
`lcp_adj.c/h` (adjacency), `lcp_interface_sync.c`, `lcp_mpls_sync.c`, the
`test/` directory, `CMakeLists.txt`, and `FEATURE.yaml` (build system; nothing
here is built). The rest of VPP is not vendored at all.

If a future question needs one of those files, fetch it at the same pin and add
it here with a row explaining which question it answers. Do not vendor the tree
"for completeness".

## Provenance

| Field | Value |
|-------|-------|
| Upstream repo | `https://github.com/FDio/vpp` (GitHub mirror of `gerrit.fd.io/r/vpp`) |
| Release tag | `v26.06` |
| Commit SHA | `c3200b88dc46bd380f00a49ca3392a102cc1980b` |
| Upstream path | `src/plugins/linux-cp/` -> `src/` here; repo-root `LICENSE` -> `LICENSE` here |
| Fetched | 2026-12-27 |
| Licence | Apache-2.0 (upstream `LICENSE`, verbatim) |

**Why v26.06 and not master, and not `stable/2306`:** a release tag is immutable,
where a branch tip moves under you and makes "the commit we vendored"
unanswerable a week later. v26.06 is also the one VPP release Ze builds and
validates against (`third_party/vpp-patches-v26.06/`). A reference copy should
match the VPP the project tests against, not an arbitrary older branch. The
netns behaviour is identical across `stable/2306`, `stable/2402`, `v25.10`, and
`v26.06`, so nothing is lost by tracking the current release.

### Integrity

Verbatim upstream, byte for byte. **Never edit these files** -- a modified copy
is worse than no copy, because its only value is being what upstream really says.

| File | Bytes | SHA-256 |
|------|-------|---------|
| `src/lcp.c` | 4505 | `cd5d7ec913ae058be1b306270930b5c75865d9433f6a7947e01c28e5f9afd947` |
| `src/lcp.h` | 2208 | `9fc6c23597a200f3a882c94e35dcbd4bb7a82194d5c6b6e1b32072445841ae9e` |
| `src/lcp_interface.c` | 33965 | `dd98fa04306b768dc2995af5939787e7d3f188a62bd78524a243406e6c11f8cc` |
| `src/lcp_interface.h` | 5826 | `fcb0ac08d33ecd521ad733d484a644f34a3e55279ec8d18a846a98d6448d52cd` |
| `src/lcp_api.c` | 9845 | `4e61c41a1d954993700a5a3ea7cea893932756c3d321e11771a2dd21cf663dc7` |
| `src/lcp.api` | 8582 | `773a8ba1fd6adaa6b924644f266ae34894264e1147d3102beb94284163de76e1` |
| `src/lcp_cli.c` | 12491 | `f55172d1a5b7940173796c7716778b3579c84e11a5364d66f7bb0b291e675777` |
| `src/lcp.rst` | 3454 | `06ddc72194ce90dabaa1e681cc4f04a4a9e36297682c54d0429383c556ad9bdd` |
| `LICENSE` | 11357 | `58d1e17ffe5109a7ae296caafcadfdbe6a7d176f0bc4ab01e12a689b0499d8bd` |

## Re-fetching

Nothing automated re-fetches or verifies this tree, by design: a reference frozen
at a pin has nothing to drift *against*, and a gate that re-fetches on every
build would trade an offline, reproducible clone for a network dependency. Bump
it by hand when ze starts targeting a new VPP release, and update the pin, the
date, and the hashes above in the same change.

```bash
SHA=c3200b88dc46bd380f00a49ca3392a102cc1980b   # tag v26.06
for f in lcp.c lcp.h lcp_interface.c lcp_interface.h lcp_api.c lcp.api lcp_cli.c lcp.rst; do
  curl -fsS -o "third_party/vpp-linux-cp/src/$f" \
    "https://raw.githubusercontent.com/FDio/vpp/$SHA/src/plugins/linux-cp/$f"
done
curl -fsS -o third_party/vpp-linux-cp/LICENSE \
  "https://raw.githubusercontent.com/FDio/vpp/$SHA/LICENSE"

# Integrity check against the table above:
shasum -a 256 third_party/vpp-linux-cp/LICENSE third_party/vpp-linux-cp/src/*
```

## Related

| Where | What |
|-------|------|
| `vendor/go.fd.io/govpp/binapi/lcp/lcp.ba.go` | The generated stub this source exists to correct. Generated from `src/lcp.api`. |
| `internal/plugins/iface/vpp/lcp.go` | Ze's caller: `SetupLCPPair` via `lcp_itf_pair_add_del`. |
| `internal/component/vpp/startupconf.go` | Emits the `linux-cp { default netns ... }` stanza parsed by `lcp_itf_pair_config` (`src/lcp_interface.c:566-608`), which calls `lcp_set_default_ns` (`src/lcp.c:43`). |
| `docs/guide/vpp.md` | The operator guide, corrected against this source. |
| `ai/rules/evidence.md` | The rule this directory serves. |
</content>
</invoke>
