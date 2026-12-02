---
kind: directive
level: MUST
stage:
applies: researching or designing a spec, or changing a page's Facts section
---
**A fact observed during research or design (what a unit, a board or an upstream program does) MUST be written, when it is found and before the spec is judged, as a row of the `## Facts` section of the design page of its subject, with its source and whether it is verified. The page holds the fact, and a spec that rests on it MUST cite that row in its `## Design documents` table.** The section's format is `docs/architecture/README.md`, "Page format", and `./le doc consistency` judges it. Whoever holds new evidence corrects the row, with a new Source and Date: the spec quotes the Fact cell verbatim, so a corrected or removed fact fails that spec's `./le spec design check`.
