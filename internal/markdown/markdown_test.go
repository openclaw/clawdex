package markdown

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/openclaw/clawdex/internal/model"
)

func TestPersonRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "people", "ada", "person.md")
	now := time.Date(2026, 5, 8, 9, 15, 0, 0, time.UTC)
	p := NewPerson("Ada Lovelace", now)
	p.Tags = []string{"math"}
	p.Sources = map[string]model.PersonSource{"telecrawl": {Names: []string{"Ada Lovelace"}, Phones: []string{"15550100"}}}
	p.Body = "# Ada Lovelace\n\nNotes."
	if err := WritePerson(dir, path, p); err != nil {
		t.Fatal(err)
	}
	got, report, err := ReadPerson(dir, path)
	if err != nil {
		t.Fatal(err)
	}
	if report.Needed {
		t.Fatalf("unexpected repair report: %#v", report)
	}
	if got.ID != p.ID || got.Name != p.Name || strings.TrimSpace(got.Body) != strings.TrimSpace(p.Body) {
		t.Fatalf("roundtrip mismatch: %#v", got)
	}
	if got.Sources["telecrawl"].Phones[0] != "15550100" {
		t.Fatalf("sources = %#v", got.Sources)
	}
}

func TestPersonRepairSalvagesBrokenFrontmatter(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "people", "ada", "person.md")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	body := "---\nid: person_1\nname: Ada Lovelace\ntags: [math\n---\n# Ada\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	p, report, err := ReadPerson(dir, path)
	if err != nil {
		t.Fatal(err)
	}
	if !report.Needed || p.ID != "person_1" || p.Name != "Ada Lovelace" || p.Body != "# Ada\n" {
		t.Fatalf("repair = %#v person = %#v", report, p)
	}
	if err := RepairPerson(dir, path, filepath.Join(dir, ".clawdex", "repairs"), p, report, true); err != nil {
		t.Fatal(err)
	}
	repaired, _, err := ReadPerson(dir, path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(repaired.Body, "Recovered metadata") {
		t.Fatalf("missing recovered metadata in body: %q", repaired.Body)
	}
}

func TestBackupOriginalDoesNotCreateVolumeSegment(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "people", "ada", "person.md")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	original := "---\nid: person_1\nname: Ada Lovelace\ntags: [math\n---\n# Ada\n"
	if err := os.WriteFile(path, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	p, report, err := ReadPerson(dir, path)
	if err != nil {
		t.Fatal(err)
	}
	repairRoot := filepath.Join(dir, ".clawdex", "repairs")
	if err := RepairPerson(dir, path, repairRoot, p, report, true); err != nil {
		t.Fatal(err)
	}
	var backups []string
	err = filepath.WalkDir(repairRoot, func(walked string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, relErr := filepath.Rel(repairRoot, walked)
		if relErr != nil {
			return relErr
		}
		for part := range strings.SplitSeq(rel, string(filepath.Separator)) {
			if strings.HasSuffix(part, ":") {
				t.Fatalf("backup path created volume segment %q: %q", part, walked)
			}
		}
		if !d.IsDir() {
			backups = append(backups, walked)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(backups) != 1 {
		t.Fatalf("backups = %v", backups)
	}
	got, err := os.ReadFile(backups[0])
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != original {
		t.Fatalf("backup = %q", got)
	}
}

func TestRepairBackupRelStripsVolumeName(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "people", "ada", "person.md")
	rel := repairBackupRel(path)
	if vol := filepath.VolumeName(rel); vol != "" {
		t.Fatalf("backup rel kept volume %q: %q from %q", vol, rel, path)
	}
	if filepath.IsAbs(rel) {
		t.Fatalf("backup rel is still absolute: %q from %q", rel, path)
	}
	for part := range strings.SplitSeq(rel, string(filepath.Separator)) {
		if strings.HasSuffix(part, ":") {
			t.Fatalf("volume-like segment %q in backup rel %q from %q", part, rel, path)
		}
	}
}

func TestReadPersonMissingFrontmatterInfersNameFromHeading(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "people", "ada", "person.md")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("# Ada Heading\n\nBody"), 0o600); err != nil {
		t.Fatal(err)
	}
	p, report, err := ReadPerson(dir, path)
	if err != nil {
		t.Fatal(err)
	}
	if !report.Needed || p.Name != "Ada Heading" || p.ID == "" {
		t.Fatalf("person=%#v report=%#v", p, report)
	}
}

