package desktop

import (
	"strings"
	"unicode"

	"github.com/egoist/mygo/ui"
)

// Small, original vector illustrations keep the preview self-contained at Retina sizes.
func svg(view, body string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="` + view + `">` + body + `</svg>`))
}

const AppName = "飞简"

var appMark = svg("182 190 664 664", `
    <path fill="#08c6b3" d="M457 565L213 321C199 307 213 284 233 290L543 393Q567 401 580 425L606 488Z"/>
    <path fill="#2250d1" d="M217 418C202 414 190 432 201 445L391 670Q418 701 457 694L602 566Z"/>
    <path fill="#2486ff" d="M284 745L617 367Q635 346 663 341L806 314C827 310 838 336 825 352L555 669Q530 698 497 707L303 772C285 778 272 759 284 745Z"/>
`)

var covers = []*ui.SVG{
	svg("0 0 320 204", `
 <rect width="320" height="204" fill="#a7dbf3"/>
 <circle cx="240" cy="58" r="29" fill="#fff9db"/>
 <path fill="#f6fbf7" d="M0 79Q22 67 39 72Q66 42 91 72Q113 66 143 80H0M185 94Q200 83 215 89Q226 76 239 87Q252 82 270 94"/>
 <path fill="#5092b6" d="M0 123L69 93 94 104 131 91 194 119 267 99 320 105V150H0"/>
 <path fill="#177daf" d="M0 122H320V204H0Z"/>
 <path fill="#5abbbd" d="M0 161Q46 136 194 141T320 134V204H0"/>
 <path fill="#fff6dc" d="M58 204Q107 161 201 170T320 143V204Z"/>
 <path fill="#f2c785" d="M84 204Q144 171 205 177T320 153V204Z"/>
 <path fill="#23506a" d="M0 49L43 55 76 113 119 139 94 161 42 163 0 196Z"/>
 <path fill="#348579" d="M0 37L47 51 81 113 124 138 64 123 35 87 0 76Z"/>
 <path fill="#153c50" d="M0 130L22 146 60 158 70 181 112 204H0"/>
 <path fill="#fffbee" d="M212 144V102L193 144ZM215 144V114L228 144ZM190 147H231L222 153H197Z"/>
 <path stroke="#f9fcf5" stroke-width="2" d="M120 155h38m71 4h23m-82-28h15m82 16h23m-127 13h27"/>
 <path d="M123 48q8-2 12 4q3-7 12-7m2-13q5-1 8 3q4-5 9-5" stroke="#26455e" stroke-width="2.4" fill="none"/>`),
	svg("0 0 320 204", `
 <rect width="320" height="204" fill="#ffd3a0"/>
 <path fill="#ffb275" d="M0 65Q100 27 192 50T320 26V114H0"/>
 <circle cx="204" cy="77" r="39" fill="#fff6ce"/>
 <path fill="#eb8662" d="M0 72L66 97 113 77 174 110 242 95 280 79 320 88V135H0Z"/>
 <path fill="#c35d57" d="M0 104L70 93 134 118 244 109 299 86 320 92V130H0"/>
 <path fill="#df7357" d="M0 118H320V204H0Z"/>
 <path fill="#ffae6b" d="M0 126H320V143L227 153 0 174Z"/>
 <path fill="#ffe1a1" d="M160 121H242L213 128H234L209 134H253L198 141H222L172 153L185 143H146L190 132H171L201 126Z"/>
 <path fill="#764353" d="M0 95L36 104 75 134 143 147 104 164 0 175Z"/>
 <path fill="#403652" d="M320 106L279 120 270 143 216 167 138 186 98 204H320Z"/>
 <path fill="#fff4d6" d="M256 134L263 65H275L282 134Z"/>
 <path fill="#dd5942" d="M261 83H277L279 98H259ZM257 116H280L282 134H256ZM255 54L269 43 283 54Z"/>
 <path stroke="#48314a" stroke-width="3" fill="none" d="M256 65h27m-21 0V54h14v11m-7 10v5m0 22v7"/>
 <path fill="#2e2948" d="M320 141L298 166 239 176 207 204H320ZM0 153L63 172 123 204H0"/>
 <path d="M78 67q8-3 13 3q4-8 14-9m-2-13q6-2 9 4q4-6 10-7M127 73q4-1 8 3q3-5 8-6" stroke="#66384a" stroke-width="2.5" fill="none"/>`),
}

func portrait(bg, hair, shirt, extra string) *ui.SVG {
	return svg("0 0 64 64", strings.NewReplacer("BACK", bg, "HAIR", hair, "SHIRT", shirt).Replace(`
 <rect width="64" height="64" fill="BACK"/>
 <circle cx="32" cy="29" r="21" fill="HAIR"/>
 <path d="M6 66Q7 49 32 49Q56 49 59 66" fill="SHIRT"/>
 <path d="M26 46v7q6 7 12 0v-7" fill="#ecac81"/>
 <ellipse cx="32" cy="31" rx="17" ry="19" fill="#ffdbb5"/>
 <path d="M13 28Q16 5 34 9Q52 10 51 26Q41 22 37 16Q29 25 13 28" fill="HAIR"/>
 <path d="M25 31v2m14-2v2" stroke="#402e32" stroke-linecap="round" stroke-width="3"/>
 <path d="M29 40Q32 43 36 39" fill="none" stroke="#b26352" stroke-linecap="round" stroke-width="1.6"/>
 <path d="M19 37h4m18 0h4" stroke="#ffa192" stroke-linecap="round" stroke-width="2.6"/>`+extra))
}

var portraits = map[string]*ui.SVG{
	"林小满": portrait("#ffe1bc", "#633a32", "#e6764b", `<circle fill="HAIR" cx="19" cy="12" r="9"/><path fill="HAIR" d="M12 25L8 52 22 54 15 26M51 25L57 52 45 55 49 25"/>`),
	"陆扬":  portrait("#d3e3fd", "#2b3447", "#4466a5", `<path fill="HAIR" d="M13 24L9 13 22 17 26 5 35 12 49 8 48 20"/><g stroke="#413633" fill="none" stroke-width="1.5"><circle cx="24" cy="32" r="6"/><circle cx="40" cy="32" r="6"/><path d="M30 31h4"/></g>`),
	"我":   portrait("#d8ebf4", "#282b3c", "#384761", `<path d="M10 23Q11 5 30 5T52 23Z" fill="#3b70d3"/><path d="M11 21H57" stroke="#2652ac" stroke-width="5" stroke-linecap="round"/>`),
	"许知夏": portrait("#ffd6dd", "#46263a", "#b94171", `<path d="M11 29Q14 8 29 10Q53 8 52 30L42 24 41 27 21 26 22 20Z" fill="HAIR"/>`),
	"周闻":  portrait("#c8ebe3", "#4b3835", "#228777", `<circle cx="19" cy="17" r="9" fill="HAIR"/><circle cx="30" cy="12" r="9" fill="HAIR"/><circle cx="44" cy="17" r="9" fill="HAIR"/>`),
}

type emblem struct{ glyph, color string }

var emblems = map[string]emblem{
	"studio":  {"square.stack.3d.up.fill", "#5475ec"},
	"release": {"chevron.left.forwardslash.chevron.right", "#558990"},
	"coffee":  {"cup.and.saucer.fill", "#b57d50"},
	"team":    {"megaphone.fill", "#e18749"},
	"notes":   {"bookmark.fill", "#9175d2"},
	"club":    {"mountain.2.fill", "#438e77"},
}

func numericID(s string) bool {
	return s != "" && strings.Trim(s, "0123456789") == ""
}

func initials(name string, group bool) string {
	name = strings.TrimSpace(name)
	if name == "" || numericID(name) || name == "群成员" || name == "群聊" || name == "单聊" || strings.HasPrefix(name, "单聊 · ") || strings.HasPrefix(name, "群聊 · ") {
		return ""
	}
	parts := strings.Fields(name)
	r := []rune(parts[0])
	if unicode.Is(unicode.Han, r[0]) {
		if group {
			return string(r[:min(2, len(r))])
		}
		return string(r[max(0, len(r)-2):])
	}
	if len(parts) > 1 {
		return strings.ToUpper(string(r[0]) + string([]rune(parts[len(parts)-1])[0]))
	}
	return strings.ToUpper(string(r[0]))
}

func fallbackAvatar(c *ui.Context, key, name string, size float32, group bool) {
	e := emblems[key]
	text := ""
	if e.glyph == "" {
		text = initials(name, group)
		palette := [...]string{"#4470ca", "#247c78", "#a1643f", "#8657a6", "#506991", "#b15071"}
		var hash uint32
		if key == "" || key == "live-" {
			key = name
		}
		for _, r := range key {
			hash = hash*31 + uint32(r)
		}
		e.color = palette[int(hash)%len(palette)]
		e.glyph = "person.fill"
		if group {
			e.glyph = "person.2.fill"
		}
	}
	ui.Box(c).Size(size, size).Radius(size / 2).Shrink(0).Label(name + "的默认头像").Background(ui.Hex(e.color)).Center().Children(func() {
		if text == "" {
			symbol(c, e.glyph, size*.53, white)
			return
		}
		scale := float32(.46)
		if len([]rune(text)) > 1 {
			scale = .36
		}
		ui.Text(c, text).FontSize(size * scale).FontWeight(600).TextColor(white)
	})
}
