//go:build windows

package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// ffprobe-only private test child, selected before the testing flag parser.
// It never enters the ClipRec host or initializes capture endpoints.
func init() {
	realProbe := os.Getenv("CLIPREC_METADATA_PROBE")
	if realProbe == "" || len(os.Args) < 2 || os.Args[1] != "-v" {
		return
	}
	f, err := os.OpenFile(os.Getenv("CLIPREC_METADATA_COUNT"), os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0600)
	if err != nil {
		os.Exit(3)
	}
	_, _ = f.WriteString("probe\n")
	_ = f.Close()
	cmd := exec.Command(realProbe, os.Args[1:]...)
	hideCommandWindow(cmd)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		os.Exit(2)
	}
	os.Exit(0)
}

func TestRecordingAudioMuxReturnsValidatedMetadataOnce(t *testing.T) {
	ff, probe := findProgram("ffmpeg"), findProgram("ffprobe")
	if ff == "" || probe == "" {
		t.Fatal("offline media tools required")
	}
	for _, count := range []int{1, 2} {
		t.Run(string(rune('0'+count))+"-sources", func(t *testing.T) {
			dir := t.TempDir()
			video := filepath.Join(dir, "中文 space video.mp4")
			info := audioMediaVideo(t, ff, probe, video, false)
			base := time.Now()
			sources := make([]*recordingAudioCapture, count)
			raws := make([][]byte, count)
			for i := range sources {
				path := filepath.Join(dir, string(rune('a'+i))+".raw")
				format := recordingAudioFormat{Rate: 48000, Channels: 2, ContainerBits: 32, ValidBits: 32, BlockAlign: 8, Float: true, ChannelMask: 3}
				audioMediaRaw(t, path, format, 2.1, false)
				sources[i] = &recordingAudioCapture{path: path, format: format, anchor: recordingAudioAnchor{at: base}}
				raws[i], _ = os.ReadFile(path)
			}
			counter := filepath.Join(dir, "count.txt")
			t.Setenv("CLIPREC_METADATA_PROBE", probe)
			t.Setenv("CLIPREC_METADATA_COUNT", counter)
			merged, err := muxRecordingAudioSourcesInfo(context.Background(), ff, os.Args[0], video, sources, info, base, base.Add(3*time.Second))
			if err != nil {
				t.Fatal(err)
			}
			data, _ := os.ReadFile(counter)
			if strings.Count(string(data), "probe\n") != 2 {
				t.Fatal("expected exactly one two-command validation probe", string(data))
			}
			actual, err := probeRecordingJoinPart(context.Background(), probe, video)
			if err != nil || !reflect.DeepEqual(actual, merged) || !merged.audio || merged.video != video || merged.source.Name != filepath.Base(video) {
				t.Fatalf("post-rename identity differs from independent probe: %#v %#v %v", merged, actual, err)
			}
			for i, source := range sources {
				after, err := os.ReadFile(source.path)
				if err != nil || !bytes.Equal(after, raws[i]) {
					t.Fatal("raw recovery input changed", err)
				}
			}
			t.Log("one validated metadata result replaces the former immediate extra two-command probe")
		})
	}
}

func TestRecordingAudioMetadataRenameCancellationAndIdentity(t *testing.T) {
	dir := t.TempDir()
	stage, video := filepath.Join(dir, "stage.mp4"), filepath.Join(dir, "final.mp4")
	if err := os.WriteFile(stage, []byte("private immutable fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	file, err := os.Open(stage)
	if err != nil {
		t.Fatal(err)
	}
	identity, err := file.Stat()
	_ = file.Close()
	if err != nil {
		t.Fatal(err)
	}
	validated := recordingJoinPart{video: stage, source: ZoomSource{Name: "stage.mp4", Bytes: identity.Size(), ModTimeNanos: identity.ModTime().UnixNano()}, duration: 2, audio: true}
	if err := os.Rename(stage, video); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := rebindRecordingAudioMetadata(ctx, validated, identity, video); !errors.Is(err, context.Canceled) {
		t.Fatal("cancellation after rename was lost", err)
	}
	if _, err := os.Stat(video); err != nil {
		t.Fatal("canceled rebind deleted preserved video", err)
	}
	other := filepath.Join(dir, "other.mp4")
	_ = os.WriteFile(other, []byte("private immutable fixture"), 0600)
	_ = os.Chtimes(other, identity.ModTime(), identity.ModTime())
	if _, err := rebindRecordingAudioMetadata(context.Background(), validated, identity, other); err == nil {
		t.Fatal("different same-size/mtime file identity accepted")
	}
	if err := os.WriteFile(video, []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := rebindRecordingAudioMetadata(context.Background(), validated, identity, video); err == nil {
		t.Fatal("changed final video accepted")
	}
}
