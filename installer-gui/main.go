// Pingo Setup GUI: a double-click, no-typing front end for pinger-setup's
// install/uninstall flow. Everything it does, the flag-driven pinger-setup.exe
// already does identically (--install-dir, --data-dir, --adopt-data,
// --profile, uninstall --purge-data all already exist there) -- this just
// exposes those same flags as form fields and runs the same binary as a
// subprocess, showing its output in a window instead of a terminal.
//
// This window is hand-built directly on Win32 (RegisterClassEx/
// CreateWindowEx/message loop in win32.go), not through a GUI toolkit: both
// github.com/lxn/walk and its actively-maintained fork github.com/tailscale/walk
// fail to create windows in this environment (confirmed by direct testing --
// lxn/walk panics in ToolTip init with TTM_ADDTOOL, and the tailscale fork
// panics in CreateWindowEx itself with GetLastError misreporting success, a
// bug in the library's own error path). A minimal raw CreateWindowEx call,
// tested the same way, works fine -- so this is built on that proven-working
// primitive instead of fighting an unreliable toolkit. Deliberately zero
// third-party dependencies as a result.
//
// Expected to sit at the root of the extracted offline bundle, next to
// pinger-setup.exe and payload/ (the same layout build-bundle.ps1 already
// produces) -- paths are resolved relative to this exe's own location.
package main

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"
	"unsafe"
)

func init() {
	// The window and its message loop are thread-affine, but a goroutine has
	// no fixed OS thread unless pinned: without this, Go's scheduler is free
	// to migrate the goroutine running GetMessageW's loop to a different OS
	// thread at any preemption point, silently orphaning the window's message
	// queue (symptom: the window renders fine initially, then simply stops
	// responding to input and future PostMessageW calls partway through).
	runtime.LockOSThread()
}

const (
	idModeInstall    = 101
	idModeUninstall  = 102
	idInstallDirEdit = 103
	idInstallDirBtn  = 104
	idDataDirEdit    = 105
	idDataDirBtn     = 106
	idAdoptDataCheck = 107
	idProfileFull    = 108
	idProfileMinimal = 109
	idPurgeDataCheck = 110
	idActionButton   = 111
	idStatusLabel    = 112
	idProgressBar    = 113
	idLogEdit        = 114
	idAdminUserEdit  = 115
	idAdminPassEdit  = 116
	idUninstDirEdit  = 117
	idUninstDirBtn   = 118
	idUrlLabel       = 119
)

const (
	wmSetFont      = 0x0030
	defaultGuiFont = 17
)

var (
	hInstance    uintptr
	hMain        uintptr
	hFont        uintptr
	hTitleFont   uintptr
	hUrlFont     uintptr
	hBannerBrush uintptr

	hInstallDirEdit, hDataDirEdit                  uintptr
	hModeInstall, hModeUninstall                   uintptr
	hAdoptDataCheck, hProfileFull, hProfileMinimal uintptr
	hAdminUserEdit, hAdminPassEdit                 uintptr
	hUninstDirEdit                                 uintptr
	hPurgeDataCheck, hActionButton                 uintptr
	hStatusLabel, hProgressBar, hLogEdit, hUrlLabel uintptr

	// The two settings groups occupy the same screen area and are shown
	// one at a time, so picking "install" or "uninstall" swaps the whole
	// panel instead of leaving the irrelevant one visible alongside it.
	installOnlyControls, uninstallOnlyControls []uintptr

	pingerSetupPath, payloadDir string

	// lastAppURL is set once an install reports its URL, so the URL label
	// stays clickable after the run finishes.
	lastAppURL string

	state uiState
)

const (
	bannerHeight = 124
	logoHeight   = 80
)

// brand colors -- a deep blue banner with white title text.
var (
	colorBanner = rgb(bannerR, bannerG, bannerB)
	colorWhite  = rgb(0xFF, 0xFF, 0xFF)
	// A brighter blue than the banner: this is text on the light window
	// face, where the banner's deep navy reads as almost-black.
	colorLink = rgb(0x0B, 0x5C, 0xAD)
)

