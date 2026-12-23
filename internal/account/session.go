package account

import (
	"bytes"
	"context"
	"crypto/md5"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"finch/internal/im/protocol"
	"finch/internal/im/protocol/pb"
	"golang.org/x/net/websocket"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
)

const maxGatewayBytes = 8 << 20

// Session binds saved credentials to the two transports the desktop consumes:
// an HTTP exchange for calls and a dialer for the push stream. Cookies never
// leave this package.
type Session struct {
	Region   Region
	Creds    *Credentials
	Client   *protocol.MediaClient
	mu       sync.RWMutex
	exchange protocol.Exchange
	api      *http.Client
	gateway  *http.Client
}

func (s *Session) csrfToken() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.Creds == nil {
		return ""
	}
	return s.Creds.CSRF
}

// Open builds an authorized client without touching the network. Call Check
// first when a stale login should fall back to the login window.
func Open(region Region, creds *Credentials) (*Session, error) {
	if creds == nil || creds.UserID == "" {
		return nil, ErrNoCredentials
	}
	if creds.AppKey == "" || creds.DeviceID == "" || len(creds.Cookies) == 0 {
		return nil, errors.New("登录凭证不完整，请重新登录")
	}
	s := &Session{Region: region, Creds: creds, api: newAuthedClient(region, creds.Cookies, 20*time.Second),
		gateway: newGatewayClient(region, creds.Cookies)}
	s.exchange = s.Exchange
	user := protocol.Account{ID: creds.UserID, Name: creds.UserName, AvatarURL: creds.AvatarURL, CanSend: true}
	media, err := protocol.New(user, s.exchange).
		WithCardActionHTTP(s.api, s.csrfToken).
		WithMedia(newFileClient(region, creds.Cookies), region.FileBase)
	if err != nil {
		return nil, err
	}
	s.Client = media
	return s, nil
}

// Check probes the saved session. false means the server definitively signed
// it out; an error is a transient network or protocol failure.
func Check(ctx context.Context, region Region, creds *Credentials) (bool, error) {
	if creds == nil {
		return false, ErrNoCredentials
	}
	client := newAuthedClient(region, creds.Cookies, 10*time.Second)
	return check(ctx, client, region, creds.DeviceID)
}

// Exchange posts one IM packet to the gateway. The gateway is the browser's
// own endpoint: it expects the session cookies plus the x-command headers, not
// an OpenAPI token.
func (s *Session) Exchange(ctx context.Context, raw []byte) ([]byte, error) {
	var packet pb.Packet
	if err := proto.Unmarshal(raw, &packet); err != nil {
		return nil, protocol.ErrPacket
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.Region.gatewayURL(), bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	locale := cmpOr(s.Region.Locale, "zh_CN")
	acceptLang := "zh-CN,zh;q=0.9"
	if !strings.HasPrefix(strings.ToLower(locale), "zh") {
		acceptLang = "en-US,en;q=0.9"
	}
	req.Header.Set("Content-Type", "application/x-protobuf")
	req.Header.Set("Accept", "*/*")
	req.Header.Set("Accept-Language", acceptLang)
	req.Header.Set("locale", locale)
	req.Header.Set("Origin", s.Region.WebOrigin)
	req.Header.Set("Referer", s.Region.WebOrigin+"/")
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("x-appid", cmpOr(s.Creds.WebAppID, s.Region.WebAppID))
	req.Header.Set("x-command", strconv.Itoa(int(packet.Command)))
	req.Header.Set("x-command-version", "7.36.0")
	req.Header.Set("x-lgw-os-type", "1")
	req.Header.Set("x-lgw-terminal-type", "2")
	req.Header.Set("x-source", "web")
	req.Header.Set("x-web-version", "7.36.0")
	req.Header.Set("x-request-id", requestUUID())
	res, err := s.gateway.Do(req)
	if err != nil {
		return nil, fmt.Errorf("IM 网关请求失败: %w", err)
	}
	protocol.RecordFeedHTTPStatus(ctx, res.StatusCode)
	if res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden || res.StatusCode >= 300 && res.StatusCode < 400 {
		res.Body.Close()
		return nil, fmt.Errorf("%w: IM 网关返回 HTTP %d", protocol.ErrAccount, res.StatusCode)
	}
	if res.StatusCode != http.StatusOK {
		res.Body.Close()
		return nil, fmt.Errorf("IM 网关返回 HTTP %d", res.StatusCode)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, maxGatewayBytes+1))
	if err != nil {
		return nil, err
	}
	if len(body) == 0 || len(body) > maxGatewayBytes {
		return nil, protocol.ErrPacket
	}
	if packet.Command == protocol.PullFeed {
		protocol.RecordFeedCommand11(ctx, packetCommand11(body))
	}
	return normalizeReceipt(body, &packet)
}

// normalizeReceipt keeps the packet checks in im/protocol, while tolerating two shapes
// the browser gateway uses in practice: it need not repeat cid, and newer
// servers may put the command in field 11 instead of field 3.
func normalizeReceipt(raw []byte, request *pb.Packet) ([]byte, error) {
	var receipt pb.Packet
	if proto.Unmarshal(raw, &receipt) != nil {
		return nil, protocol.ErrPacket
	}
	if receipt.Cid != "" && receipt.Cid != request.Cid {
		return nil, protocol.ErrPacket
	}
	if op := packetCommand11(raw); op != 0 && op != request.Command {
		return nil, protocol.ErrPacket
	}
	receipt.Cid = request.Cid
	if receipt.Command == 0 {
		if command := packetCommand11(raw); command != 0 {
			receipt.Command = command
		}
	}
	if receipt.Command == 0 {
		receipt.Command = request.Command
	}
	if receipt.PayloadType == 0 {
		receipt.PayloadType = 1
	}
	return proto.Marshal(&receipt)
}

