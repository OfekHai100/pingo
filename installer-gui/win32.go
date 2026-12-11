// Low-level Win32 bindings used to hand-build the installer window and its
// controls directly (RegisterClassEx/CreateWindowEx/message loop), rather
// than through a GUI toolkit. Both github.com/lxn/walk and its maintained
// fork github.com/tailscale/walk fail to create windows in this environment
// (confirmed by direct testing); a minimal raw-syscall window, confirmed
// working the same way, does not. See main.go's package comment for the
// full story.
package main

import (
	"sync"
	"syscall"
	"unsafe"
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	comctl32 = syscall.NewLazyDLL("comctl32.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")
	ole32    = syscall.NewLazyDLL("ole32.dll")
	gdi32    = syscall.NewLazyDLL("gdi32.dll")

	procRegisterClassExW   = user32.NewProc("RegisterClassExW")
	procCreateWindowExW    = user32.NewProc("CreateWindowExW")
	procDefWindowProcW     = user32.NewProc("DefWindowProcW")
	procShowWindow         = user32.NewProc("ShowWindow")
	procUpdateWindow       = user32.NewProc("UpdateWindow")
	procGetMessageW        = user32.NewProc("GetMessageW")
	procTranslateMessage   = user32.NewProc("TranslateMessage")
	procDispatchMessageW   = user32.NewProc("DispatchMessageW")
	procPostQuitMessage    = user32.NewProc("PostQuitMessage")
	procSetWindowTextW     = user32.NewProc("SetWindowTextW")
	procGetWindowTextW     = user32.NewProc("GetWindowTextW")
	procGetWindowTextLenW  = user32.NewProc("GetWindowTextLengthW")
	procEnableWindow       = user32.NewProc("EnableWindow")
	procPostMessageW       = user32.NewProc("PostMessageW")
	procSendMessageW       = user32.NewProc("SendMessageW")
	procSendDlgItemMessage = user32.NewProc("SendDlgItemMessageW")
	procMessageBoxW        = user32.NewProc("MessageBoxW")
	procGetClientRect      = user32.NewProc("GetClientRect")
	procSetWindowLongW     = user32.NewProc("SetWindowLongW")
	procGetWindowLongW     = user32.NewProc("GetWindowLongW")
	procGetSysColorBrush   = user32.NewProc("GetSysColorBrush")

	procGetModuleHandleW = kernel32.NewProc("GetModuleHandleW")

	procLoadIconW = user32.NewProc("LoadIconW")

	procInitCommonControlsEx = comctl32.NewProc("InitCommonControlsEx")

	procSHBrowseForFolderW   = shell32.NewProc("SHBrowseForFolderW")
	procSHGetPathFromIDListW = shell32.NewProc("SHGetPathFromIDListW")

	procCoInitialize  = ole32.NewProc("CoInitialize")
	procCoTaskMemFree = ole32.NewProc("CoTaskMemFree")

	procGetStockObject   = gdi32.NewProc("GetStockObject")
	procCreateFontW      = gdi32.NewProc("CreateFontW")
	procCreateSolidBrush = gdi32.NewProc("CreateSolidBrush")
	procSetTextColor     = gdi32.NewProc("SetTextColor")
	procSetBkMode        = gdi32.NewProc("SetBkMode")
	procDrawTextW        = user32.NewProc("DrawTextW")
	procBeginPaint       = user32.NewProc("BeginPaint")
	procEndPaint         = user32.NewProc("EndPaint")
	procFillRect         = user32.NewProc("FillRect")
	procSelectObject     = gdi32.NewProc("SelectObject")
	procDeleteObject     = gdi32.NewProc("DeleteObject")
	procCreateDIBSection = gdi32.NewProc("CreateDIBSection")
)

const (
	wsOverlappedWindow = 0x00CF0000
	wsChild            = 0x40000000
	wsVisible          = 0x10000000
	wsBorder           = 0x00800000
	wsVScroll          = 0x00200000
	wsTabStop          = 0x00010000
	wsGroup            = 0x00020000

	esAutoVScroll = 0x00000040
	esMultiline   = 0x00000004
	esReadOnly    = 0x00000800
	esAutoHScroll = 0x00000080

	bsAutoRadioButton = 0x00000009
	bsAutoCheckbox    = 0x00000003
	bsPushButton      = 0x00000000
	bsGroupBox        = 0x00000007

	ssLeft   = 0x00000000
	ssCenter = 0x00000001
	ssBitmap = 0x0000000E
	ssNotify = 0x00000100 // makes a STATIC send WM_COMMAND on click

	stmSetImage  = 0x0172
	imageBitmap  = 0
	dibRGBColors = 0

	pbsMarquee = 0x08
	pbsSmooth  = 0x01

	wmDestroy         = 0x0002
	wmCommand         = 0x0111
	wmApp             = 0x8000
	wmCtlColorStatic  = 0x0138

	emSetSel      = 0x00B1
	emScrollCaret = 0x00B7

	pbmSetMarquee = 0x040A // WM_USER+10
	pbmSetPos     = 0x0402 // WM_USER+2
	pbmSetRange32 = 0x0406 // WM_USER+6

	// gwlStyle = GWL_STYLE (-16). Written as ^uintptr(15) (two's-complement
	// -16) rather than the literal -16 -- Go's constant-overflow check
	// rejects converting a negative untyped constant to an unsigned type
	// directly, even though the intent is exactly this bit pattern.
	gwlStyle = ^uintptr(15)

	bmSetCheck = 0x00F1
	bmGetCheck = 0x00F0
	bstChecked = 1

	iccProgressClass = 0x00000020

	swHide = 0
	swShow = 5

	colorBtnFace = 15 // COLOR_BTNFACE, for GetSysColorBrush

	mbOK        = 0x00000000
	mbIconError = 0x00000010

	wsExLayoutRTL       = 0x00400000
	wsExNoInheritLayout = 0x00100000 // stops this window inheriting the parent's mirrored (RTL) layout -- used to keep the three Latin-content controls (paths, log) genuinely left-to-right inside the RTL-mirrored main window

	wmPaint = 0x000F

	dtCenter     = 0x00000001
	dtRight      = 0x00000002
	dtVCenter    = 0x00000004
	dtSingleLine = 0x00000020
	dtRTLReading = 0x00020000

	transparentBk = 1

	fwBold = 700
)

