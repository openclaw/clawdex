package repo

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestConfigLoadWriteAndResolve(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	cfg := DefaultConfig()
	cfg.RepoPath = filepath.Join(dir, "contacts")
	cfg.Git.Remote = ""
	if err := WriteConfig(path, cfg); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.RepoPath != cfg.RepoPath || loaded.Git.Branch != "main" {
		t.Fatalf("loaded = %#v", loaded)
	}
	if got, err := ResolveRepoPath("", loaded); err != nil || got != cfg.RepoPath {
		t.Fatalf("repo path = %q err=%v", got, err)
	}
	t.Setenv(RepoEnv, filepath.Join(dir, "envrepo"))
	if got, _ := ResolveRepoPath("", loaded); !strings.HasSuffix(got, "envrepo") {
		t.Fatalf("env repo path = %q", got)
	}
}

func TestConfigUpdateReplacesTargetAtomically(t *testing.T) {
	dir := t.TempDir()
	target, link := filepath.Join(dir, "settings"), filepath.Join(dir, "config.toml")
	if err := WriteConfig(target, DefaultConfig()); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlink: %v", err)
	}
	before, err := os.Stat(target)
	if err != nil {
		t.Fatal(err)
	}
	cfg := DefaultConfig()
	cfg.Git.Remote = "backup"
	if err := WriteConfig(link, cfg); err != nil {
		t.Fatal(err)
	}
	if after, err := os.Stat(target); err != nil || os.SameFile(before, after) {
		t.Fatal("config was truncated in place")
	}
	if loaded, err := LoadConfig(target); err != nil || loaded.Git.Remote != "backup" {
		t.Fatalf("lost the symlink target: %v", err)
	}
	missing := filepath.Join(dir, "new.toml")
	if err := os.Symlink("new/settings", missing); err != nil {
		t.Fatal(err)
	}
	if err := WriteConfig(missing, cfg); err != nil {
		t.Fatal(err)
	}
	if loaded, err := LoadConfig(filepath.Join(dir, "new/settings")); err != nil || loaded.Git.Remote != "backup" {
		t.Fatalf("missing target was not created: %v", err)
	}
}

func TestNormalizeFillsDefaults(t *testing.T) {
	cfg := Config{}
	cfg.Normalize()
	if cfg.Version != 1 || cfg.RepoPath == "" || cfg.Git.Remote != DefaultRemote || cfg.Git.Branch != "main" || cfg.Google.Adapter != "gog" {
		t.Fatalf("cfg = %#v", cfg)
	}
	got, err := ResolveRepoPath("/tmp/direct", cfg)
	if err != nil || got != "/tmp/direct" {
		t.Fatalf("direct repo = %q err=%v", got, err)
	}
	t.Setenv(RepoEnv, "")
	if _, err := ResolveRepoPath("", Config{}); err == nil {
		t.Fatal("expected empty repo config error")
	}
}

func TestLoadConfigMissingAndBad(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "missing.toml")
	cfg, err := LoadConfig(missing)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Git.Remote != DefaultRemote {
		t.Fatalf("cfg = %#v", cfg)
	}
	bad := filepath.Join(dir, "bad.toml")
	if err := os.WriteFile(bad, []byte("["), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadConfig(bad); err == nil {
		t.Fatal("expected bad config error")
	}
	if got := ResolveConfigPath(missing); got != missing {
		t.Fatalf("config path = %q", got)
	}
}

func TestRepoInitRequireAndGit(t *testing.T) {
	dir := t.TempDir()
	cfg := DefaultConfig()
	cfg.RepoPath = dir
	cfg.Git.Remote = ""
	r := Open(dir, cfg)
	if err := r.Init(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{r.PeopleDir(), r.IndexDir(), r.RepairDir(), filepath.Join(dir, ".git"), filepath.Join(dir, "clawdex.toml")} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("missing %s: %v", path, err)
		}
	}
	if err := r.Require(); err != nil {
		t.Fatal(err)
	}
	if opts := r.MirrorOptions(); opts.RepoPath != dir || opts.Branch != "main" {
		t.Fatalf("opts = %#v", opts)
	}
	readOnlyDirty, err := r.DirtyReadOnly(t.Context())
	if err != nil || !readOnlyDirty {
		t.Fatalf("read-only dirty=%v err=%v", readOnlyDirty, err)
	}
	if err := r.ValidateRemote(t.Context()); !errors.Is(err, ErrRemoteNotConfigured) {
		t.Fatalf("validate remote err = %v", err)
	}
	committed, err := r.Commit(t.Context(), "test: init")
	if err != nil {
		t.Fatal(err)
	}
	if !committed {
		t.Fatal("expected commit")
	}
	readOnlyDirty, err = r.DirtyReadOnly(t.Context())
	if err != nil || readOnlyDirty {
		t.Fatalf("clean read-only dirty=%v err=%v", readOnlyDirty, err)
	}
}

