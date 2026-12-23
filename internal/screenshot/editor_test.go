package screenshot

import (
	"image"
	"testing"
)

func drag(e *editor, k tool, a, b image.Point) {
	e.tool = k
	e.down(a)
	e.update(b)
	e.up(b)
}

func TestSelection(t *testing.T) {
	e := newEditor(800, 600)
	e.windows = []image.Rectangle{image.Rect(-10, 40, 400, 300), e.frame}
	p := image.Pt(50, 50)
	drag(e, selectTool, p, p)
	if e.area != image.Rect(0, 40, 400, 300) {
		t.Fatal(e.area)
	}
	drag(e, selectTool, p, image.Pt(900, 800))
	if e.area != image.Rect(400, 340, 800, 600) {
		t.Fatal(e.area)
	}
	drag(e, selectTool, e.area.Min, image.Pt(100, 100))
	if e.area != image.Rect(100, 100, 800, 600) {
		t.Fatal(e.area)
	}
	drag(e, selectTool, image.Pt(80, 90), image.Pt(20, 15))
	if e.area != image.Rect(20, 15, 80, 90) {
		t.Fatal(e.area)
	}
	e.restore(true)
	if e.area != image.Rect(100, 100, 800, 600) {
		t.Fatal(e.area)
	}
}

func TestHistoryAndMove(t *testing.T) {
	e := newEditor(600, 400)
	e.area = e.frame
	p, q := image.Pt(50, 50), image.Pt(90, 70)
	drag(e, pen, p, q)
	e.brush.width = 6
	drag(e, selectTool, p, q)
	if e.marks[0].path[0] != q {
		t.Fatal("move")
	}
	e.restore(true)
	if e.marks[0].path[0] != p || e.marks[0].width != 3 {
		t.Fatal("history mutated")
	}
	e.restore(false)
	if e.marks[0].path[0] != q {
		t.Fatal("redo")
	}
	drag(e, number, p, p)
	drag(e, number, q, q)
	if e.marks[2].text != "2" {
		t.Fatal(e.marks)
	}
	e.remove()
	e.restore(true)
	if len(e.marks) != 3 {
		t.Fatal("delete undo")
	}
	e.restore(true)
	e.addText(p, "飞简")
	e.restore(false)
	if len(e.marks) != 3 || e.marks[2].text != "飞简" {
		t.Fatal("redo after new edit")
	}
}

func TestMasksAndBounds(t *testing.T) {
	e := newEditor(400, 300)
	drag(e, selectTool, image.Pt(5, 5), image.Pt(280, 180))
	for _, kind := range []tool{rectangle, oval, arrow, line, pen, mosaic, cover} {
		drag(e, kind, image.Pt(50, 50), image.Pt(310, 200))
		m := e.marks[e.selected]
		if m.kind != kind || m.path[len(m.path)-1] != e.area.Max {
			t.Fatal(m)
		}
	}
	for range 150 {
		e.addText(image.Pt(90, 90), "测试")
	}
	if len(e.undo) > 100 {
		t.Fatal("unbounded undo")
	}
}

func TestPreciseEditing(t *testing.T) {
	e := newEditor(700, 500)
	drag(e, selectTool, image.Pt(100, 100), image.Pt(600, 420))
	e.down(image.Pt(103, 200))
	e.up(image.Pt(103, 200))
	if e.area.Min.X != 100 {
		t.Fatal("edge jumped on click")
	}
	e.tool = rectangle
	e.down(image.Pt(150, 150))
	e.up(e.snap(image.Pt(300, 230)))
	if e.marks[0].path[1] != image.Pt(300, 300) || e.target(image.Pt(200, 200)) != -1 {
		t.Fatal("square or interior hit")
	}
	e.nudge(image.Pt(1, -1))
	if e.marks[0].path[0] != image.Pt(151, 149) {
		t.Fatal("nudge")
	}
	e.restore(true)
	if e.marks[0].path[0] != image.Pt(150, 150) {
		t.Fatal("undo nudge")
	}
	e.tool = arrow
	e.down(image.Pt(350, 220))
	e.up(e.snap(image.Pt(530, 233)))
	if e.marks[1].path[1].Y != 220 {
		t.Fatal("axis snap")
	}
	e.back()
	if e.tool != selectTool || len(e.marks) != 2 {
		t.Fatal("right-click dropped work")
	}
	e.back()
	if !e.area.Empty() {
		t.Fatal("reselect")
	}
	e.restore(true)
	if len(e.marks) != 2 {
		t.Fatal("restore crop")
	}
}
