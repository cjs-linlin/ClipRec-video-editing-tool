//go:build windows

package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// A private test child, not the ClipRec host, WPF or any user application.
func TestEditorWarmHelper(t *testing.T) {
	mode := os.Getenv("CLIPREC_WARM_HELPER")
	if mode == "" {
		return
	}
	token := os.Getenv("CLIPREC_WARM_TOKEN")
	if started := os.Getenv("CLIPREC_WARM_CHILD_STARTED"); started != "" {
		if os.WriteFile(started, []byte("started"), 0600) != nil {
			os.Exit(5)
		}
	}
	if mode == "gated-ready" {
		deadline := time.Now().Add(10 * time.Second)
		for {
			if _, err := os.Stat(os.Getenv("CLIPREC_WARM_READY_GATE")); err == nil {
				break
			}
			if time.Now().After(deadline) {
				os.Exit(4)
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
	if mode == "cpu" {
		for {
		}
	}
	if mode != "warming" {
		fmt.Println("CLIPREC-WARM " + token + " ready")
	}
	if mode == "idle-cpu" {
		for {
		}
	}
	if mode == "ignoreEOF" {
		time.Sleep(time.Hour)
		os.Exit(0)
	}
	scanner := bufio.NewScanner(os.Stdin)
	if !scanner.Scan() {
		os.Exit(0)
	}
	if mode == "reject" {
		os.Exit(1)
	}
	if mode == "noaccept" {
		for scanner.Scan() {
		}
		os.Exit(0)
	}
	var request editorWarmRequest
	if json.Unmarshal(scanner.Bytes(), &request) != nil {
		os.Exit(2)
	}
	if path := os.Getenv("CLIPREC_WARM_RECEIVED"); path != "" {
		data, _ := json.Marshal(request)
		if os.WriteFile(path, data, 0600) != nil {
			os.Exit(3)
		}
	}
	fmt.Println("CLIPREC-WARM " + token + " accepted")
	if mode == "accepted-hold" {
		for scanner.Scan() {
		}
		os.Exit(0)
	}
	if mode == "accepted-error" {
		os.Exit(1)
	}
	os.Exit(0)
}

func warmTestProcess(t *testing.T, mode string, limits editorWarmLimits) *editorWarmProcess {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestEditorWarmHelper$")
	cmd.Env = append(os.Environ(), "CLIPREC_WARM_HELPER="+mode, "CLIPREC_WARM_TOKEN=0123456789abcdef0123456789abcdef")
	p, err := newEditorWarmProcess(cmd, "0123456789abcdef0123456789abcdef", filepath.Join(t.TempDir(), "warm.log"), limits)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { p.stop() })
	return p
}

func warmWait(t *testing.T, ch <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(5 * time.Second):
		t.Fatal(what + " timed out")
	}
}

func TestEditorWarmManagerOneCandidateAndStructuredDispatch(t *testing.T) {
	received := filepath.Join(t.TempDir(), "received.json")
	t.Setenv("CLIPREC_WARM_RECEIVED", received)
	m := &editorWarmManager{}
	t.Cleanup(m.close)
	starts := 0
	m.start = func() (*editorWarmProcess, error) {
		starts++
		return warmTestProcess(t, "accept", defaultEditorWarmLimits), nil
	}
	now := time.Now()
	m.tick(true, now)
	m.tick(true, now.Add(2*time.Second))
	p := m.candidate
	if p == nil {
		t.Fatal("idle did not start candidate")
	}
	warmWait(t, p.ready, "ready")
	m.tick(true, now.Add(4*time.Second))
	if starts != 1 {
		t.Fatal("duplicate candidate", starts)
	}
	cpuBefore, memory, err := editorWarmUsage(p.cmd.Process.Pid)
	if err != nil || memory > 192<<20 {
		t.Fatal(cpuBefore, memory, err)
	}
	time.Sleep(time.Second)
	cpuAfter, _, err := editorWarmUsage(p.cmd.Process.Pid)
	if err != nil || cpuAfter-cpuBefore > 10*time.Millisecond {
		t.Fatal("standby used CPU", cpuAfter-cpuBefore, err)
	}
	t.Logf("standby CPU=%s workingSet=%d", cpuAfter-cpuBefore, memory)
	m.pause(true)
	if m.candidate != p || !p.held {
		t.Fatal("ready recording candidate was not retained")
	}
	request := editorWarmRequest{VideoPath: `D:\中文 空格\quote";throw 'must be data'.mp4`, OutputDir: `D:\保存 空格`, ClipRecExe: `D:\程序\ClipRec.exe`, ReadySignal: `D:\临时\ready.signal`, EditorConfigPath: `D:\配置\editor.json`}
	request.LogPath = filepath.Join(t.TempDir(), "editor.log")
	done, handled := m.dispatch(request, request.LogPath)
	if !handled || done != p.done || !channelClosed(p.accepted) {
		t.Fatal("candidate was not accepted")
	}
	warmWait(t, done, "accepted process exit")
	data, err := os.ReadFile(received)
	var actual editorWarmRequest
	if err != nil || json.Unmarshal(data, &actual) != nil || !reflect.DeepEqual(actual, request) {
		t.Fatal("request quoting changed", string(data), err)
	}
	if _, handled := m.dispatch(request, ""); handled {
		t.Fatal("consumed process was reused")
	}
}

func TestEditorWarmRecordingAndCancelRetireOwnedCandidates(t *testing.T) {
	for _, mode := range []string{"warming", "accept", "ignoreEOF"} {
		t.Run(mode, func(t *testing.T) {
			p := warmTestProcess(t, mode, defaultEditorWarmLimits)
			m := &editorWarmManager{candidate: p}
			if mode != "warming" {
				warmWait(t, p.ready, "ready")
			}
			started := time.Now()
			if mode == "warming" {
				m.pause(true)
			} else {
				m.discard()
				m.discard()
			}
			warmWait(t, p.done, "retired child")
			if m.candidate != nil || time.Since(started) > 3*time.Second {
				t.Fatal("retirement did not bound/join exact child")
			}
			if mode == "ignoreEOF" && time.Since(started) < 250*time.Millisecond {
				t.Fatal("ordinary idle/close exit lost its cooperative 300ms grace")
			}
			m.close()
		})
	}
}

func TestEditorWarmResourceAndIdleLimits(t *testing.T) {
	for _, c := range []struct {
		name, mode string
		limits     editorWarmLimits
	}{
		{"prepare-timeout", "warming", editorWarmLimits{150 * time.Millisecond, time.Minute, 2 * time.Second, 192 << 20}},
		{"cpu-limit", "cpu", editorWarmLimits{10 * time.Second, time.Minute, 50 * time.Millisecond, 192 << 20}},
		{"idle-cpu-limit", "idle-cpu", editorWarmLimits{10 * time.Second, time.Minute, 2 * time.Second, 192 << 20}},
		{"memory-limit", "warming", editorWarmLimits{10 * time.Second, time.Minute, 2 * time.Second, 1}},
		{"idle-expiry", "accept", editorWarmLimits{10 * time.Second, 150 * time.Millisecond, 2 * time.Second, 192 << 20}},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := warmTestProcess(t, c.mode, c.limits)
			warmWait(t, p.done, c.name)
			if c.name != "idle-expiry" && !p.failed() {
				t.Fatal("budget failure was not recorded")
			}
		})
	}
	// Ready is allowed to wait beyond idle expiry only for the recording that
	// has already reserved it. Cancellation/EOF must still retire it.
	p := warmTestProcess(t, "accept", editorWarmLimits{10 * time.Second, 200 * time.Millisecond, 2 * time.Second, 192 << 20})
	warmWait(t, p.ready, "ready")
	if !p.holdIfReady(true) {
		t.Fatal("hold failed")
	}
	time.Sleep(400 * time.Millisecond)
	if channelClosed(p.done) {
		t.Fatal("ready recording expired")
	}
	if !p.holdIfReady(false) {
		t.Fatal("release hold failed")
	}
	warmWait(t, p.done, "released idle expiry")
}

