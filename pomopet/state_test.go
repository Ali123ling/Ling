package main

import (
	"path/filepath"
	"testing"
	"time"
)

func TestCycle(t *testing.T) {
	c := defaultConfig()
	c.LongEvery = 2
	c.addTask("write report", "2026-11-21", PrioHigh, "2026-11-21")
	var tm Timer
	tm.Reset(&c)
	now := time.Date(2026, 11, 21, 9, 0, 0, 0, time.Local)

	tm.Start(now)
	if got := fmtClock(tm.Left(now.Add(time.Second))); got != "24:59" {
		t.Fatalf("clock %s", got)
	}
	tm.Pause(now.Add(10 * time.Minute))
	if tm.Left(now.Add(time.Hour)) != 15*time.Minute {
		t.Fatal("pause should freeze remaining time")
	}
	if p := tm.Advance(&c, true, now); p != PhaseShort {
		t.Fatalf("want short break, got %v", p)
	}
	if tm.Remaining != 5*time.Minute {
		t.Fatal("break duration")
	}
	tm.Advance(&c, true, now)
	if p := tm.Advance(&c, true, now); p != PhaseLong {
		t.Fatalf("want long break after 2 sessions, got %v", p)
	}
	if c.TodayCount != 2 || c.TodayMin != 50 || c.Tasks[0].Pomos != 2 {
		t.Fatalf("stats %+v", c)
	}
	// skipping focus does not count
	tm.Advance(&c, true, now)
	tm.Advance(&c, false, now)
	if c.TodayCount != 2 {
		t.Fatal("skip counted")
	}
	// next day resets stats
	tm.Phase = PhaseFocus
	tm.Advance(&c, true, now.Add(24*time.Hour))
	if c.TodayCount != 1 {
		t.Fatalf("day roll: %d", c.TodayCount)
	}
}

const d1, d2 = "2026-12-31", "2027-01-01"

func TestTasksAndPersist(t *testing.T) {
	c := defaultConfig()
	c.addTask("a", d1, PrioHigh, d1)
	c.addTask("b", d1, PrioLow, d1)
	if c.currentTask().Text != "a" {
		t.Fatal("first task should be current")
	}
	c.toggleDone(c.Tasks[0].ID, d1)
	if c.currentTask().Text != "b" {
		t.Fatal("current should move to next open task")
	}
	c.clearDone(d1)
	if len(c.Tasks) != 1 {
		t.Fatal("clearDone")
	}
	p := filepath.Join(t.TempDir(), "x", "config.json")
	c.FocusMin = 50
	if err := saveConfig(p, &c); err != nil {
		t.Fatal(err)
	}
	l := loadConfig(p, d1)
	if l.FocusMin != 50 || len(l.Tasks) != 1 || l.Tasks[0].Text != "b" {
		t.Fatalf("roundtrip %+v", l)
	}
}

func order(c *Config, day string) string {
	s := ""
	for _, i := range c.dayTasks(day) {
		s += c.Tasks[i].Text
	}
	return s
}

func TestReorder(t *testing.T) {
	for _, tc := range []struct {
		task string
		slot int
		want string
	}{
		{"a", 0, "abcd"}, {"a", 1, "abcd"}, {"a", 2, "bacd"}, {"a", 4, "bcda"},
		{"d", 0, "dabc"}, {"d", 4, "abcd"}, {"c", 1, "acbd"}, {"b", 99, "acdb"}, {"b", -5, "bacd"},
	} {
		c := defaultConfig()
		ids := map[string]int64{}
		// another day's tasks are interleaved and must not be disturbed
		for i, s := range []string{"a", "x", "b", "c", "y", "d"} {
			day := d1
			if s == "x" || s == "y" {
				day = d2
			}
			ids[s] = int64(i + 1)
			c.Tasks = append(c.Tasks, Task{ID: ids[s], Text: s, Date: day, Created: day})
		}
		c.reorder(ids[tc.task], tc.slot)
		if got := order(&c, d1); got != tc.want {
			t.Errorf("move %s to %d: got %s want %s", tc.task, tc.slot, got, tc.want)
		}
		if got := order(&c, d2); got != "xy" {
			t.Errorf("other day changed: %s", got)
		}
	}
}

func TestCarryOver(t *testing.T) {
	c := defaultConfig()
	c.addTask("n", d2, PrioMedium, d1)
	if c.currentTask() != nil {
		t.Fatal("a task planned for a later day must not become current")
	}
	a := c.addTask("a", d1, PrioHigh, d1)
	b := c.addTask("b", d1, PrioLow, d1)
	c.addTask("c", d1, PrioMedium, d1)
	c.toggleDone(b, d1)
	if n := c.moveOpen(d1, addDays(d1, 1), d1); n != 2 {
		t.Fatalf("moved %d", n)
	}
	if order(&c, d1) != "b" || order(&c, d2) != "nac" {
		t.Fatalf("%q %q", order(&c, d1), order(&c, d2))
	}
	if len(c.movedAway(d1)) != 2 || c.Tasks[c.find(a)].Priority != PrioHigh {
		t.Fatal("original day should still record the moved tasks, priority kept")
	}
	if c.currentTask() != nil {
		t.Fatal("task moved to a later day must stop being current")
	}
	later := "2027-01-05"
	if c.overdue(later) != 3 || c.bringOverdue(later) != 3 || c.overdue(later) != 0 {
		t.Fatal("bringOverdue")
	}
}

