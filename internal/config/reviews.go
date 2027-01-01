package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
)

// Reviews says when an agent gets a review of its work. The projects are in the user's own file and not in a repo, so that no
// repo can spend the user's quota.
type Reviews struct {
	Start    Start `toml:"start"`
	AskIn    Names `toml:"ask-in"`    // repos, or folders with projects, with StartAsk whatever Start says
	AlwaysIn Names `toml:"always-in"` // the same for StartAlways
}

// Start is who starts a review.
type Start string

const (
	StartAsk    Start = "ask"    // the agent offers one, and the user says yes
	StartAlways Start = "always" // the agent starts one after each substantial change
)

// StartKey is the setting that a project can have for itself.
const StartKey = "reviews.start"

// In gives what counts in a project. paths are its folders: the main checkout, and the worktree if it is another one. The main
// checkout decides, and the worktree only if no folder in the lists has that. Of the folders that have it, the closest one
// counts, and between two that are as close, asking wins. A folder that is a repo has no other project.
func (r Reviews) In(home string, paths ...string) Start {
	for _, path := range paths {
		path = full(home, path)
		start, best := r.Start, 0
		for _, list := range []struct {
			folders Names
			start   Start
		}{{r.AskIn, StartAsk}, {r.AlwaysIn, StartAlways}} {
			for _, folder := range list.folders {
				folder = full(home, folder)
				inside := strings.HasPrefix(path, strings.TrimSuffix(folder, "/")+"/") && !isRepo(folder)
				if (path == folder || inside) && len(folder) > best {
					start, best = list.start, len(folder)
				}
			}
		}
		if best > 0 {
			return start
		}
	}
	return r.Start
}

func isRepo(folder string) bool {
	there := func(name string) bool { _, err := os.Stat(filepath.Join(folder, name)); return err == nil }
	return there(".git") || there("HEAD") && there("objects") // a bare one
}

// full gives the real path of a folder in the settings.
func full(home, path string) string {
	if path == "~" || strings.HasPrefix(path, "~/") {
		path = filepath.Join(home, path[1:])
	}
	if real, err := filepath.EvalSymlinks(path); err == nil {
		return real
	}
	return filepath.Clean(path)
}

// SetIn gives the text of a settings file in which this start counts for one project. It names the project also if that would
// have this start anyway, since a profile can have another one. now has the settings that count, see Add. both writes the two
// lists in any case: the file of a profile needs them, so that a later change in the shared one does not count there.
func SetIn(text string, now Config, home, project, value string, both bool) (string, error) {
	start := Start(value)
	if start != StartAsk && start != StartAlways {
		return "", badStart(start)
	}
	after := now.clone()
	r := &after.Reviews
	other := func(folder string) bool { return full(home, folder) == full(home, project) }
	r.AskIn, r.AlwaysIn = slices.DeleteFunc(r.AskIn, other), slices.DeleteFunc(r.AlwaysIn, other)
	list := map[Start]*Names{StartAsk: &r.AskIn, StartAlways: &r.AlwaysIn}[start]
	*list = append(*list, project)
	for _, list := range []struct {
		key      string
		old, new Names
	}{{"reviews.ask-in", now.Reviews.AskIn, r.AskIn}, {"reviews.always-in", now.Reviews.AlwaysIn, r.AlwaysIn}} {
		if !both && slices.Equal(list.old, list.new) {
			continue
		}
		var err error
		if text, err = change(text, list.key, func(v reflect.Value) error { setList(v, list.new); return nil }); err != nil {
			return "", err
		}
	}
	return text, nil
}

func badStart(start Start) error {
	return fmt.Errorf("%s is %q; use %s or %s", StartKey, start, StartAsk, StartAlways)
}

// check puts base's start in the place of a wrong one, and takes out folders that are no full path.
func (r *Reviews) check(base Start) (wrong []string) {
	if r.Start != StartAsk && r.Start != StartAlways {
		wrong = append(wrong, badStart(r.Start).Error())
		r.Start = base
	}
	for key, list := range map[string]*Names{"ask-in": &r.AskIn, "always-in": &r.AlwaysIn} {
		*list = slices.DeleteFunc(*list, func(folder string) bool {
			err := fullPath(folder)
			if err != nil {
				wrong = append(wrong, fmt.Sprintf("reviews.%s has %q; %v", key, folder, err))
			}
			return err != nil
		})
	}
	return wrong
}

func fullPath(path string) error {
	if path != "~" && !strings.HasPrefix(path, "~/") && !filepath.IsAbs(path) {
		return errors.New("start it with / or ~/")
	}
	return nil
}
