package main

import (
	"errors"

	"golang.org/x/sys/unix"
)

// renameExclusive renames src to dst and fails if dst exists.
func renameExclusive(src, dst string) error {
	err := unix.Renameat2(unix.AT_FDCWD, src, unix.AT_FDCWD, dst, unix.RENAME_NOREPLACE)
	if errors.Is(err, unix.ENOSYS) || errors.Is(err, unix.EINVAL) {
		return reservedRename(src, dst)
	}
	return err
}
