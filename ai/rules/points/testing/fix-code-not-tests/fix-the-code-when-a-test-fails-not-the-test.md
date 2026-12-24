---
kind: directive
level: MUST NOT
stage:
---
- **On a failing test, show the observed failure, trace it to the producing code, fix the code, and rerun that test.** Golden files, fixtures, expected outputs, and `.ci` expectations are test data and MUST NOT be edited to turn red green without `ze-test-judge` approval.
- **When a test itself is wrong, state its exact defect before editing** (that explanation feeds `ze-test-judge` rather than replacing it), and report test maintenance separately from product fixes.
