# `/resume` 命令设计

- 状态：草案（待用户审阅）
- 日期：2026-05-23
- 分支：`feature/resume-command`

## 1. 范围与目标

`/resume <sessionId>` 是 cc-connect 的新内置命令，与 `/list`、`/switch`、`/dir` 同级。

**输入**：完整 UUID 形态的 sessionId（一个 arg，必填，严格校验）。

**行为**：

1. 委托当前 agent 的 `SessionLocator.LocateSession(sid)` 反查 sid 所属 workDir。
2. 若该 workDir 与当前 workDir 不同，调 `WorkDirSwitcher.SetWorkDir(workDir)` 切目录（同 `/dir` 路径）。
3. 复用 `/switch` 内部"切到指定 agent session"的逻辑：`cleanupInteractiveState` → `SwitchToAgentSession(sid)` → 清历史。
4. 回一条本地化成功消息：sid 短码 + 目标 workDir。

**不在范围内**：

- 不 fork 外部 `claude -r` 进程。
- 不做 sid 前缀匹配（严格完整匹配）。
- 不做"列出最近候选"列表交互。
- 不动 `/list`、`/switch`、`/dir` 现有语义。
- 仅 claudecode 在首版实现 `SessionLocator`；其他 agent 类型回 unsupported。

## 2. 接口与文件布局

### 2.1 新增 core 可选能力接口

位置：`core/interfaces.go`，与 `WorkDirSwitcher`、`AgentDoctorInfo` 并列。

```go
// SessionLocator is an optional capability implemented by agents that can
// reverse-lookup an absolute work directory from a session ID. Used by /resume
// to switch to a session that may live under a different work directory than
// the one currently bound to the agent.
//
// Implementations should treat sessionID as opaque and return:
//   - ErrSessionNotFound when the ID is well-formed but unknown to the agent
//   - any other error wrapped with the agent name as a prefix
type SessionLocator interface {
    LocateSession(ctx context.Context, sessionID string) (workDir string, err error)
}

// ErrSessionNotFound is returned by SessionLocator implementations when the
// session ID is not present in the agent's local cache.
var ErrSessionNotFound = errors.New("session not found")
```

### 2.2 claudecode 实现

新文件 `agent/claudecode/locate.go`（避免让 1.4k 行的 `claudecode.go` 继续膨胀，符合 coding-style.md "many small files"）。

### 2.3 新增 `/resume` 分发

- 在 `core/engine.go` 的 `builtinCommands` 表与 `handleCommand` switch 里挂入口。
- 实现写在新文件 `core/cmd_resume.go`。

```go
// builtinCommands 表追加一行（紧跟 switch 之后）
{[]string{"resume"}, "resume"},

// handleCommand switch 追加 case（紧跟 case "switch" 之后）
case "resume":
    e.cmdResume(p, msg, args)
```

### 2.4 i18n key（五语种 EN / ZH / ZH-TW / JA / ES 齐备）

| MsgKey                 | 用途                                                |
| ---------------------- | --------------------------------------------------- |
| `MsgBuiltinCmdResume`  | `/help` 列表里 `resume` 命令的本地化标题            |
| `MsgResumeUsage`       | 缺参 / 参数不是合法 UUID                            |
| `MsgResumeUnsupported` | 当前 agent 未实现 `SessionLocator`                  |
| `MsgResumeNotFound`    | 已查 history+projects，sid 不存在                   |
| `MsgResumeError`       | 其他底层错误（IO 等），不暴露内部细节给 IM 用户     |
| `MsgResumeSuccess`     | 成功，含短 sid + 目标 workDir                       |

文本草案：

| Key                    | EN                                                   | ZH                                          |
| ---------------------- | ---------------------------------------------------- | ------------------------------------------- |
| `MsgResumeUsage`       | `Usage: /resume <session-id>  (full UUID required)`  | `用法: /resume <session-id>  (须完整 UUID)` |
| `MsgResumeUnsupported` | `/resume not supported by current agent: %s`         | `/resume 当前 agent 不支持: %s`             |
| `MsgResumeNotFound`    | `Session not found: %s`                              | `未找到 session: %s`                        |
| `MsgResumeError`       | `Resume failed: %v`                                  | `恢复会话失败: %v`                          |
| `MsgResumeSuccess`     | `Resumed session %s in %s`                           | `已恢复会话 %s（目录 %s）`                  |

