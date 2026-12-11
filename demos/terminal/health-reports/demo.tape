Output artifacts/health-reports.webm
Source common.tape
Set WaitTimeout 60s

Hide
Type "export ZE_CONFIG_DIR=/src/tmp/terminal-demos/state/health-reports/config ZE_INIT_INPUT=/src/tmp/terminal-demos/state/health-reports/init.input ZE_SSH_PASSWORD=secret123 SSHPASS=secret123"
Enter
Type "ze-demo run health-reports prepare"
Enter
Wait+Screen /Health reports demo prepared/
Type "ze init < $ZE_INIT_INPUT >/dev/null"
Enter
Type "ze-demo run health-reports start"
Enter
Wait+Screen /Health reports demo ready/
Type "clear"
Enter
Type "ze-demo card health-reports intro"
Enter
Show
Wait+Screen /====/
Sleep 250ms
Screenshot artifacts/health-reports.png

Hide
Type "clear"
Enter
Show
Type "sshpass -e ssh ze-demo"
Enter
Wait+Screen /stale prefix data/
Sleep 2500ms
Type "exit"
Enter
Wait+Screen /ze>/
Type "exit"
Enter
Wait+Screen /\$ /
Type "sshpass -e ssh ze-demo 'show health'"
Enter
Wait+Screen /ipsec/
Wait+Screen /status\s+down/
Sleep 3s
Type "sshpass -e ssh ze-demo 'show warnings | limit source bgp'"
Enter
Wait+Screen /prefix-stale/
Wait+Screen /count\s+1/
Sleep 3s
Type "sshpass -e ssh ze-demo 'request peer 127.0.0.2 teardown 4'"
Enter
Wait+Screen /(?m)^peer\s+127\.0\.0\.2/
Wait+Screen /subcode\s+4/
Sleep 2s
Type "sshpass -e ssh ze-demo 'show errors source bgp'"
Enter
Wait+Screen /notification-sent/
Sleep 3s
Sleep 1500ms
Sleep 1500ms
Sleep 1500ms

Hide
Type "ze-demo run health-reports stop"
Enter
Wait+Screen /Health reports demo stopped/
Type "clear"
Enter
Type "ze-demo card health-reports recap"
Enter
Show
Sleep 4500ms
