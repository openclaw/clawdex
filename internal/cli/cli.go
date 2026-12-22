package cli

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"

	"github.com/alecthomas/kong"
	"github.com/openclaw/clawdex/internal/index"
	"github.com/openclaw/clawdex/internal/repo"
)

var Version = "dev"

type CLI struct {
	Config  string `name:"config" help:"Config path" env:"CLAWDEX_CONFIG"`
	Repo    string `name:"repo" help:"Contacts data repo path" env:"CLAWDEX_REPO"`
	JSON    bool   `name:"json" help:"Write JSON to stdout"`
	Plain   bool   `name:"plain" help:"Write stable plain text to stdout"`
	DryRun  bool   `name:"dry-run" short:"n" help:"Preview changes without writing"`
	NoInput bool   `name:"no-input" help:"Never prompt"`
	Verbose bool   `name:"verbose" short:"v" help:"Verbose diagnostics"`

	Version kong.VersionFlag `name:"version" help:"Print version and exit"`

	Init     InitCmd     `cmd:"" help:"Initialize a contacts data repo"`
	ConfigC  ConfigCmd   `cmd:"" name:"config" help:"Show or edit clawdex config"`
	Person   PersonCmd   `cmd:"" help:"Manage people"`
	Note     NoteCmd     `cmd:"" help:"Manage notes"`
	Timeline NoteListCmd `cmd:"" help:"Show person timeline"`
	Search   SearchCmd   `cmd:"" help:"Search people and notes"`
	Import   ImportCmd   `cmd:"" help:"Import contacts into local markdown"`
	Sync     SyncCmd     `cmd:"" help:"Preview sync with address books"`
	Export   ExportCmd   `cmd:"" help:"Export contacts"`
	Git      GitCmd      `cmd:"" help:"Run data repo git helpers"`
	Doctor   DoctorCmd   `cmd:"" help:"Check repo health"`
}

type Runtime struct {
	ctx        context.Context
	stdout     io.Writer
	stderr     io.Writer
	root       *CLI
	configPath string
	cfg        repo.Config
	repo       repo.Repo
	store      index.Store
}

func Execute(args []string, stdout, stderr io.Writer) error {
	var root CLI
	parser, err := kong.New(&root,
		kong.Name("clawdex"),
		kong.Description("Personal contact index backed by markdown and private Git."),
		kong.UsageOnError(),
		kong.Writers(stdout, stderr),
		kong.Vars{"version": effectiveVersion()},
	)
	if err != nil {
		return err
	}
	kctx, err := parser.Parse(args)
	if err != nil {
		return usageErr{err}
	}
	if err := validateSelectors(kctx, &root); err != nil {
		return usageErr{err}
	}
	configPath := repo.ResolveConfigPath(root.Config)
	cfg, err := repo.LoadConfig(configPath)
	if err != nil {
		return err
	}
	dataCfg := cfg
	if command, _, _ := strings.Cut(kctx.Command(), " "); command != "config" {
		path, err := repo.ResolveRepoPath(cmp.Or(root.Init.Dir, root.Repo), cfg)
		if err != nil {
			return err
		}
		dataCfg, err = configForArchive(cfg, path)
		if err != nil {
			return err
		}
	}
	if root.DryRun {
		dataCfg.Repair.AutoRepair = false
	}
	r := &Runtime{
		ctx:        context.Background(),
		stdout:     stdout,
		stderr:     stderr,
		root:       &root,
		configPath: configPath,
		cfg:        cfg,
		repo:       repo.Open(dataCfg.RepoPath, dataCfg),
	}
	r.repo.RequireMatchingOrigin = dataCfg.Git.Remote != "" && !stableArchivePath(cfg.RepoPath)
	r.store = index.New(r.repo)
	kctx.Bind(r)
	return kctx.Run(r)
}

