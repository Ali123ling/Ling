package main

import (
	"math"
	"syscall"
	"unsafe"
)

// The to-do list: one coloured row per task, reordered by dragging.

const (
	rowH    = 34 // height of a one-line row, 96-DPI units
	pillW   = 58
	dragTmr = 7 // scrolls the list while a drag is held near its edge
)

type listRow struct {
	id    int64
	ghost bool // recorded here originally, since moved to another day
	top   int  // position in the unscrolled list
	h     int  // taller than rowH when the text wraps
	textH int  // height of the wrapped text, 0 if it fits on one line
}

var (
	rows    []listRow
	selID   int64
	listTop int // scroll offset, 96-DPI units

	drag struct {
		active  bool // button is down on a row
		moving  bool // ... and the mouse has moved far enough to reorder
		id      int64
		startY  int
		grabOff int // where inside the row it was grabbed
		y       int // mouse position in the list
	}
)

func listSize() (w, h int) { // client area, excluding the scroll bar
	var r RECT
	pGetClientRect.Call(ctl[idList], uintptr(unsafe.Pointer(&r)))
	return int(float64(r.R) / scale), int(float64(r.B) / scale)
}

func taskRows() (n int) {
	for _, r := range rows {
		if !r.ghost {
			n++
		}
	}
	return
}

func refreshRows() {
	rows = rows[:0]
	found := false
	for _, i := range cfg.dayTasks(viewDay) {
		rows = append(rows, listRow{id: cfg.Tasks[i].ID})
		found = found || cfg.Tasks[i].ID == selID
	}
	if !found {
		selID = 0
	}
	for _, i := range cfg.movedAway(viewDay) {
		rows = append(rows, listRow{id: cfg.Tasks[i].ID, ghost: true})
	}
	layoutRows()
	scrollTo(listTop)
	enableRowButtons()
}

// rowText returns what a row shows next to the task's text, and the left and
// right edges available to the text once it wraps and the note moves below it.
func rowText(r *listRow, t *Task, w int) (note string, left, right int) {
	left, right = 48, w-8-pillW-8
	if r.ghost {
		return "moved to " + shortDay(t.Date), left, right
	}
	if t.ID == cfg.CurrentTask && !t.Done {
		left += 42 // the NOW tag
	}
	return metaText(t), left, right
}

// layoutRows gives every row its height: one line if the text and its note fit
// side by side, otherwise as many lines as the text needs.
func layoutRows() {
	dc, _, _ := pGetDC.Call(ctl[idList])
	defer pReleaseDC.Call(ctl[idList], dc)
	for pass := 0; pass < 2; pass++ {
		w, _ := listSize()
		y := 0
		for i := range rows {
			r := &rows[i]
			r.top, r.h, r.textH = y, rowH, 0
			if k := cfg.find(r.id); k >= 0 {
				t := &cfg.Tasks[k]
				note, left, right := rowText(r, t, w)
				room := right - left
				if note != "" {
					room -= textWidth(dc, note, uiSmall) + 16
				}
				if textWidth(dc, t.Text, uiFont) > room {
					r.textH = wrapText(dc, t.Text, uiFont, 0, left, 0, right, true)
					r.h = r.textH + 16
					if note != "" {
						r.h += 18
					}
					r.h = max(r.h, rowH)
				}
			}
			y += r.h
		}
		scrollTo(listTop)
		if w2, _ := listSize(); w2 == w { // else the scroll bar came or went
			break
		}
	}
}

// wrapText draws text over several lines (or only measures it) and returns its
// height. Coordinates are in 96-DPI units.
func wrapText(dc uintptr, s string, font uintptr, color uint32, l, t, r int, measure bool) int {
	old, _, _ := pSelectObject.Call(dc, font)
	pSetTextColor.Call(dc, rgb(color))
	rc := RECT{int32(sc(l)), int32(sc(t)), int32(sc(r)), int32(sc(t + 10000))}
	flags := uintptr(DT_WORDBREAK | DT_EDITCONTROL | DT_NOPREFIX)
	if measure {
		flags |= DT_CALCRECT
	}
	ws, _ := syscall.UTF16FromString(s)
	h, _, _ := pDrawTextW.Call(dc, uintptr(unsafe.Pointer(&ws[0])), uintptr(len(ws)-1), uintptr(unsafe.Pointer(&rc)), flags)
	pSelectObject.Call(dc, old)
	return int(math.Ceil(float64(int32(h)) / scale))
}

