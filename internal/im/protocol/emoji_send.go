package protocol

import (
	"finch/internal/im"
)

// Positions are UTF-8 byte offsets in the original draft. Do not infer
// native emoji from Unicode: pasted text and mention labels stay literal.
type richPart struct {
	im.Span
	emotion string
}

func draftParts(d Draft) ([]richPart, error) {
	spans, err := im.SplitMentions(d.Text, d.Mentions)
	if err != nil {
		return nil, err
	}
	runs := d.Emotions
	var out []richPart
	at := 0
	for _, span := range spans {
		end := at + len(span.Text)
		for len(runs) > 0 && runs[0].Start < end {
			run := runs[0]
			if span.UserID != "" || run.Start < at || run.End <= run.Start || run.End > end || len(run.Emotion) > 100 ||
				run.Emotion == "" || !validResource(run.Emotion) ||
				d.Text[run.Start:run.End] != im.Emoji(run.Emotion) {
				return nil, ErrPacket
			}
			if run.Start > at {
				out = append(out, richPart{Span: im.Span{Text: d.Text[at:run.Start]}})
			}
			out = append(out, richPart{emotion: run.Emotion})
			at = run.End
			runs = runs[1:]
		}
		if at < end {
			span.Text = d.Text[at:end]
			out = append(out, richPart{Span: span})
		}
		at = end
	}
	if len(runs) != 0 {
		return nil, ErrPacket
	}
	return out, nil
}
