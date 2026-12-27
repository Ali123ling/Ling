package main

import (
	"strconv"
	"strings"
	"syscall"
	"unsafe"
)

// The panel: a collapsible side bar with the calendar and timer settings, the
// selected day's main tasks, and the subtasks of the selected task next to
// them. The calendar, lists and priority picker are custom-drawn child windows.

const (
	idFocus     = 101
	idShort     = 102
	idLong      = 103
	idEvery     = 104
	idAutoBreak = 105
	idAutoFocus = 106
	idSound     = 107
	idApply     = 108
	idTaskEdit  = 201
	idAdd       = 202
	idList      = 203
	idCurrent   = 204
	idDone      = 205
	idDelete    = 206
	idClearDone = 207
	idNextDay   = 208
	idMoveAll   = 209
	idPick      = 210
	idStats     = 301
	idCal       = 302
	idHeading   = 303
	idToday     = 304
	idOverdue   = 305
	idSide      = 306
	idPrevDay   = 307
	idNextView  = 308
	idSubHead   = 401
	idSubEdit   = 402
	idSubAdd    = 403
	idSubList   = 404
	idSubStart  = 405
	idSubDone   = 406
	idSubDelete = 407

	panW, panH   = 1096, 546
	sideW        = 316 // what hiding the calendar side bar saves
	calW, calH   = 300, 262
	calHead      = 34 // month title
	calWeek      = 20 // weekday names
	pickW, pickH = 352, 26
)

const (
	cInk    = 0x2B2622
	cMuted  = 0x6F6760
	cLine   = 0xDDD8D2
	cAccent = 0xD97757
	cDeep   = 0xB4532F // accent, dark enough for text on white
)

var (
	uiFont, uiBold, uiStrike, uiSmall uintptr

	ctl       = map[int]uintptr{}
	lastStats string

	today     string // current local date
	viewDay   string // day shown in the list and selected in the calendar
	weekStart int
	newPrio   = PrioMedium

	placed []placedCtl
)

// placedCtl remembers where a control goes, so the side bar can collapse.
type placedCtl struct {
	hwnd       uintptr
	x, y, w, h int
	side       bool // part of the side bar
}

