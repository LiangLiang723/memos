//go:build linux || darwin || freebsd

package v1

import "golang.org/x/sys/unix"

func dataVolumeSpace(path string) (uint64, uint64, bool) {
	var st unix.Statfs_t
	if unix.Statfs(path, &st) != nil || st.Bsize <= 0 {
		return 0, 0, false
	}
	return uint64(st.Bavail) * uint64(st.Bsize), uint64(st.Blocks) * uint64(st.Bsize), true
}
