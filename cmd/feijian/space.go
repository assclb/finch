package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"

	"finch/internal/localapi"
	"finch/internal/space"
)

const cloudTimeout = 45 * time.Second

func runSpaceCommand(root string, args []string) (localapi.Reply, int) {
	if len(args) < 2 {
		return localapi.Fail("invalid_request", fmt.Sprintf("缺少 %s 子命令，请运行 feijian --help", args[0])), 2
	}
	switch args[0] {
	case "docs":
		switch args[1] {
		case "list":
			return runDocsList(root, args[2:])
		case "search":
			return runDocsSearch(root, args[2:])
		default:
			return localapi.Fail("invalid_request", fmt.Sprintf("未知 docs 子命令 %q，支持 list、search", args[1])), 2
		}
	case "wiki":
		switch args[1] {
		case "spaces":
			return runWikiSpaces(root, args[2:])
		case "tree":
			return runWikiTree(root, args[2:])
		default:
			return localapi.Fail("invalid_request", fmt.Sprintf("未知 wiki 子命令 %q，支持 spaces、tree", args[1])), 2
		}
	default:
		return localapi.Fail("invalid_request", "未知命令，请运行 feijian --help"), 2
	}
}

func runDocsList(root string, args []string) (localapi.Reply, int) {
	fs := flag.NewFlagSet("docs list", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var scope string
	var recursive, stats bool
	var limit, depth int
	fs.StringVar(&scope, "scope", "my_space", "")
	fs.BoolVar(&recursive, "recursive", false, "")
	fs.BoolVar(&stats, "stats", false, "")
	fs.IntVar(&limit, "limit", -1, "")
	fs.IntVar(&depth, "depth", 12, "")
	if err := fs.Parse(reorderFlags(args, map[string]bool{"recursive": true, "stats": true})); err != nil {
		return localapi.Fail("invalid_request", err.Error()), 2
	}
	if len(fs.Args()) > 0 {
		return localapi.Fail("invalid_request", "docs list 不接受多余的位置参数"), 2
	}
	if limit < -1 || limit > 2000 {
		return localapi.Fail("invalid_request", "--limit 须在 0 到 2000 之间（0 表示不截断）"), 2
	}
	if depth < 1 || depth > 20 {
		return localapi.Fail("invalid_request", "--depth 须在 1 到 20 之间"), 2
	}
	if limit == -1 {
		if recursive {
			limit = 0
		} else {
			limit = 50
		}
	}
	client, err := space.OpenFromRoot(root)
	if err != nil {
		return spaceError(err), 1
	}
	defer client.Close()
	ctx, cancel := context.WithTimeout(context.Background(), cloudTimeout)
	defer cancel()
	res, err := client.ListDocs(ctx, space.ListOptions{
		Scope:     scope,
		Recursive: recursive,
		Limit:     limit,
		Stats:     stats,
		MaxDepth:  depth,
	})
	if err != nil {
		return spaceError(err), 1
	}
	return localapi.Reply{OK: true, Mode: "live", Scope: "cloud_readonly", Data: res}, 0
}

func runDocsSearch(root string, args []string) (localapi.Reply, int) {
	fs := flag.NewFlagSet("docs search", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var owner, docType string
	var limit, offset int
	var stats bool
	fs.StringVar(&owner, "owner", "", "")
	fs.StringVar(&docType, "type", "", "")
	fs.IntVar(&limit, "limit", 20, "")
	fs.IntVar(&offset, "offset", 0, "")
	fs.BoolVar(&stats, "stats", false, "")
	if err := fs.Parse(reorderFlags(args, map[string]bool{"stats": true})); err != nil {
		return localapi.Fail("invalid_request", err.Error()), 2
	}
	if len(fs.Args()) > 1 {
		return localapi.Fail("invalid_request", "docs search 最多接受一个关键词参数，多词请加引号"), 2
	}
	if limit < 1 || limit > 50 {
		return localapi.Fail("invalid_request", "docs search 的 --limit 须在 1 到 50 之间"), 2
	}
	if offset < 0 || offset > 200 {
		return localapi.Fail("invalid_request", "docs search 的 --offset 须在 0 到 200 之间"), 2
	}
	if docType != "" {
		if _, _, ok := space.ParseTypeCode(docType); !ok {
			return localapi.Fail("invalid_request", fmt.Sprintf("不支持的 --type %q，可选 docx、doc、sheet、bitable、file、slides、mindnote、whiteboard", docType)), 2
		}
	}
	queryText := ""
	if len(fs.Args()) == 1 {
		queryText = fs.Args()[0]
	}

	client, err := space.OpenFromRoot(root)
	if err != nil {
		return spaceError(err), 1
	}
	defer client.Close()

	ctx, cancel := context.WithTimeout(context.Background(), cloudTimeout)
	defer cancel()

	ownerID, failReply := resolveOwner(ctx, root, client, owner)
	if failReply != nil {
		return *failReply, 1
	}

	res, err := client.SearchDocs(ctx, space.SearchOptions{
		Query:   queryText,
		OwnerID: ownerID,
		Type:    docType,
		Limit:   limit,
		Offset:  offset,
		Stats:   stats,
	})
	if err != nil {
		return spaceError(err), 1
	}
	return localapi.Reply{OK: true, Mode: "live", Scope: "cloud_readonly", Data: res}, 0
}

func runWikiSpaces(root string, args []string) (localapi.Reply, int) {
	if len(args) > 0 {
		return localapi.Fail("invalid_request", "wiki spaces 不接受额外参数"), 2
	}
	client, err := space.OpenFromRoot(root)
	if err != nil {
		return spaceError(err), 1
	}
	defer client.Close()
	ctx, cancel := context.WithTimeout(context.Background(), cloudTimeout)
	defer cancel()
	spaces, err := client.WikiSpaces(ctx)
	if err != nil {
		return spaceError(err), 1
	}
	return localapi.Reply{OK: true, Mode: "live", Scope: "cloud_readonly", Data: spaces}, 0
}

func runWikiTree(root string, args []string) (localapi.Reply, int) {
	fs := flag.NewFlagSet("wiki tree", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var owner string
	var depth, limit int
	var stats bool
	fs.StringVar(&owner, "owner", "", "")
	fs.IntVar(&depth, "depth", 12, "")
	fs.IntVar(&limit, "limit", 0, "")
	fs.BoolVar(&stats, "stats", false, "")
	if err := fs.Parse(reorderFlags(args, map[string]bool{"stats": true})); err != nil {
		return localapi.Fail("invalid_request", err.Error()), 2
	}
	if len(fs.Args()) != 1 {
		return localapi.Fail("invalid_request", "请指定目标知识库（space_id、知识库名称或 my_library）"), 2
	}
	if depth < 1 || depth > 20 {
		return localapi.Fail("invalid_request", "--depth 须在 1 到 20 之间"), 2
	}
	if limit < 0 || limit > 2000 {
		return localapi.Fail("invalid_request", "--limit 须在 0 到 2000 之间"), 2
	}

	client, err := space.OpenFromRoot(root)
	if err != nil {
		return spaceError(err), 1
	}
	defer client.Close()

	ctx, cancel := context.WithTimeout(context.Background(), cloudTimeout)
	defer cancel()

	ownerID, failReply := resolveOwner(ctx, root, client, owner)
	if failReply != nil {
		return *failReply, 1
	}

	res, err := client.WikiTree(ctx, space.WikiTreeOptions{
		Target:   fs.Args()[0],
		OwnerID:  ownerID,
		MaxDepth: depth,
		Limit:    limit,
		Stats:    stats,
	})
	if err != nil {
		return spaceError(err), 1
	}
	return localapi.Reply{OK: true, Mode: "live", Scope: "cloud_readonly", Data: res}, 0
}

type personCandidate struct {
	UserID string `json:"user_id"`
	Name   string `json:"name"`
	ChatID string `json:"chat_id,omitempty"`
	Self   bool   `json:"self,omitempty"`
}

func resolveOwner(ctx context.Context, root string, client *space.Client, raw string) (string, *localapi.Reply) {
	selfID := ""
	if client != nil {
		selfID = client.UserID()
	}
	return resolveOwnerWith(ctx, root, selfID, raw, func(ctx context.Context, name string) ([]personCandidate, error) {
		if client == nil {
			return nil, nil
		}
		users, err := client.FindUsersByName(ctx, name)
		if err != nil {
			return nil, err
		}
		out := make([]personCandidate, 0, len(users))
		for _, u := range users {
			out = append(out, personCandidate{UserID: u.UserID, Name: u.Name})
		}
		return out, nil
	})
}

func resolveOwnerWith(ctx context.Context, root, selfID, raw string, cloudLookup func(context.Context, string) ([]personCandidate, error)) (string, *localapi.Reply) {
	q := strings.TrimSpace(raw)
	if q == "" {
		return "", nil
	}
	lower := strings.ToLower(q)
	if lower == "me" || lower == "self" || q == "我" || q == "自己" {
		if selfID == "" {
			r := localapi.Fail("not_logged_in", "登录凭证缺少当前用户 ID，请重新登录飞简")
			return "", &r
		}
		return selfID, nil
	}
	if isDigits(q) {
		return q, nil
	}
	pickCandidate := func(list []personCandidate, scope, mode string) (string, *localapi.Reply) {
		if len(list) == 1 {
			return list[0].UserID, nil
		}
		var exact []personCandidate
		for _, p := range list {
			if strings.EqualFold(strings.TrimSpace(p.Name), q) {
				exact = append(exact, p)
			}
		}
		if len(exact) == 1 {
			return exact[0].UserID, nil
		}
		r := localapi.Reply{
			OK:    false,
			Mode:  mode,
			Scope: scope,
			Code:  "ambiguous_owner",
			Error: fmt.Sprintf("匹配到 %d 位同事，请改用更精确的姓名或直接传数字 user_id", len(list)),
			Data:  map[string]any{"candidates": list},
		}
		return "", &r
	}
	// 1. Try local running Finch people cache first (zero network latency).
	rep := localapi.Call(root, localapi.Request{Command: "people", Term: q, Limit: 20})
	if rep.OK {
		rawBytes, _ := json.Marshal(rep.Data)
		var list []personCandidate
		if err := json.Unmarshal(rawBytes, &list); err == nil && len(list) > 0 {
			return pickCandidate(list, "local_cache", rep.Mode)
		}
	}
	// 2. Fallback to Feishu Space user entities (works even if Finch is closed
	// or cold-started before sidebar names hydrate).
	if cloudLookup != nil {
		list, err := cloudLookup(ctx, q)
		if err != nil {
			r := spaceError(err)
			return "", &r
		}
		if len(list) > 0 {
			return pickCandidate(list, "cloud_readonly", "live")
		}
	}
	r := localapi.Fail("owner_not_found", fmt.Sprintf("未找到匹配 %q 的同事，可先运行 feijian people 或直接传入数字 user_id / me", q))
	return "", &r
}

func spaceError(err error) localapi.Reply {
	switch {
	case errors.Is(err, space.ErrNoCredentials):
		return localapi.Fail("not_logged_in", err.Error())
	case errors.Is(err, space.ErrAuthExpired):
		return localapi.Fail("auth_expired", err.Error())
	case errors.Is(err, space.ErrSpaceNotFound):
		return localapi.Fail("space_not_found", err.Error())
	case errors.Is(err, space.ErrAmbiguous):
		return localapi.Fail("ambiguous_space", err.Error())
	default:
		return localapi.Fail("cloud_error", err.Error())
	}
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
