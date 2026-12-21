package markdown

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/openclaw/clawdex/internal/model"
	"github.com/openclaw/clawdex/internal/safefile"
	"go.yaml.in/yaml/v3"
)

type RepairReport struct {
	Path              string   `json:"path"`
	Needed            bool     `json:"needed"`
	Problems          []string `json:"problems,omitempty"`
	RecoveredMetadata string   `json:"recovered_metadata,omitempty"`
}

func (r *RepairReport) missing(field string, missing bool) {
	if missing {
		r.Needed = true
		r.Problems = append(r.Problems, "missing "+field)
	}
}

func NewPerson(name string, now time.Time) model.Person {
	return model.Person{
		ID:        "person_" + uuid.NewString(),
		Name:      strings.TrimSpace(name),
		CreatedAt: now.UTC(),
		UpdatedAt: now.UTC(),
	}
}

func NewNote(personID, kind, source, body string, occurredAt, now time.Time, topics []string) model.Note {
	if occurredAt.IsZero() {
		occurredAt = now
	}
	return model.Note{
		ID:         "note_" + uuid.NewString(),
		PersonID:   personID,
		OccurredAt: occurredAt.UTC(),
		CapturedAt: now.UTC(),
		Kind:       strings.TrimSpace(kind),
		Source:     strings.TrimSpace(source),
		Confidence: "high",
		Privacy:    "normal",
		Topics:     topics,
		Body:       body,
	}
}

func readDocument[T any](root, path string, salvage func(string) T) (T, string, RepairReport, error) {
	var value T
	relative, err := safefile.Relative(root, path)
	if err != nil {
		return value, "", RepairReport{}, err
	}
	data, err := safefile.ReadFile(root, relative)
	if err != nil {
		return value, "", RepairReport{}, err
	}
	front, body, ok := splitFrontmatter(data)
	report := RepairReport{Path: path}
	if !ok {
		report.Needed = true
		report.Problems = []string{"missing YAML frontmatter"}
	} else if err := yaml.Unmarshal([]byte(front), &value); err != nil {
		report.Needed = true
		report.Problems = []string{"invalid YAML frontmatter: " + err.Error()}
		report.RecoveredMetadata = front
		value = salvage(front)
	}
	return value, strings.TrimLeft(body, "\n"), report, nil
}

func ReadPerson(root, path string) (model.Person, RepairReport, error) {
	p, body, report, err := readDocument(root, path, salvagePerson)
	if err != nil {
		return model.Person{}, RepairReport{}, err
	}
	p.Body, p.Path = body, path
	p.DamagedYAML = report.RecoveredMetadata
	if p.ID == "" && containsIdentity(p.DamagedYAML, "person_") {
		p.ID, err = misplacedPersonID(p.DamagedYAML)
		if err != nil {
			return model.Person{}, report, fmt.Errorf("%s: %w", path, err)
		}
	}
	report.missing("id", p.ID == "")
	report.missing("name", strings.TrimSpace(p.Name) == "")
	report.missing("created_at", p.CreatedAt.IsZero())
	report.missing("updated_at", p.UpdatedAt.IsZero())
	inferPerson(&p, path)
	return p, report, nil
}

func WritePerson(root, path string, p model.Person) error {
	return writePerson(root, path, p, safefile.AtomicWriteFile)
}

// CreatePerson writes a new person file and fails with an error matching
// os.ErrExist instead of replacing a file another writer created first.
func CreatePerson(root, path string, p model.Person) error {
	return writePerson(root, path, p, safefile.AtomicCreateFile)
}

type writeFunc func(root, relative string, data []byte, perm os.FileMode) error

func writePerson(root, path string, p model.Person, write writeFunc) error {
	relative, err := safefile.Relative(root, path)
	if err != nil {
		return err
	}
	inferPerson(&p, path)
	p.UpdatedAt = p.UpdatedAt.UTC()
	front, err := yaml.Marshal(p)
	if err != nil {
		return err
	}
	body := strings.TrimLeft(recoveredBody(p.Body, p.DamagedYAML), "\n")
	if body == "" {
		body = "# " + p.Name + "\n"
	}
	return write(root, relative, appendFrontmatter(front, body), 0o600)
}

