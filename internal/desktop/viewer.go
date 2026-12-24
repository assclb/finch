package desktop

import (
	"image"
	"slices"
	"time"

	"finch/internal/attachment"
	"finch/internal/im"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/video"
)

type viewer struct {
	asset  *localAsset
	bitmap *ui.Bitmap
	player *ui.VideoPlayer
	zoom   float32
	rotate int
	offset ui.Point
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
	width, height := w-54, h-186
	var natW, natH, fitScale, actualZoom, maxZoom float32
	maxZoom = 5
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
	if f.ref.Image && v.player == nil {
		if c.Shortcut(ui.Cmd, ui.KeyEqual) {
			v.zoom = min(maxZoom, v.zoom+.5)
		}
		if c.Shortcut(ui.Cmd, ui.KeyMinus) {
			v.zoom = max(1, v.zoom-.5)
			if v.zoom == 1 {
				v.offset = ui.Point{}
			}
		}
		if c.Shortcut(ui.Cmd, ui.Key0) {
			v.zoom = 1
			v.rotate = 0
			v.offset = ui.Point{}
		}
	}
	ui.Box(c).Size(width, height).Clip().Center().Children(func() {
		if v.player != nil {
			el := ui.Video(c, v.player).Size(width, height).Fit(ui.Contain)
			if v.rotate != 0 {
				el.Rotate(float32(v.rotate))
			}
		} else if a.display.bitmap != nil && natW > 0 && natH > 0 {
			// Apply zoom directly to layout dimensions (instead of GPU Transform.Scale)
			// so mygo's mipmap selector samples the full native texture when zoomed in.
			drawW := max(1, natW*fitScale*v.zoom)
			drawH := max(1, natH*fitScale*v.zoom)
			visW, visH := drawW, drawH
			if v.rotate%180 != 0 {
				visW, visH = drawH, drawW
			}
			dx, dy := max(float32(0), (visW-width)/2), max(float32(0), (visH-height)/2)
			v.offset.X = max(-dx, min(dx, v.offset.X))
			v.offset.Y = max(-dy, min(dy, v.offset.Y))
			holder := ui.Box(c).Size(visW, visH).Shrink(0).Center()
			if dx > 0 || dy > 0 {
				holder.Draggable(&v.offset, ui.DraggableOptions{
					Rigid:  true,
					Bounds: &ui.Rect{X: -dx, Y: -dy, W: 2 * dx, H: 2 * dy},
				})
			}
			holder.Children(func() {
				el := ui.Image(c, a.display.bitmap).Size(drawW, drawH).Shrink(0).Fit(ui.FillBox)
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
					v.zoom = max(1, v.zoom-.5)
					if v.zoom == 1 {
						v.offset = ui.Point{}
					}
				}
				if action(c, number(int(v.zoom*100))+"%") {
					v.zoom = 1
					v.rotate = 0
					v.offset = ui.Point{}
				}
				if tool(c, "放大", "plus.magnifyingglass", false) {
					v.zoom = min(maxZoom, v.zoom+.5)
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
						} else {
							v.zoom = actualZoom
							visH := natH
							if v.rotate%180 != 0 {
								visH = natW
							}
							// Start tall screenshots at the top rather than the middle.
							v.offset = ui.Point{X: 0, Y: max(float32(0), (visH-height)/2)}
						}
					}
				}
			}
			if tool(c, "旋转 90°", "rotate.right", v.rotate != 0) {
				v.rotate = (v.rotate + 90) % 360
				v.offset = ui.Point{}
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
