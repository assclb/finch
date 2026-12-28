package desktop

import (
	"image"
	"math"
	"slices"
	"time"

	"finch/internal/attachment"
	"finch/internal/im"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/video"
)

type viewer struct {
	asset     *localAsset
	bitmap    *ui.Bitmap
	player    *ui.VideoPlayer
	zoom      float32
	rotate    int
	offset    ui.Point
	dragging  bool
	dragStart ui.Point
	dragBase  ui.Point
}

var viewerZoomSteps = []float32{0.5, 0.75, 1.0, 1.25, 1.5, 2.0, 2.5, 3.0, 4.0, 5.0, 6.0, 8.0, 10.0, 12.0, 16.0}

func nextZoomStep(cur float32, dir int, minZoom, maxZoom float32) float32 {
	const eps = 0.02
	if dir > 0 {
		for _, s := range viewerZoomSteps {
			if s > cur+eps && s <= maxZoom {
				return s
			}
		}
		return maxZoom
	}
	for i := len(viewerZoomSteps) - 1; i >= 0; i-- {
		s := viewerZoomSteps[i]
		if s < cur-eps && s >= minZoom {
			return s
		}
	}
	return minZoom
}

func (a *App) closeViewer() {
	if a.display.player != nil {
		a.display.player.Close()
	}
	a.display = viewer{}
}

func (a *App) showAsset(f *localAsset) {
	if a.media.done != nil {
		a.problem = "请等当前附件处理完成"
		return
	}
	a.closeViewer()
	a.display.zoom = 1
	a.display.asset = f
	a.display.bitmap = nil
	a.problem = ""
	if !f.ref.Image {
		return
	}
	a.mediaJob("正在打开图片…", func() func() {
		in, err := f.open()
		var pixels *image.RGBA
		var animation ui.VideoDecoder
		if err == nil {
			if f.ref.Size <= 8<<20 {
				if raw, e := attachment.ReadAnimated(in, 8<<20); e == nil && len(raw) > 0 {
					animation = decodeAnimation(raw, 1536)
				}
				_, _ = in.Seek(0, 0)
			}
			pixels, err = attachment.Preview(in)
			in.Close()
		}
		return func() {
			if a.display.asset != f {
				closeVideoDecoder(animation)
				return
			}
			if err != nil {
				closeVideoDecoder(animation)
				a.problem = "无法预览，仍可尝试另存原件"
				return
			}
			a.display.bitmap = ui.NewBitmap(pixels)
			if animation != nil {
				if p, e := ui.NewVideoPlayer(animation); e == nil {
					a.display.player = p.SetLoop(true)
				} else {
					closeVideoDecoder(animation)
				}
			}
		}
	})
}

func (a *App) copyImage(c *ui.Context, f *localAsset) {
	svc := c.Services()
	a.mediaJob("正在复制图片…", func() func() {
		in, err := f.open()
		var data []byte
		if err == nil {
			defer in.Close()
			data, err = attachment.ClipboardPNG(in, f.ref.MIME)
		}
		return func() {
			if err != nil {
				a.problem = "复制图片失败"
				return
			}
			svc.WriteClipboardData(transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, data))))
		}
	})
}

func (a *App) recognizeAsset(f *localAsset) {
	if f == nil || !f.ref.Image || a.RecognizeImage == nil {
		return
	}
	fn := a.RecognizeImage
	a.mediaJob("正在识别图片文字…", func() func() {
		in, err := f.open()
		var data []byte
		if err == nil {
			defer in.Close()
			data, err = attachment.DisplayPNG(in, f.ref.MIME, 4096, 8192)
		}
		return func() {
			if err != nil || len(data) == 0 {
				a.problem = "无法识别该图片文字"
				return
			}
			a.problem = ""
			fn(data)
		}
	})
}