func TestEditorWarmFailedDispatchAndAcceptanceWins(t *testing.T) {
	for _, mode := range []string{"reject", "noaccept", "accepted-error"} {
		t.Run(mode, func(t *testing.T) {
			p := warmTestProcess(t, mode, defaultEditorWarmLimits)
			warmWait(t, p.ready, "ready")
			m := &editorWarmManager{candidate: p}
			done, handled := m.dispatch(editorWarmRequest{VideoPath: "source.mp4"}, filepath.Join(t.TempDir(), "editor.log"))
			if handled != (mode == "accepted-error") {
				t.Fatal("unsafe fallback decision", mode, handled)
			}
			if !handled && !channelClosed(p.done) {
				t.Fatal("cold fallback before exact warm child Wait")
			}
			if handled {
				warmWait(t, done, "accepted error")
			}
			if m.failures != map[bool]int{true: 0, false: 1}[handled] {
				t.Fatal("dispatch failure accounting changed accepted Native semantics", m.failures)
			}
		})
	}
}

func TestEditorWarmFailuresBoundAndClosePreventsRestart(t *testing.T) {
	starts := 0
	m := &editorWarmManager{start: func() (*editorWarmProcess, error) { starts++; return nil, errors.New("injected start failure") }}
	now := time.Now()
	for i := 0; i < 5; i++ {
		m.tick(false, now)
		m.tick(true, now)
		m.tick(true, now.Add(2*time.Second))
	}
	if starts != 2 {
		t.Fatal("warmup retried without bound", starts)
	}
	p := warmTestProcess(t, "warming", defaultEditorWarmLimits)
	m.candidate = p
	m.close()
	m.close()
	warmWait(t, p.done, "close")
	m.failures = 0
	m.tick(true, now.Add(time.Hour))
	if starts != 2 || m.candidate != nil {
		t.Fatal("closed manager restarted")
	}
}

