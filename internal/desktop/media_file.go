package desktop

import (
	"bytes"
	"crypto/rand"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"finch/internal/attachment"
	"finch/internal/im"
	"finch/internal/im/protocol"
)

const (
	maxObjectBytes  = protocol.MaxMediaBytes
	maxSessionBytes = 512 << 20
	maxDraftFiles   = 8
)

type localAsset struct {
	thumbSize           int64
	downloaded, noThumb bool
	ref                 im.Attachment
	path                string // private snapshot, never supplied by a message
	sample              []byte // only for bundled examples
}

func (f *localAsset) open() (io.ReadSeekCloser, error) {
	if f.path != "" {
		return os.Open(f.path)
	}
	return sampleReader{bytes.NewReader(f.sample)}, nil
}

type sampleReader struct{ *bytes.Reader }

func (sampleReader) Close() error { return nil }

// Serialize directory creation with window shutdown, including pending pickers.
type spool struct {
	mu         sync.Mutex
	dir        string
	closed     bool
	persistent bool
}

func (s *spool) create(name string) (*os.File, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, os.ErrClosed
	}
	if s.dir == "" {
		dir, err := os.MkdirTemp("", "finch-attachments-")
		if err != nil {
			return nil, err
		}
		s.dir = dir
	}
	pattern := "item-*"
	if playableName(name) {
		pattern += strings.ToLower(filepath.Ext(name))
	}
	return os.CreateTemp(s.dir, pattern)
}

func (s *spool) close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	if !s.persistent && s.dir != "" {
		_ = os.RemoveAll(s.dir)
		s.dir = ""
	}
}

func (f *localAsset) discard() {
	if f.path != "" {
		_ = os.Remove(f.path)
		_ = os.Remove(f.path + ".png")
	}
}

var errPicture = attachment.ErrPicture
var errLimit = errors.New("单个附件上限 100 MB，本次预览合计上限 512 MB")

func (s *spool) importOne(path string, data []byte, asFile bool, budget int64) (*localAsset, error) {
	var src io.Reader = bytes.NewReader(data)
	name := "截图.png"
	if path != "" {
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() {
			return nil, errors.New("请选择可读取的普通文件")
		}
		if info.Size() > min(maxObjectBytes, budget) {
			return nil, errLimit
		}
		in, err := os.Open(path)
		if err != nil {
			return nil, errors.New("无法打开所选文件")
		}
		defer in.Close()
		name, src = filepath.Base(path), in
	}
	return s.snapshot(name, src, asFile, budget)
}

func (s *spool) snapshot(name string, src io.Reader, asFile bool, budget int64) (*localAsset, error) {
	out, err := s.create(name)
	if err != nil {
		return nil, errors.New("无法创建附件缓存")
	}
	f := &localAsset{path: out.Name(), ref: im.Attachment{Key: rand.Text(), Name: name}}
	ok := false
	defer func() {
		out.Close()
		if !ok {
			f.discard()
		}
	}()
	limit := min(maxObjectBytes, budget)
	n, err := io.Copy(out, io.LimitReader(src, limit+1))
	if err != nil {
		return nil, errors.New("无法复制附件")
	}
	if n > limit {
		return nil, errLimit
	}
	var prefix [512]byte
	count, err := out.ReadAt(prefix[:], 0)
	if err != nil && err != io.EOF {
		return nil, errors.New("无法读取附件")
	}
	f.ref.Size = n
	f.ref.MIME = http.DetectContentType(prefix[:count])
	if !asFile && strings.HasPrefix(name, "item-") && strings.HasPrefix(f.ref.MIME, "image/") {
		f.ref.Name = "表情包" + map[string]string{"image/png": ".png", "image/jpeg": ".jpg", "image/gif": ".gif", "image/webp": ".webp"}[f.ref.MIME]
	}
	if !asFile && (name == "截图.png" || strings.HasPrefix(f.ref.MIME, "image/") || pictureExtension(name)) {
		if _, err = out.Seek(0, 0); err != nil {
			return nil, errPicture
		}
		thumb, size, err := attachment.Thumbnail(out)
		if err != nil {
			return nil, errPicture
		}
		f.ref.Width, f.ref.Height = size.X, size.Y
		f.ref.Image = true
		if err := writeThumb(f.path, thumb); err != nil {
			return nil, errPicture
		}
	}
	ok = true
	return f, nil
}

func pictureExtension(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".png", ".jpg", ".jpeg", ".webp", ".gif":
		return true
	}
	return false
}

func playableName(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".mp4", ".mov", ".m4v", ".m4a", ".mp3", ".wav", ".aac", ".aiff", ".caf", ".ogg", ".opus":
		return true
	}
	return false
}

func (f *localAsset) save(path string) error {
	src, err := f.open()
	if err != nil {
		return err
	}
	defer src.Close()
	// Only the native save panel chooses the destination and confirms replacement.
	tmp, err := os.CreateTemp(filepath.Dir(path), ".finch-save-")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	n, err := io.Copy(tmp, src)
	if tmp.Close() != nil || err != nil || n != f.ref.Size {
		return errors.New("incomplete copy")
	}
	return os.Rename(tmp.Name(), path)
}
