//go:build windows

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"
)

var captureSession *recordingSession // UI-owned; session state has its own lock.
var captureBoundPart *nativeRecordingPart

type nativeRecordingPart struct {
	mu                     sync.Mutex
	cmd                    *exec.Cmd
	stdin                  io.WriteCloser
	zoom                   *recordingZoomCapture
	probe, video           string
	started                bool
	stopWanted, killWanted bool
	stopOnce, killOnce     sync.Once
	waitErr                error // worker-owned, after wait returns.
	ctx                    context.Context
	cancelPart             context.CancelFunc
	ff                     string
	loopback               bool
	audio                  *recordingAudioCapture
	microphone             *recordingAudioCapture
	defaultMicrophone      bool
	finished               bool
	retainAudio            bool
	startAudio             func(context.Context, string) (*recordingAudioCapture, error)
	startMicrophone        func(context.Context, string) (*recordingAudioCapture, error)
}

// Claim exact paths before registering them for cleanup. Failed reservations
// leave pre-existing personal files untouched, including a colliding sidecar.
func reserveRecordingFiles(video string) error {
	videoFile, err := os.OpenFile(video, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	if err = videoFile.Close(); err != nil {
		_ = os.Remove(video)
		return err
	}
	events, err := os.OpenFile(ZoomSidecarPath(video), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		_ = os.Remove(video)
		return err
	}
	if err = events.Close(); err != nil {
		_ = os.Remove(video)
		_ = os.Remove(ZoomSidecarPath(video))
	}
	return err
}

func newNativeRecordingPart(ff, probe, video string, region PointRect, args []string, loopback ...bool) (recordingSessionPart, error) {
	if err := reserveRecordingFiles(video); err != nil {
		return nil, err
	}
	cmd := exec.Command(ff, append(append([]string(nil), args...), video)...)
	hideCommandWindow(cmd)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		_ = os.Remove(video)
		_ = os.Remove(ZoomSidecarPath(video))
		return nil, err
	}
	z := newRecordingZoomCapture(video, region, time.Now())
	cmd.Stderr = &z.stderr
	ctx, cancel := context.WithCancel(context.Background())
	return &nativeRecordingPart{cmd: cmd, stdin: stdin, zoom: z, probe: probe, video: video, ctx: ctx, cancelPart: cancel, ff: ff, loopback: len(loopback) > 0 && loopback[0], defaultMicrophone: len(loopback) > 1 && loopback[1], startAudio: startRecordingAudio, startMicrophone: func(ctx context.Context, path string) (*recordingAudioCapture, error) {
		return startRecordingAudioSource(ctx, path, recordingAudioMicrophone)
	}}, nil
}

func (p *nativeRecordingPart) start() error {
	if p.loopback {
		a, err := p.startAudio(p.ctx, p.video+".system.raw")
		p.mu.Lock()
		p.audio = a
		p.mu.Unlock()
		if err != nil {
			p.stopAudioSources()
			_ = p.stdin.Close()
			return fmt.Errorf("无法开始系统声音录制：%w", err)
		}
	}
	if p.defaultMicrophone {
		a, err := p.startMicrophone(p.ctx, p.video+".microphone.raw")
		p.mu.Lock()
		p.microphone = a
		if a != nil {
			a.source = recordingAudioMicrophone
		}
		p.mu.Unlock()
		if err != nil {
			p.stopAudioSources()
			_ = p.stdin.Close()
			return fmt.Errorf("无法开始麦克风录制：%w", err)
		}
	}
	for _, a := range p.audioSources() {
		select {
		case <-a.done:
			err := a.err
			if err == nil {
				err = errors.New("采集已提前结束")
			}
			p.stopAudioSources()
			_ = p.stdin.Close()
			return fmt.Errorf("%s尚未就绪：%w", a.source.label(), err)
		default:
		}
	}
	p.mu.Lock()
	if p.killWanted || p.ctx.Err() != nil {
		p.mu.Unlock()
		p.stopAudioSources()
		_ = p.stdin.Close()
		return context.Canceled
	}
	err := p.cmd.Start()
	p.started = err == nil
	stop, kill := p.stopWanted, p.killWanted
	p.mu.Unlock()
	if err != nil {
		p.stopAudioSources()
		_ = p.stdin.Close()
		return err
	}
	if kill {
		p.cancel()
	} else if stop {
		p.stop()
	}
	return nil
}

