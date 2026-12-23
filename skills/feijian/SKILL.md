---
name: feijian
description: 通过本机 `feijian` CLI 只读查询正在运行的飞简（Finch）桌面端状态、当前打开的会话或话题、未读列表与本机缓存消息。当用户提到“看下我飞简里开的这个群/话题”“总结当前飞简聊天”“查下飞简未读”“搜一下飞简里的聊天记录”或需要让 AI 跟随当前飞简焦点上下文时使用。严格只读，不发消息、不改草稿、不标已读、不切换窗口。
---

# 飞简（Finch）本机只读查询 Skill

通过 `feijian` 命令行工具读取正在运行的飞简桌面端实时状态与本地缓存消息。所有命令均严格只读，输出标准 JSON，无需切窗或聚焦飞简。

## 前置检查

1. 先确认 `feijian` 在 `PATH` 中可用（若未安装，可在飞简仓库执行 `CGO_ENABLED=1 go build -o ~/.local/bin/feijian ./cmd/feijian`）。
2. 首步建议执行 `feijian status` 或 `feijian context`：
   - 核对顶层 `ok: true` 与 `mode`：`live` 表示真实飞书账号，`preview` 表示离线示例（切勿把 `preview` 假消息当成真实对话汇报）。
   - 关注 `data.push_online` 判断实时推送是否在线。

## 推荐调用流程（防串窗）

当用户说「看下我现在飞简里开的这个群 / 话题 / 选中的消息」时，务必遵循 **先锁 ID、再查内容**：

```bash
# 1. 读取当前桌面焦点（会话 ID、话题根消息 ID、选中/聚焦消息 ID）
feijian context

# 2. 显式携带 chat_id 拉取最近消息（避免期间用户切窗导致串群）
feijian messages --chat "<chat_id>" --limit 20

# 3. 若 context 返回了 topic_root_id，显式拉取话题原文与回复
feijian thread "<topic_root_id>" --chat "<chat_id>" --limit 30
```

## 命令速查

| 命令 | 用途 | 关键参数 |
| --- | --- | --- |
| `feijian status` | 窗口状态、快捷键、推送在线态、发送队列 | 无 |
| `feijian context` | 当前会话、侧栏面板、话题根 ID、选中消息、草稿标志 | 无 |
| `feijian chats` | 已加载会话列表 | `--unread`、`--limit 1..100`、`--cursor <next_cursor>` |
| `feijian messages` | 指定会话的本地缓存消息（默认当前会话，按时间升序） | `--chat <id>`、`--limit 1..100`、`--cursor <next_cursor>` |
| `feijian thread` | 话题原文（`root`）及已缓存回复（`messages`） | `[root_or_reply_id]`、`--chat <id>`、`--limit`、`--cursor` |
| `feijian search "<词>"` | 跨已加载会话检索本地缓存消息（按时间倒序） | `--limit 1..100`、`--cursor <next_cursor>` |
| `feijian inspect <msg_id>` | 查看单条消息正文、引用关系、附件摘要与本人回执数 | `--chat <id>` |

## 返回口径与边界

- **严格只读**：所有命令只读 `scope=desktop`（窗口实时状态）或 `scope=local_cache`（本地缓存），不会触发远端拉取、发送消息、修改草稿或标记已读。
- **分页方式**：列表默认返回 20 条；响应含 `next_cursor` 时原样传给 `--cursor` 继续翻更早数据。
- **空结果含义**：本地缓存仅覆盖近期打开过的有限会话与历史。搜索为空、回复为空或无 `next_cursor` 仅代表本地缓存未命中，**不得断言飞书云端不存在记录**，应提示用户在飞简中打开该会话或上滑加载更多历史后再查。
- **隐私与展示**：向用户汇报时，优先整理成清晰的人话摘要与关键上下文，不原样倾倒大段原始 JSON。

## 常见错误码处理

| `code` | 含义 | 处理建议 |
| --- | --- | --- |
| `unavailable` | 飞简桌面端未运行 | 提示用户先打开 `/Applications/飞简.app` |
| `not_ready` | 正在恢复账号会话 | 稍候 1–2 秒重试一次 |
| `no_chat` / `no_thread` | 当前未打开对应会话或话题 | 改用 `feijian chats` 定位会话 ID，或请用户点开目标会话/话题 |
| `unknown_chat` | 目标会话不在当前已加载列表中 | 先执行 `feijian chats` 核对真实 `chat_id` |
| `not_cached` | 该会话或消息尚未缓存到本地 | 提示用户在飞简中点开该会话加载历史后再查 |
| `invalid_request` | 参数格式有误 | 执行 `feijian --help` 核对参数与 `--limit` 范围（1–100） |
