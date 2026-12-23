package agent

import "syscall"

// RootDisk measures the root file system the way df does: space reserved for
// root counts as neither used nor available.
func RootDisk() (total, used int64, err error) {
	var s syscall.Statfs_t
	if err := syscall.Statfs("/", &s); err != nil {
		return 0, 0, err
	}
	used = int64(s.Blocks-s.Bfree) * int64(s.Bsize)
	return used + int64(s.Bavail)*int64(s.Bsize), used, nil
}
