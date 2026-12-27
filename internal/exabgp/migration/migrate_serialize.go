// Design: docs/architecture/core-design.md — config tree serialization to Ze format
// Overview: migrate.go — migration orchestration and neighbor conversion
// Related: migrate_routes.go — route conversion to update blocks
// Related: migrate_family.go — family syntax conversion helpers

package migration

import (
	"fmt"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/bgp/nlriconfig"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// Render serializes a migrated tree. An invalid route fails the whole export.
func Render(tree *config.Tree) (string, error) {
	if tree == nil {
		return "", nil
	}

	var buf textbuf.Buffer
	if err := serializeTreeIndent(tree, &buf, "", true); err != nil {
		return "", err
	}
	return buf.String(), nil
}

// needsQuotedValue reports whether v must be written as a quoted string for
// ze's tokenizer to read it back as one value. A value the migration wrote
// already bracketed or quoted is written as it is; every other value follows
// config.QuoteIfNeeded (configtext.QuoteToken), which quotes blanks, quotes,
// backslashes, brackets, leading parentheses, newlines, and delimiters.
func needsQuotedValue(v string) bool {
	if strings.HasPrefix(v, "[") && strings.HasSuffix(v, "]") {
		return false
	}
	if strings.HasPrefix(v, "\"") && strings.HasSuffix(v, "\"") && len(v) >= 2 {
		return false
	}
	return config.QuoteIfNeeded(v) != v
}

// writeQuotedValue writes v using Ze's canonical token quoting, escaping
// backslashes, double quotes, newlines, carriage returns, and tabs so ze's
// tokenizer reads it back unchanged.
func writeQuotedValue(buf *textbuf.Buffer, v string) {
	buf.Str(config.QuoteIfNeeded(v))
}

func serializeTreeIndent(tree *config.Tree, buf *textbuf.Buffer, indent string, isRoot bool) error {
	// Write simple values (sorted for deterministic output).
	keys := tree.Values()
	slices.Sort(keys)
	for _, key := range keys {
		v, ok := tree.Get(key)
		if !ok {
			continue
		}
		switch {
		case v == "":
			buf.WriteString(indent)
			buf.WriteString(key)
			buf.WriteString("\n")
		case needsQuotedValue(v):
			buf.WriteString(indent)
			buf.WriteString(key)
			buf.WriteString(" ")
			writeQuotedValue(buf, v)
			buf.WriteString("\n")
		default: // single word or already bracketed/quoted
			buf.WriteString(indent)
			buf.WriteString(key)
			buf.WriteString(" ")
			buf.WriteString(v)
			buf.WriteString("\n")
		}
	}

	// Write the environment root (for example reactor > update-groups false)
	// before bus and bgp so migrated configs preserve ExaBGP's per-peer
	// UPDATE building on disk.
	if envTree := tree.GetContainer("environment"); envTree != nil && isRoot {
		buf.WriteString(indent)
		buf.WriteString("environment {\n")
		if err := serializeTreeIndent(envTree, buf, indent+"\t", false); err != nil {
			return err
		}
		buf.WriteString(indent)
		buf.WriteString("}\n")
	}

	// Write reactor container (environment > reactor).
	if reactorTree := tree.GetContainer("reactor"); reactorTree != nil {
		buf.WriteString(indent)
		buf.WriteString("reactor {\n")
		if err := serializeTreeIndent(reactorTree, buf, indent+"\t", false); err != nil {
			return err
		}
		buf.WriteString(indent)
		buf.WriteString("}\n")
	}

	// Write the bus root (internal and external endpoints with their receive/send
	// filters) before the bgp root so operators see declared endpoints first.
	if bus := tree.GetContainer(busContainerKey); bus != nil && isRoot {
		serializeBus(bus, buf, indent)
	}

	// Write group blocks - wrap in bgp {} at root level.
	// Groups contain nested peer blocks.
	groupList := tree.GetListOrdered("group")
	if len(groupList) > 0 {
		if isRoot {
			buf.WriteString(indent)
			buf.WriteString("bgp {\n")
			indent += "\t"
		}
		for _, groupEntry := range groupList {
			buf.WriteString(indent)
			buf.WriteString("group ")
			buf.WriteString(groupEntry.Key)
			buf.WriteString(" {\n")
			var tb textbuf.Buffer
			groupIndent := tb.Str(indent).Byte('\t').String()
			// Write group-level values first.
			serializeGroupValues(groupEntry.Value, buf, groupIndent)
			// Write nested peer blocks.
			for _, peerEntry := range groupEntry.Value.GetListOrdered("peer") {
				buf.WriteString(groupIndent)
				buf.WriteString("peer ")
				buf.WriteString(peerEntry.Key)
				buf.WriteString(" {\n")
				if err := serializeTreeIndent(peerEntry.Value, buf, groupIndent+"\t", false); err != nil {
					return err
				}
				buf.WriteString(groupIndent)
				buf.WriteString("}\n")
			}
			buf.WriteString(indent)
			buf.WriteString("}\n")
		}
		if isRoot {
			indent = indent[:len(indent)-1]
			buf.WriteString(indent)
			buf.WriteString("}\n")
		}
	}

	// An ExaBGP configuration is a BGP daemon's configuration whether or not it
	// declares a neighbor, so the migrated file states the `bgp` root even when
	// it carries nothing. Ze loads its BGP engine from that root
	// (ConfigRoots matching, cmd/ze/hub/main.go), so a file without it starts a
	// daemon that answers no BGP command at all: `create bgp peer` reports "no
	// reactor loaded", and so does every announce a script sends.
	//
	// api-peer-lifecycle is exactly that config. It declares one process and no
	// neighbor, and its script creates the peer over the API.
	if isRoot && len(groupList) == 0 && len(tree.GetListOrdered("peer")) == 0 {
		buf.WriteString(indent)
		buf.WriteString("bgp {\n")
		buf.WriteString(indent)
		buf.WriteString("}\n")
	}

	// Write peer blocks (legacy -- should not appear after migration).
	peerList := tree.GetListOrdered("peer")
	if len(peerList) > 0 {
		if isRoot {
			buf.WriteString(indent)
			buf.WriteString("bgp {\n")
			indent += "\t"
		}
		for _, entry := range peerList {
			buf.WriteString(indent)
			buf.WriteString("peer ")
			buf.WriteString(entry.Key)
			buf.WriteString(" {\n")
			if err := serializeTreeIndent(entry.Value, buf, indent+"\t", false); err != nil {
				return err
			}
			buf.WriteString(indent)
			buf.WriteString("}\n")
		}
		if isRoot {
			indent = indent[:len(indent)-1]
			buf.WriteString(indent)
			buf.WriteString("}\n")
		}
	}

	// Write connection container (connection > remote, local, md5, ttl).
	if conn := tree.GetContainer("connection"); conn != nil {
		buf.WriteString(indent)
		buf.WriteString("connection {\n")
		if err := serializeTreeIndent(conn, buf, indent+"\t", false); err != nil {
			return err
		}
		buf.WriteString(indent)
		buf.WriteString("}\n")
	}

	// Write session container (session > asn, router-id, link-local, family, capability, add-path).
	if session := tree.GetContainer("session"); session != nil {
		buf.WriteString(indent)
		buf.WriteString("session {\n")
		if err := serializeTreeIndent(session, buf, indent+"\t", false); err != nil {
			return err
		}
		buf.WriteString(indent)
		buf.WriteString("}\n")
	}

	// Policy is peer-local: never grant future peers a group/global accept.
	if filter := tree.GetContainer("filter"); filter != nil {
		buf.WriteString(indent)
		buf.WriteString("filter {\n")
		for _, direction := range []string{"import", "export"} {
			policy := filter.GetContainer(direction)
			if policy == nil {
				continue
			}
			buf.WriteString(indent)
			buf.WriteString("\t")
			buf.WriteString(direction)
			buf.WriteString(" {\n")
			if err := serializeTreeIndent(policy, buf, indent+"\t\t", false); err != nil {
				return err
			}
			buf.WriteString(indent)
			buf.WriteString("\t}\n")
		}
		buf.WriteString(indent)
		buf.WriteString("}\n")
	}

	// Write role container (RFC 9234 BGP Role: peer > role { import ...; strict ...; }).
	if role := tree.GetContainer(roleContainer); role != nil {
		buf.WriteString(indent)
		buf.WriteString("role {\n")
		if err := serializeTreeIndent(role, buf, indent+"\t", false); err != nil {
			return err
		}
		buf.WriteString(indent)
		buf.WriteString("}\n")
	}

	// Write behavior container (behavior > group-updates, manual-eor).
	if behavior := tree.GetContainer("behavior"); behavior != nil {
		buf.WriteString(indent)
		buf.WriteString("behavior {\n")
		if err := serializeTreeIndent(behavior, buf, indent+"\t", false); err != nil {
			return err
		}
		buf.WriteString(indent)
		buf.WriteString("}\n")
	}

	// Write shutdown presence container (peer > shutdown).
	if tree.GetContainer("shutdown") != nil {
		buf.WriteString(indent)
		buf.WriteString("shutdown {\n")
		buf.WriteString(indent)
		buf.WriteString("}\n")
	}

	// Write local container (for sub-containers like connection > local).
	if local := tree.GetContainer("local"); local != nil {
		buf.WriteString(indent)
		buf.WriteString("local {\n")
		if err := serializeTreeIndent(local, buf, indent+"\t", false); err != nil {
			return err
		}
		buf.WriteString(indent)
		buf.WriteString("}\n")
	}

	// Write remote container (for sub-containers like connection > remote).
	if remote := tree.GetContainer("remote"); remote != nil {
		buf.WriteString(indent)
		buf.WriteString("remote {\n")
		if err := serializeTreeIndent(remote, buf, indent+"\t", false); err != nil {
			return err
		}
		buf.WriteString(indent)
		buf.WriteString("}\n")
	}

	// Write asn container (for session > asn).
	if asn := tree.GetContainer("asn"); asn != nil {
		buf.WriteString(indent)
		buf.WriteString("asn {\n")
		if err := serializeTreeIndent(asn, buf, indent+"\t", false); err != nil {
			return err
		}
		buf.WriteString(indent)
		buf.WriteString("}\n")
	}

	// Write md5 container (for connection > md5).
	if md5 := tree.GetContainer("md5"); md5 != nil {
		buf.WriteString(indent)
		buf.WriteString("md5 {\n")
		if err := serializeTreeIndent(md5, buf, indent+"\t", false); err != nil {
			return err
		}
		buf.WriteString(indent)
		buf.WriteString("}\n")
	}

	// Write ttl container (for connection > ttl).
	if ttl := tree.GetContainer("ttl"); ttl != nil {
		buf.WriteString(indent)
		buf.WriteString("ttl {\n")
		if err := serializeTreeIndent(ttl, buf, indent+"\t", false); err != nil {
			return err
		}
		buf.WriteString(indent)
		buf.WriteString("}\n")
	}

	// Write timer container (timer > receive-hold-time, timer > connect-retry).
	if timer := tree.GetContainer("timer"); timer != nil {
		buf.WriteString(indent)
		buf.WriteString("timer {\n")
		if err := serializeTreeIndent(timer, buf, indent+"\t", false); err != nil {
			return err
		}
		buf.WriteString(indent)
		buf.WriteString("}\n")
	}

	// Write nested containers.
	if cap := tree.GetContainer("capability"); cap != nil {
		buf.WriteString(indent)
		buf.WriteString("capability {\n")
		if err := serializeTreeIndent(cap, buf, indent+"\t", false); err != nil {
			return err
		}
		buf.WriteString(indent)
		buf.WriteString("}\n")
	}

	// Family entries stored as list entries by convertFamilyToList.
	familyList := tree.GetListOrdered("family")
	if len(familyList) > 0 {
		buf.WriteString(indent)
		buf.WriteString("family {\n")
		for _, entry := range familyList {
			buf.WriteString(indent)
			buf.WriteString("\t")
			buf.WriteString(entry.Key)
			// Serialize family sub-tree (e.g., prefix { maximum N; }) if present.
			if prefix := entry.Value.GetContainer("prefix"); prefix != nil {
				buf.WriteString(" { prefix {")
				if max, ok := prefix.Get("maximum"); ok {
					buf.WriteString(" maximum ")
					buf.WriteString(max)
					buf.WriteString(";")
				}
				buf.WriteString(" } }")
			}
			buf.WriteString("\n")
		}
		buf.WriteString(indent)
		buf.WriteString("}\n")
	}

	// Write add-path block (unified ADD-PATH + PATHS-LIMIT).
	if addPath := tree.GetContainer("add-path"); addPath != nil {
		buf.WriteString(indent)
		buf.WriteString("add-path {\n")
		if dir, ok := addPath.Get("direction"); ok {
			buf.WriteString(indent)
			buf.WriteString("\tdirection ")
			buf.WriteString(dir)
			buf.WriteString("\n")
		}
		serializeAddPathFamilies(addPath, buf, indent)
		buf.WriteString(indent)
		buf.WriteString("}\n")
	}

	// Write hostname block (FQDN capability).
	if hostname := tree.GetContainer("hostname"); hostname != nil {
		buf.WriteString(indent)
		buf.WriteString("hostname {\n")
		if err := serializeTreeIndent(hostname, buf, indent+"\t", false); err != nil {
			return err
		}
		buf.WriteString(indent)
		buf.WriteString("}\n")
	}

	// Write graceful-restart container (session > capability > graceful-restart)
	// and its short-lived / long-lived sub-containers (ze-graceful-restart.yang).
	if gr := tree.GetContainer(capabilityGracefulRestart); gr != nil {
		buf.WriteString(indent)
		buf.WriteString("graceful-restart {\n")
		if err := serializeTreeIndent(gr, buf, indent+"\t", false); err != nil {
			return err
		}
		buf.WriteString(indent)
		buf.WriteString("}\n")
	}
	if shortLived := tree.GetContainer("short-lived"); shortLived != nil {
		buf.WriteString(indent)
		buf.WriteString("short-lived {\n")
		if err := serializeTreeIndent(shortLived, buf, indent+"\t", false); err != nil {
			return err
		}
		buf.WriteString(indent)
		buf.WriteString("}\n")
	}
	if longLived := tree.GetContainer("long-lived"); longLived != nil {
		buf.WriteString(indent)
		buf.WriteString("long-lived {\n")
		if err := serializeTreeIndent(longLived, buf, indent+"\t", false); err != nil {
			return err
		}
		buf.WriteString(indent)
		buf.WriteString("}\n")
	}

	// Write software-version block. keepExaBGPSoftwareVersionFraming
	// (migrate.go) builds it as a container, and a container nothing emits is
	// dropped however correctly the migration built it.
	if softwareVersion := tree.GetContainer("software-version"); softwareVersion != nil {
		buf.WriteString(indent)
		buf.WriteString("software-version {\n")
		if err := serializeTreeIndent(softwareVersion, buf, indent+"\t", false); err != nil {
			return err
		}
		buf.WriteString(indent)
		buf.WriteString("}\n")
	}

	// Write nexthop block (RFC 8950).
	if nexthop := tree.GetContainer("nexthop"); nexthop != nil {
		buf.WriteString(indent)
		buf.WriteString("nexthop {\n")
		if err := serializeTreeIndent(nexthop, buf, indent+"\t", false); err != nil {
			return err
		}
		buf.WriteString(indent)
		buf.WriteString("}\n")
	}

	// Write rib container.
	if rib := tree.GetContainer("rib"); rib != nil {
		buf.WriteString(indent)
		buf.WriteString("rib {\n")
		if err := serializeTreeIndent(rib, buf, indent+"\t", false); err != nil {
			return err
		}
		buf.WriteString(indent)
		buf.WriteString("}\n")
	}

	// Write adj container (for rib > adj).
	if adj := tree.GetContainer("adj"); adj != nil {
		buf.WriteString(indent)
		buf.WriteString("adj {\n")
		if err := serializeTreeIndent(adj, buf, indent+"\t", false); err != nil {
			return err
		}
		buf.WriteString(indent)
		buf.WriteString("}\n")
	}

	// Write attribute block (used in update blocks).
	if attr := tree.GetContainer("attribute"); attr != nil {
		buf.WriteString(indent)
		buf.WriteString("attribute {\n")
		if err := serializeTreeIndent(attr, buf, indent+"\t", false); err != nil {
			return err
		}
		buf.WriteString(indent)
		buf.WriteString("}\n")
	}

	// Write nlri block (used in update blocks) — stored as list entries.
	nlriEntries := tree.GetListOrdered("nlri")
	if len(nlriEntries) > 0 {
		buf.WriteString(indent)
		buf.WriteString("nlri {\n")
		for _, entry := range nlriEntries {
			fam := tree.ListEntryKey("nlri", entry.Key)
			words, err := nlriconfig.Format(fam, entry.Value)
			if err != nil {
				return fmt.Errorf("formatting migrated %s route: %w", fam, err)
			}
			buf.Str(indent).Byte('\t').Str(fam)
			for _, word := range words {
				if word != "[" && word != "]" {
					word = config.QuoteIfNeeded(word)
				}
				buf.Byte(' ').Str(word)
			}
			buf.WriteString("\n")
		}
		buf.WriteString(indent)
		buf.WriteString("}\n")
	}

	// Watchdog block (routes controlled via "request bgp watchdog announce/withdraw").
	if wdog := tree.GetContainer("watchdog"); wdog != nil {
		buf.WriteString(indent)
		buf.WriteString("watchdog {\n")
		if err := serializeTreeIndent(wdog, buf, indent+"\t", false); err != nil {
			return err
		}
		buf.WriteString(indent)
		buf.WriteString("}\n")
	}

	// Write update blocks (converted from announce/static/flow).
	for _, entry := range tree.GetListOrdered("update") {
		buf.WriteString(indent)
		buf.WriteString("update {\n")
		if err := serializeTreeIndent(entry.Value, buf, indent+"\t", false); err != nil {
			return err
		}
		buf.WriteString(indent)
		buf.WriteString("}\n")
	}

	// Templates are expanded via inherit, not serialized.
	return nil
}

// serializeGroupValues writes the group-level fields (everything except nested peer list).
// This avoids recursing into serializeTreeIndent which would also write peer blocks.
func serializeGroupValues(tree *config.Tree, buf *textbuf.Buffer, indent string) {
	// Write simple values (sorted for deterministic output).
	keys := tree.Values()
	slices.Sort(keys)
	for _, key := range keys {
		v, ok := tree.Get(key)
		if !ok {
			continue
		}
		buf.WriteString(indent)
		buf.WriteString(key)
		if v != "" {
			buf.WriteString(" ")
			buf.WriteString(v)
		}
		buf.WriteString("\n")
	}
}

// serializeAddPathFamilies writes the add-path family list block. A family
// entry carries its leaves, then each of its containers with that container's
// leaves (`limit { receive N; }`). The migration writes no deeper nesting.
func serializeAddPathFamilies(addPath *config.Tree, buf *textbuf.Buffer, indent string) {
	famBlock := addPath.GetContainer("family")
	if famBlock == nil {
		return
	}
	keys := famBlock.ContainerNames()
	if len(keys) == 0 {
		return
	}
	buf.WriteString(indent)
	buf.WriteString("\tfamily {\n")
	for _, key := range keys {
		buf.WriteString(indent)
		buf.WriteString("\t\t")
		buf.WriteString(key)
		sub := famBlock.GetContainer(key)
		if sub == nil {
			buf.WriteString("\n")
			continue
		}
		subVals := sub.Values()
		subContainers := sub.ContainerNames()
		if len(subVals) == 0 && len(subContainers) == 0 {
			buf.WriteString("\n") // no sub-keys, bare family entry
			continue
		}
		buf.WriteString(" {\n")
		serializeAddPathLeaves(sub, buf, indent+"\t\t\t")
		for _, name := range subContainers {
			buf.WriteString(indent)
			buf.WriteString("\t\t\t")
			buf.WriteString(name)
			buf.WriteString(" {\n")
			serializeAddPathLeaves(sub.GetContainer(name), buf, indent+"\t\t\t\t")
			buf.WriteString(indent)
			buf.WriteString("\t\t\t}\n")
		}
		buf.WriteString(indent)
		buf.WriteString("\t\t}\n")
	}
	buf.WriteString(indent)
	buf.WriteString("\t}\n")
}

// serializeAddPathLeaves writes each leaf of one add-path tree as
// `<name> <value>`, one per line at the given indent.
func serializeAddPathLeaves(tree *config.Tree, buf *textbuf.Buffer, indent string) {
	for _, name := range tree.Values() {
		value, _ := tree.Get(name)
		buf.WriteString(indent)
		buf.WriteString(name)
		buf.WriteString(" ")
		buf.WriteString(value)
		buf.WriteString("\n")
	}
}

// serializeBus renders the top-level `bus { endpoint <name> { ... } participant <path> { ... } }` block.
func serializeBus(bus *config.Tree, buf *textbuf.Buffer, indent string) {
	endpoints := bus.GetListOrdered(busEndpointListKey)
	participants := bus.GetListOrdered(busParticipantListKey)
	if len(endpoints) == 0 && len(participants) == 0 {
		return
	}
	buf.Str(indent).Str(busContainerKey).Str(" {\n")
	childIndent := indent + "\t"
	for _, entry := range endpoints {
		serializeBusEndpoint(entry.Key, entry.Value, buf, childIndent)
	}
	for _, entry := range participants {
		serializeBusParticipant(entry.Key, entry.Value, buf, childIndent)
	}
	buf.Str(indent).Str("}\n")
}

func serializeBusEndpoint(name string, ep *config.Tree, buf *textbuf.Buffer, indent string) {
	buf.Str(indent).Str(busEndpointListKey).Byte(' ').Str(name).Str(" {\n")
	bodyIndent := indent + "\t"

	if internalVal, ok := ep.Get(busInternalLeafKey); ok && internalVal != "" {
		buf.Str(bodyIndent).Str(busInternalLeafKey).Byte(' ').Str(internalVal).Byte('\n')
	}
	if procMode, ok := ep.Get("process"); ok && procMode != "" {
		buf.Str(bodyIndent).Str("process ").Str(procMode).Byte('\n')
	}
	if ext := ep.GetContainer(busExternalContainerKey); ext != nil {
		serializeBusExternal(ext, buf, bodyIndent)
	}
	if enc, ok := ep.Get("encoding"); ok && enc != "" {
		buf.Str(bodyIndent).Str("encoding ").Str(enc).Byte('\n')
	}
	if rib := ep.GetContainer(busRIBContainerKey); rib != nil {
		serializeBusRIB(rib, buf, bodyIndent)
	}
	if recv := ep.GetContainer(busReceiveContainerKey); recv != nil {
		serializeBusDirection(busReceiveContainerKey, busFromLeafKey, recv, buf, bodyIndent)
	}
	if send := ep.GetContainer(busSendContainerKey); send != nil {
		serializeBusDirection(busSendContainerKey, busToLeafKey, send, buf, bodyIndent)
	}

	buf.Str(indent).Str("}\n")
}

func serializeBusParticipant(path string, part *config.Tree, buf *textbuf.Buffer, indent string) {
	buf.Str(indent).Str(busParticipantListKey).Byte(' ')
	writeBusToken(buf, path)
	buf.Str(" {\n")
	bodyIndent := indent + "\t"

	if rib := part.GetContainer(busRIBContainerKey); rib != nil {
		serializeBusRIB(rib, buf, bodyIndent)
	}
	if recv := part.GetContainer(busReceiveContainerKey); recv != nil {
		serializeBusDirection(busReceiveContainerKey, busFromLeafKey, recv, buf, bodyIndent)
	}
	if send := part.GetContainer(busSendContainerKey); send != nil {
		serializeBusDirection(busSendContainerKey, busToLeafKey, send, buf, bodyIndent)
	}

	buf.Str(indent).Str("}\n")
}

func serializeBusRIB(rib *config.Tree, buf *textbuf.Buffer, indent string) {
	buf.Str(indent).Str(busRIBContainerKey).Str(" {\n")
	leafIndent := indent + "\t"
	if toVal, ok := rib.Get(busToLeafKey); ok && toVal != "" {
		writeBusLeaf(buf, leafIndent, busToLeafKey, toVal)
	}
	if fromVal, ok := rib.Get(busFromLeafKey); ok && fromVal != "" {
		writeBusLeaf(buf, leafIndent, busFromLeafKey, fromVal)
	}
	buf.Str(indent).Str("}\n")
}

func serializeBusExternal(ext *config.Tree, buf *textbuf.Buffer, indent string) {
	buf.Str(indent).Str(busExternalContainerKey).Str(" {\n")
	leafIndent := indent + "\t"

	// Emit leaves in canonical operator order: run, respawn, on-exit, timeout,
	// then any remaining leaves sorted alphabetically.
	preferred := []string{busRunLeafKey, busRespawnLeafKey, busOnExitLeafKey, "timeout"}
	emitted := make(map[string]bool, len(preferred))
	for _, key := range preferred {
		v, ok := ext.Get(key)
		if !ok {
			continue
		}
		emitted[key] = true
		writeBusLeaf(buf, leafIndent, key, v)
	}
	keys := ext.Values()
	slices.Sort(keys)
	for _, key := range keys {
		if emitted[key] {
			continue
		}
		v, ok := ext.Get(key)
		if !ok {
			continue
		}
		writeBusLeaf(buf, leafIndent, key, v)
	}

	buf.Str(indent).Str("}\n")
}

func serializeBusDirection(dirName, targetKey string, dir *config.Tree, buf *textbuf.Buffer, indent string) {
	buf.Str(indent).Str(dirName).Str(" {\n")
	bodyIndent := indent + "\t"

	if targets := dir.GetSlice(targetKey); len(targets) > 0 {
		serializeBusLeafList(buf, bodyIndent, targetKey, targets)
	}
	if allow := dir.GetSlice(busAllowLeafKey); len(allow) > 0 {
		serializeBusLeafList(buf, bodyIndent, busAllowLeafKey, allow)
	}
	for _, msg := range dir.GetListOrdered(busMessageListKey) {
		buf.Str(bodyIndent).Str(busMessageListKey).Byte(' ')
		writeBusToken(buf, msg.Key)
		buf.Str(" {\n")
		msgIndent := bodyIndent + "\t"
		if targets := msg.Value.GetSlice(targetKey); len(targets) > 0 {
			serializeBusLeafList(buf, msgIndent, targetKey, targets)
		}
		for _, tag := range msg.Value.GetListOrdered(busTagListKey) {
			buf.Str(msgIndent).Str(busTagListKey).Byte(' ')
			writeBusToken(buf, tag.Key)
			buf.Str(" {\n")
			if vals := tag.Value.GetSlice(busValueLeafKey); len(vals) > 0 {
				serializeBusLeafList(buf, msgIndent+"\t", busValueLeafKey, vals)
			}
			buf.Str(msgIndent).Str("}\n")
		}
		buf.Str(bodyIndent).Str("}\n")
	}

	buf.Str(indent).Str("}\n")
}

func serializeBusLeafList(buf *textbuf.Buffer, indent, key string, items []string) {
	if len(items) == 1 && items[0] == busKeywordNone {
		buf.Str(indent).Str(key).Byte(' ').Str(busKeywordNone).Byte('\n')
		return
	}
	buf.Str(indent).Str(key).Str(" [ ")
	for _, item := range items {
		writeBusToken(buf, item)
		buf.Byte(' ')
	}
	buf.Str("]\n")
}

func writeBusLeaf(buf *textbuf.Buffer, indent, key, v string) {
	buf.Str(indent).Str(key)
	if v != "" {
		buf.Byte(' ')
		writeBusToken(buf, v)
	}
	buf.Byte('\n')
}

func writeBusToken(buf *textbuf.Buffer, v string) {
	if needsQuotedValue(v) {
		writeQuotedValue(buf, v)
		return
	}
	buf.Str(v)
}
