package desktop

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"time"

	"finch/internal/im"
	"github.com/egoist/mygo/ui"
)

type voiceKey struct {
	Chat string
	ID   string
	Att  string
}

func voiceKeyFor(m im.Message) voiceKey {
	attKey := ""
	if m.Attachment != nil {
		attKey = m.Attachment.Key
	}
	return voiceKey{Chat: m.ChatID, ID: m.ID, Att: attKey}
}

type voicePlayer struct {
	mu      sync.Mutex
	gen     uint64
	key     voiceKey
	loading bool
	playing bool
	cancel  context.CancelFunc
	tmpWav  string
	errMsg  string
}

func (v *voicePlayer) stop() {
	v.mu.Lock()
	v.gen++
	cancel := v.cancel
	tmp := v.tmpWav
	v.key = voiceKey{}
	v.loading = false
	v.playing = false
	v.cancel = nil
	v.tmpWav = ""
	v.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if tmp != "" {
		_ = os.Remove(tmp)
	}
}

func (v *voicePlayer) stateFor(k voiceKey) (loading, playing bool, errMsg string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.key != k {
		return false, false, ""
	}
	return v.loading, v.playing, v.errMsg
}

func (v *voicePlayer) activeForMessage(ref messageRef) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return (v.loading || v.playing) && v.key.Chat == ref.Chat && v.key.ID == ref.ID
}

func (a *App) toggleVoicePlay(m im.Message) {
	if m.Attachment == nil {
		return
	}
	k := voiceKeyFor(m)
	msgKey := ref(m)
	loading, playing, _ := a.voice.stateFor(k)
	if loading || playing {
		a.voice.stop()
		return
	}
	if runtime.GOOS != "darwin" {
		a.problem = "当前平台暂不支持内联播放语音"
		return
	}
	a.voice.stop()
	if f := a.asset(m); f != nil {
		a.startVoiceAsset(k, f)
		return
	}
	if a.live == nil {
		return
	}
	source, ok := a.live.api.(mediaSource)
	if !ok {
		return
	}
	ctx, cancel := context.WithCancel(a.live.ctx)
	a.voice.mu.Lock()
	a.voice.gen++
	gen := a.voice.gen
	a.voice.key = k
	a.voice.loading = true
	a.voice.playing = false
	a.voice.cancel = cancel
	a.voice.errMsg = ""
	a.voice.mu.Unlock()

	budget := min(int64(autoImageLimit), maxSessionBytes-a.media.used)
	if budget <= 0 {
		cancel()
		a.voice.mu.Lock()
		if a.voice.gen == gen {
			a.voice.loading = false
			a.voice.cancel = nil
			a.voice.errMsg = "本地附件缓存已满，请先清理缓存"
		}
		a.voice.mu.Unlock()
		return
	}
	l := a.live
	l.job(func() func() {
		task := newProgress(ctx, m.Attachment.Size)
		f, err := a.media.spool.fetch(source, m, task, budget)
		task.stop()
		return func() {
			defer cancel()
			if ctx.Err() != nil || (a.live != nil && (a.live.recalled[msgKey] || (a.active != k.Chat && !slices.Contains(a.live.recent, k.Chat)))) {
				if f != nil {
					f.discard()
				}
				return
			}
			a.voice.mu.Lock()
			stale := a.voice.gen != gen || a.voice.key != k
			a.voice.mu.Unlock()
			if stale {
				if f != nil {
					f.discard()
				}
				return
			}
			if err != nil || f == nil {
				if f != nil {
					f.discard()
				}
				a.voice.mu.Lock()
				if a.voice.gen == gen && a.voice.key == k {
					a.voice.loading = false
					a.voice.cancel = nil
					a.voice.errMsg = "语音下载失败"
				}
				a.voice.mu.Unlock()
				return
			}
			f.downloaded = true
			a.media.add(f)
			a.bindAsset(m, f)
			a.startVoiceAsset(k, f)
		}
	})
}