func (a *App) pinAsset(f *localAsset, closeInline bool) {
	if f == nil || !f.ref.Image || a.PinImage == nil {
		return
	}
	fn := a.PinImage
	a.mediaJob("正在打开独立看图窗…", func() func() {
		in, err := f.open()
		var data []byte
		if err == nil {
			defer in.Close()
			data, err = attachment.DisplayPNG(in, f.ref.MIME, 8192, 8192)
		}
		return func() {
			if err != nil || len(data) == 0 {
				a.problem = "无法打开独立图片窗"
				return
			}
			a.problem = ""
			fn(data)
			if closeInline && a.display.asset == f {
				a.closeViewer()
			}
		}
	})
}

func playable(f *localAsset) bool {
	return f.path != "" && playableName(f.ref.Name)
}
func (a *App) playFile(f *localAsset) {
	p, err := video.Open(f.path)
	if err != nil {
		a.problem = "系统无法播放该文件"
		return
	}
	a.display.player = p
}

func (a *App) gallery(f *localAsset, step int) {
	var items []*localAsset
	seen := make(map[*localAsset]bool)
	add := func(m im.Message) {
		if asset := a.asset(m); asset != nil && asset.ref.Image && !seen[asset] {
			seen[asset] = true
			items = append(items, asset)
		}
	}
	rows := a.chat.messages
	if a.pane.name == "会话附件" {
		rows = a.pane.files
	}
	for _, m := range rows {
		add(m)
		for _, run := range m.Fragments {
			if run.Photo != nil {
				m.Attachment = run.Photo
				add(m)
			}
		}
	}
	i := slices.Index(items, f)
	if i >= 0 && len(items) > 1 {
		a.showAsset(items[(i+step+len(items))%len(items)])
	}
}