### 2.5 目录变化总结

- 新增：`core/cmd_resume.go`、`core/cmd_resume_test.go`、`agent/claudecode/locate.go`、`agent/claudecode/locate_test.go`
- 修改：`core/interfaces.go`（+接口与 sentinel）、`core/engine.go`（+`builtinCommands` 一行 +switch 一个 case）、`core/i18n.go`（+5 个 key × 5 语种）

## 3. `LocateSession` 实现细节（claudecode）

### 3.1 总体流程

```go
func (a *Agent) LocateSession(ctx context.Context, sessionID string) (string, error) {
    home, err := os.UserHomeDir()
    if err != nil {
        return "", fmt.Errorf("claudecode: locate session: %w", err)
    }

    // 1) Fast path: ~/.claude/history.jsonl
    if dir, ok, err := lookupInHistoryJSONL(filepath.Join(home, ".claude", "history.jsonl"), sessionID); err != nil {
        slog.Warn("claudecode: history.jsonl scan failed", "err", err)
        // 继续走 fallback,不直接返回错误
    } else if ok {
        return dir, nil
    }

    // 2) Fallback: ~/.claude/projects/*/<sid>.jsonl
    if dir, ok, err := lookupInProjectsDir(filepath.Join(home, ".claude", "projects"), sessionID); err != nil {
        return "", fmt.Errorf("claudecode: locate session: %w", err)
    } else if ok {
        return dir, nil
    }

    return "", core.ErrSessionNotFound
}
```

### 3.2 `lookupInHistoryJSONL`（grep 思路）

只对**含目标 sid 的行**做 JSON 解析；绝大多数行被 `bytes.Contains` 一行 KO。

```go
func lookupInHistoryJSONL(path, sessionID string) (string, bool, error) {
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
```

要点：

- 文件不存在 → `(_, false, nil)`，走 fallback。
- 命中关键字但 JSON 坏 → 跳过该行。
- 命中 + project 为空 → 视为不可信，继续扫。
- 不调用外部 `grep` 进程：Windows 不可用、跨平台移植成本高、exec 启动开销大于本机 `bytes.Contains`。

### 3.3 `lookupInProjectsDir`（fallback）

- `os.ReadDir(projectsBase)`，目录不存在 → `(_, false, nil)`。
- 遍历每个子目录 `<encodedKey>/`，直接 `os.Stat(filepath.Join(dir, sid+".jsonl"))`（无须扫所有 jsonl）。
- 命中后 `bufio.Scanner` 读该文件，找**第一条**含非空 `cwd` 的 JSON 行；最多读前 N 行（N 在实现时定义为包级常量 `maxJsonlHeaderLines = 32`），超出仍未命中视为该文件无可信 cwd，跳过该候选继续遍历下一目录。
- 全部子目录扫完都没命中 → `(_, false, nil)`。

为什么不只用 `findProjectDir` 反推：`encodeClaudeProjectKey` 是有损编码（`~`、`_`、空格、非 ASCII 都映射成 `-`），从 encodedKey 反推不出原始 absPath。jsonl 内容里的 `cwd` 才是权威来源。

### 3.4 上下文取消

两个查找函数在每次外层循环开头判断 `ctx.Err()`，被取消时返回 `ctx.Err()`。

### 3.5 安全 / 边界

- `sessionID` 格式校验由 `cmdResume` 一侧负责（36 字符 UUID 正则），`LocateSession` 不再二次校验，保持单职责。
- 不做 mutex 保护：函数无共享状态，纯本地文件读。
- 不缓存结果：首版避免缓存失效问题，扫一次毫秒级，可接受。

### 3.6 测试用例（`locate_test.go`）

