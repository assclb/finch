// Package space provides strictly read-only queries against Feishu/Lark cloud
// Drive folders, personal/team Wiki trees, and visible document search using
// Finch's saved browser session.
package space

import (
	"errors"
	"fmt"
	"strings"
)

var (
	ErrNoCredentials = errors.New("尚未登录飞书，请先打开飞简完成登录")
	ErrAuthExpired   = errors.New("飞书登录已过期，请打开飞简刷新登录态后重试")
	ErrSpaceNotFound = errors.New("未找到匹配的知识库")
	ErrAmbiguous     = errors.New("匹配到多个知识库，请改用精确的 space_id 或完整名称")
)

// DocItem is one cloud document, folder, file, or wiki node.
type DocItem struct {
	Token      string `json:"token"`
	ObjToken   string `json:"obj_token,omitempty"`
	Title      string `json:"title"`
	Type       string `json:"type"`
	URL        string `json:"url"`
	Path       string `json:"path,omitempty"`
	OwnerID    string `json:"owner_id,omitempty"`
	OwnerName  string `json:"owner_name,omitempty"`
	CreatorID  string `json:"creator_id,omitempty"`
	EditorID   string `json:"editor_id,omitempty"`
	EditorName string `json:"editor_name,omitempty"`
	CreateTime int64  `json:"create_time,omitempty"`
	EditTime   int64  `json:"edit_time,omitempty"`
	OpenTime   int64  `json:"open_time,omitempty"`
	SpaceID    string `json:"space_id,omitempty"`
	SpaceName  string `json:"space_name,omitempty"`
	WikiToken  string `json:"wiki_token,omitempty"`
	Starred    bool   `json:"starred,omitempty"`
	Pinned     bool   `json:"pinned,omitempty"`
	External   bool   `json:"external,omitempty"`
}

// ListOptions controls Drive listing (`feijian docs list`).
type ListOptions struct {
	Scope      string // my_space | shared | star | recent
	Recursive  bool
	Limit      int // 0 means all (capped by internal safety ceiling)
	IncludeAll bool
	Stats      bool
	MaxDepth   int
}

// ListResult is returned by ListDocs.
type ListResult struct {
	Scope          string         `json:"scope"`
	Recursive      bool           `json:"recursive,omitempty"`
	Total          int            `json:"total"`
	HasMore        bool           `json:"has_more,omitempty"`
	FoldersScanned int            `json:"folders_scanned,omitempty"`
	Truncated      bool           `json:"truncated,omitempty"`
	Stats          map[string]int `json:"stats,omitempty"`
	Items          []DocItem      `json:"items"`
}

// SearchOptions controls visible document search (`feijian docs search`).
type SearchOptions struct {
	Query   string
	OwnerID string
	Type    string // optional normalized name: docx, sheet, bitable, file, ...
	Limit   int
	Offset  int
	Stats   bool
}

// SearchResult is returned by SearchDocs.
type SearchResult struct {
	Query   string         `json:"query"`
	OwnerID string         `json:"owner_id,omitempty"`
	Type    string         `json:"type,omitempty"`
	Offset  int            `json:"offset"`
	Total   int            `json:"total"`
	HasMore bool           `json:"has_more"`
	Capped  bool           `json:"capped"`
	Stats   map[string]int `json:"stats,omitempty"`
	Items   []DocItem      `json:"items"`
}

// WikiSpace describes a personal library or team knowledge space.
type WikiSpace struct {
	SpaceID     string `json:"space_id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	RootToken   string `json:"root_token,omitempty"`
	URL         string `json:"url,omitempty"`
	IsPersonal  bool   `json:"is_personal,omitempty"`
	Starred     bool   `json:"starred,omitempty"`
}

// WikiTreeOptions controls wiki node traversal (`feijian wiki tree`).
type WikiTreeOptions struct {
	Target   string // space_id, "my_library", or space name
	OwnerID  string // optional owner/creator filter
	MaxDepth int    // default 12
	Limit    int    // 0 means all scanned items
	Stats    bool
}

// WikiTreeResult is returned by WikiTree.
type WikiTreeResult struct {
	Space     WikiSpace      `json:"space"`
	OwnerID   string         `json:"owner_id,omitempty"`
	MaxDepth  int            `json:"max_depth,omitempty"`
	Total     int            `json:"total"`
	HasMore   bool           `json:"has_more,omitempty"`
	Truncated bool           `json:"truncated,omitempty"`
	Stats     map[string]int `json:"stats,omitempty"`
	Items     []DocItem      `json:"items"`
}

// TypeName maps Feishu numeric Space object type codes to readable names.
func TypeName(code int) string {
	switch code {
	case 0:
		return "folder"
	case 2:
		return "doc"
	case 3:
		return "sheet"
	case 8:
		return "bitable"
	case 11:
		return "mindnote"
	case 12:
		return "file"
	case 15:
		return "slides"
	case 16:
		return "wiki"
	case 22:
		return "docx"
	case 30:
		return "shortcut"
	case 44:
		return "whiteboard"
	default:
		return fmt.Sprintf("type_%d", code)
	}
}

// ParseTypeCode converts a user-facing CLI type filter into Feishu's numeric
// obj_types parameter value.
func ParseTypeCode(name string) (int, string, bool) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "doc":
		return 2, "doc", true
	case "sheet", "sheets":
		return 3, "sheet", true
	case "bitable", "base":
		return 8, "bitable", true
	case "mindnote", "mindnotes":
		return 11, "mindnote", true
	case "file":
		return 12, "file", true
	case "slides", "slide":
		return 15, "slides", true
	case "wiki":
		return 16, "wiki", true
	case "docx":
		return 22, "docx", true
	case "whiteboard", "board":
		return 44, "whiteboard", true
	default:
		return 0, "", false
	}
}
