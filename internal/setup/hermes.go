package setup

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/jzetterman/pathfinder/internal/edit"
)

// Hermes has no settings for hooks that need no approval. It loads plugins, and the one of pf calls each hook. The
// plugin is a folder of pf's own, as Pi's extension is, and it loads only when a list in config.yaml names it.

//go:embed hermes.py
var hermesPlugin string

//go:embed hermes.yaml
var hermesManifest string

// listed is the name of the part in config.yaml, which is also the list's own name there.
const listed = "plugins.enabled"

// pluginLists are the lists that say whether a plugin loads. One in both does not.
var pluginLists = []string{"enabled", "disabled"}

func listedHook() *Hook {
	name, _ := json.Marshal(extension)
	return &Hook{Event: "enabled", Group: name}
}

// unmade reports a file that Hermes has yet to write. It does so when it starts, and not once the file is there. A
// SOUL.md with only pf's block would take the place of the text that says who Hermes is.
func (h harness) unmade(text string) error {
	if h.name != "hermes" || strings.TrimSpace(text) != "" {
		return nil
	}
	return errors.New("Hermes has not written its own text in it yet. Start Hermes once, and then run `pf apply` again")
}

// othersPlugin reports whether d is a list of plugins in which our name stands for a plugin that pf did not write.
func (d doc) othersPlugin(home string, notes skillNotes) bool {
	if d.name != "hermes" || d.block {
		return false
	}
	at, err := edit.Real(d.extensionDir(home))
	now, odd := look(at)
	return err == nil && notes[at] == nil && (now != nil || odd != nil) && !callsPf(at)
}

// otherProfile tells the user when a plain `hermes` does not use the folder that pf adds to.
func (h harness) otherProfile(home string) string {
	if h.name != "hermes" || os.Getenv(h.folderVar) != "" {
		return ""
	}
	text, _, _, _ := edit.Read(filepath.Join(h.root(home), "active_profile"))
	name := strings.TrimSpace(text)
	if name == "" || name == "default" {
		return ""
	}
	return fmt.Sprintf("`hermes` now starts your profile %s, and pf adds to the default one. "+
		"For that one too, run HERMES_HOME=~/.hermes/profiles/%[1]s pf apply", name)
}

// parseYAML gives the top of the file, or nil for one with no values.
func parseYAML(text string) (*yaml.Node, error) {
	var doc yaml.Node
	var plain any // this one also finds a key that is there twice
	err := yaml.Unmarshal([]byte(text), &doc)
	if err == nil {
		err = doc.Decode(&plain)
	}
	switch {
	case strings.TrimSpace(text) != "" && err != nil:
		return nil, fmt.Errorf("it is not valid YAML: %w", err)
	case plain == nil:
		return nil, nil
	case doc.Content[0].Kind != yaml.MappingNode:
		return nil, errors.New("it is not a list of settings")
	}
	return doc.Content[0], nil
}

// member gives a key of a mapping and its value, or nil.
func member(node *yaml.Node, name string) (key, value *yaml.Node) {
	for i := 0; node != nil && node.Kind == yaml.MappingNode && i+1 < len(node.Content); i += 2 {
		if node.Content[i].Value == name {
			return node.Content[i], node.Content[i+1]
		}
	}
	return nil, nil
}

func isOurs(item *yaml.Node) bool { return item.Kind == yaml.ScalarNode && item.Value == extension }

// findListed looks at the values as Hermes reads them, since a list can also be an alias of another one.
func findListed(text string) (spots []spot) {
	for _, list := range pluginLists {
		_, names, _ := split(text, list) // valid reports the error
		for _, name := range names {
			if name == extension {
				hook := listedHook()
				hook.Event = list
				spots = append(spots, spot{hook: hook})
			}
		}
	}
	return spots
}

