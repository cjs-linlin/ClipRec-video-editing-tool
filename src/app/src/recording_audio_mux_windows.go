//go:build windows

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"
)

func recordingAudioMuxArgs(video, raw, stage string, f recordingAudioFormat, offsetSeconds, duration, firstPTS float64, mic bool) ([]string, error) {
	return recordingAudioSourcesMuxArgs(video, stage, []recordingAudioMuxInput{{path: raw, format: f, offsetSeconds: offsetSeconds}}, duration, firstPTS, mic)
}

type recordingAudioMuxInput struct {
	path          string
	format        recordingAudioFormat
	offsetSeconds float64
}

func recordingAudioSourcesMuxArgs(video, stage string, inputs []recordingAudioMuxInput, duration, firstPTS float64, embedded bool) ([]string, error) {
	if !finiteZoom(duration) || duration <= 0 || duration > float64(math.MaxInt64)/48000 || len(inputs) == 0 || len(inputs) > 2 {
		return nil, errors.New("音频对齐参数无效")
	}
	samples := int64(math.Round(duration * 48000))
	args := []string{"-hide_banner", "-loglevel", "error", "-nostdin", "-y", "-copyts", "-i", video}
	chain, labels := "", ""
	count := 0
	for i, input := range inputs {
		f := input.format
		if !finiteZoom(input.offsetSeconds) || math.Abs(input.offsetSeconds) > 60 {
			return nil, errors.New("声音首帧偏移无效")
		}
		offset := int64(math.Round(input.offsetSeconds * float64(f.Rate)))
		args = append(args, "-f", f.rawName(), "-ar", strconv.Itoa(f.Rate), "-ac", strconv.Itoa(f.Channels))
		if f.ChannelMask != 0 {
			args = append(args, "-channel_layout", fmt.Sprintf("0x%x", f.ChannelMask))
		}
		args = append(args, "-i", input.path)
		if chain != "" {
			chain += ";"
		}
		chain += fmt.Sprintf("[%d:a:0]atrim=start_sample=%d,asetpts=PTS-STARTPTS", i+1, max(int64(0), offset))
		if offset < 0 {
			chain += fmt.Sprintf(",adelay=%dS:all=1", -offset)
		}
		chain += fmt.Sprintf(",aresample=48000,aformat=sample_fmts=fltp:channel_layouts=stereo,apad,atrim=end_sample=%d,asetpts=N/SR/TB[src%d]", samples, i)
		labels += fmt.Sprintf("[src%d]", i)
		count++
	}
	if embedded {
		// Existing dshow timestamps retain their offset from video, including
		// leading silence. STARTPTS would incorrectly pull a late mic forward.
		chain += fmt.Sprintf(";[0:a:0]asetpts=PTS-%.12f/TB,aresample=48000:first_pts=0,aformat=sample_fmts=fltp:channel_layouts=stereo,apad,atrim=end_sample=%d[embedded]", firstPTS, samples)
		labels += "[embedded]"
		count++
	}
	chain += ";" + labels
	if count > 1 {
		chain += fmt.Sprintf("amix=inputs=%d:duration=longest:normalize=0:dropout_transition=0,alimiter=limit=0.95:level=0:latency=1,", count)
	}
	chain += fmt.Sprintf("apad,atrim=end_sample=%d,asetpts=N/SR/TB[a]", samples)
	args = append(args, "-filter_complex", chain, "-map", "0:v:0", "-map", "[a]", "-c:v", "copy", "-c:a", "aac", "-b:a", "192k", "-ar", "48000", "-ac", "2", "-avoid_negative_ts", "disabled", "-movflags", "+faststart", stage)
	return args, nil
}

