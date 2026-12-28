//go:build !darwin || !cgo

package screenshot

const Available = false

var OnTiming func(string)

func State() (bool, int, bool) { return false, 0, false }

func Warmup() {}

func Start(window uintptr, hide, ocr bool, finish func([]byte) bool) {}

func RecognizeImage([]byte) {}

func PinImage([]byte) {}
