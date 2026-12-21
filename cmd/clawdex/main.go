package main

import (
	"fmt"
	"io"
	"os"

	"github.com/openclaw/clawdex/internal/cli"
)

var exit = os.Exit

func main() {
	// Git hooks export paths that override even an explicit git -C directory.
	for _, key := range []string{
		"GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_INDEX_FILE", "GIT_CONFIG",
		"GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_GRAFT_FILE",
		"GIT_SHALLOW_FILE", "GIT_PREFIX", "GIT_IMPLICIT_WORK_TREE", "GIT_NAMESPACE",
		"GIT_CONFIG_PARAMETERS", "GIT_CONFIG_COUNT", "GIT_NO_REPLACE_OBJECTS", "GIT_REPLACE_REF_BASE",
	} {
		if err := os.Unsetenv(key); err != nil {
			_, _ = fmt.Fprintf(os.Stderr, "cannot clear %s: %v\n", key, err)
			exit(1)
			return
		}
	}
	exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if err := cli.Execute(args, stdout, stderr); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return cli.ExitCode(err)
	}
	return 0
}
