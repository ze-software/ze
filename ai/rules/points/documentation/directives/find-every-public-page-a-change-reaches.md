---
kind: note
level:
stage:
applies: changing what an operator sees, designing, reviewing or closing such work, or editing the wiki
---
**A tool finds only the pages somebody tied to the code, so the search for public pages has two halves.** Start with `./le doc pages list`, which answers the declared ties: `path <directory>` for each directory of work not yet committed, `spec <stem>` or `commit <revision>` for work that is (`docs/architecture/le-tooling.md`, "The public pages a change reaches"). Then grep `docs/` and `website/`, without its `blog/` and `changes/`, for the feature, its configuration words and its commands. A page that says Ze lacks what the work built is a page the work owes. A spec records the pages in its `### Public Pages` table, a fix outside a spec owes the same search, and an answer that no page covers the subject names the search behind it.

**`docs/` is the source and the wiki follows it.** The wiki is a separate repository that `/ze-doc-update` syncs from `docs/` with each update report, so every fact a wiki page states is in `docs/`, and is corrected there first. A closure leaves the wiki to that sync and names in its report the pages now behind: those the list names, and those a search by subject finds (`grep -il "<subject>" ../wiki/*.md`), because many wiki pages say nothing of the page they follow.

**Updating a page's source and publishing it are two facts, and a report states them apart.** Closure owes the source. Building the site for publication, and pushing the site or the wiki, wait for the owner's order.
