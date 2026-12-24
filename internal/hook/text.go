package hook

import (
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/jzetterman/pathfinder/internal/shell"
)

// stockWords are words that mark text as written by a model.
var stockWords = regexp.MustCompile(`(?i)\b(delve|tapestry|testament to|pivotal|seamless|utilize|game-changer|` +
	`it's worth noting|in today's fast-paced)(?:s|d|ed|ing|ly)?\b`)

// checkText lints commit messages, and pull request and issue text, for em dashes and
// stock words.
func checkText(script *shell.Script, s *space) string {
	var texts []string
	for _, c := range script.Commands {
		messages, files := messageParts(c)
		texts = append(texts, messages...)
		input := c.Texts
		if len(input) == 0 { // from a pipe or a variable: any here-document can be the one
			input = script.Heredocs
		}
		if slices.ContainsFunc(messages, func(m string) bool { return strings.Contains(m, shell.Hidden) }) {
			texts = append(texts, input...)
		}
		for _, name := range files {
			if name == "-" || name == "/dev/stdin" {
				texts = append(texts, input...)
				continue
			}
			for _, path := range slices.Backward(s.at(c).in(c).paths(name)) { // the last cd first
				if data, err := os.ReadFile(path); err == nil {
					texts = append(texts, clip(string(data), 200_000))
					break
				}
			}
		}
	}
	text := strings.Join(texts, "\n")
	var found []string
	if strings.Contains(text, "\u2014") {
		found = append(found, "an em dash")
	}
	for _, m := range stockWords.FindAllStringSubmatch(text, -1) {
		if word := `"` + strings.ToLower(m[1]) + `"`; !slices.Contains(found, word) {
			found = append(found, word)
		}
	}
	if len(found) == 0 {
		return ""
	}
	return "Blocked: the message has " + strings.Join(found, ", ") +
		". Write it in plain words, with a period, comma or colon for a dash, and try again."
}

// messageParts gives the message texts and message files of a git commit, or of a gh
// command that writes to a pull request or an issue.
func messageParts(c shell.Command) (texts, files []string) {
	var textFlags, fileFlags []string
	var shortText, shortFile string
	var rest []string
	switch c.Program {
	case "git":
		sub, args := gitSubcommand(c.Args)
		if sub != "commit" {
			return nil, nil
		}
		textFlags, fileFlags, shortText, shortFile, rest = []string{"--message"}, []string{"--file"}, "m", "F", args
	case "gh":
		if len(c.Args) < 2 || c.Args[0] != "pr" && c.Args[0] != "issue" ||
			!slices.Contains([]string{"create", "edit", "comment", "review"}, c.Args[1]) {
			return nil, nil
		}
		textFlags, fileFlags, shortText, shortFile, rest = []string{"--title", "--body"}, []string{"--body-file"}, "tb", "F", c.Args[2:]
	default:
		return nil, nil
	}
	rest = beforeDashes(rest)
	for i := 0; i < len(rest); i++ {
		arg := rest[i]
		take := func(target *[]string, inline string, has bool) {
			if has {
				*target = append(*target, inline)
			} else if i+1 < len(rest) {
				i++
				*target = append(*target, rest[i])
			}
		}
		if name, value, has := strings.Cut(arg, "="); slices.Contains(textFlags, name) {
			take(&texts, value, has)
		} else if slices.Contains(fileFlags, name) {
			take(&files, value, has)
		} else if len(arg) > 1 && arg[0] == '-' && arg[1] != '-' {
			for k := 1; k < len(arg); k++ {
				inline := arg[k+1:]
				if strings.IndexByte(shortText, arg[k]) >= 0 {
					take(&texts, inline, inline != "")
					break
				}
				if strings.IndexByte(shortFile, arg[k]) >= 0 {
					take(&files, inline, inline != "")
					break
				}
			}
		}
	}
	return texts, files
}
