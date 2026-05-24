package core

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// stubLocatorAgent extends stubAgent with SessionLocator + WorkDirSwitcher.
type stubLocatorAgent struct {
	stubAgent
	dir       string
	locateErr error
	workDir   string
	setCalls  int
}

func (a *stubLocatorAgent) LocateSession(_ context.Context, _ string) (string, error) {
	return a.dir, a.locateErr
}
func (a *stubLocatorAgent) SetWorkDir(d string) { a.workDir = d; a.setCalls++ }
func (a *stubLocatorAgent) GetWorkDir() string  { return a.workDir }

// stubLocatorAgent_NoSwitcher implements SessionLocator but NOT WorkDirSwitcher.
type stubLocatorAgent_NoSwitcher struct {
	stubAgent
	dir string
	err error
}

func (a *stubLocatorAgent_NoSwitcher) LocateSession(_ context.Context, _ string) (string, error) {
	return a.dir, a.err
}

// stubLocatorAgentWithHistory extends stubLocatorAgent with HistoryProvider.
type stubLocatorAgentWithHistory struct {
	stubLocatorAgent
	history []HistoryEntry
	histErr error
}

func (a *stubLocatorAgentWithHistory) GetSessionHistory(_ context.Context, _ string, _ int) ([]HistoryEntry, error) {
	return a.history, a.histErr
}

const validSID = "11111111-2222-3333-4444-555555555555"

func TestCmdResume_NoArg(t *testing.T) {
	e := newTestEngine()
	p := e.platforms[0].(*stubPlatformEngine)
	e.handleCommand(p, &Message{
		SessionKey: "u1",
		ReplyCtx:   "r1",
		UserID:     "u1",
		Platform:   "test",
	}, "/resume")
	got := strings.Join(p.getSent(), "\n")
	want := e.i18n.T(MsgResumeUsage)
	if !strings.Contains(got, want) {
		t.Fatalf("reply = %q, want contains %q", got, want)
	}
}

func TestCmdResume_BadSID(t *testing.T) {
	e := newTestEngine()
	p := e.platforms[0].(*stubPlatformEngine)
	e.handleCommand(p, &Message{
		SessionKey: "u1",
		ReplyCtx:   "r1",
		UserID:     "u1",
		Platform:   "test",
	}, "/resume not-a-uuid")
	got := strings.Join(p.getSent(), "\n")
	if !strings.Contains(got, e.i18n.T(MsgResumeUsage)) {
		t.Fatalf("reply = %q, want usage hint", got)
	}
}

func TestCmdResume_AgentLacksLocator(t *testing.T) {
	// stubAgent does NOT implement SessionLocator.
	e := newTestEngine()
	p := e.platforms[0].(*stubPlatformEngine)
	e.handleCommand(p, &Message{
		SessionKey: "u1",
		ReplyCtx:   "r1",
		UserID:     "u1",
		Platform:   "test",
	}, "/resume "+validSID)
	got := strings.Join(p.getSent(), "\n")
	if !strings.Contains(got, "stub") {
		t.Fatalf("reply = %q, want unsupported reply containing agent name 'stub'", got)
	}
}

func TestCmdResume_NotFound(t *testing.T) {
	a := &stubLocatorAgent{locateErr: ErrSessionNotFound}
	p := &stubPlatformEngine{n: "test"}
	e := NewEngine("test", a, []Platform{p}, "", LangEnglish)
	e.handleCommand(p, &Message{
		SessionKey: "u1",
		ReplyCtx:   "r1",
		UserID:     "u1",
		Platform:   "test",
	}, "/resume "+validSID)
	got := strings.Join(p.getSent(), "\n")
	wantPrefix := strings.Split(e.i18n.T(MsgResumeNotFound), "%s")[0]
	if !strings.Contains(got, wantPrefix) {
		t.Fatalf("reply = %q, want not-found message", got)
	}
	// Should include short SID (first 12 chars).
	if !strings.Contains(got, validSID[:12]) {
		t.Fatalf("reply = %q, want short sid %q", got, validSID[:12])
	}
}

func TestCmdResume_LocatorIOError(t *testing.T) {
	a := &stubLocatorAgent{locateErr: errors.New("disk on fire")}
	p := &stubPlatformEngine{n: "test"}
	e := NewEngine("test", a, []Platform{p}, "", LangEnglish)
	e.handleCommand(p, &Message{
		SessionKey: "u1",
		ReplyCtx:   "r1",
		UserID:     "u1",
		Platform:   "test",
	}, "/resume "+validSID)
	got := strings.Join(p.getSent(), "\n")
	if !strings.Contains(got, "disk on fire") {
		t.Fatalf("reply = %q, want error message containing wrapped err", got)
	}
}

