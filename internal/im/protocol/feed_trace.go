package protocol

import "context"

// FeedTrace belongs to one synchronous List call. Read it only after List
// returns. The trace never holds identifiers, request data or errors.
type FeedTrace struct {
	stage                                 string
	Folder                                bool
	HTTPStatus                            int
	IMStatus                              uint32
	Expected, Received, Alternate, Format int32
}

type feedTraceKey struct{}

func TraceFeed(parent context.Context) (context.Context, *FeedTrace) {
	trace := &FeedTrace{stage: "list"}
	return context.WithValue(parent, feedTraceKey{}, trace), trace
}

func (t *FeedTrace) mark(stage string) {
	if t != nil {
		t.stage = stage
	}
}

func (t FeedTrace) Stage() string {
	if t.stage == "" {
		return "list"
	}
	return t.stage
}

func feedTrace(ctx context.Context) *FeedTrace {
	t, _ := ctx.Value(feedTraceKey{}).(*FeedTrace)
	return t
}

// RecordFeedHTTPStatus is optional for transports. The most recent response
// belongs to either the main page or the folder being expanded.
func RecordFeedHTTPStatus(ctx context.Context, status int) {
	if t := feedTrace(ctx); t != nil {
		t.HTTPStatus = status
		t.stage = "http_response"
	}
}

// RecordFeedCommand11 records the optional alternate operation number, never
// the response itself. Only the feed request uses these diagnostics.
func RecordFeedCommand11(ctx context.Context, command int32) {
	if t := feedTrace(ctx); t != nil {
		t.Alternate = command
	}
}
