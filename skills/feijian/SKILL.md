---
name: feijian
description: 通过本机 `feijian` CLI 只读查询飞简（Finch）桌面端实时焦点（会话/话题/未读/缓存消息/联系人/消息内文档链接），以及免 OpenAPI 权限审批地只读盘点与检索当前账号可见的飞书云盘、个人文档库、团队知识库清单及直达链接。当用户提到“看下我飞简里开的这个群/话题”“总结当前飞简聊天”“查下飞简未读”“搜一下飞简里的聊天记录”“查下我/某同事下面有哪些飞书文档或知识库”“找一下某篇飞书文档链接”时优先使用。严格只读，不发消息、不改文档、不改草稿、不标已读、不切换窗口；需要精读或编辑文档/多维表/电子表格正文时，拿到链接后交棒给 `lark-doc` / `lark-base` / `lark-sheets`。
---

# 飞简（Finch）只读查询与文档发现 Skill

通过 `feijian` CLI 提供两类严格只读能力（统一输出 JSON，零副作用）：

1. **本机聊天上下文**（`scope=desktop` / `local_cache`）：读取运行中的飞简桌面端实时焦点、未读会话、本机缓存消息、话题、联系人 UID 以及消息内嵌的飞书文档链接（`doc_links`）。
2. **云盘与知识库发现**（`scope=cloud_readonly`）：复用飞简本机登录态，**免开放平台权限审批**盘点「我的空间」、共享给我、星标/最近、个人「我的文档库」及全部可见团队知识库，输出完整目录清单、统计与飞书原链接（飞简桌面端未打开也能运行）。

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
| `feijian inspect <id>` | 单条消息正文、引用、附件摘要、回执数与 `doc_links` | `--chat <id>` |

### 云盘与知识库发现（复用本机登录态，飞简未打开也可用）

| 命令 | 用途 | 关键参数 |
| --- | --- | --- |
| `feijian docs list` | 枚举云盘/共享/收藏/最近列表与链接 | `--scope my_space\|shared\|star\|recent`、`--recursive`、`--stats`、`--limit`、`--depth` |
| `feijian docs search [词]` | 按关键词/作者/类型搜可见文档与链接 | `--owner <uid\|姓名\|me>`、`--type <类型>`、`--limit 1..50`、`--offset`、`--stats` |
| `feijian wiki spaces` | 列出个人文档库 + 全部可见团队知识库 | 无 |
| `feijian wiki tree <目标>` | 递归展开知识库目录树与飞书链接 | `<space_id\|名称\|my_library>`、`--owner`、`--depth`、`--limit`、`--stats` |

## 返回口径与边界

- **严格只读**：绝不触发发送消息、修改草稿、标记已读、改文档或切窗。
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
