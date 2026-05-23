package claudecode

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/chenhg5/cc-connect/core"
)

// maxJsonlHeaderLines bounds how far we scan into a project's session jsonl
// looking for a non-empty "cwd" field before giving up. The cwd is normally
// in the first 1-3 lines; 32 is safely generous.
const maxJsonlHeaderLines = 32

// LocateSession searches Claude Code's local caches for sessionID and returns
// the absolute work directory the session was started in.
//
// Lookup order:
//  1. ~/.claude/history.jsonl  — fast path; one sequential bytes.Contains scan
//     over each line, JSON-parsing only candidate lines.
//  2. ~/.claude/projects/*/<sessionID>.jsonl — fallback; reads the first line
//     containing a non-empty "cwd" field within the first maxJsonlHeaderLines.
//
// Returns core.ErrSessionNotFound if neither path resolves the ID.
func (a *Agent) LocateSession(ctx context.Context, sessionID string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("claudecode: locate session: %w", err)
	}

	// 1) Fast path: ~/.claude/history.jsonl
	if dir, ok, err := lookupInHistoryJSONL(ctx, filepath.Join(home, ".claude", "history.jsonl"), sessionID); err != nil {
		slog.Warn("claudecode: history.jsonl scan failed", "err", err)
		// fall through to fallback
	} else if ok {
		return dir, nil
	}

	if err := ctx.Err(); err != nil {
		return "", err
	}

	// 2) Fallback: ~/.claude/projects/*/<sid>.jsonl
	if dir, ok, err := lookupInProjectsDir(ctx, filepath.Join(home, ".claude", "projects"), sessionID); err != nil {
		return "", fmt.Errorf("claudecode: locate session: %w", err)
	} else if ok {
		return dir, nil
	}

	return "", core.ErrSessionNotFound
}

func lookupInHistoryJSONL(ctx context.Context, path, sessionID string) (string, bool, error) {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	defer f.Close()

	needle := []byte(`"sessionId":"` + sessionID + `"`)

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 256*1024), 256*1024)
	for scanner.Scan() {
		if err := ctx.Err(); err != nil {
			return "", false, err
		}
		line := scanner.Bytes()
		if !bytes.Contains(line, needle) {
			continue
		}
		var entry struct {
			Project   string `json:"project"`
			SessionID string `json:"sessionId"`
		}
		if err := json.Unmarshal(line, &entry); err != nil {
			continue
		}
		if entry.SessionID == sessionID && entry.Project != "" {
			if abs, err := filepath.Abs(entry.Project); err == nil {
				return abs, true, nil
			}
			return entry.Project, true, nil
		}
	}
	if err := scanner.Err(); err != nil {
		return "", false, err
	}
	return "", false, nil
}

func lookupInProjectsDir(ctx context.Context, projectsBase, sessionID string) (string, bool, error) {
	entries, err := os.ReadDir(projectsBase)
	if errors.Is(err, fs.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}

	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return "", false, err
		}
		if !entry.IsDir() {
			continue
		}
		path := filepath.Join(projectsBase, entry.Name(), sessionID+".jsonl")
		if _, err := os.Stat(path); err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return "", false, err
		}
		dir, ok := readCwdFromJSONL(path)
		if !ok {
			// File exists but no cwd within first N lines; skip and continue.
			continue
		}
		return dir, true, nil
	}
	return "", false, nil
}

func readCwdFromJSONL(path string) (string, bool) {
	f, err := os.Open(path)
	if err != nil {
		return "", false
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 256*1024), 256*1024)
	scanned := 0
	for scanner.Scan() && scanned < maxJsonlHeaderLines {
		scanned++
		line := scanner.Bytes()
		if !bytes.Contains(line, []byte(`"cwd"`)) {
			continue
		}
		var entry struct {
			Cwd string `json:"cwd"`
		}
		if err := json.Unmarshal(line, &entry); err != nil {
			continue
		}
		if entry.Cwd != "" {
			if abs, err := filepath.Abs(entry.Cwd); err == nil {
				return abs, true
			}
			return entry.Cwd, true
		}
	}
	return "", false
}
