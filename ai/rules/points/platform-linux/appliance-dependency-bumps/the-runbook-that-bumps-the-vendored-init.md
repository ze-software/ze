---
kind: note
level:
stage:
---
**Bump vendored gokrazy pins through the runbook — never dismiss alerts, merge bot PRs, run `go mod vendor`, hand-edit `go.sum`, or `rm -rf third_party/gokrazy/modcache`.** (60 tracked init files live inside `third_party/gokrazy/modcache/.gitignore`.) Always download with `GOFLAGS=-modcacherw`, delete only named `@version` directories plus matching `cache/download/` files, and treat unexpected directories (like `ze@v0.0.0-...` or off-pin versions) as network-resolution defects to fix rather than noise. Keep pseudo-versions until upstream cuts a tag.

1. Fetch the candidate `.mod` from `proxy.golang.org` and confirm it requires the fixed dependency.
2. Bump the version in all 6 builddir modules under `deploy/appliance/ze/builddir/` (`gokrazy`, `cmd/{dhcp,ntp,heartbeat,randomd}`, and the `replace` RHS in `serial-busybox`; `ze.invalid/kernel` pins nothing). <!-- doc-links: ignore (cmd/{dhcp,ntp,heartbeat,randomd} are gokrazy submodules under deploy/appliance/ze/builddir/github.com/gokrazy/gokrazy/, not top-level cmd/) -->
3. Remove obsolete workaround pins once `go list -m <dep>` confirms resolution `>=` the fix.
4. Remove affected builddir `go.sum` files (filesystem delete, never `git rm`) and run `go mod download all` to regenerate them cleanly.
5. Remove the old `@<old>` directory and refresh docs/specs naming the old path. Stage the full re-vendor in one commit via `./le commit create`.
6. Verify the old version is gone, `ze appliance build` succeeds, and `./le test deployment gokrazy-l2tp-ppp` boots the appliance (never accept `SKIP` as boot evidence; fix KVM/group access via `./le setup check`). See `docs/architecture/appliance/gokrazy-build-pins.md`.
