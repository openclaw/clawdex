package dm

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestDMArchives(t *testing.T) {
	if _, err := exec.LookPath("sqlite3"); err != nil {
		t.Skip("sqlite3 is not installed")
	}
	dir := t.TempDir()
	name := "messages?#.db"
	if runtime.GOOS == "windows" {
		name = "messages#.db"
	}
	path := filepath.Join(dir, name)
	const schema = `
CREATE TABLE profiles(id TEXT, handle TEXT, display_name TEXT);
CREATE TABLE dm_conversations(id TEXT, participant_profile_id TEXT, title TEXT);
CREATE TABLE dm_messages(id TEXT, conversation_id TEXT, created_at TEXT);
INSERT INTO profiles VALUES ('2', '@ada', 'Ada'), ('3', 'grace', '');
INSERT INTO dm_conversations VALUES ('1-2','2','Ada DM'), ('1-3','3','  '), ('short','','spam');
INSERT INTO dm_messages VALUES ('1','1-2',''), ('2','1-2',''), ('3','1-2',''), ('4','1-3',''), ('5','1-3',''), ('6','short','');
CREATE TABLE channels(id TEXT, name TEXT, guild_id TEXT, kind TEXT);
CREATE TABLE messages(id TEXT, channel_id TEXT, author_id TEXT, created_at TEXT);
INSERT INTO channels VALUES ('a','Ada DM','@me','dm'), ('b','Grace','@me','dm'), ('c','Team','guild','dm');
INSERT INTO messages VALUES ('1','a','me',''), ('2','a','ada',''), ('3','a','ada',''), ('4','b','me',''), ('5','b','grace',''), ('6','c','me',''), ('7','c','me',''), ('8','c','me','');`
	if out, err := exec.CommandContext(t.Context(), "sqlite3", path, schema).CombinedOutput(); err != nil {
		t.Fatalf("seed archive: %v %s", err, out)
	}
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	bird, err := Birdclaw(t.Context(), "~/"+name, 0)
	if err != nil || len(bird) != 2 || bird[0].Name != "Ada" || bird[1].Name != "grace" ||
		!slices.Equal(bird[0].Accounts["x"], []string{"dm:1-2", "@ada", "user:2"}) {
		t.Fatalf("birdclaw: %+v, %v", bird, err)
	}
	discord, err := Discrawl(t.Context(), path, 2)
	if err != nil || len(discord) != 1 || discord[0].Name != "Ada DM" ||
		!slices.Equal(discord[0].Accounts["discord"], []string{"channel:a", "user:ada"}) {
		t.Fatalf("discrawl: %+v, %v", discord, err)
	}
	if rows, err := Discrawl(t.Context(), path, 3); err != nil || len(rows) != 0 {
		t.Fatalf("threshold: %+v, %v", rows, err)
	}
	missing := filepath.Join(dir, "missing.db")
	if _, err := Birdclaw(t.Context(), missing, 4); err == nil || !strings.Contains(err.Error(), "birdclaw sqlite query") {
		t.Fatalf("missing archive: %v", err)
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Fatalf("read created a database: %v", err)
	}
}

func TestSQLiteArgumentsAndDecoding(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires a POSIX shell stub")
	}
	dir := t.TempDir()
	db := filepath.Join(dir, "contacts?#.sqlite")
	t.Setenv("EXPECTED_DB", db)
	t.Setenv("PATH", dir)
	const script = `#!/bin/sh
[ "$1" = "-json" ] && [ "$2" = "-readonly" ] && [ "$3" = "$EXPECTED_DB" ] || exit 2
printf '%s' "$OUTPUT"
`
	if err := os.WriteFile(filepath.Join(dir, "sqlite3"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("OUTPUT", "not JSON")
	if _, err := Discrawl(t.Context(), db, 4); err == nil || !strings.Contains(err.Error(), "invalid character") {
		t.Fatalf("decode error = %v", err)
	}
	t.Setenv("OUTPUT", `[{"channel_id":"","name":"skip"},{"channel_id":"c2","name":" "}] `)
	if rows, err := Discrawl(t.Context(), db, 4); err != nil || len(rows) != 0 {
		t.Fatalf("invalid channels = %+v, %v", rows, err)
	}
	t.Setenv("OUTPUT", `[{"conversation_id":"x","title":"  Title  "},{"conversation_id":"","title":"skip"},{"conversation_id":"z","title":" "}] `)
	if rows, err := Birdclaw(t.Context(), db, 4); err != nil || len(rows) != 1 || rows[0].Name != "Title" {
		t.Fatalf("title fallback = %+v, %v", rows, err)
	}
}
