//go:build windows

package main

import (
	"crypto/sha256"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestOriginalExportKeepsSourceBytes(t *testing.T) {
	dir := audioGainTestDirectory(t)
	source := audioGainTestMedia(t, dir, "source", "aevalsrc=0.01*sin(2*PI*1000*t):s=48000:d=1.4")
	original, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(dir, "output.mp4")
	job := ExportJob{Source: source, Output: output, Segments: []Segment{{0, 1.4}}, Speed: 1}
	data, _ := json.Marshal(job)
	jobPath := filepath.Join(dir, "job.json")
	if err := os.WriteFile(jobPath, data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := renderJob(jobPath); err != nil {
		t.Fatal(err)
	}
	actual, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	if sha256.Sum256(original) != sha256.Sum256(actual) {
		t.Fatal("unchanged full video was unnecessarily re-encoded")
	}
	if err := renderJob(jobPath); err == nil {
		t.Fatal("existing export was overwritten")
	}
	actual, _ = os.ReadFile(source)
	if sha256.Sum256(original) != sha256.Sum256(actual) {
		t.Fatal("source changed")
	}
}
