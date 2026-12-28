// Package account owns the browser-grade login and the authorized transports
// for one Feishu/Lark account. It has no UI dependency: the desktop window
// receives a protocol client and a stream dialer, never cookies.
package account

import "strings"

// Region collects the sites used by one deployment. Fields are full origins so
// tests can point them at a local server without changing the flow.
type Region struct {
	Name         string
	Label        string
	AccountsBase string
	LoginBase    string
	APIBase      string
	WebOrigin    string
	WSBase       string
	FileBase     string
	WebAppID     string
	Locale       string
}

var Feishu = Region{
	Name:         "feishu",
	Label:        "飞书",
	AccountsBase: "https://accounts.feishu.cn",
	LoginBase:    "https://login.feishu.cn",
	APIBase:      "https://internal-api-lark-api.feishu.cn",
	WebOrigin:    "https://open-dev.feishu.cn",
	WSBase:       "wss://msg-frontier.feishu.cn/ws/v2",
	FileBase:     "https://internal-api-lark-file.feishu.cn",
	WebAppID:     "161471",
	Locale:       "zh_CN",
}

var Lark = Region{
	Name:         "lark",
	Label:        "Lark",
	AccountsBase: "https://accounts.larksuite.com",
	LoginBase:    "https://login.larksuite.com",
	APIBase:      "https://internal-api-lark-api.larksuite.com",
	WebOrigin:    "https://open-dev.larksuite.com",
	WSBase:       "wss://msg-frontier.larksuite.com/ws/v2",
	FileBase:     "https://internal-api-lark-file.larksuite.com",
	WebAppID:     "161471",
	Locale:       "en_US",
}

func (r Region) qrInitURL() string  { return r.AccountsBase + "/accounts/qrlogin/init" }
func (r Region) qrPollURL() string  { return r.AccountsBase + "/accounts/qrlogin/polling" }
func (r Region) ticketURL() string  { return r.LoginBase + "/suite/passport/frontier_ticket/" }
func (r Region) userURL() string    { return r.APIBase + "/accounts/web/user" }
func (r Region) gatewayURL() string { return r.APIBase + "/im/gateway/" }
func (r Region) messengerURL() string {
	return strings.TrimSuffix(r.WebOrigin, "/") + "/messenger/"
}
func (r Region) qrRedirect() string {
	return strings.TrimSuffix(r.WebOrigin, "/") + "/next/messenger"
}
func (r Region) loginPageURL() string {
	return r.AccountsBase + "/accounts/page/login?app_id=1"
}

// RegionByName resolves a saved credential region name to its deployment
// endpoints, defaulting to Feishu when unset.
func RegionByName(name string) Region {
	if strings.EqualFold(strings.TrimSpace(name), Lark.Name) {
		return Lark
	}
	return Feishu
}

// SpaceAPIBase returns the shared Space API origin for this deployment.
func (r Region) SpaceAPIBase() string {
	if r.Name == Lark.Name {
		return "https://internal-api-space.larksuite.com"
	}
	return "https://internal-api-space.feishu.cn"
}

// DriveHomeURL returns the entry URL that redirects to the user's tenant host.
func (r Region) DriveHomeURL() string {
	if r.Name == Lark.Name {
		return "https://www.larksuite.com/drive/home/"
	}
	return "https://www.feishu.cn/drive/home/"
}
