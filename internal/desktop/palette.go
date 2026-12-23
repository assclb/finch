package desktop

import "github.com/egoist/mygo/ui"

// Surface colors stay separate from the foreground of solid buttons and avatars.
type palette struct {
	ink, muted, blue, canvas, rule, focusedMessage                       ui.Color
	hover, selected, sidebar, search, control, controlText, controlHover ui.Color
	incoming, outgoing, composer, outline, focus                         ui.Color
	primary, primaryHover, disabled, disabledText, danger, draft         ui.Color
}

var white = ui.Hex("#ffffff")

var light = palette{
	ink: ui.Hex("#202634"), muted: ui.Hex("#636e80"), blue: ui.Hex("#2e5ecb"),
	canvas: white, rule: ui.Hex("#e2e6ec"), focusedMessage: ui.Hex("#fff0bd"),
	hover: ui.Hex("#e9edf4"), selected: ui.Hex("#dce7ff"), sidebar: ui.Hex("#f5f7fa"), search: white,
	control: ui.Hex("#dce7ff"), controlText: ui.Hex("#2e5ecb"), controlHover: ui.Hex("#cfdefc"),
	incoming: ui.Hex("#f5f7fa"), outgoing: ui.Hex("#dce7ff"),
	outline: ui.Hex("#d3d9e4"), focus: ui.Hex("#8ca9ed"),
	primary: ui.Hex("#2e5ecb"), primaryHover: ui.Hex("#204ea8"),
	disabled: ui.Hex("#8299ce"), disabledText: white, danger: ui.Hex("#ac3023"), draft: ui.Hex("#b34626"),
}

var graphite = palette{
	ink: ui.Hex("#f2f2f4"), muted: ui.Hex("#b2b2b7"), blue: ui.Hex("#69b4ff"),
	canvas: ui.Hex("#181819"), rule: ui.Hex("#38383a"), focusedMessage: ui.Hex("#59441f"),
	hover: ui.Hex("#323234"), selected: ui.Hex("#404043"), sidebar: ui.Hex("#232324"), search: ui.Hex("#303032"),
	control: ui.Hex("#37373a"), controlText: ui.Hex("#efeff1"), controlHover: ui.Hex("#464649"),
	incoming: ui.Hex("#2c2c2e"), outgoing: ui.Hex("#174a83"),
	composer: ui.Hex("#242425"), outline: ui.Hex("#414144"), focus: ui.Hex("#0a84ff"),
	primary: ui.Hex("#0875df"), primaryHover: ui.Hex("#0866ca"),
	disabled: ui.Hex("#38383a"), disabledText: ui.Hex("#b2b2b7"), danger: ui.Hex("#ff8077"), draft: ui.Hex("#ffab66"),
}

var lightTheme = ui.LightTheme().WithAccent(light.blue)
var darkTheme = func() *ui.Theme {
	t := ui.DarkTheme().WithAccent(graphite.focus)
	t.Background, t.Surface, t.Border = graphite.canvas, graphite.control, graphite.rule
	t.Text, t.TextMuted = graphite.ink, graphite.muted
	t.SurfaceHover, t.SurfacePressed = graphite.controlHover, graphite.selected
	return t
}()

func colors(c *ui.Context) *palette {
	if c.Theme().Dark {
		return &graphite
	}
	return &light
}
