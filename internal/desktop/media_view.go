package desktop

import (
	"fmt"
	"slices"
	"strings"

	"finch/internal/im"
	"github.com/egoist/mygo/ui"
)

func (a *App) attachmentCard(c *ui.Context, slotKey string, f *localAsset, bg ui.Color) {
	pal := colors(c)
	if f.ref.Image {
		if img := a.media.thumb(f); img != nil {
			w, h := img.Size()
			scale := min(float32(1), 240/float32(w), 160/float32(h))
			b := ui.ButtonBase(c).Label("查看图片 "+f.ref.Name).Size(max(28, float32(w)*scale), max(28, float32(h)*scale)).Radius(10).Clip()
			if bg == pal.focusedMessage {
				b.Border(3, pal.blue)
			}
			animate := !a.hidden && !a.prefs.PauseAnimations &&
				(a.WindowFocused == nil || a.WindowFocused()) &&
				b.InViewMargin(20)
			player := a.media.motion.playerFor(c, slotKey, f, animate, a.wakeMedia)
			b.Children(func() {
				if player != nil {
					ui.Video(c, player).Fill().Fit(ui.Contain)
				} else {
					ui.Image(c, img).Fill().Fit(ui.Contain)
				}
			})
			if b.Clicked() {
				a.showAsset(f)
			}
			return
		}
	}
	ui.Row(c).AlignItems(ui.Center).Padding(10, 12).Gap(6).Radius(10).Background(bg).Children(func() {
		b := ui.ButtonBase(c).Label("查看文件 " + f.ref.Name).Gap(10).AlignItems(ui.Center)
		icon := "doc.text.fill"
		meta := sizeLabel(f.ref.Size)
		if playableName(f.ref.Name) || strings.HasPrefix(f.ref.MIME, "video/") {
			icon = "play.rectangle.fill"
			if dur := formatMediaDuration(f.ref.Duration); dur != "" {
				meta = dur + " · " + meta
			}
		}
		b.Children(func() {
			symbol(c, icon, 26, pal.blue)
			ui.Column(c).Width(155).Gap(3).Children(func() {
				ui.Text(c, f.ref.Name).MaxLines(1).TextColor(pal.ink).FontSize(14).FontWeight(550)
				ui.Text(c, meta).TextColor(pal.muted).FontSize(12)
			})
		})
		if b.Clicked() {
			a.showAsset(f)
		}
		if tool(c, "快速预览 "+f.ref.Name, "eye", false) {
			a.quickLookAsset(f)
		}
		if tool(c, "用默认应用打开 "+f.ref.Name, "arrow.up.forward.app", false) {
			a.openAssetWithApp(f)
		}
		if tool(c, "另存 "+f.ref.Name, "square.and.arrow.down", false) {
			a.saveAsset(f)
		}
	})
}

