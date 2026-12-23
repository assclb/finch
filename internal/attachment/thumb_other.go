//go:build !darwin

package attachment

import "image"

func decodeScaledNative([]byte, int, int) (*image.RGBA, image.Point, bool) {
	return nil, image.Point{}, false
}