func TestEditorWarmDispatchBoundsBlockedPipeWrite(t *testing.T) {
	p := warmTestProcess(t, "ignoreEOF", defaultEditorWarmLimits)
	warmWait(t, p.ready, "ready non-reader")
	m := &editorWarmManager{candidate: p}
	started := time.Now()
	_, handled := m.dispatch(editorWarmRequest{VideoPath: strings.Repeat("x", 60*1024)}, filepath.Join(t.TempDir(), "editor.log"))
	if handled || time.Since(started) > 3*time.Second || !channelClosed(p.done) {
		t.Fatal("blocked write escaped its shared deadline/reap barrier", handled, time.Since(started))
	}
}

type delayedWarmWriter struct {
	io.WriteCloser
	release <-chan struct{}
	entered chan struct{}
}

func (w *delayedWarmWriter) Write(data []byte) (int, error) {
	n, err := w.WriteCloser.Write(data)
	close(w.entered)
	<-w.release
	return n, err
}

func TestEditorWarmAcceptedBeforeWriteReturnDoesNotKillNative(t *testing.T) {
	p := warmTestProcess(t, "accepted-hold", defaultEditorWarmLimits)
	warmWait(t, p.ready, "ready")
	release := make(chan struct{})
	w := &delayedWarmWriter{WriteCloser: p.stdin, release: release, entered: make(chan struct{})}
	p.stdin = w
	m := &editorWarmManager{candidate: p}
	started := time.Now()
	_, handled := m.dispatch(editorWarmRequest{VideoPath: "private-source.mp4"}, filepath.Join(t.TempDir(), "editor.log"))
	close(release)
	if !handled || time.Since(started) > time.Second || !channelClosed(p.accepted) || !channelClosed(w.entered) || channelClosed(p.done) {
		t.Fatal("accepted editor was killed or cold fallback was permitted", handled, time.Since(started))
	}
	p.mu.Lock()
	stopping := p.stopping
	p.mu.Unlock()
	if stopping {
		t.Fatal("accepted child was stopped while Write completed")
	}
}

