package main

import "time"

// Priority of a task; the order is also the order the click-to-cycle uses.
type Priority int

const (
	PrioHigh   Priority = 1
	PrioMedium Priority = 2
	PrioLow    Priority = 3
)

func (p Priority) Label() string {
	switch p {
	case PrioHigh:
		return "High"
	case PrioLow:
		return "Low"
	}
	return "Medium"
}

// Colors returns the strong colour (stripe, pill) and a light row tint.
func (p Priority) Colors() (strong, tint uint32) {
	switch p {
	case PrioHigh:
		return 0xC93A32, 0xFCEBE9
	case PrioLow:
		return 0x2F7D4F, 0xE9F5ED
	}
	return 0xA86400, 0xFFF4DC
}

func (p Priority) next() Priority { return p%3 + 1 }

// ---- days: "YYYY-MM-DD" strings, which also compare in date order ----

const dayFmt = "2006-01-02"

func dayKey(t time.Time) string { return t.Format(dayFmt) }

// dayTime parses in UTC so that adding days never trips over DST changes.
func dayTime(day string) time.Time {
	t, _ := time.Parse(dayFmt, day)
	return t
}

func addDays(day string, n int) string { return dayKey(dayTime(day).AddDate(0, 0, n)) }

// addMonths keeps the day of the month, clamped to the target month's length.
func addMonths(day string, n int) string {
	t := dayTime(day)
	first := time.Date(t.Year(), t.Month()+time.Month(n), 1, 0, 0, 0, 0, time.UTC)
	last := first.AddDate(0, 1, -1).Day()
	return dayKey(first.AddDate(0, 0, min(t.Day(), last)-1))
}

// monthGrid returns the first cell of the calendar page showing day's month.
// weekStart: 0 = Monday ... 6 = Sunday (the Windows locale convention).
func monthGrid(day string, weekStart int) string {
	t := dayTime(day)
	first := t.AddDate(0, 0, 1-t.Day())
	wd := (int(first.Weekday()) + 6) % 7
	return dayKey(first.AddDate(0, 0, -((wd - weekStart + 7) % 7)))
}

// ---- task list ----

func validDay(day string) bool {
	_, err := time.Parse(dayFmt, day)
	return err == nil
}

// migrateTasks fills in fields missing from files written by older versions.
// Task IDs are creation timestamps, so finished tasks go to the day they were
// made; unfinished ones go to today so they stay in view.
func (c *Config) migrateTasks(today string) {
	for i := range c.Tasks {
		t := &c.Tasks[i]
		if t.Priority < PrioHigh || t.Priority > PrioLow {
			t.Priority = PrioMedium
		}
		if !validDay(t.Created) {
			t.Created = today
			if validDay(t.Date) {
				t.Created = t.Date
			} else if t.ID > 0 {
				t.Created = dayKey(time.Unix(0, t.ID))
			}
		}
		if !validDay(t.Date) {
			t.Date = today
			if t.Done {
				t.Date = t.Created
			}
		}
	}
}

func (c *Config) find(id int64) int {
	for i := range c.Tasks {
		if c.Tasks[i].ID == id {
			return i
		}
	}
	return -1
}

// dayTasks returns indices into c.Tasks of the tasks on a day, in list order.
func (c *Config) dayTasks(day string) (out []int) {
	for i := range c.Tasks {
		if c.Tasks[i].Date == day {
			out = append(out, i)
		}
	}
	return
}

// movedAway returns tasks first recorded under day that now live on another day.
func (c *Config) movedAway(day string) (out []int) {
	for i := range c.Tasks {
		if c.Tasks[i].Created == day && c.Tasks[i].Date != day {
			out = append(out, i)
		}
	}
	return
}

func (c *Config) openCount(day string) (n int) {
	for _, i := range c.dayTasks(day) {
		if !c.Tasks[i].Done {
			n++
		}
	}
	return
}

