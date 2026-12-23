---
kind: note
level:
stage:
rationale: ai/rationale/known-reds-first.md
---
**A red matters for one reason: it can say the product is wrong.** One read of the failing assertion, and of the function that produces the value it names, tells whether it does (`ai/rules/evidence.md`). A product defect in the work in hand is fixed at its source, with the assertion left as strong as it was (`ai/rules/completion.md`). Broken test scaffolding is worth repairing when it hides the proof the task needs. Any other scaffolding repair takes the session away from the product, so it is reported, and a session that has already made two of them, in this context or before a handoff, is drifting.
**A run answers once.** Its log already holds every red it found, so reading it whole gives the list to work through, and each fix is proven by its own test, alone and under the load that broke it. A wider run before that list is empty spends hours measuring again what is already known, or noise from the load beside it. The commands that run one test are in `docs/contributing/running-commands.md` for Go and in `docs/functional-tests.md`, "Run a single test", for a `.ci`.
