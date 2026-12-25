package desktop

import (
	"context"
	"testing"

	"finch/internal/im"
)

type cardActionService struct {
	batchAService
	calls   int
	lastBtn string
}

func (s *cardActionService) TriggerCardAction(_ context.Context, m im.Message, btn im.CardButton) (im.Message, error) {
	s.calls++
	s.lastBtn = btn.ID
	m.Content = "审批已同意"
	m.Buttons = nil
	m.Updated = m.Created + 20
	return m, nil
}

func TestCardButtonsConfirmAndExecute(t *testing.T) {
	svc := &cardActionService{batchAService: batchAService{fakeService: fakeService{allow: true}}}
	a, tt := connected(t, svc)
	waitJobs(t, a, tt, 0)

	card := im.Message{
		ID:        "card-1",
		ChatID:    "a",
		ChatName:  "测试工作群",
		ChatType:  im.Group,
		From:      "bot-1",
		Direction: "in",
		Scope:     "chat",
		Type:      im.CardMessage,
		Position:  10,
		Created:   600,
		Content:   "请假审批申请",
		Buttons: []im.CardButton{
			{ID: "approve", Label: "同意申请", Style: "primary", Cmd: 7023, ConfirmTitle: "确认同意", ConfirmText: "同意该请假申请？"},
		},
	}
	if _, err := a.db.Save([]im.Message{card}); err != nil {
		t.Fatal(err)
	}
	if tState := a.live.inbox["a"]; tState != nil {
		stale := card
		stale.Content = "You have a pending request (external)"
		a.previewLast(tState, stale)
	}
	if err := a.reloadTimeline(false); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	// Clicking button with ConfirmText shows confirmation bar before invoking callback.
	click(t, tt, "同意申请")
	if svc.calls != 0 || !tt.HasText("同意该请假申请？") {
		t.Fatalf("confirm bar did not guard action: calls=%d", svc.calls)
	}
	click(t, tt, "确认执行")
	waitJobs(t, a, tt, 0)
	if svc.calls != 1 || svc.lastBtn != "approve" {
		t.Fatalf("card action did not execute: calls=%d btn=%q", svc.calls, svc.lastBtn)
	}
	if !tt.HasText("审批已同意") || !tt.HasText("已提交「同意申请」") {
		t.Fatal("updated card content or notice not shown")
	}
	if got := a.live.inbox["a"].last.Content; got != "审批已同意" {
		t.Fatalf("sidebar preview not updated after card action: got %q", got)
	}

	// Clicking a URL button on another card must clear any pending confirmation on the first card.
	other := card
	other.ID, other.Position, other.Created, other.Content = "card-2", 11, 601, "第二张卡片"
	other.Buttons = []im.CardButton{{ID: "open", Label: "打开链接", OpenURL: "https://example.invalid"}}
	if _, err := a.db.Save([]im.Message{other}); err != nil {
		t.Fatal(err)
	}
	if err := a.reloadTimeline(false); err != nil {
		t.Fatal(err)
	}
	a.cardAction = cardActionState{msgRef: ref(card), confirmID: "approve", confirm: card.Buttons[0]}
	tt.Frame()
	click(t, tt, "打开链接")
	if a.cardAction.confirmID != "" {
		t.Fatalf("clicking button on card-2 leaked card-1 confirmation: %+v", a.cardAction)
	}
}

func TestStructuredCardDocRender(t *testing.T) {
	svc := &cardActionService{batchAService: batchAService{fakeService: fakeService{allow: true}}}
	a, tt := connected(t, svc)
	waitJobs(t, a, tt, 0)

	card := im.Message{
		ID:        "card-structured",
		ChatID:    "a",
		ChatName:  "测试工作群",
		ChatType:  im.Group,
		From:      "bot-1",
		Direction: "in",
		Scope:     "chat",
		Type:      im.CardMessage,
		Position:  11,
		Created:   610,
		Content:   "【严重(P0)】告警通知",
		Card: &im.CardDoc{
			Title:    "【严重(P0)】告警通知",
			Template: "red",
			HeaderTags: []im.CardTag{
				{Text: "P0", Color: "red"},
			},
			Blocks: []im.CardBlock{
				{
					Kind: "columns",
					Columns: []im.CardColumn{
						{Weight: 1, Blocks: []im.CardBlock{{Kind: "text", Runs: []im.CardRun{{Text: "账号", Bold: true}, {Newline: true}, {Text: "2100743197"}}}}},
						{Weight: 1, Blocks: []im.CardBlock{{Kind: "text", Runs: []im.CardRun{{Text: "告警策略", Bold: true}, {Newline: true}, {Text: "查看策略详情", Href: "https://console.volcengine.com/alert/1"}}}}},
					},
				},
				{Kind: "hr"},
				{
					Kind:    "table",
					Headers: []string{"产品线", "指标"},
					Rows: [][]im.CardCell{
						{
							{Tags: []im.CardTag{{Text: "客服智能体", Color: "blue"}}},
							{Runs: []im.CardRun{{Text: "积压 9495"}}},
						},
					},
				},
			},
		},
	}
	if _, err := a.db.Save([]im.Message{card}); err != nil {
		t.Fatal(err)
	}
	if err := a.reloadTimeline(false); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, want := range []string{"【严重(P0)】告警通知", "查看策略详情", "客服智能体", "积压 9495"} {
		if !tt.HasText(want) {
			t.Fatalf("expected structured card to display %q", want)
		}
	}
}

func TestHTTPActionButtonAndHideBogusOpenCard(t *testing.T) {
	svc := &cardActionService{batchAService: batchAService{fakeService: fakeService{allow: true}}}
	a, tt := connected(t, svc)
	waitJobs(t, a, tt, 0)

	cards := []im.Message{
		{
			ID: "card-http-btn", ChatID: "a", ChatName: "云文档助手", ChatType: im.Direct,
			From: "bot-1", Direction: "in", Scope: "chat", Type: im.CardMessage,
			Position: 12, Created: 620, Content: "权限申请",
			Buttons: []im.CardButton{
				{ID: "act_v1_ok", Label: "同意授权", ActionURL: "https://internal-api.feishu.cn/lark/card/api/actionv2", Method: 2},
			},
		},
		{
			ID: "card-bogus-btn", ChatID: "a", ChatName: "云文档助手", ChatType: im.Direct,
			From: "bot-1", Direction: "in", Scope: "chat", Type: im.CardMessage,
			Position: 13, Created: 621, Content: "点赞提醒",
			Buttons: []im.CardButton{
				{ID: "open-card", Label: "查看详情", OpenURL: "https://open.feishu-pre.cn/open-apis/card/api/actionv2"},
			},
		},
	}
	if _, err := a.db.Save(cards); err != nil {
		t.Fatal(err)
	}
	if err := a.reloadTimeline(false); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText("查看详情") {
		t.Fatal("bogus cached internal actionv2 button should be hidden")
	}
	click(t, tt, "同意授权")
	waitJobs(t, a, tt, 0)
	if svc.calls != 1 || svc.lastBtn != "act_v1_ok" {
		t.Fatalf("expected HTTP action button to invoke runner, calls=%d btn=%q", svc.calls, svc.lastBtn)
	}
}
