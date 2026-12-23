package desktop

import (
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf16"

	"finch/internal/im"
	"github.com/egoist/mygo/ui"
)

// The picker supplies rich-text keys. Keyboard input and paste do not.
var composerEmoji = []string{"Thumbsup", "Applaud", "Shake", "OK", "Laugh", "Partying", "Heart", "Party", "Coffee", "Glance", "BlackFace", "FullMoonFace", "Thanks", "Fighting", "Hundred", "Done", "Thinking", "Facepalm", "Lol", "Embarrassed", "Hug", "Tears", "Sob", "Fire"}

// officialEmojiOrder mirrors Official Feishu's emoji panel categories:
// top favorites -> faces & emotions -> gestures & workplace -> food, objects & holidays.
var officialEmojiOrder = []string{
	// Faces & emotions
	"SMILE", "BLUSH", "CHUCKLE", "JOYFUL", "INNOCENTSMILE", "Delighted", "BeamingFace",
	"WINK", "PROUD", "SHOWOFF", "WITTY", "SMART", "SMIRK", "SMUG", "TEASE", "TRICK",
	"LOVE", "KISS", "SMOOCH", "BIGKISS", "OBSESSED", "DROOL", "SHY", "XBLUSH",
	"COMFORT", "CRY", "WAIL", "BLUBBER", "WRONGED", "WHIMPER", "ThanksFace", "SaluteFace",
	"Shrug", "ClownFace", "CRAZY", "ANGRY", "SCOWL", "HAUGHTY", "LOOKDOWN", "SLIGHT",
	"NOSEPICK", "DULL", "DULLSTARE", "EYESCLOSED", "SPEECHLESS", "SILENT", "SHHH",
	"SHOCKED", "TERROR", "PETRIFIED", "WOW", "DIZZY", "SWEAT", "ColdSweat", "FROWN",
	"ERROR", "TOASTED", "SLAP", "SPITBLOOD", "PUKE", "SICK", "SLEEP", "DROWSY", "YAWN", "Sigh",
	"HUSKY", "BEAR", "CALF", "BULL", "RAINBOWPUKE", "EATING", "DONNOTGO", "ATTENTION", "BETRAYED",
	// Gestures & workplace
	"CLAP", "PRAISE", "FINGERHEART", "FISTBUMP", "HIGHFIVE", "STRIVE", "WAVE", "WavingHand",
	"OKHand", "YEAH", "ENOUGH", "SALUTE", "UPPERLEFT", "ThumbsDown", "ThanksHoldingBoard",
	"JIAYI", "MinusOne", "Yes", "No", "CheckMark", "CrossMark", "Get", "LGTM", "OKR",
	"OnIt", "OneSecond", "MeMeMe", "Typing", "AWESOME", "AWESOMEN", "GOODJOB", "WELLDONE",
	"GoGoGo", "YouAreTheBest", "FOLLOWME", "AINailedIt", "WHAT",
	// Food, objects & holidays
	"HEARTBROKEN", "ROSE", "LIPS", "GIFT", "CAKE", "BubbleTea", "BEER", "Drumstick",
	"Pepper", "CUCUMBER", "Lemon", "EatingFood", "CANDIEDHAWS", "StickyRiceBalls", "Mooncake", "MoonRabbit",
	"HEADSET", "VRHeadset", "Pin", "Alarm", "Loudspeaker", "Trophy", "Music", "TV", "Movie",
	"BOMB", "HAMMER", "CLEAVER", "DETERGENT", "SKULL", "POOP", "Soccer", "Basketball",
	"Pumpkin", "XmasTree", "Snowman", "XmasHat", "FIREWORKS", "FIRECRACKER", "REDPACKET", "FORTUNE",
	"LUCK", "HappyDragon", "JubilantRabbit", "RoarForYou", "2026",
}

func isChatEmojiKey(k string) bool {
	for _, prefix := range []string{"MediumLight", "Light", "MediumDark", "Medium", "Dark", "General", "Status", "2021", "2022", "2023", "2024", "2025", "18X"} {
		if strings.HasPrefix(k, prefix) {
			return false
		}
	}
	return true
}

