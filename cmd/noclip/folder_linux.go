package main

import (
	"context"

	"golang.org/x/sys/unix"
)

// Zenity on Linux runs as a child process bound to the dialog context.
func guardFolderDialog(context.Context, string) func() { return func() {} }

func renameFolder(from, to string) error {
	return unix.Renameat2(unix.AT_FDCWD, from, unix.AT_FDCWD, to, unix.RENAME_NOREPLACE)
}
