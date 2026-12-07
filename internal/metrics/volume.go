package metrics

// Drive is the disk a folder is on. Key tells drives apart on this machine; Label is what messages show ("C:",
// "/", "sdb1"): never the folder itself, so a path doesn't leave the machine in an alert.
type Drive struct {
	Key   string
	Label string // empty for a network share; each message says "a network drive" in its own language
	// Network is a network share (Windows \\host\share).
	Network bool
}

// DiskFree returns the free and total bytes of the drive a folder is on.
func DiskFree(dir string) (free, total uint64, ok bool) { return disk(dir) }