// rowAt returns the index of the row at height y of the unscrolled list, or -1.
func rowAt(y int) int {
	for i, r := range rows {
		if y >= r.top && y < r.top+r.h {
			return i
		}
	}
	return -1
}

func rowsHeight() int {
	if len(rows) == 0 {
		return 0
	}
	last := rows[len(rows)-1]
	return last.top + last.h
}

func enableRowButtons() {
	i := cfg.find(selID)
	enable(idCurrent, i >= 0)
	enable(idDone, i >= 0)
	enable(idDelete, i >= 0)
	enable(idNextDay, i >= 0 && !cfg.Tasks[i].Done)
	enable(idClearDone, len(cfg.dayTasks(viewDay)) > cfg.openCount(viewDay))
}

func scrollTo(top int) {
	_, h := listSize()
	total := rowsHeight()
	listTop = clamp(top, 0, max(0, total-h))
	si := SCROLLINFO{Mask: SIF_RANGE | SIF_PAGE | SIF_POS, Max: int32(max(0, total-1)), Page: uint32(h), Pos: int32(listTop)}
	si.CbSize = uint32(unsafe.Sizeof(si))
	pSetScrollInfo.Call(ctl[idList], SB_VERT, uintptr(unsafe.Pointer(&si)), 1)
	invalidate(ctl[idList])
}

func selIndex() int {
	for i, r := range rows {
		if r.id == selID && !r.ghost {
			return i
		}
	}
	return -1
}

func revealSelected() {
	i := selIndex()
	if i < 0 {
		return
	}
	_, h := listSize()
	top, bottom := rows[i].top, rows[i].top+rows[i].h
	if top < listTop || bottom-top > h {
		scrollTo(top)
	} else if bottom > listTop+h {
		scrollTo(bottom - h)
	}
	invalidate(ctl[idList])
	enableRowButtons()
}

// dragRow is the row being dragged.
func dragRow() (int, listRow) {
	for i, r := range rows {
		if r.id == drag.id && !r.ghost {
			return i, r
		}
	}
	return 0, listRow{}
}

// dropSlot is the gap the dragged row would land in, counted with the row
// still in place.
func dropSlot() int {
	from, _ := dragRow()
	heights := make([]int, taskRows())
	for i := range heights {
		heights[i] = rows[i].h
	}
	return slotFor(from, drag.y-drag.grabOff+listTop, heights)
}

func cancelDrag() {
	if !drag.active {
		return
	}
	drag.active, drag.moving = false, false
	pKillTimer.Call(ctl[idList], dragTmr)
	pReleaseCapture.Call()
	invalidate(ctl[idList])
}

func paintList(dc uintptr) {
	w, h := listSize()
	fill(dc, 0, 0, sc(w), sc(h), 0xFFFFFF)
	if len(rows) == 0 {
		drawText(dc, "No tasks recorded on this day", uiFont, cMuted, 0, h/2-24, w, h/2-4, DT_CENTER)
		drawText(dc, "Add one above. Drag tasks to reorder them.", uiSmall, cMuted, 0, h/2-2, w, h/2+18, DT_CENTER)
	}
	for _, r := range rows {
		y := r.top - listTop
		if y+r.h <= 0 || y >= h {
			continue
		}
		if drag.moving && r.id == drag.id && !r.ghost {
			fill(dc, 0, sc(y), sc(w), sc(r.h), 0xF1EEEA) // the hole it came from
			continue
		}
		paintRow(dc, r, y, w)
	}
	if drag.moving {
		gap := rowsHeight()
		if s := dropSlot(); s < len(rows) {
			gap = rows[s].top
		}
		ly := clamp(gap-listTop, 1, h-2)
		fill(dc, 0, sc(ly)-sc(1), sc(w), sc(3), cAccent)
		y := drag.y - drag.grabOff
		_, r := dragRow()
		paintRow(dc, r, y, w)
		frame(dc, 0, sc(y), sc(w), sc(r.h), cAccent)
	}
	if hasFocus(ctl[idList]) && !drag.moving {
		if i := selIndex(); i >= 0 {
			frame(dc, 0, sc(rows[i].top-listTop), sc(w), sc(rows[i].h-1), cInk)
		} else {
			frame(dc, 0, 0, sc(w), sc(h), cAccent)
		}
	}
}

