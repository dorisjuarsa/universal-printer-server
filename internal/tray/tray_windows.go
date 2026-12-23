//go:build windows

package tray

import (
	"fmt"
	"os/exec"
	"runtime"
	"sync"
	"syscall"
	"unsafe"
)

const (
	wmNull          = 0x0000
	wmDestroy       = 0x0002
	wmCommand       = 0x0111
	wmLButtonUp     = 0x0202
	wmLButtonDblClk = 0x0203
	wmRButtonUp     = 0x0205
	wmApp           = 0x8000
	wmTrayCallback  = wmApp + 1
	wmUpdateStatus  = wmApp + 2
	wmQuitTray      = wmApp + 3

	nimAdd    = 0x00000000
	nimModify = 0x00000001
	nimDelete = 0x00000002

	nifMessage = 0x00000001
	nifIcon    = 0x00000002
	nifTip     = 0x00000004

	mfString    = 0x00000000
	mfGrayed    = 0x00000001
	mfSeparator = 0x00000800

	tpmRightButton = 0x0002
	tpmBottomAlign = 0x0020

	mbYesNo        = 0x00000004
	mbIconQuestion = 0x00000020
	mbDefButton2   = 0x00000100
	idYes          = 6

	idiApplication = 32512

	menuIDOpenDashboard = 1001
	menuIDRestartBridge = 1002
	menuIDStatus        = 1003
	menuIDQuit          = 1004
)

var (
	modUser32               = syscall.NewLazyDLL("user32.dll")
	modShell32              = syscall.NewLazyDLL("shell32.dll")
	modKernel32Tray         = syscall.NewLazyDLL("kernel32.dll")
	procGetModuleHandleW    = modKernel32Tray.NewProc("GetModuleHandleW")
	procRegisterClassExW    = modUser32.NewProc("RegisterClassExW")
	procCreateWindowExW     = modUser32.NewProc("CreateWindowExW")
	procDestroyWindow       = modUser32.NewProc("DestroyWindow")
	procDefWindowProcW      = modUser32.NewProc("DefWindowProcW")
	procGetMessageW         = modUser32.NewProc("GetMessageW")
	procTranslateMessage    = modUser32.NewProc("TranslateMessage")
	procDispatchMessageW    = modUser32.NewProc("DispatchMessageW")
	procPostMessageW        = modUser32.NewProc("PostMessageW")
	procPostQuitMessage     = modUser32.NewProc("PostQuitMessage")
	procCreatePopupMenu     = modUser32.NewProc("CreatePopupMenu")
	procAppendMenuW         = modUser32.NewProc("AppendMenuW")
	procTrackPopupMenu      = modUser32.NewProc("TrackPopupMenu")
	procDestroyMenu         = modUser32.NewProc("DestroyMenu")
	procGetCursorPos        = modUser32.NewProc("GetCursorPos")
	procSetForegroundWindow = modUser32.NewProc("SetForegroundWindow")
	procMessageBoxW         = modUser32.NewProc("MessageBoxW")
	procLoadIconW           = modUser32.NewProc("LoadIconW")
	procCreateIconFromResEx = modUser32.NewProc("CreateIconFromResourceEx")
	procDestroyIcon         = modUser32.NewProc("DestroyIcon")
	procRegisterWindowMsgW  = modUser32.NewProc("RegisterWindowMessageW")
	procShellNotifyIconW    = modShell32.NewProc("Shell_NotifyIconW")
)

type wndClassExW struct {
	cbSize        uint32
	style         uint32
	lpfnWndProc   uintptr
	cbClsExtra    int32
	cbWndExtra    int32
	hInstance     uintptr
	hIcon         uintptr
	hCursor       uintptr
	hbrBackground uintptr
	lpszMenuName  *uint16
	lpszClassName *uint16
	hIconSm       uintptr
}

type winPoint struct {
	X int32
	Y int32
}

type winMsg struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      winPoint
}

type notifyIconDataW struct {
	cbSize           uint32
	hWnd             uintptr
	uID              uint32
	uFlags           uint32
	uCallbackMessage uint32
	hIcon            uintptr
	szTip            [128]uint16
	dwState          uint32
	dwStateMask      uint32
	szInfo           [256]uint16
	uVersion         uint32
	szInfoTitle      [64]uint16
	dwInfoFlags      uint32
	guidItem         [16]byte
	hBalloonIcon     uintptr
}

var (
	activeTrayMu sync.Mutex
	activeTray   *winTray
)

