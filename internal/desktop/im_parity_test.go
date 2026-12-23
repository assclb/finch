package desktop

import (
	"context"
	"slices"
	"testing"
	"time"

	"finch/internal/im"
	"finch/internal/im/protocol"
)

type imParityService struct {
	liveProfileService
	orgProfiles   map[string]protocol.Profile
	pinCalls      []bool
	muteCalls     []bool
	hiddenChats   []string
	createdGroup  string
	addedMembers  []string
	removedMember []string
	lastPatch     protocol.GroupChatPatch
	searchPages   []protocol.ChatSearchPage
	searchCalls   int
}

func (s *imParityService) UserProfile(_ context.Context, id string) (protocol.Profile, error) {
	return s.orgProfiles[id], nil
}

func (s *imParityService) SetChatPin(_ context.Context, _ string, pinned bool) error {
	s.pinCalls = append(s.pinCalls, pinned)
	return nil
}

func (s *imParityService) SetChatMute(_ context.Context, _ string, muted bool) error {
	s.muteCalls = append(s.muteCalls, muted)
	return nil
}

func (s *imParityService) HideChat(_ context.Context, chatID string) error {
	s.hiddenChats = append(s.hiddenChats, chatID)
	return nil
}

func (s *imParityService) CreateGroupChat(_ context.Context, name, _ string, _ []string) (string, error) {
	s.createdGroup = name
	return "grp-new", nil
}

func (s *imParityService) AddChatMembers(_ context.Context, _ string, ids []string) error {
	s.addedMembers = append(s.addedMembers, ids...)
	return nil
}

func (s *imParityService) RemoveChatMembers(_ context.Context, _ string, ids []string) error {
	s.removedMember = append(s.removedMember, ids...)
	return nil
}

func (s *imParityService) UpdateGroupChat(_ context.Context, _ string, patch protocol.GroupChatPatch) error {
	s.lastPatch = patch
	return nil
}

func (s *imParityService) SearchChatMessages(_ context.Context, _ protocol.ChatSearchFilter) (protocol.ChatSearchPage, error) {
	s.searchCalls++
	if len(s.searchPages) > 0 {
		return s.searchPages[0], nil
	}
	return protocol.ChatSearchPage{}, nil
}

func newParityService() *imParityService {
	return &imParityService{
		liveProfileService: liveProfileService{
			batchBService: batchBService{
				batchAService: batchAService{
					fakeService: fakeService{allow: true},
					roster:      []protocol.ChatMember{{ID: "201", Name: "张三"}, {ID: "202", Name: "李四"}},
				},
				accountID: "10086",
				results:   []protocol.SearchResult{{ID: "203", Kind: protocol.SearchUser, Title: "王五", Summary: "技术部"}},
				chatsByID: map[string]protocol.Chat{
					"grp-new": {ID: "grp-new", Name: "新攻坚群", SelfID: "10086", Type: im.Group, Members: 3},
				},
				msgsByID: map[string]im.Message{
					"cloud-m1": {
						ID: "cloud-m1", ChatID: "a", ChatName: "测试工作群", ChatType: im.Group,
						From: "201", SenderName: "张三", Direction: "in", Scope: "chat",
						Type: 4, Position: 1, Created: 500, Content: "云端旧消息命中内容",
					},
				},
			},
			profiles: map[string]protocol.Profile{
				"201": {Name: "张三", Status: "会议中", Bio: "写代码中", TimeZone: "Asia/Shanghai"},
			},
		},
		orgProfiles: map[string]protocol.Profile{
			"201": {OrgLoaded: true, Department: "客户端组", Tenant: "寻星网络", Email: "zs@example.com", EmployeeID: "E007", LeaderName: "王主管"},
		},
		searchPages: []protocol.ChatSearchPage{
			{Hits: []protocol.ChatSearchHit{{MessageID: "cloud-m1", ChatID: "a", SenderID: "201", SenderName: "张三", Summary: "云端旧消息命中内容", Created: 500}}},
		},
	}
}

