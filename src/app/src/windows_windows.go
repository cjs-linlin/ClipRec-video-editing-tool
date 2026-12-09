//go:build windows

package main

import (
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

const (
	WS_POPUP               = 0x80000000
	WS_VISIBLE             = 0x10000000
	WS_OVERLAPPEDWINDOW    = 0x00CF0000
	WS_EX_TOPMOST          = 0x00000008
	WS_EX_TOOLWINDOW       = 0x00000080
	WS_EX_TRANSPARENT      = 0x00000020
	WS_EX_LAYERED          = 0x00080000
	WM_DESTROY             = 0x0002
	WM_PAINT               = 0x000F
	WM_CLOSE               = 0x0010
	WM_LBUTTONDOWN         = 0x0201
	WM_LBUTTONUP           = 0x0202
	WM_RBUTTONUP           = 0x0205
	WM_MOUSEMOVE           = 0x0200
	WM_CAPTURECHANGED      = 0x0215
	WM_TIMER               = 0x0113
	WM_HOTKEY              = 0x0312
	WM_APP                 = 0x8000
	WM_KEYDOWN             = 0x0100
	WM_SETCURSOR           = 0x0020
	MOD_ALT                = 0x0001
	MOD_CONTROL            = 0x0002
	MOD_SHIFT              = 0x0004
	SW_SHOW                = 5
	SW_HIDE                = 0
	SW_SHOWNORMAL          = 1
	HWND_TOPMOST           = ^uintptr(0)
	SM_XVIRTUALSCREEN      = 76
	SM_YVIRTUALSCREEN      = 77
	SM_CXVIRTUALSCREEN     = 78
	SM_CYVIRTUALSCREEN     = 79
	LWA_ALPHA              = 0x2
	WDA_EXCLUDEFROMCAPTURE = 0x11
	NIM_ADD                = 0
	NIM_DELETE             = 2
	NIF_MESSAGE            = 1
	NIF_ICON               = 2
	NIF_TIP                = 4
	WM_TRAY                = WM_APP + 1
	WM_OPEN                = WM_APP + 2
	WM_SELECT              = WM_APP + 3
	WM_FINISHED            = WM_APP + 4
	WM_CAPTURE_STARTED     = WM_APP + 5
	WM_EDITOR_READY        = WM_APP + 6
	WM_CANCEL_SELECTION    = WM_APP + 7
	WM_LAUNCH              = WM_APP + 8
	CF_HDROP               = 15
	GMEM_MOVEABLE          = 2
)

var (
	user32                      = syscall.NewLazyDLL("user32.dll")
	gdi32                       = syscall.NewLazyDLL("gdi32.dll")
	kernel32                    = syscall.NewLazyDLL("kernel32.dll")
	shell32                     = syscall.NewLazyDLL("shell32.dll")
	pRegisterClassEx            = user32.NewProc("RegisterClassExW")
	pCreateWindowEx             = user32.NewProc("CreateWindowExW")
	pDefWindowProc              = user32.NewProc("DefWindowProcW")
	pDestroyWindow              = user32.NewProc("DestroyWindow")
	pShowWindow                 = user32.NewProc("ShowWindow")
	pUpdateWindow               = user32.NewProc("UpdateWindow")
	pSetWindowPos               = user32.NewProc("SetWindowPos")
	pGetMessage                 = user32.NewProc("GetMessageW")
	pTranslateMessage           = user32.NewProc("TranslateMessage")
	pDispatchMessage            = user32.NewProc("DispatchMessageW")
	pPostMessage                = user32.NewProc("PostMessageW")
	pPostQuitMessage            = user32.NewProc("PostQuitMessage")
	pGetModuleHandle            = kernel32.NewProc("GetModuleHandleW")
	pInvalidateRect             = user32.NewProc("InvalidateRect")
	pBeginPaint                 = user32.NewProc("BeginPaint")
	pEndPaint                   = user32.NewProc("EndPaint")
	pFillRect                   = user32.NewProc("FillRect")
	pSetCapture                 = user32.NewProc("SetCapture")
	pReleaseCapture             = user32.NewProc("ReleaseCapture")
	pGetSystemMetrics           = user32.NewProc("GetSystemMetrics")
	pDpiAwareness               = user32.NewProc("SetProcessDpiAwarenessContext")
	pDpiAwareFallback           = user32.NewProc("SetProcessDPIAware")
	pSetLayeredWindowAttributes = user32.NewProc("SetLayeredWindowAttributes")
	pSetWindowDisplayAffinity   = user32.NewProc("SetWindowDisplayAffinity")
	pCreateSolidBrush           = gdi32.NewProc("CreateSolidBrush")
	pDeleteObject               = gdi32.NewProc("DeleteObject")
	pCreatePen                  = gdi32.NewProc("CreatePen")
	pSelectObject               = gdi32.NewProc("SelectObject")
	pRectangle                  = gdi32.NewProc("Rectangle")
	pSetTextColor               = gdi32.NewProc("SetTextColor")
	pSetBkMode                  = gdi32.NewProc("SetBkMode")
	pTextOut                    = gdi32.NewProc("TextOutW")
	pRegisterHotkey             = user32.NewProc("RegisterHotKey")
	pUnregisterHotkey           = user32.NewProc("UnregisterHotKey")
	pLoadIcon                   = user32.NewProc("LoadIconW")
	pLoadImage                  = user32.NewProc("LoadImageW")
	pDestroyIcon                = user32.NewProc("DestroyIcon")
	pLoadCursor                 = user32.NewProc("LoadCursorW")
	pSetCursor                  = user32.NewProc("SetCursor")
	pSetTimer                   = user32.NewProc("SetTimer")
	pKillTimer                  = user32.NewProc("KillTimer")
	pMessageBox                 = user32.NewProc("MessageBoxW")
	pShellNotifyIcon            = shell32.NewProc("Shell_NotifyIconW")
	pShellExecute               = shell32.NewProc("ShellExecuteW")
	pCreatePopupMenu            = user32.NewProc("CreatePopupMenu")
	pAppendMenu                 = user32.NewProc("AppendMenuW")
	pTrackPopupMenu             = user32.NewProc("TrackPopupMenu")
	pDestroyMenu                = user32.NewProc("DestroyMenu")
	pGetCursorPos               = user32.NewProc("GetCursorPos")
	pMoveWindow                 = user32.NewProc("MoveWindow")
	pBeginDeferWindowPos        = user32.NewProc("BeginDeferWindowPos")
	pDeferWindowPos             = user32.NewProc("DeferWindowPos")
	pEndDeferWindowPos          = user32.NewProc("EndDeferWindowPos")
	pSetForegroundWindow        = user32.NewProc("SetForegroundWindow")
	pSetFocus                   = user32.NewProc("SetFocus")
	pGlobalAlloc                = kernel32.NewProc("GlobalAlloc")
	pGlobalLock                 = kernel32.NewProc("GlobalLock")
	pGlobalUnlock               = kernel32.NewProc("GlobalUnlock")
	pGlobalFree                 = kernel32.NewProc("GlobalFree")
	pOpenClipboard              = user32.NewProc("OpenClipboard")
	pEmptyClipboard             = user32.NewProc("EmptyClipboard")
	pSetClipboardData           = user32.NewProc("SetClipboardData")
	pCloseClipboard             = user32.NewProc("CloseClipboard")
	pCreateMutex                = kernel32.NewProc("CreateMutexW")
	pGetLastError               = kernel32.NewProc("GetLastError")
	pFindWindow                 = user32.NewProc("FindWindowW")
	pSetWindowsHookEx           = user32.NewProc("SetWindowsHookExW")
	pCallNextHookEx             = user32.NewProc("CallNextHookEx")
	pUnhookWindowsHookEx        = user32.NewProc("UnhookWindowsHookEx")
)

type winPoint struct{ X, Y int32 }
type winRect struct{ Left, Top, Right, Bottom int32 }
type wndClass struct {
	CbSize, Style                      uint32
	WndProc                            uintptr
	ClsExtra, WndExtra                 int32
	Instance, Icon, Cursor, Background uintptr
	MenuName, ClassName                *uint16
	IconSm                             uintptr
}
type winMSG struct {
	Hwnd           uintptr
	Message        uint32
	WParam, LParam uintptr
	Time           uint32
	Pt             winPoint
	LPrivate       uint32
}
type paintStruct struct {
	Hdc                uintptr
	Erase              int32
	Paint              winRect
	Restore, IncUpdate int32
	Reserved           [32]byte
}
type notifyData struct {
	CbSize              uint32
	Hwnd                uintptr
	ID, Flags, Callback uint32
	Icon                uintptr
	Tip                 [128]uint16
	State, StateMask    uint32
	Info                [256]uint16
	Timeout             uint32
	InfoTitle           [64]uint16
	InfoFlags           uint32
	Guid                [16]byte
	BalloonIcon         uintptr
}

var hostWnd uintptr
var overWnd uintptr
var barWnd uintptr
var frameWnds []uintptr
var visualFrameWnds []uintptr
var vsx, vsy, vsw, vsh int
var selecting bool
var launcherVisible bool
var dragStart, dragEnd winPoint
var selected PointRect
var captureZoom *recordingZoomCapture // UI-owned reference; pointed state is synchronized.
var captureStopping bool
var captureStarting bool
var captureStopRequested bool
var captureLaunchAt, captureStopAt time.Time
var startedAt time.Time
var overlayClass = *syscall.StringToUTF16Ptr("ClipRecOverlayV02")
var hostClass = *syscall.StringToUTF16Ptr("ClipRecHostV02")
var mainClassName = syscall.StringToUTF16Ptr("ClipRecV02")
var trayData notifyData
var trayIcon uintptr
var resizeEdge int = -1
var resizeOffset int
var spaceDown, aDown bool

// Observe the chord without suppressing either key in the foreground app.
func keyboardHook(code int, wparam, lparam uintptr) uintptr {
	if code >= 0 {
		key := *(*uint32)(unsafe.Pointer(lparam))
		down := wparam == 0x100 || wparam == 0x104
		up := wparam == 0x101 || wparam == 0x105
		if key == 0x71 && drainRecordingF2(key, down, up, (*observedKeyboardInput)(unsafe.Pointer(lparam)).Flags) {
			return 1
		}
		if recordingToolKey(key, down, up) {
			return 1
		}
		if key == 0x1b && down && hostWnd != 0 && (overWnd != 0 || barWnd != 0) {
			call(pPostMessage, hostWnd, WM_CANCEL_SELECTION, 0, 0)
		}
		if key == 0x20 {
			if down {
				spaceDown = true
			}
			if up {
				spaceDown = false
			}
		} else if key == 'A' {
			if down && !aDown && spaceDown {
				call(pPostMessage, hostWnd, WM_SELECT, 0, 0)
			}
			if down {
				aDown = true
			}
			if up {
				aDown = false
			}
		}
	}
	return call(pCallNextHookEx, 0, uintptr(code), wparam, lparam)
}

func utf(s string) *uint16       { return syscall.StringToUTF16Ptr(s) }
func rgb(r, g, b uint32) uintptr { return uintptr(r | (g << 8) | (b << 16)) }

//go:uintptrescapes
func call(p *syscall.LazyProc, args ...uintptr) uintptr { r, _, _ := p.Call(args...); return r }
func sysMetric(id int) int                              { return int(int32(call(pGetSystemMetrics, uintptr(id)))) }
func msgbox(s string) {
	call(pMessageBox, hostWnd, uintptr(unsafe.Pointer(utf(s))), uintptr(unsafe.Pointer(utf("ClipRec"))), 0x40)
}
func createWnd(class string, ex, style uint32, x, y, w, h int, parent uintptr) uintptr {
	return call(pCreateWindowEx, uintptr(ex), uintptr(unsafe.Pointer(utf(class))), uintptr(unsafe.Pointer(utf("ClipRec"))), uintptr(style), uintptr(x), uintptr(y), uintptr(w), uintptr(h), parent, 0, call(pGetModuleHandle, 0), 0)
}
func registerWndClass(class string, callback uintptr) {
	inst := call(pGetModuleHandle, 0)
	cls := wndClass{CbSize: uint32(unsafe.Sizeof(wndClass{})), WndProc: callback, Instance: inst, ClassName: utf(class), Cursor: call(pLoadCursor, 0, 32512)}
	if call(pRegisterClassEx, uintptr(unsafe.Pointer(&cls))) == 0 {
		panic("Cannot register window class " + class)
	}
}
func main() {
	if len(os.Args) >= 2 && os.Args[1] == "--recording-preview-guard" {
		runRecordingPreviewGuard(os.Args[2:])
		return
	}
	if foundationProbeOnly == "1" && (len(os.Args) < 2 || os.Args[1] != "--foundation-probe") {
		fmt.Fprintln(os.Stderr, "Stage 2 diagnostic only. Use Start-G3-Stage2.cmd.")
		return
	}
	if len(os.Args) >= 2 && os.Args[1] == "--foundation-probe" {
		if len(os.Args) != 3 {
			fmt.Fprintln(os.Stderr, "usage: --foundation-probe config.json")
			os.Exit(1)
		}
		if err := runRecordingFoundationProbe(os.Args[2]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) >= 2 && os.Args[1] == "--zoom-model" {
		if len(os.Args) != 3 {
			fmt.Fprintln(os.Stderr, "usage: --zoom-model job.json")
			os.Exit(1)
		}
		if err := runZoomModelJob(os.Args[2]); err != nil {
			_ = os.WriteFile(os.Args[2]+".error.txt", []byte(err.Error()), 0644)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) == 5 && os.Args[1] == "--cursor-guard" {
		runCursorGuard(os.Args[2:])
		return
	}
	// Native offline rendering child: separate process, no hidden HTTP server or browser.
	if len(os.Args) >= 2 && os.Args[1] == "--audio-prepare" {
		if len(os.Args) != 3 {
			fmt.Fprintln(os.Stderr, "usage: --audio-prepare job.json")
			os.Exit(1)
		}
		if err := runAudioPrepareCLI(os.Args[2], os.Stdin); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) >= 3 && (os.Args[1] == "--render" || os.Args[1] == "--wave") {
		var err error
		if os.Args[1] == "--wave" {
			err = waveJob(os.Args[2])
		} else {
			err = renderJob(os.Args[2])
		}
		if err != nil {
			_ = os.WriteFile(os.Args[2]+".error.txt", []byte(err.Error()), 0644)
			os.Exit(1)
		}
		os.Exit(0)
	}
	runtime.LockOSThread()
	defer closeCursorGuardHandles()
	defer cleanupRecordingTools()
	defer stopRecordingClickFeedback()
	if err := configureRecordingManualBuild(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return
	}
	if call(pDpiAwareness, ^uintptr(3)) == 0 {
		call(pDpiAwareFallback)
	}
	logFile, _ := os.OpenFile(filepath.Join(os.TempDir(), "ClipRec.log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if logFile != nil {
		defer logFile.Close()
		log.SetOutput(logFile)
	}
	var err error
	app, err = newRecordingDesktopApp()
	if err != nil {
		msgbox(err.Error())
		return
	}
	mutex, _, mutexErr := pCreateMutex.Call(0, 0, uintptr(unsafe.Pointer(utf("Local\\ClipRec-V02-Desktop"))))
	if mutex == 0 {
		msgbox(recordingNativeError("创建录制单实例", mutexErr).Error())
		return
	}
	defer call(kernel32.NewProc("CloseHandle"), mutex)
	if mutexErr == syscall.Errno(183) {
		if os.Getenv("CLIPREC_MANUAL_ROOT") != "" {
			msgbox("已有 ClipRec 正在运行。请先从托盘退出它，再启动本手测包。")
			return
		}
		existing := call(pFindWindow, uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr("ClipRecHostV02"))), 0)
		if existing != 0 {
			call(pPostMessage, existing, WM_LAUNCH, 0, 0)
		}
		return
	}
	registerWndClass("ClipRecHostV02", syscall.NewCallback(wndProc))
	defer warmEditors.close()
	registerWndClass("ClipRecOverlayV02", syscall.NewCallback(wndProc))
	hostWnd = createWnd("ClipRecHostV02", 0, WS_OVERLAPPEDWINDOW, -1000, -1000, 10, 10, 0)
	if hostWnd == 0 {
		msgbox("无法创建窗口")
		return
	}
	call(pSetTimer, hostWnd, editorWarmTimer, 1000, 0)
	vsx = sysMetric(SM_XVIRTUALSCREEN)
	vsy = sysMetric(SM_YVIRTUALSCREEN)
	vsw = sysMetric(SM_CXVIRTUALSCREEN)
	vsh = sysMetric(SM_CYVIRTUALSCREEN)
	if vsw <= 0 || vsh <= 0 {
		vsx = 0
		vsy = 0
		vsw = sysMetric(0)
		vsh = sysMetric(1)
	}
	addTray()
	hook := call(pSetWindowsHookEx, 13, syscall.NewCallback(keyboardHook), call(pGetModuleHandle, 0), 0)
	if hook == 0 {
		msgbox("空格+A 快捷键启动失败；请点击托盘图标启动。")
	}
	if call(pRegisterHotkey, hostWnd, 2, MOD_CONTROL|MOD_ALT, 'S') == 0 {
		log.Print("Ctrl+Alt+S hotkey unavailable")
	}
	if len(os.Args) > 2 && os.Args[1] == "--demo" {
		input, _ := filepath.Abs(os.Args[2])
		if _, e := os.Stat(input); e == nil {
			app.mu.Lock()
			app.currentVideo = input
			app.mu.Unlock()
			call(pPostMessage, hostWnd, WM_OPEN, 0, 0)
		} else {
			msgbox("未找到演示视频：" + input)
		}
	} else {
		call(pPostMessage, hostWnd, WM_LAUNCH, 0, 0)
	}
	var msg winMSG
	for {
		res := int32(call(pGetMessage, uintptr(unsafe.Pointer(&msg)), 0, 0, 0))
		if res <= 0 {
			break
		}
		call(pTranslateMessage, uintptr(unsafe.Pointer(&msg)))
		call(pDispatchMessage, uintptr(unsafe.Pointer(&msg)))
	}
	removeTray()
	if hook != 0 {
		call(pUnhookWindowsHookEx, hook)
	}
	call(pUnregisterHotkey, hostWnd, 2)
}
func wndProc(hwnd uintptr, message uint32, wparam, lparam uintptr) uintptr {
	if closingForClickFeedback && (message == WM_SELECT || message == WM_OPEN || message == WM_LAUNCH || (message == WM_HOTKEY && wparam == 1)) {
		return 0
	}
	switch message {
	case WM_CLICK_FEEDBACK_DONE:
		finishRecordingClickFeedback(uint64(wparam))
		return 0
	case 0x0047: // WM_WINDOWPOSCHANGED: publish an immutable toolbar exclusion.
		if hwnd == barWnd && currentClickFeedback != nil {
			currentClickFeedback.policy.Store(policyPointer(currentClickPolicy(currentClickFeedback.policy.Load().Region)))
		}
	case WM_RECORD_TOOLS:
		refreshRecordingTools()
		return 0
	case WM_CURSOR_GUARD_EXIT:
		handleCursorGuardExit(wparam)
		return 0
	case WM_CURSOR_GUARD_READY:
		finishCursorGuardPreparation()
		return 0
	case 0x0021: // WM_MOUSEACTIVATE: toolbar clicks must not steal app focus.
		if hwnd == barWnd && !launcherVisible {
			return 3
		}
	case WM_LAUNCH:
		app.mu.RLock()
		busy := app.recording
		app.mu.RUnlock()
		if !busy && !captureStopping {
			showLauncher()
		}
		return 0
	case WM_SETCURSOR:
		for i, frame := range frameWnds {
			if hwnd == frame {
				app.mu.RLock()
				recording := app.recording
				app.mu.RUnlock()
				if !recording {
					cursor := uintptr(32645) // IDC_SIZENS
					if i >= 2 {
						cursor = 32644
					} // IDC_SIZEWE
					call(pSetCursor, call(pLoadCursor, 0, cursor))
					return 1
				}
			}
		}
	case WM_SELECT:
		if app != nil {
			app.mu.RLock()
			rec := app.recording
			app.mu.RUnlock()
			if !rec && !captureStopping {
				beginSelection()
			}
		}
		return 0
	case WM_OPEN:
		if !captureStopping {
			openEditor()
		}
		return 0
	case WM_CANCEL_SELECTION:
		if recordTools.active && toolbarState.placing {
			toolbarState.cancelPlacement()
			refreshRecordingTools()
			return 0
		}
		app.mu.RLock()
		recording := app.recording
		app.mu.RUnlock()
		if !recording && !captureStopping {
			clearOverlay()
		}
		return 0
	case WM_CAPTURE_STARTED:
		updateCaptureSessionUI()
		return 0
	case WM_FINISHED:
		finishCaptureSessionUI()
		return 0
	case WM_EDITOR_READY:
		if !captureStopAt.IsZero() {
			log.Printf("timing: stop to editor handoff %d ms", time.Since(captureStopAt).Milliseconds())
			captureStopAt = time.Time{}
		}
		captureStopping = false
		clearOverlay()
		return 0
	case WM_HOTKEY:
		if wparam == 1 {
			if app != nil {
				app.mu.RLock()
				rec := app.recording
				app.mu.RUnlock()
				if !rec && !captureStopping {
					beginSelection()
				}
			}
		}
		if wparam == 2 {
			stopCapture()
		}
		return 0
	case WM_TRAY:
		switch uint32(lparam) & 0xffff {
		case WM_LBUTTONUP:
			call(pPostMessage, hostWnd, WM_SELECT, 0, 0)
		case WM_RBUTTONUP:
			showTrayMenu()
		}
		return 0
	case WM_LBUTTONDOWN:
		for i, f := range frameWnds {
			if hwnd == f {
				app.mu.RLock()
				recording := app.recording
				app.mu.RUnlock()
				if !recording {
					resizeEdge = i
					var p winPoint
					call(pGetCursorPos, uintptr(unsafe.Pointer(&p)))
					switch i {
					case 0:
						resizeOffset = int(p.Y) - selected.Y
					case 1:
						resizeOffset = int(p.Y) - (selected.Y + selected.H)
					case 2:
						resizeOffset = int(p.X) - selected.X
					case 3:
						resizeOffset = int(p.X) - (selected.X + selected.W)
					}
					call(pSetCapture, hwnd)
				}
				return 0
			}
		}
		if hwnd == overWnd {
			selecting = true
			dragStart = winPoint{int32(int16(lparam & 0xffff)), int32(int16((lparam >> 16) & 0xffff))}
			dragEnd = dragStart
			call(pSetCapture, hwnd)
			call(pInvalidateRect, hwnd, 0, 1)
			return 0
		}
		return 0
	case WM_MOUSEMOVE:
		if resizeEdge >= 0 && isFrame(hwnd) {
			var p winPoint
			if call(pGetCursorPos, uintptr(unsafe.Pointer(&p))) != 0 {
				r := selected
				right, bottom := r.X+r.W, r.Y+r.H
				switch resizeEdge {
				case 0:
					r.Y = maxInt(vsy, minInt(int(p.Y)-resizeOffset, bottom-120))
					r.H = bottom - r.Y
				case 1:
					r.H = maxInt(120, minInt(int(p.Y)-resizeOffset, vsy+vsh)-r.Y)
				case 2:
					r.X = maxInt(vsx, minInt(int(p.X)-resizeOffset, right-180))
					r.W = right - r.X
				case 3:
					r.W = maxInt(180, minInt(int(p.X)-resizeOffset, vsx+vsw)-r.X)
				}
				r.W &^= 1
				r.H &^= 1
				selected = r
				moveFrame()
				moveBar(false)
			}
			return 0
		}
		if hwnd == overWnd && selecting {
			oldEnd := dragEnd
			dragEnd = winPoint{int32(int16(lparam & 0xffff)), int32(int16((lparam >> 16) & 0xffff))}
			invalidateSelection(hwnd, dragStart, oldEnd)
			invalidateSelection(hwnd, dragStart, dragEnd)
		}
		return 0
	case WM_LBUTTONUP:
		if resizeEdge >= 0 && isFrame(hwnd) {
			resizeEdge = -1
			call(pReleaseCapture)
			createBar(false)
			return 0
		}
		if hwnd == overWnd && selecting {
			selecting = false
			call(pReleaseCapture)
			dragEnd = winPoint{int32(int16(lparam & 0xffff)), int32(int16((lparam >> 16) & 0xffff))}
			x0, y0, x1, y1 := int(dragStart.X), int(dragStart.Y), int(dragEnd.X), int(dragEnd.Y)
			if x0 > x1 {
				x0, x1 = x1, x0
			}
			if y0 > y1 {
				y0, y1 = y1, y0
			}
			x0 = maxInt(0, x0)
			y0 = maxInt(0, y0)
			x1 = minInt(vsw, x1)
			y1 = minInt(vsh, y1)
			if x1-x0 >= 180 && y1-y0 >= 120 {
				selected = PointRect{X: vsx + x0, Y: vsy + y0, W: (x1 - x0) &^ 1, H: (y1 - y0) &^ 1}
				clearOverlay()
				showReady()
			} else {
				showLauncher()
			}
			return 0
		}
		if hwnd == barWnd {
			x := int(int16(lparam & 0xffff))
			y := int(int16((lparam >> 16) & 0xffff))
			if launcherVisible {
				if x < 265 {
					beginSelection()
				} else {
					clearOverlay()
				}
				return 0
			}
			app.mu.RLock()
			recording := app.recording
			app.mu.RUnlock()
			action := toolbarHit(recording || captureStopping, x, y)
			if captureStopping {
				action = editorWaitHit(editorWaitCurrentView(), x, y)
			}
			switch action {
			case toolStart:
				startCapture()
			case toolCancel:
				clearOverlay()
			case toolStop:
				stopCapture()
			case toolPause:
				pauseCapture()
			case toolDiscard:
				cancelCapture()
			case toolMouse, toolAnnotate, toolFrame:
				if !recordingCapturePaused() && !recordingCaptureBusy() {
					recordingToolbarAction(action)
				}
			}
			return 0
		}
	case WM_RBUTTONUP:
		if hwnd == overWnd {
			showLauncher()
			return 0
		}
	case WM_KEYDOWN:
		if wparam == 27 && (hwnd == overWnd || hwnd == barWnd || isFrame(hwnd)) {
			call(pPostMessage, hostWnd, WM_CANCEL_SELECTION, 0, 0)
			return 0
		}
	case WM_CAPTURECHANGED:
		if hwnd == overWnd && selecting {
			selecting = false
			call(pInvalidateRect, hwnd, 0, 0)
		}
		if resizeEdge >= 0 && isFrame(hwnd) {
			resizeEdge = -1
			createBar(false)
		}
		return 0
	case WM_TIMER:
		if hwnd == hostWnd && wparam == editorWarmTimer {
			updateEditorWarmIdle()
			return 0
		}
		if hwnd == hostWnd && wparam == recordingAnnotationTimer {
			animateRecordingAnnotations(time.Now())
			return 0
		}
		if hwnd == hostWnd && wparam == clickCloseTimer {
			if currentClickFeedback != nil {
				finishRecordingClickFeedback(currentClickFeedback.id)
			}
			if closingForClickFeedback && clickFeedbackIdle() && !recordingZoomPending() {
				call(pKillTimer, hostWnd, clickCloseTimer)
				call(pDestroyWindow, hostWnd)
			}
			return 0
		}
		if hwnd == hostWnd && wparam == cursorRecoveryTimer {
			pumpCursorRecovery()
			return 0
		}
		if hwnd == barWnd {
			call(pInvalidateRect, hwnd, 0, 0)
		}
		return 0
	case 0x0014: // WM_ERASEBKGND: the toolbar owns its complete buffered frame.
		if hwnd == barWnd {
			return 1
		}
	case WM_PAINT:
		if hwnd == overWnd || hwnd == barWnd || isFrame(hwnd) {
			paint(hwnd)
			return 0
		}
	case WM_CLOSE:
		if hwnd == hostWnd {
			warmEditors.close()
			closingForClickFeedback = true
			if app != nil {
				app.mu.RLock()
				rec := app.recording
				app.mu.RUnlock()
				if rec {
					stopCapture()
				}
			}
			stopRecordingClickFeedback()
			if !clickFeedbackIdle() || recordingZoomPending() {
				call(pSetTimer, hostWnd, clickCloseTimer, 50, 0)
				return 0
			}
			call(pDestroyWindow, hwnd)
		} else {
			app.mu.RLock()
			recording := app.recording
			app.mu.RUnlock()
			if recording {
				stopCapture()
			} else {
				clearOverlay()
			}
		}
		return 0
	case WM_DESTROY:
		if hwnd == hostWnd {
			warmEditors.close()
			stopRecordingClickFeedback()
			cleanupRecordingTools()
			if captureSession != nil && captureSession.pending() {
				captureSession.cancel()
			}
			call(pPostQuitMessage, 0)
		}
		return 0
	}
	return call(pDefWindowProc, hwnd, uintptr(message), wparam, lparam)
}
func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// Repaint just the moving outline and its label, instead of the entire desktop.
func invalidateSelection(hwnd uintptr, start, end winPoint) {
	x0, y0, x1, y1 := int(start.X), int(start.Y), int(end.X), int(end.Y)
	if x0 > x1 {
		x0, x1 = x1, x0
	}
	if y0 > y1 {
		y0, y1 = y1, y0
	}
	const pad = 5
	regions := []winRect{
		{int32(x0 - pad), int32(y0 - pad), int32(x1 + pad), int32(y0 + pad)},
		{int32(x0 - pad), int32(y1 - pad), int32(x1 + pad), int32(y1 + pad)},
		{int32(x0 - pad), int32(y0 - pad), int32(x0 + pad), int32(y1 + pad)},
		{int32(x1 - pad), int32(y0 - pad), int32(x1 + pad), int32(y1 + pad)},
		{int32(x0), int32(maxInt(50, y0-22) - 3), int32(x0 + 240), int32(maxInt(50, y0-22) + 24)},
	}
	for i := range regions {
		call(pInvalidateRect, hwnd, uintptr(unsafe.Pointer(&regions[i])), 0)
	}
}
func beginSelection() {
	if !warmEditors.pause(false) {
		return
	}
	clearOverlay()
	selecting = false
	overWnd = createWnd("ClipRecOverlayV02", WS_EX_TOPMOST|WS_EX_TOOLWINDOW|WS_EX_LAYERED, WS_POPUP|WS_VISIBLE, vsx, vsy, vsw, vsh, 0)
	if overWnd == 0 {
		msgbox("无法进入框选模式")
		return
	}
	call(pSetLayeredWindowAttributes, overWnd, 0, 170, LWA_ALPHA)
	call(pSetWindowDisplayAffinity, overWnd, WDA_EXCLUDEFROMCAPTURE)
	call(pSetForegroundWindow, overWnd)
	call(pSetFocus, overWnd)
}
func clearOverlay() {
	cleanupRecordingTools()
	selecting = false
	launcherVisible = false
	resizeEdge = -1
	call(pReleaseCapture)
	if overWnd != 0 {
		call(pShowWindow, overWnd, SW_HIDE)
		if call(pDestroyWindow, overWnd) == 0 {
			log.Printf("failed to destroy selection overlay: %v", syscall.GetLastError())
		}
		overWnd = 0
	}
	if barWnd != 0 {
		call(pKillTimer, barWnd, 1)
		call(pDestroyWindow, barWnd)
		barWnd = 0
	}
	clearFrames()
}
func showLauncher() {
	clearOverlay()
	launcherVisible = true
	createBar(false)
	if barWnd != 0 {
		call(pSetForegroundWindow, barWnd)
		call(pSetFocus, barWnd)
	}
	updateEditorWarmIdle()
}
func clearFrames() {
	for _, h := range frameWnds {
		call(pDestroyWindow, h)
	}
	frameWnds = nil
	for _, h := range visualFrameWnds {
		call(pDestroyWindow, h)
	}
	visualFrameWnds = nil
}
func isFrame(hwnd uintptr) bool {
	for _, f := range frameWnds {
		if f == hwnd {
			return true
		}
	}
	for _, f := range visualFrameWnds {
		if f == hwnd {
			return true
		}
	}
	return false
}
func showFrame() {
	r := selected
	c := 22
	rects := []PointRect{{r.X - c, r.Y - c, r.W + 2*c, 2 * c}, {r.X - c, r.Y + r.H - c, r.W + 2*c, 2 * c}, {r.X - c, r.Y + c, 2 * c, maxInt(1, r.H-2*c)}, {r.X + r.W - c, r.Y + c, 2 * c, maxInt(1, r.H-2*c)}}
	app.mu.RLock()
	recording := app.recording
	app.mu.RUnlock()
	if !recording {
		for _, rc := range rects {
			h := createWnd("ClipRecOverlayV02", WS_EX_TOPMOST|WS_EX_TOOLWINDOW|WS_EX_LAYERED, WS_POPUP|WS_VISIBLE, rc.X, rc.Y, rc.W, rc.H, 0)
			if h != 0 {
				frameWnds = append(frameWnds, h)
				call(pSetLayeredWindowAttributes, h, 0, 1, LWA_ALPHA)
				call(pSetWindowDisplayAffinity, h, WDA_EXCLUDEFROMCAPTURE)
			}
		}
	}
	c = 3
	rects = []PointRect{{r.X - c, r.Y - c, r.W + 2*c, c}, {r.X - c, r.Y + r.H, r.W + 2*c, c}, {r.X - c, r.Y, c, r.H}, {r.X + r.W, r.Y, c, r.H}}
	for _, rc := range rects {
		h := createWnd("ClipRecOverlayV02", WS_EX_TOPMOST|WS_EX_TOOLWINDOW|WS_EX_LAYERED|WS_EX_TRANSPARENT, WS_POPUP|WS_VISIBLE, rc.X, rc.Y, rc.W, rc.H, 0)
		if h != 0 {
			visualFrameWnds = append(visualFrameWnds, h)
			call(pSetLayeredWindowAttributes, h, 0, 255, LWA_ALPHA)
			call(pSetWindowDisplayAffinity, h, WDA_EXCLUDEFROMCAPTURE)
		}
	}
}
func moveFrame() {
	r := selected
	c := 22
	rects := []PointRect{{r.X - c, r.Y - c, r.W + 2*c, 2 * c}, {r.X - c, r.Y + r.H - c, r.W + 2*c, 2 * c}, {r.X - c, r.Y + c, 2 * c, maxInt(1, r.H-2*c)}, {r.X + r.W - c, r.Y + c, 2 * c, maxInt(1, r.H-2*c)}}
	windows := append([]uintptr(nil), frameWnds...)
	allRects := append([]PointRect(nil), rects[:len(frameWnds)]...)
	c = 3
	rects = []PointRect{{r.X - c, r.Y - c, r.W + 2*c, c}, {r.X - c, r.Y + r.H, r.W + 2*c, c}, {r.X - c, r.Y, c, r.H}, {r.X + r.W, r.Y, c, r.H}}
	windows = append(windows, visualFrameWnds...)
	allRects = append(allRects, rects[:len(visualFrameWnds)]...)
	batch := call(pBeginDeferWindowPos, uintptr(len(windows)))
	for i, h := range windows {
		if batch == 0 {
			break
		}
		rc := allRects[i]
		batch = call(pDeferWindowPos, batch, h, 0, uintptr(rc.X), uintptr(rc.Y), uintptr(rc.W), uintptr(rc.H), 0x0004|0x0010)
	}
	if batch != 0 && call(pEndDeferWindowPos, batch) != 0 {
		return
	}
	for i, h := range windows {
		rc := allRects[i]
		call(pMoveWindow, h, uintptr(rc.X), uintptr(rc.Y), uintptr(rc.W), uintptr(rc.H), 1)
	}
}
func showReady() {
	started := time.Now()
	createBar(false)
	if barWnd != 0 {
		call(pUpdateWindow, barWnd)
	}
	log.Printf("timing: selection to toolbar %d ms", time.Since(started).Milliseconds())
	showFrame()
	if barWnd != 0 {
		call(pSetWindowPos, barWnd, HWND_TOPMOST, 0, 0, 0, 0, 0x0001|0x0002|0x0010)
	}
}
func barRect(recording bool) (int, int, int, int, bool) {
	if launcherVisible {
		return vsx + maxInt(0, (vsw-360)/2), vsy + 24, 360, 54, true
	}
	width, _ := toolbarLayout(recording)
	height := toolbarHeight
	x := selected.X + selected.W/2 - width/2
	x = maxInt(vsx, minInt(x, vsx+vsw-width))
	y := selected.Y + selected.H + 12
	if y+height > vsy+vsh {
		y = selected.Y - height - 12
	}
	if y < vsy {
		// Full-height selections still need a reachable stop control. The bar
		// remains excluded from capture even when it has to sit inside the region.
		y = maxInt(vsy, minInt(selected.Y+12, vsy+vsh-height))
	}
	return x, y, width, height, true
}
func moveBar(recording bool) {
	if barWnd == 0 {
		return
	}
	x, y, w, h, ok := barRect(recording)
	if ok {
		call(pMoveWindow, barWnd, uintptr(x), uintptr(y), uintptr(w), uintptr(h), 0)
		shapeToolbar(barWnd, w, h)
	}
}
func createBar(recording bool) {
	toolbarMotion = readToolbarMotionPreference()
	x, y, width, height, ok := barRect(recording)
	if !ok {
		return
	}
	if barWnd != 0 {
		call(pKillTimer, barWnd, 1)
		moveBar(recording)
		call(pInvalidateRect, barWnd, 0, 0)
		if recording {
			refreshRecordingBar(false)
		}
		return
	}
	barWnd = createWnd("ClipRecOverlayV02", WS_EX_TOPMOST|WS_EX_TOOLWINDOW, WS_POPUP|WS_VISIBLE, x, y, width, height, 0)
	if barWnd != 0 {
		shapeToolbar(barWnd, width, height)
		call(pSetWindowDisplayAffinity, barWnd, WDA_EXCLUDEFROMCAPTURE)
		if recording {
			refreshRecordingBar(false)
		}
	}
}
func paint(hwnd uintptr) {
	var ps paintStruct
	hdc := call(pBeginPaint, hwnd, uintptr(unsafe.Pointer(&ps)))
	if hdc == 0 {
		return
	}
	defer call(pEndPaint, hwnd, uintptr(unsafe.Pointer(&ps)))
	if hwnd == overWnd {
		fill(hdc, winRect{0, 0, int32(vsw), int32(vsh)}, rgb(14, 23, 34))
		textAt(hdc, 28, 24, "拖动鼠标，框选要录制的区域   ·   Esc 或右键取消", rgb(255, 255, 255))
		if selecting {
			x0, y0, x1, y1 := dragStart.X, dragStart.Y, dragEnd.X, dragEnd.Y
			if x0 > x1 {
				x0, x1 = x1, x0
			}
			if y0 > y1 {
				y0, y1 = y1, y0
			}
			pen := call(pCreatePen, 0, 3, rgb(84, 213, 255))
			old := call(pSelectObject, hdc, pen)
			// NULL_BRUSH stock object 5, allows outlined selection.
			nullBrush := call(gdi32.NewProc("GetStockObject"), 5)
			oldBrush := call(pSelectObject, hdc, nullBrush)
			call(pRectangle, hdc, uintptr(x0), uintptr(y0), uintptr(x1), uintptr(y1))
			call(pSelectObject, hdc, oldBrush)
			call(pSelectObject, hdc, old)
			call(pDeleteObject, pen)
			textAt(hdc, int(x0)+6, maxInt(50, int(y0)-22), fmt.Sprintf("%d × %d", x1-x0, y1-y0), rgb(255, 255, 255))
		}
	} else if isFrame(hwnd) {
		// Frame is completely outside the captured rectangle.
		fill(hdc, winRect{0, 0, 10000, 10000}, rgb(51, 192, 242))
	} else if hwnd == barWnd {
		var rect winRect
		call(user32.NewProc("GetClientRect"), hwnd, uintptr(unsafe.Pointer(&rect)))
		paintToolbarBuffered(hdc, int(rect.Right-rect.Left), int(rect.Bottom-rect.Top), func(buffer uintptr) { paintRecordingBarContent(buffer) })
	}
}

func paintRecordingBarContent(hdc uintptr) {
	app.mu.RLock()
	recording := app.recording
	app.mu.RUnlock()
	if launcherVisible {
		fill(hdc, winRect{0, 0, 360, 54}, rgb(25, 34, 49))
		textAt(hdc, 18, 19, "ClipRec · 框选录制", rgb(220, 238, 255))
		textAt(hdc, 289, 19, "关闭", rgb(220, 230, 240))
	} else {
		paintRecordingToolbar(hdc, recording || captureStopping)
	}
}
func fill(hdc uintptr, r winRect, c uintptr) {
	b := call(pCreateSolidBrush, c)
	call(pFillRect, hdc, uintptr(unsafe.Pointer(&r)), b)
	call(pDeleteObject, b)
}
func textAt(hdc uintptr, x, y int, s string, color uintptr) {
	u := syscall.StringToUTF16(s)
	call(pSetBkMode, hdc, 1)
	call(pSetTextColor, hdc, color)
	call(pTextOut, hdc, uintptr(x), uintptr(y), uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)-1))
}