func TestEditorWarmProtocolRejectsUncorrelatedOutput(t *testing.T) {
	p := &editorWarmProcess{ready: make(chan struct{}), accepted: make(chan struct{}), token: "owned"}
	w := &editorWarmOutput{p: p, protocol: true}
	_, _ = w.Write([]byte("ready\nCLIPREC-WARM other ready\nCLIPREC-WARM owned accepted\n"))
	if channelClosed(p.ready) || channelClosed(p.accepted) {
		t.Fatal("uncorrelated output accepted")
	}
	_, _ = w.Write([]byte("CLIPREC-WARM ow"))
	_, _ = w.Write([]byte("ned ready\r\n"))
	if !channelClosed(p.ready) {
		t.Fatal("split ready lost")
	}
}

func TestEditorWarmRecordingPreflightReleasesUnownedHold(t *testing.T) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "recording_session_windows.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var body *ast.BlockStmt
	for _, declaration := range file.Decls {
		if function, ok := declaration.(*ast.FuncDecl); ok && function.Name.Name == "startCapture" {
			body = function.Body
		}
	}
	if body == nil {
		t.Fatal("capture entry missing")
	}
	var heldAt, sessionAt, reserveAt, releaseAt token.Pos
	ast.Inspect(body, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		if name, ok := call.Fun.(*ast.Ident); ok {
			if name.Name == "reserveRecordingFiles" {
				reserveAt = call.Pos()
			}
			if name.Name == "newRecordingSession" {
				sessionAt = call.Pos()
			}
		}
		if selector, ok := call.Fun.(*ast.SelectorExpr); ok && selector.Sel.Name == "pause" {
			if object, ok := selector.X.(*ast.Ident); ok && object.Name == "warmEditors" {
				heldAt = call.Pos()
			}
		}
		if selector, ok := call.Fun.(*ast.SelectorExpr); ok && selector.Sel.Name == "releaseRecordingHold" {
			releaseAt = call.Pos()
		}
		return true
	})
	if heldAt == 0 || releaseAt <= heldAt || reserveAt <= releaseAt || sessionAt <= reserveAt {
		t.Fatal("preflight does not install hold release before fallible checks")
	}
	p := &editorWarmProcess{ready: make(chan struct{}), done: make(chan struct{})}
	close(p.ready)
	m := &editorWarmManager{candidate: p}
	if !m.pause(true) || !p.held {
		t.Fatal("ready candidate was not held")
	}
	m.releaseRecordingHold() // A preflight return without any created session.
	if p.held {
		t.Fatal("failed preflight stranded the candidate hold")
	}
}

func TestEditorWarmPauseRetainsUnreapedOwnerBarrier(t *testing.T) {
	p := &editorWarmProcess{ready: make(chan struct{}), done: make(chan struct{}), stopHook: func() bool { return false }}
	starts := 0
	m := &editorWarmManager{candidate: p, start: func() (*editorWarmProcess, error) {
		starts++
		return nil, errors.New("must not replace retiring owner")
	}}
	if m.pause(true) || m.candidate != p {
		t.Fatal("recording was allowed past an unjoined warmup")
	}
	m.discard()
	if m.candidate != p {
		t.Fatal("discard lost unjoined process ownership")
	}
	now := time.Now()
	m.tick(true, now)
	m.tick(true, now.Add(2*time.Second))
	if starts != 0 || m.candidate != p {
		t.Fatal("replacement warmup started before retirement barrier")
	}
	close(p.done)
	m.tick(true, now.Add(3*time.Second))
	if m.candidate == p {
		t.Fatal("retired owner was not released")
	}
}

