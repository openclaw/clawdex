package repo

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/google/uuid"
	"github.com/openclaw/crawlkit/mirror"
)

var ErrRemoteNotConfigured = errors.New("git remote is not configured; run clawdex config set git.remote URL or clawdex init DIR --remote URL")

func (r Repo) git(ctx context.Context, args ...string) *exec.Cmd {
	// #nosec G204 -- Git is fixed and receives individual arguments without a shell.
	return exec.CommandContext(ctx, "git", append([]string{"-C", r.Path}, args...)...)
}

func (r Repo) CheckGitRoot(ctx context.Context) error {
	info, err := os.Lstat(filepath.Join(r.Path, ".git"))
	if err != nil {
		return err
	}
	if !info.IsDir() && !info.Mode().IsRegular() {
		return errors.New("invalid archive .git entry")
	}
	// An incomplete .git directory does not stop Git from discovering a parent.
	out, err := r.git(ctx, "rev-parse", "--show-toplevel").Output()
	if err != nil {
		return fmt.Errorf("resolve archive Git root: %w", err)
	}
	root, err := os.Stat(strings.TrimSuffix(string(out), "\n"))
	if err != nil {
		return errors.New("cannot inspect archive Git root")
	}
	selected, err := os.Stat(r.Path)
	if err != nil || !os.SameFile(selected, root) {
		return errors.New("archive is not the root of its Git checkout")
	}
	return nil
}

func (r Repo) MirrorOptions() mirror.Options {
	return mirror.Options{RepoPath: r.Path, Remote: r.Config.Git.Remote, Branch: r.Config.Git.Branch}
}

func (r Repo) Pull(ctx context.Context) error {
	remote, err := r.syncRemote(ctx, true)
	if err != nil {
		return err
	}
	opts := r.MirrorOptions()
	opts.Remote = remote
	return mirror.PullCurrent(ctx, opts)
}

func (r Repo) Push(ctx context.Context) error {
	return r.withPushDestination(ctx, func() error {
		// A rejected push must not trigger a pull --rebase against stale tracking refs.
		ref := "refs/heads/" + r.Config.Git.Branch
		out, err := r.git(ctx, "push", "--porcelain", "-u", "--", "origin", ref).CombinedOutput()
		if err != nil {
			return fmt.Errorf("git push: %w (%s)", err, pushFailure(string(out)))
		}
		return nil
	})
}

// Only return known reasons. Raw Git output and traces can contain credentials.
func pushFailure(output string) string {
	text := strings.ToLower(output)
	switch {
	case strings.Contains(text, "non-fast-forward"), strings.Contains(text, "fetch first"):
		return "rejected because remote history differs; reconcile changes before retrying"
	case strings.Contains(text, "authentication failed"), strings.Contains(text, "permission denied"), strings.Contains(text, "could not read username"):
		return "authentication or access denied; check Git credentials and permissions"
	case strings.Contains(text, "protected branch"), strings.Contains(text, "remote rejected"), strings.Contains(text, "repository rule"):
		return "remote rejected the update; check branch protection and repository rules"
	case strings.Contains(text, "does not match any"):
		return "no matching local branch; check git.branch and commit your changes"
	case strings.Contains(text, "could not resolve"), strings.Contains(text, "unable to access"), strings.Contains(text, "could not read from remote"):
		return "cannot access origin; check connectivity and repository permissions"
	default:
		return "check git status and the origin remote"
	}
}

