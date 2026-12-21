package index

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSearchNormalizesPhoneQueries(t *testing.T) {
	s := New(testRepo(t))
	if _, err := s.AddPerson("Ada", nil, []string{"+1 (555) 0100", "+1 222 3333"}, nil, time.Now()); err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{"15550100", "(555) 0100", "+1-555-0100", "0015550100"} {
		hits, err := s.Search(query)
		if err != nil || len(hits) != 1 || hits[0].Name != "Ada" {
			t.Errorf("%q: hits=%v err=%v", query, hits, err)
		}
	}
	for _, query := range []string{"ticket555", "01001222", "+---", "2/2", "2,2"} {
		hits, err := s.Search(query)
		if err != nil || len(hits) != 0 {
			t.Errorf("%q: unrelated hits=%v err=%v", query, hits, err)
		}
	}
}

func TestPeopleReportsUnreadablePerson(t *testing.T) {
	r := testRepo(t)
	dir := filepath.Join(r.PeopleDir(), "loop")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "person.md")
	if err := os.Symlink("person.md", path); err != nil {
		t.Fatal(err)
	}
	if _, err := New(r).People(); err == nil || !strings.Contains(err.Error(), "person.md") {
		t.Fatalf("unreadable person was hidden: %v", err)
	}
}

func TestFindPersonRequiresPhoneSyntax(t *testing.T) {
	s := New(testRepo(t))
	p, err := s.AddPerson("Ada", nil, []string{
		"+1 555 0100", "+1 555 0199 (ext. 42)", "+1 555 0198,42", "+1 555 0197,42#",
		"1-800-FLOWERS", "1-800-OPEN ext. 42",
	}, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{"ticket15550100", "user15550100@example.com", "x15550100", "1555ticket0100"} {
		if got, err := s.FindPerson(query); err == nil {
			t.Errorf("text %q matched %q by phone", query, got.Name)
		}
	}
	for _, query := range []string{
		"001-800-FLOWERS", "001 (555) 0100", "+1 555 0199 x42", "(1) 555-0199 ext. 42", "tel:+1-555-0199;ext=42",
		"+1 (555) 0199 (ext. 42)", "1555019942", "+1 (555) 0199 ext. #42", "+1 555 0199 extn. 42",
		"+1 555 / 0100", "+1 555‑0100", "+1 555 0198,42", "1-800-FLOWERS", "1 (800) FLOWERS", "+1 555 0199 ext: 42",
		"+1 555 0198p42", "+1 555 0198W42", "1 (800) OPEN x42", "+1 555 0197p42#",
	} {
		if got, err := s.FindPerson(query); err != nil || got.ID != p.ID {
			t.Errorf("lookup %q = %q, %v", query, got.ID, err)
		}
	}
}
