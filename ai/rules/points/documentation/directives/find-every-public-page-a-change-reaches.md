---
kind: directive
level: MUST
stage:
applies: changing what an operator sees, designing, reviewing or closing such work, or editing the wiki
---
**A spec MUST name the public pages its change reaches in its `### Public Pages` table, and a fix outside a spec owes the same search.** The search MUST start with `./le doc pages list`: `path <directory>` for each directory of work not yet committed, `spec <stem>` or `commit <revision>` for work that is (`docs/architecture/le-tooling.md`, "The public pages a change reaches"). It lists declared ties only, so you MUST also grep `docs/` and `website/`, without its `blog/` and `changes/`, for the feature, its configuration words and its commands: that finds a page no declaration or source link ties to the change. A page that says Ze lacks what the work built is a page the work owes, and an answer that no page covers the subject MUST name the search behind it.
**`docs/` is the source and the wiki follows it: a fact MUST be corrected in `docs/` first, and `docs/` MUST state every fact a wiki page states.** The wiki is a separate repository, synced from `docs/` by `/ze-doc-update` with each update report. A closure therefore leaves the wiki to that sync and names the pages now behind in its report. The list names the wiki pages that say which page they follow. You MUST find the others by subject, `grep -il "<subject>" ../wiki/*.md`, because many say nothing.
**Updating a page's source and publishing it are two facts, and a report MUST state them apart.** Closure owes the source. Building the site for publication, and pushing the site or the wiki, wait for the owner's order.