func (p *nativeRecordingPart) wait() error {
	videoDone := make(chan error, 1)
	go func() { videoDone <- p.cmd.Wait() }()
	sources := p.audioSources()
	if len(sources) > 0 {
		audioDone := make(chan struct{}, len(sources))
		for _, a := range sources {
			go func(a *recordingAudioCapture) { <-a.done; audioDone <- struct{}{} }(a)
		}
		select {
		case p.waitErr = <-videoDone:
		case <-audioDone:
			// Device/storage/clock failure ends the video normally while its
			// encoder and available audio remain recoverable.
			// Stop every peer immediately; an encoder draining q must never
			// extend another source's capture window after an audio failure.
			for _, a := range sources {
				a.requestStop()
			}
			p.stop()
			p.waitErr = <-videoDone
		}
		p.stopAudioSources()
	} else {
		p.waitErr = <-videoDone
	}
	_ = p.stdin.Close()
	return p.waitErr
}

func (p *nativeRecordingPart) stop() {
	p.mu.Lock()
	p.stopWanted = true
	started := p.started
	p.mu.Unlock()
	if started {
		p.stopOnce.Do(func() {
			// A blocked encoder stdin cannot block the UI or a later cancel.
			go func() {
				_, _ = p.stdin.Write([]byte("q\n"))
				_ = p.stdin.Close()
			}()
		})
	}
}

func (p *nativeRecordingPart) cancel() {
	p.cancelPart()
	p.mu.Lock()
	p.killWanted = true
	started := p.started
	if p.finished {
		p.removeAudioLocked()
	}
	p.mu.Unlock()
	if started {
		p.killOnce.Do(func() {
			_ = p.cmd.Process.Kill()
			_ = p.stdin.Close()
		})
	}
}

func (p *nativeRecordingPart) finish(at time.Time, canceled bool) recordingPartResult {
	defer p.cancelPart()
	p.stopAudioSources()
	defer func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		// A cancel arriving during probing/mux has the same cleanup contract
		// as one observed before finish. Never remove a colliding raw file.
		if canceled || p.ctx.Err() != nil {
			p.removeAudioLocked()
		}
		p.finished = true
	}()
	p.zoom.finishInput(at)
	p.mu.Lock()
	started := p.started
	p.mu.Unlock()
	result := recordingPartResult{}
	var info recordingJoinPart
	if started && !canceled && p.ctx.Err() == nil {
		var err error
		info, err = probeRecordingJoinPart(p.ctx, p.probe, p.video)
		result.err = err
		if err == nil {
			result.duration = time.Duration(info.duration * float64(time.Second))
		}
		sources := p.audioSources()
		if err == nil && len(sources) > 0 {
			clock := p.zoom.stderr.clock(p.zoom.collector.base, info.source.FirstPTS)
			if clock.reason != "" {
				err = errors.New(clock.reason)
			} else {
				var merged recordingJoinPart
				merged, err = muxRecordingAudioSourcesInfo(p.ctx, p.ff, p.probe, p.video, sources, info, clock.firstInput, at)
				if err == nil {
					info = merged
				}
			}
			if err == nil {
				p.mu.Lock()
				if removeErr := p.removeAudioLocked(); removeErr != nil {
					result.warning = errors.Join(result.warning, removeErr)
					p.retainAudio = true
				}
				p.mu.Unlock()
			} else if p.ctx.Err() == nil {
				p.retainAudio = true
				result.warning = fmt.Errorf("声音未能合入，原视频和声音临时文件已保留：%w", err)
			}
			for _, a := range sources {
				if p.retainAudio && a.owned && p.ctx.Err() == nil {
					result.warning = errors.Join(result.warning, a.saveRecovery(p.ctx, info, clock.firstInput, result.warning))
				}
				if a.err != nil && !errors.Is(a.err, context.Canceled) {
					result.warning = errors.Join(result.warning, fmt.Errorf("%s采集中断，已保留可用内容：%w", a.source.label(), a.err))
				}
				log.Printf("recording audio source=%s endpoint=%s format=%+v statistics=%+v", a.source.label(), a.endpointID, a.format, a.stats)
			}
		}
	}
	valid := result.duration > 0 && result.err == nil
	if err := finalizeRecordingAudioZoom(p.ctx, p.zoom, info.source, at, p.waitErr != nil, valid); err != nil && !canceled && p.ctx.Err() == nil {
		result.warning = errors.Join(result.warning, err)
	}
	if err := p.zoom.previewError(); err != nil && !canceled {
		result.warning = errors.Join(result.warning, err)
	}
	return result
}

func (p *nativeRecordingPart) removeAudioLocked() error {
	var result error
	for _, a := range p.audioSources() {
		for _, item := range []struct {
			path  string
			owned *bool
		}{{a.path, &a.owned}, {a.path + ".json", &a.recoveryOwned}} {
			if !*item.owned {
				continue
			}
			err := os.Remove(item.path)
			if err == nil || os.IsNotExist(err) {
				*item.owned = false
			} else {
				result = errors.Join(result, err)
			}
		}
	}
	if result != nil {
		return fmt.Errorf("清理本次声音临时文件失败：%w", result)
	}
	return nil
}

