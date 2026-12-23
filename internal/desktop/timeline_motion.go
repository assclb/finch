package desktop

import (
	"context"
	"time"

	"finch/internal/attachment"
	"github.com/egoist/mygo/ui"
)

const (
	maxTimelineAnimations = 5
	timelineAnimMaxEdge   = 240
)

type timelineSlot struct {
	fileKey string
	visible bool
	cancel  context.CancelFunc
	done    chan ui.VideoDecoder
	player  *ui.VideoPlayer
}

func (s *timelineSlot) stop() {
	if s.cancel != nil {
		s.cancel()
	}
	if s.done != nil {
		select {
		case dec := <-s.done:
			closeVideoDecoder(dec)
		default:
		}
	}
	if s.player != nil {
		s.player.Close()
	}
	*s = timelineSlot{}
}

// timelineMotion manages a small, viewport-gated pool of animated image players
// in the active chat timeline. Any item scrolled out of view, or when the window
// is hidden/unfocused, is immediately closed to guarantee 0% idle CPU.
type timelineMotion struct {
	slots       map[string]*timelineSlot
	notAnimated map[string]bool
	activeCount int
}

func (m *timelineMotion) stopAll() {
	for k, s := range m.slots {
		s.stop()
		delete(m.slots, k)
	}
	m.activeCount = 0
}

func (m *timelineMotion) forgetFile(fileKey string) {
	delete(m.notAnimated, fileKey)
	for k, s := range m.slots {
		if s.fileKey == fileKey {
			s.stop()
			delete(m.slots, k)
		}
	}
}

func (m *timelineMotion) endFrame() {
	for k, s := range m.slots {
		if !s.visible {
			s.stop()
			delete(m.slots, k)
			continue
		}
		s.visible = false
	}
	m.activeCount = 0
}

func (m *timelineMotion) playerFor(c *ui.Context, slotKey string, f *localAsset, allowed bool, wake func()) *ui.VideoPlayer {
	if !allowed || slotKey == "" || f == nil || !f.ref.Image || f.ref.MIME == "image/jpeg" {
		return nil
	}
	fileKey := f.ref.Key
	if m.notAnimated[fileKey] {
		return nil
	}
	if m.slots != nil {
		if s := m.slots[slotKey]; s != nil {
			s.visible = true
			if s.done != nil {
				select {
				case dec := <-s.done:
					s.done = nil
					if dec == nil {
						if m.notAnimated == nil {
							m.notAnimated = make(map[string]bool)
						}
						if len(m.notAnimated) >= 256 {
							clear(m.notAnimated)
						}
						m.notAnimated[fileKey] = true
						s.stop()
						delete(m.slots, slotKey)
						return nil
					}
					if p, err := ui.NewVideoPlayer(dec); err == nil {
						s.player = p.SetLoop(true)
					} else {
						closeVideoDecoder(dec)
						s.stop()
						delete(m.slots, slotKey)
						return nil
					}
				default:
					c.After(35 * time.Millisecond)
					return nil
				}
			}
			if s.player != nil {
				m.activeCount++
				return s.player
			}
			return nil
		}
	}
	if len(m.slots) >= maxTimelineAnimations || m.activeCount >= maxTimelineAnimations {
		return nil
	}
	if m.slots == nil {
		m.slots = make(map[string]*timelineSlot)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan ui.VideoDecoder, 1)
	s := &timelineSlot{
		fileKey: fileKey,
		visible: true,
		cancel:  cancel,
		done:    done,
	}
	m.slots[slotKey] = s
	src := *f
	go func() {
		dec := decodeAssetAnimation(ctx, src, timelineAnimMaxEdge)
		if ctx.Err() != nil {
			closeVideoDecoder(dec)
			dec = nil
		}
		done <- dec
		if wake != nil {
			wake()
		}
	}()
	c.After(35 * time.Millisecond)
	return nil
}

func decodeAssetAnimation(ctx context.Context, file localAsset, maxEdge int) ui.VideoDecoder {
	if ctx.Err() != nil {
		return nil
	}
	in, err := file.open()
	if err != nil {
		return nil
	}
	defer in.Close()
	data, err := attachment.ReadAnimated(in, autoImageLimit)
	if err != nil || ctx.Err() != nil || len(data) == 0 {
		return nil
	}
	return decodeAnimation(data, maxEdge)
}
