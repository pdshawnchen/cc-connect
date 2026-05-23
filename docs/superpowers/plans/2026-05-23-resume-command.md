# `/resume` Command Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add cc-connect built-in `/resume <sessionId>` command that resolves the work directory of a Claude Code session by sessionId and switches the agent into it.

**Architecture:** Adds optional `SessionLocator` capability interface in `core`. claudecode implements it via `~/.claude/history.jsonl` grep + `~/.claude/projects/*/<sid>.jsonl` fallback. `/resume` command in `core/engine.go` does UUID validation → capability check → locate → optional `SetWorkDir` → reuse `cmdSwitch`'s tail logic to switch agent session.

**Tech Stack:** Go 1.21+, stdlib only (`bufio`, `bytes`, `encoding/json`, `os`, `path/filepath`, `regexp`, `errors`, `slog`).

**Spec reference:** `docs/superpowers/specs/2026-05-23-resume-command-design.md`.

---

## File Structure

| File | Status | Responsibility |
|---|---|---|
| `core/interfaces.go` | Modify | Add `SessionLocator` interface and `ErrSessionNotFound` sentinel |
| `core/cmd_resume.go` | Create | `Engine.cmdResume` + private helpers (`samePathLocal`, `applyResumeWorkDir`, `shortSID`, `uuidV4Re`) |
| `core/cmd_resume_test.go` | Create | Unit tests for `cmdResume` (9 cases) |
| `core/engine.go` | Modify | Register `/resume` in `builtinCommands` table + `handleCommand` switch |
| `core/i18n.go` | Modify | Add `MsgBuiltinCmdResume`, `MsgResumeUsage`, `MsgResumeUnsupported`, `MsgResumeNotFound`, `MsgResumeError`, `MsgResumeSuccess` (×5 langs); append `/resume` to `MsgHelp` body (×5 langs); append `/resume` entry to `helpCardGroups()` "session" group |
| `agent/claudecode/locate.go` | Create | `Agent.LocateSession` + `lookupInHistoryJSONL` + `lookupInProjectsDir` |
| `agent/claudecode/locate_test.go` | Create | Unit tests for `LocateSession` (6 cases) |
| `CHANGELOG.md` | Modify | Add one bullet under top |

---

## Task 1: Add `SessionLocator` interface and `ErrSessionNotFound` sentinel

**Files:**
- Modify: `core/interfaces.go` (insert after the `WorkDirSwitcher` block, currently lines 471–477)

- [ ] **Step 1: Write the failing test**

Create `core/interfaces_session_locator_test.go`:

```go
package core

import (
	"context"
	"errors"
	"testing"
)

type fakeLocator struct {
	dir string
	err error
}

func (f *fakeLocator) LocateSession(_ context.Context, _ string) (string, error) {
	return f.dir, f.err
}

func TestSessionLocator_InterfaceShape(t *testing.T) {
	var _ SessionLocator = (*fakeLocator)(nil)
}

func TestErrSessionNotFound_IsSentinel(t *testing.T) {
	wrapped := errors.New("wrap: " + ErrSessionNotFound.Error())
	if errors.Is(wrapped, ErrSessionNotFound) {
		t.Fatal("plain string wrap should not match sentinel via errors.Is")
	}
	wrapped2 := errors.Join(errors.New("foo"), ErrSessionNotFound)
	if !errors.Is(wrapped2, ErrSessionNotFound) {
		t.Fatal("errors.Join should preserve sentinel match")
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `cd ~/Desktop/GITHUB/cc-connect && go test ./core/ -run "SessionLocator|ErrSessionNotFound" -v`
Expected: FAIL with `undefined: SessionLocator` and `undefined: ErrSessionNotFound`.

- [ ] **Step 3: Add interface + sentinel**

Insert into `core/interfaces.go` immediately after the `WorkDirSwitcher` block (after line 477):

```go
// SessionLocator is an optional capability implemented by agents that can
// reverse-lookup an absolute work directory from a session ID. Used by the
// /resume command to switch into a session that may live under a different
// work directory than the one currently bound to the agent.
//
// Implementations should treat sessionID as opaque and return:
//   - ErrSessionNotFound when the ID is well-formed but unknown to the agent.
//   - any other error wrapped with the agent name as a prefix
//     (e.g. fmt.Errorf("claudecode: locate session: %w", err)).
type SessionLocator interface {
	LocateSession(ctx context.Context, sessionID string) (workDir string, err error)
}

