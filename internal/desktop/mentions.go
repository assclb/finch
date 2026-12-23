package desktop

import (
	"slices"
	"strings"

	"finch/internal/im"
	"github.com/egoist/mygo/ui"
)

const (
	previewAll = "preview-all"
	mentionAll = "all"
)

func detectMentionTrigger(input ui.Element, draft string) (prefix, query string, ok bool) {
	lo, hi := input.TextSelection()
	if lo != hi || lo < 1 {
		return "", "", false
	}
	text := []rune(draft)
	if lo > len(text) {
		return "", "", false
	}
	for i := lo - 1; i >= 0 && lo-i <= 16; i-- {
		if text[i] == '@' || text[i] == '＠' {
			if i > 0 && strings.ContainsRune("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789._-", text[i-1]) {
				return "", "", false
			}
			return string(text[i:lo]), string(text[i+1 : lo]), true
		}
		if strings.ContainsRune(" \n\t，。！？,;:、", text[i]) {
			return "", "", false
		}
	}
	return "", "", false
}

// Typing @ keeps focus in the draft. The toolbar also opens a searchable
// picker, without consuming text at the insertion point.
func (a *App) trackMention(input ui.Element, p *contact) {
	p.mentions = slices.DeleteFunc(p.mentions, func(m im.Mention) bool {
		return !strings.Contains(p.draft, "@"+m.Name)
	})
	prevQuery := a.input.mentionQuery
	if a.input.mentionPrefix != "" {
		a.input.dismissPicker()
	}
	if prefix, query, ok := detectMentionTrigger(input, p.draft); ok {
		a.input.picker = "mention"
		a.input.mentionPrefix = prefix
		a.input.mentionQuery = query
		if query != prevQuery {
			a.input.mentionIndex = 0
		}
	}
}

func (a *App) mentionPicker(c *ui.Context) string {
	return a.renderMentionPicker(c, "main", 20, a.input.mentionPrefix, &a.input.mentionQuery, &a.input.mentionIndex, &a.input.mentionConfirm, func(who colleague) {
		a.people[a.active].addMention(who)
		a.input.picker = ""
		a.input.mentionIndex = 0
		a.input.mentionConfirm = false
	})
}

func (a *App) mentionCandidates(query string) []colleague {
	people := a.groupMembers()
	var list []colleague
	if contains("所有人", query) {
		if a.live == nil {
			list = append(list, colleague{id: previewAll, name: "所有人", team: "本地预览 · " + number(len(people)-1) + " 人"})
		} else if p := a.people[a.active]; p != nil && p.members > 1 {
			list = append(list, colleague{id: mentionAll, name: "所有人", team: "提醒群内全部成员 · " + number(p.members) + " 人"})
		}
	}
	for _, who := range people {
		if who.chat == "notes" || (a.live != nil && !validMentionID(who.id)) || !who.matches(query) {
			continue
		}
		list = append(list, who)
	}
	return list
}

func (a *App) renderMentionPicker(c *ui.Context, keyPrefix string, marginX float32, prefix string, query *string, index *int, confirm *bool, onPick func(colleague)) string {
	pal := colors(c)
	var picked string
	if !a.canMention() {
		return ""
	}
	a.ensureChatRoster(a.active)
	candidates := a.mentionCandidates(*query)
	loading, _ := a.rosterState(a.active)
	if len(candidates) == 0 {
		*index = 0
		*confirm = false
	} else {
		if *index < 0 {
			*index = len(candidates) - 1
		} else if *index >= len(candidates) {
			*index = 0
		}
	}
	if *confirm && len(candidates) > 0 {
		*confirm = false
		chosen := candidates[*index]
		onPick(chosen)
		return "@" + chosen.name + " "
	}
	_, height := c.Size()
	box := ui.Column(c.Key("mention-box-"+keyPrefix)).Margin(0, marginX, 6).Padding(6).Gap(4).Background(pal.sidebar).Border(1, pal.rule).Radius(10).Shrink(0)
	box.Children(func() {
		submitted := false
		pad := float32(12)
		if prefix == "" {
			pad += 34
			hint := "搜索群成员、部门或职位（↑↓ 选择，Enter 确认）"
			if a.live != nil {
				hint = "搜索群成员（↑↓ 选择，Enter 确认）"
			}
			oldQ := *query
			filterInput := ui.TextInputBase(c.Key("mentionFilter-"+keyPrefix), query).Label("筛选提及成员").Placeholder(hint).Padding(6, 9).Radius(6).Background(pal.search).FontSize(13).AutoFocus()
			filterInput.OnTextKey(func(k ui.TextKey) bool {
				switch k.Key {
				case ui.KeyUp:
					if len(candidates) > 0 {
						*index--
						if *index < 0 {
							*index = len(candidates) - 1
						}
						c.Invalidate()
					}
					return true
				case ui.KeyDown:
					if len(candidates) > 0 {
						*index++
						if *index >= len(candidates) {
							*index = 0
						}
						c.Invalidate()
					}
					return true
				case ui.KeyTab:
					if len(candidates) > 0 {
						*confirm = true
						c.Invalidate()
						return true
					}
				}
				return false
			})
			if *query != oldQ {
				*index = 0
			}
			submitted = filterInput.Submitted()
		}
		ui.Scroll(c.Key(keyPrefix+"-"+*query)).Grow(1).MinHeight(0).Gap(2).Children(func() {
			for idx, who := range candidates {
				selected := idx == *index
				b := ui.ButtonBase(c.Key(keyPrefix+"-"+who.id)).Label("@" + a.memberLabel(who)).Height(34).PaddingX(8).Gap(10).Shrink(0).AlignItems(ui.Center).Justify(ui.Start).Radius(7).KeepFocus()
				if selected {
					b.Background(pal.selected)
				} else if b.Hovered() {
					b.Background(pal.hover)
				}
				b.Children(func() {
					if who.id == previewAll || who.id == mentionAll {
						symbol(c, "person.2.fill", 20, pal.blue)
					} else {
						a.avatar(c, "", who.name, a.members.people[who.id].AvatarURL, 24, false)
					}
					ui.Text(c, who.name).FontSize(13).FontWeight(550).MinWidth(0).MaxLines(1)
					ui.Text(c, who.team).FontSize(12).TextColor(pal.muted).MaxLines(1).MinWidth(0)
				})
				if b.Clicked() || (submitted && selected) {
					onPick(who)
					picked = "@" + who.name + " "
				}
			}
			box.Height(min(198, height*.30, pad+36*float32(max(len(candidates), 1))))
			if len(candidates) == 0 {
				empty := "没有匹配的群成员"
				if loading {
					empty = "正在加载群成员…"
				}
				ui.Text(c, empty).FontSize(13).TextColor(pal.muted).Margin(10)
			}
		})
	})
	return picked
}
