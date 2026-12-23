package desktop

import (
	"context"
	"errors"
	"fmt"
	"net"
	"time"

	"finch/internal/im/protocol"
)

// Only closed categories and numbers cross the logging boundary. Transport
// errors can include complete URLs, so never forward their text.
type InboxReport struct {
	trace   protocol.FeedTrace
	more    bool
	elapsed time.Duration
	result  string
}

func (r InboxReport) String() string {
	page := "first"
	if r.more {
		page = "next"
	}
	line := fmt.Sprintf("page=%s folder=%t stage=%s result=%s elapsed_ms=%d http=%d im=%d",
		page, r.trace.Folder, r.trace.Stage(), r.result, r.elapsed.Milliseconds(), r.trace.HTTPStatus, r.trace.IMStatus)
	if r.trace.Stage() == "envelope_command" {
		line += fmt.Sprintf(" expected=%d received=%d alternate=%d format=%d", r.trace.Expected, r.trace.Received, r.trace.Alternate, r.trace.Format)
	}
	return line
}

func (r InboxReport) classify(err error) (result, hint string) {
	var dns *net.DNSError
	var network net.Error
	switch {
	case err == nil:
		return "ok", ""
	case errors.Is(err, context.Canceled):
		return "canceled", "会话列表请求已取消，请重试"
	case errors.Is(err, context.DeadlineExceeded) || errors.As(err, &network) && network.Timeout():
		return "timeout", "会话列表请求超时，请重试"
	case errors.As(err, &dns):
		return "dns", "无法解析服务器地址，请检查网络"
	case errors.Is(err, protocol.ErrAccount):
		return "account", "账号状态异常，请检查登录状态"
	case errors.Is(err, protocol.ErrReadOnly):
		return "read_only", "当前账号只读"
	case r.trace.HTTPStatus != 0 && r.trace.HTTPStatus != 200:
		return "http", fmt.Sprintf("会话列表请求失败（HTTP %d）", r.trace.HTTPStatus)
	case r.trace.IMStatus != 0:
		return "im_status", fmt.Sprintf("会话服务返回错误（IM %d）", r.trace.IMStatus)
	case r.trace.Stage() == "payload":
		return "decode", "无法解析会话列表数据，请重试"
	case errors.Is(err, protocol.ErrPacket):
		return "invalid_data", invalidInboxHint(r.trace.Stage())
	case errors.As(err, &network):
		return "network", "连接会话服务失败，请检查网络"
	default:
		return "other", "无法刷新会话，请重试"
	}
}

func invalidInboxHint(stage string) string {
	switch stage {
	case "ack_content":
		return "服务端仅返回确认，未收到会话列表"
	case "envelope_empty":
		return "会话列表响应为空，请重试"
	case "envelope_size":
		return "会话列表响应超出大小限制"
	case "envelope_decode":
		return "会话列表响应包无法解析"
	case "envelope_command":
		return "会话列表响应类型与请求不符"
	case "envelope_format":
		return "会话服务返回了不支持的响应格式"
	case "envelope_id":
		return "会话列表响应与请求不匹配"
	default:
		return "会话数据格式异常，请重试"
	}
}

func (a *App) reportInbox(report InboxReport, err error) string {
	result, hint := report.classify(err)
	report.result = result
	if a.ReportInbox != nil {
		if e := a.ReportInbox(report); e != nil && hint != "" {
			hint += "（诊断日志未写入）"
		}
	}
	if err != nil {
		a.live.problem = hint
		a.live.observeAccess(err)
	}
	return result
}
