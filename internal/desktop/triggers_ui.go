package desktop

import (
	"strconv"
	"strings"
	"time"

	"finch/internal/trigger"
	"github.com/egoist/mygo/ui"
)

type triggerEditorState struct {
	open        bool
	editingID   string
	name        string
	chatInput   string
	senderInput string
	contains    string
	regex       string
	scopeMode   int // 0=不限, 1=仅私聊, 2=仅群聊
	atMe        bool
	botOnly     bool
	cardOnly    bool
	actionType  string // "exec" or "webhook"
	cmdLine     string
	webhookURL  string
	showAdv     bool
	dedupKey    string
	cooldown    string
	requireGate bool
	errMsg      string
}

func (e *triggerEditorState) loadRule(r trigger.Rule) {
	*e = triggerEditorState{
		open:        true,
		editingID:   r.ID,
		name:        r.Name,
		chatInput:   strings.Join(r.When.ChatIDs, ", "),
		senderInput: strings.Join(r.When.SenderNames, ", "),
		contains:    r.When.Contains,
		regex:       r.When.Regex,
		atMe:        r.When.AtMe,
		botOnly:     r.When.SenderIsBot != nil && *r.When.SenderIsBot,
		cardOnly:    len(r.When.MsgTypes) == 1 && r.When.MsgTypes[0] == 14,
		actionType:  r.Do.Type,
		cmdLine:     trigger.FormatCommandLine(r.Do.Cmd),
		webhookURL:  r.Do.URL,
		dedupKey:    r.Guard.DedupKey,
		requireGate: r.Guard.RequireGate,
	}
	if r.When.IsDirect != nil {
		if *r.When.IsDirect {
			e.scopeMode = 1
		} else {
			e.scopeMode = 2
		}
	}
	if r.Guard.CooldownSec > 0 {
		e.cooldown = strconv.Itoa(r.Guard.CooldownSec)
	}
	if e.actionType == "" {
		e.actionType = "exec"
	}
	if e.chatInput == "" && len(r.When.ChatNames) > 0 {
		e.chatInput = strings.Join(r.When.ChatNames, ", ")
	}
}

