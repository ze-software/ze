---
kind: note
level:
stage:
---
**Wire every new verification gate into `StagesForMode`** (`internal/le/verify/engine/stages.go`), explicitly naming which of `fullStages`, `staticcheckStages`, and `fastStages` it joins. An unregistered gate compiles, passes unit tests, and checks nothing.
