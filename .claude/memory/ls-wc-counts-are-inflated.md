---
name: ls-wc-counts-are-inflated
description: "Counting with `ls <dir> | wc -l` in this environment is off by one; use find instead"
metadata:
  type: reference
---

In this shell, `ls <directory>` emits long format with a leading `total NNN`
line, so `ls <dir> | wc -l` returns one MORE than the file count. `ls <glob>`
(explicit file arguments) prints no `total` line and counts correctly, which is
what makes the error inconsistent and easy to miss.

Use `find <dir> -maxdepth 1 -mindepth 1 | wc -l` when the count is a fact you
will state.

On 2026-08-07 this produced a wrong claim to Thomas: `ls ai/skills | wc -l`
returned 31, and a review document saying "30 skills" was called incorrect. The
document was right. `find` confirmed 30.

**Why:** an off-by-one in a directory count reads as a verified fact, and it is
exactly the kind of claim `ai/rules/evidence.md` says to derive from the
producer rather than a convenient command.

**How to apply:** before stating any count of files in a directory, use `find`,
not `ls | wc -l`.

The same long format breaks command substitution: `f=$(ls -t dir/*.log | head -1)`
yields a `-rw-r--r-- 1 thomas ...` line, not a path, and the next command fails
with "invalid option" (seen twice on 2026-11-14). To pick the newest file use
`find <dir> -name '<pat>' | xargs stat -f '%m %N' | sort -rn | head -1 | cut -d' ' -f2`.
Related: a `./le job run ... quiet` log is named from a hash of the command, so
rerunning the same command overwrites the earlier log: copy a log you need to
keep (a red run) before the rerun.