func splitCSV(raw string) []string {
	var out []string
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

func (a *App) triggerRuleSummary(r trigger.Rule) string {
	var conds []string
	if len(r.When.ChatIDs) > 0 {
		var names []string
		for _, id := range r.When.ChatIDs {
			name := id
			if p := a.people[id]; p != nil && p.name != "" {
				name = p.name
			}
			names = append(names, name)
		}
		conds = append(conds, strings.Join(names, "、"))
	} else if len(r.When.ChatNames) > 0 {
		conds = append(conds, strings.Join(r.When.ChatNames, "、"))
	}
	if len(r.When.SenderNames) > 0 {
		conds = append(conds, "来自 "+strings.Join(r.When.SenderNames, "、"))
	}
	if r.When.IsDirect != nil {
		if *r.When.IsDirect {
			conds = append(conds, "私聊")
		} else {
			conds = append(conds, "群聊")
		}
	}
	if r.When.AtMe {
		conds = append(conds, "@我")
	}
	if r.When.SenderIsBot != nil && *r.When.SenderIsBot {
		conds = append(conds, "机器人")
	}
	if r.When.Contains != "" {
		conds = append(conds, "含「"+r.When.Contains+"」")
	}
	if len(conds) == 0 {
		conds = append(conds, "全部消息")
	}
	act := r.Do.Type
	if r.Do.Type == "exec" && len(r.Do.Cmd) > 0 {
		act = strings.Join(r.Do.Cmd[:min(3, len(r.Do.Cmd))], " ")
	} else if r.Do.Type == "webhook" {
		act = "Webhook"
	}
	return strings.Join(conds, " · ") + " → " + act
}

func (a *App) triggerSettings(c *ui.Context) {
	if a.LoadTriggers == nil || a.SaveTriggers == nil {
		return
	}
	pal := colors(c)
	cfg := a.LoadTriggers()
	enabledCount := 0
	for _, r := range cfg.Rules {
		if r.Enabled {
			enabledCount++
		}
	}
	latestLog := map[string]trigger.LogEntry{}
	if a.TriggerLogs != nil {
		for _, entry := range a.TriggerLogs(30) {
			if _, exists := latestLog[entry.RuleID]; !exists {
				latestLog[entry.RuleID] = entry
			}
		}
	}

	ui.Column(c.Key("trigger-settings")).Padding(12, 14).Gap(8).Radius(10).Background(pal.sidebar).Border(1, pal.rule).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
			title := "消息触发器（" + number(enabledCount) + "/" + number(len(cfg.Rules)) + " 启用）"
			ui.Text(c, title).FontSize(13.5).FontWeight(600).TextColor(pal.ink)
			ui.Spacer(c)
			master := cfg.Enabled
			mLabel := "开启总开关"
			if master {
				mLabel = "关闭总开关"
			}
			if c.Theme().Dark {
				ui.Switch(c.Key("trigger-master"), &master).Label(mLabel)
			} else if action(c, mLabel) {
				master = !master
			}
			if master != cfg.Enabled {
				cfg.Enabled = master
				if err := a.SaveTriggers(cfg); err != nil {
					a.pane.triggerEd.errMsg = err.Error()
				}
			}
			if !a.pane.triggerEd.open && action(c, "+ 新建规则") {
				a.pane.triggerEd = triggerEditorState{open: true, actionType: "exec"}
			}
		})

		if len(cfg.Rules) == 0 && !a.pane.triggerEd.open {
			ui.Text(c, "本机规则保存在本地，不随安装包分享。监听特定会话、人物、@我或机器人推送，自动调用命令或 Webhook（也可用 feijian trigger CLI 管理）。").
				FontSize(12).TextColor(pal.muted).LineHeight(1.45)
		}

		for i, r := range cfg.Rules {
			idx := i
			rule := r
			ui.Row(c.Key("trg-row-"+rule.ID)).Padding(8, 10).Gap(8).Radius(8).Background(pal.canvas).Border(1, pal.rule).AlignItems(ui.Center).Children(func() {
				dotColor := pal.muted
				if cfg.Enabled && rule.Enabled {
					dotColor = ui.Hex("#2fa866")
				}
				ui.Box(c).Size(7, 7).Radius(4).Shrink(0).Background(dotColor)
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					ui.Text(c, rule.Name).FontSize(13).FontWeight(550).TextColor(pal.ink).MaxLines(1)
					sub := a.triggerRuleSummary(rule)
					if lg, ok := latestLog[rule.ID]; ok {
						stamp := time.Unix(lg.At, 0).Format("15:04")
						if lg.OK {
							sub += " · " + stamp + " ✓"
						} else {
							sub += " · " + stamp + " 失败"
						}
					}
					ui.Text(c, sub).FontSize(11.5).TextColor(pal.muted).MaxLines(1)
				})
				toggleLabel := "启用"
				if rule.Enabled {
					toggleLabel = "停用"
				}
				if toolText(c, "trg-toggle-"+rule.ID, toggleLabel+" "+rule.ID, toggleLabel, pal) {
					cfg.Rules[idx].Enabled = !cfg.Rules[idx].Enabled
					_ = a.SaveTriggers(cfg)
				}
				if toolText(c, "trg-edit-"+rule.ID, "编辑触发器 "+rule.ID, "编辑", pal) {
					a.pane.triggerEd.loadRule(rule)
				}
				if toolText(c, "trg-del-"+rule.ID, "删除触发器 "+rule.ID, "删除", pal) {
					cfg.Rules = append(cfg.Rules[:idx], cfg.Rules[idx+1:]...)
					if a.pane.triggerEd.editingID == rule.ID {
						a.pane.triggerEd = triggerEditorState{}
					}
					_ = a.SaveTriggers(cfg)
				}
			})
		}

		if a.pane.triggerEd.open {
			a.triggerEditorForm(c, cfg)
		}
	})
}

func toolText(c *ui.Context, key, label, text string, pal *palette) bool {
	b := ui.ButtonBase(c.Key(key)).Label(label).Height(24).PaddingX(8).Radius(6).Shrink(0).Background(pal.control)
	if b.Hovered() {
		b.Background(pal.hover)
	}
	b.Children(func() { ui.Text(c, text).FontSize(12).TextColor(pal.controlText) })
	return b.Clicked()
}

func chipToggle(c *ui.Context, key, text string, active bool, pal *palette) bool {
	b := ui.ButtonBase(c.Key(key)).Label(text).Height(25).PaddingX(9).Radius(12).Shrink(0).Background(pal.canvas).Border(1, pal.rule)
	col := pal.muted
	if active {
		b.Background(pal.selected).Border(1, pal.blue)
		col = pal.blue
	} else if b.Hovered() {
		b.Background(pal.hover)
	}
	b.Children(func() { ui.Text(c, text).FontSize(12).FontWeight(550).TextColor(col) })
	return b.Clicked()
}