func (p *nativeRecordingPart) audioSources() []*recordingAudioCapture {
	var sources []*recordingAudioCapture
	if p.audio != nil {
		sources = append(sources, p.audio)
	}
	if p.microphone != nil {
		sources = append(sources, p.microphone)
	}
	return sources
}
func (p *nativeRecordingPart) stopAudioSources() {
	sources := p.audioSources()
	for _, a := range sources {
		a.requestStop()
	}
	for _, a := range sources {
		<-a.done
	}
}

func (p *nativeRecordingPart) recordingRecoveryRequired() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.retainAudio
}

func (p *nativeRecordingPart) cleanupRecordingResources(canceled bool) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.retainAudio && !canceled {
		return nil
	}
	return p.removeAudioLocked()
}

func recordingCapturePaused() bool {
	if captureSession == nil {
		return false
	}
	phase := captureSession.snapshot().phase
	return phase == recordingSessionPausing || phase == recordingSessionPaused
}

func recordingCaptureBusy() bool {
	if captureSession == nil || !captureSession.pending() {
		return false
	}
	phase := captureSession.snapshot().phase
	return phase != recordingSessionRecording && phase != recordingSessionPaused
}

func recordingElapsed() time.Duration {
	if captureSession != nil {
		return captureSession.snapshot().elapsed
	}
	if startedAt.IsZero() {
		return 0
	}
	return max(time.Duration(0), time.Since(startedAt))
}

func startCapture() {
	if closingForClickFeedback || captureStopping || (captureSession != nil && captureSession.pending()) {
		return
	}
	if !clickFeedbackIdle() || recordingZoomPending() {
		msgbox("正在清理上一次录制，请稍候再录制。")
		return
	}
	if !warmEditors.pause(true) {
		log.Print("recording start deferred until owned editor warmup retires")
		return
	}
	warmOwnedBySession := false
	defer func() {
		if !warmOwnedBySession {
			warmEditors.releaseRecordingHold()
		}
	}()
	app.ffmpeg, app.ffprobe = findProgram("ffmpeg"), findProgram("ffprobe")
	if app.ffmpeg == "" || app.ffprobe == "" {
		msgbox("没有找到 ffmpeg.exe 或 ffprobe.exe。请将它们放在程序目录或 tools 目录中。参见 README。")
		return
	}
	r := selected
	if r.W < 180 || r.H < 120 {
		return
	}
	args := []string{"-hide_banner", "-loglevel", "info", "-debug_ts", "-y", "-f", "gdigrab", "-draw_mouse", "1", "-framerate", "30", "-offset_x", fmt.Sprint(r.X), "-offset_y", fmt.Sprint(r.Y), "-video_size", fmt.Sprintf("%dx%d", r.W, r.H), "-i", "desktop"}
	settings, err := loadRecordingAudioSettings(audioConfigPath())
	if err != nil {
		msgbox("无法读取录音设置：" + err.Error())
		return
	}
	devices := settings.dshowDevices()
	for _, device := range devices {
		args = append(args, "-thread_queue_size", "1024", "-f", "dshow", "-i", "audio="+device)
	}
	args = append(args, "-map", "0:v:0")
	switch len(devices) {
	case 1:
		args = append(args, "-map", "1:a:0", "-c:a", "aac", "-b:a", "192k")
	case 2:
		args = append(args, "-filter_complex", "[1:a:0][2:a:0]amix=inputs=2:duration=longest:normalize=0:dropout_transition=0,alimiter=limit=0.95:level=0:latency=1[a]", "-map", "[a]", "-c:a", "aac", "-b:a", "192k")
	default:
		args = append(args, "-an")
	}
	args = append(args, "-c:v", "libx264", "-preset", "ultrafast", "-crf", "23", "-pix_fmt", "yuv420p")
	filename := filepath.Join(app.recordings, "recording-"+time.Now().Format("20060102-150405.000000000")+".mp4")
	if err := reserveRecordingFiles(filename); err != nil {
		msgbox("无法创建录制文件：" + err.Error())
		return
	}
	ff, probe, target := app.ffmpeg, app.ffprobe, hostWnd
	s := newRecordingSession(filename, recordingSessionOps{
		part: func(path string) (recordingSessionPart, error) {
			return newNativeRecordingPart(ff, probe, path, r, args, settings.SystemMode == "loopback", settings.MicMode == "default")
		},
		join: func(ctx context.Context, parts []string, output string) error {
			return joinReservedRecordingPartsContext(ctx, ff, probe, parts, output)
		},
		changed: func() { call(pPostMessage, target, WM_CAPTURE_STARTED, 0, 0) },
		ended:   func() { call(pPostMessage, target, WM_FINISHED, 0, 0) },
	})
	warmOwnedBySession = true // Every subsequent exit is owned by this session.
	clearOverlay()
	captureSession, captureBoundPart, captureZoom = s, nil, nil
	captureLaunchAt, startedAt = time.Now(), time.Now()
	captureStarting, captureStopping, captureStopRequested = true, false, false
	app.mu.Lock()
	app.recording, app.currentVideo, app.activeRect = true, "", r
	app.mu.Unlock()
	showFrame()
	createBar(true)
	go s.run()
}

