// Package screenshot models editing in logical screen coordinates, origin at top left.
// Only the platform adapter owns screen pixels and windows.
package screenshot

import (
	"image"
	"math"
	"slices"
	"strconv"
)

type tool int

const (
	selectTool tool = iota
	rectangle
	oval
	arrow
	line
	pen
	label
	mosaic
	cover
	number
)

type style struct {
	color, width int
	fill         bool
}
type mark struct {
	kind tool
	style
	path []image.Point
	text string
}

func (m mark) bounds() image.Rectangle {
	p := m.path[0]
	r := image.Rect(p.X, p.Y, p.X+1, p.Y+1)
	for _, q := range m.path[1:] {
		r = r.Union(image.Rect(q.X, q.Y, q.X+1, q.Y+1))
	}
	if m.kind == label {
		r.Max = p.Add(image.Pt(max(1, len([]rune(m.text)))*(12+4*m.width), 16+5*m.width))
	}
	if m.kind == number {
		return r.Inset(-12)
	}
	return r
}

type scene struct {
	area  image.Rectangle
	marks []mark
}
type editor struct {
	scene
	frame      image.Rectangle
	windows    []image.Rectangle
	tool       tool
	brush      style
	undo, redo []scene
	before     scene
	start      image.Point
	drag       int
	selected   int
}

const (
	idle = iota
	crop
	move
	draw
	shift
	left   = 8
	right  = 16
	top    = 32
	bottom = 64
)

func newEditor(w, h int) *editor {
	return &editor{frame: image.Rect(0, 0, w, h), selected: -1, brush: style{width: 3}}
}

func (e *editor) hover(p image.Point) image.Rectangle {
	for _, w := range e.windows {
		if p.In(w) {
			return w.Intersect(e.frame)
		}
	}
	return e.frame
}

func (e *editor) history() {
	e.undo = append(e.undo, e.before)
	if len(e.undo) > 100 {
		e.undo = slices.Clone(e.undo[len(e.undo)-100:])
	}
	e.redo = nil
}

func (e *editor) restore(back bool) {
	if e.drag != idle {
		return
	}
	from, to := &e.undo, &e.redo
	if !back {
		from, to = to, from
	}
	if n := len(*from); n > 0 {
		*to = append(*to, e.scene)
		e.scene = (*from)[n-1]
		(*from)[n-1] = scene{}
		*from = (*from)[:n-1]
		e.selected = -1
	}
}

func (e *editor) remove() {
	if e.selected < 0 || e.drag != idle {
		return
	}
	e.before = e.scene
	e.marks = slices.Delete(slices.Clone(e.marks), e.selected, e.selected+1)
	e.history()
	e.selected = -1
}

func (e *editor) add(m mark) {
	e.marks = append(e.marks[:len(e.marks):len(e.marks)], m)
	e.selected = len(e.marks) - 1
}

func (e *editor) addText(p image.Point, text string) {
	if text == "" || !p.In(e.area) {
		return
	}
	e.before = e.scene
	e.add(mark{label, e.brush, []image.Point{p}, text})
	e.history()
}

func (e *editor) edge(p image.Point) int {
	r := e.area
	if r.Empty() || !p.In(r.Inset(-6)) {
		return 0
	}
	k := 0
	if p.X <= r.Min.X+4 {
		k |= left
	} else if p.X >= r.Max.X-4 {
		k |= right
	}
	if p.Y <= r.Min.Y+4 {
		k |= top
	} else if p.Y >= r.Max.Y-4 {
		k |= bottom
	}
	return k
}

func (e *editor) down(p image.Point) bool {
	e.start, e.before, e.selected = p, e.scene, -1
	if k := e.edge(p); k != 0 {
		e.drag = k
		return false
	}
	if !p.In(e.area) {
		e.drag = crop
		e.scene = scene{}
		return false
	}
	if e.tool == selectTool {
		e.drag = move
		if i := e.target(p); i >= 0 {
			e.drag, e.selected = shift, i
		}
		return false
	}
	if e.tool == label {
		return true
	}
	m := mark{kind: e.tool, style: e.brush, path: []image.Point{p, p}}
	if m.kind == number {
		n := 1
		for _, item := range e.marks {
			if item.kind == number {
				n++
			}
		}
		m.text = strconv.Itoa(n)
	}
	e.add(m)
	e.drag = draw
	return false
}

func limit(p image.Point, r image.Rectangle) image.Point {
	return image.Pt(max(r.Min.X, min(r.Max.X, p.X)), max(r.Min.Y, min(r.Max.Y, p.Y)))
}

func (e *editor) update(p image.Point) {
	p = limit(p, e.frame)
	delta := p.Sub(e.start)
	r := e.before.area
	switch e.drag {
	case idle:
		return
	case crop:
		e.area = image.Rectangle{Min: e.start, Max: p}.Canon()
	case move:
		delta = limit(delta, image.Rectangle{Min: e.frame.Min.Sub(r.Min), Max: e.frame.Max.Sub(r.Max)})
		e.area = r.Add(delta)
	case shift:
		e.marks = slices.Clone(e.before.marks)
		m := &e.marks[e.selected]
		m.path = slices.Clone(m.path)
		for i, q := range m.path {
			m.path[i] = q.Add(delta)
		}
	case draw:
		m := &e.marks[e.selected]
		p = limit(p, e.area)
		if m.kind == pen || m.kind == mosaic {
			if m.path[len(m.path)-1] != p {
				m.path = append(m.path, p)
			}
		} else if m.kind == number {
			m.path[0], m.path[1] = p, p
		} else {
			m.path[1] = p
		}
	default:
		if e.drag&left != 0 {
			r.Min.X += delta.X
		}
		if e.drag&right != 0 {
			r.Max.X += delta.X
		}
		if e.drag&top != 0 {
			r.Min.Y += delta.Y
		}
		if e.drag&bottom != 0 {
			r.Max.Y += delta.Y
		}
		e.area = r.Canon().Intersect(e.frame)
	}
}

func (e *editor) up(p image.Point) {
	if e.drag == idle {
		return
	}
	e.update(p)
	mode := e.drag
	e.drag = idle
	if mode == crop && e.area.Dx() < 4 && e.area.Dy() < 4 {
		if !e.before.area.Empty() {
			e.scene = e.before
			return
		}
		e.area = e.hover(e.start)
	}
	if e.area.Dx() < 4 || e.area.Dy() < 4 {
		e.scene = e.before
		return
	}
	if mode == draw && e.tool != number && e.tool != pen && e.tool != mosaic && p == e.start {
		e.scene, e.selected = e.before, -1
		return
	}
	if mode == shift && p == e.start || mode != draw && mode != shift && e.area == e.before.area {
		return
	}
	e.history()
}

func arrowHead(a, b image.Point, width int) [2]image.Point {
	angle := math.Atan2(float64(a.Y-b.Y), float64(a.X-b.X))
	dist := min(9+float64(width)*2, math.Hypot(float64(a.X-b.X), float64(a.Y-b.Y))*.65)
	point := func(t float64) image.Point {
		return b.Add(image.Pt(int(math.Round(dist*math.Cos(t))), int(math.Round(dist*math.Sin(t)))))
	}
	return [2]image.Point{point(angle - .48), point(angle + .48)}
}
