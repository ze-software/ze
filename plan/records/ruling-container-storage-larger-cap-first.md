# Propose a larger cap before clearing a container's writable layer

Thomas Mangin, 2026-12-24, about the fix line `ze doctor` prints when a
container's writable layer is nearly full

The fix line was `ze clear container layer name <instance>`, which deletes
everything the container has written there. He ruled

> you should propose larger first and if not possible then the current one

"The current one" is that clear command. The fix line of a volume already
raised its size and did not change.
