Type "ze-demo card topic-commit-confirmed lab"
Enter
Wait+Screen /====/
Sleep 3s
Type "ze-demo card topic-commit-confirmed overview"
Enter
Wait+Screen /====/
Sleep 3s
Type "sshpass -e ssh ze-demo"
Enter
Wait+Screen /ze> /
Type "configure"
Enter
Wait+Screen /ze#/
Type "show system"
Enter
Wait+Screen /(?m)^(?:[+*] )?host edge-original *$/
Sleep 1500ms
Card topic-commit-confirmed trial
Type "load file absolute merge topics/commit-confirmed/1-trial-host.conf"
Enter
Wait+Screen /merged from \S*1-trial-host\.conf/
Type "show | compare"
Enter
Wait+Screen /\+\s+system host edge-trial/
Sleep 1500ms
# Fifteen seconds, not fewer: the reading floor after Confirm within, the
# typing of show system and its settle must all land before the rollback,
# or the rollback resets the input line and edge-trial is never shown.
Type "commit confirmed 15"
Enter
Wait+Screen /Confirm within/
Type "show system"
Enter
Wait+Screen /(?m)^(?:[+*] )?host edge-trial *$/
Sleep 1s
Wait+Screen /automatically rolled back/
Sleep 1500ms