// createChild makes a child control mirrored for RTL layout (Hebrew reading
// order) -- this is the default for nearly every control in this window.
func createChild(class, text string, style uint32, x, y, w, h int32, id int) uintptr {
	return createChildEx(class, text, style, wsExLayoutRTL, x, y, w, h, id)
}

// createChildLTR makes a child control that stays left-to-right regardless
// of the window's RTL layout -- used only for the three controls that hold
// inherently Latin-script content (file paths, the subprocess's own English
// log output), where mirroring would make the text harder to read, not
// easier.
func createChildLTR(class, text string, style uint32, x, y, w, h int32, id int) uintptr {
	return createChildEx(class, text, style, wsExNoInheritLayout, x, y, w, h, id)
}

func createChildEx(class, text string, style uint32, exStyle uintptr, x, y, w, h int32, id int) uintptr {
	hwnd, _, _ := procCreateWindowExW.Call(
		exStyle,
		uintptr(unsafe.Pointer(utf16(class))),
		uintptr(unsafe.Pointer(utf16(text))),
		uintptr(style|wsChild|wsVisible),
		uintptr(x), uintptr(y), uintptr(w), uintptr(h),
		hMain,
		uintptr(id),
		hInstance,
		0,
	)
	if hwnd != 0 && hFont != 0 {
		procSendMessageW.Call(hwnd, wmSetFont, hFont, 1)
	}
	return hwnd
}