| 测试名                                       | 场景                                                   | 期望                                            |
| -------------------------------------------- | ------------------------------------------------------ | ----------------------------------------------- |
| `TestLocateSession_HistoryHit`               | 写假 history.jsonl，sid 在中间一行                     | 返回正确 project                                |
| `TestLocateSession_HistoryMissProjectsHit`   | history 不含 sid，projects/<key>/<sid>.jsonl 含 cwd    | fallback 命中                                   |
| `TestLocateSession_ProjectsHit_CwdLater`     | jsonl 第一行 `permission-mode`，第二行才有 cwd          | 仍能扫到                                        |
| `TestLocateSession_NotFound`                 | 两处都没有                                             | `errors.Is(err, core.ErrSessionNotFound)`       |
| `TestLocateSession_HistoryCorrupt`           | history.jsonl 含若干非 JSON 行                         | 不中断，fallback 仍工作                         |
| `TestLocateSession_ContextCanceled`          | 传已 cancel 的 ctx                                     | 迅速返回                                        |

测试用 `t.TempDir()` + `t.Setenv("HOME", tmp)` 隔离，不污染真实 `~/.claude/`。

## 4. `cmdResume` 命令分支流（core）

### 4.1 实现

```go
// core/cmd_resume.go
package core

import (
    "context"
    "errors"
    "fmt"
    "log/slog"
    "regexp"
    "strings"
)

// uuidV4Re matches the canonical 8-4-4-4-12 hex UUID format used by Claude Code
// and Codex session IDs. Strict by design: /resume requires the full ID per
// product spec (no prefix matching).
var uuidV4Re = regexp.MustCompile(
    `^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`,
)

func (e *Engine) cmdResume(p Platform, msg *Message, args []string) {
    // 1. arg validation
    if len(args) != 1 || !uuidV4Re.MatchString(strings.TrimSpace(args[0])) {
        e.reply(p, msg.ReplyCtx, e.i18n.T(MsgResumeUsage))
        return
    }
    sid := strings.TrimSpace(args[0])

    // 2. resolve agent + sessions context
    agent, sessions, interactiveKey, err := e.commandContext(p, msg)
    if err != nil {
        e.reply(p, msg.ReplyCtx, e.i18n.Tf(MsgWsResolutionError, err))
        return
    }

    // 3. capability check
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

    // 5. compare with current work dir
    currentDir := e.commandWorkDir(agent, msg)
    crossDir := !samePath(currentDir, targetDir)
    if crossDir {
        if err := e.applyResumeWorkDir(agent, msg, targetDir); err != nil {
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
```

### 4.2 关键 helper

- `samePath(a, b string) bool`：两边各自 `filepath.Abs` + `filepath.Clean`；macOS / Windows 上 `strings.EqualFold`，Linux 区分大小写。先复用 core 已有 helper；否则放在 `cmd_resume.go` 内部不导出。
- `shortSID(sid string) string`：`sid[:12]`，与 `cmdSwitch` 已有 `shortID` 一致语义；如已有公共 helper 直接用。
- `applyResumeWorkDir(agent, msg, dir)`：抽出 `dirApply` 中"`SetWorkDir + projectState.SetWorkDirOverride`"两行核心逻辑做最小封装。`agent.(WorkDirSwitcher)` 断言失败 → 返回错误。

### 4.3 命令注册

- `builtinCommands` 表：插入位置紧跟 `{[]string{"switch"}, "switch"}`。
- `handleCommand` switch：紧跟 `case "switch":`。
- `MsgKey` 新增 `MsgBuiltinCmdResume = "resume"`，参考 `MsgBuiltinCmdCron` 同模式。
- `/help` 列表：实现期确认是否手写；手写则一并加。

### 4.4 权限 / 审计

- **不进 `privilegedCommands`**：`/resume` 与 `/switch` 同级用户操作。
- **可被 `disabledCmds` 禁用**：现有 switch 路径自动覆盖（`handleCommand` 行 4799 的检查作用于所有内置指令）。
- **审计**：成功 / unsupported / not_found 三个分支都打 `slog.Info("audit: resume_*")`。

### 4.5 测试用例（`cmd_resume_test.go`）