func TestCmdResume_SameWorkDir(t *testing.T) {
	a := &stubLocatorAgent{dir: "/tmp/foo", workDir: "/tmp/foo"}
	p := &stubPlatformEngine{n: "test"}
	e := NewEngine("test", a, []Platform{p}, "", LangEnglish)
	e.handleCommand(p, &Message{
		SessionKey: "u1",
		ReplyCtx:   "r1",
		UserID:     "u1",
		Platform:   "test",
	}, "/resume "+validSID)
	if a.setCalls != 0 {
		t.Fatalf("SetWorkDir called %d times, want 0", a.setCalls)
	}
	got := strings.Join(p.getSent(), "\n")
	if !strings.Contains(got, validSID[:12]) {
		t.Fatalf("reply = %q, want success with short sid", got)
	}
}

func TestCmdResume_CrossWorkDir(t *testing.T) {
	a := &stubLocatorAgent{dir: "/tmp/target", workDir: "/tmp/source"}
	p := &stubPlatformEngine{n: "test"}
	e := NewEngine("test", a, []Platform{p}, "", LangEnglish)
	e.handleCommand(p, &Message{
		SessionKey: "u1",
		ReplyCtx:   "r1",
		UserID:     "u1",
		Platform:   "test",
	}, "/resume "+validSID)
	if a.setCalls != 1 {
		t.Fatalf("SetWorkDir calls = %d, want 1", a.setCalls)
	}
	if a.workDir != "/tmp/target" {
		t.Fatalf("workDir = %q, want /tmp/target", a.workDir)
	}
}

func TestCmdResume_CrossWorkDir_NoSwitcher(t *testing.T) {
	a := &stubLocatorAgent_NoSwitcher{dir: "/tmp/target"}
	p := &stubPlatformEngine{n: "test"}
	e := NewEngine("test", a, []Platform{p}, "", LangEnglish)
	e.handleCommand(p, &Message{
		SessionKey: "u1",
		ReplyCtx:   "r1",
		UserID:     "u1",
		Platform:   "test",
	}, "/resume "+validSID)
	got := strings.Join(p.getSent(), "\n")
	if !strings.Contains(strings.ToLower(got), "fail") &&
		!strings.Contains(strings.ToLower(got), "error") &&
		!strings.Contains(got, "失败") {
		t.Fatalf("reply = %q, want resume-failed message", got)
	}
}

func TestCmdResume_CrossWorkDir_MultiWorkspace(t *testing.T) {
	a := &stubLocatorAgent{dir: "/tmp/target", workDir: "/tmp/source"}
	p := &stubPlatformEngine{n: "test"}
	e := NewEngine("test", a, []Platform{p}, "", LangEnglish)
	e.multiWorkspace = true
	e.projectState = NewProjectStateStore("")

	e.handleCommand(p, &Message{
		SessionKey: "u1",
		ReplyCtx:   "r1",
		UserID:     "u1",
		Platform:   "test",
	}, "/resume "+validSID)

	if a.setCalls != 0 {
		t.Fatalf("SetWorkDir calls = %d, want 0 in multi-workspace mode", a.setCalls)
	}
	if got := e.projectState.WorkspaceDirOverride("u1"); got != "/tmp/target" {
		t.Fatalf("WorkspaceDirOverride(u1) = %q, want /tmp/target", got)
	}
	if got := e.projectState.WorkDirOverride(); got == "/tmp/target" {
		t.Fatalf("WorkDirOverride should not be set to /tmp/target in multi-workspace mode")
	}
}

func TestCmdResume_DisabledByRole(t *testing.T) {
	e := newTestEngine()
	e.disabledCmds = map[string]bool{"resume": true}
	p := e.platforms[0].(*stubPlatformEngine)
	e.handleCommand(p, &Message{
		SessionKey: "u1",
		ReplyCtx:   "r1",
		UserID:     "u1",
		Platform:   "test",
	}, "/resume "+validSID)
	got := strings.Join(p.getSent(), "\n")
	wantPrefix := strings.Split(e.i18n.T(MsgCommandDisabled), "%s")[0]
	if !strings.Contains(got, wantPrefix) {
		t.Fatalf("reply = %q, want disabled message", got)
	}
}

func TestCmdResume_ShowsLastAssistantMessage(t *testing.T) {
	a := &stubLocatorAgentWithHistory{
		stubLocatorAgent: stubLocatorAgent{dir: "/tmp/foo", workDir: "/tmp/foo"},
		history: []HistoryEntry{
			{Role: "user", Content: "fix the bug", Timestamp: time.Now()},
			{Role: "assistant", Content: "I fixed the bug by adding null checks.", Timestamp: time.Now()},
		},
	}
	p := &stubPlatformEngine{n: "test"}
	e := NewEngine("test", a, []Platform{p}, "", LangEnglish)
	e.handleCommand(p, &Message{
		SessionKey: "u1",
		ReplyCtx:   "r1",
		UserID:     "u1",
		Platform:   "test",
	}, "/resume "+validSID)

	got := strings.Join(p.getSent(), "\n")
	if !strings.Contains(got, "I fixed the bug by adding null checks.") {
		t.Fatalf("reply = %q, want last assistant message included", got)
	}
	if !strings.Contains(got, "📎") {
		t.Fatalf("reply = %q, want context preview marker", got)
	}
}

