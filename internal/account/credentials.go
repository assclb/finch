package account

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

var (
	ErrNoCredentials = errors.New("尚未登录飞书")
	ErrExpired       = errors.New("飞书登录已过期")
	ErrAppKey        = errors.New("未能读取飞书网页连接密钥")
)

const credentialsFile = "credentials.json"

// Credentials is the minimum state needed to reopen a session. Cookies are
// secrets: keep the file at 0600 and never write them into the message DB.
type Credentials struct {
	Region    string            `json:"region"`
	Cookies   map[string]string `json:"cookies"`
	SavedAt   int64             `json:"saved_at"`
	DeviceID  string            `json:"device_id"`
	AppKey    string            `json:"app_key"`
	UserID    string            `json:"user_id"`
	UserName  string            `json:"user_name,omitempty"`
	AvatarURL string            `json:"avatar_url,omitempty"`
	CSRF      string            `json:"csrf_token,omitempty"`
	WebAppID  string            `json:"web_app_id,omitempty"`
}

// Load reads the single saved account. dir is the account directory, not the
// application data root, so tests can use a temporary directory.
func Load(dir string) (*Credentials, error) {
	raw, err := os.ReadFile(filepath.Join(dir, credentialsFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNoCredentials
	}
	if err != nil {
		return nil, err
	}
	var c Credentials
	if err = json.Unmarshal(raw, &c); err != nil {
		return nil, fmt.Errorf("读取登录凭证失败: %w", err)
	}
	if len(c.Cookies) == 0 {
		return nil, ErrNoCredentials
	}
	return &c, nil
}

// Save replaces the file atomically so an interrupted write never leaves a
// half-valid cookie jar.
func (c *Credentials) Save(dir string) error {
	if c == nil || len(c.Cookies) == 0 {
		return ErrNoCredentials
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".credentials-*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if err = tmp.Chmod(0600); err == nil {
		_, err = tmp.Write(raw)
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(name, filepath.Join(dir, credentialsFile))
}

// Remove makes the next start show the login entry.
func Remove(dir string) error {
	err := os.Remove(filepath.Join(dir, credentialsFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func (c *Credentials) touch() {
	c.SavedAt = time.Now().Unix()
}
