# Pre-Release, and the Product Is the Deliverable

**When:** when a test or a gate goes red, when you are about to re-run a check, or when you are deciding what a commit owes
**Severity:** blocking
**Related:** completion, precommit-verify, testing, git-safety

## Directives

**Ze is pre-release: there is no release, no version, no tag, and nobody consumes `main`, so a red reaches no user.** Its only cost today is the session that stops to clear it. The checks in this repository were built for a product that ships, and sessions once spent their whole budget on them: find a red, own it, repair it, run the gate again, find the next one. The product change the session was opened for is what got dropped, and work that was finished never landed.
**That is why a red never holds a commit.** The commit names the red and its cause in its body, and finished work is safe from the next crash or checkout. The green tree is owed at the release, and CI judges each pushed commit on the way there.

**A red matters for one reason: it can say the product is wrong.** One read of the failing assertion, and of the function that produces the value it names, tells whether it does (`ai/rules/evidence.md`). A product defect in the work in hand is fixed at its source, with the assertion left as strong as it was (`ai/rules/completion.md`). Broken test scaffolding is worth repairing when it hides the proof the task needs. Any other scaffolding repair takes the session away from the product, so it is reported, and a session that has already made two of them, in this context or before a handoff, is drifting.
**A run answers once.** Its log already holds every red it found, so reading it whole gives the list to work through, and each fix is proven by its own test, alone and under the load that broke it. A wider run before that list is empty spends hours measuring again what is already known, or noise from the load beside it. The commands that run one test are in `docs/contributing/running-commands.md` for Go and in `docs/functional-tests.md`, "Run a single test", for a `.ci`.

## What This Never Relaxes

Verification follows the agreed task. These safeguards still apply.

| Unchanged | Why it is not instrument work |
|-----------|-------------------------------|
| Correctness and interoperability of implemented capabilities (`ai/rules/rfc-compliance.md`) | Existing behavior needs proof and exposed defects need fixes. An absent requirement of an implemented RFC stays a recorded gap until it is implemented, and it is owed work |
| The ban on deleting or weakening a test to clear a red (`ai/rules/testing.md`) | Weakening hides a product defect. Leaving the test red hides nothing, so it is the permitted move |
| The ban on calling half-written product code finished (`ai/rules/completion.md`) | A completion claim is about the product, and a red test never earns one either way |
| Reading the producer before claiming what code does (`ai/rules/evidence.md`) | Routing a red needs the same one read this rule already asks for |
