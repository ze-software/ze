---
spec: vpp-embedded-runtime
topic: VPP
feature: installation
pages: docs/guide/vpp.md, docs/guide/appliance.md, docs/guide/ze-install.md, docs/guide/self-update.md, docs/research/vpp-deployment-reference.md, docs/labs/pppoe-interop.md
compare: none: website/compare/nos/platform.md describes general packaging, install, and self-update architecture unchanged by Ze's internal VPP runtime shipping
checked: docs/guide/quickstart.md, website/use-cases/appliance-lifecycle/index.md, website/compare/nos/platform.md, website/labs/vpp-dataplane/index.html, website/labs/appliance-install/index.html, website/labs/index.html, website/labs/netlab/index.html, website/quality/qemu-interop-release.md, website/quality/quality.md
---

## Before

Ze started VPP from a hardcoded system path (`/usr/bin/vpp`) or required external VPP installation, carried VPP patches split across v25.10 (`third_party/vpp-patches/`) and v26.06 (`third_party/vpp-patches-v26.06/`), lacked embedded Linux VPP bundle verification and systemd template isolation (`ze-vpp@<release>.service`), did not place VPP into appliance root images with build-time size validation, and relied on `vppctl` rather than binary-API checks for runtime capability verification. First-release builds still carry no VPP runtime until post-release VPP enablement lands. <!-- doc-links: ignore (historical pre-change directory name removed by this spec) -->

## After

Ze now standardizes all VPP patches, generated GoVPP bindings, and runtime builds on one pinned VPP v26.06 release (`third_party/vpp-patches-v26.06/`). On appliances, image builds validate the compiled bundle against the pinned manifest and pack it into `/usr/lib/ze/vpp` with root-partition size checks (`ZE_FOLDER=/usr/lib/ze`). On Linux builds compiled with `ze_vpp_runtime`, the single `ze` binary embeds the compressed VPP bundle and SHA-256 manifest, unpacks it into `<prefix>/lib/ze/<release>/vpp` as user `ze` only when VPP is configured, verifies file digests before every start via `ze vpp bundle exec`, writes an atomic pidfs/digest start record under `/run/ze-vpp`, manages VPP through `ze-vpp@<release>.service` with a release-validated polkit rule and root-owned per-IOMMU-group `vfio-pci` card helper, reports actionable bundle/unit diagnostics in `ze doctor` without ever falling back to `/usr/bin/vpp`, inspects plugins and VPP version over the binary API, and removes old unpacked VPP runtimes only after the new release unit starts cleanly.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