func (c *Config) addTask(text, day string, p Priority, today string) int64 {
	id := time.Now().UnixNano()
	for c.find(id) >= 0 { // the clock may not tick between two calls
		id++
	}
	c.Tasks = append(c.Tasks, Task{ID: id, Text: text, Priority: p, Date: day, Created: day})
	c.fixCurrent(today)
	return id
}

func (c *Config) currentTask() *Task {
	if i := c.find(c.CurrentTask); i >= 0 && !c.Tasks[i].Done {
		return &c.Tasks[i]
	}
	return nil
}

// fixCurrent picks today's first open task when there is no usable current one
// (finished, deleted, or put off to a later day).
func (c *Config) fixCurrent(today string) {
	if t := c.currentTask(); t != nil && t.Date <= today {
		return
	}
	c.CurrentTask = 0
	for _, i := range c.dayTasks(today) {
		if !c.Tasks[i].Done {
			c.CurrentTask = c.Tasks[i].ID
			return
		}
	}
}

func (c *Config) toggleDone(id int64, today string) {
	if i := c.find(id); i >= 0 {
		c.Tasks[i].Done = !c.Tasks[i].Done
		c.fixCurrent(today)
	}
}

func (c *Config) deleteTask(id int64, today string) {
	if i := c.find(id); i >= 0 {
		c.Tasks = append(c.Tasks[:i], c.Tasks[i+1:]...)
		c.fixCurrent(today)
	}
}

func (c *Config) clearDone(day string) {
	out := c.Tasks[:0]
	for _, t := range c.Tasks {
		if !t.Done || t.Date != day {
			out = append(out, t)
		}
	}
	c.Tasks = out
}

// reorder puts a task into gap slot of its day's list: 0 is above the first
// row, n is below the last one, counted with the task still in its old place.
func (c *Config) reorder(id int64, slot int) {
	from := c.find(id)
	if from < 0 {
		return
	}
	t := c.Tasks[from]
	day := c.dayTasks(t.Date)
	slot = clamp(slot, 0, len(day))
	to := len(c.Tasks)
	if slot < len(day) {
		to = day[slot]
	}
	if to > from {
		to--
	}
	c.Tasks = append(c.Tasks[:from], c.Tasks[from+1:]...)
	c.Tasks = append(c.Tasks, Task{})
	copy(c.Tasks[to+1:], c.Tasks[to:])
	c.Tasks[to] = t
}

// slotFor turns the top edge of a row dragged from index from into a reorder
// slot: the row passes a neighbour once it covers more than half of it.
func slotFor(from, top int, heights []int) int {
	slot, y := from, 0
	for i, h := range heights {
		mid := y + h/2
		if i < from && top < mid {
			return i
		}
		if i > from && top+heights[from] > mid {
			slot = i + 1
		}
		y += h
	}
	return slot
}

// moveTasks moves the open tasks that match to the end of another day's list.
func (c *Config) moveTasks(to, today string, match func(*Task) bool) int {
	var keep, moved []Task
	for _, t := range c.Tasks {
		if !t.Done && t.Date != to && match(&t) {
			t.Date = to
			moved = append(moved, t)
		} else {
			keep = append(keep, t)
		}
	}
	c.Tasks = append(keep, moved...)
	c.fixCurrent(today)
	return len(moved)
}

func (c *Config) moveOne(id int64, to, today string) int {
	return c.moveTasks(to, today, func(t *Task) bool { return t.ID == id })
}

func (c *Config) moveOpen(from, to, today string) int {
	return c.moveTasks(to, today, func(t *Task) bool { return t.Date == from })
}

func (c *Config) overdue(today string) (n int) {
	for _, t := range c.Tasks {
		if !t.Done && t.Date < today {
			n++
		}
	}
	return
}

func (c *Config) bringOverdue(today string) int {
	return c.moveTasks(today, today, func(t *Task) bool { return t.Date < today })
}
