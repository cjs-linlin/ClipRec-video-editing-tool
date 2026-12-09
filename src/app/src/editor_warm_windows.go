//go:build windows

package main

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

const editorWarmTimer = 6

type editorWarmRequest struct {
	VideoPath        string
	OutputDir        string
	ClipRecExe       string
	ReadySignal      string
	EditorConfigPath string
	LogPath          string
}

type editorWarmLimits struct {
	prepare, idle, cpu time.Duration
	workingSet         uint64
}

var defaultEditorWarmLimits = editorWarmLimits{10 * time.Second, 5 * time.Minute, 3 * time.Second, 192 << 20}

// Only the one unused candidate is owned here. Once accepted, NativeEditor
// keeps the same independent editor lifetime as the existing cold path.
var warmEditors editorWarmManager

type editorWarmManager struct {
	mu        sync.Mutex
	candidate *editorWarmProcess
	idleSince time.Time
	attempted bool
	// Unlike attempted, this survives selection/recording idle transitions.
	everAttempted bool
	failures      int
	active        int
	closed        bool
	start         func() (*editorWarmProcess, error) // nil in production
}

func (m *editorWarmManager) tick(idle bool, now time.Time) {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	if p := m.candidate; p != nil && channelClosed(p.done) {
		m.candidate = nil
		if p.takeFailure() {
			m.failures++
		}
	}
	if !idle || m.active != 0 {
		m.idleSince, m.attempted = time.Time{}, false
		m.mu.Unlock()
		return
	}
	if m.idleSince.IsZero() {
		m.idleSince = now
	}
	if m.candidate != nil || m.attempted || m.failures >= 2 || m.everAttempted && now.Sub(m.idleSince) < 1500*time.Millisecond || os.Getenv("CLIPREC_DISABLE_EDITOR_WARM") == "1" {
		m.mu.Unlock()
		return
	}
	m.attempted = true
	m.everAttempted = true
	start := m.start
	if start == nil {
		start = startEditorWarmProcess
	}
	p, err := start()
	if err != nil {
		m.failures++
		log.Printf("editor warm start skipped: %v", err)
	} else {
		m.candidate = p
	}
	m.mu.Unlock()
}

// Called before selection/recording begins, never from a worker that reads UI
// state. Selection may keep an existing low-priority warmup; only recording
// must retire and wait for any unfinished warmup before capture starts.
func (m *editorWarmManager) pause(recording bool) bool {
	m.mu.Lock()
	m.idleSince, m.attempted = time.Time{}, false
	p := m.candidate
	if p != nil && !recording && p.continueSelection() {
		m.mu.Unlock()
		return true
	}
	m.mu.Unlock()
	if p != nil {
		if recording {
			passed, kept := p.captureBarrier()
			if kept {
				return true
			}
			if !passed {
				return false
			}
		} else if !p.stop() {
			// Keep this retiring owner visible. No recording or replacement
			// candidate may pass an unjoined warmup process.
			return false
		}
	}
	m.mu.Lock()
	if m.candidate == p {
		m.candidate = nil
	}
	m.mu.Unlock()
	return true
}

func (m *editorWarmManager) releaseRecordingHold() {
	m.mu.Lock()
	p := m.candidate
	m.mu.Unlock()
	if p != nil {
		p.holdIfReady(false)
	}
}

func (m *editorWarmManager) discard() {
	m.mu.Lock()
	p := m.candidate
	m.idleSince = time.Time{}
	m.mu.Unlock()
	if p != nil && !p.stop() {
		return
	}
	m.mu.Lock()
	if m.candidate == p {
		m.candidate = nil
	}
	m.mu.Unlock()
}

func (m *editorWarmManager) close() {
	m.mu.Lock()
	m.closed = true
	m.mu.Unlock()
	m.discard()
}

func (m *editorWarmManager) track(done <-chan struct{}) {
	m.mu.Lock()
	m.active++
	m.mu.Unlock()
	go func() {
		<-done
		m.mu.Lock()
		m.active--
		m.idleSince = time.Time{}
		m.mu.Unlock()
	}()
}

