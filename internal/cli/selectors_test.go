package cli

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBlankSelectors(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", t.TempDir())
	// A malformed config must never be loaded for invalid arguments.
	cfg := filepath.Join(home, "broken.toml")
	if err := os.WriteFile(cfg, []byte("[["), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, prefix := range []string{
		"person list --repo", "person add Test --repo", "git push --config", "git status --config",
		"init --remote", "person list --query", "person list -q", "import apple --input",
		"import google --account", "sync google --account", "import contacts --from",
		"import birdclaw --db", "import discrawl --db", "note add demo --source log --kind dm --text example --occurred-at",
		"export vcard --all -o", "export vcard --out - --person", "person show", "person edit",
		"note add demo --kind dm --text example --source", "note add demo --source log --text example --kind",
		"person avatar set demo", "person avatar clear", "note list", "timeline", "search",
		"config set repo_path", "config set google.default_account", "config set git.branch",
	} {
		args := strings.Fields(prefix)
		if !strings.HasSuffix(prefix, "--config") {
			args = append([]string{"--config", cfg}, args...)
		}
		for _, value := range [][]string{{""}, {" \t "}, nil} {
			err := Execute(append(args, value...), io.Discard, io.Discard)
			if ExitCode(err) != 2 {
				t.Errorf("%s %q: expected usage error, got %v", prefix, value, err)
			}
		}
	}
	for _, args := range [][]string{{"init", ""}, {"init", "  "}, {"export", "vcard", "--all", "--person", "demo", "-o", "-"}, {"person", "list", "--query="}} {
		if err := Execute(append([]string{"--config", cfg}, args...), io.Discard, io.Discard); ExitCode(err) != 2 {
			t.Errorf("%q: %v", args, err)
		}
	}
}

func TestBlankArchiveEnvironment(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	for _, env := range []string{"CLAWDEX_CONFIG", "CLAWDEX_REPO"} {
		t.Run(env, func(t *testing.T) {
			for _, value := range []string{"", "  "} {
				t.Setenv(env, value)
				if err := Execute([]string{"person", "list"}, io.Discard, io.Discard); ExitCode(err) != 2 {
					t.Errorf("%s=%q: %v", env, value, err)
				}
				cfg, data := testPaths(t)
				if err := Execute([]string{"--config", cfg, "--repo", data, "--dry-run", "init"}, io.Discard, io.Discard); err != nil {
					t.Errorf("explicit overrides: %v", err)
				}
			}
		})
	}
}