func TestCloudPinMuteHideAndOrgProfile(t *testing.T) {
	svc := newParityService()
	a, tt := connected(t, svc)
	waitJobs(t, a, tt, 0)

	// Cloud pin & mute via header / info panel.
	click(t, tt, "置顶会话")
	waitJobs(t, a, tt, 0)
	if len(svc.pinCalls) != 1 || !svc.pinCalls[0] || !a.pinned("a") {
		t.Fatalf("cloud pin failed: calls=%v pinned=%v", svc.pinCalls, a.pinned("a"))
	}
	click(t, tt, "取消置顶")
	waitJobs(t, a, tt, 0)
	if len(svc.pinCalls) != 2 || svc.pinCalls[1] || a.pinned("a") {
		t.Fatalf("cloud unpin failed: calls=%v pinned=%v", svc.pinCalls, a.pinned("a"))
	}

	a.toggleChatMute("a")
	waitJobs(t, a, tt, 0)
	if len(svc.muteCalls) != 1 || !svc.muteCalls[0] || !a.people["a"].muted {
		t.Fatalf("cloud mute failed: calls=%v muted=%v", svc.muteCalls, a.people["a"].muted)
	}

	// Org profile info inside floating popover.
	msg := im.Message{
		ID: "m-org", ChatID: "a", ChatName: "测试工作群", ChatType: im.Group,
		From: "201", SenderName: "张三", Direction: "in", Scope: "chat",
		Type: 4, Position: 11, Created: 710, Content: "查组织信息",
	}
	if _, err := a.db.Save([]im.Message{msg}); err != nil {
		t.Fatal(err)
	}
	_ = a.reloadTimeline(false)
	tt.Frame()
	click(t, tt, "打开名片 张三")
	waitJobs(t, a, tt, 0)
	if !tt.HasText("寻星网络 · 客户端组") || !tt.HasText("zs@example.com") || !tt.HasText("E007") || !tt.HasText("王主管") {
		t.Fatal("floating profile popover missing org fields")
	}

	// Hide conversation removes it cleanly.
	a.hideConversation("a")
	waitJobs(t, a, tt, 0)
	if len(svc.hiddenChats) != 1 || svc.hiddenChats[0] != "a" || a.people["a"] != nil {
		t.Fatalf("hide chat failed: hidden=%v people=%v", svc.hiddenChats, a.people["a"])
	}
}

func TestGroupCreateEditInviteKickAndLeave(t *testing.T) {
	svc := newParityService()
	a, tt := connected(t, svc)
	waitJobs(t, a, tt, 0)

	// Create new group via 新建群聊 panel.
	click(t, tt, "新建群聊")
	tt.Frame()
	a.pane.newGroup.name = "新攻坚群"
	a.pane.newGroup.query = "王五"
	tt.Frame()
	tt.Advance(400 * time.Millisecond)
	tt.Frame()
	waitJobs(t, a, tt, 0)
	click(t, tt, "选择 王五")
	tt.Frame()
	click(t, tt, "创建群聊")
	waitJobs(t, a, tt, 0)
	if svc.createdGroup != "新攻坚群" || a.active != "grp-new" {
		t.Fatalf("create group failed: name=%q active=%q", svc.createdGroup, a.active)
	}

	// Open 会话信息 -> edit group name & announcement.
	a.selectPanel("会话信息")
	tt.Frame()
	waitJobs(t, a, tt, 0)
	click(t, tt, "编辑群信息")
	tt.Frame()
	a.pane.groupEd.name = "新攻坚群V2"
	a.pane.groupEd.announcement = "今晚发版"
	click(t, tt, "保存修改")
	waitJobs(t, a, tt, 0)
	if svc.lastPatch.Name == nil || *svc.lastPatch.Name != "新攻坚群V2" || a.people["grp-new"].announcement != "今晚发版" {
		t.Fatalf("edit group failed: patch=%+v", svc.lastPatch)
	}

	// Invite member.
	click(t, tt, "邀请成员")
	tt.Frame()
	a.pane.groupEd.inviteQuery = "王五"
	tt.Frame()
	tt.Advance(400 * time.Millisecond)
	tt.Frame()
	waitJobs(t, a, tt, 0)
	click(t, tt, "选择 王五")
	tt.Frame()
	click(t, tt, "确认邀请（1）")
	waitJobs(t, a, tt, 0)
	if len(svc.addedMembers) != 1 || svc.addedMembers[0] != "203" {
		t.Fatalf("invite failed: %v", svc.addedMembers)
	}

	// Kick member with 2-step confirm.
	click(t, tt, "移出 李四（202）")
	tt.Frame()
	click(t, tt, "确认移出")
	waitJobs(t, a, tt, 0)
	if len(svc.removedMember) != 1 || svc.removedMember[0] != "202" {
		t.Fatalf("kick failed: %v", svc.removedMember)
	}

	// Leave group with 2-step confirm.
	click(t, tt, "退出群聊")
	tt.Frame()
	click(t, tt, "确认退出")
	waitJobs(t, a, tt, 0)
	if len(svc.removedMember) != 2 || svc.removedMember[1] != "10086" || a.people["grp-new"] != nil {
		t.Fatalf("leave group failed: removed=%v", svc.removedMember)
	}
}