type winTray struct {
	cb               Callbacks
	mu               sync.RWMutex
	statusText       string
	hwnd             uintptr
	hIcon            uintptr
	customIcon       bool
	wmTaskbarCreated uint32
}

// New creates a native Windows System Tray controller (pure Go Win32, zero CGO).
func New(cb Callbacks) Controller {
	return &winTray{
		cb:         cb,
		statusText: "Status: Online",
	}
}

func (t *winTray) SetStatus(statusText string) {
	t.mu.Lock()
	t.statusText = statusText
	hwnd := t.hwnd
	t.mu.Unlock()

	if hwnd != 0 {
		procPostMessageW.Call(hwnd, wmUpdateStatus, 0, 0)
	}
}

func (t *winTray) Quit() {
	t.mu.RLock()
	hwnd := t.hwnd
	t.mu.RUnlock()
	if hwnd != 0 {
		procPostMessageW.Call(hwnd, wmQuitTray, 0, 0)
	}
}

func (t *winTray) Run() error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	activeTrayMu.Lock()
	activeTray = t
	activeTrayMu.Unlock()
	defer func() {
		activeTrayMu.Lock()
		if activeTray == t {
			activeTray = nil
		}
		activeTrayMu.Unlock()
	}()

	hInst, _, _ := procGetModuleHandleW.Call(0)
	className, _ := syscall.UTF16PtrFromString("UniversalPrinterServerTrayClass")
	winTitle, _ := syscall.UTF16PtrFromString("Universal Printer Server")

	taskbarMsgName, _ := syscall.UTF16PtrFromString("TaskbarCreated")
	tbMsg, _, _ := procRegisterWindowMsgW.Call(uintptr(unsafe.Pointer(taskbarMsgName)))
	t.wmTaskbarCreated = uint32(tbMsg)

	wc := wndClassExW{
		cbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
		lpfnWndProc:   syscall.NewCallback(trayWndProc),
		hInstance:     hInst,
		lpszClassName: className,
	}
	if r, _, err := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
		return fmt.Errorf("RegisterClassExW gagal: %w", err)
	}

	hwnd, _, err := procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(winTitle)),
		0,
		0, 0, 0, 0,
		0, 0, hInst, 0,
	)
	if hwnd == 0 {
		return fmt.Errorf("CreateWindowExW gagal: %w", err)
	}

	t.mu.Lock()
	t.hwnd = hwnd
	t.mu.Unlock()

	t.loadIcon()
	t.addOrUpdateIcon(nimAdd)
	defer func() {
		t.removeIcon()
		if t.customIcon && t.hIcon != 0 {
			procDestroyIcon.Call(t.hIcon)
		}
		procDestroyWindow.Call(hwnd)
	}()

	var msg winMsg
	for {
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
	}

	if t.cb.OnQuit != nil {
		t.cb.OnQuit()
	}
	return nil
}

func (t *winTray) loadIcon() {
	pngBytes := generateIconPNG()
	if len(pngBytes) > 0 {
		h, _, _ := procCreateIconFromResEx.Call(
			uintptr(unsafe.Pointer(&pngBytes[0])),
			uintptr(len(pngBytes)),
			1,          // fIcon = TRUE
			0x00030000, // dwVer
			32,
			32,
			0,
		)
		if h != 0 {
			t.hIcon = h
			t.customIcon = true
			return
		}
	}
	h, _, _ := procLoadIconW.Call(0, uintptr(idiApplication))
	t.hIcon = h
}

func (t *winTray) addOrUpdateIcon(action uint32) {
	t.mu.RLock()
	hwnd := t.hwnd
	status := t.statusText
	t.mu.RUnlock()

	if hwnd == 0 {
		return
	}

	var nid notifyIconDataW
	nid.cbSize = uint32(unsafe.Sizeof(nid))
	nid.hWnd = hwnd
	nid.uID = 1
	nid.uFlags = nifMessage | nifIcon | nifTip
	nid.uCallbackMessage = wmTrayCallback
	nid.hIcon = t.hIcon

	tip := "Universal Printer Server - " + status
	copyUTF16(nid.szTip[:], tip)

	procShellNotifyIconW.Call(uintptr(action), uintptr(unsafe.Pointer(&nid)))
}

