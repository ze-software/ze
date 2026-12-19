Output artifacts/rbac.webm
Source common.tape
Set WaitTimeout 60s

Hide
Type "cd /src/demos/terminal/rbac"
Enter
Type "export ZE_CONFIG_DIR=/src/tmp/terminal-demos/state/rbac/config NOC_PASSWORD=noc-secret ADMIN_PASSWORD=admin-secret"
Enter
Type "ze-demo run rbac start"
Enter
Wait+Screen /terminal demo ready/
Type "ze-demo card rbac intro"
Enter
Show
Wait+Screen /====/
Sleep 250ms
Screenshot artifacts/rbac.png

Hide
Type "clear"
Enter
Show
Type "ze config show rbac.conf system authorization profile version-check"
Enter
Wait+Screen /edit default-action deny/
Sleep 3s
Type "ze config show rbac.conf system authentication user noc | grep '^profile '"
Enter
Wait+Screen /(?m)^profile version-check *$/
Sleep 2s

Hide
Type "export ZE_SSH_PASSWORD=noc-secret"
Enter
Type "clear"
Enter
Show
Type "ze cli --user noc -c 'show version'"
Enter
Wait+Screen /(?m)^version\s+ze /
Sleep 2500ms
Type "ze cli --user noc -c 'show health'"
Enter
Wait+Screen /restricted by access control/
Sleep 3s

Hide
Type "ze-demo card rbac deny"
Enter
Show
Sleep 4500ms

Hide
Type "clear"
Enter
Show
Type "ze cli --user noc -c 'clear interface counters all'"
Enter
Wait+Screen /restricted by access control/
Sleep 3s
Sleep 1500ms

Hide
Type "ze-demo card rbac edit"
Enter
Show
Sleep 4500ms

Hide
Type "clear"
Enter
Show
Type "ze cli --user noc"
Enter
Wait+Screen /ze> /
Type "configure"
Enter
Wait+Screen /restricted by access control: config enter/
Sleep 6s
Hide
Type "exit"
Enter
Wait+Screen /\$ /
Type "ze-demo run rbac stop"
Enter
Wait+Screen /terminal demo stopped/
Type "ze-demo card rbac recap"
Enter
Show
Sleep 4500ms
