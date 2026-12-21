package dm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func queryRows[T any](ctx context.Context, archive, path, query string, minMessages int) ([]T, error) {
	if suffix, ok := strings.CutPrefix(path, "~/"); ok {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		path = filepath.Join(home, suffix)
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	// A literal filename preserves ? and #. Read-only mode still reads committed WAL data.
	// #nosec G204 -- sqlite3 receives a fixed query with an integer threshold and no shell.
	raw, err := exec.CommandContext(ctx, "sqlite3", "-json", "-readonly", absolute, fmt.Sprintf(query, max(minMessages, 1))).Output()
	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		return nil, fmt.Errorf("%s sqlite query: %s", archive, strings.TrimSpace(string(exit.Stderr)))
	}
	if err != nil || len(bytes.TrimSpace(raw)) == 0 {
		return nil, err
	}
	var rows []T
	if err := json.Unmarshal(raw, &rows); err != nil {
		return nil, err
	}
	return rows, nil
}
