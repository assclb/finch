# 飞简 CLI

## 核心结论

`feijian` 提供两类**严格只读**的 JSON 查询能力，不发消息、不改文档、不标已读、不切换窗口：

- **本机聊天与焦点（`scope=desktop` / `local_cache`）**：连接运行中的飞简桌面端，查询当前打开的会话/话题、未读列表、本地缓存消息、联系人 UID 以及消息里包含的飞书文档链接（`doc_links`）。
- **云盘与知识库清单（`scope=cloud_readonly`）**：复用飞简已保存的本机飞书登录态，只读盘点当前账号可见的云盘目录、个人文档库、团队知识库并输出飞书直达链接（飞简桌面端未打开也可使用；不包含文档正文解析，拿到链接后可配合 `lark-cli` 精读或编辑）。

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
| `feijian inspect 消息ID --chat 会话ID` | 查看单条消息的引用关系、回执计数、附件摘要及 `doc_links` |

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
- `scope` 取值：`desktop`（桌面实时焦点）、`local_cache`（本机缓存）、`cloud_readonly`（云盘/知识库只读查询）。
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