func createPanel() {
	uiFont = mkFont(14, 400)
	uiBold = mkFont(16, 700)
	uiSmall = mkFont(12, 400)
	uiStrike = mkFontEx(14, 400, 1)
	viewDay = today
	initLists()
	var loc [4]uint16
	pGetLocaleInfoW.Call(LOCALE_USER_DEFAULT, LOCALE_IFIRSTDAYOFWEEK, uintptr(unsafe.Pointer(&loc[0])), 4)
	if loc[0] >= '0' && loc[0] <= '6' {
		weekStart = int(loc[0] - '0')
	}

	white, _, _ := pGetStockObject.Call(WHITE_BRUSH)
	registerClass("PomoPetPanel", syscall.NewCallback(panelProc), 0, white)
	registerClass("PomoPetCal", syscall.NewCallback(calProc), 0, 0)
	registerClass("PomoPetPick", syscall.NewCallback(pickProc), 0, 0)
	registerClass("PomoPetList", syscall.NewCallback(listProc), CS_DBLCLKS, 0)

	panHwnd, _, _ = pCreateWindowExW.Call(WS_EX_CONTROLPARENT, up("PomoPetPanel"), up(appName+" — Tasks, Calendar & Settings"), panStyle,
		0x80000000, 0x80000000, 100, 100, 0, 0, hInst, 0) // CW_USEDEFAULT; sized by layoutPanel

	side := false
	c := func(id int, class, text string, style uint32, ex uintptr, x, y, w, h int) uintptr {
		hw, _, _ := pCreateWindowExW.Call(ex, up(class), up(text), uintptr(WS_CHILD|WS_VISIBLE|style),
			scu(x), scu(y), scu(w), scu(h), panHwnd, uintptr(id), hInst, 0)
		sendMsg(hw, WM_SETFONT, uiFont, 1)
		placed = append(placed, placedCtl{hw, x, y, w, h, side})
		if id > 0 {
			ctl[id] = hw
		}
		return hw
	}
	num := func(id int, label string, x int) {
		c(0, "STATIC", label, 0, 0, x, 312, 88, 18)
		c(id, "EDIT", "", WS_TABSTOP|ES_NUMBER|ES_AUTOHSCROLL, WS_EX_CLIENTEDGE, x, 331, 60, 24)
	}

	// top bar
	c(idSide, "BUTTON", "", WS_TABSTOP, 0, 328, 10, 104, 26)
	c(idPrevDay, "BUTTON", "<", WS_TABSTOP, 0, 440, 10, 28, 26)
	c(idNextView, "BUTTON", ">", WS_TABSTOP, 0, 472, 10, 28, 26)
	sendMsg(c(idHeading, "STATIC", "", 0, 0, 510, 13, 380, 24), WM_SETFONT, uiBold, 1)
	c(idToday, "BUTTON", "Go to today", WS_TABSTOP, 0, 984, 10, 100, 26)

	// main tasks
	te := c(idTaskEdit, "EDIT", "", WS_TABSTOP|ES_AUTOHSCROLL, WS_EX_CLIENTEDGE, 328, 44, 340, 26)
	sendMsg(te, EM_SETCUEBANNER, 1, up("Add a main task"))
	c(idAdd, "BUTTON", "Add", WS_TABSTOP|BS_DEFPUSHBUTTON, 0, 676, 43, 72, 28)
	c(idPick, "PomoPetPick", "", WS_TABSTOP, 0, 328, 76, pickW, pickH)
	c(idList, "PomoPetList", "", WS_TABSTOP|WS_VSCROLL|WS_BORDER, 0, 328, 110, 420, 324)
	c(idCurrent, "BUTTON", "Work on this", WS_TABSTOP, 0, 328, 442, 92, 28)
	c(idDone, "BUTTON", "Done / undo", WS_TABSTOP, 0, 424, 442, 88, 28)
	c(idNextDay, "BUTTON", "To next day", WS_TABSTOP, 0, 516, 442, 88, 28)
	c(idDelete, "BUTTON", "Delete", WS_TABSTOP, 0, 608, 442, 56, 28)
	c(idClearDone, "BUTTON", "Clear done", WS_TABSTOP, 0, 668, 442, 80, 28)
	c(idMoveAll, "BUTTON", "", WS_TABSTOP, 0, 328, 476, 420, 28)

	// subtasks of the selected task
	sendMsg(c(idSubHead, "STATIC", "", 0, 0, 764, 48, 320, 24), WM_SETFONT, uiBold, 1)
	se := c(idSubEdit, "EDIT", "", WS_TABSTOP|ES_AUTOHSCROLL, WS_EX_CLIENTEDGE, 764, 76, 240, 26)
	sendMsg(se, EM_SETCUEBANNER, 1, up("Break it down: add a subtask"))
	c(idSubAdd, "BUTTON", "Add", WS_TABSTOP, 0, 1012, 75, 72, 28)
	c(idSubList, "PomoPetList", "", WS_TABSTOP|WS_VSCROLL|WS_BORDER, 0, 764, 110, 320, 324)
	c(idSubStart, "BUTTON", "Start / pause", WS_TABSTOP, 0, 764, 442, 112, 28)
	c(idSubDone, "BUTTON", "Done / undo", WS_TABSTOP, 0, 882, 442, 112, 28)
	c(idSubDelete, "BUTTON", "Delete", WS_TABSTOP, 0, 1000, 442, 84, 28)
	c(idOverdue, "BUTTON", "", WS_TABSTOP, 0, 764, 476, 320, 28)
	c(idStats, "STATIC", "", 0, 0, 330, 516, 740, 22)

	// side bar: calendar and timer
	side = true
	c(idCal, "PomoPetCal", "", WS_TABSTOP, 0, 12, 10, calW, calH)
	c(0, "BUTTON", "Timer (minutes)", BS_GROUPBOX, 0, 12, 290, 300, 190)
	num(idFocus, "Focus", 26)
	num(idShort, "Short break", 118)
	num(idLong, "Long break", 210)
	c(0, "STATIC", "Long break after", 0, 0, 26, 367, 122, 20)
	c(idEvery, "EDIT", "", WS_TABSTOP|ES_NUMBER|ES_AUTOHSCROLL, WS_EX_CLIENTEDGE, 150, 363, 40, 24)
	c(0, "STATIC", "focus sessions", 0, 0, 196, 367, 110, 20)
	c(idAutoBreak, "BUTTON", "Start break automatically", BS_AUTOCHECKBOX|WS_TABSTOP, 0, 26, 394, 270, 22)
	c(idAutoFocus, "BUTTON", "Start next focus automatically", BS_AUTOCHECKBOX|WS_TABSTOP, 0, 26, 417, 270, 22)
	c(idSound, "BUTTON", "Sound", BS_AUTOCHECKBOX|WS_TABSTOP, 0, 26, 442, 90, 22)
	c(idApply, "BUTTON", "Save", WS_TABSTOP, 0, 216, 442, 82, 28)

	layoutPanel()
	loadSettingsIntoPanel()
	refreshPanel()
}

