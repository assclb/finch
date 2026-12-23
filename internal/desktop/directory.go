package desktop

import (
	"slices"
	"strings"
	"time"

	"finch/internal/preview"
	"finch/internal/im"
	"finch/internal/im/storage"
)

// All entries below are synthetic. The chat key is independent of the display
// name so an existing conversation is always reused.
type colleague struct {
	id, chat, name, team, role string
}

func (p colleague) matches(term string) bool {
	return contains(p.name+" "+p.team+" "+p.role, term)
}

var directory = buildDirectory()

func buildDirectory() []colleague {
	people := []colleague{
		{"101", "lin", "林小满", "设计部", "产品设计师"},
		{"102", "yang", "陆扬", "研发部", "客户端工程师"},
		{"103", "xu", "许知夏", "设计部", "插画师"},
		{"104", "zhou", "周闻", "产品部", "产品经理"},
		{"105", "dm-105", "陈一宁", "设计部", "交互设计师"},
		{"106", "dm-106", "沈星河", "研发部", "前端工程师"},
		{"107", "dm-107", "苏青", "产品部", "用户研究员"},
	}
	for _, batch := range []struct {
		team, role, names string
	}{
		{"研发部", "软件工程师", "温言 江遥 林清远 赵辰 陈晖 顾宁 程乐"},
		{"研发部", "测试工程师", "付晨 施航 王宁 钟越"},
		{"设计部", "视觉设计师", "余心悦 唐棠 秦予 张夏 冯嘉"},
		{"产品部", "产品经理", "高原 王婧 韩嘉 方远 周茗"},
		{"运营部", "内容运营", "许安安 朱露 赵宁 陶然 吴晓彤 陆明 金泽 沈清 乔叶"},
		{"市场部", "市场专员", "宋瑶 夏舟 包佳怡 彭沐 苏淼 薛言 谢维 梁琪"},
		{"客户服务部", "客户顾问", "马文 孙可可 李南 孟凡 蔡明 何茜"},
		{"综合部", "行政专员", "邵敏 杨颖 胡悦 林蔚"},
	} {
		for _, name := range strings.Fields(batch.names) {
			id := number(101 + len(people))
			people = append(people, colleague{id, "dm-" + id, name, batch.team, batch.role})
		}
	}
	return append(people, colleague{preview.SelfID, "notes", "我", "产品部", "产品经理"})
}

func colleagueByChat(chat string) (colleague, bool) {
	for _, p := range directory {
		if p.chat == chat {
			return p, true
		}
	}
	return colleague{}, false
}

func roster(id string) []colleague {
	var indexes []int
	switch id {
	case "studio":
		indexes = []int{0, 1, 2, 3, 4, 5, 6}
	case "release":
		indexes = []int{1, 0, 2, 3, 5, 7, 8, 9, 10, 11, 12, 13, 14, 15}
	case "coffee":
		indexes = []int{3, 0, 2, 8, 17}
	case "club":
		indexes = []int{1, 3, 5, 6, 10, 15, 16, 20, 21, 28, 34}
	case "team":
		return directory
	default:
		return nil
	}
	people := make([]colleague, 0, len(indexes)+1)
	for _, i := range indexes {
		people = append(people, directory[i])
	}
	return append(people, directory[len(directory)-1])
}

func (a *App) startDirect(who colleague) {
	if a.live != nil {
		return
	}
	if a.people[who.chat] == nil {
		a.people[who.chat] = &contact{name: who.name, members: 1, started: time.Now().Unix()}
		a.restoreEmptyChats()
		a.order()
	}
	a.sidebar.query, a.sidebar.filter = "", 0
	a.choose(who.chat)
	a.input.focusDraft = true
}

// SQLite derives chat summaries from messages. Never synthesize an incoming
// message just to show an empty chat or its first draft.
func (a *App) restoreEmptyChats() {
	for id, p := range a.people {
		if p.started == 0 || slices.ContainsFunc(a.chats, func(s storage.ChatSummary) bool { return s.ID == id }) {
			continue
		}
		a.chats = append(a.chats, storage.ChatSummary{ID: id, Name: p.name, Type: im.Direct})
	}
}

func (a *App) chatTime(row storage.ChatSummary) int64 {
	if row.Last.ID == "" {
		return a.people[row.ID].started
	}
	return row.Last.Created
}

func (p *contact) addMention(who colleague) {
	for _, m := range p.mentions {
		if m.UserID == who.id {
			return
		}
	}
	p.mentions = append(p.mentions, im.Mention{Name: who.name, UserID: who.id})
}
