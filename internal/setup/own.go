package setup

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jzetterman/pathfinder/internal/config"
	"github.com/jzetterman/pathfinder/internal/edit"
)

// The user's own skills are in one folder, and each harness gets a link to each of them. So a change in that folder
// counts at once, and a script in a skill stays one that can run.

// OwnSkills is the folder with the user's own skills, in their home folder.
const OwnSkills = ".config/pathfinder/skills"

// linked is the one name in the content of a skill that is a link. Its text is where the link goes.
const linked = ""

// ownSkills gives the names of the user's own skills: the folders with a SKILL.md. One with the name of the extension
// would be a second part with that name.
func ownSkills(home string) (names []string) {
	there, _ := os.ReadDir(filepath.Join(home, OwnSkills))
	for _, d := range there {
		name := d.Name()
		odd := !utf8.ValidString(name) || strings.ContainsFunc(name, func(r rune) bool { return !unicode.IsPrint(r) })
		if name[0] == '.' || name == extension || odd {
			continue
		}
		if info, err := os.Stat(filepath.Join(home, OwnSkills, name, skillFile)); err == nil && info.Mode().IsRegular() {
			names = append(names, name)
		}
	}
	return names
}

// skillsOn gives the names of the skills to add: the user's own, and those of pf's that the settings turn on.
func skillsOn(home string, cfg config.Config) []string { return withOwn(home, cfg.Skills.On()) }

// skillNames gives the name of each skill that there is.
func skillNames(home string) []string { return withOwn(home, config.SkillNames()) }

// withOwn puts the user's own after the others, and takes out the one with the same name. On a Mac, Unslop and unslop are one folder.
func withOwn(home string, names []string) []string {
	own := ownSkills(home)
	names = slices.DeleteFunc(names, func(name string) bool {
		return slices.ContainsFunc(own, func(mine string) bool { return strings.EqualFold(mine, name) })
	})
	return append(names, own...)
}

// ownSkill gives one of the user's own skills as a harness gets it, or nil when it is not there.
func ownSkill(home, name string) content {
	if !slices.Contains(ownSkills(home), name) {
		return nil
	}
	return content{linked: filepath.Join(home, OwnSkills, name)}
}

// ownFiles reads the files behind the link, for a place that needs a copy. One that is more than a few text files has none.
func (t content) ownFiles() content {
	real, err := filepath.EvalSymlinks(t[linked])
	if err != nil {
		return nil
	}
	files, _ := look(real)
	return files
}

// inOwn gives the state of a skill's place that is somewhere in the user's own folder, or is a skill of theirs, since a harness's folder and
// that one can be links to each other. A link there would go to itself. It is "" for any other place.
func inOwn(home, at string) State {
	for _, name := range ownSkills(home) {
		if own, err := filepath.EvalSymlinks(filepath.Join(home, OwnSkills, name)); err != nil || own != at {
			continue
		}
		if name == filepath.Base(at) {
			return Present
		}
		return Yours
	}
	if own, err := filepath.EvalSymlinks(filepath.Join(home, OwnSkills)); err == nil && strings.HasPrefix(at, own+"/") {
		return Yours
	}
	return ""
}

// lookLink reads a link at a skill's place. ok is false for one that pf does not make.
func lookLink(at string) (t content, ok bool) {
	to, err := os.Readlink(at)
	ok = err == nil && utf8.ValidString(to) && strings.HasSuffix(to, "/"+OwnSkills+"/"+filepath.Base(at))
	return content{linked: to}, ok
}

// relink changes the link at a skill's place from had to want. "" is no link.
func relink(at, had, want string) error {
	now, err := os.Readlink(at)
	if err != nil {
		now = "" // Link checks what else is there
	}
	if now != had {
		return changedNow(at)
	}
	if want == "" {
		return edit.Remove(at)
	}
	return edit.Link(want, at)
}