func retireCaptureTools() {
	if captureSession != nil {
		if p, ok := captureSession.snapshot().active.(*nativeRecordingPart); ok {
			p.zoom.sealInput(time.Now())
		}
	}
	stopRecordingClickFeedback()
	cleanupRecordingTools()
}

func pauseCapture() {
	if captureSession == nil || closingForClickFeedback {
		return
	}
	if !captureSession.pause() {
		return
	}
	if recordingCapturePaused() {
		retireCaptureTools()
	}
	updateCaptureSessionUI()
}

func stopCapture() {
	if captureSession == nil || !captureSession.stop() {
		return
	}
	captureStopAt = time.Now()
	captureStopping, captureStopRequested = true, true
	refreshRecordingBar(true)
	retireCaptureTools()
	clearFrames()
	updateCaptureSessionUI()
}

func cancelCapture() {
	if captureSession == nil || !captureSession.cancel() {
		return
	}
	warmEditors.discard()
	captureStopping = true
	refreshRecordingBar(true)
	retireCaptureTools()
	clearFrames()
	updateCaptureSessionUI()
}

func updateCaptureSessionUI() {
	s := captureSession
	if s == nil || !s.pending() {
		return
	}
	view := s.snapshot()
	captureStarting = view.phase == recordingSessionStarting
	captureStopping = view.phase == recordingSessionStopping || view.phase == recordingSessionCanceling
	captureStopRequested = view.phase == recordingSessionStopping
	if view.phase == recordingSessionRecording {
		if p, ok := view.active.(*nativeRecordingPart); ok && captureBoundPart != p {
			captureZoom, captureBoundPart = p.zoom, p
			if err := beginRecordingTools(); err != nil {
				s.mu.Lock()
				s.warning = errors.Join(s.warning, err)
				s.mu.Unlock()
				stopCapture()
				return
			}
			pumpCursorRecovery()
			startRecordingClickFeedback(p.zoom.collector.region)
		}
	} else if view.phase != recordingSessionStarting {
		retireCaptureTools()
	}
	refreshRecordingBar(false)
}

func finishCaptureSessionUI() {
	s := captureSession
	if s == nil || s.pending() {
		return
	}
	view := s.snapshot()
	captureStarting, captureStopRequested = false, false
	// Keep hotkeys/selection gated through any warning dialog and the editor
	// ready handshake, including its nested native message pump.
	captureStopping = view.phase == recordingSessionComplete
	retireCaptureTools()
	app.mu.Lock()
	app.recording = false
	app.currentVideo = ""
	if view.phase == recordingSessionComplete {
		app.currentVideo = s.output
	}
	app.mu.Unlock()
	if closingForClickFeedback {
		captureStopping = false
		if clickFeedbackIdle() && !recordingZoomPending() {
			call(pKillTimer, hostWnd, clickCloseTimer)
			call(pDestroyWindow, hostWnd)
		}
		return
	}
	if view.phase == recordingSessionCanceled {
		warmEditors.discard()
		captureStopping = false
		captureZoom, captureBoundPart = nil, nil
		clearOverlay()
		if view.err != nil {
			msgbox("已取消录制，部分临时文件清理失败：\n" + view.err.Error())
		}
		return
	}
	if view.phase != recordingSessionComplete {
		warmEditors.discard()
		captureStopping = false
		clearOverlay()
		message := "录制未生成有效视频，请检查录制区域及错误日志。"
		if view.err != nil {
			message += "\n" + view.err.Error()
		}
		msgbox(message)
		return
	}
	if view.warning != nil {
		log.Printf("recording session warning: %v", view.warning)
		msgbox("视频已保留，本次录制有以下提示：\n" + view.warning.Error())
	}
	captureStopping = true
	refreshRecordingBar(true)
	if !openEditor() {
		captureStopping = false
		clearOverlay()
	}
}

func recordingZoomPending() bool {
	if captureSession != nil && captureSession.pending() {
		return true
	}
	if captureZoom == nil {
		return false
	}
	select {
	case <-captureZoom.done:
		return false
	default:
		return true
	}
}
