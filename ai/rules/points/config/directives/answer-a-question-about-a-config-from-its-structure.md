---
kind: note
level:
stage:
---
**Read configs structurally, never by text matching** (including `le`, interop labs, and tests). Text regexes miss nested blocks and misfire on comments or sibling sections. Use Ze's config parser for Ze configs and section-path parsers for foreign files like `strongswan.conf`, testing nested, wrong-section, and commented cases.
