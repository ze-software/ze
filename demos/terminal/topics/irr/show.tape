Compact Type "ze-demo card topic-irr proof"
Compact Enter
Compact Wait+Screen /====/
Compact Sleep 2500ms
Chaptered Card irr-filter verify
Type "ze cli -c 'show bgp irr | yaml | no-more'"
Enter
Wait+Screen /status: ok/
Chaptered Sleep 5s
Type "ze cli -c 'show bgp irr | prefixes | limit peer customer | yaml | no-more'"
Enter
Wait+Screen /2001:db8::\/32/
Compact Sleep 1500ms
Chaptered Sleep 6s
Type "ze cli -c 'show bgp irr check customer 10.0.0.0/24 | yaml | no-more'"
Enter
Wait+Screen /accepted: true/
Chaptered Sleep 5s
Type "ze cli -c 'show bgp irr check customer 192.168.0.0/24 | yaml | no-more'"
Enter
Wait+Screen /accepted: false/
Chaptered Sleep 5s
Type "ze cli -c 'show rib bgp | adj-rib-in | limit peer customer | no-more'"
Enter
Wait+Screen /10\.0\.0\.0\/24/
Wait+Screen /10\.0\.1\.0\/24/
Compact Sleep 2s
Compact Type "ze-demo card topic-irr failure"
Compact Enter
Compact Wait+Screen /====/
Compact Sleep 2500ms
Chaptered Sleep 5s
Chaptered Card irr-filter wrong
Type "sshpass -e ssh ze-demo"
Enter
Wait+Screen /ze> /
Type "configure"
Enter
Wait+Screen /ze#/
Compact Card topic-irr wrong
Type "load file absolute merge topics/irr/4-wrong-as-set.conf"
Enter
Wait+Screen /merged from \S*4-wrong-as-set\.conf/
Type "show | compare"
Enter
Wait+Screen /AS-V4ONLY/
Chaptered Sleep 5s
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
Chaptered Card irr-filter diagnose
Type "ze cli -c 'show bgp irr check customer 10.0.0.0/24 | yaml | no-more'"
Enter
Wait+Screen /accepted: false/
Chaptered Sleep 5s
Type "ze cli -c 'show bgp irr | prefixes | limit peer customer | yaml | no-more'"
Enter
Wait+Screen /192\.0\.2\.0\/24/
Type "ze cli -c 'show rib bgp | adj-rib-in | limit peer customer | no-more'"
Enter
Wait+Screen /192\.0\.2\.0\/24/
Compact Sleep 2s
Compact Type "ze-demo card topic-irr recovery"
Compact Enter
Compact Wait+Screen /====/
Compact Sleep 2500ms
Chaptered Sleep 5s
Chaptered Card irr-filter repair
Type "sshpass -e ssh ze-demo"
Enter
Wait+Screen /ze> /
Type "configure"
Enter
Wait+Screen /ze#/
Compact Card topic-irr as-set
Type "load file absolute merge topics/irr/2-as-set.conf"
Enter
Wait+Screen /merged from \S*2-as-set\.conf/
Type "show | compare"
Enter
Wait+Screen /AS-TEST/
Chaptered Sleep 5s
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
Chaptered Sleep 5s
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
Chaptered Sleep 5s
Type "ze cli -c 'show rib bgp | adj-rib-in | limit peer customer | no-more'"
Enter
Wait+Screen /10\.0\.0\.0\/24/
Wait+Screen /10\.0\.1\.0\/24/
Compact Sleep 2500ms
Chaptered Sleep 6s
Chaptered Card irr-filter named
Chaptered Type "sshpass -e ssh ze-demo"
Chaptered Enter
Chaptered Wait+Screen /ze> /
Chaptered Type "configure"
Chaptered Enter
Chaptered Wait+Screen /ze#/
Chaptered Type "load file absolute merge topics/irr/5-named-set.conf"
Chaptered Enter
Chaptered Wait+Screen /merged from \S*5-named-set\.conf/
Chaptered Type "show | compare"
Chaptered Enter
Chaptered Wait+Screen /bgp-filter-irr:AS-TEST/
Chaptered Sleep 5s
Chaptered Type "commit now"
Chaptered Enter
Chaptered Wait+Screen /Session committed/
Chaptered Type "exit"
Chaptered Enter
Chaptered Wait+Screen /operational\]/
Chaptered Type "exit"
Chaptered Enter
Chaptered Wait+Screen /\$ /
Chaptered Type "ze cli -c 'show bgp irr | limit peer transit | yaml | no-more'"
Chaptered Enter
Chaptered Wait+Screen /selected-by: filter/
Chaptered Sleep 5s
Chaptered Card irr-filter result
