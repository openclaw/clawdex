package index

import (
	"maps"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/openclaw/clawdex/internal/avatar"
	"github.com/openclaw/clawdex/internal/markdown"
	"github.com/openclaw/clawdex/internal/model"
)

type importOptions struct {
	DryRun       bool
	MatchNames   bool
	TrackSources bool
}

func (s Store) ImportContacts(source string, contacts []model.SourceContact, dryRun bool, now time.Time) ([]model.ImportChange, error) {
	return s.importContacts(source, contacts, importOptions{DryRun: dryRun, MatchNames: true}, now)
}

func (s Store) ImportCrawlerContacts(source string, contacts []model.SourceContact, dryRun bool, now time.Time) ([]model.ImportChange, error) {
	return s.importContacts(source, contacts, importOptions{DryRun: dryRun, TrackSources: true}, now)
}

func (s Store) importContacts(source string, contacts []model.SourceContact, opts importOptions, now time.Time) ([]model.ImportChange, error) {
	people, err := s.People()
	if err != nil {
		return nil, err
	}
	var index contactIndex
	changes := make([]model.ImportChange, 0)
	for _, contact := range contacts {
		contact.Source = source
		if strings.TrimSpace(contact.Name) == "" {
			continue
		}
		idx := index.match(people, contact, opts.MatchNames)
		if idx < 0 {
			p := markdown.NewPerson(contact.Name, now)
			p.Tags = cleanList(contact.Tags)
			p.Emails = sourceValues(contact.Emails, source, model.NormalizeEmail)
			p.Phones = sourceValues(contact.Phones, source, model.NormalizePhone)
			p.Accounts = cleanAccounts(contact.Accounts)
			if opts.TrackSources {
				p.Sources = mergePersonSources(p.Sources, source, contact)
			}
			setExternal(&p, source, contact, now)
			change := model.ImportChange{Action: "create", PersonID: p.ID, Name: p.Name, Source: contact}
			if !opts.DryRun {
				created, err := s.createPerson(p)
				if err != nil {
					return nil, err
				}
				if contact.Avatar != nil {
					withAvatar, _, err := avatar.SetImported(s.Repo.Path, created, *contact.Avatar, source, now)
					if err != nil {
						return nil, err
					}
					if withAvatar.Avatar.Path != "" {
						withAvatar.UpdatedAt = now.UTC()
						if err := markdown.WritePerson(s.Repo.Path, withAvatar.Path, withAvatar); err != nil {
							return nil, err
						}
						created = withAvatar
					}
				}
				change.PersonID = created.ID
				change.Path = created.Path
				people = append(people, created)
			} else {
				dir, _, err := uniquePath(s.Repo.PeopleDir(), model.Slug(p.Name), "", 0)
				if err != nil {
					return nil, err
				}
				p.Path = filepath.Join(dir, "person.md")
				if contact.Avatar != nil {
					if _, err := avatar.ValidateImported(s.Repo.Path, p, *contact.Avatar, source); err != nil {
						return nil, err
					}
				}
				people = append(people, p)
			}
			i := len(people) - 1
			index.add(i, people[i].Emails, people[i].Phones)
			changes = append(changes, change)
			continue
		}
		p := people[idx]
		beforeEmails := len(p.Emails)
		beforePhones := len(p.Phones)
		beforeTags := slices.Clone(p.Tags)
		beforeAccounts := cloneAccounts(p.Accounts)
		beforeSources := cloneSources(p.Sources)
		beforeApple := p.Apple
		beforeGoogle := p.Google
		matchedContact := contact
		if opts.TrackSources {
			matchedContact = index.forPerson(people, idx, contact)
		}
		p.Tags = appendMissingStrings(p.Tags, contact.Tags)
		p.Emails = appendMissingValues(p.Emails, matchedContact.Emails, source, model.NormalizeEmail)
		p.Phones = appendMissingValues(p.Phones, matchedContact.Phones, source, model.NormalizePhone)
		p.Accounts = mergeAccounts(p.Accounts, contact.Accounts)
		if opts.TrackSources {
			p.Sources = mergePersonSources(p.Sources, source, matchedContact)
		}
		setExternal(&p, source, contact, now)
		avatarChanged := false
		if contact.Avatar != nil {
			if opts.DryRun {
				avatarChanged, err = avatar.ValidateImported(s.Repo.Path, p, *contact.Avatar, source)
			} else {
				p, avatarChanged, err = avatar.SetImported(s.Repo.Path, p, *contact.Avatar, source, now)
			}
			if err != nil {
				return nil, err
			}
		}
		externalChanged := p.Apple != beforeApple || p.Google != beforeGoogle
		tagsChanged := !slices.Equal(beforeTags, p.Tags)
		accountsChanged := !maps.EqualFunc(beforeAccounts, p.Accounts, slices.Equal[[]string])
		sourcesChanged := !reflect.DeepEqual(beforeSources, p.Sources)
		if len(p.Emails) == beforeEmails && len(p.Phones) == beforePhones && !tagsChanged && !accountsChanged && !sourcesChanged && !externalChanged && !avatarChanged {
			continue
		}
		change := model.ImportChange{Action: "update", PersonID: p.ID, Name: p.Name, Source: matchedContact, Path: p.Path}
		if !opts.DryRun {
			p.UpdatedAt = now.UTC()
			if err := markdown.WritePerson(s.Repo.Path, p.Path, p); err != nil {
				return nil, err
			}
		}
		people[idx] = p
		index.add(idx, p.Emails[beforeEmails:], p.Phones[beforePhones:])
		changes = append(changes, change)
	}
	if !opts.DryRun {
		return changes, s.Rebuild()
	}
	return changes, nil
}

