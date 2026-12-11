//go:build unix

package opsapi

import "syscall"

// rootDisk è lo spazio del filesystem radice (fs.statfs('/') della 1.x).
func rootDisk() *DiskStats {
	var st syscall.Statfs_t
	if err := syscall.Statfs("/", &st); err != nil {
		return nil
	}
	bsize := uint64(st.Bsize)
	return &DiskStats{Total: uint64(st.Blocks) * bsize, Avail: uint64(st.Bavail) * bsize}
}
