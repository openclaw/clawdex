package index

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/openclaw/clawdex/internal/markdown"
	"github.com/openclaw/clawdex/internal/model"
	"github.com/openclaw/clawdex/internal/repo"
	"github.com/openclaw/clawdex/internal/safefile"
)

type Store struct {
	Repo repo.Repo
}

func New(r repo.Repo) Store {
	return Store{Repo: r}
}

func (s Store) AddPerson(name string, emails, phones, tags []string, now time.Time) (model.Person, error) {
	p := markdown.NewPerson(name, now)
	p.Tags = cleanList(tags)
	for i, email := range cleanList(emails) {
		p.Emails = append(p.Emails, model.ContactValue{Value: email, Label: "other", Source: "manual", Primary: i == 0})
	}
	for i, phone := range cleanList(phones) {
		p.Phones = append(p.Phones, model.ContactValue{Value: phone, Label: "other", Source: "manual", Primary: i == 0})
	}
	p, err := s.createPerson(p)
	if err != nil {
		return model.Person{}, err
	}
	return p, s.Rebuild()
}

// A concurrent creator can claim a free path between the lookup and exclusive write.
func (s Store) createPerson(p model.Person) (model.Person, error) {
	p.Body = "# " + p.Name + "\n"
	slug := model.Slug(p.Name)
	start := 0
	for {
		dir, index, err := uniquePath(s.Repo.PeopleDir(), slug, "", start)
		if err != nil {
			return model.Person{}, err
		}
		p.Path = filepath.Join(dir, "person.md")
		err = markdown.CreatePerson(s.Repo.Path, p.Path, p)
		if errors.Is(err, os.ErrExist) {
			start = index + 1
			continue
		}
		if err != nil {
			return model.Person{}, err
		}
		return p, nil
	}
}

