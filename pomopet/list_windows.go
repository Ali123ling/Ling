package main

import (
	"math"
	"syscall"
	"unsafe"
)

// listView is a list of coloured rows that wrap long text and are reordered by
// dragging. The panel has two: the main tasks, and the subtasks of the
// selected one. Each view's callbacks connect it to the data.

const (
	rowH    = 34 // height of a one-line row, 96-DPI units
	pillW   = 58
	dragTmr = 7 // scrolls the list while a drag is held near its edge
)

type listRow struct {
	id       int64
	text     string
	note     string // small print: beside the text, or below it once wrapped
	pill     string // label of the button on the right
	done     bool
	now      bool // being worked on
	ghost    bool // a read-only record of a task moved to another day
	strong   uint32
	tint     uint32
	pillTint bool // draw the pill as an outline-free light button

	top   int // position in the unscrolled list
	h     int // taller than rowH when the text wraps
	textH int // height of the wrapped text, 0 if it fits on one line
}

type listView struct {
	id     int // control id
	rows   []listRow
	sel    int64
	scroll int // offset, 96-DPI units
	empty  [2]string

	pillOnce bool // a double-click on the pill counts as one click

	selected func() // the selection changed
	toggle   func(id int64)
	pill     func(id int64)
	remove   func(id int64)
	reorder  func(id int64, slot int)
	menu     func(hwnd uintptr)
	key      func(vk uintptr)

	drag struct {
		active  bool // button is down on a row
		moving  bool // ... and the mouse has moved far enough to reorder
		id      int64
		startY  int
		grabOff int // where inside the row it was grabbed
		y       int // mouse position in the list
	}
}

func (l *listView) hwnd() uintptr { return ctl[l.id] }

func (l *listView) size() (w, h int) { // client area, excluding the scroll bar
	var r RECT
	pGetClientRect.Call(l.hwnd(), uintptr(unsafe.Pointer(&r)))
	return int(float64(r.R) / scale), int(float64(r.B) / scale)
}

func (l *listView) live() (n int) { // rows that are not ghosts; these come first
	for _, r := range l.rows {
		if !r.ghost {
			n++
		}
	}
	return
}

func (l *listView) setRows(rows []listRow) {
	l.rows = rows
	if l.index() < 0 {
		l.sel = 0
	}
	l.layout()
	l.scrollTo(l.scroll)
}

func (l *listView) index() int {
	for i, r := range l.rows {
		if r.id == l.sel && !r.ghost {
			return i
		}
	}
	return -1
}

// textEdges are the left and right limits of a row's text.
func (r *listRow) textEdges(w int) (left, right int) {
	left, right = 48, w-8-pillW-8
	if r.now {
		left += 42 // the NOW tag
	}
	return
}