func (a *App) startVoiceAsset(k voiceKey, f *localAsset) {
	if f == nil {
		return
	}
	srcPath, err := a.materializeForExternal(f)
	if err != nil {
		a.voice.mu.Lock()
		a.voice.gen++
		a.voice.key = k
		a.voice.loading = false
		a.voice.playing = false
		a.voice.errMsg = "无法准备语音文件"
		a.voice.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.voice.mu.Lock()
	a.voice.gen++
	gen := a.voice.gen
	a.voice.key = k
	a.voice.loading = false
	a.voice.playing = true
	a.voice.cancel = cancel
	a.voice.errMsg = ""
	a.voice.mu.Unlock()

	go func() {
		defer cancel()
		playPath := srcPath
		tmpWav := ""
		ext := filepath.Ext(srcPath)
		if ext == ".opus" || ext == ".ogg" || ext == "" {
			tmpFile, e := os.CreateTemp("", "finch-voice-*.wav")
			if e == nil {
				tmpWav = tmpFile.Name()
				tmpFile.Close()
				conv := exec.CommandContext(ctx, "/usr/bin/afconvert", "-f", "WAVE", "-d", "LEI16", srcPath, tmpWav)
				if conv.Run() == nil {
					playPath = tmpWav
				} else {
					_ = os.Remove(tmpWav)
					tmpWav = ""
				}
			}
		}
		if tmpWav != "" {
			a.voice.mu.Lock()
			if a.voice.gen == gen && a.voice.key == k {
				a.voice.tmpWav = tmpWav
			} else {
				_ = os.Remove(tmpWav)
				a.voice.mu.Unlock()
				return
			}
			a.voice.mu.Unlock()
		}
		cmd := exec.CommandContext(ctx, "/usr/bin/afplay", playPath)
		err := cmd.Run()
		if tmpWav != "" {
			_ = os.Remove(tmpWav)
		}
		a.voice.mu.Lock()
		if a.voice.gen == gen && a.voice.key == k {
			a.voice.playing = false
			a.voice.loading = false
			a.voice.tmpWav = ""
			a.voice.cancel = nil
			if err != nil && ctx.Err() == nil {
				a.voice.errMsg = "播放失败"
			} else {
				a.voice.key = voiceKey{}
			}
		}
		a.voice.mu.Unlock()
		a.wakeMedia()
	}()
}

func formatMediaDuration(ms int) string {
	if ms <= 0 {
		return ""
	}
	secs := max(1, (ms+500)/1000)
	if secs < 60 {
		return fmt.Sprintf("%d\"", secs)
	}
	return fmt.Sprintf("%d:%02d", secs/60, secs%60)
}

func (a *App) voiceBubble(c *ui.Context, m im.Message, bg ui.Color, width float32) {
	pal := colors(c)
	att := m.Attachment
	if att == nil {
		return
	}
	k := voiceKeyFor(m)
	loading, playing, errMsg := a.voice.stateFor(k)
	secs := max(1, (att.Duration+500)/1000)
	pillW := min(width, float32(132+min(secs, 60)*2))
	durLabel := formatMediaDuration(att.Duration)
	if durLabel == "" {
		durLabel = "语音"
	}

	uiKey := m.ID
	if att.Key != "" {
		uiKey += "-" + att.Key
	}
	ui.Column(c.Key("voice-"+uiKey)).MaxWidth(min(width, 360)).Gap(6).Children(func() {
		b := ui.ButtonBase(c.Key("vbtn-"+uiKey)).Width(pillW).Height(40).Padding(0, 12).Radius(10).
			Background(bg).AlignItems(ui.Center).Gap(9).Justify(ui.Start).
			Label("播放语音 " + durLabel).ContextMenu(a.menuFor(c, m))
		if b.Hovered() {
			b.Border(1, pal.blue)
		}
		b.Children(func() {
			icon := "play.fill"
			col := pal.blue
			if playing {
				icon = "stop.fill"
			} else if loading {
				icon = "ellipsis"
				col = pal.muted
			}
			symbol(c, icon, 14, col)
			symbol(c, "waveform", 16, pal.ink)
			ui.Spacer(c)
			status := durLabel
			if loading {
				status = "加载中…"
			} else if playing {
				status = "播放中 · " + durLabel
			}
			ui.Text(c, status).FontSize(12.5).FontWeight(550).TextColor(pal.ink)
		})
		if b.Clicked() {
			a.toggleVoicePlay(m)
		}
		if playing {
			c.After(300 * time.Millisecond)
		}
		if errMsg != "" {
			ui.Text(c, errMsg).FontSize(11.5).TextColor(pal.danger)
		}
		if att.Transcript != "" {
			ui.Column(c).MaxWidth(min(width, 360)).Padding(7, 11).Radius(8).Background(pal.sidebar).Border(1, pal.rule).Gap(3).Children(func() {
				ui.Text(c, "语音转文字").FontSize(11).TextColor(pal.muted)
				ui.Text(c, att.Transcript).Selectable().FontSize(13.5 + float32(a.prefs.Font)).LineHeight(1.4).TextColor(pal.ink)
			})
		}
	})
}