// messageBox shows a native Windows message box. Used only for fatal
// startup errors before the main window exists -- once it's up, status and
// errors are reported in-window (status label + log box) instead.
func messageBox(title, text string, flags uintptr) int {
	ret, _, _ := procMessageBoxW.Call(0, uintptr(unsafe.Pointer(utf16(text))), uintptr(unsafe.Pointer(utf16(title))), flags)
	return int(ret)
}

// uiUpdate is the message posted from the background install/uninstall
// goroutine to ask the window procedure (running on the UI thread) to
// re-read sharedState and refresh the controls. Never touch HWNDs from a
// non-UI goroutine directly -- Win32 windows are thread-affine.
type uiState struct {
	mu       sync.Mutex
	status   string
	logText  string // full accumulated log, replaces the log box's text each refresh
	running  bool
	finished bool
}

func (s *uiState) appendLog(line string) {
	s.mu.Lock()
	if s.logText != "" {
		s.logText += "\r\n"
	}
	s.logText += line
	s.mu.Unlock()
}

func (s *uiState) setStatus(text string) {
	s.mu.Lock()
	s.status = text
	s.mu.Unlock()
}

func (s *uiState) snapshot() (status, logText string, running, finished bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.status, s.logText, s.running, s.finished
}

func utf16(s string) *uint16 {
	p, _ := syscall.UTF16PtrFromString(s)
	return p
}

func setWindowText(hwnd uintptr, text string) {
	procSetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(utf16(text))))
}

func getWindowText(hwnd uintptr) string {
	length, _, _ := procGetWindowTextLenW.Call(hwnd)
	if length == 0 {
		return ""
	}
	buf := make([]uint16, length+1)
	procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), length+1)
	return syscall.UTF16ToString(buf)
}

func enableWindow(hwnd uintptr, enabled bool) {
	v := uintptr(0)
	if enabled {
		v = 1
	}
	procEnableWindow.Call(hwnd, v)
}

func setChecked(hwnd uintptr, checked bool) {
	v := uintptr(0)
	if checked {
		v = bstChecked
	}
	procSendMessageW.Call(hwnd, bmSetCheck, v, 0)
}

func isChecked(hwnd uintptr) bool {
	ret, _, _ := procSendMessageW.Call(hwnd, bmGetCheck, 0, 0)
	return ret == bstChecked
}

type rect struct {
	left, top, right, bottom int32
}

type paintStruct struct {
	hdc         uintptr
	fErase      int32
	rcPaint     rect
	fRestore    int32
	fIncUpdate  int32
	rgbReserved [32]byte
}

func rgb(r, g, b byte) uintptr {
	return uintptr(r) | uintptr(g)<<8 | uintptr(b)<<16
}

func createFont(height int32, bold bool, faceName string) uintptr {
	weight := int32(400)
	if bold {
		weight = fwBold
	}
	h, _, _ := procCreateFontW.Call(
		uintptr(height), 0, 0, 0,
		uintptr(weight),
		0, 0, 0,
		1, // DEFAULT_CHARSET -- lets the system pick a Hebrew-capable font automatically
		0, 0, 0, 0,
		uintptr(unsafe.Pointer(utf16(faceName))),
	)
	return h
}

// browseForFolder shows the standard Windows "Browse For Folder" dialog and
// returns the chosen path, or "" if the user cancelled.
func browseForFolder(owner uintptr, title string) string {
	type browseInfo struct {
		hwndOwner      uintptr
		pidlRoot       uintptr
		pszDisplayName uintptr
		lpszTitle      *uint16
		ulFlags        uint32
		lpfn           uintptr
		lParam         uintptr
		iImage         int32
	}
	displayBuf := make([]uint16, 260)
	bi := browseInfo{
		hwndOwner:      owner,
		pszDisplayName: uintptr(unsafe.Pointer(&displayBuf[0])),
		lpszTitle:      utf16(title),
		ulFlags:        0x00000040, // BIF_NEWDIALOGSTYLE
	}
	pidl, _, _ := procSHBrowseForFolderW.Call(uintptr(unsafe.Pointer(&bi)))
	if pidl == 0 {
		return ""
	}
	defer procCoTaskMemFree.Call(pidl)

	pathBuf := make([]uint16, 260)
	procSHGetPathFromIDListW.Call(pidl, uintptr(unsafe.Pointer(&pathBuf[0])))
	return syscall.UTF16ToString(pathBuf)
}
