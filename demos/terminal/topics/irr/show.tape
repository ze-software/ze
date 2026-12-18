Type "ze-demo card topic-irr proof"
Enter
Wait+Screen /====/
Sleep 2500ms
Type "ze cli -c 'show bgp irr | yaml | no-more'"
Enter
Wait+Screen /status: ok/
Type "ze cli -c 'show bgp irr | prefixes | limit peer customer | yaml | no-more'"
Enter
Wait+Screen /2001:db8::\/32/
Sleep 1500ms
Type "ze cli -c 'show bgp irr check customer 10.0.0.0/24 | yaml | no-more'"
Enter
Wait+Screen /accepted: true/
Type "ze cli -c 'show bgp irr check customer 192.168.0.0/24 | yaml | no-more'"
Enter
Wait+Screen /accepted: false/
Type "ze cli -c 'show rib bgp | adj-rib-in | limit peer customer | no-more'"
Enter
Wait+Screen /10\.0\.0\.0\/24/
Wait+Screen /10\.0\.1\.0\/24/
Sleep 2s
Type "ze-demo card topic-irr failure"
Enter
Wait+Screen /====/
Sleep 2500ms
Type "sshpass -e ssh ze-demo"
Enter
Wait+Screen /ze> /
Type "configure"
Enter
Wait+Screen /ze#/
Card topic-irr wrong
Type "load file absolute merge topics/irr/4-wrong-as-set.conf"
Enter
Wait+Screen /merged from \S*4-wrong-as-set\.conf/
Type "show | compare"
Enter
Wait+Screen /AS-V4ONLY/
Type "commit now"
Enter
Wait+Screen /Session committed/
Type "exit"
Enter
Wait+Screen /operational\]/
Type "exit"
Enter
Wait+Screen /\$ /
Hide
Type "ze-demo run showcase-lab control customer reannounce"
Enter
Wait+Screen /Customer routes announced/
Type "ze-demo run irr-filter await wrong"
Enter
Wait+Screen /Topic ready/
Type "clear"
Enter
Show
Type "ze cli -c 'show bgp irr check customer 10.0.0.0/24 | yaml | no-more'"
Enter
Wait+Screen /accepted: false/
Type "ze cli -c 'show bgp irr | prefixes | limit peer customer | yaml | no-more'"
Enter
Wait+Screen /192\.0\.2\.0\/24/
Type "ze cli -c 'show rib bgp | adj-rib-in | limit peer customer | no-more'"
Enter
Wait+Screen /192\.0\.2\.0\/24/
Sleep 2s
Type "ze-demo card topic-irr recovery"
Enter
Wait+Screen /====/
Sleep 2500ms
Type "sshpass -e ssh ze-demo"
Enter
Wait+Screen /ze> /
Type "configure"
Enter
Wait+Screen /ze#/
Card topic-irr as-set
Type "load file absolute merge topics/irr/2-as-set.conf"
Enter
Wait+Screen /merged from \S*2-as-set\.conf/
Type "show | compare"
Enter
Wait+Screen /AS-TEST/
Type "commit now"
Enter
Wait+Screen /Session committed/
Type "exit"
Enter
Wait+Screen /operational\]/
Type "exit"
Enter
Wait+Screen /\$ /
Type "ze cli -c 'update irr as-set AS-TEST | yaml | no-more'"
Enter
Wait+Screen /ipv4-count:/
Type "ze-demo run showcase-lab control customer reannounce"
Enter
Wait+Screen /Customer routes announced/
Hide
Type "ze-demo run irr-filter await healthy"
Enter
Wait+Screen /Topic ready/
Type "clear"
Enter
Show
Type "ze cli -c 'show bgp irr check customer 10.0.0.0/24 | yaml | no-more'"
Enter
Wait+Screen /accepted: true/
Type "ze cli -c 'show rib bgp | adj-rib-in | limit peer customer | no-more'"
Enter
Wait+Screen /10\.0\.0\.0\/24/
Wait+Screen /10\.0\.1\.0\/24/
Sleep 2500ms
