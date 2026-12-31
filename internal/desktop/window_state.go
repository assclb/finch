package desktop

import (
	"time"

	"finch/internal/im"
	"github.com/egoist/mygo/ui"
)

// A chat change replaces the page and its cursor together. Paging within
// the same chat replaces only the rows, keeping the scroll anchor intact.
type chatWindow struct {
	responses                  reactionWindow
	receipts                   receiptWindow
	width                      float32
	messages                   []im.Message
	rows                       []im.Message
	previews                   map[string][]im.Message
	parents                    map[string]im.Message
	replyCounts                map[string]int
	older, newer               bool
	match                      string
	pendingNotice              messageRef
	firstUnread, jump, focused string
	highlightUntil             time.Time
	lastAutoNext               string
	feed                       ui.ListState
	searching                  bool
	find                       string
	findField                  ui.Handle
	cloudFind                  chatCloudSearch
	topNotice                  chatTopNoticeState
	mentionIdx                 mentionNameIndex
}

func (w *chatWindow) resetView() {
	w.pendingNotice = messageRef{}
	w.firstUnread, w.jump, w.focused = "", "", ""
	w.highlightUntil = time.Time{}
	w.lastAutoNext = ""
	w.feed = ui.ListState{FollowEnd: true}
	w.feed.ScrollToEnd()
	w.searching = false
	w.find = ""
	w.cloudFind = chatCloudSearch{}
	topSlot := w.topNotice.slot
	topSlot.invalidate()
	w.topNotice = chatTopNoticeState{slot: topSlot}
	w.mentionIdx = mentionNameIndex{}
}

// Panel contents are discarded on navigation. Unsaved replies live with
// their contact and are reattached when the user returns.
type panelState struct {
	recordingShortcut            bool
	shortcutTitle                string
	name, query                  string
	profile                      colleague
	profileReturn, profileFilter string
	topic                        topicPanel
	record                       recordPanel
	library                      attachmentList
	receipt                      im.Message
	details                      readerDetails
	files                        []im.Message
	forward                      *forwardPlan
	forwardTargets               []forwardTarget
	forwardSearch                forwardRemoteSearch
	merge                        bool
	confirmLogout                bool
	groupEd                      groupEditorState
	newGroup                     newGroupState
	triggerEd                    triggerEditorState
}

type messageSelection struct {
	rows  []im.Message
	multi bool
}

func (s *messageSelection) clear() { *s = messageSelection{} }

type composerState struct {
	stickerPage                         int
	stickerKey                          string
	picker, mentionPrefix, mentionQuery string
	pickerQuery                         string
	mentionIndex                        int
	mentionConfirm                      bool
	focusDraft                          bool
	markdown                            bool
	richPreview                         bool
	composer                            ui.Handle
}

func (s *composerState) dismissPicker() {
	s.picker, s.mentionPrefix, s.mentionQuery, s.pickerQuery = "", "", "", ""
	s.mentionIndex = 0
	s.mentionConfirm = false
}

type sidebarState struct {
	senders     []string
	query       string
	filter      int
	list        ui.ListState
	lookup      globalSearch
	searchField ui.Handle
}

// Show the unread divider on the root if its first unread child is folded.
// The toolbar still locates the exact child.
func (w *chatWindow) unreadRoot() string {
	if w.firstUnread != "" && len(w.previews) > 0 {
		for _, m := range w.messages {
			if m.ID == w.firstUnread && m.IsTopicReply() && len(w.previews[m.Root]) > 0 {
				for _, row := range w.rows {
					if row.ID == m.ID {
						return ""
					}
				}
				return m.Root
			}
		}
	}
	return ""
}
