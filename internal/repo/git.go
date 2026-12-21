package repo

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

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
	if err := r.ValidateRemote(ctx); err != nil {
		return err
	}
	opts := r.MirrorOptions()
	if err := mirror.EnsureRepo(ctx, opts); err != nil {
		return err
	}
	// CrawlKit 0.14.7 resets the branch when PullCurrent receives a remote URL.
	// Configure origin first, then use its fast-forward-only path.
	opts.Remote = ""
	return mirror.PullCurrent(ctx, opts)
}

func (r Repo) Push(ctx context.Context) error {
	if err := r.ValidatePush(ctx); err != nil {
		return err
	}
	// A rejected push must not trigger a pull --rebase against stale tracking refs.
	ref := "refs/heads/" + r.Config.Git.Branch
	out, err := r.git(ctx, "push", "--porcelain", "-u", "--", "origin", ref).CombinedOutput()
	if err != nil {
		return fmt.Errorf("git push: %w (%s)", err, pushFailure(string(out)))
	}
	return nil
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

func (r Repo) ValidatePush(ctx context.Context) error {
	if err := r.CheckGitRoot(ctx); err != nil {
		return err
	}
	if err := r.git(ctx, "check-ref-format", "refs/heads/"+r.Config.Git.Branch).Run(); err != nil {
		return errors.New("invalid Git branch")
	}
	return r.requireRemote(ctx)
}

func (r Repo) ValidateRemote(ctx context.Context) error {
	if err := r.CheckGitRoot(ctx); err != nil {
		if errors.Is(err, os.ErrNotExist) && r.Config.Git.Remote != "" {
			return nil
		}
		return err
	}
	return r.requireRemote(ctx)
}

func (r Repo) requireRemote(ctx context.Context) error {
	if r.Config.Git.Remote != "" {
		return nil
	}
	if err := r.git(ctx, "--no-optional-locks", "remote", "get-url", "origin").Run(); err == nil {
		return nil
	}
	return ErrRemoteNotConfigured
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
