// Design: docs/architecture/container/runtime.md -- root-scoped image user and group resolution
// Related: describe_linux.go -- calls resolveProcessUser when building the container process

package container

import (
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/opererr"
)

// accountFileBytesMax bounds reads of etc/passwd and etc/group inside an
// image's root filesystem so a hostile image cannot exhaust daemon memory.
const accountFileBytesMax = 4 << 20

// resolveProcessUser determines the numeric UID and GID for a container's
// entrypoint. Configured user and group override the image's user field; when
// both are configured, no image account file is opened. Any user or group name
// from the image is resolved inside rootfs through os.OpenRoot, refusing
// symlinks that escape the root.
func resolveProcessUser(name, rootfs, imageUser string, cfgUser, cfgGroup *uint32) (int, int, error) {
	if cfgUser != nil && cfgGroup != nil {
		return int(*cfgUser), int(*cfgGroup), nil
	}

	userPart, groupPart, hasGroup := strings.Cut(strings.TrimSpace(imageUser), ":")
	uid := 0
	gid := 0
	uidFromPasswd := false
	passwdPrimaryGID := 0

	if cfgUser != nil {
		uid = int(*cfgUser)
		gid = uid
	} else if userPart != "" {
		parsed, err := strconv.ParseUint(userPart, 10, 31)
		if err == nil {
			uid = int(parsed)
			gid = uid
		} else {
			foundUID, foundGID, lookupErr := lookupPasswdInRoot(name, rootfs, userPart)
			if lookupErr != nil {
				return 0, 0, lookupErr
			}
			uid = foundUID
			passwdPrimaryGID = foundGID
			uidFromPasswd = true
		}
	}

	if cfgGroup != nil {
		gid = int(*cfgGroup)
		return uid, gid, nil
	}
	if hasGroup && groupPart != "" {
		parsed, err := strconv.ParseUint(groupPart, 10, 31)
		if err == nil {
			gid = int(parsed)
			return uid, gid, nil
		}
		foundGID, lookupErr := lookupGroupInRoot(name, rootfs, groupPart)
		if lookupErr != nil {
			return 0, 0, lookupErr
		}
		return uid, foundGID, nil
	}
	if uidFromPasswd {
		return uid, passwdPrimaryGID, nil
	}
	return uid, gid, nil
}

func readAccountFileInRoot(instance, rootfs, relPath, accountKind, entry string) (string, error) {
	if rootfs == "" {
		return "", opererr.New(
			"container "+instance+": cannot resolve image "+accountKind+" "+strconv.Quote(entry)+" with no mounted root",
			"a name declared by the image is looked up inside the container's own account files",
			setInstanceStatement(instance, leafUser, "0"),
		)
	}
	root, err := os.OpenRoot(rootfs)
	if err != nil {
		return "", opererr.Wrap(err,
			"container "+instance+": cannot open root filesystem to resolve "+accountKind+" "+strconv.Quote(entry),
			"account files must be read inside the container root without escaping it",
			setInstanceStatement(instance, leafUser, "0"),
		)
	}
	defer root.Close() //nolint:errcheck // read-only root handle
	file, err := root.Open(relPath)
	if err != nil {
		return "", opererr.Wrap(err,
			"container "+instance+": cannot open /"+relPath+" inside the image to resolve "+accountKind+" "+strconv.Quote(entry),
			"the image account file is missing or escapes the container root",
			setInstanceStatement(instance, leafUser, "0"),
		)
	}
	defer file.Close() //nolint:errcheck // read-only file handle
	data, err := io.ReadAll(io.LimitReader(file, accountFileBytesMax+1))
	if err != nil {
		return "", opererr.Wrap(err,
			"container "+instance+": cannot read /"+relPath+" inside the image",
			"the account file could not be read to resolve "+accountKind+" "+strconv.Quote(entry),
			setInstanceStatement(instance, leafUser, "0"),
		)
	}
	if len(data) > accountFileBytesMax {
		return "", opererr.New(
			"container "+instance+": /"+relPath+" inside the image exceeds 4 MiB",
			"ze bounds account file reads before looking up "+accountKind+" "+strconv.Quote(entry),
			setInstanceStatement(instance, leafUser, "0"),
		)
	}
	return string(data), nil
}

func lookupPasswdInRoot(instance, rootfs, username string) (int, int, error) {
	content, err := readAccountFileInRoot(instance, rootfs, "etc/passwd", "user", username)
	if err != nil {
		return 0, 0, err
	}
	for line := range strings.SplitSeq(content, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Split(line, ":")
		if len(fields) < 4 {
			continue
		}
		if fields[0] != username {
			continue
		}
		uid, err := strconv.ParseUint(fields[2], 10, 31)
		if err != nil {
			return 0, 0, opererr.New(
				"container "+instance+": image user "+strconv.Quote(username)+" has an invalid numeric uid in /etc/passwd",
				"ze refuses to fall back to root when the account entry cannot be parsed",
				setInstanceStatement(instance, leafUser, "0"),
			)
		}
		gid, err := strconv.ParseUint(fields[3], 10, 31)
		if err != nil {
			return 0, 0, opererr.New(
				"container "+instance+": image user "+strconv.Quote(username)+" has an invalid numeric gid in /etc/passwd",
				"ze refuses to fall back to root when the account entry cannot be parsed",
				setInstanceStatement(instance, leafUser, "0"),
			)
		}
		return int(uid), int(gid), nil
	}
	return 0, 0, opererr.New(
		"container "+instance+": image user "+strconv.Quote(username)+" was not found in /etc/passwd",
		"the image names a user its own account files do not hold",
		setInstanceStatement(instance, leafUser, "0"),
	)
}

func lookupGroupInRoot(instance, rootfs, groupname string) (int, error) {
	content, err := readAccountFileInRoot(instance, rootfs, "etc/group", "group", groupname)
	if err != nil {
		return 0, err
	}
	for line := range strings.SplitSeq(content, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Split(line, ":")
		if len(fields) < 3 {
			continue
		}
		if fields[0] != groupname {
			continue
		}
		gid, err := strconv.ParseUint(fields[2], 10, 31)
		if err != nil {
			return 0, opererr.New(
				"container "+instance+": image group "+strconv.Quote(groupname)+" has an invalid numeric gid in /etc/group",
				"ze refuses to fall back to root when the group entry cannot be parsed",
				setInstanceStatement(instance, leafGroup, "0"),
			)
		}
		return int(gid), nil
	}
	return 0, opererr.New(
		"container "+instance+": image group "+strconv.Quote(groupname)+" was not found in /etc/group",
		"the image names a group its own account files do not hold",
		setInstanceStatement(instance, leafGroup, "0"),
	)
}