// putListed makes the file name our plugin in the list of want, and in no other. nil takes it out. A list that is empty
// after that goes too, unless goal has it, see put.
func putListed(text string, want *Hook, goal string) (string, error) {
	for _, at := range findListed(text) {
		if want != nil && at.hook.Event == want.Event {
			return text, nil
		}
		after, err := unlist(text, at.hook.Event, goal)
		if err = checkList(text, after, at.hook.Event, false, err); err != nil {
			return "", fmt.Errorf("%w. Take %s out of %s in it yourself", err, extension, "plugins."+at.hook.Event)
		}
		text = after
	}
	if want == nil {
		return text, nil
	}
	after, err := enlist(text, want.Event)
	if err = checkList(text, after, want.Event, true, err); err != nil {
		return "", fmt.Errorf("%w. Run `hermes plugins enable %s` to do it with Hermes", err, extension)
	}
	return after, nil
}

var errList = errors.New("pf cannot change the list of plugins in this file")

// checkList reads the file again, since enlist and unlist work on its lines: all but the one name must be the same.
func checkList(before, after, list string, in bool, err error) error {
	was, names, err1 := split(before, list)
	is, now, err2 := split(after, list)
	names = slices.DeleteFunc(names, func(name any) bool { return name == extension })
	if in {
		names = append(names, extension)
	}
	if err != nil || err1 != nil || err2 != nil || !reflect.DeepEqual(was, is) || !slices.EqualFunc(names, now, reflect.DeepEqual) {
		return errList
	}
	return nil
}

// split gives the settings without one of the lists of plugins, and that list.
func split(text, list string) (rest map[string]any, names []any, err error) {
	if _, err := parseYAML(text); err != nil {
		return nil, nil, err
	}
	rest = map[string]any{}
	_ = yaml.Unmarshal([]byte(text), &rest)
	if plugins, _ := rest["plugins"].(map[string]any); plugins != nil {
		names, _ = plugins[list].([]any)
		if delete(plugins, list); len(plugins) > 0 {
			return rest, names, nil
		}
	}
	if rest["plugins"] == nil || reflect.DeepEqual(rest["plugins"], map[string]any{}) {
		delete(rest, "plugins")
	}
	return rest, names, nil
}

// splitLines gives the lines of a file with their ends. YAML also ends a line at characters that are rare in a file, and
// pf would then count wrong.
func splitLines(text string) ([]string, error) {
	if strings.ContainsAny(strings.ReplaceAll(text, "\r\n", "\n"), "\r\u0085\u2028\u2029") {
		return nil, errList
	}
	return strings.SplitAfter(text, "\n"), nil
}

// enlist adds our name to a list. It changes only lines, so the user's comments and layout stay.
func enlist(text, list string) (string, error) {
	root, err := parseYAML(text)
	if err != nil {
		return "", err
	}
	lines, err := splitLines(text)
	if err != nil {
		return "", err
	}
	end := "\n"
	if strings.Contains(text, "\r\n") {
		end = "\r\n"
	}
	// after adds lines below the one with this number. Each has its indent.
	after := func(line int, add ...string) (string, error) {
		if last := lines[line-1]; last != "" && !strings.HasSuffix(last, "\n") {
			lines[line-1] += end
		}
		return strings.Join(slices.Insert(lines, line, strings.Join(add, end)+end), ""), nil
	}
	key, plugins := member(root, "plugins")
	at, names := member(plugins, list)
	indent := func(column int) string { return strings.Repeat(" ", column-1) }
	switch {
	case key == nil:
		return after(len(lines), "plugins:", "  "+list+":", "    - "+extension)
	case plugins.Tag == "!!null":
		return after(key.Line, "  "+list+":", "    - "+extension)
	case plugins.Kind != yaml.MappingNode || plugins.Style&yaml.FlowStyle != 0:
		return "", errList
	case at == nil:
		in := indent(plugins.Content[0].Column)
		return after(key.Line, in+list+":", in+"  - "+extension)
	case names.Tag == "!!null":
		return after(at.Line, indent(at.Column)+"  - "+extension)
	case names.Kind != yaml.SequenceNode:
		return "", errList
	case names.Style&yaml.FlowStyle != 0:
		return inline(lines, names, appended)
	}
	last := names.Content[len(names.Content)-1].Line
	return after(last, indent(names.Column)+"- "+extension)
}