const panStyle = uintptr(WS_CAPTION | WS_SYSMENU | WS_MINIMIZEBOX)

// layoutPanel shows or hides the side bar and fits the window to what is left.
func layoutPanel() {
	shift, label, cmd := 0, "Hide calendar", uintptr(SW_SHOW)
	if cfg.HideCal {
		shift, label, cmd = sideW, "Show calendar", SW_HIDE
	}
	setText(ctl[idSide], label)
	for _, p := range placed {
		if p.side {
			pShowWindow.Call(p.hwnd, cmd)
		} else {
			pSetWindowPos.Call(p.hwnd, 0, scu(p.x-shift), scu(p.y), 0, 0, SWP_NOSIZE|SWP_NOZORDER|SWP_NOACTIVATE)
		}
	}
	rc := RECT{0, 0, int32(sc(panW - shift)), int32(sc(panH))}
	pAdjustWindowRectEx.Call(uintptr(unsafe.Pointer(&rc)), panStyle, 0, WS_EX_CONTROLPARENT)
	w, h := rc.R-rc.L, rc.B-rc.T

	// growing must not push the window off its screen
	pos := windowRect(panHwnd)
	mon, _, _ := pMonitorFromWindow.Call(panHwnd, 2 /*MONITOR_DEFAULTTONEAREST*/)
	mi := MONITORINFO{CbSize: uint32(unsafe.Sizeof(MONITORINFO{}))}
	if ok, _, _ := pGetMonitorInfoW.Call(mon, uintptr(unsafe.Pointer(&mi))); ok != 0 {
		pos.L = max(mi.Work.L, min(pos.L, mi.Work.R-w))
		pos.T = max(mi.Work.T, min(pos.T, mi.Work.B-h))
	}
	pSetWindowPos.Call(panHwnd, 0, uintptr(pos.L), uintptr(pos.T), uintptr(w), uintptr(h), SWP_NOZORDER|SWP_NOACTIVATE)
	invalidate(panHwnd)
}

func plural(n int, one string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + one + "s"
}

func shortDay(day string) string { return dayTime(day).Format("2 Jan") }

// dayName reads naturally in a heading: "Today · Wed, 23 Dec 2026".
func dayName(day string) string {
	s := dayTime(day).Format("Mon, 2 Jan 2006")
	switch day {
	case today:
		return "Today · " + s
	case addDays(today, 1):
		return "Tomorrow · " + s
	case addDays(today, -1):
		return "Yesterday · " + s
	}
	return s
}

func enable(id int, on bool) {
	if !on && hasFocus(ctl[id]) {
		pSetFocus.Call(ctl[idList]) // a disabled or hidden control must not keep the keyboard
	}
	v := uintptr(0)
	if on {
		v = 1
	}
	pEnableWindow.Call(ctl[id], v)
}

func show(id int, on bool) {
	if !on && hasFocus(ctl[id]) {
		pSetFocus.Call(ctl[idList]) // a disabled or hidden control must not keep the keyboard
	}
	v := uintptr(SW_HIDE)
	if on {
		v = SW_SHOW
	}
	pShowWindow.Call(ctl[id], v)
}