func TestInChatCloudSearchFiltersAndJump(t *testing.T) {
	svc := newParityService()
	a, tt := connected(t, svc)
	waitJobs(t, a, tt, 0)

	click(t, tt, "查找当前会话 ⌘F")
	tt.Frame()
	a.chat.find = "云端旧消息"
	click(t, tt, "近7天")
	tt.Frame()
	tt.Advance(500 * time.Millisecond)
	tt.Frame()
	waitJobs(t, a, tt, 0)
	if svc.searchCalls != 1 || !tt.HasText("云端旧消息命中内容") {
		t.Fatalf("in-chat cloud search failed: calls=%d", svc.searchCalls)
	}

	click(t, tt, "定位消息 cloud-m1")
	waitJobs(t, a, tt, 0)
	if a.chat.searching || a.chat.focused != "cloud-m1" {
		t.Fatalf("jump to cloud hit failed: searching=%v focused=%q", a.chat.searching, a.chat.focused)
	}
}

type mentionReceiptService struct {
	imParityService
	mentionCalls int
}

func (s *mentionReceiptService) ReaderStates(_ context.Context, _ protocol.Chat, ids []string, _ bool) (map[string]protocol.ReaderState, error) {
	out := map[string]protocol.ReaderState{}
	for _, id := range ids {
		out[id] = protocol.ReaderState{Read: 1, Unread: 1}
	}
	return out, nil
}

func (s *mentionReceiptService) MentionReadStates(_ context.Context, _ protocol.Chat, targets []protocol.MentionTarget) (map[string]protocol.ReaderState, error) {
	s.mentionCalls++
	out := map[string]protocol.ReaderState{}
	for _, t := range targets {
		out[t.MessageID] = protocol.ReaderState{
			Read:      1,
			Unread:    1,
			Readers:   []string{"201"},
			Unreaders: []string{"202"},
		}
	}
	return out, nil
}

func TestMentionReadUnreadBadgesOnOutgoingMessage(t *testing.T) {
	svc := &mentionReceiptService{imParityService: *newParityService()}
	a, tt := connected(t, svc)
	waitJobs(t, a, tt, 0)

	content := "@张三 @李四 看一下"
	msg := im.Message{
		ID:        "90001",
		ChatID:    "a",
		ChatName:  "测试工作群",
		ChatType:  im.Group,
		From:      "10086",
		Direction: "out",
		Scope:     "chat",
		Type:      4,
		Position:  12,
		Created:   720,
		Content:   content,
		Fragments: []im.Fragment{
			{Start: 0, End: len("@张三"), MentionID: "201"},
			{Start: len("@张三 "), End: len("@张三 @李四"), MentionID: "202"},
		},
	}
	if _, err := a.db.Save([]im.Message{msg}); err != nil {
		t.Fatal(err)
	}
	if err := a.reloadTimeline(false); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	waitJobs(t, a, tt, 0)
	tt.Frame()

	if svc.mentionCalls != 1 {
		t.Fatalf("expected 1 filtered mention read call, got %d", svc.mentionCalls)
	}
	if !tt.HasText("@张三 ✓") || !tt.HasText("@李四 ○") {
		t.Fatal("expected read (✓) badge for 张三 and unread (○) badge for 李四")
	}

	// Clicking @张三 inside the message opens their floating profile card.
	click(t, tt, "查看提及 张三")
	waitJobs(t, a, tt, 0)
	tt.Frame()
	if a.profileCard.userID != "201" || !tt.HasText("寻星网络 · 客户端组") {
		t.Fatalf("clicking @mention did not open profile card: %+v", a.profileCard)
	}
}

type autoReadActionService struct {
	imParityService
	readCalls []string
	readIDs   [][]string
}

