# Config Design Rationale

Why: `ai/rules/config.md`

## Why a configuration file carries no format number
- A Ze configuration file never says which edition of the syntax it is written in: no line such as `version 3;`
- This is about that line alone. The version of the Ze binary (year, week, number) is public, and so is the history of configurations a router has run: commands, web pages and code may name and show both
- The infrastructure that converts a config written in an older format of Ze's own syntax stays (`ze config migrate`, the start-time evolution, the relocated-block and retired-leaf registries); the conversion of one format change is written only once Ze has a stable release, and a YANG change converts the repository's configs in the same work (`ai/META-DECISIONS.md`)
- A format number in the file encourages "check the number, branch on it" logic, which accumulates forever

## Why Fail on Unknown
- Unknown key at any level -> fail with clear error
- No silent ignore of typos or deprecated fields
- Forces an explicit edit, prevents subtle misconfiguration
- Error message should suggest closest valid key if possible
