# A failure is presented to the operator as a success

The code knows the operation failed, but hands the failure to the surface on
the path a success takes, so the operator reads it in a success's style or
place and can miss that nothing happened.

| Date | Spec | Surface | Symptom | Fix |
|------|------|---------|---------|-----|
| 2026-12-12 | spec-cli-command-rationalization-families (found in the login-on-tree run) | CLI editor commit (`cli/model_commands_commit.go`, `feedbackLine` in `model_render.go`) | A commit whose reload fails returns `commit failed: <error>` as a status message: `feedbackLine` draws it in `successStyle` (only `commit blocked` gets `errorStyle`), all its lines in the one feedback row, and `refreshConfig` fills the viewport with the config view, where `setError` puts a multi-line error. | open: return the failure as an error, drawn as one and whole in the viewport |
