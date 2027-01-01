package hook

import (
	"errors"
	"os"
	"slices"
	"strings"
	"syscall"

	"github.com/jzetterman/pathfinder/internal/config"
	"github.com/jzetterman/pathfinder/internal/edit"
	"github.com/jzetterman/pathfinder/internal/models"
)

// sessionStart looks for newer models and updates local main, and tells the user what changed.
func (h *Hook) sessionStart(e Event) Result {
	news, err := h.newerModels()
	var texts []string
	for _, text := range []string{news, h.syncAtStart(e)} {
		if text != "" {
			texts = append(texts, text)
		}
	}
	said := strings.Join(texts, "\n")
	if err != nil { // a harness shows only the error then
		r := failed(err)
		r.Stderr = strings.TrimSpace(r.Stderr + "\n" + said)
		return r
	}
	if said == "" {
		return Result{}
	}
	return Result{Stdout: encode(map[string]any{"systemMessage": "pathfinder: " + said})}
}

// newerModels looks for newer models in the lists on disk, and says what changed.
func (h *Hook) newerModels() (string, error) {
	// Without earlier picks, pf is not in use, or was taken out while this session was open.
	if !h.cfg.Hooks.Models || !models.Picked(h.home, h.cfg.Profile) {
		return "", nil
	}
	unlock, err := edit.Lock(h.home, 0)
	if err != nil {
		return "", nil // another pf is busy; the next session looks again
	}
	defer unlock()
	// Another pf can have changed the settings or left since. Run tells about a mistake in them.
	cfg, err := config.LoadProfile(h.home, h.cfg.Name())
	if err != nil || !cfg.Hooks.Models || !models.Picked(h.home, h.cfg.Profile) {
		return "", nil
	}
	report, err := models.Update(h.home, cfg)
	if err != nil || !report.Changed {
		return "", err
	}
	return report.News(), nil
}

// syncAtStart updates the local default branch of the repo in which the session starts. It says what the user should
// hear: that the branch moved, or why it could not.
func (h *Hook) syncAtStart(e Event) string {
	if !h.cfg.Hooks.SyncOnStart || slices.Contains([]string{"compact", "fork", "reload"}, e.Source) {
		return "" // the agent is in the middle of its work
	}
	root := repoRoot(e.Cwd)
	if root == "" {
		return ""
	}
	if _, err := gitLine(root, "config", "--get", "remote.origin.url"); err != nil {
		return ""
	}
	common, err := gitLine(root, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return ""
	}
	// Several sessions can start at one time. The first one does it, since two would get in each other's way.
	if folder, err := os.Open(common); err == nil {
		defer folder.Close()
		if err := syscall.Flock(int(folder.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); errors.Is(err, syscall.EWOULDBLOCK) {
			return ""
		}
	}
	done, err := syncMain(root, atStart)
	if err != nil {
		text := "Could not update local main: " + err.Error()
		if strings.Contains(err.Error(), tookLonger) { // a download that was cut off starts from zero the next time
			text += ". If this happens each time, run git fetch origin once yourself"
		}
		return text + "."
	}
	if done.current {
		return ""
	}
	return done.did
}
