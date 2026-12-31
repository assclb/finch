# 飞简（Finch）

> 一款面向 macOS 的轻量原生飞书聊天客户端 —— 专注高频 IM 沟通，启动即用、低内存、零冗余套件。

## 核心成果（`0.28.47`）

| 指标 | 当前表现 |
| --- | --- |
| **应用体积** | Apple Silicon 原生 `.app` 约 **20.6 MB**（`.dmg` 约 **6.4 MB**） |
| **常驻内存** | 静默常驻物理内存约 **68 MB**（无 Electron / 无常驻 WebView） |
| **空闲功耗** | 静默空闲 CPU **0.0%** |
| **工程质量** | 全仓自动化回归、依赖边界校验与 `-race` 竞态测试覆盖，离线示例与真实账号双模式运行 |

[功能指南](docs/features.md) · [迭代节奏与规划](docs/roadmap.md) · [本机 CLI](docs/cli.md) · [配套 Agent Skill](skills/feijian/SKILL.md)

---

## 核心功能亮点

### 日常沟通与协作
- **高效收发**：支持普通文本、Markdown 富文本、明暗双主题代码块语法高亮、图文混排单条发送；支持 `Enter` 发送 / `Shift+Enter` 换行自由切换。
- **消息全闭环**：支持引用跳转上下文、已发消息编辑、撤回后 5 分钟内一键「重新编辑」、多选逐条与合并转发（支持多目标、附言与多层级嵌套记录展开）。
- **话题与群治理**：支持群聊话题侧栏与「同时发到群聊」、群顶部置顶横幅、建群与群成员/群资料管理、置顶/免打扰/隐藏会话多端同步、外部联系人与外部群徽标。
- **已读与表情体验**：支持本地与企业自定义表情回应、表情包三级缓存与动图播放、被 `@` 成员已读/未读状态、全局已读回执开关与白名单。
- **高效未读流**：支持未读 / `@我` / 置顶 / 群聊 / 单聊 / 草稿筛选、`⌥↓` 跳下一条未读、会话内与跨会话检索、云端图片宫格与文件库。

### macOS 原生效率工具
- **截图标注与悬浮钉图**：全局 `⌘⇧A` 截图标注，支持一键将选区固定为桌面悬浮贴图（拖动、滚轮缩放、多图并存）。
- **本地 OCR 提取文字**：全局 `⌃⌥T` 框选或看图窗内一键识别中英文文字，纯本机完成。
- **看图与文件快看**：图片预览支持 90° 旋转、缩放重置与独立悬浮窗；文件支持默认应用打开、Finder 定位与空格 QuickLook；语音支持内联播放与转文字展示。
- **桌面集成**：全局 `⌘⇧W` 秒呼秒隐、后台常驻、系统通知预览开关、跟随 macOS 深浅色外观、多账号独立切换。
- **本机消息触发器**：内置解耦的事件路由引擎（规则仅存本机 `triggers.json`，不随安装包分享），支持按会话、人物、私聊/群聊、`@我`、机器人卡片与关键词/正则触发任意本机命令或 Webhook，偏好设置与 `feijian trigger` CLI 实时同步。

---

## 项目结构

```text
Finch/
├── assets/                   # 应用图标与静态资源
├── cmd/
│   ├── finch/                # macOS 桌面主程序入口（窗口、热键、账号生命周期装配）
│   └── feijian/              # 本机只读 CLI 工具（供终端与脚本查询当前桌面状态与缓存）
├── docs/                     # 产品使用指南、迭代规划与 CLI 说明
├── skills/
│   └── feijian/              # 配套 Agent Skill（让 AI 助手直接读取当前飞简上下文）
└── internal/
    ├── account/              # 登录会话与多账号凭据管理
    ├── attachment/           # 图片、动图解码与缩略处理
    ├── desktop/              # macOS 原生聊天界面、交互状态与本地缓存管理
    ├── im/                   # 核心消息模型、IM 通信层（protocol）与本地存储（storage）
    ├── localapi/             # 本机 CLI 通信协议
    ├── preview/              # 离线示例会话与本地回放数据
    ├── query/                # 桌面快照与本地消息缓存的只读查询
    ├── screenshot/           # macOS 原生截图标注、悬浮贴图与本地 OCR
    └── architecture_test.go  # 自动化包依赖边界校验
```

---

## 快速体验

### 直接运行

```sh
CGO_ENABLED=1 go run ./cmd/finch
```

未登录时自动进入内置离线示例会话，可直接体验完整界面与交互；点击左下角「登录飞书」扫码后即切换至真实账号。

### 打包 macOS 应用

```sh
CGO_ENABLED=1 go run github.com/egoist/mygo/cmd/mygo@v0.10.0 build -skip-dmg
```

构建产物位于 `bin/darwin-arm64/飞简.app`（其他机器如需临时自测，可在命令后追加 `-sign -`）。

### 本机 CLI、消息触发器与配套 Agent Skill

```sh
CGO_ENABLED=1 go build -o ~/.local/bin/feijian ./cmd/feijian
feijian status
feijian context
feijian messages --limit 10
feijian trigger list
```

仓库内置了标准 Agent Skill（[skills/feijian/SKILL.md](skills/feijian/SKILL.md)），兼容 Claude Code、Codex、Cursor、Antigravity 等工具，挂入对应 skills 目录即可让 AI 助手直接跟随你当前打开的群聊与话题，或按需帮你配置并调试 `feijian trigger` 自动化规则。详见 [本机 CLI 与触发器说明](docs/cli.md)。

### 运行测试

```sh
CGO_ENABLED=1 go test -race ./...
```