// refreshPanel redraws everything that depends on the tasks or viewed day.
func refreshPanel() {
	if panHwnd == 0 {
		return
	}
	setText(ctl[idHeading], dayName(viewDay))
	show(idToday, viewDay != today)
	open := cfg.openCount(viewDay)
	next := addDays(viewDay, 1)
	target := shortDay(next)
	if next == today {
		target = "today"
	} else if viewDay == today {
		target = "tomorrow"
	}
	if open > 0 {
		setText(ctl[idMoveAll], "Move "+strconv.Itoa(open)+" unfinished to "+target)
	} else {
		setText(ctl[idMoveAll], "Nothing unfinished on this day")
	}
	enable(idMoveAll, open > 0)
	late := cfg.overdue(today)
	show(idOverdue, late > 0)
	setText(ctl[idOverdue], "Bring "+strconv.Itoa(late)+" unfinished from earlier to today")
	refreshLists()
	invalidate(ctl[idCal])
	updateStats()
	invalidate(petHwnd)
}

func changed() {
	saveCfg()
	refreshPanel()
}

func setViewDay(day string) {
	if day != viewDay {
		cancelDrags()
		viewDay = day
		taskList.sel, taskList.scroll = 0, 0
		selectDefault()
	}
	refreshPanel()
}

// newDay runs when the clock passes midnight (or the PC wakes on a later day).
func newDay(day string) {
	wasToday := viewDay == today
	today = day
	cfg.rollStats(now())
	cfg.fixCurrent(today)
	saveCfg()
	if wasToday {
		setViewDay(today)
	} else {
		refreshPanel()
	}
	remindOverdue()
}

func updateStats() {
	cfg.rollStats(now())
	s := "Today: " + plural(cfg.TodayCount, "focus session") + " (" + strconv.Itoa(cfg.TodayMin) +
		" min)   ·   " + plural(cfg.openCount(today), "open task")
	if s != lastStats {
		lastStats = s
		setText(ctl[idStats], s)
	}
}

func addTaskFromEdit() {
	s := strings.TrimSpace(getText(ctl[idTaskEdit]))
	if s == "" {
		return
	}
	taskList.sel = cfg.addTask(s, viewDay, newPrio, today)
	setText(ctl[idTaskEdit], "")
	changed()
	taskList.reveal()
	pSetFocus.Call(ctl[idTaskEdit])
}

func showPanel() {
	selectDefault()
	loadSettingsIntoPanel()
	refreshPanel()
	pShowWindow.Call(panHwnd, SW_RESTORE)
	pShowWindow.Call(panHwnd, SW_SHOW)
	pSetForegroundWindow.Call(panHwnd)
	pSetFocus.Call(ctl[idTaskEdit])
}

// ---- timer settings ----

func setChecked(id int, b bool) {
	v := uintptr(0)
	if b {
		v = 1
	}
	sendMsg(ctl[id], BM_SETCHECK, v, 0)
}

func checked(id int) bool { return sendMsg(ctl[id], BM_GETCHECK, 0, 0) == 1 }

func loadSettingsIntoPanel() {
	setText(ctl[idFocus], strconv.Itoa(cfg.FocusMin))
	setText(ctl[idShort], strconv.Itoa(cfg.ShortMin))
	setText(ctl[idLong], strconv.Itoa(cfg.LongMin))
	setText(ctl[idEvery], strconv.Itoa(cfg.LongEvery))
	setChecked(idAutoBreak, cfg.AutoBreak)
	setChecked(idAutoFocus, cfg.AutoFocus)
	setChecked(idSound, cfg.Sound)
}