func (s Store) People() ([]model.Person, error) {
	if err := s.Repo.Require(); err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(s.Repo.PeopleDir())
	if err != nil {
		return nil, err
	}
	people := make([]model.Person, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		path := filepath.Join(s.Repo.PeopleDir(), entry.Name(), "person.md")
		p, report, err := markdown.ReadPerson(s.Repo.Path, path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if report.Needed && s.Repo.Config.Repair.AutoRepair {
			if err := markdown.RepairPerson(s.Repo.Path, path, s.Repo.RepairDir(), p, report, s.Repo.Config.Repair.BackupBeforeRepair); err != nil {
				return nil, err
			}
		}
		people = append(people, p)
	}
	slices.SortFunc(people, func(a, b model.Person) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return people, nil
}

func (s Store) FindPerson(query string) (model.Person, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return model.Person{}, errors.New("person query is required")
	}
	people, err := s.People()
	if err != nil {
		return model.Person{}, err
	}
	var matches []model.Person
	nq := model.NormalizeName(query)
	eq := model.NormalizeEmail(query)
	pq, numeric := phoneLookupKey(query)
	slug := model.Slug(query)
	for _, p := range people {
		switch {
		case p.ID == query:
			return p, nil
		case model.Slug(p.Name) == slug:
			matches = append(matches, p)
		case strings.Contains(model.NormalizeName(p.Name), nq):
			matches = append(matches, p)
		case personHasEmail(p, eq):
			matches = append(matches, p)
		case numeric && pq != "" && personHasPhone(p, pq):
			matches = append(matches, p)
		case !numeric && pq != "" && slices.ContainsFunc(p.Phones, func(v model.ContactValue) bool {
			key, _ := phoneLookupKey(v.Value)
			return key == pq
		}):
			matches = append(matches, p)
		}
	}
	if len(matches) == 0 {
		return model.Person{}, fmt.Errorf("no person matched %q", query)
	}
	if len(matches) > 1 {
		names := make([]string, 0, len(matches))
		for _, match := range matches {
			names = append(names, match.Name+" ("+match.ID+")")
		}
		return model.Person{}, fmt.Errorf("ambiguous person %q: %s", query, strings.Join(names, ", "))
	}
	return matches[0], nil
}

func (s Store) AddNote(personQuery string, note model.Note) (model.Note, error) {
	p, err := s.FindPerson(personQuery)
	if err != nil {
		return model.Note{}, err
	}
	note.PersonID = p.ID
	dir := filepath.Join(filepath.Dir(p.Path), "notes")
	stem := strings.TrimSuffix(markdown.NoteFileName(note), ".md")
	start := 0
	for {
		path, index, err := uniquePath(dir, stem, ".md", start)
		if err != nil {
			return model.Note{}, err
		}
		note.Path = path
		// Exclusive creation keeps concurrent note adds that picked the same
		// name from silently replacing each other.
		err = markdown.CreateNote(s.Repo.Path, path, note)
		if errors.Is(err, os.ErrExist) {
			start = index + 1
			continue
		}
		if err != nil {
			return model.Note{}, err
		}
		return note, nil
	}
}

func uniquePath(dir, stem, ext string, start int) (string, int, error) {
	for i := start; ; i++ {
		candidate := stem + ext
		if i > 0 {
			candidate = fmt.Sprintf("%s-%d%s", stem, i+1, ext)
		}
		path := filepath.Join(dir, candidate)
		_, err := os.Stat(path)
		if errors.Is(err, os.ErrNotExist) {
			return path, i, nil
		}
		if err != nil {
			return "", 0, err
		}
	}
}

func (s Store) Notes(personQuery string) ([]model.Note, error) {
	p, err := s.FindPerson(personQuery)
	if err != nil {
		return nil, err
	}
	return s.notesForPerson(p)
}

func (s Store) notesForPerson(p model.Person) ([]model.Note, error) {
	notes, _, err := s.loadNotes(p, s.Repo.Config.Repair.AutoRepair)
	return notes, err
}

func (s Store) RepairNotes(p model.Person, dryRun bool) (int, error) {
	_, needed, err := s.loadNotes(p, !dryRun)
	return needed, err
}

func (s Store) loadNotes(p model.Person, repair bool) ([]model.Note, int, error) {
	dir := filepath.Join(filepath.Dir(p.Path), "notes")
	relative, err := safefile.Relative(s.Repo.Path, dir)
	if err != nil {
		return nil, 0, err
	}
	_, err = safefile.ExistingPath(s.Repo.Path, relative)
	if errors.Is(err, os.ErrNotExist) {
		return nil, 0, nil
	}
	if err != nil {
		return nil, 0, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, 0, err
	}
	needed := 0
	notes := make([]model.Note, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".md" {
			continue
		}
		n, report, err := markdown.ReadNote(s.Repo.Path, filepath.Join(dir, entry.Name()))
		if err != nil {
			return nil, 0, err
		}
		if n.PersonID == "" {
			n.PersonID = p.ID
		}
		if report.Needed {
			needed++
			if repair {
				if err := markdown.RepairNote(s.Repo.Path, n.Path, s.Repo.RepairDir(), n, report, s.Repo.Config.Repair.BackupBeforeRepair); err != nil {
					return nil, 0, err
				}
			}
		}
		notes = append(notes, n)
	}
	slices.SortFunc(notes, func(a, b model.Note) int {
		return a.OccurredAt.Compare(b.OccurredAt)
	})
	return notes, needed, nil
}

func (s Store) Search(query string) ([]model.SearchHit, error) {
	query = strings.ToLower(strings.TrimSpace(query))
	if query == "" {
		return nil, errors.New("search query is required")
	}
	people, err := s.People()
	if err != nil {
		return nil, err
	}
	phoneQuery := phoneSearchQuery(query)
	var hits []model.SearchHit
	for _, p := range people {
		text := personSearchText(p)
		score := scoreText(text, query)
		if phoneQuery != "" {
			for _, phone := range p.Phones {
				score = max(score, strings.Count(model.NormalizePhone(phone.Value), phoneQuery))
			}
		}
		if score > 0 {
			hits = append(hits, model.SearchHit{Kind: "person", ID: p.ID, Name: p.Name, Path: p.Path, Score: score, Snippet: p.Name})
		}
		notes, err := s.notesForPerson(p)
		if err != nil {
			return nil, err
		}
		for _, n := range notes {
			text := strings.ToLower(strings.Join(append([]string{n.Kind, n.Source, n.Body}, n.Topics...), " "))
			if score := scoreText(text, query); score > 0 {
				hits = append(hits, model.SearchHit{Kind: "note", ID: n.ID, PersonID: p.ID, Name: p.Name, Path: n.Path, Score: score, Snippet: snippet(n.Body, query), Timestamp: n.OccurredAt})
			}
		}
	}
	slices.SortFunc(hits, func(a, b model.SearchHit) int {
		if a.Score == b.Score {
			return strings.Compare(a.Path, b.Path)
		}
		return cmp.Compare(b.Score, a.Score)
	})
	return hits, nil
}

func (s Store) Rebuild() error {
	people, err := s.People()
	if err != nil {
		return err
	}
	emails := map[string]string{}
	phones := map[string]string{}
	handles := map[string]string{}
	for _, p := range people {
		for _, email := range p.Emails {
			if v := model.NormalizeEmail(email.Value); v != "" {
				emails[v] = p.ID
			}
		}
		for _, phone := range p.Phones {
			if v := model.NormalizePhone(phone.Value); v != "" {
				phones[v] = p.ID
			}
		}
		for service, values := range p.Accounts {
			for _, value := range values {
				if value = strings.TrimSpace(value); value != "" {
					handles[strings.ToLower(service+":"+value)] = p.ID
				}
			}
		}
	}
	for name, value := range map[string]map[string]string{
		"emails.json":  emails,
		"phones.json":  phones,
		"handles.json": handles,
	} {
		data, err := json.MarshalIndent(value, "", "  ")
		if err != nil {
			return err
		}
		if err := safefile.AtomicWriteFile(s.Repo.Path, filepath.Join("index", name), append(data, '\n'), 0o600); err != nil {
			return err
		}
	}
	return nil
}

func cleanList(values []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	return out
}

func personHasEmail(p model.Person, email string) bool {
	for _, v := range p.Emails {
		if model.NormalizeEmail(v.Value) == email {
			return true
		}
	}
	return false
}

func personHasPhone(p model.Person, phone string) bool {
	for _, v := range p.Phones {
		if model.NormalizePhone(v.Value) == phone {
			return true
		}
	}
	return false
}

func personSearchText(p model.Person) string {
	parts := []string{p.ID, p.Name, p.SortName, p.Body}
	parts = append(parts, p.Tags...)
	for _, email := range p.Emails {
		parts = append(parts, email.Value)
	}
	for _, phone := range p.Phones {
		parts = append(parts, phone.Value)
	}
	for service, values := range p.Accounts {
		parts = append(parts, service)
		parts = append(parts, values...)
	}
	return strings.ToLower(strings.Join(parts, " "))
}

var (
	extension  = regexp.MustCompile(`;?(?:ext(?:n|ension)?|x|#)[:=#]*([0-9]+)$`)
	dialString = regexp.MustCompile(`^[0-9](?:[0-9,;*#]|[pw]+[0-9*#])*$`)
)

func phoneLookupKey(query string) (string, bool) {
	if strings.Contains(query, "@") || !strings.ContainsAny(query, "0123456789") {
		return "", false
	}
	// Remove formatting before recognizing extensions, keeping letters
	// significant in vanity numbers and mixed text like ticket555.
	key := strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || unicode.Is(unicode.Dash, r) || strings.ContainsRune("+()./", r) {
			return -1
		}
		return r
	}, strings.TrimPrefix(strings.ToLower(strings.TrimSpace(query)), "tel:"))
	key = extension.ReplaceAllString(key, "#$1")
	if dialString.MatchString(key) {
		return model.NormalizePhone(key), true
	}
	return strings.TrimPrefix(key, "00"), false
}

func phoneSearchQuery(query string) string {
	for _, r := range query {
		if r >= '0' && r <= '9' || unicode.IsSpace(r) || strings.ContainsRune("+()-.", r) {
			continue
		}
		return ""
	}
	return model.NormalizePhone(query)
}

func scoreText(text, query string) int {
	if text == query {
		return 100
	}
	return strings.Count(text, query)
}

func snippet(body, query string) string {
	lower := strings.ToLower(body)
	query = strings.ToLower(query)
	before, _, found := strings.Cut(lower, query)
	if !found {
		return ""
	}
	matchRune := len([]rune(before))
	queryRunes := len([]rune(query))
	bodyRunes := []rune(body)
	start := max(matchRune-40, 0)
	end := min(matchRune+queryRunes+80, len(bodyRunes))
	return strings.TrimSpace(string(bodyRunes[start:end]))
}
