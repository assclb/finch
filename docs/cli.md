# 飞简本机 CLI

## 核心结论

运行飞简桌面端后，可使用配套的 `feijian` 命令行工具只读查询当前桌面状态与本机已缓存消息，无需聚焦或切换窗口；桌面端退出时，CLI 不会自行启动应用或发起网络连接。

先看返回中的 `mode`：`live` 表示真实账号模式，`preview` 表示离线示例模式；实时在线状态以 `status` 中的 `push_online` 为准。

## 常用命令

| 命令 | 说明 |
| --- | --- |
| `feijian status` | 查看窗口状态、快捷键、推送连接与发送队列统计 |
| `feijian context` | 查看当前打开的会话、话题、选中的消息与草稿状态 |
| `feijian chats --unread` | 列出当前已加载的未读会话 |
| `feijian chats` | 按列表顺序分页列出已加载会话 |
| `feijian messages --limit 10` | 查看当前会话最近 10 条本地缓存消息 |
| `feijian thread` | 查看当前话题原文与已缓存回复 |
| `feijian search "关键词"` | 检索本地已缓存消息并输出摘要 |
| `feijian inspect 消息ID --chat 会话ID` | 查看单条消息的引用关系、回执计数与附件摘要 |

### 配合 AI 工具跟随当前会话

先执行 `feijian context` 取得当前 `chat_id` 与 `topic_root_id`，再显式传参读取目标会话或话题，即使期间窗口切到其他群也不会串台：

```sh
feijian context
feijian thread "$root_id" --chat "$chat_id" --limit 30
```

## 返回格式与范围说明

- 所有命令统一输出 JSON：成功返回 `ok: true` 与 `data`，失败返回 `ok: false`、`code` 与 `error`；退出码 `0` 表示成功，`1` 表示不可用或查询失败，`2` 表示参数错误。
- `scope=desktop` 表示桌面实时快照，`scope=local_cache` 表示本地缓存数据；所有查询均严格只读，不会触发远端拉取、清除未读或发送消息。
- 列表默认 20 条（`--limit` 支持 `1`–`100`）；结果包含 `next_cursor` 时传入 `--cursor` 即可翻页。
- 本机只读接口仅面向当前 macOS 登录用户开放。

| 常见错误码 | 处理建议 |
| --- | --- |
| `unavailable` | 先启动飞简桌面端 |
| `not_ready` | 等待桌面端完成会话恢复后重试 |
| `no_chat` / `no_thread` | 打开对应会话/话题，或通过 `--chat` / 参数显式指定 |
| `unknown_chat` | 目标会话不在当前已加载列表中 |
| `not_cached` | 先在飞简中打开该会话加载历史消息 |
| `invalid_request` | 运行 `feijian --help` 检查参数格式 |