func applySettings() {
	num := func(id, def int) int {
		v, err := strconv.Atoi(strings.TrimSpace(getText(ctl[id])))
		if err != nil {
			return def
		}
		return v
	}
	oldFull := cfg.dur(tm.Phase)
	cfg.FocusMin = num(idFocus, cfg.FocusMin)
	cfg.ShortMin = num(idShort, cfg.ShortMin)
	cfg.LongMin = num(idLong, cfg.LongMin)
	cfg.LongEvery = num(idEvery, cfg.LongEvery)
	cfg.AutoBreak = checked(idAutoBreak)
	cfg.AutoFocus = checked(idAutoFocus)
	cfg.Sound = checked(idSound)
	cfg.sanitize()
	// a session that hasn't started yet picks up the new length immediately
	if !tm.Running && tm.Remaining >= oldFull {
		tm.Reset(&cfg)
	}
	if tm.Cycle >= cfg.LongEvery {
		tm.Cycle = 0
	}
	saveCfg()
	loadSettingsIntoPanel()
	showAlert("Settings saved!", 3e9)
}

// ---- panel window ----

func panelProc(hwnd uintptr, msg uint32, wp, lp uintptr) uintptr {
	switch msg {
	case WM_COMMAND:
		onCommand(hwnd, int(wp&0xFFFF))
		return 0
	case WM_CTLCOLORSTATIC:
		pSetBkMode.Call(wp, TRANSPARENT)
		b, _, _ := pGetStockObject.Call(WHITE_BRUSH)
		return b
	case WM_CLOSE:
		cancelDrags()
		pShowWindow.Call(hwnd, SW_HIDE)
		return 0
	}
	r, _, _ := pDefWindowProcW.Call(hwnd, uintptr(msg), wp, lp)
	return r
}

func onCommand(hwnd uintptr, id int) {
	switch id {
	case IDOK: // Enter key
		f, _, _ := pGetFocus.Call()
		switch f {
		case ctl[idTaskEdit], ctl[idPick]:
			addTaskFromEdit()
		case ctl[idSubEdit]:
			addSubFromEdit()
		case ctl[idList], ctl[idSubList]:
			l := taskList
			if f == ctl[idSubList] {
				l = subList
			}
			if l.sel != 0 {
				l.toggle(l.sel)
			}
		case ctl[idFocus], ctl[idShort], ctl[idLong], ctl[idEvery]:
			applySettings()
		}
	case 2: // IDCANCEL (Esc)
		if !cancelDrags() {
			pShowWindow.Call(hwnd, SW_HIDE)
		}
	case idApply:
		applySettings()
	case idAdd:
		addTaskFromEdit()
	case idCurrent:
		cfg.setCurrent(taskList.sel, 0, today)
		changed()
	case idDone:
		cfg.toggleDone(taskList.sel, today)
		changed()
	case idDelete:
		cfg.deleteTask(taskList.sel, today)
		changed()
	case idClearDone:
		cfg.clearDone(viewDay)
		changed()
	case idNextDay:
		cfg.moveOne(taskList.sel, addDays(viewDay, 1), today)
		changed()
	case idMoveAll:
		cfg.moveOpen(viewDay, addDays(viewDay, 1), today)
		changed()
	case idOverdue:
		cfg.bringOverdue(today)
		saveCfg()
		setViewDay(today)
	case idToday:
		setViewDay(today)
	case idPrevDay:
		setViewDay(addDays(viewDay, -1))
	case idNextView:
		setViewDay(addDays(viewDay, 1))
	case idSide:
		cfg.HideCal = !cfg.HideCal
		saveCfg()
		layoutPanel()
	case idSubAdd:
		addSubFromEdit()
	case idSubStart:
		startSub(subList.sel)
	case idSubDone:
		subList.toggle(subList.sel)
	case idSubDelete:
		subList.remove(subList.sel)
	}
}

// ---- drawing helpers ----

func frame(dc uintptr, x, y, w, h int, c uint32) {
	t := max(1, sc(1))
	fill(dc, x, y, w, t, c)
	fill(dc, x, y+h-t, w, t, c)
	fill(dc, x, y, t, h, c)
	fill(dc, x+w-t, y, t, h, c)
}