func (r Repo) configureOrigin(ctx context.Context, save func() error) error {
	remote := r.Config.Git.Remote
	if remote == "" {
		return save()
	}
	expected, err := r.effectiveURL(ctx)
	if err != nil {
		return err
	}
	// Compare stored URLs. Equal fetch URLs can have different pushInsteadOf rules.
	raw, err := r.git(ctx, "config", "-z", "--get", "remote.origin.url").Output()
	action := "set-url"
	exit, ok := errors.AsType[*exec.ExitError](err)
	noURL := ok && exit.ExitCode() == 1
	if noURL {
		if r.missingOrigin(ctx) {
			action = "add"
		}
	} else if err != nil {
		return err
	}
	changed := string(raw) != remote+"\x00"
	if changed {
		if err := r.checkOriginChange(ctx, strings.TrimSuffix(string(raw), "\x00")); err != nil {
			// Shared or inherited origins may be reused, but never replaced.
			if r.verifyOrigin(ctx, expected, true) == nil {
				return save()
			}
			return err
		}
		if err := r.git(ctx, "remote", action, "--", "origin", remote).Run(); err != nil {
			return fmt.Errorf("configure origin: %w", err)
		}
	}
	err = r.verifyOrigin(ctx, expected, true)
	if err == nil {
		err = save()
	}
	if err != nil && changed {
		// Changing origin can deactivate a conditional include used during preflight.
		args := []string{"config", "--local", "--fixed-value"}
		if noURL {
			args = append(args, "--unset", "remote.origin.url", remote)
		} else {
			args = append(args, "remote.origin.url", strings.TrimSuffix(string(raw), "\x00"), remote)
		}
		if undo := r.git(context.WithoutCancel(ctx), args...).Run(); undo != nil {
			return errors.Join(err, fmt.Errorf("restore origin: %w", undo))
		}
		if action == "add" {
			if undo := r.git(context.WithoutCancel(ctx), "config", "--local", "--fixed-value", "--unset", "remote.origin.fetch", "+refs/heads/*:refs/remotes/origin/*").Run(); undo != nil {
				return errors.Join(err, fmt.Errorf("restore origin fetch refspec: %w", undo))
			}
		}
	}
	return err
}

func (r Repo) verifyOrigin(ctx context.Context, expected []byte, requireFetch bool) error {
	if err := r.checkOriginGroup(ctx); err != nil {
		return err
	}
	// An explicit pushurl can hide additional fetch URLs.
	fetch, err := r.git(ctx, "remote", "get-url", "--all", "origin").Output()
	if exit, ok := errors.AsType[*exec.ExitError](err); ok && exit.ExitCode() == 2 {
		// Git push accepts inherited remotes that remote get-url omits.
		raw, err := r.git(ctx, "config", "-z", "--get", "remote.origin.url").Output()
		if err != nil {
			return err
		}
		r.Config.Git.Remote = strings.TrimSuffix(string(raw), "\x00")
		if err := r.checkURLRules(ctx, expected, false); err != nil {
			return err
		}
		out, err := r.git(ctx, "ls-remote", "--get-url", "origin").Output()
		if err != nil || !r.sameDestination(ctx, out, expected) {
			return errors.New("inherited origin differs from git.remote")
		}
		return nil
	}
	if err != nil {
		return err
	}
	if strings.Count(string(fetch), "\n") != 1 {
		return errors.New("expected a single remote.origin.url")
	}
	if requireFetch && !r.sameDestination(ctx, fetch, expected) {
		return errors.New("origin fetch URL differs from git.remote")
	}
	// Included Git config can contribute additional URLs after set-url.
	out, err := r.git(ctx, "remote", "get-url", "--push", "--all", "origin").Output()
	if err != nil {
		return err
	}
	if !r.sameDestination(ctx, out, expected) {
		return errors.New("effective origin url or pushurl differs from git.remote")
	}
	return nil
}

func backupRepository(ctx context.Context, path string) string {
	// Fetch opens the exact bundle, even if a sibling .git directory exists.
	if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
		return path
	}
	return backupDirectory(ctx, path)
}

