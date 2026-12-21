package repo

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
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
	dirty, err := r.DirtyReadOnly(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if !dirty {
		t.Fatal("expected dirty repo after init")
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
	if empty := Open("", cfg); empty.Init(t.Context()) == nil {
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
	dir := t.TempDir()
	remote := filepath.Join(dir, "remote.git")
	if err := os.Mkdir(remote, 0o755); err != nil {
		t.Fatal(err)
	}
	runGit(t, remote, "init", "--bare")
	cfg := DefaultConfig()
	cfg.RepoPath = filepath.Join(dir, "work")
	cfg.Git.Remote = "../remote"
	r := Open(cfg.RepoPath, cfg)
	if err := r.Init(t.Context()); err != nil {
		t.Fatal(err)
	}
	runGit(t, r.Path, "remote", "set-url", "origin", remote)
	if err := r.ValidatePush(t.Context()); err != nil {
		t.Fatalf("equivalent .git suffix: %v", err)
	}
	r.Config.Git.Remote = "../remote/"
	if err := r.ValidatePush(t.Context()); err != nil {
		t.Fatalf("equivalent directory suffix: %v", err)
	}
	r.Config.Git.Remote = "../remote"
	runGit(t, r.Path, "remote", "set-url", "--push", "origin", "file://"+remote)
	if err := r.ValidatePush(t.Context()); err != nil {
		t.Fatalf("equivalent local file URL: %v", err)
	}
	if runtime.GOOS != "windows" && !r.sameDestination(t.Context(), []byte("file://localhost"+remote), []byte(remote)) {
		t.Fatal("localhost file URL did not match the local backup")
	}
	for _, invalid := range []string{"file://other.host" + remote, "file://" + remote + "?other", "file://" + remote + "#other"} {
		if r.sameDestination(t.Context(), []byte(invalid), []byte(remote)) {
			t.Fatalf("treated %q as a local path", invalid)
		}
	}
	runGit(t, r.Path, "config", "--unset-all", "remote.origin.pushurl")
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

func TestBackupSuffixBeforeSymlinkResolution(t *testing.T) {
	dir := t.TempDir()
	target := t.TempDir()
	if err := os.Symlink(target, filepath.Join(dir, "backup")); err != nil {
		t.Skipf("symlink: %v", err)
	}
	runGit(t, dir, "init", "--bare", "backup.git")
	runGit(t, dir, "init", "--bare", target+".git")
	cfg := DefaultConfig()
	cfg.Git.Remote = "backup"
	r := Open(dir, cfg)
	if err := r.Init(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !r.sameDestination(t.Context(), []byte(r.Config.Git.Remote), []byte("backup.git")) || r.sameDestination(t.Context(), []byte("backup"), []byte(target)) {
		t.Fatal("symlink changed which sibling repository receives the backup")
	}
	for _, base := range []string{dir, target} {
		runGit(t, base, "init", "--bare", "store.git")
	}
	gitfileTarget := filepath.Join(target, "link")
	if err := os.WriteFile(gitfileTarget, []byte("gitdir: store.git\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(gitfileTarget, filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	if r.sameDestination(t.Context(), []byte("link"), []byte(gitfileTarget)) {
		t.Fatal("resolved a relative gitdir from the symlink target")
	}
	if err := os.WriteFile(filepath.Join(target, ".git"), []byte("gitdir: missing\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if r.sameDestination(t.Context(), []byte("backup"), []byte("backup.git")) {
		t.Fatal("ignored a broken Git metadata file")
	}
}

func TestConfigureOriginPreservesAnExistingRefspec(t *testing.T) {
	r := Open(t.TempDir(), DefaultConfig())
	if err := r.Init(t.Context()); err != nil {
		t.Fatal(err)
	}
	r.Config.Git.Remote = t.TempDir()
	runGit(t, r.Path, "remote", "add", "origin", "previous")
	runGit(t, r.Path, "config", "--unset", "remote.origin.url")
	before := runGit(t, r.Path, "config", "--local", "--list")
	fail := errors.New("failed to save")
	if err := r.configureOrigin(t.Context(), func() error { return fail }); !errors.Is(err, fail) {
		t.Fatal(err)
	}
	if got := runGit(t, r.Path, "config", "--local", "--list"); got != before {
		t.Fatal("rollback changed the partial origin")
	}
	if err := r.Init(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := runGit(t, r.Path, "config", "remote.origin.url"); got != r.Config.Git.Remote {
		t.Fatal("existing remote did not acquire the selected URL")
	}
}

func TestFailedConfigWriteKeepsOrigin(t *testing.T) {
	r := Open(t.TempDir(), DefaultConfig())
	if err := r.Init(t.Context()); err != nil {
		t.Fatal(err)
	}
	r.Config.Git.Remote = t.TempDir()
	fail := errors.New("cannot save settings")
	for _, original := range []string{"", t.TempDir()} {
		if original != "" {
			runGit(t, r.Path, "remote", "add", "origin", original)
		}
		before := runGit(t, r.Path, "config", "--local", "--list")
		if err := r.configureOrigin(t.Context(), func() error { return fail }); !errors.Is(err, fail) {
			t.Fatal(err)
		}
		if runGit(t, r.Path, "config", "--local", "--list") != before {
			t.Fatal("failed save changed the archive's Git configuration")
		}
	}
}

func TestInitReplacesTheStoredOrigin(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Git.Remote = "https://example.invalid/contacts"
	r := Open(t.TempDir(), cfg)
	if err := r.Init(t.Context()); err != nil {
		t.Fatal(err)
	}
	runGit(t, r.Path, "config", "url.destination.insteadOf", cfg.Git.Remote)
	alias := cfg.Git.Remote
	r.Config.Git.Remote = "destination"
	if err := r.Init(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := runGit(t, r.Path, "config", "remote.origin.url"); got != "destination" {
		t.Fatalf("stored origin = %s", got)
	}
	runGit(t, r.Path, "config", "url.destination.pushInsteadOf", alias)
	r.Config.Git.Remote = alias
	if err := r.Init(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := runGit(t, r.Path, "config", "remote.origin.url"); got != alias {
		t.Fatalf("did not persist the equivalent alias: %s", got)
	}
	runGit(t, r.Path, "config", "--unset", "url.destination.pushInsteadOf")
	runGit(t, r.Path, "config", "url.other.pushInsteadOf", alias)
	r.Config.Git.Remote = "destination"
	if err := r.Init(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := runGit(t, r.Path, "config", "remote.origin.url"); got != "destination" {
		t.Fatalf("stale push rewrite: %s", got)
	}
}

func TestFirstPushAddsMissingOrigin(t *testing.T) {
	r := Open(t.TempDir(), DefaultConfig())
	if err := r.Init(t.Context()); err != nil {
		t.Fatal(err)
	}
	commitFixture(t, r.Path, "test: initial archive")
	r.Config.Git.Remote = filepath.ToSlash(t.TempDir())
	if r.Push(t.Context()) == nil || !r.missingOrigin(t.Context()) {
		t.Fatal("failed first push left a new origin")
	}
	r.Config.Git.Remote = ""
	if err := r.ValidatePush(t.Context()); !errors.Is(err, ErrRemoteNotConfigured) {
		t.Fatalf("cleared backup active after failed push: %v", err)
	}
	r.Config.Git.Remote = filepath.ToSlash(t.TempDir())
	runGit(t, r.Config.Git.Remote, "init", "--bare")
	other := t.TempDir()
	runGit(t, other, "init", "--bare")
	include := filepath.Join(t.TempDir(), "rewrite")
	runGit(t, r.Path, "config", "--file", include, "url."+other+".insteadOf", r.Config.Git.Remote)
	key := "includeIf.hasconfig:remote.*.url:" + r.Config.Git.Remote + ".path"
	runGit(t, r.Path, "config", key, include)
	if r.ValidatePush(t.Context()) == nil || !r.missingOrigin(t.Context()) {
		t.Fatal("first push preview accepted a different backup")
	}
	if r.Push(t.Context()) == nil || !r.missingOrigin(t.Context()) || runGit(t, other, "branch") != "" {
		t.Fatal("first push activated a different backup")
	}
	runGit(t, r.Path, "config", "--unset", key)
	runGit(t, r.Path, "remote", "add", "alternate", other)
	runGit(t, r.Path, "config", "--file", include, "--unset-all", "url."+other+".insteadOf")
	runGit(t, r.Path, "config", "--file", include, "remotes.origin", "alternate")
	runGit(t, r.Path, "config", key, include)
	if r.ValidatePush(t.Context()) == nil || r.Push(t.Context()) == nil || !r.missingOrigin(t.Context()) {
		t.Fatal("first push accepted an origin group")
	}
	runGit(t, r.Path, "config", "--unset", key)
	if err := r.ValidatePush(t.Context()); err != nil || !r.missingOrigin(t.Context()) {
		t.Fatalf("preview changed origin: %v", err)
	}
	if err := r.Push(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestBackupUsesInheritedOriginAndClearedPushURL(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(t.TempDir(), "global"))
	r := Open(t.TempDir(), DefaultConfig())
	if err := r.Init(t.Context()); err != nil {
		t.Fatal(err)
	}
	commitFixture(t, r.Path, "test: inherited origin")
	r.Config.Git.Remote = t.TempDir()
	runGit(t, r.Config.Git.Remote, "init", "--bare")
	runGit(t, r.Path, "config", "--global", "remote.origin.url", r.Config.Git.Remote)
	if err := r.Push(t.Context()); err != nil {
		t.Errorf("push to matching inherited origin: %v", err)
	}
	runGit(t, r.Config.Git.Remote, "symbolic-ref", "HEAD", "refs/heads/main")
	runGit(t, r.Path, "branch", "--unset-upstream")
	if err := r.Pull(t.Context()); err == nil || !strings.Contains(err.Error(), "remote.origin.fetch") {
		t.Errorf("inherited origin without tracking: %v", err)
	}
	for _, spec := range []string{"+refs/heads/develop:refs/remotes/origin/develop", "+refs/heads/main:refs/remotes/other/main", "^refs/heads/ma*"} {
		runGit(t, r.Path, "config", "--global", "remote.origin.fetch", spec)
		if strings.HasPrefix(spec, "^") {
			runGit(t, r.Path, "config", "--global", "--add", "remote.origin.fetch", "+refs/heads/*:refs/remotes/origin/*")
		}
		if r.ValidatePull(t.Context()) == nil {
			t.Errorf("accepted a fetch that omits origin/main: %s", spec)
		}
	}
	runGit(t, r.Path, "config", "--global", "--replace-all", "remote.origin.fetch", "+refs/heads/*:refs/remotes/origin/*")
	if err := r.Pull(t.Context()); err != nil {
		t.Fatalf("could not pull from tracked inherited origin: %v", err)
	}
	r.RequireMatchingOrigin = true
	if err := r.ValidatePush(t.Context()); err != nil {
		t.Errorf("legacy archive rejected matching inherited origin: %v", err)
	}
	r.RequireMatchingOrigin = false
	other := t.TempDir()
	runGit(t, r.Path, "config", "--global", "url."+other+".pushInsteadOf", "")
	if r.ValidatePush(t.Context()) == nil {
		t.Fatal("accepted an inherited catch-all push redirect")
	}
	runGit(t, r.Path, "config", "--global", "url."+other+".pushInsteadOf", "unrelated")
	runGit(t, r.Path, "config", "--global", "url."+r.Config.Git.Remote+".pushInsteadOf", r.Config.Git.Remote)
	include := filepath.Join(t.TempDir(), "rewrite")
	runGit(t, r.Path, "config", "--file", include, "url."+other+".pushInsteadOf", r.Config.Git.Remote)
	runGit(t, r.Path, "config", "--global", "include.path", include)
	if r.ValidatePush(t.Context()) == nil {
		t.Fatal("accepted ambiguous push rewrites on an inherited origin")
	}
	runGit(t, r.Path, "config", "--global", "--unset", "include.path")
	runGit(t, r.Path, "config", "--global", "remote.origin.pushurl", t.TempDir())
	if r.ValidatePush(t.Context()) == nil {
		t.Fatal("accepted a conflicting inherited push URL")
	}
	runGit(t, r.Path, "config", "--global", "--add", "remote.origin.pushurl", "")
	if r.ValidatePush(t.Context()) == nil {
		t.Fatal("accepted an unverifiable inherited push URL reset")
	}
	runGit(t, r.Path, "config", "--global", "--unset-all", "remote.origin.pushurl")
	runGit(t, r.Path, "config", "--global", "remote.origin.pushurl", t.TempDir())
	runGit(t, r.Path, "config", "remote.origin.pushurl", "")
	if runGit(t, r.Path, "remote", "get-url", "--push", "--all", "origin") != r.Config.Git.Remote {
		t.Skip("Git does not support a push URL reset")
	}
	if err := r.Init(t.Context()); err != nil {
		t.Errorf("cleared push URL prevented setup: %v", err)
	}
	if err := r.Push(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestPullLeavesSharedOriginAlone(t *testing.T) {
	r := Open(t.TempDir(), DefaultConfig())
	r.Config.Git.Remote = t.TempDir()
	if err := r.Init(t.Context()); err != nil {
		t.Fatal(err)
	}
	commitFixture(t, r.Path, "test: shared archive")
	runGit(t, r.Path, "worktree", "add", "--detach", filepath.Join(t.TempDir(), "linked"))
	runGit(t, r.Path, "remote", "set-url", "origin", "changed")
	if r.ValidateRemote(t.Context()) == nil {
		t.Error("pull preview accepted a conflicting shared origin")
	}
	if r.Pull(t.Context()) == nil || runGit(t, r.Path, "config", "remote.origin.url") != "changed" {
		t.Fatal("pull retargeted the linked checkout")
	}
}

func TestLegacyArchiveRequiresItsOriginalBackup(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	r := Open("contacts", DefaultConfig())
	r.Config.Git.Remote = filepath.Join(dir, "backup.git")
	if err := r.ValidateInit(t.Context()); err != nil {
		t.Fatal(err)
	}
	r.RequireMatchingOrigin = true
	if err := r.Pull(t.Context()); !errors.Is(err, ErrRemoteNotConfigured) {
		t.Fatalf("unconfirmed archive was cloned: %v", err)
	}
	runGit(t, dir, "init", "-b", "main", r.Path)
	commitFixture(t, r.Path, "test: legacy")
	if err := r.ValidatePush(t.Context()); !errors.Is(err, ErrRemoteNotConfigured) {
		t.Fatalf("unconfirmed origin was accepted: %v", err)
	}
	runGit(t, r.Path, "remote", "add", "origin", "other")
	if r.ValidatePush(t.Context()) == nil || r.Pull(t.Context()) == nil {
		t.Fatal("reused another archive’s origin")
	}
	runGit(t, dir, "init", "--bare", r.Config.Git.Remote)
	runGit(t, r.Path, "remote", "set-url", "origin", "../backup.git")
	if err := r.Push(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := r.Pull(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := runGit(t, r.Path, "config", "remote.origin.url"); got != "../backup.git" {
		t.Fatalf("replaced matching legacy origin with %s", got)
	}
}

func TestBackupURLIsLiteralEvenWhenItNamesAnotherRemote(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Git.Remote = "backup"
	r := Open(t.TempDir(), cfg)
	runGit(t, r.Path, "init")
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(t.TempDir(), "global"))
	runGit(t, r.Path, "config", "--global", "remote.backup.url", "shadow")
	runGit(t, r.Path, "remote", "add", "origin", "shadow")
	if r.ValidatePush(t.Context()) == nil {
		t.Fatal("global remote shadowed the configured backup path")
	}
	runGit(t, r.Path, "config", "--global", "--unset", "remote.backup.url")
	runGit(t, r.Path, "remote", "add", "backup", "wrong")
	include := filepath.Join(t.TempDir(), "rewrite")
	runGit(t, r.Path, "config", "--file", include, "url.other.insteadOf", "backup")
	key := "includeIf.hasconfig:remote.*.url:backup.path"
	runGit(t, r.Path, "config", key, include)
	if _, err := r.effectiveURL(t.Context()); err == nil {
		t.Fatal("literal backup lookup activated a new conditional rewrite")
	}
	runGit(t, r.Path, "config", "--unset", key)
	runGit(t, r.Path, "config", "url.right.insteadOf", "backup")
	if got, err := r.effectiveURL(t.Context()); err != nil || strings.TrimSpace(string(got)) != "right" {
		t.Fatalf("configured URL resolved as %q: %v", got, err)
	}
	runGit(t, r.Path, "config", "url.other.insteadOf", "match")
	runGit(t, r.Path, "config", "--add", "url.right.insteadOf", "match")
	r.Config.Git.Remote = "match"
	if got, err := r.effectiveURL(t.Context()); err != nil || strings.TrimSpace(string(got)) != "right" {
		t.Errorf("ignored Git URL priority: %q %v", got, err)
	}
}

func TestBackupRejectsInvalidArchiveState(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Git.Remote = "backup"
	r := Open(t.TempDir(), cfg)
	if err := os.Mkdir(filepath.Join(r.Path, "clawdex.toml"), 0o700); err != nil {
		t.Fatal(err)
	}
	if r.Init(t.Context()) == nil {
		t.Fatal("directory accepted as an archive marker")
	}
	if local := Open(r.Path, DefaultConfig()); local.ValidateInit(t.Context()) == nil || local.Init(t.Context()) == nil {
		t.Fatal("local init accepted a marker directory")
	}
	if _, err := r.Commit(t.Context(), "test"); err == nil {
		t.Fatal("commit without a repository")
	}
	runGit(t, r.Path, "init")
	r.Config.Git.Branch = "main:other"
	if err := r.ValidatePush(t.Context()); err == nil || !strings.Contains(err.Error(), "branch") {
		t.Errorf("accepted a refspec as a branch: %v", err)
	}
	if r.sameDestination(t.Context(), []byte("one\ntwo\n"), []byte("one\ntwo\n")) {
		t.Fatal("accepted multiple origins")
	}
	runGit(t, r.Path, "init", "--bare", "./~/contacts.git")
	if r.sameDestination(t.Context(), []byte("~/contacts.git"), []byte(filepath.Join(r.Path, "~", "contacts.git"))) {
		t.Fatal("treated a home-relative URL as archive-relative")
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
	if err := r.Push(t.Context()); err == nil || runGit(t, r.Path, "remote", "get-url", "origin") != cfg.Git.Remote {
		t.Fatal("push retargeted an existing origin")
	}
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