func pill(dc uintptr, l, t, r, b int, bg uint32) {
	pen, _, _ := pCreatePen.Call(0, 1, rgb(bg))
	op, _, _ := pSelectObject.Call(dc, pen)
	ob, _, _ := pSelectObject.Call(dc, brush(bg))
	pRoundRect.Call(dc, scu(l), scu(t), scu(r), scu(b), scu(10), scu(10))
	pSelectObject.Call(dc, ob)
	pSelectObject.Call(dc, op)
	pDeleteObject.Call(pen)
}

func hasFocus(h uintptr) bool { f, _, _ := pGetFocus.Call(); return f == h }

// mouseXY converts a mouse message's lParam to 96-DPI units.
func mouseXY(lp uintptr) (int, int) {
	return int(float64(int16(lp)) / scale), int(float64(int16(lp>>16)) / scale)
}

func textWidth(dc uintptr, s string, font uintptr) int { // in 96-DPI units
	old, _, _ := pSelectObject.Call(dc, font)
	ws, _ := syscall.UTF16FromString(s)
	var sz POINT
	pGetTextExtentPoint32W.Call(dc, uintptr(unsafe.Pointer(&ws[0])), uintptr(len(ws)-1), uintptr(unsafe.Pointer(&sz)))
	pSelectObject.Call(dc, old)
	return int(float64(sz.X)/scale) + 1
}

// ---- calendar ----

// calCell is the rectangle of cell i (0..41) in 96-DPI units.
func calCell(i int) (l, t, r, b int) {
	const ch = (calH - calHead - calWeek) / 6
	l = 3 + (i%7)*42
	t = calHead + calWeek + (i/7)*ch
	return l, t, l + 42, t + ch
}

func paintCal(dc uintptr) {
	fill(dc, 0, 0, sc(calW), sc(calH), 0xFFFFFF)
	drawText(dc, dayTime(viewDay).Format("January 2006"), uiBold, cInk, 40, 4, calW-40, 30, DT_CENTER)
	drawText(dc, "<", uiBold, cDeep, 6, 4, 36, 30, DT_CENTER)
	drawText(dc, ">", uiBold, cDeep, calW-36, 4, calW-6, 30, DT_CENTER)
	first := monthGrid(viewDay, weekStart)
	for i := 0; i < 7; i++ {
		l, t, r, _ := calCell(i)
		drawText(dc, dayTime(addDays(first, i)).Format("Mon"), uiSmall, cMuted, l, t-calWeek, r, t, DT_CENTER)
	}
	for i := 0; i < 42; i++ {
		day := addDays(first, i)
		l, t, r, b := calCell(i)
		ink, sel := uint32(cInk), day == viewDay
		if day[:7] != viewDay[:7] {
			ink = 0xA8A19A
		}
		if sel {
			ink = 0xFFFFFF
			pill(dc, l+2, t+1, r-2, b-1, cDeep)
		} else if day == today {
			pill(dc, l+2, t+1, r-2, b-1, cDeep)
			pill(dc, l+3, t+2, r-3, b-2, 0xFFFFFF)
			ink = cDeep
		}
		drawText(dc, strconv.Itoa(dayTime(day).Day()), uiFont, ink, l, t+3, r, b-11, DT_CENTER)

		// one dot per task (up to 5): priority colour while open, grey once done
		tasks := cfg.dayTasks(day)
		n := min(len(tasks), 5)
		for k := 0; k < n; k++ {
			tk := cfg.Tasks[tasks[k]]
			c, _ := tk.Priority.Colors()
			if tk.Done {
				c = 0xBDB6AF
			}
			x := (l+r)/2 - n*3 + k*6
			if sel { // white backing keeps the dots readable on the accent
				fill(dc, sc(x), sc(b-10), sc(6), sc(6), 0xFFFFFF)
			}
			fill(dc, sc(x+1), sc(b-9), sc(4), sc(4), c)
		}
	}
	if hasFocus(ctl[idCal]) {
		frame(dc, 0, 0, sc(calW), sc(calH), cAccent)
	}
}