func RepairPerson(root, path, repairRoot string, p model.Person, report RepairReport, backup bool) error {
	if !report.Needed {
		return nil
	}
	if backup {
		if err := backupOriginal(root, path, repairRoot); err != nil {
			return err
		}
	}
	return WritePerson(root, path, p)
}

func recoveredBody(body, metadata string) string {
	if metadata == "" {
		return body
	}
	block := "```yaml\n" + strings.TrimSpace(metadata) + "\n```"
	if strings.Contains(body, block) {
		return body
	}
	return strings.TrimRight(body, "\n") + "\n\n## Recovered metadata\n\n" + block + "\n"
}

func RepairNote(root, path, repairRoot string, n model.Note, report RepairReport, backup bool) error {
	if !report.Needed {
		return nil
	}
	if backup {
		if err := backupOriginal(root, path, repairRoot); err != nil {
			return err
		}
	}
	n.Body = recoveredBody(n.Body, report.RecoveredMetadata)
	return WriteNote(root, path, n)
}

func ReadNote(root, path string) (model.Note, RepairReport, error) {
	n, body, report, err := readDocument(root, path, salvageNote)
	if err != nil {
		return model.Note{}, RepairReport{}, err
	}
	n.Body, n.Path = body, path
	if n.ID == "" && containsIdentity(report.RecoveredMetadata, "note_") {
		return model.Note{}, report, fmt.Errorf("%s: ambiguous note ID in damaged metadata", path)
	}
	report.missing("id", n.ID == "")
	report.missing("person_id", n.PersonID == "")
	report.missing("occurred_at", n.OccurredAt.IsZero())
	report.missing("captured_at", n.CapturedAt.IsZero())
	report.missing("kind", n.Kind == "")
	report.missing("source", n.Source == "")
	inferNote(&n, path)
	return n, report, nil
}

func WriteNote(root, path string, n model.Note) error {
	return writeNote(root, path, n, safefile.AtomicWriteFile)
}

// CreateNote writes a new note file and fails with an error matching
// os.ErrExist instead of replacing a file another writer created first.
func CreateNote(root, path string, n model.Note) error {
	return writeNote(root, path, n, safefile.AtomicCreateFile)
}

func writeNote(root, path string, n model.Note, write writeFunc) error {
	relative, err := safefile.Relative(root, path)
	if err != nil {
		return err
	}
	inferNote(&n, path)
	front, err := yaml.Marshal(n)
	if err != nil {
		return err
	}
	return write(root, relative, appendFrontmatter(front, strings.TrimLeft(n.Body, "\n")), 0o600)
}

func splitFrontmatter(data []byte) (string, string, bool) {
	text := string(data)
	if !strings.HasPrefix(text, "---\n") && !strings.HasPrefix(text, "---\r\n") {
		return "", text, false
	}
	normalized := strings.ReplaceAll(text, "\r\n", "\n")
	rest := normalized[4:]
	front, body, ok := strings.Cut(rest, "\n---\n")
	if !ok {
		if front, ok := strings.CutSuffix(rest, "\n---"); ok {
			return front, "", true
		}
		return "", text, false
	}
	return front, body, true
}

func appendFrontmatter(front []byte, body string) []byte {
	var buf bytes.Buffer
	buf.WriteString("---\n")
	buf.Write(bytes.TrimSpace(front))
	buf.WriteString("\n---\n")
	buf.WriteString(strings.TrimLeft(body, "\n"))
	if buf.Bytes()[buf.Len()-1] != '\n' {
		buf.WriteByte('\n')
	}
	return buf.Bytes()
}

func inferPerson(p *model.Person, path string) {
	if p.ID == "" {
		p.ID = "person_" + uuid.NewString()
	}
	if strings.TrimSpace(p.Name) == "" {
		p.Name = nameFromBody(p.Body)
	}
	if strings.TrimSpace(p.Name) == "" {
		p.Name = strings.ReplaceAll(model.PathSlug(path), "-", " ")
	}
	if p.CreatedAt.IsZero() {
		p.CreatedAt = fileTime(path)
	}
	if p.UpdatedAt.IsZero() {
		p.UpdatedAt = fileTime(path)
	}
	if p.Accounts == nil {
		p.Accounts = map[string][]string{}
	}
}

