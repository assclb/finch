package space

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"finch/internal/account"
)

const (
	defaultMaxDepth   = 12
	defaultMaxFolders = 300
	defaultMaxCalls   = 300
	searchHardCap     = 200
)

// Client performs read-only Space/Wiki queries using Finch's saved credentials.
type Client struct {
	http       *http.Client
	region     account.Region
	csrf       string
	userID     string
	tenantHost string // e.g. "https://fzzz.feishu.cn"
	searchBase string // defaults to region.SpaceAPIBase()
	maxFolders int
	maxCalls   int
}

// OpenFromRoot loads saved credentials from `<root>/Account/credentials.json`
// and prepares a read-only Space client without starting the desktop app.
func OpenFromRoot(root string) (*Client, error) {
	creds, err := account.Load(filepath.Join(root, "Account"))
	if err != nil {
		if errors.Is(err, account.ErrNoCredentials) {
			return nil, ErrNoCredentials
		}
		return nil, err
	}
	return New(creds)
}

// New creates a read-only Space client backed by saved account credentials.
func New(creds *account.Credentials) (*Client, error) {
	httpClient, region, csrf, err := account.NewSpaceHTTP(creds)
	if err != nil {
		if errors.Is(err, account.ErrNoCredentials) {
			return nil, ErrNoCredentials
		}
		return nil, err
	}
	return &Client{
		http:       httpClient,
		region:     region,
		csrf:       csrf,
		userID:     strings.TrimSpace(creds.UserID),
		searchBase: region.SpaceAPIBase(),
		maxFolders: defaultMaxFolders,
		maxCalls:   defaultMaxCalls,
	}, nil
}

// UserID returns the logged-in account's numeric user ID.
func (c *Client) UserID() string { return c.userID }

// Close releases idle HTTP connections.
func (c *Client) Close() {
	if c != nil && c.http != nil {
		c.http.CloseIdleConnections()
	}
}

// ResolveHost discovers the tenant host (for example https://fzzz.feishu.cn)
// once per client without hardcoding any organization subdomain.
func (c *Client) ResolveHost(ctx context.Context) (string, error) {
	if c.tenantHost != "" {
		return c.tenantHost, nil
	}
	// Primary path: query shared search endpoint for 1 visible item and read its
	// canonical document/wiki origin.
	if host, err := c.hostFromSearch(ctx); err == nil && host != "" {
		c.tenantHost = host
		return host, nil
	} else if errors.Is(err, ErrAuthExpired) {
		return "", err
	}
	// Fallback path: follow the Drive home redirect hop to discover tenant host
	// even on a brand-new account with zero documents.
	if host, err := c.hostFromDriveRedirect(ctx); err == nil && host != "" {
		c.tenantHost = host
		return host, nil
	} else if errors.Is(err, ErrAuthExpired) {
		return "", err
	}
	return "", errors.New("未能识别飞书租户域名，请打开飞简确认登录状态正常")
}

func (c *Client) hostFromSearch(ctx context.Context) (string, error) {
	params := url.Values{"query": {""}, "offset": {"0"}, "count": {"5"}}
	raw, err := c.getJSON(ctx, c.searchBase, "/space/api/search/refine_search/", params)
	if err != nil {
		return "", err
	}
	var env struct {
		Data struct {
			Entities struct {
				Objs map[string]struct {
					URL       string `json:"url"`
					WikiInfos []struct {
						WikiURL string `json:"wiki_url"`
					} `json:"wiki_infos"`
				} `json:"objs"`
			} `json:"entities"`
		} `json:"data"`
	}
	if err := decodeNumberJSON(raw, &env); err != nil {
		return "", err
	}
	for _, obj := range env.Data.Entities.Objs {
		if h := tenantOrigin(obj.URL); h != "" {
			return h, nil
		}
		for _, w := range obj.WikiInfos {
			if h := tenantOrigin(w.WikiURL); h != "" {
				return h, nil
			}
		}
	}
	return "", nil
}

func (c *Client) hostFromDriveRedirect(ctx context.Context) (string, error) {
	current := c.region.DriveHomeURL()
	for range 5 {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, current, nil)
		if err != nil {
			return "", err
		}
		req.Header.Set("Accept", "text/html,application/xhtml+xml")
		res, err := c.http.Do(req)
		if err != nil {
			return "", err
		}
		loc := res.Header.Get("Location")
		status := res.StatusCode
		res.Body.Close()
		if status == http.StatusUnauthorized || status == http.StatusForbidden {
			return "", ErrAuthExpired
		}
		if loc == "" {
			return tenantOrigin(current), nil
		}
		base, err := url.Parse(current)
		if err != nil {
			return "", err
		}
		next, err := base.Parse(loc)
		if err != nil {
			return "", err
		}
		if isLoginHost(next.Hostname()) {
			if redir := next.Query().Get("redirect_uri"); redir != "" {
				if h := tenantOrigin(redir); h != "" {
					return h, nil
				}
			}
			return "", ErrAuthExpired
		}
		if h := tenantOrigin(next.String()); h != "" {
			return h, nil
		}
		current = next.String()
	}
	return "", nil
}

