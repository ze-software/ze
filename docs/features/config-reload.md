# Configuration Reload

Ze supports live configuration reload via SIGHUP or `ze signal reload`:

- Add/remove peers without restart
- Update peer settings with automatic reconciliation
- Graceful failure on invalid config (keeps running)
- Rapid successive reloads handled correctly
- Plugin config, config-provider roots, and subsystem reload roll back on failure
- A reload that adds, removes, or changes an external plugin is refused: restart Ze
  to apply it
  <!-- source: internal/component/plugin/server/reload_declarations.go -- RefuseChangedDeclarations -->

Dataplane objects still rely on each component's own reconciliation and journal
logic, so privileged reload tests remain part of release evidence.