// ErrSessionNotFound is returned by SessionLocator implementations when the
// session ID is not present in the agent's local cache.
var ErrSessionNotFound = errors.New("session not found")
```

`context` and `errors` are already imported at the top of `interfaces.go` (lines 3–6); no import edits needed.

- [ ] **Step 4: Run test to verify it passes**

Run: `cd ~/Desktop/GITHUB/cc-connect && go test ./core/ -run "SessionLocator|ErrSessionNotFound" -v`
Expected: PASS (2 tests).

- [ ] **Step 5: Run full core build & tests to make sure nothing else broke**

Run: `cd ~/Desktop/GITHUB/cc-connect && go build ./... && go test ./core/ -count=1`
Expected: PASS (all existing tests still green).

- [ ] **Step 6: Commit**

```bash
cd ~/Desktop/GITHUB/cc-connect
git add core/interfaces.go core/interfaces_session_locator_test.go
git commit -m "feat(core): add SessionLocator interface and ErrSessionNotFound

Optional capability for agents that can reverse-lookup the work
directory of a sessionId. Used by the upcoming /resume command."
```

---

## Task 2: Add i18n keys for `/resume` (5 new MsgKeys × 5 languages)

**Files:**
- Modify: `core/i18n.go`

- [ ] **Step 1: Append `MsgKey` declarations**

In `core/i18n.go`, locate the `MsgBuiltinCmd*` block ending at line 556 (`MsgBuiltinCmdPs MsgKey = "ps"`). Insert immediately after it (still within the same `const` group):

```go
	MsgBuiltinCmdResume MsgKey = "resume"

	MsgResumeUsage       MsgKey = "resume_usage"
	MsgResumeUnsupported MsgKey = "resume_unsupported"
	MsgResumeNotFound    MsgKey = "resume_not_found"
	MsgResumeError       MsgKey = "resume_error"
	MsgResumeSuccess     MsgKey = "resume_success"
```

- [ ] **Step 2: Append translations for new keys**

In `core/i18n.go`, find the `MsgBuiltinCmdCron:` translation block (at line 3435 in the messages map). Pick any existing `MsgBuiltinCmd*` block as the location anchor and add **after the closing `}`** of that block:

```go
	MsgBuiltinCmdResume: {
		LangEnglish:            "Resume a session by full UUID across work dirs, arg: <session-id>",
		LangChinese:            "按完整 UUID 跨目录恢复会话，参数: <session-id>",
		LangTraditionalChinese: "按完整 UUID 跨目錄恢復會話，參數: <session-id>",
		LangJapanese:           "完全な UUID でディレクトリを跨いでセッションを復元、引数: <session-id>",
		LangSpanish:            "Reanudar sesión por UUID completo entre directorios, arg: <session-id>",
	},
	MsgResumeUsage: {
		LangEnglish:            "Usage: /resume <session-id>  (full UUID required)",
		LangChinese:            "用法: /resume <session-id>  (须完整 UUID)",
		LangTraditionalChinese: "用法: /resume <session-id>  (須完整 UUID)",
		LangJapanese:           "使い方: /resume <session-id>  (完全な UUID が必要)",
		LangSpanish:            "Uso: /resume <session-id>  (UUID completo requerido)",
	},
	MsgResumeUnsupported: {
		LangEnglish:            "/resume not supported by current agent: %s",
		LangChinese:            "/resume 当前 agent 不支持: %s",
		LangTraditionalChinese: "/resume 當前 agent 不支援: %s",
		LangJapanese:           "/resume は現在の agent ではサポートされていません: %s",
		LangSpanish:            "/resume no soportado por el agent actual: %s",
	},
	MsgResumeNotFound: {
		LangEnglish:            "Session not found: %s",
		LangChinese:            "未找到 session: %s",
		LangTraditionalChinese: "未找到 session: %s",
		LangJapanese:           "セッションが見つかりません: %s",
		LangSpanish:            "Sesión no encontrada: %s",
	},
	MsgResumeError: {
		LangEnglish:            "Resume failed: %v",
		LangChinese:            "恢复会话失败: %v",
		LangTraditionalChinese: "恢復會話失敗: %v",
		LangJapanese:           "セッションの復元に失敗: %v",
		LangSpanish:            "Error al reanudar: %v",
	},
	MsgResumeSuccess: {
		LangEnglish:            "Resumed session %s in %s",
		LangChinese:            "已恢复会话 %s（目录 %s）",
		LangTraditionalChinese: "已恢復會話 %s（目錄 %s）",
		LangJapanese:           "セッション %s を復元（ディレクトリ %s）",
		LangSpanish:            "Sesión %s reanudada en %s",
	},
