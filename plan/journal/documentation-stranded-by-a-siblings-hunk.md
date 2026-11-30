# Documentation stranded by a sibling session's hunk

A change makes a page wrong, so the work that changed the behavior writes the
page edit in the same piece of work, which is what `ai/rules/documentation.md`
requires. Then the commit cannot carry it: another session already holds an
uncommitted hunk in the same file, and `./le commit create` stages whole files,
so naming the page would carry that session's work into this commit.

The edit is written, correct and verified against its producers, and it lives
nowhere but one working tree. It dies at the next clean, checkout or machine.
Nothing is red, no gate fires, and the spec that owed the page is closed and
gone, so the only thing that remembers the page is owed is a row like this one.

The tell is a documentation checklist row that can be answered neither Yes nor
No: the text exists, and the commit that should carry it cannot.

Two repairs exist and both are outside the closing session's reach. The sibling
session commits its hunk, after which one small commit lands the page. Or the
owner authorizes the closing commit to carry the whole file. Neither is a
decision the closing agent may take on its own, because the ban on carrying
another session's work is in `ai/INSTRUCTIONS.md` and has no author-side
exception.

| Date | Spec | Surface | Symptom | Fix |
|------|------|---------|---------|-----|
| 2026-09-06 | ze-test-dns-stub | `docs/functional-tests.md`, the `### ze-test dns` section and the `caps=` token table | The written section stayed uncommitted because an ExaBGP session held an uncommitted hunk in the same page | fixed: the section landed, renamed with the tool, as `### le mock dns` in `docs/functional-tests.md`; `hunks` lands such a page beside a sibling's hunk now (2026-11-30, `spec-snapshot-builds-and-built-commits`) |
| 2026-09-06 | firewall-domain-group | `docs/guide/command-reference.md`, the `### show, update and clear firewall domain-group` section | The written section stayed uncommitted because the page held a pcap session's uncommitted hunk and three more | fixed: `### show, update and clear firewall domain-group` is in `docs/guide/command-reference.md` at HEAD (2026-11-30, `spec-snapshot-builds-and-built-commits`) |
| 2026-09-09 | plugin-query-mode | `docs/guide/command-reference.md`, the `### show plugin declarations` section beside `### show plugin list` | The written section stayed uncommitted because the page held an update-delay hunk whose anchor named an untracked file | fixed: `### show plugin declarations` is in `docs/guide/command-reference.md` at HEAD (2026-11-30, `spec-snapshot-builds-and-built-commits`) |
