package cli

import (
	"errors"
	"fmt"

	"github.com/openclaw/clawdex/internal/repo"
)

type InitCmd struct {
	Dir      string `arg:"" optional:"" help:"Contacts data repo directory"`
	Remote   string `name:"remote" help:"Git remote for contacts backup"`
	NoConfig bool   `name:"no-config" help:"Do not write app config"`
}

func (c *InitCmd) Run(r *Runtime) error {
	cfg := r.repo.Config
	unconfirmed := c.Dir == "" && r.cfg.Git.Remote != "" && !stableArchivePath(r.cfg.RepoPath)
	switch {
	case c.Remote != "":
		if unconfirmed && (r.root.Repo == "" || sameArchive(cfg.RepoPath, r.cfg.RepoPath)) {
			return errors.New("confirm the archive with clawdex init DIR --remote URL")
		}
		cfg.Git.Remote = c.Remote
	case unconfirmed:
		cfg.Git.Remote = ""
	case r.repo.RequireMatchingOrigin:
		if err := r.repo.ValidateRemote(r.ctx); err != nil && !errors.Is(err, repo.ErrRemoteNotConfigured) {
			return err
		}
	}
	cfg.Normalize()
	dataRepo := repo.Open(cfg.RepoPath, cfg)
	if r.root.DryRun {
		if err := dataRepo.ValidateInit(r.ctx); err != nil {
			return err
		}
		return r.print(map[string]any{"config_path": r.configPath, "dry_run": true, "remote": dataRepo.Config.Git.Remote, "would_initialize": cfg.RepoPath})
	}
	save := !c.NoConfig && !unconfirmed && (c.Dir != "" || sameArchive(cfg.RepoPath, r.cfg.RepoPath))
	if err := dataRepo.Init(r.ctx); err != nil {
		return err
	}
	if save {
		saved := cfg
		if c.Dir == "" {
			saved.RepoPath = r.cfg.RepoPath
		}
		if err := saveArchive(r.configPath, saved); err != nil {
			return err
		}
	}
	return r.print(map[string]any{"repo_path": cfg.RepoPath, "remote": cfg.Git.Remote, "config_path": r.configPath})
}

func saveArchive(configPath string, cfg repo.Config) error {
	absolute, err := repo.AbsoluteArchivePath(cfg.RepoPath)
	if err != nil {
		return err
	}
	cfg.RepoPath = absolute
	return repo.WriteConfig(configPath, cfg)
}

type ConfigCmd struct {
	Show ConfigShowCmd `cmd:"" default:"1" help:"Show config"`
	Set  ConfigSetCmd  `cmd:"" help:"Set config value"`
}

type ConfigShowCmd struct{}

func (c *ConfigShowCmd) Run(r *Runtime) error {
	return r.print(r.cfg)
}

type ConfigSetCmd struct {
	Key   string `arg:"" help:"Config key"`
	Value string `arg:"" help:"Config value"`
}

func (c *ConfigSetCmd) Run(r *Runtime) error {
	cfg := r.cfg
	switch c.Key {
	case "repo_path":
		var err error
		cfg, err = configForArchive(cfg, c.Value)
		if err != nil {
			return err
		}
		cfg.RepoPath, err = repo.AbsoluteArchivePath(cfg.RepoPath)
		if err != nil {
			return err
		}
		if cfg.Git.Remote != "" && !stableArchivePath(r.cfg.RepoPath) {
			archive := repo.Open(cfg.RepoPath, cfg)
			archive.RequireMatchingOrigin = true
			if err := archive.ValidateRemote(r.ctx); err != nil && !errors.Is(err, repo.ErrRemoteNotConfigured) {
				return err
			}
		}
	case "git.remote":
		cfg.Git.Remote = c.Value
	case "git.branch":
		cfg.Git.Branch = c.Value
	case "google.default_account":
		cfg.Google.DefaultAccount = c.Value
	default:
		return usageErr{fmt.Errorf("unsupported config key %q", c.Key)}
	}
	cfg.Normalize()
	if c.Key == "git.remote" && cfg.Git.Remote != "" && !stableArchivePath(cfg.RepoPath) {
		return errors.New("confirm the archive first with clawdex config set repo_path /absolute/path")
	}
	if r.root.DryRun {
		return r.print(cfg)
	}
	if err := repo.WriteConfig(r.configPath, cfg); err != nil {
		return err
	}
	return r.print(map[string]any{"config_path": r.configPath, "set": c.Key})
}
