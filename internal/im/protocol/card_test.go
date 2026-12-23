package protocol

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"finch/internal/im"
	"finch/internal/im/protocol/pb"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
)

func TestDecodeRichCardButtonsAndTriggerAction(t *testing.T) {
	// Build a CardContent with RichText containing two buttons ("同意" with cmd=7023 + confirm, "查看详情" with openUrl).
	var btnConfirm []byte
	btnConfirm = protowire.AppendTag(btnConfirm, 1, protowire.BytesType)
	btnConfirm = protowire.AppendString(btnConfirm, "确认审批")
	btnConfirm = protowire.AppendTag(btnConfirm, 2, protowire.BytesType)
	btnConfirm = protowire.AppendString(btnConfirm, "确认同意该申请吗？")

	var btn1Prop []byte
	btn1Prop = protowire.AppendTag(btn1Prop, 1, protowire.BytesType)
	btn1Prop = protowire.AppendString(btn1Prop, "act_approve")
	btn1Prop = protowire.AppendTag(btn1Prop, 4, protowire.BytesType)
	btn1Prop = protowire.AppendBytes(btn1Prop, btnConfirm)
	btn1Prop = protowire.AppendTag(btn1Prop, 6, protowire.BytesType)
	btn1Prop = protowire.AppendString(btn1Prop, "primary")

	var btn2Prop []byte
	btn2Prop = protowire.AppendTag(btn2Prop, 1, protowire.BytesType)
	btn2Prop = protowire.AppendString(btn2Prop, "act_open")

	txt1, _ := proto.Marshal(&pb.TextValue{Text: "同意"})
	txt2, _ := proto.Marshal(&pb.TextValue{Text: "查看详情"})
	richBytes, _ := proto.Marshal(&pb.Rich{
		Roots: []string{"b1", "b2"},
		Plain: "报销审批",
		Elements: &pb.Elements{Nodes: map[string]*pb.Element{
			"b1": {Tag: 11, Property: btn1Prop, Children: []string{"t1"}},
			"t1": {Tag: 1, Property: txt1},
			"b2": {Tag: 11, Property: btn2Prop, Children: []string{"t2"}},
			"t2": {Tag: 1, Property: txt2},
		}},
	})

	// Build actions map entry for act_approve (cmd=7023, needUserId=true, needMessageId=true, param k=v, payload="ok")
	var reqParams []byte
	reqParams = protowire.AppendTag(reqParams, 3, protowire.VarintType)
	reqParams = protowire.AppendVarint(reqParams, 1)
	reqParams = protowire.AppendTag(reqParams, 4, protowire.VarintType)
	reqParams = protowire.AppendVarint(reqParams, 1)

	var paramKV []byte
	paramKV = protowire.AppendTag(paramKV, 1, protowire.BytesType)
	paramKV = protowire.AppendString(paramKV, "decision")
	paramKV = protowire.AppendTag(paramKV, 2, protowire.BytesType)
	paramKV = protowire.AppendString(paramKV, "approve")
	var params []byte
	params = protowire.AppendTag(params, 1, protowire.BytesType)
	params = protowire.AppendBytes(params, paramKV)

	var pkt []byte
	pkt = protowire.AppendTag(pkt, 3, protowire.BytesType)
	pkt = protowire.AppendBytes(pkt, []byte("raw-payload"))

	var act1 []byte
	act1 = protowire.AppendTag(act1, 3, protowire.BytesType)
	act1 = protowire.AppendBytes(act1, reqParams)
	act1 = protowire.AppendTag(act1, 4, protowire.BytesType)
	act1 = protowire.AppendBytes(act1, params)
	act1 = protowire.AppendTag(act1, 5, protowire.VarintType)
	act1 = protowire.AppendVarint(act1, 7023)
	act1 = protowire.AppendTag(act1, 6, protowire.BytesType)
	act1 = protowire.AppendBytes(act1, pkt)

	var openURL []byte
	openURL = protowire.AppendTag(openURL, 4, protowire.BytesType)
	openURL = protowire.AppendString(openURL, "https://feishu.cn/approval/1")
	var act2 []byte
	act2 = protowire.AppendTag(act2, 7, protowire.BytesType)
	act2 = protowire.AppendBytes(act2, openURL)

	wrapAction := func(k string, v []byte) []byte {
		var e []byte
		e = protowire.AppendTag(e, 1, protowire.BytesType)
		e = protowire.AppendString(e, k)
		e = protowire.AppendTag(e, 2, protowire.BytesType)
		e = protowire.AppendBytes(e, v)
		return e
	}

	var cardRaw []byte
	cardRaw = protowire.AppendTag(cardRaw, 2, protowire.BytesType)
	cardRaw = protowire.AppendBytes(cardRaw, richBytes)
	cardRaw = protowire.AppendTag(cardRaw, 3, protowire.BytesType)
	cardRaw = protowire.AppendBytes(cardRaw, wrapAction("act_approve", act1))
	cardRaw = protowire.AppendTag(cardRaw, 3, protowire.BytesType)
	cardRaw = protowire.AppendBytes(cardRaw, wrapAction("act_open", act2))

	msg, err := message(&pb.Message{
		Id: "555", Chat: "9001", Kind: im.CardMessage, Sender: "bot1", Created: 100, Body: cardRaw,
	}, Chat{ID: "9001", SelfID: "100", Type: im.Group})
	if err != nil {
		t.Fatal(err)
	}
	if len(msg.Buttons) != 2 {
		t.Fatalf("expected 2 card buttons, got %+v", msg.Buttons)
	}
	b1, b2 := msg.Buttons[0], msg.Buttons[1]
	if b1.Label != "同意" || b1.Style != "primary" || b1.Cmd != 7023 || b1.Params["decision"] != "approve" || !b1.NeedUserID || !b1.NeedMessageID || b1.ConfirmTitle != "确认审批" {
		t.Fatalf("unexpected button 1: %+v", b1)
	}
	if b2.Label != "查看详情" || b2.OpenURL != "https://feishu.cn/approval/1" {
		t.Fatalf("unexpected button 2: %+v", b2)
	}

	// Trigger callback on button 1.
	var calledCmd int32
	client := New(Account{ID: "100", CanSend: true}, func(_ context.Context, raw []byte) ([]byte, error) {
		var p pb.Packet
		_ = proto.Unmarshal(raw, &p)
		switch p.Command {
		case 7023:
			calledCmd = p.Command
			return proto.Marshal(&pb.Packet{Command: ackCommand, PayloadType: 1, Cid: p.Cid})
		case pullByID:
			updatedBody, _ := proto.Marshal(&pb.Card{Summary: "报销审批（已同意）"})
			batch, _ := proto.Marshal(&pb.MessageBatch{
				Messages: map[string]*pb.Message{
					"555": {Id: "555", Chat: "9001", Kind: im.CardMessage, Sender: "bot1", Created: 100, Updated: 120, Body: updatedBody},
				},
			})
			return proto.Marshal(&pb.Packet{Command: ackCommand, PayloadType: 1, Cid: p.Cid, Payload: batch})
		default:
			t.Fatalf("unexpected cmd %d", p.Command)
			return nil, nil
		}
	})
	refreshed, err := client.TriggerCardAction(t.Context(), msg, b1)
	if err != nil {
		t.Fatal(err)
	}
	if calledCmd != 7023 || refreshed.Content != "报销审批（已同意）" {
		t.Fatalf("trigger result: cmd=%d refreshed=%+v", calledCmd, refreshed)
	}
}