func (a *App) viewerContent(c *ui.Context, f *localAsset, w, h float32) {
	pal := colors(c)
	v := &a.display
	if p := v.player; p != nil && p.Err() != nil {
		p.Close()
		v.player = nil
		a.problem = "系统不支持这种媒体格式"
		return
	}
	width, height := max(float32(120), w-32), max(float32(120), h-128)
	var natW, natH, fitScale, actualZoom float32
	const minZoom = float32(0.5)
	maxZoom := float32(5)
	if a.display.bitmap != nil {
		bw, bh := a.display.bitmap.Size()
		if bw > 0 && bh > 0 {
			// Treat bitmap pixels at Retina 2x density so small screenshots open
			// at crisp 1:1 without upscaling blur, while large/long images fit cleanly.
			natW, natH = float32(bw)/2, float32(bh)/2
			rW, rH := natW, natH
			if v.rotate%180 != 0 {
				rW, rH = natH, natW
			}
			fitScale = min(float32(1), width/rW, height/rH)
			if fitScale > 0 {
				actualZoom = 1 / fitScale
				maxZoom = min(float32(16), max(float32(5), actualZoom*2))
			}
		}
	}
	if v.zoom <= 0 {
		v.zoom = 1
	}

	visSize := func(z float32) (drawW, drawH, visW, visH float32) {
		drawW = max(1, natW*fitScale*z)
		drawH = max(1, natH*fitScale*z)
		visW, visH = drawW, drawH
		if v.rotate%180 != 0 {
			visW, visH = drawH, drawW
		}
		return
	}
	panLimits := func(z float32) (dx, dy float32) {
		if natW <= 0 || natH <= 0 {
			return 0, 0
		}
		_, _, visW, visH := visSize(z)
		return max(float32(0), (visW-width)/2), max(float32(0), (visH-height)/2)
	}
	clampOffset := func(z float32, off ui.Point) ui.Point {
		dx, dy := panLimits(z)
		return ui.Point{
			X: max(-dx, min(dx, off.X)),
			Y: max(-dy, min(dy, off.Y)),
		}
	}
	zoomAt := func(next, px, py float32) {
		next = max(minZoom, min(maxZoom, next))
		if math.Abs(float64(next-v.zoom)) < 1e-4 {
			return
		}
		k := next / v.zoom
		cx, cy := px-width/2, py-height/2
		v.zoom = next
		v.offset = clampOffset(next, ui.Point{
			X: cx - (cx-v.offset.X)*k,
			Y: cy - (cy-v.offset.Y)*k,
		})
	}
	resetView := func() {
		v.zoom = 1
		v.rotate = 0
		v.offset = ui.Point{}
		v.dragging = false
	}

	if f.ref.Image && v.player == nil && natW > 0 && natH > 0 {
		if c.Shortcut(ui.Cmd, ui.KeyEqual) || c.Shortcut(0, ui.KeyEqual) {
			zoomAt(nextZoomStep(v.zoom, +1, minZoom, maxZoom), width/2, height/2)
		}
		if c.Shortcut(ui.Cmd, ui.KeyMinus) || c.Shortcut(0, ui.KeyMinus) {
			zoomAt(nextZoomStep(v.zoom, -1, minZoom, maxZoom), width/2, height/2)
		}
		if c.Shortcut(ui.Cmd, ui.Key0) || c.Shortcut(0, ui.Key0) {
			resetView()
		}
	}

	v.zoom = max(minZoom, min(maxZoom, v.zoom))
	dx, dy := panLimits(v.zoom)
	v.offset = clampOffset(v.zoom, v.offset)
	if dx == 0 && dy == 0 {
		v.dragging = false
	}

	stage := ui.Box(c).Size(width, height).Clip().Label("图片画布")
	if f.ref.Image && v.player == nil && a.display.bitmap != nil && natW > 0 && natH > 0 {
		if v.dragging {
			stage.Cursor(ui.CursorGrabbing)
		} else if dx > 0 || dy > 0 {
			stage.Cursor(ui.CursorGrab)
		}
		stage.HandleInput(func(ev ui.InputEvent) bool {
			switch ev.Kind {
			case ui.InputZoom:
				if ev.Scale > 0 {
					factor := max(float32(0.5), min(float32(2.0), ev.Scale))
					zoomAt(v.zoom*factor, ev.X, ev.Y)
				}
				return true
			case ui.InputScroll:
				// Trackpad pinch-alternative (Cmd/Ctrl + scroll) or notched mouse wheel zooms
				// smoothly around the cursor; bare two-finger trackpad scroll pans zoomed images.
				if !ev.Precise || ev.Mods&(ui.Cmd|ui.Ctrl) != 0 {
					if ev.DY == 0 {
						return true
					}
					sens := 0.004
					if ev.Precise {
						sens = 0.006
					}
					factor := float32(math.Exp(float64(-ev.DY) * sens))
					factor = max(float32(0.5), min(float32(2.0), factor))
					zoomAt(v.zoom*factor, ev.X, ev.Y)
					return true
				}
				cx, cy := panLimits(v.zoom)
				if cx > 0 || cy > 0 {
					v.offset = clampOffset(v.zoom, ui.Point{
						X: v.offset.X - ev.DX,
						Y: v.offset.Y - ev.DY,
					})
					return true
				}
				return false
			case ui.InputPointerDown:
				if ev.Button != 0 {
					return false
				}
				if ev.Clicks == 2 {
					v.dragging = false
					if v.zoom > 1.02 || v.zoom < 0.98 {
						v.zoom = 1
						v.offset = ui.Point{}
					} else {
						target := float32(2.0)
						if actualZoom > 1.15 {
							target = actualZoom
						}
						zoomAt(target, ev.X, ev.Y)
					}
					return true
				}
				cx, cy := panLimits(v.zoom)
				if cx > 0 || cy > 0 {
					v.dragging = true
					v.dragStart = ui.Point{X: ev.X, Y: ev.Y}
					v.dragBase = v.offset
					return true
				}
				return false
			case ui.InputPointerMove:
				if !v.dragging {
					return false
				}
				v.offset = clampOffset(v.zoom, ui.Point{
					X: v.dragBase.X + (ev.X - v.dragStart.X),
					Y: v.dragBase.Y + (ev.Y - v.dragStart.Y),
				})
				return true
			case ui.InputPointerUp:
				if !v.dragging || ev.Button != 0 {
					return false
				}
				if ev.Canceled {
					v.offset = clampOffset(v.zoom, v.dragBase)
				}
				v.dragging = false
				return true
			}
			return false
		})
	}

	stage.Children(func() {
		if v.player != nil {
			ui.Box(c).Fill().Center().Children(func() {
				el := ui.Video(c, v.player).Size(width, height).Fit(ui.Contain)
				if v.rotate != 0 {
					el.Rotate(float32(v.rotate))
				}
			})
		} else if a.display.bitmap != nil && natW > 0 && natH > 0 {
			// Position the zoomed image with explicit signed coordinates instead of
			// flexbox Center(), which clamps negative overflow offsets to 0 and makes
			// the bottom/right regions of tall/wide images unreachable when panned.
			drawW, drawH, visW, visH := visSize(v.zoom)
			imgX := (width-visW)/2 + v.offset.X
			imgY := (height-visH)/2 + v.offset.Y
			ui.Box(c).Absolute().Left(imgX).Top(imgY).Size(visW, visH).Label("预览图片").Children(func() {
				el := ui.Image(c, a.display.bitmap).
					Absolute().
					Left((visW-drawW)/2).
					Top((visH-drawH)/2).
					Size(drawW, drawH).
					Fit(ui.FillBox)
				if v.rotate != 0 {
					el.Rotate(float32(v.rotate))
				}
			})
		}
	})
	ui.Row(c).Center().Gap(10).Children(func() {
		step := 0
		if f.ref.Image {
			if tool(c, "上一张", "chevron.left", false) || c.Shortcut(0, ui.KeyLeft) {
				step = -1
			}
			if v.player == nil {
				if tool(c, "缩小", "minus.magnifyingglass", false) {
					zoomAt(nextZoomStep(v.zoom, -1, minZoom, maxZoom), width/2, height/2)
				}
				if action(c, number(int(math.Round(float64(v.zoom*100))))+"%") {
					resetView()
				}
				if tool(c, "放大", "plus.magnifyingglass", false) {
					zoomAt(nextZoomStep(v.zoom, +1, minZoom, maxZoom), width/2, height/2)
				}
				if actualZoom > 1.05 {
					atActual := v.zoom >= actualZoom-0.05 && v.zoom <= actualZoom+0.05
					label := "1:1"
					if atActual {
						label = "适应窗口"
					}
					if action(c, label) {
						if atActual {
							v.zoom = 1
							v.offset = ui.Point{}
							v.dragging = false
						} else {
							v.zoom = actualZoom
							v.dragging = false
							_, visH := float32(0), natH
							if v.rotate%180 != 0 {
								visH = natW
							}
							// Start tall screenshots at the top rather than the middle.
							v.offset = clampOffset(actualZoom, ui.Point{X: 0, Y: max(float32(0), (visH-height)/2)})
						}
					}
				}
			}
			if tool(c, "旋转 90°", "rotate.right", v.rotate != 0) {
				v.rotate = (v.rotate + 90) % 360
				v.offset = ui.Point{}
				v.dragging = false
			}
		}
		if p := v.player; p != nil {
			if p.Playing() {
				if tool(c, "暂停", "pause.fill", false) {
					p.Pause()
				}
			} else if tool(c, "播放", "play.fill", false) {
				p.Play()
			}
			if p.Duration() > 0 {
				pos := p.Position().Seconds()
				if ui.Slider(c, &pos, 0, p.Duration().Seconds()).Width(230).Changed() {
					p.Seek(time.Duration(pos * float64(time.Second)))
				}
				ui.Text(c, clockLabel(p.Position())+" / "+clockLabel(p.Duration())).TextColor(pal.muted).FontSize(12)
				if p.Playing() {
					c.After(250 * time.Millisecond)
				}
			}
		}
		if f.ref.Image {
			if tool(c, "下一张", "chevron.right", false) || c.Shortcut(0, ui.KeyRight) {
				step = 1
			}
			if step != 0 {
				a.gallery(f, step)
			}
		}
	})
}
func clockLabel(d time.Duration) string {
	n := int(d.Seconds())
	return number(n/60) + ":" + number(n%60/10) + number(n%10)
}
