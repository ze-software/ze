# BGP route refusal accounting

Thomas Mangin, 2026-12-01.

Two plugin workers can submit routes to the same neighbour at the same time. Counting both refusals and publishing the reason and time of the latest refusal as one observation requires synchronizing the update. Successful routes incur no work for that record. Asked whether to keep the exact details, Thomas chose:

> Keep the exact count, reason, and time