| 测试名                                  | 场景                                                              | 期望                                             |
| --------------------------------------- | ----------------------------------------------------------------- | ------------------------------------------------ |
| `TestCmdResume_NoArg`                   | `/resume`                                                         | 回 `MsgResumeUsage`，agent 不动                  |
| `TestCmdResume_BadSID`                  | `/resume foo`                                                     | 回 `MsgResumeUsage`                              |
| `TestCmdResume_AgentLacksLocator`       | stubAgent 不实现 `SessionLocator`                                 | 回 `MsgResumeUnsupported`，含 agent 名           |
| `TestCmdResume_NotFound`                | locator 返 `ErrSessionNotFound`                                   | 回 `MsgResumeNotFound`，含短 sid                 |
| `TestCmdResume_LocatorIOError`          | locator 返其他 error                                              | 回 `MsgResumeError`                              |
| `TestCmdResume_SameWorkDir`             | locator 返 == 当前 workDir                                        | 不调 `SetWorkDir`；调 `cleanupInteractiveState` + `SwitchToAgentSession` |
| `TestCmdResume_CrossWorkDir`            | locator 返 != 当前 workDir                                        | 先 `SetWorkDir`，再切 session                    |
| `TestCmdResume_CrossWorkDir_NoSwitcher` | locator 返 != 当前 workDir，但 agent 不实现 `WorkDirSwitcher`     | 回 `MsgResumeError`，session 不被破坏            |
| `TestCmdResume_DisabledByRole`          | role 配置 disabledCmds 含 "resume"                                | 回 `MsgCommandDisabled`，agent 不动              |

## 5. 错误处理、并发、审计、可观测性

### 5.1 错误分层

| 层               | 错误源                          | 处理方式                                                         |
| ---------------- | ------------------------------- | ---------------------------------------------------------------- |
| `LocateSession`  | history.jsonl 读不开            | 记 `slog.Warn`，继续走 fallback；不向上冒泡                      |
| `LocateSession`  | history.jsonl 单行 JSON 解析坏  | 跳过该行，扫描继续                                               |
| `LocateSession`  | projects 目录读不开             | 包成 `fmt.Errorf("claudecode: locate session: %w", err)` 上抛   |
| `LocateSession`  | 都没找到                        | 返回 `core.ErrSessionNotFound`（sentinel）                       |
| `LocateSession`  | ctx canceled                    | 返回 `ctx.Err()`，不包装                                         |
| `cmdResume`      | `errors.Is(err, ErrSessionNotFound)` | 友好的 `MsgResumeNotFound`                                  |
| `cmdResume`      | 其他错误                        | `MsgResumeError`（不暴露内部路径细节）                           |
| `cmdResume`      | `WorkDirSwitcher` 断言失败      | `MsgResumeError`（极小概率，记 warn）                            |

### 5.2 并发安全

- `cmdResume` 复用 `cleanupInteractiveState` + `SwitchToAgentSession`，这两者是 `cmdSwitch` 验证过的并发安全路径。
- `applyResumeWorkDir` 调用顺序与 `dirApply` 一致：`SetWorkDir`（agent 内部 mutex 保护）→ `projectState.SetWorkDirOverride`（projectState 自己有 mutex）。两步之间没有原子性要求。
- `LocateSession` 无共享状态，无须锁。
- 顺序保证：在调 `SetWorkDir` 之前**不能**先 `cleanupInteractiveState`，否则 cleanup 后切 dir 失败会留下"无 session 但已切目录"的中间态。代码顺序按 §4.1 第 5/6 步严格执行。

### 5.3 审计日志（`slog.Info` "audit:" 前缀）

| 事件                          | level | 字段                                                         |
| ----------------------------- | ----- | ------------------------------------------------------------ |
| `audit: resume_executed`      | Info  | user_id, platform, project, sid, cross_dir, target_dir       |
| `audit: resume_unsupported`   | Info  | user_id, platform, project, agent                            |
| `audit: resume_not_found`     | Info  | user_id, platform, project, sid                              |
| `audit: resume_locate_error`  | Warn  | user_id, platform, project, sid, error                       |
| `audit: command_blocked`      | Info  | （由现有 disabledCmds / privileged 路径自动产生）             |

### 5.4 可观测性 / 排障