func buildWindow() {
	hInstance, _, _ = procGetModuleHandleW.Call(0)
	hFont = createFont(16, false, fontFace)
	hTitleFont = createFont(24, true, fontFace)
	hUrlFont = createFont(20, true, fontFace)
	hBannerBrush, _, _ = procCreateSolidBrush.Call(colorBanner)

	// Resource ID 1 is the icon group rsrc embeds from icon/setup.ico --
	// the Pingo penguin-and-deer badge, built from icon/pingo-badge.png by
	// buildtools/pngtoico and compiled into rsrc_windows_amd64.syso with
	// `go run github.com/akavel/rsrc@v0.10.2 -ico icon/setup.ico -arch
	// amd64 -o rsrc_windows_amd64.syso` (that command needs GOPROXY left
	// enabled even though the module is cached).
	hIcon, _, _ := procLoadIconW.Call(hInstance, 1)

	className := utf16("PingoSetupMainWindow")
	wcx := struct {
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
	}{
		lpfnWndProc:   syscall.NewCallback(wndProc),
		hInstance:     hInstance,
		hIcon:         hIcon,
		hIconSm:       hIcon,
		hbrBackground: 16, // COLOR_BTNFACE + 1
		lpszClassName: className,
	}
	wcx.cbSize = uint32(unsafe.Sizeof(wcx))
	procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wcx)))

	// InitCommonControlsEx is required for the progress bar's marquee mode
	// (msctls_progress32 with PBS_MARQUEE) to actually work under comctl32 v6.
	icc := struct {
		dwSize uint32
		dwICC  uint32
	}{dwICC: iccProgressClass}
	icc.dwSize = uint32(unsafe.Sizeof(icc))
	procInitCommonControlsEx.Call(uintptr(unsafe.Pointer(&icc)))

	hMain, _, _ = procCreateWindowExW.Call(
		wsExLayoutRTL,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(utf16(strWindowTitle))),
		wsOverlappedWindow,
		200, 10, 660, 918,
		0, 0, hInstance, 0,
	)

	// Real client width, for centering the logo: the window was created
	// with an outer width that includes borders, so guessing the inset
	// would put the wordmark slightly off-center.
	var clientRect rect
	procGetClientRect.Call(hMain, uintptr(unsafe.Pointer(&clientRect)))
	clientW := clientRect.right - clientRect.left
	if clientW <= 0 {
		clientW = 644
	}

	label := func(text string, x, y, w, h int32) uintptr {
		return createChild("STATIC", text, ssLeft, x, y, w, h, 0)
	}
	group := func(text string, x, y, w, h int32) uintptr {
		return createChild("BUTTON", text, bsGroupBox, x, y, w, h, 0)
	}

	// -- Banner: Pingo wordmark ---------------------------------------------
	// createChildLTR (WS_EX_NOINHERITLAYOUT) matters here beyond text
	// direction: this window is RTL-mirrored, and a mirrored control would
	// draw the bitmap flipped -- the wordmark would read backwards.
	if hbm, lw, lh := loadWordmark(logoHeight); hbm != 0 {
		x := (clientW - int32(lw)) / 2
		// Sits above centre: the banner's lower strip is the caption's.
		y := int32((bannerHeight - lh) / 2 - 16)
		hLogo := createChildLTR("STATIC", "", ssBitmap, x, y, int32(lw), int32(lh), 0)
		procSendMessageW.Call(hLogo, stmSetImage, imageBitmap, hbm)
	}

	// -- Group: action mode ------------------------------------------------
	// The two radios pick which of the two settings panels below is shown;
	// each gets a one-line explanation, since "install" vs "uninstall" is
	// the single most consequential choice in this window.
	group(strGroupAction, 20, bannerHeight+16, 600, 78)
	hModeInstall = createChild("BUTTON", strInstall, bsAutoRadioButton|wsGroup, 40, bannerHeight+40, 150, 20, idModeInstall)
	hModeUninstall = createChild("BUTTON", strUninstall, bsAutoRadioButton, 330, bannerHeight+40, 150, 20, idModeUninstall)
	label(strInstallHint, 60, bannerHeight+62, 260, 18)
	label(strUninstallHint, 350, bannerHeight+62, 250, 18)
	setChecked(hModeInstall, true)

	// Both settings groups are placed at the same origin with the same
	// height and toggled by applyMode -- only one is ever visible, so the
	// action/progress/log block below never has to move.
	var panelY int32 = bannerHeight + 110
	const panelH = 262

	// -- Panel: install settings -------------------------------------------
	installOnlyControls = append(installOnlyControls, group(strGroupInstall, 20, panelY, 600, panelH))

	installOnlyControls = append(installOnlyControls, label(strAppFilesLabel, 40, panelY+24, 560, 18))
	hInstallDirEdit = createChildLTR("EDIT", "", wsBorder|esAutoHScroll, 40, panelY+44, 440, 24, idInstallDirEdit)
	installOnlyControls = append(installOnlyControls, hInstallDirEdit,
		createChild("BUTTON", strBrowse, bsPushButton, 490, panelY+44, 90, 24, idInstallDirBtn))

	installOnlyControls = append(installOnlyControls, label(strDataDirLabel, 40, panelY+78, 560, 18))
	hDataDirEdit = createChildLTR("EDIT", "", wsBorder|esAutoHScroll, 40, panelY+98, 440, 24, idDataDirEdit)
	installOnlyControls = append(installOnlyControls, hDataDirEdit,
		createChild("BUTTON", strBrowse, bsPushButton, 490, panelY+98, 90, 24, idDataDirBtn))

	hAdoptDataCheck = createChild("BUTTON", strAdoptData, bsAutoCheckbox, 40, panelY+130, 560, 20, idAdoptDataCheck)
	installOnlyControls = append(installOnlyControls, hAdoptDataCheck)

	installOnlyControls = append(installOnlyControls, label(strProfileLabel, 40, panelY+160, 100, 18))
	hProfileFull = createChild("BUTTON", strProfileFull, bsAutoRadioButton|wsGroup, 150, panelY+158, 160, 20, idProfileFull)
	hProfileMinimal = createChild("BUTTON", strProfileMinimal, bsAutoRadioButton, 320, panelY+158, 120, 20, idProfileMinimal)
	installOnlyControls = append(installOnlyControls, hProfileFull, hProfileMinimal)
	setChecked(hProfileFull, true)

	installOnlyControls = append(installOnlyControls, label(strAdminUserLabel, 40, panelY+192, 150, 18))
	hAdminUserEdit = createChildLTR("EDIT", "", wsBorder|esAutoHScroll, 200, panelY+188, 200, 24, idAdminUserEdit)
	installOnlyControls = append(installOnlyControls, hAdminUserEdit)
	setWindowText(hAdminUserEdit, "admin")

	installOnlyControls = append(installOnlyControls, label(strAdminPassLabel, 40, panelY+226, 150, 18))
	hAdminPassEdit = createChildLTR("EDIT", "", wsBorder|esAutoHScroll, 200, panelY+222, 200, 24, idAdminPassEdit)
	installOnlyControls = append(installOnlyControls, hAdminPassEdit)
	setWindowText(hAdminPassEdit, "admin")

	// -- Panel: uninstall settings ------------------------------------------
	// Gets its own install-directory field rather than borrowing the install
	// panel's: that one is hidden in this mode, and "which folder do I
	// remove" is a different question from "where do I put things".
	uninstallOnlyControls = append(uninstallOnlyControls, group(strGroupUninstall, 20, panelY, 600, panelH))
	uninstallOnlyControls = append(uninstallOnlyControls, label(strUninstallIntro, 40, panelY+28, 560, 18))

	uninstallOnlyControls = append(uninstallOnlyControls, label(strUninstallDirLabel, 40, panelY+64, 560, 18))
	hUninstDirEdit = createChildLTR("EDIT", "", wsBorder|esAutoHScroll, 40, panelY+84, 440, 24, idUninstDirEdit)
	uninstallOnlyControls = append(uninstallOnlyControls, hUninstDirEdit,
		createChild("BUTTON", strBrowse, bsPushButton, 490, panelY+84, 90, 24, idUninstDirBtn))

	hPurgeDataCheck = createChild("BUTTON", strPurgeData, bsAutoCheckbox, 40, panelY+128, 560, 20, idPurgeDataCheck)
	uninstallOnlyControls = append(uninstallOnlyControls, hPurgeDataCheck)
	uninstallOnlyControls = append(uninstallOnlyControls,
		label(strPurgeDataHint, 60, panelY+152, 540, 18),
		label(strKeepDataHint, 60, panelY+176, 540, 18))

	// -- Action + progress + URL + log ---------------------------------------
	actionY := panelY + panelH + 18
	hActionButton = createChild("BUTTON", strActionButtonInstall, bsPushButton, 20, actionY, 160, 38, idActionButton)

	hStatusLabel = createChild("STATIC", strStatusReady, ssLeft, 20, actionY+50, 600, 20, idStatusLabel)
	hProgressBar = createChild("msctls_progress32", "", pbsSmooth, 20, actionY+74, 600, 18, idProgressBar)
	procSendMessageW.Call(hProgressBar, pbmSetRange32, 0, uintptr(100)<<16)

	// The URL is the one thing a user actually needs off this screen once
	// the install finishes, so it gets its own large bold blue line rather
	// than being left to scroll past inside the log box. ssNotify makes it
	// clickable (wmCommand -> opens the browser).
	hUrlLabel = createChildLTR("STATIC", "", ssLeft|ssNotify, 20, actionY+100, 600, 30, idUrlLabel)
	if hUrlFont != 0 {
		procSendMessageW.Call(hUrlLabel, wmSetFont, hUrlFont, 1)
	}
	procShowWindow.Call(hUrlLabel, swHide)

	label(strLogLabel, 20, actionY+138, 200, 18)
	hLogEdit = createChildLTR("EDIT", "", wsBorder|esMultiline|esReadOnly|esAutoVScroll|esAutoHScroll|wsVScroll, 20, actionY+158, 600, 170, idLogEdit)

	createChild("STATIC", strCredit, ssCenter, 20, actionY+336, 600, 18, 0)

	applyMode(true)

	procShowWindow.Call(hMain, swShow)
	procUpdateWindow.Call(hMain)
}