func TestArchiveDoesNotCommitParentCheckout(t *testing.T) {
	parent := t.TempDir()
	runGit(t, parent, "init", "-b", "main")
	archive := Open(filepath.Join(parent, "contacts"), DefaultConfig())
	if err := os.MkdirAll(filepath.Join(archive.Path, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(archive.Path, "contact.md"), []byte("Ada"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := archive.DirtyReadOnly(t.Context()); err == nil {
		t.Error("preview accepted the parent checkout")
	}
	if _, err := archive.Commit(t.Context(), "test: wrong checkout"); err == nil {
		t.Error("commit accepted the parent checkout")
	}
	if runGit(t, parent, "ls-files") != "" {
		t.Fatal("modified the parent index")
	}
}

func TestRepoGuardErrors(t *testing.T) {
	cfg := DefaultConfig()
	if err := Open("", cfg).Init(t.Context()); err == nil {
		t.Fatal("expected empty init path error")
	}
	if err := Open("", cfg).Require(); err == nil {
		t.Fatal("expected empty require path error")
	}
	missing := filepath.Join(t.TempDir(), "missing")
	if err := Open(missing, cfg).Require(); err == nil || !strings.Contains(err.Error(), "not initialized") {
		t.Fatalf("require missing err = %v", err)
	}
}

func TestRequireFailsBeforeInit(t *testing.T) {
	err := Open(t.TempDir(), DefaultConfig()).Require()
	if err == nil || !strings.Contains(err.Error(), "not initialized") {
		t.Fatalf("err = %v", err)
	}
	if got := escapeTOML(`a"b\c`); got != `a\"b\\c` {
		t.Fatalf("escaped = %q", got)
	}
}

func TestRepoInitGuardsAndRemoteLocal(t *testing.T) {
	if err := Open("", DefaultConfig()).Init(t.Context()); err == nil {
		t.Fatal("expected empty path error")
	}
	dir := t.TempDir()
	remote := filepath.Join(dir, "remote.git")
	if err := os.Mkdir(remote, 0o755); err != nil {
		t.Fatal(err)
	}
	runGit(t, remote, "init", "--bare")
	cfg := DefaultConfig()
	cfg.RepoPath = filepath.Join(dir, "work")
	cfg.Git.Remote = remote
	r := Open(cfg.RepoPath, cfg)
	if err := r.Init(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := r.ValidateRemote(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfg.RepoPath, "people", "x"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if committed, err := r.Commit(t.Context(), "test: remote"); err != nil || !committed {
		t.Fatalf("commit=%v err=%v", committed, err)
	}
	if err := r.Push(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := r.Pull(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(filepath.Join(dir, "missing"), cfg).DirtyReadOnly(t.Context()); err == nil {
		t.Fatal("expected missing repo status error")
	}
}

func TestPushFailureDoesNotEchoGitOutput(t *testing.T) {
	for message, want := range map[string]string{
		"Authentication failed": "credentials",
		"remote rejected":       "branch protection",
		"does not match any":    "local branch",
		"unable to access":      "connectivity",
		"unexpected":            "git status",
	} {
		if got := pushFailure("private trace\n" + message); strings.Contains(got, "private") || !strings.Contains(got, want) {
			t.Errorf("%q: %s", message, got)
		}
	}
}

func TestRejectedPushLeavesContactsUntouched(t *testing.T) {
	dir := t.TempDir()
	cfg := DefaultConfig()
	cfg.RepoPath = filepath.Join(dir, "local")
	cfg.Git.Remote = filepath.Join(dir, "old.git")
	runGit(t, dir, "init", "--bare", cfg.Git.Remote)
	r := Open(cfg.RepoPath, cfg)
	if err := r.Init(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Commit(t.Context(), "test: contact archive"); err != nil {
		t.Fatal(err)
	}
	if err := r.Push(t.Context()); err != nil {
		t.Fatal(err)
	}
	head := runGit(t, r.Path, "rev-parse", "HEAD")
	replacement := filepath.Join(dir, "replacement")
	runGit(t, dir, "init", "-b", "main", replacement)
	commitFixture(t, replacement, "test: unrelated history")
	r.Config.Git.Remote = replacement
	runGit(t, r.Path, "remote", "set-url", "origin", replacement)
	if err := r.Push(t.Context()); err == nil || runGit(t, r.Path, "rev-parse", "HEAD") != head {
		t.Fatal("rejected push rewrote local history")
	} else if !strings.Contains(err.Error(), "rejected") {
		t.Fatalf("missing rejection reason: %v", err)
	}
}

func TestPullPreservesLocalHistory(t *testing.T) {
	for _, configuredRemote := range []bool{true, false} {
		for _, scenario := range []string{"ahead", "diverged", "fast-forward"} {
			name := scenario + "/origin-only"
			if configuredRemote {
				name = scenario + "/configured-remote"
			}
			t.Run(name, func(t *testing.T) {
				dir := t.TempDir()
				remote := filepath.Join(dir, "remote.git")
				runGit(t, dir, "init", "--bare", "--initial-branch=contacts", remote)
				cfg := DefaultConfig()
				cfg.RepoPath = filepath.Join(dir, "local")
				cfg.Git.Remote = remote
				cfg.Git.Branch = "contacts"
				r := Open(cfg.RepoPath, cfg)
				if err := r.Init(t.Context()); err != nil {
					t.Fatal(err)
				}
				if committed, err := r.Commit(t.Context(), "test: initial contacts"); err != nil || !committed {
					t.Fatalf("initial commit=%v err=%v", committed, err)
				}
				if err := r.Push(t.Context()); err != nil {
					t.Fatal(err)
				}
				writer := filepath.Join(dir, "writer")
				runGit(t, dir, "clone", remote, writer)
				if scenario != "fast-forward" {
					if err := os.WriteFile(filepath.Join(r.Path, "local-note.md"), []byte("unpublished note\n"), 0o600); err != nil {
						t.Fatal(err)
					}
					if committed, err := r.Commit(t.Context(), "test: unpublished note"); err != nil || !committed {
						t.Fatalf("local commit=%v err=%v", committed, err)
					}
				}
				before := runGit(t, r.Path, "rev-parse", "HEAD")
				if scenario != "ahead" {
					if err := os.WriteFile(filepath.Join(writer, "remote-note.md"), []byte("remote note\n"), 0o600); err != nil {
						t.Fatal(err)
					}
					other := Open(writer, cfg)
					if committed, err := other.Commit(t.Context(), "test: remote note"); err != nil || !committed {
						t.Fatalf("remote commit=%v err=%v", committed, err)
					}
					runGit(t, writer, "push", "origin", "contacts")
				}
				if configuredRemote {
					// The configured URL must still replace a stale origin before pulling.
					runGit(t, r.Path, "remote", "set-url", "origin", filepath.Join(dir, "stale.git"))
				} else {
					r.Config.Git.Remote = ""
				}
				err := r.Pull(t.Context())
				if (err != nil) != (scenario == "diverged") {
					t.Fatalf("pull %s: %v", scenario, err)
				}
				wantHead := before
				if scenario == "fast-forward" {
					wantHead = runGit(t, writer, "rev-parse", "HEAD")
				} else {
					data, err := os.ReadFile(filepath.Join(r.Path, "local-note.md"))
					if err != nil || string(data) != "unpublished note\n" {
						t.Fatalf("local note lost: %q err=%v", data, err)
					}
				}
				if got := runGit(t, r.Path, "rev-parse", "HEAD"); got != wantHead {
					t.Fatalf("HEAD changed unexpectedly: got %s want %s", got, wantHead)
				}
			})
		}
	}
}

func commitFixture(t *testing.T, dir, message string) {
	t.Helper()
	runGit(t, dir, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid",
		"commit", "--no-gpg-sign", "--allow-empty", "-m", message)
}

func runGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}
