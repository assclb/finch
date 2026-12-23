package desktop

import "finch/internal/im/protocol"

// liveCapabilities binds optional protocol capabilities once when a live
// connection starts so UI features do not repeat scattered type assertions,
// while unit-test stubs only need to implement the small subset they exercise.
type liveCapabilities struct {
	actions      messageActions
	media        mediaSource
	mediaSend    mediaSender
	drafts       draftSender
	editor       messageEditor
	draftEditor  draftMessageEditor
	profiles     profileSource
	userProfiles userProfileSource
	chatMembers  chatMemberSource
	groups       groupManager
	search       remoteSearchSource
	chatSearch   chatMessageSearcher
	directChat   directChatOpener
	chatByID     chatLookup
	msgByID      messageLookup
	pin          chatPinController
	mute         chatMuteController
	hide         chatHideController
	cards        cardActionRunner
	reactions    reactionSource
	readers      readerSource
	mentionReads mentionReaderSource
	shortcuts    shortcutSource
	stickers     stickerSource
	customEmoji  customEmojiSource
	threadChats  threadChatFetcher
	threadMsgs   threadMessageFetcher
	topNotice    topNoticeSource
	topics       topicSource
	pagedTopics  pagedTopicSource
	summaries    summarySource
}

func bindCapabilities(api Service) liveCapabilities {
	c := liveCapabilities{}
	c.actions, _ = api.(messageActions)
	c.media, _ = api.(mediaSource)
	c.mediaSend, _ = api.(mediaSender)
	c.drafts, _ = api.(draftSender)
	c.editor, _ = api.(messageEditor)
	c.draftEditor, _ = api.(draftMessageEditor)
	c.profiles, _ = api.(profileSource)
	c.userProfiles, _ = api.(userProfileSource)
	c.chatMembers, _ = api.(chatMemberSource)
	c.groups, _ = api.(groupManager)
	c.search, _ = api.(remoteSearchSource)
	c.chatSearch, _ = api.(chatMessageSearcher)
	c.directChat, _ = api.(directChatOpener)
	c.chatByID, _ = api.(chatLookup)
	c.msgByID, _ = api.(messageLookup)
	c.pin, _ = api.(chatPinController)
	c.mute, _ = api.(chatMuteController)
	c.hide, _ = api.(chatHideController)
	c.cards, _ = api.(cardActionRunner)
	c.reactions, _ = api.(reactionSource)
	c.readers, _ = api.(readerSource)
	c.mentionReads, _ = api.(mentionReaderSource)
	c.shortcuts, _ = api.(shortcutSource)
	c.stickers, _ = api.(stickerSource)
	c.customEmoji, _ = api.(customEmojiSource)
	c.threadChats, _ = api.(threadChatFetcher)
	c.threadMsgs, _ = api.(threadMessageFetcher)
	c.topNotice, _ = api.(topNoticeSource)
	c.topics, _ = api.(topicSource)
	c.pagedTopics, _ = api.(pagedTopicSource)
	c.summaries, _ = api.(summarySource)
	return c
}

// Compile-time guarantee that the production protocol client implements every
// live capability expected by the desktop UI.
var _ interface {
	Service
	StreamService
	messageActions
	mediaSource
	mediaSender
	draftSender
	messageEditor
	draftMessageEditor
	profileSource
	userProfileSource
	chatMemberSource
	groupManager
	remoteSearchSource
	chatMessageSearcher
	directChatOpener
	chatLookup
	messageLookup
	chatPinController
	chatMuteController
	chatHideController
	cardActionRunner
	reactionSource
	readerSource
	mentionReaderSource
	shortcutSource
	stickerSource
	customEmojiSource
	threadChatFetcher
	threadMessageFetcher
	topNoticeSource
	topicSource
	pagedTopicSource
	summarySource
} = (*protocol.MediaClient)(nil)
