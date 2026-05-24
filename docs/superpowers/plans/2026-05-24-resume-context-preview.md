# Resume Context Preview Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** After `/resume` succeeds, show the last assistant message so the user can pick up context immediately.

**Architecture:** Extend `cmdResume` to query the existing `HistoryProvider` interface for the last assistant message, then append it to the success reply. Add one new i18n key. No new interfaces, no Session field changes.

**Tech Stack:** Go, existing core/i18n system, existing HistoryProvider interface

---

### Task 1: Add MsgResumeLastReply i18n key

**Files:**
- Modify: `core/i18n.go:563` (constant definition block)
- Modify: `core/i18n.go:3489` (translation block after MsgResumeSuccess)

- [ ] **Step 1: Add the MsgKey constant**

In `core/i18n.go`, after line 563 (`MsgResumeSuccess`), add:

```go
MsgResumeLastReply MsgKey = "resume_last_reply"
```

- [ ] **Step 2: Add translations for all 5 languages**

In `core/i18n.go`, after the `MsgResumeSuccess` block (line 3495), add:

```go
MsgResumeLastReply: {
    LangEnglish:            "📎 Last reply:\n> %s",
    LangChinese:            "📎 最近回复：\n> %s",
    LangTraditionalChinese: "📎 最近回覆：\n> %s",
    LangJapanese:           "📎 最新の返信：\n> %s",
    LangSpanish:            "📎 Última respuesta:\n> %s",
},
```

- [ ] **Step 3: Run tests to verify i18n loads correctly**

Run: `go test ./core/ -run TestI18n -v`
Expected: PASS (existing i18n tests should still pass; new key is valid)

- [ ] **Step 4: Commit**

```bash
git add core/i18n.go
git commit -m "feat(i18n): add MsgResumeLastReply key for context preview"
```

---

### Task 2: Write failing test for resume context preview

**Files:**
- Modify: `core/cmd_resume_test.go`

- [ ] **Step 1: Define stubLocatorAgentWithHistory that implements SessionLocator + WorkDirSwitcher + HistoryProvider**

At the top of `core/cmd_resume_test.go` (after the existing stub types), add:

```go
// stubLocatorAgentWithHistory extends stubLocatorAgent with HistoryProvider.
type stubLocatorAgentWithHistory struct {
	stubLocatorAgent
	history []HistoryEntry
	histErr error
}

func (a *stubLocatorAgentWithHistory) GetSessionHistory(_ context.Context, _ string, _ int) ([]HistoryEntry, error) {
	return a.history, a.histErr
}
```

- [ ] **Step 2: Write test — resume shows last assistant message**

Add test function:

```go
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
```

Note: needs `"time"` added to imports.

- [ ] **Step 3: Write test — resume without HistoryProvider still works**

```go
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
```

- [ ] **Step 4: Write test — long message gets truncated**

```go
func TestCmdResume_TruncatesLongLastMessage(t *testing.T) {
	longMsg := strings.Repeat("x", 400)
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
		t.Fatalf("reply should contain truncated message, not full 400-char message")
	}
	if !strings.Contains(got, "…") {
		t.Fatalf("reply = %q, want truncation indicator", got)
	}
}
```

Note: needs `"strings"` and `"time"` imports (already present in the file).

- [ ] **Step 5: Run tests to verify they fail**

Run: `go test ./core/ -run "TestCmdResume_ShowsLastAssistantMessage|TestCmdResume_NoHistoryProvider_StillSucceeds|TestCmdResume_TruncatesLongLastMessage" -v`
Expected: `TestCmdResume_ShowsLastAssistantMessage` FAILS (no context preview in reply yet). `TestCmdResume_NoHistoryProvider_StillSucceeds` may PASS (existing behavior). `TestCmdResume_TruncatesLongLastMessage` FAILS.

- [ ] **Step 6: Commit**

```bash
git add core/cmd_resume_test.go
git commit -m "test(resume): add failing tests for context preview feature"
```

---

### Task 3: Implement context preview in cmdResume

**Files:**
- Modify: `core/cmd_resume.go:101-111` (between SwitchToAgentSession and reply)

- [ ] **Step 1: Add the HistoryProvider query and truncation logic**

In `core/cmd_resume.go`, replace the section from line 101 to line 111 (from `// 6. switch agent session` through the reply call) with:

```go
	// 6. switch agent session — mirror cmdSwitch's tail logic
	e.cleanupInteractiveState(interactiveKey)
	session := sessions.SwitchToAgentSession(msg.SessionKey, sid, agent.Name(), "")
	session.ClearHistory()

	// 7. fetch last assistant message for context preview
	var lastMsg string
	if hp, ok := agent.(HistoryProvider); ok {
		if entries, err := hp.GetSessionHistory(e.ctx, sid, 10); err == nil {
			for i := len(entries) - 1; i >= 0; i-- {
				if entries[i].Role == "assistant" {
					lastMsg = entries[i].Content
					break
				}
			}
		} else {
			slog.Warn("audit: resume_history_error",
				"user_id", msg.UserID, "platform", msg.Platform,
				"project", e.name, "sid", sid, "error", err)
		}
	}

	if lastMsg != "" {
		if len([]rune(lastMsg)) > 300 {
			lastMsg = string([]rune(lastMsg)[:300]) + "…"
		}
	}

	// 8. audit + reply
	slog.Info("audit: resume_executed",
		"user_id", msg.UserID, "platform", msg.Platform,
		"project", e.name, "sid", sid, "cross_dir", crossDir, "target_dir", targetDir)

	replyText := e.i18n.Tf(MsgResumeSuccess, shortSID(sid), targetDir)
	if lastMsg != "" {
		replyText += "\n\n" + e.i18n.Tf(MsgResumeLastReply, lastMsg)
	}
	e.reply(p, msg.ReplyCtx, replyText)
```

- [ ] **Step 2: Run all resume tests to verify they pass**

Run: `go test ./core/ -run TestCmdResume -v`
Expected: ALL PASS, including the 3 new tests.

- [ ] **Step 3: Run the full core test suite**

Run: `go test ./core/ -v -count=1`
Expected: ALL PASS.

- [ ] **Step 4: Commit**

```bash
git add core/cmd_resume.go
git commit -m "feat(resume): show last assistant message after successful resume"
```

---

### Task 4: Verify full build and existing tests

**Files:** None (verification only)

- [ ] **Step 1: Run the complete test suite**

Run: `go test ./...`
Expected: ALL PASS.

- [ ] **Step 2: Verify the build**

Run: `go build ./...`
Expected: success (no compilation errors)

- [ ] **Step 3: Run race detector on core package**

Run: `go test -race ./core/ -run TestCmdResume -v`
Expected: ALL PASS, no race conditions detected.