func openEditor() bool {
	if app == nil {
		return false
	}
	app.mu.RLock()
	video := app.currentVideo
	outDir := app.exports
	app.mu.RUnlock()
	if video == "" {
		msgbox("尚未录制视频。按 Space+A 重新框选录制区域。")
		return false
	}
	exe, err := os.Executable()
	if err != nil {
		msgbox("无法定位程序：" + err.Error())
		return false
	}
	script := filepath.Join(filepath.Dir(exe), "NativeEditor.ps1")
	if _, err := os.Stat(script); err != nil {
		msgbox("缺少本地剪辑窗口 NativeEditor.ps1，请重新解压完整安装包。")
		return false
	}
	args := []string{"-NoProfile", "-STA", "-ExecutionPolicy", "Bypass", "-WindowStyle", "Hidden", "-File", script, "-VideoPath", video, "-OutputDir", outDir, "-ClipRecExe", exe, "-EditorConfigPath", filepath.Join(filepath.Dir(app.recordings), "editor-settings.json")}
	readyPath := ""
	if captureStopping {
		if tmp, e := os.CreateTemp("", "cliprec-editor-ready-*.signal"); e == nil {
			readyPath = tmp.Name()
			tmp.Close()
			os.Remove(readyPath)
			args = append(args, "-ReadySignal", readyPath)
		}
	}
	logpath := filepath.Join(app.recordings, "last-editor.log")
	done, warmed := warmEditors.dispatch(editorWarmRequest{VideoPath: video, OutputDir: outDir, ClipRecExe: exe, ReadySignal: readyPath, EditorConfigPath: filepath.Join(filepath.Dir(app.recordings), "editor-settings.json")}, logpath)
	if !warmed {
		cmd := exec.Command("powershell.exe", args...)
		hideCommandWindow(cmd)
		f, _ := os.Create(logpath)
		if f != nil {
			cmd.Stdout, cmd.Stderr = f, f
		}
		if err := cmd.Start(); err != nil {
			if f != nil {
				f.Close()
			}
			msgbox("无法打开原生剪辑窗口：" + err.Error())
			if readyPath != "" {
				os.Remove(readyPath)
			}
			return false
		}
		coldDone := make(chan struct{})
		done = coldDone
		go func() {
			defer close(coldDone)
			if err := cmd.Wait(); err != nil {
				log.Printf("native editor exited: %v", err)
			}
			if f != nil {
				f.Close()
			}
		}()
		log.Print("timing: editor dispatch cold")
	}
	warmEditors.track(done)
	if captureStopping {
		go func() {
			defer func() {
				if readyPath != "" {
					os.Remove(readyPath)
				}
				call(pPostMessage, hostWnd, WM_EDITOR_READY, 0, 0)
			}()
			if readyPath == "" {
				select {
				case <-done:
				case <-time.After(time.Second):
				}
				return
			}
			ticker := time.NewTicker(100 * time.Millisecond)
			defer ticker.Stop()
			timeout := time.NewTimer(20 * time.Second)
			defer timeout.Stop()
			for {
				select {
				case <-done:
					return
				case <-timeout.C:
					return
				case <-ticker.C:
					if _, err := os.Stat(readyPath); err == nil {
						return
					}
				}
			}
		}()
	}
	return true
}
func shellOpen(target string) error {
	p := call(pShellExecute, 0, uintptr(unsafe.Pointer(utf("open"))), uintptr(unsafe.Pointer(utf(target))), 0, 0, SW_SHOWNORMAL)
	if p <= 32 {
		return fmt.Errorf("无法打开：%s", target)
	}
	return nil
}
func openNativeFolder(path string) error { return shellOpen(path) }
func hideCommandWindow(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.HideWindow = true
	cmd.SysProcAttr.CreationFlags |= 0x08000000 // CREATE_NO_WINDOW: do not allocate a console.
}