// handled means acceptance is confirmed, or the owned child could not yet be
// reaped. In the latter case cold-start is suppressed to prevent two windows.
func (m *editorWarmManager) dispatch(request editorWarmRequest, logPath string) (done <-chan struct{}, handled bool) {
	m.mu.Lock()
	p := m.candidate
	m.candidate = nil
	m.mu.Unlock()
	if p == nil {
		return nil, false
	}
	if !p.claim() {
		if !p.stop() {
			m.retainRetiring(p)
			return p.done, true
		}
		return nil, false
	}
	request.LogPath = logPath
	data, err := json.Marshal(request)
	if err == nil && len(data) > 65536 {
		err = fmt.Errorf("warm editor request exceeds 64KiB")
	}
	var writeFinished chan struct{}
	accepted := func() (<-chan struct{}, bool) {
		if writeFinished != nil {
			select {
			case <-writeFinished:
			case <-time.After(300 * time.Millisecond):
				// Acceptance proves the full request was read. A delayed Write
				// return must never kill an already accepted NativeEditor.
				log.Print("editor warm accepted; pipe writer completing")
			}
		}
		return p.done, true
	}
	if err == nil {
		// The same deadline covers both a possibly blocked pipe write and the
		// acknowledgement. A ready but non-reading child must not hang the UI.
		timer := time.NewTimer(2 * time.Second)
		defer timer.Stop()
		written := make(chan error, 1)
		writeFinished = make(chan struct{})
		go func() {
			_, writeErr := p.stdin.Write(append(data, '\n'))
			close(writeFinished)
			written <- writeErr
		}()
		select {
		case <-p.accepted:
			return accepted()
		case err = <-written:
			if err == nil {
				select {
				case <-p.accepted:
					log.Print("timing: editor dispatch warm accepted")
					return accepted()
				case <-p.done:
				case <-timer.C:
				}
			}
		case <-p.done:
		case <-timer.C:
		}
	}
	// accepted and exit can become readable together. Acceptance wins even
	// when NativeEditor reports its ordinary initialization error immediately.
	if channelClosed(p.accepted) {
		return accepted()
	}
	p.mu.Lock()
	p.failure = true
	p.mu.Unlock()
	if p.takeFailure() {
		m.mu.Lock()
		m.failures++
		m.mu.Unlock()
	}
	log.Printf("editor warm dispatch failed; retiring exact child before cold fallback: %v", err)
	retired := p.stop() // Closing our pipe also cancels its blocked Write.
	if writeFinished != nil {
		select {
		case <-writeFinished:
		case <-time.After(300 * time.Millisecond):
			log.Print("editor warm pipe writer still retiring; suppress cold fallback")
			m.retainRetiring(p)
			return p.done, true
		}
	}
	if !retired {
		m.retainRetiring(p)
		return p.done, true
	}
	return nil, false
}

func (m *editorWarmManager) retainRetiring(p *editorWarmProcess) {
	m.mu.Lock()
	if m.candidate == nil {
		m.candidate = p
	}
	m.mu.Unlock()
}

func updateEditorWarmIdle() {
	idle := app != nil && !closingForClickFeedback && !captureStopping && !captureStarting && overWnd == 0 && len(frameWnds) == 0 && !selecting
	if app != nil {
		app.mu.RLock()
		idle = idle && !app.recording
		app.mu.RUnlock()
	}
	if captureSession != nil && captureSession.pending() {
		idle = false
	}
	warmEditors.tick(idle, time.Now())
}

func channelClosed(ch <-chan struct{}) bool {
	select {
	case <-ch:
		return true
	default:
		return false
	}
}

type editorWarmProcess struct {
	mu                       sync.Mutex
	cmd                      *exec.Cmd
	stdin                    io.WriteCloser
	ready, accepted, done    chan struct{}
	readyOnce, acceptedOnce  sync.Once
	stopOnce                 sync.Once
	consumed, held, stopping bool
	failure                  bool
	failureCounted           bool
	readyBudgetFailed        bool
	token                    string
	started, readyAt         time.Time
	limits                   editorWarmLimits
	logMu                    sync.Mutex
	logFile                  *os.File
	logClosed                bool
	stopHook                 func() bool // deterministic ownership-barrier tests
}

type editorWarmOutput struct {
	p        *editorWarmProcess
	protocol bool
	partial  []byte // one writer per stdout/stderr stream
}

func (w *editorWarmOutput) Write(data []byte) (int, error) {
	w.p.logMu.Lock()
	if w.p.logFile != nil {
		_, _ = w.p.logFile.Write(data)
	}
	w.p.logMu.Unlock()
	if !w.protocol {
		return len(data), nil
	}
	w.partial = append(w.partial, data...)
	for {
		end := bytes.IndexByte(w.partial, '\n')
		if end < 0 {
			if len(w.partial) > 65536 {
				w.partial = nil
			}
			break
		}
		line := strings.TrimSpace(string(w.partial[:end]))
		w.partial = w.partial[end+1:]
		w.p.mu.Lock()
		switch line {
		case "CLIPREC-WARM " + w.p.token + " ready":
			w.p.readyOnce.Do(func() {
				w.p.readyAt = time.Now()
				if w.p.cmd != nil {
					cpu, memory, err := editorWarmUsage(w.p.cmd.Process.Pid)
					w.p.readyBudgetFailed = err != nil || cpu > w.p.limits.cpu || memory > w.p.limits.workingSet || w.p.readyAt.Sub(w.p.started) > w.p.limits.prepare
					w.p.failure = w.p.readyBudgetFailed
					log.Printf("timing: editor warm ready %d ms cpu=%s workingSet=%d eligible=%t", w.p.readyAt.Sub(w.p.started).Milliseconds(), cpu, memory, !w.p.readyBudgetFailed)
				}
				close(w.p.ready)
			})
		case "CLIPREC-WARM " + w.p.token + " accepted":
			if w.p.consumed {
				w.p.acceptedOnce.Do(func() { close(w.p.accepted) })
			}
		}
		w.p.mu.Unlock()
	}
	return len(data), nil
}