// Values are only added during an import. Matching needs the earliest person
// in the current slice. Crawler attribution also needs to know whether any
// other person owns the value, even if the first owner is the match.
type valueOwner struct {
	first  int
	shared bool
}

type valueOwners map[string]valueOwner

func (owners valueOwners) add(idx int, values []model.ContactValue, normalize func(string) string) {
	if owners == nil {
		return
	}
	for _, v := range values {
		key := normalize(v.Value)
		if key == "" {
			continue
		}
		owner, ok := owners[key]
		if !ok {
			owners[key] = valueOwner{first: idx}
		} else if idx != owner.first {
			owners[key] = valueOwner{first: min(idx, owner.first), shared: true}
		}
	}
}

func (owners valueOwners) match(values []model.ContactValue, normalize func(string) string) int {
	first := -1
	for _, v := range values {
		if owner, ok := owners[normalize(v.Value)]; ok && (first < 0 || owner.first < first) {
			first = owner.first
		}
	}
	return first
}

func (owners valueOwners) forPerson(idx int, values []model.ContactValue, normalize func(string) string) []model.ContactValue {
	out := make([]model.ContactValue, 0, len(values))
	for _, value := range values {
		key := normalize(value.Value)
		owner, found := owners[key]
		if key == "" || (found && (owner.first != idx || owner.shared)) {
			continue
		}
		out = append(out, value)
	}
	return out
}

type contactIndex struct {
	emails, phones valueOwners
}

func (c contactIndex) add(idx int, emails, phones []model.ContactValue) {
	c.emails.add(idx, emails, model.NormalizeEmail)
	c.phones.add(idx, phones, model.NormalizePhone)
}

func (c *contactIndex) prepare(people []model.Person, contact model.SourceContact) {
	// Build each index on first use. Crawler exports can be phone-only.
	if len(contact.Emails) != 0 && c.emails == nil {
		c.emails = make(valueOwners)
		for i := range people {
			c.emails.add(i, people[i].Emails, model.NormalizeEmail)
		}
	}
	if len(contact.Phones) != 0 && c.phones == nil {
		c.phones = make(valueOwners)
		for i := range people {
			c.phones.add(i, people[i].Phones, model.NormalizePhone)
		}
	}
}

func (c *contactIndex) forPerson(people []model.Person, idx int, contact model.SourceContact) model.SourceContact {
	// An account match can skip both lookups, but the values may belong to someone else.
	c.prepare(people, contact)
	contact.Emails = c.emails.forPerson(idx, contact.Emails, model.NormalizeEmail)
	contact.Phones = c.phones.forPerson(idx, contact.Phones, model.NormalizePhone)
	return contact
}

func (c *contactIndex) match(people []model.Person, contact model.SourceContact, matchNames bool) int {
	contact.Accounts = cleanAccounts(contact.Accounts)
	if len(contact.Accounts) > 0 {
		for i, p := range people {
			if accountsOverlap(p.Accounts, contact.Accounts) {
				return i
			}
		}
	}
	if contact.ExternalID != "" && (contact.Source == "apple" || contact.Source == "google") {
		for i, p := range people {
			if (contact.Source == "apple" && p.Apple.ID == contact.ExternalID) ||
				(contact.Source == "google" && p.Google.Resource == contact.ExternalID) {
				return i
			}
		}
	}
	c.prepare(people, contact)
	if idx := c.emails.match(contact.Emails, model.NormalizeEmail); idx >= 0 {
		return idx
	}
	if idx := c.phones.match(contact.Phones, model.NormalizePhone); idx >= 0 {
		return idx
	}
	if !matchNames {
		return -1
	}
	name := model.NormalizeName(contact.Name)
	for i, p := range people {
		if name != "" && model.NormalizeName(p.Name) == name && !sourceIdentityConflicts(p, contact) {
			return i
		}
	}
	return -1
}

// sourceIdentityConflicts reports whether p already carries a different
// identity from contact's source. A shared display name alone must not merge
// two distinct source records, such as two Apple contacts named "John Smith".
func sourceIdentityConflicts(p model.Person, contact model.SourceContact) bool {
	switch contact.Source {
	case "apple":
		if contact.ExternalID != "" && p.Apple.ID != "" && p.Apple.ID != contact.ExternalID {
			return true
		}
	case "google":
		if contact.ExternalID != "" && p.Google.Resource != "" && p.Google.Resource != contact.ExternalID {
			return true
		}
	}
	// The account check already found no overlapping account, so existing accounts
	// for the same service belong to a different source identity.
	for service := range contact.Accounts {
		if len(p.Accounts[service]) > 0 {
			return true
		}
	}
	return false
}

