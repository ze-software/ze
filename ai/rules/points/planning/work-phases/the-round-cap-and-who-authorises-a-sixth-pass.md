---
kind: note
level:
stage:
rationale: ai/rationale/planning.md
---
**Five review rounds belong to the session; the sixth is Thomas's decision.** A script cannot verify who typed `--owner-authorised`, so never set it unasked—stop at round five, explain what keeps failing, and ask whether to continue (and pass `--rounds-reason` naming the defect found). Three rounds that each find the same class of defect say that the approach produces it, and one more patch only moves it. Stop patching after the third: make the design simpler, replace it, or hand the job to the mechanism that already owns it, then review the new shape.
