# le and ze are separate programs

On 2026-12-26 Thomas asked why the development program `le` carries code of the
router. He dictated: "Check if it's true because we don't want the Z code in
Lee, only the L code. In that case, it's a bug in the design of the registering
code because the two programs should be separate." The transcription writes Ze as
"Z" and `le` as "Lee" and "L". He then ordered: "Please write a spec for
splitting correctly the two programs."

Three ways to split them were put to him. He chose "Ask a Ze binary". The text
of that choice, as he read it:

> `le` contains no tool that loads Ze. Checks run a `ze` built from the same
> commit and read the list it prints. Tests that run Ze's code directly move
> into a Ze test build that `le` starts. This is a true separation and the
> second `le` build disappears. It costs the most work, and those checks must
> build `ze` first.

The same day he was asked how much of Ze's library code may stay in `le`, and
asked to understand the image building first. Two cases were explained to him.
In the first, `le` keeps only a shared toolbox (the code that reads commands and
prints tables, and the YANG compiler, which runs before Ze can be built), and
`./le build gokrazy` starts `ze-host` to build the image. In the second, `le`
keeps building images itself. Asked "Should `le` hand image building to
`ze-host` (case 1), or keep building images itself (case 2)?", he answered:
"Yes, Handle it with ze-host."

`plan/post-release/engineering/spec-le-own-binary.md` carries the design.
