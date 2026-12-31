package edit

import "testing"

func TestRemoveTOML(t *testing.T) {
	for name, c := range map[string]struct {
		text, want string
		keep       bool
	}{
		"the only table":     {"[a]\nb = true\n", "", false},
		"it stays":           {"[a]\nb = true\n", "[a]\n", true},
		"at the end":         {"x = 1 # mine\n\n[a]\nb = true\n", "x = 1 # mine\n", false},
		"no empty line":      {"x = 1\n[a]\nb = true\n", "x = 1\n", false},
		"no last line end":   {"x = 1\n\n[a]\nb = true", "x = 1\n", false},
		"in the middle":      {"[m]\nx = 1\n\n[a]\nb = true\n\n[z]\nb = true\n", "[m]\nx = 1\n\n[z]\nb = true\n", false},
		"at the start":       {"[a]\nb = true\n\n[z]\nb = 1\n", "[z]\nb = 1\n", false},
		"another key":        {"[a]\nb = true\nc = 1\n", "[a]\nc = 1\n", false},
		"a comment":          {"[a]\n# why\nb = true # so\n", "[a]\n# why\n", false},
		"Windows line ends":  {"x = 1\r\n\r\n[a]\r\nb = true\r\n", "x = 1\r\n", false},
		"the same name":      {"b = 1\n[[a.c]]\nb = 1\n[a]\nb = true\n[c.a]\nb = 1\n", "b = 1\n[[a.c]]\nb = 1\n[c.a]\nb = 1\n", false},
		"a dotted key":       {"a.c = 1\na.b = true\n[z]\na.b = 1\n", "a.c = 1\n[z]\na.b = 1\n", false},
		"a comment on top":   {"[a] # why\nb = true\n", "[a] # why\n", false},
		"quoted, with space": {" [ \"a\" ]\n  \"b\" = true\n", "", false},
	} {
		if got, err := RemoveTOML(c.text, "a.b", c.keep); err != nil || got != c.want {
			t.Errorf("%s: %q, %v", name, got, err)
		}
	}
	for _, text := range []string{"a = { b = true }\n", "[z]\na.b = true\n", "", "[a]\nc = 1\n", "[a\n", "[[a]]\nb = true\n"} {
		if got, err := RemoveTOML(text, "a.b", false); err == nil {
			t.Errorf("%q became %q", text, got)
		}
	}
}
