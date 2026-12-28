package index

import (
	"fmt"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/openclaw/clawdex/internal/model"
)

func TestCrawlerImportValueOwnership(t *testing.T) {
	s := New(testRepo(t))
	now := time.Now()
	first, err := s.AddPerson("Ada", []string{"ada@example.com"}, []string{"555 0101", "555-0101", "555-0103"}, nil, now)
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.AddPerson("Bo", []string{"bo@example.com"}, []string{"555 0102", "555 0103"}, nil, now)
	if err != nil {
		t.Fatal(err)
	}
	contacts := []model.SourceContact{
		{
			Name:   "Reversed values",
			Phones: []model.ContactValue{{Value: "5550102"}, {Value: "5550101"}, {Value: "5550103"}, {Value: "5550104"}, {Value: "-"}},
		},
		{
			Name:   "Email before phone",
			Emails: []model.ContactValue{{Value: " BO@example.com "}},
			Phones: []model.ContactValue{{Value: "555-0104"}},
		},
		{Name: "New number", Phones: []model.ContactValue{{Value: "555 0104"}}},
	}
	for _, dryRun := range []bool{true, false} {
		changes, err := s.ImportCrawlerContacts("telecrawl", contacts, dryRun, now)
		if err != nil {
			t.Fatal(err)
		}
		if len(changes) != 3 || changes[0].PersonID != first.ID || changes[1].PersonID != second.ID || changes[2].PersonID != first.ID {
			t.Fatalf("dry run %v, matches = %#v", dryRun, changes)
		}
		// The first number belongs to Bo, the third to both people.
		phones := changes[0].Source.Phones
		if len(phones) != 2 || phones[0].Value != "5550101" || phones[1].Value != "5550104" || len(changes[1].Source.Phones) != 0 {
			t.Fatalf("dry run %v, accepted values = %#v", dryRun, changes)
		}
	}
}

func TestCrawlerAccountMatchChecksValueOwners(t *testing.T) {
	s := New(testRepo(t))
	now := time.Now()
	created, err := s.ImportContacts("discrawl", []model.SourceContact{
		{Name: "Ada", Accounts: map[string][]string{"dm": {"A"}}},
		{Name: "Bo", Phones: []model.ContactValue{{Value: "555-0102"}}},
	}, false, now)
	if err != nil || len(created) != 2 {
		t.Fatalf("setup = %#v, err = %v", created, err)
	}
	changes, err := s.ImportCrawlerContacts("discrawl", []model.SourceContact{{
		Name:     "Alias",
		Accounts: map[string][]string{"dm": {"a"}},
		Phones:   []model.ContactValue{{Value: "5550102"}},
	}}, true, now)
	if err != nil || len(changes) != 1 || changes[0].PersonID != created[0].PersonID || len(changes[0].Source.Phones) != 0 {
		t.Fatalf("account match = %#v, err = %v", changes, err)
	}
}

func TestImportEarlierPersonGainsSharedEmail(t *testing.T) {
	s := New(testRepo(t))
	now := time.Now()
	contacts := []model.SourceContact{
		{Name: "Alpha", ExternalID: "a"},
		{Name: "Beta", ExternalID: "b", Emails: []model.ContactValue{{Value: "shared@example.com"}}},
		{Name: "Alpha", ExternalID: "a", Emails: []model.ContactValue{{Value: "SHARED@example.com"}}},
		{Name: "No external ID", Emails: []model.ContactValue{{Value: "shared@example.com"}}, Tags: []string{"example"}},
	}
	changes, err := s.ImportContacts("apple", contacts, true, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(changes) != 4 || changes[0].PersonID == changes[1].PersonID || changes[2].PersonID != changes[0].PersonID || changes[3].PersonID != changes[0].PersonID {
		t.Fatalf("changes = %#v", changes)
	}
}

func BenchmarkCrawlerPhoneImport(b *testing.B) {
	for _, n := range []int{1, 512, 1024} {
		b.Run(strconv.Itoa(n), func(b *testing.B) {
			s := New(testRepo(b))
			now := time.Now()
			contacts := make([]model.SourceContact, n)
			for i := range contacts {
				contacts[i] = model.SourceContact{
					Name:   fmt.Sprintf("Person %d", i),
					Phones: []model.ContactValue{{Value: fmt.Sprintf("555-%04d", i)}},
				}
			}
			contacts = slices.Repeat(contacts, 2)
			b.ReportAllocs()
			for b.Loop() {
				changes, err := s.ImportCrawlerContacts("telecrawl", contacts, true, now)
				if err != nil || len(changes) != n {
					b.Fatalf("got %d changes, want %d, err = %v", len(changes), n, err)
				}
			}
		})
	}
}
