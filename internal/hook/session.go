package hook

import (
	"github.com/jzetterman/pathfinder/internal/config"
	"github.com/jzetterman/pathfinder/internal/edit"
	"github.com/jzetterman/pathfinder/internal/models"
)

// sessionStart looks for newer models in the lists on disk, and tells the user what changed.
func (h *Hook) sessionStart(Event) Result {
	// Without earlier picks, pf is not in use, or was taken out while this session was open.
	if !h.cfg.Hooks.Models || !models.Picked(h.home, h.cfg.Profile) {
		return Result{}
	}
	unlock, err := edit.Lock(h.home, 0)
	if err != nil {
		return Result{} // another pf is busy; the next session looks again
	}
	defer unlock()
	// Another pf can have changed the settings or left since. Run tells about a mistake in them.
	cfg, err := config.LoadProfile(h.home, h.cfg.Name())
	if err != nil || !cfg.Hooks.Models || !models.Picked(h.home, h.cfg.Profile) {
		return Result{}
	}
	report, err := models.Update(h.home, cfg)
	if err != nil {
		return failed(err)
	}
	if !report.Changed {
		return Result{}
	}
	return Result{Stdout: encode(map[string]any{"systemMessage": "pathfinder: " + report.News()})}
}
