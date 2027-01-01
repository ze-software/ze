# Ruling: keep the command equivalents audit folder on the Linux server

Decision: the folder `tmp/command-equivalents-audit/` on the Linux server is
kept. It holds the only copy of the original audit files behind the website's
command equivalents, whose audited command map is committed in `0a034d207d`.

Forbids: deleting that folder in a cleanup of `tmp/` or of the server's checkout.

Source: the handover page of 2026-12-21 on the website comparisons, which recorded
it by 2026-12-22 as "Thomas ordered that folder kept." The page did not quote his
words. It closed on 2027-01-01 and is in the history of `plan/handover/`.

Date recorded here: 2026-12-30. The folder was not checked on the server that day.
