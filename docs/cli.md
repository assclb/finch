# 飞简 CLI

## 核心结论

`feijian` 提供三类面向本地与云端的能力（统一输出 JSON）：

- **本机聊天与焦点（`scope=desktop` / `local_cache`，严格只读）**：连接运行中的飞简桌面端，查询当前打开的会话/话题、未读列表、本地缓存消息、联系人 UID、消息内飞书文档链接（`doc_links`）与全部外链（`links`），以及实时订阅入站消息流（`watch`）。
- **本机消息触发器（`scope=local_config`）**：基于本机 `~/Library/Application Support/Finch/triggers.json` 配置通用「监听条件 → 执行命令 / Webhook」规则，与飞简 `⌘,` 偏好设置实时双向同步；规则仅存本机（`0600` 权限），不随安装包分享。
- **云盘与知识库清单（`scope=cloud_readonly`，严格只读）**：复用飞简已保存的本机飞书登录态，只读盘点当前账号可见的云盘目录、个人文档库、团队知识库并输出飞书直达链接（飞简桌面端未打开也可使用；不包含文档正文解析，拿到链接后可配合 `lark-cli` 精读或编辑）。

## 常用命令

### 本机聊天与焦点（需运行飞简桌面端）

| 命令 | 说明 |
| --- | --- |
| `feijian status` | 查看窗口状态、快捷键、推送连接与发送队列统计 |
| `feijian context` | 查看当前打开的会话、话题、选中的消息与草稿状态 |
| `feijian snapshot --limit 20` | **一键打包**当前焦点、最近消息、当前话题回复及汇总 `doc_links` |
| `feijian people "姓名"` | 从本机联系人与群成员缓存反查 `user_id`、`name`、`chat_id` |
| `feijian chats --unread` | 列出当前已加载的未读会话 |
| `feijian messages --limit 10` | 查看当前会话最近 10 条本地缓存消息（每条附带 `doc_links`） |
| `feijian thread` | 查看当前话题原文与已缓存回复（每条附带 `doc_links`） |
| `feijian search "关键词"` | 检索本地已缓存消息并输出摘要 |
| `feijian inspect 消息ID --chat 会话ID` | 查看单条消息的引用关系、回执计数、附件摘要、`doc_links` 及按钮/正文 `links` |
| `feijian watch [--chat ID] [--at-me] [--ignore-muted]` | 实时订阅入站消息事件流（NDJSON），供脚本或外部工具消费 |

### 本机消息触发器（规则仅存本机，与飞简设置实时同步）

| 命令 | 说明 |
| --- | --- |
| `feijian trigger list` | 列出全部规则、总开关状态及每条规则最近执行结果 |
| `feijian trigger logs [--limit 20]` | 查看最近触发执行日志（耗时、输出摘要、错误信息） |
| `feijian trigger add --name 名称 [条件...] (--exec ... \| --webhook URL)` | 新增或覆盖（传 `--id`）一条触发规则并热重载飞简 |
| `feijian trigger enable\|disable\|rm <id>` | 启用、停用或删除指定规则并热重载飞简 |
| `feijian trigger on\|off` | 开启或关闭全局触发器总开关 |
| `feijian trigger test <id> --msg ID [--chat ID] [--run]` | 用本地缓存的真实历史消息试跑规则（默认 dry-run） |
| `feijian trigger test <id> --mock-text "正文" [mock选项...] [--run]` | 构造模拟消息零成本试跑规则，验证正则与参数展开 |

#### 常用触发条件与动作示例

触发器采用「条件（`when`）→ 防重/冷却（`guard`）→ 动作（`do`）」三段式解耦设计，飞简不内置任何特定业务。常用条件标志：`--chat`、`--chat-name`、`--sender`、`--sender-name`、`--direct`、`--group`、`--at-me`、`--bot`、`--msg-type`（如 `14` 为卡片）、`--contains`、`--regex`、`--ignore-muted`、`--dedup`、`--dedup-ttl`、`--cooldown`。

动作参数支持模板变量：`{{content}}`、`{{chat_id}}`、`{{chat_name}}`、`{{sender_id}}`、`{{sender_name}}`、`{{msg_id}}`、`{{msg_type}}`、`{{links.0}}`、`{{links}}`、`{{match.1}}`；同时 `exec` 动作会将完整事件 JSON 通过 `stdin` 传给子进程，参数以数组直传（不经 `sh -c` 拼接，避免命令注入）。