func inferNote(n *model.Note, path string) {
	if n.ID == "" {
		n.ID = "note_" + uuid.NewString()
	}
	if n.OccurredAt.IsZero() {
		n.OccurredAt = fileTime(path)
	}
	if n.CapturedAt.IsZero() {
		n.CapturedAt = fileTime(path)
	}
	if n.Kind == "" {
		n.Kind = "note"
	}
	if n.Source == "" {
		n.Source = "manual"
	}
	if n.Confidence == "" {
		n.Confidence = "medium"
	}
	if n.Privacy == "" {
		n.Privacy = "normal"
	}
}

func nameFromBody(body string) string {
	for line := range strings.SplitSeq(body, "\n") {
		line = strings.TrimSpace(line)
		if title, ok := strings.CutPrefix(line, "# "); ok {
			return strings.TrimSpace(title)
		}
	}
	return ""
}

func fileTime(path string) time.Time {
	info, err := os.Stat(path)
	if err != nil {
		return time.Now().UTC()
	}
	return info.ModTime().UTC()
}

func backupOriginal(root, path, repairRoot string) error {
	relative, err := safefile.Relative(root, path)
	if err != nil {
		return err
	}
	original, err := safefile.ReadFile(root, relative)
	if err != nil {
		return err
	}
	repairRelative, err := safefile.Relative(root, repairRoot)
	if err != nil {
		return err
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	// Each repair owns a directory so repeated backups retain every original.
	destination := filepath.Join(repairRelative, time.Now().UTC().Format("20060102T150405Z")+"-"+uuid.NewString(), repairBackupRel(abs))
	return safefile.AtomicWriteFile(root, destination, original, 0o600)
}

func repairBackupRel(path string) string {
	clean := filepath.Clean(path)
	rel := strings.TrimPrefix(clean, filepath.VolumeName(clean))
	return strings.TrimPrefix(rel, string(filepath.Separator))
}

func salvageString(raw string) string {
	var value string
	if yaml.Unmarshal([]byte(raw), &value) == nil {
		return value
	}
	return strings.Trim(strings.TrimSpace(raw), `"'`)
}

// If an ID might still be present, do not generate a replacement during repair.
func containsIdentity(front, prefix string) bool {
	for line := range strings.SplitSeq(front, "\n") {
		key, value, ok := strings.Cut(line, ":")
		if !ok || salvageString(key) != "id" {
			continue
		}
		value = salvageString(value)
		if value == "" {
			continue
		}
		// Source mappings can have unrelated IDs even if the record has none.
		if key == strings.TrimLeft(key, " \t") || strings.HasPrefix(value, prefix) {
			return true
		}
	}
	return false
}

// An indented person ID can create a duplicate id in an external reference.
// Only recover a unique canonical ID when the other key identifies the source.
func misplacedPersonID(front string) (string, error) {
	var fields map[string]yaml.Node
	if err := yaml.Unmarshal([]byte(front), &fields); err != nil {
		return "", fmt.Errorf("cannot distinguish IDs in malformed metadata: %w", err)
	}
	var candidate string
	for _, source := range []string{"apple", "google"} {
		node := fields[source]
		if node.Kind != yaml.MappingNode {
			continue
		}
		var ids []string
		for i := 0; i < len(node.Content); i += 2 {
			if node.Content[i].Value == "id" {
				ids = append(ids, node.Content[i+1].Value)
			}
		}
		if len(ids) < 2 {
			continue
		}
		for _, id := range ids {
			if suffix, ok := strings.CutPrefix(id, "person_"); ok && uuid.Validate(suffix) == nil {
				if candidate != "" && candidate != id {
					return "", errors.New("ambiguous person IDs in damaged metadata")
				}
				candidate = id
			}
		}
	}
	if candidate == "" {
		return "", errors.New("ambiguous person ID in damaged metadata")
	}
	return candidate, nil
}

func salvagePerson(front string) model.Person {
	var p model.Person
	values := salvageScalars(front, false)
	p.ID = values["id"]
	p.Name = values["name"]
	p.SortName = values["sort_name"]
	p.Tags = splitList(values["tags"])
	p.CreatedAt = parseTime(values["created_at"])
	p.UpdatedAt = parseTime(values["updated_at"])
	return p
}

func salvageNote(front string) model.Note {
	var n model.Note
	values := salvageScalars(front, true)
	n.ID = values["id"]
	n.PersonID = values["person_id"]
	n.Kind = values["kind"]
	n.Source = values["source"]
	n.Account = values["account"]
	n.ExternalID = values["external_id"]
	n.Direction = values["direction"]
	n.Confidence = values["confidence"]
	n.Privacy = values["privacy"]
	n.Topics = splitList(values["topics"])
	n.OccurredAt = parseTime(values["occurred_at"])
	n.CapturedAt = parseTime(values["captured_at"])
	n.FollowUpAt = parseTime(values["follow_up_at"])
	return n
}

func salvageScalars(front string, note bool) map[string]string {
	out := map[string]string{}
	parent, child := len(front), 0
	for line := range strings.SplitSeq(front, "\n") {
		width := len(line) - len(strings.TrimLeft(line, " \t"))
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if width > parent && (child == 0 || width >= child) {
			if child == 0 {
				child = width
			}
			continue
		}
		parent, child = len(front), 0
		if strings.HasPrefix(line, "-") {
			var items []yaml.Node
			if yaml.Unmarshal([]byte(line), &items) != nil || len(items) != 1 ||
				items[0].Kind != yaml.ScalarNode || items[0].Style&(yaml.LiteralStyle|yaml.FoldedStyle) != 0 {
				parent = width
			}
			continue
		}
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		// Indentation after a scalar can be accidental. Skip children of
		// mappings and block values so apple.id cannot replace the record ID.
		key = salvageString(key)
		value = strings.TrimSpace(value)
		if mayContainNestedFields(key, value, note) {
			parent = width
		}
		if key == "id" {
			value = salvageString(value)
		} else {
			value = strings.Trim(value, `"'`)
		}
		if key == "id" && out[key] != "" && out[key] != value {
			delete(out, key)
			return out
		}
		if key != "" {
			out[key] = value
		}
	}
	return out
}

func mayContainNestedFields(key, value string, note bool) bool {
	if strings.HasPrefix(value, "|") || strings.HasPrefix(value, ">") {
		return true
	}
	switch key {
	case "id":
		return false
	case "name", "sort_name", "tags", "created_at", "updated_at":
		if !note {
			return false
		}
	case "person_id", "kind", "source", "account", "external_id", "direction",
		"confidence", "privacy", "topics", "occurred_at", "captured_at", "follow_up_at":
		if note {
			return false
		}
	}
	if value == "" || strings.HasPrefix(value, "#") {
		return true
	}
	if !strings.ContainsAny(value[:1], "{[&!") {
		return false
	}
	var doc yaml.Node
	if yaml.Unmarshal([]byte(value), &doc) != nil || len(doc.Content) == 0 {
		return true
	}
	// A standalone tag or anchor is an empty scalar until its children follow.
	node := doc.Content[0]
	return node.Kind == yaml.ScalarNode && node.Value == ""
}

func splitList(value string) []string {
	value = strings.TrimSpace(strings.Trim(value, "[]"))
	if value == "" {
		return nil
	}
	parts := strings.Split(value, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.Trim(strings.TrimSpace(part), `"'`)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

func parseTime(value string) time.Time {
	if strings.TrimSpace(value) == "" {
		return time.Time{}
	}
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02"} {
		t, err := time.Parse(layout, value)
		if err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}

func NoteFileName(n model.Note) string {
	t := n.OccurredAt.UTC()
	if t.IsZero() {
		t = time.Now().UTC()
	}
	kind := model.Slug(n.Kind)
	if kind == "person" {
		kind = "note"
	}
	return fmt.Sprintf("%s-%s.md", t.Format("2006-01-02T15-04-05Z"), kind)
}
