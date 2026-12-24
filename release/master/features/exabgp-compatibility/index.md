# ExaBGP Compatibility

<!-- source: internal/plugins/exabgp/main.go -- ze exabgp subcommands -->
<!-- source: internal/plugins/exabgp/main_sdk.go -- SDK/TLS connect-back mode -->
<!-- source: internal/exabgp/migration/migrate.go -- ExaBGP config migration -->
<!-- source: internal/component/bgp/yang/ze-bgp-api.yang -- plugin-format base64 -->

- Automatic detection and migration of ExaBGP configuration files
- ExaBGP scripts run as external `bus { endpoint }` wrappers via `ze exabgp plugin` rather than an internal bridge plugin
- Two modes: standalone (stdin/stdout) for development, TLS connect-back when launched by engine
- Bidirectional translation: Ze events to ExaBGP text or JSON, ExaBGP text commands to Ze commands
- Bus-endpoint peer inspection: answers API 4 `show neighbor` (`summary`, `extensive`, allowlisted non-secret `configuration`, `json`, bare usage) in the ExaBGP 5.0.15 profile and API 6 `peer [<selector>] show` in ExaBGP 6.0 JSON (`DISABLED` for operator-shutdown Idle, `IDLE` for ordinary Idle, `prefixes`, configured-only rows), with per-peer bus authorization (standalone mode refuses by name). The wrapper reads `show bgp peer | session-facts`. For one exact address, it runs `show bgp peer | limit ip <address> | session-facts`. <!-- source: internal/exabgp/bridge/bridge_show_neighbor.go -- ShowNeighborCommand -->
- Event transport: `bgp plugin format base64` (`FormatBase64`) emits positional ASCII `upd` wire lines carrying base64 UPDATE bytes beside JSON control events. On `ze_bgp` builds, live `ze exabgp plugin` endpoints select `FormatBase64` automatically whenever a script receives UPDATEs (non-`ze_bgp` builds and standalone JSON inputs continue using `FormatFull`)
- Forward-barrier flush injected after route commands for ordering guarantees
- `ze exabgp migrate` converts ExaBGP configs to ze format
- `ze exabgp migrate --env` converts ExaBGP INI environment files to ze config
- An omitted or empty ExaBGP `family` block migrates to all address families
  registered in the current binary. An explicit block keeps only the named
  families; migration does not replace ExaBGP's implicit all-family behavior
  with Ze's IPv4-unicast default.
- An ExaBGP per-family ADD-PATH limit (`add-path { ipv4 unicast limit 10; }`)
  migrates to the receive half of Ze's limit,
  `family { ipv4/unicast { limit { receive 10; } } }`. ExaBGP's limit is the
  receive request its OPEN advertises (PATHS-LIMIT), and ExaBGP has no
  send-side limit, so the migration writes no `send` leaf. A family named
  without a limit migrates with no `limit` container.

<!-- source: internal/component/plugin/types.go -- FormatBase64 -->
<!-- source: internal/plugins/exabgp/bridgerun/ -- EventFormat -->