// Git tries the .git suffix before resolving the final symlink. A plain
// directory at the shorter name does not shadow its sibling repository.
func backupDirectory(ctx context.Context, path string) string {
	for _, candidate := range []string{path, path + ".git"} {
		if _, err := os.Stat(candidate); err != nil {
			continue
		}
		for _, dir := range []string{candidate + "/.git", candidate} {
			// #nosec G204 -- the only variable is the path argument to --resolve-git-dir.
			if exec.CommandContext(ctx, "git", "rev-parse", "--resolve-git-dir", dir).Run() == nil {
				return candidate
			}
			if info, err := os.Stat(dir); err == nil && info.Mode().IsRegular() {
				return ""
			}
		}
	}
	return ""
}

func (r Repo) sameDestination(ctx context.Context, actual, expected []byte) bool {
	a := strings.TrimSuffix(string(actual), "\n")
	b := strings.TrimSuffix(string(expected), "\n")
	if a == "" || b == "" || strings.ContainsAny(a+b, "\r\n") {
		return false
	}
	if a == b {
		return true
	}
	if runtime.GOOS == "windows" {
		// Compare UNC spellings without opening a network share to validate a URL.
		a, b = windowsShare(a), windowsShare(b)
		if strings.HasPrefix(a, `\\`) || strings.HasPrefix(b, `\\`) {
			return a == b
		}
	}
	origin, errA := r.backupInfo(ctx, a)
	source, errB := r.backupInfo(ctx, b)
	return errA == nil && errB == nil && os.SameFile(origin, source)
}

func windowsShare(path string) string {
	if strings.HasPrefix(path, "file://") && !strings.ContainsAny(path, "?#") {
		u, err := url.Parse(filepath.ToSlash(path))
		if err == nil && u.User == nil && !strings.Contains(u.Host, ":") {
			if u.Host != "" {
				return filepath.FromSlash("//" + u.Host + u.Path)
			}
			if strings.HasPrefix(u.Path, "//") {
				return filepath.FromSlash(u.Path)
			}
		}
	}
	if strings.HasPrefix(path, "//") {
		return filepath.FromSlash(path)
	}
	return path
}

func (r Repo) backupInfo(ctx context.Context, path string) (os.FileInfo, error) {
	if strings.HasPrefix(path, "file://") {
		u, err := url.Parse(filepath.ToSlash(path))
		if err != nil || u.User != nil || strings.ContainsAny(path, "?#") {
			return nil, os.ErrInvalid
		}
		path = filepath.FromSlash(u.Path)
		switch {
		case runtime.GOOS == "windows" && len(u.Host) == 2 && u.Host[1] == ':':
			path = u.Host + path
		case u.Host != "" && (runtime.GOOS == "windows" || !strings.EqualFold(u.Host, "localhost")):
			return nil, os.ErrInvalid
		case runtime.GOOS == "windows" && len(path) > 3 && path[2] == ':' && filepath.IsAbs(path[1:]):
			path = path[1:]
		}
	} else if !localURL(path) {
		return nil, os.ErrInvalid
	}
	if !filepath.IsAbs(path) {
		base, err := AbsoluteArchivePath(r.Path)
		if err != nil {
			return nil, err
		}
		path = LocalBackupPath(base, path)
	}
	// Git removes trailing separators before trying the .git suffix.
	for len(path) > len(filepath.VolumeName(path))+1 && os.IsPathSeparator(path[len(path)-1]) {
		path = path[:len(path)-1]
	}
	path = backupRepository(ctx, path)
	if path == "" {
		return nil, os.ErrNotExist
	}
	for _, candidate := range []string{path + "/.git", path} {
		if dir, err := r.git(ctx, "rev-parse", "--resolve-git-dir", candidate).Output(); err == nil {
			return os.Stat(strings.TrimSuffix(string(dir), "\n"))
		}
	}
	return os.Stat(path)
}

