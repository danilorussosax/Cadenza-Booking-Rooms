//go:build !unix

package opsapi

// rootDisk non è disponibile fuori dai sistemi unix.
func rootDisk() *DiskStats { return nil }