// packetCommand11 reads the newer im.proto field without widening the local
// protobuf definition, which only models the fields Finch consumes.
func packetCommand11(raw []byte) int32 {
	for len(raw) > 0 {
		number, kind, n := protowire.ConsumeTag(raw)
		if n < 0 {
			return 0
		}
		raw = raw[n:]
		if number == 11 && kind == protowire.VarintType {
			value, n := protowire.ConsumeVarint(raw)
			if n < 0 {
				return 0
			}
			return int32(value)
		}
		n = protowire.ConsumeFieldValue(number, kind, raw)
		if n < 0 {
			return 0
		}
		raw = raw[n:]
	}
	return 0
}

// Keepalive merges the csrf response cookies and probes the ticket endpoint.
// QR sessions carry an opaque session cookie that this call does not rotate,
// but the probe is what detects a server-side sign-out.
func (s *Session) Keepalive(ctx context.Context) error {
	endpoint := s.Region.APIBase + "/accounts/csrf?_t=" + strconv.FormatInt(time.Now().UnixMilli(), 10)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", userAgent)
	res, err := s.api.Do(req)
	if err != nil {
		return fmt.Errorf("保持登录失败: %w", err)
	}
	if res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden {
		res.Body.Close()
		return ErrExpired
	}
	if res.StatusCode != http.StatusOK {
		res.Body.Close()
		return fmt.Errorf("保持登录返回 HTTP %d", res.StatusCode)
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 1<<20))
	res.Body.Close()
	s.mu.Lock()
	mergeJarCookies(s.api.Jar, s.Region, s.Creds.Cookies)
	s.Creds.CSRF = s.Creds.Cookies["swp_csrf_token"]
	deviceID := s.Creds.DeviceID
	s.mu.Unlock()
	if _, err = ticket(ctx, s.api, s.Region, deviceID); err != nil {
		return err
	}
	s.mu.Lock()
	s.Creds.touch()
	s.mu.Unlock()
	return nil
}

// Dial opens a fresh push stream for the same account. A new ticket is
// requested every time, as the browser does.
func (s *Session) Dial(ctx context.Context) (*websocket.Conn, error) {
	dialCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	value, err := ticket(dialCtx, s.api, s.Region, s.Creds.DeviceID)
	if err != nil {
		if errors.Is(err, ErrExpired) {
			return nil, fmt.Errorf("%w: %v", protocol.ErrAccount, err)
		}
		return nil, err
	}
	location, err := s.streamURL(value)
	if err != nil {
		return nil, err
	}
	config, err := websocket.NewConfig(location, s.Region.WebOrigin)
	if err != nil {
		return nil, err
	}
	config.Dialer = &net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}
	config.Header.Set("User-Agent", userAgent)
	locale := cmpOr(s.Region.Locale, "zh_CN")
	config.Header.Set("locale", locale)
	if strings.HasPrefix(strings.ToLower(locale), "zh") {
		config.Header.Set("Accept-Language", "zh-CN,zh;q=0.9")
	} else {
		config.Header.Set("Accept-Language", "en-US,en;q=0.9")
	}
	return config.DialContext(dialCtx)
}

func (s *Session) streamURL(ticketValue string) (string, error) {
	if s.Creds.AppKey == "" || s.Creds.DeviceID == "" {
		return "", errors.New("登录凭证缺少连接密钥")
	}
	access := md5.Sum([]byte("2" + s.Creds.AppKey + s.Creds.DeviceID + "f8a69f1719916z"))
	query := url.Values{
		"accept_encoding": {"gzip"},
		"sdk_version":     {"7.72.8"},
		"version_code":    {"7.72.8"},
		"type":            {"sdk_main"},
		"platform":        {""},
		"terminal_type":   {"2"},
		"device_model":    {""},
		"lark_version":    {"7.72.0"},
		"net_status":      {"5"},
		"lark_env":        {"online"},
		"request_id":      {shortID()},
		"aid":             {"1"},
		"fpid":            {"2"},
		"device_id":       {s.Creds.DeviceID},
		"access_key":      {hex.EncodeToString(access[:])},
		"ticket":          {ticketValue},
	}
	return strings.TrimSuffix(s.Region.WSBase, "/") + "?" + query.Encode(), nil
}

func (s *Session) Close() {
	if s == nil {
		return
	}
	if s.api != nil {
		s.api.CloseIdleConnections()
	}
	if s.gateway != nil {
		s.gateway.CloseIdleConnections()
	}
}

func cmpOr(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

const idAlphabet = "abcdefghijklmnopqrstuvwxyz0123456789"

func shortID() string {
	const n = 10
	raw := make([]byte, n)
	if _, err := rand.Read(raw); err != nil {
		return "0000000000"
	}
	for i := range raw {
		raw[i] %= byte(len(idAlphabet))
	}
	for i := range raw {
		raw[i] = idAlphabet[raw[i]]
	}
	return string(raw)
}

func requestUUID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "00000000-0000-4000-8000-000000000000"
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	dst := make([]byte, 36)
	hex.Encode(dst[0:8], b[0:4])
	dst[8] = '-'
	hex.Encode(dst[9:13], b[4:6])
	dst[13] = '-'
	hex.Encode(dst[14:18], b[6:8])
	dst[18] = '-'
	hex.Encode(dst[19:23], b[8:10])
	dst[23] = '-'
	hex.Encode(dst[24:36], b[10:16])
	return string(dst)
}