func (r Repo) effectiveURL(ctx context.Context) ([]byte, error) {
	remote := r.Config.Git.Remote
	// ls-remote also looks up global names that remote get-url omits.
	if r.git(ctx, "config", "--get", "remote."+remote+".url").Run() == nil ||
		r.git(ctx, "remote", "get-url", "--", remote).Run() == nil {
		// The temporary remote must not activate a new rewrite of its own.
		rules := func(args ...string) ([]byte, error) {
			out, err := r.git(ctx, append(args, "config", "-z", "--get-regexp", `^url\..*\.insteadof$`)...).Output()
			if exit, ok := errors.AsType[*exec.ExitError](err); ok && exit.ExitCode() == 1 {
				return nil, nil
			}
			return out, err
		}
		before, err := rules()
		if err != nil {
			return nil, err
		}
		after, err := rules("-c", "remote.clawdex-preview.url="+remote)
		if err != nil || !bytes.Equal(before, after) {
			return nil, errors.New("conditional URL rewrites prevent resolving the backup name")
		}
		return r.proposedURL(ctx)
	}
	cmd := r.git(ctx, "ls-remote", "--get-url", "--", remote)
	cmd.Env = append(os.Environ(), "GIT_DIR=.git")
	return cmd.Output()
}

func (r Repo) proposedURL(ctx context.Context) ([]byte, error) {
	name := "clawdex-" + uuid.NewString()
	setting := "remote." + name + ".url=" + r.Config.Git.Remote
	return r.git(ctx, "-c", setting, "ls-remote", "--get-url", "--", name).Output()
}

func (r Repo) ValidatePush(ctx context.Context) error {
	return r.withPushDestination(ctx, nil)
}

func (r Repo) checkOriginGroup(ctx context.Context) error {
	// Git push can resolve a remote group before the remote of the same name.
	err := r.git(ctx, "config", "--get-all", "remotes.origin").Run()
	if exit, ok := errors.AsType[*exec.ExitError](err); ok && exit.ExitCode() == 1 {
		return nil
	}
	return errors.New("cannot verify a Git remote group named origin")
}

func (r Repo) missingOrigin(ctx context.Context) bool {
	err := r.git(ctx, "remote", "get-url", "origin").Run()
	exit, ok := errors.AsType[*exec.ExitError](err)
	return ok && exit.ExitCode() == 2 && r.git(ctx, "config", "--get", "remote.origin.url").Run() != nil
}

func (r Repo) withPushDestination(ctx context.Context, push func() error) error {
	if err := r.CheckGitRoot(ctx); err != nil {
		return err
	}
	if err := r.git(ctx, "check-ref-format", "refs/heads/"+r.Config.Git.Branch).Run(); err != nil {
		return errors.New("invalid Git branch")
	}
	if r.Config.Git.Remote != "" {
		if r.RequireMatchingOrigin {
			if err := r.ValidateRemote(ctx); err != nil {
				return err
			}
		} else if r.missingOrigin(ctx) {
			if err := r.checkMarker(); err != nil {
				return ErrRemoteNotConfigured
			}
			if err := r.validateDestination(ctx); err != nil || push == nil {
				return err
			}
			return r.configureOrigin(ctx, push)
		}
		expected, err := r.effectiveURL(ctx)
		if err != nil {
			return err
		}
		if err := r.verifyOrigin(ctx, expected, false); err != nil {
			return err
		}
	} else if err := r.ValidateRemote(ctx); err != nil {
		return err
	} else if err := r.checkOriginGroup(ctx); err != nil {
		return err
	}
	if push == nil {
		return nil
	}
	return push()
}

func (r Repo) validateDestination(ctx context.Context) error {
	if r.Config.Git.Remote == "" {
		return nil
	}
	if err := r.CheckGitRoot(ctx); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	// An existing origin can activate its own conditional includes. Validate
	// replacements in configureOrigin after set-url, while rollback is possible.
	if !r.missingOrigin(ctx) {
		return nil
	}
	// With no origin, preview the first URL without changing the repository.
	before, err := r.effectiveURL(ctx)
	if err != nil {
		return err
	}
	after, err := r.proposedURL(ctx)
	if err != nil || !r.sameDestination(ctx, before, after) {
		return errors.New("saving this origin would change the effective backup URL")
	}
	return r.checkURLRules(ctx, before, true)
}

