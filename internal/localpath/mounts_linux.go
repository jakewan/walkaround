package localpath

import (
	"bytes"
	"slices"
	"strconv"
	"strings"
)

// localTypes are the filesystems whose contents are on this machine, as far as
// the system can tell. Any type not listed stops a walk. overlay is left out
// because its layers can be on any other filesystem.
var localTypes = map[string]bool{
	"btrfs": true,
	"exfat": true,
	"ext2":  true,
	"ext3":  true,
	"ext4":  true,
	"f2fs":  true,
	"ntfs3": true,
	"tmpfs": true,
	"vfat":  true,
	"xfs":   true,
	"zfs":   true,
}

type mount struct {
	id     uint64
	place  string
	fstype string
}

// mountsAt returns the mounts listed at place. Case is ignored, because a
// filesystem can treat two spellings as one name.
func mountsAt(mounts []mount, place string) []mount {
	var found []mount
	for _, m := range mounts {
		if strings.EqualFold(m.place, place) {
			found = append(found, m)
		}
	}
	return found
}

// isLocalMount reports whether the mount numbered id is listed at place, with
// nothing there that isn't local.
func isLocalMount(mounts []mount, place string, id uint64) bool {
	listed := mountsAt(mounts, place)
	return allLocal(listed) && slices.ContainsFunc(listed, func(m mount) bool { return m.id == id })
}

// allLocal is also true of no mounts, which is what most places have.
func allLocal(mounts []mount) bool {
	for _, m := range mounts {
		if !localTypes[m.fstype] {
			return false
		}
	}
	return true
}

// parseMounts reads the format proc_pid_mountinfo(5) describes. One line it
// cannot read makes the whole list useless, since that line could be the mount
// that matters.
func parseMounts(list []byte) ([]mount, error) {
	var mounts []mount
	for line := range bytes.Lines(list) {
		before, after, found := strings.Cut(string(line), " - ")
		// Only a plain space separates fields. The kernel leaves any other kind
		// in a name as it is.
		fields, source := strings.Split(before, " "), strings.Split(after, " ")
		if !found || len(fields) < 6 || source[0] == "" {
			return nil, ErrUnexpected
		}
		id, err := strconv.ParseUint(fields[0], 10, 64)
		if err != nil {
			return nil, ErrUnexpected
		}
		mounts = append(mounts, mount{id: id, place: unescape(fields[4]), fstype: source[0]})
	}
	if len(mounts) == 0 {
		return nil, ErrUnexpected
	}
	return mounts, nil
}

// unescape undoes the octal the kernel writes for a space, tab, newline or
// backslash in a name.
func unescape(name string) string {
	var out strings.Builder
	for i := 0; i < len(name); i++ {
		if name[i] == '\\' && i+3 < len(name) {
			if n, err := strconv.ParseUint(name[i+1:i+4], 8, 8); err == nil {
				out.WriteByte(byte(n))
				i += 3
				continue
			}
		}
		out.WriteByte(name[i])
	}
	return out.String()
}