// layout gives every row its height: one line if the text and its note fit
// side by side, otherwise as many lines as the text needs.
func (l *listView) layout() {
	dc, _, _ := pGetDC.Call(l.hwnd())
	defer pReleaseDC.Call(l.hwnd(), dc)
	for pass := 0; pass < 2; pass++ {
		w, _ := l.size()
		y := 0
		for i := range l.rows {
			r := &l.rows[i]
			r.top, r.h, r.textH = y, rowH, 0
			left, right := r.textEdges(w)
			room := right - left
			if r.note != "" {
				room -= textWidth(dc, r.note, uiSmall) + 16
			}
			if textWidth(dc, r.text, uiFont) > room {
				r.textH = wrapText(dc, r.text, uiFont, 0, left, 0, right, true)
				r.h = r.textH + 16
				if r.note != "" {
					r.h += 18
				}
				r.h = max(r.h, rowH)
			}
			y += r.h
		}
		l.scrollTo(l.scroll)
		if w2, _ := l.size(); w2 == w { // else the scroll bar came or went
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
func (l *listView) rowAt(y int) int {
	for i, r := range l.rows {
		if y >= r.top && y < r.top+r.h {
			return i
		}
	}
	return -1
}

func (l *listView) height() int {
	if len(l.rows) == 0 {
		return 0
	}
	last := l.rows[len(l.rows)-1]
	return last.top + last.h
}

func (l *listView) scrollTo(top int) {
	_, h := l.size()
	total := l.height()
	l.scroll = clamp(top, 0, max(0, total-h))
	si := SCROLLINFO{Mask: SIF_RANGE | SIF_PAGE | SIF_POS, Max: int32(max(0, total-1)), Page: uint32(h), Pos: int32(l.scroll)}
	si.CbSize = uint32(unsafe.Sizeof(si))
	pSetScrollInfo.Call(l.hwnd(), SB_VERT, uintptr(unsafe.Pointer(&si)), 1)
	invalidate(l.hwnd())
}

// reveal scrolls the selected row into view.
func (l *listView) reveal() {
	i := l.index()
	if i < 0 {
		return
	}
	_, h := l.size()
	top, bottom := l.rows[i].top, l.rows[i].top+l.rows[i].h
	if top < l.scroll || bottom-top > h {
		l.scrollTo(top)
	} else if bottom > l.scroll+h {
		l.scrollTo(bottom - h)
	}
	invalidate(l.hwnd())
}

func (l *listView) selectRow(id int64) {
	l.sel = id
	l.reveal()
	invalidate(l.hwnd())
	l.selected()
}

// dragRow is the row being dragged.
func (l *listView) dragRow() (int, listRow) {
	for i, r := range l.rows {
		if r.id == l.drag.id && !r.ghost {
			return i, r
		}
	}
	return 0, listRow{}
}

// dropSlot is the gap the dragged row would land in, counted with the row
// still in place.
func (l *listView) dropSlot() int {
	from, _ := l.dragRow()
	heights := make([]int, l.live())
	for i := range heights {
		heights[i] = l.rows[i].h
	}
	return slotFor(from, l.drag.y-l.drag.grabOff+l.scroll, heights)
}

func (l *listView) cancelDrag() bool {
	if !l.drag.active {
		return false
	}
	l.drag.active, l.drag.moving = false, false
	pKillTimer.Call(l.hwnd(), dragTmr)
	pReleaseCapture.Call()
	invalidate(l.hwnd())
	return true
}

func (l *listView) paint(dc uintptr) {
	w, h := l.size()
	fill(dc, 0, 0, sc(w), sc(h), 0xFFFFFF)
	if len(l.rows) == 0 {
		drawText(dc, l.empty[0], uiFont, cMuted, 0, h/2-24, w, h/2-4, DT_CENTER)
		drawText(dc, l.empty[1], uiSmall, cMuted, 0, h/2-2, w, h/2+18, DT_CENTER)
	}
	for _, r := range l.rows {
		y := r.top - l.scroll
		if y+r.h <= 0 || y >= h {
			continue
		}
		if l.drag.moving && r.id == l.drag.id && !r.ghost {
			fill(dc, 0, sc(y), sc(w), sc(r.h), 0xF1EEEA) // the hole it came from
			continue
		}
		r.paint(dc, y, w)
	}
	focused := hasFocus(l.hwnd())
	switch i := l.index(); {
	case l.drag.moving:
		gap := l.height()
		if s := l.dropSlot(); s < len(l.rows) {
			gap = l.rows[s].top
		}
		ly := clamp(gap-l.scroll, 1, h-2)
		fill(dc, 0, sc(ly)-sc(1), sc(w), sc(3), cAccent)
		y := l.drag.y - l.drag.grabOff
		_, r := l.dragRow()
		r.paint(dc, y, w)
		frame(dc, 0, sc(y), sc(w), sc(r.h), cAccent)
	case i >= 0: // the selection stays visible: it says whose subtasks are shown
		y, rh := l.rows[i].top-l.scroll, l.rows[i].h-1
		frame(dc, 0, sc(y), sc(w), sc(rh), cInk)
		if focused {
			frame(dc, sc(1), sc(y+1), sc(w-2), sc(rh-2), cInk)
		}
	case focused:
		frame(dc, 0, 0, sc(w), sc(h), cAccent)
	}
}

func (r *listRow) paint(dc uintptr, y, w int) {
	left, right := r.textEdges(w)
	ink, font, bg := uint32(cInk), uiFont, r.tint
	if r.done {
		ink, font, bg = cMuted, uiStrike, 0xFFFFFF
	}
	if r.ghost {
		ink, font, bg = cMuted, uiFont, 0xFFFFFF
	}
	fill(dc, 0, sc(y), sc(w), sc(r.h), bg)
	if r.textH > 0 {
		wrapText(dc, r.text, font, ink, left, y+8, right, false)
		ny := y + 8 + r.textH
		drawText(dc, r.note, uiSmall, cMuted, left, ny, right, ny+18, DT_LEFT)
	} else {
		drawText(dc, r.text, font, ink, left, y, right, y+rowH, DT_LEFT)
		drawText(dc, r.note, uiSmall, cMuted, left, y, right, y+rowH, DT_RIGHT)
	}
	fill(dc, 0, sc(y+r.h)-1, sc(w), 1, cLine)
	if r.ghost {
		return
	}
	fill(dc, 0, sc(y), sc(5), sc(r.h), r.strong)
	for g := 0; g < 6; g++ { // drag grip
		fill(dc, sc(10+(g%2)*4), sc(y+12+(g/2)*4), sc(2), sc(2), 0x9A928A)
	}
	// checkbox
	fill(dc, sc(24), sc(y+9), sc(16), sc(16), 0xFFFFFF)
	frame(dc, sc(24), sc(y+9), sc(16), sc(16), cMuted)
	if r.done {
		fill(dc, sc(28), sc(y+13), sc(8), sc(8), cMuted)
	}
	if r.now {
		pill(dc, 48, y+8, 84, y+26, cDeep)
		drawText(dc, "NOW", fLabel, 0xFFFFFF, 48, y+8, 84, y+26, DT_CENTER)
	}
	bg, ink = r.strong, 0xFFFFFF
	if r.pillTint {
		pill(dc, w-8-pillW, y+7, w-8, y+27, cDeep)
		pill(dc, w-7-pillW, y+8, w-9, y+26, 0xFFFFFF)
		ink = cDeep
	} else {
		pill(dc, w-8-pillW, y+7, w-8, y+27, bg)
	}
	drawText(dc, r.pill, uiSmall, ink, w-8-pillW, y+7, w-8, y+27, DT_CENTER)
}

func listProc(hwnd uintptr, msg uint32, wp, lp uintptr) uintptr {
	for _, l := range []*listView{taskList, subList} {
		if l.hwnd() == hwnd {
			if r, ok := l.proc(hwnd, msg, wp, lp); ok {
				return r
			}
		}
	}
	r, _, _ := pDefWindowProcW.Call(hwnd, uintptr(msg), wp, lp)
	return r
}

func (l *listView) proc(hwnd uintptr, msg uint32, wp, lp uintptr) (uintptr, bool) {
	switch msg {
	case WM_ERASEBKGND:
		return 1, true
	case WM_PAINT:
		w, h := l.size()
		paintBuffered(hwnd, sc(w+1), sc(h+1), l.paint)
	case WM_SETFOCUS, WM_KILLFOCUS:
		invalidate(hwnd)
	case WM_GETDLGCODE:
		return DLGC_WANTARROWS, true
	case WM_LBUTTONDOWN, WM_LBUTTONDBLCLK, WM_RBUTTONDOWN:
		pSetFocus.Call(hwnd)
		x, y := mouseXY(lp)
		w, _ := l.size()
		id := int64(0)
		if i := l.rowAt(y + l.scroll); i >= 0 && !l.rows[i].ghost {
			id = l.rows[i].id
		}
		l.selectRow(id)
		onBox, onPill := x >= 20 && x < 44, x >= w-8-pillW
		switch {
		case id == 0:
		case msg == WM_RBUTTONDOWN: // menu opens on button-up
		case onBox, msg == WM_LBUTTONDBLCLK && !onPill:
			l.toggle(id)
		case onPill && msg == WM_LBUTTONDBLCLK && l.pillOnce:
		case onPill:
			l.pill(id)
		default:
			d := &l.drag
			d.active, d.moving, d.id = true, false, id
			d.startY, d.y = y, y
			d.grabOff = y + l.scroll - l.rows[l.index()].top
			pSetCapture.Call(hwnd)
		}
	case WM_RBUTTONUP:
		if l.sel != 0 {
			l.menu(hwnd)
		}
	case WM_MOUSEMOVE:
		if d := &l.drag; d.active {
			_, d.y = mouseXY(lp)
			if !d.moving && abs(d.y-d.startY) > 4 {
				d.moving = true
				pSetTimer.Call(hwnd, dragTmr, 40, 0)
			}
			if d.moving {
				invalidate(hwnd)
			}
		}
	case WM_TIMER:
		if l.drag.moving {
			if _, h := l.size(); l.drag.y < rowH/2 {
				l.scrollTo(l.scroll - 8)
			} else if l.drag.y > h-rowH/2 {
				l.scrollTo(l.scroll + 8)
			}
		}
	case WM_LBUTTONUP:
		if l.drag.active {
			moved, id, slot := l.drag.moving, l.drag.id, l.dropSlot()
			l.cancelDrag()
			if moved {
				l.reorder(id, slot)
				l.reveal()
			}
		}
	case WM_CAPTURECHANGED:
		l.cancelDrag()
	case WM_MOUSEWHEEL:
		l.scrollTo(l.scroll - int(int16(wp>>16))*rowH*2/120)
	case WM_VSCROLL:
		_, h := l.size()
		switch wp & 0xFFFF {
		case 0:
			l.scrollTo(l.scroll - rowH)
		case 1:
			l.scrollTo(l.scroll + rowH)
		case 2:
			l.scrollTo(l.scroll - h)
		case 3:
			l.scrollTo(l.scroll + h)
		case 4, 5: // thumb
			si := SCROLLINFO{Mask: SIF_TRACKPOS}
			si.CbSize = uint32(unsafe.Sizeof(si))
			pGetScrollInfo.Call(hwnd, SB_VERT, uintptr(unsafe.Pointer(&si)))
			l.scrollTo(int(si.TrackPos))
		}
	case WM_KEYDOWN:
		l.keyDown(wp)
	default:
		return 0, false
	}
	return 0, true
}

func (l *listView) keyDown(vk uintptr) {
	n, i := l.live(), l.index()
	if n == 0 || l.drag.active {
		return
	}
	ks, _, _ := pGetKeyState.Call(VK_CONTROL)
	ctrl := int16(ks) < 0
	switch {
	case ctrl && vk == VK_UP && i > 0:
		l.reorder(l.sel, i-1)
		l.reveal()
	case ctrl && vk == VK_DOWN && i >= 0:
		l.reorder(l.sel, i+2)
		l.reveal()
	case ctrl:
	case vk == VK_UP:
		l.selectRow(l.rows[max(0, i-1)].id)
	case vk == VK_DOWN:
		l.selectRow(l.rows[min(n-1, i+1)].id)
	case vk == VK_HOME:
		l.selectRow(l.rows[0].id)
	case vk == VK_END:
		l.selectRow(l.rows[n-1].id)
	case i < 0:
	case vk == VK_SPACE:
		l.toggle(l.sel)
	case vk == VK_DELETE:
		l.remove(l.sel)
		if n > 1 {
			l.selectRow(l.rows[min(i, n-2)].id)
		}
	default:
		l.key(vk)
	}
}
