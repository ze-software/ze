---
kind: note
level:
stage:
---
**Keep markup in `.templ` files taking named structs (never `map[string]any` or HTML/SVG string literals in `internal/component/web` or `internal/component/lg`).** Avoid inline scripts, styles, and event handlers: both packages serve CSP `'self'`, so browsers silently block inline code. Pass behavior via data attributes read by an external asset in the served embedded filesystem; new exemptions state their reason and bump their exact count.
