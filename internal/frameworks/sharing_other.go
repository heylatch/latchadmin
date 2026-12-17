//go:build !windows

package frameworks

func isSharingViolation(error) bool { return false }