// ListDocs enumerates Drive folders/files under my_space, shared, star, or recent.
func (c *Client) ListDocs(ctx context.Context, opts ListOptions) (ListResult, error) {
	scope := strings.ToLower(strings.TrimSpace(opts.Scope))
	if scope == "" {
		scope = "my_space"
	}
	host, err := c.ResolveHost(ctx)
	if err != nil {
		return ListResult{}, err
	}
	var endpoint string
	baseParams := url.Values{"length": {"50"}}
	switch scope {
	case "my_space":
		endpoint = "/space/api/explorer/v3/my_space/list/"
		baseParams.Set("asc", "0")
		baseParams.Set("rank", "2")
	case "shared":
		endpoint = "/space/api/explorer/v2/share/list/"
	case "star":
		endpoint = "/space/api/explorer/v2/star/list/"
	case "recent":
		endpoint = "/space/api/explorer/recent/list/"
	default:
		return ListResult{}, fmt.Errorf("不支持的 scope %q，可选 my_space、shared、star、recent", scope)
	}

	maxDepth := opts.MaxDepth
	if maxDepth <= 0 {
		maxDepth = defaultMaxDepth
	}
	needAll := opts.Recursive || opts.Stats || opts.IncludeAll || opts.Limit == 0
	pageCap := opts.Limit
	if needAll {
		pageCap = 0
	}

	rootNodes, rootUsers, hasMore, err := c.fetchExplorerList(ctx, host, endpoint, baseParams, pageCap)
	if err != nil {
		return ListResult{}, err
	}

	items := make([]DocItem, 0, len(rootNodes))
	seen := make(map[string]bool, len(rootNodes))
	type folderJob struct {
		token string
		path  string
		depth int
	}
	var queue []folderJob

	appendNodes := func(nodes []explorerNode, users map[string]string, parentPath string, depth int) {
		for _, n := range nodes {
			if n.Token == "" || seen[n.Token] {
				continue
			}
			seen[n.Token] = true
			item := n.toDocItem(host, parentPath, users)
			items = append(items, item)
			if opts.Recursive && scope == "my_space" && n.Type == 0 && depth < maxDepth {
				nextPath := item.Title
				if parentPath != "" && nextPath != "" {
					nextPath = parentPath + "/" + nextPath
				} else if nextPath == "" {
					nextPath = parentPath
				}
				queue = append(queue, folderJob{token: n.Token, path: nextPath, depth: depth + 1})
			}
		}
	}
	appendNodes(rootNodes, rootUsers, "", 0)

	foldersScanned := 0
	truncated := false
	visitedFolders := map[string]bool{}
	for len(queue) > 0 {
		if foldersScanned >= c.maxFolders {
			truncated = true
			break
		}
		job := queue[0]
		queue = queue[1:]
		if visitedFolders[job.token] {
			continue
		}
		visitedFolders[job.token] = true
		foldersScanned++
		p := url.Values{"token": {job.token}, "length": {"50"}}
		children, cUsers, _, cerr := c.fetchExplorerList(ctx, host, "/space/api/explorer/v3/children/list/", p, 0)
		if cerr != nil {
			if errors.Is(cerr, ErrAuthExpired) {
				return ListResult{}, cerr
			}
			truncated = true
			continue
		}
		appendNodes(children, cUsers, job.path, job.depth)
	}

	total := len(items)
	var stats map[string]int
	if opts.Stats {
		stats = countByType(items)
	}
	outItems := items
	if opts.Limit > 0 && len(outItems) > opts.Limit {
		outItems = outItems[:opts.Limit]
		hasMore = true
	}
	return ListResult{
		Scope:          scope,
		Recursive:      opts.Recursive && scope == "my_space",
		Total:          total,
		HasMore:        hasMore,
		FoldersScanned: foldersScanned,
		Truncated:      truncated,
		Stats:          stats,
		Items:          outItems,
	}, nil
}