- 跨 dir 失败时常见原因：用户未启用 `multi_workspace`，或 agent 不实现 `WorkDirSwitcher`。错误消息明示，便于自查。
- locator 内部所有 IO 错误带 "claudecode: " 前缀，便于 grep 定位层次。

### 5.5 性能

- history.jsonl 当前 ~1834 行 / 400KB，`bytes.Contains` 顺序扫描 < 1ms 量级；命中前的所有行**零 JSON 解析**，内存峰值 = 单行长度。
- projects 兜底：`os.Stat(filepath.Join(dir, sid+".jsonl"))` × N（N < 200），毫秒级。
- 总最坏 < 30ms，远低于 `slowAgentStart = 5s` 阈值，IM 端无感。
- 首版**不缓存**——history.jsonl 由 Claude Code 写、cc-connect 只读，缓存失效边界不明显，先做最简实现。

## 6. 验收与发布前清单

### 6.1 功能验收（手测脚本）

在已绑定 `claudecode` agent 的 cc-connect 实例上：

| # | 操作                                                                                  | 预期                                                                |
| - | ------------------------------------------------------------------------------------- | ------------------------------------------------------------------- |
| 1 | `/resume`                                                                             | 回 `MsgResumeUsage`                                                 |
| 2 | `/resume not-a-uuid`                                                                  | 回 `MsgResumeUsage`                                                 |
| 3 | `/resume 11111111-2222-3333-4444-555555555555`（不存在）                              | 回 `MsgResumeNotFound`                                              |
| 4 | 在 workDir A 内绑定，`/resume <A 下某真实 sid>`                                       | 切到该 session，**workDir 不变**                                    |
| 5 | 在 workDir A 内绑定，`/resume <B 项目下某真实 sid>`                                   | workDir 切到 B；session 切到该 sid；agent 启动时带 `--resume sid`   |
| 6 | 同 5 但 history.jsonl 中无该 sid（删 history 或用早期会话），仅 projects 目录有       | 走 fallback；仍能命中                                               |
| 7 | 切到非 claudecode agent（如 codex），`/resume <某 uuid>`                              | 回 `MsgResumeUnsupported`，agent 状态不变                           |
| 8 | role 配置 `disabled_commands = ["resume"]` 后，重启再 `/resume <sid>`                 | 回 `MsgCommandDisabled`                                             |

### 6.2 单元测试覆盖目标

- `agent/claudecode/locate_test.go`：§3.6 的 6 个 case 全过；`go test ./agent/claudecode/ -run Locate -v`。
- `core/cmd_resume_test.go`：§4.5 的 9 个 case 全过；`go test ./core/ -run Resume -v`。
- 全量回归：`go test ./...` 不引入新失败；`go test -race ./...` 通过。

### 6.3 Pre-Commit 清单（CLAUDE.md §Pre-Commit Checklist）

- [ ] `go build ./...` 通过
- [ ] `go test ./...` 通过
- [ ] core/ 内未新增 agent 名硬编码
- [ ] i18n 五语种齐全
- [ ] 无明文 secret 引入

### 6.4 提交结构（建议）

按职责拆 4 个 commit：

1. `feat(core): add SessionLocator interface and ErrSessionNotFound`
2. `feat(claudecode): implement LocateSession via history.jsonl + projects fallback`
3. `feat(core): add /resume builtin command`
4. `test(core,claudecode): cover /resume and LocateSession`

每个 commit 自身 `go build && go test ./...` 通过。

### 6.5 文档更新（最小集）

- `README.md` / `README.zh-CN.md` 内置命令列表追加 `/resume <sid>`（如手写）。
- `CHANGELOG.md` 顶部追加 `- feat: /resume <sid> command for cross-workdir session resume (claudecode only in v1)`。
- 不新增独立 docs 文件——这是个一行命令。

### 6.6 留作后续（不在本设计内）

- codex / iflow / gemini 适配 `SessionLocator`：codex 已有 `findSessionFile` + jsonl 内 `cwd`，几乎现成；可作为 follow-up PR。
- 缓存 history.jsonl 扫描结果：观察使用频次后再决定。
- `/resume <prefix>` / `/resume`（无参列出最近候选）：用户主动要求时再加。
