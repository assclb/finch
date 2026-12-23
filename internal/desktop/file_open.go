package desktop

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

func sanitizeExternalName(name, mime string) string {
	base := filepath.Base(strings.TrimSpace(name))
	base = strings.Map(func(r rune) rune {
		if r == '/' || r == '\\' || r == 0 || r == ':' {
			return '_'
		}
		return r
	}, base)
	if base == "" || base == "." || base == ".." {
		base = "附件"
	}
	if filepath.Ext(base) == "" {
		if ext := map[string]string{
			"image/png":       ".png",
			"image/jpeg":      ".jpg",
			"image/gif":       ".gif",
			"image/webp":      ".webp",
			"application/pdf": ".pdf",
			"text/plain":      ".txt",
		}[mime]; ext != "" {
			base += ext
		}
	}
	return base
}

func (a *App) openCacheDir() string {
	dir := a.media.spool.dir
	if dir == "" {
		dir = filepath.Join(os.TempDir(), "finch-open-cache")
	} else {
		dir = filepath.Join(dir, "OpenCache")
	}
	return dir
}

func (a *App) clearOpenCache() {
	if a.media.spool.dir == "" {
		return
	}
	_ = os.RemoveAll(filepath.Join(a.media.spool.dir, "OpenCache"))
}

// materializeForExternal returns a local path with the attachment's real file
// extension so macOS QuickLook and default apps recognize its type. On APFS
// os.Link uses zero extra disk space; falls back to copying when needed.
func (a *App) materializeForExternal(f *localAsset) (string, error) {
	if f == nil {
		return "", errors.New("附件不可用")
	}
	key := f.ref.Key
	if key == "" {
		key = f.ref.Name
	}
	sum := sha256.Sum256([]byte(key + "|" + f.path))
	sub := filepath.Join(a.openCacheDir(), hex.EncodeToString(sum[:8]))
	if err := os.MkdirAll(sub, 0700); err != nil {
		return "", err
	}
	dest := filepath.Join(sub, sanitizeExternalName(f.ref.Name, f.ref.MIME))
	if info, err := os.Stat(dest); err == nil && info.Mode().IsRegular() && (f.ref.Size == 0 || info.Size() == f.ref.Size) {
		return dest, nil
	}
	_ = os.Remove(dest)
	if f.path != "" {
		if err := os.Link(f.path, dest); err == nil {
			return dest, nil
		}
	}
	in, err := f.open()
	if err != nil {
		return "", err
	}
	defer in.Close()
	out, err := os.OpenFile(dest, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		_ = os.Remove(dest)
		return "", err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(dest)
		return "", err
	}
	return dest, nil
}

func (a *App) launchExternalAsset(f *localAsset, mode string) {
	if f == nil || runtime.GOOS != "darwin" {
		return
	}
	dest, err := a.materializeForExternal(f)
	if err != nil {
		a.problem = "无法打开附件，请尝试另存为"
		return
	}
	go func() {
		var cmd *exec.Cmd
		switch mode {
		case "quicklook":
			cmd = exec.Command("/usr/bin/qlmanage", "-p", dest)
		case "reveal":
			cmd = exec.Command("/usr/bin/open", "-R", dest)
		default:
			cmd = exec.Command("/usr/bin/open", dest)
		}
		_ = cmd.Run()
	}()
}

func (a *App) openAssetWithApp(f *localAsset)    { a.launchExternalAsset(f, "open") }
func (a *App) revealAssetInFinder(f *localAsset) { a.launchExternalAsset(f, "reveal") }
func (a *App) quickLookAsset(f *localAsset)      { a.launchExternalAsset(f, "quicklook") }
