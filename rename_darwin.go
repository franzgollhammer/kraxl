package main

import (
	"errors"

	"golang.org/x/sys/unix"
)

// renameExclusive renames src to dst and fails if dst exists.
func renameExclusive(src, dst string) error {
	err := unix.RenamexNp(src, dst, unix.RENAME_EXCL)
	if errors.Is(err, unix.ENOTSUP) || errors.Is(err, unix.EINVAL) {
		return reservedRename(src, dst)
	}
	return err
}
