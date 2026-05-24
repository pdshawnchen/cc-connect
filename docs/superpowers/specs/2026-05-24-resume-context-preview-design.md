# Resume Context Preview Design

## Problem

When `/resume` succeeds, the user receives only a bare confirmation (`Resumed session abc123 in /path`). They have no way to recall what the session was about without manually sending `/history` — an extra step that breaks flow.

## Solution

After a successful resume, fetch the last assistant message from the session history via the existing `HistoryProvider` interface and include it in the reply. No new interfaces, no new Session fields.

## Design

### 1. Fetch last assistant message in cmdResume

After step 6 (`SwitchToAgentSession`) and before step 7 (reply), query `HistoryProvider`:

```go
var lastMsg string
if hp, ok := agent.(HistoryProvider); ok {
    if entries, err := hp.GetSessionHistory(e.ctx, sid, 10); err == nil {
        for i := len(entries) - 1; i >= 0; i-- {
            if entries[i].Role == "assistant" {
                lastMsg = entries[i].Content
                break
            }
        }
    }
}
```

- Request up to 10 entries (covers most multi-turn endings), scan backwards for the last `assistant` role.
- If `HistoryProvider` is not implemented or returns an error, `lastMsg` stays empty — no impact on existing behavior.

### 2. Truncation

If `lastMsg` exceeds 300 characters (rune count), truncate to 300 + "…".

### 3. Reply format

When `lastMsg` is non-empty, append a context preview after the success message:

```
✅ Resumed session abc123def456 in /path/to/project

📎 Last reply:
> Truncated or full last assistant message…
```

When `lastMsg` is empty, the existing `MsgResumeSuccess` format is used unchanged.

### 4. i18n keys

New key `MsgResumeLastReply` with value:

| Lang | Translation |
|------|-------------|
| EN | `📎 Last reply:\n> %s` |
| ZH | `📎 最近回复：\n> %s` |
| ZH-TW | `📎 最近回覆：\n> %s` |
| JA | `📎 最新の返信：\n> %s` |
| ES | `📎 Última respuesta:\n> %s` |

Update `MsgResumeSuccess` format to include `\n\n` + the last-reply block when present, or keep original when absent. Implementation: build the reply string conditionally in `cmdResume` rather than encoding the conditional into the i18n template.

### 5. Why no Session.Source field

Resumed sessions are functionally identical to regular sessions — they have an AgentSessionID, accept messages, and work with /list and /switch. Adding a source field would increase serialization complexity without enabling any different behavior. The visual marker in /list was considered and rejected: it adds noise without actionable meaning.

## Files Changed

| File | Change |
|------|--------|
| `core/cmd_resume.go` | Query HistoryProvider; append last assistant message to reply |
| `core/i18n.go` | Add `MsgResumeLastReply` key + translations in all 5 languages |

## No changes needed

- `core/session.go` — no new fields
- `core/engine.go` — `/list` and `/switch` already handle resume sessions correctly via `SwitchToAgentSession`
- `core/interfaces.go` — `HistoryProvider` already exists

## Edge cases

| Case | Behavior |
|------|----------|
| Agent doesn't implement HistoryProvider | Reply with success message only, no context preview |
| GetSessionHistory returns error | Same as above — log warning, continue |
| No assistant messages in last 10 entries | Same as above |
| Last assistant message is empty string | Same as above |
| Last assistant message > 300 chars | Truncate to 300 + "…" |