func calProc(hwnd uintptr, msg uint32, wp, lp uintptr) uintptr {
	switch msg {
	case WM_ERASEBKGND:
		return 1
	case WM_PAINT:
		paintBuffered(hwnd, sc(calW), sc(calH), paintCal)
		return 0
	case WM_SETFOCUS, WM_KILLFOCUS:
		invalidate(hwnd)
		return 0
	case WM_GETDLGCODE:
		return DLGC_WANTARROWS
	case WM_LBUTTONDOWN:
		pSetFocus.Call(hwnd)
		x, y := mouseXY(lp)
		if y < calHead {
			if x < 40 {
				setViewDay(addMonths(viewDay, -1))
			} else if x >= calW-40 {
				setViewDay(addMonths(viewDay, 1))
			}
			return 0
		}
		for i := 0; i < 42; i++ {
			if l, t, r, b := calCell(i); x >= l && x < r && y >= t && y < b {
				setViewDay(addDays(monthGrid(viewDay, weekStart), i))
				break
			}
		}
		return 0
	case WM_MOUSEWHEEL:
		if int16(wp>>16) > 0 {
			setViewDay(addMonths(viewDay, -1))
		} else {
			setViewDay(addMonths(viewDay, 1))
		}
		return 0
	case WM_KEYDOWN:
		switch wp {
		case VK_LEFT:
			setViewDay(addDays(viewDay, -1))
		case VK_RIGHT:
			setViewDay(addDays(viewDay, 1))
		case VK_UP:
			setViewDay(addDays(viewDay, -7))
		case VK_DOWN:
			setViewDay(addDays(viewDay, 7))
		case VK_PRIOR:
			setViewDay(addMonths(viewDay, -1))
		case VK_NEXT:
			setViewDay(addMonths(viewDay, 1))
		case VK_HOME:
			setViewDay(today)
		}
		return 0
	}
	r, _, _ := pDefWindowProcW.Call(hwnd, uintptr(msg), wp, lp)
	return r
}

// ---- priority picker for new tasks ----

func pickRect(p Priority) (l, r int) { l = 60 + (int(p)-1)*82; return l, l + 76 }

func paintPick(dc uintptr) {
	fill(dc, 0, 0, sc(pickW), sc(pickH), 0xFFFFFF)
	drawText(dc, "Priority", uiFont, cInk, 0, 0, 58, pickH, DT_LEFT)
	for p := PrioHigh; p <= PrioLow; p++ {
		l, r := pickRect(p)
		strong, tint := p.Colors()
		if p == newPrio {
			pill(dc, l, 1, r, pickH-1, strong)
			drawText(dc, p.Label(), uiFont, 0xFFFFFF, l, 0, r, pickH, DT_CENTER)
		} else {
			pill(dc, l, 1, r, pickH-1, tint)
			drawText(dc, p.Label(), uiFont, strong, l, 0, r, pickH, DT_CENTER)
		}
	}
	if hasFocus(ctl[idPick]) {
		l, r := pickRect(newPrio)
		fill(dc, sc(l+12), sc(pickH-5), sc(r-l-24), sc(2), 0xFFFFFF)
	}
}

func pickProc(hwnd uintptr, msg uint32, wp, lp uintptr) uintptr {
	switch msg {
	case WM_ERASEBKGND:
		return 1
	case WM_PAINT:
		paintBuffered(hwnd, sc(pickW), sc(pickH), paintPick)
		return 0
	case WM_SETFOCUS, WM_KILLFOCUS:
		invalidate(hwnd)
		return 0
	case WM_GETDLGCODE:
		return DLGC_WANTARROWS
	case WM_LBUTTONDOWN:
		x, _ := mouseXY(lp)
		for p := PrioHigh; p <= PrioLow; p++ {
			if l, r := pickRect(p); x >= l && x < r {
				newPrio = p
			}
		}
		invalidate(hwnd)
		pSetFocus.Call(ctl[idTaskEdit]) // back to typing
		return 0
	case WM_KEYDOWN:
		switch wp {
		case VK_LEFT, VK_UP:
			newPrio = max(PrioHigh, newPrio-1)
		case VK_RIGHT, VK_DOWN:
			newPrio = min(PrioLow, newPrio+1)
		}
		invalidate(hwnd)
		return 0
	}
	r, _, _ := pDefWindowProcW.Call(hwnd, uintptr(msg), wp, lp)
	return r
}