func (a *App) attachmentDrafts(c *ui.Context, p *contact, hasText bool) {
	pal := colors(c)
	if len(p.attachments) == 0 {
		return
	}
	ui.Row(c.Key("att-bar")).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
		remove := -1
		if len(p.attachments) == 1 {
			f := p.attachments[0]
			b := ui.ButtonBase(c.Key(f.ref.Key)).Label("预览附件 "+f.ref.Name).Tooltip(f.ref.Name+" · "+sizeLabel(f.ref.Size)).
				Size(44, 44).Radius(7).Clip().Background(pal.sidebar).Border(1, pal.rule).Center().KeepFocus()
			b.Children(func() {
				if f.ref.Image {
					if img := a.media.thumb(f); img != nil {
						ui.Image(c, img).Fill().Fit(ui.Cover)
						return
					}
				}
				symbol(c, "doc.text", 20, pal.blue)
			})
			if b.Clicked() {
				a.showAsset(f)
			}
			ui.Column(c.Key("att-single-meta")).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(c, f.ref.Name).FontSize(13).TextColor(pal.ink).MaxLines(1)
				meta := sizeLabel(f.ref.Size)
				if hasText {
					if a.live != nil && f.ref.Image && len(p.emoji.runs) == 0 {
						meta += " · 图文混排发送"
					} else {
						meta += " · 分条发送"
					}
				}
				ui.Text(c, meta).FontSize(11.5).TextColor(pal.muted).MaxLines(1)
			})
			if toolButton(c, "移除附件", "xmark", false).KeepFocus().Clicked() {
				remove = 0
			}
		} else {
			edge := float32(40)
			if len(p.attachments) > 5 {
				edge = 34
			}
			for i, f := range p.attachments {
				ui.Row(c.Key("att-chip-"+f.ref.Key)).AlignItems(ui.Center).Gap(4).Padding(3, 4, 3, 3).
					Radius(8).Background(pal.sidebar).Border(1, pal.rule).Children(func() {
					b := ui.ButtonBase(c.Key(f.ref.Key)).Label("预览附件 "+f.ref.Name).Tooltip(f.ref.Name+" · "+sizeLabel(f.ref.Size)).
						Size(edge, edge).Radius(6).Clip().Background(pal.composer).Center().KeepFocus()
					b.Children(func() {
						if f.ref.Image {
							if img := a.media.thumb(f); img != nil {
								ui.Image(c, img).Fill().Fit(ui.Cover)
								return
							}
						}
						symbol(c, "doc.text", 18, pal.blue)
					})
					if b.Clicked() {
						a.showAsset(f)
					}
					if !f.ref.Image {
						ui.Text(c, f.ref.Name).FontSize(12).TextColor(pal.ink).MaxWidth(96).MaxLines(1)
					}
					rm := ui.ButtonBase(c.Key("rm-"+f.ref.Key)).Label("移除附件 "+f.ref.Name).Tooltip("移除 "+f.ref.Name).
						Size(20, 20).Radius(5).Center().KeepFocus()
					rmCol := pal.muted
					if rm.Hovered() {
						rm.Background(pal.hover)
						rmCol = pal.ink
					}
					rm.Children(func() { symbol(c, "xmark", 10, rmCol) })
					if rm.Clicked() {
						remove = i
					}
				})
			}
			ui.Spacer(c)
			modeLabel := "分条发送"
			if a.live != nil && hasText && allImageAssets(p.attachments) && len(p.emoji.runs) == 0 {
				modeLabel = "图文混排发送"
			}
			ui.Text(c.Key("att-count"), fmt.Sprintf("%d 个附件 · %s", len(p.attachments), modeLabel)).TextColor(pal.muted).FontSize(11.5)
			if toolButton(c, "清空附件", "xmark", false).KeepFocus().Clicked() {
				for _, f := range p.attachments {
					a.media.remove(f.ref.Key)
				}
				p.attachments = nil
			}
		}
		if remove >= 0 && remove < len(p.attachments) {
			a.media.remove(p.attachments[remove].ref.Key)
			p.attachments = slices.Delete(p.attachments, remove, remove+1)
		}
	})
}