```

- [ ] **Step 3: Run build to confirm i18n table compiles**

Run: `cd ~/Desktop/GITHUB/cc-connect && go build ./core/...`
Expected: PASS.

- [ ] **Step 4: Run i18n test to verify translation completeness if such test exists**

Run: `cd ~/Desktop/GITHUB/cc-connect && go test ./core/ -run TestI18n -v -count=1`
Expected: PASS (if `core/i18n_test.go` validates "every key has all langs", new keys must satisfy this).

- [ ] **Step 5: Commit**

```bash
cd ~/Desktop/GITHUB/cc-connect
git add core/i18n.go
git commit -m "feat(core): add i18n keys for /resume command

5 user-facing keys + 1 builtin-cmd label key, all five languages."
```

---

## Task 3: Append `/resume` to fallback help text (`MsgHelp`, 5 languages)

**Files:**
- Modify: `core/i18n.go` lines 942–~1280 (the `MsgHelp` block has 5 language entries; each is a multi-line concatenated string)

The `MsgHelp` block is one giant `+`-concatenated string per language. We need to insert one new line in each language right after the `/switch` entry and before `/delete`.

- [ ] **Step 1: Add to English `MsgHelp`**

In the English block (starting at line 943), find the line:
```go
"/switch <number>\n  Resume a session by its list number\n\n" +
```
Insert immediately after it:
```go
"/resume <session-id>\n  Resume a session by full UUID (cross work-dir)\n\n" +
```

- [ ] **Step 2: Add to Chinese `MsgHelp`**

In the Chinese block (`LangChinese:` after the English one), find:
```go
"/switch <序号>\n  按列表序号切换会话\n\n" +
```
Insert immediately after:
```go
"/resume <session-id>\n  按完整 UUID 跨目录恢复会话\n\n" +
```

- [ ] **Step 3: Add to Traditional Chinese `MsgHelp`**

In the Traditional Chinese block, find:
```go
"/switch <序號>\n  按列表序號切換會話\n\n" +
```
Insert immediately after:
```go
"/resume <session-id>\n  按完整 UUID 跨目錄恢復會話\n\n" +
```

- [ ] **Step 4: Add to Japanese `MsgHelp`**

In the Japanese block, find the `/switch` line (it includes "リスト番号" / "切り替え"). Insert immediately after:
```go
"/resume <session-id>\n  完全な UUID でディレクトリを跨いでセッションを復元\n\n" +
```

- [ ] **Step 5: Add to Spanish `MsgHelp`**

In the Spanish block, find the `/switch` line (it mentions "número" and "Reanudar sesión por su número"). Insert immediately after:
```go
"/resume <session-id>\n  Reanudar sesión por UUID completo (entre directorios)\n\n" +
```

- [ ] **Step 6: Verify build**

Run: `cd ~/Desktop/GITHUB/cc-connect && go build ./core/...`
Expected: PASS.

- [ ] **Step 7: Commit**

```bash
cd ~/Desktop/GITHUB/cc-connect
git add core/i18n.go
git commit -m "feat(core): list /resume in fallback help text"
```

---

## Task 4: Add `/resume` to help-card session group

**Files:**
- Modify: `core/engine.go` near line 7257 inside `helpCardGroups()`

- [ ] **Step 1: Append entry**

In `core/engine.go`, locate the `session` group inside `helpCardGroups()` (line 7256–7267). Find this list:

```go
items: []helpCardItem{
	{command: "/new", action: "act:/new"},
	{command: "/list", action: "nav:/list"},
	{command: "/current", action: "nav:/current"},
	{command: "/switch", action: "nav:/list"},
	{command: "/search", action: "cmd:/search"},
	{command: "/history", action: "nav:/history"},
	{command: "/delete", action: "cmd:/delete"},
	{command: "/name", action: "cmd:/name"},
},
```

Replace with:

```go
items: []helpCardItem{
	{command: "/new", action: "act:/new"},
	{command: "/list", action: "nav:/list"},
	{command: "/current", action: "nav:/current"},
	{command: "/switch", action: "nav:/list"},
	{command: "/resume", action: "cmd:/resume"},
	{command: "/search", action: "cmd:/search"},
	{command: "/history", action: "nav:/history"},
	{command: "/delete", action: "cmd:/delete"},
	{command: "/name", action: "cmd:/name"},
},
```

- [ ] **Step 2: Build**

Run: `cd ~/Desktop/GITHUB/cc-connect && go build ./core/...`
Expected: PASS.

- [ ] **Step 3: Commit**

```bash
cd ~/Desktop/GITHUB/cc-connect
git add core/engine.go
git commit -m "feat(core): add /resume to help card session group"
```

---

## Task 5: Implement `cmdResume` (TDD)

**Files:**
- Create: `core/cmd_resume.go`
- Create: `core/cmd_resume_test.go`

### 5.1 Write the failing tests first

- [ ] **Step 1: Add a `stubLocator` test helper + first failing test**

Create `core/cmd_resume_test.go`:

```go
package core

