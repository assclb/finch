package account

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"
)

const userAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/150.0.0.0 Safari/537.36"

var (
	appKeyPatterns = []*regexp.Regexp{
		regexp.MustCompile(`appKey\s*:\s*"([^"]+)"`),
		regexp.MustCompile(`appKey\s*:\s*'([^']+)'`),
		regexp.MustCompile(`"appKey"\s*:\s*"([^"]+)"`),
	}
	teaAppIDPattern = regexp.MustCompile(`teaAppId["']?\s*:\s*["']?(\d+)`)
)

// cookieTransport adds the saved session to requests to the account's own
// sites. It deliberately drops cookies for any other host, so an avatar CDN or
// a redirect cannot receive them.
type cookieTransport struct {
	base        http.RoundTripper
	cookies     map[string]string
	region      Region
	hosts       map[string]bool
	originHosts map[string]bool
	cookie      string
	webOrigin   string
}

func newCookieTransport(region Region, cookies map[string]string) *cookieTransport {
	base, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		base = &http.Transport{}
	}
	hosts := map[string]bool{}
	origins := map[string]bool{}
	for _, raw := range []string{region.AccountsBase, region.LoginBase, region.APIBase, region.WebOrigin, region.FileBase} {
		if u, err := url.Parse(raw); err == nil && u.Hostname() != "" {
			hosts[strings.ToLower(u.Hostname())] = true
		}
	}
	// The messenger page behaves like a browser navigation and expects only
	// User-Agent; sending an API Origin/Referer causes tenant redirect loops.
	for _, raw := range []string{region.AccountsBase, region.LoginBase, region.APIBase, region.FileBase} {
		if u, err := url.Parse(raw); err == nil && u.Hostname() != "" {
			origins[strings.ToLower(u.Hostname())] = true
		}
	}
	return &cookieTransport{base: base.Clone(), cookies: cookies, region: region, hosts: hosts, originHosts: origins,
		cookie: cookieHeader(cookies), webOrigin: region.WebOrigin}
}

// cookieHost accepts the account's own domains and their tenant subdomains,
// such as fzzz.feishu.cn, which the messenger page redirects to after login.
// Cookies never go to arbitrary hosts.
func (t *cookieTransport) cookieHost(host string) bool {
	host = strings.ToLower(host)
	if t.hosts[host] {
		return true
	}
	switch t.region.Name {
	case "feishu":
		return host == "feishu.cn" || strings.HasSuffix(host, ".feishu.cn")
	case "lark":
		return host == "larksuite.com" || strings.HasSuffix(host, ".larksuite.com")
	}
	return false
}

func (t *cookieTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	r := req.Clone(req.Context())
	if r.Header.Get("User-Agent") == "" {
		r.Header.Set("User-Agent", userAgent)
	}
	host := strings.ToLower(r.URL.Hostname())
	secureOrExplicit := r.URL.Scheme == "https" || t.hosts[host]
	if secureOrExplicit && t.cookieHost(host) {
		if r.Header.Get("Cookie") == "" {
			r.Header.Set("Cookie", t.cookie)
		}
		if t.originHosts[host] {
			if r.Header.Get("Origin") == "" {
				r.Header.Set("Origin", t.webOrigin)
			}
			if r.Header.Get("Referer") == "" {
				r.Header.Set("Referer", t.webOrigin+"/")
			}
		}
	}
	return t.base.RoundTrip(r)
}

func (t *cookieTransport) CloseIdleConnections() {
	if close, ok := t.base.(interface{ CloseIdleConnections() }); ok {
		close.CloseIdleConnections()
	}
}