// SearchDocs queries visible documents across cloud Drive and Wiki spaces.
func (c *Client) SearchDocs(ctx context.Context, opts SearchOptions) (SearchResult, error) {
	host, err := c.ResolveHost(ctx)
	if err != nil {
		return SearchResult{}, err
	}
	limit := opts.Limit
	if limit <= 0 {
		limit = 20
	}
	if limit > 50 {
		limit = 50
	}
	offset := opts.Offset
	if offset < 0 {
		offset = 0
	}
	params := url.Values{
		"query":  {opts.Query},
		"offset": {strconv.Itoa(offset)},
		"count":  {strconv.Itoa(limit)},
	}
	ownerID := strings.TrimSpace(opts.OwnerID)
	if ownerID != "" {
		params.Set("owner_id", ownerID)
	}
	var normType string
	if strings.TrimSpace(opts.Type) != "" {
		code, label, ok := ParseTypeCode(opts.Type)
		if !ok {
			return SearchResult{}, fmt.Errorf("不支持的文档类型 %q，可选 docx、doc、sheet、bitable、file、slides、mindnote、whiteboard", opts.Type)
		}
		params.Set("obj_types", strconv.Itoa(code))
		normType = label
	}

	raw, err := c.getJSON(ctx, host, "/space/api/search/refine_search/", params)
	if err != nil {
		return SearchResult{}, err
	}
	var env struct {
		Data struct {
			Tokens   []string `json:"tokens"`
			Total    int      `json:"total"`
			HasMore  bool     `json:"has_more"`
			Entities struct {
				Objs  map[string]searchObj  `json:"objs"`
				Users map[string]searchUser `json:"users"`
			} `json:"entities"`
		} `json:"data"`
	}
	if err := decodeNumberJSON(raw, &env); err != nil {
		return SearchResult{}, err
	}
	users := make(map[string]string, len(env.Data.Entities.Users))
	for id, u := range env.Data.Entities.Users {
		name := strings.TrimSpace(u.Name)
		if name == "" {
			name = strings.TrimSpace(u.CnName)
		}
		if name != "" {
			users[id] = name
		}
	}
	items := make([]DocItem, 0, len(env.Data.Tokens))
	for _, tok := range env.Data.Tokens {
		obj, ok := env.Data.Entities.Objs[tok]
		if !ok {
			continue
		}
		items = append(items, obj.toDocItem(tok, host, users))
	}
	var stats map[string]int
	if opts.Stats {
		stats = countByType(items)
	}
	return SearchResult{
		Query:   opts.Query,
		OwnerID: ownerID,
		Type:    normType,
		Offset:  offset,
		Total:   env.Data.Total,
		HasMore: env.Data.HasMore,
		Capped:  env.Data.Total >= searchHardCap,
		Stats:   stats,
		Items:   items,
	}, nil
}

// UserCandidate is a colleague identity resolved from Space search metadata.
type UserCandidate struct {
	UserID string `json:"user_id"`
	Name   string `json:"name"`
}

