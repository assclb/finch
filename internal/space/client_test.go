package space

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func newTestClient(srv *httptest.Server) *Client {
	return &Client{
		http:       srv.Client(),
		csrf:       "test-csrf",
		userID:     "7238538523451162628",
		tenantHost: srv.URL,
		searchBase: srv.URL,
		maxFolders: 50,
		maxCalls:   50,
	}
}

func TestListDocsRecursiveAndStats(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/space/api/explorer/v3/my_space/list/":
			w.Write([]byte(`{
				"code": 0,
				"data": {
					"node_list": ["fld1", "doc1"],
					"has_more": false,
					"entities": {
						"nodes": {
							"fld1": {"token": "fld1", "obj_token": "fld1", "name": "研发方案", "type": 0, "url": "", "owner_id": "1001"},
							"doc1": {"token": "nod1", "obj_token": "doc1", "name": "总览", "type": 22, "url": "https://demo.feishu.cn/docx/doc1", "owner_id": "1001", "edit_time": 1700000001}
						}
					}
				}
			}`))
		case "/space/api/explorer/v3/children/list/":
			if r.URL.Query().Get("token") != "fld1" {
				t.Fatalf("unexpected folder token %q", r.URL.Query().Get("token"))
			}
			w.Write([]byte(`{
				"code": 0,
				"data": {
					"node_list": ["bt1"],
					"has_more": false,
					"entities": {
						"nodes": {
							"bt1": {"token": "bt1", "obj_token": "bt1", "name": "排期表", "type": 8, "url": "", "owner_id": "1001", "edit_time": 1700000002}
						}
					}
				}
			}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := newTestClient(srv)
	res, err := c.ListDocs(context.Background(), ListOptions{Scope: "my_space", Recursive: true, Stats: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.Total != 3 || res.FoldersScanned != 1 || res.Stats["folder"] != 1 || res.Stats["docx"] != 1 || res.Stats["bitable"] != 1 {
		t.Fatalf("unexpected recursive list result: %+v", res)
	}
	if res.Items[2].Path != "研发方案" || res.Items[2].URL != srv.URL+"/base/bt1" {
		t.Fatalf("expected nested bitable with path and synthesized URL, got %+v", res.Items[2])
	}
}

func TestSearchDocsCappedAndFilter(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/space/api/search/refine_search/" {
			http.NotFound(w, r)
			return
		}
		if r.URL.Query().Get("owner_id") != "7550502129855447043" || r.URL.Query().Get("obj_types") != "22" {
			t.Fatalf("unexpected search params: %s", r.URL.RawQuery)
		}
		w.Write([]byte(`{
			"code": 0,
			"data": {
				"tokens": ["docA"],
				"total": 200,
				"has_more": true,
				"entities": {
					"users": {"7550502129855447043": {"name": "陈伟佳"}},
					"objs": {
						"docA": {
							"token": "docA",
							"obj_token": "docA",
							"title": "<em>架构</em>设计",
							"type": 22,
							"url": "https://demo.feishu.cn/docx/docA",
							"owner_id": "7550502129855447043",
							"wiki_infos": [{"wiki_token": "wkA", "space_id": "sp1", "space_name": "客户端", "wiki_url": "https://demo.feishu.cn/wiki/wkA"}]
						}
					}
				}
			}
		}`))
	}))
	defer srv.Close()

	c := newTestClient(srv)
	res, err := c.SearchDocs(context.Background(), SearchOptions{
		Query:   "架构",
		OwnerID: "7550502129855447043",
		Type:    "docx",
		Limit:   10,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Capped || res.Total != 200 || len(res.Items) != 1 {
		t.Fatalf("unexpected search result: %+v", res)
	}
	it := res.Items[0]
	if it.Title != "架构设计" || it.OwnerName != "陈伟佳" || it.URL != "https://demo.feishu.cn/wiki/wkA" || it.SpaceName != "客户端" {
		t.Fatalf("unexpected search item: %+v", it)
	}
}

func TestWikiTreeTraversalAndOwnerFilter(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/space/api/wiki/v2/space/my_library/get/":
			w.Write([]byte(`{"code":0,"data":{"space_id":"s_me","space_name":"我的文档库","root_token":"root_me"}}`))
		case "/space/api/wiki/v2/space/get/":
			w.Write([]byte(`{"code":0,"data":{"spaces":[{"space_id":"s_team","space_name":"探域智能体","root_token":"root_team"}]}}`))
		case "/space/api/wiki/v2/tree/get_info/":
			w.Write([]byte(`{
				"code": 0,
				"data": {
					"tree": {
						"root_token": "root_team",
						"child_map": {"root_team": ["wk1"]},
						"nodes": {
							"root_team": {"wiki_token": "root_team", "has_child": true},
							"wk1": {"wiki_token": "wk1", "obj_token": "obj1", "obj_type": 22, "title": "总目录", "has_child": true, "detail_info": {"owner_id": "999", "creator_id": "999"}}
						}
					}
				}
			}`))
		case "/space/api/wiki/v2/tree/get_node_child/":
			w.Write([]byte(`{
				"code": 0,
				"data": {
					"wk1": [
						{"wiki_token": "wk2", "obj_token": "obj2", "obj_type": 22, "title": "我的子文档", "has_child": false, "detail_info": {"owner_id": "1001", "creator_id": "1001", "edit_time": "1760000000"}}
					]
				}
			}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := newTestClient(srv)
	// Even though parent wk1 belongs to owner 999, filtering for owner 1001 must
	// still traverse through wk1 to find nested child wk2.
	res, err := c.WikiTree(context.Background(), WikiTreeOptions{Target: "探域智能体", OwnerID: "1001", Stats: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.Total != 1 || len(res.Items) != 1 || res.Items[0].Title != "我的子文档" || res.Items[0].Path != "总目录" || res.Items[0].URL != srv.URL+"/wiki/wk2" {
		t.Fatalf("unexpected wiki tree result: %+v", res)
	}
}

func TestAuthExpiredDetection(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()

	c := newTestClient(srv)
	_, err := c.WikiSpaces(context.Background())
	if !errors.Is(err, ErrAuthExpired) {
		t.Fatalf("expected ErrAuthExpired, got %v", err)
	}
}

func TestRateLimitRetryAndExactDepth(t *testing.T) {
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/space/api/wiki/v2/space/my_library/get/":
			w.Write([]byte(`{"code":0,"data":{"space_id":"s1","space_name":"我的文档库","root_token":"root"}}`))
		case "/space/api/wiki/v2/space/get/":
			w.Write([]byte(`{"code":0,"data":{"spaces":[]}}`))
		case "/space/api/wiki/v2/tree/get_info/":
			w.Write([]byte(`{"code":0,"data":{"tree":{"root_token":"root","child_map":{"root":["n1"]},"nodes":{"root":{"wiki_token":"root"},"n1":{"wiki_token":"n1","obj_type":22,"title":"L1","has_child":true}}}}}`))
		case "/space/api/wiki/v2/tree/get_node_child/":
			hits++
			if hits == 1 {
				w.WriteHeader(http.StatusTooManyRequests)
				return
			}
			switch r.URL.Query().Get("wiki_token") {
			case "n1":
				w.Write([]byte(`{"code":0,"data":{"n1":[{"wiki_token":"n2","obj_type":22,"title":"L2","has_child":true}]}}`))
			case "n2":
				w.Write([]byte(`{"code":0,"data":{"n2":[{"wiki_token":"n3","obj_type":22,"title":"L3","has_child":false}]}}`))
			}
		}
	}))
	defer srv.Close()

	c := newTestClient(srv)
	// MaxDepth=3 must reach L1 -> L2 -> L3 (verifying single-step depth increment)
	// and automatically recover from the first HTTP 429 response.
	res, err := c.WikiTree(context.Background(), WikiTreeOptions{Target: "my_library", MaxDepth: 3})
	if err != nil {
		t.Fatal(err)
	}
	if res.Total != 3 || res.Truncated || hits < 3 {
		t.Fatalf("expected 3 nodes across 3 levels after 429 retry, got total=%d truncated=%v hits=%d", res.Total, res.Truncated, hits)
	}
}