func TestCmdResume_NoHistoryProvider_StillSucceeds(t *testing.T) {
	a := &stubLocatorAgent{dir: "/tmp/foo", workDir: "/tmp/foo"}
	p := &stubPlatformEngine{n: "test"}
	e := NewEngine("test", a, []Platform{p}, "", LangEnglish)
	e.handleCommand(p, &Message{
		SessionKey: "u1",
		ReplyCtx:   "r1",
		UserID:     "u1",
		Platform:   "test",
	}, "/resume "+validSID)

	got := strings.Join(p.getSent(), "\n")
	if !strings.Contains(got, validSID[:12]) {
		t.Fatalf("reply = %q, want success message with short sid", got)
	}
	if strings.Contains(got, "📎") {
		t.Fatalf("reply = %q, should NOT contain context preview when no history available", got)
	}
}

func TestCmdResume_ShortMessageShownInFull(t *testing.T) {
	msg := strings.Repeat("x", 400) // under 4000 threshold
	a := &stubLocatorAgentWithHistory{
		stubLocatorAgent: stubLocatorAgent{dir: "/tmp/foo", workDir: "/tmp/foo"},
		history: []HistoryEntry{
			{Role: "assistant", Content: msg, Timestamp: time.Now()},
		},
	}
	p := &stubPlatformEngine{n: "test"}
	e := NewEngine("test", a, []Platform{p}, "", LangEnglish)
	e.handleCommand(p, &Message{
		SessionKey: "u1",
		ReplyCtx:   "r1",
		UserID:     "u1",
		Platform:   "test",
	}, "/resume "+validSID)

	got := strings.Join(p.getSent(), "\n")
	if !strings.Contains(got, msg) {
		t.Fatalf("reply should contain full message when under 4000-char limit")
	}
}

func TestCmdResume_TruncatesLongLastMessage(t *testing.T) {
	longMsg := strings.Repeat("x", 5000) // over 4000 threshold
	a := &stubLocatorAgentWithHistory{
		stubLocatorAgent: stubLocatorAgent{dir: "/tmp/foo", workDir: "/tmp/foo"},
		history: []HistoryEntry{
			{Role: "assistant", Content: longMsg, Timestamp: time.Now()},
		},
	}
	p := &stubPlatformEngine{n: "test"}
	e := NewEngine("test", a, []Platform{p}, "", LangEnglish)
	e.handleCommand(p, &Message{
		SessionKey: "u1",
		ReplyCtx:   "r1",
		UserID:     "u1",
		Platform:   "test",
	}, "/resume "+validSID)

	got := strings.Join(p.getSent(), "\n")
	if strings.Contains(got, longMsg) {
		t.Fatalf("reply should contain truncated message, not full 5000-char message")
	}
	if !strings.Contains(got, "✂") {
		t.Fatalf("reply = %q, want head-tail truncation marker", got)
	}
}

func TestCmdResume_HistoryOnlyUserMessages_NoPreview(t *testing.T) {
	a := &stubLocatorAgentWithHistory{
		stubLocatorAgent: stubLocatorAgent{dir: "/tmp/foo", workDir: "/tmp/foo"},
		history: []HistoryEntry{
			{Role: "user", Content: "hello", Timestamp: time.Now()},
			{Role: "user", Content: "anyone there?", Timestamp: time.Now()},
		},
	}
	p := &stubPlatformEngine{n: "test"}
	e := NewEngine("test", a, []Platform{p}, "", LangEnglish)
	e.handleCommand(p, &Message{
		SessionKey: "u1",
		ReplyCtx:   "r1",
		UserID:     "u1",
		Platform:   "test",
	}, "/resume "+validSID)

	got := strings.Join(p.getSent(), "\n")
	if !strings.Contains(got, validSID[:12]) {
		t.Fatalf("reply = %q, want success message with short sid", got)
	}
	if strings.Contains(got, "📎") {
		t.Fatalf("reply = %q, should NOT contain context preview when no assistant messages", got)
	}
}

func TestCmdResume_EmptyAssistantMessage_NoPreview(t *testing.T) {
	a := &stubLocatorAgentWithHistory{
		stubLocatorAgent: stubLocatorAgent{dir: "/tmp/foo", workDir: "/tmp/foo"},
		history: []HistoryEntry{
			{Role: "assistant", Content: "", Timestamp: time.Now()},
		},
	}
	p := &stubPlatformEngine{n: "test"}
	e := NewEngine("test", a, []Platform{p}, "", LangEnglish)
	e.handleCommand(p, &Message{
		SessionKey: "u1",
		ReplyCtx:   "r1",
		UserID:     "u1",
		Platform:   "test",
	}, "/resume "+validSID)

	got := strings.Join(p.getSent(), "\n")
	if !strings.Contains(got, validSID[:12]) {
		t.Fatalf("reply = %q, want success message with short sid", got)
	}
	if strings.Contains(got, "📎") {
		t.Fatalf("reply = %q, should NOT contain context preview for empty assistant message", got)
	}
}