// applyMode shows exactly one of the two settings panels and relabels the
// action button, so the window only ever presents the settings that apply
// to what's about to happen.
func applyMode(installMode bool) {
	showControls(installOnlyControls, installMode)
	showControls(uninstallOnlyControls, !installMode)
	if installMode {
		setWindowText(hActionButton, strActionButtonInstall)
	} else {
		setWindowText(hActionButton, strActionButtonUninstall)
	}
}

func showControls(controls []uintptr, show bool) {
	cmd := uintptr(swHide)
	if show {
		cmd = swShow
	}
	for _, h := range controls {
		procShowWindow.Call(h, cmd)
	}
}

func loWord(v uintptr) int {
	return int(v & 0xFFFF)
}

func wndProc(hwnd, msg, wparam, lparam uintptr) uintptr {
	switch msg {
	case wmCommand:
		id := loWord(wparam)
		switch id {
		case idInstallDirBtn:
			if p := browseForFolder(hMain, strAppFilesLabel); p != "" {
				setWindowText(hInstallDirEdit, p)
			}
		case idDataDirBtn:
			if p := browseForFolder(hMain, strDataDirLabel); p != "" {
				setWindowText(hDataDirEdit, p)
			}
		case idUninstDirBtn:
			if p := browseForFolder(hMain, strUninstallDirLabel); p != "" {
				setWindowText(hUninstDirEdit, p)
			}
		case idModeInstall:
			applyMode(true)
		case idModeUninstall:
			applyMode(false)
		case idUrlLabel:
			if lastAppURL != "" {
				openInBrowser(lastAppURL)
			}
		case idActionButton:
			go runAction()
		}
		return 0
	case wmCtlColorStatic:
		// Paint just the URL line in link blue; every other STATIC keeps
		// the default handling. wparam is the HDC, lparam the control.
		if lparam == hUrlLabel && hUrlLabel != 0 {
			procSetTextColor.Call(wparam, colorLink)
			procSetBkMode.Call(wparam, transparentBk)
			br, _, _ := procGetSysColorBrush.Call(colorBtnFace)
			return br
		}
	case wmApp:
		refreshFromState()
		return 0
	case wmPaint:
		paintBanner(hwnd)
		return 0
	case wmDestroy:
		procPostQuitMessage.Call(0)
		return 0
	}
	ret, _, _ := procDefWindowProcW.Call(hwnd, msg, wparam, lparam)
	return ret
}