import (
	"context"
	"errors"
	"strings"
	"testing"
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
```

- [ ] **Step 2: Run tests to verify they all fail**

Run: `cd ~/Desktop/GITHUB/cc-connect && go test ./core/ -run TestCmdResume -v -count=1`
Expected: COMPILE ERROR — `cmdResume`, `MsgResume*` keys not yet referenced from any switch. Compile must fail because the `/resume` command isn't routed yet (handleCommand will go to default branch → "unknown command" or similar reply, NOT the expected error keys).

If compile passes but tests fail: that's still acceptable as the RED step. Note for next steps which tests fail and how. The aim is **all 9 should be red**.

### 5.2 Write the implementation

- [ ] **Step 3: Create `core/cmd_resume.go`**

```go
package core

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
)

// uuidV4Re matches the canonical 8-4-4-4-12 hex UUID format used by Claude
// Code session IDs. /resume requires the full ID per spec — no prefix matching.
var uuidV4Re = regexp.MustCompile(
	`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`,
)

func shortSID(sid string) string {
	if len(sid) > 12 {
		return sid[:12]
	}
	return sid
}

// samePathLocal compares two filesystem paths for equality after Abs+Clean.
// Linux is case-sensitive; macOS / Windows fold case (HFS+ / APFS / NTFS
// default to case-insensitive on volumes most users have).
func samePathLocal(a, b string) bool {
	pa, err := filepath.Abs(a)
	if err != nil {
		pa = a
	}
	pb, err := filepath.Abs(b)
	if err != nil {
		pb = b
	}
	pa = filepath.Clean(pa)
	pb = filepath.Clean(pb)
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		return strings.EqualFold(pa, pb)
	}
	return pa == pb
}

