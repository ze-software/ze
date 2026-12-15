Output artifacts/rib-fib.webm
Source common.tape

Hide
Type "export ZE_CONFIG_DIR=/src/tmp/terminal-demos/state/rib-fib/config ZE_INIT_INPUT=/src/tmp/terminal-demos/state/rib-fib/init.input ZE_SSH_PASSWORD=secret123 SSHPASS=secret123"
Enter
Type "ze-demo run rib-fib prepare"
Enter
Wait+Screen /RIB\/FIB demo prepared/
Type "ze init < $ZE_INIT_INPUT >/dev/null"
Enter
Type "ze-demo run rib-fib start"
Enter
Wait+Screen /RIB\/FIB demo ready/
Type "clear"
Enter
Type "ze-demo card rib-fib intro"
Enter
Show
Wait+Screen /====/
Sleep 250ms
Screenshot artifacts/rib-fib.png

Hide
Type "clear"
Enter
Show
Type "ze cli -c 'request bgp rib inject 192.0.2.10 ipv4/unicast 198.51.100.0/24 origin igp nexthop 127.0.0.1 med 42'"
Enter
Sleep 2s
Type "ze cli -c 'show bgp rib | best | limit prefix 198.51.100.0/24 | no-more'"
Enter
Wait+Screen /best-peer/
Sleep 3s
Type "ip -details route show exact 198.51.100.0/24"
Enter
Wait+Screen /proto 250/
Sleep 3s

Hide
Type "clear"
Enter
Type "ze-demo card rib-fib recap"
Enter
Show
Sleep 4500ms
