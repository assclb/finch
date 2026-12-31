---
name: feijian
description: 通过本机 `feijian` CLI 只读查询飞简（Finch）桌面端实时焦点（会话/话题/未读/缓存消息/联系人/消息内文档链接与外链）、免 OpenAPI 权限审批盘点可见的飞书云盘与团队知识库清单，以及在用户明确要求时管理与调试本机通用消息触发器（`feijian trigger`：监听某人私聊、某群 @我、机器人卡片推送等场景自动调用任意命令或 Webhook）。当用户提到“看下我飞简里开的这个群/话题”“总结当前飞简聊天”“查下飞简未读”“搜一下飞简里的聊天记录”“查下我/某同事下面有哪些飞书文档或知识库”“找一下某篇飞书文档链接”“帮我配个飞简触发器/监听某机器人或群推送”时优先使用。聊天与云盘查询严格只读，不向飞书发消息、不改文档、不改草稿、不标已读、不切换窗口；需要精读或编辑文档/多维表/电子表格正文时，拿到链接后交棒给 `lark-doc` / `lark-base` / `lark-sheets`。
---

# 飞简（Finch）CLI、文档发现与本机触发器 Skill

通过 `feijian` CLI 提供三类能力（统一输出 JSON）：

1. **本机聊天上下文**（`scope=desktop` / `local_cache`，严格只读）：读取运行中的飞简桌面端实时焦点、未读会话、本机缓存消息、话题、联系人 UID、消息内嵌的飞书文档链接（`doc_links`）与卡片/正文外链（`links`）。
2. **云盘与知识库发现**（`scope=cloud_readonly`，严格只读）：复用飞简本机登录态，**免开放平台权限审批**盘点「我的空间」、共享给我、星标/最近、个人「我的文档库」及全部可见团队知识库，输出完整目录清单、统计与飞书原链接（飞简桌面端未打开也能运行）。
3. **本机消息触发器管理**（`scope=local_config`，仅在用户明确要求时写入）：读写本机 `~/Library/Application Support/Finch/triggers.json`（`0600` 权限，仅存本机，不随安装包分享），配置通用的「监听条件 → 执行命令 / Webhook」规则，并通过 `feijian trigger test` 用历史消息或 `--mock-text` 先干跑验证。

## 与 `lark-*` 系列 Skill 的分工

| 任务类型 | 优先路由 | 说明 |
| --- | --- | --- |
| 跟随当前飞简群/话题、查未读、搜聊天缓存、捞群里的文档链接 | **`feijian`** | 1 次 `feijian snapshot` 直接打包上下文与 `doc_links` |
| 盘点自己有多少文档/知识库、展开知识库目录、按人查可见文档、找飞书链接 | **`feijian`** | 免 OpenAPI 审批，全量目录树不漏 |
| 精读文档正文、编辑文档、读写多维表格记录或电子表格单元格、改权限 | **`lark-doc` / `lark-base` / `lark-sheets` / `lark-drive`** | 先由 `feijian` 定位到精准飞书链接，再交棒给对应 `lark-*` Skill 处理 |

## 前置检查

1. 确认 `feijian` 在 `PATH` 中可用（若未安装，在飞简仓库执行 `CGO_ENABLED=1 go build -o ~/.local/bin/feijian ./cmd/feijian`）。
2. 查聊天前核对 `ok: true` 与 `mode`：`live` 表示真实飞书账号，`preview` 表示离线示例（切勿把 `preview` 假消息当真实对话汇报）。

## 推荐调用流程

### 1. 跟随当前飞简群/话题（优先一次拿全）

```bash
# 1 次打包当前会话焦点、最近消息、当前话题回复，以及汇总去重后的 doc_links
feijian snapshot --limit 20
```

若需要继续翻更早历史或显式指定其他会话/话题，再按 ID 精准下钻（防串窗）：

```bash
feijian messages --chat "<chat_id>" --limit 20 --cursor "<next_cursor>"
feijian thread "<topic_root_id>" --chat "<chat_id>" --limit 30
```

若 `snapshot` / `messages` / `thread` 中包含 `doc_links` 且用户想看文档正文，把其中的 `url` 直接交给 `lark-doc` / `lark-base` / `lark-sheets` 精读。

### 2. 盘点自己名下文档与知识库（防 200 条搜索截断）

