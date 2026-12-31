---
kind: note
level:
stage:
---
**Take a pool Ze already has before you write one.** A session that met only a BGP pool or none at all wrote its own, although `BufMux` already worked that way. "Choosing a pool" in `docs/architecture/buffer-architecture.md` has one row for each shape, chosen by what you store: `textbuf` for text, `bufpool` for shared bytes, `blockpool` for typed records with a limit, `BufMux` for BGP buffers. A byte pool can not hold a value with a pointer in it, a string or a `time.Time` included, because the garbage collector does not see it there. When no row fits, the new pool adds its row in the same change.