// paintBanner draws the colored header strip and its title text. Handled
// manually via WM_PAINT (rather than a STATIC control) so it can have a
// custom background color and bold white title text -- plain STATIC
// controls can't do either without much more machinery.
func paintBanner(hwnd uintptr) {
	var ps paintStruct
	hdc, _, _ := procBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
	defer procEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))

	var clientRect rect
	procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&clientRect)))

	bannerRect := rect{left: 0, top: 0, right: clientRect.right, bottom: bannerHeight}
	procFillRect.Call(hdc, uintptr(unsafe.Pointer(&bannerRect)), hBannerBrush)

	// The wordmark bitmap occupies the upper part of the banner (its own
	// child control paints it); this is the caption underneath it.
	prevFont, _, _ := procSelectObject.Call(hdc, hFont)
	defer procSelectObject.Call(hdc, prevFont)
	procSetTextColor.Call(hdc, colorWhite)
	procSetBkMode.Call(hdc, transparentBk)
	textRect := rect{left: 0, top: bannerHeight - 26, right: clientRect.right, bottom: bannerHeight - 4}
	procDrawTextW.Call(hdc, uintptr(unsafe.Pointer(utf16(strHeading))), ^uintptr(0),
		uintptr(unsafe.Pointer(&textRect)), dtCenter|dtVCenter|dtSingleLine|dtRTLReading)
}

func refreshFromState() {
	status, logText, running, _ := state.snapshot()
	setWindowText(hStatusLabel, status)
	setWindowText(hLogEdit, logText)
	// Keep the newest line in view. The whole log is re-set as one string
	// on every refresh, which parks the caret at the top and would
	// otherwise leave the user staring at step 1 while step 7 scrolls by
	// out of sight. (-1, -1) is the documented "select the end" form.
	procSendMessageW.Call(hLogEdit, emSetSel, ^uintptr(0), ^uintptr(0))
	procSendMessageW.Call(hLogEdit, emScrollCaret, 0, 0)
	enableWindow(hActionButton, !running)
}

func openInBrowser(url string) {
	exec.Command("cmd", "/c", "start", "", url).Start()
}

