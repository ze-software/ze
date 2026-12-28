| Date | Spec | Surface | Symptom | Fix |
|------|------|---------|---------|-----|
| 2026-12-01 | spec-doctor-coverage-6-bgp-engine | Selected-configuration restore | `ReadRestoreSource` returns just the selected configuration's name and bytes. A backup can hold its enforced IRR lists and firewall DNS answers, yet a successful config restore drops both. | fixed: validate and restore the selected configuration's saved filtering inputs with its active version. |
