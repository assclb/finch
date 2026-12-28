//go:build darwin && cgo

package screenshot

/*
#cgo CFLAGS: -fobjc-arc
#cgo LDFLAGS: -framework Cocoa -framework QuartzCore -framework ScreenCaptureKit -framework Vision -framework UniformTypeIdentifiers
#include "bridge.h"
#include <stdlib.h>
*/
import "C"
import (
	"fmt"
	"image"
	"unsafe"
)

const Available = true

// OnTiming receives a single compact metadata line (no pixels or window titles)
// reporting stage latencies in milliseconds for each screenshot reveal.
var OnTiming func(string)

// All callbacks run on the AppKit main thread. Native views retain no Go pointers.
var active *editor
var done func([]byte) bool

// State inspects metadata only. The permission check never requests access.
func State() (bool, int, bool) {
	return active != nil, int(C.fjPinCount()), C.fjAllowed() != 0
}

// Warmup quietly initializes ScreenCaptureKit's XPC service, display cache,
// and SF Symbols catalog in the background when permission is already granted.
func Warmup() {
	C.fjWarmup()
}

// Start captures the current display. A nil callback defaults to copying the selection.
func Start(window uintptr, hide, ocr bool, finish func([]byte) bool) {
	if active != nil {
		return
	}
	active = newEditor(0, 0)
	done = finish
	var mode C.int
	if ocr {
		mode = 2
	} else if finish != nil {
		mode = 1
	}
	C.fjStart(C.uintptr_t(window), flag(hide), mode)
}

// RecognizeImage runs local Apple Vision OCR on an encoded image (PNG/JPEG)
// and displays the extracted text in a floating selectable panel.
func RecognizeImage(data []byte) {
	if len(data) == 0 {
		return
	}
	C.fjRecognizeData(unsafe.Pointer(&data[0]), C.int(len(data)))
}

// PinImage opens an encoded image in an independent floating native window
// supporting drag, scroll/pinch zoom, copy, save, and OCR.
func PinImage(data []byte) {
	if len(data) == 0 {
		return
	}
	C.fjPinData(unsafe.Pointer(&data[0]), C.int(len(data)))
}

func flag(v bool) C.int {
	if v {
		return 1
	}
	return 0
}

func box(r image.Rectangle) C.FJBox {
	return C.FJBox{C.int(r.Min.X), C.int(r.Min.Y), C.int(r.Dx()), C.int(r.Dy())}
}

//export fjFinish
func fjFinish(p unsafe.Pointer, n C.int) C.int {
	cb := done
	done, active = nil, nil
	if p != nil && n > 0 && cb != nil {
		return flag(cb(C.GoBytes(p, n)))
	}
	return 0
}

//export fjInit
func fjInit(w, h C.int) { active = newEditor(int(w), int(h)) }

//export fjLogTiming
func fjLogTiming(fast, shareableMs, captureMs, winlistMs, showMs, totalMs C.int) {
	if OnTiming == nil {
		return
	}
	OnTiming(fmt.Sprintf("fast=%d shareable_ms=%d capture_ms=%d winlist_ms=%d show_ms=%d total_ms=%d",
		int(fast), int(shareableMs), int(captureMs), int(winlistMs), int(showMs), int(totalMs)))
}

//export fjWindow
func fjWindow(x, y, w, h C.int) {
	active.windows = append(active.windows, image.Rect(int(x), int(y), int(x+w), int(y+h)))
}

//export fjHover
func fjHover(x, y C.int) C.FJBox { return box(active.hover(image.Pt(int(x), int(y)))) }

//export fjEvent
func fjEvent(event, x, y C.int, text *C.char) C.int {
	e := active
	if e == nil {
		return 0
	}
	p := image.Pt(int(x), int(y))
	switch event {
	case 0:
		return flag(e.down(p))
	case 11:
		p = e.snap(p)
		fallthrough
	case 1:
		e.update(p)
	case 12:
		p = e.snap(p)
		fallthrough
	case 2:
		e.up(p)
	case 3:
		e.addText(p, C.GoString(text))
	case 4:
		e.restore(true)
	case 5:
		e.restore(false)
	case 6:
		e.remove()
	case 7:
		if e.tool == tool(x) {
			e.tool = selectTool
		} else {
			e.tool = tool(x)
		}
		e.selected = -1
	case 9:
		e.nudge(p)
	case 10:
		return flag(e.back())
	case 13:
		if k := e.edge(p); k != 0 {
			return C.int(k)
		}
		if p.In(e.area) {
			if e.tool == label {
				return 1
			}
			if e.tool == selectTool {
				return 2
			}
		}
	case 8:
		e.brush = style{int(x), int(y % 100), y >= 100}
	}
	return 0
}

//export fjState
func fjState() C.FJState {
	e := active
	if e == nil {
		return C.FJState{}
	}
	return C.FJState{C.int(e.tool), C.int(e.brush.color), C.int(e.brush.width), flag(e.brush.fill), flag(e.selected >= 0), flag(e.drag != idle), flag(len(e.undo) > 0), flag(len(e.redo) > 0), box(e.area)}
}

//export fjMarkCount
func fjMarkCount() C.int {
	if active == nil {
		return 0
	}
	return C.int(len(active.marks))
}

//export fjDraw
func fjDraw(handles C.int) {
	e := active
	if e == nil {
		return
	}
	for i, m := range e.marks {
		path := m.path
		if m.kind == arrow {
			h := arrowHead(path[0], path[1], m.width)
			path = []image.Point{path[0], path[1], h[0], path[1], h[1]}
		}
		drawMark(m, path)
		if handles != 0 && i == e.selected && e.tool == selectTool {
			r := m.bounds().Inset(-3)
			drawMark(mark{kind: selectTool}, []image.Point{r.Min, r.Max})
		}
	}
}

func drawMark(m mark, path []image.Point) {
	pts := make([]C.int, 0, len(path)*2)
	for _, p := range path {
		pts = append(pts, C.int(p.X), C.int(p.Y))
	}
	str := C.CString(m.text)
	C.fjMark(C.int(m.kind), C.int(m.color), C.int(m.width), flag(m.fill), &pts[0], C.int(len(path)), str)
	C.free(unsafe.Pointer(str))
}
