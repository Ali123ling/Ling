package main

import (
	"math"
	"os"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"pomopet/sprite"
)

const appName = "PomoPet"

// Pet window layout in 96-DPI units.
const (
	petW     = 200
	petH     = 146
	petCell  = 7.0
	petTop   = 84
	bubL     = 8
	bubT     = 4
	bubR     = 192
	bubB     = 62
	keyColor = 0xFF00FF // transparent colour key
)

// timers / menu ids
const (
	tmrTick  = 1
	tmrClick = 2

	cmdToggle = 1001 + iota
	cmdReset
	cmdSkip
	cmdPanel
	cmdOnTop
	cmdAutostart
	cmdShowPet
	cmdExit
)

var (
	hInst    uintptr
	petHwnd  uintptr
	panHwnd  uintptr
	appIcon  uintptr
	scale    = 1.0
	cfg      Config
	cfgPath  string
	tm       Timer
	appStart = time.Now()

	shownTimer [3]bool // running, focus, part-way: as last shown in the panel

	alertMsg   string
	alertUntil time.Time

	dragging  bool
	dragMoved bool
	dragPt    POINT
	dragWin   RECT

	brushes            = map[uint32]uintptr{}
	fTime, fLabel, fTx uintptr
	lastTip            string
)

func sc(v int) int           { return int(math.Round(float64(v) * scale)) }
func scu(v int) uintptr      { return uintptr(sc(v)) }
func now() time.Time         { return time.Now() }
func saveCfg()               { _ = saveConfig(cfgPath, &cfg) }
func invalidate(h uintptr)   { pInvalidateRect.Call(h, 0, 0) }
func visible(h uintptr) bool { r, _, _ := pIsWindowVisible.Call(h); return r != 0 }

func brush(c uint32) uintptr {
	if b, ok := brushes[c]; ok {
		return b
	}
	b, _, _ := pCreateSolidBrush.Call(rgb(c))
	brushes[c] = b
	return b
}

func fill(dc uintptr, x, y, w, h int, c uint32) {
	r := RECT{int32(x), int32(y), int32(x + w), int32(y + h)}
	pFillRect.Call(dc, uintptr(unsafe.Pointer(&r)), brush(c))
}

func mkFont(px, weight int) uintptr { return mkFontEx(px, weight, 0) }

func mkFontEx(px, weight int, strike uintptr) uintptr {
	f, _, _ := pCreateFontW.Call(uintptr(-sc(px)), 0, 0, 0, uintptr(weight), 0, 0, strike,
		1 /*DEFAULT_CHARSET*/, 0, 0, 5 /*CLEARTYPE_QUALITY*/, 0, up("Segoe UI"))
	return f
}

func main() {
	runtime.LockOSThread()

	// single instance
	_, _, e := pCreateMutexW.Call(0, 0, up("Local\\PomoPetSingleInstance"))
	if e == syscall.Errno(183) { // ERROR_ALREADY_EXISTS
		pMessageBoxW.Call(0, up("PomoPet is already running — look for the little orange buddy on your desktop or in the tray."), up(appName), MB_ICONINFO)
		return
	}

	pSetProcessDPIAware.Call()
	dc, _, _ := pGetDC.Call(0)
	dpi, _, _ := pGetDeviceCaps.Call(dc, LOGPIXELSX)
	pReleaseDC.Call(0, dc)
	if dpi > 0 {
		scale = float64(dpi) / 96.0
	}

	hInst, _, _ = pGetModuleHandleW.Call(0)
	appIcon, _, _ = pLoadIconW.Call(hInst, up("APP"))
	if appIcon == 0 {
		appIcon, _, _ = pLoadIconW.Call(0, IDI_APP)
	}

	cfgPath = configPath()
	today = dayKey(now())
	cfg = loadConfig(cfgPath, today)
	cfg.rollStats(now())
	tm.Reset(&cfg)

	fTime = mkFont(24, 700)
	fLabel = mkFont(11, 700)
	fTx = mkFont(12, 400)

	createPet()
	createPanel()
	trayAdd()

	if len(cfg.Tasks) == 0 && !cfg.HasPos {
		showAlert("Hi! Double-click for tasks", 8*time.Second)
	}
	remindOverdue()

	var msg MSG
	for {
		r, _, _ := pGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		if panHwnd != 0 && visible(panHwnd) {
			if r, _, _ := pIsDialogMessageW.Call(panHwnd, uintptr(unsafe.Pointer(&msg))); r != 0 {
				continue
			}
		}
		pTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		pDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
	}
}

