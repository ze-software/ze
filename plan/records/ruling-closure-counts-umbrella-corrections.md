# What counts as the correction of a departure when a spec closes

On 31 December 2026 Thomas was asked: "Shall I make both changes to the
closure check and then close the three specs?" He answered: "Okay, that sounds
good to me, yes."

The two changes put to him:

1. When a child spec closes, commits made for its own parent also count. The
   commits of unrelated specs still do not.
2. When a spec departs from an RFC, the check asks for the correction in Ze's
   own summary of that RFC, not in the published text.

He was told what stays the same: an independent judge still approves every
departure, and a page that nobody corrected still blocks the closure.

## Why the question came up

The work of `spec-bgp-graceful-restart-rfc-defects` and its two child specs was
committed under the parent, because a commit names one spec. The pages were
correct, and the check refused the children. The parent departs from RFC 4271
and RFC 7313, and the check asked for an edit of the RFC texts.

## How it was applied

The first change also covers the news file of a child spec and the pages that
file names, because the same check reads both from the commits of the spec.