func (a *recordingAudioCapture) saveRecovery(ctx context.Context, source recordingJoinPart, firstUTC time.Time, cause error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	file, err := os.OpenFile(a.path+".json", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	a.recoveryOwned = true
	doc := struct {
		Version                                 int
		Format                                  recordingAudioFormat
		AudioAnchorUTCNano, AudioAnchorQPC100ns int64
		VideoFirstUTCNano                       int64
		VideoDuration, VideoFirstPTS            float64
		Reason                                  string
		Source, SourceKind, EndpointID          string
		Statistics                              recordingAudioStats
	}{Version: 2, Format: a.format, AudioAnchorUTCNano: a.anchor.at.UnixNano(), AudioAnchorQPC100ns: a.anchor.qpc100ns, VideoDuration: source.duration, VideoFirstPTS: source.source.FirstPTS, Source: a.source.label(), SourceKind: a.source.kind(), EndpointID: a.endpointID, Statistics: a.stats}
	if !firstUTC.IsZero() {
		doc.VideoFirstUTCNano = firstUTC.UnixNano()
	}
	if cause != nil {
		doc.Reason = cause.Error()
	}
	err = json.NewEncoder(file).Encode(doc)
	return errors.Join(err, file.Close())
}

// Reuse the already context-probed final identity after the mux replacement;
// no uncancellable second ffprobe and no stale pre-mux Bytes/mtime sidecar.
func finalizeRecordingAudioZoom(ctx context.Context, z *recordingZoomCapture, source ZoomSource, at time.Time, interrupted, valid bool) error {
	z.finalOnce.Do(func() {
		defer close(z.done)
		z.finishInput(at)
		var err error
		if !valid {
			err = errors.New("录制未生成有效视频")
		}
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		doc := z.finalizedDocument(source, err, interrupted)
		if e := os.WriteFile(filepath.Join(filepath.Dir(z.video), "last-recording.log"), z.stderr.bytes(), 0600); e != nil {
			log.Printf("recording zoom diagnostic log: %v", e)
		}
		z.finalErr = errors.Join(err, z.writer.finish(doc))
		if !doc.ClockTrusted {
			z.finalErr = errors.Join(z.finalErr, errors.New(doc.Warning))
		}
	})
	return z.finalErr
}

// CommandContext.Run performs both termination and Wait on cancellation. The
// part's cancellation barrier stays live across probing and this second child.
func muxRecordingAudio(ctx context.Context, ff, probe, video string, a *recordingAudioCapture, info recordingJoinPart, firstUTC, ended time.Time) error {
	return muxRecordingAudioSources(ctx, ff, probe, video, []*recordingAudioCapture{a}, info, firstUTC, ended)
}

func muxRecordingAudioSources(ctx context.Context, ff, probe, video string, sources []*recordingAudioCapture, info recordingJoinPart, firstUTC, ended time.Time) error {
	_, err := muxRecordingAudioSourcesInfo(ctx, ff, probe, video, sources, info, firstUTC, ended)
	return err
}

// Return the identity just validated by the mux. The caller must not probe the
// same unchanged file again solely to recover its post-mux bytes and mtime.
func muxRecordingAudioSourcesInfo(ctx context.Context, ff, probe, video string, sources []*recordingAudioCapture, info recordingJoinPart, firstUTC, ended time.Time) (recordingJoinPart, error) {
	fail := recordingJoinPart{}
	inputs := make([]recordingAudioMuxInput, 0, len(sources))
	for _, a := range sources {
		offset, err := a.anchor.videoOffset(firstUTC, ended)
		if err != nil {
			return fail, fmt.Errorf("%s：%w", a.source.label(), err)
		}
		inputs = append(inputs, recordingAudioMuxInput{path: a.path, format: a.format, offsetSeconds: offset.Seconds()})
	}
	file, err := os.CreateTemp(filepath.Dir(video), ".cliprec-audio-*.mp4")
	if err != nil {
		return fail, err
	}
	stage := file.Name()
	if err = file.Close(); err != nil {
		_ = os.Remove(stage)
		return fail, err
	}
	defer os.Remove(stage)
	args, err := recordingAudioSourcesMuxArgs(video, stage, inputs, info.duration, info.source.FirstPTS, info.audio)
	if err != nil {
		return fail, err
	}
	if err = runRecordingAudioCommand(ctx, ff, args...); err != nil {
		return fail, err
	}
	validated, err := probeRecordingJoinPart(ctx, probe, stage)
	if err != nil {
		return fail, err
	}
	if !validated.audio || math.Abs(validated.duration-info.duration) > 1e-7 || math.Abs(validated.source.FirstPTS-info.source.FirstPTS) > 1e-7 || validated.source.Width != info.source.Width || validated.source.Height != info.source.Height {
		return fail, errors.New("声音合入后视频时间或画面参数不一致，已保留原片")
	}
	if err = ctx.Err(); err != nil {
		return fail, err
	}
	// File.Stat captures the Windows file ID now. os.Stat defers looking up
	// that ID until SameFile, when the old stage path no longer exists.
	identityFile, err := os.Open(stage)
	if err != nil {
		return fail, err
	}
	identity, statErr := identityFile.Stat()
	err = errors.Join(statErr, identityFile.Close())
	if err != nil || identity.Size() != validated.source.Bytes || identity.ModTime().UnixNano() != validated.source.ModTimeNanos {
		return fail, errors.New("声音合入校验后文件已变化，已保留原片")
	}
	// On Windows os.Rename replaces an existing ordinary file on the same
	// volume. The raw remains available until this replacement has succeeded.
	if err = os.Rename(stage, video); err != nil {
		return fail, fmt.Errorf("替换含声音片段失败：%w", err)
	}
	return rebindRecordingAudioMetadata(ctx, validated, identity, video)
}

func rebindRecordingAudioMetadata(ctx context.Context, validated recordingJoinPart, identity os.FileInfo, video string) (recordingJoinPart, error) {
	fail := recordingJoinPart{}
	current, err := os.Stat(video)
	if err != nil || !os.SameFile(identity, current) || current.Size() != validated.source.Bytes || current.ModTime().UnixNano() != validated.source.ModTimeNanos {
		return fail, errors.New("声音合入替换后文件身份不一致，已保留声音恢复文件")
	}
	if err = ctx.Err(); err != nil {
		return fail, err
	}
	validated.video, validated.source.Name = video, filepath.Base(video)
	return validated, nil
}

func runRecordingAudioCommand(ctx context.Context, executable string, args ...string) error {
	cmd := exec.CommandContext(ctx, executable, args...)
	hideCommandWindow(cmd)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("合入声音失败：%w；%s", err, stderr.String())
	}
	return nil
}
