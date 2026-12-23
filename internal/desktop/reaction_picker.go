package desktop

import (
	"cmp"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"finch/internal/im"
	"github.com/egoist/mygo/ui"
)

type reactionChoice struct {
	key, name, search string
	quick             bool
}

// Keep the original case for writes. Several distinct Feishu reactions share
// a Unicode fallback, and neither that character nor the label is a wire ID.
var reactionChoices = sync.OnceValue(func() []reactionChoice {
	sheet := installedEmoji()
	var names map[string]struct {
		Chinese string `json:"zh-CN"`
		English string `json:"en-US"`
	}
	var keys []string
	if sheet != nil {
		keys = slices.Clone(sheet.keys)
		if raw, err := os.ReadFile(filepath.Join(emojiDir, "emojiKeyToI18n.json")); err == nil {
			_ = json.Unmarshal(raw, &names)
		}
	} else {
		keys = strings.Fields(`
SMILE BLUSH SMIRK LOL LOVE WINK PROUD WITTY SMART SCOWL SOB CRY ERROR NOSEPICK HAUGHTY
SLAP SPITBLOOD TOASTED DULL INNOCENTSMILE JOYFUL WOW TRICK YEAH ENOUGH TEARS EMBARRASSED
KISS SMOOCH DROOL OBSESSED TEASE SHOWOFF COMFORT PRAISE STRIVE XBLUSH SILENT WHAT FROWN
SHY DIZZY LOOKDOWN CHUCKLE WAIL CRAZY WHIMPER HUG BLUBBER WRONGED HUSKY SHHH SMUG ANGRY
HAMMER SHOCKED TERROR PETRIFIED SKULL SWEAT SPEECHLESS SLEEP DROWSY YAWN SICK PUKE HEADSET
EatingFood MeMeMe Sigh Typing Lemon Get LGTM OnIt OneSecond VRHeadset YouAreTheBest SALUTE
SHAKE HIGHFIVE ThumbsDown TONGUE EYESCLOSED CALF BEAR BULL RAINBOWPUKE ROSE HEARTBROKEN
POOP LIPS BEER CAKE GIFT CUCUMBER Drumstick Pepper BubbleTea Coffee Yes No CheckMark
CrossMark MinusOne Hundred Pin Alarm Loudspeaker Trophy BOMB Music XmasTree Snowman
XmasHat FIREWORKS REDPACKET FORTUNE LUCK FIRECRACKER Soccer Basketball MoonRabbit Mooncake
Partying BeamingFace Delighted ColdSweat ThanksFace SaluteFace Shrug ClownFace HappyDragon
MUSCLE APPLAUSE FISTBUMP JIAYI
`)
	}
	// Faces and gestures first. Keep skin tones and status variants together
	// near the bottom instead of interrupting the main grid.
	rank := func(k string) int {
		switch {
		case k == "":
			return 5
		case strings.HasPrefix(k, "General") || strings.HasPrefix(k, "Status"):
			return 4
		case strings.HasPrefix(k, "Medium") || strings.HasPrefix(k, "Light") || strings.HasPrefix(k, "Dark"):
			return 3
		case k[0] >= '0' && k[0] <= '9':
			return 2
		case k != strings.ToUpper(k):
			return 1
		}
		return 0
	}
	slices.SortFunc(keys, func(a, b string) int {
		if n := rank(a) - rank(b); n != 0 {
			return n
		}
		return strings.Compare(a, b)
	})
	aliases := map[string]string{
		"GLANCE": "狗头 哈士奇 小狗 二哈", "BLACKFACE": "黑脸 黑月亮", "FullMoonFace": "黄脸 黄月亮",
		"OnIt": "在做了 处理中", "OneSecond": "稍等 等一下", "JIAYI": "+1 加一", "THUMBSUP": "点赞 大拇指", "THANKS": "谢谢 感谢",
	}
	var out []reactionChoice
	seen := map[string]bool{}
	for _, key := range slices.Concat(quickReactions, keys) {
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		n := names[key]
		name := cmp.Or(n.Chinese, n.English, key)
		search := strings.ToLower(strings.Join([]string{key, name, n.English, im.Emoji(key), aliases[key]}, " "))
		out = append(out, reactionChoice{key, name, search, len(out) < len(quickReactions)})
	}
	return out
})

type reactionPicker struct {
	target        messageRef
	query, filter string
	items         []reactionChoice
	list          ui.ListState
}

func (p *reactionPicker) matches() []reactionChoice {
	q := strings.ToLower(strings.TrimSpace(p.query))
	if p.items == nil || p.filter != q {
		p.filter = q
		p.list = ui.ListState{}
		p.items = p.items[:0]
		for _, r := range reactionChoices() {
			if strings.Contains(r.search, q) {
				p.items = append(p.items, r)
			}
		}
	}
	return p.items
}

func (a *App) reactionPicker(c *ui.Context, anchor ui.Element, m im.Message) {
	p := &a.chat.responses.picker
	pal := colors(c)
	open := true
	var chosen string
	ui.PopoverBase(c.Key("reaction-grid"), anchor, &open, func(panel ui.Element) {
		_, h := c.Size()
		panel.Width(300).Height(min(282, h*.53)).Gap(7).Padding(9).Radius(12).Background(pal.canvas).Border(1, pal.rule).Shadow(0, 5, 20, 0, ui.RGBA(0, 0, 0, .18))
		ui.Row(c).AlignItems(ui.Center).Gap(4).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(6).Grow(1).MinWidth(0).Padding(6, 9).Radius(7).Background(pal.sidebar).Children(func() {
				symbol(c, "magnifyingglass", 13, pal.muted)
				ui.TextInputBase(c.Key("reaction-search"), &p.query).Label("搜索回应表情").Placeholder("搜索表情").PlaceholderColor(pal.muted).TextColor(pal.ink).FontSize(13).AutoFocus().Grow(1).MinWidth(0)
			})
			if tool(c, "关闭表情回应", "xmark", false) {
				open = false
			}
		})
		items := p.matches()
		if len(items) == 0 {
			ui.Text(c, "没有匹配的表情").FontSize(13).TextColor(pal.muted).AlignSelf(ui.Center).MarginY(45)
			return
		}
		const cols = 8
		ui.List(c.Key(p.filter), &p.list, (len(items)+cols-1)/cols, func(i int) {
			start := i * cols
			if start == len(quickReactions) && p.filter == "" {
				ui.Box(c).Height(1).Background(pal.rule).Margin(5, 3)
			}
			ui.Row(c).Gap(1).Height(35).Children(func() {
				for _, r := range items[start:min(start+cols, len(items))] {
					label := r.name
					if r.quick {
						label = im.Emoji(r.key)
					}
					mine := a.reacted(m, r.key)
					tip := r.name
					if mine {
						tip += " · 点击取消"
					}
					b := ui.ButtonBase(c.Key(r.key)).Size(33, 33).Radius(7).Center().Tooltip(tip).Label("回应 " + label).Selected(mine)
					if mine {
						b.Background(pal.selected)
					} else if b.Hovered() {
						b.Background(pal.hover)
					}
					b.Children(func() { drawEmoji(c, r.key, 23) })
					if b.Clicked() {
						chosen = r.key
					}
				}
			})
		}).Grow(1).Basis(0).MinHeight(0)
	})
	if !open || chosen != "" {
		*p = reactionPicker{}
	}
	if chosen != "" {
		a.react(m, chosen)
	}
}
