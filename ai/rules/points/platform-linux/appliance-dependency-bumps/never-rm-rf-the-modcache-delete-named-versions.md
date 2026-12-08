---
kind: directive
level: MUST
stage:
---
**You MUST NOT `rm -rf third_party/gokrazy/modcache`.** 60 tracked files live inside it (the gokrazy init source, whitelisted by `third_party/gokrazy/modcache/.gitignore`). You MUST delete named `@version` directories plus their `cache/download/<module>/@v/<version>.*` files, and confirm with `git status --porcelain third_party/gokrazy/` that nothing tracked moved.
