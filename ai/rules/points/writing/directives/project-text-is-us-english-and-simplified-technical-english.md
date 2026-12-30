---
kind: directive
level: MUST
stage:
rationale: ai/rationale/writing.md
---
**Project text MUST be US English and Simplified Technical English (ASD-STE100 Issue 9), and prose written in Thomas's voice MUST be UK English.** Who is speaking decides the spelling. Text about Ze is US English, like the software it describes: Go identifiers, comments and godoc, error messages, CLI output, YANG descriptions, `docs/`, `ai/`, `plan/`, and commit messages. Text that is Thomas speaking is UK English (`colour`, `behaviour`, `licence` as a noun): blog posts, articles, essays, emails, and the update reports, all produced under the `/ze-author` skill. Fix UK spelling that has drifted into `docs/` in a file you already touch, never by a global replace, because some occurrences are quoted external text.

**STE is a guideline. It is not a law, and it is not a gate.** It exists because English is a second language for many operators, and a sentence they misread becomes a misconfigured router. The checker reports and lets the work through, so apply a finding when it makes the text clearer and never rewrite a sentence only to satisfy a count. The six habits, the word choices, the sentence limits, the detail budget, the comparison rules and the config-example rules are in `docs/contributing/writing-style.md`. Read that page before documentation work, a deep prose review, or resolving an STE finding.
