package desktop

import "github.com/egoist/mygo/ui"

func (a *App) screenshotTools(c *ui.Context) {
	if a.Capture == nil {
		return
	}
	start := func(hide, ocr bool) {
		chat := a.active
		a.Capture(hide, ocr, func(png []byte) bool {
			if chat != a.active || a.people[chat] == nil || !a.canAttach() {
				return false
			}
			a.attach(nil, png, false)
			return true
		})
	}
	if toolButton(c, "截图", "scissors", false).Tooltip("截图 · 按住 Shift 排除飞简主窗口").Clicked() {
		start(c.Modifiers()&ui.Shift != 0, false)
	}
	toolButton(c, "截图选项", "chevron.down", false).Size(18, 30).Menu(func(m *ui.Menu) {
		if m.Item("截图时隐藏飞简主窗口").Chosen() {
			start(true, false)
		}
		if m.Item("提取屏幕文字并复制").Chosen() {
			start(false, true)
		}
	})
}
