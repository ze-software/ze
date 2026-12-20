# Container Architecture

Parent: [Architecture Documentation](../README.md)

Design notes for Ze's OCI container image store, networking, and runtime.

| Document | Summary |
|----------|---------|
| [image-store.md](image-store.md) | OCI image fetching, digest storage, writable layers, and volumes |
| [network.md](network.md) | Per-network bridges, attachment links, and outbound translation |
| [operator-surface.md](operator-surface.md) | Unified config vocabulary, commands and pipes, state view, spanning doctor checks, errors, and state metrics |
| [runtime.md](runtime.md) | Running OCI containers on vendored `libcontainer` with Ze's init role |