func startEditorWarmProcess() (*editorWarmProcess, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	script := filepath.Join(filepath.Dir(exe), "EditorWarmHost.ps1")
	if _, err := os.Stat(script); err != nil {
		return nil, err
	}
	var token [16]byte
	if _, err := rand.Read(token[:]); err != nil {
		return nil, err
	}
	session := hex.EncodeToString(token[:])
	cmd := exec.Command("powershell.exe", "-NoProfile", "-STA", "-ExecutionPolicy", "Bypass", "-WindowStyle", "Hidden", "-File", script, "-Session", session)
	return newEditorWarmProcess(cmd, session, filepath.Join(app.recordings, "last-editor-warm.log"), defaultEditorWarmLimits)
}

func newEditorWarmProcess(cmd *exec.Cmd, token, logPath string, limits editorWarmLimits) (*editorWarmProcess, error) {
	hideCommandWindow(cmd)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	p := &editorWarmProcess{cmd: cmd, stdin: stdin, ready: make(chan struct{}), accepted: make(chan struct{}), done: make(chan struct{}), token: token, started: time.Now(), limits: limits}
	p.setLog(logPath)
	cmd.Stdout, cmd.Stderr = &editorWarmOutput{p: p, protocol: true}, &editorWarmOutput{p: p}
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		p.closeLog()
		return nil, err
	}
	// Only this exact owned process is adjusted. Restore normal priority before
	// dispatch, so playback/export and its audio worker retain the old priority.
	setEditorWarmPriority(cmd.Process.Pid, 0x4000) // BELOW_NORMAL_PRIORITY_CLASS
	go func() {
		err := cmd.Wait() // Wait also joins the two output-copy goroutines.
		p.mu.Lock()
		if err != nil && !p.stopping {
			p.failure = true
		}
		p.mu.Unlock()
		_ = stdin.Close()
		p.closeLog()
		close(p.done)
	}()
	go p.monitor()
	return p, nil
}

func (p *editorWarmProcess) setLog(path string) {
	p.logMu.Lock()
	defer p.logMu.Unlock()
	if p.logFile != nil {
		_ = p.logFile.Close()
		p.logFile = nil
	}
	if path != "" {
		if !p.logClosed {
			p.logFile, _ = os.Create(path)
		}
	}
}

func (p *editorWarmProcess) closeLog() {
	p.logMu.Lock()
	defer p.logMu.Unlock()
	p.logClosed = true
	if p.logFile != nil {
		_ = p.logFile.Close()
		p.logFile = nil
	}
}

func (p *editorWarmProcess) failed() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.failure
}

func (p *editorWarmProcess) takeFailure() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.failure || p.failureCounted {
		return false
	}
	p.failureCounted = true
	return true
}

func (p *editorWarmProcess) holdIfReady(recording bool) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.stopping || p.consumed || p.readyBudgetFailed || channelClosed(p.done) || !channelClosed(p.ready) {
		return false
	}
	p.held = recording
	return true
}

func (p *editorWarmProcess) continueSelection() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.stopping || p.consumed || p.readyBudgetFailed || channelClosed(p.done) {
		return false
	}
	p.held = false // Selection is not a recording lease beyond idle expiry.
	return true
}

func (p *editorWarmProcess) captureBarrier() (passed, kept bool) {
	p.mu.Lock()
	if p.consumed {
		p.mu.Unlock()
		return false, false // A consumed editor is never a capture cleanup target.
	}
	if !p.stopping && !p.readyBudgetFailed && !channelClosed(p.done) && channelClosed(p.ready) {
		p.held = true
		p.mu.Unlock()
		return true, true
	}
	grace := 300 * time.Millisecond
	if !channelClosed(p.ready) {
		// Commit cancellation while still unready. Do not let the 300ms
		// cooperative idle-exit grace become a recording-start penalty.
		grace = 0
	}
	p.stopping = true
	p.mu.Unlock()
	return p.stopWithGrace(grace), false
}

