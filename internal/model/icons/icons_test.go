package icons

import (
	"regexp"
	"testing"
)

func TestValid(t *testing.T) {
	for _, name := range All {
		if !Valid(name) {
			t.Errorf("%q is in All but not valid", name)
		}
	}
	for _, name := range []string{"", "Rocket", "rocket ", "unicorn", "<svg>", "https://ex.test/i.png"} {
		if Valid(name) {
			t.Errorf("%q should not be valid", name)
		}
	}
}

// Every icon is a lower-case, dash-separated name, listed once.
func TestAllAreUniqueNames(t *testing.T) {
	name := regexp.MustCompile(`^[a-z]+(-[a-z]+)*$`)
	seen := map[string]bool{}
	for _, k := range All {
		if !name.MatchString(k) {
			t.Errorf("%q is not a lower-case, dash-separated name", k)
		}
		if seen[k] {
			t.Errorf("%q is listed twice", k)
		}
		seen[k] = true
	}
	if len(All) == 0 {
		t.Fatal("no icons")
	}
}