func TestEditorWarmTwoRejectedDispatchesDisableFurtherWarmup(t *testing.T) {
	starts := 0
	m := &editorWarmManager{start: func() (*editorWarmProcess, error) {
		starts++
		return warmTestProcess(t, "reject", defaultEditorWarmLimits), nil
	}}
	t.Cleanup(m.close)
	now := time.Now()
	for i := 0; i < 2; i++ {
		m.tick(false, now)
		m.tick(true, now)
		m.tick(true, now.Add(2*time.Second))
		p := m.candidate
		if p == nil {
			t.Fatal("expected bounded warm attempt")
		}
		warmWait(t, p.ready, "reject ready")
		if _, handled := m.dispatch(editorWarmRequest{VideoPath: "private.mp4"}, filepath.Join(t.TempDir(), "editor.log")); handled {
			t.Fatal("rejected request suppressed cold fallback")
		}
	}
	m.tick(false, now)
	m.tick(true, now)
	m.tick(true, now.Add(3*time.Second))
	if starts != 2 || m.failures != 2 || m.candidate != nil {
		t.Fatal("rejected warm dispatches escaped failure budget", starts, m.failures)
	}
}

func TestEditorWarmFirstIdleFastSelectionReadyCaptureDispatch(t *testing.T) {
	gate := filepath.Join(t.TempDir(), "ready-gate")
	t.Setenv("CLIPREC_WARM_READY_GATE", gate)
	starts := 0
	m := &editorWarmManager{start: func() (*editorWarmProcess, error) {
		starts++
		return warmTestProcess(t, "gated-ready", defaultEditorWarmLimits), nil
	}}
	t.Cleanup(m.close)
	now := time.Now()
	m.tick(false, now)
	if starts != 0 {
		t.Fatal("warmup began outside a real idle state")
	}
	m.tick(true, now)
	p := m.candidate
	if starts != 1 || p == nil || !m.everAttempted || channelClosed(p.ready) {
		t.Fatal("first true idle tick did not immediately start one pending candidate")
	}
	// Selection arrives 50ms after launch. Keep the exact pending owner and
	// never start another candidate from selection ticks.
	if !m.pause(false) || m.candidate != p {
		t.Fatal("quick selection retired or replaced first warmup")
	}
	m.tick(false, now.Add(50*time.Millisecond))
	if starts != 1 || channelClosed(p.done) || p.held {
		t.Fatal("selection started a duplicate or held a recording lease")
	}
	if err := os.WriteFile(gate, []byte("ready"), 0600); err != nil {
		t.Fatal(err)
	}
	warmWait(t, p.ready, "ready during selection")
	if !m.pause(true) || m.candidate != p || !p.held {
		t.Fatal("capture did not reserve the same ready selection candidate")
	}
	done, handled := m.dispatch(editorWarmRequest{VideoPath: "private.mp4"}, filepath.Join(t.TempDir(), "native.log"))
	if !handled || done != p.done || starts != 1 {
		t.Fatal("first recording did not dispatch through its original candidate")
	}
	warmWait(t, done, "first dispatch exit")
}

func TestEditorWarmFastCapturePendingRetiresBeforeRecording(t *testing.T) {
	gate := filepath.Join(t.TempDir(), "never-ready")
	startedSignal := filepath.Join(t.TempDir(), "child-started")
	t.Setenv("CLIPREC_WARM_READY_GATE", gate)
	t.Setenv("CLIPREC_WARM_CHILD_STARTED", startedSignal)
	p := warmTestProcess(t, "gated-ready", defaultEditorWarmLimits)
	deadline := time.Now().Add(2 * time.Second)
	for {
		if _, err := os.Stat(startedSignal); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("pending helper never reached its non-reading initialization gate")
		}
		time.Sleep(5 * time.Millisecond)
	}
	m := &editorWarmManager{candidate: p, everAttempted: true}
	if !m.pause(false) || m.candidate != p {
		t.Fatal("selection did not retain pending warmup")
	}
	started := time.Now()
	if !m.pause(true) || !channelClosed(p.done) || m.candidate != nil || time.Since(started) >= 250*time.Millisecond {
		t.Fatal("capture passed pending warmup before bounded retirement", time.Since(started))
	}
	t.Logf("capture pending retirement without cooperative grace: %s", time.Since(started))
}