func (p *editorWarmProcess) claim() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.stopping || p.consumed || p.readyBudgetFailed || channelClosed(p.done) || !channelClosed(p.ready) {
		return false
	}
	p.consumed = true
	setEditorWarmPriority(p.cmd.Process.Pid, 0x20) // NORMAL_PRIORITY_CLASS
	return true
}

func (p *editorWarmProcess) stop() bool {
	return p.stopWithGrace(300 * time.Millisecond)
}

func (p *editorWarmProcess) stopWithGrace(grace time.Duration) bool {
	if p.stopHook != nil {
		return p.stopHook()
	}
	p.mu.Lock()
	p.stopping = true
	p.mu.Unlock()
	// Close may itself wait for a concurrent synchronous pipe Write on
	// Windows. Keep the exact-child kill deadline independent of that close.
	p.stopOnce.Do(func() { go func() { _ = p.stdin.Close() }() })
	if grace > 0 {
		select {
		case <-p.done:
			return true
		case <-time.After(grace):
		}
	} else if channelClosed(p.done) {
		return true
	}
	_ = p.cmd.Process.Kill() // PID belongs to the exact retained os.Process.
	select {
	case <-p.done:
		return true
	case <-time.After(2 * time.Second):
		log.Printf("editor warm owned process %d still retiring", p.cmd.Process.Pid)
		return false
	}
}

func (p *editorWarmProcess) monitor() {
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	var idleSampleAt time.Time
	var idleSampleCPU time.Duration
	for {
		select {
		case <-p.done:
			return
		case now := <-ticker.C:
			cpu, memory, err := editorWarmUsage(p.cmd.Process.Pid)
			p.mu.Lock()
			if p.consumed || p.stopping {
				p.mu.Unlock()
				return
			}
			ready := channelClosed(p.ready)
			budget := err != nil || memory > p.limits.workingSet
			if !ready {
				budget = budget || cpu > p.limits.cpu || now.Sub(p.started) > p.limits.prepare
			} else if idleSampleAt.IsZero() {
				// Check the initialization ceiling once, not against lifetime
				// accumulated CLR maintenance during a long recording.
				budget = budget || p.readyBudgetFailed
				idleSampleAt, idleSampleCPU = now, cpu
			} else if now.Sub(idleSampleAt) >= time.Second {
				budget = budget || float64(cpu-idleSampleCPU)/float64(now.Sub(idleSampleAt)) > .1
				idleSampleAt, idleSampleCPU = now, cpu
			}
			expired := ready && !p.held && now.Sub(p.readyAt) > p.limits.idle
			if budget || expired {
				p.failure, p.stopping = budget, true
				p.mu.Unlock()
				log.Printf("editor warm retired budget=%t expired=%t cpu=%s workingSet=%d error=%v", budget, expired, cpu, memory, err)
				p.stop()
				return
			}
			p.mu.Unlock()
		}
	}
}

type editorWarmMemory struct {
	Size, PageFaultCount                                                    uint32
	PeakWorkingSetSize, WorkingSetSize, QuotaPeakPagedPoolUsage             uintptr
	QuotaPagedPoolUsage, QuotaPeakNonPagedPoolUsage, QuotaNonPagedPoolUsage uintptr
	PagefileUsage, PeakPagefileUsage                                        uintptr
}

func editorWarmUsage(pid int) (time.Duration, uint64, error) {
	h, err := syscall.OpenProcess(0x410, false, uint32(pid))
	if err != nil {
		return 0, 0, err
	}
	defer syscall.CloseHandle(h)
	var created, exited, kernel, user syscall.Filetime
	if err := syscall.GetProcessTimes(h, &created, &exited, &kernel, &user); err != nil {
		return 0, 0, err
	}
	var memory editorWarmMemory
	memory.Size = uint32(unsafe.Sizeof(memory))
	ok, _, err := syscall.NewLazyDLL("psapi.dll").NewProc("GetProcessMemoryInfo").Call(uintptr(h), uintptr(unsafe.Pointer(&memory)), uintptr(memory.Size))
	if ok == 0 {
		return 0, 0, fmt.Errorf("editor warm memory: %w", err)
	}
	ticks := uint64(kernel.HighDateTime)<<32 | uint64(kernel.LowDateTime)
	ticks += uint64(user.HighDateTime)<<32 | uint64(user.LowDateTime)
	return time.Duration(ticks) * 100 * time.Nanosecond, uint64(memory.WorkingSetSize), nil
}

func setEditorWarmPriority(pid int, priority uintptr) {
	h, err := syscall.OpenProcess(0x200, false, uint32(pid)) // PROCESS_SET_INFORMATION
	if err != nil {
		return
	}
	defer syscall.CloseHandle(h)
	_, _, _ = kernel32.NewProc("SetPriorityClass").Call(uintptr(h), priority)
}
