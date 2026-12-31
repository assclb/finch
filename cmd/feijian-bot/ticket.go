package main

import (
	"context"
	"encoding/json"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"time"
)

type TicketComment struct {
	Author string
	Body   string
}

type TicketSummary struct {
	Number         string
	Title          string
	Status         string
	Assignee       string
	Category       string
	Description    string
	RecentComments []TicketComment
}

var (
	gdTicketPattern    = regexp.MustCompile(`\bGD-[A-Za-z0-9-]{4,32}\b`)
	urlTicketPattern   = regexp.MustCompile(`(?i)[?&]ticket=([a-f0-9]{32})\b`)
	cnTicketPattern    = regexp.MustCompile(`(?i)(?:工单|ticket)\s*[#＃:：]?\s*(\d{1,6})\b`)
	hashTicketPattern  = regexp.MustCompile(`(?:^|[\s(（【\[])#(\d{2,6})\b`)
	validRefSanityRule = regexp.MustCompile(`^(?:GD-[A-Za-z0-9-]{4,32}|[a-fA-F0-9]{32}|\d{1,6})$`)
)

// ExtractTicketRefs finds up to 2 deduplicated ATM ticket references from chat texts.
func ExtractTicketRefs(texts ...string) []string {
	var refs []string
	add := func(ref string) {
		ref = strings.TrimSpace(ref)
		if !validRefSanityRule.MatchString(ref) || slices.Contains(refs, ref) || len(refs) >= 2 {
			return
		}
		refs = append(refs, ref)
	}
	for _, text := range texts {
		for _, m := range gdTicketPattern.FindAllString(text, 4) {
			add(m)
		}
		for _, sub := range urlTicketPattern.FindAllStringSubmatch(text, 4) {
			if len(sub) > 1 {
				add(sub[1])
			}
		}
		for _, sub := range cnTicketPattern.FindAllStringSubmatch(text, 4) {
			if len(sub) > 1 {
				add(sub[1])
			}
		}
		for _, sub := range hashTicketPattern.FindAllStringSubmatch(text, 4) {
			if len(sub) > 1 {
				add(sub[1])
			}
		}
	}
	return refs
}

func FetchTicketSummaries(ctx context.Context, scriptPath string, refs []string) []TicketSummary {
	if strings.TrimSpace(scriptPath) == "" || len(refs) == 0 {
		return nil
	}
	var out []TicketSummary
	for _, ref := range refs {
		if !validRefSanityRule.MatchString(ref) {
			continue
		}
		tctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		// Strictly read-only "show" subcommand with argument array (no shell).
		cmd := exec.CommandContext(tctx, "node", scriptPath, "show", ref, "--json")
		raw, err := cmd.Output()
		cancel()
		if err != nil || len(raw) == 0 {
			continue
		}
		if summary, ok := parseTicketShowJSON(raw, ref); ok {
			out = append(out, summary)
		}
	}
	return out
}

func parseTicketShowJSON(raw []byte, fallbackRef string) (TicketSummary, bool) {
	var payload struct {
		Ticket   map[string]any   `json:"ticket"`
		Comments []map[string]any `json:"comments"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil || len(payload.Ticket) == 0 {
		return TicketSummary{}, false
	}
	pick := func(m map[string]any, keys ...string) string {
		for _, k := range keys {
			v, ok := m[k]
			if !ok || v == nil {
				continue
			}
			switch val := v.(type) {
			case string:
				if s := strings.TrimSpace(val); s != "" {
					return s
				}
			case map[string]any:
				for _, nk := range []string{"name", "nickname", "label", "realName"} {
					if s, ok := val[nk].(string); ok && strings.TrimSpace(s) != "" {
						return strings.TrimSpace(s)
					}
				}
			}
		}
		return ""
	}
	s := TicketSummary{
		Number:      firstNonEmpty(pick(payload.Ticket, "number", "ticketNo", "key"), fallbackRef),
		Title:       redactSensitiveInline(pick(payload.Ticket, "title", "subject", "summary", "group_name")),
		Status:      firstNonEmpty(pick(payload.Ticket, "statusLabel", "statusName", "status"), "未知"),
		Assignee:    firstNonEmpty(pick(payload.Ticket, "owner_name", "assigneeName", "ownerName", "support_owner_name", "assignee", "owner", "handlerName"), "未分配"),
		Category:    firstNonEmpty(pick(payload.Ticket, "categoryName", "category", "typeName"), "-"),
		Description: redactSensitiveInline(collapseSpaces(pick(payload.Ticket, "description", "content", "detail"))),
	}
	start := 0
	if len(payload.Comments) > 3 {
		start = len(payload.Comments) - 3
	}
	for _, cm := range payload.Comments[start:] {
		body := redactSensitiveInline(collapseSpaces(pick(cm, "body", "content", "text", "comment")))
		if body == "" {
			continue
		}
		author := firstNonEmpty(pick(cm, "author_name", "authorName", "creatorName", "userName", "author", "creator"), "处理人")
		s.RecentComments = append(s.RecentComments, TicketComment{Author: author, Body: body})
	}
	return s, true
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