func (r Repo) checkURLRules(ctx context.Context, expected []byte, changing bool) error {
	var overlay []string
	if changing {
		overlay = []string{"-c", "remote.clawdex-preview.url=" + r.Config.Git.Remote}
	}
	out, err := r.git(ctx, append(overlay, "config", "-z", "--get-regexp", `^(remotes\.origin|remote\.origin\.(url|pushurl)|url\..*\.pushinsteadof)$`)...).Output()
	if exit, ok := errors.AsType[*exec.ExitError](err); ok && exit.ExitCode() == 1 {
		err = nil
	}
	if err != nil {
		return err
	}
	var urls, pushURLs int
	var pushURL string
	var pushTarget string
	prefixLen := -1
	var ambiguous bool
	for entry := range strings.SplitSeq(string(out), "\x00") {
		key, value, _ := strings.Cut(entry, "\n")
		// Older Git versions append empty URLs. Only trust a reset when
		// remote get-url can report the effective list before pushing.
		if value == "" && (key == "remote.origin.url" || key == "remote.origin.pushurl") {
			return errors.New("cannot verify empty inherited origin URLs with this Git configuration")
		}
		switch key {
		case "remotes.origin":
			return errors.New("cannot verify a Git remote group named origin")
		case "remote.origin.url":
			urls++
		case "remote.origin.pushurl":
			pushURL = value
			pushURLs++
		default:
			// Git groups rewrites by target. Config order alone cannot break a tie.
			suffix, ok := strings.CutPrefix(r.Config.Git.Remote, value)
			if !strings.HasSuffix(key, ".pushinsteadof") || !ok || len(value) < prefixLen {
				continue
			}
			target := strings.TrimSuffix(strings.TrimPrefix(key, "url."), ".pushinsteadof") + suffix
			if len(value) > prefixLen {
				pushTarget = target
				prefixLen = len(value)
				ambiguous = false
			} else if target != pushTarget {
				ambiguous = true
			}
		}
	}
	if urls > 1 || changing && urls != 0 {
		return errors.New("additional remote.origin.url entries conflict with git.remote")
	}
	if pushURLs > 1 {
		return errors.New("multiple remote.origin.pushurl entries conflict with git.remote")
	}
	if pushURLs == 1 && pushURL != r.Config.Git.Remote {
		var actual []byte
		if changing {
			actual, err = r.git(ctx, append(overlay, "remote", "get-url", "--push", "--all", "origin")...).Output()
		} else {
			r.Config.Git.Remote = pushURL
			actual, err = r.effectiveURL(ctx)
		}
		if err != nil || !r.sameDestination(ctx, actual, expected) {
			return errors.New("remote.origin.pushurl conflicts with git.remote; check the archive's push destination")
		}
	}
	if prefixLen >= 0 && pushURLs == 0 && (ambiguous || !r.sameDestination(ctx, []byte(pushTarget), expected)) {
		return errors.New("pushInsteadOf would redirect the configured backup")
	}
	if changing {
		return r.checkOriginChange(ctx, "")
	}
	return nil
}

func (r Repo) checkOriginChange(ctx context.Context, current string) error {
	// Git stores origin in the common configuration shared by worktrees.
	worktrees, err := r.git(ctx, "worktree", "list", "--porcelain").Output()
	if err != nil {
		return err
	}
	if strings.Contains(string(worktrees), "\nworktree ") {
		return errors.New("linked worktrees share an origin; set the remote in Git before using it here")
	}
	if current != "" {
		// set-url cannot replace a URL inherited from a different config file.
		local, err := r.git(ctx, "config", "--local", "--no-includes", "-z", "--get-all", "remote.origin.url").Output()
		if err != nil || string(local) != current+"\x00" {
			return errors.New("inherited remote.origin.url conflicts with git.remote")
		}
	}
	return nil
}

