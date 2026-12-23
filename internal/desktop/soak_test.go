package desktop

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"finch/internal/im"
	"finch/internal/im/protocol"
	"finch/internal/im/storage"
	"github.com/egoist/mygo/ui"
)

type soakFeed struct {
	fakeService
	end     int32
	repairs int
}

func (s *soakFeed) List(ctx context.Context, expected, token string) (protocol.Inbox, error) {
	box, err := s.fakeService.List(ctx, expected, token)
	box.Chats = box.Chats[:1]
	box.Chats[0].Position = s.end
	for i := range 12 {
		id := "group-" + strconv.Itoa(i)
		box.Chats = append(box.Chats, protocol.Chat{ID: id, Name: id, Type: im.Group, SelfID: "me", Position: 50})
	}
	return box, err
}

func soakMessage(id string, pos int32) im.Message {
	m := positionedMessage(pos)
	m.ChatID, m.ChatName, m.From = id, id, "u1"
	m.Content = m.ID + strings.Repeat("合成聊天消息", 48)
	return m
}

func (s *soakFeed) History(_ context.Context, c protocol.Chat, token string) (protocol.HistoryPage, error) {
	end := c.Position
	if token != "" {
		s.repairs++
		n, err := strconv.Atoi(token)
		if err != nil {
			return protocol.HistoryPage{}, err
		}
		end = int32(n)
	}
	var page protocol.HistoryPage
	for i := max(1, end-49); i <= end; i++ {
		page.Messages = append(page.Messages, soakMessage(c.ID, i))
	}
	return page, nil
}

// Opt-in with FINCH_SOAK_ROUNDS. All traffic is synthetic and the database
// is disposable. Sample current RSS, not the high-water mark, on macOS.
func TestDesktopSoak(t *testing.T) {
	if os.Getenv("FINCH_SOAK_ROUNDS") == "" {
		t.Skip("set FINCH_SOAK_ROUNDS to enable")
	}
	rounds, err := strconv.Atoi(os.Getenv("FINCH_SOAK_ROUNDS"))
	if err != nil || rounds < 1 || rounds > 100000 {
		t.Fatal("invalid rounds")
	}
	var pause time.Duration
	if v := os.Getenv("FINCH_SOAK_PAUSE"); v != "" {
		pause, err = time.ParseDuration(v)
		if err != nil || pause < 0 {
			t.Fatal("invalid pause")
		}
	}
	path := filepath.Join(t.TempDir(), "chat.sqlite")
	db, err := storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	s := &soakFeed{end: 50}
	a := NewConnected(t.Context(), db, s)
	t.Cleanup(a.CloseMedia)
	tt := ui.NewTester(a.View, 730, 520)
	waitJobs(t, a, tt, 0)
	a.live.pushes = make(chan streamEvent, 8)
	png, err := sampleCover()
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	sample := func(step int) {
		rss, err := exec.Command("ps", "-o", "rss=", "-p", strconv.Itoa(os.Getpid())).Output()
		if err != nil {
			t.Fatal(err)
		}
		file, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		var stats runtime.MemStats
		runtime.ReadMemStats(&stats)
		t.Logf("round=%d elapsed=%s rssKiB=%s heapKiB=%d totalAllocMiB=%d dbKiB=%d thumbsKiB=%d goroutines=%d repairs=%d", step, time.Since(start).Round(time.Millisecond), strings.TrimSpace(string(rss)), stats.HeapAlloc>>10, stats.TotalAlloc>>20, file.Size()>>10, a.media.thumbBytes()>>10, runtime.NumGoroutine(), s.repairs)
	}
	runtime.GC()
	sample(0)
	for i := 1; i <= rounds; i++ {
		from := s.end
		s.end += 25
		var batch []im.Message
		for pos := from + 1; pos <= s.end; pos++ {
			if i%20 == 0 && pos == from+5 {
				continue
			}
			batch = append(batch, soakMessage("a", pos))
		}
		a.live.pushes <- streamEvent{rows: batch}
		if i%5 == 0 {
			a.live.pushes <- streamEvent{rows: batch}
		}
		tt.Frame()
		waitJobs(t, a, tt, 0)
		if i%30 == 0 {
			s.end += 57
			a.live.pushes <- streamEvent{restored: true}
			tt.Frame()
			waitJobs(t, a, tt, 0)
		}
		tr := a.live.inbox["a"]
		if tr.covered != s.end || tr.gapProblem != "" || tr.last.Position != int64(s.end) || a.problem != "" {
			t.Fatalf("round %d covered=%d want=%d preview=%d gap=%q err=%q", i, tr.covered, s.end, tr.last.Position, tr.gapProblem, a.problem)
		}
		for pos := from + 1; pos <= s.end; pos++ {
			m, e := db.Get("a", positionedMessage(pos).ID)
			if e != nil || m.Position != int64(pos) {
				t.Fatal(i, pos, e)
			}
		}
		if i%4 == 0 {
			a.choose("group-" + strconv.Itoa(i/4%12))
			waitJobs(t, a, tt, 0)
			f := &localAsset{ref: im.Attachment{Key: strconv.Itoa(i), Name: "cover.png", Image: true, MIME: "image/png", Size: int64(len(png))}, sample: png}
			if a.media.thumb(f) == nil {
				t.Fatal("thumbnail")
			}
			a.showAsset(f)
			mediaIdle(t, a, tt)
			if a.display.bitmap == nil {
				t.Fatal("preview")
			}
			a.closeViewer()
			a.choose("a")
			waitJobs(t, a, tt, 0)
		}
		if len(a.chat.messages) > 100 || len(a.live.recent) > 8 || a.media.thumbBytes() > thumbBudget || a.display.bitmap != nil || a.live.pending != 0 || a.problem != "" {
			t.Fatal("unsettled", i, a.problem)
		}
		if i%20 == 0 || i == rounds {
			sample(i)
		}
		time.Sleep(pause)
	}
	if want := rounds/20 + 2*(rounds/30); s.repairs != want {
		t.Fatalf("history requests %d, want %d", s.repairs, want)
	}
	runtime.GC()
	sample(rounds)
}
