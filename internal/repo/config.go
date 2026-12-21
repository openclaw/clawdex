package repo

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/openclaw/clawdex/internal/safefile"
	crawlconfig "github.com/openclaw/crawlkit/config"
	"github.com/pelletier/go-toml/v2"
)

const (
	DefaultConfigEnv = "CLAWDEX_CONFIG"
	RepoEnv          = "CLAWDEX_REPO"
	DefaultRemote    = ""
)

type Config struct {
	Version  int       `toml:"version" json:"version"`
	RepoPath string    `toml:"repo_path" json:"repo_path"`
	Git      GitConfig `toml:"git" json:"git"`
	Repair   Repair    `toml:"repair" json:"repair"`
	Google   Google    `toml:"google" json:"google"`
	Apple    Apple     `toml:"apple" json:"apple"`
}

type GitConfig struct {
	Remote   string `toml:"remote" json:"remote"`
	Branch   string `toml:"branch" json:"branch"`
	AutoPull bool   `toml:"auto_pull" json:"auto_pull"`
	AutoPush bool   `toml:"auto_push" json:"auto_push"`
}

type Repair struct {
	AutoRepair         bool `toml:"auto_repair" json:"auto_repair"`
	BackupBeforeRepair bool `toml:"backup_before_repair" json:"backup_before_repair"`
}

type Google struct {
	DefaultAccount string `toml:"default_account" json:"default_account"`
	Adapter        string `toml:"adapter" json:"adapter"`
}

type Apple struct {
	Enabled bool `toml:"enabled" json:"enabled"`
}

var appConfig = crawlconfig.App{Name: "clawdex", ConfigEnv: DefaultConfigEnv, BaseDir: "~/.clawdex"}

func DefaultConfig() Config {
	paths, err := appConfig.DefaultPaths()
	if err != nil {
		home, _ := os.UserHomeDir()
		paths.ShareDir = filepath.Join(home, ".clawdex", "contacts")
	}
	return Config{
		Version:  1,
		RepoPath: paths.ShareDir,
		Git: GitConfig{
			Remote: DefaultRemote,
			Branch: "main",
		},
		Repair: Repair{
			AutoRepair:         true,
			BackupBeforeRepair: true,
		},
		Google: Google{Adapter: "gog"},
		Apple:  Apple{Enabled: true},
	}
}

func ResolveConfigPath(flagPath string) string {
	path, err := appConfig.ResolveConfigPath(flagPath)
	if err != nil {
		home, _ := os.UserHomeDir()
		return filepath.Join(home, ".clawdex", "config.toml")
	}
	return path
}

func LoadConfig(path string) (Config, error) {
	cfg := DefaultConfig()
	if _, err := os.Stat(crawlconfig.ExpandHome(path)); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			cfg.Normalize()
			// A generated path has no saved backup that needs confirmation.
			if canonical, err := AbsoluteArchivePath(cfg.RepoPath); err == nil {
				cfg.RepoPath = canonical
			}
			return cfg, nil
		}
		return Config{}, err
	}
	if err := crawlconfig.LoadTOML(path, &cfg); err != nil {
		return Config{}, err
	}
	cfg.Normalize()
	return cfg, nil
}

func WriteConfig(path string, cfg Config) error {
	cfg.Normalize()
	data, err := toml.Marshal(cfg)
	if err != nil {
		return err
	}
	// Replace the target of an existing configuration symlink, not the link.
	target, err := AbsoluteArchivePath(crawlconfig.ExpandHome(path))
	if err != nil {
		return err
	}
	dir, name := filepath.Split(target)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return safefile.AtomicWriteFile(dir, name, data, 0o600)
}

func (c *Config) Normalize() {
	def := DefaultConfig()
	if c.Version == 0 {
		c.Version = 1
	}
	if c.RepoPath == "" {
		c.RepoPath = def.RepoPath
	}
	c.RepoPath = expandArchivePath(c.RepoPath)
	c.Git.Remote = strings.TrimSpace(c.Git.Remote)
	c.Git.Branch = strings.TrimSpace(c.Git.Branch)
	if c.Git.Branch == "" {
		c.Git.Branch = "main"
	}
	if strings.TrimSpace(c.Google.Adapter) == "" {
		c.Google.Adapter = "gog"
	}
}

func ResolveRepoPath(flagRepo string, cfg Config) (string, error) {
	for _, path := range []string{flagRepo, os.Getenv(RepoEnv), cfg.RepoPath} {
		if path != "" {
			return expandArchivePath(path), nil
		}
	}
	return "", errors.New("contacts repo not configured; run clawdex init DIR or pass --repo DIR")
}

func expandArchivePath(path string) string {
	// ExpandHome trims its input. Spaces are significant in an archive name.
	if suffix, ok := strings.CutPrefix(path, "~/"); ok {
		return crawlconfig.ExpandHome("~/") + filepath.FromSlash(suffix)
	}
	if path == "~" {
		return crawlconfig.ExpandHome(path)
	}
	return path
}

func AbsoluteArchivePath(path string) (string, error) {
	// Abs and Join collapse ".." before the filesystem can follow symlinks.
	if runtime.GOOS == "windows" {
		// Windows resolves root-relative paths against the current volume.
		absolute, err := filepath.Abs(path)
		if err != nil {
			return "", err
		}
		path = absolute
	} else if !filepath.IsAbs(path) {
		cwd, err := os.Getwd()
		if err != nil {
			return "", err
		}
		path = cwd + string(filepath.Separator) + path
	}
	resolved, err := filepath.EvalSymlinks(path)
	if !errors.Is(err, os.ErrNotExist) {
		return resolved, err
	}
	// A new archive can have several missing directories below an existing symlink.
	parent, name := filepath.Split(strings.TrimRight(path, string(filepath.Separator)))
	if parent == "" || name == ".." || name == "" {
		return "", err
	}
	if link, readErr := os.Readlink(path); readErr == nil {
		if !filepath.IsAbs(link) {
			link = parent + link
		}
		return AbsoluteArchivePath(link)
	}
	resolved, err = AbsoluteArchivePath(parent)
	if err != nil {
		return "", err
	}
	return filepath.Join(resolved, name), nil
}

func LocalBackupPath(base, path string) string {
	if runtime.GOOS == "windows" && len(path) != 0 && os.IsPathSeparator(path[0]) && filepath.VolumeName(path) == "" {
		return filepath.VolumeName(base) + path
	}
	return base + string(filepath.Separator) + path
}

func localURL(remote string) bool {
	// A colon only introduces an SSH destination before the first slash.
	first, _, _ := strings.Cut(filepath.ToSlash(strings.TrimPrefix(remote, filepath.VolumeName(remote))), "/")
	return !strings.Contains(first, ":") && !strings.HasPrefix(remote, "~")
}
