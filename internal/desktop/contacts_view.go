package desktop

import (
	"github.com/egoist/mygo/ui"
	"strings"
)

func (a *App) showProfile(who colleague) {
	name, query := a.pane.name, a.pane.query
	if name == "个人资料" {
		name, query = a.pane.profileReturn, a.pane.profileFilter
	}
	a.selectPanel("个人资料")
	a.pane.profile = who
	a.pane.profileReturn, a.pane.profileFilter = name, query
}

func (a *App) backFromProfile() {
	name, query := a.pane.profileReturn, a.pane.profileFilter
	a.selectPanel(name)
	a.pane.query = query
}

func (a *App) profileView(c *ui.Context) {
	pal := colors(c)
	who := a.pane.profile
	ui.Scroll(c).Grow(1).Gap(16).Children(func() {
		ui.Row(c).Padding(22).Gap(18).Radius(14).Background(pal.sidebar).AlignItems(ui.Center).Children(func() {
			a.avatar(c, "", who.name, "", 68, false)
			ui.Column(c).Gap(7).Children(func() {
				ui.Text(c, who.name).FontSize(21).FontWeight(650)
				ui.Text(c, who.team+"  ·  "+who.role).FontSize(14).TextColor(pal.muted)
			})
		})
		ui.Row(c).Gap(10).Children(func() {
			label := "发消息"
			if who.chat == "notes" {
				label = "打开我的笔记"
			}
			b := ui.ButtonBase(c).Label(label).Height(34).PaddingX(18).Radius(8).Background(pal.primary).Gap(6).AlignItems(ui.Center)
			if b.Hovered() {
				b.Background(pal.primaryHover)
			}
			b.Children(func() {
				symbol(c, "bubble.left.fill", 14, white)
				ui.Text(c, label).TextColor(white).FontSize(14).FontWeight(550)
			})
			if b.Clicked() {
				a.startDirect(who)
			}
			if a.pane.profileReturn == "会话信息" && who.chat != "notes" && a.people[a.active].members > 1 && action(c, "在群里 @"+who.name) {
				a.appendMention(who)
			}
		})
		ui.Text(c, "共同群聊").FontSize(14).FontWeight(600)
		for _, row := range a.chats {
			for _, member := range roster(row.ID) {
				if member.id != who.id {
					continue
				}
				b := ui.ButtonBase(c.Key(row.ID)).Label("打开群聊 " + row.Name).Height(48).Shrink(0).Justify(ui.Start).AlignItems(ui.Center).Gap(12).Radius(8).PaddingX(10)
				if b.Hovered() {
					b.Background(pal.hover)
				}
				b.Children(func() {
					a.chatAvatar(c, row.ID, 32, true)
					ui.Text(c, row.Name).FontSize(14)
					ui.Spacer(c)
					symbol(c, "chevron.right", 12, pal.muted)
				})
				if b.Clicked() {
					a.sidebar.query = ""
					a.sidebar.filter = 0
					a.choose(row.ID)
				}
				break
			}
		}
	})
}

func (a *App) personRow(c *ui.Context, who colleague, group bool) {
	pal := colors(c)
	ui.Row(c.Key(who.id)).Height(52).Shrink(0).AlignItems(ui.Center).Gap(8).Children(func() {
		b := ui.ButtonBase(c).Label("查看资料 " + who.name).Height(50).MinWidth(0).Grow(1).Justify(ui.Start).AlignItems(ui.Center).Gap(10).PaddingX(8).Radius(8)
		if b.Hovered() {
			b.Background(pal.hover)
		}
		b.Children(func() {
			a.avatar(c, "", who.name, "", 34, false)
			ui.Column(c).Gap(3).MinWidth(0).Grow(1).Children(func() {
				ui.Text(c, who.name).FontSize(14).FontWeight(550).MaxLines(1)
				ui.Text(c, who.team+" · "+who.role).FontSize(12).TextColor(pal.muted).MaxLines(1)
			})
		})
		if b.Clicked() {
			a.showProfile(who)
		}
		if who.chat == "notes" {
			return
		}
		if group && tool(c, "提及 "+who.name, "at", false) {
			a.appendMention(who)
		}
		if tool(c, "私聊 "+who.name, "bubble.left", false) {
			a.startDirect(who)
		}
	})
}

func (a *App) peopleList(c *ui.Context, group bool) {
	pal := colors(c)
	people := directory
	label := "搜索联系人"
	if group {
		people = roster(a.active)
		label = "搜索群成员"
		ui.Text(c, "群成员  "+number(len(people))).FontSize(14).FontWeight(600)
	}
	field := ui.TextInputBase(c.Key(label), &a.pane.query).Label(label).Placeholder(label + "、部门或职位").FontSize(14).Padding(10).Radius(8).Background(pal.sidebar).PlaceholderColor(pal.muted)
	if !group {
		field.AutoFocus()
	}
	var matches []colleague
	for _, who := range people {
		if who.matches(a.pane.query) {
			matches = append(matches, who)
		}
	}
	if field.Submitted() && len(matches) > 0 {
		a.showProfile(matches[0])
		return
	}
	if !group {
		ui.Text(c, "本地示例联系人  ·  "+number(len(matches))+" 人").FontSize(13).TextColor(pal.muted)
	}
	ui.Scroll(c.Key(a.pane.query)).Grow(1).MinHeight(0).Gap(2).Children(func() {
		if len(matches) == 0 {
			ui.Text(c, "没有找到匹配的成员").TextColor(pal.muted).FontSize(13).MarginY(16).AlignSelf(ui.Center)
		}
		for _, who := range matches {
			a.personRow(c, who, group)
		}
	})
}

func (a *App) appendMention(who colleague) {
	p := a.people[a.active]
	p.addMention(who)
	if p.draft != "" && !strings.HasSuffix(p.draft, " ") && !strings.HasSuffix(p.draft, "\n") {
		p.draft += " "
	}
	p.draft += "@" + who.name + " "
	a.selectPanel("")
	a.input.picker = ""
	a.input.focusDraft = true
}

func (a *App) profileAvatar(c *ui.Context, who colleague, size float32) {
	b := ui.ButtonBase(c).Size(size, size).Shrink(0).Label("打开名片 " + who.name).Tooltip("查看 " + who.name + " 的资料")
	b.Children(func() { a.avatar(c, "", who.name, "", size, false) })
	if b.Clicked() {
		a.showProfile(who)
	}
}