func paintRow(dc uintptr, r listRow, y, w int) {
	i := cfg.find(r.id)
	if i < 0 {
		return
	}
	t := &cfg.Tasks[i]
	note, left, right := rowText(&r, t, w)
	text := func(font uintptr, ink uint32) {
		if r.textH > 0 {
			wrapText(dc, t.Text, font, ink, left, y+8, right, false)
			drawText(dc, note, uiSmall, cMuted, left, y+8+r.textH, right, y+8+r.textH+18, DT_LEFT)
			return
		}
		drawText(dc, t.Text, font, ink, left, y, right, y+rowH, DT_LEFT)
		drawText(dc, note, uiSmall, cMuted, left, y, right, y+rowH, DT_RIGHT)
	}
	if r.ghost {
		fill(dc, 0, sc(y), sc(w), sc(r.h), 0xFFFFFF)
		text(uiFont, cMuted)
		fill(dc, 0, sc(y+r.h)-1, sc(w), 1, cLine)
		return
	}
	strong, tint := t.Priority.Colors()
	ink, font, bg := uint32(cInk), uiFont, tint
	if t.Done {
		ink, font, bg = cMuted, uiStrike, 0xFFFFFF
	}
	fill(dc, 0, sc(y), sc(w), sc(r.h), bg)
	fill(dc, 0, sc(y), sc(5), sc(r.h), strong)
	for g := 0; g < 6; g++ { // drag grip
		fill(dc, sc(10+(g%2)*4), sc(y+12+(g/2)*4), sc(2), sc(2), 0x9A928A)
	}
	// checkbox
	fill(dc, sc(24), sc(y+9), sc(16), sc(16), 0xFFFFFF)
	frame(dc, sc(24), sc(y+9), sc(16), sc(16), cMuted)
	if t.Done {
		fill(dc, sc(28), sc(y+13), sc(8), sc(8), cMuted)
	}
	if t.ID == cfg.CurrentTask && !t.Done {
		pill(dc, 48, y+8, 84, y+26, cDeep)
		drawText(dc, "NOW", fLabel, 0xFFFFFF, 48, y+8, 84, y+26, DT_CENTER)
	}
	text(font, ink)
	pill(dc, w-8-pillW, y+7, w-8, y+27, strong)
	drawText(dc, t.Priority.Label(), uiSmall, 0xFFFFFF, w-8-pillW, y+7, w-8, y+27, DT_CENTER)
	fill(dc, 0, sc(y+r.h)-1, sc(w), 1, cLine)
}

func setPriority(id int64, p Priority) {
	if i := cfg.find(id); i >= 0 {
		cfg.Tasks[i].Priority = p
		changed()
	}
}

func rowMenu(hwnd uintptr) {
	i := cfg.find(selID)
	if i < 0 {
		return
	}
	t := cfg.Tasks[i]
	m, _, _ := pCreatePopupMenu.Call()
	add := func(id int, text string, flags uintptr) { pAppendMenuW.Call(m, flags, uintptr(id), up(text)) }
	for p := PrioHigh; p <= PrioLow; p++ {
		f := uintptr(0)
		if p == t.Priority {
			f = MF_CHECKED
		}
		add(int(p), p.Label()+" priority", f)
	}
	add(0, "", MF_SEPARATOR)
	add(idCurrent, "Work on this", 0)
	add(idDone, "Done / undo", 0)
	f := uintptr(0)
	if t.Done {
		f = MF_GRAYED
	}
	add(idNextDay, "Move to "+shortDay(addDays(viewDay, 1)), f)
	add(idDelete, "Delete", 0)
	c := cursorPos()
	id, _, _ := pTrackPopupMenu.Call(m, TPM_RETURNCMD|TPM_RIGHTBUTTON, uintptr(c.X), uintptr(c.Y), 0, hwnd, 0)
	pDestroyMenu.Call(m)
	if id >= 1 && id <= 3 {
		setPriority(t.ID, Priority(id))
	} else if id != 0 {
		selID = t.ID
		onCommand(panHwnd, int(id))
	}
}

