//go:build !windows

package main

import "os"

func publishOriginalExport(stage, output string) error { return os.Link(stage, output) }
