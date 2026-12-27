package main

import (
	"strconv"
	"strings"
)

// The two lists on the right of the panel: the day's main tasks, and next to
// them the subtasks of whichever main task is selected.

var taskList, subList *listView

func initLists() {
	taskList = &listView{
		id:       idList,
		empty:    [2]string{"No tasks recorded on this day", "Add one above. Drag tasks to reorder them."},
		selected: func() { subList.cancelDrag(); subList.scroll = 0; refreshSubs() },
		toggle:   func(id int64) { cfg.toggleDone(id, today); changed() },
		pill: func(id int64) {
			setPriority(id, cfg.Tasks[cfg.find(id)].Priority.next())
		},
		remove:  func(id int64) { cfg.deleteTask(id, today); changed() },
		reorder: func(id int64, slot int) { cfg.reorder(id, slot); changed() },
		menu:    taskMenu,
		key: func(vk uintptr) {
			if vk >= '1' && vk <= '3' {
				setPriority(taskList.sel, Priority(vk-'0'))
			}
		},
	}
	subList = &listView{
		id:       idSubList,
		pillOnce: true,
		selected: enableButtons,
		toggle:   func(id int64) { cfg.toggleSub(taskList.sel, id, today); changed() },
		pill:     startSub,
		remove:   func(id int64) { cfg.deleteSub(taskList.sel, id, today); changed() },
		reorder:  func(id int64, slot int) { cfg.reorderSub(taskList.sel, id, slot); changed() },
		menu:     subMenu,
		key:      func(uintptr) {},
	}
}

func cancelDrags() bool {
	a, b := taskList.cancelDrag(), subList.cancelDrag()
	return a || b
}

func selectedTask() *Task {
	if i := cfg.find(taskList.sel); i >= 0 {
		return &cfg.Tasks[i]
	}
	return nil
}

// selectDefault opens the list on something useful: the current task if it is
// on this day, else the first unfinished one.
func selectDefault() {
	if taskList.index() >= 0 {
		return
	}
	for _, i := range cfg.dayTasks(viewDay) {
		if t := &cfg.Tasks[i]; !t.Done && (taskList.sel == 0 || t.ID == cfg.CurrentTask) {
			taskList.sel = t.ID
		}
	}
}

func refreshLists() {
	cur := int64(0)
	if t := cfg.currentTask(); t != nil {
		cur = t.ID
	}
	var rows []listRow
	for _, i := range cfg.dayTasks(viewDay) {
		t := &cfg.Tasks[i]
		r := listRow{id: t.ID, text: t.Text, note: taskNote(t), pill: t.Priority.Label(), done: t.Done, now: t.ID == cur}
		r.strong, r.tint = t.Priority.Colors()
		rows = append(rows, r)
	}
	for _, i := range cfg.movedAway(viewDay) {
		t := &cfg.Tasks[i]
		rows = append(rows, listRow{id: t.ID, text: t.Text, note: "moved to " + shortDay(t.Date), ghost: true})
	}
	taskList.setRows(rows)
	refreshSubs()
}

func taskNote(t *Task) string {
	var s []string
	if len(t.Subs) > 0 {
		s = append(s, strconv.Itoa(t.subsDone())+"/"+strconv.Itoa(len(t.Subs))+" subtasks")
	}
	if t.Created != t.Date {
		s = append(s, "from "+shortDay(t.Created))
	}
	if n := t.totalPomos(); n > 0 {
		s = append(s, plural(n, "pomodoro"))
	}
	return strings.Join(s, " · ")
}

func refreshSubs() {
	t := selectedTask()
	head := "Subtasks"
	subList.empty = [2]string{"No task selected", "Click a task to break it into subtasks."}
	var rows []listRow
	if t != nil {
		subList.empty = [2]string{"Not broken down yet", "Add subtasks above, then press Start on one."}
		if len(t.Subs) > 0 {
			head += " · " + strconv.Itoa(t.subsDone()) + " of " + strconv.Itoa(len(t.Subs)) + " done"
		}
		cur := cfg.currentSub()
		strong, tint := t.Priority.Colors()
		for _, s := range t.Subs {
			r := listRow{id: s.ID, text: s.Text, done: s.Done, strong: strong, tint: tint, pillTint: true, pill: "Start"}
			if s.Pomos > 0 {
				r.note = plural(s.Pomos, "pomodoro")
			}
			if cur != nil && cur.ID == s.ID && cfg.CurrentTask == t.ID {
				r.now = true
				switch {
				case tm.Phase != PhaseFocus:
				case tm.Running:
					r.pill, r.pillTint, r.strong = "Pause", false, cDeep
				case tm.Remaining < cfg.dur(tm.Phase):
					r.pill = "Resume"
				}
			}
			rows = append(rows, r)
		}
	}
	setText(ctl[idSubHead], head)
	subList.setRows(rows)
	enableButtons()
}

