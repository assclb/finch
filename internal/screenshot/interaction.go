package screenshot

import (
	"image"
	"math"
)

// Hit the stroke itself. An empty rectangle or the bounding box of an arrow
// should not steal a click meant for the annotation underneath.
func (m mark) hit(p image.Point) bool {
	r := m.bounds()
	pad := max(5, m.width/2+3)
	if m.kind == mosaic {
		pad = m.width*4 + 4
	}
	if !p.In(r.Inset(-pad)) {
		return false
	}
	switch m.kind {
	case rectangle:
		return m.fill || !p.In(r.Inset(pad))
	case oval:
		x, y := float64(r.Dx())/2, float64(r.Dy())/2
		dist := math.Hypot(float64(p.X-r.Min.X)/x-1, float64(p.Y-r.Min.Y)/y-1)
		return m.fill && dist <= 1 || math.Abs(dist-1)*min(x, y) <= float64(pad)
	case line, arrow, pen, mosaic:
		for i, a := range m.path[1:] {
			v, d := m.path[i].Sub(a), p.Sub(a)
			t := max(0., min(1., float64(v.X*d.X+v.Y*d.Y)/float64(max(1, v.X*v.X+v.Y*v.Y))))
			if math.Hypot(float64(d.X)-t*float64(v.X), float64(d.Y)-t*float64(v.Y)) <= float64(pad) {
				return true
			}
		}
		return false
	}
	return true
}
func (e *editor) target(p image.Point) int {
	for i := len(e.marks) - 1; i >= 0; i-- {
		if e.marks[i].hit(p) {
			return i
		}
	}
	return -1
}
func (e *editor) snap(p image.Point) image.Point {
	if e.drag != draw {
		return p
	}
	d := p.Sub(e.start)
	switch e.tool {
	case rectangle, oval:
		side := max(abs(d.X), abs(d.Y))
		dx, dy := 1, 1
		if d.X < 0 {
			dx = -1
			side = min(side, e.start.X-e.area.Min.X)
		} else {
			side = min(side, e.area.Max.X-e.start.X)
		}
		if d.Y < 0 {
			dy = -1
			side = min(side, e.start.Y-e.area.Min.Y)
		} else {
			side = min(side, e.area.Max.Y-e.start.Y)
		}
		return e.start.Add(image.Pt(dx*side, dy*side))
	case line, arrow:
		angle := math.Round(math.Atan2(float64(d.Y), float64(d.X))/(math.Pi/4)) * (math.Pi / 4)
		dist := math.Hypot(float64(d.X), float64(d.Y))
		return e.start.Add(image.Pt(int(math.Round(dist*math.Cos(angle))), int(math.Round(dist*math.Sin(angle)))))
	}
	return p
}
func abs(x int) int { return max(x, -x) }

func (e *editor) nudge(delta image.Point) {
	if e.drag != idle || e.area.Empty() {
		return
	}
	e.before = e.scene
	e.start = e.area.Min.Add(e.area.Size().Div(2))
	e.drag = move
	if e.selected >= 0 {
		e.drag = shift
	}
	e.up(e.start.Add(delta))
}

func (e *editor) back() bool {
	switch {
	case e.drag != idle:
		e.scene = e.before
		e.drag = idle
	case e.tool != selectTool || e.selected >= 0:
		e.tool = selectTool
	case !e.area.Empty():
		e.before = e.scene
		e.scene = scene{}
		e.history()
	default:
		return false
	}
	e.selected = -1
	return true
}