func registerClass(name string, proc uintptr, style uint32, bg uintptr) {
	cur, _, _ := pLoadCursorW.Call(0, IDC_ARROW)
	wc := WNDCLASSEXW{
		Style: style, WndProc: proc, Instance: hInst, Icon: appIcon, IconSm: appIcon,
		Cursor: cur, Background: bg, ClassName: u16(name),
	}
	wc.CbSize = uint32(unsafe.Sizeof(wc))
	pRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
}

// ======================= pet window =======================

func createPet() {
	registerClass("PomoPetWnd", syscall.NewCallback(petProc), CS_DBLCLKS, 0)
	x, y := cfg.PetX, cfg.PetY
	if !cfg.HasPos || !onScreen(x, y) {
		var wa RECT
		pSystemParametersInfoW.Call(SPI_GETWORKAREA, 0, uintptr(unsafe.Pointer(&wa)), 0)
		x = int(wa.R) - sc(petW) - sc(24)
		y = int(wa.B) - sc(petH) - sc(8)
	}
	ex := uintptr(WS_EX_LAYERED | WS_EX_TOOLWINDOW)
	if cfg.OnTop {
		ex |= WS_EX_TOPMOST
	}
	petHwnd, _, _ = pCreateWindowExW.Call(ex, up("PomoPetWnd"), up(appName), WS_POPUP,
		uintptr(x), uintptr(y), scu(petW), scu(petH), 0, 0, hInst, 0)
	pSetLayeredWindowAttributes.Call(petHwnd, rgb(keyColor), 0, LWA_COLORKEY)
	pShowWindow.Call(petHwnd, SW_SHOW)
	pSetTimer.Call(petHwnd, tmrTick, 100, 0)
}

func onScreen(x, y int) bool {
	vx, _, _ := pGetSystemMetrics.Call(SM_XVIRTUAL)
	vy, _, _ := pGetSystemMetrics.Call(SM_YVIRTUAL)
	vw, _, _ := pGetSystemMetrics.Call(SM_CXVIRTUAL)
	vh, _, _ := pGetSystemMetrics.Call(SM_CYVIRTUAL)
	l, t := int(int32(vx)), int(int32(vy))
	return x > l-sc(petW)/2 && y > t-sc(20) && x < l+int(vw)-sc(petW)/2 && y < t+int(vh)-sc(petH)/2
}

func petState(n time.Time) sprite.State {
	switch {
	case n.Before(alertUntil):
		return sprite.Alert
	case tm.Running && tm.Phase == PhaseFocus:
		return sprite.Focus
	case tm.Running:
		return sprite.Break
	case tm.Remaining < cfg.dur(tm.Phase):
		return sprite.Paused
	}
	return sprite.Idle
}