func TestMigrateOldConfig(t *testing.T) {
	made := time.Date(2026, 11, 22, 10, 0, 0, 0, time.Local).UnixNano()
	c := Config{Tasks: []Task{{ID: made, Text: "open"}, {ID: made + 1, Text: "done", Done: true}}}
	c.migrateTasks(d1)
	if c.Tasks[0].Date != d1 || c.Tasks[0].Created != "2026-11-22" || c.Tasks[0].Priority != PrioMedium {
		t.Fatalf("%+v", c.Tasks[0])
	}
	if c.Tasks[1].Date != "2026-11-22" {
		t.Fatalf("%+v", c.Tasks[1])
	}
}

func TestMonthGrid(t *testing.T) {
	// December 2026 starts on a Tuesday.
	if g := monthGrid("2026-12-23", 0); g != "2026-11-30" {
		t.Fatalf("Monday first: %s", g)
	}
	if g := monthGrid("2026-12-23", 6); g != "2026-11-29" {
		t.Fatalf("Sunday first: %s", g)
	}
	if addMonths("2027-01-31", 1) != "2027-02-28" || addMonths("2027-01-31", -1) != "2026-12-31" {
		t.Fatal("addMonths")
	}
}

func TestSlotFor(t *testing.T) {
	for _, tc := range [][3]int{ // from, top, slot (rows are 34 high, 5 of them)
		{4, 34, 1}, {4, 52, 2}, {4, -40, 0}, {4, 136, 4}, {0, 34, 2}, {0, 10, 0}, {0, 500, 5}, {2, 68, 2},
	} {
		if got := slotFor(tc[0], tc[1], []int{34, 34, 34, 34, 34}); got != tc[2] {
			t.Errorf("slotFor(%d,%d)=%d want %d", tc[0], tc[1], got, tc[2])
		}
	}
	mixed := []int{34, 100, 34} // the middle task wraps
	for _, tc := range [][3]int{
		{0, 40, 0}, {0, 51, 2}, {1, 10, 0}, {1, 40, 1}, {1, 52, 3}, {2, 90, 2}, {2, 80, 1}, {2, 10, 0},
	} {
		if got := slotFor(tc[0], tc[1], mixed); got != tc[2] {
			t.Errorf("mixed slotFor(%d,%d)=%d want %d", tc[0], tc[1], got, tc[2])
		}
	}
}

func TestSubtasks(t *testing.T) {
	c := defaultConfig()
	a := c.addTask("a", d1, PrioHigh, d1)
	b := c.addTask("b", d1, PrioLow, d1)
	s1 := c.addSub(a, "1", d1)
	s2 := c.addSub(a, "2", d1)
	s3 := c.addSub(a, "3", d1)
	names := func() (s string) {
		for _, x := range c.Tasks[c.find(a)].Subs {
			s += x.Text
		}
		return
	}
	if s := c.currentSub(); s == nil || s.ID != s1 {
		t.Fatal("breaking down the current task should make its first step current")
	}
	var tm Timer
	tm.Reset(&c)
	now := time.Now()
	tm.Advance(&c, true, now) // credited to subtask 1
	c.toggleSub(a, s1, d1)
	if c.CurrentSub != s2 {
		t.Fatal("should move on to the next open step")
	}
	tm.Phase = PhaseFocus
	tm.Advance(&c, true, now) // subtask 2
	c.toggleSub(a, s2, d1)
	c.toggleSub(a, s3, d1)
	if c.CurrentTask != a || c.currentSub() != nil {
		t.Fatal("with every step done the main task itself stays current")
	}
	tm.Phase = PhaseFocus
	tm.Advance(&c, true, now) // main task
	ta := &c.Tasks[c.find(a)]
	if ta.Pomos != 1 || ta.Subs[0].Pomos != 1 || ta.Subs[1].Pomos != 1 || ta.totalPomos() != 3 || ta.subsDone() != 3 {
		t.Fatalf("%+v", ta)
	}
	c.setCurrent(a, s3, d1)
	if c.CurrentSub != s3 || ta.subsDone() != 2 {
		t.Fatal("starting a finished step reopens it")
	}
	for _, tc := range []struct {
		id   int64
		slot int
		want string
	}{{s3, 0, "312"}, {s3, 1, "312"}, {s3, 3, "123"}, {s1, 2, "213"}, {s2, 3, "132"}, {s2, 1, "123"}} {
		if c.reorderSub(a, tc.id, tc.slot); names() != tc.want {
			t.Fatalf("got %s want %s", names(), tc.want)
		}
	}
	c.moveOne(a, d2, d1)
	if c.CurrentTask != b || c.CurrentSub != 0 || names() != "123" {
		t.Fatal("moving the task takes its steps along and frees the timer")
	}
	c.setCurrent(a, s1, d1)
	if c.toggleDone(b, d1); c.CurrentSub != s1 {
		t.Fatal("explicitly chosen work on another day must stick")
	}
	c.deleteSub(a, s1, d1)
	if names() != "23" || c.CurrentSub != c.Tasks[c.find(a)].sub(s3).ID && c.CurrentSub != s2 {
		t.Fatalf("%s", names())
	}
}