// cookieHeader sorts names so packets and test assertions are deterministic.
func cookieHeader(cookies map[string]string) string {
	keys := make([]string, 0, len(cookies))
	for name, value := range cookies {
		if name != "" && value != "" {
			keys = append(keys, name)
		}
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, name := range keys {
		parts = append(parts, name+"="+cookies[name])
	}
	return strings.Join(parts, "; ")
}

func newAuthedClient(region Region, cookies map[string]string, timeout time.Duration) *http.Client {
	client := &http.Client{Transport: newCookieTransport(region, cookies), Timeout: timeout}
	client.Jar = seededJar(region, cookies)
	return client
}

// seededJar keeps cookies on their account domain, as a browser does. A flat
// Cookie header alone cannot accept Set-Cookie from a tenant redirect, which
// is how the messenger page hands the session to fzzz.feishu.cn.
func seededJar(region Region, cookies map[string]string) http.CookieJar {
	jar, err := cookiejar.New(nil)
	if err != nil {
		return nil
	}
	domain := ""
	switch region.Name {
	case "feishu":
		domain = "feishu.cn"
	case "lark":
		domain = "larksuite.com"
	}
	if domain != "" {
		host := &url.URL{Scheme: "https", Host: domain}
		jar.SetCookies(host, cookieList(cookies, "."+domain))
		return jar
	}
	for _, raw := range []string{region.AccountsBase, region.LoginBase, region.APIBase, region.WebOrigin, region.FileBase} {
		u, err := url.Parse(raw)
		if err == nil {
			jar.SetCookies(u, cookieList(cookies, ""))
		}
	}
	return jar
}

func cookieList(cookies map[string]string, domain string) []*http.Cookie {
	list := make([]*http.Cookie, 0, len(cookies))
	for name, value := range cookies {
		if name == "" || value == "" {
			continue
		}
		list = append(list, &http.Cookie{Name: name, Value: value, Path: "/", Domain: domain, Secure: domain != ""})
	}
	return list
}

// newGatewayClient does not follow redirects: the IM gateway answers an
// expired browser session with a redirect to the login page, and that must
// surface as re-login instead of parsing an HTML page as a packet.
func newGatewayClient(region Region, cookies map[string]string) *http.Client {
	client := newAuthedClient(region, cookies, 20*time.Second)
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return client
}

// newFileClient follows ordinary CDN redirects. Cookies still only go to the
// account's own hosts.
func newFileClient(region Region, cookies map[string]string) *http.Client {
	client := newAuthedClient(region, cookies, 2*time.Minute)
	client.CheckRedirect = func(_ *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("附件下载重定向次数过多")
		}
		return nil
	}
	return client
}

func newLoginClient() (*http.Client, error) {
	jar, err := cookiejar.New(nil)
	if err != nil {
		return nil, err
	}
	transport, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		transport = &http.Transport{}
	}
	return &http.Client{Jar: jar, Timeout: 20 * time.Second, Transport: transport.Clone()}, nil
}

func checkStatus(res *http.Response, what string) error {
	if res.StatusCode == http.StatusOK {
		return nil
	}
	if res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden {
		return fmt.Errorf("%w: %s 返回 HTTP %d", ErrExpired, what, res.StatusCode)
	}
	return fmt.Errorf("%s 返回 HTTP %d", what, res.StatusCode)
}

func readJSON(res *http.Response, out any) error {
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if err != nil {
		return err
	}
	// UseNumber keeps 19-digit user IDs exact instead of rounding them
	// through float64.
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err = decoder.Decode(out); err != nil {
		return fmt.Errorf("响应不是有效 JSON: %w", err)
	}
	return nil
}

func regionLocaleHeaders(region Region) (locale, acceptLang string) {
	locale = cmpOr(region.Locale, "zh_CN")
	if strings.HasPrefix(strings.ToLower(locale), "zh") {
		return locale, "zh-CN,zh;q=0.9"
	}
	return locale, "en-US,en;q=0.9"
}

// ticket is both the login probe and the WebSocket credential.
func ticket(ctx context.Context, client *http.Client, region Region, deviceID string) (string, error) {
	u := region.ticketURL() + "?local_device_id=" + url.QueryEscape(deviceID)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return "", err
	}
	locale, acceptLang := regionLocaleHeaders(region)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Accept-Language", acceptLang)
	req.Header.Set("locale", locale)
	req.Header.Set("x-lgw-locale", locale)
	res, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("检查登录状态失败: %w", err)
	}
	defer res.Body.Close()
	if err = checkStatus(res, "登录状态"); err != nil {
		return "", err
	}
	var body struct {
		Ticket  string `json:"ticket"`
		Message string `json:"message"`
	}
	if err = readJSON(res, &body); err != nil {
		return "", err
	}
	if body.Ticket == "" {
		reason := strings.TrimSpace(body.Message)
		lower := strings.ToLower(reason)
		if reason == "" {
			return "", errors.New("服务端暂未返回 ticket")
		}
		if strings.Contains(lower, "login") || strings.Contains(lower, "auth") ||
			strings.Contains(lower, "session") || strings.Contains(lower, "expir") ||
			strings.Contains(lower, "invalid") || strings.Contains(lower, "token") {
			return "", fmt.Errorf("%w: %s", ErrExpired, reason)
		}
		return "", errors.New(reason)
	}
	return body.Ticket, nil
}

