//go:build windows

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func init() {
	if os.Getenv("CLIPREC_CAPTURE_EXPORT_ARGUMENTS") != "1" {
		return
	}
	data, _ := json.Marshal(os.Args[1:])
	if err := os.WriteFile(os.Getenv("CLIPREC_CAPTURE_EXPORT_FILE"), data, 0600); err != nil {
		os.Exit(9)
	}
	os.Exit(0)
}

// Capture the arguments of the real runExportWithZoom invocation, rather
// than checking a second implementation of its decision logic.
func TestExportLimitsOnlyActualDynamicZoomFilter(t *testing.T) {
	dir := t.TempDir()
	capture := filepath.Join(dir, "args.json")
	t.Setenv("CLIPREC_CAPTURE_EXPORT_ARGUMENTS", "1")
	t.Setenv("CLIPREC_CAPTURE_EXPORT_FILE", capture)
	for _, name := range []string{"nil", "empty", "current", "legacy"} {
		t.Run(name, func(t *testing.T) {
			var zoom *ZoomProgram
			if name != "nil" {
				zoom = &ZoomProgram{}
			}
			if name == "current" || name == "legacy" {
				spec := DefaultZoomSpec()
				if name == "legacy" {
					spec.Scale = 1.5
				}
				zoom = &ZoomProgram{Version: ZoomSidecarVersion, Spec: spec, Width: 160, Height: 90, Duration: 2, Phases: []ZoomPhase{{Start: 0, End: 2, S: [4]float64{spec.Scale, 0, 0, 0}}}}
			}
			if err := runExportWithZoom(os.Args[0], "source.mp4", filepath.Join(dir, name+".mp4"), []Segment{{0, 2}}, 1, 0, 0, false, nil, zoom); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(capture)
			if err != nil {
				t.Fatal(err)
			}
			var args []string
			if err := json.Unmarshal(data, &args); err != nil {
				t.Fatal(err)
			}
			thread, input := -1, -1
			count := 0
			for i, arg := range args {
				if arg == "-filter_complex_threads" {
					thread = i
					count++
				}
				if arg == "-i" {
					input = i
				}
			}
			want := name == "current" || name == "legacy"
			if want && (count != 1 || thread >= input || thread+1 >= len(args) || args[thread+1] != "1") {
				t.Fatalf("dynamic zoom missing input-before filter cap: %v", args)
			}
			if !want && count != 0 {
				t.Fatalf("ordinary edit threading changed: %v", args)
			}
			if leftovers, _ := filepath.Glob(filepath.Join(dir, ".cliprec-filter-*")); len(leftovers) != 0 {
				t.Fatal("filter file leaked")
			}
		})
	}
}