func audioConfigPath() string {
	return filepath.Join(filepath.Dir(app.recordings), "audio-settings.json")
}
func openAudioSettings() {
	app.ffmpeg = findProgram("ffmpeg")
	if app.ffmpeg == "" {
		msgbox("请先安装 FFmpeg。")
		return
	}
	exe, err := os.Executable()
	if err != nil {
		msgbox(err.Error())
		return
	}
	script := filepath.Join(filepath.Dir(exe), "AudioSettings.ps1")
	if _, err := os.Stat(script); err != nil {
		msgbox("缺少录音设置文件 AudioSettings.ps1。")
		return
	}
	cmd := exec.Command("powershell.exe", "-NoProfile", "-STA", "-ExecutionPolicy", "Bypass", "-WindowStyle", "Hidden", "-File", script, "-FFmpeg", app.ffmpeg, "-ConfigPath", audioConfigPath())
	hideCommandWindow(cmd)
	if err := cmd.Start(); err != nil {
		msgbox("无法打开录音设置：" + err.Error())
		return
	}
	go cmd.Wait()
}

func addTray() {
	exe, _ := os.Executable()
	iconPath := filepath.Join(filepath.Dir(exe), "ClipRec.ico")
	trayIcon = call(pLoadImage, 0, uintptr(unsafe.Pointer(utf(iconPath))), 1, 0, 0, 0x10|0x40)
	icon := trayIcon
	if icon == 0 {
		icon = call(pLoadIcon, 0, 32512)
	}
	trayData = notifyData{CbSize: uint32(unsafe.Sizeof(notifyData{})), Hwnd: hostWnd, ID: 1, Flags: NIF_MESSAGE | NIF_ICON | NIF_TIP, Callback: WM_TRAY, Icon: icon}
	tip := "ClipRec · Space+A 框选"
	if os.Getenv("CLIPREC_MANUAL_ROOT") != "" {
		tip = "ClipRec 手测版 · Space+A 框选"
	}
	copy(trayData.Tip[:], syscall.StringToUTF16(tip))
	call(pShellNotifyIcon, NIM_ADD, uintptr(unsafe.Pointer(&trayData)))
}
func removeTray() {
	call(pShellNotifyIcon, NIM_DELETE, uintptr(unsafe.Pointer(&trayData)))
	if trayIcon != 0 {
		call(pDestroyIcon, trayIcon)
		trayIcon = 0
	}
}
func showTrayMenu() {
	menu := call(pCreatePopupMenu)
	if menu == 0 {
		return
	}
	call(pAppendMenu, menu, 0, 101, uintptr(unsafe.Pointer(utf("开始框选  Space+A"))))
	call(pAppendMenu, menu, 0, 102, uintptr(unsafe.Pointer(utf("打开最近视频"))))
	call(pAppendMenu, menu, 0, 104, uintptr(unsafe.Pointer(utf("录音设置"))))
	call(pAppendMenu, menu, 0, 103, uintptr(unsafe.Pointer(utf("退出 ClipRec"))))
	var pt winPoint
	call(pGetCursorPos, uintptr(unsafe.Pointer(&pt)))
	call(pSetForegroundWindow, hostWnd)
	choice := call(pTrackPopupMenu, menu, 0x100|0x2, uintptr(pt.X), uintptr(pt.Y), 0, hostWnd, 0)
	call(pDestroyMenu, menu)
	switch choice {
	case 101:
		call(pPostMessage, hostWnd, WM_SELECT, 0, 0)
	case 102:
		call(pPostMessage, hostWnd, WM_OPEN, 0, 0)
	case 103:
		call(pPostMessage, hostWnd, WM_CLOSE, 0, 0)
	case 104:
		openAudioSettings()
	}
}
func copyFileToClipboard(filename string) error {
	// CF_HDROP + DROPFILES Unicode payload. The clipboard owns the global memory on success.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	abs, err := filepath.Abs(filename)
	if err != nil {
		return err
	}
	u := syscall.StringToUTF16(abs)
	u = append(u, 0) // double NUL terminator for DROPFILES
	size := 20 + len(u)*2
	block := call(pGlobalAlloc, GMEM_MOVEABLE, uintptr(size))
	if block == 0 {
		return fmt.Errorf("GlobalAlloc 失败")
	}
	p := call(pGlobalLock, block)
	if p == 0 {
		call(pGlobalFree, block)
		return fmt.Errorf("GlobalLock 失败")
	}
	b := unsafe.Slice((*byte)(unsafe.Pointer(p)), size)
	for i := range b {
		b[i] = 0
	}
	b[0] = 20
	b[16] = 1 // pFiles = 20, fWide=TRUE
	for i, v := range u {
		b[20+i*2] = byte(v)
		b[21+i*2] = byte(v >> 8)
	}
	call(pGlobalUnlock, block)
	opened := false
	for i := 0; i < 8; i++ {
		if call(pOpenClipboard, hostWnd) != 0 {
			opened = true
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !opened {
		call(pGlobalFree, block)
		return fmt.Errorf("剪贴板被其他程序占用")
	}
	defer call(pCloseClipboard)
	if call(pEmptyClipboard) == 0 {
		call(pGlobalFree, block)
		return fmt.Errorf("清空剪贴板失败")
	}
	if call(pSetClipboardData, CF_HDROP, block) == 0 {
		call(pGlobalFree, block)
		return fmt.Errorf("设置剪贴板失败")
	}
	return nil
}

var _ = strings.TrimSpace