```sh
# 1. 监听某机器人卡片推送，提取编号并调用本机任意 CLI / Agent 处理
feijian trigger add \
  --id bot-card-handler \
  --name "机器人卡片 → 自动处理" \
  --chat "<robot_chat_id>" \
  --bot --msg-type 14 \
  --contains "指派" \
  --regex '#(\d+)' \
  --dedup 'item-{{match.1}}' \
  --exec your-cli --id '{{match.1}}' --url '{{links.0}}' --text '{{content}}'

# 2. 监听特定联系人私聊，弹出 macOS 原生强提醒（零外部依赖）
feijian trigger add \
  --id vip-dm-alert \
  --name "重要私聊强提醒" \
  --sender-name "张三" --direct \
  --exec osascript -e 'display notification "{{content}}" with title "飞简 · {{sender_name}}"'

# 3. 监听指定群 @我，将标准事件 JSON POST 到自定义 Webhook
feijian trigger add \
  --id group-atme-hook \
  --name "群 @我 推送 Webhook" \
  --chat "<group_chat_id>" --group --at-me \
  --webhook "https://example.com/feijian-hook"

# 4. 调试验证：先用 --mock-text 干跑看命中与展开结果，确认无误再加 --run 实跑
feijian trigger test bot-card-handler \
  --chat "<robot_chat_id>" --mock-bot --mock-direct --mock-type 14 \
  --mock-link "https://example.com/item/42" \
  --mock-text "任务指派：请处理 #42"
```

### 云盘与知识库只读清单（飞简未打开也可用）

| 命令 | 说明 |
| --- | --- |
| `feijian docs list --scope my_space --recursive --stats` | 递归盘点「我的空间」全部文件夹与文件，输出飞书链接与分类统计 |
| `feijian docs list --scope shared\|star\|recent` | 查看「共享给我」「星标收藏」「最近访问」清单与飞书链接 |
| `feijian docs search "关键词" --owner me --type docx` | 云端检索可见文档；`--owner` 支持 `me`、数字 `user_id` 或同事姓名 |
| `feijian wiki spaces` | 列出个人「我的文档库」与全部可见团队知识库 |
| `feijian wiki tree "知识库名" --owner me --stats` | 递归展开知识库目录树（支持 `my_library` / 名称 / `space_id`）并输出飞书链接 |

### 配合 AI 工具的典型用法

```sh
# 1. 一次拿到当前群/话题上下文与讨论中出现的飞书文档链接
feijian snapshot --limit 20

# 2. 全量盘点自己云盘与个人文档库（绕开搜索 200 条上限）
feijian docs list --scope my_space --recursive --stats
feijian wiki tree my_library --stats

# 3. 查某位同事在团队知识库或可见范围内创建的文档链接
feijian docs search --owner "陈伟佳" --limit 20
feijian wiki tree "探域智能体" --owner "陈伟佳" --stats
```

## 返回格式与范围说明

- 所有命令统一输出 JSON：成功返回 `ok: true` 与 `data`，失败返回 `ok: false`、`code` 与 `error`；退出码 `0` 表示成功，`1` 表示不可用或查询失败，`2` 表示参数错误。
- `scope` 取值：`desktop`（桌面实时焦点）、`local_cache`（本机缓存）、`local_config`（本机触发器配置与日志）、`cloud_readonly`（云盘/知识库只读查询）。
- 飞书云端检索接口单次最多返回 200 条结果；`docs search` 命中该上限时会显式标记 `capped: true`。全量计数请使用 `docs list --recursive` 或 `wiki tree`。
- 权限边界与官方飞书完全一致，所有云端接口受飞书服务端 ACL 约束，仅返回当前登录账号有权查看的文档。

| 常见错误码 | 处理建议 |
| --- | --- |
| `unavailable` | 先启动飞简桌面端（仅 IM 命令需要） |
| `not_ready` | 等待桌面端完成会话恢复后重试 |
| `not_logged_in` / `auth_expired` | 打开飞简完成登录或刷新登录态后重试 |
| `ambiguous_owner` | 姓名匹配到多位同事，按 `data.candidates` 改用精确姓名或数字 `user_id` |
| `owner_not_found` | 先运行 `feijian people` 核对，或直接传入数字 `user_id` / `me` |
| `space_not_found` / `ambiguous_space` | 先运行 `feijian wiki spaces` 改用精确 `space_id` |
| `no_chat` / `no_thread` / `unknown_chat` / `not_cached` | 打开对应会话/话题，或通过 `--chat` / 参数显式指定 |
| `invalid_request` | 运行 `feijian --help` 检查参数格式 |
