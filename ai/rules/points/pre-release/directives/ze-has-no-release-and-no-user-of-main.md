---
kind: note
level:
stage:
rationale: ai/rationale/pre-release.md
---
**Ze is pre-release: there is no release, no version, no tag, and nobody consumes `main`, so a red reaches no user.** Its only cost today is the session that stops to clear it. The checks in this repository were built for a product that ships, and sessions once spent their whole budget on them: find a red, own it, repair it, run the gate again, find the next one. The product change the session was opened for is what got dropped, and work that was finished never landed.
**That is why a red never holds a commit.** The commit names the red and its cause in its body, and finished work is safe from the next crash or checkout. The green tree is owed at the release, and CI judges each pushed commit on the way there.