func enableButtons() {
	t := selectedTask()
	enable(idCurrent, t != nil)
	enable(idDone, t != nil)
	enable(idDelete, t != nil)
	enable(idNextDay, t != nil && !t.Done)
	enable(idClearDone, len(cfg.dayTasks(viewDay)) > cfg.openCount(viewDay))
	enable(idSubEdit, t != nil)
	enable(idSubAdd, t != nil)
	enable(idSubStart, subList.sel != 0)
	enable(idSubDone, subList.sel != 0)
	enable(idSubDelete, subList.sel != 0)
}

func setPriority(id int64, p Priority) {
	if i := cfg.find(id); i >= 0 {
		cfg.Tasks[i].Priority = p
		changed()
	}
}

// startSub runs the timer for a subtask. On the one already being worked on it
// pauses and resumes; during a break it ends the break.
func startSub(id int64) {
	s := cfg.currentSub()
	same := s != nil && s.ID == id
	cfg.setCurrent(taskList.sel, id, today)
	if tm.Phase != PhaseFocus {
		tm.Advance(&cfg, false, now())
	}
	if same || !tm.Running {
		toggle()
	}
	changed()
}

func addSubFromEdit() {
	s := strings.TrimSpace(getText(ctl[idSubEdit]))
	if s == "" || selectedTask() == nil {
		return
	}
	subList.sel = cfg.addSub(taskList.sel, s, today)
	setText(ctl[idSubEdit], "")
	changed()
	subList.reveal()
	pSetFocus.Call(ctl[idSubEdit])
}

type menuItem struct {
	id    int
	text  string
	flags uintptr
}

// popup shows a context menu at the mouse and returns the chosen command, or 0.
func popup(hwnd uintptr, items []menuItem) int {
	m, _, _ := pCreatePopupMenu.Call()
	for _, it := range items {
		pAppendMenuW.Call(m, it.flags, uintptr(it.id), up(it.text))
	}
	c := cursorPos()
	id, _, _ := pTrackPopupMenu.Call(m, TPM_RETURNCMD|TPM_RIGHTBUTTON, uintptr(c.X), uintptr(c.Y), 0, hwnd, 0)
	pDestroyMenu.Call(m)
	return int(id)
}

func taskMenu(hwnd uintptr) {
	t := selectedTask()
	if t == nil {
		return
	}
	var items []menuItem
	for p := PrioHigh; p <= PrioLow; p++ {
		f := uintptr(0)
		if p == t.Priority {
			f = MF_CHECKED
		}
		items = append(items, menuItem{int(p), p.Label() + " priority", f})
	}
	f := uintptr(0)
	if t.Done {
		f = MF_GRAYED
	}
	id, prev := t.ID, items
	cmd := popup(hwnd, append(prev,
		menuItem{0, "", MF_SEPARATOR},
		menuItem{idCurrent, "Work on this", 0},
		menuItem{idDone, "Done / undo", 0},
		menuItem{idNextDay, "Move to " + shortDay(addDays(viewDay, 1)), f},
		menuItem{idDelete, "Delete", 0}))
	if cmd >= 1 && cmd <= 3 {
		setPriority(id, Priority(cmd))
	} else if cmd != 0 && taskList.sel == id {
		onCommand(panHwnd, cmd)
	}
}

func subMenu(hwnd uintptr) {
	id := subList.sel
	label := "Start"
	if i := subList.index(); i >= 0 {
		label = subList.rows[i].pill
	}
	cmd := popup(hwnd, []menuItem{
		{idSubStart, label, 0},
		{idSubDone, "Done / undo", 0},
		{idSubDelete, "Delete", 0},
	})
	if cmd != 0 && subList.sel == id {
		onCommand(panHwnd, cmd)
	}
}