func TestDecodeJSONCardDisplayAndButtons(t *testing.T) {
	jsonBody := `{"header":{"title":{"content":"发布审批"}},"elements":[{"tag":"markdown","content":"请确认发版窗口"},{"tag":"action","actions":[{"tag":"button","type":"primary","text":{"content":"打开详情"},"multi_url":{"pc_url":"https://feishu.cn/release/9"}}]}]}`
	var raw []byte
	raw = protowire.AppendTag(raw, 20, protowire.BytesType)
	raw = protowire.AppendString(raw, jsonBody)

	msg, err := message(&pb.Message{
		Id: "556", Chat: "9001", Kind: im.CardMessage, Sender: "bot1", Created: 100, Body: raw,
	}, Chat{ID: "9001", SelfID: "100", Type: im.Group})
	if err != nil {
		t.Fatal(err)
	}
	if msg.Content != "发布审批\n请确认发版窗口" || len(msg.Buttons) != 1 || msg.Buttons[0].Label != "打开详情" || msg.Buttons[0].OpenURL != "https://feishu.cn/release/9" {
		t.Fatalf("unexpected JSON card decode: content=%q buttons=%+v", msg.Content, msg.Buttons)
	}
}

func TestDecodeSchema2CardAndAlertCardDoc(t *testing.T) {
	// 1. Schema 2.0 card where body has downgrade notice but newBody has real markdown + table.
	v2JSON := `{
		"schema":"2.0",
		"header":{"tag":"card_header","property":{"template":"blue","title":{"tag":"plain_text","property":{"content":"生产集群发版概要"}},"textTagList":[{"tag":"text_tag","property":{"color":"green","text":{"tag":"plain_text","property":{"content":"新功能 4"}}}}]}},
		"body":{"elements":[{"tag":"markdown","property":{"elements":[{"tag":"plain_text","property":{"content":"请升级至最新版本客户端，以查看内容"}}]}}]},
		"newBody":{"tag":"body","property":{"elements":[
			{"tag":"markdown","property":{"elements":[{"tag":"plain_text","property":{"content":"上线内容","textStyle":{"attributes":["bold"]}}}]}},
			{"tag":"table","property":{
				"columns":[
					{"name":"line","displayName":"产品线","dataType":"options"},
					{"name":"feature","displayName":"新功能","dataType":"lark_md"}
				],
				"rows":[{
					"line":{"data":[{"color":"blue","text":"客服智能体"}]},
					"feature":{"data":{"tag":"markdown","property":{"elements":[{"tag":"plain_text","property":{"content":"支持卡片表格&nbsp;渲染"}}]}}}
				}]
			}}
		]}}
	}`
	var raw []byte
	raw = protowire.AppendTag(raw, 20, protowire.BytesType)
	raw = protowire.AppendString(raw, v2JSON)

	msg, err := message(&pb.Message{
		Id: "557", Chat: "9001", Kind: im.CardMessage, Sender: "bot1", Created: 100, Body: raw,
	}, Chat{ID: "9001", SelfID: "100", Type: im.Group})
	if err != nil {
		t.Fatal(err)
	}
	if msg.Card == nil || msg.Card.Template != "blue" || msg.Card.Title != "生产集群发版概要" || len(msg.Card.HeaderTags) != 1 || !msg.Card.HasTable() {
		t.Fatalf("unexpected v2 CardDoc: %+v", msg.Card)
	}
	if len(msg.Card.Blocks) != 2 || msg.Card.Blocks[1].Kind != "table" || len(msg.Card.Blocks[1].Rows) != 1 {
		t.Fatalf("unexpected v2 blocks: %+v", msg.Card.Blocks)
	}
	cell0 := msg.Card.Blocks[1].Rows[0][0]
	cell1 := msg.Card.Blocks[1].Rows[0][1]
	if len(cell0.Tags) != 1 || cell0.Tags[0].Text != "客服智能体" || im.CardRunsText(cell1.Runs) != "支持卡片表格 渲染" {
		t.Fatalf("unexpected table row: cell0=%+v cell1=%+v", cell0, cell1)
	}
	if msg.Content == "" || msg.Content == "请升级至最新版本客户端，以查看内容" {
		t.Fatalf("expected v2 plain content, got %q", msg.Content)
	}

	// 2. Alert card with column_set + link display label + &nbsp; + hr.
	alertJSON := `{
		"header":{"tag":"card_header","property":{"template":"red","title":{"tag":"plain_text","property":{"content":"【严重(P0)】告警通知"}}}},
		"body":{"elements":[
			{"tag":"column_set","property":{"columns":[
				{"tag":"column","property":{"weight":1,"elements":[{"tag":"markdown","property":{"elements":[{"tag":"plain_text","property":{"content":"账号","textStyle":{"attributes":["bold"]}}},{"tag":"br"},{"tag":"plain_text","property":{"content":"2100743197"}}]}}]}},
				{"tag":"column","property":{"weight":1,"elements":[{"tag":"markdown","property":{"elements":[{"tag":"plain_text","property":{"content":"告警策略","textStyle":{"attributes":["bold"]}}},{"tag":"br"},{"tag":"link","property":{"content":"负载均衡CLB","url":{"url":"https://console.volcengine.com/alert/1"}}}]}}]}}
			]}},
			{"tag":"markdown_v1","property":{"elements":[
				{"tag":"plain_text","property":{"content":"当前值：&nbsp;- 99.9%"}},
				{"tag":"hr"},
				{"tag":"link","property":{"content":"创建屏蔽策略","url":{"url":"https://console.volcengine.com/silence/1"}}}
			]}}
		]}
	}`
	var rawAlert []byte
	rawAlert = protowire.AppendTag(rawAlert, 20, protowire.BytesType)
	rawAlert = protowire.AppendString(rawAlert, alertJSON)

	alertMsg, err := message(&pb.Message{
		Id: "558", Chat: "9001", Kind: im.CardMessage, Sender: "bot1", Created: 101, Body: rawAlert,
	}, Chat{ID: "9001", SelfID: "100", Type: im.Group})
	if err != nil {
		t.Fatal(err)
	}
	if alertMsg.Card == nil || alertMsg.Card.Template != "red" || len(alertMsg.Card.Blocks) != 4 {
		t.Fatalf("unexpected alert card: %+v", alertMsg.Card)
	}
	if alertMsg.Card.Blocks[0].Kind != "columns" || len(alertMsg.Card.Blocks[0].Columns) != 2 {
		t.Fatalf("expected 2 columns, got %+v", alertMsg.Card.Blocks[0])
	}
	if alertMsg.Card.Blocks[2].Kind != "hr" {
		t.Fatalf("expected hr block, got %+v", alertMsg.Card.Blocks[2])
	}
	if got := im.CardRunsText(alertMsg.Card.Blocks[1].Runs); got != "当前值： - 99.9%" {
		t.Fatalf("expected &nbsp; decoded, got %q", got)
	}
	if len(alertMsg.Card.Blocks[3].Runs) != 1 || alertMsg.Card.Blocks[3].Runs[0].Text != "创建屏蔽策略" || alertMsg.Card.Blocks[3].Runs[0].Href != "https://console.volcengine.com/silence/1" {
		t.Fatalf("unexpected trailing link block: %+v", alertMsg.Card.Blocks[3])
	}
}