func TestEditorWarmCaptureDoesNotStopConsumedEditor(t *testing.T) {
	stops := 0
	p := &editorWarmProcess{ready: make(chan struct{}), done: make(chan struct{}), consumed: true, stopHook: func() bool { stops++; return true }}
	m := &editorWarmManager{candidate: p, everAttempted: true}
	if m.pause(true) || stops != 0 || m.candidate != p {
		t.Fatal("capture cleanup targeted an already consumed editor")
	}
}

func TestEditorWarmLaterIdleStillDelaysAndSelectionCancelDoesNotDuplicate(t *testing.T) {
	starts := 0
	makeCandidate := func() (*editorWarmProcess, error) {
		starts++
		p := &editorWarmProcess{ready: make(chan struct{}), done: make(chan struct{})}
		p.stopHook = func() bool {
			if !channelClosed(p.done) {
				close(p.done)
			}
			return true
		}
		return p, nil
	}
	m := &editorWarmManager{start: makeCandidate}
	t.Cleanup(m.close)
	now := time.Now()
	m.tick(true, now)
	p := m.candidate
	if starts != 1 || p == nil || !m.pause(false) {
		t.Fatal("first idle/selection transition failed")
	}
	m.tick(false, now.Add(50*time.Millisecond))
	m.tick(true, now.Add(100*time.Millisecond)) // selection canceled to idle
	if starts != 1 || m.candidate != p {
		t.Fatal("selection cancel duplicated the existing candidate")
	}
	m.discard()
	m.tick(false, now.Add(200*time.Millisecond))
	m.tick(true, now.Add(300*time.Millisecond))
	m.tick(true, now.Add(1799*time.Millisecond))
	if starts != 1 || m.candidate != nil {
		t.Fatal("later idle bypassed the 1.5s delay")
	}
	m.tick(true, now.Add(1800*time.Millisecond))
	if starts != 2 || m.candidate == nil {
		t.Fatal("later idle did not start after the full delay")
	}
}

func TestEditorWarmImmediateFirstAttemptStillHonorsGuards(t *testing.T) {
	for _, guard := range []string{"disabled", "active", "closed", "failures"} {
		t.Run(guard, func(t *testing.T) {
			starts := 0
			m := &editorWarmManager{start: func() (*editorWarmProcess, error) { starts++; return nil, errors.New("must be guarded") }}
			switch guard {
			case "disabled":
				t.Setenv("CLIPREC_DISABLE_EDITOR_WARM", "1")
			case "active":
				m.active = 1
			case "closed":
				m.closed = true
			case "failures":
				m.failures = 2
			}
			m.tick(true, time.Now())
			if starts != 0 || m.everAttempted {
				t.Fatal("first-attempt shortcut bypassed a guard")
			}
		})
	}
}

func TestEditorWarmFirstUseProductionEntryWiring(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "windows_windows.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	launcherTick, selectionPause := false, false
	for _, declaration := range file.Decls {
		function, ok := declaration.(*ast.FuncDecl)
		if !ok || function.Name.Name != "showLauncher" && function.Name.Name != "beginSelection" {
			continue
		}
		ast.Inspect(function.Body, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			if name, ok := call.Fun.(*ast.Ident); ok && function.Name.Name == "showLauncher" && name.Name == "updateEditorWarmIdle" {
				launcherTick = true
			}
			if selector, ok := call.Fun.(*ast.SelectorExpr); ok && function.Name.Name == "beginSelection" && selector.Sel.Name == "pause" && len(call.Args) == 1 {
				object, objectOK := selector.X.(*ast.Ident)
				argument, argumentOK := call.Args[0].(*ast.Ident)
				selectionPause = objectOK && argumentOK && object.Name == "warmEditors" && argument.Name == "false"
			}
			return true
		})
	}
	if !launcherTick || !selectionPause {
		t.Fatal("production launcher/selection entries bypass first-use scheduling", launcherTick, selectionPause)
	}
}
