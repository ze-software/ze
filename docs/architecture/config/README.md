# Configuration Architecture

Parent: [Architecture Documentation](../README.md)

Design notes for Ze's YANG configuration system, syntax, tokenization, change files, and transaction protocol.

| Document | Summary |
|----------|---------|
| [apply-ordering.md](apply-ordering.md) | Operation graph for ordered configuration apply |
| [change-file-structural-ops.md](change-file-structural-ops.md) | First-class structural operations in per-user change files |
| [deprecated-options.md](deprecated-options.md) | Configuration syntax changes and `ze config migrate` infrastructure |
| [environment.md](environment.md) | Reference of Ze environment variables |
| [environment-block.md](environment-block.md) | YANG `environment { }` container and service module augments |
| [exabgp-syntax.md](exabgp-syntax.md) | ExaBGP legacy configuration syntax accepted by the migration parser |
| [syntax.md](syntax.md) | Ze configuration syntax, keywords, and section parsing |
| [system-update.md](system-update.md) | System update backend shape and version check requirements |
| [tokenizer.md](tokenizer.md) | Configuration file tokenization rules |
| [transaction-protocol.md](transaction-protocol.md) | Stream-based verify, apply, and rollback transaction protocol |
| [vyos-research.md](vyos-research.md) | Research notes on the VyOS XML configuration schema and validation pipeline |
| [yang-config-design.md](yang-config-design.md) | YANG (RFC 7950) schema design for config, CLI commands, and API operations |
