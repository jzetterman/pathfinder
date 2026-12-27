package hook

import (
	"github.com/jzetterman/pathfinder/internal/edit"
	"github.com/jzetterman/pathfinder/internal/models"
)

// sessionStart looks for newer models in the lists on disk, and tells the user what changed.
func (h *Hook) sessionStart(Event) Result {
	// Without earlier picks, pf is not in use, or was taken out while this session was open.
	if !h.cfg.Hooks.Models || !h.valid || !models.Picked(h.home) {
		return Result{}
	}
	unlock, err := edit.Lock(h.home, 0)
	if err != nil {
		return Result{} // another pf is busy; the next session looks again
	}
	defer unlock()
	report, err := models.Update(h.home, h.cfg)
	if err != nil {
		return failed(err)
	}
	if !report.Changed {
		return Result{}
	}
	return Result{Stdout: encode(map[string]any{"systemMessage": "pathfinder: " + report.News()})}
}