// formatEtaHebrew renders a remaining-time estimate in natural Hebrew word
// order (no manual punctuation reversal -- Windows' own bidi handling takes
// care of correct visual placement for a naturally-ordered string).
func formatEtaHebrew(d time.Duration) string {
	secs := max(int(d.Round(time.Second).Seconds()), 0)
	if secs < 60 {
		if secs == 1 {
			return "שנייה אחת"
		}
		return fmt.Sprintf("%d שניות", secs)
	}
	mins := secs / 60
	if mins == 1 {
		return "דקה אחת"
	}
	return fmt.Sprintf("%d דקות", mins)
}

// setMarquee toggles the progress bar between determinate and marquee
// (self-animating, indeterminate) mode. Used while a step is known to run
// long with no intermediate stdout to show real progress against (install
// steps 5 "Initializing PostgreSQL" and 8 "Verifying full mode", uninstall's
// "Stopping services") -- so the bar visibly moves instead of sitting frozen
// for however many seconds that step takes. determinatePos is the percentage
// to land on when turning marquee back off.
func setMarquee(on bool, determinatePos int) {
	style, _, _ := procGetWindowLongW.Call(hProgressBar, uintptr(gwlStyle))
	if on {
		procSetWindowLongW.Call(hProgressBar, uintptr(gwlStyle), style|uintptr(pbsMarquee))
		procSendMessageW.Call(hProgressBar, pbmSetMarquee, 1, 30)
	} else {
		procSendMessageW.Call(hProgressBar, pbmSetMarquee, 0, 0)
		procSetWindowLongW.Call(hProgressBar, uintptr(gwlStyle), style&^uintptr(pbsMarquee))
		procSendMessageW.Call(hProgressBar, pbmSetPos, uintptr(determinatePos), 0)
	}
}

var installStepRe = regexp.MustCompile(`\[(\d+)/(\d+)\]`)

// reorderLeadingBracket moves a line's leading "[n/total]" step marker (e.g.
// "[3/8] Generating secrets...", printed by pinger-setup.exe itself) to the
// end instead. The log box is a plain (non-Rich) Win32 EDIT control, which
// uses a simplified per-line heuristic for reading direction rather than the
// full Unicode bidi algorithm: a line starting with a neutral character like
// "[" gets misdetected as right-to-left inside this RTL-mirrored window even
// though the line is pure ASCII, while a line starting with a letter renders
// correctly -- confirmed by direct testing (Unicode LRM marks, which a real
// bidi-aware control would respect, have no effect here).
var leadingBracketRe = regexp.MustCompile(`^(\[[^\]]+\])\s*(.+)$`)

func reorderLeadingBracket(line string) string {
	if m := leadingBracketRe.FindStringSubmatch(line); m != nil {
		return m[2] + " " + m[1]
	}
	return line
}

func postRefresh() {
	procPostMessageW.Call(hMain, wmApp, 0, 0)
}

