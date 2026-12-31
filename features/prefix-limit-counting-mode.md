# Prefix-limit counting mode

## Meta

| Field | Value |
|-------|-------|
| Name | Prefix-limit counting mode |
| Kind | daemon |
| Subsystem | bgp |
| Scope | complete |
| Level | experimental |
| Components | internal/component/bgp/yang, internal/component/bgp/reactor |
| Real-path tests | test/plugin/prefix-count-offered.ci, test/plugin/prefix-count-installed.ci, test/plugin/prefix-count-installed-cross-family.ci, test/plugin/prefix-count-installed-reannounce.ci |
| Docs | docs/guide/configuration.md |
| Doc review | 2026-12-31: the `count` leaf, its `offered` default and the section of the configuration guide match the description. Earlier, 2026-11-28: The BGP YANG defaults to offered and counts repeat announcements. `installedPrefixFamilies` selects the retained-prefix path; the configuration guide identifies the policy and withdrawal differences. |
| Defect review | 2026-10-07: journal invariant-enforced-by-an-absent-call-site and guard-added-to-one-half-of-a-pair (2026-10-03) rows on installed counting taken as open |

## Description

Per-family `prefix { count offered \| installed; }`, default `offered`. `offered` counts announcement events off the wire; `installed` counts the set of prefixes the family currently holds, so a peer that re-announces the same prefix does not walk toward its limit. <!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- leaf count, enum offered/installed -->
