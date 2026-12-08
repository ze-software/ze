# A client's settings for a feature belong to that feature's YANG module

Thomas Mangin, 2026-10-12, recorded as an owner request by commit
`2e906bc21b` ("plan: spec moving client opt-ins into the feature that owns
them"). His own words were not kept; the words below are the wording that
commit recorded, in the Task of what is now
`plan/post-release/engineering/spec-yang-feature-opt-ins-owned-by-feature.md`:

> Owner request (Thomas, 2026-10-12): the settings a client gives feature X (the
> BFD timers or the BFD profile a BGP peer uses) are X's configuration. The YANG
> node that holds them MUST be defined by X's module, attached to the client's
> tree by `augment`, and MUST NOT exist in a binary that does not carry X. The
> client module MUST NOT define X's settings itself.

The same commit's body states it as "Owner rule (2026-10-12): a client's
settings for feature X are declared by X's module through augment and do not
exist in a binary without X."

What it decides: the module of the feature declares the setting on the
client's tree, a build without the feature has no such node, and the client
module never declares it. `plan/release/fixes/spec-yang-feature-opt-in-missing-build-refusal.md`
applies it to the BFD and LDP settings and cites it as "the owner's rule of
2026-10-12".
