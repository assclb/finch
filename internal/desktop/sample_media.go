package desktop

import (
	"bytes"
	"image/color"
	"image/png"
	"sync"
	"time"

	"finch/internal/preview"
	"finch/internal/im"
)

var sampleCover = sync.OnceValues(func() ([]byte, error) { return drawCover(1) })

func drawCover(index int) ([]byte, error) {
	var buf bytes.Buffer
	err := png.Encode(&buf, covers[index].Image(960, 612, color.Black))
	return buf.Bytes(), err
}

// Only the sample peer owns the bytes. The timeline receives normal push frames.
func (a *App) sampleMedia(stamp time.Time) ([]im.Message, error) {
	cover, err := sampleCover()
	if err != nil {
		return nil, err
	}
	spec := []byte("夏日海岸 · 插画规范\n封面尺寸 960 × 612 px\n格式 PNG\n标题区域留在左上角。\n")
	var batch []im.Message
	for i, f := range []*localAsset{
		{ref: im.Attachment{Key: "cover", Name: "夏日海岸.png", Image: true, MIME: "image/png", Width: 960, Height: 612}, sample: cover},
		{ref: im.Attachment{Key: "spec", Name: "插画规范.txt", MIME: "text/plain"}, sample: spec},
	} {
		f.ref.Size = int64(len(f.sample))
		a.media.add(f)
		row, err := preview.SampleAttachment(a.chatInfo("xu"), f.ref, stamp.Add(time.Duration(i-1)*time.Second))
		if err != nil {
			return nil, err
		}
		batch = append(batch, row)
	}
	return batch, nil
}