func (e *Engine) cmdResume(p Platform, msg *Message, args []string) {
	// 1. arg validation
	if len(args) != 1 || !uuidV4Re.MatchString(strings.TrimSpace(args[0])) {
		e.reply(p, msg.ReplyCtx, e.i18n.T(MsgResumeUsage))
		return
	}
	sid := strings.TrimSpace(args[0])

	// 2. resolve agent + sessions context (mirrors /switch)
	agent, sessions, interactiveKey, err := e.commandContext(p, msg)
	if err != nil {
		e.reply(p, msg.ReplyCtx, e.i18n.Tf(MsgWsResolutionError, err))
		return
	}

	// 3. capability check — current agent must implement SessionLocator
	locator, ok := agent.(SessionLocator)
	if !ok {
		slog.Info("audit: resume_unsupported",
			"user_id", msg.UserID, "platform", msg.Platform,
			"project", e.name, "agent", agent.Name())
		e.reply(p, msg.ReplyCtx, e.i18n.Tf(MsgResumeUnsupported, agent.Name()))
		return
	}

	// 4. locate target work dir
	targetDir, err := locator.LocateSession(e.ctx, sid)
	switch {
	case errors.Is(err, ErrSessionNotFound):
		slog.Info("audit: resume_not_found",
			"user_id", msg.UserID, "platform", msg.Platform,
			"project", e.name, "sid", sid)
		e.reply(p, msg.ReplyCtx, fmt.Sprintf(e.i18n.T(MsgResumeNotFound), shortSID(sid)))
		return
	case err != nil:
		slog.Warn("audit: resume_locate_error",
			"user_id", msg.UserID, "platform", msg.Platform,
			"project", e.name, "sid", sid, "error", err)
		e.reply(p, msg.ReplyCtx, e.i18n.Tf(MsgResumeError, err))
		return
	}

	// 5. compare with current work dir; switch if different
	currentDir := e.commandWorkDir(agent, msg)
	crossDir := !samePathLocal(currentDir, targetDir)
	if crossDir {
		if err := e.applyResumeWorkDir(agent, targetDir); err != nil {
			slog.Warn("audit: resume_locate_error",
				"user_id", msg.UserID, "platform", msg.Platform,
				"project", e.name, "sid", sid, "error", err)
			e.reply(p, msg.ReplyCtx, e.i18n.Tf(MsgResumeError, err))
			return
		}
	}

	// 6. switch agent session — mirror cmdSwitch's tail logic
	e.cleanupInteractiveState(interactiveKey)
	session := sessions.SwitchToAgentSession(msg.SessionKey, sid, agent.Name(), "")
	session.ClearHistory()

	// 7. audit + reply
	slog.Info("audit: resume_executed",
		"user_id", msg.UserID, "platform", msg.Platform,
		"project", e.name, "sid", sid, "cross_dir", crossDir, "target_dir", targetDir)
	e.reply(p, msg.ReplyCtx,
		e.i18n.Tf(MsgResumeSuccess, shortSID(sid), targetDir))
}

// applyResumeWorkDir applies a work-directory switch as part of /resume.
// Same two side effects as dirApply's success path:
//
//	switcher.SetWorkDir(dir)
//	e.projectState.SetWorkDirOverride(dir)
//
// Returns an error if the agent does not implement WorkDirSwitcher.
func (e *Engine) applyResumeWorkDir(agent Agent, dir string) error {
	switcher, ok := agent.(WorkDirSwitcher)
	if !ok {
		return fmt.Errorf("agent %q does not support work-dir switching", agent.Name())
	}
	switcher.SetWorkDir(dir)
	if e.projectState != nil {
		e.projectState.SetWorkDirOverride(dir)
	}
	return nil
}
```

- [ ] **Step 4: Register `/resume` in `builtinCommands` table**

In `core/engine.go`, locate the `builtinCommands` slice (starts at line 4651). Find:

```go
{[]string{"switch"}, "switch"},
```

Insert immediately after:

```go
{[]string{"resume"}, "resume"},
```

- [ ] **Step 5: Register `/resume` case in `handleCommand`'s switch**

In `core/engine.go` (`handleCommand` body, switch at line 4821), find:

```go
case "switch":
	e.cmdSwitch(p, msg, args)
```

Insert immediately after:

```go
case "resume":
	e.cmdResume(p, msg, args)
