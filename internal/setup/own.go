package setup

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jzetterman/pathfinder/internal/config"
	"github.com/jzetterman/pathfinder/internal/edit"
)

// The user's own skills are in one folder, and each harness gets a link to each of them. So a change in that folder
// counts at once, and a script in a skill stays one that can run.

// OwnSkills is the folder with the user's own skills for every profile, in their home folder.
const OwnSkills = ".config/pathfinder/skills"

// linked is the one name in the content of a skill that is a link. Its text is where the link goes.
const linked = ""

// ownFolders gives the folders with the user's own skills: that for every profile, and then those of each profile. With a
// name it gives only that profile's.
func ownFolders(home, profile string) []string {
	all := []string{filepath.Join(home, OwnSkills)}
	if profile != "" {
		return append(all, filepath.Join(config.ProfileFolder(home, profile), "skills"))
	}
	there, _ := os.ReadDir(config.ProfileFolder(home, "."))
	for _, d := range there {
		all = append(all, filepath.Join(config.ProfileFolder(home, d.Name()), "skills"))
	}
	return all
}

// ownSkills gives the user's own skills in these folders, by name: those with a SKILL.md. A later folder comes before an
// earlier one. A skill with the name of the extension would be a second part with that name.
func ownSkills(folders []string) (names []string, at map[string]string) {
	at = map[string]string{}
	for _, folder := range folders {
		var here []string
		there, _ := os.ReadDir(folder)
		for _, d := range there {
			name := d.Name()
			odd := !utf8.ValidString(name) || strings.ContainsFunc(name, func(r rune) bool { return !unicode.IsPrint(r) })
			if name[0] == '.' || name == extension || odd {
				continue
			}
			if info, err := os.Stat(filepath.Join(folder, name, skillFile)); err == nil && info.Mode().IsRegular() {
				names = dropName(names, name)
				here = append(here, name)
				at[name] = filepath.Join(folder, name)
			}
		}
		names = append(names, here...)
	}
	return names, at
}

// dropName takes a name out of a list. On a Mac, Unslop and unslop are one folder.
func dropName(names []string, name string) []string {
	return slices.DeleteFunc(names, func(other string) bool { return strings.EqualFold(other, name) })
}

// skillsOn gives the names of the skills to add in a profile: the user's own, and those of pf's that the settings turn on.
func skillsOn(home string, cfg config.Config) []string {
	return withOwn(ownFolders(home, cfg.Name()), cfg.Skills.On())
}

// skillNames gives the name of each skill that there is, in any profile.
func skillNames(home string) []string { return withOwn(ownFolders(home, ""), config.SkillNames()) }

// withOwn puts the user's own after the others, and takes out the one with the same name.
func withOwn(folders, names []string) []string {
	own, _ := ownSkills(folders)
	for _, name := range own {
		names = dropName(names, name)
	}
	return append(names, own...)
}

// ownSkill gives one of the user's own skills as a harness in this profile gets it, or nil when it is not there.
func ownSkill(home, profile, name string) content {
	_, at := ownSkills(ownFolders(home, config.Config{Profile: profile}.Name()))
	if at[name] == "" {
		return nil
	}
	return content{linked: at[name]}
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
	for _, folder := range ownFolders(home, "") {
		_, own := ownSkills([]string{folder})
		for name, place := range own {
			if real, err := filepath.EvalSymlinks(place); err != nil || real != at {
				continue
			}
			if name == filepath.Base(at) {
				return Present
			}
			return Yours
		}
		if real, err := filepath.EvalSymlinks(folder); err == nil && strings.HasPrefix(at, real+"/") {
			return Yours
		}
	}
	return ""
}

// ownPlace is what a link of ours leads to.
var ownPlace = regexp.MustCompile(`/\.config/pathfinder/(?:profiles/[^/]+/)?skills/([^/]+)$`)

// lookLink reads a link at a skill's place. ok is false for one that pf does not make.
func lookLink(at string) (t content, ok bool) {
	to, err := os.Readlink(at)
	place := ownPlace.FindStringSubmatch(to)
	ok = err == nil && utf8.ValidString(to) && place != nil && place[1] == filepath.Base(at)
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
