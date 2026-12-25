package account

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	qrcode "github.com/skip2/go-qrcode"
)

// QRStep is the state the login window paints. 1 waits for a scan, 2 waits for
// confirmation on the phone, and the terminal states are reported as errors.
type QRStep struct {
	Code     int
	NextStep string
	LoggedIn bool
}

func (s QRStep) Waiting() bool { return s.Code == 1 || s.Code == 0 && s.NextStep == "qr_login_polling" }
func (s QRStep) Scanned() bool { return s.Code == 2 }
func (s QRStep) Expired() bool { return s.Code == 3 || s.Code == 4 || s.Code == 5 }

// Login owns one QR handshake. Cookies live only in this client's jar until
// Finish copies them into Credentials.
type Login struct {
	region  Region
	client  *http.Client
	flowKey string
	token   string
	png     []byte
}

func NewLogin(region Region) (*Login, error) {
	client, err := newLoginClient()
	if err != nil {
		return nil, err
	}
	return &Login{region: region, client: client}, nil
}

func (l *Login) QR() []byte { return l.png }

func (l *Login) post(ctx context.Context, endpoint string, body any, flowKey string) (*http.Response, error) {
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-App-Id", "1")
	req.Header.Set("X-Api-Version", "1.0.8")
	req.Header.Set("X-Device-Info", "platform=websdk")
	req.Header.Set("X-Terminal-Type", "2")
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Origin", l.region.AccountsBase)
	req.Header.Set("Referer", l.region.loginPageURL())
	if flowKey != "" {
		req.Header.Set("X-Flow-Key", flowKey)
	}
	return l.client.Do(req)
}

// Init receives the login token and renders the QR image the user scans.
func (l *Login) Init(ctx context.Context) error {
	res, err := l.post(ctx, l.region.qrInitURL(), map[string]string{"redirect_uri": l.region.qrRedirect()}, "")
	if err != nil {
		return fmt.Errorf("发起扫码登录失败: %w", err)
	}
	defer res.Body.Close()
	if err = checkStatus(res, "扫码登录"); err != nil {
		return err
	}
	var body struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Data    struct {
			NextStep string `json:"next_step"`
			StepInfo struct {
				Token string `json:"token"`
			} `json:"step_info"`
		} `json:"data"`
	}
	if err = readJSON(res, &body); err != nil {
		return err
	}
	if body.Code != 0 {
		return fmt.Errorf("发起扫码登录失败: %s", strings.TrimSpace(body.Message))
	}
	l.flowKey = res.Header.Get("X-Flow-Key")
	l.token = body.Data.StepInfo.Token
	if l.flowKey == "" || l.token == "" {
		return errors.New("扫码登录响应缺少 token 或流程标识")
	}
	content, err := json.Marshal(map[string]any{"qrlogin": map[string]string{"token": l.token}})
	if err != nil {
		return err
	}
	png, err := qrcode.Encode(string(content), qrcode.Medium, 512)
	if err != nil {
		return fmt.Errorf("生成登录二维码失败: %w", err)
	}
	l.png = png
	return nil
}

// Poll asks once whether the phone has confirmed. It reports the raw step so
// the window can say "等待扫码", "已扫码" or "二维码已过期".
func (l *Login) Poll(ctx context.Context) (QRStep, error) {
	if l.flowKey == "" {
		return QRStep{}, errors.New("尚未发起扫码登录")
	}
	res, err := l.post(ctx, l.region.qrPollURL(), struct{}{}, l.flowKey)
	if err != nil {
		return QRStep{}, fmt.Errorf("查询扫码状态失败: %w", err)
	}
	defer res.Body.Close()
	if err = checkStatus(res, "扫码状态"); err != nil {
		return QRStep{}, err
	}
	var body struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Data    struct {
			NextStep string `json:"next_step"`
			StepInfo struct {
				Status int `json:"status"`
			} `json:"step_info"`
		} `json:"data"`
	}
	if err = readJSON(res, &body); err != nil {
		return QRStep{}, err
	}
	if body.Code != 0 {
		return QRStep{}, fmt.Errorf("查询扫码状态失败: %s", strings.TrimSpace(body.Message))
	}
	return QRStep{Code: body.Data.StepInfo.Status, NextStep: body.Data.NextStep, LoggedIn: l.hasSession()}, nil
}

func (l *Login) hasSession() bool {
	u, err := url.Parse(l.region.AccountsBase)
	if err != nil || l.client.Jar == nil {
		return false
	}
	for _, cookie := range l.client.Jar.Cookies(u) {
		if cookie.Name == "session" && cookie.Value != "" {
			return true
		}
	}
	return false
}

// Finish validates the cookies, fetches the account identity and the appKey
// used to sign the WebSocket URL, and returns the credentials to save.
func (l *Login) Finish(ctx context.Context) (*Credentials, error) {
	if !l.hasSession() {
		return nil, errors.New("登录流程已结束，但没有拿到 session cookie")
	}
	cookies := l.cookies()
	if cookies["session"] == "" {
		return nil, errors.New("登录流程已结束，但没有拿到 session cookie")
	}
	creds := &Credentials{Region: l.region.Name, Cookies: cookies, DeviceID: cookies["passport_web_did"], CSRF: cookies["swp_csrf_token"]}
	client := newAuthedClient(l.region, cookies, 20*time.Second)
	// The QR init asked Feishu to land on /next/messenger. Visiting it is what
	// a browser does after confirmation and lets the web app set its tenant
	// cookies before the messenger page is fetched for appKey.
	primeWeb(ctx, client, l.region)
	mergeJarCookies(client.Jar, l.region, creds.Cookies)
	err := creds.refresh(ctx, client, l.region)
	mergeJarCookies(client.Jar, l.region, creds.Cookies)
	if err != nil && !errors.Is(err, ErrAppKey) {
		return nil, err
	}
	return creds, err
}

func primeWeb(ctx context.Context, client *http.Client, region Region) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, region.qrRedirect(), nil)
	if err != nil {
		return
	}
	req.Header.Set("Accept", "text/html,application/xhtml+xml")
	res, err := client.Do(req)
	if err != nil {
		return
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 1<<20))
}

func mergeJarCookies(jar http.CookieJar, region Region, cookies map[string]string) {
	if jar == nil {
		return
	}
	for _, raw := range []string{region.AccountsBase, region.LoginBase, region.APIBase, region.WebOrigin, region.FileBase} {
		u, err := url.Parse(raw)
		if err != nil {
			continue
		}
		for _, cookie := range jar.Cookies(u) {
			if cookie.Name != "" && cookie.Value != "" {
				cookies[cookie.Name] = cookie.Value
			}
		}
	}
}

func (l *Login) cookies() map[string]string {
	out := map[string]string{}
	if l.client.Jar == nil {
		return out
	}
	for _, raw := range []string{l.region.AccountsBase, l.region.LoginBase, l.region.APIBase, l.region.WebOrigin, l.region.FileBase} {
		u, err := url.Parse(raw)
		if err != nil {
			continue
		}
		for _, cookie := range l.client.Jar.Cookies(u) {
			if cookie.Name != "" && cookie.Value != "" {
				out[cookie.Name] = cookie.Value
			}
		}
	}
	return out
}