// unlist takes our name out of a list that has it.
func unlist(text, list, goal string) (string, error) {
	root, err := parseYAML(text)
	if err != nil {
		return "", err
	}
	lines, err := splitLines(text)
	if err != nil {
		return "", err
	}
	_, plugins := member(root, "plugins")
	at, names := member(plugins, list)
	if names == nil || names.Kind != yaml.SequenceNode {
		return "", errList
	}
	if names.Style&yaml.FlowStyle != 0 {
		if text, err = inline(lines, names, without); err != nil || len(names.Content) > 1 {
			return text, err
		}
		return emptied(lines, root, list, goal), nil
	}
	i := slices.IndexFunc(names.Content, isOurs)
	if i < 0 {
		return "", errList
	}
	ours := names.Content[i]
	line := lines[ours.Line-1]
	if !strings.HasPrefix(strings.TrimSpace(line), "-") { // it is on a line of its own
		return "", errList
	}
	lines[ours.Line-1] = ""
	if at := strings.LastIndex(line, ours.LineComment); ours.LineComment != "" && at >= 0 { // the user wrote it there
		lines[ours.Line-1] = line[:strings.Index(line, "-")] + line[at:]
	}
	if len(names.Content) > 1 {
		return strings.Join(lines, ""), nil
	}
	line = lines[at.Line-1]
	head, rest, _ := strings.Cut(line, ":")
	lines[at.Line-1] = head + ": []" + rest // without a value, the key would have no list
	return emptied(lines, root, list, goal), nil
}

// emptyList is a line with a key and an empty list: the key, and what comes after the list.
var emptyList = regexp.MustCompile(`(?s)^([^:]*):[ \t]*\[[ \t]*\](.*)$`)

// emptied gives the text after our name was the last one in a list. The list goes if it is not in goal.
func emptied(lines []string, root *yaml.Node, list, goal string) string {
	key, plugins := member(root, "plugins")
	at, _ := member(plugins, list)
	was, _ := parseYAML(goal)
	hadKey, had := member(was, "plugins")
	hadList, value := member(had, list)
	parts := emptyList.FindStringSubmatch(lines[at.Line-1])
	switch {
	case parts == nil: // the user wrote it in another way, so it stays
	case hadList != nil && value.Tag == "!!null":
		lines[at.Line-1] = parts[1] + ":" + parts[2]
	case hadList == nil && strings.TrimSpace(parts[2]) == "":
		lines[at.Line-1] = ""
		if _, rest, _ := strings.Cut(lines[key.Line-1], ":"); hadKey == nil && len(plugins.Content) == 2 && strings.TrimSpace(rest) == "" {
			lines[key.Line-1] = ""
		}
	}
	return strings.Join(lines, "")
}

// inline changes the text between the brackets of a list such as [a, b], if that is on one line.
func inline(lines []string, names *yaml.Node, change func(string) string) (string, error) {
	line := lines[names.Line-1]
	from := names.Column
	to := strings.Index(line, "]")
	if from > len(line) || line[from-1] != '[' || to < from {
		return "", errList
	}
	lines[names.Line-1] = line[:from] + change(line[from:to]) + line[to:]
	return strings.Join(lines, ""), nil
}

// appended and without are each other's opposite, also for spaces and a comma at the end.
func appended(items string) string {
	text := strings.TrimRight(items, " \t")
	space := items[len(text):]
	switch {
	case text == "":
		return extension + space
	case strings.HasSuffix(text, ","):
		return text + " " + extension + "," + space
	}
	return text + ", " + extension + space
}

func without(items string) string {
	all := strings.Split(items, ",")
	i := slices.IndexFunc(all, func(item string) bool { return strings.Trim(item, " \t\"'") == extension })
	if i < 0 {
		return items
	}
	space := all[i][len(strings.TrimRight(all[i], " \t")):]
	if all = slices.Delete(all, i, i+1); i == len(all) {
		return strings.Join(all, ",") + space
	}
	return strings.Join(all, ",")
}