func check(ctx context.Context, client *http.Client, region Region, deviceID string) (bool, error) {
	_, err := ticket(ctx, client, region, deviceID)
	if errors.Is(err, ErrExpired) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

func webUser(ctx context.Context, client *http.Client, region Region, csrf string) (id, name, avatar string, err error) {
	u := region.userURL() + "?app_id=12&_t=" + fmt.Sprint(time.Now().UnixMilli())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return "", "", "", err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("x-app-id", "12")
	req.Header.Set("x-api-version", "1.0.8")
	req.Header.Set("x-csrf-token", csrf)
	req.Header.Set("x-device-info", "platform=websdk")
	req.Header.Set("x-lgw-os-type", "1")
	req.Header.Set("x-lgw-terminal-type", "2")
	res, err := client.Do(req)
	if err != nil {
		return "", "", "", fmt.Errorf("读取账号资料失败: %w", err)
	}
	defer res.Body.Close()
	if err = checkStatus(res, "账号资料"); err != nil {
		return "", "", "", err
	}
	var body struct {
		Data struct {
			User map[string]any `json:"user"`
		} `json:"data"`
	}
	if err = readJSON(res, &body); err != nil {
		return "", "", "", err
	}
	user := body.Data.User
	id = flexString(user["id"])
	name = flexString(user["name"])
	if name == "" {
		name = flexString(user["cn_name"])
	}
	avatar = flexString(user["avatar_url"])
	if avatar == "" {
		avatar = flexString(user["avatarUrl"])
	}
	if avatar == "" {
		if image, ok := user["avatar"].(map[string]any); ok {
			avatar = flexString(image["url"])
		}
	}
	if id == "" {
		return "", "", "", errors.New("账号资料缺少用户 ID")
	}
	return id, name, avatar, nil
}

func flexString(v any) string {
	switch value := v.(type) {
	case string:
		return strings.TrimSpace(value)
	case json.Number:
		return value.String()
	case float64:
		// IDs are integers; avoid scientific notation for large ones.
		return fmt.Sprintf("%.0f", value)
	default:
		return ""
	}
}

func fetchAppKey(ctx context.Context, client *http.Client, region Region) (key, webAppID string, err error) {
	// /messenger/ redirects through the tenant host and can bounce on a fresh
	// browser session. The app shell at /messenger/index.html is the page that
	// actually carries the server-injected appKey, so try it first.
	urls := []string{strings.TrimSuffix(region.messengerURL(), "/") + "/index.html", region.messengerURL()}
	if tenant := tenantIndexURL(ctx, client, region); tenant != "" {
		urls = append(urls, tenant)
	}
	var last error
	var attempts []string
	for _, endpoint := range urls {
		key, webAppID, err = fetchAppKeyAt(ctx, client, region, endpoint)
		if err == nil && key != "" {
			return key, webAppID, nil
		}
		last = err
		if err != nil {
			attempts = append(attempts, endpoint+"："+err.Error())
		}
	}
	if last == nil {
		last = errors.New("飞书网页里没有 appKey")
	}
	if len(attempts) > 0 {
		last = fmt.Errorf("%w（%s）", last, strings.Join(attempts, "；"))
	}
	return "", webAppID, last
}

func fetchAppKeyAt(ctx context.Context, client *http.Client, region Region, endpoint string) (key, webAppID string, err error) {
	requestClient := *client
	var chain []string
	requestClient.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		chain = append(chain, req.URL.Redacted())
		if len(via) >= 10 {
			return fmt.Errorf("飞书网页重定向循环: %s", strings.Join(chain, " -> "))
		}
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Accept", "text/html,application/xhtml+xml")
	res, err := requestClient.Do(req)
	if err != nil {
		return "", "", fmt.Errorf("读取飞书网页资源失败: %w", err)
	}
	defer res.Body.Close()
	if err = checkStatus(res, "飞书网页"); err != nil {
		return "", "", err
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	if err != nil {
		return "", "", err
	}
	key = matchAppKey(raw)
	if m := teaAppIDPattern.FindSubmatch(raw); len(m) == 2 {
		webAppID = string(m[1])
	}
	if key == "" {
		return "", webAppID, errors.New("登录已完成，但未能从飞书网页读取连接密钥 appKey")
	}
	if webAppID == "" {
		webAppID = region.WebAppID
	}
	return key, webAppID, nil
}

// tenantIndexURL follows the login redirects without rendering them and
// returns the tenant host's app shell. Feishu routes a logged-in browser to
// fzzz.feishu.cn/messenger/, whose index.html carries the injected appKey.
func tenantIndexURL(ctx context.Context, client *http.Client, region Region) string {
	probe := *client
	probe.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	current := region.messengerURL()
	for range 5 {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, current, nil)
		if err != nil {
			return ""
		}
		req.Header.Set("Accept", "text/html,application/xhtml+xml")
		res, err := probe.Do(req)
		if err != nil {
			return ""
		}
		location := res.Header.Get("Location")
		res.Body.Close()
		if location == "" {
			return ""
		}
		base, err := url.Parse(current)
		if err != nil {
			return ""
		}
		next, err := base.Parse(location)
		if err != nil {
			return ""
		}
		if redirect := next.Query().Get("redirect_uri"); redirect != "" {
			if target, err := url.Parse(redirect); err == nil && target.Scheme == "https" && isLarkHost(target.Hostname()) {
				target.Path = strings.TrimSuffix(target.Path, "/") + "/index.html"
				return target.String()
			}
		}
		if next.Hostname() == "" {
			return ""
		}
		current = next.String()
	}
	return ""
}

func isLarkHost(host string) bool {
	host = strings.ToLower(host)
	return host == "feishu.cn" || strings.HasSuffix(host, ".feishu.cn") ||
		host == "larksuite.com" || strings.HasSuffix(host, ".larksuite.com")
}

func matchAppKey(raw []byte) string {
	for _, pattern := range appKeyPatterns {
		if m := pattern.FindSubmatch(raw); len(m) == 2 {
			return string(m[1])
		}
	}
	return ""
}

// refresh validates the cookies and fills the identity fields used by both the
// sidebar and the WebSocket access key.
func (c *Credentials) refresh(ctx context.Context, client *http.Client, region Region) error {
	if c.DeviceID == "" {
		c.DeviceID = c.Cookies["passport_web_did"]
	}
	if c.CSRF == "" {
		c.CSRF = c.Cookies["swp_csrf_token"]
	}
	if _, err := ticket(ctx, client, region, c.DeviceID); err != nil {
		return err
	}
	id, name, avatar, err := webUser(ctx, client, region, c.CSRF)
	if err != nil {
		return err
	}
	key, webAppID, keyErr := fetchAppKey(ctx, client, region)
	c.Region, c.UserID, c.UserName, c.AvatarURL = region.Name, id, name, avatar
	c.AppKey, c.WebAppID = key, webAppID
	c.touch()
	if keyErr != nil {
		return fmt.Errorf("%w: %v", ErrAppKey, keyErr)
	}
	return nil
}

// Reload retries the messenger page with the saved cookies. It is used after a
// login where the session was accepted but the connection key was not ready.
func (c *Credentials) Reload(ctx context.Context, region Region) error {
	if c == nil || len(c.Cookies) == 0 {
		return ErrNoCredentials
	}
	return c.refresh(ctx, newAuthedClient(region, c.Cookies, 20*time.Second), region)
}

// NewSpaceHTTP builds a read-only HTTP client scoped to the account's own
// Feishu/Lark domains without exposing raw cookies outside internal/account.
// Redirects are not followed automatically so session-expired login bounces
// surface deterministically instead of parsing HTML.
func NewSpaceHTTP(creds *Credentials) (*http.Client, Region, string, error) {
	if creds == nil || len(creds.Cookies) == 0 {
		return nil, Region{}, "", ErrNoCredentials
	}
	region := RegionByName(creds.Region)
	client := newAuthedClient(region, creds.Cookies, 20*time.Second)
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	csrf := cmpOr(creds.CSRF, creds.Cookies["swp_csrf_token"], creds.Cookies["_csrf_token"])
	return client, region, csrf, nil
}