func petProc(hwnd uintptr, msg uint32, wp, lp uintptr) uintptr {
	switch msg {
	case WM_ERASEBKGND:
		return 1
	case WM_PAINT:
		paintPet(hwnd)
		return 0
	case WM_TIMER:
		if wp == tmrClick {
			pKillTimer.Call(hwnd, tmrClick)
			toggle()
			return 0
		}
		onTick()
		return 0
	case WM_LBUTTONDOWN:
		dragging, dragMoved = true, false
		dragPt = cursorPos()
		dragWin = windowRect(hwnd)
		pSetCapture.Call(hwnd)
		return 0
	case WM_MOUSEMOVE:
		if dragging {
			p := cursorPos()
			dx, dy := int(p.X-dragPt.X), int(p.Y-dragPt.Y)
			if abs(dx) > 3 || abs(dy) > 3 {
				dragMoved = true
			}
			if dragMoved {
				pSetWindowPos.Call(hwnd, 0, uintptr(int(dragWin.L)+dx), uintptr(int(dragWin.T)+dy), 0, 0,
					SWP_NOSIZE|SWP_NOZORDER|SWP_NOACTIVATE)
			}
		}
		return 0
	case WM_LBUTTONUP:
		if dragging {
			dragging = false
			pReleaseCapture.Call()
			if dragMoved {
				r := windowRect(hwnd)
				cfg.PetX, cfg.PetY, cfg.HasPos = int(r.L), int(r.T), true
				saveCfg()
			} else {
				dt, _, _ := pGetDoubleClickTime.Call()
				pSetTimer.Call(hwnd, tmrClick, dt, 0)
			}
		}
		return 0
	case WM_LBUTTONDBLCLK:
		pKillTimer.Call(hwnd, tmrClick)
		showPanel()
		return 0
	case WM_CAPTURECHANGED:
		dragging = false
		return 0
	case WM_RBUTTONUP:
		showMenu(hwnd, false)
		return 0
	case WM_TRAY:
		switch uint32(lp) {
		case WM_LBUTTONUP:
			showPet(true)
		case WM_LBUTTONDBLCLK:
			showPanel()
		case WM_RBUTTONUP:
			showMenu(hwnd, true)
		}
		return 0
	case WM_QUERYENDSESSION:
		saveCfg()
		return 1
	case WM_DESTROY:
		trayDelete()
		saveCfg()
		pPostQuitMessage.Call(0)
		return 0
	}
	r, _, _ := pDefWindowProcW.Call(hwnd, uintptr(msg), wp, lp)
	return r
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// remindOverdue points out unfinished tasks from earlier days, but never in
// the middle of a session.
func remindOverdue() {
	if n := cfg.overdue(today); n > 0 && !tm.Running {
		showAlert(strconv.Itoa(n)+" unfinished from earlier", 10*time.Second)
	}
}

func onTick() {
	n := now()
	if d := dayKey(n); d != today {
		newDay(d)
	}
	if tm.Running && tm.Left(n) <= 0 {
		finishPhase(true)
	}
	if visible(petHwnd) {
		invalidate(petHwnd)
	}
	trayTip()
	if panHwnd != 0 && visible(panHwnd) {
		updateStats()
		if s := [3]bool{tm.Running, tm.Phase == PhaseFocus, tm.Remaining < cfg.dur(tm.Phase)}; s != shownTimer {
			shownTimer = s // the subtask's Start button says Pause / Resume
			refreshSubs()
		}
	}
}

func toggle() {
	n := now()
	alertUntil = time.Time{}
	if tm.Running {
		tm.Pause(n)
	} else {
		tm.Start(n)
	}
	invalidate(petHwnd)
}

func finishPhase(completed bool) {
	prev := tm.Phase
	next := tm.Advance(&cfg, completed, now())
	saveCfg()
	refreshPanel()
	if !completed {
		alertUntil = time.Time{}
		invalidate(petHwnd)
		return
	}
	var title, body string
	if prev == PhaseFocus {
		mins := cfg.ShortMin
		if next == PhaseLong {
			mins = cfg.LongMin
		}
		title = "Focus session complete!"
		body = "Time for a " + strconv.Itoa(mins) + "-minute break. Stand up, stretch, drink some water."
		showAlert("Break time! Rest "+strconv.Itoa(mins)+" min", 12*time.Second)
		if cfg.AutoBreak {
			tm.Start(now())
		}
	} else {
		title = "Break is over"
		body = "Ready for another " + strconv.Itoa(cfg.FocusMin) + "-minute focus session?"
		if cfg.AutoFocus {
			showAlert("Back to it! Focus started", 10*time.Second)
			tm.Start(now())
		} else {
			showAlert("Break over: click to focus", 12*time.Second)
		}
	}
	showPet(true)
	if cfg.Sound {
		pMessageBeep.Call(MB_ICONASTERISK)
	}
	trayBalloon(title, body)
}

func showAlert(msg string, d time.Duration) {
	alertMsg = msg
	alertUntil = now().Add(d)
	invalidate(petHwnd)
}

func showPet(show bool) {
	if show {
		pShowWindow.Call(petHwnd, SW_SHOW)
		z := HWND_TOPMOST
		if !cfg.OnTop {
			z = 0
		}
		pSetWindowPos.Call(petHwnd, z, 0, 0, 0, 0, SWP_NOMOVE|SWP_NOSIZE|SWP_NOACTIVATE)
	} else {
		pShowWindow.Call(petHwnd, SW_HIDE)
	}
}

// paintBuffered draws a window off-screen and copies it over in one go.
func paintBuffered(hwnd uintptr, w, h int, draw func(dc uintptr)) {
	var ps PAINTSTRUCT
	hdc, _, _ := pBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
	mdc, _, _ := pCreateCompatibleDC.Call(hdc)
	bmp, _, _ := pCreateCompatibleBitmap.Call(hdc, uintptr(w), uintptr(h))
	oldBmp, _, _ := pSelectObject.Call(mdc, bmp)
	pSetBkMode.Call(mdc, TRANSPARENT)
	draw(mdc)
	pBitBlt.Call(hdc, 0, 0, uintptr(w), uintptr(h), mdc, 0, 0, SRCCOPY)
	pSelectObject.Call(mdc, oldBmp)
	pDeleteObject.Call(bmp)
	pDeleteDC.Call(mdc)
	pEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
}

func paintPet(hwnd uintptr) {
	w, h := sc(petW), sc(petH)
	paintBuffered(hwnd, w, h, func(dc uintptr) {
		fill(dc, 0, 0, w, h, keyColor)
		n := now()
		drawBubble(dc, n)
		t := n.Sub(appStart).Seconds()
		p := petCell * scale
		x0 := (w - int(sprite.BodyW*p)) / 2
		sprite.Draw(func(x, y, ww, hh int, c uint32) { fill(dc, x, y, ww, hh, c) }, x0, sc(petTop), p, petState(n), t)
	})
}

func drawText(dc uintptr, s string, font uintptr, color uint32, l, t, r, b int, flags uint32) {
	old, _, _ := pSelectObject.Call(dc, font)
	pSetTextColor.Call(dc, rgb(color))
	rc := RECT{int32(sc(l)), int32(sc(t)), int32(sc(r)), int32(sc(b))}
	ws, _ := syscall.UTF16FromString(s)
	pDrawTextW.Call(dc, uintptr(unsafe.Pointer(&ws[0])), uintptr(len(ws)-1), uintptr(unsafe.Pointer(&rc)),
		uintptr(flags|DT_SINGLELINE|DT_VCENTER|DT_NOPREFIX|DT_END_ELLIPSIS))
	pSelectObject.Call(dc, old)
}

func drawBubble(dc uintptr, n time.Time) {
	const ink = 0x2B2622
	pen, _, _ := pCreatePen.Call(0, scu(2), rgb(ink))
	oldPen, _, _ := pSelectObject.Call(dc, pen)
	oldBr, _, _ := pSelectObject.Call(dc, brush(0xFFFFFF))
	pRoundRect.Call(dc, scu(bubL), scu(bubT), scu(bubR), scu(bubB), scu(16), scu(16))
	cx := petW / 2
	pts := []POINT{{int32(sc(cx - 8)), int32(sc(bubB - 2))}, {int32(sc(cx + 8)), int32(sc(bubB - 2))}, {int32(sc(cx)), int32(sc(bubB + 9))}}
	pPolygon.Call(dc, uintptr(unsafe.Pointer(&pts[0])), 3)
	fill(dc, sc(cx-5), sc(bubB-5), sc(10), sc(5), 0xFFFFFF)
	pSelectObject.Call(dc, oldBr)
	pSelectObject.Call(dc, oldPen)
	pDeleteObject.Call(pen)

	full := cfg.dur(tm.Phase)
	left := tm.Left(n)
	idle := !tm.Running && left >= full
	paused := !tm.Running && !idle

	accent := uint32(0xD97757)
	switch tm.Phase {
	case PhaseShort:
		accent = 0x3E9A62
	case PhaseLong:
		accent = 0x3B78C4
	}
	label := tm.Phase.Label()
	labelColor := accent
	if paused {
		label = "PAUSED"
		labelColor = 0x8A8F98
	}

	drawText(dc, fmtClock(left), fTime, ink, 20, 8, 110, 36, DT_LEFT)
	drawText(dc, label, fLabel, labelColor, 100, 10, 180, 24, DT_RIGHT)

	// cycle dots: sessions done toward the long break
	nd := cfg.LongEvery
	if nd > 8 {
		nd = 8
	}
	for i := 0; i < nd; i++ {
		x := 180 - (nd-i)*9 + 2
		c := uint32(0xE2DED9)
		if i < tm.Cycle {
			c = 0xD97757
		}
		fill(dc, sc(x), sc(27), sc(6), sc(6), c)
	}

	var line string
	lineColor := uint32(0x5A524C)
	switch {
	case n.Before(alertUntil):
		line, lineColor = alertMsg, accent
	case idle && tm.Phase != PhaseFocus:
		line = "Click me to start your break"
	case idle && cfg.currentTask() == nil:
		line = "Click: start · Right-click: menu"
	case cfg.currentSub() != nil && tm.Phase == PhaseFocus:
		line = "Now: " + cfg.currentSub().Text
	case cfg.currentTask() != nil && tm.Phase == PhaseFocus:
		line = "Now: " + cfg.currentTask().Text
	case tm.Phase != PhaseFocus:
		line = "Relax, stretch, look away ~"
	default:
		line = "Stay focused!"
	}
	drawText(dc, line, fTx, lineColor, 20, 36, 180, 50, DT_LEFT)

	// progress bar
	bx, bw := 20, 160
	fill(dc, sc(bx), sc(52), sc(bw), sc(4), 0xEEEAE6)
	if full > 0 {
		pw := int(float64(sc(bw)) * (1 - float64(left)/float64(full)))
		fill(dc, sc(bx), sc(52), pw, sc(4), accent)
	}
}

// ======================= menus / tray =======================

func showMenu(hwnd uintptr, fromTray bool) {
	m, _, _ := pCreatePopupMenu.Call()
	add := func(id int, text string, flags uintptr) { pAppendMenuW.Call(m, flags, uintptr(id), up(text)) }
	sep := func() { pAppendMenuW.Call(m, MF_SEPARATOR, 0, 0) }
	full := cfg.dur(tm.Phase)
	switch {
	case tm.Running:
		add(cmdToggle, "Pause", MF_STRING)
	case tm.Remaining < full:
		add(cmdToggle, "Resume", MF_STRING)
	default:
		add(cmdToggle, "Start "+strings.ToLower(tm.Phase.Label()), MF_STRING)
	}
	add(cmdReset, "Reset this session", MF_STRING)
	if tm.Phase == PhaseFocus {
		add(cmdSkip, "Skip to break", MF_STRING)
	} else {
		add(cmdSkip, "Skip break", MF_STRING)
	}
	sep()
	add(cmdPanel, "Tasks, calendar && settings…", MF_STRING)
	chk := func(b bool) uintptr {
		if b {
			return MF_CHECKED
		}
		return 0
	}
	if fromTray {
		add(cmdShowPet, "Show pet on desktop", chk(visible(petHwnd)))
	} else {
		add(cmdShowPet, "Hide pet (keep in tray)", MF_STRING)
	}
	add(cmdOnTop, "Always on top", chk(cfg.OnTop))
	add(cmdAutostart, "Start with Windows", chk(autostartEnabled()))
	sep()
	add(cmdExit, "Exit", MF_STRING)

	p := cursorPos()
	pSetForegroundWindow.Call(hwnd)
	id, _, _ := pTrackPopupMenu.Call(m, TPM_RETURNCMD|TPM_RIGHTBUTTON, uintptr(p.X), uintptr(p.Y), 0, hwnd, 0)
	pDestroyMenu.Call(m)
	pPostMessageW.Call(hwnd, 0, 0, 0) // per MSDN, so the menu closes properly from the tray

	switch int(id) {
	case cmdToggle:
		toggle()
	case cmdReset:
		tm.Reset(&cfg)
		alertUntil = time.Time{}
	case cmdSkip:
		finishPhase(false)
	case cmdPanel:
		showPanel()
	case cmdShowPet:
		showPet(!visible(petHwnd))
	case cmdOnTop:
		cfg.OnTop = !cfg.OnTop
		z := HWND_NOTOPMOST
		if cfg.OnTop {
			z = HWND_TOPMOST
		}
		pSetWindowPos.Call(petHwnd, z, 0, 0, 0, 0, SWP_NOMOVE|SWP_NOSIZE|SWP_NOACTIVATE)
		saveCfg()
	case cmdAutostart:
		setAutostart(!autostartEnabled())
	case cmdExit:
		saveCfg()
		pDestroyWindowCall(petHwnd)
	}
	invalidate(petHwnd)
}

var pDestroyWindow = user32.NewProc("DestroyWindow")

func pDestroyWindowCall(h uintptr) { pDestroyWindow.Call(h) }

func trayData() *NOTIFYICONDATAW {
	d := &NOTIFYICONDATAW{Hwnd: petHwnd, UID: 1}
	d.CbSize = uint32(unsafe.Sizeof(*d))
	return d
}

func trayAdd() {
	d := trayData()
	d.UFlags = NIF_MESSAGE | NIF_ICON | NIF_TIP
	d.UCallbackMessage = WM_TRAY
	d.HIcon = appIcon
	copyU16(d.SzTip[:], appName)
	pShellNotifyIconW.Call(NIM_ADD, uintptr(unsafe.Pointer(d)))
}

func trayDelete() { pShellNotifyIconW.Call(NIM_DELETE, uintptr(unsafe.Pointer(trayData()))) }

func trayTip() {
	n := now()
	s := appName + " — " + strings.ToLower(tm.Phase.Label()) + " " + fmtClock(tm.Left(n))
	if !tm.Running {
		s += " (stopped)"
	}
	if s == lastTip {
		return
	}
	lastTip = s
	d := trayData()
	d.UFlags = NIF_TIP
	copyU16(d.SzTip[:], s)
	pShellNotifyIconW.Call(NIM_MODIFY, uintptr(unsafe.Pointer(d)))
}

func trayBalloon(title, body string) {
	d := trayData()
	d.UFlags = NIF_INFO
	d.DwInfoFlags = NIIF_INFO
	copyU16(d.SzInfoTitle[:], title)
	copyU16(d.SzInfo[:], body)
	pShellNotifyIconW.Call(NIM_MODIFY, uintptr(unsafe.Pointer(d)))
}

// ======================= autostart (HKCU Run) =======================

const runKey = `Software\Microsoft\Windows\CurrentVersion\Run`

func openRun(access uintptr) (uintptr, bool) {
	var k uintptr
	r, _, _ := pRegOpenKeyExW.Call(HKEY_CURRENT_USER, up(runKey), 0, access, uintptr(unsafe.Pointer(&k)))
	return k, r == 0
}

func autostartEnabled() bool {
	k, ok := openRun(KEY_QUERY_VALUE)
	if !ok {
		return false
	}
	defer pRegCloseKey.Call(k)
	r, _, _ := pRegQueryValueExW.Call(k, up(appName), 0, 0, 0, 0)
	return r == 0
}

func setAutostart(on bool) {
	k, ok := openRun(KEY_SET_VALUE)
	if !ok {
		return
	}
	defer pRegCloseKey.Call(k)
	if !on {
		pRegDeleteValueW.Call(k, up(appName))
		return
	}
	exe, err := os.Executable()
	if err != nil {
		return
	}
	v, _ := syscall.UTF16FromString(`"` + exe + `"`)
	pRegSetValueExW.Call(k, up(appName), 0, REG_SZ, uintptr(unsafe.Pointer(&v[0])), uintptr(len(v)*2))
}