统计总量或拉全量清单时，**必须走目录树递归**，不要用 `docs search` 当总数：

```bash
# 盘点「我的空间」全部文件夹与文件 + 分类统计
feijian docs list --scope my_space --recursive --stats

# 查看全部可见知识库（含个人「我的文档库」与团队知识库）
feijian wiki spaces

# 递归展开「我的文档库」或任意团队知识库目录树
feijian wiki tree my_library --stats
feijian wiki tree "探域智能体" --stats
```

### 3. 查找某同事可见文档或按关键词找链接

```bash
# 可选：先反查同事姓名对应的 user_id（需飞简运行中）
feijian people "陈伟佳"

# 云端检索：--owner 支持 me / 数字 user_id / 同事姓名（先查本机缓存，未命中自动回退云端用户解析）
feijian docs search "架构" --owner "陈伟佳" --type docx --limit 20

# 按人在指定知识库内统计其创建/归属的节点
feijian wiki tree "客户端" --owner "陈伟佳" --stats
```

### 4. 配置与调试本机消息触发器（仅在用户明确要求时操作）

标准四步法（先查真实 ID → 写规则并热重载 → 干跑验证 → 经用户确认再实跑）：

```bash
# 1. 先查目标会话或联系人真实 ID（也可用 feijian messages 看卡片正文与 links 结构）
feijian chats --limit 50
feijian people "目标姓名"

# 2. 写入通用规则（--exec 之后全部参数按 argv 数组原样透传，不经 shell 拼接）
# 可用模板变量：{{content}} {{chat_id}} {{chat_name}} {{sender_id}} {{sender_name}}
#              {{msg_id}} {{msg_type}} {{links.0}} {{links}} {{match.1}}
feijian trigger add \
  --id my-rule \
  --name "规则名称" \
  --chat "<chat_id>" \
  --contains "关键词" \
  --regex '#(\d+)' \
  --dedup 'item-{{match.1}}' \
  --exec <可执行命令> <参数1> '<带模板变量的参数>'

# 3. 优先 dry-run 验证命中、去重键与参数展开（不会真实执行动作）
feijian trigger test my-rule --chat "<chat_id>" --msg "<message_id>"
# 若目标消息不在本地缓存，可用 --mock-text 零成本模拟：
feijian trigger test my-rule --chat "<chat_id>" --mock-bot --mock-direct --mock-text "模拟正文 #42"

# 4. 确认展开结果无误且用户同意后，加 --run 端到端实跑一次；随时查日志与开关
feijian trigger test my-rule --chat "<chat_id>" --msg "<message_id>" --run
feijian trigger list
feijian trigger logs --limit 10
```

## 命令速查

### 本机聊天与焦点（需飞简运行中）

| 命令 | 用途 | 关键参数 |
| --- | --- | --- |
| `feijian status` | 窗口状态、快捷键、推送在线态、发送队列 | 无 |
| `feijian context` | 当前会话、侧栏面板、话题根 ID、选中消息、草稿标志 | 无 |
| `feijian snapshot` | **一键打包**焦点 + 最近消息 + 当前话题 + 汇总 `doc_links` | `--limit 1..100` |
| `feijian people [词]` | 从本机联系人/群成员缓存反查 `user_id`、`name`、`chat_id` | `--limit 1..100`、`--cursor` |
| `feijian chats` | 已加载会话列表 | `--unread`、`--limit 1..100`、`--cursor` |
| `feijian messages` | 指定会话的本地缓存消息（每条附带 `doc_links`） | `--chat <id>`、`--limit`、`--cursor` |
| `feijian thread` | 话题原文及已缓存回复（附带 `doc_links`） | `[root_or_reply_id]`、`--chat`、`--limit`、`--cursor` |
| `feijian search "<词>"` | 跨已加载会话检索本地缓存消息 | `--limit 1..100`、`--cursor` |
| `feijian inspect <id>` | 单条消息正文、引用、附件摘要、回执数、`doc_links` 与 `links` | `--chat <id>` |
| `feijian watch` | 实时订阅入站消息 NDJSON 事件流 | `--chat <id>`、`--at-me`、`--ignore-muted` |

### 本机消息触发器（与飞简偏好设置双向热同步）