func (s *autoReadActionService) Recall(context.Context, im.Message) error { return nil }
func (s *autoReadActionService) React(context.Context, protocol.Chat, string, string, bool) error {
	return nil
}
func (s *autoReadActionService) ForwardWithKeys(context.Context, protocol.Chat, []string, bool, []string) ([]string, error) {
	return nil, nil
}
func (s *autoReadActionService) ReadThrough(_ context.Context, chat protocol.Chat, _ int32, ids []string) (int, error) {
	s.readCalls = append(s.readCalls, chat.ID)
	s.readIDs = append(s.readIDs, slices.Clone(ids))
	return 0, nil
}

func TestAutoReadGlobalAndWhitelist(t *testing.T) {
	svc := &autoReadActionService{imParityService: *newParityService()}
	a, tt := connected(t, svc)
	waitJobs(t, a, tt, 0)
	focused := true
	a.WindowFocused = func() bool { return focused }

	// Default: global AutoRead is OFF, chat "a" is NOT whitelisted -> stays unread.
	a.people["a"].setUnread(3)
	a.live.inbox["a"].chat.Position = 10
	tt.Frame()
	waitJobs(t, a, tt, 0)
	if len(svc.readCalls) != 0 || a.people["a"].unread != 3 {
		t.Fatalf("non-whitelisted chat should not auto-read: calls=%v unread=%d", svc.readCalls, a.people["a"].unread)
	}

	// Unfocused window: even after whitelisting, must NOT auto-read in background.
	focused = false
	a.toggleAutoReadWhitelist("a")
	tt.Frame()
	waitJobs(t, a, tt, 0)
	if len(svc.readCalls) != 0 || a.people["a"].unread != 3 {
		t.Fatalf("unfocused window should not auto-read: calls=%v unread=%d", svc.readCalls, a.people["a"].unread)
	}

	// Window gains focus -> whitelisted chat auto-marks read AND sends incoming message IDs!
	focused = true
	tt.Frame()
	waitJobs(t, a, tt, 0)
	if len(svc.readCalls) != 1 || svc.readCalls[0] != "a" || a.people["a"].unread != 0 {
		t.Fatalf("whitelisted focused chat did not auto-read: calls=%v unread=%d", svc.readCalls, a.people["a"].unread)
	}
	if len(svc.readIDs) != 1 || len(svc.readIDs[0]) == 0 {
		t.Fatalf("ReadThrough must include incoming message IDs for sender read receipts: %+v", svc.readIDs)
	}

	// Remove from whitelist, enable global AutoRead -> pushes incoming message -> sends that exact message ID.
	a.toggleAutoReadWhitelist("a")
	a.prefs.AutoRead = true
	if err := a.applyPush([]im.Message{{ID: "77199990001", ChatID: "a", ChatType: 2, Scope: "chat", Created: 99, Position: 11, Direction: "in", Type: 4, Content: "ping"}}); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	waitJobs(t, a, tt, 0)
	if len(svc.readCalls) != 2 || a.people["a"].unread != 0 {
		t.Fatalf("global auto-read did not fire: calls=%v unread=%d", svc.readCalls, a.people["a"].unread)
	}
	if !slices.Contains(svc.readIDs[1], "77199990001") {
		t.Fatalf("pushed incoming message ID missing from ReadThrough ids: %+v", svc.readIDs[1])
	}

	// Simulate Cmd+Shift+W HidePreview followed by macOS Cmd+Tab focus restoration
	// without an explicit ShowPreview call: View must self-heal a.hidden and resume auto-read.
	a.HidePreview()
	if !a.hidden {
		t.Fatal("expected hidden after HidePreview")
	}
	if err := a.applyPush([]im.Message{{ID: "77199990002", ChatID: "a", ChatType: 2, Scope: "chat", Created: 100, Position: 12, Direction: "in", Type: 4, Content: "after-hide"}}); err != nil {
		t.Fatal(err)
	}
	focused = true
	tt.Frame()
	waitJobs(t, a, tt, 0)
	if a.hidden {
		t.Fatal("a.hidden stayed stuck true while window was focused")
	}
	if len(svc.readCalls) != 3 || !slices.Contains(svc.readIDs[2], "77199990002") {
		t.Fatalf("auto-read did not resume after focus restored: calls=%v ids=%+v", svc.readCalls, svc.readIDs)
	}
}