func (a *App) assetView(c *ui.Context, w, h float32) {
	pal := colors(c)
	m := &a.media
	f := a.display.asset
	closeView := func() { a.closeViewer(); a.problem = "" }
	if c.Shortcut(0, ui.KeyEscape) {
		closeView()
		return
	}
	if !f.ref.Image && !playable(f) && c.Shortcut(0, ui.KeySpace) {
		a.quickLookAsset(f)
	}
	ui.Column(c).Fill().Background(pal.sidebar).Children(func() {
		ui.Row(c).Height(56).AlignItems(ui.Center).Padding(0, 18, 0, 90).Gap(12).DragWindow().Children(func() {
			ui.Text(c, f.ref.Name).Grow(1).MinWidth(0).MaxLines(1).FontWeight(600).TextColor(pal.ink)
			info := sizeLabel(f.ref.Size)
			if f.ref.Image {
				info = fmt.Sprintf("%d × %d   ·   %s", f.ref.Width, f.ref.Height, info)
			}
			ui.Text(c, info).FontSize(12).TextColor(pal.muted)
			if p := a.people[a.active]; p != nil {
				if i := slices.Index(p.attachments, f); i >= 0 && tool(c, "移除附件", "trash", false) {
					p.attachments = slices.Delete(p.attachments, i, i+1)
					m.remove(f.ref.Key)
					closeView()
					return
				}
			}
			if f.ref.Image && (tool(c, "复制图片", "doc.on.doc", false) || c.Shortcut(ui.Cmd, ui.KeyC)) {
				a.copyImage(c, f)
			}
			if f.ref.Image && a.RecognizeImage != nil && tool(c, "提取文字", "text.viewfinder", false) {
				a.recognizeAsset(f)
			}
			if f.ref.Image && a.PinImage != nil && tool(c, "独立悬浮窗", "macwindow.on.rectangle", false) {
				a.pinAsset(f, true)
			}
			if !f.ref.Image && tool(c, "快速预览", "eye", false) {
				a.quickLookAsset(f)
			}
			if tool(c, "用默认应用打开", "arrow.up.forward.app", false) {
				a.openAssetWithApp(f)
			}
			if tool(c, "在 Finder 中显示", "folder", false) {
				a.revealAssetInFinder(f)
			}
			if tool(c, "另存为", "square.and.arrow.down", false) {
				a.saveAsset(f)
			}
			if tool(c, "返回会话 Esc", "xmark", false) {
				closeView()
			}
		})
		if a.display.asset == nil {
			return
		}
		ui.Column(c).Grow(1).Center().Gap(14).Children(func() {
			if a.display.player != nil || a.display.bitmap != nil {
				a.viewerContent(c, f, w, h)
			} else if !f.ref.Image {
				symbol(c, "doc.text.fill", 64, pal.blue)
				ui.Text(c, f.ref.Name).MaxWidth(w - 120).MaxLines(3).FontSize(18).FontWeight(600).TextColor(pal.ink)
				ui.Text(c, f.ref.MIME+"  ·  "+sizeLabel(f.ref.Size)).FontSize(13).TextColor(pal.muted)
				ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
					if playable(f) {
						if action(c, "播放") {
							a.playFile(f)
						}
					} else if action(c, "快速预览 (Space)") {
						a.quickLookAsset(f)
					}
					if action(c, "默认应用打开") {
						a.openAssetWithApp(f)
					}
					if action(c, "Finder 显示") {
						a.revealAssetInFinder(f)
					}
					b := ui.ButtonBase(c).Label("保存文件").Background(pal.primary).Radius(8).Padding(9, 20)
					b.Children(func() { ui.Text(c, "另存为…").FontSize(14).TextColor(white) })
					if b.Clicked() {
						a.saveAsset(f)
					}
				})
			}
			if m.status != "" {
				ui.Text(c, m.status).TextColor(pal.muted)
			}
			if a.problem != "" {
				ui.Text(c, a.problem).TextColor(pal.danger)
			}
		})
	})
}

func sizeLabel(n int64) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	if n < 1<<20 {
		return fmt.Sprintf("%.1f KB", float64(n)/1024)
	}
	return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
}

func (a *App) messageAsset(c *ui.Context, m im.Message, bg ui.Color) bool {
	if m.Type == im.AudioMessage && m.Attachment != nil {
		a.voiceBubble(c, m, bg, min(float32(360), max(float32(180), a.chat.width-180)))
		return true
	}
	pal := colors(c)
	if f := a.asset(m); f != nil {
		a.attachmentCard(c, m.ChatID+":"+m.ID+":"+f.ref.Key, f, bg)
		return true
	}
	if a.live == nil {
		return false
	}
	source, ok := a.live.api.(mediaSource)
	if !ok {
		return false
	}
	if m.Attachment.Image && a.autoImage(c, source, m, bg) {
		return true
	}
	icon := "arrow.down.circle"
	label := "下载并查看 " + m.Content
	if m.Type == im.VideoMessage {
		icon = "play.rectangle.fill"
		if dur := formatMediaDuration(m.Attachment.Duration); dur != "" {
			label = "下载并播放 " + m.Content + " (" + dur + ")"
		}
	}
	b := ui.ButtonBase(c).Label(label).Background(bg).Radius(9).Padding(10, 12).Gap(8).AlignItems(ui.Center)
	b.Children(func() {
		symbol(c, icon, 18, pal.blue)
		ui.Text(c, label).MaxWidth(240).MaxLines(2).TextColor(pal.ink).FontSize(14)
	})
	if b.Clicked() {
		a.download(source, m)
	}
	return true
}