func (t *winTray) removeIcon() {
	t.mu.RLock()
	hwnd := t.hwnd
	t.mu.RUnlock()
	if hwnd == 0 {
		return
	}
	var nid notifyIconDataW
	nid.cbSize = uint32(unsafe.Sizeof(nid))
	nid.hWnd = hwnd
	nid.uID = 1
	procShellNotifyIconW.Call(uintptr(nimDelete), uintptr(unsafe.Pointer(&nid)))
}

func (t *winTray) showContextMenu() {
	t.mu.RLock()
	hwnd := t.hwnd
	status := t.statusText
	t.mu.RUnlock()

	hMenu, _, _ := procCreatePopupMenu.Call()
	if hMenu == 0 {
		return
	}
	defer procDestroyMenu.Call(hMenu)

	appendMenuItem(hMenu, mfString, menuIDOpenDashboard, fmt.Sprintf("Buka Dashboard (%s)", t.cb.DashboardURL))
	appendMenuItem(hMenu, mfString, menuIDRestartBridge, "Restart Print Bridge")
	appendMenuItem(hMenu, mfSeparator, 0, "")
	appendMenuItem(hMenu, mfString|mfGrayed, menuIDStatus, status)
	appendMenuItem(hMenu, mfSeparator, 0, "")
	appendMenuItem(hMenu, mfString, menuIDQuit, "Keluar")

	var pt winPoint
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	procSetForegroundWindow.Call(hwnd)
	procTrackPopupMenu.Call(
		hMenu,
		tpmRightButton|tpmBottomAlign,
		uintptr(pt.X),
		uintptr(pt.Y),
		0,
		hwnd,
		0,
	)
	procPostMessageW.Call(hwnd, wmNull, 0, 0)
}

func (t *winTray) openDashboard() {
	if t.cb.DashboardURL == "" {
		return
	}
	go func(url string) {
		cmd := exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
		_ = cmd.Start()
	}(t.cb.DashboardURL)
}

func (t *winTray) confirmQuit() {
	title, _ := syscall.UTF16PtrFromString("Keluar dari Universal Printer Server?")
	msg, _ := syscall.UTF16PtrFromString(
		"Menutup aplikasi akan menghentikan Print Server TCP 9100+ dan API Cetak Lokal (127.0.0.1:9191).\n\nYakin ingin keluar?",
	)
	res, _, _ := procMessageBoxW.Call(
		t.hwnd,
		uintptr(unsafe.Pointer(msg)),
		uintptr(unsafe.Pointer(title)),
		mbYesNo|mbIconQuestion|mbDefButton2,
	)
	if res == idYes {
		procPostQuitMessage.Call(0)
	}
}

func trayWndProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	activeTrayMu.Lock()
	t := activeTray
	activeTrayMu.Unlock()

	if t != nil {
		if t.wmTaskbarCreated != 0 && msg == t.wmTaskbarCreated {
			t.addOrUpdateIcon(nimAdd)
			return 0
		}

		switch msg {
		case wmTrayCallback:
			switch uint32(lParam) {
			case wmRButtonUp, wmLButtonUp:
				t.showContextMenu()
			case wmLButtonDblClk:
				t.openDashboard()
			}
			return 0

		case wmCommand:
			cmdID := uint32(wParam & 0xFFFF)
			switch cmdID {
			case menuIDOpenDashboard:
				t.openDashboard()
			case menuIDRestartBridge:
				if t.cb.OnRestart != nil {
					go func() {
						status := t.cb.OnRestart()
						if status != "" {
							t.SetStatus(status)
						}
					}()
				}
			case menuIDQuit:
				t.confirmQuit()
			}
			return 0

		case wmUpdateStatus:
			t.addOrUpdateIcon(nimModify)
			return 0

		case wmQuitTray:
			procPostQuitMessage.Call(0)
			return 0

		case wmDestroy:
			procPostQuitMessage.Call(0)
			return 0
		}
	}

	ret, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
	return ret
}

func appendMenuItem(hMenu uintptr, flags uint32, id uintptr, text string) {
	if flags == mfSeparator {
		procAppendMenuW.Call(hMenu, uintptr(flags), 0, 0)
		return
	}
	ptr, _ := syscall.UTF16PtrFromString(text)
	procAppendMenuW.Call(hMenu, uintptr(flags), id, uintptr(unsafe.Pointer(ptr)))
}

func copyUTF16(dst []uint16, s string) {
	u, err := syscall.UTF16FromString(s)
	if err != nil {
		return
	}
	n := len(u)
	if n > len(dst) {
		n = len(dst)
		u[n-1] = 0
	}
	copy(dst, u[:n])
}
