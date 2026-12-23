//go:build !darwin || !cgo

package screenshot

const Available = false

func State() (bool, int, bool) { return false, 0, false }

func Start(window uintptr, hide, ocr bool, finish func([]byte) bool) {}

func RecognizeImage([]byte) {}

func PinImage([]byte) {}
