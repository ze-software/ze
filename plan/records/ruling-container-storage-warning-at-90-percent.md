# Warn about container storage from 90% of its cap

Thomas Mangin, 2026-12-24, after the appliance storage test showed a container
whose writes were refused with no warning from `ze doctor`

He was asked

> Should `ze doctor` warn when a container's storage reaches 90% of its cap,
> instead of only at exactly 100%?

The recommendation he read was to warn from 90% and leave the cap itself as it
is. The alternative was to keep the warning at exactly 100% and make the test
write in smaller pieces, which would have left operators without the warning.
He answered

> fix