func (a *App) triggerEditorForm(c *ui.Context, cfg trigger.Config) {
	pal := colors(c)
	ed := &a.pane.triggerEd
	ui.Column(c.Key("trg-editor")).Padding(10, 12).Gap(8).Radius(8).Background(pal.canvas).Border(1, pal.rule).Children(func() {
		heading := "新建触发规则"
		if ed.editingID != "" {
			heading = "编辑触发规则"
		}
		ui.Text(c, heading).FontSize(13).FontWeight(600).TextColor(pal.ink)

		ui.TextInputBase(c.Key("trg-name"), &ed.name).Label("规则名称").Placeholder("规则名称（例如：工单指派 → 自动分析）").
			FontSize(13).Padding(7, 9).Radius(7).Background(pal.sidebar).PlaceholderColor(pal.muted).WidthPercent(100)

		ui.TextInputBase(c.Key("trg-chat"), &ed.chatInput).Label("监听会话").Placeholder("监听会话 ID 或名称（逗号分隔，留空不限）").
			FontSize(13).Padding(7, 9).Radius(7).Background(pal.sidebar).PlaceholderColor(pal.muted).WidthPercent(100)

		// Quick-fill chips from loaded conversations when input matches or is short.
		q := strings.ToLower(strings.TrimSpace(ed.chatInput))
		if len(a.chats) > 0 && !strings.Contains(q, ",") {
			shown := 0
			ui.Row(c).Wrap().Gap(5).Children(func() {
				for _, ch := range a.chats {
					if shown >= 5 || isThreadFeedID(ch.ID) {
						continue
					}
					name := ch.Name
					if p := a.people[ch.ID]; p != nil && p.name != "" {
						name = p.name
					}
					if q != "" && !strings.Contains(strings.ToLower(name+" "+ch.ID), q) {
						continue
					}
					if ed.chatInput == ch.ID {
						continue
					}
					shown++
					if toolText(c, "trg-pick-"+ch.ID, "填入会话 "+name, "+ "+name, pal) {
						ed.chatInput = ch.ID
					}
				}
			})
		}

		ui.Row(c).Wrap().Gap(6).Children(func() {
			if chipToggle(c, "trg-scope-any", "不限类型", ed.scopeMode == 0, pal) {
				ed.scopeMode = 0
			}
			if chipToggle(c, "trg-scope-dm", "仅私聊", ed.scopeMode == 1, pal) {
				ed.scopeMode = 1
			}
			if chipToggle(c, "trg-scope-grp", "仅群聊", ed.scopeMode == 2, pal) {
				ed.scopeMode = 2
			}
			if chipToggle(c, "trg-atme", "仅 @我", ed.atMe, pal) {
				ed.atMe = !ed.atMe
			}
			if chipToggle(c, "trg-bot", "仅机器人", ed.botOnly, pal) {
				ed.botOnly = !ed.botOnly
			}
			if chipToggle(c, "trg-card", "仅卡片", ed.cardOnly, pal) {
				ed.cardOnly = !ed.cardOnly
			}
		})

		ui.Row(c).Gap(8).Children(func() {
			ui.TextInputBase(c.Key("trg-contains"), &ed.contains).Label("关键词").Placeholder("正文包含关键词（可选）").
				FontSize(13).Padding(7, 9).Radius(7).Background(pal.sidebar).PlaceholderColor(pal.muted).Grow(1).MinWidth(0)
			ui.TextInputBase(c.Key("trg-regex"), &ed.regex).Label("正则").Placeholder("正则匹配（可选）").
				FontSize(13).Padding(7, 9).Radius(7).Background(pal.sidebar).PlaceholderColor(pal.muted).Grow(1).MinWidth(0)
		})

		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "触发动作").FontSize(12.5).TextColor(pal.muted)
			if chipToggle(c, "trg-act-exec", "执行命令", ed.actionType != "webhook", pal) {
				ed.actionType = "exec"
			}
			if chipToggle(c, "trg-act-hook", "Webhook", ed.actionType == "webhook", pal) {
				ed.actionType = "webhook"
			}
		})

		if ed.actionType == "webhook" {
			ui.TextInputBase(c.Key("trg-url"), &ed.webhookURL).Label("Webhook URL").Placeholder("https://example.com/hook").
				FontSize(13).Padding(7, 9).Radius(7).Background(pal.sidebar).PlaceholderColor(pal.muted).WidthPercent(100)
		} else {
			ui.TextInputBase(c.Key("trg-cmd"), &ed.cmdLine).Label("执行命令").Placeholder(`命令及参数，如: relay todo add "{{content}}"`).
				FontSize(13).Padding(7, 9).Radius(7).Background(pal.sidebar).PlaceholderColor(pal.muted).WidthPercent(100)
			ui.Text(c, "可用变量：{{content}} {{chat_name}} {{sender_name}} {{links.0}} {{match.1}}（同时通过 stdin 传入完整事件 JSON）").
				FontSize(11).TextColor(pal.muted)
		}

		advLabel := "展开高级选项（去重 / 冷却 / 门控）"
		if ed.showAdv {
			advLabel = "收起高级选项"
		}
		if toolText(c, "trg-adv-toggle", advLabel, advLabel, pal) {
			ed.showAdv = !ed.showAdv
		}
		if ed.showAdv {
			ui.Row(c).Gap(8).Children(func() {
				ui.TextInputBase(c.Key("trg-dedup"), &ed.dedupKey).Label("去重键").Placeholder("去重键模板（如 ticket-{{match.1}}）").
					FontSize(12.5).Padding(6, 8).Radius(7).Background(pal.sidebar).PlaceholderColor(pal.muted).Grow(1).MinWidth(0)
				ui.TextInputBase(c.Key("trg-cool"), &ed.cooldown).Label("冷却秒数").Placeholder("冷却秒数").
					FontSize(12.5).Padding(6, 8).Radius(7).Background(pal.sidebar).PlaceholderColor(pal.muted).Width(90)
			})
			ui.Row(c).Gap(6).Children(func() {
				if chipToggle(c, "trg-req-gate", "需开启 AI 值守开关", ed.requireGate, pal) {
					ed.requireGate = !ed.requireGate
				}
			})
		}

		if ed.errMsg != "" {
			ui.Text(c, ed.errMsg).FontSize(12).TextColor(pal.danger)
		}

		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Spacer(c)
			if action(c, "取消") {
				a.pane.triggerEd = triggerEditorState{}
				return
			}
			saveBtn := ui.ButtonBase(c.Key("trg-save")).Label("保存触发规则").Height(30).PaddingX(14).Radius(7).Background(pal.primary)
			saveBtn.Children(func() { ui.Text(c, "保存规则").FontSize(13).FontWeight(550).TextColor(white) })
			if saveBtn.Clicked() {
				a.saveTriggerFromEditor(cfg)
			}
		})
	})
}