// Kong records explicit flags and environment values even when they are
// empty. Check them before loading config or choosing a default adapter.
func validateSelectors(ctx *kong.Context, root *CLI) error {
	for _, f := range ctx.Flags() {
		if !f.Set {
			continue
		}
		switch f.Name {
		case "config", "repo", "remote", "query", "person", "out", "account", "input", "from", "db", "occurred-at", "kind", "source":
			if strings.TrimSpace(f.Target.String()) == "" {
				return fmt.Errorf("--%s requires a non-blank value", f.Name)
			}
		}
	}
	if root.Export.VCard.All && root.Export.VCard.Person != "" {
		return errors.New("choose either --person or --all")
	}
	for _, item := range ctx.Path {
		arg := item.Positional
		if arg == nil || strings.TrimSpace(arg.Target.String()) != "" {
			continue
		}
		// Clearing the configured remote leaves the archive's Git origin alone.
		if arg.Name == "value" && root.ConfigC.Set.Key == "git.remote" {
			continue
		}
		return fmt.Errorf("<%s> must not be blank", arg.Name)
	}
	return nil
}

func configForArchive(cfg repo.Config, path string) (repo.Config, error) {
	saved := cfg.RepoPath
	cfg.RepoPath = path
	cfg.Normalize()
	if strings.Contains(cfg.RepoPath, "..") {
		resolved, err := repo.AbsoluteArchivePath(cfg.RepoPath)
		if err != nil {
			return cfg, err
		}
		cfg.RepoPath = resolved
	}
	if cfg.Git.Remote != "" && !sameArchive(saved, cfg.RepoPath) {
		// Never carry a backup destination across archives.
		cfg.Git.Remote = ""
	}
	return cfg, nil
}

func stableArchivePath(path string) bool {
	if !filepath.IsAbs(path) || strings.Contains("/"+filepath.ToSlash(path)+"/", "/../") {
		return false
	}
	resolved, err := repo.AbsoluteArchivePath(path)
	clean := filepath.Clean(path)
	if err != nil || resolved == clean {
		return err == nil
	}
	if runtime.GOOS != "windows" || !strings.EqualFold(resolved, clean) {
		return false
	}
	// Case normalization alone is safe, a case-only junction is not.
	for dir := clean; dir != filepath.Dir(dir); dir = filepath.Dir(dir) {
		info, err := os.Lstat(dir)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil || info.Mode()&os.ModeSymlink != 0 {
			return false
		}
	}
	return true
}

func sameArchive(a, b string) bool {
	if a == b {
		return true
	}
	left, errA := os.Stat(a)
	right, errB := os.Stat(b)
	if errA == nil && errB == nil {
		return os.SameFile(left, right)
	}
	if !errors.Is(errA, os.ErrNotExist) || !errors.Is(errB, os.ErrNotExist) {
		return false
	}
	absA, errA := repo.AbsoluteArchivePath(a)
	absB, errB := repo.AbsoluteArchivePath(b)
	// Missing leaf names may still be case-sensitive, including on Windows.
	return errA == nil && errB == nil && absA == absB
}

func ExitCode(err error) int {
	if err == nil {
		return 0
	}
	if _, ok := errors.AsType[usageErr](err); ok {
		return 2
	}
	return 1
}

type usageErr struct{ error }

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func effectiveVersion() string {
	info, ok := debug.ReadBuildInfo()
	return resolveVersion(Version, info, ok)
}

func resolveVersion(linked string, info *debug.BuildInfo, ok bool) string {
	linked = strings.TrimSpace(linked)
	if linked != "" && linked != "dev" && linked != "(devel)" {
		return strings.TrimPrefix(linked, "v")
	}
	if ok && info != nil {
		version := strings.TrimSpace(info.Main.Version)
		if version != "" && version != "(devel)" {
			return strings.TrimPrefix(version, "v")
		}
	}
	if linked == "" || linked == "(devel)" {
		return "dev"
	}
	return linked
}