| 命令 | 用途 | 关键参数 |
| --- | --- | --- |
| `feijian trigger list` | 列出全部规则、总开关与最近执行状态 | 无 |
| `feijian trigger logs` | 查看最近触发执行日志 | `--limit 1..100` |
| `feijian trigger add` | 新增或覆盖规则并热重载飞简 | `--id`、`--name`、`--chat`、`--sender-name`、`--direct\|--group`、`--at-me`、`--bot`、`--msg-type`、`--contains`、`--regex`、`--dedup`、`--cooldown`、`--exec ... \| --webhook URL` |
| `feijian trigger enable\|disable\|rm <id>` | 启停或删除单条规则 | `<rule_id>` |
| `feijian trigger on\|off` | 切换触发器总开关 | 无 |
| `feijian trigger test <id>` | 用真实消息或模拟文本干跑/实跑规则 | `--msg <id> [--chat <id>]` 或 `--mock-text <正文> [--mock-bot] [--mock-direct] [--mock-at-me] [--mock-link URL]`，加 `--run` 实跑 |

### 云盘与知识库发现（复用本机登录态，飞简未打开也可用）

| 命令 | 用途 | 关键参数 |
| --- | --- | --- |
| `feijian docs list` | 枚举云盘/共享/收藏/最近列表与链接 | `--scope my_space\|shared\|star\|recent`、`--recursive`、`--stats`、`--limit`、`--depth` |
| `feijian docs search [词]` | 按关键词/作者/类型搜可见文档与链接 | `--owner <uid\|姓名\|me>`、`--type <类型>`、`--limit 1..50`、`--offset`、`--stats` |
| `feijian wiki spaces` | 列出个人文档库 + 全部可见团队知识库 | 无 |
| `feijian wiki tree <目标>` | 递归展开知识库目录树与飞书链接 | `<space_id\|名称\|my_library>`、`--owner`、`--depth`、`--limit`、`--stats` |

## 返回口径与边界

- **查询严格只读**：聊天与云盘查询命令绝不向飞书发送消息、修改草稿、标记已读、改文档或切窗。
- **触发器写入边界**：`feijian trigger add/enable/disable/rm/on/off` 仅修改本机 `triggers.json`，`feijian trigger test --run` 会真实执行规则动作——两者都必须由用户明确要求或确认后再执行；调试一律先走默认 dry-run。
- **搜索上限防误判**：飞书云端检索接口单次上限为 200 条；当 `docs search` 返回 `capped: true` 时，**严禁向用户宣称总数就是 200**，应如实说明命中上限并改用 `docs list --recursive` / `wiki tree` 精确盘点。
- **权限边界**：`docs` / `wiki` 严格受飞书服务端 ACL 限制，查同事文档仅包含当前账号有权查看的文档，**绝不宣称能查他人私密文档**。
- **凭据安全**：严禁读取、打印或外传 `credentials.json` 中的任何 Cookie 或 CSRF 凭据。
- **本地缓存空结果**：IM 本地查询为空仅说明缓存未命中，不得断言云端无消息，提示用户在飞简中打开该会话或上滑加载后再查。

## 常见错误码处理

| `code` | 含义 | 处理建议 |
| --- | --- | --- |
| `unavailable` | 飞简桌面端未运行（IM 命令） | 提示用户打开 `/Applications/飞简.app` |
| `not_ready` | 正在恢复账号会话 | 稍候 1–2 秒重试 |
| `not_logged_in` | 本机尚未登录飞书 | 打开飞简完成扫码登录 |
| `auth_expired` | 本机飞书登录态已过期 | 提示用户打开飞简自动刷新登录态后重试 |
| `ambiguous_owner` | `--owner` 姓名匹配到多位同事 | 展示 `data.candidates` 请用户确认或改用数字 `user_id` |
| `owner_not_found` | 本机与云端均未匹配到该同事 | 先查 `feijian people` 或直接传数字 `user_id` / `me` |
| `space_not_found` / `ambiguous_space` | 未找到或匹配到多个知识库 | 先跑 `feijian wiki spaces` 改用精确 `space_id` |
| `no_chat` / `no_thread` / `unknown_chat` / `not_cached` | 目标会话或话题未打开或未缓存 | 改用 `feijian chats` 定位或在飞简点开该会话 |
| `invalid_request` | 参数格式有误 | 运行 `feijian --help` 核对参数范围 |