func TestReadPersonMalformedDelimiterUsesSlug(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "people", "slug-name", "person.md")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("---\nname: Ada\n# Missing close"), 0o600); err != nil {
		t.Fatal(err)
	}
	p, report, err := ReadPerson(dir, path)
	if err != nil {
		t.Fatal(err)
	}
	if !report.Needed || p.Name != "Missing close" {
		t.Fatalf("person=%#v report=%#v", p, report)
	}
}

func TestNoteRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "note.md")
	now := time.Date(2026, 5, 8, 10, 0, 0, 0, time.UTC)
	n := NewNote("person_1", "dm", "whatsapp", "hello", now, now, []string{"intro"})
	if err := WriteNote(dir, path, n); err != nil {
		t.Fatal(err)
	}
	got, report, err := ReadNote(dir, path)
	if err != nil {
		t.Fatal(err)
	}
	if report.Needed || got.ID != n.ID || got.PersonID != "person_1" || strings.TrimSpace(got.Body) != "hello" {
		t.Fatalf("got %#v report %#v", got, report)
	}
}

func TestSalvageMisindentedPersonID(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "person.md")
	const id = "person_01234567-89ab-4cde-8f01-23456789abcd"
	for _, source := range []string{"apple", "google"} {
		front := "name: Ada\n" + source + ":\n  id: external\n  id: " + id
		if err := os.WriteFile(path, []byte("---\n"+front+"\n---\n# Ada\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		person, report, err := ReadPerson(root, path)
		if err != nil || !report.Needed || person.ID != id {
			t.Errorf("%s: id = %q, %v", source, person.ID, err)
		}
	}
	if _, err := misplacedPersonID("apple:\n  id: first\n  id: second"); err == nil {
		t.Fatal("accepted ambiguous external IDs")
	}
	conflict := "---\ngoogle:\n  resource: people/123\n  id: " + id + "\ntags: invalid\n---\n"
	if err := os.WriteFile(path, []byte(conflict), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ReadPerson(root, path); err == nil {
		t.Fatal("a lone nested ID cannot safely identify the contact")
	}
	const missing = "---\napple:\n  id: external_123\nid: '' # assigned on repair\ntags: [unfinished\n---\n"
	if err := os.WriteFile(path, []byte(missing), 0o600); err != nil {
		t.Fatal(err)
	}
	if p, report, err := ReadPerson(root, path); err != nil || !report.Needed || !strings.HasPrefix(p.ID, "person_") {
		t.Errorf("missing person ID: %q, %v", p.ID, err)
	}
	if n, report, err := ReadNote(root, path); err != nil || !report.Needed || !strings.HasPrefix(n.ID, "note_") {
		t.Errorf("missing note ID: %q, %v", n.ID, err)
	}
}

func TestSalvageFindsTopLevelAfterIndentedFirstField(t *testing.T) {
	for _, front := range []string{
		"'id': person_ada\n\"name\": Ada",
		"  name: Ada\nid: person_ada",
		"  id: person_ada\nname: Ada",
		"name: Ada\n  id: person_ada",
		"id: person_ada\nname: Ada\nnotes: |\n  id: prose",
		"name: Ada\ntags:\n  - friend\n  id: person_ada",
		"name: Ada\ntags:\n  - friend\n    id: person_ada",
		"name: Ada\nsort_name:\n  id: person_ada",
		"name: Ada\ntags: [friend]\n  id: person_ada",
		"name: Ada\ntags: [unfinished\n  id: person_ada",
		"apple:\n    last_seen_at: 2026-01-01\n  id: person_ada\nname: Ada",
		"source:\n  id: crm-42\nid: person_ada\nname: Ada",
		"id: person_ada # prior contact\nid: 'person_ada'\nname: Ada",
		"name: Ada\napple: {id: apple_id}\n  id: person_ada",
		"apple: &ref\n  id: source\nid: person_ada\nname: Ada",
		"google: !!map\n  id: source\nid: person_ada\nname: Ada",
	} {
		contact := salvagePerson(front + "\napple:\n  id: external_123\ntags: [unfinished")
		if contact.ID != "person_ada" || contact.Name != "Ada" {
			t.Errorf("salvage %q = %q, %q", front, contact.ID, contact.Name)
		}
	}
}

func TestReadNoteRepairAndDefaults(t *testing.T) {
	for _, damaged := range []string{"topics: [unfinished\n  id: note_1", "topics:\n  - \"work: follow-up\"\n    id: note_1"} {
		if n := salvageNote(damaged); n.ID != "note_1" {
			t.Errorf("salvaged note id = %q", n.ID)
		}
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "note.md")
	body := "---\n\"id\": note_1\nperson_id: person_1\noccurred_at: 2026-05-08\ncaptured_at: 2026-05-08T09:00:00Z\ntopics: [one, two\n---\nBody\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	n, report, err := ReadNote(dir, path)
	if err != nil {
		t.Fatal(err)
	}
	if !report.Needed || n.ID != "note_1" || n.Kind != "note" || n.Source != "manual" || n.Privacy != "normal" || n.Body != "Body\n" {
		t.Fatalf("note=%#v report=%#v", n, report)
	}
}

func TestFrontmatterHelpers(t *testing.T) {
	front, body, ok := splitFrontmatter([]byte("---\nid: x\n---"))
	if !ok || strings.TrimSpace(front) != "id: x" || body != "" {
		t.Fatalf("front=%q body=%q ok=%v", front, body, ok)
	}
	for _, value := range []string{"2026-05-08", "2026-05-08T09:00:00Z", "bad"} {
		_ = parseTime(value)
	}
	n := NewNote("p", "", "", "", time.Time{}, time.Time{}, nil)
	if n.Kind != "" || !n.OccurredAt.IsZero() {
		t.Fatalf("new note zero = %#v", n)
	}
	if got := NoteFileName(n); !strings.HasSuffix(got, "-note.md") {
		t.Fatalf("note file = %q", got)
	}
}

func TestWritePersonOmitsEmptyStructsButKeepsNonEmpty(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "person.md")
	p := NewPerson("Ada", time.Now())
	p.Accounts = map[string][]string{"github": {"ada"}}
	p.Sources = map[string]model.PersonSource{"telecrawl": {Names: []string{"Ada"}, Phones: []string{"123"}}}
	p.Avatar.Path = "avatars/avatar.png"
	p.Avatar.Source = "manual"
	p.Google.Resource = "people/c1"
	if err := WritePerson(dir, path, p); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if !strings.Contains(text, "accounts:") || !strings.Contains(text, "sources:") || !strings.Contains(text, "avatar:") || !strings.Contains(text, "google:") || strings.Contains(text, "apple:") {
		t.Fatalf("frontmatter = %s", text)
	}
}

func TestMoreRepairAndNoteBranches(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "note.md")
	if err := os.WriteFile(path, []byte("body only"), 0o600); err != nil {
		t.Fatal(err)
	}
	n, report, err := ReadNote(dir, path)
	if err != nil {
		t.Fatal(err)
	}
	if !report.Needed || n.Kind != "note" || strings.TrimSpace(n.Body) != "body only" {
		t.Fatalf("note=%#v report=%#v", n, report)
	}
	now := time.Now().UTC()
	n.FollowUpAt = now
	if err := WriteNote(dir, path, n); err != nil {
		t.Fatal(err)
	}
	if err := RepairPerson(dir, path, filepath.Join(dir, "repairs"), modelPersonForTest(), RepairReport{}, true); err != nil {
		t.Fatal(err)
	}
	if nameFromBody("no heading") != "" {
		t.Fatal("expected no heading")
	}
	parentFile := filepath.Join(dir, "file")
	if err := os.WriteFile(parentFile, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := WritePerson(dir, filepath.Join(parentFile, "child"), modelPersonForTest()); err == nil {
		t.Fatal("expected atomic write mkdir error")
	}
}

func modelPersonForTest() model.Person {
	return NewPerson("Ada", time.Now())
}
