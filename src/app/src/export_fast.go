package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// One metadata request serves validation, audio selection and the conservative
// original-file strategy. Unknown media always retains the existing renderer.
type exportMedia struct {
	Streams []struct {
		Kind          string `json:"codec_type"`
		Codec         string `json:"codec_name"`
		PixelFormat   string `json:"pix_fmt"`
		Width, Height int
		Start         string `json:"start_time"`
		Duration      string `json:"duration"`
		TimeBase      string `json:"time_base"`
		SampleRate    string `json:"sample_rate"`
		Channels      int
		Aspect        string            `json:"sample_aspect_ratio"`
		Tags          map[string]string `json:"tags"`
		SideData      []json.RawMessage `json:"side_data_list"`
	} `json:"streams"`
	Format struct {
		Name     string `json:"format_name"`
		Start    string `json:"start_time"`
		Duration string `json:"duration"`
	} `json:"format"`
}

func probeExportMedia(probe, source string) (exportMedia, error) {
	var media exportMedia
	if probe == "" {
		return media, errors.New("未找到 ffprobe，无法检查视频")
	}
	cmd := exec.Command(probe, "-v", "error", "-show_entries", "stream=codec_type,codec_name,pix_fmt,width,height,start_time,duration,time_base,sample_rate,channels,sample_aspect_ratio:stream_tags=rotate:stream_side_data=rotation,displaymatrix:format=format_name,start_time,duration", "-of", "json", source)
	hideCommandWindow(cmd)
	data, err := cmd.Output()
	if err != nil {
		return media, fmt.Errorf("无法检查视频：%w", err)
	}
	err = json.Unmarshal(data, &media)
	return media, err
}

func (m exportMedia) hasAudio() bool {
	for _, stream := range m.Streams {
		if stream.Kind == "audio" {
			return true
		}
	}
	return false
}

func exportIdentitySettings(job ExportJob, gain float64, zoom *ZoomProgram) bool {
	if len(job.Segments) != 1 || job.Segments[0].Start != 0 || job.Speed != 1 || job.Height != 0 || job.FPS != 0 || job.Crop != nil || job.Mute || gain != 1 {
		return false
	}
	if zoom != nil && len(zoom.Phases) > 0 {
		if validateZoomExportProgram(*zoom) != nil {
			return false
		}
		for _, phase := range zoom.Phases {
			if phase.S != [4]float64{1, 0, 0, 0} || phase.TX != [4]float64{} || phase.TY != [4]float64{} {
				return false
			}
		}
	}
	return true
}

func exportTimeUnit(base string) float64 {
	num, den, ok := strings.Cut(base, "/")
	a, e1 := strconv.ParseFloat(num, 64)
	b, e2 := strconv.ParseFloat(den, 64)
	if !ok || e1 != nil || e2 != nil || !finiteZoom(a) || !finiteZoom(b) || a <= 0 || b <= 0 {
		return 0
	}
	return a / b
}

func (m exportMedia) originalCompatible(job ExportJob) bool {
	if !strings.EqualFold(filepath.Ext(job.Source), ".mp4") || !strings.Contains(","+m.Format.Name+",", ",mp4,") || audioGainNumber(m.Format.Start) != 0 || len(m.Streams) < 1 || len(m.Streams) > 2 {
		return false
	}
	videoDuration, audioDuration, unit := 0.0, 0.0, 0.0
	videos, audios := 0, 0
	for _, stream := range m.Streams {
		if audioGainNumber(stream.Start) != 0 || len(stream.SideData) != 0 || (stream.Tags["rotate"] != "" && stream.Tags["rotate"] != "0") {
			return false
		}
		duration := audioGainNumber(stream.Duration)
		if !finiteZoom(duration) || duration <= 0 {
			return false
		}
		switch stream.Kind {
		case "video":
			videos++
			if stream.Codec != "h264" || stream.PixelFormat != "yuv420p" || stream.Width < 2 || stream.Height < 2 || stream.Width%2 != 0 || stream.Height%2 != 0 || (stream.Aspect != "1:1" && stream.Aspect != "") {
				return false
			}
			videoDuration = duration
			tick := exportTimeUnit(stream.TimeBase)
			if tick <= 0 || tick > .001 {
				return false
			}
			unit = math.Max(unit, tick)
		case "audio":
			audios++
			rate := audioGainNumber(stream.SampleRate)
			if stream.Codec != "aac" || !finiteZoom(rate) || rate < 8000 || rate > 192000 || stream.Channels < 1 || stream.Channels > 2 {
				return false
			}
			audioDuration = duration
			unit = math.Max(unit, 1/rate)
		default:
			return false
		}
	}
	// A video tick / audio sample allows container decimal rounding, never the
	// legacy +0.3s range tolerance. Coarse or unknown clocks are not eligible.
	if videos != 1 || audios > 1 || unit <= 0 || unit > .001 || math.Abs(job.Segments[0].End-videoDuration) > unit+1e-9 {
		return false
	}
	container := audioGainNumber(m.Format.Duration)
	if !finiteZoom(container) || math.Abs(container-videoDuration) > unit+1e-9 || (audios == 1 && math.Abs(audioDuration-videoDuration) > unit+1e-9) {
		return false
	}
	return true
}

func sameExportSource(a, b os.FileInfo) bool {
	return a != nil && b != nil && a.Mode().IsRegular() && b.Mode().IsRegular() && os.SameFile(a, b) && a.Size() == b.Size() && a.ModTime().Equal(b.ModTime())
}

// Diagnostics must never truncate any existing file, including a source,
// output, symlink or hard-link alias selected by a CLI caller.
func writeExportTiming(jobPath, source, output string, data []byte) {
	path, err := filepath.Abs(jobPath + ".timing.json")
	if err != nil {
		return
	}
	for _, protected := range []string{jobPath, source, output} {
		if protected == "" {
			continue
		}
		absolute, err := filepath.Abs(protected)
		if err == nil && strings.EqualFold(filepath.Clean(path), filepath.Clean(absolute)) {
			return
		}
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return
	}
	_, _ = file.Write(data)
	_ = file.Close()
}

// Publish only our fully-written independent file. The no-replace platform
// primitive protects an existing output, even if it appeared during copying.
func copyOriginalExport(source, output string, expected os.FileInfo) error {
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	before, err := in.Stat()
	if err != nil {
		return err
	}
	if !sameExportSource(expected, before) {
		return errors.New("原视频已变化，请重试")
	}
	stage, err := os.CreateTemp(filepath.Dir(output), ".cliprec-original-*.mp4")
	if err != nil {
		return err
	}
	stagePath := stage.Name()
	defer os.Remove(stagePath)
	n, copyErr := io.CopyBuffer(stage, in, make([]byte, 256*1024))
	if copyErr == nil && n != before.Size() {
		copyErr = errors.New("复制期间原视频大小发生变化")
	}
	if copyErr == nil {
		copyErr = stage.Sync()
	}
	copyErr = errors.Join(copyErr, stage.Close())
	if copyErr != nil {
		return copyErr
	}
	after, err := os.Stat(source)
	if err != nil {
		return err
	}
	if !sameExportSource(before, after) {
		return errors.New("复制期间原视频已变化，请重试")
	}
	return publishOriginalExport(stagePath, output)
}
