package claudecode

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/chenhg5/cc-connect/core"
)

func writeJSONL(t *testing.T, path string, lines []string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	body := ""
	for _, l := range lines {
		body += l + "\n"
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
}

func newAgentWithHome(t *testing.T, home string) *Agent {
	t.Helper()
	t.Setenv("HOME", home)
	return &Agent{cliBin: "claude"}
}

const testSID = "abc12345-1111-2222-3333-444455556666"

func TestLocateSession_HistoryHit(t *testing.T) {
	home := t.TempDir()
	writeJSONL(t, filepath.Join(home, ".claude", "history.jsonl"), []string{
		`{"display":"hi","timestamp":1,"project":"/wrong/dir","sessionId":"00000000-0000-0000-0000-000000000000"}`,
		`{"display":"yo","timestamp":2,"project":"/Users/me/code/app","sessionId":"` + testSID + `"}`,
		`{"display":"x","timestamp":3,"project":"/other","sessionId":"99999999-9999-9999-9999-999999999999"}`,
	})

	a := newAgentWithHome(t, home)
	got, err := a.LocateSession(context.Background(), testSID)
	if err != nil {
		t.Fatalf("err = %v, want nil", err)
	}
	if got != "/Users/me/code/app" {
		t.Fatalf("dir = %q, want /Users/me/code/app", got)
	}
}

func TestLocateSession_HistoryMissProjectsHit(t *testing.T) {
	home := t.TempDir()
	writeJSONL(t, filepath.Join(home, ".claude", "history.jsonl"), []string{
		`{"display":"hi","timestamp":1,"project":"/x","sessionId":"different-uuid-here"}`,
	})
	projDir := filepath.Join(home, ".claude", "projects", "-Users-me-fallback")
	writeJSONL(t, filepath.Join(projDir, testSID+".jsonl"), []string{
		`{"type":"user","cwd":"/Users/me/fallback","sessionId":"` + testSID + `"}`,
	})

	a := newAgentWithHome(t, home)
	got, err := a.LocateSession(context.Background(), testSID)
	if err != nil {
		t.Fatalf("err = %v, want nil", err)
	}
	if got != "/Users/me/fallback" {
		t.Fatalf("dir = %q, want /Users/me/fallback", got)
	}
}

func TestLocateSession_ProjectsHit_CwdLater(t *testing.T) {
	home := t.TempDir()
	projDir := filepath.Join(home, ".claude", "projects", "-Users-me-late")
	writeJSONL(t, filepath.Join(projDir, testSID+".jsonl"), []string{
		`{"type":"permission-mode","permissionMode":"bypassPermissions","sessionId":"` + testSID + `"}`,
		`{"type":"user","cwd":"/Users/me/late","sessionId":"` + testSID + `"}`,
	})

	a := newAgentWithHome(t, home)
	got, err := a.LocateSession(context.Background(), testSID)
	if err != nil {
		t.Fatalf("err = %v, want nil", err)
	}
	if got != "/Users/me/late" {
		t.Fatalf("dir = %q, want /Users/me/late", got)
	}
}

func TestLocateSession_NotFound(t *testing.T) {
	home := t.TempDir()
	a := newAgentWithHome(t, home)
	_, err := a.LocateSession(context.Background(), testSID)
	if !errors.Is(err, core.ErrSessionNotFound) {
		t.Fatalf("err = %v, want ErrSessionNotFound", err)
	}
}

func TestLocateSession_HistoryCorrupt(t *testing.T) {
	home := t.TempDir()
	writeJSONL(t, filepath.Join(home, ".claude", "history.jsonl"), []string{
		`{garbled-json`,
		`not-json-at-all`,
		`{"display":"yo","timestamp":2,"project":"/Users/me/safe","sessionId":"` + testSID + `"}`,
	})

	a := newAgentWithHome(t, home)
	got, err := a.LocateSession(context.Background(), testSID)
	if err != nil {
		t.Fatalf("err = %v, want nil despite corrupt lines", err)
	}
	if got != "/Users/me/safe" {
		t.Fatalf("dir = %q", got)
	}
}

func TestLocateSession_ContextCanceled(t *testing.T) {
	home := t.TempDir()
	writeJSONL(t, filepath.Join(home, ".claude", "history.jsonl"), []string{
		`{"display":"yo","timestamp":2,"project":"/x","sessionId":"` + testSID + `"}`,
	})
	a := newAgentWithHome(t, home)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := a.LocateSession(ctx, testSID)
	if err == nil {
		t.Fatal("err = nil, want context error")
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled chain", err)
	}
}