```

- [ ] **Step 6: Run tests to verify they all pass**

Run: `cd ~/Desktop/GITHUB/cc-connect && go test ./core/ -run TestCmdResume -v -count=1`
Expected: PASS, all 9 cases.

- [ ] **Step 7: Run full core test suite**

Run: `cd ~/Desktop/GITHUB/cc-connect && go test ./core/ -count=1`
Expected: PASS — no regressions.

- [ ] **Step 8: Commit**

```bash
cd ~/Desktop/GITHUB/cc-connect
git add core/cmd_resume.go core/cmd_resume_test.go core/engine.go
git commit -m "feat(core): add /resume builtin command

Validates a full UUID, calls SessionLocator on the current agent,
optionally switches work dir, then mirrors /switch's session-swap path.
Falls back to MsgResumeUnsupported / MsgResumeNotFound / MsgResumeError
with audit logs at every branch."
```

---

## Task 6: Implement `LocateSession` for claudecode (TDD)

**Files:**
- Create: `agent/claudecode/locate.go`
- Create: `agent/claudecode/locate_test.go`

### 6.1 Write the failing tests first

- [ ] **Step 1: Create `agent/claudecode/locate_test.go`**

```go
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
```

- [ ] **Step 2: Run tests to verify all 6 fail**

Run: `cd ~/Desktop/GITHUB/cc-connect && go test ./agent/claudecode/ -run TestLocateSession -v -count=1`
Expected: COMPILE ERROR — `(*Agent).LocateSession` does not exist yet.

### 6.2 Write the implementation

- [ ] **Step 3: Create `agent/claudecode/locate.go`**

```go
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
			return entry.Cwd, true
		}
	}
	return "", false
}
```

- [ ] **Step 4: Run tests to verify all 6 pass**

Run: `cd ~/Desktop/GITHUB/cc-connect && go test ./agent/claudecode/ -run TestLocateSession -v -count=1`
Expected: PASS, 6 cases.

- [ ] **Step 5: Run full claudecode test suite**

Run: `cd ~/Desktop/GITHUB/cc-connect && go test ./agent/claudecode/ -count=1`
Expected: PASS, no regressions.

- [ ] **Step 6: Commit**

```bash
cd ~/Desktop/GITHUB/cc-connect
git add agent/claudecode/locate.go agent/claudecode/locate_test.go
git commit -m "feat(claudecode): implement LocateSession via history.jsonl + projects fallback