func sourceValues(values []model.ContactValue, source string, normalize func(string) string) []model.ContactValue {
	out := appendMissingValues(nil, values, source, normalize)
	if len(out) > 0 {
		out[0].Primary = true
	}
	return out
}

func cleanAccounts(accounts map[string][]string) map[string][]string {
	if len(accounts) == 0 {
		return nil
	}
	out := map[string][]string{}
	for service, values := range accounts {
		service = strings.TrimSpace(strings.ToLower(service))
		if service == "" {
			continue
		}
		cleaned := cleanList(values)
		if len(cleaned) > 0 {
			out[service] = cleaned
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func cloneAccounts(accounts map[string][]string) map[string][]string {
	if len(accounts) == 0 {
		return nil
	}
	out := make(map[string][]string, len(accounts))
	for service, values := range accounts {
		out[service] = append([]string(nil), values...)
	}
	return out
}

func cloneSources(sources map[string]model.PersonSource) map[string]model.PersonSource {
	if len(sources) == 0 {
		return nil
	}
	out := make(map[string]model.PersonSource, len(sources))
	for source, value := range sources {
		out[source] = model.PersonSource{
			Names:  append([]string(nil), value.Names...),
			Emails: append([]string(nil), value.Emails...),
			Phones: append([]string(nil), value.Phones...),
		}
	}
	return out
}

func mergeAccounts(existing map[string][]string, incoming map[string][]string) map[string][]string {
	if len(incoming) == 0 {
		return existing
	}
	if existing == nil {
		existing = map[string][]string{}
	}
	for service, values := range cleanAccounts(incoming) {
		existing[service] = appendMissingStrings(existing[service], values)
	}
	return existing
}

func appendMissingStrings(existing, incoming []string) []string {
	return appendMissingNormalizedStrings(existing, incoming, func(s string) string {
		return strings.ToLower(strings.TrimSpace(s))
	})
}

func accountsOverlap(existing, incoming map[string][]string) bool {
	for service, values := range incoming {
		current := existing[service]
		for _, value := range values {
			for _, cur := range current {
				if strings.EqualFold(strings.TrimSpace(cur), strings.TrimSpace(value)) {
					return true
				}
			}
		}
	}
	return false
}

func appendMissingValues(existing []model.ContactValue, incoming []model.ContactValue, source string, normalize func(string) string) []model.ContactValue {
	if len(incoming) == 0 {
		return existing
	}
	seen := make(map[string]bool, len(existing)+len(incoming))
	for _, value := range existing {
		seen[normalize(value.Value)] = true
	}
	for _, value := range incoming {
		key := normalize(value.Value)
		if key == "" || seen[key] {
			continue
		}
		value.Source = source
		if value.Label == "" {
			value.Label = "other"
		}
		existing = append(existing, value)
		seen[key] = true
	}
	return existing
}

func mergePersonSources(existing map[string]model.PersonSource, source string, contact model.SourceContact) map[string]model.PersonSource {
	source = strings.TrimSpace(strings.ToLower(source))
	if source == "" {
		return existing
	}
	if existing == nil {
		existing = map[string]model.PersonSource{}
	}
	current := existing[source]
	current.Names = appendMissingNormalizedStrings(current.Names, []string{contact.Name}, model.NormalizeName)
	current.Emails = appendMissingContactValues(current.Emails, contact.Emails, model.NormalizeEmail)
	current.Phones = appendMissingContactValues(current.Phones, contact.Phones, model.NormalizePhone)
	if len(current.Names) == 0 && len(current.Emails) == 0 && len(current.Phones) == 0 {
		delete(existing, source)
		return existing
	}
	existing[source] = current
	return existing
}

func appendMissingContactValues(existing []string, incoming []model.ContactValue, normalize func(string) string) []string {
	values := make([]string, 0, len(incoming))
	for _, value := range incoming {
		values = append(values, value.Value)
	}
	return appendMissingNormalizedStrings(existing, values, normalize)
}

func appendMissingNormalizedStrings(existing []string, incoming []string, normalize func(string) string) []string {
	seen := map[string]bool{}
	for _, value := range existing {
		if key := normalize(value); key != "" {
			seen[key] = true
		}
	}
	for _, value := range incoming {
		value = strings.TrimSpace(value)
		key := normalize(value)
		if value == "" || key == "" || seen[key] {
			continue
		}
		existing = append(existing, value)
		seen[key] = true
	}
	slices.Sort(existing)
	return existing
}

func setExternal(p *model.Person, source string, contact model.SourceContact, now time.Time) {
	switch source {
	case "apple":
		if contact.ExternalID == "" {
			return
		}
		p.Apple.ID = contact.ExternalID
		p.Apple.LastSeenAt = now.UTC()
	case "google":
		if contact.ExternalID == "" && contact.ETag == "" {
			return
		}
		p.Google.Resource = contact.ExternalID
		p.Google.ETag = contact.ETag
		p.Google.LastSeenAt = now.UTC()
	}
}
