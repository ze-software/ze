# Containers

## Meta

| Field | Value |
|-------|-------|
| Name | Containers |
| Page | docs/architecture/container/runtime.md |
| Kind | daemon |
| Subsystem | containers |
| Scope | future |
| Docs | docs/architecture/container/runtime.md |
| Doc review | 2026-11-23: the image store sentences match feature-gates.txt (ze_container gates internal/plugins/container/imagestore), DaemonTags, which builds the default daemon with every gate tag, the ze_container entry of GoBuildTags in deploy/appliance/ze/config.json, the imagestore import in internal/component/plugin/all/all_ze_container.go and engineStoreFactory in storeseam_engine.go (the installed store, nil only in a build that links none, where noImageStore refuses the start); ListImages in imagestore/store.go and FetchImage in imagestore/fetch.go answer `show container image list` and `create container image reference`, notImplemented refuses the store's other eight operations, and Resolve in imagestore/resolve.go refuses a request with volumes through volumesNotImplemented; ze-container-cmd.yang declares the request, show and create nodes; test/container/ holds the functional tests and features/runs/ holds no record for this feature. docs/architecture/container/runtime.md said no shipped build held an image store and is corrected to the same facts. |

## Description

Ze runs OCI container images itself, confined and supervised, through the upstream runtime library behind a patch series. What exists, in a build with `ze_container`: the `container` plugin with its config root (`container instance <name>` and its `enabled` leaf), the command `request container restart name <name>`, the container init role inside the `ze` binary, a start path (description, root overlay, create, release, watch) that no test has yet proven on a real kernel, the plugin's doctor codes and runtime doctor checks, and the kernel requirement for a hard CPU limit (`CONFIG_CFS_BANDWIDTH`). `ze_container` is in the default daemon build and in the appliance build, and that build links the image store, which fetches images. Four commands answer: `request container restart name`, `show container list`, `show container image list` and `create container image reference`. The store's other commands refuse as not implemented in this build. A container that declares volumes is refused at start. Functional tests are under `test/container/`, and no run of them is recorded. <!-- source: internal/plugins/container/register.go -- registerContainer --> <!-- source: internal/plugins/container/supervise.go -- supervisor.startLocked, noImageStore --> <!-- source: internal/plugins/container/kernelcap_linux.go -- containerKernelCapabilities --> <!-- source: feature-gates.txt -- ze_container --> <!-- source: deploy/appliance/ze/config.json -- GoBuildTags --> <!-- source: internal/component/plugin/all/all_ze_container.go -- imagestore import --> <!-- source: internal/plugins/container/imagestore/store.go -- notImplemented, ListImages --> <!-- source: internal/plugins/container/imagestore/fetch.go -- FetchImage --> <!-- source: internal/plugins/container/imagestore/resolve.go -- Resolve, volumesNotImplemented --> <!-- source: internal/plugins/container/yang/ze-container-cmd.yang -- request, show, create -->
