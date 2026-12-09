package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func identityExportFixture(t *testing.T) (ExportJob, exportMedia, ZoomProgram) {
	t.Helper()
	job := ExportJob{Source: "source.mp4", Segments: []Segment{{0, 1.4}}, Speed: 1}
	var media exportMedia
	err := json.Unmarshal([]byte(`{"streams":[{"codec_type":"video","codec_name":"h264","pix_fmt":"yuv420p","width":160,"height":90,"start_time":"0.000000","duration":"1.400000","time_base":"1/15360","sample_aspect_ratio":"1:1"},{"codec_type":"audio","codec_name":"aac","start_time":"0.000000","duration":"1.400000","sample_rate":"48000","channels":2}],"format":{"format_name":"mov,mp4,m4a,3gp,3g2,mj2","start_time":"0.000000","duration":"1.400000"}}`), &media)
	if err != nil {
		t.Fatal(err)
	}
	zoom := ZoomProgram{Version: ZoomSidecarVersion, Spec: DefaultZoomSpec(), Width: 160, Height: 90, Duration: 1.4, Phases: []ZoomPhase{{Start: 0, End: 1.4, S: [4]float64{1, 0, 0, 0}}}}
	return job, media, zoom
}

func TestOriginalExportPolicyRejectsEveryMediaChange(t *testing.T) {
	for _, name := range []string{"cut-start", "cut-end", "multi", "speed", "height", "fps", "crop", "mute", "gain", "zoom", "nonzero-start", "long-audio-tail", "long-container-tail", "unknown-codec", "rotation", "extra-track", "coarse-clock", "unknown-clock"} {
		t.Run(name, func(t *testing.T) {
			job, media, zoom := identityExportFixture(t)
			gain := 1.0
			switch name {
			case "cut-start":
				job.Segments[0].Start = .1
			case "cut-end":
				job.Segments[0].End = 1.39
			case "multi":
				job.Segments = []Segment{{0, .7}, {.7, 1.4}}
			case "speed":
				job.Speed = 2
			case "height":
				job.Height = 720
			case "fps":
				job.FPS = 30
			case "crop":
				job.Crop = &CropRect{W: 1, H: 1}
			case "mute":
				job.Mute = true
			case "gain":
				gain = 8
			case "zoom":
				zoom.Phases[0].S[0] = 2
			case "nonzero-start":
				media.Streams[0].Start = "0.033333"
			case "long-audio-tail":
				media.Streams[1].Duration = "1.401"
			case "long-container-tail":
				media.Format.Duration = "1.41"
			case "unknown-codec":
				media.Streams[0].Codec = "hevc"
			case "rotation":
				media.Streams[0].SideData = []json.RawMessage{json.RawMessage(`{"rotation":90}`)}
			case "extra-track":
				media.Streams = append(media.Streams, media.Streams[0])
			case "coarse-clock":
				media.Streams[0].TimeBase = "1/30"
			case "unknown-clock":
				media.Streams[0].TimeBase = "0/0"
			}
			if exportIdentitySettings(job, gain, &zoom) && media.originalCompatible(job) {
				t.Fatal("modified/unknown media accepted as original file")
			}
		})
	}
	job, media, zoom := identityExportFixture(t)
	if !exportIdentitySettings(job, 1, &zoom) || !media.originalCompatible(job) {
		t.Fatal("identity F2 sidecar must preserve original-file eligibility")
	}
	media.Streams[1].Duration = "1.400007"
	media.Format.Duration = "1.400007"
	job.Segments[0].End = 1.400007
	if !media.originalCompatible(job) {
		t.Fatal("normal AAC/container decimal rounding was rejected")
	}
	media.Streams = media.Streams[:1]
	media.Format.Duration = "1.400000"
	job.Segments[0].End = 1.4
	if !media.originalCompatible(job) {
		t.Fatal("silent original file rejected")
	}
}

func TestOriginalExportProtectsSourceAndCollision(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "source.mp4")
	output := filepath.Join(dir, "output.mp4")
	if err := os.WriteFile(source, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	expected, _ := os.Stat(source)
	if err := copyOriginalExport(source, source, expected); err == nil {
		t.Fatal("source overwrite accepted")
	}
	if err := os.WriteFile(output, []byte("existing"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := copyOriginalExport(source, output, expected); err == nil {
		t.Fatal("collision accepted")
	}
	actual, _ := os.ReadFile(output)
	if string(actual) != "existing" {
		t.Fatal("collision target changed")
	}
	actual, _ = os.ReadFile(source)
	if string(actual) != "original" {
		t.Fatal("source changed")
	}
	if err := os.WriteFile(source, []byte("changed-size"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := copyOriginalExport(source, filepath.Join(dir, "new.mp4"), expected); err == nil {
		t.Fatal("stale source identity accepted")
	}
	stages, _ := filepath.Glob(filepath.Join(dir, ".cliprec-original-*"))
	if len(stages) != 0 {
		t.Fatalf("owned stage leaked: %v", stages)
	}
}

func TestExportTimingCannotOverwriteProtectedFiles(t *testing.T) {
	dir := t.TempDir()
	job := filepath.Join(dir, "job.json")
	target := job + ".timing.json"
	if err := os.WriteFile(target, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	writeExportTiming(job, target, "", []byte("diagnostic"))
	actual, _ := os.ReadFile(target)
	if string(actual) != "original" {
		t.Fatal("timing replaced source")
	}
	source := filepath.Join(dir, "source.mp4")
	if err := os.Rename(target, source); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(source, target); err != nil {
		t.Fatal(err)
	}
	writeExportTiming(job, source, "", []byte("diagnostic"))
	actual, _ = os.ReadFile(source)
	if string(actual) != "original" {
		t.Fatal("timing replaced hard-link source")
	}
	if err := os.Remove(target); err != nil {
		t.Fatal(err)
	}
	writeExportTiming(job, source, target, []byte("diagnostic"))
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatal("timing published JSON as output")
	}
}
