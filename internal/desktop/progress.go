package desktop

import (
	"context"
	"io"
	"sync/atomic"

	"github.com/egoist/mygo/ui"
)

type progress struct {
	ctx   context.Context
	stop  context.CancelFunc
	bytes atomic.Int64
	total int64
}

func newProgress(parent context.Context, total int64) *progress {
	ctx, cancel := context.WithCancel(parent)
	return &progress{ctx: ctx, stop: cancel, total: total}
}

type measured struct {
	p *progress
	r io.Reader
}

func (r measured) Read(b []byte) (int, error) {
	if err := r.p.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := r.r.Read(b)
	r.p.bytes.Add(int64(n))
	return n, err
}

func (p *progress) bar(c *ui.Context, caption string) {
	pal := colors(c)
	if p == nil {
		return
	}
	ui.Row(c).AlignItems(ui.Center).MarginX(24).Gap(8).Children(func() {
		ui.Text(c, caption).FontSize(12).TextColor(pal.muted)
		current := p.bytes.Load()
		status := sizeLabel(current)
		if p.total > 0 {
			ui.Progress(c, min(1, float64(current)/float64(p.total))).Grow(1)
			status += " / " + sizeLabel(p.total)
		} else {
			ui.Spacer(c)
		}
		ui.Text(c, status).FontSize(12).TextColor(pal.muted)
		if p.ctx.Err() == nil && tool(c, "取消"+caption, "xmark", false) {
			p.stop()
		}
	})
}
