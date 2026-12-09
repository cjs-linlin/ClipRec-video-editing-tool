//go:build windows

package main

import "syscall"

func publishOriginalExport(stage, output string) error {
	from, err := syscall.UTF16PtrFromString(stage)
	if err != nil {
		return err
	}
	to, err := syscall.UTF16PtrFromString(output)
	if err != nil {
		return err
	}
	return syscall.MoveFile(from, to) // Same directory; never replaces a collision.
}