var officialEmojiKeys = sync.OnceValue(func() []string {
	sheet := installedEmoji()
	seen := make(map[string]bool, 200)
	out := make([]string, 0, 200)
	add := func(rawKey string) {
		canon := strings.ToUpper(im.EmojiName(rawKey))
		if canon == "" || seen[canon] {
			return
		}
		exact := rawKey
		if sheet != nil {
			k, ok := sheet.exactKeys[canon]
			if !ok {
				return
			}
			exact = k
		}
		seen[canon] = true
		out = append(out, im.EmojiWireKey(exact))
	}
	for _, name := range composerEmoji {
		add("Lark_Emoji_" + name + "_0")
	}
	for _, k := range officialEmojiOrder {
		add(k)
	}
	if sheet != nil {
		for _, k := range sheet.keys {
			if isChatEmojiKey(k) {
				add(k)
			}
		}
	}
	return out
})

type emojiDraft struct {
	layout *ui.TextLayout
	text   string
	runs   []im.Fragment
}

// Keep markers wholly outside an edit. The input owns the actual string,
// including IME composition, undo, clipboard operations and accessibility.
func (d *emojiDraft) sync(text string) {
	if d.text == text {
		return
	}
	old := d.text
	if len(d.runs) == 0 {
		d.text = text
		return
	}
	start := 0
	for start < min(len(old), len(text)) && old[start] == text[start] {
		start++
	}
	end := len(old)
	for end > start && end+len(text)-len(old) > start && old[end-1] == text[end+len(text)-len(old)-1] {
		end--
	}
	d.change(text, start, end, "")
}

func (d *emojiDraft) change(text string, start, end int, key string) {
	delta := len(text) - len(d.text)
	keep := d.runs[:0]
	for _, r := range d.runs {
		if r.Start >= end {
			r.Start += delta
			r.End += delta
		} else if r.End > start {
			continue
		}
		if r.Start >= 0 && r.End > r.Start && r.End <= len(text) && text[r.Start:r.End] == im.Emoji(r.Emotion) {
			keep = append(keep, r)
		}
	}
	if key != "" && start >= 0 && start <= len(text) && strings.HasPrefix(text[start:], im.Emoji(key)) {
		i, _ := slices.BinarySearchFunc(keep, start, func(r im.Fragment, n int) int { return r.Start - n })
		keep = slices.Insert(keep, i, im.Fragment{Start: start, End: start + len(im.Emoji(key)), Emotion: key})
	}
	d.text, d.runs = text, keep
	d.layout = nil
}

func (d *emojiDraft) trimmedRuns(raw string) []im.Fragment {
	d.sync(raw)
	if len(d.runs) == 0 {
		return nil
	}
	runs := slices.Clone(d.runs)
	shift := len(raw) - len(strings.TrimLeftFunc(raw, unicode.IsSpace))
	for i := range runs {
		runs[i].Start -= shift
		runs[i].End -= shift
	}
	return runs
}

func (p *contact) pickedEmoji() []im.Fragment {
	return p.emoji.trimmedRuns(p.draft)
}

// On a single line, paint the selected artwork in the editor's grapheme
// boxes. Keep the native caret, selection and copyable text.
func (d *emojiDraft) decorate(input ui.Element, bg ui.Color) {
	if len(d.runs) == 0 || len(d.text) > 1024 || strings.ContainsAny(d.text, "\n\r\t") {
		return
	}
	lo, hi := input.TextSelection()
	if lo != hi {
		return
	}
	text := d.text
	if d.layout == nil {
		d.layout = ui.ShapeText(text, ui.Font{Size: 14.5}, 0)
	}
	layout := d.layout
	runs := d.runs
	units := func(s string) int {
		n := 0
		for _, r := range s {
			n += utf16.RuneLen(r)
		}
		return n
	}
	width := layout.Caret(units(text)).X
	input.DrawOver(func(p *ui.Painter, rect ui.Rect) {
		if width > rect.W-10 {
			return
		}
		pos, offset := 0, 0
		for _, r := range runs {
			if r.Start < pos || r.End <= r.Start || r.End > len(text) {
				return
			}
			offset += units(text[pos:r.Start])
			left := layout.Caret(offset)
			offset += units(text[r.Start:r.End])
			right := layout.Caret(offset)
			pos = r.End
			if img := installedEmoji().icon(r.Emotion); img != nil && right.X > left.X {
				box := ui.Rect{X: rect.X + 3 + left.X, Y: rect.Y + left.Y, W: right.X - left.X, H: left.H}
				p.Fill(box, bg, 0)
				p.Image(img, box, ui.Contain)
			}
		}
	})
}
