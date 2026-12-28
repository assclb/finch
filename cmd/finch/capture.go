package main

import (
	"log"
	"path/filepath"

	"finch/internal/desktop"
	"finch/internal/screenshot"

	"github.com/egoist/mygo"
)

func (s *shell) startCaptureKeys() {
	if !screenshot.Available {
		return
	}
	start := func(h *windowHotkey, name, def, alt string, ocr bool) {
		*h = windowHotkey{path: filepath.Join(s.root, name), register: mygo.GlobalShortcut.Register, unregister: mygo.GlobalShortcut.Unregister, toggle: func() {
			if !s.quitting {
				screenshot.Start(0, false, ocr, nil)
			}
		}}
		h.startWith(def, alt)
		log.Printf("%s %s %s", name, h.Current, h.Notice)
	}
	start(&s.shot, "screenshot-shortcut", desktop.DefaultShotShortcut, "Ctrl+Alt+A", false)
	start(&s.ocr, "ocr-shortcut", desktop.DefaultOCRShortcut, "", true)
	screenshot.OnTiming = func(report string) {
		_ = s.appendConnectionLog("screenshot " + report)
	}
	screenshot.Warmup()
}

func (s *shell) wireCapture(app *desktop.App) {
	if !screenshot.Available {
		return
	}
	app.ShotShortcut = &s.shot.WindowShortcut
	app.OCRShortcut = &s.ocr.WindowShortcut
	app.RecognizeImage = screenshot.RecognizeImage
	app.PinImage = screenshot.PinImage
	app.Capture = func(hide, ocr bool, insert func([]byte) bool) {
		if ocr {
			screenshot.Start(s.window.NativeHandle(), hide, true, nil)
			return
		}
		screenshot.Start(s.window.NativeHandle(), hide, false, func(data []byte) bool {
			if s.quitting || s.app != app || !insert(data) {
				return false
			}
			s.window.Invalidate()
			return true
		})
	}
}
