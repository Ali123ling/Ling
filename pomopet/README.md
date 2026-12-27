# PomoPet: a Pomodoro timer that lives on your desktop

A small orange pixel buddy sits on your desktop with a speech bubble showing the countdown.

![Pet moods: idle, focus, break, paused, session finished](preview.png)

* **Click** the pet to start / pause. **Drag** it anywhere. **Double-click** to open Tasks & Settings.
* **Right-click** (the pet or the tray icon) for: start/pause, reset, skip, always-on-top, start with Windows, hide, exit.
* Focus, short break and long break lengths are customizable, and so is "long break every N sessions".
* When a focus session ends you get a sound, a Windows notification, and a jumping pet telling you to take a break.
  The break can start automatically (on by default), and you are reminded again when the break is over.
* To-do list: add tasks, pick the one you are working on (shown in the bubble), and mark them done.
  Each task counts the pomodoros spent on it.
  * **Drag** a task up or down to reorder it (or select it and press Ctrl+Up / Ctrl+Down; Esc cancels a drag).
  * **Priorities** are colour coded: red = High, amber = Medium, green = Low. Pick one before adding a task;
    later, click the coloured label to change it, or right-click the task.
* Subtasks: select a main task and break it down in the column next to it. Press **Start** on a subtask to run the
  timer on it (**Pause** / **Resume** while it is running). The pet's bubble shows that subtask, the finished pomodoro
  is counted on it, and checking it off moves on to the next one. The main task shows the progress and the total.
* Calendar: every task is recorded under the day you add it to. Dots show how many tasks a day has
  (coloured = open, grey = done). Click a day to see its list, or to plan tasks for it.
  * **To next day** moves one unfinished task; **Move N unfinished** moves all of them. The original day keeps
    a "moved to" note, and the task remembers which day it came from.
  * **Hide calendar** collapses the calendar and timer settings; the `<` and `>` buttons still change the day.
  * If tasks from earlier days are still open, the pet tells you and one button brings them to today.

![Tasks, calendar and settings](screenshot.png)

* Pet moods: idle (blinks, looks around), focus (typing on a laptop), break (coffee, happy eyes),
  paused (dozing, "z z"), session finished (jumping).

Settings and tasks are saved to `%APPDATA%\PomoPet\config.json`.

## Build
Requires Go 1.24+ on any OS: `./build.sh` produces `PomoPet.exe` (Windows x64, no dependencies).