func (r Repo) ValidateRemote(ctx context.Context) error {
	_, err := r.syncRemote(ctx, false)
	return err
}

func (r Repo) ValidatePull(ctx context.Context) error {
	_, err := r.syncRemote(ctx, true)
	return err
}

func (r Repo) syncRemote(ctx context.Context, pulling bool) (string, error) {
	if err := r.CheckGitRoot(ctx); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			if r.Config.Git.Remote != "" && !r.RequireMatchingOrigin {
				return r.Config.Git.Remote, nil
			}
			return "", ErrRemoteNotConfigured
		}
		return "", err
	}
	if r.Config.Git.Remote == "" {
		if err := r.git(ctx, "--no-optional-locks", "remote", "get-url", "origin").Run(); err != nil {
			return "", ErrRemoteNotConfigured
		}
		return "", nil
	}
	if !r.RequireMatchingOrigin {
		raw, err := r.git(ctx, "config", "-z", "--get", "remote.origin.url").Output()
		if exit, ok := errors.AsType[*exec.ExitError](err); err != nil && (!ok || exit.ExitCode() != 1) {
			return "", err
		}
		current := strings.TrimSuffix(string(raw), "\x00")
		if current != r.Config.Git.Remote && r.checkOriginChange(ctx, current) == nil {
			return r.Config.Git.Remote, nil
		}
	}
	if r.missingOrigin(ctx) {
		return "", ErrRemoteNotConfigured
	}
	// Omitting the URL tells CrawlKit to use origin without changing it.
	actual, err := r.git(ctx, "ls-remote", "--get-url", "origin").Output()
	expected, lookup := r.effectiveURL(ctx)
	if err != nil || lookup != nil || !r.sameDestination(ctx, actual, expected) {
		return "", errors.New("saved backup differs from origin; confirm the archive with clawdex config set repo_path /absolute/path")
	}
	// Without a fetch refspec Git can fetch HEAD but leave origin/<branch> stale.
	if pulling {
		fetch, err := r.git(ctx, "config", "--get-all", "remote.origin.fetch").Output()
		if err != nil || !tracksBranch(string(fetch), r.Config.Git.Branch) {
			return "", errors.New("configure remote.origin.fetch to track the backup branch before pulling")
		}
	}
	return "", nil
}

func tracksBranch(specs, branch string) bool {
	source := "refs/heads/" + branch
	tracked := false
	for spec := range strings.Lines(specs) {
		from, to, _ := strings.Cut(strings.TrimPrefix(strings.TrimSpace(spec), "+"), ":")
		from, exclude := strings.CutPrefix(from, "^")
		prefix, suffix, pattern := strings.Cut(from, "*")
		if pattern {
			part, ok := strings.CutPrefix(source, prefix)
			part, match := strings.CutSuffix(part, suffix)
			if !ok || !match {
				continue
			}
			to = strings.Replace(to, "*", part, 1)
		} else if from != source && from != "heads/"+branch && from != branch {
			continue
		}
		if exclude {
			return false
		}
		tracked = tracked || to == "refs/remotes/origin/"+branch
	}
	return tracked
}

func (r Repo) DirtyReadOnly(ctx context.Context) (bool, error) {
	if err := r.CheckGitRoot(ctx); err != nil {
		return false, err
	}
	cmd := r.git(ctx, "-c", "core.fsmonitor=false", "--no-optional-locks", "status", "--porcelain")
	out, err := cmd.Output()
	if err != nil {
		return false, err
	}
	return len(strings.TrimSpace(string(out))) > 0, nil
}

func (r Repo) Commit(ctx context.Context, message string) (bool, error) {
	if err := r.CheckGitRoot(ctx); err != nil {
		return false, err
	}
	return mirror.Commit(ctx, r.MirrorOptions(), message)
}
