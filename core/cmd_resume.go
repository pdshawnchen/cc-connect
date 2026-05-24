package core

import (
	"errors"
	"fmt"
	"log/slog"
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

// samePathLocal compares two filesystem paths for equality after normalization
// (Clean + EvalSymlinks via normalizeWorkspacePath, with graceful fallback when
// the path doesn't exist). Linux is case-sensitive; macOS / Windows fold case
// (HFS+ / APFS / NTFS default to case-insensitive on volumes most users have).
func samePathLocal(a, b string) bool {
	pa := normalizeWorkspacePath(a)
	pb := normalizeWorkspacePath(b)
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
		e.reply(p, msg.ReplyCtx, e.i18n.Tf(MsgResumeNotFound, shortSID(sid)))
		return
	case err != nil:
		slog.Warn("audit: resume_locate_error",
			"user_id", msg.UserID, "platform", msg.Platform,
			"project", e.name, "sid", sid, "error", err)
		e.reply(p, msg.ReplyCtx, e.i18n.Tf(MsgResumeError, err))
		return
	}

	if strings.TrimSpace(targetDir) == "" {
		slog.Info("audit: resume_not_found",
			"user_id", msg.UserID, "platform", msg.Platform,
			"project", e.name, "sid", sid, "reason", "empty_dir")
		e.reply(p, msg.ReplyCtx, e.i18n.Tf(MsgResumeNotFound, shortSID(sid)))
		return
	}

	// 5. compare with current work dir; switch if different
	currentDir := e.commandWorkDir(agent, msg)
	crossDir := !samePathLocal(currentDir, targetDir)
	if crossDir {
		if err := e.applyResumeWorkDir(agent, interactiveKey, targetDir); err != nil {
			slog.Warn("audit: resume_workdir_error",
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

	// 8. audit + reply
	slog.Info("audit: resume_executed",
		"user_id", msg.UserID, "platform", msg.Platform,
		"project", e.name, "sid", sid, "cross_dir", crossDir, "target_dir", targetDir)

	replyText := e.i18n.Tf(MsgResumeSuccess, shortSID(sid), targetDir)
	if lastMsg != "" {
		prefix := "\n\n" + e.i18n.T(MsgResumeLastReplyHeader) + "\n"
		overhead := len([]rune(replyText)) + len([]rune(prefix))
		lastMsg = truncateHeadTail(lastMsg, resumePreviewMaxLen-overhead)
		replyText += prefix + lastMsg
	}
	e.reply(p, msg.ReplyCtx, replyText)
}

// resumePreviewMaxLen is the maximum rune count for the last-reply preview.
// Below this limit the full message is shown; above it the head and tail are
// kept with a truncation marker inserted in the middle.
const resumePreviewMaxLen = 4000

// truncateHeadTail returns s unchanged when its rune count ≤ maxLen.
// Otherwise it keeps a head and tail portion, inserting a truncation marker
// between them so the total output stays within maxLen runes.
func truncateHeadTail(s string, maxLen int) string {
	runes := []rune(s)
	if len(runes) <= maxLen {
		return s
	}
	sep := "\n── ✂ ──\n"
	sepRunes := []rune(sep)
	available := maxLen - len(sepRunes)
	headLen := available / 2
	tailLen := available - headLen
	return string(runes[:headLen]) + sep + string(runes[len(runes)-tailLen:])
}

// applyResumeWorkDir applies a work-directory switch as part of /resume.
// Mirrors dirApply's success-path side effects (multi-workspace aware):
//
//	if !multiWorkspace: switcher.SetWorkDir(dir)
//	projectState.SetWorkspaceDirOverride(interactiveKey, dir) | SetWorkDirOverride(dir)
//	projectState.Save()
//
// Returns an error if the agent does not implement WorkDirSwitcher.
func (e *Engine) applyResumeWorkDir(agent Agent, interactiveKey, dir string) error {
	switcher, ok := agent.(WorkDirSwitcher)
	if !ok {
		return fmt.Errorf("agent %q does not support work-dir switching", agent.Name())
	}
	if !e.multiWorkspace {
		switcher.SetWorkDir(dir)
	}
	if e.projectState != nil {
		if e.multiWorkspace {
			e.projectState.SetWorkspaceDirOverride(interactiveKey, dir)
		} else {
			e.projectState.SetWorkDirOverride(dir)
		}
		e.projectState.Save()
	}
	return nil
}
