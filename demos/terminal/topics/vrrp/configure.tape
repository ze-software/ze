# Shared by the standalone topic and the continuous showcase.
Type "ze-demo card topic-vrrp overview"
Enter
Sleep 3s
Hide
Type "ze-demo run vrrp-tracking await absent"
Enter
Wait+Screen /Topic ready/
Type "clear"
Enter
Show
Type "cat /src/tmp/terminal-demos/state/showcase-lab/ze.pid"
Enter
Sleep 1s
Type "ze cli -c 'show vrrp | no-more'"
Enter
Sleep 2s
Type "sshpass -e ssh ze-demo"
Enter
Wait+Screen /ze> /
Type "configure"
Enter
Wait+Screen /ze#/
Card topic-vrrp group
Type "load file absolute merge topics/vrrp/1-group.conf"
Enter
Wait+Screen /merged from \S*1-group\.conf/
Sleep 1500ms
Type "show | compare"
Enter
Wait+Screen /\+ /
Sleep 5s
Card topic-vrrp tracking
Type "load file absolute merge topics/vrrp/2-tracking.conf"
Enter
Wait+Screen /merged from \S*2-tracking\.conf/
Sleep 1500ms
Type "show | compare"
Enter
Sleep 5s
Type "commit now"
Enter
Wait+Screen /Session committed/
Sleep 1500ms
Type "exit"
Enter
Wait+Screen /operational\]/
Type "exit"
Enter
Wait+Screen /\$ /