// FindUsersByName discovers colleague user IDs from visible Space search
// results, allowing --owner "姓名" to work even when Finch desktop is closed or
// before local sidebar contact names have hydrated.
func (c *Client) FindUsersByName(ctx context.Context, name string) ([]UserCandidate, error) {
	q := strings.TrimSpace(name)
	if q == "" {
		return nil, nil
	}
	host, err := c.ResolveHost(ctx)
	if err != nil {
		return nil, err
	}
	lower := strings.ToLower(q)
	seen := map[string]bool{}
	var out []UserCandidate
	scan := func(query string) error {
		params := url.Values{"query": {query}, "offset": {"0"}, "count": {"20"}}
		raw, err := c.getJSON(ctx, host, "/space/api/search/refine_search/", params)
		if err != nil {
			return err
		}
		var env struct {
			Data struct {
				Entities struct {
					Users map[string]searchUser `json:"users"`
				} `json:"entities"`
			} `json:"data"`
		}
		if err := decodeNumberJSON(raw, &env); err != nil {
			return err
		}
		for uid, u := range env.Data.Entities.Users {
			if uid == "" || seen[uid] {
				continue
			}
			display := strings.TrimSpace(u.Name)
			if display == "" {
				display = strings.TrimSpace(u.CnName)
			}
			if display == "" {
				continue
			}
			if strings.Contains(strings.ToLower(display), lower) || strings.Contains(strings.ToLower(u.CnName), lower) {
				seen[uid] = true
				out = append(out, UserCandidate{UserID: uid, Name: display})
			}
		}
		return nil
	}
	if err := scan(q); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		if err := scan(""); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// WikiSpaces returns the user's personal document library plus all visible team
// wiki spaces.
func (c *Client) WikiSpaces(ctx context.Context) ([]WikiSpace, error) {
	host, err := c.ResolveHost(ctx)
	if err != nil {
		return nil, err
	}
	var out []WikiSpace
	seen := map[string]bool{}

	if raw, err := c.getJSON(ctx, host, "/space/api/wiki/v2/space/my_library/get/", nil); err == nil {
		var env struct {
			Data wikiSpaceRaw `json:"data"`
		}
		if decodeNumberJSON(raw, &env) == nil && env.Data.SpaceID != "" {
			ws := env.Data.toWikiSpace(host, true)
			if ws.Name == "" {
				ws.Name = "我的文档库"
			}
			seen[ws.SpaceID] = true
			out = append(out, ws)
		}
	} else if errors.Is(err, ErrAuthExpired) {
		return nil, err
	}

	raw, err := c.getJSON(ctx, host, "/space/api/wiki/v2/space/get/", url.Values{"size": {"50"}})
	if err != nil {
		return nil, err
	}
	var env struct {
		Data struct {
			Spaces []wikiSpaceRaw `json:"spaces"`
		} `json:"data"`
	}
	if err := decodeNumberJSON(raw, &env); err != nil {
		return nil, err
	}
	for _, s := range env.Data.Spaces {
		if s.SpaceID == "" || seen[s.SpaceID] {
			continue
		}
		seen[s.SpaceID] = true
		out = append(out, s.toWikiSpace(host, false))
	}
	return out, nil
}

// WikiTree recursively walks a personal library or team knowledge space.
func (c *Client) WikiTree(ctx context.Context, opts WikiTreeOptions) (WikiTreeResult, error) {
	host, err := c.ResolveHost(ctx)
	if err != nil {
		return WikiTreeResult{}, err
	}
	spaces, err := c.WikiSpaces(ctx)
	if err != nil {
		return WikiTreeResult{}, err
	}
	space, err := resolveWikiSpace(spaces, opts.Target)
	if err != nil {
		return WikiTreeResult{}, err
	}
	maxDepth := opts.MaxDepth
	if maxDepth <= 0 {
		maxDepth = defaultMaxDepth
	}
	ownerFilter := strings.TrimSpace(opts.OwnerID)

	// Fetch top-level tree info first.
	infoParams := url.Values{
		"space_id":        {space.SpaceID},
		"wiki_token":      {space.RootToken},
		"expand_shortcut": {"true"},
		"exclude_fields":  {"5"},
	}
	raw, err := c.getJSON(ctx, host, "/space/api/wiki/v2/tree/get_info/", infoParams)
	if err != nil {
		return WikiTreeResult{}, err
	}
	var infoEnv struct {
		Data struct {
			Tree struct {
				RootToken string                  `json:"root_token"`
				ChildMap  map[string][]string     `json:"child_map"`
				Nodes     map[string]wikiNodeRaw  `json:"nodes"`
			} `json:"tree"`
		} `json:"data"`
	}
	if err := decodeNumberJSON(raw, &infoEnv); err != nil {
		return WikiTreeResult{}, err
	}
	rootToken := infoEnv.Data.Tree.RootToken
	if rootToken == "" {
		rootToken = space.RootToken
	}

	type nodeJob struct {
		token string
		path  string
		depth int
	}
	var queue []nodeJob
	var items []DocItem
	seen := map[string]bool{rootToken: true}

	addNode := func(n wikiNodeRaw, parentPath string, depth int) {
		tok := strings.TrimSpace(n.WikiToken)
		if tok == "" || seen[tok] {
			return
		}
		seen[tok] = true
		item := n.toDocItem(host, space, parentPath)
		if ownerFilter == "" || item.OwnerID == ownerFilter || item.CreatorID == ownerFilter {
			items = append(items, item)
		}
		if n.HasChild && depth < maxDepth {
			nextPath := item.Title
			if parentPath != "" && nextPath != "" {
				nextPath = parentPath + "/" + nextPath
			} else if nextPath == "" {
				nextPath = parentPath
			}
			queue = append(queue, nodeJob{token: tok, path: nextPath, depth: depth + 1})
		}
	}

	// Preserve child_map order for top-level children when available.
	topOrder := infoEnv.Data.Tree.ChildMap[rootToken]
	if len(topOrder) > 0 {
		for _, tok := range topOrder {
			if n, ok := infoEnv.Data.Tree.Nodes[tok]; ok {
				if n.WikiToken == "" {
					n.WikiToken = tok
				}
				addNode(n, "", 1)
			}
		}
	} else {
		for tok, n := range infoEnv.Data.Tree.Nodes {
			if tok == rootToken {
				continue
			}
			if n.WikiToken == "" {
				n.WikiToken = tok
			}
			addNode(n, "", 1)
		}
	}

	calls := 0
	truncated := false
	visitedParents := map[string]bool{}
	for len(queue) > 0 {
		if calls >= c.maxCalls {
			truncated = true
			break
		}
		job := queue[0]
		queue = queue[1:]
		if visitedParents[job.token] {
			continue
		}
		visitedParents[job.token] = true
		calls++
		children, cerr := c.fetchWikiChildren(ctx, host, space.SpaceID, job.token)
		if cerr != nil {
			if errors.Is(cerr, ErrAuthExpired) {
				return WikiTreeResult{}, cerr
			}
			truncated = true
			continue
		}
		for _, ch := range children {
			addNode(ch, job.path, job.depth)
		}
	}

	total := len(items)
	var stats map[string]int
	if opts.Stats {
		stats = countByType(items)
	}
	hasMore := false
	outItems := items
	if opts.Limit > 0 && len(outItems) > opts.Limit {
		outItems = outItems[:opts.Limit]
		hasMore = true
	}
	return WikiTreeResult{
		Space:     space,
		OwnerID:   ownerFilter,
		MaxDepth:  maxDepth,
		Total:     total,
		HasMore:   hasMore,
		Truncated: truncated,
		Stats:     stats,
		Items:     outItems,
	}, nil
}

func (c *Client) fetchWikiChildren(ctx context.Context, host, spaceID, parentToken string) ([]wikiNodeRaw, error) {
	params := url.Values{
		"space_id":        {spaceID},
		"wiki_token":      {parentToken},
		"expand_shortcut": {"true"},
	}
	raw, err := c.getJSON(ctx, host, "/space/api/wiki/v2/tree/get_node_child/", params)
	if err != nil {
		return nil, err
	}
	var env struct {
		Data map[string]json.RawMessage `json:"data"`
	}
	if err := decodeNumberJSON(raw, &env); err != nil {
		return nil, err
	}
	payload, ok := env.Data[parentToken]
	if !ok || len(payload) == 0 {
		return nil, nil
	}
	var list []wikiNodeRaw
	if err := decodeNumberJSON(payload, &list); err == nil {
		return list, nil
	}
	var wrapped struct {
		Nodes map[string]wikiNodeRaw `json:"nodes"`
	}
	if err := decodeNumberJSON(payload, &wrapped); err == nil && len(wrapped.Nodes) > 0 {
		out := make([]wikiNodeRaw, 0, len(wrapped.Nodes))
		for tok, n := range wrapped.Nodes {
			if n.WikiToken == "" {
				n.WikiToken = tok
			}
			out = append(out, n)
		}
		return out, nil
	}
	return nil, nil
}

func resolveWikiSpace(spaces []WikiSpace, target string) (WikiSpace, error) {
	q := strings.TrimSpace(target)
	if q == "" {
		return WikiSpace{}, fmt.Errorf("%w：请指定知识库名称、space_id 或 my_library", ErrSpaceNotFound)
	}
	lower := strings.ToLower(q)
	if lower == "my_library" || lower == "personal" || lower == "mine" || q == "我的文档库" {
		for _, s := range spaces {
			if s.IsPersonal {
				return s, nil
			}
		}
	}
	for _, s := range spaces {
		if s.SpaceID == q {
			return s, nil
		}
	}
	for _, s := range spaces {
		if strings.EqualFold(strings.TrimSpace(s.Name), q) {
			return s, nil
		}
	}
	var matches []WikiSpace
	for _, s := range spaces {
		if strings.Contains(strings.ToLower(s.Name), lower) {
			matches = append(matches, s)
		}
	}
	switch len(matches) {
	case 0:
		return WikiSpace{}, fmt.Errorf("%w：%s", ErrSpaceNotFound, q)
	case 1:
		return matches[0], nil
	default:
		names := make([]string, 0, len(matches))
		for _, m := range matches {
			names = append(names, fmt.Sprintf("%s(%s)", m.Name, m.SpaceID))
		}
		return WikiSpace{}, fmt.Errorf("%w：%s", ErrAmbiguous, strings.Join(names, "、"))
	}
}

func (c *Client) fetchExplorerList(ctx context.Context, host, endpoint string, baseParams url.Values, limit int) ([]explorerNode, map[string]string, bool, error) {
	var out []explorerNode
	users := map[string]string{}
	seen := map[string]bool{}
	lastLabel := ""
	hasMore := false

	for range 40 {
		params := cloneValues(baseParams)
		if lastLabel != "" {
			params.Set("last_label", lastLabel)
		}
		raw, err := c.getJSON(ctx, host, endpoint, params)
		if err != nil {
			return nil, nil, false, err
		}
		var env struct {
			Data struct {
				NodeList  []string `json:"node_list"`
				HasMore   bool     `json:"has_more"`
				LastLabel string   `json:"last_label"`
				Entities  struct {
					Nodes map[string]explorerNode `json:"nodes"`
					Users map[string]searchUser   `json:"users"`
				} `json:"entities"`
			} `json:"data"`
		}
		if err := decodeNumberJSON(raw, &env); err != nil {
			return nil, nil, false, err
		}
		for id, u := range env.Data.Entities.Users {
			name := strings.TrimSpace(u.Name)
			if name == "" {
				name = strings.TrimSpace(u.CnName)
			}
			if name != "" {
				users[id] = name
			}
		}
		order := env.Data.NodeList
		if len(order) == 0 {
			for tok := range env.Data.Entities.Nodes {
				order = append(order, tok)
			}
		}
		for _, tok := range order {
			n, ok := env.Data.Entities.Nodes[tok]
			if !ok || seen[tok] {
				continue
			}
			seen[tok] = true
			if n.Token == "" {
				n.Token = tok
			}
			out = append(out, n)
			if limit > 0 && len(out) >= limit {
				return out, users, env.Data.HasMore || len(order) > len(out), nil
			}
		}
		hasMore = env.Data.HasMore
		if !hasMore || env.Data.LastLabel == "" || env.Data.LastLabel == lastLabel {
			break
		}
		lastLabel = env.Data.LastLabel
	}
	return out, users, hasMore, nil
}

func (c *Client) getJSON(ctx context.Context, base, path string, params url.Values) ([]byte, error) {
	u := strings.TrimSuffix(base, "/") + path
	if len(params) > 0 {
		u += "?" + params.Encode()
	}
	backoffs := []time.Duration{300 * time.Millisecond, 800 * time.Millisecond}
	var lastErr error
	for attempt := 0; attempt <= len(backoffs); attempt++ {
		if attempt > 0 {
			timer := time.NewTimer(backoffs[attempt-1])
			select {
			case <-ctx.Done():
				timer.Stop()
				return nil, ctx.Err()
			case <-timer.C:
			}
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Accept", "application/json")
		req.Header.Set("Referer", strings.TrimSuffix(base, "/")+"/drive/home/")
		if c.csrf != "" {
			req.Header.Set("x-csrf-token", c.csrf)
		}
		res, err := c.http.Do(req)
		if err != nil {
			lastErr = fmt.Errorf("云文档接口请求失败: %w", err)
			if ctx.Err() != nil {
				return nil, lastErr
			}
			continue
		}
		if res.StatusCode == http.StatusTooManyRequests || res.StatusCode == http.StatusBadGateway ||
			res.StatusCode == http.StatusServiceUnavailable || res.StatusCode == http.StatusGatewayTimeout {
			res.Body.Close()
			lastErr = fmt.Errorf("云文档接口限流或繁忙 (HTTP %d)", res.StatusCode)
			continue
		}
		if res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden {
			res.Body.Close()
			return nil, ErrAuthExpired
		}
		if res.StatusCode >= 300 && res.StatusCode < 400 {
			loc := res.Header.Get("Location")
			res.Body.Close()
			if parsed, perr := url.Parse(loc); perr == nil && isLoginHost(parsed.Hostname()) {
				return nil, ErrAuthExpired
			}
			return nil, fmt.Errorf("%w: 接口返回重定向 HTTP %d", ErrAuthExpired, res.StatusCode)
		}
		if res.StatusCode != http.StatusOK {
			res.Body.Close()
			return nil, fmt.Errorf("云文档接口返回 HTTP %d", res.StatusCode)
		}
		raw, err := io.ReadAll(io.LimitReader(res.Body, 8<<20))
		res.Body.Close()
		if err != nil {
			return nil, err
		}
		trimmed := bytes.TrimSpace(raw)
		if len(trimmed) == 0 || trimmed[0] != '{' {
			return nil, ErrAuthExpired
		}
		var head struct {
			Code int    `json:"code"`
			Msg  string `json:"msg"`
		}
		if err := decodeNumberJSON(trimmed, &head); err != nil {
			return nil, err
		}
		if head.Code != 0 {
			lower := strings.ToLower(head.Msg)
			if head.Code == 401 || head.Code == 403 || head.Code == 99991661 || head.Code == 5 ||
				strings.Contains(lower, "login") || strings.Contains(lower, "auth") || strings.Contains(lower, "session") {
				return nil, fmt.Errorf("%w: %s", ErrAuthExpired, head.Msg)
			}
			if head.Code == 429 || strings.Contains(lower, "rate") || strings.Contains(lower, "frequent") || strings.Contains(lower, "limit") {
				lastErr = fmt.Errorf("云文档接口限流 (code=%d): %s", head.Code, head.Msg)
				continue
			}
			if head.Msg != "" {
				return nil, fmt.Errorf("云文档接口报错 (code=%d): %s", head.Code, head.Msg)
			}
			return nil, fmt.Errorf("云文档接口报错 (code=%d)", head.Code)
		}
		return trimmed, nil
	}
	return nil, lastErr
}

// --- JSON wire shapes & helpers ---

type explorerNode struct {
	Token      string          `json:"token"`
	ObjToken   string          `json:"obj_token"`
	Name       string          `json:"name"`
	Type       int             `json:"type"`
	URL        string          `json:"url"`
	OwnerID    json.RawMessage `json:"owner_id"`
	EditUID    json.RawMessage `json:"edit_uid"`
	CreateTime json.RawMessage `json:"create_time"`
	EditTime   json.RawMessage `json:"edit_time"`
	OpenTime   json.RawMessage `json:"open_time"`
	IsStared   bool            `json:"is_stared"`
	IsPined    bool            `json:"is_pined"`
	IsExternal bool            `json:"is_external"`
}

func (n explorerNode) toDocItem(host, parentPath string, users map[string]string) DocItem {
	kind := TypeName(n.Type)
	ownerID := rawString(n.OwnerID)
	editUID := rawString(n.EditUID)
	objToken := n.ObjToken
	if objToken == "" {
		objToken = n.Token
	}
	return DocItem{
		Token:      n.Token,
		ObjToken:   objToken,
		Title:      strings.TrimSpace(n.Name),
		Type:       kind,
		URL:        normalizeDocURL(host, n.URL, kind, n.Token, objToken, ""),
		Path:       parentPath,
		OwnerID:    ownerID,
		OwnerName:  users[ownerID],
		EditorID:   editUID,
		EditorName: users[editUID],
		CreateTime: rawInt64(n.CreateTime),
		EditTime:   rawInt64(n.EditTime),
		OpenTime:   rawInt64(n.OpenTime),
		Starred:    n.IsStared,
		Pinned:     n.IsPined,
		External:   n.IsExternal,
	}
}

type searchUser struct {
	Name   string `json:"name"`
	CnName string `json:"cn_name"`
}

type searchObj struct {
	Token      string          `json:"token"`
	ObjToken   string          `json:"obj_token"`
	Title      string          `json:"title"`
	Type       int             `json:"type"`
	URL        string          `json:"url"`
	OwnerID    json.RawMessage `json:"owner_id"`
	EditUID    json.RawMessage `json:"edit_uid"`
	EditName   string          `json:"edit_name"`
	CreateTime json.RawMessage `json:"create_time"`
	EditTime   json.RawMessage `json:"edit_time"`
	OpenTime   json.RawMessage `json:"open_time"`
	IsExternal bool            `json:"is_external"`
	WikiInfos  []struct {
		WikiToken string `json:"wiki_token"`
		SpaceID   string `json:"space_id"`
		SpaceName string `json:"space_name"`
		WikiURL   string `json:"wiki_url"`
	} `json:"wiki_infos"`
}

func (o searchObj) toDocItem(tok, host string, users map[string]string) DocItem {
	kind := TypeName(o.Type)
	token := o.Token
	if token == "" {
		token = tok
	}
	objToken := o.ObjToken
	if objToken == "" {
		objToken = token
	}
	ownerID := rawString(o.OwnerID)
	editUID := rawString(o.EditUID)
	editorName := strings.TrimSpace(o.EditName)
	if editorName == "" {
		editorName = users[editUID]
	}
	var spaceID, spaceName, wikiToken, wikiURL string
	if len(o.WikiInfos) > 0 {
		w := o.WikiInfos[0]
		spaceID, spaceName, wikiToken, wikiURL = w.SpaceID, w.SpaceName, w.WikiToken, w.WikiURL
	}
	docURL := o.URL
	if wikiURL != "" {
		docURL = wikiURL
	}
	return DocItem{
		Token:      token,
		ObjToken:   objToken,
		Title:      cleanSearchTitle(o.Title),
		Type:       kind,
		URL:        normalizeDocURL(host, docURL, kind, token, objToken, wikiToken),
		OwnerID:    ownerID,
		OwnerName:  users[ownerID],
		EditorID:   editUID,
		EditorName: editorName,
		CreateTime: rawInt64(o.CreateTime),
		EditTime:   rawInt64(o.EditTime),
		OpenTime:   rawInt64(o.OpenTime),
		SpaceID:    spaceID,
		SpaceName:  spaceName,
		WikiToken:  wikiToken,
		External:   o.IsExternal,
	}
}

type wikiSpaceRaw struct {
	SpaceID     string `json:"space_id"`
	SpaceName   string `json:"space_name"`
	Description string `json:"description"`
	RootToken   string `json:"root_token"`
	IsStar      bool   `json:"is_star"`
	HomePageV2  *struct {
		WikiToken string `json:"wiki_token"`
		URL       string `json:"url"`
	} `json:"home_page_v2"`
}

func (s wikiSpaceRaw) toWikiSpace(host string, personal bool) WikiSpace {
	rawURL := ""
	homeTok := s.RootToken
	if s.HomePageV2 != nil {
		rawURL = s.HomePageV2.URL
		if s.HomePageV2.WikiToken != "" {
			homeTok = s.HomePageV2.WikiToken
		}
	}
	return WikiSpace{
		SpaceID:     s.SpaceID,
		Name:        strings.TrimSpace(s.SpaceName),
		Description: strings.TrimSpace(s.Description),
		RootToken:   s.RootToken,
		URL:         normalizeDocURL(host, rawURL, "wiki", homeTok, homeTok, homeTok),
		IsPersonal:  personal,
		Starred:     s.IsStar,
	}
}

type wikiNodeRaw struct {
	WikiToken  string `json:"wiki_token"`
	ObjToken   string `json:"obj_token"`
	ObjType    int    `json:"obj_type"`
	Title      string `json:"title"`
	URL        string `json:"url"`
	HasChild   bool   `json:"has_child"`
	IsStar     bool   `json:"is_explorer_star"`
	IsPin      bool   `json:"is_explorer_pin"`
	DetailInfo *struct {
		OwnerID    json.RawMessage `json:"owner_id"`
		CreatorID  json.RawMessage `json:"creator_id"`
		EditorID   json.RawMessage `json:"editor_id"`
		CreateTime json.RawMessage `json:"create_time"`
		EditTime   json.RawMessage `json:"edit_time"`
	} `json:"detail_info"`
}

func (n wikiNodeRaw) toDocItem(host string, space WikiSpace, parentPath string) DocItem {
	kind := TypeName(n.ObjType)
	item := DocItem{
		Token:     n.WikiToken,
		ObjToken:  n.ObjToken,
		Title:     strings.TrimSpace(n.Title),
		Type:      kind,
		URL:       normalizeDocURL(host, n.URL, kind, n.WikiToken, n.ObjToken, n.WikiToken),
		Path:      parentPath,
		SpaceID:   space.SpaceID,
		SpaceName: space.Name,
		WikiToken: n.WikiToken,
		Starred:   n.IsStar,
		Pinned:    n.IsPin,
	}
	if n.DetailInfo != nil {
		item.OwnerID = rawString(n.DetailInfo.OwnerID)
		item.CreatorID = rawString(n.DetailInfo.CreatorID)
		item.EditorID = rawString(n.DetailInfo.EditorID)
		item.CreateTime = rawInt64(n.DetailInfo.CreateTime)
		item.EditTime = rawInt64(n.DetailInfo.EditTime)
	}
	return item
}

func normalizeDocURL(host, rawURL, kind, token, objToken, wikiToken string) string {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL != "" {
		if strings.HasPrefix(rawURL, "https://") || strings.HasPrefix(rawURL, "http://") {
			return rawURL
		}
		if strings.HasPrefix(rawURL, "/") && host != "" {
			return strings.TrimSuffix(host, "/") + rawURL
		}
	}
	if host == "" {
		return ""
	}
	base := strings.TrimSuffix(host, "/")
	if wikiToken != "" {
		return base + "/wiki/" + wikiToken
	}
	t := objToken
	if t == "" {
		t = token
	}
	if t == "" {
		return ""
	}
	switch kind {
	case "folder":
		return base + "/drive/folder/" + token
	case "docx":
		return base + "/docx/" + t
	case "doc":
		return base + "/docs/" + t
	case "sheet":
		return base + "/sheets/" + t
	case "bitable":
		return base + "/base/" + t
	case "file":
		return base + "/file/" + t
	case "slides":
		return base + "/slides/" + t
	case "mindnote":
		return base + "/mindnotes/" + t
	case "whiteboard":
		return base + "/board/" + t
	case "wiki":
		return base + "/wiki/" + t
	default:
		return base + "/docs/" + t
	}
}

func tenantOrigin(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Hostname() == "" {
		return ""
	}
	h := strings.ToLower(u.Hostname())
	if isSharedHost(h) {
		return ""
	}
	if strings.HasSuffix(h, ".feishu.cn") || strings.HasSuffix(h, ".larksuite.com") || strings.HasSuffix(h, ".larkoffice.com") {
		scheme := u.Scheme
		if scheme == "" {
			scheme = "https"
		}
		return scheme + "://" + u.Host
	}
	return ""
}

func isSharedHost(host string) bool {
	switch strings.ToLower(host) {
	case "feishu.cn", "www.feishu.cn", "accounts.feishu.cn", "login.feishu.cn", "open-dev.feishu.cn",
		"internal-api-space.feishu.cn", "internal-api-lark-api.feishu.cn",
		"larksuite.com", "www.larksuite.com", "accounts.larksuite.com", "login.larksuite.com", "open-dev.larksuite.com",
		"internal-api-space.larksuite.com", "internal-api-lark-api.larksuite.com",
		"larkoffice.com", "www.larkoffice.com":
		return true
	default:
		return false
	}
}

func isLoginHost(host string) bool {
	h := strings.ToLower(host)
	return strings.HasPrefix(h, "accounts.") || strings.HasPrefix(h, "login.")
}

func cleanSearchTitle(s string) string {
	// Feishu refine_search wraps matched keywords in <em>...</em> tags.
	s = strings.ReplaceAll(s, "<em>", "")
	s = strings.ReplaceAll(s, "</em>", "")
	return strings.TrimSpace(s)
}

func countByType(items []DocItem) map[string]int {
	counts := make(map[string]int)
	for _, it := range items {
		counts[it.Type]++
	}
	return counts
}

func decodeNumberJSON(raw []byte, out any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	return dec.Decode(out)
}

func rawString(raw json.RawMessage) string {
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "null" {
		return ""
	}
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		var out string
		if json.Unmarshal(raw, &out) == nil {
			return strings.TrimSpace(out)
		}
	}
	return s
}

func rawInt64(raw json.RawMessage) int64 {
	s := rawString(raw)
	if s == "" {
		return 0
	}
	n, _ := strconv.ParseInt(s, 10, 64)
	return n
}

func cloneValues(v url.Values) url.Values {
	out := make(url.Values, len(v))
	for k, vals := range v {
		cp := make([]string, len(vals))
		copy(cp, vals)
		out[k] = cp
	}
	return out
}
