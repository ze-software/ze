# Codex CLI hook design direction

On 2026-12-14 Thomas requested "One check chain, zero duplicated policy"
and "never fake or silently skip a missing gate". He specified the timing
as "write a spec for after release". Asked whether to use an in-process
adapter with verified reads or a separate patch preview process, he chose
"Use the in-process adapter and verified reads".

This records the direction for design review. Implementation still requires
approval of the complete design.