func runAction() {
	_, _, running, _ := state.snapshot()
	if running {
		return
	}
	state.mu.Lock()
	state.running = true
	state.finished = false
	state.logText = ""
	state.status = strStatusWorking
	state.mu.Unlock()
	postRefresh()
	procSendMessageW.Call(hProgressBar, pbmSetPos, 0, 0)
	// Any URL from a previous run is stale the moment a new one starts.
	lastAppURL = ""
	procShowWindow.Call(hUrlLabel, swHide)

	installMode := isChecked(hModeInstall)
	// Each mode reads its own directory field -- the other panel is hidden,
	// so reading from it would silently use something the user can't see.
	var installDir string
	if installMode {
		installDir = strings.TrimSpace(getWindowText(hInstallDirEdit))
	} else {
		installDir = strings.TrimSpace(getWindowText(hUninstDirEdit))
	}
	dataDir := strings.TrimSpace(getWindowText(hDataDirEdit))
	adoptData := isChecked(hAdoptDataCheck)
	profileFull := isChecked(hProfileFull)
	purgeData := isChecked(hPurgeDataCheck)

	// Uninstall has no built-in "[n/total]" progress markers (unlike install,
	// which pinger-setup.exe already prints itself) -- so its progress is
	// tracked here instead, against pinger-setup's own known, fixed sequence
	// of uninstall log lines (see installer/cmd_uninstall.go).
	var uninstallSteps []string
	if !installMode {
		uninstallSteps = []string{"Stopping services", "Removing autostart"}
		if purgeData {
			uninstallSteps = append(uninstallSteps, "Purging data directory")
		} else {
			uninstallSteps = append(uninstallSteps, "Data preserved at")
		}
		uninstallSteps = append(uninstallSteps, "Removing install directory", "Uninstall complete")
	}

	var args []string
	var adminPassFile string
	if installMode {
		profile := "minimal"
		if profileFull {
			profile = "full"
		}
		adminUser := strings.TrimSpace(getWindowText(hAdminUserEdit))
		if adminUser == "" {
			adminUser = "admin"
		}
		adminPass := getWindowText(hAdminPassEdit)
		if adminPass == "" {
			adminPass = "admin"
		}
		// Mirror backend/cmd/pinger/admin.go's actual minimum (lowered from 8
		// to 5 to fit the "admin" default) -- fail fast here instead of
		// letting the subprocess start and fail partway through.
		if utf8.RuneCountInString(adminPass) < 5 {
			state.appendLog(strErrPasswordTooShort)
			finishRun(false, "")
			return
		}

		args = []string{"install", "--payload-dir", payloadDir, "--profile", profile, "--yes", "--admin-username", adminUser}
		if installDir != "" {
			args = append(args, "--install-dir", installDir)
		}
		if dataDir != "" {
			args = append(args, "--data-dir", dataDir)
		}
		if adoptData {
			args = append(args, "--adopt-data")
		}

		// Same temp-file-for-a-secret pattern installer/cmd_install.go's own
		// runCreateAdminSubprocess uses (os.CreateTemp + WriteString + defer
		// Remove) -- passing the password on the command line would leak it
		// into the process list instead.
		pwFile, err := os.CreateTemp("", "admin-pw-*.txt")
		if err != nil {
			state.appendLog("ERROR: " + err.Error())
			finishRun(false, "")
			return
		}
		adminPassFile = pwFile.Name()
		defer os.Remove(adminPassFile)
		if _, err := pwFile.WriteString(adminPass); err != nil {
			pwFile.Close()
			state.appendLog("ERROR: " + err.Error())
			finishRun(false, "")
			return
		}
		pwFile.Close()
		args = append(args, "--admin-password-file", adminPassFile)
	} else {
		args = []string{"uninstall", "--yes"}
		if installDir != "" {
			args = append(args, "--install-dir", installDir)
		}
		if purgeData {
			args = append(args, "--purge-data")
		}
	}

	cmd := exec.Command(pingerSetupPath, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW

	pr, pw, err := os.Pipe()
	if err != nil {
		state.appendLog("ERROR: " + err.Error())
		finishRun(false, "")
		return
	}
	cmd.Stdout = pw
	cmd.Stderr = pw
	if err := cmd.Start(); err != nil {
		pw.Close()
		state.appendLog("ERROR: could not start pinger-setup.exe: " + err.Error())
		finishRun(false, "")
		return
	}
	pw.Close()

	startTime := time.Now()
	nextUninstallStep := 0
	marqueeActive := false

	// updateProgress reflects steps *completed* so far ((current-1)/total),
	// not the step that just started -- otherwise e.g. "[8/8] Verifying full
	// mode..." would read 100% the instant it starts printing, before the
	// up-to-30s verification loop behind it has even begun. Also the single
	// point that turns marquee mode back off, so any step-boundary line
	// (including the very next numbered marker after a marquee-started step)
	// naturally ends the animation without a second, step-specific trigger.
	updateProgress := func(current, total int) {
		if total <= 0 {
			return
		}
		if marqueeActive {
			marqueeActive = false
			setMarquee(false, 0)
		}
		percent := min(max(current-1, 0)*100/total, 100)
		procSendMessageW.Call(hProgressBar, pbmSetPos, uintptr(percent), 0)
		if current <= 0 {
			state.setStatus(strStatusWorking)
			return
		}
		avgPerStep := time.Since(startTime) / time.Duration(current)
		remaining := avgPerStep * time.Duration(total-current)
		state.setStatus(fmt.Sprintf("%d%% הושלמו — נותרו עוד כ-%s", percent, formatEtaHebrew(remaining)))
	}
	// startMarquee begins the animated pulse for a step known to run long
	// with no intermediate stdout of its own. The ETA text is deliberately
	// not updated while marqueeing (it'd be a wrong equal-weighting guess
	// for exactly the steps that break that assumption the most) -- a plain
	// "still working" message replaces it until updateProgress runs again.
	startMarquee := func() {
		if !marqueeActive {
			marqueeActive = true
			setMarquee(true, 0)
			state.setStatus(strStatusMarquee)
		}
	}

	scanner := bufio.NewScanner(pr)
	var lastLines []string
	for scanner.Scan() {
		line := scanner.Text()
		state.appendLog(translateLogLine(line))
		lastLines = append(lastLines, line)

		if installMode {
			if m := installStepRe.FindStringSubmatch(line); m != nil {
				cur, _ := strconv.Atoi(m[1])
				tot, _ := strconv.Atoi(m[2])
				updateProgress(cur, tot)
				if cur == 5 || cur == 8 {
					startMarquee()
				}
			} else if marqueeActive && strings.Contains(line, "Registering autostart...") {
				// Step 8 ("Verifying full mode...") has no next numbered
				// marker to naturally end its marquee pulse -- this line is
				// pinger-setup's own next line once that verification loop
				// succeeds (cmd_install.go), so it's the completion signal.
				marqueeActive = false
				setMarquee(false, 95)
				state.setStatus(strStatusWorking)
			}
		} else if nextUninstallStep < len(uninstallSteps) && strings.Contains(line, uninstallSteps[nextUninstallStep]) {
			nextUninstallStep++
			updateProgress(nextUninstallStep, len(uninstallSteps))
			if nextUninstallStep == 1 {
				startMarquee()
			}
		}

		postRefresh()
	}
	waitErr := cmd.Wait()

	if waitErr != nil {
		state.appendLog("ERROR: pinger-setup.exe exited with an error: " + waitErr.Error())
		finishRun(false, "")
		return
	}

	var appURL string
	for _, line := range lastLines {
		if strings.HasPrefix(strings.TrimSpace(line), "URL: ") {
			appURL = strings.TrimPrefix(strings.TrimSpace(line), "URL: ")
		}
	}
	finishRun(true, appURL)
}

func finishRun(ok bool, appURL string) {
	// Unconditional: if the subprocess errored out mid-marquee (e.g. failed
	// during step 5/8 or "Stopping services"), nothing else would ever turn
	// the animation off, and the bar would keep pulsing forever next to a
	// "failed" status.
	setMarquee(false, 0)

	state.mu.Lock()
	state.running = false
	state.finished = true
	if ok {
		state.status = strStatusDone
	} else {
		state.status = strStatusFailed
	}
	state.mu.Unlock()
	postRefresh()

	if ok {
		procSendMessageW.Call(hProgressBar, pbmSetPos, 100, 0)
	}
	if ok && appURL != "" {
		lastAppURL = appURL
		setWindowText(hUrlLabel, strUrlPrefix+appURL)
		procShowWindow.Call(hUrlLabel, swShow)
		openInBrowser(appURL)
	}
}

func main() {
	exePath, err := os.Executable()
	if err != nil {
		messageBox("Pingo Setup", "Could not determine this program's own location:\n"+err.Error(), mbOK|mbIconError)
		return
	}
	exeDir := filepath.Dir(exePath)
	pingerSetupPath = filepath.Join(exeDir, "pinger-setup.exe")
	payloadDir = filepath.Join(exeDir, "payload")

	if _, err := os.Stat(pingerSetupPath); err != nil {
		messageBox("Pingo Setup", "Setup files are missing.\n\nExpected to find pinger-setup.exe in this same folder:\n"+pingerSetupPath, mbOK|mbIconError)
		return
	}
	if _, err := os.Stat(payloadDir); err != nil {
		messageBox("Pingo Setup", "Setup files are missing.\n\nExpected to find a payload folder in this same folder:\n"+payloadDir, mbOK|mbIconError)
		return
	}

	buildWindow()

	var msg struct {
		hwnd    uintptr
		message uint32
		wParam  uintptr
		lParam  uintptr
		time    uint32
		pt      struct{ x, y int32 }
	}
	for {
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
	}
}