func TestDecodeHTTPCardActionMentionsAndFilterInternalURL(t *testing.T) {
	// 1. Card with HTTP POST actionv2 buttons ("同意"), <at userID> resolved from resource field 2,
	// and markdown header title ("点赞提醒").
	var btnProp []byte
	btnProp = protowire.AppendTag(btnProp, 1, protowire.BytesType)
	btnProp = protowire.AppendString(btnProp, "act_v1_approve")
	txt, _ := proto.Marshal(&pb.TextValue{Text: "同意"})
	richBytes, _ := proto.Marshal(&pb.Rich{
		Roots: []string{"b1"},
		Elements: &pb.Elements{Nodes: map[string]*pb.Element{
			"b1": {Tag: 11, Property: btnProp, Children: []string{"t1"}},
			"t1": {Tag: 1, Property: txt},
		}},
	})

	var reqParams []byte
	reqParams = protowire.AppendTag(reqParams, 3, protowire.VarintType)
	reqParams = protowire.AppendVarint(reqParams, 1)
	reqParams = protowire.AppendTag(reqParams, 4, protowire.VarintType)
	reqParams = protowire.AppendVarint(reqParams, 1)

	var pKV []byte
	pKV = protowire.AppendTag(pKV, 1, protowire.BytesType)
	pKV = protowire.AppendString(pKV, "action_id")
	pKV = protowire.AppendTag(pKV, 2, protowire.BytesType)
	pKV = protowire.AppendString(pKV, "act_v1_approve")
	var params []byte
	params = protowire.AppendTag(params, 1, protowire.BytesType)
	params = protowire.AppendBytes(params, pKV)

	var gotBody map[string]any
	var gotCSRF string
	prevLoopback := allowLoopbackCardAction
	allowLoopbackCardAction = true
	t.Cleanup(func() { allowLoopbackCardAction = prevLoopback })
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotCSRF = r.Header.Get("x-csrf-token")
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		_, _ = w.Write([]byte(`{"code":0,"msg":"ok"}`))
	}))
	defer srv.Close()

	var actVal []byte
	actVal = protowire.AppendTag(actVal, 1, protowire.BytesType)
	actVal = protowire.AppendString(actVal, srv.URL+"/lark/card/api/actionv2")
	actVal = protowire.AppendTag(actVal, 2, protowire.VarintType)
	actVal = protowire.AppendVarint(actVal, cardActionMethodPost)
	actVal = protowire.AppendTag(actVal, 3, protowire.BytesType)
	actVal = protowire.AppendBytes(actVal, reqParams)
	actVal = protowire.AppendTag(actVal, 4, protowire.BytesType)
	actVal = protowire.AppendBytes(actVal, params)

	var actEntry []byte
	actEntry = protowire.AppendTag(actEntry, 1, protowire.BytesType)
	actEntry = protowire.AppendString(actEntry, "act_v1_approve")
	actEntry = protowire.AppendTag(actEntry, 2, protowire.BytesType)
	actEntry = protowire.AppendBytes(actEntry, actVal)

	// Resource f21: user map f2 -> {f1: uid, f2: {f1: uid, f2: "黎月莹"}}
	var userVal []byte
	userVal = protowire.AppendTag(userVal, 1, protowire.BytesType)
	userVal = protowire.AppendString(userVal, "7665255251795643594")
	userVal = protowire.AppendTag(userVal, 2, protowire.BytesType)
	userVal = protowire.AppendString(userVal, "黎月莹")
	var userEntry []byte
	userEntry = protowire.AppendTag(userEntry, 1, protowire.BytesType)
	userEntry = protowire.AppendString(userEntry, "7665255251795643594")
	userEntry = protowire.AppendTag(userEntry, 2, protowire.BytesType)
	userEntry = protowire.AppendBytes(userEntry, userVal)
	var resource []byte
	resource = protowire.AppendTag(resource, 2, protowire.BytesType)
	resource = protowire.AppendBytes(resource, userEntry)

	jsonCard := `{"header":{"tag":"card_header","property":{"title":{"tag":"markdown","property":{"elements":[{"tag":"plain_text","property":{"content":"点赞提醒"}}]}}}},"body":{"elements":[{"tag":"div","property":{"text":{"tag":"markdown","property":{"elements":[{"tag":"at","property":{"userID":"7665255251795643594"}},{"tag":"plain_text","property":{"content":" 在文档中点赞。"}}]}}}}]}}`

	var cardRaw []byte
	cardRaw = protowire.AppendTag(cardRaw, 2, protowire.BytesType)
	cardRaw = protowire.AppendBytes(cardRaw, richBytes)
	cardRaw = protowire.AppendTag(cardRaw, 3, protowire.BytesType)
	cardRaw = protowire.AppendBytes(cardRaw, actEntry)
	cardRaw = protowire.AppendTag(cardRaw, 20, protowire.BytesType)
	cardRaw = protowire.AppendString(cardRaw, jsonCard)
	cardRaw = protowire.AppendTag(cardRaw, 21, protowire.BytesType)
	cardRaw = protowire.AppendBytes(cardRaw, resource)
	cardRaw = protowire.AppendTag(cardRaw, 36, protowire.BytesType)
	cardRaw = protowire.AppendString(cardRaw, "https://open.feishu-pre.cn/open-apis/card/api/actionv2")

	msg, err := message(&pb.Message{
		Id: "559", Chat: "9001", Kind: im.CardMessage, Sender: "bot1", Created: 102, Body: cardRaw,
	}, Chat{ID: "9001", SelfID: "100", Type: im.Direct})
	if err != nil {
		t.Fatal(err)
	}
	if msg.Card == nil || msg.Card.Title != "点赞提醒" || !strings.Contains(msg.Content, "黎月莹 在文档中点赞。") {
		t.Fatalf("expected header & @user resolved: card=%+v content=%q", msg.Card, msg.Content)
	}
	if len(msg.Buttons) != 1 || msg.Buttons[0].ActionURL != srv.URL+"/lark/card/api/actionv2" || msg.Buttons[0].Method != cardActionMethodPost {
		t.Fatalf("unexpected HTTP card buttons: %+v", msg.Buttons)
	}

	client := New(Account{ID: "100", CanSend: true}, func(_ context.Context, raw []byte) ([]byte, error) {
		var p pb.Packet
		_ = proto.Unmarshal(raw, &p)
		updatedBody, _ := proto.Marshal(&pb.Card{Summary: "你已同意该申请"})
		batch, _ := proto.Marshal(&pb.MessageBatch{
			Messages: map[string]*pb.Message{
				"559": {Id: "559", Chat: "9001", Kind: im.CardMessage, Sender: "bot1", Created: 102, Updated: 130, Body: updatedBody},
			},
		})
		return proto.Marshal(&pb.Packet{Command: ackCommand, PayloadType: 1, Cid: p.Cid, Payload: batch})
	}).WithCardActionHTTP(srv.Client(), func() string { return "csrf-tok" })

	updated, err := client.TriggerCardAction(t.Context(), msg, msg.Buttons[0])
	if err != nil {
		t.Fatal(err)
	}
	if gotCSRF != "csrf-tok" || updated.Content != "你已同意该申请" {
		t.Fatalf("unexpected HTTP trigger result: csrf=%q updated=%+v", gotCSRF, updated)
	}
	common, _ := gotBody["common"].(map[string]any)
	action, _ := gotBody["action"].(map[string]any)
	if common["uid"] != "100" || common["mid"] != "559" || action["action_id"] != "act_v1_approve" {
		t.Fatalf("unexpected POST body: %+v", gotBody)
	}

	// 2. Card with NO buttons and f36 = /open-apis/card/api/actionv2 must NOT synthesize a bogus "查看详情" button.
	var noBtnRaw []byte
	noBtnRaw = protowire.AppendTag(noBtnRaw, 20, protowire.BytesType)
	noBtnRaw = protowire.AppendString(noBtnRaw, jsonCard)
	noBtnRaw = protowire.AppendTag(noBtnRaw, 36, protowire.BytesType)
	noBtnRaw = protowire.AppendString(noBtnRaw, "https://open.feishu-pre.cn/open-apis/card/api/actionv2")
	noBtnMsg, err := message(&pb.Message{
		Id: "560", Chat: "9001", Kind: im.CardMessage, Sender: "bot1", Created: 103, Body: noBtnRaw,
	}, Chat{ID: "9001", SelfID: "100", Type: im.Direct})
	if err != nil {
		t.Fatal(err)
	}
	if len(noBtnMsg.Buttons) != 0 {
		t.Fatalf("expected internal actionv2 URL not to produce button, got %+v", noBtnMsg.Buttons)
	}
}
