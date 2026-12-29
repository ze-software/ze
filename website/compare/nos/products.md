# The products in detail

## The projects

These facts describe the projects behind the software. They carry no Yes or No.

<!-- comparison:project -->

## Product model snapshot

<!-- comparison:snapshot -->

<!-- source: internal/component/config/yang_schema.go -- YANGSchema -->
<!-- source: internal/component/plugin/registry/registry.go -- Registration -->

## Source roots inspected

| Product | Inspected root | <span class="concept-evidence">Primary sources of evidence</span> |
|---|---|---|
| Ze | `ze/` checkout | Go components, plugins, YANG modules, command/RPC declarations, docs, tests, appliance tooling. |
| <span class="concept-software">VyOS</span> | `vyos-1x/` checkout and [vyos-build](https://github.com/vyos/vyos-build/tree/92fd6f152629c8f0708c56c7de5529dbb8af80dd) | XML config/op definitions, Python `conf_mode` and `op_mode`, API services, tests, Debian metadata. |
| <span class="concept-software">freeRtr</span> | `freeRtr/` checkout | Java router, config, routing, service, interface, auth, packet and user packages, plus [cfg/](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/cfg) tests and [misc/](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/misc) platform files. |
| <span class="concept-software">osvbng</span> | [osvbng v1.2.0](https://github.com/veesix-networks/osvbng/tree/4d9721563f01cf0a9ea182192aa5ee96e69f2b8f) and [osvbng-vpp](https://github.com/veesix-networks/osvbng-vpp/tree/dc9028f84e58c3e0a4d9384e703ee60ef853ed77) | Manual, YANG modules, Go control plane, user plane agent and command line, FRR rendering, packaging, lab suites, VPP plugins and patches. |
| <span class="concept-software">Teraplane</span> | [teraplane 46ab7f6f](https://github.com/atoonk/teraplane/tree/46ab7f6f7c3a43c37a889d334bb5019b96fd6932) and its [manual](https://teraplane.mintlify.app/) | Manual, configuration parser and checks, packet engine, BGP and Linux control plane code, management API, command line, numbered test labs. |