Implements core.SessionLocator. Fast path scans ~/.claude/history.jsonl
with bytes.Contains, only JSON-parsing candidate lines. Falls back to
~/.claude/projects/*/<sid>.jsonl, reading the first non-empty cwd field
within the first 32 lines. Returns core.ErrSessionNotFound if neither
path resolves the ID."
```

---

## Task 7: End-to-end build, race, full test sweep

- [ ] **Step 1: Full build**

Run: `cd ~/Desktop/GITHUB/cc-connect && go build ./...`
Expected: PASS.

- [ ] **Step 2: Full test suite**

Run: `cd ~/Desktop/GITHUB/cc-connect && go test ./... -count=1`
Expected: PASS.

- [ ] **Step 3: Race detector**

Run: `cd ~/Desktop/GITHUB/cc-connect && go test -race ./...`
Expected: PASS.

- [ ] **Step 4: Lint check (optional, but project has `.golangci.yml`)**

Run: `cd ~/Desktop/GITHUB/cc-connect && go vet ./...`
Expected: PASS.

If golangci-lint is available locally:
Run: `cd ~/Desktop/GITHUB/cc-connect && golangci-lint run ./core/... ./agent/claudecode/...`
Expected: PASS or only warnings unrelated to this work.

- [ ] **Step 5: Verify no agent name leaked into core**

Run: `cd ~/Desktop/GITHUB/cc-connect && grep -nE 'claudecode|"claude"' core/cmd_resume.go core/interfaces.go`
Expected: NO MATCHES (core must stay agent-agnostic per CLAUDE.md §1).

If matches appear, fix before proceeding.

---

## Task 8: Update CHANGELOG and README

**Files:**
- Modify: `CHANGELOG.md`
- Modify: `README.md` (English command list, if such a list exists)
- Modify: `README.zh-CN.md` (Chinese command list, if such a list exists)

- [ ] **Step 1: Add CHANGELOG entry**

Open `CHANGELOG.md` and find the topmost "Unreleased" / next-version section header. Add this bullet under the most appropriate sub-heading (commonly "Added" or "Features"):

```
- feat: `/resume <session-id>` command for cross-workdir session resume (claudecode only in v1)
```

If no "Unreleased" section exists, add one above the most recent dated section, with this bullet under "Added".

- [ ] **Step 2: Update README command list (if present)**

Open `README.md` and search for a slash-command reference list (typical phrases: "Available commands", "Built-in commands", "Slash commands"). If found, insert next to `/switch`:

```
/resume <session-id>  Resume a session by full UUID across work directories
```

If `README.md` has no such list (commands are documented elsewhere), skip silently.

Repeat for `README.zh-CN.md` with Chinese:

```
/resume <session-id>  按完整 UUID 跨目录恢复会话
```

- [ ] **Step 3: Commit docs**

```bash
cd ~/Desktop/GITHUB/cc-connect
git add CHANGELOG.md README.md README.zh-CN.md
git commit -m "docs: announce /resume command in changelog and READMEs"
```

(If only CHANGELOG.md changed, that's fine — `git add` just the changed files.)

---

## Task 9: Manual smoke test (optional but recommended)

**Prerequisites:** A working cc-connect dev setup with Feishu/Telegram/etc. bound to a Claude Code agent and at least one real `~/.claude/history.jsonl` entry.

- [ ] **Step 1: Build a local binary**

Run: `cd ~/Desktop/GITHUB/cc-connect && make build AGENTS=claudecode PLATFORMS_INCLUDE=feishu,telegram`
(Adjust to whatever you usually use.)

- [ ] **Step 2: Run manual cases from spec §6.1**

| # | Input                                                          | Expect                                |
|---|----------------------------------------------------------------|---------------------------------------|
| 1 | `/resume`                                                      | Usage hint                            |
| 2 | `/resume not-a-uuid`                                           | Usage hint                            |
| 3 | `/resume 11111111-2222-3333-4444-555555555555`                 | "Session not found"                   |
| 4 | `/resume <real sid in current workdir>`                        | Switch session, no workdir change    |
| 5 | `/resume <real sid in another workdir>`                        | Workdir + session both switch         |
| 6 | Same as 5, but delete the relevant history.jsonl line first    | Falls back to projects/*; still works |
| 7 | Switch agent to codex (or any non-claudecode), `/resume <sid>` | "not supported by current agent"     |

- [ ] **Step 3: Inspect logs**

Verify each scenario produced an `audit: resume_*` line with the expected fields.

- [ ] **Step 4: No commit needed for smoke test** — just confirm before opening PR.

---

## Self-Review Notes

- **Spec coverage**: every numbered subsection of `2026-05-23-resume-command-design.md` (§1 scope through §6 acceptance) maps to at least one Task in this plan.
  - §1 scope → Tasks 1, 5, 6 (interface, command, locator)
  - §2 interfaces & layout → Tasks 1, 2, 5, 6
  - §3 LocateSession internals → Task 6
  - §4 cmdResume internals → Task 5
  - §5 errors / concurrency / audit → Task 5 (audit slogs in code), Task 7 (race test)
  - §6 acceptance → Tasks 7 (automated), 8 (docs), 9 (manual)
- **Type / signature consistency**: `cmdResume`, `LocateSession`, `applyResumeWorkDir`, `lookupInHistoryJSONL`, `lookupInProjectsDir`, `readCwdFromJSONL`, `samePathLocal`, `shortSID`, `uuidV4Re` — names and signatures are stable across all tasks. Test stubs (`stubLocatorAgent`, `stubLocatorAgent_NoSwitcher`) match the real interfaces.
- **No placeholders**: every code step shows runnable code; every command step shows the exact `go test` / `go build` invocation and the directory.
- **TDD ordering**: Tasks 5 and 6 each write a failing test, observe RED, then implement, then GREEN, then commit. Tasks 1, 2, 3, 4, 7, 8, 9 are non-TDD because they are mechanical wiring / docs / verification (consistent with project's existing patterns where pure registration code rarely has dedicated tests beyond the integration coverage in Tasks 5–6).