func listProc(hwnd uintptr, msg uint32, wp, lp uintptr) uintptr {
	switch msg {
	case WM_ERASEBKGND:
		return 1
	case WM_PAINT:
		w, h := listSize()
		paintBuffered(hwnd, sc(w+1), sc(h+1), paintList)
		return 0
	case WM_SETFOCUS, WM_KILLFOCUS:
		invalidate(hwnd)
		return 0
	case WM_GETDLGCODE:
		return DLGC_WANTARROWS
	case WM_LBUTTONDOWN, WM_LBUTTONDBLCLK, WM_RBUTTONDOWN:
		pSetFocus.Call(hwnd)
		x, y := mouseXY(lp)
		w, _ := listSize()
		selID = 0
		if i := rowAt(y + listTop); i >= 0 && !rows[i].ghost {
			selID = rows[i].id
		}
		revealSelected()
		enableRowButtons()
		invalidate(hwnd)
		onBox, onPill := x >= 20 && x < 44, x >= w-8-pillW
		switch {
		case selID == 0:
		case msg == WM_RBUTTONDOWN: // menu opens on button-up
		case onBox, msg == WM_LBUTTONDBLCLK && !onPill:
			cfg.toggleDone(selID, today)
			changed()
		case onPill:
			setPriority(selID, cfg.Tasks[cfg.find(selID)].Priority.next())
		default:
			drag.active, drag.moving, drag.id = true, false, selID
			drag.startY, drag.y = y, y
			drag.grabOff = y + listTop - rows[selIndex()].top
			pSetCapture.Call(hwnd)
		}
		return 0
	case WM_RBUTTONUP:
		rowMenu(hwnd)
		return 0
	case WM_MOUSEMOVE:
		if drag.active {
			_, drag.y = mouseXY(lp)
			if !drag.moving && abs(drag.y-drag.startY) > 4 {
				drag.moving = true
				pSetTimer.Call(hwnd, dragTmr, 40, 0)
			}
			if drag.moving {
				invalidate(hwnd)
			}
		}
		return 0
	case WM_TIMER:
		if drag.moving {
			if _, h := listSize(); drag.y < rowH/2 {
				scrollTo(listTop - 8)
			} else if drag.y > h-rowH/2 {
				scrollTo(listTop + 8)
			}
		}
		return 0
	case WM_LBUTTONUP:
		if drag.active {
			moved, id, slot := drag.moving, drag.id, dropSlot()
			cancelDrag()
			if moved {
				cfg.reorder(id, slot)
				changed()
				revealSelected()
			}
		}
		return 0
	case WM_CAPTURECHANGED:
		cancelDrag()
		return 0
	case WM_MOUSEWHEEL:
		scrollTo(listTop - int(int16(wp>>16))*rowH*2/120)
		return 0
	case WM_VSCROLL:
		_, h := listSize()
		switch wp & 0xFFFF {
		case 0:
			scrollTo(listTop - rowH)
		case 1:
			scrollTo(listTop + rowH)
		case 2:
			scrollTo(listTop - h)
		case 3:
			scrollTo(listTop + h)
		case 4, 5: // thumb
			si := SCROLLINFO{Mask: SIF_TRACKPOS}
			si.CbSize = uint32(unsafe.Sizeof(si))
			pGetScrollInfo.Call(hwnd, SB_VERT, uintptr(unsafe.Pointer(&si)))
			scrollTo(int(si.TrackPos))
		}
		return 0
	case WM_KEYDOWN:
		listKey(wp)
		return 0
	}
	r, _, _ := pDefWindowProcW.Call(hwnd, uintptr(msg), wp, lp)
	return r
}

func listKey(vk uintptr) {
	n, i := taskRows(), selIndex()
	if n == 0 || drag.active {
		return
	}
	ks, _, _ := pGetKeyState.Call(VK_CONTROL)
	ctrl := int16(ks) < 0
	switch {
	case ctrl && vk == VK_UP && i > 0:
		cfg.reorder(selID, i-1)
		changed()
	case ctrl && vk == VK_DOWN && i >= 0:
		cfg.reorder(selID, i+2)
		changed()
	case vk == VK_UP:
		selID = rows[max(0, i-1)].id
	case vk == VK_DOWN:
		selID = rows[min(n-1, i+1)].id
	case vk == VK_HOME:
		selID = rows[0].id
	case vk == VK_END:
		selID = rows[n-1].id
	case vk == VK_SPACE:
		cfg.toggleDone(selID, today)
		changed()
	case vk == VK_DELETE && i >= 0:
		cfg.deleteTask(selID, today)
		changed()
		if n > 1 {
			selID = rows[min(i, n-2)].id
		}
	case vk >= '1' && vk <= '3' && i >= 0:
		setPriority(selID, Priority(vk-'0'))
	}
	revealSelected()
}