func (a *App) saveTriggerFromEditor(cfg trigger.Config) {
	ed := &a.pane.triggerEd
	rule := trigger.Rule{
		ID:      ed.editingID,
		Name:    strings.TrimSpace(ed.name),
		Enabled: true,
		When: trigger.Match{
			Contains: strings.TrimSpace(ed.contains),
			Regex:    strings.TrimSpace(ed.regex),
			AtMe:     ed.atMe,
		},
		Guard: trigger.Guard{
			DedupKey:    strings.TrimSpace(ed.dedupKey),
			RequireGate: ed.requireGate,
		},
		Do: trigger.Action{
			Type: ed.actionType,
		},
	}
	if rule.ID == "" {
		rule.ID = trigger.NewID()
	}
	for _, token := range splitCSV(ed.chatInput) {
		if numericID(token) {
			rule.When.ChatIDs = append(rule.When.ChatIDs, token)
		} else {
			rule.When.ChatNames = append(rule.When.ChatNames, token)
		}
	}
	rule.When.SenderNames = splitCSV(ed.senderInput)
	if ed.scopeMode == 1 {
		v := true
		rule.When.IsDirect = &v
	} else if ed.scopeMode == 2 {
		v := false
		rule.When.IsDirect = &v
	}
	if ed.botOnly {
		v := true
		rule.When.SenderIsBot = &v
	}
	if ed.cardOnly {
		rule.When.MsgTypes = []int{14}
	}
	if cs := strings.TrimSpace(ed.cooldown); cs != "" {
		n, err := strconv.Atoi(cs)
		if err != nil || n < 0 {
			ed.errMsg = "冷却秒数必须是非负整数"
			return
		}
		rule.Guard.CooldownSec = n
	}
	if rule.Do.Type == "" {
		rule.Do.Type = "exec"
	}
	if rule.Do.Type == "exec" {
		args, err := trigger.ParseCommandLine(strings.TrimSpace(ed.cmdLine))
		if err != nil {
			ed.errMsg = err.Error()
			return
		}
		rule.Do.Cmd = args
	} else {
		rule.Do.URL = strings.TrimSpace(ed.webhookURL)
	}
	if err := rule.Validate(); err != nil {
		ed.errMsg = err.Error()
		return
	}
	replaced := false
	for i := range cfg.Rules {
		if cfg.Rules[i].ID == rule.ID {
			rule.Enabled = cfg.Rules[i].Enabled
			cfg.Rules[i] = rule
			replaced = true
			break
		}
	}
	if !replaced {
		cfg.Rules = append(cfg.Rules, rule)
	}
	if err := a.SaveTriggers(cfg); err != nil {
		ed.errMsg = err.Error()
		return
	}
	a.pane.triggerEd = triggerEditorState{}
}
